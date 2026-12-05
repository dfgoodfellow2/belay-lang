package interp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// DefaultForeignTimeout bounds one foreign call. A foreign that exceeds it is
// killed and reported as E_FOREIGN. `belay run --foreign-timeout` overrides it.
const DefaultForeignTimeout = 5 * time.Second

// harnessStdoutLimit and harnessStderrLimit cap how much a foreign process may
// write. The harness reads its result from stdout; a runaway process must not
// be able to exhaust the host's memory before the timeout fires.
const (
	harnessStdoutLimit = 1 << 20 // 1 MiB
	harnessStderrLimit = 64 << 10
)

// foreignRequest is the line-delimited JSON request the harness writes to a
// foreign's stdin. One process invocation serves exactly one request; the
// protocol is stateless by construction.
type foreignRequest struct {
	Op   string         `json:"op"`
	Fn   string         `json:"fn"`
	Args map[string]any `json:"args,omitempty"`
}

// foreignResponse is the foreign's reply on stdout.
type foreignResponse struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
}

// Harness runs foreign binaries out of process, one request per invocation.
//
// The sandboxed tier is enforced, not declared: a foreign whose bounds exclude
// net runs inside a fresh user+network namespace (`unshare -r -n`), so no
// network exists to reach. Since M32 its filesystem is sandboxed at the OS
// level too: a dedicated exec shim applies a Landlock ruleset (Linux 5.13+)
// that grants read/write only beneath the call's fresh scratch directory and
// read/execute only the foreign binary and the system runtime (loader, shared
// libraries, public TLS trust). Absolute paths outside the scratch tree are
// denied by the kernel, not by cwd. The shim self-restricts and then execs the
// foreign; the parent interpreter deliberately does not confine itself, because
// Landlock restrictions are irreversible.
//
// The trusted tier is declared, not enforced: the same out-of-process protocol
// and scratch cwd, but no namespace wrapper and no Landlock ruleset. Its bounds
// are an audit artifact that rests on the human review. Generic in-process
// trusted foreigns (linking arbitrary Go into the interpreter) are future work.
//
// Enforcement degrades honestly. If `unshare` is unavailable, or the caller
// passes --no-enforce, a sandboxed foreign still runs out of process and still
// gets a scratch cwd, but that dimension is absent and the run records a
// warning. If the kernel lacks Landlock (older than 5.13, disabled, or an
// unpinned architecture), the harness records the loud preamble line
// "fs confinement: cwd-only (landlock unavailable)" and keeps the M31 cwd-only
// behavior — honest degradation, never a silent claim of hermeticity. A
// declared net bound is coarsened to full network in M5a: the endpoint argument
// (`.gemini_api`) is not enforced yet, and the run says so.
type Harness struct {
	// Binaries maps a declared foreign name to its executable path.
	Binaries map[string]string
	// Enforce applies OS isolation to sandboxed foreigns. False is the
	// degraded --no-enforce mode.
	Enforce bool
	// Timeout is the per-call budget. Zero selects DefaultForeignTimeout.
	Timeout time.Duration
	// Env is the explicit environment allowlist for TRUSTED foreigns. It maps
	// a variable name to its value, forwarded only when the declaration is
	// `foreign trusted`. The sandboxed tier never receives it: its environment
	// stays the minimal PATH/HOME/TMPDIR/LANG/TZ set. The run preamble records
	// the names, never the values, so an operator can see which secrets a
	// trusted seam was given.
	Env map[string]string
	// ExpectedBinaryHash maps a foreign name to the SHA-256 (lowercase hex) of
	// the executable a human pinned in `.belay-audit` with `binary_sha256`
	// (M37). A non-empty entry is enforced before exec: the harness hashes the
	// RESOLVED binary and refuses a mismatch with E_FOREIGN. Absent means the
	// grant is declaration-only; the preamble records that loudly.
	ExpectedBinaryHash map[string]string

	// probe isolates the unshare availability check for tests. Nil uses the
	// process-wide probe.
	probe func() bool
	// landlockProbe isolates the Landlock availability check for tests. Nil
	// uses the process-wide kernel probe.
	landlockProbe func() bool
}

