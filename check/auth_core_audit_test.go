package check_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// authCoreFixture reads the production identity fixture.
func authCoreFixture(t *testing.T) []byte {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "testdata", "identity", "auth_core.belay"))
	if err != nil {
		t.Fatalf("read auth_core fixture: %v", err)
	}
	return src
}

// TestAuthCoreAuditGrantIsGreen pins the positive audit path: the fixture's
// go.auth_core declaration checks clean when the human grant pins its exact
// content hash.
func TestAuthCoreAuditGrantIsGreen(t *testing.T) {
	src := authCoreFixture(t)
	hash := foreignHashFor(t, src, "go.auth_core")
	p := check.LoadProjectInWorldWithOptions([]check.Source{{Name: "auth_core.belay", Src: src}}, "apsis_web", check.ProjectOptions{
		AuditGrants: map[string]string{"go.auth_core": hash},
	})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("audited auth_core should check clean, got %v", errs)
	}
}

// TestAuthCoreTamperDemotes pins the M36c demotion: changing the foreign
// declaration (here an extra accepted risk) while the grant still pins the old
// hash is E_FOREIGN. Auditing one seam must not trust a different one.
func TestAuthCoreTamperDemotes(t *testing.T) {
	src := authCoreFixture(t)
	good := foreignHashFor(t, src, "go.auth_core")

	tampered := strings.Replace(string(src),
		"  accepted_risk: argon2_tuning, clock_skew, jwks_cache_age, session_store_latency",
		"  accepted_risk: argon2_tuning, clock_skew, jwks_cache_age, session_store_latency, extra_scope",
		1)
	if tampered == string(src) {
		t.Fatal("tamper did not change the declaration; fixture text moved")
	}
	p := check.LoadProjectInWorldWithOptions([]check.Source{{Name: "auth_core.belay", Src: []byte(tampered)}}, "apsis_web", check.ProjectOptions{
		AuditGrants: map[string]string{"go.auth_core": good},
	})
	errs := errorsWithCode(p.AllErrors(), belayerr.EForeign)
	if len(errs) != 1 {
		t.Fatalf("tampered declaration E_FOREIGN = %d, want 1 (all: %v)", len(errs), p.AllErrors())
	}
	if !strings.Contains(errs[0].Msg, "audit grant") {
		t.Errorf("message = %q, want a hash-mismatch explanation", errs[0].Msg)
	}
}

// TestAuthCoreMissingGrantDenies pins that trust is not implied by the fixture
// living in the repo: without a grant the trusted declaration is E_FOREIGN.
func TestAuthCoreMissingGrantDenies(t *testing.T) {
	src := authCoreFixture(t)
	p := check.LoadProjectInWorldWithOptions([]check.Source{{Name: "auth_core.belay", Src: src}}, "apsis_web", check.ProjectOptions{})
	if errs := errorsWithCode(p.AllErrors(), belayerr.EForeign); len(errs) == 0 {
		t.Fatalf("trusted auth_core without a grant should be E_FOREIGN, got %v", p.AllErrors())
	}
}
