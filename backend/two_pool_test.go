package backend

// C2-2: the two-pool fix. Every aggregate store dispatches on the region tag,
// so a region value can no longer be smuggled into an RC aggregate (and dangle
// when the bump block dies) and an RC value can no longer hide inside a region
// (and leak past the wholesale free). These tests drive the dispatch seams from
// C — the same constructors and update sites the emitter lowers to — and pin
// the two observable properties the fix exists for:
//
//   1. CROSSING A POOL BOUNDARY COPIES. The destination owns a deep copy, so
//      mutating either side leaves the other untouched and the backing arrays
//      are pointer-distinct.
//   2. THE COPY OUTLIVES ITS SOURCE. A value copied out of a region remains
//      valid after `free_region`, because no pointer into the bump block
//      survived the copy.
//
// The harness is compiled against the embedded runtime exactly as Build does,
// so a compile failure here is a runtime compile failure. TestRCNoFreeByteIdentity
// compiles the same harness a second time with -DBEL_RC_NO_FREE and requires
// byte-identical output: reclamation is a memory mechanism, not a program
// behavior, so the two builds must be indistinguishable.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// rcHarnessModes is every mode the two-pool harness understands. The ASan
// target, the no-free identity test, and the behavioral tests all drive this
// same set, so a new seam is added in exactly one place.
var rcHarnessModes = []string{"out", "in", "append", "get", "set", "drop"}

// rcModeMarker is the canonical evidence line for each mode. A sanitizer run
// that silently returned before doing the work would still be "clean"; the
// marker makes the pass non-vacuous.
var rcModeMarker = map[string]string{
	"out":    "out distinct=1",
	"in":     "in distinct=1",
	"append": "append_in distinct=1",
	"get":    "get distinct=1",
	"set":    "set_in distinct=1",
	"drop":   "drop value=5",
}

