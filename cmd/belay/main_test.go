package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	belayfmt "github.com/belay-lang/belay/fmt"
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

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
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
	code, stdout, stderr := runCLI(t, in, "fmt")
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
	code, stdout, stderr := runCLI(t, "fn", "fmt")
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
	if !s.OK || s.Decls != 3 {
		t.Errorf("summary = %#v, want ok with 3 decls", s)
	}
	if s.File != fixture("report.belay") {
		t.Errorf("file = %q", s.File)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestRunParseStdin(t *testing.T) {
	code, stdout, stderr := runCLI(t, "fn f() -> T {}\n", "parse")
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
	code, stdout, stderr := runCLI(t, "", "check", fixture("report.belay"), fixture("laws.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 2 {
		t.Fatalf("stdout = %q, want two summary lines", stdout)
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
	if e.Line != 10 || e.Col != 1 {
		t.Errorf("position = %d:%d, want 10:1", e.Line, e.Col)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{"as name", "first declared at 5:1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
}

func TestRunCheckAggregatesErrors(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "check", fixture("report.belay"), fixture("collision.belay"))
	if code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
	if s := decodeSummary(t, strings.TrimSpace(stdout)); !s.OK {
		t.Errorf("passing file should still report ok: %#v", s)
	}
	if !strings.Contains(stderr, "E_COLLISION") {
		t.Errorf("stderr = %q, want a collision diagnostic", stderr)
	}
}

func TestRunCheckStdin(t *testing.T) {
	code, stdout, stderr := runCLI(t, "scope S(id: I)\n", "check")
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
	if list[0].Line != 8 || list[0].Col != 28 {
		t.Errorf("call-argument hole at %d:%d, want 8:28", list[0].Line, list[0].Col)
	}
	if list[1].Line != 9 || list[1].Col != 3 {
		t.Errorf("return hole at %d:%d, want 9:3", list[1].Line, list[1].Col)
	}
	if !strings.Contains(list[1].Msg, "Report<Private>") {
		t.Errorf("return hole message missing expected type: %q", list[1].Msg)
	}
	joined := strings.Join(list[1].Hints, "\n")
	for _, want := range []string{"return position", "row: Unknown"} {
		if !strings.Contains(joined, want) {
			t.Errorf("return hole hints missing %q:\n%s", want, joined)
		}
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
	if e.Line != 7 || e.Col != 3 {
		t.Errorf("position = %d:%d, want 7:3", e.Line, e.Col)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{"got `String` at 7:3", "want `Int` at 5:1"} {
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
	if e.Line != 3 || e.Col != 3 {
		t.Errorf("position = %d:%d, want 3:3", e.Line, e.Col)
	}
	if !strings.Contains(strings.Join(e.Hints, "\n"), "`n`") {
		t.Errorf("missing did-you-mean hint: %v", e.Hints)
	}
}
