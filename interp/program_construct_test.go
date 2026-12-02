package interp

import (
	"bytes"
	"testing"

	"github.com/belay-lang/belay/construct"
)

// TestLoadProgramCrossFile pins the CONSTRUCT consumption: the interpreter
// loads every declaration project-wide, so a qualified call into another
// module resolves and executes. Before MF-2 the runtime saw one file and the
// qualified callee was an unknown symbol.
func TestLoadProgramCrossFile(t *testing.T) {
	cp := construct.Construct([]construct.Source{
		{Name: "math.belay", Src: []byte(`module math exposing (double)

fn double(n: Int) -> Int
{
  n + n
}
`)},
		{Name: "app.belay", Src: []byte(`module app exposing (main)

use math

fn main() -> Int
{
  math.double(21)
}
`)},
	}, "demo")
	prog, err := LoadProgram(cp)
	if err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if len(prog.Fns) != 2 {
		t.Fatalf("functions = %d, want 2 (project-wide)", len(prog.Fns))
	}
	if !prog.IsSelfQualifier("math") {
		t.Fatal("the project-wide qualifier set must include every module name")
	}
	var buf bytes.Buffer
	in := New(prog, NewGym(1, &buf), Options{})
	v, rerr := in.RunEntry()
	if rerr != nil {
		t.Fatalf("RunEntry: %v", rerr)
	}
	if v != IntValue(42) {
		t.Fatalf("entry = %v, want 42", v)
	}
}

// TestLoadProgramSingleFileIsomorphic: a one-source construct produces the
// same runtime tables the old one-file loader produced. The single-file path is
// a project of one.
func TestLoadProgramSingleFileIsomorphic(t *testing.T) {
	src := []byte(`module app exposing (main)

fn main() -> Int
{
  7
}
`)
	cp := construct.Construct([]construct.Source{{Name: "app.belay", Src: src}}, "demo")
	prog, err := LoadProgram(cp)
	if err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if len(prog.Fns) != 1 || len(prog.Order) != 1 {
		t.Fatalf("single-file tables = %d fns / %d order, want 1/1", len(prog.Fns), len(prog.Order))
	}
	if !prog.IsSelfQualifier("app") {
		t.Fatal("a module file may qualify its own items")
	}
}
