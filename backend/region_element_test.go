package backend

import (
	"bytes"
	stdErrors "errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCListElementReadAfterFreeIsLoud pins P7-001's C half. Reading an element
// out of an arena-tagged list after `free_region` must be a loud E_REGION_DEAD
// in a release build, not a silent read of the freed bump block. The liveness
// check is unconditional (it is not behind BEL_REGION_DEBUG), and a live read
// deep-copies the element into the GC tier so the returned Result never points
// into region memory.
func TestCListElementReadAfterFreeIsLoud(t *testing.T) {
	requireCC(t)
	const csrc = `#include "belay_rt.h"
int main(void) {
    bel_gym g;
    bel_arena *a;
    bel_val s, xs, r, items[1];
    bel_gym_init(&g, 1);
    a = bel_arena_new(&g, 4096, 1, 1);
    s = bel_string(a, "hi");
    items[0] = s;
    xs = bel_list(a, items, 1);
    bel_arena_free_region(&g, a, 2, 3);
    r = bel_list_get(&g, xs, bel_int(NULL, 0), 4, 5);
    (void)r;
    return 0;
}
`
	out := filepath.Join(t.TempDir(), "prog")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v", err)
	}
	cmd := exec.Command(out)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	var ee *exec.ExitError
	if !stdErrors.As(err, &ee) || ee.ExitCode() != 4 {
		t.Fatalf("exit = %v (want 4), stderr=%q\nC source:\n%s", err, stderr.String(), csrc)
	}
	if !strings.Contains(stderr.String(), "E_REGION_DEAD") {
		t.Fatalf("stderr = %q, want E_REGION_DEAD", stderr.String())
	}
}

// TestCListElementCopyOutSurvivesFree pins the copy-out half of the same fix:
// an element read while the region is live is deep-copied into the GC tier, so
// it remains readable after `free_region` (no dangling pointer into the freed
// bump block).
func TestCListElementCopyOutSurvivesFree(t *testing.T) {
	requireCC(t)
	const csrc = `#include "belay_rt.h"
#include <string.h>
int main(void) {
    bel_gym g;
    bel_arena *a;
    bel_val s, xs, r, items[1];
    bel_gym_init(&g, 1);
    a = bel_arena_new(&g, 4096, 1, 1);
    s = bel_string(a, "hi");
    items[0] = s;
    xs = bel_list(a, items, 1);
    r = bel_list_first(&g, xs, 2, 3);
    bel_arena_free_region(&g, a, 4, 5);
    if (r.items[0].tag != BEL_STRING || strcmp(r.items[0].s, "hi") != 0) {
        return 7;
    }
    return 0;
}
`
	out := filepath.Join(t.TempDir(), "prog")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v", err)
	}
	cmd := exec.Command(out)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run: %v, stderr=%q\nC source:\n%s", err, stderr.String(), csrc)
	}
}
