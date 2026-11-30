package check_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// copyW40Tree copies one committed M40 fixture tree (testdata/w40_N) into a
// fresh temporary directory. The fixtures deliberately carry no `.git`; each
// test adds the marker at the repository subdirectory it wants, so the trust
// root is chosen by the test rather than baked into the tree.
func copyW40Tree(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "testdata", name)
	dst := filepath.Join(t.TempDir(), "tree")
	if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		t.Fatalf("copy fixture %s: %v", src, err)
	}
	return dst
}

// addW40Git makes dir (relative to root) the repository root by creating a
// `.git` marker there.
func addW40Git(t *testing.T, root string, rel ...string) string {
	t.Helper()
	repo := filepath.Join(append([]string{root}, rel...)...)
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatalf("create .git under %s: %v", repo, err)
	}
	return repo
}

// hasGitAncestor reports whether dir or any ancestor carries a `.git` entry.
// The no-repository fixture is only meaningful when the host temp directory is
// not itself inside a repository.
func hasGitAncestor(dir string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return true
	}
	for {
		if _, err := os.Stat(filepath.Join(abs, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return false
		}
		abs = parent
	}
}

// TestW40OuterPolicyOutsideRepoIgnored pins the M40 batch-2 boundary: a policy
// or audit grant ABOVE the repository root is not human-owned authority for
// sources inside the repository. The repository root is parent/repo, so
// parent/.belay-policy grants nothing and parent/.belay-audit trusts nothing.
func TestW40OuterPolicyOutsideRepoIgnored(t *testing.T) {
	root := copyW40Tree(t, "w40_1")
	repo := addW40Git(t, root, "parent", "repo")
	src := filepath.Join(repo, "prog.belay")

	pol := check.ResolvePolicy(src)
	if pol.NoRepo {
		t.Fatal("NoRepo = true, want false: parent/repo is the repository root")
	}
	if pol.Root != "" {
		t.Errorf("root = %q, want none: the policy is outside the repository", pol.Root)
	}
	for _, flag := range check.GovernedFlags {
		if pol.GrantsFlag(flag) {
			t.Errorf("grants[%s] = true, want false: the outer file is outside the trust root", flag)
		}
	}
	if pol.RefusedSibling != "" {
		t.Errorf("refused sibling = %q, want none: the outer file is not a sibling", pol.RefusedSibling)
	}

	audit := check.ResolveAuditConfig(filepath.Join(repo, "foreign.belay"), false)
	if audit.NoRepo {
		t.Fatal("audit NoRepo = true, want false: parent/repo is the repository root")
	}
	if _, ok := audit.Grants["ext.fetch"]; ok {
		t.Errorf("audit grants = %v, want none: the grant is outside the repository", audit.Grants)
	}
	if audit.Root != "" {
		t.Errorf("audit root = %q, want none", audit.Root)
	}
}

// TestW40HumanRootPolicyCanonical pins the positive half: a human-owned policy
// at the repository root is canonical for every source in the repository, and
// all five governed grants survive resolution.
func TestW40HumanRootPolicyCanonical(t *testing.T) {
	root := copyW40Tree(t, "w40_1")
	repo := addW40Git(t, root, "human", "repo")
	src := filepath.Join(repo, "prog.belay")

	pol := check.ResolvePolicy(src)
	if pol.NoRepo {
		t.Fatal("NoRepo = true, want false at the repository root")
	}
	if pol.Root != repo {
		t.Fatalf("root = %q, want the repository root %q", pol.Root, repo)
	}
	if got, want := pol.PolicyPath(), filepath.Join(repo, check.PolicyFile); got != want {
		t.Errorf("PolicyPath = %q, want %q", got, want)
	}
	for _, flag := range check.GovernedFlags {
		if !pol.GrantsFlag(flag) {
			t.Errorf("grants[%s] = false, want the root grant", flag)
		}
	}
	if pol.RefusedSibling != "" {
		t.Errorf("refused sibling = %q, want none (the root file is canonical)", pol.RefusedSibling)
	}
}

