package check_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// These tests pin PK-6 / D-P-6 at the admission seam: a pack's laws are NOT
// proven by installation. Admission proves exactly one thing — the bytes match
// the consumer's pin — and the consumer's own checker then discharges the
// claims the pack ships. Every pack law below is exercised through the same
// `use pack` + `.belay-audit` path as admission_test.go.

// authPackTruthfulLawSrc ships a law that holds. `mint_identity` quantifies
// over the same Int signature as the pack's exposed `mint`, and its claim is a
// translation-level identity the consumer's interval prover re-proves.
const authPackTruthfulLawSrc = `module auth exposing (mint)

fn mint(n: Int) -> Int
{
  n
}

law mint_identity:
  for n: Int
  n == n
`

// authPackMissingLawSrc ships a law that cites a symbol no file declares. The
// merged construct union cannot resolve it, so admission reports
// E_PACK_LAW_SCOPE before any claim is discharged.
const authPackMissingLawSrc = `module auth exposing (mint)

fn mint() -> Int
{
  1
}

law ghost_law:
  for n: Int
  ghost_predicate(n)
`

// authPackFalseLawSrc ships a law that is false for every input: `n < n` is
// irreflexive. The claimant's `sameAs` rule decides it FALSE at translation
// level, so the consumer's checker refutes it without a solver — exactly the
// counterexample D-P-6 says installation never proves away.
const authPackFalseLawSrc = `module auth exposing (mint)

fn mint() -> Int
{
  1
}

law impossible_order:
  for n: Int
  n < n
`

// TestPackLawTruthfulReprovesInConsumer pins the positive side of D-P-6: a
// truthful pack law admitted into the consumer's construct is re-proved by the
// consumer's checker, so the whole project stays green.
func TestPackLawTruthfulReprovesInConsumer(t *testing.T) {
	root, hash := admissionFixtureFiles(t, map[string]string{"src/auth.belay": authPackTruthfulLawSrc})
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	p := loadAdmissionProject(t, root, consumerSource)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("a truthful pack law must check green in the consumer, got:\n%s", errs)
	}

	pf, ok := p.File("acme/auth/src/auth.belay")
	if !ok {
		t.Fatalf("pack file missing from the construct")
	}
	if pf.Result == nil {
		t.Fatalf("pack file has no check result")
	}
	var law *check.ContractClaim
	for i := range pf.Result.Claims {
		// L2: the binding advisory shares the law's Function value but is a
		// separate vocabulary row; the pin selects the law's own verdict.
		if pf.Result.Claims[i].Status == check.ClaimAdvisory {
			continue
		}
		if pf.Result.Claims[i].Function == "law mint_identity" {
			law = &pf.Result.Claims[i]
		}
	}
	if law == nil {
		t.Fatalf("no claim for `law mint_identity`: %#v", pf.Result.Claims)
	}
	if law.Status != check.ClaimProven {
		t.Fatalf("pack law status = %s, want proven (reason: %s)", law.Status, law.Reason)
	}
}

// TestPackLawMissingSymbolRefused registers the currently-unpinned negative:
// a pack law citing vocabulary outside the merged union is E_PACK_LAW_SCOPE,
// not a silent unproven claim. The pin names both the law and the pack ref.
func TestPackLawMissingSymbolRefused(t *testing.T) {
	root, hash := admissionFixtureFiles(t, map[string]string{"src/auth.belay": authPackMissingLawSrc})
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	p := loadAdmissionProject(t, root, consumerSource)
	e := findCode(p.AllErrors(), belayerr.EPackLawScope)
	if e == nil {
		t.Fatalf("want E_PACK_LAW_SCOPE, got:\n%s", p.AllErrors())
	}
	text := e.Error()
	if !strings.Contains(text, "ghost_law") {
		t.Errorf("diagnostic does not name the law:\n%s", text)
	}
	if !strings.Contains(text, "ghost_predicate") {
		t.Errorf("diagnostic does not name the missing symbol:\n%s", text)
	}
	if !strings.Contains(text, "acme/auth@v0.1.0") {
		t.Errorf("diagnostic does not name the pack provenance:\n%s", text)
	}
}

// TestPackLawFalseRefutedNamesPackProvenance pins D-P-6: a pack law that is
// FALSE in the consumer's context is an E_COUNTEREXAMPLE naming the law and
// `pack@version`. Installation only proved the hash; the consumer's checker is
// what refutes the claim.
func TestPackLawFalseRefutedNamesPackProvenance(t *testing.T) {
	root, hash := admissionFixtureFiles(t, map[string]string{"src/auth.belay": authPackFalseLawSrc})
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	p := loadAdmissionProject(t, root, consumerSource)
	if e := findCode(p.AllErrors(), belayerr.EPackLawScope); e != nil {
		t.Fatalf("the false law cites no missing symbol; got E_PACK_LAW_SCOPE:\n%s", p.AllErrors())
	}
	e := findCode(p.AllErrors(), belayerr.ECounterexample)
	if e == nil {
		t.Fatalf("want E_COUNTEREXAMPLE, got:\n%s", p.AllErrors())
	}
	text := e.Error()
	if !strings.Contains(text, "impossible_order") {
		t.Errorf("diagnostic does not name the refuted law:\n%s", text)
	}
	if !strings.Contains(text, "acme/auth@v0.1.0") {
		t.Errorf("diagnostic does not name the pack provenance:\n%s", text)
	}
	if !strings.Contains(text, "n < n") {
		t.Errorf("diagnostic does not name the refuted claim:\n%s", text)
	}
	if !strings.Contains(text, "installation proves nothing beyond the hash") {
		t.Errorf("diagnostic does not state the D-P-6 boundary:\n%s", text)
	}

	pf, ok := p.File("acme/auth/src/auth.belay")
	if !ok || pf.Result == nil {
		t.Fatalf("pack file missing from the construct")
	}
	found := false
	for i := range pf.Result.Claims {
		// L2: skip the binding advisory; this pin wants the violated verdict.
		if pf.Result.Claims[i].Status == check.ClaimAdvisory {
			continue
		}
		if pf.Result.Claims[i].Function == "law impossible_order" {
			found = pf.Result.Claims[i].Status == check.ClaimViolated
		}
	}
	if !found {
		t.Errorf("no violated claim record for `law impossible_order`: %#v", pf.Result.Claims)
	}
}

// TestPackProofFileIsInert pins the D-P-6 boundary from the other side: a
// shipped PROVEN file is part of the pack's HASHED bytes but is never read or
// parsed. Admission expands `.belay` files only, so the file's content is
// irrelevant to the check — it is a label beside the bytes, not a proof the
// installation accepts. To prove the inertness, the file is deliberately not
// Belay source: if the checker ever parsed it, this test would fail.
func TestPackProofFileIsInert(t *testing.T) {
	root, hash := admissionFixtureFiles(t, map[string]string{
		"src/auth.belay": authPackSrc,
		"PROVEN":         "this is not belay source and must never be parsed\n",
	})
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	p := loadAdmissionProject(t, root, consumerSource)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("a non-.belay PROVEN file must be inert, got:\n%s", errs)
	}

	packFiles := 0
	for _, f := range p.Files {
		if f.Pack == "" {
			continue
		}
		packFiles++
		if strings.HasSuffix(f.Name, "PROVEN") {
			t.Errorf("PROVEN file entered the construct: %q", f.Name)
		}
	}
	if packFiles != 1 {
		t.Errorf("pack contributed %d files, want 1 (only the .belay source)", packFiles)
	}
}