// Has reports whether a binary mapping exists for a foreign name.
func (h *Harness) Has(name string) bool {
	if h == nil {
		return false
	}
	_, ok := h.Binaries[name]
	return ok
}

// Enforcement is the planned isolation for one foreign call. It is exported so
// the CLI can record the plan in the run's harness preamble and tests can
// assert the wrapper choice without spawning a process.
type Enforcement struct {
	// NetIsolated is true when the process will run inside a network
	// namespace with no interfaces.
	NetIsolated bool
	// NetGranted is true when the declaration includes a net bound. M5a
	// grants the whole network; endpoint scoping is future work.
	NetGranted bool
	// FSIsolated is true when the foreign will run under a Landlock ruleset
	// confined to its scratch directory (M32).
	FSIsolated bool
	// FSReason is non-empty when a sandboxed foreign runs without OS
	// filesystem confinement. It names why, for the recorded preamble.
	FSReason string
	// Reason is non-empty when a sandboxed foreign runs without network
	// isolation. It names why, for the recorded warning.
	Reason string
}

// Enforcement reports the isolation plan for one declaration. Trusted
// foreigns are declared, not enforced, so they never report NetIsolated or
// FSIsolated.
func (h *Harness) Enforcement(decl *syntax.ForeignDecl) Enforcement {
	if decl == nil {
		return Enforcement{}
	}
	if decl.Trusted {
		return Enforcement{
			NetGranted: boundsGrantNet(decl),
			FSReason:   "trusted tier is declared, not enforced",
		}
	}
	var e Enforcement
	if boundsGrantNet(decl) {
		e.NetGranted = true
		e.Reason = "declared net bounds coarsen to full network in M5a; per-endpoint enforcement is future work"
	} else if !h.Enforce {
		e.Reason = "enforcement disabled (--no-enforce)"
	} else if !h.unshareAvailable() {
		e.Reason = "unshare unavailable; network is not isolated"
	} else {
		e.NetIsolated = true
	}
	switch {
	case !h.Enforce:
		e.FSReason = "enforcement disabled (--no-enforce)"
	case !h.landlockAvailable():
		e.FSReason = "landlock unavailable"
	default:
		e.FSIsolated = true
	}
	return e
}

// Records renders the harness's audit-facing lines for one foreign. They are
// written to the run's output before any body effect, so a caller sees the
// enforcement plan and every accepted risk before the foreign can act.
func (h *Harness) Records(decl *syntax.ForeignDecl) []string {
	if decl == nil || !h.Has(decl.Name) {
		return nil
	}
	e := h.Enforcement(decl)
	tier := "sandboxed"
	if decl.Trusted {
		tier = "trusted"
	}
	net := "unrestricted"
	switch {
	case e.NetIsolated:
		net = "isolated"
	case e.NetGranted:
		net = "declared (coarsened to allow-all in M5a)"
	case decl.Trusted:
		net = "declared"
	}
	fs := "cwd-only"
	if e.FSIsolated {
		fs = "landlock (scratch-only)"
	}
	lines := []string{fmt.Sprintf(
		"harness: foreign %s tier=%s net=%s fs=%s timeout=%s",
		decl.Name, tier, net, fs, h.timeout(),
	)}
	// The fallback is loud on purpose: a sandboxed tier that cannot apply the
	// OS sandbox must say so in the audit preamble, naming the actual tier.
	if !decl.Trusted && h.Enforce && !e.FSIsolated {
		lines = append(lines, "harness: fs confinement: cwd-only (landlock unavailable)")
	}
	for _, b := range decl.Bounds {
		lines = append(lines, fmt.Sprintf("harness: bound %s: %s", decl.Name, b.Canonical()))
	}
	for _, risk := range decl.AcceptedRisk {
		lines = append(lines, fmt.Sprintf("harness: accepted_risk %s: %s", decl.Name, risk))
	}
	if e.Reason != "" {
		lines = append(lines, fmt.Sprintf("harness: warning %s: %s", decl.Name, e.Reason))
	}
	// A trusted foreign may receive an explicit environment allowlist. Names
	// are recorded; values never are.
	if decl.Trusted && len(h.Env) > 0 {
		names := make([]string, 0, len(h.Env))
		for name := range h.Env {
			names = append(names, name)
		}
		sort.Strings(names)
		lines = append(lines, fmt.Sprintf("harness: env %s: %s (values not recorded)",
			decl.Name, strings.Join(names, ", ")))
	}
	// M37: the declaration hash pins text; it does not pin the executable that
	// stands behind it. Record which one the run is about to execute. A grant
	// with no binary pin is legal, but the preamble must say so loudly.
	if decl.Trusted {
		if want := h.ExpectedBinaryHash[decl.Name]; want != "" {
			lines = append(lines, fmt.Sprintf("harness: %s binary pinned sha256=%s", decl.Name, want))
		} else {
			lines = append(lines, fmt.Sprintf("harness: %s binary not pinned (declaration-only grant)", decl.Name))
		}
	}
	return lines
}

