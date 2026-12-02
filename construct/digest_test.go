package construct

import "testing"

// TestDigestStableAndOrderIndependent pins the MF-3 determinism item: the
// project digest is a hash of the sorted source set plus the world, so two
// loads of one file set agree regardless of the authored argument order.
func TestDigestStableAndOrderIndependent(t *testing.T) {
	a := src("alpha.belay", "module alpha exposing (n)\n\nfn n() -> Int\n{\n  1\n}\n")
	b := src("beta.belay", "module beta exposing (m)\n\nuse alpha\n\nfn m() -> Int\n{\n  alpha.n()\n}\n")

	one := Construct([]Source{a, b}, "demo").Digest()
	two := Construct([]Source{a, b}, "demo").Digest()
	shuffled := Construct([]Source{b, a}, "demo").Digest()

	if one == "" {
		t.Fatal("digest is empty")
	}
	if len(one) != 64 {
		t.Fatalf("digest = %q, want 64 hex chars", one)
	}
	if two != one {
		t.Fatalf("same file set digests differ: %q vs %q", one, two)
	}
	if shuffled != one {
		t.Fatalf("shuffled file set digest differs: %q vs %q", one, shuffled)
	}
}

// TestDigestChangedFileDiffers pins the other half: a changed byte changes the
// digest, and so does a changed world selection.
func TestDigestChangedFileDiffers(t *testing.T) {
	a := src("a.belay", "module a exposing ()\n")
	changed := src("a.belay", "module a exposing ()\n\nfn f() -> Int\n{\n  1\n}\n")
	base := Construct([]Source{a}, "demo").Digest()

	if got := Construct([]Source{changed}, "demo").Digest(); got == base {
		t.Fatalf("a changed file kept the digest %q", base)
	}
	if got := Construct([]Source{a}, "local").Digest(); got == base {
		t.Fatalf("a changed world kept the digest %q", base)
	}
	// The name participates too: same bytes under another display name is a
	// different construction input.
	if got := Construct([]Source{src("b.belay", string(a.Src))}, "demo").Digest(); got == base {
		t.Fatalf("a changed source name kept the digest %q", base)
	}
}
