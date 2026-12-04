package backend

// P9-ASAN: sanitizer presence for the EG-3 and TP-3 C paths. This harness
// exercises bel_rt_min/bel_rt_max (Int and String), bel_list_min/max
// (Int, String, and the empty-list Result.err), and a multi-field ensures
// probe built from the same bel_get_field/bel_le/bel_lt/bel_and chain the
// emitted TP-3 wrapper uses.

import (
	"strings"
	"testing"
)

const minmaxHarnessC = `#include "belay_rt.h"

#include <inttypes.h>
#include <stdio.h>
#include <string.h>

static bel_gym G;

static bel_val ensures_probe(bel_gym *g, bel_val state, int line, int col) {
    bel_val open = bel_get_field(g, state, "open", line, col);
    bel_val floor = bel_get_field(g, state, "floor", line, col);
    bel_val lo = bel_le(g, floor, open, line, col);
    bel_val hi = bel_lt(g, open, bel_int(NULL, 100), line, col);
    return bel_and(g, lo, hi, line, col);
}

static int check_int(bel_gym *g, bel_val v, int64_t want, const char *label) {
    if (v.tag != BEL_INT || v.i != want) {
        fprintf(stderr, "%s: got tag=%d i=%" PRId64 ", want %" PRId64 "\n",
                label, (int)v.tag, v.i, want);
        return 1;
    }
    return 0;
}

static int check_string(bel_gym *g, bel_val v, const char *want, const char *label) {
    (void)g;
    if (v.tag != BEL_STRING || strcmp(v.s, want) != 0) {
        fprintf(stderr, "%s: got tag=%d s=%s, want %s\n",
                label, (int)v.tag, v.tag == BEL_STRING ? v.s : "<not-string>", want);
        return 1;
    }
    return 0;
}

static int check_result_int(bel_gym *g, bel_val v, int64_t want, const char *label) {
    bel_val payload;
    if (!bel_enum_is(g, v, "ok", 1, 1)) {
        fprintf(stderr, "%s: result is not ok\n", label);
        return 1;
    }
    payload = bel_enum_payload(g, v, 1, 1);
    return check_int(g, payload, want, label);
}

static int check_result_string(bel_gym *g, bel_val v, const char *want, const char *label) {
    bel_val payload;
    if (!bel_enum_is(g, v, "ok", 1, 1)) {
        fprintf(stderr, "%s: result is not ok\n", label);
        return 1;
    }
    payload = bel_enum_payload(g, v, 1, 1);
    return check_string(g, payload, want, label);
}

static int mode_scalar(void) {
    bel_gym *g = &G;
    if (check_int(g, bel_rt_min(g, bel_int(NULL, 3), bel_int(NULL, 7), 1, 1), 3, "min_int")) return 1;
    if (check_int(g, bel_rt_max(g, bel_int(NULL, 3), bel_int(NULL, 7), 1, 1), 7, "max_int")) return 1;
    if (check_string(g, bel_rt_min(g, bel_string(NULL, "pear"), bel_string(NULL, "apple"), 1, 1), "apple", "min_str")) return 1;
    if (check_string(g, bel_rt_max(g, bel_string(NULL, "pear"), bel_string(NULL, "apple"), 1, 1), "pear", "max_str")) return 1;
    return 0;
}

static int mode_list_int(void) {
    bel_gym *g = &G;
    bel_val items[] = { bel_int(NULL, 3), bel_int(NULL, 1), bel_int(NULL, 5) };
    bel_val list = bel_list(NULL, items, 3);
    if (check_result_int(g, bel_list_min(g, list, 1, 1), 1, "list_min_int")) return 1;
    if (check_result_int(g, bel_list_max(g, list, 1, 1), 5, "list_max_int")) return 1;
    return 0;
}

static int mode_list_string(void) {
    bel_gym *g = &G;
    bel_val items[] = { bel_string(NULL, "pear"), bel_string(NULL, "apple"), bel_string(NULL, "z") };
    bel_val list = bel_list(NULL, items, 3);
    if (check_result_string(g, bel_list_min(g, list, 1, 1), "apple", "list_min_str")) return 1;
    if (check_result_string(g, bel_list_max(g, list, 1, 1), "z", "list_max_str")) return 1;
    return 0;
}

static int mode_list_empty(void) {
    bel_gym *g = &G;
    bel_val list = bel_list(NULL, NULL, 0);
    bel_val rmin = bel_list_min(g, list, 1, 1);
    bel_val rmax = bel_list_max(g, list, 1, 1);
    if (!bel_enum_is(g, rmin, "err", 1, 1) || !bel_enum_is(g, rmax, "err", 1, 1)) {
        fprintf(stderr, "empty list min/max did not return Result.err\n");
        return 1;
    }
    return 0;
}

static int mode_ensures(void) {
    bel_gym *g = &G;
    const char *names[] = { "open", "floor" };
    bel_val good[2] = { bel_int(NULL, 10), bel_int(NULL, 5) };
    bel_val bad[2] = { bel_int(NULL, 3), bel_int(NULL, 5) };
    bel_val good_desk = bel_record(NULL, "Desk", names, good, 2);
    bel_val bad_desk = bel_record(NULL, "Desk", names, bad, 2);
    bel_val ok = ensures_probe(g, good_desk, 1, 1);
    bel_val no = ensures_probe(g, bad_desk, 1, 1);
    if (ok.tag != BEL_BOOL || !ok.b) {
        fprintf(stderr, "ensures probe rejected the valid state\n");
        return 1;
    }
    if (no.tag != BEL_BOOL || no.b) {
        fprintf(stderr, "ensures probe accepted the violating state\n");
        return 1;
    }
    return 0;
}

int main(int argc, char **argv) {
    const char *mode = argc > 1 ? argv[1] : "scalar";
    int rc;
    bel_gym_init(&G, 1);
    if (strcmp(mode, "scalar") == 0) {
        rc = mode_scalar();
    } else if (strcmp(mode, "list_int") == 0) {
        rc = mode_list_int();
    } else if (strcmp(mode, "list_string") == 0) {
        rc = mode_list_string();
    } else if (strcmp(mode, "list_empty") == 0) {
        rc = mode_list_empty();
    } else if (strcmp(mode, "ensures") == 0) {
        rc = mode_ensures();
    } else {
        fprintf(stderr, "unknown mode %s\n", mode);
        return 2;
    }
    if (rc != 0) {
        return 1;
    }
    printf("OK %s\n", mode);
    return 0;
}
`

func TestASanMinMaxAndEnsuresSurface(t *testing.T) {
	requireASan(t)
	bin := buildASanHarness(t, minmaxHarnessC, "asan_minmax")
	for _, mode := range []string{"scalar", "list_int", "list_string", "list_empty", "ensures"} {
		mode := mode
		t.Run(mode, func(t *testing.T) {
			stdout, stderr, code := runASanHarness(t, bin, mode)
			assertASanClean(t, "minmax/"+mode, stderr)
			if code != 0 {
				t.Fatalf("minmax/%s exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", mode, code, stdout, stderr)
			}
			if !strings.Contains(stdout, "OK "+mode) {
				t.Fatalf("minmax/%s missing the canonical evidence:\n%s", mode, stdout)
			}
		})
	}
}
