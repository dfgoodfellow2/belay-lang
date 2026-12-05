package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

const structuredForeignSrc = `module tf2 exposing (name, kcal)

body ParsedClaim {
  name: Tainted<String>
  kcal: Int
}

foreign trusted go.json
  (s: Tainted<String>) -> body ParsedClaim

fn name(s: Tainted<String>) -> String
{
  let r = go.json(s)
  r.name
}

fn kcal(s: Tainted<String>) -> Int
{
  let r = go.json(s)
  r.kcal
}
`

func loadStructuredForeign(t *testing.T, src string) belayerr.List {
	t.Helper()
	f, err := syntax.Parse("tf2.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var grant string
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok && fd.Name == "go.json" {
			grant = check.ForeignHash(fd)
		}
	}
	p := check.LoadProjectWithOptions(
		[]check.Source{{Name: "tf2.belay", Src: []byte(src)}},
		check.ProjectOptions{AuditGrants: map[string]string{"go.json": grant}},
	)
	return p.AllErrors()
}

func TestStructuredForeignPerFieldTaint(t *testing.T) {
	errs := loadStructuredForeign(t, structuredForeignSrc)
	found := false
	for _, e := range errs {
		if e.Code == belayerr.ETaint && strings.Contains(strings.Join(e.Hints, "\n"), "name") {
			found = true
		}
	}
	if !found {
		t.Fatalf("errors = %v, want E_TAINT for the tainted `name` field into a clean String", errs)
	}
	for _, e := range errs {
		if e.Code == belayerr.ETaint && strings.Contains(strings.Join(e.Hints, "\n"), "kcal") {
			t.Fatalf("clean `kcal: Int` was tainted: %v", e)
		}
	}
}

func TestStructuredForeignUntrustedTaintsAllFields(t *testing.T) {
	src := strings.Replace(structuredForeignSrc, "foreign trusted go.json", "foreign go.json", 1)
	// Untrusted results are Tainted<schema>, so the clean Int field is tainted
	// too; the test only needs the declaration and field accesses.
	errs := loadStructuredForeign(t, src)
	found := false
	for _, e := range errs {
		if e.Code == belayerr.ETaint && strings.Contains(strings.Join(e.Hints, "\n"), "kcal") {
			found = true
		}
	}
	if !found {
		t.Fatalf("errors = %v, want E_TAINT for an untrusted result's kcal field", errs)
	}
}
