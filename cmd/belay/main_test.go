package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
	"github.com/belay-lang/belay/tracepin"
)

// runCLI invokes the real driver with captured streams.
func runCLI(t *testing.T, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(args, strings.NewReader(stdin), &out, &errOut)
	return code, out.String(), errOut.String()
}

func fixture(name string) string {
	return filepath.Join("..", "..", "testdata", name)
}

// oneSourceFile reads path into the one-source project list the serve loader
// now takes. Tests that load a program directly use it to keep the call site a
// project, exactly like the door.
func oneSourceFile(path string) []check.Source {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return []check.Source{{Name: path, Src: src}}
}

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	src := withModuleHeader(name, content)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	writePinSidecar(t, path, src)
	return path
}

// writePinSidecar materializes a covering record for every declared pin in a
// written fixture. TP-2 compares the replay, so the sidecar's digests must be
// real: this replays one zero-payload event per declared arm through the
// interpreter and writes the resulting record. A test that replays its own
// trace calls writeEventsFor to regenerate the record from that exact trace.
func writePinSidecar(t *testing.T, sourcePath, src string) {
	t.Helper()
	// Most fixtures are not runloops; do not parse or touch the filesystem for
	// a source that cannot declare a pin.
	if !strings.Contains(src, `pin "`) {
		return
	}
	f, err := syntax.Parse(filepath.Base(sourcePath), []byte(src))
	if err != nil {
		return
	}
	enums := make(map[string]*syntax.EnumDecl)
	for _, d := range f.Decls {
		if e, ok := d.(*syntax.EnumDecl); ok && e != nil {
			enums[e.Name] = e
		}
	}
	project := check.LoadProjectWithOptions(
		[]check.Source{{Name: filepath.Base(sourcePath), Src: []byte(src)}},
		check.ProjectOptions{GeneratingPin: true, AuditAnchor: sourcePath},
	)
	if errs := project.AllErrors(); len(errs) > 0 {
		t.Fatalf("pin fixture %s does not check: %v", sourcePath, errs)
	}
	prog, lerr := interp.LoadProgram(project.Program)
	if lerr != nil {
		t.Fatalf("load pin fixture %s: %v", sourcePath, lerr)
	}
	for _, d := range f.Decls {
		rlDecl, ok := d.(*syntax.RunloopDecl)
		if !ok || rlDecl == nil || rlDecl.Pin == "" {
			continue
		}
		var rl *interp.RunloopInfo
		for _, candidate := range prog.Runloops {
			if candidate.Name == rlDecl.Name {
				rl = candidate
				break
			}
		}
		if rl == nil {
			t.Fatalf("pin fixture %s: loop %s did not lower", sourcePath, rlDecl.Name)
		}
		enum := enums[rlDecl.Inbox.Name]
		events := make([]interp.RawLoopEvent, 0, len(rlDecl.Arms))
		for _, arm := range rlDecl.Arms {
			variant := arm.Variant
			if j := strings.LastIndex(variant, "."); j >= 0 {
				variant = variant[j+1:]
			}
			fields := map[string]any{}
			if enum != nil {
				for _, c := range enum.Cases {
					if c.Name != variant {
						continue
					}
					for _, p := range c.CaseParams() {
						fields[p.Name] = zeroPayload(p.Type)
					}
				}
			}
			events = append(events, interp.RawLoopEvent{Variant: variant, Fields: fields})
		}
		in := interp.New(prog, interp.NewGym(1, io.Discard), interp.Options{})
		out, rerr := in.RunLoop(prog, rl, events)
		if rerr != nil {
			t.Fatalf("replay pin fixture %s loop %s: %v", sourcePath, rlDecl.Name, rerr)
		}
		if len(out.States) != len(events) {
			t.Fatalf("pin fixture %s loop %s: %d states for %d events", sourcePath, rlDecl.Name, len(out.States), len(events))
		}
		recordEvents := make([]tracepin.Event, len(events))
		for i := range events {
			recordEvents[i] = tracepin.Event{
				Index:   i,
				Variant: events[i].Variant,
				Fields:  events[i].Fields,
				State:   tracepin.StateDigest(interp.Render(out.States[i])),
			}
		}
		final := tracepin.StateDigest(interp.Render(out.State))
		data, encErr := tracepin.Encode(recordEvents, final)
		if encErr != nil {
			t.Fatalf("encode pin fixture %s loop %s: %v", sourcePath, rlDecl.Name, encErr)
		}
		record := filepath.Join(filepath.Dir(sourcePath), filepath.FromSlash(rlDecl.Pin))
		if err := os.WriteFile(record, data, 0o644); err != nil {
			t.Fatalf("write pin fixture %s: %v", record, err)
		}
	}
}

// zeroPayload is the minimal JSON shape bindEventPayload accepts for one
// declared payload type. The test fixtures use Int payloads; the other Base
// scalars are covered so a fixture that grows a field stays green.
func zeroPayload(t *syntax.Type) any {
	if t == nil {
		return nil
	}
	if t.Kind == syntax.TypeName {
		switch t.Name {
		case "Int", "Float":
			return 0
		case "Bool":
			return false
		case "String", "Time", "Timestamp", "Duration", "Url", "Bytes", "Json":
			return ""
		case "Unit":
			return nil
		case "Tainted":
			if len(t.Args) > 0 {
				return zeroPayload(t.Args[0])
			}
		case "List":
			return []any{}
		}
	}
	return nil
}

// writeEventsFor writes a JSONL trace and regenerates the fixture's pin record
// from that exact trace, so TP-2's replay compare has the real digests. The
// pin verb (not a placeholder) is the one writer.
func writeEventsFor(t *testing.T, sourcePath, content string) string {
	t.Helper()
	events := writeEvents(t, content)
	if code, _, stderr := runCLI(t, "", "pin", "--update", "--events", events, sourcePath); code != 0 {
		t.Fatalf("regenerate pin from %s: exit %d (stderr %q)", events, code, stderr)
	}
	return events
}

