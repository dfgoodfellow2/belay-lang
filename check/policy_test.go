package check_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
)

// TestPolicyParse pins the file grammar: known grants only, comments ignored,
// and the Argon ceiling validated. Unknown grant names grant nothing (the
// fail-closed direction).
func TestPolicyParse(t *testing.T) {
	pol := check.ParsePolicy([]byte(`# human-owned
grant --fs-real
grant --as
grant --not-a-flag
grant
argon_max_mib 256
`))
	if !pol.GrantsFlag("--fs-real") || !pol.GrantsFlag("--as") {
		t.Errorf("grants = %v, want --fs-real and --as", pol.Grants)
	}
	if pol.GrantsFlag("--not-a-flag") {
		t.Error("an unknown grant name must grant nothing")
	}
	if pol.ArgonMaxMiB != 256 {
		t.Errorf("ArgonMaxMiB = %d, want 256", pol.ArgonMaxMiB)
	}
	if pol.InvalidArgon != "" || pol.DuplicateArgon {
		t.Errorf("unexpected argon state: invalid=%q duplicate=%v", pol.InvalidArgon, pol.DuplicateArgon)
	}
}

// TestPolicyArgonValidation pins the floor/cap and the duplicate rule: the first
// reviewed value wins so a later appended line cannot raise the budget.
func TestPolicyArgonValidation(t *testing.T) {
	for _, raw := range []string{"8", "16", "4096", "nope"} {
		pol := check.ParsePolicy([]byte("argon_max_mib " + raw + "\n"))
		if pol.InvalidArgon != raw {
			t.Errorf("argon_max_mib %q: InvalidArgon = %q, want the raw value", raw, pol.InvalidArgon)
		}
		if pol.ArgonMaxMiB != 0 {
			t.Errorf("argon_max_mib %q: ArgonMaxMiB = %d, want 0 (default stays)", raw, pol.ArgonMaxMiB)
		}
	}
	duplicate := check.ParsePolicy([]byte("argon_max_mib 256\nargon_max_mib 512\n"))
	if duplicate.ArgonMaxMiB != 256 || !duplicate.DuplicateArgon {
		t.Errorf("duplicate = (%d, %v), want (256, true)", duplicate.ArgonMaxMiB, duplicate.DuplicateArgon)
	}
}

// TestPolicyInventory pins the governed-flag inventory: exactly the six
// dangerous-operation flags, and nothing else is called governed.
func TestPolicyInventory(t *testing.T) {
	want := []string{"--allow-unaudited-trusted", "--fs-real", "--foreign-env", "--as", "--no-enforce", "--listen"}
	if len(check.GovernedFlags) != len(want) {
		t.Fatalf("GovernedFlags = %v, want %v", check.GovernedFlags, want)
	}
	for i, flag := range want {
		if check.GovernedFlags[i] != flag {
			t.Errorf("GovernedFlags[%d] = %q, want %q", i, check.GovernedFlags[i], flag)
		}
		if !check.IsGoverned(flag) {
			t.Errorf("IsGoverned(%q) = false", flag)
		}
	}
	if check.IsGoverned("--seed") {
		t.Error("--seed is not a governed flag")
	}
}

// TestResolvePolicyCanonicalRoot pins that the canonical policy is read from
// ABOVE the source (the repo root), regardless of the caller's working
// directory, and the root is reported.
func TestResolvePolicyCanonicalRoot(t *testing.T) {
	root := t.TempDir()
	writeRepo(t, root)
	writeFile(t, filepath.Join(root, ".belay-policy"), "grant --fs-real\n")
	src := filepath.Join(root, "src", "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")

	pol := check.ResolvePolicy(src)
	if !pol.GrantsFlag("--fs-real") {
		t.Fatalf("grants = %v, want --fs-real from the repo root", pol.Grants)
	}
	if pol.Root != root {
		t.Errorf("root = %q, want %q", pol.Root, root)
	}
	if pol.PolicyPath() != filepath.Join(root, check.PolicyFile) {
		t.Errorf("PolicyPath = %q", pol.PolicyPath())
	}
	if pol.RefusedSibling != "" {
		t.Errorf("refused sibling = %q, want none", pol.RefusedSibling)
	}
}