// TestW40NoRepoRefused pins the no-repository refusal: with no `.git` ancestor
// there is no human trust boundary at all, so even an agent-writable ancestor
// policy grants nothing and both resolvers report the shared no-root hint.
func TestW40NoRepoRefused(t *testing.T) {
	root := copyW40Tree(t, "w40_3")
	if hasGitAncestor(root) {
		t.Skip("temporary tree is inside a git repository; the no-repo fixture needs a bare tree")
	}

	pol := check.ResolvePolicy(filepath.Join(root, "src", "prog.belay"))
	if !pol.NoRepo {
		t.Fatal("NoRepo = false, want true: the fixture has no repository marker")
	}
	if pol.Root != "" {
		t.Errorf("root = %q, want none", pol.Root)
	}
	if pol.RefusalHint() != belayerr.NoRepoHint {
		t.Errorf("RefusalHint = %q, want the shared no-root hint", pol.RefusalHint())
	}
	for _, flag := range check.GovernedFlags {
		if pol.GrantsFlag(flag) {
			t.Errorf("grants[%s] = true, want false outside a repository", flag)
		}
	}

	audit := check.ResolveAuditConfig(filepath.Join(root, "src", "foreign.belay"), false)
	if !audit.NoRepo {
		t.Fatal("audit NoRepo = false, want true")
	}
	if audit.Root != "" {
		t.Errorf("audit root = %q, want none", audit.Root)
	}
	if _, ok := audit.Grants["ext.fetch"]; ok {
		t.Errorf("audit grants = %v, want none outside a repository", audit.Grants)
	}
	if audit.RefusalHint() != belayerr.NoRepoHint {
		t.Errorf("audit RefusalHint = %q, want the shared no-root hint", audit.RefusalHint())
	}
}

// TestW40RepoRootGovernsOverOuter pins that the repository-root file is the
// trust root: the outer policy (which grants all five) and the outer audit
// grant are both ignored once the source sits in repo/.
func TestW40RepoRootGovernsOverOuter(t *testing.T) {
	root := copyW40Tree(t, "w40_5")
	repo := addW40Git(t, root, "repo")

	pol := check.ResolvePolicy(filepath.Join(repo, "prog.belay"))
	if pol.Root != repo {
		t.Fatalf("root = %q, want the repository root %q", pol.Root, repo)
	}
	if !pol.GrantsFlag("--as") {
		t.Errorf("grants = %v, want --as from the repository-root policy", pol.Grants)
	}
	for _, flag := range []string{"--allow-unaudited-trusted", "--fs-real", "--foreign-env", "--no-enforce"} {
		if pol.GrantsFlag(flag) {
			t.Errorf("grants[%s] = true, want false: the outer file is outside the repository", flag)
		}
	}

	audit := check.ResolveAuditConfig(filepath.Join(repo, "foreign.belay"), false)
	if audit.Root != "" {
		t.Errorf("audit root = %q, want none (the only grant file is outside the repository)", audit.Root)
	}
	if _, ok := audit.Grants["ext.fetch"]; ok {
		t.Errorf("audit grants = %v, want none", audit.Grants)
	}
}

// TestW40NearestInsideRepoWins pins nearest-wins: repo/sub/.belay-policy is the
// canonical file for a source under repo/sub/deep, so the repository-root
// --fs-real and the outside-the-repository --no-enforce are both inert.
func TestW40NearestInsideRepoWins(t *testing.T) {
	root := copyW40Tree(t, "w40_6")
	repo := addW40Git(t, root, "repo")
	near := filepath.Join(repo, "sub")

	pol := check.ResolvePolicy(filepath.Join(near, "deep", "prog.belay"))
	if pol.Root != near {
		t.Fatalf("root = %q, want the nearest policy %q", pol.Root, near)
	}
	if !pol.GrantsFlag("--as") {
		t.Errorf("grants = %v, want --as from the nearest policy", pol.Grants)
	}
	if pol.GrantsFlag("--fs-real") {
		t.Errorf("grants = %v, must not use the repository-root file once a nearer one is canonical", pol.Grants)
	}
	if pol.GrantsFlag("--no-enforce") {
		t.Errorf("grants = %v, must not use the file outside the repository", pol.Grants)
	}
}
