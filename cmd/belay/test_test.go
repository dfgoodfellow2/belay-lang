package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/check"
)

// decodeTestSummary decodes the one-line JSON that `belay test` writes.
func decodeTestSummary(t *testing.T, out string) testSummary {
	t.Helper()
	var s testSummary
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &s); err != nil {
		t.Fatalf("decode test summary %q: %v", out, err)
	}
	return s
}

// findTestKind returns the first record of the given kind whose name or reason
// contains needle.
func findTestKind(s testSummary, kind testKind, needle string) (testRecord, bool) {
	for _, rec := range s.Tests {
		if rec.Kind == kind && (strings.Contains(rec.Name, needle) || strings.Contains(rec.Reason, needle)) {
			return rec, true
		}
	}
	return testRecord{}, false
}

// findTest returns the first record whose name or reason contains needle.
func findTest(s testSummary, needle string) (testRecord, bool) {
	for _, rec := range s.Tests {
		if strings.Contains(rec.Name, needle) || strings.Contains(rec.Reason, needle) {
			return rec, true
		}
	}
	return testRecord{}, false
}

// TestTestViolatedLawFails is the headline: a law false on a concrete sample
// fails the runner with the counterexample in the reason.
func TestTestViolatedLawFails(t *testing.T) {
	path := writeTemp(t, "nonneg.belay", `law nonnegative:
  for n: Int
  0 <= n
`)
	code, stdout, stderr := runCLI(t, "", "test", path)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stderr %q)", code, stderr)
	}
	sum := decodeTestSummary(t, stdout)
	rec, ok := findTestKind(sum, testLaw, "nonnegative")
	if !ok {
		t.Fatalf("no law record in %s", stdout)
	}
	if rec.Kind != testLaw || rec.Verdict != testFail {
		t.Fatalf("record = %+v, want law fail", rec)
	}
	if !strings.Contains(rec.Reason, "n = -2") {
		t.Fatalf("reason = %q, want the sampled counterexample", rec.Reason)
	}
	if sum.Counts.Fail != 1 {
		t.Fatalf("counts = %+v, want exactly one failure", sum.Counts)
	}
}

// TestTestUnsampleableLawIsHonest pins rule 10 for the sampler boundary: a law
// outside the Int fragment is recorded as unsampleable, never silently passed
// or failed.
func TestTestUnsampleableLawIsHonest(t *testing.T) {
	path := writeTemp(t, "route_law.belay", `law every_route_is_live:
  for r: Route<StudentData>
  live(r)
`)
	code, stdout, stderr := runCLI(t, "", "test", path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	sum := decodeTestSummary(t, stdout)
	rec, ok := findTestKind(sum, testLaw, "every_route_is_live")
	if !ok {
		t.Fatalf("no law record in %s", stdout)
	}
	if rec.Verdict != testUnsampleable {
		t.Fatalf("verdict = %s, want unsampleable", rec.Verdict)
	}
	if !strings.Contains(rec.Reason, "enumerates Int only") {
		t.Fatalf("reason = %q, want the honest domain limit", rec.Reason)
	}
	if sum.Counts.Fail != 0 {
		t.Fatalf("counts = %+v, want no failures", sum.Counts)
	}
}

// TestTestContractClaimFails shows a violated contract claim is a failure even
// when it is not a central law.
func TestTestContractClaimFails(t *testing.T) {
	path := writeTemp(t, "claim.belay", `fn misclassify(n: Int) -> Int
  requires is_positive(n)
  ensures is_negative(n)
{
  n
}
`)
	code, stdout, _ := runCLI(t, "", "test", path)
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	sum := decodeTestSummary(t, stdout)
	rec, ok := findTest(sum, "is_negative")
	if !ok {
		t.Fatalf("no claim record in %s", stdout)
	}
	if rec.Kind != testClaim || rec.Verdict != testFail {
		t.Fatalf("record = %+v, want claim fail", rec)
	}
}

// TestTestCorpusPass runs the committed red-team corpus. Proof expectations
// need z3, so the test skips rather than reporting a false failure on a
// machine without the solver; `belay test` itself stays honest and would fail.
func TestTestCorpusPass(t *testing.T) {
	if !check.NewZ3(time.Second).Available() {
		t.Skip("z3 not on PATH: corpus proof expectations need the proof gate")
	}
	code, stdout, stderr := runCLI(t, "", "test", "--corpus", fixture("redteam"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	sum := decodeTestSummary(t, stdout)
	if sum.Counts.Fail != 0 {
		t.Fatalf("counts = %+v, want no failures\n%s", sum.Counts, stdout)
	}
	if sum.Counts.Total != sum.Counts.Pass+sum.Counts.Fail+sum.Counts.Sampled+sum.Counts.Unproven+sum.Counts.Unsampleable {
		t.Fatalf("counts do not add up: %+v", sum.Counts)
	}
}

// TestTestCorpusMismatchFails builds a one-fixture corpus whose expectation is
// wrong and checks the diff-shaped reason and exit code.
func TestTestCorpusMismatchFails(t *testing.T) {
	dir := t.TempDir()
	src := "fn main(out: Print) -> Unit {\n  out.print(\"ok\")\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "clean.belay"), []byte(withModuleHeader("clean.belay", src)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "clean.belay.expect"), []byte(`{"tool":"check","expect":"E_TAINT"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runCLI(t, "", "test", "--corpus", dir)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stderr %q)", code, stderr)
	}
	sum := decodeTestSummary(t, stdout)
	rec, ok := findTest(sum, "clean.belay")
	if !ok {
		t.Fatalf("no corpus record in %s", stdout)
	}
	if rec.Kind != testCorpus || rec.Verdict != testFail {
		t.Fatalf("record = %+v, want corpus fail", rec)
	}
	if !strings.Contains(rec.Reason, "want E_TAINT, got ok") {
		t.Fatalf("reason = %q, want the expectation diff", rec.Reason)
	}
}

// TestTestMissingExpectationFails: a fixture without a sidecar is an explicit
// failure, not a skipped file.
func TestTestMissingExpectationFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lonely.belay"), []byte(withModuleHeader("lonely.belay", "fn main() -> Int { 1 }\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCLI(t, "", "test", "--corpus", dir)
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	sum := decodeTestSummary(t, stdout)
	rec, ok := findTest(sum, "lonely.belay")
	if !ok || rec.Verdict != testFail {
		t.Fatalf("record = %+v, want a missing-sidecar failure\n%s", rec, stdout)
	}
	if !strings.Contains(rec.Reason, "missing expectation sidecar") {
		t.Fatalf("reason = %q", rec.Reason)
	}
}

