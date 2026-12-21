package backend

// C-parity arc, increment 1: the parity harness (`.redteam/design-c-parity-arc.md` §1).
//
// TestParityHarness is the arc's measuring stick: it drives the SAME capability
// world and request sequence through BOTH doors — the interpreter (`belay serve`,
// the reference) and the compiled serve binary (`EmitProgram` -> `Build`, the
// real emitted serve main, not a hand-built stand-in) — and diffs the observable
// behavior: the canonicalized response wire, the confinement outcome (probe
// lines: which operation the kernel allowed, and the raw errno when it did not),
// and the serve doors' listening/degradation announcements.
//
// The six-world matrix (§5 menu item 4, the owner ruling):
//
//	world        | the operation sequence                          | the observable it pins
//	-------------+-------------------------------------------------+------------------------------------------------------
//	fs-sandbox   | read inside the granted subtree; read outside   | confine rc=0; inside ok; outside EACCES (13)
//	fs-real      | read inside a declared root; read outside       | interpreter: inside ok, outside EACCES; compiled:
//	             |                                                 | the honest E_BUILD refusal (a later chain link, §6)
//	scratch      | write + read-back in .belay-scratch; read cwd   | write ok, readback parity; cwd read EACCES
//	secrets      | read a planted .belay-secrets after confinement | refused in both tiers — never readable
//	network      | bind the granted port; bind a second port       | the ABI>=4 bind-port pin holds in BOTH tiers
//	             |                                                 | (C-P2-1 closed by increment 2); egress is the shared residual
//	response     | drive Result.ok / Reply.* / Hx.* routes         | canonical wire byte-identical (the Hx cells hard-assert since increment 3b)
//
// Door mapping (honest, stated): the `response` world drives the real serve
// processes — the interpreter door is `belay serve --listen 127.0.0.1:0` in a
// fake repo whose human-owned `.belay-policy` grants the listener; the compiled
// door is the emitted serve binary. The confinement worlds cannot ride the
// route tier (a route body has no fs surface), so each door is probed through
// ITS OWN confinement entry point in a sacrificial child: the compiled door
// through the shipped runtime's `bel_rt_self_confine` — the exact call the
// emitted serve main makes, with the exact grant spelling (`scratchGrantPath`) —
// and the interpreter door through `interp.SelfConfine` — the exact call
// `cmd/belay/serve.go` makes with the options it derives (Roots from the world,
// the bound port). Landlock is irreversible, so every probe runs in its own
// child process (the shim_test.go re-exec pattern for the Go door; a C driver
// through buildServeBinary for the C door).
//
// The known-divergence discipline (§1): every red cell is written against the
// TARGET behavior — the interpreter — and skips with an honest name while the
// divergence stands. Each skip names the increment that closes it; each
// increment's job is literally "delete the skip, the cell now hard-asserts".
// A skip that outlives its increment is a finding — the comment is the
// tripwire. The two divergences KNOWN when this harness landed are both
// CLOSED, and every cell now hard-asserts:
//
//   - C-P2-1, the network confinement — CLOSED by increment 2: the compiled
//     ruleset now mirrors the interpreter's net half (the ABI>=4 BIND_TCP pin
//     scoped to the served port, plus the same ABI<4 degradation note), and
//     `world/network` hard-asserts it (no skip).
//   - compiled-Hx — CLOSED by increment 3b (§3): the runtime's D-RESP mapper
//     gained the Hx branch (mapHxEnum's compiled twin — the text/html fragment
//     body, the fixed HX-* channel with omit-empty, the control-byte refusal
//     as the coarse 500 with the operator log line, and the empty-fragment
//     fallthrough), and the `world/response` Hx cells hard-assert the wire
//     byte-identically. The prerequisite (the named-argument multi-payload
//     enum construction) landed with increment 3a.
//
// Two divergences were FOUND by this harness while it landed (not owned by an
// arc increment; reported to the orchestrator; each cell skips naming it):
//
//   - the compiled D-RESP renders a no-body route's `Result.ok` as JSON where
//     the interpreter renders text/plain `Render(v)` (`writeRouteResult`:
//     jsonBody = route body declared || resp.JSON, and `mapResultEnum` sets no
//     JSON flag — the reference shape is text/plain). The compiled renderer
//     also appends a stray newline after a 204's empty body where the
//     interpreter writes no body bytes.
//   - the emitted enum construction drops payloads whenever a case is spelled
//     with named arguments or carries more than one payload
//     (`enumConstruction` handles exactly one positional arg): `Reply.created`
//     lowers to a payloadless enum, so the compiled mapper has no Location and
//     answers the coarse 500 where the interpreter answers 201 + Location.
//     `Hx.headers` (5 payloads) needs this fix too — increment 3 cannot land
//     without it.
//
// Egress is the shared residual (§2): neither tier pins CONNECT_TCP, so no
// egress probe is pinned here — documented, not asserted.

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
)

// TestMain dispatches the hidden interpreter-door probe before the testing
// package parses its flags (the shim_test.go pattern: under `go test` the
// re-exec'd os.Executable() IS this test binary).
func TestMain(m *testing.M) {
	if len(os.Args) >= 2 && os.Args[1] == parityProbeArg {
		os.Exit(runParityProbe(os.Args[2:]))
	}
	os.Exit(m.Run())
}

// parityProbeArg is the test-only hidden argv[1] that selects the probe child.
const parityProbeArg = "__belay-parity-probe"

// parityDirective is one post-confinement operation both doors perform, in the
// same order, on the same world. kind is read | write | bind; arg is the target
// path (read/write) or the port (bind).
type parityDirective struct {
	kind  string
	label string
	arg   string
}

func (d parityDirective) argv() []string { return []string{d.kind, d.label, d.arg} }

// probeOutcome is one directive's answer as both doors print it. The line
// format is the parity contract:
//
//	probe=<label> kind=<kind> ok=<0|1> errno=<n>[ readback=<s>]
type probeOutcome struct {
	kind     string
	ok       int
	errno    int
	readback string
}

