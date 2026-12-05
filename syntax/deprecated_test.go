package syntax_test

import (
	"testing"

	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

const deprecatedSrc = `module dep exposing (old_total)

fn old_total(n: Int) -> Int
  deprecated "use new_total(n)"
{
  n
}
`

func TestParseDeprecatedMarking(t *testing.T) {
	f, err := syntax.Parse("dep.belay", []byte(deprecatedSrc))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	fn := f.Decls[0].(*syntax.FnDecl)
	if len(fn.Contracts) != 1 || fn.Contracts[0].Kind != syntax.ContractDeprecated {
		t.Fatalf("contracts = %#v, want one deprecated marking", fn.Contracts)
	}
	if fn.Contracts[0].Deprecated != "use new_total(n)" {
		t.Fatalf("message = %q", fn.Contracts[0].Deprecated)
	}
}

func TestFormatDeprecatedRoundTrip(t *testing.T) {
	got, err := belayfmt.FormatSource("dep.belay", []byte(deprecatedSrc))
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	if string(got) != deprecatedSrc {
		t.Fatalf("got:\n%s\nwant:\n%s", got, deprecatedSrc)
	}
}
