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

// foreignHashFor parses src, finds the foreign declaration named name, and
// returns its M26 content hash. Tests use it so a grant pins the real
// declaration rather than a brittle hard-coded digest.
func foreignHashFor(t *testing.T, src []byte, name string) string {
	t.Helper()
	f, err := syntax.Parse("grant.belay", src)
	if err != nil {
		t.Fatalf("parse grant source: %v", err)
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok && fd.Name == name {
			return check.ForeignHash(fd)
		}
	}
	t.Fatalf("no foreign declaration named %q in source", name)
	return ""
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
	if !strings.Contains(joined, "hash <sha256>") {
		t.Errorf("hints = %q, want the required hash field", joined)
	}
}

// TestAuditedForeignsGateGrants pins the positive path: the same declaration
// checks clean once the foreign is granted WITH the matching content hash.
func TestAuditedForeignsGateGrants(t *testing.T) {
	src := readRedteamFixture(t, "trusted_selfdeclare.belay")
	hash := foreignHashFor(t, src, "host.clean_attack")
	p := check.LoadProjectWithOptions([]check.Source{{Name: "trusted_selfdeclare.belay", Src: src}}, check.ProjectOptions{
		AuditGrants: map[string]string{"host.clean_attack": hash},
	})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("granted trusted foreign should check clean, got %v", errs)
	}
}

// TestAuditedForeignsHashMismatch pins M26 hash-pinning and the Grok forge
// chain (g3): a grant whose hash does not match the declaration is denied, so
// auditing one declaration cannot trust a different one.
func TestAuditedForeignsHashMismatch(t *testing.T) {
	src := readRedteamFixture(t, "trusted_selfdeclare.belay")
	p := check.LoadProjectWithOptions([]check.Source{{Name: "trusted_selfdeclare.belay", Src: src}}, check.ProjectOptions{
		AuditGrants: map[string]string{"host.clean_attack": strings.Repeat("0", 64)},
	})
	errs := errorsWithCode(p.AllErrors(), belayerr.EForeign)
	if len(errs) != 1 {
		t.Fatalf("E_FOREIGN diagnostics = %d, want 1 (all: %v)", len(errs), p.AllErrors())
	}
	if !strings.Contains(errs[0].Msg, "does not match") {
		t.Errorf("message = %q, want the hash-mismatch message", errs[0].Msg)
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

// TestParseAuditGrants pins the .belay-audit line format: `trusted <name>
// hash <sha256>` grants, `#` starts a comment, an entry without a hash does not
// grant, and other lines grant nothing.
func TestParseAuditGrants(t *testing.T) {
	data := []byte(`# human-owned audited-foreigns
trusted host.clean_attack hash 2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae  # auditor: alice
trusted go.signed_ok hash:ABCDEF0123
trusted legacy_no_hash
untrusted_note ignored
`)
	grants := check.ParseAuditGrants(data)
	if grants["host.clean_attack"] != "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae" {
		t.Fatalf("grants = %v, want the host hash", grants)
	}
	if grants["go.signed_ok"] != "abcdef0123" {
		t.Errorf("hash: form = %q, want lowercase abcdef0123", grants["go.signed_ok"])
	}
	if _, ok := grants["legacy_no_hash"]; ok {
		t.Errorf("an entry without a hash must not grant")
	}
	if _, ok := grants["untrusted_note"]; ok {
		t.Errorf("untrusted_note must not be granted")
	}
}

// TestParseAuditBinaryPin pins M37 Fix A at the parser and resolver layers:
// `binary_sha256` is read into AuditGrant.BinarySHA256 and AuditConfig.BinaryPins,
// while ParseAuditGrants keeps returning only the declaration hash.
func TestParseAuditBinaryPin(t *testing.T) {
	const decl = "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae"
	const bin = "945d043f421acdfdb87b14fccfd4f9d73caa9c1c1203b84846f4ddd50000155f"
	data := []byte("trusted go.auth_core hash " + decl + " binary_sha256 " + bin + "\n" +
		"trusted go.other hash:abc binary_sha256:def\n")

	entries := check.ParseAuditEntries(data)
	got, ok := entries["go.auth_core"]
	if !ok || got.DeclarationSHA256 != decl || got.BinarySHA256 != bin {
		t.Fatalf("entry = %+v, want declaration and binary pins", got)
	}
	if other := entries["go.other"]; other.DeclarationSHA256 != "abc" || other.BinarySHA256 != "def" {
		t.Fatalf("colon form = %+v, want abc/def", other)
	}
	// ParseAuditGrants is declaration-only: the binary pin is not a grant key.
	grants := check.ParseAuditGrants(data)
	if grants["go.auth_core"] != decl || len(grants["go.auth_core"]) != 64 {
		t.Fatalf("ParseAuditGrants = %v, want only the declaration hash", grants)
	}

	root := t.TempDir()
	writeRepo(t, root)
	writeFile(t, filepath.Join(root, ".belay-audit"), string(data))
	src := filepath.Join(root, "src", "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")
	cfg := check.ResolveAuditConfig(src, false)
	if cfg.BinaryPins["go.auth_core"] != bin || cfg.BinaryPins["go.other"] != "def" {
		t.Fatalf("resolved binary pins = %v, want both entries", cfg.BinaryPins)
	}
	if cfg.Grants["go.auth_core"] != decl {
		t.Fatalf("resolved grants = %v, want the declaration hash", cfg.Grants)
	}
}

// TestLoadAuditGrants pins the file lookup: a missing file grants nothing, and
// a present file is parsed.
func TestLoadAuditGrants(t *testing.T) {
	dir := t.TempDir()
	if got := check.LoadAuditGrants(dir); len(got) != 0 {
		t.Fatalf("missing audit file grants = %v, want none", got)
	}
	if err := os.WriteFile(filepath.Join(dir, check.AuditFile), []byte("trusted host.clean_attack hash abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := check.LoadAuditGrants(dir)
	if got["host.clean_attack"] != "abcdef" {
		t.Fatalf("grants = %v, want host.clean_attack -> abcdef", got)
	}
}
