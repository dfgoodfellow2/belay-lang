package check

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Solver decides verification conditions. Z3 is the first implementation; the
// interface keeps the kernel replaceable (a Lean-backed or native solver can
// plug in without touching VC generation or the CLI).
type Solver interface {
	Check(vc *VC) (Verdict, *Counterexample)
}

// VerdictKind is the outcome of one solver round-trip.
type VerdictKind int

const (
	// VerdictProven means the negated claim is unsatisfiable: the claim holds
	// for every input, including every interpretation of opaque terms.
	VerdictProven VerdictKind = iota
	// VerdictViolated means a concrete model refutes the claim.
	VerdictViolated
	// VerdictUnknown means the solver could not decide, the claim is outside
	// the fragment, or the model does not count as a counterexample because
	// the translation is opaque.
	VerdictUnknown
	// VerdictDeprecated is the advisory marking verdict (D-V2): the declaration
	// is deprecated, not refuted or undecided. It never affects the proof exit
	// code; it exists so the proof door can surface the migration path.
	VerdictDeprecated
	// VerdictAuditVerified is a foreign seam claim's honest verdict (TF-1): the
	// audit gate and conformance fixtures are the evidence, not a proof. It is
	// advisory and never affects the proof exit code.
	VerdictAuditVerified
)

// String renders the verdict in the form used by `belay proof`.
func (k VerdictKind) String() string {
	switch k {
	case VerdictProven:
		return "PROVEN"
	case VerdictViolated:
		return "VIOLATED"
	case VerdictDeprecated:
		return "DEPRECATED"
	case VerdictAuditVerified:
		return "AUDIT-VERIFIED"
	default:
		return "UNKNOWN"
	}
}

// Verdict is one solver outcome plus the reason for an unknown or a one-line
// explanation of a proof.
type Verdict struct {
	Kind   VerdictKind
	Reason string
}

// Counterexample is a solver model: the concrete input values that refute a
// claim, in display order.
type Counterexample struct {
	Values []CounterexampleValue
}

// CounterexampleValue is one `name = value` pair.
type CounterexampleValue struct {
	Name  string
	Value string
}

// String renders the counterexample as `a = 1, b = 2`.
func (c *Counterexample) String() string {
	if c == nil || len(c.Values) == 0 {
		return ""
	}
	parts := make([]string, len(c.Values))
	for i, v := range c.Values {
		parts[i] = v.Name + " = " + v.Value
	}
	return strings.Join(parts, ", ")
}

// Z3 runs the z3 CLI as a subprocess. It writes an SMT-LIB2 file, runs
// `z3 -smt2 -T:<seconds> file`, and parses the verdict and model from stdout.
// There are no bindings: the trusted kernel is a translator plus this parser.
type Z3 struct {
	Path    string
	Timeout time.Duration
}

// NewZ3 returns a z3 runner, locating the binary on PATH. When z3 is absent,
// Path stays empty and every Check returns an honest unknown.
func NewZ3(timeout time.Duration) *Z3 {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	path, _ := exec.LookPath("z3")
	return &Z3{Path: path, Timeout: timeout}
}

// Available reports whether the z3 binary was found.
func (z *Z3) Available() bool { return z != nil && z.Path != "" }

// Check runs one verification condition through z3.
func (z *Z3) Check(vc *VC) (Verdict, *Counterexample) {
	if vc == nil {
		return Verdict{Kind: VerdictUnknown, Reason: "empty verification condition"}, nil
	}
	if vc.Unencodable != "" {
		return Verdict{Kind: VerdictUnknown, Reason: vc.Unencodable}, nil
	}
	return z.CheckSMT(vc.SMT(), vc)
}

