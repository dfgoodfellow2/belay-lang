package construct

import (
	"testing"

	"github.com/belay-lang/belay/syntax"
)

// NET-1 layer (a) sub-step (ii): the hosts thread through the authority set.
func TestAuthorityHosts(t *testing.T) {
	src := []byte(`module app exposing ()

capability HttpNet: Net hosts ["api.github.com", "api.example.com"]

capability DbCapability: DbRead, DbWrite
`)
	f, err := syntax.Parse("app.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	auth := AuthorityFor(f.Decls, syntax.DeclSites(src))
	got := auth.HostsOf("HttpNet")
	want := []string{"api.github.com", "api.example.com"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("HttpNet hosts = %v, want %v", got, want)
	}
	if h := auth.HostsOf("DbCapability"); len(h) != 0 {
		t.Fatalf("DbCapability hosts = %v, want none", h)
	}
	if h := auth.HostsOf("NoSuch"); h != nil {
		t.Fatalf("unknown capability hosts = %v, want nil", h)
	}
}

func TestAuthorityHostsProjectMerge(t *testing.T) {
	// The project merge combines per-file capability tables first-wins; each
	// file's capabilities (and their hosts) survive into the project table.
	a := []byte("module alpha exposing ()\n\ncapability NetA: Net hosts [\"a.example\"]\n")
	b := []byte("module beta exposing ()\n\ncapability NetB: Net hosts [\"b.example\"]\n")
	fa, _ := syntax.Parse("alpha.belay", a)
	fb, _ := syntax.Parse("beta.belay", b)

	dst := newAuthorityTable()
	MergeAuthority(dst, AuthorityFor(fa.Decls, syntax.DeclSites(a)))
	MergeAuthority(dst, AuthorityFor(fb.Decls, syntax.DeclSites(b)))

	if h := dst.HostsOf("NetA"); len(h) != 1 || h[0] != "a.example" {
		t.Fatalf("NetA hosts after merge = %v, want [a.example]", h)
	}
	if h := dst.HostsOf("NetB"); len(h) != 1 || h[0] != "b.example" {
		t.Fatalf("NetB hosts after merge = %v, want [b.example]", h)
	}
}

func TestAuthorityNetConfig(t *testing.T) {
	src := []byte(`module app exposing ()

capability HttpNet: Net hosts ["a.example"] max_response_bytes 4096 connect_timeout_ms 500 total_timeout_ms 1000
`)
	f, err := syntax.Parse("app.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	auth := AuthorityFor(f.Decls, syntax.DeclSites(src))
	maxB, conn, tot, ok := auth.NetConfigOf("HttpNet")
	if !ok || maxB != 4096 || conn != 500 || tot != 1000 {
		t.Fatalf("NetConfigOf = %d/%d/%d/%v, want 4096/500/1000/true", maxB, conn, tot, ok)
	}
	if _, _, _, ok := auth.NetConfigOf("DbCapability"); ok {
		t.Fatal("DbCapability reported a net config")
	}
}