// writeRepoProgram lays out a fake repository (a `.git` marker at the root and
// a human-owned `.belay-policy` there) with the program in src/. The policy
// lives ABOVE the source, which is the only human-owned location; grants are
// the `grant <flag>` lines to pre-authorize. It returns the program path.
func writeRepoProgram(t *testing.T, name, content string, grants ...string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	var policy strings.Builder
	policy.WriteString("# .belay-policy — human-owned (test fixture)\n")
	for _, grant := range grants {
		if strings.HasPrefix(grant, "argon_max_mib") {
			policy.WriteString(grant + "\n")
			continue
		}
		policy.WriteString("grant " + grant + "\n")
	}
	if err := os.WriteFile(filepath.Join(root, ".belay-policy"), []byte(policy.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "src")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content = withModuleHeader(name, content)
	name = programDisplayName(name, content)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	writePinSidecar(t, path, content)
	return path
}

// policyPathFor returns the canonical .belay-policy path above a program
// written by writeRepoProgram.
func policyPathFor(program string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(program)), ".belay-policy")
}

func decodeSummary(t *testing.T, line string) summary {
	t.Helper()
	var s summary
	if err := json.Unmarshal([]byte(line), &s); err != nil {
		t.Fatalf("decode summary %q: %v", line, err)
	}
	return s
}

func decodeErrList(t *testing.T, stream string) belayerr.List {
	t.Helper()
	var list belayerr.List
	if err := json.Unmarshal([]byte(stream), &list); err != nil {
		t.Fatalf("decode diagnostics %q: %v", stream, err)
	}
	return list
}

