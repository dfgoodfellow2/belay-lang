package check_test

import (
	"testing"

	"github.com/belay-lang/belay/check"
)

func TestDeprecatedClaimRow(t *testing.T) {
	src := `module dep exposing (old_total)
fn old_total(n: Int) -> Int
  deprecated "use new_total(n)"
{
  n
}
`
	p := loadProject([]check.Source{{Name: "dep.belay", Src: []byte(src)}})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("deprecated declaration errors = %v, want none (advisory)", errs)
	}
	claims := p.Files[0].Result.Claims
	if len(claims) != 1 {
		t.Fatalf("claims = %+v, want one deprecated row", claims)
	}
	c := claims[0]
	if c.Status != check.ClaimDeprecated || c.Reason != "use new_total(n)" {
		t.Fatalf("claim = %+v, want deprecated with the migration reason", c)
	}
}
