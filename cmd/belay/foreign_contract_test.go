package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

func TestProofSurfacesAuditVerifiedForeign(t *testing.T) {
	src := `module fc exposing (probe)

foreign trusted go.json
  (s: Tainted<String>) -> Bool
  ensures is_positive(1)

fn probe(s: Tainted<String>) -> Bool
{
  go.json(s)
}
`
	path := writeRepoProgram(t, "fc.belay", src)
	f, err := syntax.Parse(filepath.Base(path), []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var hash string
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok && fd.Name == "go.json" {
			hash = check.ForeignHash(fd)
		}
	}
	if hash == "" {
		t.Fatal("fixture has no go.json declaration")
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(path)), ".belay-audit"),
		[]byte("trusted go.json hash "+hash+"\n"), 0o644); err != nil {
		t.Fatalf("write audit: %v", err)
	}
	code, stdout, stderr := runCLI(t, "", "proof", path)
	if code != 0 {
		t.Fatalf("proof exit = %d, want 0 (audit-verified is advisory) (stdout %q stderr %q)", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "AUDIT-VERIFIED") {
		t.Fatalf("proof stdout does not surface the audit-verified row:\n%s", stdout)
	}
}