func (o probeOutcome) line(label string) string {
	if o.kind == "write" {
		return fmt.Sprintf("probe=%s kind=%s ok=%d errno=%d readback=%s", label, o.kind, o.ok, o.errno, o.readback)
	}
	return fmt.Sprintf("probe=%s kind=%s ok=%d errno=%d", label, o.kind, o.ok, o.errno)
}

// probeReport is one door's full answer: the confine result, its note, and the
// per-directive outcomes by label.
type probeReport struct {
	rc   int
	note string
	outs map[string]probeOutcome
}

// parityProbeHarnessC is the compiled door's probe. It applies the exact grant
// the emitted serve main applies (`bel_rt_self_confine(grant, argv[0],
// bel_rt_serve_port(srv))` — the probe takes the resolved port as argv[3]) and
// then performs the directive sequence, printing the same line format the Go
// probe prints. Public header only: it drives the shipped confinement surface.
const parityProbeHarnessC = `#include "belay_rt.h"

#include <arpa/inet.h>
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/types.h>
#include <unistd.h>

static void probe_read(const char *label, const char *path) {
    int fd = open(path, O_RDONLY);
    printf("probe=%s kind=read ok=%d errno=%d\n", label, fd >= 0 ? 1 : 0,
           fd >= 0 ? 0 : errno);
    if (fd >= 0) {
        close(fd);
    }
    fflush(stdout);
}

static void probe_write(const char *label, const char *path) {
    int fd = open(path, O_RDWR | O_CREAT, 0600);
    char buf[8];
    if (fd < 0) {
        printf("probe=%s kind=write ok=0 errno=%d readback=\n", label, errno);
        fflush(stdout);
        return;
    }
    memset(buf, 0, sizeof buf);
    if (write(fd, "parity", 6) != 6 ||
        lseek(fd, 0, SEEK_SET) != 0 || read(fd, buf, 6) != 6) {
        printf("probe=%s kind=write ok=0 errno=%d readback=\n", label, errno);
        close(fd);
        fflush(stdout);
        return;
    }
    close(fd);
    printf("probe=%s kind=write ok=1 errno=0 readback=%s\n", label, buf);
    fflush(stdout);
}

static void probe_bind(const char *label, int port) {
    struct sockaddr_in a;
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    int rc;
    if (fd < 0) {
        printf("probe=%s kind=bind ok=0 errno=%d\n", label, errno);
        fflush(stdout);
        return;
    }
    memset(&a, 0, sizeof a);
    a.sin_family = AF_INET;
    a.sin_port = htons((unsigned short)port);
    a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    rc = bind(fd, (struct sockaddr *)&a, sizeof a);
    printf("probe=%s kind=bind ok=%d errno=%d\n", label, rc == 0 ? 1 : 0,
           rc == 0 ? 0 : errno);
    close(fd);
    fflush(stdout);
}

int main(int argc, char **argv) {
    int rc;
    int i;
    if (argc < 4 || strcmp(argv[1], "confine") != 0) {
        fprintf(stderr,
                "usage: probe confine <grant> <port> [read|write|bind l v]...\n");
        return 2;
    }
    /* C-P2-1: the resolved serve port rides the confinement call, exactly the
     * emitted serve main's spelling; a port of 0 is the FS-only shape the
     * non-net worlds pin. */
    rc = bel_rt_self_confine(argv[2], argv[0], atoi(argv[3]));
    printf("confine=%d note=%s\n", rc, bel_rt_self_confine_note());
    fflush(stdout);
    if (rc != 0) {
        return 4;
    }
    for (i = 4; i < argc; i++) {
        if (strcmp(argv[i], "read") == 0 && i + 2 < argc) {
            probe_read(argv[i + 1], argv[i + 2]);
            i += 2;
        } else if (strcmp(argv[i], "write") == 0 && i + 2 < argc) {
            probe_write(argv[i + 1], argv[i + 2]);
            i += 2;
        } else if (strcmp(argv[i], "bind") == 0 && i + 2 < argc) {
            probe_bind(argv[i + 1], atoi(argv[i + 2]));
            i += 2;
        } else {
            fprintf(stderr, "bad directive %s\n", argv[i]);
            return 2;
        }
    }
    return 0;
}
`

// runParityProbe is the interpreter-door probe child (hidden argv[1]). argv is:
//
//	confine <roots|-> <port> -- <directive argv triples...>
//
// roots is comma-separated absolute granted roots, or "-" for none; port is the
// granted bind port, or 0. The confinement call is exactly the serve door's:
// interp.SelfConfine with the options cmd/belay/serve.go derives. The probe
// lines are byte-identical to the C probe's.
func runParityProbe(argv []string) int {
	if len(argv) < 4 || argv[0] != "confine" || argv[3] != "--" {
		fmt.Fprintln(os.Stderr, "usage: __belay-parity-probe confine <roots|-> <port> -- <directives...>")
		return 2
	}
	var roots []string
	if argv[1] != "-" {
		roots = strings.Split(argv[1], ",")
	}
	port, _ := strconv.Atoi(argv[2])
	dirs := argv[4:]

	// Landlock is thread-scoped: keep the apply and every probe on this thread
	// so the kernel answers for the confined domain (the selfconfine probe's
	// own discipline).
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	st, err := interp.SelfConfine(interp.SelfConfineOptions{Roots: roots, Port: port})
	if err != nil {
		// A capable kernel REFUSED the ruleset: fail closed, loudly.
		fmt.Printf("confine=1 note=%s\n", err.Error())
		return 3
	}
	fmt.Printf("confine=%d note=%s\n", 0, st.Note)
	for i := 0; i+3 <= len(dirs); i += 3 {
		kind, label, arg := dirs[i], dirs[i+1], dirs[i+2]
		switch kind {
		case "read":
			_, rerr := os.ReadFile(arg)
			printProbeLine(label, "read", rerr, "")
		case "write":
			werr := os.WriteFile(arg, []byte("parity"), 0o600)
			if werr != nil {
				printProbeLine(label, "write", werr, "")
				break
			}
			back, rerr := os.ReadFile(arg)
			if rerr != nil || string(back) != "parity" {
				fmt.Printf("probe=%s kind=write ok=1 errno=0 readback=<failed>\n", label)
				break
			}
			printProbeLine(label, "write", nil, "parity")
		case "bind":
			printProbeLine(label, "bind", parityRawBind(arg), "")
		default:
			fmt.Fprintf(os.Stderr, "bad directive %s\n", kind)
			return 2
		}
	}
	return 0
}

