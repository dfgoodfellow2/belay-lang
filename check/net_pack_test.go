package check_test

// NET-3: the belay/net pack — check-green sources + the manifest drift guard.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/pack"
)

const netPackDir = "../packs/belay/net"

func TestNetPackManifest(t *testing.T) {
	m, files, err := pack.LoadDir(netPackDir)
	if err != nil {
		t.Fatalf("load pack: %v", err)
	}
	if m.Name != "belay/net" || m.Version != "v0.1.0" {
		t.Fatalf("pack = %s %s, want belay/net v0.1.0", m.Name, m.Version)
	}
	if len(files) == 0 {
		t.Fatal("pack has no files")
	}
	if got := pack.ContentHash(files, m.World); got != m.ContentHash {
		t.Fatalf("content_hash drift: manifest %s, computed %s", m.ContentHash, got)
	}
}

func TestNetPackSourcesCheckGreen(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join(netPackDir, "src"))
	if err != nil {
		t.Fatalf("read src: %v", err)
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".belay" {
			continue
		}
		n++
		src, rerr := os.ReadFile(filepath.Join(netPackDir, "src", e.Name()))
		if rerr != nil {
			t.Fatalf("read %s: %v", e.Name(), rerr)
		}
		p := check.LoadProjectInWorld([]check.Source{{Name: e.Name(), Src: src}}, "local")
		if errs := p.AllErrors(); len(errs) != 0 {
			t.Fatalf("%s is not check-green: %v", e.Name(), errs)
		}
	}
	if n == 0 {
		t.Fatal("pack has no .belay sources")
	}
}