// CheckSMT runs an already-rendered SMT-LIB2 script through z3 and interprets
// the answer against vc (its display names and opacity flag). It exists so a
// different renderer of the same verification condition — the self-hosted Belay
// emitter (M11) — can be fed to the unchanged runner and compared verdict for
// verdict with the Go renderer. The script must describe the same constants as
// vc for counterexample display to make sense.
func (z *Z3) CheckSMT(smt string, vc *VC) (Verdict, *Counterexample) {
	if vc == nil {
		return Verdict{Kind: VerdictUnknown, Reason: "empty verification condition"}, nil
	}
	if !z.Available() {
		return Verdict{Kind: VerdictUnknown, Reason: "z3 not found on PATH; install z3 or set PATH for the proof gate"}, nil
	}

	dir, err := os.MkdirTemp("", "belay-proof-")
	if err != nil {
		return Verdict{Kind: VerdictUnknown, Reason: "cannot create solver temp directory: " + err.Error()}, nil
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "claim.smt2")
	if err := os.WriteFile(path, []byte(smt), 0o600); err != nil {
		return Verdict{Kind: VerdictUnknown, Reason: "cannot write SMT-LIB2 file: " + err.Error()}, nil
	}

	secs := int(math.Ceil(z.Timeout.Seconds()))
	if secs < 1 {
		secs = 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), z.Timeout+2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, z.Path, "-smt2", fmt.Sprintf("-T:%d", secs), path)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return Verdict{Kind: VerdictUnknown, Reason: fmt.Sprintf("z3 timed out after %s", z.Timeout)}, nil
	}
	return parseZ3Output(stdout.String(), stderr.String(), vc, err)
}

// parseZ3Output interprets z3 stdout: the first meaningful line is
// `sat`, `unsat`, `unknown`, or an error. A sat answer is a violation only when
// the translation is fully interpreted; opaque terms make a model
// non-refuting, so the honest verdict is unknown.
func parseZ3Output(stdout, stderr string, vc *VC, runErr error) (Verdict, *Counterexample) {
	trimmed := strings.TrimSpace(stdout)
	if trimmed == "" {
		reason := "z3 produced no output"
		if s := strings.TrimSpace(stderr); s != "" {
			reason += ": " + firstLine(s)
		} else if runErr != nil {
			reason += ": " + runErr.Error()
		}
		return Verdict{Kind: VerdictUnknown, Reason: reason}, nil
	}
	line := firstLine(trimmed)
	switch {
	case line == "unsat":
		return Verdict{Kind: VerdictProven}, nil
	case line == "sat":
		if vc.Opaque {
			return Verdict{Kind: VerdictUnknown, Reason: "claim uses opaque terms; a satisfiable model is not a counterexample"}, nil
		}
		ce := parseModel(trimmed, vc)
		return Verdict{Kind: VerdictViolated}, ce
	case line == "unknown":
		reason := "z3 returned unknown"
		rest := strings.TrimSpace(trimmed[len(line):])
		if reasonLine := firstLine(rest); reasonLine != "" && !strings.HasPrefix(reasonLine, "(") {
			reason += ": " + reasonLine
		}
		return Verdict{Kind: VerdictUnknown, Reason: reason}, nil
	case strings.HasPrefix(line, "(error"):
		return Verdict{Kind: VerdictUnknown, Reason: "z3 rejected the SMT-LIB2 input: " + line}, nil
	default:
		reason := "unrecognized z3 output: " + line
		if s := strings.TrimSpace(stderr); s != "" {
			reason += ": " + firstLine(s)
		}
		return Verdict{Kind: VerdictUnknown, Reason: reason}, nil
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

// parseModel extracts constant assignments from z3's get-model output and maps
// them back to source names. Only variables mentioned by the goal are shown, so
// a counterexample names the inputs that actually refute the claim.
func parseModel(output string, vc *VC) *Counterexample {
	body := output
	if i := strings.IndexByte(output, '\n'); i >= 0 {
		body = output[i+1:]
	}
	forms := parseSexprs(body)
	display := make(map[string]string, len(vc.Display))
	for _, d := range vc.Display {
		display[d.SMT] = d.Name
	}
	var values []CounterexampleValue
	seen := make(map[string]bool)
	var collect func(x *sexpr)
	collect = func(x *sexpr) {
		if x == nil || !x.isList {
			return
		}
		if len(x.list) >= 5 && x.list[0].atom == "define-fun" && len(x.list[2].list) == 0 {
			name := x.list[1].atom
			if !seen[name] {
				seen[name] = true
				if shown, ok := display[name]; ok && mentions(vc.Goal, name) {
					values = append(values, CounterexampleValue{Name: shown, Value: renderModelValue(x.list[4], vc)})
				}
			}
			return
		}
		for _, child := range x.list {
			collect(child)
		}
	}
	for _, f := range forms {
		collect(f)
	}
	return &Counterexample{Values: values}
}

// sexpr is a minimal S-expression used only for reading z3 models.
type sexpr struct {
	isList bool
	atom   string
	list   []*sexpr
}

// parseSexprs parses a sequence of S-expressions. Comments (`;` to end of line)
// and quoted strings are handled; atoms are otherwise raw.
func parseSexprs(s string) []*sexpr {
	var out []*sexpr
	i := 0
	var parse func() *sexpr
	parse = func() *sexpr {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
			i++
		}
		if i >= len(s) {
			return nil
		}
		if s[i] == ';' {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			return parse()
		}
		if s[i] == '(' {
			i++
			node := &sexpr{isList: true}
			for {
				for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
					i++
				}
				if i >= len(s) {
					return node
				}
				if s[i] == ')' {
					i++
					return node
				}
				child := parse()
				if child == nil {
					return node
				}
				node.list = append(node.list, child)
			}
		}
		if s[i] == '"' {
			start := i
			i++
			for i < len(s) {
				if s[i] == '\\' {
					i += 2
					continue
				}
				if s[i] == '"' {
					i++
					break
				}
				i++
			}
			return &sexpr{atom: s[start:i]}
		}
		start := i
		for i < len(s) && !strings.ContainsRune(" \t\r\n()", rune(s[i])) {
			i++
		}
		return &sexpr{atom: s[start:i]}
	}
	for {
		node := parse()
		if node == nil {
			return out
		}
		out = append(out, node)
	}
}