// TestTestSeedDeterminism runs the concurrency fixture twice at one seed and
// requires byte-identical JSON; the runner's own reproducibility check also
// requires the fixture's two executions to agree.
func TestTestSeedDeterminism(t *testing.T) {
	dir := t.TempDir()
	src, err := os.ReadFile(fixture(filepath.Join("redteam", "control_concurrent_determinism.belay")))
	if err != nil {
		t.Fatal(err)
	}
	name := "control_concurrent_determinism.belay"
	if err := os.WriteFile(filepath.Join(dir, name), src, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".expect"), []byte(`{"tool":"run","expect":"ok"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	firstCode, firstOut, firstErr := runCLI(t, "", "test", "--seed", "7", "--corpus", dir)
	secondCode, secondOut, secondErr := runCLI(t, "", "test", "--seed", "7", "--corpus", dir)
	if firstCode != 0 || secondCode != 0 {
		t.Fatalf("exits = %d, %d (stderr %q / %q)", firstCode, secondCode, firstErr, secondErr)
	}
	if firstOut != secondOut {
		t.Fatalf("same seed diverged:\nfirst:\n%s\nsecond:\n%s", firstOut, secondOut)
	}
}

// TestTestCorpusExpectations verifies every committed sidecar against actual
// behavior. With BELAY_UPDATE_EXPECT=1 it is the generation pass: it preserves
// each sidecar's chosen tool AND optional world, and rewrites only its expected
// verdict, so the content stays human-chosen and the verdict stays
// content-anchored. Preserving `world` matters: dropping it would silently run
// a project-world fixture against `demo` and turn its expectation into E_WORLD.
func TestTestCorpusExpectations(t *testing.T) {
	if os.Getenv("BELAY_UPDATE_EXPECT") == "" {
		t.Skip("set BELAY_UPDATE_EXPECT=1 to regenerate corpus expectations")
	}
	if !check.NewZ3(time.Second).Available() {
		t.Skip("z3 not on PATH: cannot generate proof expectations")
	}
	dir := fixture("redteam")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".belay") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		sidecar := path + ".expect"
		exp := corpusExpectation{Tool: "check"}
		if data, err := os.ReadFile(sidecar); err == nil {
			if err := json.Unmarshal(data, &exp); err != nil {
				t.Fatalf("decode %s: %v", sidecar, err)
			}
		}
		actual, _, _, _, ok := runCorpusTool(exp.Tool, []string{path}, defaultTestSeed, exp.World, exp.Args)
		if !ok {
			t.Fatalf("%s: unknown tool %q", sidecar, exp.Tool)
		}
		if actual != "ok" && !strings.HasPrefix(actual, "E_") {
			t.Fatalf("%s: actual outcome %q is not a diagnostic code", sidecar, actual)
		}
		out := corpusExpectation{Tool: exp.Tool, Expect: actual, World: exp.World, Args: exp.Args}
		data, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sidecar, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestTestCorpusProjectFixture: a fixture directory containing `src/` is ONE
// project, not one fixture per source. The root door sidecar names the record,
// and the nested sources never become independent corpus entries.
func TestTestCorpusProjectFixture(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "mf_demo", "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"math.belay": "module math exposing (double)\n\nfn double(n: Int) -> Int\n{\n  n + n\n}\n",
		"app.belay":  "module app exposing (main)\n\nuse math\n\nfn main() -> Int\n{\n  math.double(21)\n}\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	expect := filepath.Join(dir, "mf_demo", "check.expect")
	if err := os.WriteFile(expect, []byte(`{"tool":"check","expect":"ok"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runCLI(t, "", "test", "--corpus", dir)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)\n%s", code, stderr, stdout)
	}
	sum := decodeTestSummary(t, stdout)
	if sum.Counts.Total != 1 {
		t.Fatalf("total = %d, want 1 project record (one directory, one project)\n%s", sum.Counts.Total, stdout)
	}
	rec := sum.Tests[0]
	if rec.Name != "mf_demo/check.expect" || rec.Verdict != testPass {
		t.Fatalf("record = %+v, want the project door sidecar to pass", rec)
	}
	for _, r := range sum.Tests {
		if strings.Contains(r.Name, "src/") {
			t.Fatalf("project source became an independent fixture: %+v", r)
		}
	}
}
