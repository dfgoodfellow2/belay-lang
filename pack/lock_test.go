package pack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// closureOf builds a closure from alternating name, content-hash pairs. The
// lock writer reads only Name and Hash, so the other ResolvedPack fields stay
// empty; a real closure supplies them.
func closureOf(pairs ...string) *Closure {
	if len(pairs)%2 != 0 {
		panic("closureOf: pairs must be name, hash")
	}
	c := &Closure{ByName: make(map[string]*ResolvedPack, len(pairs)/2)}
	for i := 0; i < len(pairs); i += 2 {
		node := &ResolvedPack{Name: pairs[i], Hash: pairs[i+1]}
		c.ByName[node.Name] = node
		c.Packs = append(c.Packs, node)
	}
	return c
}

// readFileString reads path or fails the test.
func readFileString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// auditPathIn returns a path to `.belay-audit` under a fresh temp dir.
func auditPathIn(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), TrustAuditFile)
}

// TestWriteLockAddUpdateRemove pins the merge contract: a pin line becomes the
// canonical spelling at its position for an update, a stale pin is removed, a
// missing pin is appended sorted, and every non-pack line is preserved byte for
// byte.
func TestWriteLockAddUpdateRemove(t *testing.T) {
	path := auditPathIn(t)
	keep := digest('b')
	oldUpdate, newUpdate := digest('c'), digest('e')
	stale := digest('d')
	added := digest('f')
	original := "# consumer notes\n" +
		"trusted go.clean_attack hash " + digest('a') + "\n" +
		"\n" +
		"pack acme/keep " + keep + "\n" +
		"pack acme/update " + oldUpdate + "\n" +
		"pack acme/stale " + stale + "\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	closure := closureOf("acme/keep", keep, "acme/update", newUpdate, "acme/added", added)
	add, removed, unchanged, err := WriteLock(path, closure)
	if err != nil {
		t.Fatalf("WriteLock: %v", err)
	}
	if add != 1 || removed != 1 || unchanged != 1 {
		t.Fatalf("counts = added %d, removed %d, unchanged %d; want 1, 1, 1", add, removed, unchanged)
	}

	want := "# consumer notes\n" +
		"trusted go.clean_attack hash " + digest('a') + "\n" +
		"\n" +
		"pack acme/keep " + keep + "\n" +
		"pack acme/update " + newUpdate + "\n" +
		"pack acme/added " + added + "\n"
	if got := readFileString(t, path); got != want {
		t.Fatalf("locked file:\n%s\nwant:\n%s", got, want)
	}
}

// TestWriteLockIdempotentSecondRun pins that locking the same closure twice is
// byte-identical and reports no changes on the second run.
func TestWriteLockIdempotentSecondRun(t *testing.T) {
	path := auditPathIn(t)
	closure := closureOf(
		"acme/auth", digest('a'),
		"acme/http", digest('b'),
	)
	if _, _, _, err := WriteLock(path, closure); err != nil {
		t.Fatalf("first WriteLock: %v", err)
	}
	first := readFileString(t, path)

	add, removed, unchanged, err := WriteLock(path, closure)
	if err != nil {
		t.Fatalf("second WriteLock: %v", err)
	}
	if add != 0 || removed != 0 || unchanged != 2 {
		t.Fatalf("second counts = added %d, removed %d, unchanged %d; want 0, 0, 2", add, removed, unchanged)
	}
	if second := readFileString(t, path); second != first {
		t.Fatalf("second lock changed the file:\nfirst:\n%s\nsecond:\n%s", first, second)
	}
}

// TestWriteLockNoFileYet pins that a missing pin file is created: the audit file
// is the lockfile, and the first human-approved lock authors it.
func TestWriteLockNoFileYet(t *testing.T) {
	path := auditPathIn(t)
	hash := digest('a')
	add, removed, unchanged, err := WriteLock(path, closureOf("acme/auth", hash))
	if err != nil {
		t.Fatalf("WriteLock: %v", err)
	}
	if add != 1 || removed != 0 || unchanged != 0 {
		t.Fatalf("counts = %d, %d, %d; want 1, 0, 0", add, removed, unchanged)
	}
	want := "pack acme/auth " + hash + "\n"
	if got := readFileString(t, path); got != want {
		t.Fatalf("created file = %q, want %q", got, want)
	}
}

// TestWriteLockCanonicalSpelling pins that the alternate
// `pack <name> hash <sha256>` spelling is rewritten to the one canonical form.
func TestWriteLockCanonicalSpelling(t *testing.T) {
	path := auditPathIn(t)
	hash := digest('a')
	original := "pack acme/auth hash " + hash + "\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, unchanged, err := WriteLock(path, closureOf("acme/auth", hash))
	if err != nil {
		t.Fatalf("WriteLock: %v", err)
	}
	if unchanged != 1 {
		t.Fatalf("unchanged = %d, want 1", unchanged)
	}
	want := "pack acme/auth " + hash + "\n"
	if got := readFileString(t, path); got != want {
		t.Fatalf("canonical file = %q, want %q", got, want)
	}
}

// TestWriteLockMalformedPinRefusal pins that a malformed existing pin line
// refuses the whole lock before any write: the human must repair the file,
// never have a guess merged in.
func TestWriteLockMalformedPinRefusal(t *testing.T) {
	path := auditPathIn(t)
	original := "pack acme/auth sha256:deadbeef\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := WriteLock(path, closureOf("acme/auth", digest('a')))
	e := requireCode(t, err, belayerr.EPackManifest)
	if !strings.Contains(e.Error(), "pack") {
		t.Fatalf("diagnostic does not name the pack pin:\n%s", e.Error())
	}
	if got := readFileString(t, path); got != original {
		t.Fatalf("malformed pin file was modified:\n%s", got)
	}
}

// TestWriteLockEmptyClosureNoOp pins the no-op paths: an empty closure over a
// missing file creates nothing, and over a file with only non-pack lines it
// leaves the bytes untouched.
func TestWriteLockEmptyClosureNoOp(t *testing.T) {
	t.Run("missing_file", func(t *testing.T) {
		path := auditPathIn(t)
		add, removed, unchanged, err := WriteLock(path, closureOf())
		if err != nil {
			t.Fatalf("WriteLock: %v", err)
		}
		if add != 0 || removed != 0 || unchanged != 0 {
			t.Fatalf("counts = %d, %d, %d; want zeros", add, removed, unchanged)
		}
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Fatalf("empty closure created %s (stat err %v)", path, statErr)
		}
	})

	t.Run("non_pack_lines", func(t *testing.T) {
		path := auditPathIn(t)
		original := "# just a note\ntrusted go.clean_attack hash " + digest('a') + "\n"
		if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
			t.Fatal(err)
		}
		_, _, _, err := WriteLock(path, closureOf())
		if err != nil {
			t.Fatalf("WriteLock: %v", err)
		}
		if got := readFileString(t, path); got != original {
			t.Fatalf("non-pack file changed:\n%s", got)
		}
	})
}