// renderSexpr renders a model value in source-friendly form: `(- 1)` as `-1`,
// `(/ 1 3)` as `1/3`, and everything else structurally.
func renderSexpr(x *sexpr) string {
	if x == nil {
		return ""
	}
	if !x.isList {
		return x.atom
	}
	if len(x.list) == 2 && x.list[0].atom == "-" {
		return "-" + renderSexpr(x.list[1])
	}
	if len(x.list) == 3 && x.list[0].atom == "/" {
		return renderSexpr(x.list[1]) + "/" + renderSexpr(x.list[2])
	}
	parts := make([]string, len(x.list))
	for i, child := range x.list {
		parts[i] = renderSexpr(child)
	}
	return "(" + strings.Join(parts, " ") + ")"
}

// renderModelValue renders one model value. A bitblasted VC's integer constants
// are (_ BitVec 64): z3 prints them as #x…, #b…, or (_ bvN 64), and the
// counterexample must show the signed int64 the runtime would hold.
func renderModelValue(x *sexpr, vc *VC) string {
	text := renderSexpr(x)
	if vc == nil || !vc.Bitblast {
		return text
	}
	if v, ok := parseBVValue(text); ok {
		return strconv.FormatInt(int64(v), 10)
	}
	return text
}

// parseBVValue reads a 64-bit bitvector literal and returns its unsigned bits.
// The caller interprets them as two's complement.
func parseBVValue(s string) (uint64, bool) {
	s = strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(s, "#x"):
		digits := strings.TrimPrefix(s, "#x")
		if len(digits) > 16 {
			digits = digits[len(digits)-16:]
		}
		v, err := strconv.ParseUint(digits, 16, 64)
		return v, err == nil
	case strings.HasPrefix(s, "#b"):
		digits := strings.TrimPrefix(s, "#b")
		if len(digits) > 64 {
			digits = digits[len(digits)-64:]
		}
		v, err := strconv.ParseUint(digits, 2, 64)
		return v, err == nil
	}
	// `(_ bvN 64)` and the parenthesized rendering z3 sometimes uses.
	fields := strings.Fields(strings.Trim(s, "()"))
	if len(fields) == 3 && fields[0] == "_" && strings.HasPrefix(fields[1], "bv") && fields[2] == "64" {
		n, err := strconv.ParseUint(strings.TrimPrefix(fields[1], "bv"), 10, 64)
		return n, err == nil
	}
	return 0, false
}

// mentions reports whether name occurs in s as a whole symbol. It is used to
// suppress irrelevant parameters from a counterexample.
func mentions(s, name string) bool {
	if name == "" {
		return false
	}
	start := 0
	for {
		i := strings.Index(s[start:], name)
		if i < 0 {
			return false
		}
		i += start
		before := i == 0 || !isSymChar(s[i-1])
		end := i + len(name)
		after := end == len(s) || !isSymChar(s[end])
		if before && after {
			return true
		}
		start = i + 1
	}
}

func isSymChar(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b == '\''
}