// TestResolvePolicyNearestWins: when several ancestors carry a policy, the
// NEAREST one inside the repo is canonical (M40 batch 2). A nested human grant
// is the more specific review and must not be overridden by an outer file.
func TestResolvePolicyNearestWins(t *testing.T) {
	root := t.TempDir()
	writeRepo(t, root)
	writeFile(t, filepath.Join(root, ".belay-policy"), "grant --fs-real\n")
	writeFile(t, filepath.Join(root, "sub", ".belay-policy"), "grant --as\n")
	src := filepath.Join(root, "sub", "deep", "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")

	pol := check.ResolvePolicy(src)
	near := filepath.Join(root, "sub")
	if pol.Root != near {
		t.Fatalf("root = %q, want the nearest %q", pol.Root, near)
	}
	if !pol.GrantsFlag("--as") {
		t.Errorf("grants = %v, want the nearer grant", pol.Grants)
	}
	if pol.GrantsFlag("--fs-real") {
		t.Errorf("grants = %v, must not use the outer file once a nearer one is canonical", pol.Grants)
	}
}

// TestResolvePolicyNoRepoRefused: a source with no `.git` ancestor has no human
// trust boundary at all. The resolver refuses outright instead of walking into
// agent-writable territory, so a policy anywhere above grants nothing.
func TestResolvePolicyNoRepoRefused(t *testing.T) {
	root := t.TempDir()
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		t.Skip("temp root already has a .git; the no-repo case needs a bare tree")
	}
	writeFile(t, filepath.Join(root, ".belay-policy"), "grant --fs-real\n")
	src := filepath.Join(root, "sub", "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")

	pol := check.ResolvePolicy(src)
	if !pol.NoRepo {
		t.Fatalf("NoRepo = false, want true for a source with no repository")
	}
	if pol.Root != "" {
		t.Errorf("root = %q, want none", pol.Root)
	}
	if pol.GrantsFlag("--fs-real") {
		t.Errorf("grants = %v, want no grant outside a repository", pol.Grants)
	}
	if !strings.Contains(pol.RefusalHint(), "no repository root") {
		t.Errorf("RefusalHint = %q, want the no-root explanation", pol.RefusalHint())
	}
}

// TestResolvePolicyAtRepoRoot: a source sitting AT the repository root uses the
// root's own `.belay-policy`. That file is the human-owned root policy, not a
// sibling in agent-writable territory.
func TestResolvePolicyAtRepoRoot(t *testing.T) {
	root := t.TempDir()
	writeRepo(t, root)
	writeFile(t, filepath.Join(root, ".belay-policy"), "grant --as\n")
	src := filepath.Join(root, "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")

	pol := check.ResolvePolicy(src)
	if pol.Root != root {
		t.Fatalf("root = %q, want %q", pol.Root, root)
	}
	if !pol.GrantsFlag("--as") {
		t.Errorf("grants = %v, want the root grant", pol.Grants)
	}
	if pol.RefusedSibling != "" {
		t.Errorf("refused sibling = %q, want none (the root file is canonical)", pol.RefusedSibling)
	}
	if pol.NoRepo {
		t.Error("NoRepo = true, want false at the repository root")
	}
}

// TestResolvePolicySiblingRefused pins the audit-sibling precedent: a policy in
// the source's own directory is agent-writable territory and grants nothing.
func TestResolvePolicySiblingRefused(t *testing.T) {
	root := t.TempDir()
	writeRepo(t, root)
	src := filepath.Join(root, "proj", "prog.belay")
	writeFile(t, src, "fn main() -> Int { 1 }\n")
	writeFile(t, filepath.Join(root, "proj", ".belay-policy"), "grant --as\n")

	pol := check.ResolvePolicy(src)
	if pol.GrantsFlag("--as") {
		t.Fatalf("grants = %v, want the sibling grant refused", pol.Grants)
	}
	if pol.RefusedSibling == "" {
		t.Fatal("RefusedSibling empty, want the sibling path reported")
	}
	if !strings.Contains(pol.RefusalHint(), "agent-writable") {
		t.Errorf("RefusalHint = %q, want the agent-writable explanation", pol.RefusalHint())
	}
}

// TestResolvePolicyStdinIsEmpty pins the hermetic default: no source location
// means no policy, so a governed flag from stdin is refused upstream.
func TestResolvePolicyStdinIsEmpty(t *testing.T) {
	for _, src := range []string{"", "<stdin>"} {
		pol := check.ResolvePolicy(src)
		if len(pol.Grants) != 0 || pol.Root != "" {
			t.Errorf("ResolvePolicy(%q) = %+v, want the empty policy", src, pol)
		}
	}
}
