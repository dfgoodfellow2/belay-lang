package fmt_test

import (
	"testing"

	belayfmt "github.com/belay-lang/belay/fmt"
)

// TestModuleHeaderWithPackUse pins the PK-3 header block: pack admissions are
// emitted after the plain `use` lines, in authored order, as part of the same
// header block. The output is a fixed point, so a formatted pack use parses
// back to the same bytes.
func TestModuleHeaderWithPackUse(t *testing.T) {
	src := `module app exposing (main)

use orders as o
use pack acme/auth as auth
use pack acme/http as http

fn main() -> Int
{
  1
}
`
	out, err := belayfmt.FormatSource("app.belay", []byte(src))
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	want := `module app exposing (main)
use orders as o
use pack acme/auth as auth
use pack acme/http as http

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
