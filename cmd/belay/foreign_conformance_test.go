package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

// TF-3 conformance: the deterministic demo foreign pins input -> output, and
// the shape belt refuses malformed results with the path named. A behavior
// change in cmd/foreign-demo is a CI failure (and in a real deployment the
// binary_sha256 grant makes it a trust failure).
const conformanceTemplate = `module conf exposing (main)

body ParsedClaim {
  name: Tainted<String>
  kcal: Int
}

foreign trusted %s
  (s: Tainted<String>) -> body ParsedClaim

fn main() -> Int
{
  let r = %s("oats")
  r.kcal
}
`

func runForeignConformance(t *testing.T, decl string) (code int, stdout, stderr string) {
	t.Helper()
	bin := demoForeign(t)
	src := strings.Replace(conformanceTemplate, "%s", decl, 2)
	path := writeRepoProgram(t, "conf.belay", src)

	f, err := syntax.Parse(filepath.Base(path), []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var hash string
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok && fd.Name == decl {
			hash = check.ForeignHash(fd)
		}
	}
	if hash == "" {
		t.Fatalf("fixture has no %s declaration", decl)
	}
	root := filepath.Dir(filepath.Dir(path))
	if err := os.WriteFile(filepath.Join(root, ".belay-audit"),
		[]byte("trusted "+decl+" hash "+hash+"\n"), 0o644); err != nil {
		t.Fatalf("write audit: %v", err)
	}
	return runCLI(t, "", "run", "--foreign", decl+"="+bin, path)
}

func TestForeignConformanceGreen(t *testing.T) {
	code, stdout, stderr := runForeignConformance(t, "go.claim")
	if code != 0 {
		t.Fatalf("conformance exit = %d, want 0 (stdout %q stderr %q)", code, stdout, stderr)
	}
	if !strings.HasSuffix(strings.TrimSpace(stdout), "120") {
		t.Fatalf("conformance stdout = %q, want 120", stdout)
	}
}

func TestForeignShapeBeltRefusals(t *testing.T) {
	for _, tc := range []struct {
		decl string
		path string
	}{
		{"go.claim_missing", "kcal"},
		{"go.claim_wrong", "kcal"},
		{"go.claim_extra", "smuggled"},
	} {
		t.Run(tc.decl, func(t *testing.T) {
			code, _, stderr := runForeignConformance(t, tc.decl)
			if code != 4 {
				t.Fatalf("%s exit = %d, want 4 (stderr %q)", tc.decl, code, stderr)
			}
			if !strings.Contains(stderr, "E_FOREIGN") || !strings.Contains(stderr, tc.path) {
				t.Fatalf("%s refusal does not name %q:\n%s", tc.decl, tc.path, stderr)
			}
		})
	}
}
