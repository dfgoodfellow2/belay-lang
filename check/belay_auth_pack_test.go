package check_test

// AP-4: the belay/auth template pack. Every source is check-green, and the
// pack.manifest is a valid pack/v1 whose content_hash matches the exact bytes
// on disk (the drift guard — a changed template byte without a re-hashed
// manifest fails here, so the pack can never silently rot).

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/pack"
	"github.com/belay-lang/belay/syntax"
)

const belayAuthPackDir = "../packs/belay/auth"

// TestBelayAuthPackManifest pins the manifest: pack.LoadDir parses and validates
// it, and the declared content_hash equals the hash recomputed over the files.
func TestBelayAuthPackManifest(t *testing.T) {
	m, files, err := pack.LoadDir(belayAuthPackDir)
	if err != nil {
		t.Fatalf("load pack: %v", err)
	}
	if m.Name != "belay/auth" {
		t.Fatalf("pack name = %q, want belay/auth", m.Name)
	}
	if m.Version != "v0.1.0" {
		t.Fatalf("pack version = %q, want v0.1.0", m.Version)
	}
	if got := pack.ContentHash(files, m.World); got != m.ContentHash {
		t.Fatalf("content_hash drift: manifest %s, computed %s\nrun the manifest helper after editing pack files",
			m.ContentHash, got)
	}
	if len(files) == 0 {
		t.Fatal("pack has no files")
	}
}

// TestBelayAuthPackSourcesCheckGreen pins that every pack source passes the
// consumer checker: the login template, the revocation flows, the device
// exchange.
func TestBelayAuthPackSourcesCheckGreen(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join(belayAuthPackDir, "src"))
	if err != nil {
		t.Fatalf("read src: %v", err)
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".belay" {
			continue
		}
		n++
		path := filepath.Join(belayAuthPackDir, "src", e.Name())
		src, rerr := os.ReadFile(path)
		if rerr != nil {
			t.Fatalf("read %s: %v", e.Name(), rerr)
		}
		f, perr := syntax.Parse(e.Name(), src)
		if perr != nil {
			t.Fatalf("parse %s: %v", e.Name(), perr)
		}
		res := check.Check(src, f)
		if len(res.Errors) != 0 {
			t.Fatalf("%s is not check-green: %v", e.Name(), res.Errors)
		}
	}
	if n == 0 {
		t.Fatal("pack has no .belay sources")
	}
}