// rcHarnessC is a direct C harness over the region/RC boundary. Modes:
//
//	out    — a region list stored into an RC list: copy OUT.
//	in     — an RC list stored into a region list: copy IN.
//	append — a list append whose new element crosses the boundary in each
//	         direction (region list + RC element, RC list + region element).
//	get    — bel_map_get on a region map: the Result payload is copied OUT.
//	set    — bel_map_set crossing the boundary in each direction.
//	drop   — dup/drop reclamation and the region no-op.
//
// The output deliberately never prints an address: the free and no-free builds
// must be byte-identical, and ASLR would make a raw pointer useless anyway.
// Pointer identity is reported as a boolean instead.
const rcHarnessC = `#include "belay_rt.h"

#include <inttypes.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static bel_gym G;

/* mk_list builds a one-element list in the requested pool. A NULL arena is the
 * RC tier; a non-NULL arena is a bump block. */
static bel_val mk_list(bel_arena *a, int64_t n) {
    bel_val item = bel_int(a, n);
    return bel_list(a, &item, 1);
}

/* same_items reports whether two lists share a backing array. It is the
 * pointer-inequality assertion without leaking an address into stdout. */
static int same_items(bel_val x, bel_val y) {
    return x.items == y.items;
}

/* out: a region value stored into an RC aggregate must be deep-copied OUT, so
 * the RC copy owns its own array and survives the region's wholesale free. */
static void mode_out(void) {
    bel_arena *a = bel_arena_new(&G, 4096, 0, 0);
    bel_val inner = mk_list(a, 7);
    bel_val outer = bel_list(NULL, &inner, 1); /* transfer: copy OUT */
    bel_val copy = outer.items[0];

    printf("out distinct=%d src_region=%d copy_region=%d\n",
           !same_items(copy, inner), inner.region != NULL, copy.region != NULL);

    copy.items[0].i = 99;
    printf("out mutate_copy src=%" PRId64 " copy=%" PRId64 "\n",
           inner.items[0].i, copy.items[0].i);
    inner.items[0].i = 42;
    printf("out mutate_src src=%" PRId64 " copy=%" PRId64 "\n",
           inner.items[0].i, copy.items[0].i);

    bel_arena_free_region(&G, a, 0, 0);
    /* Reading the RC copy after the bump block is gone is the survival proof. */
    printf("out after_free copy=%" PRId64 "\n", copy.items[0].i);
}

/* in: an RC value stored into a region aggregate must be deep-copied IN, so the
 * region owns every byte and its wholesale free cannot leave a dangling RC
 * reference. */
static void mode_in(void) {
    bel_arena *a = bel_arena_new(&G, 4096, 0, 0);
    bel_val inner = mk_list(NULL, 7);
    bel_val outer = bel_list(a, &inner, 1); /* transfer: copy IN */
    bel_val copy = outer.items[0];

    printf("in distinct=%d src_region=%d copy_region=%d\n",
           !same_items(copy, inner), inner.region != NULL, copy.region != NULL);

    copy.items[0].i = 99;
    printf("in mutate_copy src=%" PRId64 " copy=%" PRId64 "\n",
           inner.items[0].i, copy.items[0].i);
    inner.items[0].i = 42;
    printf("in mutate_src src=%" PRId64 " copy=%" PRId64 "\n",
           inner.items[0].i, copy.items[0].i);

    bel_arena_free_region(&G, a, 0, 0);
}

/* append: an update site. The fresh array lives in the list's pool; the new
 * element is stored through bel_store_update, so it is copied IN for a region
 * list and copied OUT for an RC list. */
static void mode_append(void) {
    bel_arena *a = bel_arena_new(&G, 8192, 0, 0);

    /* region list + RC element -> copy IN */
    bel_val regionList = mk_list(a, 7);
    bel_val rcChild = mk_list(NULL, 8);
    bel_val appIn = bel_list_append(&G, regionList, rcChild, 0, 0);
    bel_val inChild = appIn.items[1];

    printf("append_in distinct=%d child_region=%d src_region=%d\n",
           !same_items(inChild, rcChild), inChild.region != NULL, rcChild.region != NULL);
    inChild.items[0].i = 99;
    printf("append_in mutate_copy src=%" PRId64 " copy=%" PRId64 "\n",
           rcChild.items[0].i, inChild.items[0].i);
    rcChild.items[0].i = 42;
    printf("append_in mutate_src src=%" PRId64 " copy=%" PRId64 "\n",
           rcChild.items[0].i, inChild.items[0].i);

    /* RC list + region element -> copy OUT */
    bel_val rcList = mk_list(NULL, 1);
    bel_val regionChild = mk_list(a, 2);
    bel_val appOut = bel_list_append(&G, rcList, regionChild, 0, 0);
    bel_val outChild = appOut.items[1];

    printf("append_out distinct=%d child_region=%d src_region=%d\n",
           !same_items(outChild, regionChild), outChild.region != NULL, regionChild.region != NULL);
    outChild.items[0].i = 77;
    printf("append_out mutate_copy src=%" PRId64 " copy=%" PRId64 "\n",
           regionChild.items[0].i, outChild.items[0].i);
    regionChild.items[0].i = 33;
    printf("append_out mutate_src src=%" PRId64 " copy=%" PRId64 "\n",
           regionChild.items[0].i, outChild.items[0].i);

    bel_arena_free_region(&G, a, 0, 0);
    printf("append after_free copy=%" PRId64 "\n", outChild.items[0].i);
}

/* get: a region map read produces an RC Result, so the payload must be copied
 * OUT before it is wrapped. The Result then outlives the region. */
static void mode_get(void) {
    bel_arena *a = bel_arena_new(&G, 4096, 0, 0);
    bel_val inner = mk_list(a, 7);
    bel_val k = bel_int(a, 1);
    bel_val m = bel_map(a, &k, &inner, 1);
    bel_val res = bel_map_get(&G, m, bel_int(NULL, 1), 0, 0);
    bel_val got = res.items[0]; /* Result.ok payload */

    printf("get distinct=%d got_region=%d src_region=%d\n",
           !same_items(got, inner), got.region != NULL, inner.region != NULL);

    got.items[0].i = 99;
    printf("get mutate_copy src=%" PRId64 " copy=%" PRId64 "\n",
           inner.items[0].i, got.items[0].i);
    inner.items[0].i = 42;
    printf("get mutate_src src=%" PRId64 " copy=%" PRId64 "\n",
           inner.items[0].i, got.items[0].i);

    bel_arena_free_region(&G, a, 0, 0);
    printf("get after_free copy=%" PRId64 "\n", got.items[0].i);
}

/* set: an update site. The fresh arrays live in the map's pool; the inserted
 * key/value pair crosses the boundary through bel_store_update. */
static void mode_set(void) {
    bel_arena *a = bel_arena_new(&G, 8192, 0, 0);

    /* region map + RC value -> copy IN */
    bel_val k1 = bel_int(a, 1);
    bel_val v1 = bel_int(a, 10);
    bel_val regionMap = bel_map(a, &k1, &v1, 1);
    bel_val rcChild = mk_list(NULL, 8);
    bel_val setIn = bel_map_set(&G, regionMap, bel_int(NULL, 2), rcChild, 0, 0);
    bel_val inChild = setIn.values[1];

    printf("set_in distinct=%d child_region=%d src_region=%d\n",
           !same_items(inChild, rcChild), inChild.region != NULL, rcChild.region != NULL);
    inChild.items[0].i = 99;
    printf("set_in mutate_copy src=%" PRId64 " copy=%" PRId64 "\n",
           rcChild.items[0].i, inChild.items[0].i);
    rcChild.items[0].i = 42;
    printf("set_in mutate_src src=%" PRId64 " copy=%" PRId64 "\n",
           rcChild.items[0].i, inChild.items[0].i);

    /* RC map + region value -> copy OUT */
    bel_val rk = bel_int(NULL, 1);
    bel_val rv = bel_int(NULL, 10);
    bel_val rcMap = bel_map(NULL, &rk, &rv, 1);
    bel_val regionChild = mk_list(a, 2);
    bel_val setOut = bel_map_set(&G, rcMap, bel_int(NULL, 2), regionChild, 0, 0);
    bel_val outChild = setOut.values[1];

    printf("set_out distinct=%d child_region=%d src_region=%d\n",
           !same_items(outChild, regionChild), outChild.region != NULL, regionChild.region != NULL);
    outChild.items[0].i = 77;
    printf("set_out mutate_copy src=%" PRId64 " copy=%" PRId64 "\n",
           regionChild.items[0].i, outChild.items[0].i);
    regionChild.items[0].i = 33;
    printf("set_out mutate_src src=%" PRId64 " copy=%" PRId64 "\n",
           regionChild.items[0].i, outChild.items[0].i);

    bel_arena_free_region(&G, a, 0, 0);
    printf("set after_free copy=%" PRId64 "\n", outChild.items[0].i);
}

/* drop: reclamation is armed by default and must be a no-op for a region value
 * (its death is wholesale). The output is identical in the no-free build; only
 * the bytes disappear earlier. */
static void mode_drop(void) {
    bel_val l = mk_list(NULL, 5);
    l = bel_rc_dup(l);
    l = bel_rc_drop(l); /* one reference remains: the value is still readable */
    printf("drop value=%" PRId64 "\n", l.items[0].i);
    l = bel_rc_drop(l); /* count reaches zero: release (default build) */
    printf("drop done\n");

    bel_arena *a = bel_arena_new(&G, 4096, 0, 0);
    bel_val rl = mk_list(a, 11);
    (void)bel_rc_drop(rl); /* region-owned: never counted, never freed here */
    printf("drop region=%" PRId64 "\n", rl.items[0].i);
    bel_arena_free_region(&G, a, 0, 0);
}

int main(int argc, char **argv) {
    const char *mode;
    if (argc < 2) {
        fprintf(stderr, "harness: mode required\n");
        return 64;
    }
    bel_gym_init(&G, 1);
    mode = argv[1];
    if (strcmp(mode, "out") == 0) {
        mode_out();
    } else if (strcmp(mode, "in") == 0) {
        mode_in();
    } else if (strcmp(mode, "append") == 0) {
        mode_append();
    } else if (strcmp(mode, "get") == 0) {
        mode_get();
    } else if (strcmp(mode, "set") == 0) {
        mode_set();
    } else if (strcmp(mode, "drop") == 0) {
        mode_drop();
    } else {
        fprintf(stderr, "harness: unknown mode %s\n", mode);
        return 64;
    }
    return 0;
}
`

