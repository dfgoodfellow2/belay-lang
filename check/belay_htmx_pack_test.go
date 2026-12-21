package check_test

// The belay/htmx pack: the example-content pack for the shipped htmx door.
// The manifest drift guard (a changed pack byte without a re-hashed manifest
// fails here, so the pack can never silently rot), every source check-green
// under the consumer checker, and the pack's zero-foreign claim pinned in
// both directions — the pack carries no foreign declaration, so admission's
// verifyManifestForeigns has nothing to flag, and this test proves absence is
// the shipped truth, not an accident of an empty listing.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/pack"
	"github.com/belay-lang/belay/syntax"
)

const belayHtmxPackDir = "../packs/belay/htmx"

// TestBelayHtmxPackManifest pins the manifest: pack.LoadDir parses and
// validates it, and the declared content_hash equals the hash recomputed over
// the files (the README is part of the file set, exactly as the other shipped
// packs hash it).
func TestBelayHtmxPackManifest(t *testing.T) {
	m, files, err := pack.LoadDir(belayHtmxPackDir)
	if err != nil {
		t.Fatalf("load pack: %v", err)
	}
	if m.Name != "belay/htmx" {
		t.Fatalf("pack name = %q, want belay/htmx", m.Name)
	}
	if m.Version != "v0.1.0" {
		t.Fatalf("pack version = %q, want v0.1.0", m.Version)
	}
	if got := pack.ContentHash(files, m.World); got != m.ContentHash {
		t.Fatalf("content_hash drift: manifest %s, computed %s\nre-hash the manifest after editing pack files",
			m.ContentHash, got)
	}
	if len(files) == 0 {
		t.Fatal("pack has no files")
	}
}

// TestBelayHtmxPackSourcesCheckGreen pins that the pack's source passes the
// consumer checker: the fragment route, the headers route, the fragment+count
// route — all three check-green with no grants beyond the source itself.
func TestBelayHtmxPackSourcesCheckGreen(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join(belayHtmxPackDir, "src"))
	if err != nil {
		t.Fatalf("read src: %v", err)
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".belay" {
			continue
		}
		n++
		path := filepath.Join(belayHtmxPackDir, "src", e.Name())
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

// TestBelayHtmxPackZeroForeigns pins the zero-foreign claim in both
// directions: the manifest's contents listing carries no `foreign` entry, and
// the pack's sources declare no foreign. Admission's verifyManifestForeigns
// therefore has nothing to flag — the enforcement from ae5bcdb (authored ==
// declaration) is vacuously satisfied by an honest empty set, and this test
// is what keeps "zero" the shipped state: a later foreign declaration must
// arrive with its contents entry and its re-hashed manifest, never silently.
func TestBelayHtmxPackZeroForeigns(t *testing.T) {
	m, files, err := pack.LoadDir(belayHtmxPackDir)
	if err != nil {
		t.Fatalf("load pack: %v", err)
	}
	for _, c := range m.Contents {
		if c.Kind == pack.KindForeign {
			t.Fatalf("contents carries a foreign entry %q; the htmx pack ships no foreign", c.Name)
		}
	}
	for _, f := range files {
		if filepath.Ext(f.Name) != ".belay" {
			continue
		}
		pf, perr := syntax.Parse(f.Name, f.Bytes)
		if perr != nil {
			t.Fatalf("parse %s: %v", f.Name, perr)
		}
		for _, d := range pf.Decls {
			if _, ok := d.(*syntax.ForeignDecl); ok {
				t.Fatalf("%s declares a foreign; the htmx pack ships no foreign and its manifest lists none", f.Name)
			}
		}
	}
}

// TestBelayHtmxPackSourceCount pins the pack's shape so a silent route drop
// (a rewritten file that lost an example) is a test failure, not a quiet
// shrink: one source, three routes.
func TestBelayHtmxPackSourceCount(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join(belayHtmxPackDir, "src"))
	if err != nil {
		t.Fatalf("read src: %v", err)
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".belay" {
			continue
		}
		n++
		src, rerr := os.ReadFile(filepath.Join(belayHtmxPackDir, "src", e.Name()))
		if rerr != nil {
			t.Fatalf("read %s: %v", e.Name(), rerr)
		}
		f, perr := syntax.Parse(e.Name(), src)
		if perr != nil {
			t.Fatalf("parse %s: %v", e.Name(), perr)
		}
		routes := 0
		for _, d := range f.Decls {
			if _, ok := d.(*syntax.RouteDecl); ok {
				routes++
			}
		}
		if routes != 3 {
			t.Fatalf("%s declares %d routes, want 3 (fragment, headers, fragment+count)", e.Name(), routes)
		}
	}
	if n != 1 {
		t.Fatalf("pack carries %d sources, want exactly 1 (src/htmx.belay)", n)
	}
}
