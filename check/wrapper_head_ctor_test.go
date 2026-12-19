package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// F6: a bare call whose name is a type-wrapper head — `Validated`, `Tainted`,
// `Secret` — used to fall through the M4 unknown-callee seam and type as
// `Unknown`, which flows anywhere: the checker certified a taint-evade shape
// the runtime refuses at run (the laundering seam, found by the onboarding
// investigation of the promised-but-undiscoverable `validate` verb, archived
// in .redteam/onboarding-2026-12-19.md). The checker now refuses the bare
// spelling beside the F3 method-form refusal: the wrapper lives in a
// declaration's type, never in call position. The refusal sits after every
// legitimate resolution, so a declared fn of the same spelling and declared
// types of the same head keep the shadowing rule.

// TestWrapperHeadCtorRefused pins the refusal on the exact shape the
// onboarding probe improvised: the sanitizer boundary written as a bare
// `Validated(t)` call. The code is E_TYPE and the hints teach the real
// surface — the wrapper is written in declarations' types, and a
// `Validated<T>` is produced only by a trusted foreign.
func TestWrapperHeadCtorRefused(t *testing.T) {
	res := checkSource(t, `
fn sanitize_title(raw: Tainted<String>) -> Validated<String>
{
  let t = raw.trim()
  Validated(t)
}
`)
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("sanitizer shape errors = %d (%v), want exactly 1 E_TYPE", len(errs), res.Errors)
	}
	e := errs[0]
	if !strings.Contains(e.Msg, "`Validated` is a type wrapper, not a function") {
		t.Errorf("message = %q, want the wrapper-head refusal", e.Msg)
	}
	hint := strings.Join(e.Hints, "\n")
	for _, want := range []string{
		"`Validated<T>` is written in a declaration's type",
		"there is no constructor call to make",
		"trusted foreign",
		"the same rule covers `Secret`",
	} {
		if !strings.Contains(hint, want) {
			t.Errorf("hints = %q, want the wrapper-head teaching including %q", hint, want)
		}
	}
}

// TestWrapperHeadSweepRefused is the per-head sweep: every wrapper head is
// refused in call position, with its own name in the message — not just
// `Validated`.
func TestWrapperHeadSweepRefused(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"Validated", `fn f(s: String) -> Int { Validated(s) }`},
		{"Tainted", `fn f(s: String) -> Int { Tainted(s) }`},
		{"Secret", `fn f(s: String) -> Int { Secret(s) }`},
	}
	for _, tc := range cases {
		res := checkSource(t, tc.src)
		errs := resultErrorsWithCode(res, belayerr.EType)
		if len(errs) != 1 {
			t.Errorf("%s: errors = %v, want exactly the wrapper-head refusal", tc.name, res.Errors)
			continue
		}
		if !strings.Contains(errs[0].Msg, "`"+tc.name+"` is a type wrapper, not a function") {
			t.Errorf("%s: message = %q, want the wrapper-head refusal naming it", tc.name, errs[0].Msg)
		}
	}
}

// TestWrapperHeadTypePositionsAccepted pins the intended surface: the wrapper
// heads in the positions they belong — `Validated<String>` as a declared
// return annotation, `Secret<String>` in a type position — check clean.
func TestWrapperHeadTypePositionsAccepted(t *testing.T) {
	// A declared return annotation: a fn returning its Validated parameter.
	res := checkSource(t, `
fn pass(v: Validated<String>) -> Validated<String>
{
  v
}
`)
	if len(res.Errors) != 0 {
		t.Errorf("declared Validated return = %v, want none", res.Errors)
	}

	// A Secret<String> in type positions: parameter, return, and let annotation.
	res = checkSource(t, `
fn keep(s: Secret<String>) -> Secret<String>
{
  let kept: Secret<String> = s
  kept
}
`)
	if len(res.Errors) != 0 {
		t.Errorf("declared Secret positions = %v, want none", res.Errors)
	}
}

// TestDeclaredSecretShadowsWrapperHead pins the shadowing rule: a declared fn
// named `Secret` wins over the wrapper-head refusal, exactly as a declared
// `len` wins over the method-form refusal.
func TestDeclaredSecretShadowsWrapperHead(t *testing.T) {
	res := checkSource(t, `
fn Secret(n: Int) -> Int
{
  n
}

fn f(n: Int) -> Int
{
  Secret(n)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("declared Secret errors = %v, want none (the shadowing rule must hold)", res.Errors)
	}
}

// TestF6CorpusFixture is the fixture-level guard: the redteam corpus fixture
// must reproduce exactly one wrapper-head refusal on the onboarding probe.
func TestF6CorpusFixture(t *testing.T) {
	res := checkFixture(t, "redteam/f6_validated_ctor.belay")
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("f6_validated_ctor errors = %v, want exactly one E_TYPE", res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "`Validated` is a type wrapper, not a function") {
		t.Errorf("f6_validated_ctor message = %q, want the wrapper-head refusal", errs[0].Msg)
	}
}