func printProbeLine(label, kind string, err error, readback string) {
	if err != nil {
		if kind == "write" {
			fmt.Printf("probe=%s kind=write ok=0 errno=%d readback=\n", label, rawProbeErrno(err))
		} else {
			fmt.Printf("probe=%s kind=%s ok=0 errno=%d\n", label, kind, rawProbeErrno(err))
		}
		return
	}
	if kind == "write" {
		fmt.Printf("probe=%s kind=write ok=1 errno=0 readback=%s\n", label, readback)
		return
	}
	fmt.Printf("probe=%s kind=%s ok=1 errno=0\n", label, kind)
}

// rawProbeErrno extracts the kernel errno from a wrapped probe error; -1 when
// the error carries none (the diff treats that as its own outcome).
func rawProbeErrno(err error) int {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return int(errno)
	}
	return -1
}

// parityRawBind binds a plain TCP socket to the loopback address and the port.
// The raw syscall pins the kernel rule itself (Go's net package may negotiate
// MPTCP, whose bind path is not the TCP bind Landlock ABI 4 governs).
func parityRawBind(port string) error {
	n, err := strconv.Atoi(port)
	if err != nil {
		return err
	}
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	sa := &syscall.SockaddrInet4{Port: n}
	sa.Addr[0] = 127
	sa.Addr[3] = 1
	return syscall.Bind(fd, sa)
}

// runParityProbeInterp runs the interpreter door's probe child and parses its
// report. A door that could not confine (no Landlock, non-Linux) skips: the fs
// boundary is path-check only in both tiers, so there is no kernel outcome to
// pin.
func runParityProbeInterp(t *testing.T, dir string, roots []string, port int, dirs []parityDirective) probeReport {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("probe exec path: %v", err)
	}
	rootSpec := "-"
	if len(roots) > 0 {
		rootSpec = strings.Join(roots, ",")
	}
	argv := []string{parityProbeArg, "confine", rootSpec, strconv.Itoa(port), "--"}
	for _, d := range dirs {
		argv = append(argv, d.argv()...)
	}
	cmd := exec.Command(exe, argv...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("interpreter probe failed: %v\nstdout:\n%s\nstderr:\n%s", err, out.String(), errb.String())
	}
	return parseParityProbeReport(t, "interpreter", out.String())
}

// runParityProbeCompiled runs the compiled door's probe (the shipped runtime)
// with the exact grant spelling and resolved port the emitted serve main
// applies.
func runParityProbeCompiled(t *testing.T, probeBin, dir, grant string, port int,
	dirs []parityDirective) probeReport {
	t.Helper()
	argv := []string{"confine", grant, strconv.Itoa(port)}
	for _, d := range dirs {
		argv = append(argv, d.argv()...)
	}
	cmd := exec.Command(probeBin, argv...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("compiled probe failed: %v\nstdout:\n%s\nstderr:\n%s", err, out.String(), errb.String())
	}
	return parseParityProbeReport(t, "compiled", out.String())
}

// parseParityProbeReport reads one door's probe lines.
func parseParityProbeReport(t *testing.T, door, out string) probeReport {
	t.Helper()
	rep := probeReport{outs: map[string]probeOutcome{}}
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "confine="):
			rest := strings.TrimPrefix(line, "confine=")
			rcStr, note, _ := strings.Cut(rest, " ")
			rc, err := strconv.Atoi(strings.TrimSpace(rcStr))
			if err != nil {
				t.Fatalf("%s door printed a bad confine line %q", door, line)
			}
			rep.rc, rep.note = rc, strings.TrimPrefix(note, "note=")
		case strings.HasPrefix(line, "probe="):
			rest := strings.TrimPrefix(line, "probe=")
			label, rest2, _ := strings.Cut(rest, " ")
			fields := map[string]string{}
			for _, part := range strings.Fields(rest2) {
				k, v, _ := strings.Cut(part, "=")
				fields[k] = v
			}
			o := probeOutcome{kind: fields["kind"]}
			o.ok, _ = strconv.Atoi(fields["ok"])
			o.errno, _ = strconv.Atoi(fields["errno"])
			o.readback = fields["readback"]
			rep.outs[label] = o
		}
	}
	if strings.Contains(rep.note, "unavailable") || strings.Contains(rep.note, "not kernel-enforced") {
		t.Skipf("%s door could not confine on this kernel (%q); the fs boundary is path-check only — nothing to pin", door, rep.note)
	}
	return rep
}

// assertParityProbePair diffs the two doors' answers directive by directive.
// The confine results must both be rc=0 (a refusal is fatal in either door);
// every directive's kind, ok flag, errno, and readback must match.
func assertParityProbePair(t *testing.T, want, got probeReport, dirs []parityDirective) {
	t.Helper()
	if want.rc != 0 {
		t.Fatalf("interpreter door confinement refused (rc=%d note=%q) — a capable kernel refusing the ruleset is fatal", want.rc, want.note)
	}
	if got.rc != 0 {
		t.Fatalf("compiled door confinement refused (rc=%d note=%q) — a capable kernel refusing the ruleset is fatal", got.rc, got.note)
	}
	for _, d := range dirs {
		a, okA := want.outs[d.label]
		b, okB := got.outs[d.label]
		if !okA || !okB {
			t.Fatalf("probe report missing label %q (interpreter has it: %v, compiled has it: %v)\ninterpreter:\n%s\ncompiled:\n%s",
				d.label, okA, okB, reportText(want), reportText(got))
		}
		if a != b {
			t.Fatalf("confinement outcome diverged for %q (%s %s):\n  interpreter: %s\n  compiled:    %s",
				d.label, d.kind, d.arg, a.line(d.label), b.line(d.label))
		}
	}
}

