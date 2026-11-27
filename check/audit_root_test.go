package check_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// writeRepo lays out a fake repository: a `.git` marker at root, so the
// canonical audit resolver has a repo boundary to stop at.
func writeRepo(t *testing.T, root string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestResolveAuditConfigCanonicalRoot pins M30 rule 1: a grant ABOVE the source
// (at the repo root) is used, regardless of the caller's working directory, and
// the resolved root is reported.
func TestResolveAuditConfigCanonicalRoot(t *testing.T) {
	root := t.TempDir()
	writeRepo(t, root)
	writeFile(t, filepath.Join(root, ".belay-audit"), "trusted host.x hash abcdef\n")
	src := filepath.Join(root, "src", "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")

	cfg := check.ResolveAuditConfig(src, false)
	if cfg.Grants["host.x"] != "abcdef" {
		t.Fatalf("grants = %v, want host.x from the repo root", cfg.Grants)
	}
	if cfg.Root != root {
		t.Errorf("root = %q, want %q", cfg.Root, root)
	}
	if cfg.RefusedSibling != "" {
		t.Errorf("refused sibling = %q, want none", cfg.RefusedSibling)
	}
}

// TestResolveAuditConfigHighestWins: when several ancestors carry a grant file,
// the OUTERMOST one inside the repo is canonical ("the highest .belay-audit").
func TestResolveAuditConfigHighestWins(t *testing.T) {
	root := t.TempDir()
	writeRepo(t, root)
	writeFile(t, filepath.Join(root, ".belay-audit"), "trusted outer hash aaaa\n")
	writeFile(t, filepath.Join(root, "sub", ".belay-audit"), "trusted inner hash bbbb\n")
	src := filepath.Join(root, "sub", "deep", "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")

	cfg := check.ResolveAuditConfig(src, false)
	if cfg.Root != root {
		t.Fatalf("root = %q, want the outermost %q", cfg.Root, root)
	}
	if _, ok := cfg.Grants["outer"]; !ok {
		t.Errorf("grants = %v, want the outer grant", cfg.Grants)
	}
	if _, ok := cfg.Grants["inner"]; ok {
		t.Errorf("grants = %v, must not use a nearer file once the outermost is canonical", cfg.Grants)
	}
}

// TestResolveAuditConfigSiblingRefused pins M30 rule 2: a `.belay-audit` in the
// source's own directory is agent-writable territory and is refused; the
// explicit escape accepts it.
func TestResolveAuditConfigSiblingRefused(t *testing.T) {
	root := t.TempDir()
	writeRepo(t, root)
	src := filepath.Join(root, "proj", "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")
	writeFile(t, filepath.Join(root, "proj", ".belay-audit"), "trusted host.x hash abcdef\n")

	cfg := check.ResolveAuditConfig(src, false)
	if _, ok := cfg.Grants["host.x"]; ok {
		t.Fatalf("grants = %v, want the sibling grant refused", cfg.Grants)
	}
	if cfg.RefusedSibling == "" {
		t.Fatalf("RefusedSibling empty, want the sibling path reported")
	}
	if cfg.RefusalHint() == "" {
		t.Errorf("RefusalHint empty, want an actionable explanation")
	}

	escaped := check.ResolveAuditConfig(src, true)
	if escaped.Grants["host.x"] != "abcdef" {
		t.Fatalf("escaped grants = %v, want the sibling grant under --allow-unaudited-trusted", escaped.Grants)
	}
}

// TestResolveAuditConfigDuplicateAmbiguous pins M30 rule 3: a name granted by
// two lines grants nothing and produces an E_FOREIGN ambiguity.
func TestResolveAuditConfigDuplicateAmbiguous(t *testing.T) {
	root := t.TempDir()
	writeRepo(t, root)
	writeFile(t, filepath.Join(root, ".belay-audit"),
		"trusted host.x hash aaaa\ntrusted host.x hash bbbb\n")
	src := filepath.Join(root, "src", "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")

	cfg := check.ResolveAuditConfig(src, false)
	if _, ok := cfg.Grants["host.x"]; ok {
		t.Fatalf("grants = %v, want a duplicated name to grant nothing", cfg.Grants)
	}
	if len(cfg.Diagnostics) != 1 || cfg.Diagnostics[0].Code != belayerr.EForeign {
		t.Fatalf("diagnostics = %v, want one E_FOREIGN ambiguity", cfg.Diagnostics)
	}
}

// TestParseAuditGrantsDuplicateDoesNotLastWin is the parser-level guarantee
// behind rule 3.
func TestParseAuditGrantsDuplicateDoesNotLastWin(t *testing.T) {
	grants := check.ParseAuditGrants([]byte("trusted x hash aaaa\ntrusted x hash bbbb\n"))
	if _, ok := grants["x"]; ok {
		t.Fatalf("grants = %v, want duplicate name to grant nothing", grants)
	}
}