// Call executes one foreign call. The argument values are marshaled to the
// protocol, the process is spawned with the planned isolation, and the result
// is decoded back into a Value. JSON scalars, arrays, and objects cross the
// seam; an object becomes a Row so field selection keeps working. Capability
// handles cannot cross and are reported as E_FOREIGN.
func (h *Harness) Call(decl *syntax.ForeignDecl, args []Value, line, col int) (Value, *belayerr.Err) {
	return h.callWith(decl, args, line, col, nil)
}

// CallSchema is Call for a structured `-> body Schema` result: the raw JSON is
// decoded AGAINST the declared schema, so a Decimal field converts exactly from
// the JSON number (the strict generic unmarshal refuses fractions by design).
// bodies is the program's body-schema table; the shape belt runs here.
func (h *Harness) CallSchema(decl *syntax.ForeignDecl, args []Value, line, col int, bodies map[string]*syntax.BodyDecl) (Value, *belayerr.Err) {
	return h.callWith(decl, args, line, col, bodies)
}

func (h *Harness) callWith(decl *syntax.ForeignDecl, args []Value, line, col int, bodies map[string]*syntax.BodyDecl) (Value, *belayerr.Err) {
	if decl == nil {
		return nil, belayerr.Runtime(line, col, "foreign declaration is missing")
	}
	bin, ok := h.Binaries[decl.Name]
	if !ok || bin == "" {
		return nil, belayerr.ForeignNoBinary(line, col, decl.Name)
	}
	if len(args) != len(decl.Params) {
		return nil, belayerr.ForeignFailure(line, col, decl.Name,
			fmt.Sprintf("argument count %d does not match the declaration's %d parameter(s)", len(args), len(decl.Params)),
			"the harness marshals arguments positionally by the declared parameter names")
	}
	reqArgs := make(map[string]any, len(args))
	for i, p := range decl.Params {
		v, err := marshalForeignValue(args[i])
		if err != nil {
			return nil, belayerr.ForeignFailure(line, col, decl.Name,
				fmt.Sprintf("argument `%s` cannot cross the seam: %v", p.Name, err),
				"foreign arguments are JSON scalars, arrays, and objects; capability handles stay inside the interpreter")
		}
		reqArgs[p.Name] = v
	}

	payload, err := json.Marshal(foreignRequest{Op: "call", Fn: decl.Name, Args: reqArgs})
	if err != nil {
		return nil, belayerr.ForeignFailure(line, col, decl.Name, "encode request: "+err.Error())
	}

	path, err := resolveForeignBinary(bin)
	if err != nil {
		return nil, belayerr.ForeignFailure(line, col, decl.Name, err.Error(),
			"pass --foreign NAME=path with an executable path",
			"or build the foreign binary first")
	}
	// M37: the grant may pin the executable itself, not only the declaration
	// text. Hash the RESOLVED path (after PATH lookup and absolutization), so a
	// substituted binary cannot stand behind a reviewed declaration.
	if want := h.ExpectedBinaryHash[decl.Name]; want != "" {
		got, hashErr := fileSHA256(path)
		if hashErr != nil {
			got = ""
		}
		if hashErr != nil || got != strings.ToLower(want) {
			return nil, belayerr.ForeignBinaryMismatch(line, col, decl.Name, path, want, got)
		}
	}

	scratch, err := os.MkdirTemp("", "belay-foreign-")
	if err != nil {
		return nil, belayerr.ForeignFailure(line, col, decl.Name, "create scratch dir: "+err.Error())
	}
	defer os.RemoveAll(scratch)

	e := h.Enforcement(decl)
	argv := []string{path}
	if e.FSIsolated {
		// The shim is this same executable with a hidden argument. It applies
		// Landlock to itself and execs the foreign; the parent stays
		// unrestricted. os.Executable is the interpreter binary (belay) in
		// production and the test binary under `go test`; both dispatch the
		// hidden argument in main/TestMain.
		self, exeErr := os.Executable()
		if exeErr != nil {
			return nil, belayerr.ForeignFailure(line, col, decl.Name,
				"filesystem confinement was planned but the interpreter executable cannot be located: "+exeErr.Error(),
				"the Landlock shim re-execs this binary to confine the child without confining the parent")
		}
		argv = []string{self, ForeignSandboxArg, scratch, path}
	}
	if e.NetIsolated {
		unshare, lookErr := exec.LookPath("unshare")
		if lookErr != nil {
			return nil, belayerr.ForeignFailure(line, col, decl.Name,
				"network isolation was planned but `unshare` is not on PATH",
				"install util-linux, or pass --no-enforce to run in degraded mode")
		}
		// unshare sets up the namespaces and execs the shim; the shim applies
		// Landlock and execs the foreign, so the kernel restrictions inherit
		// across the last exec and no /proc write happens after confinement.
		argv = append([]string{unshare, "-r", "-n"}, argv...)
	}

	ctx, cancel := context.WithTimeout(context.Background(), h.timeout())
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = scratch
	// Minimal environment: PATH so a foreign can exec helpers, and a
	// scratch-scoped HOME/TMPDIR so accidental writes land inside the
	// sandbox. Nothing else is inherited: no API keys, no real HOME, no
	// secrets from the parent process.
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + scratch,
		"TMPDIR=" + scratch,
		"LANG=C",
		"TZ=UTC",
	}
	// The trusted tier may receive named environment variables (M36c). The
	// sandboxed tier never does: its isolation promise includes the scrubbed
	// environment. Only the explicit allowlist crosses, never the parent's
	// whole environment.
	if decl.Trusted && len(h.Env) > 0 {
		names := make([]string, 0, len(h.Env))
		for name := range h.Env {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			cmd.Env = append(cmd.Env, name+"="+h.Env[name])
		}
	}
	cmd.Stdin = strings.NewReader(string(payload) + "\n")
	stdout := &cappedBuffer{limit: harnessStdoutLimit}
	stderr := &cappedBuffer{limit: harnessStderrLimit}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = time.Second

	runErr := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, belayerr.ForeignFailure(line, col, decl.Name,
			fmt.Sprintf("call exceeded its %s timeout and was killed", h.timeout()),
			"raise --foreign-timeout, or make the foreign return sooner",
			"a hung foreign is a stopped program, not a wrong one")
	}
	if runErr != nil {
		msg := "spawn or execution failed: " + runErr.Error()
		if tail := strings.TrimSpace(stderr.String()); tail != "" {
			msg += ": " + truncate(tail, 400)
		}
		return nil, belayerr.ForeignFailure(line, col, decl.Name, msg,
			"the foreign exited non-zero or could not be executed")
	}

	var resp foreignResponse
	dec := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	dec.UseNumber()
	if err := dec.Decode(&resp); err != nil {
		detail := "no response on stdout"
		if stdout.Len() > 0 {
			detail = truncate(strings.TrimSpace(string(stdout.Bytes())), 400)
		}
		return nil, belayerr.ForeignFailure(line, col, decl.Name,
			"protocol violation: "+err.Error()+": "+detail,
			"a foreign writes exactly one JSON object per invocation")
	}
	if !resp.OK {
		msg := resp.Error
		if msg == "" {
			msg = "the foreign reported failure without an error message"
		}
		return nil, belayerr.ForeignFailure(line, col, decl.Name, msg)
	}
	if len(resp.Result) == 0 {
		return UnitValue{}, nil
	}
	raw, err := decodeForeignJSON(resp.Result)
	if err != nil {
		return nil, belayerr.ForeignFailure(line, col, decl.Name, "decode result: "+err.Error())
	}
	if bodies != nil && decl.ResultBody != "" {
		bd := bodies[decl.ResultBody]
		if bd == nil {
			return nil, belayerr.ForeignFailure(line, col, decl.Name,
				"decode result: result schema `"+decl.ResultBody+"` is not declared")
		}
		row, serr := unmarshalForeignSchemaBody(raw, bd, bodies)
		if serr != nil {
			return nil, belayerr.ForeignFailure(line, col, decl.Name, "decode result: "+serr.Error())
		}
		if verr := validateForeignRow(row, bd, "", bodies, line, col, decl.Name); verr != nil {
			return nil, verr
		}
		return row, nil
	}
	v, err := unmarshalForeignValue(raw)
	if err != nil {
		return nil, belayerr.ForeignFailure(line, col, decl.Name, "decode result: "+err.Error())
	}
	return v, nil
}

