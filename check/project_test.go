package check_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// projectFixture loads named fixtures from testdata/project as one project.
func projectFixture(t *testing.T, names ...string) *check.Project {
	t.Helper()
	sources := make([]check.Source, 0, len(names))
	for _, name := range names {
		path := filepath.Join("..", "testdata", "project", name)
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read fixture %s: %v", name, err)
		}
		sources = append(sources, check.Source{Name: path, Src: src})
	}
	return check.LoadProject(sources)
}

func errorsWithCode(list belayerr.List, code belayerr.Code) []*belayerr.Err {
	var out []*belayerr.Err
	for _, e := range list {
		if e.Code == code {
			out = append(out, e)
		}
	}
	return out
}

func resolvedCall(t *testing.T, p *check.Project, callee string) check.ResolvedCall {
	t.Helper()
	for _, rc := range p.Summary.Calls {
		if rc.Target == callee {
			return rc
		}
	}
	var seen []string
	for _, rc := range p.Summary.Calls {
		seen = append(seen, rc.Target)
	}
	t.Fatalf("call to %q not resolved; calls: %v", callee, seen)
	return check.ResolvedCall{}
}

func TestProjectResolvesCrossFileFunction(t *testing.T) {
	p := projectFixture(t, "contracts/callee.belay", "contracts/caller_ok.belay")
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("project errors = %v, want none", errs)
	}
	rc := resolvedCall(t, p, "guarded")
	if rc.Kind != check.CalleeFunction {
		t.Errorf("kind = %s, want function", rc.Kind)
	}
	if rc.Caller != "caller" {
		t.Errorf("caller = %q, want caller", rc.Caller)
	}
	if !strings.HasSuffix(rc.TargetFile, "callee.belay") {
		t.Errorf("target file = %q, want callee.belay", rc.TargetFile)
	}
	if rc.File == rc.TargetFile {
		t.Error("the resolved call must be cross-file")
	}
}

func TestProjectResolvesForeignSummary(t *testing.T) {
	p := projectFixture(t, "foreign/seam.belay", "foreign/caller.belay")
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("project errors = %v, want none", errs)
	}
	rc := resolvedCall(t, p, "net.to")
	if rc.Kind != check.CalleeForeign {
		t.Fatalf("kind = %s, want foreign", rc.Kind)
	}
	if rc.Foreign == nil {
		t.Fatal("a foreign call must carry the foreign summary")
	}
	if len(rc.Foreign.Bounds) != 1 || rc.Foreign.Bounds[0] != "net.allow(.gemini_api)" {
		t.Errorf("bounds = %v, want [net.allow(.gemini_api)]", rc.Foreign.Bounds)
	}
	if len(rc.Foreign.AcceptedRisk) != 1 || rc.Foreign.AcceptedRisk[0] != "egress" {
		t.Errorf("accepted risks = %v, want [egress]", rc.Foreign.AcceptedRisk)
	}
}

func TestProjectExternalCallRecordedNotErrored(t *testing.T) {
	p := projectFixture(t, "external.belay")
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("project errors = %v, want none (external calls are not errors)", errs)
	}
	rc := resolvedCall(t, p, "telemetry")
	if rc.Kind != check.CalleeExternal {
		t.Errorf("kind = %s, want external", rc.Kind)
	}
}

func TestProjectCapabilitySatisfiedAndRecorded(t *testing.T) {
	p := projectFixture(t, "caps/callee.belay", "caps/caller_ok.belay")
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("project errors = %v, want none", errs)
	}
	fn, ok := p.Function("make_report")
	if !ok || fn.Summary == nil {
		t.Fatal("make_report summary missing")
	}
	if len(fn.Summary.Requirements) != 1 {
		t.Fatalf("requirements = %v, want one", fn.Summary.Requirements)
	}
	req := fn.Summary.Requirements[0]
	if !req.Satisfied {
		t.Errorf("requirement = %+v, want satisfied", req)
	}
	if req.Required.Text != "DbCapability" || req.Provided.Text != "DbCapability" {
		t.Errorf("types = %q/%q, want DbCapability/DbCapability", req.Required, req.Provided)
	}
}

func TestProjectMissingCapabilityIsNoCap(t *testing.T) {
	p := projectFixture(t, "caps/callee.belay", "caps/caller_miss.belay")
	errs := errorsWithCode(p.AllErrors(), belayerr.ENoCap)
	if len(errs) != 1 {
		t.Fatalf("E_NO_CAP diagnostics = %d, want 1: %v", len(errs), p.AllErrors())
	}
	e := errs[0]
	if e.Line != 11 || e.Col != 3 {
		t.Errorf("position = %d:%d, want 11:3", e.Line, e.Col)
	}
	for _, want := range []string{"DbCapability", "FsCapability", "report"} {
		if !strings.Contains(e.Msg, want) {
			t.Errorf("message = %q, want %q", e.Msg, want)
		}
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "did you mean capability `db_capability`?") {
		t.Errorf("hints missing did-you-mean over caller capabilities:\n%s", joined)
	}

	fn, _ := p.Function("make_report")
	if fn == nil || fn.Summary == nil || len(fn.Summary.Requirements) != 1 {
		t.Fatalf("unsatisfied requirement not recorded: %+v", fn)
	}
	if fn.Summary.Requirements[0].Satisfied {
		t.Error("requirement must be recorded unsatisfied")
	}
}