// buildRuntimeHarness compiles harnessC against the embedded runtime exactly as
// Build does (the same three translation units and the same -O2 shape), with
// optional extra compiler flags. Build itself takes no flags, so the no-free
// comparison arm needs this local seam; using RuntimeFiles keeps the test on
// the same bytes the compiler ships.
func buildRuntimeHarness(t *testing.T, harnessC, name string, extra ...string) string {
	t.Helper()
	requireCC(t)
	cc, ok := FindCC()
	if !ok {
		t.Skip("no C compiler found (cc, gcc, clang); skipping runtime harness")
	}

	dir := t.TempDir()
	header, source, foreign := RuntimeFiles()
	files := []struct {
		name string
		data []byte
	}{
		{"belay_rt.h", header},
		{"runtime.c", source},
		{"foreign.c", foreign},
		{"harness.c", []byte(harnessC)},
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.name), f.data, 0o644); err != nil {
			t.Fatalf("write %s: %v", f.name, err)
		}
	}

	bin := filepath.Join(dir, name)
	args := []string{"-std=c11", "-O2"}
	args = append(args, extra...)
	args = append(args, "-o", bin, "harness.c", "runtime.c", "foreign.c")
	cmd := exec.Command(cc, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile runtime harness %s: %v\n%s", name, err, out)
	}
	return bin
}