func (h *Harness) timeout() time.Duration {
	if h == nil || h.Timeout <= 0 {
		return DefaultForeignTimeout
	}
	return h.Timeout
}

func (h *Harness) unshareAvailable() bool {
	if h != nil && h.probe != nil {
		return h.probe()
	}
	return UnshareAvailable()
}

func (h *Harness) landlockAvailable() bool {
	if h != nil && h.landlockProbe != nil {
		return h.landlockProbe()
	}
	return landlockAvailable()
}

// boundsGrantNet reports whether a declaration asks for any network bound. M5a
// cannot enforce a per-endpoint grant, so any net bound is treated as a
// whole-network grant (and recorded as coarsened). No net bound means the
// network can be removed entirely.
func boundsGrantNet(decl *syntax.ForeignDecl) bool {
	if decl == nil {
		return false
	}
	for _, b := range decl.Bounds {
		if b.Name == "net" || strings.HasPrefix(b.Name, "net.") {
			return true
		}
	}
	return false
}

// resolveForeignBinary turns a mapping value into an executable path. A bare
// name is looked up on PATH; a path is made absolute because the process runs
// with a scratch working directory.
func resolveForeignBinary(bin string) (string, error) {
	if strings.ContainsRune(bin, os.PathSeparator) {
		abs, err := filepath.Abs(bin)
		if err != nil {
			return "", fmt.Errorf("resolve %q: %w", bin, err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", fmt.Errorf("foreign binary %q: %w", bin, err)
		}
		if info.IsDir() {
			return "", fmt.Errorf("foreign binary %q is a directory", bin)
		}
		return abs, nil
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", fmt.Errorf("foreign binary %q not found on PATH: %w", bin, err)
	}
	return path, nil
}

// fileSHA256 returns the lowercase hex SHA-256 of the resolved executable. The
// hash is computed immediately before exec, on the same path the harness is
// about to run, so PATH resolution and symlink following cannot hide a
// substitution (M37).
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// marshalForeignValue converts one runtime value to a JSON-encodable value.
// The set is deliberately the data a foreign can honestly receive: scalars,
// lists, and field tables. Capability handles are powers, not data, and never
// cross the seam.
func marshalForeignValue(v Value) (any, error) {
	switch x := v.(type) {
	case IntValue:
		return int64(x), nil
	case StringValue:
		return string(x), nil
	case AtomValue:
		return string(x), nil
	case BoolValue:
		return bool(x), nil
	case UnitValue:
		return nil, nil
	case ListValue:
		out := make([]any, len(x))
		for i, item := range x {
			m, err := marshalForeignValue(item)
			if err != nil {
				return nil, err
			}
			out[i] = m
		}
		return out, nil
	case *RowValue:
		if x == nil {
			return nil, nil
		}
		out := make(map[string]any, len(x.Fields))
		for k, f := range x.Fields {
			m, err := marshalForeignValue(f)
			if err != nil {
				return nil, err
			}
			out[k] = m
		}
		return out, nil
	case FsNodeValue:
		return map[string]any{"path": x.Path, "content": x.Content}, nil
	case AuditEntryValue:
		event, err := marshalForeignValue(x.Event)
		if err != nil {
			return nil, err
		}
		return map[string]any{"seq": x.Seq, "event": event}, nil
	default:
		return nil, fmt.Errorf("%s has no JSON representation", TypeName(v))
	}
}

// decodeForeignJSON decodes raw JSON with numbers kept as json.Number so
// integer values survive without a float round-trip.
func decodeForeignJSON(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// unmarshalForeignValue converts decoded JSON into a runtime value. Objects
// become Rows so `result.field` keeps working; arrays become Lists; numbers
// must be integral because the language's only numeric type is Int.
func unmarshalForeignValue(raw any) (Value, error) {
	switch x := raw.(type) {
	case nil:
		return UnitValue{}, nil
	case bool:
		return BoolValue(x), nil
	case string:
		return StringValue(x), nil
	case json.Number:
		n, err := x.Int64()
		if err != nil {
			return nil, fmt.Errorf("number %s is not a 64-bit integer (bodies have Int only)", x.String())
		}
		return IntValue(n), nil
	case []any:
		out := make(ListValue, len(x))
		for i, item := range x {
			v, err := unmarshalForeignValue(item)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	case map[string]any:
		fields := make(map[string]Value, len(x))
		for k, item := range x {
			v, err := unmarshalForeignValue(item)
			if err != nil {
				return nil, err
			}
			fields[k] = v
		}
		return &RowValue{Fields: fields}, nil
	default:
		return nil, fmt.Errorf("unsupported JSON value %T", raw)
	}
}

// cappedBuffer accepts writes up to limit bytes and silently discards the
// rest, flagging truncation. It keeps a hostile foreign from growing host
// memory without bound before the timeout kills it.
type cappedBuffer struct {
	buf     bytes.Buffer
	limit   int
	dropped bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - b.buf.Len()
	if remaining > 0 {
		if len(p) <= remaining {
			b.buf.Write(p)
		} else {
			b.buf.Write(p[:remaining])
			b.dropped = true
		}
	} else if len(p) > 0 {
		b.dropped = true
	}
	return len(p), nil
}

func (b *cappedBuffer) Bytes() []byte { return b.buf.Bytes() }
func (b *cappedBuffer) Len() int      { return b.buf.Len() }
func (b *cappedBuffer) String() string {
	s := b.buf.String()
	if b.dropped {
		s += "\n[output truncated by the harness]"
	}
	return s
}

// truncate keeps error text bounded in a diagnostic.
func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

var (
	unshareProbeMu     sync.Mutex
	unshareProbeCached *bool
)

// UnshareAvailable reports whether this host can create an unprivileged user
// and network namespace. The probe actually runs `unshare -r -n true`: a
// binary on PATH is not enough, because user namespaces can be disabled by
// sysctl or a container seccomp profile. The answer is cached for the process.
func UnshareAvailable() bool {
	unshareProbeMu.Lock()
	defer unshareProbeMu.Unlock()
	if unshareProbeCached != nil {
		return *unshareProbeCached
	}
	ok := probeUnshare()
	unshareProbeCached = &ok
	return ok
}

func probeUnshare() bool {
	path, err := exec.LookPath("unshare")
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-r", "-n", "true")
	cmd.Stdin = nil
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	return cmd.Run() == nil
}

// validateForeignRow is the TF-2 shape belt: a structured foreign result must
// match the declared body schema exactly. Missing, extra, or mistyped fields
// are refused fail-closed with a path-named diagnostic (the bodyFieldErr shape),
// before any consumer sees the value.
func validateForeignRow(row *RowValue, bd *syntax.BodyDecl, path string, bodies map[string]*syntax.BodyDecl, line, col int, foreign string) *belayerr.Err {
	if row == nil || bd == nil {
		return belayerr.ForeignFailure(line, col, foreign, "decode result: no row/schema")
	}
	declared := make(map[string]bool, len(bd.Fields))
	for _, f := range bd.Fields {
		declared[f.Name] = true
		p := f.Name
		if path != "" {
			p = path + "." + f.Name
		}
		v, ok := row.Fields[f.Name]
		if !ok {
			return belayerr.ForeignFailure(line, col, foreign,
				"decode result: `"+p+"` is required; the JSON object is missing it",
				"the declared result schema names every field")
		}
		if !foreignTypeOK(v, f.Type, bodies, p, line, col, foreign) {
			return belayerr.ForeignFailure(line, col, foreign,
				"decode result: `"+p+"` does not match its declared type `"+f.Type.String()+"`",
				"the declared result schema is the seam's shape belt")
		}
	}
	for k := range row.Fields {
		if !declared[k] {
			p := k
			if path != "" {
				p = path + "." + k
			}
			return belayerr.ForeignFailure(line, col, foreign,
				"decode result: `"+p+"` is not a declared field",
				"unknown keys are refused; the schema is closed")
		}
	}
	return nil
}

// foreignTypeOK checks one value against one declared schema field type.
func foreignTypeOK(v Value, t *syntax.Type, bodies map[string]*syntax.BodyDecl, path string, line, col int, foreign string) bool {
	if t == nil {
		return false
	}
	if t.Kind == syntax.TypeName && len(t.Args) > 0 && t.Name == "Tainted" {
		return foreignTypeOK(v, t.Args[0], bodies, path, line, col, foreign)
	}
	if t.Kind == syntax.TypeName && len(t.Args) > 0 && t.Name == "List" {
		lv, ok := v.(ListValue)
		if !ok {
			return false
		}
		for i, item := range lv {
			if !foreignTypeOK(item, t.Args[0], bodies, path+"["+strconv.Itoa(i)+"]", line, col, foreign) {
				return false
			}
		}
		return true
	}
	if t.Kind == syntax.TypeName && len(t.Args) == 1 && t.Name == "Decimal" {
		scale, ok := decimalScaleArg(t.Args[0])
		if !ok {
			return false
		}
		dv, ok := v.(DecimalValue)
		return ok && dv.Scale == scale
	}
	if t.Kind != syntax.TypeName || len(t.Args) > 0 {
		return false
	}
	switch t.Name {
	case "Int":
		_, ok := v.(IntValue)
		return ok
	case "String", "Time", "Timestamp", "Duration", "Url", "Bytes", "Json":
		_, ok := v.(StringValue)
		return ok
	case "Bool":
		_, ok := v.(BoolValue)
		return ok
	}
	if bd := bodies[t.Name]; bd != nil {
		rv, ok := v.(*RowValue)
		return ok && validateForeignRow(rv, bd, path, bodies, line, col, foreign) == nil
	}
	return false
}

// unmarshalForeignSchemaBody decodes a raw JSON object against a declared body
// schema, converting each declared field per its type. Missing fields are left
// absent for validateForeignRow to name; extra keys are carried so the same
// validator refuses them with the path. Decimal fields convert EXACTLY from the
// raw number (TF-4b).
func unmarshalForeignSchemaBody(raw any, bd *syntax.BodyDecl, bodies map[string]*syntax.BodyDecl) (*RowValue, error) {
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("result is not a JSON object")
	}
	row := &RowValue{Fields: make(map[string]Value, len(m))}
	declared := make(map[string]bool, len(bd.Fields))
	for _, f := range bd.Fields {
		declared[f.Name] = true
		rv, ok := m[f.Name]
		if !ok {
			continue
		}
		v, err := unmarshalForeignSchemaField(rv, f.Type, bodies, f.Name)
		if err != nil {
			return nil, err
		}
		row.Fields[f.Name] = v
	}
	for k, rv := range m {
		if declared[k] {
			continue
		}
		// Carry the extra so validateForeignRow names it. A fractional extra is
		// not worth a conversion error; the undeclared-key refusal is the point.
		v, err := unmarshalForeignValue(rv)
		if err != nil {
			v = UnitValue{}
		}
		row.Fields[k] = v
	}
	return row, nil
}

// unmarshalForeignSchemaField converts one raw JSON value to the declared type.
func unmarshalForeignSchemaField(raw any, t *syntax.Type, bodies map[string]*syntax.BodyDecl, path string) (Value, error) {
	if t == nil {
		return nil, fmt.Errorf("`%s` has no declared type", path)
	}
	if t.Kind == syntax.TypeName && len(t.Args) > 0 && t.Name == "Tainted" {
		return unmarshalForeignSchemaField(raw, t.Args[0], bodies, path)
	}
	if t.Kind == syntax.TypeName && len(t.Args) > 0 && t.Name == "List" {
		arr, ok := raw.([]any)
		if !ok {
			return nil, fmt.Errorf("`%s` must be a JSON array", path)
		}
		out := make(ListValue, len(arr))
		for i := range arr {
			v, err := unmarshalForeignSchemaField(arr[i], t.Args[0], bodies, path+"["+strconv.Itoa(i)+"]")
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	}
	if t.Kind == syntax.TypeName && len(t.Args) == 1 && t.Name == "Decimal" {
		scale, ok := decimalScaleArg(t.Args[0])
		if !ok {
			return nil, fmt.Errorf("`%s` has a malformed Decimal scale", path)
		}
		num, ok := raw.(json.Number)
		if !ok {
			return nil, fmt.Errorf("`%s` must be a JSON number", path)
		}
		n, ok := parseJSONDecimal(num.String(), scale)
		if !ok {
			return nil, fmt.Errorf("`%s` does not fit Decimal<%d>: %q", path, scale, num.String())
		}
		return DecimalValue{N: n, Scale: scale}, nil
	}
	if t.Kind != syntax.TypeName || len(t.Args) > 0 {
		return nil, fmt.Errorf("`%s` has a type that is not JSON-representable", path)
	}
	switch t.Name {
	case "Int":
		num, ok := raw.(json.Number)
		if !ok {
			return nil, fmt.Errorf("`%s` must be a JSON integer", path)
		}
		n, err := num.Int64()
		if err != nil {
			return nil, fmt.Errorf("`%s` is not a 64-bit integer: %s", path, num.String())
		}
		return IntValue(n), nil
	case "String", "Time", "Timestamp", "Duration", "Url", "Bytes", "Json":
		str, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("`%s` must be a JSON string", path)
		}
		return StringValue(str), nil
	case "Bool":
		b, ok := raw.(bool)
		if !ok {
			return nil, fmt.Errorf("`%s` must be `true` or `false`", path)
		}
		return BoolValue(b), nil
	}
	if bd := bodies[t.Name]; bd != nil {
		return unmarshalForeignSchemaBody(raw, bd, bodies)
	}
	return nil, fmt.Errorf("`%s` has type `%s`, which is not a declared body schema", path, t.Name)
}
