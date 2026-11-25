package fmt_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

func formatSource(t *testing.T, src string) string {
	t.Helper()
	f, err := syntax.Parse("test.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return string(belayfmt.Format(f))
}

func TestContractSectionsAndSorting(t *testing.T) {
	got := formatSource(t, `fn f() -> T
  ensures zebra()
  requires beta()
  requires alpha(x)
{}
`)
	want := `fn f() -> T
  requires alpha(x)
  requires beta()
  ensures zebra()
{}
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRouteLayoutAndAlias(t *testing.T) {
	got := formatSource(t, `route POST /login as login_route
(email: Tainted<Email>, pw: Tainted<Password>) -> SessionCookie<authed>
  requires at_most(10, auth)
  ensures audited(.login, by: result)
{}
`)
	want := `route POST /login as login_route
  (email: Tainted<Email>, pw: Tainted<Password>)
  -> SessionCookie<authed>
  requires at_most(10, auth)
  ensures audited(.login, by: result)
{}
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestForeignLayout(t *testing.T) {
	got := formatSource(t, `foreign go.parse_meal
  bounds net.to(.gemini_api)
  (img: Tainted<Bytes>, net: NetCapability) -> Tainted<Meal>
  accepted_risk: cost, latency
`)
	want := `foreign go.parse_meal
  bounds net.to(.gemini_api)
  (img: Tainted<Bytes>, net: NetCapability) -> Tainted<Meal>
  accepted_risk: cost, latency
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestLawClaimGroupingAndIndent(t *testing.T) {
	got := formatSource(t, `law l:
for e: E
(a or b) and c
a and (b and c)
`)
	want := `law l:
  for e: E
  (a or b) and c
  a and (b and c)
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestVerbLayout(t *testing.T) {
	got := formatSource(t, `verb safe_llm_call(call: LlmCall):
  ensures never_logs(call.payload)
  ensures sends_only(call, .allowlisted)
`)
	want := `verb safe_llm_call(call: LlmCall):
  ensures never_logs(call.payload)
  ensures sends_only(call, .allowlisted)
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestTrailingNewlineAndEmptyFile(t *testing.T) {
	if got := string(belayfmt.Format(&syntax.File{})); got != "" {
		t.Errorf("empty file formatted as %q, want empty", got)
	}
	got := formatSource(t, "fn f() -> T {}")
	if !strings.HasSuffix(got, "\n") {
		t.Errorf("output must end with a newline: %q", got)
	}
	if strings.HasSuffix(got, "\n\n") {
		t.Errorf("output must end with exactly one newline: %q", got)
	}
	if !strings.Contains(got, "fn f() -> T\n{}\n") {
		t.Errorf("empty body should collapse to {}:\n%s", got)
	}
}

func TestBodyIndentation(t *testing.T) {
	got := formatSource(t, `fn f() -> T
{
    let x = 1
    if x {
      x
    }
}
`)
	want := `fn f() -> T
{
  let x = 1
  if x {
    x
  }
}
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatLawsFixtureMatchesExpected(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "testdata", "laws.belay"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("..", "testdata", "laws.expected.belay"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := belayfmt.FormatSource("laws.belay", src)
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatSourcePropagatesErrors(t *testing.T) {
	if _, err := belayfmt.FormatSource("bad.belay", []byte("fn")); err == nil {
		t.Fatal("expected a parse error")
	}
}
