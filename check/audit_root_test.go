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

// TestResolveAuditConfigNearestWins: when several ancestors carry a grant file,
// the NEAREST one inside the repo is canonical (M40 batch 2). A nested human
// grant is the more specific review and must not be overridden by an outer one.
func TestResolveAuditConfigNearestWins(t *testing.T) {
	root := t.TempDir()
	writeRepo(t, root)
	writeFile(t, filepath.Join(root, ".belay-audit"), "trusted outer hash aaaa\n")
	writeFile(t, filepath.Join(root, "sub", ".belay-audit"), "trusted inner hash bbbb\n")
	src := filepath.Join(root, "sub", "deep", "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")

	near := filepath.Join(root, "sub")
	cfg := check.ResolveAuditConfig(src, false)
	if cfg.Root != near {
		t.Fatalf("root = %q, want the nearest %q", cfg.Root, near)
	}
	if _, ok := cfg.Grants["inner"]; !ok {
		t.Errorf("grants = %v, want the nearer grant", cfg.Grants)
	}
	if _, ok := cfg.Grants["outer"]; ok {
		t.Errorf("grants = %v, must not use the outer file once a nearer one is canonical", cfg.Grants)
	}
}

// TestResolveAuditConfigNoRepoRefused: a source with no `.git` ancestor has no
// human trust boundary, so the resolver refuses outright — even the
// allowSibling escape cannot manufacture one outside a repository.
func TestResolveAuditConfigNoRepoRefused(t *testing.T) {
	root := t.TempDir()
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		t.Skip("temp root already has a .git; the no-repo case needs a bare tree")
	}
	writeFile(t, filepath.Join(root, ".belay-audit"), "trusted host.x hash abcdef\n")
	src := filepath.Join(root, "sub", "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")

	for _, allow := range []bool{false, true} {
		cfg := check.ResolveAuditConfig(src, allow)
		if !cfg.NoRepo {
			t.Fatalf("allowSibling=%v: NoRepo = false, want true for a source with no repository", allow)
		}
		if cfg.Root != "" {
			t.Errorf("allowSibling=%v: root = %q, want none", allow, cfg.Root)
		}
		if _, ok := cfg.Grants["host.x"]; ok {
			t.Errorf("allowSibling=%v: grants = %v, want no grant outside a repository", allow, cfg.Grants)
		}
		if cfg.RefusalHint() != belayerr.NoRepoHint {
			t.Errorf("allowSibling=%v: RefusalHint = %q, want the shared no-root hint", allow, cfg.RefusalHint())
		}
	}
}

// TestResolveAuditConfigAtRepoRoot: a source sitting AT the repository root uses
// the root's own `.belay-audit`. That file is the human-owned root grant, not a
// sibling in agent-writable territory.
func TestResolveAuditConfigAtRepoRoot(t *testing.T) {
	root := t.TempDir()
	writeRepo(t, root)
	writeFile(t, filepath.Join(root, ".belay-audit"), "trusted host.x hash abcdef\n")
	src := filepath.Join(root, "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")

	cfg := check.ResolveAuditConfig(src, false)
	if cfg.Root != root {
		t.Fatalf("root = %q, want %q", cfg.Root, root)
	}
	if cfg.Grants["host.x"] != "abcdef" {
		t.Errorf("grants = %v, want the root grant", cfg.Grants)
	}
	if cfg.RefusedSibling != "" {
		t.Errorf("refused sibling = %q, want none (the root file is canonical)", cfg.RefusedSibling)
	}
	if cfg.NoRepo {
		t.Error("NoRepo = true, want false at the repository root")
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
