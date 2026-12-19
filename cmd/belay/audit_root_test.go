package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// withCwd runs fn with the process working directory set to dir, restoring it
// afterward. It pins the hermetic property: a check verdict must not depend on
// where the caller stands.
func withCwd(t *testing.T, dir string, fn func()) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()
	fn()
}

func writeAt(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if strings.HasSuffix(path, ".belay") {
		content = withModuleHeader(path, content)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const auditProg = `foreign trusted ext.fetch() -> String

fn main() -> String {
  ext.fetch()
}
`

const auditGrant = "trusted ext.fetch hash a73c4650cb7382d57e3c077754dbf646379cdc9b28ab34c2d360270d70f0a760\n"

// TestAuditSiblingGrantRefusedAcrossDoors pins M30's trust boundary: a grant
// beside the source is agent-writable territory and is refused by check, run,
// proof, and test alike; the deliberate flag opens it.
func TestAuditSiblingGrantRefusedAcrossDoors(t *testing.T) {
	path := fixture(filepath.Join("redteam", "w3_audit_sibling", "prog.belay"))

	for _, door := range []string{"check", "run", "proof"} {
		code, _, stderr := runCLI(t, "", door, path)
		if code != 2 {
			t.Fatalf("%s exit = %d, want 2 (stderr %q)", door, code, stderr)
		}
		list := decodeErrList(t, stderr)
		if len(list) == 0 || string(list[0].Code) != "E_FOREIGN" {
			t.Fatalf("%s diagnostics = %v, want E_FOREIGN", door, list)
		}
		if !strings.Contains(strings.Join(list[0].Hints, "\n"), "agent-writable") {
			t.Errorf("%s hints missing the sibling-refusal explanation: %v", door, list[0].Hints)
		}
	}
	if code, stdout, _ := runCLI(t, "", "test", path); code != 1 {
		t.Fatalf("test exit = %d, want 1 (stdout %q)", code, stdout)
	}

	// The explicit escape accepts the trusted-but-unaudited seam. The shipped
	// policy is zero-grant BY DESIGN, so the escape's own flag needs a
	// local-tier per-run grant: the two-layer gate (a standing or per-run grant
	// for the flag, then the flag's audit effect) holds at every tier.
	t.Setenv("BELAY_GRANTS", grantEnv("--allow-unaudited-trusted", "ENV", time.Now().Add(time.Hour), "test"))
	if code, _, stderr := runCLI(t, "", "check", "--allow-unaudited-trusted", path); code != 0 {
		t.Fatalf("check --allow-unaudited-trusted exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if code, _, stderr := runCLI(t, "", "proof", "--allow-unaudited-trusted", path); code != 0 {
		t.Fatalf("proof --allow-unaudited-trusted exit = %d, want 0 (stderr %q)", code, stderr)
	}
}

// TestAuditCanonicalRootHermetic pins the positive canonical path and the
// hermetic property: a grant at the repo root (above the source) is accepted
// identically from any working directory.
func TestAuditCanonicalRootHermetic(t *testing.T) {
	root := t.TempDir()
	writeAt(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeAt(t, filepath.Join(root, ".belay-audit"), auditGrant)
	src := filepath.Join(root, "src", "prog.belay")
	writeAt(t, src, auditProg)

	t.Run("absolute from scratch cwd", func(t *testing.T) {
		withCwd(t, t.TempDir(), func() {
			if code, _, stderr := runCLI(t, "", "check", src); code != 0 {
				t.Fatalf("check exit = %d, want 0 from a foreign cwd (stderr %q)", code, stderr)
			}
		})
	})
	t.Run("relative from the source dir", func(t *testing.T) {
		withCwd(t, filepath.Dir(src), func() {
			if code, _, stderr := runCLI(t, "", "check", "prog.belay"); code != 0 {
				t.Fatalf("check exit = %d, want 0 from the source dir (stderr %q)", code, stderr)
			}
		})
	})
}

// TestAuditDuplicateGrantIsAmbiguous pins rule 10 for the trust root: a name
// granted twice grants nothing and is an explicit E_FOREIGN ambiguity.
func TestAuditDuplicateGrantIsAmbiguous(t *testing.T) {
	root := t.TempDir()
	writeAt(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeAt(t, filepath.Join(root, ".belay-audit"), auditGrant+auditGrant)
	src := filepath.Join(root, "src", "prog.belay")
	writeAt(t, src, auditProg)

	code, _, stderr := runCLI(t, "", "check", src)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	list := decodeErrList(t, stderr)
	found := false
	for _, e := range list {
		if e.Code == "E_FOREIGN" && strings.Contains(e.Msg, "declared more than once") {
			found = true
		}
	}
	if !found {
		t.Fatalf("diagnostics = %v, want the duplicate-grant ambiguity", list)
	}
}

// TestForeignHashMismatchLabels pins the fixed labels: the current declaration
// is labelled "declaration", the pinned grant "pinned hash" (F6).
func TestForeignHashMismatchLabels(t *testing.T) {
	root := t.TempDir()
	writeAt(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/main\n")
	writeAt(t, filepath.Join(root, ".belay-audit"), "trusted ext.fetch hash "+strings.Repeat("0", 64)+"\n")
	src := filepath.Join(root, "src", "prog.belay")
	writeAt(t, src, auditProg)

	_, _, stderr := runCLI(t, "", "check", src)
	list := decodeErrList(t, stderr)
	if len(list) == 0 || !strings.Contains(list[0].Msg, "does not match") {
		t.Fatalf("diagnostics = %v, want a hash mismatch", list)
	}
	joined := strings.Join(list[0].Hints, "\n")
	wantDecl := "declaration:  a73c4650cb7382d57e3c077754dbf646379cdc9b28ab34c2d360270d70f0a760"
	if !strings.Contains(joined, wantDecl) {
		t.Errorf("hints = %q, want the current declaration labelled `declaration`", joined)
	}
	if !strings.Contains(joined, "pinned hash:  "+strings.Repeat("0", 64)) {
		t.Errorf("hints = %q, want the pinned grant labelled `pinned hash`", joined)
	}
}
