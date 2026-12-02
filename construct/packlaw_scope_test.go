package construct

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// These tests pin the two halves of P8-S2-5 at the construct boundary: a pack
// law must quantify over types the merged program declares, and it may not
// smuggle a receiver method past the vocabulary check. The auth pack's real law
// is the counterweight: an applied opaque head (`Route<StudentData>`) and a
// reflexive claim stay green.

const (
	packLawProv = "acme/auth@v0.1.0"
	packLawName = "acme/auth"
)

// packLawProgram constructs one pack-carried law file with the given body.
func packLawProgram(t *testing.T, body string) *Program {
	t.Helper()
	return Construct([]Source{{
		Name:     packLawName + "/src/auth.belay",
		Src:      []byte(body),
		Pack:     packLawProv,
		PackName: packLawName,
	}}, "demo")
}

// scopeError returns the first E_PACK_LAW_SCOPE on a file, or nil.
func scopeError(errs belayerr.List) *belayerr.Err {
	for _, e := range errs {
		if e.Code == belayerr.EPackLawScope {
			return e
		}
	}
	return nil
}

// TestPackLawQuantifierUnknownTypeRefused closes the B5-confirmed gap: an
// unapplied quantifier head that names nothing in the merged program is
// E_PACK_LAW_SCOPE, not a law silently quantifying over a vacuum.
func TestPackLawQuantifierUnknownTypeRefused(t *testing.T) {
	p := packLawProgram(t, `module auth exposing ()

law ghost_type:
  for r: NoSuchType
  r == r
`)
	e := scopeError(p.Files[0].Errors)
	if e == nil {
		t.Fatalf("want E_PACK_LAW_SCOPE for an unknown quantifier type, got: %v", p.Files[0].Errors)
	}
	text := e.Error()
	if !strings.Contains(text, "NoSuchType") {
		t.Errorf("diagnostic does not name the unknown type:\n%s", text)
	}
	if !strings.Contains(text, "ghost_type") {
		t.Errorf("diagnostic does not name the law:\n%s", text)
	}
	if !strings.Contains(text, packLawProv) {
		t.Errorf("diagnostic does not name the pack provenance:\n%s", text)
	}
}

// TestPackLawMemberCallRefused pins the refusal half of the dotted-callee rule:
// a claim whose callee is a receiver method is refused instead of being skipped
// as out-of-scope.
func TestPackLawMemberCallRefused(t *testing.T) {
	p := packLawProgram(t, `module auth exposing ()

law ghost_member:
  for r: Route<StudentData>
  r.ghost()
`)
	e := scopeError(p.Files[0].Errors)
	if e == nil {
		t.Fatalf("want E_PACK_LAW_SCOPE for a dotted claim, got: %v", p.Files[0].Errors)
	}
	text := e.Error()
	if !strings.Contains(text, "r.ghost") {
		t.Errorf("diagnostic does not name the dotted callee:\n%s", text)
	}
	if !strings.Contains(text, "ghost_member") {
		t.Errorf("diagnostic does not name the law:\n%s", text)
	}
	if !strings.Contains(text, packLawProv) {
		t.Errorf("diagnostic does not name the pack provenance:\n%s", text)
	}
}

// TestPackLawRealAuthScopeStaysGreen is the counterweight: the real auth pack
// law quantifies over an APPLIED head (`Route<StudentData>`), which is an
// opaque type scheme the scope rule does not descend into, and its claim is
// reflexive equality. Neither change may refuse it.
func TestPackLawRealAuthScopeStaysGreen(t *testing.T) {
	path := filepath.Join("..", "packs", "acme", "auth", "src", "laws.belay")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read real auth law: %v", err)
	}
	p := Construct([]Source{{
		Name:     packLawName + "/src/laws.belay",
		Src:      raw,
		Pack:     packLawProv,
		PackName: packLawName,
	}}, "demo")
	if e := scopeError(p.Files[0].Errors); e != nil {
		t.Fatalf("the real auth law must stay in scope, got:\n%s", e)
	}
}

// TestPackModuleCollisionNamesBothProvenances pins finding 3 for modules: when
// a pack module and a consumer module share a name, the E_COLLISION names the
// pack side as `pack@version (module, file)` and the consumer side as a
// consumer file. Both registration orders are exercised.
func TestPackModuleCollisionNamesBothProvenances(t *testing.T) {
	consumer := src("app/shared.belay", "module shared exposing ()\n")
	packed := Source{
		Name:     packLawName + "/src/shared.belay",
		Src:      []byte("module shared exposing ()\n"),
		Pack:     packLawProv,
		PackName: packLawName,
	}
	cases := []struct {
		name    string
		sources []Source
		second  int
	}{
		{"consumer-first", []Source{consumer, packed}, 1},
		{"pack-first", []Source{packed, consumer}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := Construct(tc.sources, "demo")
			errs := p.Files[tc.second].Errors
			e := findCollision(errs)
			if e == nil {
				t.Fatalf("want E_COLLISION, got: %v", errs)
			}
			text := e.Error()
			if !strings.Contains(text, packLawProv) {
				t.Errorf("diagnostic does not name the pack provenance:\n%s", text)
			}
			if !strings.Contains(text, "(module shared,") {
				t.Errorf("diagnostic does not name the pack module and file:\n%s", text)
			}
			if !strings.Contains(text, "app/shared.belay") {
				t.Errorf("diagnostic does not name the consumer file:\n%s", text)
			}
			if !strings.Contains(text, "consumer file") {
				t.Errorf("diagnostic does not mark the consumer provenance:\n%s", text)
			}
		})
	}
}

// findCollision returns the first E_COLLISION in a file's diagnostics.
func findCollision(errs belayerr.List) *belayerr.Err {
	for _, e := range errs {
		if e.Code == belayerr.ECollision {
			return e
		}
	}
	return nil
}