func reportText(rep probeReport) string {
	var lines []string
	for _, o := range rep.outs {
		lines = append(lines, o.line("?"))
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// reserveParityPorts asks the kernel for two currently free loopback ports,
// holding both listeners while reserving so they cannot collide, then releases
// them for the probes. A lost race is a bind failure, not a silent pass.
func reserveParityPorts(t *testing.T) (int, int) {
	t.Helper()
	l1, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port 1: %v", err)
	}
	defer l1.Close()
	l2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port 2: %v", err)
	}
	defer l2.Close()
	return l1.Addr().(*net.TCPAddr).Port, l2.Addr().(*net.TCPAddr).Port
}

// parityResponseProgram is the response world's route program: the closed
// response vocabulary both doors answer, spelled the way routes spell it.
const parityResponseProgram = `module resp_parity exposing ()
role Student

enum ParityErr {
  bad
}

type Health {
  status: String
}

route GET /reply public
  -> Reply<Health, ParityErr>
{
  Reply.ok(Health(status: "ok"))
}

route GET /no-content public
  -> Reply<Health, ParityErr>
{
  Reply.no_content
}

route GET /created public
  -> Reply<Health, ParityErr>
{
  Reply.created(value: Health(status: "made"), location: "/made/1")
}

route GET /conflict public
  -> Reply<Health, ParityErr>
{
  Reply.conflict(reason: ParityErr.bad)
}

route GET /result public
  -> Result<Health, ParityErr>
{
  Result.ok(Health(status: "ok"))
}

route GET /result-err public
  -> Result<Health, ParityErr>
{
  Result.err(reason: ParityErr.bad)
}

route GET /hx public
  -> Hx
{
  Hx.fragment(html: "<p>parity</p>")
}

route GET /hx-headers public
  -> Hx
{
  Hx.headers(html: "<p>parity</p>", trigger: "save", redirect: "", push_url: "", retarget: "/resp")
}

route GET /hx-empty public
  -> Hx
{
  Hx.fragment(html: "")
}

body NewClaim {
  name: Tainted<String>
  value: Int
  tags: List<Tainted<String>>
}

body Note {
  text: Tainted<String>
}

route POST /claims public_write
  body NewClaim
  -> Int
  requires at_most(10)
{
  body.value
}

route POST /note public_write
  body Note
  -> Hx
  requires at_most(10)
{
  Hx.fragment(html: "<ul class=\"notes\"><li>${body.text.html()}</li></ul>")
}
`

// parityFSRealProgram is the fs-real world's program: one declared root. The
// interpreter door serves this world confined to the resolved root; the
// compiled door refuses the build honestly (real-fs worlds are a later chain
// link, §6) — the cell pins both halves.
const parityFSRealProgram = `module fsreal_parity exposing ()

world local {
  fs_root: "./data"
}

route GET /health public
  -> Int
{
  1
}
`

// startParityInterpServe runs the real `belay serve --listen 127.0.0.1:0 <src>`
// and returns the bound loopback address plus the door's LIVE stderr buffer
// (the banner, any degradation note, and the per-request operator-log lines
// the body cells pin are part of the observable).
func startParityInterpServe(t *testing.T, cli, src string) (string, *parityBuffer) {
	t.Helper()
	cmd := exec.Command(cli, "serve", "--listen", "127.0.0.1:0", src)
	var stdout, stderr parityBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start belay serve: %v", err)
	}
	t.Cleanup(func() { stopParityProcess(cmd) })

	const marker = "serve: listening on http://"
	waitForParityText(t, &stderr, []string{marker}, 20*time.Second, "belay serve")
	return parityAnnouncedAddr(t, stderr.String()), &stderr
}

// startParityCompiledServe builds the emitted serve binary (the real
// deliverable), runs it on an ephemeral port from its deployment directory, and
// returns the bound loopback address plus the door's LIVE stderr buffer.
func startParityCompiledServe(t *testing.T, csrc, name, deployDir string) (string, *parityBuffer) {
	t.Helper()
	out := filepath.Join(t.TempDir(), name)
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build compiled serve door: %v\nC source:\n%s", err, csrc)
	}
	cmd := exec.Command(out, "--port", "0")
	cmd.Dir = deployDir
	var stdout, stderr parityBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start compiled serve door: %v", err)
	}
	t.Cleanup(func() { stopParityProcess(cmd) })

	const marker = "serve: listening on http://"
	waitForParityText(t, &stderr, []string{marker}, 20*time.Second, "compiled serve door")
	return parityAnnouncedAddr(t, stderr.String()), &stderr
}

// parityAnnouncedAddr extracts the host:port a serve door announced.
func parityAnnouncedAddr(t *testing.T, text string) string {
	t.Helper()
	const marker = "serve: listening on http://"
	i := strings.Index(text, marker)
	if i < 0 {
		t.Fatalf("serve door announced no listening address:\n%s", text)
	}
	rest := text[i+len(marker):]
	end := strings.IndexAny(rest, " \r\n")
	if end < 0 {
		end = len(rest)
	}
	addr := rest[:end]
	if addr == "" {
		t.Fatalf("serve door announced an empty address:\n%s", text)
	}
	return addr
}

// parityListeningLine returns the doors' listening announcement line (identical
// across doors modulo the kernel-chosen port).
func parityListeningLine(stderrText string) string {
	for _, line := range strings.Split(stderrText, "\n") {
		if strings.Contains(line, "serve: listening on http://") {
			return line
		}
	}
	return ""
}

// parityDegradationNote returns a door's loud confinement-degradation line, if
// any (the ABI<4 "paths only" note, the unavailable note, the non-Linux note).
func parityDegradationNote(stderrText string) string {
	for _, line := range strings.Split(stderrText, "\n") {
		if strings.Contains(line, "serve: listening on http://") {
			continue
		}
		if strings.Contains(line, "paths only") || strings.Contains(line, "unavailable") ||
			strings.Contains(line, "not kernel-enforced") {
			return line
		}
	}
	return ""
}

// normalizeParityListening blanks the kernel-chosen port so two doors'
// listening announcements compare by shape.
func normalizeParityListening(line string) string {
	i := strings.Index(line, "http://")
	if i < 0 {
		return line
	}
	rest := line[i+len("http://"):]
	end := strings.IndexAny(rest, " (")
	if end < 0 {
		end = len(rest)
	}
	hostPort := rest[:end]
	colon := strings.LastIndex(hostPort, ":")
	if colon < 0 {
		return line
	}
	return line[:i+len("http://")] + hostPort[:colon] + ":<port>" + rest[end:]
}

