package syntax_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

// TestParseUsePack pins PK-3's admission notation: `use pack OWNER/IDENT as
// ALIAS` is a header statement whose alias, name, line, and column are carried
// on File.UsePacks. It is not a UseDecl: a pack is a content-addressed unit,
// not a local module namespace.
func TestParseUsePack(t *testing.T) {
	src := `module app exposing ()

use pack acme/auth as auth

fn main() -> Int
{
  1
}
`
	f, err := syntax.Parse("app.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if f.Module == nil || f.Module.Name != "app" {
		t.Fatalf("module = %+v, want app", f.Module)
	}
	if len(f.Uses) != 0 {
		t.Errorf("Uses = %v, want none: a pack is not a plain import", f.Uses)
	}
	if len(f.UsePacks) != 1 {
		t.Fatalf("UsePacks = %v, want one", f.UsePacks)
	}
	u := f.UsePacks[0]
	if u.Name != "acme/auth" {
		t.Errorf("name = %q, want acme/auth", u.Name)
	}
	if u.Alias != "auth" {
		t.Errorf("alias = %q, want auth", u.Alias)
	}
	if u.Line != 3 || u.Col != 1 {
		t.Errorf("position = %d:%d, want 3:1 (the `use` token)", u.Line, u.Col)
	}
}

// TestUsePackNotationRefusals pins the three canonical shape defects as
// E_PACK_NOTATION with the canonical spelling in the hints. The code is
// deliberately not E_PARSE: the statement is recognizable as a pack use, so
// the repair is one edit to the notation, not a re-learning of the grammar.
func TestUsePackNotationRefusals(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		line    int
		col     int
		mention string
		hint    string
	}{
		{
			name: "missing_alias",
			src: `module app exposing ()

use pack acme/auth
`,
			line:    3,
			col:     1,
			mention: "use pack acme/auth",
			hint:    "use pack <owner/ident> as <alias>",
		},
		{
			name: "three_segments",
			src: `module app exposing ()

use pack a/b/c as auth
`,
			line:    3,
			col:     10,
			mention: "use pack a/b/c",
			hint:    "exactly two segments",
		},
		{
			name: "duplicate_alias",
			src: `module app exposing ()

use pack acme/auth as auth
use pack acme/http as auth
`,
			line:    4,
			col:     1,
			mention: "use pack acme/http as auth",
			hint:    "already bound at 3:1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := syntax.Parse("app.belay", []byte(tc.src))
			if err == nil {
				t.Fatal("want E_PACK_NOTATION")
			}
			e, ok := err.(*belayerr.Err)
			if !ok {
				t.Fatalf("error = %T %v, want *errors.Err", err, err)
			}
			if e.Code != belayerr.EPackNotation {
				t.Fatalf("code = %s, want E_PACK_NOTATION\n%s", e.Code, e.Error())
			}
			if e.Line != tc.line || e.Col != tc.col {
				t.Errorf("position = %d:%d, want %d:%d\n%s",
					e.Line, e.Col, tc.line, tc.col, e.Error())
			}
			text := e.Error()
			if !strings.Contains(text, tc.mention) {
				t.Errorf("diagnostic does not name the offending form %q:\n%s",
					tc.mention, text)
			}
			if !strings.Contains(text, tc.hint) {
				t.Errorf("diagnostic does not carry the canonical hint %q:\n%s",
					tc.hint, text)
			}
		})
	}
}

// TestUsePackNameIsStillAnImport pins the lexical boundary: `pack` is only a
// pack declaration when a slash-bearing path follows it. Bare `use pack` and
// aliased `use pack as p` remain ordinary module imports of a module literally
// named `pack`.
func TestUsePackNameIsStillAnImport(t *testing.T) {
	src := `module app exposing ()

use pack
use pack as p

fn main() -> Int
{
  1
}
`
	f, err := syntax.Parse("app.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(f.UsePacks) != 0 {
		t.Fatalf("UsePacks = %v, want none: `pack` without a path is a module name", f.UsePacks)
	}
	if len(f.Uses) != 2 {
		t.Fatalf("Uses = %v, want two plain imports", f.Uses)
	}
	if f.Uses[0].Name != "pack" || f.Uses[0].Alias != "" {
		t.Errorf("first use = %+v, want module pack without alias", f.Uses[0])
	}
	if f.Uses[1].Name != "pack" || f.Uses[1].Alias != "p" {
		t.Errorf("second use = %+v, want module pack as p", f.Uses[1])
	}
}

// TestUsePackFormatRoundTrip pins the canonical header order: module, plain
// imports, then pack admissions. Format is a fixed point over the emitted pack
// line, so the formatter and parser agree on the one notation.
func TestUsePackFormatRoundTrip(t *testing.T) {
	src := `module app exposing ()
use orders as o
use pack acme/auth as auth

fn main() -> Int
{
  1
}
`
	out, err := belayfmt.FormatSource("app.belay", []byte(src))
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	want := `module app exposing ()
use orders as o
use pack acme/auth as auth

fn main() -> Int
{
  1
}
`
	if string(out) != want {
		t.Errorf("formatted =\n%s\nwant\n%s", out, want)
	}
	again, err := belayfmt.FormatSource("app.belay", out)
	if err != nil {
		t.Fatalf("reparse formatted: %v", err)
	}
	if string(again) != string(out) {
		t.Errorf("format not a fixed point:\nfirst:\n%s\nsecond:\n%s", out, again)
	}
}