func TestRunHelp(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "help")
	if code != 0 {
		t.Errorf("exit = %d, want 0", code)
	}
	if !strings.Contains(stdout, "Usage:") {
		t.Errorf("stdout = %q, want usage", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestRunNoArguments(t *testing.T) {
	code, _, stderr := runCLI(t, "")
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if !strings.Contains(stderr, "Usage:") {
		t.Errorf("stderr = %q, want usage", stderr)
	}
}

func TestRunUnknownCommand(t *testing.T) {
	code, _, stderr := runCLI(t, "", "frobnicate")
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if !strings.Contains(stderr, "unknown command") {
		t.Errorf("stderr = %q, want unknown command", stderr)
	}
}

func TestRunFmtStdin(t *testing.T) {
	in := "fn f() -> T\n    ensures z()\n    requires b()\n{}\n"
	code, stdout, stderr := runCLI(t, in, "fmt", "-")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	want := "fn f() -> T\n  requires b()\n  ensures z()\n{}\n"
	if stdout != want {
		t.Fatalf("stdout = %q, want %q", stdout, want)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestRunFmtFileToStdout(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "fmt", fixture("report.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	src, err := os.ReadFile(fixture("report.belay"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := belayfmt.FormatSource(fixture("report.belay"), src)
	if err != nil {
		t.Fatal(err)
	}
	if stdout != string(want) {
		t.Fatalf("stdout does not match canonical form:\n%s", stdout)
	}
}

func TestRunFmtWriteInPlaceAndIdempotent(t *testing.T) {
	src, err := os.ReadFile(fixture("report.belay"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := belayfmt.FormatSource(fixture("report.belay"), src)
	if err != nil {
		t.Fatal(err)
	}

	path := writeTemp(t, "report.belay", string(src))
	if code, stdout, stderr := runCLI(t, "", "fmt", "-w", path); code != 0 {
		t.Fatalf("fmt -w exit = %d (stdout %q stderr %q)", code, stdout, stderr)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("in-place result mismatch:\n%s", got)
	}

	// A second pass must be a no-op: fmt is a fixed point.
	if code, _, stderr := runCLI(t, "", "fmt", "-w", path); code != 0 {
		t.Fatalf("second fmt -w exit = %d (stderr %q)", code, stderr)
	}
	again, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, want) {
		t.Fatalf("second fmt -w changed the file:\n%s", again)
	}
}

func TestRunFmtParseErrorIsJSON(t *testing.T) {
	code, stdout, stderr := runCLI(t, "fn", "fmt", "-")
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	var e belayerr.Err
	if err := json.Unmarshal([]byte(stderr), &e); err != nil {
		t.Fatalf("stderr is not a JSON diagnostic: %v\n%s", err, stderr)
	}
	if e.Code != belayerr.EParse {
		t.Errorf("code = %s, want %s", e.Code, belayerr.EParse)
	}
}

func TestRunFmtMissingFile(t *testing.T) {
	code, _, stderr := runCLI(t, "", "fmt", filepath.Join(t.TempDir(), "nope.belay"))
	if code != 1 {
		t.Errorf("exit = %d, want 1", code)
	}
	if !strings.Contains(stderr, "no such file") {
		t.Errorf("stderr = %q, want I/O failure", stderr)
	}
}

func TestRunFmtWriteRequiresFile(t *testing.T) {
	code, _, stderr := runCLI(t, "fn f() -> T {}", "fmt", "-w")
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if !strings.Contains(stderr, "-w requires") {
		t.Errorf("stderr = %q, want -w usage error", stderr)
	}
}

func TestRunParseSummary(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "parse", fixture("report.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 1 {
		t.Fatalf("stdout = %q, want one summary line", stdout)
	}
	s := decodeSummary(t, lines[0])
	if !s.OK || s.Decls != 5 {
		t.Errorf("summary = %#v, want ok with 5 decls", s)
	}
	if s.File != fixture("report.belay") {
		t.Errorf("file = %q", s.File)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestRunParseStdin(t *testing.T) {
	code, stdout, stderr := runCLI(t, "fn f() -> T {}\n", "parse", "-")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	s := decodeSummary(t, strings.TrimSpace(stdout))
	if s.File != "<stdin>" || s.Decls != 1 || !s.OK {
		t.Errorf("summary = %#v", s)
	}
}

func TestRunParseError(t *testing.T) {
	path := writeTemp(t, "bad.belay", "fn")
	code, stdout, stderr := runCLI(t, "", "parse", path)
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	var e belayerr.Err
	if err := json.Unmarshal([]byte(stderr), &e); err != nil {
		t.Fatalf("stderr is not a JSON diagnostic: %v\n%s", err, stderr)
	}
	if e.Code != belayerr.EParse {
		t.Errorf("code = %s, want %s", e.Code, belayerr.EParse)
	}
}

func TestRunParseAggregatesMultipleFiles(t *testing.T) {
	bad := writeTemp(t, "bad.belay", "fn")
	code, stdout, stderr := runCLI(t, "", "parse", fixture("verbs.belay"), bad)
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	s := decodeSummary(t, strings.TrimSpace(stdout))
	if s.File != fixture("verbs.belay") || s.Decls != 3 || !s.OK {
		t.Errorf("summary = %#v", s)
	}
	if !strings.Contains(stderr, "E_PARSE") {
		t.Errorf("stderr = %q, want a parse diagnostic", stderr)
	}
}

func TestRunCheckOK(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "check", fixture("report.belay"), fixture("verbs.belay"), fixture("laws.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 3 {
		t.Fatalf("stdout = %q, want three summary lines", stdout)
	}
	for _, line := range lines {
		if s := decodeSummary(t, line); !s.OK {
			t.Errorf("summary not ok: %#v", s)
		}
	}
}

func TestRunCheckCollision(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "check", fixture("collision.belay"))
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want no summary for a failing file", stdout)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 {
		t.Fatalf("diagnostics = %d, want 1: %s", len(list), stderr)
	}
	e := list[0]
	if e.Code != belayerr.ECollision {
		t.Errorf("code = %s, want %s", e.Code, belayerr.ECollision)
	}
	if e.Line != 11 || e.Col != 1 {
		t.Errorf("position = %d:%d, want 11:1", e.Line, e.Col)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{"as name", "first declared at 6:1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
}

func TestRunCheckAggregatesErrors(t *testing.T) {
	// The construct sorts the merged source set canonically, so this
	// unordered fixture trio now registers `collision.belay` before
	// `report.belay`: the two files genuinely share `role Student` and
	// `fn student_report` in one project namespace, and the canonical
	// (second) declaration is `report.belay`'s. Aggregation still holds —
	// failing files never suppress a passing file's summary — with
	// `verbs.belay` as the one clean file.
	code, stdout, stderr := runCLI(t, "", "check", fixture("report.belay"), fixture("verbs.belay"), fixture("collision.belay"))
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 1 {
		t.Fatalf("stdout = %q, want one passing summary", stdout)
	}
	s := decodeSummary(t, lines[0])
	if !s.OK || s.File != fixture("verbs.belay") {
		t.Errorf("passing summary = %#v, want the clean verbs.belay", s)
	}
	if !strings.Contains(stderr, "E_COLLISION") {
		t.Errorf("stderr = %q, want a collision diagnostic", stderr)
	}
	if !strings.Contains(stderr, "collision.belay:2:1") {
		t.Errorf("stderr = %q, want the canonical first declaration to own the role", stderr)
	}
	if got := strings.Count(stderr, "\"code\":\"E_COLLISION\""); got != 3 {
		t.Errorf("E_COLLISION count = %d, want 3 (one route-local, two cross-file): %s", got, stderr)
	}
}

func TestRunCheckStdin(t *testing.T) {
	code, stdout, stderr := runCLI(t, withModuleHeader("stdin.belay", "scope S(id: I)\n"), "check", "-")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	s := decodeSummary(t, strings.TrimSpace(stdout))
	if s.File != "<stdin>" || s.Decls != 1 || !s.OK {
		t.Errorf("summary = %#v", s)
	}
}

func TestRunCheckHoles(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "check", fixture("holes.belay"))
	if code != 2 {
		t.Errorf("exit = %d, want 2 (holes are incomplete)", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want no summary for an incomplete file", stdout)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 2 {
		t.Fatalf("diagnostics = %d, want 2: %s", len(list), stderr)
	}
	for i, e := range list {
		if e.Code != belayerr.EHole {
			t.Errorf("diagnostic %d code = %s, want %s", i, e.Code, belayerr.EHole)
		}
	}
	if list[0].Line != 9 || list[0].Col != 35 {
		t.Errorf("call-argument hole at %d:%d, want 10:35", list[0].Line, list[0].Col)
	}
	if list[1].Line != 10 || list[1].Col != 3 {
		t.Errorf("return hole at %d:%d, want 10:3", list[1].Line, list[1].Col)
	}
	if !strings.Contains(list[1].Msg, "Report<Private>") {
		t.Errorf("return hole message missing expected type: %q", list[1].Msg)
	}
	joined := strings.Join(list[1].Hints, "\n")
	if !strings.Contains(joined, "return position") {
		t.Errorf("return hole hints missing the position:\n%s", joined)
	}
	// M18a precise typing: the capability result is `Row`, which cannot
	// produce `Report<Private>`, so the hole excludes it instead of offering
	// the retired opaque `row: Unknown` candidate.
	if strings.Contains(joined, "row:") {
		t.Errorf("return hole hints still offer a capability result:\n%s", joined)
	}
}

func TestRunCheckTypeMismatch(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "check", fixture("type_mismatch.belay"))
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 {
		t.Fatalf("diagnostics = %d, want 1: %s", len(list), stderr)
	}
	e := list[0]
	if e.Code != belayerr.EType {
		t.Errorf("code = %s, want %s", e.Code, belayerr.EType)
	}
	if e.Line != 8 || e.Col != 3 {
		t.Errorf("position = %d:%d, want 8:3", e.Line, e.Col)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{"got `String` at 8:3", "want `Int` at 6:1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
}

func TestRunCheckUnknownSymbol(t *testing.T) {
	path := writeTemp(t, "unknown.belay", `fn f(n: Int) -> Int
{
  nn
}
`)
	code, _, stderr := runCLI(t, "", "check", path)
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 {
		t.Fatalf("diagnostics = %d, want 1: %s", len(list), stderr)
	}
	e := list[0]
	if e.Code != belayerr.EUnmatchedWord {
		t.Errorf("code = %s, want %s", e.Code, belayerr.EUnmatchedWord)
	}
	if e.Line != 4 || e.Col != 3 {
		t.Errorf("position = %d:%d, want 4:3", e.Line, e.Col)
	}
	if !strings.Contains(strings.Join(e.Hints, "\n"), "`n`") {
		t.Errorf("missing did-you-mean hint: %v", e.Hints)
	}
}

// requireZ3CLI skips proof-gate CLI tests when z3 is absent. The gate is a
// subprocess kernel, so its end-to-end behavior needs the binary.
func requireZ3CLI(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("z3"); err != nil {
		t.Skip("z3 not found on PATH; skipping proof-gate CLI test")
	}
}

func TestRunProofOK(t *testing.T) {
	requireZ3CLI(t)
	// proof_ok.belay contains a vacuous law; a vacuous law is not a proof, so
	// the caller must opt in explicitly (M26).
	code, stdout, stderr := runCLI(t, "", "proof", "--allow-vacuous", fixture("proof_ok.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 with --allow-vacuous (stderr %q)", code, stderr)
	}
	for _, want := range []string{"PROVEN", "int_refl", "VACUOUS", "vacuous_route"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

// TestRunProofVacuousExitsNonzero pins M26/Kimi #2: a vacuous law is not
// silently a success. Without --allow-vacuous the proof gate exits 3.
func TestRunProofVacuousExitsNonzero(t *testing.T) {
	requireZ3CLI(t)
	code, stdout, _ := runCLI(t, "", "proof", fixture("proof_ok.belay"))
	if code != 3 {
		t.Fatalf("exit = %d, want 3 for a vacuous law (stdout %q)", code, stdout)
	}
	if !strings.Contains(stdout, "VACUOUS") {
		t.Errorf("stdout missing VACUOUS:\n%s", stdout)
	}
}

func TestRunProofViolationCounterexample(t *testing.T) {
	requireZ3CLI(t)
	code, stdout, stderr := runCLI(t, "", "proof", fixture("proof_violation.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 {
		t.Fatalf("diagnostics = %d, want 1: %s", len(list), stderr)
	}
	e := list[0]
	if e.Code != belayerr.ECounterexample {
		t.Errorf("code = %s, want %s", e.Code, belayerr.ECounterexample)
	}
	if e.Line != 6 || e.Col != 1 {
		t.Errorf("position = %d:%d, want law position 7:1", e.Line, e.Col)
	}
	if !strings.Contains(e.Msg, "nonnegative") {
		t.Errorf("message = %q, want the violated law name", e.Msg)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{"counterexample: n = -1", "violated claim"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
	if !strings.Contains(stdout, "1 violated") {
		t.Errorf("stdout missing violation count:\n%s", stdout)
	}
}

func TestRunProofUnknownExitsThree(t *testing.T) {
	requireZ3CLI(t)
	code, _, stderr := runCLI(t, "", "proof", fixture("proof_unknown.belay"))
	if code != 3 {
		t.Fatalf("exit = %d, want 3 (unknown is distinct from violated)", code)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 {
		t.Fatalf("diagnostics = %d, want 1: %s", len(list), stderr)
	}
	e := list[0]
	if e.Code != belayerr.EUnknown {
		t.Errorf("code = %s, want %s", e.Code, belayerr.EUnknown)
	}
	if e.Line != 7 || e.Col != 1 {
		t.Errorf("position = %d:%d, want law position 7:1", e.Line, e.Col)
	}
	if !strings.Contains(strings.Join(e.Hints, "\n"), "opaque") {
		t.Errorf("hints missing opacity explanation: %v", e.Hints)
	}
}

func TestRunProofCallObligation(t *testing.T) {
	requireZ3CLI(t)
	code, _, stderr := runCLI(t, "", "proof", fixture("proof_calls.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 {
		t.Fatalf("diagnostics = %d, want 1: %s", len(list), stderr)
	}
	e := list[0]
	if e.Code != belayerr.ECounterexample {
		t.Errorf("code = %s, want %s", e.Code, belayerr.ECounterexample)
	}
	if e.Line != 15 || e.Col != 3 {
		t.Errorf("position = %d:%d, want call position 15:3", e.Line, e.Col)
	}
	if !strings.Contains(e.Msg, "smt.le(0, n)") {
		t.Errorf("message = %q, want the substituted requirement", e.Msg)
	}
}

// TestRunProofBitblastDefault pins the knob: `belay proof` retries nonlinear
// UNKNOWNs over BV64 by default, turning both ring identities PROVEN.
func TestRunProofBitblastDefault(t *testing.T) {
	requireZ3CLI(t)
	code, stdout, stderr := runCLI(t, "", "proof", fixture("proof_bitblast_ring.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "2 proven, 0 unknown") {
		t.Errorf("stdout missing the bitblast proof count:\n%s", stdout)
	}
}

// TestRunProofBitblastDisabled pins --bitblast=false: the fast Int path stays
// UNKNOWN and the proof gate exits 3.
func TestRunProofBitblastDisabled(t *testing.T) {
	requireZ3CLI(t)
	code, stdout, stderr := runCLI(t, "", "proof", "--bitblast=false", fixture("proof_bitblast_ring.belay"))
	if code != 3 {
		t.Fatalf("exit = %d, want 3 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "0 proven, 2 unknown") {
		t.Errorf("stdout = %q, want 0 proven / 2 unknown", stdout)
	}
}

// TestRunCheckNeverBitblasts pins the other half of the knob: the fast build
// gate never runs the retry tier, so a wrap-specific law it cannot decide is
// not reported as a violation by `check`.
func TestRunCheckNeverBitblasts(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "check", fixture("proof_bitblast_wrap.belay"))
	if code != 0 {
		t.Fatalf("check exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if strings.Contains(stdout, "VIOLATED") {
		t.Errorf("check must not bitblast; stdout: %s", stdout)
	}
	if stderr != "" {
		t.Errorf("check stderr = %q, want empty", stderr)
	}
}

func TestRunProofVerdictFlag(t *testing.T) {
	requireZ3CLI(t)
	spec := writeTemp(t, "kernel.lean", "-- reserved kernel spec\n")
	code, _, stderr := runCLI(t, "", "proof", "--allow-vacuous", "--verdict", spec, fixture("proof_ok.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 with --allow-vacuous (stderr %q)", code, stderr)
	}
}

func TestRunCheckCallViolation(t *testing.T) {
	requireZ3CLI(t)
	code, stdout, stderr := runCLI(t, "", "check", fixture("proof_calls.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want no summary for a violated obligation", stdout)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.ECounterexample {
		t.Fatalf("diagnostics = %v, want one E_COUNTEREXAMPLE", list)
	}
}

func TestRunCheckCallOK(t *testing.T) {
	requireZ3CLI(t)
	code, _, stderr := runCLI(t, "", "check", fixture("proof_calls_ok.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
}

func TestRunCheckRegistryBadVersion(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "invalid", "registry_bad_version.belay")
	code, _, stderr := runCLI(t, "", "check", path)
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	var e belayerr.Err
	if err := json.Unmarshal([]byte(stderr), &e); err != nil {
		t.Fatalf("stderr is not a JSON diagnostic: %v\n%s", err, stderr)
	}
	if e.Code != belayerr.EParse {
		t.Fatalf("code = %s, want %s", e.Code, belayerr.EParse)
	}
	if !strings.Contains(e.Msg, "vSEMVER") {
		t.Errorf("message = %q, want vSEMVER", e.Msg)
	}
}

func TestRunCheckRegistryUseBeforeDefine(t *testing.T) {
	code, _, stderr := runCLI(t, "", "check", fixture("registry_use_before.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.EParse {
		t.Fatalf("diagnostics = %v, want one E_PARSE", list)
	}
	if list[0].Line != 7 || list[0].Col != 1 {
		t.Errorf("position = %d:%d, want 7:1", list[0].Line, list[0].Col)
	}
}

// projectFixture returns the path of a multi-file fixture.
func projectFixture(name string) string {
	return filepath.Join("..", "..", "testdata", "project", name)
}

func TestRunCheckProjectCrossFileOK(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "check", projectFixture("contracts/callee.belay"), projectFixture("contracts/caller_ok.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 2 {
		t.Fatalf("stdout = %q, want two per-file summaries", stdout)
	}
	for _, line := range lines {
		if s := decodeSummary(t, line); !s.OK {
			t.Errorf("summary not ok: %#v", s)
		}
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestRunCheckProjectMissingCapability(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "check", projectFixture("caps/callee.belay"), projectFixture("caps/caller_miss.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	// The clean callee file still reports ok; the failing caller does not.
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 1 {
		t.Fatalf("stdout = %q, want one summary for the clean callee file", stdout)
	}
	if s := decodeSummary(t, lines[0]); !strings.HasSuffix(s.File, "caps/callee.belay") || !s.OK {
		t.Errorf("summary = %#v, want ok for caps/callee.belay", s)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.ENoCap {
		t.Fatalf("diagnostics = %v, want one E_NO_CAP", list)
	}
	e := list[0]
	if e.Line != 11 || e.Col != 3 {
		t.Errorf("position = %d:%d, want 11:3", e.Line, e.Col)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "did you mean capability `db_capability`?") {
		t.Errorf("hints missing did-you-mean:\n%s", joined)
	}
}

func TestRunCheckProjectGetSafety(t *testing.T) {
	code, _, stderr := runCLI(t, "", "check", projectFixture("get/unsafe.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.EGetSafety {
		t.Fatalf("diagnostics = %v, want one E_GET_SAFETY", list)
	}
	if list[0].Line != 6 || list[0].Col != 1 {
		t.Errorf("position = %d:%d, want 7:1", list[0].Line, list[0].Col)
	}
}

func TestRunCheckProjectCrossFileCollision(t *testing.T) {
	code, _, stderr := runCLI(t, "", "check", projectFixture("collide/a.belay"), projectFixture("collide/b.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.ECollision {
		t.Fatalf("diagnostics = %v, want one E_COLLISION", list)
	}
	joined := strings.Join(list[0].Hints, "\n")
	if !strings.Contains(joined, "a.belay:6:1") || !strings.Contains(joined, "different files") {
		t.Errorf("hints should name both files and positions:\n%s", joined)
	}
}

func TestRunCheckProjectObligationViolation(t *testing.T) {
	requireZ3CLI(t)
	code, _, stderr := runCLI(t, "", "check", projectFixture("contracts/callee.belay"), projectFixture("contracts/caller_bad.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.ECounterexample {
		t.Fatalf("diagnostics = %v, want one E_COUNTEREXAMPLE", list)
	}
	if list[0].Line != 10 || list[0].Col != 3 {
		t.Errorf("position = %d:%d, want cross-file call site 10:3", list[0].Line, list[0].Col)
	}
}

func TestRunProofProjectCrossFileProven(t *testing.T) {
	requireZ3CLI(t)
	code, stdout, stderr := runCLI(t, "", "proof", projectFixture("contracts/callee.belay"), projectFixture("contracts/caller_ok.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	for _, want := range []string{"cross-file obligations:", "PROVEN", "guarded", "proof: 1 proven"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestRunProofProjectCrossFileViolation(t *testing.T) {
	requireZ3CLI(t)
	code, stdout, stderr := runCLI(t, "", "proof", projectFixture("contracts/callee.belay"), projectFixture("contracts/caller_bad.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.ECounterexample {
		t.Fatalf("diagnostics = %v, want one E_COUNTEREXAMPLE", list)
	}
	if list[0].Line != 10 || list[0].Col != 3 {
		t.Errorf("position = %d:%d, want 10:3", list[0].Line, list[0].Col)
	}
	if !strings.Contains(stdout, "cross-file obligations:") {
		t.Errorf("stdout missing cross-file section:\n%s", stdout)
	}
}

func TestRunProofProjectCrossFileUnknown(t *testing.T) {
	requireZ3CLI(t)
	code, stdout, stderr := runCLI(t, "", "proof", projectFixture("contracts/unknown_callee.belay"), projectFixture("contracts/caller_unknown.belay"))
	if code != 3 {
		t.Fatalf("exit = %d, want 3 (unknown is distinct from violated)", code)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.EUnknown {
		t.Fatalf("diagnostics = %v, want one E_UNKNOWN", list)
	}
	if !strings.Contains(stdout, "cross-file obligations:") {
		t.Errorf("stdout missing cross-file section:\n%s", stdout)
	}
}

// TestCheckArithmeticBranchesBody runs `belay check` over the arithmetic +
// branch differential fixture: the extended body fragment must type-check
// cleanly (exit 0), so operators and if/else never masquerade as check errors.
func TestCheckArithmeticBranchesBody(t *testing.T) {
	path := backendFixture("differential", "arithmetic_branches.belay")
	code, stdout, stderr := runCLI(t, "", "check", path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "arithmetic_branches.belay") {
		t.Errorf("stdout missing the checked file:\n%s", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

// TestRunProofOperatorsProvenAndUnknown is the CLI form of the monotone
// invariant on the fast path: one function's requires-backed claim is PROVEN
// while its nonlinear `a * b` claim is UNKNOWN. Exit 3 reports the honest
// unknown; the proven result is still printed and counted. `--bitblast=false`
// pins the M12 behavior, because the M13 default retries the nonlinear claim
// over BV64 and finds a real counterexample.
func TestRunProofOperatorsProvenAndUnknown(t *testing.T) {
	requireZ3CLI(t)
	code, stdout, stderr := runCLI(t, "", "proof", "--bitblast=false", fixture("proof_operators.belay"))
	if code != 3 {
		t.Fatalf("exit = %d, want 3 (unknown is distinct from proven)", code)
	}
	for _, want := range []string{"1 proven", "1 unknown", "PROVEN", "smt.le(0, a)"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 {
		t.Fatalf("diagnostics = %d, want 1: %s", len(list), stderr)
	}
	if list[0].Code != belayerr.EUnknown {
		t.Errorf("code = %s, want %s", list[0].Code, belayerr.EUnknown)
	}
	if !strings.Contains(list[0].Msg, "smt.le(prod, 100)") {
		t.Errorf("unknown diagnostic = %q, want the nonlinear claim", list[0].Msg)
	}
}

// TestRunCheckWorldSelection pins M18b world selection: the same program is
// E_WORLD under the default demo profile and clean under `--world apsis`.
func TestRunCheckWorldSelection(t *testing.T) {
	code, _, stderr := runCLI(t, "", "check", fixture("worlds/net.belay"))
	if code != 2 {
		t.Fatalf("demo check exit = %d, want 2", code)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.EWorld {
		t.Fatalf("diagnostics = %v, want one E_WORLD", list)
	}
	joined := strings.Join(list[0].Hints, "\n")
	if !strings.Contains(list[0].Msg, "NetCapability") || !strings.Contains(list[0].Msg, "demo") {
		t.Errorf("message = %q, want the capability and world named", list[0].Msg)
	}
	if !strings.Contains(joined, "DbCapability") {
		t.Errorf("hints should list the demo capabilities:\n%s", joined)
	}

	code, stdout, stderr := runCLI(t, "", "check", "--world", "apsis", fixture("worlds/net.belay"))
	if code != 0 {
		t.Fatalf("--world apsis exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if s := decodeSummary(t, strings.TrimSpace(stdout)); !s.OK {
		t.Errorf("summary = %#v, want ok", s)
	}
}

// TestRunNonDemoWorldRefused pins that a rootless project world has no
// runtime: `apsis` declares no fs_root, so it stays check-time only (a
// declared-root world does run).
func TestRunNonDemoWorldRefused(t *testing.T) {
	code, _, stderr := runCLI(t, "", "run", "--world", "apsis", fixture("worlds/net.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.EWorld {
		t.Fatalf("diagnostics = %v, want one E_WORLD", list)
	}
	if !strings.Contains(list[0].Msg, "no runtime in the gym") {
		t.Errorf("message = %q", list[0].Msg)
	}
}

// TestRunCapabilityNotInWorld pins the run-time world gate: a capability the
// demo world does not provide is refused before any body runs.
func TestRunCapabilityNotInWorld(t *testing.T) {
	code, _, stderr := runCLI(t, "", "run", fixture("worlds/net.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.EWorld {
		t.Fatalf("diagnostics = %v, want one E_WORLD", list)
	}
	if !strings.Contains(list[0].Msg, "NetCapability") {
		t.Errorf("message = %q, want the capability named", list[0].Msg)
	}
}

// TestRunInterfaceTypedEntry pins that an interface-typed entry parameter binds
// through the demo world's declared tables.
func TestRunInterfaceTypedEntry(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "run", fixture("worlds/dbread_entry.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	// C1-3a: the entry binder mints a Principal receipt before the body runs, so
	// the default output carries the canonical `mint:` line ahead of the result.
	// Both tiers print it (cross-tier parity); the receipt is evidence, not an
	// effect, so the scoped count remains the final line.
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "mint: h=1 role=Student user=s1 school= write=0 exp=0") {
		t.Fatalf("stdout = %q, want the entry mint receipt then the result", stdout)
	}
	// M36b: the student scope sees 4 rows (s1 owns 1-4); the scoped count is
	// the honest result, not a regression from the unscoped 10.
	if lines[1] != "4" {
		t.Errorf("stdout = %q, want the student scoped count 4", stdout)
	}
}

// TestRunCheckReportsContractClaims pins the M22 boundary as refined by M30: a
// DECIDED-VIOLATED contract is a refutation, so `belay check` exits 2 with an
// E_COUNTEREXAMPLE instead of teaching-and-exiting-0. UNPROVEN claims remain
// advisory (see the opaque-unproven tests); only a refutation is fatal.
func TestRunCheckReportsContractClaims(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "redteam", "d02_check_false_claim.belay")
	code, stdout, stderr := runCLI(t, "", "check", path)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (a refuted contract is fatal): stdout %q stderr %q", code, stdout, stderr)
	}
	list := decodeErrList(t, stderr)
	found := false
	for _, e := range list {
		if e.Code == belayerr.ECounterexample && strings.Contains(e.Msg, "is_negative") {
			found = true
		}
	}
	if !found {
		t.Fatalf("diagnostics = %v, want an E_COUNTEREXAMPLE for is_negative", list)
	}
}

// TestRunCheckFieldGuardHint pins the M31 INFO surfacing: a construction-site
// runtime field guard carries the proving-context hint in the check JSON. The
// fixture has no `requires`, so M33 leaves the guard in place.
func TestRunCheckFieldGuardHint(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "check", fixture("types/runtime_check.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	s := decodeSummary(t, strings.TrimSpace(stdout))
	if !s.OK {
		t.Fatalf("summary not ok: %#v", s)
	}
	if len(s.FieldChecks) != 1 {
		t.Fatalf("field checks = %#v, want exactly one", s.FieldChecks)
	}
	hint := s.FieldChecks[0].Hint
	for _, want := range []string{"runtime guard", "`when` branch", "`requires`"} {
		if !strings.Contains(hint, want) {
			t.Errorf("hint missing %q: %q", want, hint)
		}
	}
}

// TestRunCheckCallerRequiresDischargesGuard pins the M33 check surface: the
// open_account fixture's `requires smt.ge(deposit, 0)` proves the field claim,
// so the summary carries no field_checks and no hint.
func TestRunCheckCallerRequiresDischargesGuard(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "check", fixture("types/open_account.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	s := decodeSummary(t, strings.TrimSpace(stdout))
	if len(s.FieldChecks) != 0 {
		t.Fatalf("field checks = %#v, want none (the caller's requires proves the claim)", s.FieldChecks)
	}
}

// obligationsCLISource has one unproven obligation of every kind and no
// diagnostics: an unproven contract claim, an unproven law, and a
// construction-site runtime field guard.
const obligationsCLISource = `type Account {
  owner: String
  balance: Int where balance >= 0
}

law nonnegative:
  for n: Int
  0 <= n

fn unbounded(x: Int, y: Int) -> Int
  requires is_positive(x)
  ensures is_positive(y)
{
  x
}

fn open(owner: String, deposit: Int) -> Account
{
  Account(owner: owner, balance: deposit)
}
`

// obligationsDoc mirrors the artifact's JSON shape without importing check:
// the shape is the contract, so the test pins it literally.
type obligationsDoc struct {
	Obligations []struct {
		Surface string `json:"surface"`
		Kind    string `json:"kind"`
		Claim   string `json:"claim"`
		Reason  string `json:"reason"`
		Decide  string `json:"what_would_decide_it"`
		// M42 grant-request fields.
		RequestID  string `json:"request_id"`
		Capability string `json:"capability"`
		Scope      string `json:"scope"`
	} `json:"obligations"`
}

func decodeObligations(t *testing.T, path string) obligationsDoc {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var doc obligationsDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode %s: %v\n%s", path, err, data)
	}
	return doc
}

// TestRunCheckObligationsArtifact pins the M33 output contract: the flag writes
// a named list of exactly the unproven claims, keyed by surface, while stdout
// and the exit code are unchanged. Without the flag, no artifact appears.
func TestRunCheckObligationsArtifact(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "obligations.belay")
	if err := os.WriteFile(src, []byte(withModuleHeader(src, obligationsCLISource)), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	t.Chdir(dir)

	code, stdout, stderr := runCLI(t, "", "check", src)
	if code != 0 {
		t.Fatalf("exit without flag = %d, want 0 (stderr %q)", code, stderr)
	}
	if !decodeSummary(t, strings.TrimSpace(stdout)).OK {
		t.Fatalf("summary not ok: %q", stdout)
	}
	if _, err := os.Stat("obligations.json"); !os.IsNotExist(err) {
		t.Fatalf("obligations.json exists without the flag: %v", err)
	}

	code, stdout, stderr = runCLI(t, "", "check", "--obligations", src)
	if code != 0 {
		t.Fatalf("exit with flag = %d, want 0 (stderr %q)", code, stderr)
	}
	if !decodeSummary(t, strings.TrimSpace(stdout)).OK {
		t.Fatalf("summary not ok: %q", stdout)
	}

	doc := decodeObligations(t, "obligations.json")
	if len(doc.Obligations) != 3 {
		t.Fatalf("obligations = %#v, want exactly 3", doc.Obligations)
	}
	seen := make(map[string]bool, len(doc.Obligations))
	for _, o := range doc.Obligations {
		if !strings.Contains(o.Surface, "obligations.belay:") {
			t.Errorf("surface = %q, want file:line", o.Surface)
		}
		if o.Claim == "" {
			t.Errorf("obligation %#v has no claim text", o)
		}
		if o.Decide == "" {
			t.Errorf("obligation %#v has no what-would-decide-it line", o)
		}
		seen[o.Kind] = true
	}
	for _, kind := range []string{"contract", "law", "field-claim-guard"} {
		if !seen[kind] {
			t.Errorf("no %q obligation in %#v", kind, doc.Obligations)
		}
	}
}

// TestRunCheckObligationsEmptyShape: a clean file with no claims yields the
// stable empty-array shape, not null, so consumers iterate unconditionally.
func TestRunCheckObligationsEmptyShape(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "clean.belay")
	if err := os.WriteFile(src, []byte(withModuleHeader(src, "fn one() -> Int { 1 }\n")), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	t.Chdir(dir)

	if code, _, stderr := runCLI(t, "", "check", "--obligations", src); code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	data, err := os.ReadFile("obligations.json")
	if err != nil {
		t.Fatalf("read obligations.json: %v", err)
	}
	if !strings.Contains(string(data), `"obligations": []`) {
		t.Fatalf("artifact = %s, want the stable empty-array shape", data)
	}
	if doc := decodeObligations(t, "obligations.json"); doc.Obligations == nil || len(doc.Obligations) != 0 {
		t.Fatalf("obligations = %#v, want an empty slice", doc.Obligations)
	}
}

// TestRunCheckObligationsDoesNotChangeExit: the list is a work list, not a
// verdict. A failing check keeps exit 2 with the flag set.
func TestRunCheckObligationsDoesNotChangeExit(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "bad.belay")
	if err := os.WriteFile(src, []byte("fn bad() -> Int { \"no\" }\n"), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	t.Chdir(dir)

	code, _, stderr := runCLI(t, "", "check", "--obligations", src)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (a type error is still a program error); stderr %q", code, stderr)
	}
	if !strings.Contains(stderr, "E_TYPE") {
		t.Fatalf("stderr = %q, want E_TYPE", stderr)
	}
}

// diagLine is one JSONL record of the optional diagnostic log (M33).
type diagLine struct {
	ID      string        `json:"id"`
	Code    belayerr.Code `json:"code"`
	Surface string        `json:"surface"`
}

func readDiagLines(t *testing.T, path string) []diagLine {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read diag log %s: %v", path, err)
	}
	var out []diagLine
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var rec diagLine
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("decode diag line %q: %v", line, err)
		}
		out = append(out, rec)
	}
	return out
}

// TestRunCheckDiagLog pins the M33 telemetry surface: the flag is off by
// default, appends (never truncates) one {id, code, surface} line per
// diagnostic, and the logged IDs match the stderr stream.
func TestRunCheckDiagLog(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "bad.belay")
	if err := os.WriteFile(src, []byte(`fn bad(x: Int) -> Int {
  let y: String = x
  1
}

fn other() -> Int {
  zzz
}
`), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	t.Chdir(dir)

	// Off by default: no log file is created unless the flag names one.
	if code, _, stderr := runCLI(t, "", "check", src); code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".jsonl") {
			t.Fatalf("diagnostic log written without --diag-log: %s", e.Name())
		}
	}

	logPath := filepath.Join(dir, "diag.jsonl")
	code, _, stderr := runCLI(t, "", "check", "--diag-log", logPath, src)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (the log never changes the verdict); stderr %q", code, stderr)
	}
	errs := decodeErrList(t, stderr)
	if len(errs) == 0 {
		t.Fatalf("stderr had no diagnostics: %q", stderr)
	}
	lines := readDiagLines(t, logPath)
	if len(lines) != len(errs) {
		t.Fatalf("diag lines = %d, want %d (one per diagnostic)", len(lines), len(errs))
	}
	for i, rec := range lines {
		if rec.ID == "" {
			t.Errorf("line %d has no diagnostic id: %#v", i, rec)
		}
		if !strings.HasPrefix(rec.ID, string(rec.Code)+"-") {
			t.Errorf("line %d id = %q, want code prefix %q", i, rec.ID, rec.Code)
		}
		if rec.Code != errs[i].Code {
			t.Errorf("line %d code = %q, want %q (stderr order)", i, rec.Code, errs[i].Code)
		}
		if !strings.Contains(rec.Surface, "bad.belay:") {
			t.Errorf("line %d surface = %q, want file:line", i, rec.Surface)
		}
		if errs[i].ID != rec.ID {
			t.Errorf("stderr id = %q, want the logged id %q", errs[i].ID, rec.ID)
		}
	}

	// Append, never truncate: a second run doubles the file and keeps the
	// earlier records byte-stable.
	if code, _, _ := runCLI(t, "", "check", "--diag-log", logPath, src); code != 2 {
		t.Fatalf("second run exit = %d, want 2", code)
	}
	again := readDiagLines(t, logPath)
	if len(again) != 2*len(lines) {
		t.Fatalf("diag lines after second run = %d, want %d (append)", len(again), 2*len(lines))
	}
	for i := range lines {
		if again[i] != lines[i] {
			t.Errorf("record %d changed on append: %#v -> %#v", i, lines[i], again[i])
		}
	}
}

// withModuleHeader prepends the explicit module header the legacy-removal rule
// requires when a CLI test writes an inline program. Temp files are test
// artifacts, not authored programs; this is the migration boundary.
func withModuleHeader(name, content string) string {
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "module ") {
			return content
		}
	}
	base := strings.TrimSuffix(filepath.Base(name), ".belay")
	if base == "" {
		base = "program"
	}
	base = strings.Map(func(r rune) rune {
		if r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, base)
	switch base {
	case "fn", "all", "as", "when", "for", "in", "let", "if", "else", "module", "use", "type", "route", "law", "scope", "world":
		base += "_mod"
	}
	return "module " + base + " exposing ()\n" + content
}

// programDisplayName returns a parse filename consistent with the program's
// declared module, so the M19 basename rule holds for generated fixtures.
func programDisplayName(name, content string) string {
	for _, line := range strings.Split(content, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "module ") {
			continue
		}
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 {
			return fields[1] + ".belay"
		}
	}
	return name
}

// kata4LawPinSrc is the kata4 shape with the bound function's ensures lines
// stripped: the central law still binds by type, so the proof door reports the
// law under its declaring name and nothing else. Mirrored as a constant so the
// pin is hermetic.
const kata4LawPinSrc = `module kata4 exposing()

law comparison_total:
  for a: Int
  for b: Int
  smt.le(a,b) or smt.le(b,a)

fn bigger (a: Int, b: Int) -> Int
{
  when is_greater_than(a, b) {
    b
  } else {
    b
  }
}

fn main () -> Int
{
  bigger(8,-17)
}
`

// TestProofLawClaimNamePin pins the proof door's report line end to end: the
// law claim is printed under `law comparison_total`, the declaring name, and
// the bound function's name never appears in the output.
func TestProofLawClaimNamePin(t *testing.T) {
	requireZ3CLI(t)
	path := writeTemp(t, "kata4.belay", kata4LawPinSrc)
	code, stdout, stderr := runCLI(t, "", "proof", path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "law comparison_total") {
		t.Errorf("stdout missing the law's declaring name:\n%s", stdout)
	}
	if strings.Contains(stdout, "bigger") {
		t.Errorf("stdout names the bound function; law claims must report as `law comparison_total`:\n%s", stdout)
	}
}

// TestCheckObligationsLawAdvisoryCLI pins the advisory's obligations.json
// projection through the real door: the row carries status "advisory" and the
// exact wording, and the advisory is exit-neutral — the gate stays green.
func TestCheckObligationsLawAdvisoryCLI(t *testing.T) {
	path := writeTemp(t, "kata4.belay", kata4LawPinSrc)
	// The artifact is written next to the working directory, so run from the
	// fixture's temp dir like the other obligations-door tests; nothing lands
	// in the package tree.
	t.Chdir(filepath.Dir(path))
	code, stdout, stderr := runCLI(t, "", "check", "--obligations", path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0: an advisory row is exit-neutral (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, `"status":"advisory"`) {
		t.Errorf("obligations JSON missing the advisory status field:\n%s", stdout)
	}
	want := "law comparison_total binds 1 functions; vocabulary-only — no conformance obligation"
	if !strings.Contains(stdout, want) {
		t.Errorf("obligations JSON missing the exact advisory wording %q:\n%s", want, stdout)
	}
}

// TestBelayTestLawAdvisoryExitUnchanged pins the last exit surface: the
// advisory row is recorded at `belay test` as a non-fatal claim record and the
// exit code stays 0 — an advisory is never a Fail, and the exit depends only
// on the Fail count.
func TestBelayTestLawAdvisoryExitUnchanged(t *testing.T) {
	path := writeTemp(t, "kata4.belay", kata4LawPinSrc)
	code, stdout, stderr := runCLI(t, "", "test", path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0: an advisory row never affects the test gate (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, `"fail":0`) {
		t.Errorf("test output missing the zero-fail count:\n%s", stdout)
	}
	if !strings.Contains(stdout, "vocabulary-only — no conformance obligation") {
		t.Errorf("test records missing the advisory row:\n%s", stdout)
	}
}
