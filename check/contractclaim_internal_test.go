package check

import (
	"testing"

	"github.com/belay-lang/belay/syntax"
)

// smtVerb builds a two-symbol `smt.*` citation for the mapping test.
func smtVerb(name string) syntax.VerbInstance {
	return syntax.VerbInstance{
		Name:    name,
		HasArgs: true,
		Args: []syntax.Arg{
			{Kind: syntax.ArgSym, Value: "a"},
			{Kind: syntax.ArgSym, Value: "b"},
		},
	}
}

// TestMayOverflowRefusesUnboundedArithmetic pins the defensive overflow guard in
// the z3-free contract prover. A contract term built from runtime `+ - *` whose
// operands are unbounded can wrap at int64, so the interval prover must decline
// (claimUnknown), which the contract audit records as an unproven obligation.
// With finite bounds that keep the term in range, the same shape is decided.
func TestMayOverflowRefusesUnboundedArithmetic(t *testing.T) {
	// Unbounded n: `n + 1` can overflow, so `n + 1 >= 0` is not provable.
	unbounded := newBoundEnv()
	term := markArith(varTerm("n").add(constTerm(1)))
	if !unbounded.mayOverflow(term) {
		t.Fatal("mayOverflow(n + 1) with unbounded n = false, want true")
	}
	if got := unbounded.evalCompare(">=", term, constTerm(0)); got != claimUnknown {
		t.Fatalf("evalCompare(n + 1 >= 0) unbounded = %v, want claimUnknown", got)
	}

	// Bounded n in [0, 10]: `n + 1` stays in range, and `n + 1 >= 1` is decided.
	bounded := newBoundEnv()
	bounded.setLo("n", 0)
	bounded.setHi("n", 10)
	bterm := markArith(varTerm("n").add(constTerm(1)))
	if bounded.mayOverflow(bterm) {
		t.Fatal("mayOverflow(n + 1) with n in [0,10] = true, want false")
	}
	if got := bounded.evalCompare(">=", bterm, constTerm(1)); got != claimTrue {
		t.Fatalf("evalCompare(n + 1 >= 1) bounded = %v, want claimTrue", got)
	}
}

// TestContractRelationsMapsSMTPack pins the citation-to-relation mapping the
// z3-free contract prover uses for the `smt.` comparison pack.
func TestContractRelationsMapsSMTPack(t *testing.T) {
	if _, ok := contractRelations(smtVerb("smt.eq")); !ok {
		t.Error("smt.eq must linearize")
	}
	if _, ok := contractRelations(smtVerb("smt.ge")); !ok {
		t.Error("smt.ge must linearize")
	}
	if _, ok := contractRelations(smtVerb("opaque_verb")); ok {
		t.Error("an opaque verb must not linearize")
	}
}
