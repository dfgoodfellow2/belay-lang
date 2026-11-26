package check_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// readRedteamFixture reads a fixture from testdata/redteam.
func readRedteamFixture(t *testing.T, name string) []byte {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "testdata", "redteam", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return src
}

// TestAuditedForeignsGateDenies pins M22's audited-foreigns gate: `foreign
// trusted` is E_FOREIGN unless the name is granted by the human-owned
// `.belay-audit` file. Source alone cannot confer trust.
func TestAuditedForeignsGateDenies(t *testing.T) {
	src := readRedteamFixture(t, "trusted_selfdeclare.belay")
	f, err := syntax.Parse("trusted_selfdeclare.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	res := check.Check(src, f)
	errs := resultErrorsWithCode(res, belayerr.EForeign)
	if len(errs) != 1 {
		t.Fatalf("E_FOREIGN diagnostics = %d, want 1 (all: %v)", len(errs), res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "no audit grant") {
		t.Errorf("message = %q, want the audit-grant message", errs[0].Msg)
	}
	joined := strings.Join(errs[0].Hints, "\n")
	if !strings.Contains(joined, ".belay-audit") {
		t.Errorf("hints = %q, want a .belay-audit hint", joined)
	}
}

// TestAuditedForeignsGateGrants pins the positive path: the same declaration
// checks clean once the foreign is granted, and the trusted result is accepted
// as a Validated value.
func TestAuditedForeignsGateGrants(t *testing.T) {
	src := readRedteamFixture(t, "trusted_selfdeclare.belay")
	p := check.LoadProjectWithOptions([]check.Source{{Name: "trusted_selfdeclare.belay", Src: src}}, check.ProjectOptions{
		AuditGrants: map[string]bool{"host.clean_attack": true},
	})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("granted trusted foreign should check clean, got %v", errs)
	}
}

// TestAuditedForeignsEscape pins the deliberate escape: with
// AllowUnauditedTrusted the declaration is accepted even without a grant.
func TestAuditedForeignsEscape(t *testing.T) {
	src := readRedteamFixture(t, "trusted_selfdeclare.belay")
	p := check.LoadProjectWithOptions([]check.Source{{Name: "trusted_selfdeclare.belay", Src: src}}, check.ProjectOptions{
		AllowUnauditedTrusted: true,
	})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("escape should accept the trusted foreign, got %v", errs)
	}
}

// TestParseAuditGrants pins the .belay-audit line format: `trusted <name>`
// grants, `#` starts a comment, and other lines grant nothing.
func TestParseAuditGrants(t *testing.T) {
	data := []byte(`# human-owned audited-foreigns
trusted host.clean_attack   # auditor: alice  date: 2026-11-26  hash: abc123
trusted go.signed_ok
untrusted_note ignored
`)
	grants := check.ParseAuditGrants(data)
	if !grants["host.clean_attack"] || !grants["go.signed_ok"] {
		t.Fatalf("grants = %v, want both trusted names", grants)
	}
	if grants["untrusted_note"] {
		t.Errorf("untrusted_note must not be granted")
	}
}

// TestLoadAuditGrants pins the file lookup: a missing file grants nothing, and
// a present file is parsed.
func TestLoadAuditGrants(t *testing.T) {
	dir := t.TempDir()
	if got := check.LoadAuditGrants(dir); len(got) != 0 {
		t.Fatalf("missing audit file grants = %v, want none", got)
	}
	if err := os.WriteFile(filepath.Join(dir, check.AuditFile), []byte("trusted host.clean_attack\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := check.LoadAuditGrants(dir)
	if !got["host.clean_attack"] {
		t.Fatalf("grants = %v, want host.clean_attack", got)
	}
}
