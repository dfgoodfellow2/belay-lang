package check_test

// Pack-ization increment 5: the belay/postgres engine pack. The manifest
// drift-guard (a changed pack byte without a re-hashed manifest fails here, so
// the pack can never silently rot), the §2.4 foreign-hash enforcement at the
// source of truth (the authored contents hash IS the declaration's
// ForeignHash), the engine clause checking green under the real grant, and the
// three-pin audit lines parsing out of the same `.belay-audit` text.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/pack"
	"github.com/belay-lang/belay/syntax"
)

const belayPostgresPackDir = "../packs/belay/postgres"

// TestBelayPostgresPackManifest pins the manifest: pack.LoadDir parses and
// validates it, the declared content_hash equals the hash recomputed over the
// files, and the contents listing is exactly ONE foreign entry naming the
// postgres engine — the pack's whole checked surface is that declaration.
func TestBelayPostgresPackManifest(t *testing.T) {
	m, files, err := pack.LoadDir(belayPostgresPackDir)
	if err != nil {
		t.Fatalf("load pack: %v", err)
	}
	if m.Name != "belay/postgres" {
		t.Fatalf("pack name = %q, want belay/postgres", m.Name)
	}
	if m.Version != "v0.1.0" {
		t.Fatalf("pack version = %q, want v0.1.0", m.Version)
	}
	if got := pack.ContentHash(files, m.World); got != m.ContentHash {
		t.Fatalf("content_hash drift: manifest %s, computed %s\nre-hash the manifest after editing pack files",
			m.ContentHash, got)
	}
	if len(m.Contents) != 1 {
		t.Fatalf("contents entries = %d (%v), want exactly one foreign entry", len(m.Contents), m.Contents)
	}
	c := m.Contents[0]
	if c.Kind != pack.KindForeign || c.Name != "go.postgres" {
		t.Fatalf("contents entry = %s:%s, want foreign:go.postgres", c.Kind, c.Name)
	}
	if !strings.HasPrefix(c.Hash, pack.ContentHashPrefix) {
		t.Fatalf("contents hash %q is not %q-prefixed", c.Hash, pack.ContentHashPrefix)
	}
	if len(files) == 0 {
		t.Fatal("pack has no files")
	}
}

// postgresPackDeclHash parses the shipped source and returns the postgres
// declaration's canonical hash — the same computation admission and the audit
// gate run, so the tests pin enforcement against the real hash, never a
// digest copied from the manifest.
func postgresPackDeclHash(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join(belayPostgresPackDir, "src", "postgres.belay"))
	if err != nil {
		t.Fatalf("read pack source: %v", err)
	}
	f, err := syntax.Parse("postgres.belay", src)
	if err != nil {
		t.Fatalf("parse pack source: %v", err)
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok && fd.Name == "go.postgres" {
			return check.ForeignHash(fd)
		}
	}
	t.Fatal("no go.postgres foreign declaration in the pack source")
	return ""
}

// TestBelayPostgresPackForeignHashAuthoredEqualsDeclared pins the §2.4 claim
// at the source of truth: the manifest's authored `foreign:go.postgres:<hash>`
// entry equals check.ForeignHash over the declaration the pack's bytes carry.
// The engine clause is part of the canonical text, so this hash is what the
// consumer's `trusted go.postgres hash <...>` line must pin.
func TestBelayPostgresPackForeignHashAuthoredEqualsDeclared(t *testing.T) {
	m, _, err := pack.LoadDir(belayPostgresPackDir)
	if err != nil {
		t.Fatalf("load pack: %v", err)
	}
	for _, c := range m.Contents {
		if c.Kind != pack.KindForeign {
			continue
		}
		if want := pack.ContentHashPrefix + postgresPackDeclHash(t); c.Hash != want {
			t.Fatalf("authored foreign hash %s does not match the declaration's ForeignHash %s",
				c.Hash, want)
		}
	}
}

// TestBelayPostgresPackSourceChecksGreen pins that the pack's one source
// passes the consumer checker with the real grant: the `engine: go.postgres`
// clause is a legal declaration inside the closed engine set, and the trusted
// gate is satisfied by the declaration's own ForeignHash.
func TestBelayPostgresPackSourceChecksGreen(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(belayPostgresPackDir, "src", "postgres.belay"))
	if err != nil {
		t.Fatalf("read pack source: %v", err)
	}
	f, err := syntax.Parse("postgres.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	grants := map[string]string{}
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok {
			grants[fd.Name] = check.ForeignHash(fd)
		}
	}
	p := check.LoadProjectWithOptions(
		[]check.Source{{Name: "postgres.belay", Src: src}},
		check.ProjectOptions{AuditGrants: grants},
	)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("the engine pack's source is not check-green: %v", errs)
	}
}

// TestBelayPostgresThreePinLinesValidate pins the three-pin story end to end
// on the shipped bytes: the two audit lines a consumer writes carry all three
// pins (the pack content hash, the declaration hash, the child binary hash),
// and both surfaces of `.belay-audit` — the trusted-grant parser and the pack
// pin parser — read the same file without disagreeing.
func TestBelayPostgresThreePinLinesValidate(t *testing.T) {
	m, files, err := pack.LoadDir(belayPostgresPackDir)
	if err != nil {
		t.Fatalf("load pack: %v", err)
	}
	contentHash := m.ContentHash
	if recomputed := pack.ContentHash(files, m.World); recomputed != contentHash {
		t.Fatalf("content_hash drift: %s vs %s", contentHash, recomputed)
	}
	declHash := postgresPackDeclHash(t)
	// Pin 3 is the digest of the child binary the OPERATOR builds
	// (`go build ./cmd/belay-db-pg`); the pack never ships a binary, so the
	// audit line is an owner step. A 64-hex digest stands in here: parsing is
	// the check surface, and the harness's real mismatch refusal is the run
	// door's story (interp's ForeignBinaryMismatch).
	binaryHash := "sha256-of-the-operator-built-child"
	binaryHash = strings.Repeat("ab", 32)

	audit := "pack belay/postgres " + contentHash + "\n" +
		"trusted go.postgres hash " + declHash + " binary_sha256 " + binaryHash + "\n"

	grants := check.ParseAuditEntries([]byte(audit))
	g, ok := grants["go.postgres"]
	if !ok {
		t.Fatalf("the trusted line did not grant go.postgres:\n%s", audit)
	}
	if g.DeclarationSHA256 != declHash {
		t.Fatalf("grant hash = %s, want the declaration's ForeignHash %s", g.DeclarationSHA256, declHash)
	}
	if g.BinarySHA256 != binaryHash {
		t.Fatalf("binary pin = %q, want %q", g.BinarySHA256, binaryHash)
	}

	pins, err := check.ParseAuditPins([]byte(audit))
	if err != nil {
		t.Fatalf("parse pack pins: %v", err)
	}
	hash, pinned := pins.Lookup("belay/postgres")
	if !pinned {
		t.Fatal("the pack line did not pin belay/postgres")
	}
	if hash != contentHash {
		t.Fatalf("pack pin = %s, want the pack's content hash %s", hash, contentHash)
	}
}
