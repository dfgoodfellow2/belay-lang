package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

const foreignContractSrc = `module fc exposing (probe)

foreign trusted go.json
  (s: Tainted<String>) -> Bool
  ensures is_positive(1)

fn probe(s: Tainted<String>) -> Bool
{
  go.json(s)
}
`

func TestForeignEnsuresIsAuditVerified(t *testing.T) {
	f, err := syntax.Parse("fc.belay", []byte(foreignContractSrc))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var grant string
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok && fd.Name == "go.json" {
			grant = check.ForeignHash(fd)
		}
	}
	if grant == "" {
		t.Fatal("fixture has no go.json declaration")
	}
	p := check.LoadProjectWithOptions(
		[]check.Source{{Name: "fc.belay", Src: []byte(foreignContractSrc)}},
		check.ProjectOptions{AuditGrants: map[string]string{"go.json": grant}},
	)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("audited foreign errors = %v, want none", errs)
	}
	claims := p.Files[0].Result.Claims
	if len(claims) != 1 {
		t.Fatalf("claims = %+v, want one audit-verified row", claims)
	}
	c := claims[0]
	if c.Status != check.ClaimAuditVerified {
		t.Fatalf("status = %s, want audit-verified (never proven)", c.Status)
	}
	if !strings.Contains(c.Reason, ".belay-audit") {
		t.Errorf("reason = %q, want the audit grant named", c.Reason)
	}
}

func TestUntrustedForeignHasNoAuditRow(t *testing.T) {
	src := strings.Replace(foreignContractSrc, "foreign trusted go.json", "foreign go.json", 1)
	src = strings.Replace(src, "exposing (probe)", "exposing ()", 1)
	src = src[:strings.Index(src, "\nfn probe")]
	p := loadProject([]check.Source{{Name: "fc.belay", Src: []byte(src)}})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("untrusted foreign errors = %v, want none", errs)
	}
	for _, c := range p.Files[0].Result.Claims {
		if c.Status == check.ClaimAuditVerified {
			t.Fatalf("untrusted foreign produced an audit-verified row: %+v", c)
		}
	}
}