// runHarness runs one harness mode and returns stdout, stderr, and the process
// exit code. A signal or spawn failure is a test failure.
func runHarness(t *testing.T, bin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run harness %v: %v", args, err)
		}
		code = exitErr.ExitCode()
	}
	return out.String(), errb.String(), code
}

// assertHarnessClean runs a mode and requires exit 0 with no stderr.
func assertHarnessClean(t *testing.T, bin, mode string) string {
	t.Helper()
	stdout, stderr, code := runHarness(t, bin, mode)
	if code != 0 {
		t.Fatalf("%s exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", mode, code, stdout, stderr)
	}
	if stderr != "" {
		t.Fatalf("%s wrote stderr:\n%s", mode, stderr)
	}
	return stdout
}

// assertLines fails unless every wanted line fragment is present.
func assertLines(t *testing.T, label, stdout string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(stdout, w) {
			t.Errorf("%s: output missing %q:\n%s", label, w, stdout)
		}
	}
}

// TestTwoPoolRegionToRC pins the copy-OUT half: a region value stored into an
// RC aggregate is deep-copied, so the two are pointer-distinct and mutating
// either leaves the other unchanged.
func TestTwoPoolRegionToRC(t *testing.T) {
	bin := buildRuntimeHarness(t, rcHarnessC, "rc_out")
	stdout := assertHarnessClean(t, bin, "out")
	assertLines(t, "out", stdout,
		"out distinct=1 src_region=1 copy_region=0",
		"out mutate_copy src=7 copy=99",
		"out mutate_src src=42 copy=99",
	)
}

// TestTwoPoolRCToRegion pins the copy-IN half: an RC value stored into a region
// aggregate is deep-copied into the bump block, so the region owns every byte
// and mutation isolation holds in both directions.
func TestTwoPoolRCToRegion(t *testing.T) {
	bin := buildRuntimeHarness(t, rcHarnessC, "rc_in")
	stdout := assertHarnessClean(t, bin, "in")
	assertLines(t, "in", stdout,
		"in distinct=1 src_region=0 copy_region=1",
		"in mutate_copy src=7 copy=99",
		"in mutate_src src=42 copy=99",
	)
}