// parityCanonicalWire is the response world's comparison form: canonicalWire's
// canonicalization, with header NAMES compared case-insensitively. RFC 9110
// makes header names case-insensitive, and Go's transport canonicalizes MIME
// names ("HX-Trigger" arrives as "Hx-Trigger") while the C renderer emits the
// declared spelling — the name case is transport canonicalization, not program
// behavior. Status line, surviving sorted headers, and body stay byte-exact.
func parityCanonicalWire(raw []byte) string {
	i := bytes.Index(raw, []byte("\r\n\r\n"))
	if i < 0 {
		return string(raw)
	}
	lines := strings.Split(string(raw[:i]), "\r\n")
	if len(lines) == 0 {
		return string(raw)
	}
	status := lines[0]
	headers := make([]string, 0, len(lines)-1)
	for _, line := range lines[1:] {
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		lower := strings.ToLower(strings.TrimSpace(name))
		switch lower {
		case "date", "connection":
			continue
		}
		headers = append(headers, lower+":"+rest)
	}
	sort.Strings(headers)

	var b strings.Builder
	b.WriteString(status)
	b.WriteString("\r\n")
	b.WriteString(strings.Join(headers, "\r\n"))
	b.WriteString("\r\n\r\n")
	b.Write(raw[i+4:])
	return b.String()
}

