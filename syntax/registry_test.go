package syntax_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

func TestValidRegistryVersion(t *testing.T) {
	tests := []struct {
		version string
		ok      bool
	}{
		{"v0.4.1", true},
		{"v1.0.0", true},
		{"v12.34.56", true},
		{"0.4.1", false},
		{"v0.4", false},
		{"v0.4.1.2", false},
		{"v0..1", false},
		{"vX.Y.Z", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := syntax.ValidRegistryVersion(tt.version); got != tt.ok {
			t.Errorf("ValidRegistryVersion(%q) = %v, want %v", tt.version, got, tt.ok)
		}
	}
}

func TestCheckRegistryValidFixture(t *testing.T) {
	src := readFixture(t, "verbs.belay")
	f, err := syntax.Parse("verbs.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if errs := syntax.CheckRegistry(src, f); len(errs) != 0 {
		t.Fatalf("valid registry reported errors: %v", errs)
	}
}

func TestCheckRegistryDuplicateVerb(t *testing.T) {
	src := `verb a():
  ensures b()

verb a():
  ensures c()
`
	f, err := syntax.Parse("dup.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	errs := syntax.CheckRegistry([]byte(src), f)
	if len(errs) != 1 {
		t.Fatalf("errors = %d, want 1: %v", len(errs), errs)
	}
	e := errs[0]
	if e.Code != belayerr.ECollision {
		t.Errorf("code = %s, want %s", e.Code, belayerr.ECollision)
	}
	if e.Line != 4 || e.Col != 1 {
		t.Errorf("position = %d:%d, want 4:1", e.Line, e.Col)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{"first declared at 1:1", "append-only"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
}

func TestCheckRegistryUseBeforeDefine(t *testing.T) {
	src := readFixture(t, "registry_use_before.belay")
	f, err := syntax.Parse("registry_use_before.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	errs := syntax.CheckRegistry(src, f)
	if len(errs) != 1 {
		t.Fatalf("errors = %d, want 1: %v", len(errs), errs)
	}
	e := errs[0]
	if e.Code != belayerr.EParse {
		t.Errorf("code = %s, want %s", e.Code, belayerr.EParse)
	}
	if e.Line != 6 || e.Col != 1 {
		t.Errorf("position = %d:%d, want 6:1", e.Line, e.Col)
	}
	if !strings.Contains(e.Msg, "use before define") {
		t.Errorf("message = %q, want use-before-define", e.Msg)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{"append-only", "move `b` above `a`"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
}

func TestCheckRegistrySelfReference(t *testing.T) {
	src := `verb a():
  ensures a()
`
	f, err := syntax.Parse("self.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	errs := syntax.CheckRegistry([]byte(src), f)
	if len(errs) != 1 {
		t.Fatalf("errors = %d, want 1: %v", len(errs), errs)
	}
	if errs[0].Code != belayerr.EParse || !strings.Contains(errs[0].Msg, "cites itself") {
		t.Errorf("diagnostic = %v, want E_PARSE self-reference", errs[0])
	}
}

func TestParseRejectsNonSemverVersion(t *testing.T) {
	src := "registry acme/auth 0.4.1\n\nverb a():\n  ensures b()\n"
	_, err := syntax.Parse("bad.belay", []byte(src))
	if err == nil {
		t.Fatal("expected a parse error")
	}
	e, ok := err.(*belayerr.Err)
	if !ok {
		t.Fatalf("err = %T, want *belayerr.Err", err)
	}
	if e.Code != belayerr.EParse {
		t.Errorf("code = %s, want %s", e.Code, belayerr.EParse)
	}
	if e.Line != 1 || e.Col != 20 {
		t.Errorf("position = %d:%d, want 1:20", e.Line, e.Col)
	}
	if !strings.Contains(e.Msg, "vSEMVER") {
		t.Errorf("message = %q, want vSEMVER", e.Msg)
	}
}
