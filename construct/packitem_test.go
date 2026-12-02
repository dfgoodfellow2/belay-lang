package construct

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// packItemPackSrc is one admitted pack module with one exposed and one
// unexposed declaration. Exposure is the pack author's decision, so the two
// functions pin both halves of ResolvePackItem.
const packItemPackSrc = `module auth exposing (mint)

fn mint() -> Int
{
  1
}

fn secret() -> Int
{
  2
}
`

// packItemConsumerSrc imports the pack under the alias `auth`, the only door to
// its items. The construct registers the alias from the `use pack` statement and
// the pack source's PackName provenance.
const packItemConsumerSrc = `module app exposing (main)

use pack acme/auth as auth

fn main() -> Int
{
  auth.mint()
}
`

// packItemProgram builds the minimal pack-admitted construct: a consumer file
// plus one pack file tagged with its `name@version` and two-segment provenance.
func packItemProgram(t *testing.T) *Program {
	t.Helper()
	p := Construct([]Source{
		src("app.belay", packItemConsumerSrc),
		{
			Name:     "acme/auth/src/auth.belay",
			Src:      []byte(packItemPackSrc),
			Pack:     "acme/auth@v0.1.0",
			PackName: "acme/auth",
		},
	}, "demo")
	return p
}

// TestResolvePackItemExposed: an exposed item cited through the pack alias
// resolves to its declaring module and carries the pack provenance.
func TestResolvePackItemExposed(t *testing.T) {
	p := packItemProgram(t)
	ctx := p.Context(fileNamed(t, p, "app.belay"))
	if ctx == nil {
		t.Fatal("consumer file has no resolution context")
	}
	if !ctx.IsPackAlias("auth") {
		t.Fatal("`auth` is not registered as a pack alias")
	}

	mod, kind, err := ctx.ResolvePackItem("auth", "mint", 6, 3)
	if err != nil {
		t.Fatalf("exposed pack item = %v, want nil", err)
	}
	if mod == nil || mod.Name != "auth" {
		t.Fatalf("declaring module = %+v, want auth", mod)
	}
	if kind != "fn" {
		t.Fatalf("item kind = %q, want fn", kind)
	}
	if mod.PackRef() != "acme/auth@v0.1.0" {
		t.Fatalf("pack provenance = %q, want acme/auth@v0.1.0", mod.PackRef())
	}
}

// TestResolvePackItemUnexposed: an item the pack module does not expose is
// E_PRIVATE, and the diagnostic names the pack provenance so the reader knows
// only the pack author can widen the expose list.
func TestResolvePackItemUnexposed(t *testing.T) {
	p := packItemProgram(t)
	ctx := p.Context(fileNamed(t, p, "app.belay"))

	mod, _, err := ctx.ResolvePackItem("auth", "secret", 6, 3)
	if err == nil {
		t.Fatal("unexposed pack item must not resolve")
	}
	if err.Code != belayerr.EPrivate {
		t.Fatalf("code = %s, want E_PRIVATE", err.Code)
	}
	if mod == nil || mod.Name != "auth" {
		t.Fatalf("declaring module = %+v, want auth", mod)
	}
	text := err.Error()
	if !strings.Contains(text, "acme/auth@v0.1.0") {
		t.Fatalf("diagnostic does not name the pack provenance:\n%s", text)
	}
	if !strings.Contains(text, "auth.secret") {
		t.Fatalf("diagnostic does not name the qualified citation:\n%s", text)
	}
}

// TestResolvePackItemUnknown: a name no module in the pack declares is
// E_UNMATCHED_WORD, and the candidates name what the pack does expose.
func TestResolvePackItemUnknown(t *testing.T) {
	p := packItemProgram(t)
	ctx := p.Context(fileNamed(t, p, "app.belay"))

	_, _, err := ctx.ResolvePackItem("auth", "missing", 6, 3)
	if err == nil {
		t.Fatal("unknown pack item must not resolve")
	}
	if err.Code != belayerr.EUnmatchedWord {
		t.Fatalf("code = %s, want E_UNMATCHED_WORD", err.Code)
	}
	text := err.Error()
	if !strings.Contains(text, "acme/auth@v0.1.0") {
		t.Fatalf("diagnostic does not name the pack:\n%s", text)
	}
	if !strings.Contains(text, "mint") {
		t.Fatalf("diagnostic does not name the exposed candidate:\n%s", text)
	}
}