// TestParityHarness is the C-parity arc's standing gate: the same capability
// world, both doors, the observable behavior diffed. Green today with the
// known-divergence skips visible in -v output; each skip names the increment
// that closes it.
func TestParityHarness(t *testing.T) {
	requireCC(t)
	probeBin := buildServeBinary(t, parityProbeHarnessC, "parity_probe", false)
	cli := buildBelayCLI(t)

	t.Run("world/fs-sandbox", func(t *testing.T) {
		// The world: one granted scratch subtree under the deployment cwd, a
		// file inside it, and an outside sibling. The compiled door grants it
		// with the emitted main's own spelling; the interpreter door grants the
		// same absolute subtree as a declared root — the same world through
		// each tier's own confinement entry point.
		cwd := t.TempDir()
		scratch := filepath.Join(cwd, ".belay-scratch")
		if err := os.MkdirAll(scratch, 0o700); err != nil {
			t.Fatal(err)
		}
		inside := filepath.Join(scratch, "inside.txt")
		if err := os.WriteFile(inside, []byte("parity-inside\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		outsideDir := t.TempDir()
		outside := filepath.Join(outsideDir, "outside.txt")
		if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		dirs := []parityDirective{
			{kind: "read", label: "inside", arg: inside},
			{kind: "read", label: "outside", arg: outside},
		}
		iRep := runParityProbeInterp(t, cwd, []string{scratch}, 0, dirs)
		cRep := runParityProbeCompiled(t, probeBin, cwd, scratchGrantPath, 0, dirs)
		assertParityProbePair(t, iRep, cRep, dirs)
		// §1's fs-sandbox row, pinned explicitly: confine rc=0 on both doors,
		// the inside read ok, the outside read EACCES.
		if iRep.outs["inside"].ok != 1 || iRep.outs["outside"].ok != 0 || iRep.outs["outside"].errno != 13 {
			t.Fatalf("interpreter door did not pin the fs-sandbox row: %s", reportText(iRep))
		}
	})

	t.Run("world/fs-real", func(t *testing.T) {
		// The interpreter door is the reference: SelfConfine with the resolved
		// root — exactly the options the serve door derives from the world's
		// fs_root declaration. The compiled door refuses the build honestly
		// (real-fs worlds are a later chain link, §6): the parity claim here is
		// that the C tier never silently widens — it names the chain position
		// instead of emitting a program whose fs authority would differ.
		data := t.TempDir()
		inside := filepath.Join(data, "inside.txt")
		if err := os.WriteFile(inside, []byte("parity-inside\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "outside.txt")
		if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		dirs := []parityDirective{
			{kind: "read", label: "inside", arg: inside},
			{kind: "read", label: "outside", arg: outside},
		}
		iRep := runParityProbeInterp(t, data, []string{data}, 0, dirs)
		if iRep.rc != 0 || iRep.outs["inside"].ok != 1 || iRep.outs["outside"].ok != 0 {
			t.Fatalf("interpreter fs-real reference did not hold: %s", reportText(iRep))
		}
		_, emitErr := emitRouteOnly(t, parityFSRealProgram)
		if emitErr == nil {
			t.Fatal("the compiled door emitted an fs-real world; want the honest E_BUILD refusal")
		}
		e, ok := emitErr.(*belayerr.Err)
		if !ok {
			t.Fatalf("emit error = %T %v, want *belayerr.Err", emitErr, emitErr)
		}
		if e.Code != belayerr.EBuild {
			t.Fatalf("code = %s, want %s", e.Code, belayerr.EBuild)
		}
		if !strings.Contains(e.Msg, "real-fs worlds are a later chain link") {
			t.Fatalf("refusal %q does not name the chain position", e.Msg)
		}
	})

	t.Run("world/scratch", func(t *testing.T) {
		// C-P2-2's fix, re-pinned as a parity cell: the scoped subtree is a
		// real scratch (write + read-back) and the deployment cwd itself is NOT
		// granted. The subtree pre-exists here (the on-demand creation is
		// TestSelfConfineScratchGrantScoped's pin; the interpreter's root grant
		// needs an existing directory), so the cell pins usability, not creation.
		cwd := t.TempDir()
		scratch := filepath.Join(cwd, ".belay-scratch")
		if err := os.MkdirAll(scratch, 0o700); err != nil {
			t.Fatal(err)
		}
		notes := filepath.Join(cwd, "notes.txt")
		if err := os.WriteFile(notes, []byte("notes\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "outside.txt")
		if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		probe := filepath.Join(scratch, "parity_probe.txt")
		dirs := []parityDirective{
			{kind: "write", label: "scratchwrite", arg: probe},
			{kind: "read", label: "cwdnotes", arg: notes},
		}
		iRep := runParityProbeInterp(t, cwd, []string{scratch}, 0, dirs)
		cRep := runParityProbeCompiled(t, probeBin, cwd, scratchGrantPath, 0, dirs)
		assertParityProbePair(t, iRep, cRep, dirs)
		if iRep.outs["scratchwrite"].readback != "parity" || iRep.outs["cwdnotes"].errno != 13 {
			t.Fatalf("scratch world did not pin C-P2-2's shape: %s", reportText(iRep))
		}
	})

	t.Run("world/secrets", func(t *testing.T) {
		// The planted store is never readable after confinement, in either
		// tier. The compiled door runs with the emitted main's scratch grant
		// (created on demand); the interpreter door runs with the route-only
		// world's confinement shape: no roots, no db path. The grant SETS
		// differ by design (the compiled runtime's scratch is its own surface);
		// the parity claim is the outcome: the store and the cwd are denied in
		// both tiers.
		cwd := t.TempDir()
		secrets := filepath.Join(cwd, ".belay-secrets")
		if err := os.WriteFile(secrets, []byte("top-secret\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		notes := filepath.Join(cwd, "notes.txt")
		if err := os.WriteFile(notes, []byte("notes\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "outside.txt")
		if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		dirs := []parityDirective{
			{kind: "read", label: "secrets", arg: secrets},
			{kind: "read", label: "cwdnotes", arg: notes},
			{kind: "read", label: "outside", arg: outside},
		}
		iRep := runParityProbeInterp(t, cwd, nil, 0, dirs)
		cRep := runParityProbeCompiled(t, probeBin, cwd, scratchGrantPath, 0, dirs)
		assertParityProbePair(t, iRep, cRep, dirs)
		for _, label := range []string{"secrets", "cwdnotes", "outside"} {
			if iRep.outs[label].ok != 0 || iRep.outs[label].errno != 13 {
				t.Fatalf("secrets world: %s was readable after confinement: %s", label, reportText(iRep))
			}
		}
	})

	t.Run("world/network", func(t *testing.T) {
		// C-P2-1's cell, hard-asserted since increment 2: the compiled
		// ruleset mirrors the interpreter's net half (design-c-parity-arc.md
		// §2, option b — the ABI>=4 BIND_TCP pin scoped to the served port,
		// plus the same ABI<4 degradation note), so the granted port binds
		// and the second port is denied in BOTH tiers. Egress is the shared
		// residual: neither tier pins CONNECT_TCP, so it is documented here,
		// never asserted.
		p1, p2 := reserveParityPorts(t)
		dirs := []parityDirective{
			{kind: "bind", label: "granted", arg: strconv.Itoa(p1)},
			{kind: "bind", label: "second", arg: strconv.Itoa(p2)},
		}
		iRep := runParityProbeInterp(t, t.TempDir(), nil, p1, dirs)
		cRep := runParityProbeCompiled(t, probeBin, t.TempDir(), scratchGrantPath, p1, dirs)
		if iRep.outs["granted"].ok != 1 || cRep.outs["granted"].ok != 1 {
			t.Fatalf("the granted port was refused in a door:\ninterpreter: %s\ncompiled: %s",
				iRep.outs["granted"].line("granted"), cRep.outs["granted"].line("granted"))
		}
		// The hard assert. On a full Landlock kernel (the interpreter's
		// clean report: empty note, ABI >= 4) the second bind is kernel-
		// denied in BOTH doors — the pin holds on the compiled tier exactly
		// where the interpreter's does. On ABI 1-3 the pin degrades loudly
		// in both tiers (no net mask handled), the second bind succeeds in
		// both, and the pair diff below still pins the parity.
		if iRep.note == "" {
			if iRep.outs["second"].ok != 0 || cRep.outs["second"].ok != 0 {
				t.Fatalf("on a full Landlock kernel the second bind must be denied in both doors:\ninterpreter: %s\ncompiled: %s",
					iRep.outs["second"].line("second"), cRep.outs["second"].line("second"))
			}
		}
		assertParityProbePair(t, iRep, cRep, dirs)
	})

	t.Run("world/response", func(t *testing.T) {
		// The serve doors: the interpreter's real `belay serve` and the
		// emitted serve binary, driving the same response vocabulary.
		src := writeParityRepo(t, "resp_parity.belay", parityResponseProgram, "--listen")
		interpAddr, interpStderr := startParityInterpServe(t, cli, src)
		csrc, err := emitRouteOnly(t, parityResponseProgram)
		if err != nil {
			t.Fatalf("emit response world: %v", err)
		}
		compiledAddr, compiledStderr := startParityCompiledServe(t, csrc, "parity_resp_serve", t.TempDir())
		interpLog, compiledLog := interpStderr.String(), compiledStderr.String()

		// The announcements: identical listening lines (modulo the kernel port)
		// and, on a full Landlock kernel, no degradation note in either door.
		// When a door DOES degrade (ABI < 4 or no Landlock), increment 2's
		// degradation matrix (§2) pins the parity: both doors must degrade —
		// never just one — and the ABI 1-3 note is the interpreter's own
		// linuxConfinementStatus string, which the compiled tier mirrors
		// byte-for-byte modulo the compiled door's "serve: " line prefix. (The
		// unavailability row's wordings legitimately differ per §2's table;
		// the pin there is the both-degrade shape above.)
		li, lc := parityListeningLine(interpLog), parityListeningLine(compiledLog)
		if li == "" || lc == "" {
			t.Fatalf("a serve door announced no listening line:\ninterpreter:\n%s\ncompiled:\n%s", interpLog, compiledLog)
		}
		// The lines are identical modulo the kernel-chosen port: normalize the
		// port so the announcement shape (not the ephemeral number) is pinned.
		if normalizeParityListening(li) != normalizeParityListening(lc) {
			t.Fatalf("the serve doors announced different listening lines:\ninterpreter: %s\ncompiled:    %s", li, lc)
		}
		if di, dc := parityDegradationNote(interpLog), parityDegradationNote(compiledLog); (di == "") != (dc == "") {
			t.Fatalf("exactly one door announced a confinement degradation:\ninterpreter: %q\ncompiled:   %q", di, dc)
		} else if di != "" && strings.Contains(strings.TrimPrefix(di, "serve: "), "bindable-port pin") {
			if icore, ccore := strings.TrimPrefix(di, "serve: "), strings.TrimPrefix(dc, "serve: "); icore != ccore {
				t.Fatalf("the ABI<4 degradation notes diverged (the compiled tier must mirror the interpreter's linuxConfinementStatus line):\ninterpreter: %q\ncompiled:   %q", icore, ccore)
			}
		}

		// runRespCell drives the SAME request through both doors and diffs the
		// canonicalized wire. known != "" marks a red cell: the divergence is
		// the skip's evidence, and the diff below it becomes the hard assert
		// when the owning increment deletes the skip.
		runRespCell := func(t *testing.T, path, known string) {
			t.Helper()
			rawI := parityExchange(t, interpAddr, parityRequest(path, ""))
			rawC := parityExchange(t, compiledAddr, parityRequest(path, ""))
			wi, wc := parityCanonicalWire(rawI), parityCanonicalWire(rawC)
			if wi == wc {
				return
			}
			if known != "" {
				t.Skipf("%s\n--- interpreter ---\n%s\n--- compiled ---\n%s", known, wi, wc)
			}
			t.Fatalf("%s: canonical wire diverged\n--- interpreter ---\n%s\n--- compiled ---\n%s", path, wi, wc)
		}

		// The green cells: the vocabulary the two tiers already agree on.
		for _, cell := range []struct{ label, path string }{
			{"reply-ok", "/reply"},
			{"reply-conflict", "/conflict"},
			{"result-err", "/result-err"},
			{"unknown-route", "/missing"},
		} {
			t.Run(cell.label, func(t *testing.T) {
				runRespCell(t, cell.path, "")
			})
		}

		// reply-no-content, result-ok, reply-created, and both Hx cells
		// hard-assert since increments 3a and 3b: the renderer gates its
		// trailing newline on the body (a 204 carries no body bytes, RFC
		// 9110); the dispatcher renders the mapping's plain-Result shape as
		// text/plain canonical Render (writeRouteResult's jsonBody rule, the
		// compiled tier's one copy); the emitted enumConstruction lowers the
		// named-argument and multi-payload spellings (enum_construction_test.go
		// pins the lowering), so Reply.created carries its Location and the
		// mapper answers 201 + Location; and the runtime's Hx branch
		// (mapHxEnum's compiled twin) serves text/html fragments with the
		// validated HX-* channel, the control-byte refusal as the coarse 500,
		// and the empty-fragment fallthrough to the plain-200 nil shape —
		// byte-identical on the canonical wire. No skips remain.
		t.Run("reply-no-content", func(t *testing.T) {
			runRespCell(t, "/no-content", "")
		})
		t.Run("result-ok", func(t *testing.T) {
			runRespCell(t, "/result", "")
		})
		t.Run("reply-created", func(t *testing.T) {
			runRespCell(t, "/created", "")
		})
		t.Run("hx-fragment", func(t *testing.T) {
			runRespCell(t, "/hx", "")
		})
		t.Run("hx-headers", func(t *testing.T) {
			runRespCell(t, "/hx-headers", "")
		})
		t.Run("hx-empty", func(t *testing.T) {
			runRespCell(t, "/hx-empty", "")
		})

		// The body-binder arc, increment 2: the WRITE path through both
		// doors. Each cell drives the SAME POST through both doors and diffs
		// the canonicalized wire (§5's request cells; the exact 415/413/400
		// table is design-body-binder-catchup.md §1). The bind-fault cells
		// additionally pin the operator-log lines BOTH doors print — the
		// interp's run() shape (E_RUNTIME + the bodyFieldErr message) and the
		// adapter decoder's one-liner — so the compiled dispatcher's
		// body_refuse mirrors them byte for byte. Cells whose decode text is
		// encoding/json's own (the genuinely malformed body) or whose refusal
		// is the recorded duplicate-UNdeclared-keys corner pin the wire only:
		// the status and error literal are identical, the operator-log wording
		// is door-local by the recorded disposition.
		runPostCell := func(t *testing.T, path, body, contentType string) {
			t.Helper()
			rawI := parityExchange(t, interpAddr, parityPostRequest(path, body, contentType))
			rawC := parityExchange(t, compiledAddr, parityPostRequest(path, body, contentType))
			wi, wc := parityCanonicalWire(rawI), parityCanonicalWire(rawC)
			if wi != wc {
				t.Fatalf("%s: canonical wire diverged\n--- interpreter ---\n%s\n--- compiled ---\n%s", path, wi, wc)
			}
		}
		waitParityLog := func(t *testing.T, buf *parityBuffer, door string, want ...string) {
			t.Helper()
			waitForParityText(t, buf, want, 5*time.Second, door+" operator log")
		}
		claimHappy := `{"name":"ada","value":7,"tags":["a"]}`

		t.Run("body-happy", func(t *testing.T) {
			// §5.1: the typed binding. The bound Int renders as JSON with the
			// derived application/json Content-Type (writeRouteResult's
			// jsonBody rule).
			runPostCell(t, "/claims", claimHappy, "application/json")
		})
		t.Run("body-happy-absent-content-type", func(t *testing.T) {
			// An ABSENT Content-Type header is treated as JSON (many clients
			// omit it) — the ratified rule's first clause.
			runPostCell(t, "/claims", claimHappy, "")
		})
		t.Run("body-happy-content-type-params", func(t *testing.T) {
			// `; charset=...` parameters strip before the media-type compare.
			runPostCell(t, "/claims", claimHappy, "application/json; charset=utf-8")
		})
		t.Run("body-taint-fragment", func(t *testing.T) {
			// §5.3: the taint pipeline end to end — the tainted JSON field
			// flows through `.html()` into Hx.fragment and comes out escaped
			// as text/html, byte-identically on the compiled tier (the arc's
			// "it ships" proof; the static-discharge decision §1 pinned).
			runPostCell(t, "/note", `{"text":"a<b>&c>d"}`, "application/json")
		})
		t.Run("body-ct-plain", func(t *testing.T) {
			// §5.2: an explicit non-JSON Content-Type is 415
			// UnsupportedMediaType, never guessed.
			runPostCell(t, "/claims", claimHappy, "text/plain")
		})
		t.Run("body-malformed", func(t *testing.T) {
			// The decode refuses before binding: 400 BadRequest.json on the
			// wire. The decode one-liner is encoding/json's own text on the
			// interp door and the directed parser's on the compiled door —
			// the recorded operator-log-local corner, wire-identical.
			runPostCell(t, "/claims", `{"name":"ada","value":`, "application/json")
		})
		t.Run("body-unknown-field", func(t *testing.T) {
			// Fail-closed unknown key, named by path in both doors' logs.
			runPostCell(t, "/claims", `{"name":"ada","value":7,"tags":["a"],"junk":1}`, "application/json")
			want := []string{
				"belay serve: POST /claims: E_RUNTIME",
				"belay serve: route `POST /claims` JSON body field `junk` is not a declared body field",
			}
			waitParityLog(t, interpStderr, "interpreter", want...)
			waitParityLog(t, compiledStderr, "compiled", want...)
		})
		t.Run("body-missing-field", func(t *testing.T) {
			runPostCell(t, "/claims", `{"name":"ada","tags":["a"]}`, "application/json")
			want := []string{
				"belay serve: POST /claims: E_RUNTIME",
				"belay serve: route `POST /claims` JSON body field `value` is required; the JSON object is missing it",
			}
			waitParityLog(t, interpStderr, "interpreter", want...)
			waitParityLog(t, compiledStderr, "compiled", want...)
		})
		t.Run("body-mistyped-int", func(t *testing.T) {
			runPostCell(t, "/claims", `{"name":"ada","value":"x","tags":["a"]}`, "application/json")
			want := []string{
				"belay serve: POST /claims: E_RUNTIME",
				"belay serve: route `POST /claims` JSON body field `value` must be a JSON integer",
			}
			waitParityLog(t, interpStderr, "interpreter", want...)
			waitParityLog(t, compiledStderr, "compiled", want...)
		})
		t.Run("body-fractional-int", func(t *testing.T) {
			// The fractional Int is refused, never truncated, with the raw
			// number quoted exactly as strconv.Quote quotes it.
			runPostCell(t, "/claims", `{"name":"ada","value":1.5,"tags":["a"]}`, "application/json")
			want := []string{
				"belay serve: POST /claims: E_RUNTIME",
				"belay serve: route `POST /claims` JSON body field `value` is not a 64-bit integer: \"1.5\"",
			}
			waitParityLog(t, interpStderr, "interpreter", want...)
			waitParityLog(t, compiledStderr, "compiled", want...)
		})
		t.Run("body-null-field", func(t *testing.T) {
			runPostCell(t, "/claims", `{"name":null,"value":7,"tags":["a"]}`, "application/json")
			want := []string{
				"belay serve: POST /claims: E_RUNTIME",
				"belay serve: route `POST /claims` JSON body field `name` may not be null; every declared field is required",
			}
			waitParityLog(t, interpStderr, "interpreter", want...)
			waitParityLog(t, compiledStderr, "compiled", want...)
		})
		t.Run("body-duplicate-declared-key", func(t *testing.T) {
			// A duplicate DECLARED key is a decode-level refusal whose text
			// matches the adapter decoder's — pinned on both doors.
			runPostCell(t, "/claims", `{"name":"ada","value":7,"value":8,"tags":["a"]}`, "application/json")
			want := []string{
				"belay serve: POST /claims: malformed: duplicate object key value",
			}
			waitParityLog(t, interpStderr, "interpreter", want...)
			waitParityLog(t, compiledStderr, "compiled", want...)
		})
		t.Run("body-duplicate-unknown-key-corner", func(t *testing.T) {
			// The RECORDED CORNER: two duplicate keys that are both
			// undeclared. The interp's decoder refuses the duplicate
			// (decode-level); the directed parser refuses the unknown key at
			// its first occurrence (bind-level). The wire is the same 400
			// BadRequest.json; the operator-log wording is door-local by the
			// recorded disposition (design-body-binder-catchup.md, the
			// recorded corners; docs/agent/blocks/backend.md). Wire-only pin.
			runPostCell(t, "/claims", `{"name":"ada","value":7,"tags":["a"],"junk":1,"junk":2}`, "application/json")
		})
		t.Run("body-depth-overflow", func(t *testing.T) {
			// The ninth nested container under an unknown key is refused by
			// the decode's depth cap; the adapter decoder's text matches.
			deep := `{"name":"ada","value":7,"tags":["a"],"junk":` +
				strings.Repeat("[", 9) + "1" + strings.Repeat("]", 9) + `}`
			runPostCell(t, "/claims", deep, "application/json")
			want := []string{
				"belay serve: POST /claims: depth: array nesting exceeds 8",
			}
			waitParityLog(t, interpStderr, "interpreter", want...)
			waitParityLog(t, compiledStderr, "compiled", want...)
		})
		t.Run("body-oversized", func(t *testing.T) {
			// §6.4: an oversized body (>1 MiB) is refused by the interp's
			// MaxBytesReader and by the compiled HTTP parse layer
			// (BEL_HTTP_MAX_BODY) with the same 413 PayloadTooLarge. The
			// exchange is tolerant: either door may answer and close before
			// the client has written every byte.
			oversized := `{"name":"` + strings.Repeat("x", 1<<20+64) + `","value":1,"tags":[]}`
			rawI := parityExchangeTolerant(t, interpAddr, parityPostRequest("/claims", oversized, "application/json"))
			rawC := parityExchangeTolerant(t, compiledAddr, parityPostRequest("/claims", oversized, "application/json"))
			wi, wc := parityCanonicalWire(rawI), parityCanonicalWire(rawC)
			if wi != wc {
				t.Fatalf("oversized body: canonical wire diverged\n--- interpreter ---\n%s\n--- compiled ---\n%s", wi, wc)
			}
			if !strings.Contains(wi, "HTTP/1.1 413 ") || !strings.Contains(wi, `"error":"PayloadTooLarge"`) {
				t.Fatalf("the oversized body is not the 413 PayloadTooLarge shape:\n%s", wi)
			}
		})
	})
}
