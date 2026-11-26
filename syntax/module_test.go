package syntax_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

// TestParseModuleHeaderAndUses pins the M19 header: the module name, the
// authored expose order, and imports with and without an alias.
func TestParseModuleHeaderAndUses(t *testing.T) {
	src := `module users exposing (balance_of, Account, State)

use accounts
use orders as o

fn balance_of(id: Int) -> Int
{
  id
}
`
	f, err := syntax.Parse("users.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if f.Module == nil {
		t.Fatal("module header missing")
	}
	if f.Module.Name != "users" {
		t.Errorf("module name = %q, want users", f.Module.Name)
	}
	want := []string{"balance_of", "Account", "State"}
	if len(f.Module.Exposes) != len(want) {
		t.Fatalf("exposes = %v, want %v", f.Module.Exposes, want)
	}
	for i := range want {
		if f.Module.Exposes[i] != want[i] {
			t.Errorf("exposes = %v, want %v (authored order preserved)", f.Module.Exposes, want)
		}
	}
	if len(f.Uses) != 2 {
		t.Fatalf("uses = %v, want two", f.Uses)
	}
	if f.Uses[0].Name != "accounts" || f.Uses[0].Alias != "" {
		t.Errorf("first use = %+v, want accounts without alias", f.Uses[0])
	}
	if f.Uses[1].Name != "orders" || f.Uses[1].Alias != "o" {
		t.Errorf("second use = %+v, want orders as o", f.Uses[1])
	}
}

// TestModuleCanonicalFormat pins the canonical header block: one module line,
// then one line per import, then the declarations.
func TestModuleCanonicalFormat(t *testing.T) {
	src := `module users exposing (b, a)
use orders as o
use accounts
fn b() -> Int
{
  0
}
`
	out, err := belayfmt.FormatSource("users.belay", []byte(src))
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	want := `module users exposing (b, a)
use orders as o
use accounts

fn b() -> Int
{
  0
}
`
	if string(out) != want {
		t.Errorf("formatted =\n%s\nwant\n%s", out, want)
	}
	// Format is a fixed point.
	again, err := belayfmt.FormatSource("users.belay", out)
	if err != nil {
		t.Fatalf("reparse formatted: %v", err)
	}
	if string(again) != string(out) {
		t.Errorf("format not a fixed point:\nfirst:\n%s\nsecond:\n%s", out, again)
	}
}

// TestModuleEmptyExposeList allows a module that exposes nothing: routes and
// foreigns are legal declarations even though they are not module items.
func TestModuleEmptyExposeList(t *testing.T) {
	f, err := syntax.Parse("seam.belay", []byte("module seam exposing ()\n\nforeign net.to (url: String) -> Int\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if f.Module == nil || len(f.Module.Exposes) != 0 {
		t.Fatalf("module = %+v, want an empty expose list", f.Module)
	}
	out, err := belayfmt.FormatSource("seam.belay", []byte("module seam exposing ()\n\nforeign net.to (url: String) -> Int\n"))
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	if !strings.Contains(string(out), "module seam exposing ()") {
		t.Errorf("formatted header missing empty expose list:\n%s", out)
	}
}

// TestModuleFilenameMismatch makes the file the namespace: users.belay may not
// declare `module people`.
func TestModuleFilenameMismatch(t *testing.T) {
	_, err := syntax.Parse("users.belay", []byte("module people exposing ()\n"))
	if err == nil {
		t.Fatal("want E_PARSE for a module-name/filename mismatch")
	}
	e, ok := err.(*belayerr.Err)
	if !ok || e.Code != belayerr.EParse {
		t.Fatalf("error = %v, want E_PARSE", err)
	}
	if !strings.Contains(e.Msg, "does not match the file basename") {
		t.Errorf("message = %q", e.Msg)
	}
}

// TestModuleHeaderMustBeFirst rejects a module header after a declaration.
func TestModuleHeaderMustBeFirst(t *testing.T) {
	src := `fn f() -> Int
{
  0
}

module late exposing ()
`
	_, err := syntax.Parse("late.belay", []byte(src))
	if err == nil {
		t.Fatal("want E_PARSE for a late module header")
	}
	e, ok := err.(*belayerr.Err)
	if !ok || e.Code != belayerr.EParse {
		t.Fatalf("error = %v, want E_PARSE", err)
	}
	if !strings.Contains(e.Msg, "first declaration") {
		t.Errorf("message = %q", e.Msg)
	}
}

// TestDuplicateExposeAndUseQualifier pins the two deterministic header
// duplicates: one exposed name twice, one import qualifier twice.
func TestDuplicateExposeAndUseQualifier(t *testing.T) {
	_, err := syntax.Parse("users.belay", []byte("module users exposing (a, a)\n"))
	if err == nil || !strings.Contains(err.Error(), "duplicate exposed item") {
		t.Errorf("duplicate expose error = %v", err)
	}

	src := `module users exposing ()

use accounts as a
use orders as a
`
	_, err = syntax.Parse("users.belay", []byte(src))
	if err == nil || !strings.Contains(err.Error(), "duplicate import qualifier") {
		t.Errorf("duplicate qualifier error = %v", err)
	}
}