// TestTwoPoolMutationIsolation drives every crossing seam (constructor, append,
// map get, map set) and asserts the copy is never aliased with its source: a
// write on one side is invisible on the other, in both directions.
func TestTwoPoolMutationIsolation(t *testing.T) {
	bin := buildRuntimeHarness(t, rcHarnessC, "rc_isolation")
	for _, mode := range []string{"out", "in", "append", "get", "set"} {
		mode := mode
		t.Run(mode, func(t *testing.T) {
			stdout := assertHarnessClean(t, bin, mode)
			if !strings.Contains(stdout, "mutate_copy") || !strings.Contains(stdout, "mutate_src") {
				t.Fatalf("%s did not exercise both mutation directions:\n%s", mode, stdout)
			}
			// Every mutation line must show the two sides diverging.
			for _, line := range strings.Split(stdout, "\n") {
				if !strings.Contains(line, "mutate_copy") && !strings.Contains(line, "mutate_src") {
					continue
				}
				fields := strings.Fields(line)
				var src, copyVal string
				for _, f := range fields {
					if strings.HasPrefix(f, "src=") {
						src = strings.TrimPrefix(f, "src=")
					}
					if strings.HasPrefix(f, "copy=") {
						copyVal = strings.TrimPrefix(f, "copy=")
					}
				}
				if src == "" || copyVal == "" {
					t.Fatalf("%s: unparsable mutation line %q", mode, line)
				}
				if src == copyVal {
					t.Fatalf("%s: mutation leaked across the pool boundary: %q", mode, line)
				}
			}
		})
	}
}

// TestTwoPoolSurvivesFreeRegion pins the lifetime half: a value copied OUT of a
// region stays valid after the bump block is freed. Each seam that can produce
// an RC copy (constructor, append, map get, map set) is checked after free.
func TestTwoPoolSurvivesFreeRegion(t *testing.T) {
	bin := buildRuntimeHarness(t, rcHarnessC, "rc_survive")
	cases := map[string]string{
		"out":    "out after_free copy=99",
		"append": "append after_free copy=77",
		"get":    "get after_free copy=99",
		"set":    "set after_free copy=77",
	}
	for mode, want := range cases {
		mode, want := mode, want
		t.Run(mode, func(t *testing.T) {
			stdout := assertHarnessClean(t, bin, mode)
			assertLines(t, mode, stdout, want)
		})
	}
}

// TestRCNoFreeByteIdentity compiles the same harness with and without
// -DBEL_RC_NO_FREE and requires stdout, stderr, and exit status to match
// exactly for every mode. The memory mechanism must be invisible: turning
// reclamation off may change when bytes disappear, never what the program does
// or says.
func TestRCNoFreeByteIdentity(t *testing.T) {
	freeBin := buildRuntimeHarness(t, rcHarnessC, "rc_free")
	noFreeBin := buildRuntimeHarness(t, rcHarnessC, "rc_nofree", "-DBEL_RC_NO_FREE")

	for _, mode := range rcHarnessModes {
		mode := mode
		t.Run(mode, func(t *testing.T) {
			freeOut, freeErr, freeCode := runHarness(t, freeBin, mode)
			noFreeOut, noFreeErr, noFreeCode := runHarness(t, noFreeBin, mode)

			if freeCode != 0 || noFreeCode != 0 {
				t.Fatalf("%s exit free=%d no-free=%d\nfree stderr:\n%s\nno-free stderr:\n%s",
					mode, freeCode, noFreeCode, freeErr, noFreeErr)
			}
			if freeOut != noFreeOut {
				t.Fatalf("%s stdout differs between the free and no-free builds:\n--- free ---\n%s\n--- no-free ---\n%s",
					mode, freeOut, noFreeOut)
			}
			if freeErr != noFreeErr {
				t.Fatalf("%s stderr differs between the free and no-free builds:\n--- free ---\n%s\n--- no-free ---\n%s",
					mode, freeErr, noFreeErr)
			}
			if freeCode != noFreeCode {
				t.Fatalf("%s exit differs: free=%d no-free=%d", mode, freeCode, noFreeCode)
			}
		})
	}
}
