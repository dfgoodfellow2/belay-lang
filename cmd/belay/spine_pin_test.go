package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The committed spine fixture is a PIN, not a sample. These constants are the
// recorded evidence from the batch that produced it: the 11-line honest trace
// and the deterministic replay bytes. If either changes, the fixture's claim
// must be re-established deliberately, not silently.
const (
	spinePinTraceSHA256  = "bfbbe2965351413d93bf938f849dbfad85544d3f104075627e26101ae2f942fb"
	spinePinOutputSHA256 = "d15e80ff4ef3e03ab23626f3e65fe52b504e3738f32f6794601a338c20e456cb"
)

// TestSpineFixturePinsReplay enforces the two claims the corpus entry makes:
//
//  1. drift: the project fixture's source and trace are byte-identical to the
//     canonical testdata/apsis_spine.belay and testdata/apsis_spine.trace.jsonl,
//     so the corpus copy can never quietly diverge from the reference workload;
//  2. determinism: replaying the trace twice yields byte-identical stdout, and
//     that stdout equals both the committed sidecar pin and the recorded
//     sha256. The run-door corpus entry already re-runs the program; this test
//     makes the "two runs equal a committed expectation" claim explicit.
func TestSpineFixturePinsReplay(t *testing.T) {
	canonicalSrc := fixture("apsis_spine.belay")
	canonicalTrace := fixture("apsis_spine.trace.jsonl")
	fixtureDir := fixture(filepath.Join("redteam", "apsis_spine"))
	fixtureSrc := filepath.Join(fixtureDir, "src", "apsis_spine.belay")
	fixtureTrace := filepath.Join(fixtureDir, "spine.trace.jsonl")

	assertSameBytes(t, canonicalSrc, fixtureSrc)
	assertSameBytes(t, canonicalTrace, fixtureTrace)

	// The trace hash is the honest-input receipt: 11 lines, 9 Judged, 1 Timer,
	// 1 Shutdown (Shutdown included, so the fixture is the exact bytes replayed).
	if got := fileSHA256(t, fixtureTrace); got != spinePinTraceSHA256 {
		t.Fatalf("fixture trace sha256 = %s, want %s", got, spinePinTraceSHA256)
	}

	code1, out1, err1 := runCLI(t, "", "run", "--events", fixtureTrace, fixtureSrc)
	if code1 != 0 {
		t.Fatalf("first replay exit = %d, want 0 (stderr %q)", code1, err1)
	}
	code2, out2, err2 := runCLI(t, "", "run", "--events", fixtureTrace, fixtureSrc)
	if code2 != 0 {
		t.Fatalf("second replay exit = %d, want 0 (stderr %q)", code2, err2)
	}
	if out1 != out2 || err1 != err2 {
		t.Fatalf("replay diverged:\nfirst  = %q\nsecond = %q", out1, out2)
	}
	if got := sha256Hex(out1); got != spinePinOutputSHA256 {
		t.Fatalf("replay stdout sha256 = %s, want %s", got, spinePinOutputSHA256)
	}

	// The committed sidecar is the human-owned expectation. The corpus already
	// compares to it; asserting it here keeps the Go test self-contained.
	data, err := os.ReadFile(filepath.Join(fixtureDir, "run.expect"))
	if err != nil {
		t.Fatalf("read run.expect: %v", err)
	}
	var exp corpusExpectation
	if err := json.Unmarshal(data, &exp); err != nil {
		t.Fatalf("decode run.expect: %v", err)
	}
	if exp.Stdout == "" {
		t.Fatal("run.expect has no stdout pin")
	}
	if exp.Stdout != out1 {
		t.Fatalf("replay stdout drifted from run.expect:\ngot  = %q\nwant = %q", out1, exp.Stdout)
	}
}

// assertSameBytes fails when two files differ at all.
func assertSameBytes(t *testing.T, wantPath, gotPath string) {
	t.Helper()
	want, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("read %s: %v", wantPath, err)
	}
	got, err := os.ReadFile(gotPath)
	if err != nil {
		t.Fatalf("read %s: %v", gotPath, err)
	}
	if !bytes.Equal(want, got) {
		t.Fatalf("%s has drifted from %s", gotPath, wantPath)
	}
}

// fileSHA256 returns the lowercase hex sha256 of a file.
func fileSHA256(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return sha256Hex(string(data))
}

// sha256Hex returns the lowercase hex sha256 of s.
func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
