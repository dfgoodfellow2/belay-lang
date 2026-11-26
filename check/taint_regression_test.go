package check_test

import (
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestRedteamTaintRegressions pins every red-team taint-laundering bypass as
// E_TAINT. Each fixture slipped through before M22; the fixed checker rejects
// it. Fixture names carry the attacker and the surface (Kimi #1/#2, Grok #4,
// the g01* generic launders).
func TestRedteamTaintRegressions(t *testing.T) {
	fixtures := []string{
		// Kimi K3.1 Pro, five criticals of the laundering family.
		"kimi_box_field.belay",
		"kimi_method_trim.belay",
		"kimi_cap_roundtrip.belay",
		"kimi_audit_forgery.belay",
		// Grok 4.7 evidence of the same family (field / method / cap / interp).
		"grok_field_tainted_record.belay",
		"grok_method_tainted.belay",
		"grok_cap_arg_taint.belay",
		"grok_cap_print_taint.belay",
		"grok_interp_taint_field.belay",
		"grok_interp_nested_taint.belay",
		// Grok's post-M20 generics probes.
		"g01_generic_taint_launder.belay",
		"g01b_enum_taint.belay",
		"g01c_method_unknown_launder.belay",
		"g01d_field_unknown_launder.belay",
		"g01e_cap_taint_launder.belay",
	}
	for _, name := range fixtures {
		t.Run(name, func(t *testing.T) {
			res := checkFixture(t, "redteam/"+name)
			if errs := resultErrorsWithCode(res, belayerr.ETaint); len(errs) == 0 {
				t.Fatalf("%s: want E_TAINT, got none (all errors: %v)", name, res.Errors)
			}
		})
	}
}

// TestRedteamTaintCleanControls pins the negative controls: the fix does not
// over-taint. Clean flows stay clean, Validated flows into its payload, Print
// stays value-polymorphic, and a record without a taint field still renders.
func TestRedteamTaintCleanControls(t *testing.T) {
	clean := []string{
		"control_clean.belay",
		"control_validated_ok.belay",
		"control_print_int.belay",
		"control_clean_record_interp.belay",
	}
	for _, name := range clean {
		t.Run(name, func(t *testing.T) {
			res := checkFixture(t, "redteam/"+name)
			if len(res.Errors) != 0 {
				t.Fatalf("%s: want clean, got %v", name, res.Errors)
			}
		})
	}

	t.Run("control_direct_flow.belay", func(t *testing.T) {
		res := checkFixture(t, "redteam/control_direct_flow.belay")
		if errs := resultErrorsWithCode(res, belayerr.ETaint); len(errs) == 0 {
			t.Fatalf("direct tainted->clean return must stay E_TAINT, got none (all: %v)", res.Errors)
		}
	})
}

// TestRedteamCapabilityWrongTypeIsTypeError pins the closure of the capability
// v0 argument boundary: `fs.write(1, 2)` is now a check-time E_TYPE, not a
// runtime E_RUNTIME crash.
func TestRedteamCapabilityWrongTypeIsTypeError(t *testing.T) {
	res := checkFixture(t, "redteam/grok_cap_wrong_type.belay")
	if errs := resultErrorsWithCode(res, belayerr.EType); len(errs) == 0 {
		t.Fatalf("want E_TYPE for wrong capability argument types, got none (all: %v)", res.Errors)
	}
}
