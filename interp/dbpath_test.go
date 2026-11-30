package interp

import (
	"path/filepath"
	"testing"
)

// TestResolveDBPath pins the RUN-3 confinement rule at the resolution layer.
func TestResolveDBPath(t *testing.T) {
	root := t.TempDir()
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("resolve root: %v", err)
	}

	prog := &Program{World: "local"}
	got, derr := prog.ResolveDBPath("app.sqlite", []string{resolvedRoot})
	if derr != nil {
		t.Fatalf("in-root path: %v", derr)
	}
	if want := filepath.Join(resolvedRoot, "app.sqlite"); got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}

	_, derr = prog.ResolveDBPath("../escape.sqlite", []string{resolvedRoot})
	if derr == nil || derr.Code != "E_FS_CONFINE" {
		t.Fatalf("escape = %v, want E_FS_CONFINE", derr)
	}

	// A project world with no roots cannot host a database file.
	_, derr = prog.ResolveDBPath("app.sqlite", nil)
	if derr == nil || derr.Code != "E_WORLD" {
		t.Fatalf("no roots = %v, want E_WORLD", derr)
	}

	// The demo world is the test surface: an explicit absolute path is the
	// harness affordance, while a relative path is still refused.
	demo := &Program{World: "demo"}
	abs := filepath.Join(resolvedRoot, "demo.sqlite")
	got, derr = demo.ResolveDBPath(abs, nil)
	if derr != nil || got != abs {
		t.Fatalf("demo absolute path = %q, %v; want %q", got, derr, abs)
	}
	if _, derr := demo.ResolveDBPath("rel.sqlite", nil); derr == nil {
		t.Fatal("demo relative path = nil error, want refusal")
	}
}
