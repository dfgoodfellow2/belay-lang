package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// Wave-2 (M26) crash/taint/capability regressions. Each fixture is the verified
// attacker reproduction, copied into testdata/redteam/ as w2_*.

// TestWave2UndeclaredCapabilityClosed pins Kimi #3 / Grok t10: an undeclared
// `*Capability` head is no longer an unchecked legacy seam.
func TestWave2UndeclaredCapabilityClosed(t *testing.T) {
	for _, name := range []string{
		"redteam/w2_kimi_legacy_cap.belay",
		"redteam/w2_grok_t10_legacy_cap.belay",
	} {
		t.Run(name, func(t *testing.T) {
			res := checkFixture(t, name)
			if errs := resultErrorsWithCode(res, belayerr.EUnknownType); len(errs) == 0 {
				t.Fatalf("%s: want E_UNKNOWN_TYPE, got %v", name, res.Errors)
			}
		})
	}
}

// TestWave2PrintDeepTaint pins Kimi #5: Print rejects records with taint fields
// and enums carrying Tainted payloads, not just top-level Tainted values.
func TestWave2PrintDeepTaint(t *testing.T) {
	for _, name := range []string{
		"redteam/w2_kimi_print_record.belay",
		"redteam/w2_kimi_print_enum.belay",
	} {
		t.Run(name, func(t *testing.T) {
			res := checkFixture(t, name)
			if errs := resultErrorsWithCode(res, belayerr.ETaint); len(errs) == 0 {
				t.Fatalf("%s: want E_TAINT, got %v", name, res.Errors)
			}
		})
	}
}

// TestWave2RouteReturnTaint pins Kimi #4: a route with no declared return type
// returning tainted data is E_TAINT, not erased to Unknown.
func TestWave2RouteReturnTaint(t *testing.T) {
	res := checkFixture(t, "redteam/w2_kimi_route_taint.belay")
	if errs := resultErrorsWithCode(res, belayerr.ETaint); len(errs) == 0 {
		t.Fatalf("want E_TAINT for a tainted unannotated route return, got %v", res.Errors)
	}
}

// TestWave2StaticArity pins Kimi #8: an under-arity call is E_TYPE at check,
// not a runtime crash.
func TestWave2StaticArity(t *testing.T) {
	res := checkFixture(t, "redteam/w2_kimi_arity.belay")
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) == 0 {
		t.Fatalf("want E_TYPE for an under-arity call, got %v", res.Errors)
	}
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{"0 argument(s)", "1 argument(s)"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}
}

// TestWave2OpaqueWhenCitation pins Haiku #3/#4: citing a declared project
// composite in a `when` is a check-time E_TYPE, not a run-time crash.
func TestWave2OpaqueWhenCitation(t *testing.T) {
	res := checkFixture(t, "redteam/w2_haiku_opaque_when.belay")
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) == 0 {
		t.Fatalf("want E_TYPE for a composite `when` citation, got %v", res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "no runtime definition") {
		t.Errorf("message = %q, want the unexecutable-condition diagnostic", errs[0].Msg)
	}
}

// TestWave2SiblingUpdateRecordsGuard pins Kimi #6 / Grok: updating one field
// re-checks a sibling-dependent claim on an unchanged field, recording a
// runtime guard (the documented update-path gradient).
func TestWave2SiblingUpdateRecordsGuard(t *testing.T) {
	res := checkFixture(t, "redteam/w2_kimi_sibling_update.belay")
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none (the update path records a runtime guard)", res.Errors)
	}
	found := false
	for _, fn := range res.Summary.Functions {
		for _, fc := range fn.FieldChecks {
			if fc.Construction == "Bounded" && fc.Field == "high" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("no runtime guard recorded for the sibling claim `high >= low`: %#v", res.Summary.Functions)
	}
}