func TestProjectMissingCapabilityNothingProvided(t *testing.T) {
	p := projectFixture(t, "caps/callee.belay", "caps/caller_none.belay")
	errs := errorsWithCode(p.AllErrors(), belayerr.ENoCap)
	if len(errs) != 1 {
		t.Fatalf("E_NO_CAP diagnostics = %d, want 1: %v", len(errs), p.AllErrors())
	}
	if !strings.Contains(errs[0].Msg, "provides nothing") {
		t.Errorf("message = %q, want `provides nothing`", errs[0].Msg)
	}
	if errs[0].Line != 10 || errs[0].Col != 3 {
		t.Errorf("position = %d:%d, want 10:3", errs[0].Line, errs[0].Col)
	}
}

func TestProjectCrossFileObligationProven(t *testing.T) {
	requireZ3(t)
	p := projectFixture(t, "contracts/callee.belay", "contracts/caller_ok.belay")
	res := p.Prove(z3Solver(), check.ProofOptions{})
	if len(res.CrossFile) != 1 {
		t.Fatalf("cross-file obligations = %d, want 1", len(res.CrossFile))
	}
	c := res.CrossFile[0]
	if c.Verdict.Kind != check.VerdictProven {
		t.Fatalf("verdict = %s (%s), want PROVEN", c.Verdict.Kind, c.Verdict.Reason)
	}
	if !strings.Contains(c.Claim, "call guarded requires smt.le(0, n)") {
		t.Errorf("claim = %q, want the substituted requirement", c.Claim)
	}
	if len(res.CrossFileCalls) != 1 || res.CrossFileCalls[0].Target != "guarded" {
		t.Errorf("cross-file call sites = %+v, want guarded", res.CrossFileCalls)
	}
}

func TestProjectCrossFileObligationViolatedAtCallSite(t *testing.T) {
	requireZ3(t)
	p := projectFixture(t, "contracts/callee.belay", "contracts/caller_bad.belay")
	res := p.Prove(z3Solver(), check.ProofOptions{})
	if len(res.CrossFile) != 1 {
		t.Fatalf("cross-file obligations = %d, want 1", len(res.CrossFile))
	}
	c := res.CrossFile[0]
	if c.Verdict.Kind != check.VerdictViolated {
		t.Fatalf("verdict = %s (%s), want VIOLATED", c.Verdict.Kind, c.Verdict.Reason)
	}
	if c.Line != 10 || c.Col != 3 {
		t.Errorf("call position = %d:%d, want 10:3", c.Line, c.Col)
	}
	e := c.Err()
	if e == nil || e.Code != belayerr.ECounterexample {
		t.Fatalf("Err() = %v, want E_COUNTEREXAMPLE", e)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "caller_bad.belay") {
		t.Errorf("hints should name the cross-file call site:\n%s", joined)
	}
}

func TestProjectGetSafety(t *testing.T) {
	unsafe := projectFixture(t, "get/unsafe.belay")
	errs := errorsWithCode(unsafe.AllErrors(), belayerr.EGetSafety)
	if len(errs) != 1 {
		t.Fatalf("E_GET_SAFETY diagnostics = %d, want 1: %v", len(errs), unsafe.AllErrors())
	}
	e := errs[0]
	if e.Line != 6 || e.Col != 1 {
		t.Errorf("position = %d:%d, want 6:1", e.Line, e.Col)
	}
	for _, want := range []string{"reports", "db", "DbCapability"} {
		if !strings.Contains(e.Msg, want) {
			t.Errorf("message = %q, want %q", e.Msg, want)
		}
	}

	safe := projectFixture(t, "get/safe.belay")
	if errs := safe.AllErrors(); len(errs) != 0 {
		t.Errorf("read-only GET route should check clean, got %v", errs)
	}
}

func TestProjectCrossFileCollision(t *testing.T) {
	p := projectFixture(t, "collide/a.belay", "collide/b.belay")
	errs := errorsWithCode(p.AllErrors(), belayerr.ECollision)
	if len(errs) != 1 {
		t.Fatalf("E_COLLISION diagnostics = %d, want 1: %v", len(errs), p.AllErrors())
	}
	e := errs[0]
	if e.Line != 6 || e.Col != 1 {
		t.Errorf("position = %d:%d, want second declaration 6:1", e.Line, e.Col)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{"a.belay:6:1", "different files"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
}

func TestProjectCrossFileObligationUnknown(t *testing.T) {
	requireZ3(t)
	p := projectFixture(t, "contracts/unknown_callee.belay", "contracts/caller_unknown.belay")
	res := p.Prove(z3Solver(), check.ProofOptions{})
	if len(res.CrossFile) != 1 {
		t.Fatalf("cross-file obligations = %d, want 1", len(res.CrossFile))
	}
	c := res.CrossFile[0]
	if c.Verdict.Kind != check.VerdictUnknown {
		t.Fatalf("verdict = %s (%s), want UNKNOWN", c.Verdict.Kind, c.Verdict.Reason)
	}
	if c.Counterexample != nil {
		t.Error("an opaque cross-file obligation must not carry a counterexample")
	}
}

func TestProjectCallObligationsForCheck(t *testing.T) {
	requireZ3(t)
	p := projectFixture(t, "contracts/callee.belay", "contracts/caller_bad.belay")
	res := p.CallObligations(z3Solver())
	if len(res) != 1 {
		t.Fatalf("call obligations = %d, want 1", len(res))
	}
	if res[0].Verdict.Kind != check.VerdictViolated {
		t.Errorf("verdict = %s, want VIOLATED", res[0].Verdict.Kind)
	}
	if !res[0].CrossFile {
		t.Error("call obligation should be marked cross-file")
	}
}
