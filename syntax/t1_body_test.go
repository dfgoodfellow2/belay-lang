package syntax_test

import (
	"testing"

	"github.com/belay-lang/belay/syntax"
)

// T-1: `body` is a contextual declaration keyword. A nominal body declaration
// parses like a record, and a route attaches it with the `body NAME` clause.
func TestParseBodyDeclAndRouteClause(t *testing.T) {
	src := []byte(`body NewClaim {
  name: Tainted<String>
  value: Int
}

role Admin

route POST /claims
  (p: Principal<Admin, Write>)
  body NewClaim
  -> Result<Int, LookupError>
{
  Result.ok(body.value)
}
`)
	f, err := syntax.Parse("t1.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(f.Decls) != 3 {
		t.Fatalf("decls = %d, want 3 (body, role, route)", len(f.Decls))
	}
	b, ok := f.Decls[0].(*syntax.BodyDecl)
	if !ok {
		t.Fatalf("decl 0 = %T, want *BodyDecl", f.Decls[0])
	}
	if b.Name != "NewClaim" || len(b.Fields) != 2 {
		t.Fatalf("body = %+v, want NewClaim with 2 fields", b)
	}
	if b.Fields[0].Name != "name" || b.Fields[0].Type.Name != "Tainted" {
		t.Fatalf("field 0 = %+v, want `name: Tainted<String>`", b.Fields[0])
	}
	r, ok := f.Decls[2].(*syntax.RouteDecl)
	if !ok {
		t.Fatalf("decl 2 = %T, want *RouteDecl", f.Decls[2])
	}
	if r.BodyType == nil || r.BodyType.Name != "NewClaim" {
		t.Fatalf("route body = %+v, want NewClaim", r.BodyType)
	}
}

// A field, parameter, or local may still be named `body`: the keyword is
// contextual, so only the declaration and route-clause positions are special.
func TestParseBodyIsContextual(t *testing.T) {
	src := []byte(`fn frame(body: String) -> String
{
  body
}
`)
	if _, err := syntax.Parse("ctx.belay", src); err != nil {
		t.Fatalf("`body` as a parameter must parse: %v", err)
	}
}

// Inline body sugar is deliberately not part of T-1; the diagnostic names the
// named-declaration repair.
func TestParseInlineBodyRejected(t *testing.T) {
	src := []byte(`route POST /x public_write body { v: Int } -> Int
{
  1
}
`)
	_, err := syntax.Parse("inline.belay", src)
	if err == nil {
		t.Fatalf("inline body must be refused")
	}
}
