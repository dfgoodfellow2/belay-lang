package pack

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestResolveForLockFreshDependency pins PK-4's central behavior: locking is
// where a pin is created, so a freshly vendored dependency with no consumer pin
// must resolve. The manifest's own content hash is still checked.
func TestResolveForLockFreshDependency(t *testing.T) {
	rootDir := t.TempDir()
	httpDir := t.TempDir()

	httpHash := writePackTree(t, httpDir, "acme/http", "v0.2.0", "demo",
		map[string]string{"src/http.belay": "module http exposing ()\n"}, nil)
	rootHash := writePackTree(t, rootDir, "acme/auth", "v0.4.1", "demo",
		map[string]string{"src/auth.belay": "module auth exposing ()\n"},
		[]Requirement{{Name: "acme/http", ContentHash: httpHash, Version: "v0.2.0"}})

	// No PinSet is supplied at all: ResolveForLock must not consult pins.
	closure, err := ResolveForLock(rootDir, "acme/auth", DirMap{"acme/http": httpDir})
	if err != nil {
		t.Fatalf("ResolveForLock: %v", err)
	}
	if len(closure.Packs) != 2 {
		t.Fatalf("closure has %d nodes, want 2", len(closure.Packs))
	}
	hashes := closure.Hashes()
	if hashes["acme/auth"] != rootHash || hashes["acme/http"] != httpHash {
		t.Fatalf("closure hashes = %v, want auth %s and http %s", hashes, rootHash, httpHash)
	}
}

// TestResolveForLockTransitiveRequires pins that the lock walk follows requires
// transitively, so the written pin set is the whole closure, not just the roots
// the project uses directly.
func TestResolveForLockTransitiveRequires(t *testing.T) {
	rootDir := t.TempDir()
	midDir := t.TempDir()
	leafDir := t.TempDir()

	leafHash := writePackTree(t, leafDir, "acme/leaf", "v0.0.1", "demo",
		map[string]string{"src/leaf.belay": "module leaf exposing ()\n"}, nil)
	midHash := writePackTree(t, midDir, "acme/mid", "v0.1.0", "demo",
		map[string]string{"src/mid.belay": "module mid exposing ()\n"},
		[]Requirement{{Name: "acme/leaf", ContentHash: leafHash}})
	rootHash := writePackTree(t, rootDir, "acme/auth", "v0.4.1", "demo",
		map[string]string{"src/auth.belay": "module auth exposing ()\n"},
		[]Requirement{{Name: "acme/mid", ContentHash: midHash}})

	closure, err := ResolveForLock(rootDir, "acme/auth", DirMap{"acme/mid": midDir, "acme/leaf": leafDir})
	if err != nil {
		t.Fatalf("ResolveForLock: %v", err)
	}
	if len(closure.Packs) != 3 {
		t.Fatalf("closure has %d nodes, want 3: %v", len(closure.Packs), closure.Hashes())
	}
	hashes := closure.Hashes()
	for name, want := range map[string]string{
		"acme/auth": rootHash,
		"acme/mid":  midHash,
		"acme/leaf": leafHash,
	} {
		if hashes[name] != want {
			t.Fatalf("%s hash = %q, want %q", name, hashes[name], want)
		}
	}
}

// TestResolveForLockRequiresHashMismatch pins that the pin-free read is still
// honest: a parent that declares one child hash and vendors another is refused
// with E_PACK_HASH_MISMATCH naming both, so locking never records a lie.
func TestResolveForLockRequiresHashMismatch(t *testing.T) {
	rootDir := t.TempDir()
	httpDir := t.TempDir()

	httpHash := writePackTree(t, httpDir, "acme/http", "v0.2.0", "demo",
		map[string]string{"src/http.belay": "module http exposing ()\n"}, nil)
	declared := digest('9')
	if declared == httpHash {
		t.Fatal("test needs two different hashes")
	}
	writePackTree(t, rootDir, "acme/auth", "v0.4.1", "demo",
		map[string]string{"src/auth.belay": "module auth exposing ()\n"},
		[]Requirement{{Name: "acme/http", ContentHash: declared}})

	_, err := ResolveForLock(rootDir, "acme/auth", DirMap{"acme/http": httpDir})
	e := requireCode(t, err, belayerr.EPackHashMismatch)
	if !strings.Contains(e.Error(), "acme/http") {
		t.Fatalf("diagnostic does not name the child:\n%s", e.Error())
	}
	if !strings.Contains(e.Error(), declared) || !strings.Contains(e.Error(), httpHash) {
		t.Fatalf("diagnostic does not name both hashes:\n%s", e.Error())
	}
}

// TestResolveForLockTrustFileRefusal pins that the entry check is unchanged by
// the pin-free door: a trust file anywhere in the vendored tree is refused
// before hashing, whether or not the consumer has a pin.
func TestResolveForLockTrustFileRefusal(t *testing.T) {
	rootDir := t.TempDir()
	rootHash := writePackTree(t, rootDir, "acme/auth", "v0.4.1", "demo",
		map[string]string{"src/auth.belay": "module auth exposing ()\n"}, nil)
	writePackFile(t, rootDir, "nested/.belay-audit", "pack acme/auth "+rootHash+"\n")

	_, err := ResolveForLock(rootDir, "acme/auth", DirMap{})
	e := requireCode(t, err, belayerr.EPackTrustFile)
	if !strings.Contains(e.Error(), "nested/.belay-audit") {
		t.Fatalf("diagnostic does not name the trust file:\n%s", e.Error())
	}
}

// TestResolveForLockRootNameMismatch pins P8-S1-1 at the lock door: a vendored
// tree whose manifest names a different pack is refused before any pin could be
// written, naming both the requested and the actual name.
func TestResolveForLockRootNameMismatch(t *testing.T) {
	rootDir := t.TempDir()
	writePackTree(t, rootDir, "acme/evil", "v1.0.0", "demo",
		map[string]string{"src/evil.belay": "module evil exposing ()\n"}, nil)

	_, err := ResolveForLock(rootDir, "acme/auth", DirMap{})
	e := requireCode(t, err, belayerr.EPackManifest)
	text := e.Error()
	if !strings.Contains(text, "acme/auth") || !strings.Contains(text, "acme/evil") {
		t.Fatalf("diagnostic does not name both names:\n%s", text)
	}
}
