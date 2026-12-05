package backend

// P10-ASAN: sanitizer presence for the season-two C surfaces — BEL_DECIMAL
// arithmetic (add/sub/mul/div + half-up to_scale), BEL_INTERVAL outward ops
// (bel_interval/bel_wide_div and the four-op branches), BEL_SET (the bel_set_*
// family), the record-key lexicographic compare through bel_map/bel_map_set
// (bel_key_cmp is static), bel_list_sort (stability/ordering), and
// bel_map_merge (right-wins + compaction). Mirrors asan_minmax_test.go: one
// harness, a mode dispatch, and a run per mode under ASan+UBSan.

import (
	"strings"
	"testing"
)

const season2HarnessC = `#include "belay_rt.h"

#include <inttypes.h>
#include <stdio.h>
#include <string.h>

static bel_gym G;

static bel_val dec(int64_t n, int scale) { return bel_decimal(NULL, n, scale); }

static int want_dec(bel_val v, int64_t n, int scale, const char *label) {
    if (v.tag != BEL_DECIMAL || v.i != n || v.scale != scale) {
        fprintf(stderr, "%s: got tag=%d i=%" PRId64 " scale=%d, want %" PRId64 "@%d\n",
                label, (int)v.tag, v.i, v.scale, n, scale);
        return 1;
    }
    return 0;
}

static int mode_decimal(void) {
    bel_gym *g = &G;
    bel_val a = dec(125, 2);  /* 1.25 */
    bel_val b = dec(250, 2);  /* 2.50 */
    if (want_dec(bel_add(g, a, b, 1, 1), 375, 2, "add")) return 1;
    if (want_dec(bel_sub(g, b, a, 1, 1), 125, 2, "sub")) return 1;
    if (want_dec(bel_mul(g, a, b, 1, 1), 31250, 4, "mul")) return 1;
    if (want_dec(bel_div(g, a, b, 1, 1), 50, 2, "div")) return 1;
    if (want_dec(bel_decimal_to_scale(g, a, bel_int(NULL, 3), 1, 1), 1250, 3, "to_scale")) return 1;
    return 0;
}

static int mode_interval(void) {
    bel_gym *g = &G;
    bel_val i1 = bel_interval(g, dec(100, 2), dec(200, 2), 1, 1); /* [1.00,2.00] */
    bel_val i2 = bel_interval(g, dec(100, 2), dec(300, 2), 1, 1); /* [1.00,3.00] */
    bel_val w = bel_wide_div(g, dec(100, 2), dec(300, 2), 1, 1);  /* [0.33,0.34] */
    bel_val sum = bel_add(g, i1, i2, 1, 1);
    bel_val diff = bel_sub(g, i2, i1, 1, 1);
    bel_val prod = bel_mul(g, i1, i2, 1, 1);
    bel_val quot = bel_div(g, i1, i2, 1, 1);
    if (i1.tag != BEL_INTERVAL || w.tag != BEL_INTERVAL || sum.tag != BEL_INTERVAL ||
        diff.tag != BEL_INTERVAL || prod.tag != BEL_INTERVAL || quot.tag != BEL_INTERVAL) {
        fprintf(stderr, "an interval result carried the wrong tag\n");
        return 1;
    }
    if (w.ivlo_n != 33 || w.ivhi_n != 34) {
        fprintf(stderr, "bel_wide_div not [0.33,0.34]: [%lld,%lld]\n",
                (long long)w.ivlo_n, (long long)w.ivhi_n);
        return 1;
    }
    if (sum.ivlo_n != 200 || sum.ivhi_n != 500) {
        fprintf(stderr, "interval add not [2.00,5.00]\n");
        return 1;
    }
    return 0;
}

static int mode_set(void) {
    bel_gym *g = &G;
    bel_val items[4] = { bel_int(NULL, 3), bel_int(NULL, 1), bel_int(NULL, 3), bel_int(NULL, 2) };
    bel_val list = bel_list(NULL, items, 4);
    bel_val s = bel_set_from_list(g, list, 1, 1);
    bel_val s2;
    bel_val s3;
    bel_val tl;
    if (s.tag != BEL_SET || s.nitems != 3) {
        fprintf(stderr, "set_from_list dedupe/len wrong (%d)\n", s.nitems);
        return 1;
    }
    s2 = bel_set_insert(g, s, bel_int(NULL, 0), 1, 1);
    s3 = bel_set_union(g, s, s2, 1, 1);
    if (s2.nitems != 4 || s3.nitems != 4) {
        fprintf(stderr, "set insert/union wrong (%d/%d)\n", s2.nitems, s3.nitems);
        return 1;
    }
    if (!bel_set_contains(g, s, bel_int(NULL, 2), 1, 1).b) {
        fprintf(stderr, "contains lost 2\n");
        return 1;
    }
    tl = bel_set_to_list(g, s, 1, 1);
    if (tl.nitems != 3 || tl.items[0].i != 1 || tl.items[1].i != 2 || tl.items[2].i != 3) {
        fprintf(stderr, "set to_list not sorted\n");
        return 1;
    }
    return 0;
}

/* The record-key lexicographic compare runs through bel_map (construction sorts)
 * and bel_map_set (structural upsert) — bel_key_cmp itself is static. */
static int mode_recordkeys(void) {
    bel_gym *g = &G;
    static const char *names[2] = { "row", "col" };
    bel_val k1v[2] = { bel_int(NULL, 2), bel_int(NULL, 1) };
    bel_val k2v[2] = { bel_int(NULL, 1), bel_int(NULL, 2) };
    bel_val k1 = bel_record(NULL, "CellKey", names, k1v, 2);
    bel_val k2 = bel_record(NULL, "CellKey", names, k2v, 2);
    bel_val keys[2] = { k1, k2 };
    bel_val vals[2] = { bel_int(NULL, 21), bel_int(NULL, 12) };
    bel_val m = bel_map(NULL, keys, vals, 2);
    bel_val ks = bel_map_keys(g, m, 1, 1);
    bel_val first;
    bel_val row;
    bel_val m2;
    if (ks.nitems != 2 || ks.items[0].tag != BEL_RECORD) {
        fprintf(stderr, "record-keyed map shape wrong\n");
        return 1;
    }
    first = ks.items[0];
    row = bel_get_field(g, first, "row", 1, 1);
    if (row.tag != BEL_INT || row.i != 1) {
        fprintf(stderr, "record keys not sorted lexicographically (first row != 1)\n");
        return 1;
    }
    m2 = bel_map_set(g, m, k2, bel_int(NULL, 99), 1, 1); /* structural upsert */
    if (m2.nmap != 2) {
        fprintf(stderr, "record upsert changed the map length (%d)\n", m2.nmap);
        return 1;
    }
    return 0;
}

static int mode_listsort(void) {
    bel_gym *g = &G;
    bel_val items[5] = { bel_int(NULL, 3), bel_int(NULL, 1), bel_int(NULL, 2), bel_int(NULL, 1), bel_int(NULL, 0) };
    bel_val list = bel_list(NULL, items, 5);
    bel_val s = bel_list_sort(g, list, 1, 1);
    int i;
    if (s.nitems != 5) {
        fprintf(stderr, "sort len wrong (%d)\n", s.nitems);
        return 1;
    }
    for (i = 1; i < s.nitems; i++) {
        if (s.items[i - 1].i > s.items[i].i) {
            fprintf(stderr, "sort not ordered\n");
            return 1;
        }
    }
    return 0;
}

static int mode_mapmerge(void) {
    bel_gym *g = &G;
    bel_val k = bel_string(NULL, "b");
    bel_val keys[1] = { k };
    bel_val v1[1] = { bel_int(NULL, 2) };
    bel_val v2[1] = { bel_int(NULL, 20) };
    bel_val m1 = bel_map(NULL, keys, v1, 1);
    bel_val m2 = bel_map(NULL, keys, v2, 1);
    bel_val m = bel_map_merge(g, m1, m2, 1, 1);
    bel_val got = bel_map_get(g, m, k, 1, 1);
    bel_val payload = bel_enum_payload(g, got, 1, 1);
    if (payload.tag != BEL_INT || payload.i != 20) {
        fprintf(stderr, "merge not right-wins\n");
        return 1;
    }
    return 0;
}

int main(int argc, char **argv) {
    const char *mode = argc > 1 ? argv[1] : "decimal";
    int rc;
    bel_gym_init(&G, 1);
    if (strcmp(mode, "decimal") == 0) {
        rc = mode_decimal();
    } else if (strcmp(mode, "interval") == 0) {
        rc = mode_interval();
    } else if (strcmp(mode, "set") == 0) {
        rc = mode_set();
    } else if (strcmp(mode, "recordkeys") == 0) {
        rc = mode_recordkeys();
    } else if (strcmp(mode, "listsort") == 0) {
        rc = mode_listsort();
    } else if (strcmp(mode, "mapmerge") == 0) {
        rc = mode_mapmerge();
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

func TestASanSeasonTwoSurface(t *testing.T) {
	requireASan(t)
	bin := buildASanHarness(t, season2HarnessC, "asan_season2")
	for _, mode := range []string{"decimal", "interval", "set", "recordkeys", "listsort", "mapmerge"} {
		mode := mode
		t.Run(mode, func(t *testing.T) {
			stdout, stderr, code := runASanHarness(t, bin, mode)
			assertASanClean(t, "season2/"+mode, stderr)
			if code != 0 {
				t.Fatalf("season2/%s exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", mode, code, stdout, stderr)
			}
			if !strings.Contains(stdout, "OK "+mode) {
				t.Fatalf("season2/%s missing the canonical evidence:\n%s", mode, stdout)
			}
		})
	}
}
