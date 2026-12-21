/* runtime.c — the Belay C runtime (M5b).
 *
 * The correctness contract: for the same seed and the same program, a compiled
 * binary must produce byte-identical output to `belay run`. That means this
 * file reimplements, exactly:
 *
 *   - splitmix64 ScratchDb rows (same constants, same shift, same modulo);
 *   - the logical clock (fixed 2026-01-01T00:00:00Z epoch, +1s per observation);
 *   - math/rand/v2 PCG (same 128-bit multiply, same DXSM output, same
 *     Float-free uint64n reduction as Go);
 *   - print order, audit order, and the canonical Render line.
 *
 * Runtime failures print the same structured JSON diagnostic shape as the Go
 * interpreter and exit 4. Values are allocated with malloc and never freed: a
 * compiled Belay program is a short-lived process with a fuel bound.
 */
#define _POSIX_C_SOURCE 200809L

#include "belay_rt.h"

#include <inttypes.h>
#include <limits.h>
#include <stdarg.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

/* ------------------------------------------------------------------ */
/* Allocation                                                          */
/* ------------------------------------------------------------------ */

static void *bel_xmalloc(size_t n) {
    void *p = malloc(n == 0 ? 1 : n);
    if (p == NULL) {
        fputs("belay runtime: out of memory\n", stderr);
        exit(1);
    }
    return p;
}

static void *bel_xcalloc(size_t n, size_t size) {
    void *p = calloc(n == 0 ? 1 : n, size == 0 ? 1 : size);
    if (p == NULL) {
        fputs("belay runtime: out of memory\n", stderr);
        exit(1);
    }
    return p;
}

static char *bel_xstrdup(const char *s) {
    size_t n = strlen(s) + 1;
    char *p = bel_xmalloc(n);
    memcpy(p, s, n);
    return p;
}

static char *bel_xstrndup(const char *s, size_t n) {
    char *p = bel_xmalloc(n + 1);
    memcpy(p, s, n);
    p[n] = '\0';
    return p;
}

static void *bel_xrealloc(void *p, size_t n) {
    void *q = realloc(p, n == 0 ? 1 : n);
    if (q == NULL) {
        fputs("belay runtime: out of memory\n", stderr);
        exit(1);
    }
    return q;
}

static bel_val *bel_val_new(bel_val v) {
    bel_val *p = bel_xmalloc(sizeof *p);
    *p = v;
    return p;
}

static void *bel_arena_alloc_or_die(bel_arena *a, size_t n) {
    return bel_arena_alloc(a, n);
}

#define BEL_RC_HDR(p) (((bel_rc_hdr *)(p)) - 1)

/* C2-3: the site-directed stash. One slot per payload class (design §7.1(a)).
 * A stash slot is filled only by `bel_rc_reuse` at a proven drop-then-construct
 * site and drained only by the very next same-kind `bel_agg_alloc`. There is no
 * global free list: the profile remains a function of the code, not of the
 * allocation history, and the TCB grows by one array instead of a policy. */
static void *bel_rc_stash[BEL_RC_KIND_COUNT];

#ifdef BEL_RC_STATS
static uint64_t bel_rc_stats_allocs;
static uint64_t bel_rc_stats_mallocs;
static uint64_t bel_rc_stats_reuse_hits;
static uint64_t bel_rc_stats_stashes;

uint64_t bel_rc_stat_allocs(void) { return bel_rc_stats_allocs; }
uint64_t bel_rc_stat_mallocs(void) { return bel_rc_stats_mallocs; }
uint64_t bel_rc_stat_reuse_hits(void) { return bel_rc_stats_reuse_hits; }
uint64_t bel_rc_stat_stashes(void) { return bel_rc_stats_stashes; }
#endif

/* bel_rc_payload_alloc is the RC-tier half of the one allocation seam. It
 * prepends the reserved count header (C2-1) to every value payload so the
 * count lives on the block, not in the by-value descriptor. Internal scratch
 * buffers keep using bel_xmalloc: they are not values and are never counted. */
static void *bel_rc_payload_alloc(size_t n, bel_rc_kind kind) {
    bel_rc_hdr *h = bel_xmalloc(sizeof *h + (n == 0 ? 1 : n));
    h->rc = 1;
    h->magic = BEL_RC_MAGIC;
    h->kind = (uint32_t)kind;
    h->pad_ = 0;
    h->bytes = n;
    return (void *)(h + 1);
}

/* bel_alloc is the scalar/scratch allocation seam: headerless bytes, never
 * counted. NULL is plain malloc (immortal in C2-1); a non-NULL arena is the
 * bump allocator, whose spatial check runs in every build. */
static void *bel_alloc(bel_arena *a, size_t n) {
    if (a == NULL) {
        return bel_xmalloc(n);
    }
    return bel_arena_alloc_or_die(a, n);
}

/* bel_agg_alloc is the AGGREGATE allocation seam (C2-1 narrow schema): only an
 * aggregate payload array is a counted block, and only in the RC tier. A NULL
 * arena first consults the C2-3 same-kind stash: a just-reused block whose
 * capacity fits is handed back with a fresh count. A miss (no stash, or a block
 * too small) allocates normally; the stash is left for a later smaller fit,
 * which keeps the policy deterministic and avoids a second reclaim path.
 *
 * A region allocation is bump-allocated headerless, never counted, and never
 * participates in reuse (design §7.3). Constructors use this and nothing else:
 * name strings, scalar buffers, and bel_val child nodes use bel_alloc and stay
 * headerless. */
static void *bel_agg_alloc(bel_arena *a, size_t n, bel_rc_kind kind) {
#ifdef BEL_RC_STATS
    bel_rc_stats_allocs++;
#endif
    if (a == NULL) {
#ifdef BEL_RC_FREE
        void *stashed = bel_rc_stash[kind];
        if (stashed != NULL) {
            bel_rc_hdr *h = BEL_RC_HDR(stashed);
            if (h->bytes >= n) {
                bel_rc_stash[kind] = NULL;
                h->rc = 1;
                h->magic = BEL_RC_MAGIC;
                h->kind = (uint32_t)kind;
#ifdef BEL_RC_STATS
                bel_rc_stats_reuse_hits++;
#endif
                return stashed;
            }
        }
#endif
#ifdef BEL_RC_STATS
        bel_rc_stats_mallocs++;
#endif
        return bel_rc_payload_alloc(n, kind);
    }
    return bel_arena_alloc_or_die(a, n);
}

static char *bel_strdup_a(bel_arena *a, const char *s) {
    size_t n = strlen(s == NULL ? "" : s) + 1;
    char *p = bel_alloc(a, n);
    memcpy(p, s == NULL ? "" : s, n);
    return p;
}

static char *bel_strndup_a(bel_arena *a, const char *s, size_t n) {
    char *p = bel_alloc(a, n + 1);
    memcpy(p, s, n);
    p[n] = '\0';
    return p;
}

static bel_val bel_copy_value(bel_arena *a, bel_val v);

/* bel_pool_store places a value into an aggregate slot whose owning pool is `a`
 * (C2-2, design §6). It is THE dispatch point for the two-pool rule:
 *
 *   - a == NULL (RC slot): a region-owned value is deep-copied OUT, because an
 *     RC aggregate must never hold a pointer into a bump block (the block's
 *     wholesale free would dangle it). An RC value is shared by descriptor —
 *     the constructor takes ownership of the operand.
 *   - a != NULL (region slot): a value from another pool (RC or another live
 *     arena) is deep-copied IN, because a region's wholesale free may only
 *     touch its own bump block. A value already in this arena is shared: the
 *     arena dies as one unit, so an intra-arena alias is safe.
 *
 * WHY this cannot be a retag: retagging claims a block belongs to a pool whose
 * lifetime it does not share; the copy is the only operation that makes the
 * ownership true (design §6.1). */
static bel_val bel_pool_store(bel_arena *a, bel_val v) {
    if (a == NULL) {
        if (v.region != NULL) {
            return bel_copy_value(NULL, v);
        }
        return v;
    }
    if (v.region != a) {
        return bel_copy_value(a, v);
    }
    return v;
}

/* bel_store_update is the UPDATE-site store (push/set/record_with): the old
 * aggregate is still live, so an RC value gains a second owning reference
 * (bel_rc_dup) rather than a plain transfer; a region value is copied across
 * the pool boundary exactly as bel_pool_store does. WHY the dup: both the old
 * and the new aggregate can read the child, so both own it until their own
 * last-use drop (design §6.1/§6.2). */
static bel_val bel_store_update(bel_arena *a, bel_val v) {
    if (a != NULL) {
        if (v.region == a) {
            return v;
        }
        return bel_copy_value(a, v);
    }
    if (v.region != NULL) {
        return bel_copy_value(NULL, v);
    }
    return bel_rc_dup(v);
}

static bel_val *bel_val_new_a(bel_arena *a, bel_val v) {
    bel_val *p = bel_alloc(a, sizeof *p);
    /* C2-2 (§6.3): never inherit the source header's region tag. A slot in
     * arena A must hold either an A-owned value or a deep copy made into A;
     * an RC slot must hold an RC value, with a region value copied OUT. The
     * old `*p = v` copied `v.region` verbatim — the header smuggle that made
     * §6.1/§6.2 possible. */
    *p = bel_pool_store(a, v);
    p->region = a;
    return p;
}

/* ------------------------------------------------------------------ */
/* C2-1: the Perceus memory primitives                                  */
/* ------------------------------------------------------------------ */

/* bel_rc_primary names the counted block for a value: the one header-bearing
 * payload the whole graph hangs from. The analyzer emits dup/drop only for
 * values it proved are RC-managed (constructed in the body, region NULL), so
 * this never probes a region block or a runtime scratch buffer. A scalar has no
 * block and is never counted (design §3.4). */
static void *bel_rc_primary(bel_val v) {
    if (v.region != NULL) {
        return NULL; /* region-owned: wholesale lifetime, never counted */
    }
    switch (v.tag) {
    case BEL_RECORD:
    case BEL_ROW:
        return v.fields; /* the aggregate array: null when the record is empty */
    case BEL_LIST:
        return v.items;
    case BEL_MAP:
        return v.keys != NULL ? (void *)v.keys : (void *)v.values;
    case BEL_ENUM:
        return v.items; /* null when the case carries no payload */
    default:
        /* Scalars, strings, atoms, capabilities, principals and the runtime's
         * headerless projections are never counted in the narrow schema. Their
         * buffers are immortal in C2-1; C2-3's reuse refines the payloads. */
        return NULL;
    }
}

#ifdef BEL_RC_FREE
/* Reclamation is compiled only when the C2-2 pool fixes are in force (δ.i).
 * C2-1's reclamation is SHALLOW: only the aggregate array itself was allocated
 * through bel_agg_alloc(NULL, …) and carries a header. Field names, type/case
 * names, string buffers, and bel_val child nodes are headerless by design and
 * are immortal here; C2-3's reuse refines the payloads. */
static void bel_rc_free_block(void *p) {
    bel_rc_hdr *h;
    if (p == NULL) {
        return;
    }
    h = BEL_RC_HDR(p);
#ifdef BEL_RC_DEBUG
    if (h->magic != BEL_RC_MAGIC) {
        bel_die("E_RC_LEDGER", 0, 0,
                "bel_rc_drop reached a block that the RC allocator did not make",
                NULL, 0);
    }
#endif
    free(h);
}

static void bel_rc_drop_contents(bel_val v) {
    if (v.region != NULL) {
        return; /* wholesale lifetime: never touched by RC */
    }
    switch (v.tag) {
    case BEL_RECORD:
    case BEL_ROW:
        bel_rc_free_block(v.fields);
        break;
    case BEL_ENUM:
        bel_rc_free_block(v.items);
        break;
    case BEL_LIST:
        bel_rc_free_block(v.items);
        break;
    case BEL_SET:
        /* F-L: a Set carries its own items array; free it like a List. */
        bel_rc_free_block(v.items);
        break;
    case BEL_MAP:
        bel_rc_free_block(v.keys);
        bel_rc_free_block(v.values);
        break;
    default:
        /* Scalars/strings/caps have no counted block; their payloads are
         * headerless and immortal in C2-1. */
        break;
    }
}

/* bel_rc_stash_put places one just-freed payload array in the one-slot stash
 * for its class. A second arrival evicts the earlier block: the newest block is
 * the one the fold's next transition is about to need, and a bounded one-slot
 * stash is the determinism guarantee (no history-dependent free list). */
static void bel_rc_stash_put(bel_rc_kind kind, void *p) {
    if (p == NULL) {
        return;
    }
#ifdef BEL_RC_STATS
    bel_rc_stats_stashes++;
#endif
    if (bel_rc_stash[kind] != NULL) {
        bel_rc_free_block(bel_rc_stash[kind]);
    }
    bel_rc_stash[kind] = p;
}

/* bel_rc_reuse_release is the per-value half of the reuse token. The value's
 * counted payload array(s) go to the same-kind stash; the headerless metadata
 * that the aggregate uniquely owns (record field names and child nodes, enum
 * type/case names) is freed. It deliberately does NOT descend into child
 * payload blocks: a child may be shared with a live aggregate, and the shallow
 * reclamation boundary is what makes this safe without a recursive count walk.
 * The block itself is reused by the next same-kind construction. */
static void bel_rc_reuse_release(bel_val v) {
    int i;
    if (v.region != NULL) {
        return;
    }
    switch (v.tag) {
    case BEL_RECORD:
    case BEL_ROW:
        if (v.fields != NULL) {
            for (i = 0; i < v.nfields; i++) {
                if (v.fields[i].name != NULL) {
                    free(v.fields[i].name);
                }
                if (v.fields[i].val != NULL) {
                    free(v.fields[i].val);
                }
            }
        }
        if (v.type_name != NULL) {
            free(v.type_name);
        }
        bel_rc_stash_put(BEL_RC_KIND_FIELDS, v.fields);
        break;
    case BEL_ENUM:
        if (v.type_name != NULL) {
            free(v.type_name);
        }
        if (v.case_name != NULL) {
            free(v.case_name);
        }
        bel_rc_stash_put(BEL_RC_KIND_ITEMS, v.items);
        break;
    case BEL_LIST:
        bel_rc_stash_put(BEL_RC_KIND_ITEMS, v.items);
        break;
    case BEL_SET:
        /* F-L: a Set's items array goes to the same-kind stash as a List. */
        bel_rc_stash_put(BEL_RC_KIND_ITEMS, v.items);
        break;
    case BEL_MAP:
        bel_rc_stash_put(BEL_RC_KIND_KEYS, v.keys);
        bel_rc_stash_put(BEL_RC_KIND_VALUES, v.values);
        break;
    default:
        break;
    }
}
#endif /* BEL_RC_FREE */

/* bel_rc_dup increments the count word at a sharing site. Zero fuel. */
bel_val bel_rc_dup(bel_val v) {
    void *p = bel_rc_primary(v);
    if (p != NULL) {
        bel_rc_hdr *h = BEL_RC_HDR(p);
#ifdef BEL_RC_DEBUG
        if (h->magic != BEL_RC_MAGIC) {
            bel_die("E_RC_LEDGER", 0, 0,
                    "bel_rc_dup reached a block that the RC allocator did not make",
                    NULL, 0);
        }
        if (h->rc == 0) {
            bel_die("E_RC_LEDGER", 0, 0,
                    "bel_rc_dup of a zero-count block (resurrection)",
                    NULL, 0);
        }
#endif
        h->rc++;
    }
    return v;
}

/* bel_rc_drop removes one owning reference at a provably-last-use point. Zero
 * fuel. At zero the block is reclaimed when BEL_RC_FREE is in force; otherwise
 * the count word reaches zero honestly and the bytes remain until C2-2 enables
 * the free (the ratified order, design §15 δ.i). */
bel_val bel_rc_drop(bel_val v) {
    void *p = bel_rc_primary(v);
    if (p != NULL) {
        bel_rc_hdr *h = BEL_RC_HDR(p);
#ifdef BEL_RC_DEBUG
        if (h->magic != BEL_RC_MAGIC) {
            bel_die("E_RC_LEDGER", 0, 0,
                    "bel_rc_drop reached a block that the RC allocator did not make",
                    NULL, 0);
        }
        if (h->rc == 0) {
            bel_die("E_RC_LEDGER", 0, 0, "bel_rc_drop below zero", NULL, 0);
        }
#endif
        if (h->rc > 0) {
            h->rc--;
        }
#ifdef BEL_RC_FREE
        if (h->rc == 0) {
            /* C2-2: drop_contents already releases the primary block (v.fields,
             * v.items, or the map's keys/values — `p` is one of them). Freeing
             * `h` here again would be a double free; the trailing free(h) that
             * C2-1 left behind is the latent bug this commit removes. */
            bel_rc_drop_contents(v);
        }
#endif
    }
    return v;
}

/* bel_rc_reuse is the site-directed reuse token (design §7). It is the drop at
 * a site the analyzer proved is immediately followed by a same-kind
 * construction. A uniquely owned block (count 1) has its payload array(s)
 * stashed for the next same-kind `bel_agg_alloc`; a shared block (count > 1)
 * falls back to an ordinary decrement, because reusing a block another owner
 * still reads would be a use-after-free. Zero fuel.
 *
 * WHY the stash and not an in-place constructor: the emitter's proof is a
 * drop-then-construct adjacency, not an ownership rewrite of the constructor.
 * The stash is the smallest deterministic implementation of that proof: one
 * slot per payload class, no size classes, no history-dependent policy. */
bel_val bel_rc_reuse(bel_val v) {
    void *p = bel_rc_primary(v);
    if (p == NULL) {
        return v;
    }
    {
        bel_rc_hdr *h = BEL_RC_HDR(p);
#ifdef BEL_RC_DEBUG
        if (h->magic != BEL_RC_MAGIC) {
            bel_die("E_RC_LEDGER", 0, 0,
                    "bel_rc_reuse reached a block that the RC allocator did not make",
                    NULL, 0);
        }
        if (h->rc == 0) {
            bel_die("E_RC_LEDGER", 0, 0, "bel_rc_reuse below zero", NULL, 0);
        }
#endif
        if (h->rc > 1) {
            h->rc--;
            return v;
        }
#ifdef BEL_RC_FREE
        h->rc = 0;
        bel_rc_reuse_release(v);
#else
        /* The no-free comparison arm keeps the count honest but never stashes:
         * reclamation (and therefore reuse) is off, so the peak grows. */
        if (h->rc > 0) {
            h->rc--;
        }
#endif
    }
    return v;
}

/* ------------------------------------------------------------------ */
/* Diagnostics                                                          */
/* ------------------------------------------------------------------ */

static void bel_json_escape(FILE *out, const char *s) {
    const unsigned char *p;
    fputc('"', out);
    if (s != NULL) {
        for (p = (const unsigned char *)s; *p != '\0'; p++) {
            unsigned char c = *p;
            switch (c) {
            case '"':
                fputs("\\\"", out);
                break;
            case '\\':
                fputs("\\\\", out);
                break;
            case '\n':
                fputs("\\n", out);
                break;
            case '\r':
                fputs("\\r", out);
                break;
            case '\t':
                fputs("\\t", out);
                break;
            case '\b':
                fputs("\\b", out);
                break;
            case '\f':
                fputs("\\f", out);
                break;
            default:
                if (c < 0x20) {
                    fprintf(out, "\\u%04x", (unsigned)c);
                } else {
                    fputc((int)c, out);
                }
            }
        }
    }
    fputc('"', out);
}

static void bel_die(const char *code, int line, int col, const char *msg,
                    const char *const *hints, int nhints) {
    int i;
    fflush(stdout);
    fputs("{\"code\":", stderr);
    bel_json_escape(stderr, code);
    fprintf(stderr, ",\"line\":%d,\"col\":%d,\"message\":", line, col);
    bel_json_escape(stderr, msg);
    if (nhints > 0) {
        fputs(",\"hints\":[", stderr);
        for (i = 0; i < nhints; i++) {
            if (i > 0) {
                fputc(',', stderr);
            }
            bel_json_escape(stderr, hints[i]);
        }
        fputc(']', stderr);
    }
    fputs("}\n", stderr);
    fflush(stderr);
    exit(4);
}

/* C1-2a-i: the public die wrapper. Generated code and the separated harness
 * unit (foreign.c) must raise the exact structured diagnostic the rest of the
 * runtime raises without depending on the internal hints ABI. One wrapper, one
 * exit path, one shape — that is the identical-harness contract (β2) holding
 * across the TU boundary.
 *
 * C1-2a-ii: bel_rt_die_at keeps the call-site position the harness entry points
 * are given. bel_rt_die remains the position-free spelling for callers that
 * have no source location. */
void bel_rt_die_at(const char *code, int line, int col, const char *msg) {
    bel_die(code, line, col, msg, NULL, 0);
}

void bel_rt_die(const char *code, const char *msg) {
    bel_rt_die_at(code, 0, 0, msg);
}

/* ------------------------------------------------------------------ */
/* Arena (M-arc③)                                                      */
/* ------------------------------------------------------------------ */

/* The bump allocator. The spatial bound is checked unconditionally: a request
 * larger than the remaining quota is a loud E_REGION_QUOTA (exit 4), never a
 * truncating allocation. Liveness is checked only when BEL_REGION_DEBUG is
 * defined; in release a dead arena has cap = used = 0, so every non-zero
 * request still fails the spatial bound. That asymmetry is D-M-8: bounds are
 * proven at runtime, liveness is the debug belt. */
void *bel_arena_alloc(bel_arena *a, size_t n) {
    size_t align, pad;
#ifdef BEL_REGION_DEBUG
    if (!a->alive) {
        char msg[160];
        const char *hints[2];
        snprintf(msg, sizeof msg, "region #%u is dead (alloc after free_region)",
                 a->id);
        hints[0] = "allocation after `free_region()` is a lifetime bug";
        hints[1] = "copy out and return a GC value before freeing, or allocate earlier";
        bel_die("E_REGION_DEAD", 0, 0, msg, hints, 2);
    }
#endif
    align = sizeof(void *);
    pad = (align - (a->used % align)) % align;
    if (a->used > a->cap || pad > a->cap - a->used ||
        n > a->cap - a->used - pad) {
        char msg[256];
        const char *hints[3];
        size_t remaining = (a->used <= a->cap) ? (a->cap - a->used) : 0;
        snprintf(msg, sizeof msg,
                 "allocation of %zu bytes exceeds region #%u's remaining %zu bytes (quota %zu, used %zu)",
                 n, a->id, remaining, a->cap, a->used);
        hints[0] = "the quota is the region's spatial bound; this allocation would cross it";
        hints[1] = "request a larger quota at `arena.new`, or free the region and start fresh";
        hints[2] = "the check is `size <= quota - used`, never a promise to the callee";
        bel_die("E_REGION_QUOTA", 0, 0, msg, hints, 3);
    }
    {
        void *p = a->base + a->used + pad;
        a->used += pad + n;
        return p;
    }
}

bel_arena *bel_arena_new(bel_gym *g, int64_t quota, int line, int col) {
    bel_arena *a;
    const char *hints[3];
    /* P7-006: the sealed region floor is 1 KiB (RegionMinQuotaBytes); keep this
     * INT64_C(1024) in step with check/defaults.go. */
    if (quota < INT64_C(1024)) {
        hints[0] = "the smallest viable region is 1 KiB: below it the bump block is useless";
        hints[1] = "omit the argument to take the sealed 1 MiB default";
        hints[2] = "request at least 1 KiB";
        bel_die("E_REGION_QUOTA", line, col,
                "region quota is below the 1 KiB floor", hints, 3);
    }
    if (quota > INT64_C(67108864)) {
        hints[0] = "the 64 MiB ceiling is the sealed org-wide bound (CWE-770 narrowed for region memory)";
        hints[1] = "request less, or split the work across regions";
        bel_die("E_REGION_QUOTA", line, col,
                "region quota exceeds the 64 MiB ceiling", hints, 2);
    }
    if (g->region_next == UINT32_MAX) {
        hints[0] = "region ids are monotonic and never reused: minting must stop here";
        hints[1] = "a process that has minted 2^32 regions has a different problem";
        bel_die("E_REGION_QUOTA", line, col,
                "the region id space is exhausted (2^32 regions minted)", hints, 2);
    }
    a = bel_xmalloc(sizeof *a);
    a->id = ++g->region_next;
    a->cap = (size_t)quota;
    a->used = 0;
    a->alive = 1;
    a->base = bel_xmalloc(a->cap == 0 ? 1 : a->cap);
    printf("region: arena_new quota %" PRId64 " bytes — 0/%" PRId64
           " bytes used, id %u (new at %d:%d)\n",
           quota, quota, a->id, line, col);
    fflush(stdout);
    return a;
}

bel_val bel_arena_handle(bel_arena *a) {
    bel_val v;
    memset(&v, 0, sizeof v);
    v.tag = BEL_ARENA;
    v.region = a;
    return v;
}

void bel_arena_free(bel_arena *a) {
#ifdef BEL_REGION_DEBUG
    if (!a->alive) {
        char msg[160];
        const char *hints[2];
        snprintf(msg, sizeof msg, "region #%u was already freed (double free)",
                 a->id);
        hints[0] = "a second `free_region()` is a lifetime bug, not a no-op";
        hints[1] = "there is no per-object free and no defer: write the free once";
        bel_die("E_REGION_DEAD", 0, 0, msg, hints, 2);
    }
#endif
    a->alive = 0;
    free(a->base);
    a->base = NULL;
    a->used = 0;
    a->cap = 0;
}

bel_val bel_arena_free_region(bel_gym *g, bel_arena *a, int line, int col) {
    (void)g;
#ifdef BEL_REGION_DEBUG
    if (!a->alive) {
        char msg[192];
        const char *hints[3];
        snprintf(msg, sizeof msg,
                 "region #%u was already freed (double free)", a->id);
        hints[0] = "a second `free_region()` is a lifetime bug, not a no-op";
        hints[1] = "there is no per-object free and no defer: write the free once";
        hints[2] = "remove the duplicate `a.free_region()`";
        bel_die("E_REGION_DEAD", line, col, msg, hints, 3);
    }
#endif
    (void)line;
    (void)col;
    bel_arena_free(a);
    return bel_unit(NULL);
}

bel_val bel_arena_alloc_val(bel_gym *g, bel_arena *a, int64_t sz, int line,
                            int col) {
    const char *hints[3];
#ifdef BEL_REGION_DEBUG
    if (!a->alive) {
        char msg[192];
        hints[0] = "allocation after `free_region()` is a lifetime bug";
        hints[1] = "copy out and return a GC value before freeing, or allocate earlier";
        snprintf(msg, sizeof msg, "region #%u is dead", a->id);
        bel_die("E_REGION_DEAD", line, col, msg, hints, 2);
    }
#endif
    if (sz < 0) {
        hints[0] = "a size is a byte count: it cannot be negative";
        hints[1] = "check the arithmetic that produced it";
        bel_die("E_REGION_QUOTA", line, col, "allocation size is negative", hints, 2);
    }
    if (sz > INT64_C(1048576)) {
        hints[0] = "one allocation may not exceed 1 MiB (the sealed max-alloc)";
        hints[1] = "split the value, or allocate it in the GC";
        bel_die("E_REGION_QUOTA", line, col,
                "allocation exceeds the 1 MiB max-alloc", hints, 2);
    }
    /* The per-allocation fuel charge mirrors interp.regionAlloc (Q-E). */
    g->steps += 1 + (int)(sz / 64);
    if (g->steps > g->fuel) {
        char msg[128];
        char hint[160];
        const char *fh[2];
        snprintf(msg, sizeof msg,
                 "evaluation step budget exhausted after %" PRId64 " steps",
                 g->fuel);
        snprintf(hint, sizeof hint, "raise --fuel (currently %" PRId64 " steps)",
                 g->fuel);
        fh[0] = hint;
        fh[1] = "or allocate less region memory: every allocation is a measured effect";
        bel_die("E_FUEL", line, col, msg, fh, 2);
    }
    if (a->used > a->cap || (size_t)sz > a->cap - a->used) {
        char msg[256];
        size_t remaining = (a->used <= a->cap) ? (a->cap - a->used) : 0;
        snprintf(msg, sizeof msg,
                 "allocation of %" PRId64 " bytes exceeds region #%u's remaining %zu bytes (quota %zu, used %zu)",
                 sz, a->id, remaining, a->cap, a->used);
        hints[0] = "the quota is the region's spatial bound; this allocation would cross it";
        hints[1] = "request a larger quota at `arena.new`, or free the region and start fresh";
        hints[2] = "the check is `sz <= quota - used`, never a promise to the callee";
        bel_die("E_REGION_QUOTA", line, col, msg, hints, 3);
    }
    (void)bel_arena_alloc(a, (size_t)sz);
    return bel_unit(NULL);
}

/* bel_copy_value deep-copies one value into `a`. Every owned byte goes through
 * a constructor taking `a`, so the region tag follows the copy and the host
 * allocator never learns about region memory. */
static bel_val bel_copy_value(bel_arena *a, bel_val v);

bel_val bel_arena_copy(bel_arena *a, bel_val v) {
#ifdef BEL_REGION_DEBUG
    if (!a->alive) {
        char msg[192];
        const char *hints[2];
        snprintf(msg, sizeof msg, "region #%u is dead (copy after free_region)",
                 a->id);
        hints[0] = "copying into a freed region is a lifetime bug";
        hints[1] = "copy before `free_region()`, or mint a fresh region";
        bel_die("E_REGION_DEAD", 0, 0, msg, hints, 2);
    }
#endif
    return bel_copy_value(a, v);
}

static bel_val bel_copy_value(bel_arena *a, bel_val v) {
    bel_val out;
    int i;
    /* C2-2 (§6.1): copying out of a dead region is the dangling-read bug, not a
     * value copy. The check is unconditional (release included), because the
     * source bytes live in a block that `free_region` already returned. An
     * arena handle is exempt: the handle itself is an RC-tier descriptor. */
    if (v.region != NULL && v.tag != BEL_ARENA && !v.region->alive) {
        char msg[192];
        const char *hints[2];
        snprintf(msg, sizeof msg,
                 "region #%u is dead (copy from a freed region)", v.region->id);
        hints[0] = "a region's death is wholesale: every value read from it is refused";
        hints[1] = "copy the value out before `free_region()`, or read it earlier";
        bel_die("E_REGION_DEAD", 0, 0, msg, hints, 2);
    }
    switch (v.tag) {
    case BEL_UNIT:
        return bel_unit(a);
    case BEL_INT:
        return bel_int(a, v.i);
    case BEL_BOOL:
        return bel_bool(a, v.b);
    case BEL_STRING:
        return bel_string(a, v.s);
    case BEL_ATOM:
        return bel_atom(a, v.s);
    case BEL_CAP:
        return bel_cap(a, v.s, v.label);
    case BEL_PRINCIPAL:
        /* A principal is an index plus a role tag for rendering; it owns no
         * authority bytes. In the GC tier the value is trivially copyable and
         * the role string is never freed; in an arena the tag string is copied
         * into the bump block so no pointer escapes the region. */
        if (a == NULL) {
            return v;
        }
        memset(&out, 0, sizeof out);
        out.tag = BEL_PRINCIPAL;
        out.region = a;
        out.i = v.i;
        out.s = bel_strdup_a(a, v.s);
        return out;
    case BEL_SESSION:
        /* C3-3: a Session owns three scalar fields and its strings; copy them
         * into the target pool. There is no authority behind the value (the
         * token lives only in the transport), so a copy is a value copy. */
        if (a == NULL) {
            return v;
        }
        memset(&out, 0, sizeof out);
        out.tag = BEL_SESSION;
        out.region = a;
        out.s = bel_strdup_a(a, v.s);
        out.label = bel_strdup_a(a, v.label);
        out.b = v.b;
        out.i = v.i;
        return out;
    case BEL_ROW:
        memset(&out, 0, sizeof out);
        out.tag = BEL_ROW;
        out.region = a;
        out.nfields = v.nfields;
        out.fields = bel_agg_alloc(a, (size_t)v.nfields * sizeof *out.fields, BEL_RC_KIND_FIELDS);
        for (i = 0; i < v.nfields; i++) {
            out.fields[i].name = bel_strdup_a(a, v.fields[i].name);
            out.fields[i].val = bel_val_new_a(a, bel_copy_value(a, *v.fields[i].val));
        }
        return out;
    case BEL_RECORD:
        out = bel_record(a, v.type_name, NULL, NULL, 0);
        out.nfields = v.nfields;
        out.fields = bel_agg_alloc(a, (size_t)v.nfields * sizeof *out.fields, BEL_RC_KIND_FIELDS);
        for (i = 0; i < v.nfields; i++) {
            out.fields[i].name = bel_strdup_a(a, v.fields[i].name);
            out.fields[i].val = bel_val_new_a(a, bel_copy_value(a, *v.fields[i].val));
        }
        return out;
    case BEL_ENUM:
        /* Every payload copies, exactly like the construction stored them
         * (bel_enum_multi's slot stores). */
        if (v.nitems > 0) {
            bel_val *slots = bel_xmalloc((size_t)v.nitems * sizeof *slots);
            for (i = 0; i < v.nitems; i++) {
                slots[i] = bel_copy_value(a, v.items[i]);
            }
            return bel_enum_multi(a, v.type_name, v.case_name, v.nitems, slots);
        }
        return bel_enum_multi(a, v.type_name, v.case_name, 0, NULL);
    case BEL_LIST:
        memset(&out, 0, sizeof out);
        out.tag = BEL_LIST;
        out.region = a;
        out.nitems = v.nitems;
        if (v.nitems > 0) {
            out.items = bel_agg_alloc(a, (size_t)v.nitems * sizeof *out.items, BEL_RC_KIND_ITEMS);
            for (i = 0; i < v.nitems; i++) {
                out.items[i] = bel_copy_value(a, v.items[i]);
            }
        }
        return out;
    case BEL_MAP:
        memset(&out, 0, sizeof out);
        out.tag = BEL_MAP;
        out.region = a;
        out.nmap = v.nmap;
        if (v.nmap > 0) {
            out.keys = bel_agg_alloc(a, (size_t)v.nmap * sizeof *out.keys, BEL_RC_KIND_KEYS);
            out.values = bel_agg_alloc(a, (size_t)v.nmap * sizeof *out.values, BEL_RC_KIND_VALUES);
            for (i = 0; i < v.nmap; i++) {
                out.keys[i] = bel_copy_value(a, v.keys[i]);
                out.values[i] = bel_copy_value(a, v.values[i]);
            }
        }
        return out;
    case BEL_FSNODE:
        memset(&out, 0, sizeof out);
        out.tag = BEL_FSNODE;
        out.region = a;
        out.path = bel_strdup_a(a, v.path);
        out.content = bel_strdup_a(a, v.content);
        return out;
    case BEL_AUDIT:
        memset(&out, 0, sizeof out);
        out.tag = BEL_AUDIT;
        out.region = a;
        out.seq = v.seq;
        out.evtag = v.evtag;
        out.evs = bel_strdup_a(a, v.evs);
        return out;
    case BEL_ARENA:
        return v;
    }
    memset(&out, 0, sizeof out);
    out.tag = BEL_UNIT;
    return out;
}

/* ------------------------------------------------------------------ */
/* Lifecycle and evaluation guards                                     */
/* ------------------------------------------------------------------ */

void bel_gym_init(bel_gym *g, int64_t seed) {
    memset(g, 0, sizeof *g);
    g->seed = (uint64_t)seed;
    g->pcg_hi = (uint64_t)seed;
    g->pcg_lo = UINT64_C(0x9e3779b97f4a7c15);
    g->clock_at = 0;
    g->steps = 0;
    g->fuel = INT64_C(100000);
    g->depth = 0;
    g->max_depth = 256;
    /* C-1: handle 0 is Guest and is never minted; the first mint is h=1. */
    g->principal_next = 1;
    /* AP-2b-ii: the compiled tier's session TTLs mirror interp's defaults
     * (12 h absolute / 30 min idle), so a compiled login's record carries both
     * clocks — closing the AP-1 deviation (the transport used to mint idle=0).
     * Lineage ids are monotonic like the principal handles. */
    g->session_ttl = INT64_C(12) * 60 * 60 * 1000;
    g->session_idle_ttl = INT64_C(30) * 60 * 1000;
    g->lineage_next = 1;
}

void bel_rt_gym_set_session_ttl(bel_gym *g, int64_t absolute_ms, int64_t idle_ms) {
    if (g == NULL) {
        return;
    }
    if (absolute_ms > 0) {
        g->session_ttl = absolute_ms;
    }
    if (idle_ms > 0) {
        g->session_idle_ttl = idle_ms;
    }
}

void bel_tick(bel_gym *g, int line, int col) {
    char msg[128];
    char hint[160];
    const char *hints[2];
    g->steps++;
    if (g->steps > g->fuel) {
        snprintf(msg, sizeof msg,
                 "evaluation step budget exhausted after %" PRId64 " steps",
                 g->fuel);
        snprintf(hint, sizeof hint, "raise --fuel (currently %" PRId64 " steps)",
                 g->fuel);
        hints[0] = hint;
        hints[1] = "or remove unbounded recursion: bodies have no loops, so "
                   "recursion is the only way to run forever";
        bel_die("E_FUEL", line, col, msg, hints, 2);
    }
}

void bel_enter(bel_gym *g, int line, int col) {
    char hint[96];
    const char *hints[2];
    bel_tick(g, line, col);
    if (g->depth >= g->max_depth) {
        snprintf(hint, sizeof hint, "depth limit: %d", g->max_depth);
        hints[0] = hint;
        hints[1] = "recursion is bounded by a depth guard as well as --fuel";
        bel_die("E_RUNTIME", line, col, "call depth limit exceeded", hints, 2);
    }
    g->depth++;
}

void bel_leave(bel_gym *g) {
    if (g->depth > 0) {
        g->depth--;
    }
}

/* ------------------------------------------------------------------ */
/* Identity (C-1)                                                      */
/* ------------------------------------------------------------------ */

/* The seed table is a CONSTANT, not seed-derived: the compiled runtime carries
 * the same five rows in the same declaration order as interp/identity.go's
 * SeededUsers. `--seed` changes the scratch DB and the random stream, never
 * the user table. `school` is schoolForUser(scope): only a Teacher has one,
 * and it is the scope's parenthesised interior (`School(sch1)` -> `sch1`). */
typedef struct {
    const char *id;
    const char *email;
    const char *secret;
    const char *role;
    const char *scope;
    const char *school;
} bel_seed_user;

static const bel_seed_user bel_seed_users[] = {
    {"s1", "student@demo.belay", "demo-student", "Student", "Student(s1)", ""},
    {"s2", "other@demo.belay", "demo-other", "Student", "Student(s2)", ""},
    {"t1", "teacher@demo.belay", "demo-teacher", "Teacher", "School(sch1)", "sch1"},
    {"t2", "teacher2@demo.belay", "demo-teacher2", "Teacher", "School(sch2)", "sch2"},
    {"a1", "admin@demo.belay", "demo-admin", "Admin", "All", ""},
};

#define BEL_SEED_NUSERS ((int)(sizeof bel_seed_users / sizeof bel_seed_users[0]))

/* Dead rows keep their index but lose their role. Expiry marks a row dead on
 * observation, mirroring ResolveSessionAuth's delete-on-expiry: a stale handle
 * resolves to nothing, not to a rebound identity. */
static void bel_principal_kill(bel_principal_row *row) {
    row->role = NULL;
}

static const bel_principal_row *bel_principal_row_of(bel_gym *g, bel_principal p,
                                                     int line, int col) {
    const char *hints[3];
    if (p.idx == 0) {
        hints[0] = "the zero handle is Guest: it names no identity";
        hints[1] = "a Principal enters at a parameter (or the entry binder mints it)";
        hints[2] = "application code has no constructor; this is a bypassed checker";
        bel_die("E_IDENTITY_INVALID", line, col,
                "principal handle is the zero handle (Guest)", hints, 3);
    }
    if (p.idx > g->nprincipals) {
        char msg[160];
        snprintf(msg, sizeof msg,
                 "principal handle %u is outside the live table (0..%u)", p.idx,
                 g->nprincipals);
        hints[0] = "handles are minted by the runtime only; a guessed index is a bypass";
        hints[1] = "indexes are monotonic and never reused, so out-of-range is never stale-but-valid";
        hints[2] = "this is a runtime fault, not an AuthError value";
        bel_die("E_IDENTITY_INVALID", line, col, msg, hints, 3);
    }
    {
        const bel_principal_row *row = &g->principals[p.idx - 1];
        if (row->role == NULL) {
            char msg[160];
            snprintf(msg, sizeof msg, "principal handle %u names a dead row", p.idx);
            hints[0] = "expiry marks a row dead; a dead handle is rejected, never rebound";
            hints[1] = "re-acquire identity through the audited mint, do not reuse the handle";
            bel_die("E_IDENTITY_INVALID", line, col, msg, hints, 2);
        }
        return row;
    }
}

/* The canonical receipt formatter. Declared here because the mint prints the
 * receipt for the row it just appended; the validating public wrapper is below
 * the readers. */
static char *bel_receipt_row(const bel_principal_row *row, uint32_t idx);

/* principal_append is the one row-append primitive. It is PURE with respect to
 * fuel and output: it neither ticks nor prints a receipt. Its two callers own
 * those decisions. bel_rt_principal_mint (the harness-boundary mint) ticks and
 * prints the canonical receipt; bel_rt_principal_mint_event (the runloop's
 * per-event identity proof) does neither, because interp.Gym.principalForRole
 * is a pure value builder and the compiled tier must match its fuel accounting
 * above the cut line as well as its output.
 *
 * WHY the latch: with a uint32_t index starting at 1 the space is 2^32-1
 * handles. On the increment that would wrap we latch and return the zero
 * handle; no wraparound, ever. Fuel makes this unreachable normally, so the
 * latch is the belt for a runtime bug, not a user-visible path.
 * Returns the monotonic index, or 0 when the space is latched exhausted. */
static bel_principal principal_append(bel_gym *g, const char *role,
                                     const char *user, const char *school,
                                     int write, int64_t expires_at) {
    bel_principal zero;
    bel_principal_row *row;
    uint32_t idx;
    zero.idx = 0;

    if (g->principal_exhausted || g->principal_next == UINT32_MAX) {
        g->principal_exhausted = 1;
        return zero;
    }
    if (g->nprincipals == g->capprincipals) {
        uint32_t cap = g->capprincipals ? g->capprincipals * 2 : 8;
        g->principals = bel_xrealloc(g->principals,
                                     (size_t)cap * sizeof *g->principals);
        g->capprincipals = cap;
    }
    idx = g->principal_next++;
    row = &g->principals[g->nprincipals];
    row->role = bel_xstrdup(role == NULL ? "" : role);
    row->user = bel_xstrdup(user == NULL ? "" : user);
    row->school = bel_xstrdup(school == NULL ? "" : school);
    row->write = (uint8_t)(write != 0);
    row->expires_at = expires_at;
    g->nprincipals++;
    zero.idx = idx;
    return zero;
}

bel_principal bel_rt_principal_mint(bel_gym *g, const char *role, const char *user,
                                    const char *school, int write,
                                    int64_t expires_at) {
    bel_principal p;

    /* One mint costs one fuel step, exactly as interpreter allocation does:
     * the fuel budget is the bound on the table, and exhaustion is E_FUEL. */
    bel_tick(g, 0, 0);

    p = principal_append(g, role, user, school, write, expires_at);
    if (p.idx == 0) {
        return p;
    }
    {
        char *receipt;
        /* The appended row is the LAST row, not necessarily `idx - 1`: the
         * handle index and the table length are independent counters (the latch
         * test deliberately pokes next past the table). */
        receipt = bel_receipt_row(&g->principals[g->nprincipals - 1], p.idx);
        printf("%s\n", receipt);
        free(receipt);
        fflush(stdout);
    }
    return p;
}

bel_val bel_rt_principal_bind(bel_gym *g, const char *role, int write, int line,
                              int col) {
    const bel_seed_user *user = NULL;
    bel_principal p;
    bel_val v;
    int i;
    for (i = 0; i < BEL_SEED_NUSERS; i++) {
        /* The FIRST seeded user with the role, exactly the interpreter's
         * SeededUserForRole scan; two runs observe the same handle contents. */
        if (strcmp(bel_seed_users[i].role, role == NULL ? "" : role) == 0) {
            user = &bel_seed_users[i];
            break;
        }
    }
    p = bel_rt_principal_mint(g, role, user == NULL ? "" : user->id,
                              user == NULL ? "" : user->school, write, 0);
    if (p.idx == 0) {
        const char *hints[2];
        hints[0] = "the handle space is exhausted and latched; the mint refuses forever";
        hints[1] = "a program that mints 2^32 identities has a different problem";
        bel_die("E_IDENTITY_EXHAUSTED", line, col,
                "the principal handle space is exhausted (2^32-1 minted)", hints, 2);
    }
    /* Boxing the handle for the bel_val ABI is not a constructor: it copies an
     * index the runtime just minted. The role string is carried only so the
     * renderer can print <principal Role> without an ambient gym pointer. */
    memset(&v, 0, sizeof v);
    v.tag = BEL_PRINCIPAL;
    v.i = (int64_t)p.idx;
    /* The role is part of the identity proof, not of the seeded-user lookup:
     * a role with no seeded user still renders `<principal Role>`, exactly as
     * interp/value.go's PrincipalValue does. */
    v.s = (char *)(role == NULL ? "" : role);
    return v;
}

/* The runloop's per-event identity proof (IT-5 §11). interp.principalForRole
 * is a PURE value builder — it ticks nothing and prints nothing — so the
 * compiled event mint must be equally invisible: the same output above the cut
 * line and the same fuel accounting. It therefore appends through
 * principal_append directly, skipping the harness mint's tick and receipt.
 *
 * WHY a table row at all when the interpreter builds a bare value: the C
 * identity model is a validated handle, not a value bag. A handler's reader
 * (live/has_role/user/school) must be able to validate the handle it is
 * handed, so the runtime records one row per dispatch. The row append is
 * program-invisible; it is the representation the compiled tier needs to make
 * the interpreter's pure value semantics work behind a capability handle.
 *
 * A latched handle space returns the zero handle (Guest); a reader rejects it
 * with E_IDENTITY_INVALID. That path is unreachable under the fuel budget (one
 * row per handled event, bounded by fuel), so no receipt/die is added here:
 * the mint itself stays pure. */
bel_val bel_rt_principal_mint_event(bel_gym *g, const char *role, int write) {
    const bel_seed_user *user = NULL;
    bel_principal p;
    bel_val v;
    int i;

    for (i = 0; i < BEL_SEED_NUSERS; i++) {
        /* The FIRST seeded user with the role, exactly
         * bel_rt_principal_bind's scan and interp.SeededUserForRole. */
        if (strcmp(bel_seed_users[i].role, role == NULL ? "" : role) == 0) {
            user = &bel_seed_users[i];
            break;
        }
    }
    p = principal_append(g, role, user == NULL ? "" : user->id,
                         user == NULL ? "" : user->school, write, 0);
    memset(&v, 0, sizeof v);
    v.tag = BEL_PRINCIPAL;
    v.i = (int64_t)p.idx;
    /* The role travels so the renderer can print `<principal Role>` without an
     * ambient gym pointer; it is identity proof, never lookup input. */
    v.s = (char *)(role == NULL ? "" : role);
    return v;
}

/* C3-3: the dispatch's session-principal mint. The row is already resolved from
 * the cookie token by the transport; this is the sealed conversion into the
 * validated Principal handle. It is PURE like the event mint (no tick, no
 * receipt): resolving a stored session is not a program-visible effect, and the
 * compiled tier must not add fuel the interpreter's socket binder does not. The
 * row's `user`/`school` are authoritative; nothing here is request-derived. */
bel_val bel_rt_principal_mint_session(bel_gym *g, const char *role,
                                      const char *user, const char *school,
                                      int write, int64_t expires_at) {
    bel_principal p = principal_append(g, role, user, school, write, expires_at);
    bel_val v;
    memset(&v, 0, sizeof v);
    v.tag = BEL_PRINCIPAL;
    v.i = (int64_t)p.idx;
    /* The role travels for rendering and for the reader backstop, exactly as
     * the other mints carry it. */
    v.s = (char *)(role == NULL ? "" : role);
    return v;
}

int bel_rt_principal_live(bel_gym *g, bel_principal p, int64_t now, int line,
                          int col) {
    bel_principal_row *row;
    const bel_principal_row *checked = bel_principal_row_of(g, p, line, col);
    /* `now` is the recorded authority step, never a wall clock. A nonzero
     * expiry is compared with `now > expires_at`, exactly interp/gym.go. */
    if (checked->expires_at != 0 && now > checked->expires_at) {
        row = &g->principals[p.idx - 1];
        bel_principal_kill(row);
        return 0;
    }
    return 1;
}

int bel_rt_principal_has_role(bel_gym *g, bel_principal p, const char *role,
                              int line, int col) {
    const bel_principal_row *row = bel_principal_row_of(g, p, line, col);
    /* A belt over the type: the checker already typed p, and this is the
     * runtime net for a bypassed checker or a union narrowing. */
    return strcmp(row->role, role == NULL ? "" : role) == 0;
}

const char *bel_rt_principal_role_name(bel_gym *g, bel_principal p, int line,
                                       int col) {
    return bel_principal_row_of(g, p, line, col)->role;
}

int bel_rt_principal_write(bel_gym *g, bel_principal p, int line, int col) {
    return bel_principal_row_of(g, p, line, col)->write != 0;
}

const char *bel_rt_principal_user(bel_gym *g, bel_principal p, int line, int col) {
    return bel_principal_row_of(g, p, line, col)->user;
}

const char *bel_rt_principal_school(bel_gym *g, bel_principal p, int line,
                                    int col) {
    return bel_principal_row_of(g, p, line, col)->school;
}

int bel_rt_principal_exhausted(bel_gym *g) {
    return g->principal_exhausted;
}

char *bel_rt_principal_receipt(bel_gym *g, bel_principal p, int line, int col);

/* Formatting is split from validation so the mint can print the receipt for a
 * row it just appended before the index/bounds invariant is observed by a
 * reader. The public receipt validates first; the mint already owns the row. */
static char *bel_receipt_row(const bel_principal_row *row, uint32_t idx) {
    int n = snprintf(NULL, 0,
                     "mint: h=%u role=%s user=%s school=%s write=%d exp=%" PRId64,
                     idx, row->role, row->user, row->school,
                     (int)row->write, row->expires_at);
    char *out = bel_xmalloc((size_t)n + 1);
    snprintf(out, (size_t)n + 1,
             "mint: h=%u role=%s user=%s school=%s write=%d exp=%" PRId64,
             idx, row->role, row->user, row->school, (int)row->write,
             row->expires_at);
    return out;
}

char *bel_rt_principal_receipt(bel_gym *g, bel_principal p, int line, int col) {
    return bel_receipt_row(bel_principal_row_of(g, p, line, col), p.idx);
}
/* ------------------------------------------------------------------ */
/* Value constructors                                                  */
/* ------------------------------------------------------------------ */

bel_val bel_unit(bel_arena *a) {
    bel_val v;
    memset(&v, 0, sizeof v);
    v.tag = BEL_UNIT;
    v.region = a;
    return v;
}

bel_val bel_int(bel_arena *a, int64_t n) {
    bel_val v;
    memset(&v, 0, sizeof v);
    v.tag = BEL_INT;
    v.region = a;
    v.i = n;
    return v;
}

bel_val bel_decimal(bel_arena *a, int64_t n, int scale) {
    bel_val v;
    memset(&v, 0, sizeof v);
    v.tag = BEL_DECIMAL;
    v.region = a;
    v.i = n;
    v.scale = scale;
    return v;
}

bel_val bel_bool(bel_arena *a, int b) {
    bel_val v;
    memset(&v, 0, sizeof v);
    v.tag = BEL_BOOL;
    v.region = a;
    v.b = b ? 1 : 0;
    return v;
}

bel_val bel_string(bel_arena *a, const char *s) {
    bel_val v;
    memset(&v, 0, sizeof v);
    v.tag = BEL_STRING;
    v.region = a;
    v.s = bel_strdup_a(a, s);
    return v;
}

bel_val bel_atom(bel_arena *a, const char *s) {
    bel_val v;
    memset(&v, 0, sizeof v);
    v.tag = BEL_ATOM;
    v.region = a;
    v.s = bel_strdup_a(a, s);
    return v;
}

bel_val bel_cap(bel_arena *a, const char *kind, const char *label) {
    bel_val v;
    memset(&v, 0, sizeof v);
    v.tag = BEL_CAP;
    v.region = a;
    v.s = bel_strdup_a(a, kind);
    v.label = bel_strdup_a(a, label);
    return v;
}

/* C3-3: the Session value. State is the renderable text; user is the subject
 * id; write is the CSRF bit; expires is the harness-clock expiry (0 = none).
 * The bearer token is NOT a value field — it stays in the transport's
 * server-side table (D-SESS). */
bel_val bel_session(bel_arena *a, const char *state, const char *user, int write,
                    int64_t expires_at) {
    bel_val v;
    memset(&v, 0, sizeof v);
    v.tag = BEL_SESSION;
    v.region = a;
    v.s = bel_strdup_a(a, state == NULL ? "" : state);
    v.label = bel_strdup_a(a, user == NULL ? "" : user);
    v.b = write ? 1 : 0;
    v.i = expires_at;
    return v;
}

bel_val bel_record(bel_arena *a, const char *type, const char *const *names,
                   bel_val *vals, int n) {
    bel_val v;
    int i;
    memset(&v, 0, sizeof v);
    v.tag = BEL_RECORD;
    v.region = a;
    v.type_name = bel_strdup_a(a, type);
    v.nfields = n;
    if (n > 0) {
        v.fields = bel_agg_alloc(a, (size_t)n * sizeof *v.fields, BEL_RC_KIND_FIELDS);
    }
    for (i = 0; i < n; i++) {
        v.fields[i].name = bel_strdup_a(a, names[i]);
        v.fields[i].val = bel_val_new_a(a, vals[i]);
    }
    return v;
}

bel_val bel_record_with(bel_gym *g, bel_val rec, const char *const *names,
                        bel_val *vals, int n, int line, int col) {
    bel_val out;
    int i, j, extra = 0;
    const char *hints[2];
    if (rec.tag != BEL_RECORD) {
        bel_die("E_RUNTIME", line, col, "record update needs a record value",
                NULL, 0);
        return rec;
    }
    /* Count names that are not already fields; they append in order. */
    for (i = 0; i < n; i++) {
        int found = 0;
        for (j = 0; j < rec.nfields; j++) {
            if (strcmp(rec.fields[j].name, names[i]) == 0) {
                found = 1;
                break;
            }
        }
        if (!found) {
            extra++;
        }
    }
    (void)g;
    (void)hints;
    out = bel_record(rec.region, rec.type_name, NULL, NULL, 0);
    out.fields = bel_agg_alloc(rec.region,
                               (size_t)(rec.nfields + extra) * sizeof *out.fields, BEL_RC_KIND_FIELDS);
    out.nfields = 0;
    for (j = 0; j < rec.nfields; j++) {
        bel_val nv = *rec.fields[j].val;
        for (i = 0; i < n; i++) {
            if (strcmp(rec.fields[j].name, names[i]) == 0) {
                nv = vals[i];
                break;
            }
        }
        out.fields[out.nfields].name = bel_strdup_a(rec.region, rec.fields[j].name);
        /* C2-2 (§6): the slot belongs to rec.region's pool. A region dest
         * copies a foreign value IN (bel_pool_store); an RC dest is an
         * UPDATE-site store, so an RC value gains a second owner (bel_rc_dup)
         * because the old record still holds its field (bel_store_update). */
        if (rec.region != NULL) {
            out.fields[out.nfields].val =
                bel_val_new_a(rec.region, bel_pool_store(rec.region, nv));
        } else {
            out.fields[out.nfields].val =
                bel_val_new_a(NULL, bel_store_update(NULL, nv));
        }
        out.nfields++;
    }
    for (i = 0; i < n; i++) {
        int found = 0;
        for (j = 0; j < rec.nfields; j++) {
            if (strcmp(rec.fields[j].name, names[i]) == 0) {
                found = 1;
                break;
            }
        }
        if (!found) {
            out.fields[out.nfields].name = bel_strdup_a(rec.region, names[i]);
            if (rec.region != NULL) {
                out.fields[out.nfields].val =
                    bel_val_new_a(rec.region, bel_pool_store(rec.region, vals[i]));
            } else {
                out.fields[out.nfields].val =
                    bel_val_new_a(NULL, bel_store_update(NULL, vals[i]));
            }
            out.nfields++;
        }
    }
    return out;
}

bel_val bel_enum_multi(bel_arena *a, const char *type, const char *case_name,
                       int n, bel_val *items) {
    bel_val v;
    int i;
    memset(&v, 0, sizeof v);
    v.tag = BEL_ENUM;
    v.region = a;
    v.type_name = bel_strdup_a(a, type);
    v.case_name = bel_strdup_a(a, case_name);
    if (n > 0 && items != NULL) {
        v.nitems = n;
        v.items = bel_agg_alloc(a, (size_t)n * sizeof *v.items, BEL_RC_KIND_ITEMS);
        /* C2-2 (§6.3): a constructor element-store dispatches on the owning
         * pool, so a region enum never holds an RC pointer and an RC enum
         * copies a region payload out. One store per payload slot, exactly
         * like the single-payload spelling below. */
        for (i = 0; i < n; i++) {
            v.items[i] = bel_pool_store(a, items[i]);
        }
    }
    return v;
}

bel_val bel_enum(bel_arena *a, const char *type, const char *case_name,
                 int has_payload, bel_val payload) {
    if (has_payload) {
        return bel_enum_multi(a, type, case_name, 1, &payload);
    }
    return bel_enum_multi(a, type, case_name, 0, NULL);
}

int bel_enum_is(bel_gym *g, bel_val v, const char *case_name, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    return v.tag == BEL_ENUM && v.case_name != NULL &&
           strcmp(v.case_name, case_name) == 0;
}

bel_val bel_enum_payload(bel_gym *g, bel_val v, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    if (v.tag == BEL_ENUM && v.nitems > 0) {
        return v.items[0];
    }
    return bel_unit(NULL);
}

/* T-2 multi-payload dispatch: bind one payload by index. Out of range lowers
 * the unit shape (bel_enum_payload's tolerance); the checker refuses an arm
 * whose arity disagrees with the case. */
bel_val bel_enum_payload_at(bel_gym *g, bel_val v, int i, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    if (v.tag == BEL_ENUM && i >= 0 && i < v.nitems) {
        return v.items[i];
    }
    return bel_unit(NULL);
}

bel_val bel_rt_field_check(bel_gym *g, bel_val cond, const char *claim,
                           int line, int col) {
    char msg[320];
    const char *hints[2];
    (void)g;
    if (cond.tag != BEL_BOOL || !cond.b) {
        snprintf(msg, sizeof msg, "field claim violated: %s",
                 claim == NULL ? "" : claim);
        hints[0] = "the claim was not provable at check time, so the runtime check is the fallback";
        hints[1] = "the constructed value does not satisfy the type's declared invariant";
        bel_die("E_RUNTIME", line, col, msg, hints, 2);
    }
    return bel_unit(NULL);
}

bel_val bel_rt_enum_dispatch_fallthrough(bel_gym *g, int line, int col) {
    const char *hints[2];
    (void)g;
    hints[0] = "the enum declaration is exhaustive in the checker; reaching here means the value was not a declared case";
    hints[1] = "check the value and the enum declaration";
    bel_die("E_RUNTIME", line, col, "dispatch fell through — enum violated?", hints, 2);
    return bel_unit(NULL);
}

/* ------------------------------------------------------------------ */
/* Canonical rendering (interp.Render)                                 */
/* ------------------------------------------------------------------ */

/* bel_quote_string returns a malloc'd Belay string literal for s. It is the
 * single quoting rule, shared with interp.Quote (M10): printable ASCII passes
 * through, the common controls use short escapes, and every other BYTE becomes
 * `\xNN`. Byte-level quoting is what makes UTF-8 render as its component bytes
 * and keeps the interpreter and C output byte-identical. */
static char *bel_quote_string(const char *s) {
    const unsigned char *p = (const unsigned char *)(s == NULL ? "" : s);
    size_t n = strlen((const char *)p);
    char *out = bel_xmalloc(n * 4 + 3);
    size_t at = 0;
    out[at++] = '"';
    for (; *p != '\0'; p++) {
        unsigned char c = *p;
        const char *esc = NULL;
        switch (c) {
        case '"':
            esc = "\\\"";
            break;
        case '\\':
            esc = "\\\\";
            break;
        case '\n':
            esc = "\\n";
            break;
        case '\t':
            esc = "\\t";
            break;
        case '\r':
            esc = "\\r";
            break;
        case '\a':
            esc = "\\a";
            break;
        case '\b':
            esc = "\\b";
            break;
        case '\f':
            esc = "\\f";
            break;
        case '\v':
            esc = "\\v";
            break;
        default:
            break;
        }
        if (esc != NULL) {
            size_t el = strlen(esc);
            memcpy(out + at, esc, el);
            at += el;
        } else if (c >= 0x20 && c < 0x7f) {
            out[at++] = (char)c;
        } else {
            static const char hex[] = "0123456789abcdef";
            out[at++] = '\\';
            out[at++] = 'x';
            out[at++] = hex[c >> 4];
            out[at++] = hex[c & 0xf];
        }
    }
    out[at++] = '"';
    out[at] = '\0';
    return out;
}

/* bel_buf is a growable byte buffer. It exists so the canonical renderer has
 * ONE implementation (bel_render_buf): bel_render_value copies the buffer to a
 * stream and bel_interp copies it into a String. Two independent renderers
 * would drift, and the parity contract is byte-identical output with
 * interp.Render (M17b). */
typedef struct {
    char *data;
    size_t len;
    size_t cap;
} bel_buf;

static void bel_buf_init(bel_buf *b) {
    b->cap = 64;
    b->len = 0;
    b->data = bel_xmalloc(b->cap);
    b->data[0] = '\0';
}

static void bel_buf_add(bel_buf *b, const char *s, size_t n) {
    if (b->len + n + 1 > b->cap) {
        while (b->cap < b->len + n + 1) {
            b->cap *= 2;
        }
        b->data = bel_xrealloc(b->data, b->cap);
    }
    if (n > 0) {
        memcpy(b->data + b->len, s, n);
    }
    b->len += n;
    b->data[b->len] = '\0';
}

static void bel_buf_puts(bel_buf *b, const char *s) {
    const char *t = s == NULL ? "" : s;
    bel_buf_add(b, t, strlen(t));
}

static void bel_buf_putc(bel_buf *b, char c) { bel_buf_add(b, &c, 1); }

static void bel_buf_int(bel_buf *b, int64_t n) {
    char tmp[32];
    snprintf(tmp, sizeof tmp, "%" PRId64, n);
    bel_buf_puts(b, tmp);
}

static void bel_buf_size(bel_buf *b, size_t n) {
    char tmp[32];
    snprintf(tmp, sizeof tmp, "%zu", n);
    bel_buf_puts(b, tmp);
}

static void bel_quote_buf(bel_buf *b, const char *s) {
    char *q = bel_quote_string(s);
    bel_buf_puts(b, q);
    free(q);
}

static void bel_quote(FILE *out, const char *s) {
    char *q = bel_quote_string(s);
    fputs(q, out);
    free(q);
}

static int bel_field_ptr_cmp(const void *pa, const void *pb) {
    const bel_field *a = *(const bel_field *const *)pa;
    const bel_field *b = *(const bel_field *const *)pb;
    return strcmp(a->name, b->name);
}

static void bel_render_event_buf(bel_buf *b, bel_tag tag, const char *s) {
    if (tag == BEL_STRING) {
        bel_quote_buf(b, s);
    } else {
        bel_buf_puts(b, s);
    }
}

/* bel_render_buf writes the canonical form of v (interp.Render). It is the
 * single renderer: every branch below mirrors Render's text exactly. */
/* NT-1: render a scaled Decimal as fixed point, byte-for-byte with
 * interp.renderDecimal: N / 10^scale with `scale` fractional digits (at least
 * one integer digit). scale <= 0 renders like an Int. */
static void bel_render_decimal_buf(bel_buf *b, bel_val v) {
    char tmp[32];
    char *padded;
    char *out;
    uint64_t u;
    int len, paddedLen, intDigits, i;
    if (v.scale <= 0) {
        bel_buf_int(b, v.i);
        return;
    }
    u = v.i < 0 ? (uint64_t)(-(v.i + 1)) + 1 : (uint64_t)v.i;
    len = snprintf(tmp, sizeof tmp, "%llu", (unsigned long long)u);
    paddedLen = len > v.scale ? len : v.scale + 1;
    padded = (char *)bel_xmalloc((size_t)paddedLen + 1);
    for (i = 0; i < paddedLen; i++) {
        padded[i] = '0';
    }
    padded[paddedLen] = '\0';
    memcpy(padded + paddedLen - len, tmp, (size_t)len);
    intDigits = paddedLen - v.scale;
    out = (char *)bel_xmalloc((size_t)paddedLen + 2);
    memcpy(out, padded, (size_t)intDigits);
    out[intDigits] = '.';
    memcpy(out + intDigits + 1, padded + intDigits, (size_t)v.scale);
    out[paddedLen + 1] = '\0';
    if (v.i < 0) {
        bel_buf_putc(b, '-');
    }
    bel_buf_puts(b, out);
    free(padded);
    free(out);
}

static void bel_render_buf(bel_buf *b, bel_val v) {
    int i;
    switch (v.tag) {
    case BEL_UNIT:
        bel_buf_puts(b, "()");
        break;
    case BEL_INT:
        bel_buf_int(b, v.i);
        break;
    case BEL_DECIMAL:
        bel_render_decimal_buf(b, v);
        break;
    case BEL_INTERVAL:
        bel_buf_putc(b, '[');
        {
            bel_val lo = bel_decimal(NULL, v.ivlo_n, v.ivlo_scale);
            bel_val hi = bel_decimal(NULL, v.ivhi_n, v.ivhi_scale);
            bel_render_buf(b, lo);
            bel_buf_puts(b, ", ");
            bel_render_buf(b, hi);
        }
        bel_buf_putc(b, ']');
        break;
    case BEL_SET:
        bel_buf_puts(b, "Set{");
        for (i = 0; i < v.nitems; i++) {
            if (i > 0) {
                bel_buf_puts(b, ", ");
            }
            bel_render_buf(b, v.items[i]);
        }
        bel_buf_putc(b, '}');
        break;
    case BEL_STRING:
        bel_quote_buf(b, v.s);
        break;
    case BEL_ATOM:
        bel_buf_puts(b, v.s);
        break;
    case BEL_BOOL:
        bel_buf_puts(b, v.b ? "true" : "false");
        break;
    case BEL_ROW: {
        bel_field **sorted = bel_xcalloc((size_t)v.nfields, sizeof *sorted);
        for (i = 0; i < v.nfields; i++) {
            sorted[i] = &v.fields[i];
        }
        qsort(sorted, (size_t)v.nfields, sizeof *sorted, bel_field_ptr_cmp);
        bel_buf_puts(b, "Row{");
        for (i = 0; i < v.nfields; i++) {
            if (i > 0) {
                bel_buf_puts(b, ", ");
            }
            bel_buf_puts(b, sorted[i]->name);
            bel_buf_puts(b, ": ");
            bel_render_buf(b, *sorted[i]->val);
        }
        bel_buf_putc(b, '}');
        free(sorted);
        break;
    }
    case BEL_RECORD:
        bel_buf_puts(b, v.type_name);
        bel_buf_putc(b, '{');
        for (i = 0; i < v.nfields; i++) {
            if (i > 0) {
                bel_buf_puts(b, ", ");
            }
            bel_buf_puts(b, v.fields[i].name);
            bel_buf_puts(b, ": ");
            bel_render_buf(b, *v.fields[i].val);
        }
        bel_buf_putc(b, '}');
        break;
    case BEL_ENUM:
        bel_buf_puts(b, v.type_name);
        bel_buf_putc(b, '.');
        bel_buf_puts(b, v.case_name);
        if (v.nitems > 0) {
            /* Every payload in declaration order, exactly like interp.Render
             * (T-2 multi-payload cases: `Reply.made(7, "pos")`). */
            bel_buf_putc(b, '(');
            for (i = 0; i < v.nitems; i++) {
                if (i > 0) {
                    bel_buf_puts(b, ", ");
                }
                bel_render_buf(b, v.items[i]);
            }
            bel_buf_putc(b, ')');
        }
        break;
    case BEL_FSNODE:
        bel_buf_puts(b, "FsNode{path: ");
        bel_quote_buf(b, v.path);
        bel_buf_puts(b, ", bytes: ");
        bel_buf_size(b, strlen(v.content == NULL ? "" : v.content));
        bel_buf_putc(b, '}');
        break;
    case BEL_AUDIT:
        bel_buf_puts(b, "AuditEntry{seq: ");
        bel_buf_int(b, v.seq);
        bel_buf_puts(b, ", event: ");
        bel_render_event_buf(b, v.evtag, v.evs);
        bel_buf_putc(b, '}');
        break;
    case BEL_LIST:
        bel_buf_putc(b, '[');
        for (i = 0; i < v.nitems; i++) {
            if (i > 0) {
                bel_buf_puts(b, ", ");
            }
            bel_render_buf(b, v.items[i]);
        }
        bel_buf_putc(b, ']');
        break;
    case BEL_MAP:
        if (v.nmap == 0) {
            bel_buf_puts(b, "[:]");
            break;
        }
        bel_buf_putc(b, '[');
        for (i = 0; i < v.nmap; i++) {
            if (i > 0) {
                bel_buf_puts(b, ", ");
            }
            bel_render_buf(b, v.keys[i]);
            bel_buf_puts(b, ": ");
            bel_render_buf(b, v.values[i]);
        }
        bel_buf_putc(b, ']');
        break;
    case BEL_CAP:
        bel_buf_puts(b, "<capability ");
        bel_buf_puts(b, v.s);
        bel_buf_putc(b, '>');
        break;
    case BEL_PRINCIPAL:
        /* interp/value.go renders PrincipalValue as `<principal Role>`. The
         * role is the only field the value model exposes; the handle itself is
         * not a token and never prints. */
        bel_buf_puts(b, "<principal ");
        bel_buf_puts(b, v.s == NULL ? "" : v.s);
        bel_buf_putc(b, '>');
        break;
    case BEL_SESSION:
        /* C3-3: interp.Render renders a Session by its state text:
         * SessionValue{State: "Guest"} -> `<session Guest>`. The token is never
         * part of the value and never prints. */
        bel_buf_puts(b, "<session ");
        bel_buf_puts(b, v.s == NULL ? "" : v.s);
        bel_buf_putc(b, '>');
        break;
    case BEL_ARENA:
        /* The checker refuses rendering an Arena; keep the shape honest if a
         * bypass reaches the renderer. */
        bel_buf_puts(b, "<arena ");
        bel_buf_int(b, (int64_t)v.region->id);
        bel_buf_putc(b, '>');
        break;
    default:
        bel_buf_puts(b, "<value>");
        break;
    }
}

void bel_render_value(FILE *out, bel_val v) {
    bel_buf b;
    bel_buf_init(&b);
    bel_render_buf(&b, v);
    fwrite(b.data, 1, b.len, out);
    free(b.data);
}

/* bel_render_canon renders the canonical form of v (interp.Render) into a
 * malloc'd, NUL-terminated string the caller owns. It is the serve tier's
 * text/plain body renderer — writeRouteResult's Render branch for a form
 * route's plain 200 and a no-body Result.ok — the same bel_render_buf with a
 * string return instead of a stream, so the parity contract stays
 * byte-identical with interp.Render through ONE renderer (M17b). Strings
 * quote, records render `Name{field: value}`, exactly like bel_render_value. */
char *bel_render_canon(bel_val v, size_t *out_len) {
    bel_buf b;
    bel_buf_init(&b);
    bel_render_buf(&b, v);
    if (out_len != NULL) {
        *out_len = b.len;
    }
    return b.data;
}

/* bel_interp renders one interpolation part (interp.Display): a String passes
 * through unchanged, every other value uses its canonical Render form. */
bel_val bel_interp(bel_gym *g, bel_val v, int line, int col) {
    bel_buf b;
    bel_val out;
    (void)g;
    (void)line;
    (void)col;
    if (v.tag == BEL_STRING) {
        return v;
    }
    bel_buf_init(&b);
    bel_render_buf(&b, v);
    out = bel_string(NULL, bel_xstrndup(b.data, b.len));
    free(b.data);
    return out;
}

static void bel_display(FILE *out, bel_val v) {
    if (v.tag == BEL_STRING) {
        fputs(v.s == NULL ? "" : v.s, out);
    } else {
        bel_render_value(out, v);
    }
}

static const char *bel_type_name(bel_val v) {
    switch (v.tag) {
    case BEL_INT:
        return "Int";
    case BEL_DECIMAL:
        return "Decimal";
    case BEL_INTERVAL:
        return "Interval";
    case BEL_SET:
        return "Set";
    case BEL_STRING:
        return "String";
    case BEL_ATOM:
        return "Atom";
    case BEL_BOOL:
        return "Bool";
    case BEL_UNIT:
        return "Unit";
    case BEL_ROW:
        return "Row";
    case BEL_FSNODE:
        return "FsNode";
    case BEL_AUDIT:
        return "AuditEntry";
    case BEL_LIST:
        return "List";
    case BEL_MAP:
        return "Map";
    case BEL_RECORD:
    case BEL_ENUM:
        return v.type_name == NULL ? "value" : v.type_name;
    case BEL_CAP:
        return "Capability";
    case BEL_PRINCIPAL:
        return "Principal";
    case BEL_SESSION:
        return "Session";
    default:
        return "value";
    }
}

/* ------------------------------------------------------------------ */
/* ScratchDb: splitmix64, exactly as interp/scratchdb.go                */
/* ------------------------------------------------------------------ */

static uint64_t bel_mix(uint64_t x) {
    x += UINT64_C(0x9e3779b97f4a7c15);
    x = (x ^ (x >> 30)) * UINT64_C(0xbf58476d1ce4e5b9);
    x = (x ^ (x >> 27)) * UINT64_C(0x94d049bb133111eb);
    return x ^ (x >> 31);
}

static bel_field bel_mkfield(const char *name, bel_val v) {
    bel_field f;
    f.name = (char *)name;
    f.val = bel_val_new(v);
    return f;
}

static const char *const bel_scratch_names[] = {
    "Ada",    "Babbage", "Curie",   "Dijkstra", "Euler",    "Feynman",
    "Grace",  "Hopper",  "Lovelace", "Noether", "Ritchie",  "Turing",
};

static const char *const bel_scratch_tags[] = {
    ".alpha",
    ".beta",
    ".gamma",
    ".delta",
};

#define BEL_SCRATCH_ROWS 10

static bel_val bel_db_row(bel_gym *g, int64_t id) {
    uint64_t n = (uint64_t)id;
    uint64_t name_i = (bel_mix(g->seed ^ n ^ UINT64_C(0x6e616d65)) >> 33) %
                      (uint64_t)(sizeof bel_scratch_names / sizeof bel_scratch_names[0]);
    uint64_t tag_i = (bel_mix(g->seed ^ n ^ UINT64_C(0x746167)) >> 33) %
                     (uint64_t)(sizeof bel_scratch_tags / sizeof bel_scratch_tags[0]);
    int64_t value = (int64_t)(bel_mix(g->seed ^ n ^ UINT64_C(0x76616c75)) % 1000);
    bel_val v;
    bel_field *fields = bel_xcalloc(4, sizeof *fields);
    fields[0] = bel_mkfield("id", bel_int(NULL, id));
    fields[1] = bel_mkfield("name", bel_string(NULL, bel_scratch_names[name_i]));
    fields[2] = bel_mkfield("tag", bel_atom(NULL, bel_scratch_tags[tag_i]));
    fields[3] = bel_mkfield("value", bel_int(NULL, value));
    memset(&v, 0, sizeof v);
    v.tag = BEL_ROW;
    v.fields = fields;
    v.nfields = 4;
    return v;
}

/* ------------------------------------------------------------------ */
/* math/rand/v2 PCG, exactly as Go's rand.NewPCG + Uint64 + Int64N       */
/* ------------------------------------------------------------------ */

static void bel_mul64(uint64_t a, uint64_t b, uint64_t *hi, uint64_t *lo) {
    uint64_t a0 = a & UINT64_C(0xffffffff);
    uint64_t a1 = a >> 32;
    uint64_t b0 = b & UINT64_C(0xffffffff);
    uint64_t b1 = b >> 32;
    uint64_t p00 = a0 * b0;
    uint64_t p01 = a0 * b1;
    uint64_t p10 = a1 * b0;
    uint64_t p11 = a1 * b1;
    uint64_t mid = (p00 >> 32) + (p01 & UINT64_C(0xffffffff)) +
                   (p10 & UINT64_C(0xffffffff));
    *lo = (mid << 32) | (p00 & UINT64_C(0xffffffff));
    *hi = p11 + (p01 >> 32) + (p10 >> 32) + (mid >> 32);
}

static uint64_t bel_add64(uint64_t a, uint64_t b, uint64_t *carry) {
    uint64_t s = a + b;
    *carry = (s < a) ? 1 : 0;
    return s;
}

static void bel_pcg_next(bel_gym *g, uint64_t *hi_out, uint64_t *lo_out) {
    const uint64_t mul_hi = UINT64_C(2549297995355413924);
    const uint64_t mul_lo = UINT64_C(4865540595714422341);
    const uint64_t inc_hi = UINT64_C(6364136223846793005);
    const uint64_t inc_lo = UINT64_C(1442695040888963407);
    uint64_t hi, lo, carry;
    bel_mul64(g->pcg_lo, mul_lo, &hi, &lo);
    hi += g->pcg_hi * mul_lo + g->pcg_lo * mul_hi;
    lo = bel_add64(lo, inc_lo, &carry);
    hi = hi + inc_hi + carry;
    g->pcg_lo = lo;
    g->pcg_hi = hi;
    *hi_out = hi;
    *lo_out = lo;
}

static uint64_t bel_uint64(bel_gym *g) {
    const uint64_t cheap_mul = UINT64_C(0xda942042e4dd58b5);
    uint64_t hi, lo;
    bel_pcg_next(g, &hi, &lo);
    hi ^= hi >> 32;
    hi *= cheap_mul;
    hi ^= hi >> 48;
    hi *= (lo | 1);
    return hi;
}

static uint64_t bel_uint64n(bel_gym *g, uint64_t n) {
    uint64_t hi, lo;
    if ((n & (n - 1)) == 0) {
        return bel_uint64(g) & (n - 1);
    }
    bel_mul64(bel_uint64(g), n, &hi, &lo);
    if (lo < n) {
        uint64_t thresh = (uint64_t)(-n) % n;
        while (lo < thresh) {
            bel_mul64(bel_uint64(g), n, &hi, &lo);
        }
    }
    return hi;
}

/* ------------------------------------------------------------------ */
/* Virtual filesystem: path.Clean + map semantics                      */
/* ------------------------------------------------------------------ */

static char *bel_clean_path(const char *raw) {
    const char *p = raw;
    char **segs = NULL;
    size_t nsegs = 0, capsegs = 0;
    size_t i, len;
    char *out;

    while (*p != '\0') {
        const char *start;
        while (*p == '/') {
            p++;
        }
        if (*p == '\0') {
            break;
        }
        start = p;
        while (*p != '\0' && *p != '/') {
            p++;
        }
        len = (size_t)(p - start);
        if (len == 1 && start[0] == '.') {
            continue;
        }
        if (len == 2 && start[0] == '.' && start[1] == '.') {
            if (nsegs > 0) {
                nsegs--;
            }
            continue;
        }
        if (nsegs == capsegs) {
            capsegs = capsegs == 0 ? 4 : capsegs * 2;
            segs = realloc(segs, capsegs * sizeof *segs);
            if (segs == NULL) {
                fputs("belay runtime: out of memory\n", stderr);
                exit(1);
            }
        }
        segs[nsegs++] = bel_xstrndup(start, len);
    }

    len = 1; /* leading slash */
    for (i = 0; i < nsegs; i++) {
        len += strlen(segs[i]) + 1;
    }
    out = bel_xmalloc(len + 1);
    out[0] = '/';
    out[1] = '\0';
    {
        size_t at = 1;
        for (i = 0; i < nsegs; i++) {
            size_t slen = strlen(segs[i]);
            if (at > 1) {
                out[at++] = '/';
            }
            memcpy(out + at, segs[i], slen);
            at += slen;
            free(segs[i]);
        }
        out[at] = '\0';
    }
    free(segs);
    return out;
}

static int bel_path_under(const char *p, const char *prefix) {
    size_t n;
    if (strcmp(prefix, "/") == 0) {
        return 1;
    }
    n = strlen(prefix);
    return strcmp(p, prefix) == 0 ||
           (strncmp(p, prefix, n) == 0 && p[n] == '/');
}

static int bel_fs_find(bel_gym *g, const char *path) {
    int i;
    for (i = 0; i < g->nfiles; i++) {
        if (strcmp(g->files[i].path, path) == 0) {
            return i;
        }
    }
    return -1;
}

static bel_val bel_fs_write(bel_gym *g, const char *path, const char *content) {
    int i = bel_fs_find(g, path);
    bel_val v;
    if (i >= 0) {
        free(g->files[i].content);
        g->files[i].content = bel_xstrdup(content);
    } else {
        if (g->nfiles == g->capfiles) {
            g->capfiles = g->capfiles == 0 ? 8 : g->capfiles * 2;
            g->files = realloc(g->files, (size_t)g->capfiles * sizeof *g->files);
            if (g->files == NULL) {
                fputs("belay runtime: out of memory\n", stderr);
                exit(1);
            }
        }
        g->files[g->nfiles].path = bel_xstrdup(path);
        g->files[g->nfiles].content = bel_xstrdup(content);
        g->nfiles++;
    }
    memset(&v, 0, sizeof v);
    v.tag = BEL_FSNODE;
    v.path = bel_xstrdup(path);
    v.content = bel_xstrdup(content);
    return v;
}

/* ------------------------------------------------------------------ */
/* Argument helpers                                                     */
/* ------------------------------------------------------------------ */

static const char *bel_method_sig(const char *kind, const char *method) {
    if (strcmp(kind, "fs") == 0) {
        if (strcmp(method, "read") == 0) return "read(path: String) -> String";
        if (strcmp(method, "write") == 0) return "write(path: String, content: String) -> FsNode";
        if (strcmp(method, "exists") == 0) return "exists(path: String) -> Bool";
        if (strcmp(method, "list") == 0) return "list(path: String) -> List<String>";
        if (strcmp(method, "delete") == 0) return "delete(path: String) -> Unit";
    } else if (strcmp(kind, "db") == 0) {
        if (strcmp(method, "row") == 0) return "row(id: Int) -> Row";
        if (strcmp(method, "count") == 0) return "count() -> Int";
        if (strcmp(method, "rows") == 0) return "rows() -> List<Row>";
    } else if (strcmp(kind, "clock") == 0) {
        if (strcmp(method, "now") == 0) return "now() -> Int";
        if (strcmp(method, "iso") == 0) return "iso() -> String";
    } else if (strcmp(kind, "random") == 0) {
        if (strcmp(method, "next") == 0) return "next() -> Int";
        if (strcmp(method, "int") == 0) return "int(max: Int) -> Int";
    } else if (strcmp(kind, "print") == 0) {
        if (strcmp(method, "print") == 0) return "print(value) -> Unit";
        if (strcmp(method, "write") == 0) return "write(value) -> Unit";
    } else if (strcmp(kind, "audit") == 0) {
        if (strcmp(method, "record") == 0) return "record(event: Atom | String) -> AuditEntry";
        if (strcmp(method, "count") == 0) return "count() -> Int";
        if (strcmp(method, "entries") == 0) return "entries() -> List<AuditEntry>";
    }
    return "";
}

static void bel_want_args(bel_gym *g, const char *kind, const char *method,
                          int nargs, int want, int line, int col) {
    char msg[256];
    const char *hints[1];
    const char *sig;
    if (nargs == want) {
        return;
    }
    snprintf(msg, sizeof msg, "`%s.%s` expects %d argument(s), got %d", kind,
             method, want, nargs);
    sig = bel_method_sig(kind, method);
    if (sig[0] != '\0') {
        static char hint[192];
        snprintf(hint, sizeof hint, "signature: `%s`", sig);
        hints[0] = hint;
        bel_die("E_RUNTIME", line, col, msg, hints, 1);
    }
    bel_die("E_RUNTIME", line, col, msg, NULL, 0);
    (void)g;
}

static const char *bel_arg_string(bel_gym *g, const char *kind,
                                  const char *method, bel_val *args, int idx,
                                  int line, int col) {
    char msg[256];
    const char *hints[1];
    const char *sig;
    if (args[idx].tag == BEL_STRING) {
        return args[idx].s == NULL ? "" : args[idx].s;
    }
    snprintf(msg, sizeof msg,
             "argument %d to `%s.%s` must be String, got %s", idx + 1, kind,
             method, bel_type_name(args[idx]));
    sig = bel_method_sig(kind, method);
    if (sig[0] != '\0') {
        static char hint[192];
        snprintf(hint, sizeof hint, "signature: `%s`", sig);
        hints[0] = hint;
        bel_die("E_RUNTIME", line, col, msg, hints, 1);
    }
    bel_die("E_RUNTIME", line, col, msg, NULL, 0);
    (void)g;
    return "";
}

static int64_t bel_arg_int(bel_gym *g, const char *kind, const char *method,
                           bel_val *args, int idx, int line, int col) {
    char msg[256];
    const char *hints[1];
    const char *sig;
    if (args[idx].tag == BEL_INT) {
        return args[idx].i;
    }
    snprintf(msg, sizeof msg, "argument %d to `%s.%s` must be Int, got %s",
             idx + 1, kind, method, bel_type_name(args[idx]));
    sig = bel_method_sig(kind, method);
    if (sig[0] != '\0') {
        static char hint[192];
        snprintf(hint, sizeof hint, "signature: `%s`", sig);
        hints[0] = hint;
        bel_die("E_RUNTIME", line, col, msg, hints, 1);
    }
    bel_die("E_RUNTIME", line, col, msg, NULL, 0);
    (void)g;
    return 0;
}

static char *bel_arg_path(bel_gym *g, const char *kind, const char *method,
                          bel_val *args, int idx, int line, int col) {
    const char *raw = bel_arg_string(g, kind, method, args, idx, line, col);
    char msg[256];
    const char *hints[2];
    if (raw[0] == '\0') {
        snprintf(msg, sizeof msg, "invalid scratch path: \"%s\"", raw);
        hints[0] = "paths are non-empty strings, scoped under the virtual root `/`";
        hints[1] = "try `/notes/report.txt`";
        bel_die("E_RUNTIME", line, col, msg, hints, 2);
    }
    return bel_clean_path(raw);
}

/* ------------------------------------------------------------------ */
/* Capability field access and dispatch                                */
/* ------------------------------------------------------------------ */

/* The AuthError value: `Result.err(AuthError.<case>)`. */
static bel_val bel_identity_err(const char *case_name) {
    return bel_enum(NULL, "Result", "err", 1,
                    bel_enum(NULL, "AuthError", case_name, 0, bel_unit(NULL)));
}

/* A safe field read on the evidence Row: a missing field is bel_unit, not a
 * fatal die (a foreign may omit optional fields like `refused` on success). */
static bel_val net_evidence_field(bel_val row, const char *name) {
    int i;
    if (row.tag == BEL_ROW || row.tag == BEL_RECORD) {
        for (i = 0; i < row.nfields; i++) {
            if (row.fields[i].name != NULL && strcmp(row.fields[i].name, name) == 0) {
                return *row.fields[i].val;
            }
        }
    }
    return bel_unit(NULL);
}

/* NET-2c-i: map the go.net evidence Row to `Result<Response, NetError>` — the C
 * counter of interp.netFromEvidence. refused evidence is refused/timeout (a
 * deadline reason names timeout); a 2xx is ok(Response{status, body}); any other
 * status is err(status). */
bel_val bel_net_from_evidence(bel_gym *g, bel_val row, int line, int col) {
    bel_val refused = net_evidence_field(row, "refused");
    (void)g;
    if (refused.tag == BEL_BOOL && refused.b) {
        bel_val reason = net_evidence_field(row, "reason");
        const char *r = (reason.tag == BEL_STRING && reason.s != NULL) ? reason.s : "";
        const char *case_name =
            (strstr(r, "timeout") != NULL || strstr(r, "deadline") != NULL)
                ? "timeout"
                : "refused";
        return bel_enum(NULL, "Result", "err", 1,
                        bel_enum(NULL, "NetError", case_name, 0, bel_unit(NULL)));
    }
    {
        bel_val status = net_evidence_field(row, "status");
        bel_val body = net_evidence_field(row, "body");
        int st = (status.tag == BEL_INT) ? (int)status.i : 0;
        const char *b = (body.tag == BEL_STRING && body.s != NULL) ? body.s : "";
        if (st >= 200 && st < 300) {
            const char *names[2] = {"status", "body"};
            bel_val vals[2];
            bel_val resp;
            vals[0] = bel_int(NULL, (int64_t)st);
            vals[1] = bel_string(NULL, b);
            resp = bel_record(NULL, "Response", names, vals, 2);
            return bel_enum(NULL, "Result", "ok", 1, resp);
        }
        return bel_enum(NULL, "Result", "err", 1,
                        bel_enum(NULL, "NetError", "status", 0, bel_unit(NULL)));
    }
}

/* AP-2a/AP-2b-ii: the compiled identity capability — the demo tier's stand-in
 * for an app's credential check plus the compiled session lifecycle.
 *
 *   verify(email, secret)  -> Result<Principal>   (the demo credential check)
 *   login(p: Principal)    -> Result<Session>      (mint for a VERIFIED
 *                             principal; the kernel never sees a password)
 *   principal(session)     -> Result<Principal>    (resolve the presented
 *                             session — cross-checked against the store)
 *   logout(session)        -> Result<Unit>         (self-revoke the presented
 *                             session; idempotent)
 *   verify_csrf(session, token) -> Result<Session<Write>> (promote the write
 *                             bit in place)
 *
 * THE SIDE CHANNEL (A-S4). `identity.login` mints a token into the serve store
 * and records it in g->login_token; the transport reads that slot AFTER the body
 * returns and sets the cookie. The token never enters the value model: the
 * returned Session is tokenless (D-SESS), and no app-code path can observe the
 * token (the anti-oracle holds). A second login in one request replaces the
 * slot (last-mint-wins). `g->request_token` is the presented cookie token —
 * runtime knowledge used only by logout/principal/verify_csrf, never readable
 * by the program. */
static bel_val bel_call_identity(bel_gym *g, const char *method, bel_val *args,
                                 int nargs, int line, int col) {
    static const struct {
        const char *email;
        const char *secret;
        const char *role;
        const char *user;
        const char *school;
    } seeds[] = {
        {"student@demo.belay", "demo-student", "Student", "s1", "sch1"},
        {"other@demo.belay", "demo-other", "Student", "s2", "sch1"},
        {"teacher@demo.belay", "demo-teacher", "Teacher", "t1", "sch1"},
        {"teacher2@demo.belay", "demo-teacher2", "Teacher", "t2", "sch2"},
        {"admin@demo.belay", "demo-admin", "Admin", "a1", ""},
    };
    int i;
    if (strcmp(method, "verify") == 0) {
        const char *email;
        const char *secret;
        if (nargs != 2 || args[0].tag != BEL_STRING || args[1].tag != BEL_STRING) {
            bel_die("E_RUNTIME", line, col,
                    "`identity.verify` expects `(email: String, secret: String)`", NULL, 0);
        }
        email = args[0].s == NULL ? "" : args[0].s;
        secret = args[1].s == NULL ? "" : args[1].s;
        for (i = 0; i < (int)(sizeof seeds / sizeof seeds[0]); i++) {
            if (strcmp(email, seeds[i].email) == 0 &&
                strcmp(secret, seeds[i].secret) == 0) {
                bel_val p = bel_rt_principal_mint_session(g, seeds[i].role,
                                                          seeds[i].user,
                                                          seeds[i].school, 0, 0);
                return bel_enum(NULL, "Result", "ok", 1, p);
            }
        }
        return bel_identity_err("denied");
    }
    if (strcmp(method, "login") == 0) {
        bel_principal p;
        const bel_principal_row *row;
        bel_session_row srow;
        char *tok;
        int64_t now;
        if (nargs != 1 || args[0].tag != BEL_PRINCIPAL) {
            bel_die("E_RUNTIME", line, col,
                    "`identity.login` expects `(p: Principal)`", NULL, 0);
        }
        p.idx = (uint32_t)args[0].i;
        row = bel_principal_row_of(g, p, line, col);
        if (g->sessions == NULL) {
            bel_die("E_RUNTIME", line, col,
                    "`identity.login` needs the serve session store", NULL, 0);
        }
        now = bel_now_millis(g);
        memset(&srow, 0, sizeof srow);
        srow.role = row->role;
        srow.user = row->user;
        srow.school = row->school;
        srow.write = row->write;
        srow.lineage = g->lineage_next++;
        srow.created = now;
        srow.idle_ttl = g->session_idle_ttl;
        srow.idle_expires_at =
            g->session_idle_ttl > 0 ? now + g->session_idle_ttl : 0;
        srow.expires_at = g->session_ttl > 0 ? now + g->session_ttl : 0;
        srow.device = "";
        tok = bel_rt_session_mint(g->sessions, &srow);
        if (tok == NULL) {
            bel_die("E_RUNTIME", line, col,
                    "session mint failed (entropy or store full)", NULL, 0);
        }
        /* The side channel: last mint wins. The transport reads and clears it
         * after the body returns; the Session value itself carries no token. */
        if (g->login_token != NULL) {
            free(g->login_token);
        }
        g->login_token = tok;
        return bel_enum(NULL, "Result", "ok", 1,
                        bel_session(NULL, row->role, row->user, row->write,
                                    srow.expires_at));
    }
    if (strcmp(method, "principal") == 0) {
        bel_session_row r;
        const char *status;
        if (nargs != 1 || args[0].tag != BEL_SESSION) {
            bel_die("E_RUNTIME", line, col,
                    "`identity.principal` expects `(session: Session)`", NULL, 0);
        }
        if (g->sessions == NULL || g->request_token == NULL) {
            return bel_identity_err("denied");
        }
        status = bel_rt_session_resolve(g->sessions, g->request_token,
                                        bel_now_millis(g), &r);
        if (status[0] != '\0') {
            return bel_identity_err(strcmp(status, "expired") == 0 ? "expired"
                                                                   : "denied");
        }
        return bel_enum(NULL, "Result", "ok", 1,
                        bel_rt_principal_mint_session(g, r.role, r.user,
                                                      r.school, r.write,
                                                      r.expires_at));
    }
    if (strcmp(method, "logout") == 0) {
        if (nargs != 1 || args[0].tag != BEL_SESSION) {
            bel_die("E_RUNTIME", line, col,
                    "`identity.logout` expects `(session: Session)`", NULL, 0);
        }
        /* Self-revoke: the presented session's token is runtime knowledge; the
         * tokenless Session value names it via the request context. Idempotent,
         * exactly as interp.Gym.logout (deleting an absent id is a no-op that
         * still returns ok(Unit)). */
        if (g->sessions != NULL && g->request_token != NULL) {
            bel_rt_session_revoke(g->sessions, g->request_token);
        }
        return bel_enum(NULL, "Result", "ok", 1, bel_unit(NULL));
    }
    if (strcmp(method, "verify_csrf") == 0) {
        char expect[256];
        const char *tok;
        bel_session_row r;
        const char *status;
        if (nargs != 2 || args[0].tag != BEL_SESSION ||
            args[1].tag != BEL_STRING) {
            bel_die("E_RUNTIME", line, col,
                    "`identity.verify_csrf` expects `(session: Session, token: String)`",
                    NULL, 0);
        }
        tok = args[1].s == NULL ? "" : args[1].s;
        snprintf(expect, sizeof expect, "demo-csrf-%s",
                 args[0].label == NULL ? "" : args[0].label);
        if (strcmp(tok, expect) != 0) {
            return bel_identity_err("csrf");
        }
        if (g->sessions == NULL || g->request_token == NULL) {
            return bel_identity_err("denied");
        }
        status = bel_rt_session_resolve(g->sessions, g->request_token,
                                        bel_now_millis(g), &r);
        if (status[0] != '\0') {
            return bel_identity_err(strcmp(status, "expired") == 0 ? "expired"
                                                                   : "denied");
        }
        /* Promote in place (interp parity): the stored row's write bit gates the
         * preflight's write requirement from now on. */
        if (!bel_rt_session_promote_write(g->sessions, g->request_token)) {
            return bel_identity_err("denied");
        }
        return bel_enum(NULL, "Result", "ok", 1,
                        bel_session(NULL, r.role, r.user, 1, r.expires_at));
    }
    if (strcmp(method, "revoke_lineage") == 0) {
        bel_session_row r;
        const char *status;
        int n;
        if (nargs != 1 || args[0].tag != BEL_SESSION) {
            bel_die("E_RUNTIME", line, col,
                    "`identity.revoke_lineage` expects `(session: Session)`", NULL, 0);
        }
        /* AP-3: resolve the presented session for its lineage, then revoke every
         * session in that lineage (rotated descendants die with the logical
         * session). The token never crosses app code; the request context names
         * it. An absent/lapsed session revokes nothing (count 0), idempotent. */
        if (g->sessions == NULL || g->request_token == NULL) {
            return bel_enum(NULL, "Result", "ok", 1, bel_int(NULL, 0));
        }
        status = bel_rt_session_resolve(g->sessions, g->request_token,
                                        bel_now_millis(g), &r);
        if (status[0] != '\0') {
            return bel_enum(NULL, "Result", "ok", 1, bel_int(NULL, 0));
        }
        n = bel_rt_session_revoke_lineage(g->sessions, r.lineage);
        return bel_enum(NULL, "Result", "ok", 1, bel_int(NULL, (int64_t)n));
    }
    if (strcmp(method, "revoke_all") == 0) {
        bel_principal p;
        const bel_principal_row *row;
        int n;
        if (nargs != 1 || args[0].tag != BEL_PRINCIPAL) {
            bel_die("E_RUNTIME", line, col,
                    "`identity.revoke_all` expects `(p: Principal)`", NULL, 0);
        }
        p.idx = (uint32_t)args[0].i;
        row = bel_principal_row_of(g, p, line, col);
        /* AP-3: revoke every session held by the principal's holder (the
         * credential-change rule). An Admin/write route carrying the badge is
         * what the preflight enforces; the store does the sweep. */
        if (g->sessions == NULL) {
            return bel_enum(NULL, "Result", "ok", 1, bel_int(NULL, 0));
        }
        n = bel_rt_session_revoke_holder(g->sessions, row->user, row->role);
        return bel_enum(NULL, "Result", "ok", 1, bel_int(NULL, (int64_t)n));
    }
    bel_die("E_RUNTIME", line, col,
            "`identity` method is not compiled", NULL, 0);
    (void)g;
    (void)args;
    (void)nargs;
    return bel_unit(NULL);
}

static const char *bel_kind_methods(const char *kind) {
    if (strcmp(kind, "fs") == 0) return "delete, exists, list, read, write";
    if (strcmp(kind, "db") == 0) return "count, row, rows";
    if (strcmp(kind, "clock") == 0) return "iso, now";
    if (strcmp(kind, "random") == 0) return "int, next";
    if (strcmp(kind, "print") == 0) return "print, write";
    if (strcmp(kind, "audit") == 0) return "count, entries, record";
    if (strcmp(kind, "identity") == 0) return "bind, login, logout, principal, verify, verify_csrf";
    return "";
}

static int bel_has_method(const char *kind, const char *method) {
    const char *m = bel_kind_methods(kind);
    size_t n = strlen(method);
    const char *p = m;
    while (*p != '\0') {
        const char *start = p;
        while (*p != '\0' && *p != ',' && *p != ' ') {
            p++;
        }
        if ((size_t)(p - start) == n && strncmp(start, method, n) == 0) {
            return 1;
        }
        while (*p == ',' || *p == ' ') {
            p++;
        }
    }
    return 0;
}

bel_val bel_get_field(bel_gym *g, bel_val v, const char *name, int line, int col) {
    char msg[320];
    const char *hints[2];
    int i;

    switch (v.tag) {
    case BEL_ROW:
        for (i = 0; i < v.nfields; i++) {
            if (strcmp(v.fields[i].name, name) == 0) {
                return *v.fields[i].val;
            }
        }
        snprintf(msg, sizeof msg, "value of type Row has no field `%s`", name);
        bel_die("E_RUNTIME", line, col, msg, NULL, 0);
        break;
    case BEL_RECORD:
        for (i = 0; i < v.nfields; i++) {
            if (strcmp(v.fields[i].name, name) == 0) {
                return *v.fields[i].val;
            }
        }
        snprintf(msg, sizeof msg, "value of type %s has no field `%s`",
                 v.type_name == NULL ? "record" : v.type_name, name);
        bel_die("E_RUNTIME", line, col, msg, NULL, 0);
        break;
    case BEL_FSNODE:
        if (strcmp(name, "path") == 0) return bel_string(NULL, v.path);
        if (strcmp(name, "content") == 0) return bel_string(NULL, v.content);
        if (strcmp(name, "bytes") == 0)
            return bel_int(NULL, (int64_t)strlen(v.content == NULL ? "" : v.content));
        snprintf(msg, sizeof msg, "value of type FsNode has no field `%s`", name);
        hints[0] = "fields available: bytes, content, path";
        bel_die("E_RUNTIME", line, col, msg, hints, 1);
        break;
    case BEL_AUDIT:
        if (strcmp(name, "seq") == 0) return bel_int(NULL, v.seq);
        if (strcmp(name, "event") == 0) {
            if (v.evtag == BEL_STRING) return bel_string(NULL, v.evs);
            return bel_atom(NULL, v.evs);
        }
        snprintf(msg, sizeof msg, "value of type AuditEntry has no field `%s`", name);
        hints[0] = "fields available: event, seq";
        bel_die("E_RUNTIME", line, col, msg, hints, 1);
        break;
    case BEL_CAP:
        snprintf(msg, sizeof msg, "capability `%s` has methods, not fields",
                 v.label == NULL ? "" : v.label);
        hints[0] = "capability methods are called: `receiver.method(args)`";
        hints[1] = "available methods:";
        bel_die("E_RUNTIME", line, col, msg, hints, 2);
        break;
    default:
        snprintf(msg, sizeof msg, "value of type %s has no field `%s`",
                 bel_type_name(v), name);
        hints[0] = "a value of this type has no fields";
        bel_die("E_RUNTIME", line, col, msg, hints, 1);
        break;
    }
    (void)g;
    return bel_unit(NULL);
}

bel_val bel_rt_not_callable(bel_gym *g, bel_val v, int line, int col) {
    char msg[256];
    const char *hints[2];
    snprintf(msg, sizeof msg, "value of type %s is not callable", bel_type_name(v));
    hints[0] = "capabilities are called as `cap.method(args)`";
    hints[1] = "fields are read with `.name`, not `(...)`";
    bel_die("E_RUNTIME", line, col, msg, hints, 2);
    (void)g;
    return bel_unit(NULL);
}

bel_val bel_rt_not_a_callable_expr(bel_gym *g, int line, int col) {
    const char *hints[1];
    hints[0] = "callees are capability methods, same-file function names, or fields";
    bel_die("E_RUNTIME", line, col, "expression is not callable", hints, 1);
    (void)g;
    return bel_unit(NULL);
}

bel_val bel_rt_type_namespace(bel_gym *g, const char *ns, const char *method,
                              int line, int col) {
    char msg[256];
    char hint[320];
    const char *hints[2];
    snprintf(msg, sizeof msg, "type namespace `%s` is not available in the gym",
             ns);
    hints[0] = "the gym dispatches capability methods and same-file functions only";
    snprintf(hint, sizeof hint,
             "`%s.%s` needs the stdlib/foreign surface (M5)", ns, method);
    hints[1] = hint;
    bel_die("E_RUNTIME", line, col, msg, hints, 2);
    (void)g;
    return bel_unit(NULL);
}

bel_val bel_rt_unknown_symbol(bel_gym *g, const char *name, int line, int col) {
    char msg[256];
    const char *hints[2];
    snprintf(msg, sizeof msg, "unknown symbol: %s", name);
    hints[0] = "body symbols resolve to parameters and earlier `let` bindings only";
    hints[1] = "add it as a parameter, or bind it with `let` before use";
    bel_die("E_RUNTIME", line, col, msg, hints, 2);
    (void)g;
    return bel_unit(NULL);
}

bel_val bel_rt_unknown_call(bel_gym *g, const char *name, int line, int col) {
    char msg[256];
    const char *hints[1];
    snprintf(msg, sizeof msg, "unknown function: %s", name);
    hints[0] = "call a same-file function by name, or a capability method as `cap.method(args)`";
    bel_die("E_RUNTIME", line, col, msg, hints, 1);
    (void)g;
    return bel_unit(NULL);
}

bel_val bel_rt_bad_int(bel_gym *g, const char *text, int line, int col) {
    char msg[320];
    const char *hints[1];
    snprintf(msg, sizeof msg, "integer literal out of range: %s", text);
    hints[0] = "integer literals are 64-bit signed values";
    bel_die("E_RUNTIME", line, col, msg, hints, 1);
    (void)g;
    return bel_unit(NULL);
}

bel_val bel_rt_hole(bel_gym *g, int line, int col) {
    const char *hints[2];
    hints[0] = "replace `...` with an expression";
    hints[1] = "holes are never filled automatically";
    bel_die("E_HOLE", line, col, "incomplete: this hole was never filled", hints,
            2);
    (void)g;
    return bel_unit(NULL);
}

/* The compiled tier's honest pending limit for a called foreign. WHY die rather
 * than return: the runtime has no subprocess protocol, and a fabricated value
 * would be a forged foreign reply — representation-level forgery. WHY compile at
 * all: an unused declaration emits no call, so the compiler stays honest about
 * what it can lower while a real call names exactly the missing link (C1-2, the
 * subprocess harness port). The message is stable so a parity fixture can pin
 * it. */
bel_val bel_rt_foreign_pending(bel_gym *g, const char *name, int line, int col) {
    char msg[256];
    const char *hints[3];
    snprintf(msg, sizeof msg,
             "foreign `%s` requires the subprocess harness (C1-2) — the compiled tier cannot call foreigns yet",
             name == NULL ? "" : name);
    hints[0] = "a foreign runs through the sandboxed harness, a subprocess protocol this runtime does not host";
    hints[1] = "the declaration compiles; only a call is pending, so an unused foreign costs nothing";
    hints[2] = "`belay run` executes the foreign today; C1-2 ports the subprocess harness";
    bel_die("E_FOREIGN", line, col, msg, hints, 3);
    (void)g;
    return bel_unit(NULL);
}

/* C1-2a-ii: the harness entry points (preamble, call, sandbox dispatch) now
 * live in foreign.c, the third translation unit. runtime.c keeps
 * bel_rt_foreign_pending above as the compiled tier's honest boundary for a
 * called foreign until the emitter lowers calls to bel_rt_foreign_call. */

bel_val bel_rt_arity(bel_gym *g, const char *fn, int want, int got, int line,
                     int col) {
    char msg[256];
    const char *hints[1];
    snprintf(msg, sizeof msg, "`%s` expects %d argument(s), got %d", fn, want,
             got);
    hints[0] = "check the declared signature; calls are positional";
    bel_die("E_RUNTIME", line, col, msg, hints, 1);
    (void)g;
    return bel_unit(NULL);
}

/* bel_rt_when_fallthrough reports a `when` with no else whose condition was
 * false. Silent skipping would hide a wrong program shape; this matches
 * interp.evalWhen exactly. */
bel_val bel_rt_when_fallthrough(bel_gym *g, int line, int col) {
    const char *hints[3];
    hints[0] = "`when` with no `else` is only total when the condition always holds";
    hints[1] = "add `else { ... }` to cover the false case";
    hints[2] = "or use `dispatch` over a declared partition (M9b)";
    bel_die("E_RUNTIME", line, col, "when fell through — add an else branch",
            hints, 3);
    (void)g;
    return bel_unit(NULL);
}

/* bel_rt_dispatch_fallthrough reports a dispatch whose cases were all false.
 * The partition law is exhaustive, so this means the law was violated at
 * runtime (or the checker was bypassed); matches interp.evalDispatch. */
bel_val bel_rt_dispatch_fallthrough(bel_gym *g, int line, int col) {
    const char *hints[3];
    hints[0] = "no case of the dispatch held";
    hints[1] = "the partition law is exhaustive in the checker; reaching here means it was violated at runtime";
    hints[2] = "check the partition law's definitions and the dispatched value";
    bel_die("E_RUNTIME", line, col, "dispatch fell through — partition violated?",
            hints, 3);
    (void)g;
    return bel_unit(NULL);
}

/* bel_rt_condition_verb reports a condition verb the native backend cannot
 * execute. Base condition verbs lower to operator helpers; anything else is a
 * project/opaque verb whose definition the C backend does not have (M9b). */
bel_val bel_rt_condition_verb(bel_gym *g, const char *name, int line, int col) {
    char msg[256];
    const char *hints[2];
    snprintf(msg, sizeof msg, "condition verb `%s` is not executable in the C backend",
             name);
    hints[0] = "Base condition verbs (is_positive, is_less_than, ...) run natively";
    hints[1] = "cite a Base condition verb, or bind a Bool and cite the symbol";
    bel_die("E_RUNTIME", line, col, msg, hints, 2);
    (void)g;
    return bel_unit(NULL);
}

/* ------------------------------------------------------------------ */
/* Body operators (M7.2)                                               */
/* ------------------------------------------------------------------ */

/* bel_want_int guards one arithmetic/comparison operand. The generated program
 * has already been typed by the checker; reaching this path means the value is
 * opaque at compile time (an Unknown capability result), and a lie would be
 * worse than a structured stop. */
static void bel_want_int(bel_gym *g, bel_val v, const char *op, int line,
                         int col) {
    char msg[256];
    const char *hints[2];
    if (v.tag == BEL_INT) {
        return;
    }
    snprintf(msg, sizeof msg, "operator `%s` expects Int operands, got %s", op,
             bel_type_name(v));
    hints[0] = "body operators are typed: Int arithmetic and comparisons, "
               "Bool conditions";
    hints[1] = "bind the value or compute over Int before applying an operator";
    bel_die("E_RUNTIME", line, col, msg, hints, 2);
    (void)g;
}

static void bel_want_bool(bel_gym *g, bel_val v, const char *op, int line,
                          int col) {
    char msg[256];
    const char *hints[2];
    if (v.tag == BEL_BOOL) {
        return;
    }
    snprintf(msg, sizeof msg, "operator `%s` expects Bool operands, got %s", op,
             bel_type_name(v));
    hints[0] = "`and`, `or`, and `implies` combine Bool conditions";
    hints[1] = "compare values with `==`, `!=`, `<`, or `<=` first";
    bel_die("E_RUNTIME", line, col, msg, hints, 2);
    (void)g;
}

/* NT-1: fail-closed scale belt. The checker already guarantees scale
 * agreement, so this only fires on a bypass; it mirrors the interpreter's
 * internal-scale diagnostic rather than guessing. */
static bel_val bel_rt_decimal_scale_mismatch(bel_gym *g, const char *op,
                                             int line, int col) {
    char msg[256];
    const char *hints[1];
    snprintf(msg, sizeof msg,
             "operator `%s` requires Decimal operands of the same scale", op);
    hints[0] = "convert explicitly with `d.to_scale(n)`; there is no implicit "
               "widening";
    bel_die("E_RUNTIME", line, col, msg, hints, 1);
    (void)g;
    return bel_unit(NULL);
}

/* NT-1: bel_decimal_div mirrors interp.decimalDiv byte-for-byte: (a/10^sa) /
 * (b/10^sb) at result scale sr, half-up (away from zero). */
static int64_t bel_decimal_div(int64_t a, int64_t b, int sb, int sr) {
    int64_t pow = 1;
    int i;
    int64_t num, q, rem;
    for (i = 0; i < sb; i++) {
        pow *= 10;
    }
    if (sr > sb) {
        for (i = 0; i < sr - sb; i++) {
            pow /= 10;
            if (pow == 0) {
                pow = 1;
                break;
            }
        }
    }
    num = (int64_t)((uint64_t)a * (uint64_t)pow);
    q = num / b;
    rem = num % b;
    if (rem != 0) {
        int64_t absRem = rem < 0 ? -rem : rem;
        int64_t absB = b < 0 ? -b : b;
        if (absRem * 2 >= absB) {
            if ((num < 0) != (b < 0)) {
                q--;
            } else {
                q++;
            }
        }
    }
    return q;
}

/* NT-1: bel_decimal_rescale mirrors interp.convertDecimal: rescale with
 * half-up (away from zero) rounding. Growing the scale is exact. */
static int64_t bel_decimal_rescale(int64_t n, int from, int target) {
    int64_t pow = 1;
    int i;
    if (target > from) {
        for (i = 0; i < target - from; i++) {
            pow *= 10;
        }
        return (int64_t)((uint64_t)n * (uint64_t)pow);
    }
    {
        int64_t q, rem;
        for (i = 0; i < from - target; i++) {
            pow *= 10;
        }
        q = n / pow;
        rem = n % pow;
        if (rem != 0) {
            int64_t absRem = rem < 0 ? -rem : rem;
            if (absRem * 2 >= pow) {
                if (n < 0) {
                    q--;
                } else {
                    q++;
                }
            }
        }
        return q;
    }
}

/* NT-2: interval helpers. Endpoints are two same-scale Decimals stored inline;
 * every operation mirrors interp/interp.go exactly (outward rounding). */
static bel_val bel_interval_make(int64_t lo_n, int lo_s, int64_t hi_n, int hi_s) {
    bel_val v;
    memset(&v, 0, sizeof v);
    v.tag = BEL_INTERVAL;
    v.ivlo_n = lo_n;
    v.ivlo_scale = lo_s;
    v.ivhi_n = hi_n;
    v.ivhi_scale = hi_s;
    return v;
}

static int64_t bel_pow10(int n) {
    int64_t p = 1;
    int i;
    for (i = 0; i < n; i++) {
        p *= 10;
    }
    return p;
}

/* floor(a * 10^scale / b), matching interp.decimalFloorDiv. */
static int64_t bel_decimal_floor_div(int64_t a, int64_t b, int scale) {
    int64_t num = (int64_t)((uint64_t)a * (uint64_t)bel_pow10(scale));
    int64_t q, r;
    if (num == INT64_MIN && b == -1) {
        return INT64_MIN;
    }
    q = num / b;
    r = num % b;
    if (r != 0 && ((r < 0) != (b < 0))) {
        q--;
    }
    return q;
}

/* ceil(a * 10^scale / b), matching interp.decimalCeilDiv. */
static int64_t bel_decimal_ceil_div(int64_t a, int64_t b, int scale) {
    int64_t num = (int64_t)((uint64_t)a * (uint64_t)bel_pow10(scale));
    int64_t q, r;
    if (num == INT64_MIN && b == -1) {
        return INT64_MIN;
    }
    q = num / b;
    r = num % b;
    if (r != 0 && ((r < 0) == (b < 0))) {
        q++;
    }
    return q;
}

static bel_val bel_interval_bad_type(bel_gym *g, const char *op, int line, int col) {
    char msg[256];
    const char *hints[1];
    snprintf(msg, sizeof msg,
             "operator `%s` requires same-scale Interval operands", op);
    hints[0] = "an Interval's endpoints share one scale; build one with "
               "interval(lo, hi)";
    bel_die("E_RUNTIME", line, col, msg, hints, 1);
    (void)g;
    return bel_unit(NULL);
}

static bel_val bel_interval_zero_divisor(bel_gym *g, int line, int col) {
    const char *hints[3];
    hints[0] = "a divisor interval [lo, hi] with lo <= 0 <= hi has no v1 "
               "enclosure";
    hints[1] = "narrow the divisor so it does not straddle zero, or divide "
               "pointwise with Decimal";
    hints[2] = "zero-crossing division and the empty-interval proof are named "
               "follow-ups";
    bel_die("E_TYPE", line, col,
            "interval division by a divisor containing zero is refused", hints,
            3);
    (void)g;
    return bel_unit(NULL);
}

bel_val bel_interval(bel_gym *g, bel_val lo, bel_val hi, int line, int col) {
    char msg[256];
    const char *hints[1];
    if (lo.tag != BEL_DECIMAL || hi.tag != BEL_DECIMAL) {
        snprintf(msg, sizeof msg,
                 "`interval` expects two Decimal endpoints, got %s and %s",
                 bel_type_name(lo), bel_type_name(hi));
        hints[0] = "interval(lo, hi) builds an honest enclosure from two "
                   "same-scale Decimals";
        bel_die("E_RUNTIME", line, col, msg, hints, 1);
        (void)g;
        return bel_unit(NULL);
    }
    if (lo.scale != hi.scale) {
        hints[0] = "convert explicitly with `d.to_scale(n)`";
        bel_die("E_RUNTIME", line, col,
                "`interval` endpoints must share one scale", hints, 1);
        (void)g;
        return bel_unit(NULL);
    }
    if (lo.i > hi.i) {
        snprintf(msg, sizeof msg,
                 "interval lower bound %lld (scale %d) exceeds upper bound %lld "
                 "(scale %d)",
                 (long long)lo.i, lo.scale, (long long)hi.i, hi.scale);
        {
            const char *hs[3];
            hs[0] = "an interval is `interval(lo, hi)` with lo <= hi; v1 "
                    "intervals are never empty by construction";
            hs[1] = "a computed empty interval (no solution) needs solving ops, "
                    "which v1 does not have";
            hs[2] = "swap the endpoints, or compute the bound with `wide_div(a, "
                    "b)`";
            bel_die("E_CLAIM", line, col, msg, hs, 3);
        }
        (void)g;
        return bel_unit(NULL);
    }
    return bel_interval_make(lo.i, lo.scale, hi.i, hi.scale);
}

bel_val bel_wide_div(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    char msg[256];
    const char *hints[1];
    int64_t lo, hi;
    if (a.tag != BEL_DECIMAL || b.tag != BEL_DECIMAL) {
        snprintf(msg, sizeof msg,
                 "`wide_div` expects two Decimal arguments, got %s and %s",
                 bel_type_name(a), bel_type_name(b));
        hints[0] = "wide_div(a, b) returns the enclosure of the exact quotient";
        bel_die("E_RUNTIME", line, col, msg, hints, 1);
        (void)g;
        return bel_unit(NULL);
    }
    if (a.scale != b.scale) {
        hints[0] = "convert explicitly with `d.to_scale(n)`";
        bel_die("E_RUNTIME", line, col,
                "`wide_div` arguments must share one scale", hints, 1);
        (void)g;
        return bel_unit(NULL);
    }
    if (b.i == 0) {
        hints[0] = "the divisor evaluated to 0";
        bel_die("E_RUNTIME", line, col, "division by zero", hints, 1);
        (void)g;
        return bel_unit(NULL);
    }
    lo = bel_decimal_floor_div(a.i, b.i, a.scale);
    hi = bel_decimal_ceil_div(a.i, b.i, a.scale);
    return bel_interval_make(lo, a.scale, hi, a.scale);
}

bel_val bel_add(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    if (a.tag == BEL_INTERVAL || b.tag == BEL_INTERVAL) {
        if (a.tag != BEL_INTERVAL || b.tag != BEL_INTERVAL ||
            a.ivlo_scale != b.ivlo_scale) {
            return bel_interval_bad_type(g, "+", line, col);
        }
        return bel_interval_make(
            (int64_t)((uint64_t)a.ivlo_n + (uint64_t)b.ivlo_n), a.ivlo_scale,
            (int64_t)((uint64_t)a.ivhi_n + (uint64_t)b.ivhi_n), a.ivhi_scale);
    }
    if (a.tag == BEL_DECIMAL || b.tag == BEL_DECIMAL) {
        if (a.tag != BEL_DECIMAL || b.tag != BEL_DECIMAL || a.scale != b.scale) {
            return bel_rt_decimal_scale_mismatch(g, "+", line, col);
        }
        return bel_decimal(NULL, (int64_t)((uint64_t)a.i + (uint64_t)b.i),
                           a.scale);
    }
    bel_want_int(g, a, "+", line, col);
    bel_want_int(g, b, "+", line, col);
    return bel_int(NULL, (int64_t)((uint64_t)a.i + (uint64_t)b.i));
}

bel_val bel_sub(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    if (a.tag == BEL_INTERVAL || b.tag == BEL_INTERVAL) {
        if (a.tag != BEL_INTERVAL || b.tag != BEL_INTERVAL ||
            a.ivlo_scale != b.ivlo_scale) {
            return bel_interval_bad_type(g, "-", line, col);
        }
        return bel_interval_make(
            (int64_t)((uint64_t)a.ivlo_n - (uint64_t)b.ivhi_n), a.ivlo_scale,
            (int64_t)((uint64_t)a.ivhi_n - (uint64_t)b.ivlo_n), a.ivhi_scale);
    }
    if (a.tag == BEL_DECIMAL || b.tag == BEL_DECIMAL) {
        if (a.tag != BEL_DECIMAL || b.tag != BEL_DECIMAL || a.scale != b.scale) {
            return bel_rt_decimal_scale_mismatch(g, "-", line, col);
        }
        return bel_decimal(NULL, (int64_t)((uint64_t)a.i - (uint64_t)b.i),
                           a.scale);
    }
    bel_want_int(g, a, "-", line, col);
    bel_want_int(g, b, "-", line, col);
    return bel_int(NULL, (int64_t)((uint64_t)a.i - (uint64_t)b.i));
}

bel_val bel_mul(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    if (a.tag == BEL_INTERVAL || b.tag == BEL_INTERVAL) {
        int64_t p1, p2, p3, p4, lo, hi;
        int sc;
        if (a.tag != BEL_INTERVAL || b.tag != BEL_INTERVAL ||
            a.ivlo_scale != b.ivlo_scale) {
            return bel_interval_bad_type(g, "*", line, col);
        }
        p1 = (int64_t)((uint64_t)a.ivlo_n * (uint64_t)b.ivlo_n);
        p2 = (int64_t)((uint64_t)a.ivlo_n * (uint64_t)b.ivhi_n);
        p3 = (int64_t)((uint64_t)a.ivhi_n * (uint64_t)b.ivlo_n);
        p4 = (int64_t)((uint64_t)a.ivhi_n * (uint64_t)b.ivhi_n);
        lo = p1;
        hi = p1;
        if (p2 < lo) lo = p2;
        if (p2 > hi) hi = p2;
        if (p3 < lo) lo = p3;
        if (p3 > hi) hi = p3;
        if (p4 < lo) lo = p4;
        if (p4 > hi) hi = p4;
        sc = a.ivlo_scale + b.ivlo_scale;
        return bel_interval_make(lo, sc, hi, sc);
    }
    if (a.tag == BEL_DECIMAL || b.tag == BEL_DECIMAL) {
        if (a.tag != BEL_DECIMAL || b.tag != BEL_DECIMAL) {
            return bel_rt_decimal_scale_mismatch(g, "*", line, col);
        }
        return bel_decimal(NULL, (int64_t)((uint64_t)a.i * (uint64_t)b.i),
                           a.scale + b.scale);
    }
    bel_want_int(g, a, "*", line, col);
    bel_want_int(g, b, "*", line, col);
    return bel_int(NULL, (int64_t)((uint64_t)a.i * (uint64_t)b.i));
}

/* bel_rt_div_zero is the structured E_RUNTIME for a zero divisor. Generated
 * code never divides before this check, so C's undefined behaviour is
 * unreachable. */
bel_val bel_rt_div_zero(bel_gym *g, int line, int col) {
    const char *hints[3];
    hints[0] = "the divisor evaluated to 0";
    hints[1] = "`/` and `%` are Go truncation: -7/2 = -3, -7%2 = -1";
    hints[2] = "a symbolic divisor must be proven nonzero before dividing";
    bel_die("E_RUNTIME", line, col, "division by zero", hints, 3);
    (void)g;
    return bel_unit(NULL);
}

/* bel_div and bel_rem pin C99 truncating division to Go's semantics. Both
 * operands are evaluated by generated code, so the helpers are strict. The
 * INT64_MIN / -1 case is specified by Go to wrap (quotient INT64_MIN,
 * remainder 0) rather than trap; computing it explicitly avoids C's signed
 * overflow UB and keeps the interpreter and compiled binary byte-identical. */
bel_val bel_div(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    if (a.tag == BEL_INTERVAL || b.tag == BEL_INTERVAL) {
        int64_t nums[2], dens[2], lo = 0, hi = 0;
        int i, j, first = 1;
        if (a.tag != BEL_INTERVAL || b.tag != BEL_INTERVAL ||
            a.ivlo_scale != b.ivlo_scale) {
            return bel_interval_bad_type(g, "/", line, col);
        }
        if (b.ivlo_n <= 0 && b.ivhi_n >= 0) {
            return bel_interval_zero_divisor(g, line, col);
        }
        nums[0] = a.ivlo_n;
        nums[1] = a.ivhi_n;
        dens[0] = b.ivlo_n;
        dens[1] = b.ivhi_n;
        for (i = 0; i < 2; i++) {
            for (j = 0; j < 2; j++) {
                int64_t f =
                    bel_decimal_floor_div(nums[i], dens[j], a.ivlo_scale);
                int64_t c =
                    bel_decimal_ceil_div(nums[i], dens[j], a.ivlo_scale);
                if (first || f < lo) lo = f;
                if (first || c > hi) hi = c;
                first = 0;
            }
        }
        return bel_interval_make(lo, a.ivlo_scale, hi, a.ivhi_scale);
    }
    if (a.tag == BEL_DECIMAL || b.tag == BEL_DECIMAL) {
        if (a.tag != BEL_DECIMAL || b.tag != BEL_DECIMAL || a.scale != b.scale) {
            return bel_rt_decimal_scale_mismatch(g, "/", line, col);
        }
        if (b.i == 0) {
            return bel_rt_div_zero(g, line, col);
        }
        return bel_decimal(NULL, bel_decimal_div(a.i, b.i, b.scale, a.scale),
                           a.scale);
    }
    bel_want_int(g, a, "/", line, col);
    bel_want_int(g, b, "/", line, col);
    if (b.i == 0) {
        return bel_rt_div_zero(g, line, col);
    }
    if (a.i == INT64_MIN && b.i == -1) {
        return bel_int(NULL, INT64_MIN);
    }
    return bel_int(NULL, a.i / b.i);
}

bel_val bel_rem(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    bel_want_int(g, a, "%", line, col);
    bel_want_int(g, b, "%", line, col);
    if (b.i == 0) {
        return bel_rt_div_zero(g, line, col);
    }
    if (a.i == INT64_MIN && b.i == -1) {
        return bel_int(NULL, INT64_C(0));
    }
    return bel_int(NULL, a.i % b.i);
}

bel_val bel_neg(bel_gym *g, bel_val a, int line, int col) {
    bel_want_int(g, a, "unary `-`", line, col);
    return bel_int(NULL, (int64_t)(UINT64_C(0) - (uint64_t)a.i));
}

/* NT-1: the named scale conversion. The receiver must be a Decimal and the
 * target an Int scale; the checker guarantees both, so a mismatch is the
 * fail-closed belt. Rescaling mirrors interp.convertDecimal. */
bel_val bel_decimal_to_scale(bel_gym *g, bel_val recv, bel_val target, int line,
                             int col) {
    char msg[256];
    const char *hints[1];
    if (recv.tag != BEL_DECIMAL || target.tag != BEL_INT || target.i < 0 ||
        target.i > INT_MAX) {
        snprintf(msg, sizeof msg,
                 "`to_scale` expects a Decimal receiver and a non-negative Int "
                 "scale, got %s",
                 bel_type_name(recv));
        hints[0] = "convert explicitly with `d.to_scale(n)`; there is no "
                   "implicit widening";
        bel_die("E_RUNTIME", line, col, msg, hints, 1);
        (void)g;
        return bel_unit(NULL);
    }
    return bel_decimal(NULL, bel_decimal_rescale(recv.i, recv.scale, (int)target.i),
                       (int)target.i);
}

/* bel_lt/bel_le implement ordering for Int and String (M20). String ordering
 * is BYTE order: a Belay string is a UTF-8 byte sequence, so memcmp over the
 * full literal bytes is exactly the interpreter's Go string comparison (Go
 * compares strings byte-wise lexicographically). A mixed or non-orderable pair
 * is a structured E_RUNTIME via bel_want_int, matching the old diagnostic. */
static int bel_str_cmp(const char *a, const char *b) {
    size_t la = strlen(a), lb = strlen(b);
    size_t n = la < lb ? la : lb;
    int c = memcmp(a, b, n);
    if (c != 0) {
        return c;
    }
    if (la < lb) {
        return -1;
    }
    if (la > lb) {
        return 1;
    }
    return 0;
}

bel_val bel_lt(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    if (a.tag == BEL_DECIMAL || b.tag == BEL_DECIMAL) {
        if (a.tag != BEL_DECIMAL || b.tag != BEL_DECIMAL || a.scale != b.scale) {
            return bel_rt_decimal_scale_mismatch(g, "<", line, col);
        }
        return bel_bool(NULL, a.i < b.i);
    }
    if (a.tag == BEL_STRING && b.tag == BEL_STRING) {
        return bel_bool(NULL, bel_str_cmp(a.s, b.s) < 0);
    }
    bel_want_int(g, a, "<", line, col);
    bel_want_int(g, b, "<", line, col);
    return bel_bool(NULL, a.i < b.i);
}

bel_val bel_le(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    if (a.tag == BEL_DECIMAL || b.tag == BEL_DECIMAL) {
        if (a.tag != BEL_DECIMAL || b.tag != BEL_DECIMAL || a.scale != b.scale) {
            return bel_rt_decimal_scale_mismatch(g, "<=", line, col);
        }
        return bel_bool(NULL, a.i <= b.i);
    }
    if (a.tag == BEL_STRING && b.tag == BEL_STRING) {
        return bel_bool(NULL, bel_str_cmp(a.s, b.s) <= 0);
    }
    bel_want_int(g, a, "<=", line, col);
    bel_want_int(g, b, "<=", line, col);
    return bel_bool(NULL, a.i <= b.i);
}

bel_val bel_rt_min(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    bel_val lt = bel_lt(g, a, b, line, col);
    return lt.b ? a : b;
}

bel_val bel_rt_max(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    bel_val lt = bel_lt(g, a, b, line, col);
    return lt.b ? b : a;
}

/* bel_scalar_eq implements the same scalar equality as interp.equalValues.
 * Numbers, strings, atoms, booleans, and unit compare structurally; different
 * scalar tags are simply unequal. Aggregates are refused rather than compared
 * by address. */
static int bel_scalar_eq(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    switch (a.tag) {
    case BEL_INT:
        return b.tag == BEL_INT && a.i == b.i;
    case BEL_DECIMAL:
        return b.tag == BEL_DECIMAL && a.scale == b.scale && a.i == b.i;
    case BEL_INTERVAL:
        return b.tag == BEL_INTERVAL && a.ivlo_scale == b.ivlo_scale &&
               a.ivhi_scale == b.ivhi_scale && a.ivlo_n == b.ivlo_n &&
               a.ivhi_n == b.ivhi_n;
    case BEL_SET: {
        int i;
        if (b.tag != BEL_SET || a.nitems != b.nitems) {
            return 0;
        }
        for (i = 0; i < a.nitems; i++) {
            if (!bel_scalar_eq(g, a.items[i], b.items[i], line, col)) {
                return 0;
            }
        }
        return 1;
    }
    case BEL_STRING:
    case BEL_ATOM:
        return b.tag == a.tag && strcmp(a.s, b.s) == 0;
    case BEL_BOOL:
        return b.tag == BEL_BOOL && a.b == b.b;
    case BEL_UNIT:
        return b.tag == BEL_UNIT;
    case BEL_RECORD: {
        int i;
        if (b.tag != BEL_RECORD || strcmp(a.type_name, b.type_name) != 0 ||
            a.nfields != b.nfields) {
            return 0;
        }
        for (i = 0; i < a.nfields; i++) {
            int j, found = 0;
            for (j = 0; j < b.nfields; j++) {
                if (strcmp(a.fields[i].name, b.fields[j].name) == 0) {
                    if (!bel_scalar_eq(g, *a.fields[i].val, *b.fields[j].val,
                                       line, col)) {
                        return 0;
                    }
                    found = 1;
                    break;
                }
            }
            if (!found) {
                return 0;
            }
        }
        return 1;
    }
    case BEL_ENUM:
        if (b.tag != BEL_ENUM || strcmp(a.type_name, b.type_name) != 0 ||
            strcmp(a.case_name, b.case_name) != 0 || a.nitems != b.nitems) {
            return 0;
        }
        if (a.nitems == 0) {
            return 1;
        }
        /* Every payload participates, exactly like interp's enum equality
         * (PayloadValues compared in declaration order). */
        {
            int k;
            for (k = 0; k < a.nitems; k++) {
                if (!bel_scalar_eq(g, a.items[k], b.items[k], line, col)) {
                    return 0;
                }
            }
            return 1;
        }
    default: {
        char msg[256];
        const char *hints[2];
        snprintf(msg, sizeof msg, "equality is not defined over %s",
                 bel_type_name(a));
        hints[0] = "`==` compares Int, String, Atom, Bool, and Unit values";
        hints[1] = "compare an Int field instead, or keep the value as data";
        bel_die("E_RUNTIME", line, col, msg, hints, 2);
        (void)g;
        return 0;
    }
    }
}

bel_val bel_eq(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    return bel_bool(NULL, bel_scalar_eq(g, a, b, line, col));
}

bel_val bel_ne(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    return bel_bool(NULL, !bel_scalar_eq(g, a, b, line, col));
}

bel_val bel_not(bel_gym *g, bel_val a, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    return bel_bool(NULL, a.tag == BEL_BOOL && !a.b);
}

bel_val bel_and(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    bel_want_bool(g, a, "and", line, col);
    bel_want_bool(g, b, "and", line, col);
    return bel_bool(NULL, a.b && b.b);
}

bel_val bel_or(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    bel_want_bool(g, a, "or", line, col);
    bel_want_bool(g, b, "or", line, col);
    return bel_bool(NULL, a.b || b.b);
}

bel_val bel_implies(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    bel_want_bool(g, a, "implies", line, col);
    bel_want_bool(g, b, "implies", line, col);
    return bel_bool(NULL, !a.b || b.b);
}

/* bel_cond converts a Bool condition to a C control value. */
int bel_cond(bel_gym *g, bel_val v, int line, int col) {
    char msg[256];
    const char *hints[2];
    if (v.tag == BEL_BOOL) {
        return v.b;
    }
    snprintf(msg, sizeof msg, "`when` condition must be Bool, got %s",
             bel_type_name(v));
    hints[0] = "conditions are citations: a Bool verb or a Bool symbol";
    hints[1] = "cite a Base condition verb, or bind a Bool and cite the symbol";
    bel_die("E_RUNTIME", line, col, msg, hints, 2);
    (void)g;
    return 0;
}

/* ------------------------------------------------------------------ */
/* Strings (M10)                                                       */
/* ------------------------------------------------------------------ */

/* bel_builtin_sig names a built-in method for diagnostics. It mirrors
 * builtins.Method.Signature() in Go. */
static const char *bel_builtin_sig(bel_tag tag, const char *method) {
    if (tag == BEL_STRING) {
        if (strcmp(method, "len") == 0) return "String.len() -> Int";
        if (strcmp(method, "prefix") == 0)
            return "String.prefix(n: Int) -> String";
        if (strcmp(method, "suffix") == 0)
            return "String.suffix(n: Int) -> String";
        if (strcmp(method, "contains") == 0)
            return "String.contains(sub: String) -> Bool";
        if (strcmp(method, "quote") == 0) return "String.quote() -> String";
        if (strcmp(method, "split") == 0)
            return "String.split(sep: String) -> List<String>";
        if (strcmp(method, "trim") == 0) return "String.trim() -> String";
        if (strcmp(method, "replace") == 0)
            return "String.replace(from: String, to: String) -> String";
        if (strcmp(method, "starts_with") == 0)
            return "String.starts_with(p: String) -> Bool";
        if (strcmp(method, "ends_with") == 0)
            return "String.ends_with(p: String) -> Bool";
        if (strcmp(method, "upper") == 0) return "String.upper() -> String";
        if (strcmp(method, "lower") == 0) return "String.lower() -> String";
    } else if (tag == BEL_INT) {
        if (strcmp(method, "to_str") == 0) return "Int.to_str() -> String";
        if (strcmp(method, "to_time_str") == 0)
            return "Int.to_time_str() -> String";
    }
    return "";
}

static void bel_no_method(bel_gym *g, bel_val v, const char *method, int line,
                          int col) {
    char msg[256];
    char hint[160];
    const char *hints[2];
    snprintf(msg, sizeof msg, "value of type %s has no method `%s`",
             bel_type_name(v), method);
    if (v.tag == BEL_INT) {
        snprintf(hint, sizeof hint,
                 "available methods on `Int`: to_str, to_time_str");
    } else {
        snprintf(hint, sizeof hint,
                 "available methods on `String`: contains, ends_with, len, "
                 "lower, prefix, quote, replace, split, starts_with, suffix, "
                 "trim, upper");
    }
    hints[0] = hint;
    hints[1] = "built-in methods resolve on the receiver's type";
    bel_die("E_RUNTIME", line, col, msg, hints, 2);
    (void)g;
}

static void bel_want_string_recv(bel_gym *g, bel_val v, const char *method,
                                 int line, int col) {
    if (v.tag == BEL_STRING) {
        return;
    }
    bel_no_method(g, v, method, line, col);
}

static void bel_builtin_arity(bel_gym *g, bel_tag tag, const char *method,
                              int nargs, int want, int line, int col) {
    char msg[256];
    char hint[192];
    const char *hints[2];
    const char *sig;
    if (nargs == want) {
        return;
    }
    sig = bel_builtin_sig(tag, method);
    snprintf(msg, sizeof msg, "`%s` expects %d argument(s), got %d", sig, want,
             nargs);
    snprintf(hint, sizeof hint, "signature: `%s`", sig);
    hints[0] = hint;
    hints[1] = "built-in method calls are positional";
    bel_die("E_RUNTIME", line, col, msg, hints, 2);
    (void)g;
}

static void bel_method_arg(bel_gym *g, bel_tag tag, const char *method,
                           const char *want_name, bel_tag want, bel_val v,
                           int idx, int line, int col) {
    char msg[256];
    char hint[192];
    const char *hints[1];
    if (v.tag == want) {
        return;
    }
    snprintf(msg, sizeof msg, "argument %d to `%s` must be %s, got %s", idx,
             method, want_name, bel_type_name(v));
    snprintf(hint, sizeof hint, "signature: `%s`", bel_builtin_sig(tag, method));
    hints[0] = hint;
    bel_die("E_RUNTIME", line, col, msg, hints, 1);
    (void)g;
}

bel_val bel_concat(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    char msg[256];
    const char *hints[2];
    size_t na, nb;
    char *s;
    bel_val v;
    if (a.tag != BEL_STRING) {
        snprintf(msg, sizeof msg,
                 "operator `++` expects String operands, got %s",
                 bel_type_name(a));
        hints[0] = "`++` concatenates String values; use `+` for Int arithmetic";
        hints[1] = "bind the value or compute over Int before applying an operator";
        bel_die("E_RUNTIME", line, col, msg, hints, 2);
    }
    if (b.tag != BEL_STRING) {
        snprintf(msg, sizeof msg,
                 "operator `++` expects String operands, got %s",
                 bel_type_name(b));
        hints[0] = "`++` concatenates String values; use `+` for Int arithmetic";
        hints[1] = "bind the value or compute over Int before applying an operator";
        bel_die("E_RUNTIME", line, col, msg, hints, 2);
    }
    na = strlen(a.s == NULL ? "" : a.s);
    nb = strlen(b.s == NULL ? "" : b.s);
    s = bel_xmalloc(na + nb + 1);
    memcpy(s, a.s == NULL ? "" : a.s, na);
    memcpy(s + na, b.s == NULL ? "" : b.s, nb);
    s[na + nb] = '\0';
    memset(&v, 0, sizeof v);
    v.tag = BEL_STRING;
    v.s = s;
    (void)g;
    return v;
}

bel_val bel_str_len(bel_gym *g, bel_val s, int line, int col) {
    bel_want_string_recv(g, s, "len", line, col);
    return bel_int(NULL, (int64_t)strlen(s.s == NULL ? "" : s.s));
}

bel_val bel_str_prefix(bel_gym *g, bel_val s, bel_val n, int line, int col) {
    int64_t k;
    size_t len;
    bel_want_string_recv(g, s, "prefix", line, col);
    bel_method_arg(g, BEL_STRING, "prefix", "Int", BEL_INT, n, 1, line, col);
    k = n.i;
    len = strlen(s.s == NULL ? "" : s.s);
    if (k <= 0) {
        return bel_string(NULL, "");
    }
    if ((uint64_t)k >= (uint64_t)len) {
        return bel_string(NULL, s.s);
    }
    return bel_string(NULL, bel_xstrndup(s.s, (size_t)k));
}

bel_val bel_str_suffix(bel_gym *g, bel_val s, bel_val n, int line, int col) {
    int64_t k;
    size_t len;
    bel_want_string_recv(g, s, "suffix", line, col);
    bel_method_arg(g, BEL_STRING, "suffix", "Int", BEL_INT, n, 1, line, col);
    k = n.i;
    len = strlen(s.s == NULL ? "" : s.s);
    if (k <= 0) {
        return bel_string(NULL, "");
    }
    if ((uint64_t)k >= (uint64_t)len) {
        return bel_string(NULL, s.s);
    }
    return bel_string(NULL, bel_xstrndup(s.s + (len - (size_t)k), (size_t)k));
}

/* bel_bytes_contains is a plain byte search: a Belay string is bytes, so
 * substring search needs no decoding and cannot produce an invalid result. */
static int bel_bytes_contains(const char *hay, const char *needle) {
    size_t nh = strlen(hay == NULL ? "" : hay);
    size_t nn = strlen(needle == NULL ? "" : needle);
    size_t i;
    if (nn == 0) {
        return 1;
    }
    if (nn > nh) {
        return 0;
    }
    for (i = 0; i + nn <= nh; i++) {
        if (memcmp(hay + i, needle, nn) == 0) {
            return 1;
        }
    }
    return 0;
}

bel_val bel_str_contains(bel_gym *g, bel_val s, bel_val sub, int line, int col) {
    bel_want_string_recv(g, s, "contains", line, col);
    bel_method_arg(g, BEL_STRING, "contains", "String", BEL_STRING, sub, 1,
                   line, col);
    return bel_bool(NULL, bel_bytes_contains(s.s, sub.s));
}

bel_val bel_str_quote(bel_gym *g, bel_val s, int line, int col) {
    char *q;
    bel_val v;
    bel_want_string_recv(g, s, "quote", line, col);
    q = bel_quote_string(s.s);
    v = bel_string(NULL, q);
    free(q);
    (void)g;
    (void)line;
    (void)col;
    return v;
}

/* The ASCII whitespace set `trim` cuts (M17b). It is deliberately ASCII-only:
 * Unicode whitespace is locale-dependent and deferred. */
static int bel_trim_byte(char c) {
    return c == ' ' || c == '\t' || c == '\n' || c == '\r';
}

bel_val bel_str_trim(bel_gym *g, bel_val s, int line, int col) {
    const char *src;
    size_t start = 0, end;
    bel_want_string_recv(g, s, "trim", line, col);
    src = s.s == NULL ? "" : s.s;
    end = strlen(src);
    while (start < end && bel_trim_byte(src[start])) {
        start++;
    }
    while (end > start && bel_trim_byte(src[end - 1])) {
        end--;
    }
    return bel_string(NULL, bel_xstrndup(src + start, end - start));
}

/* bel_str_split is the byte-level split (M17b), matching interp.splitStringValue:
 * a non-empty separator splits on every non-overlapping occurrence (an empty
 * receiver yields one empty piece), and an empty separator yields one element
 * per BYTE (an empty receiver yields the empty list). */
bel_val bel_str_split(bel_gym *g, bel_val s, bel_val sep, int line, int col) {
    const char *src, *sepstr;
    size_t n, m, count = 0, cap = 0, i, start;
    bel_val *items = NULL;
    bel_val out;
    bel_want_string_recv(g, s, "split", line, col);
    bel_method_arg(g, BEL_STRING, "split", "String", BEL_STRING, sep, 1, line,
                   col);
    src = s.s == NULL ? "" : s.s;
    sepstr = sep.s == NULL ? "" : sep.s;
    n = strlen(src);
    m = strlen(sepstr);
#define BEL_SPLIT_PUSH(v)                                                    \
    do {                                                                     \
        if (count == cap) {                                                  \
            cap = cap == 0 ? 8 : cap * 2;                                    \
            items = bel_xrealloc(items, cap * sizeof *items);                \
        }                                                                    \
        items[count++] = (v);                                                \
    } while (0)
    if (m == 0) {
        for (i = 0; i < n; i++) {
            BEL_SPLIT_PUSH(bel_string(NULL, bel_xstrndup(src + i, 1)));
        }
    } else {
        start = 0;
        for (;;) {
            size_t p;
            int hit = 0;
            for (p = start; p + m <= n; p++) {
                if (memcmp(src + p, sepstr, m) == 0) {
                    hit = 1;
                    break;
                }
            }
            if (!hit) {
                BEL_SPLIT_PUSH(bel_string(NULL, bel_xstrndup(src + start, n - start)));
                break;
            }
            BEL_SPLIT_PUSH(bel_string(NULL, bel_xstrndup(src + start, p - start)));
            start = p + m;
        }
    }
#undef BEL_SPLIT_PUSH
    out = bel_list(NULL, items, (int)count);
    free(items);
    return out;
}

/* bel_str_replace replaces every non-overlapping occurrence of `from` with
 * `to`, left to right. An empty `from` returns the receiver unchanged, matching
 * interp.replaceString (Go's ReplaceAll would insert `to` at every boundary). */
bel_val bel_str_replace(bel_gym *g, bel_val s, bel_val from, bel_val to,
                        int line, int col) {
    const char *src, *needle, *repl;
    size_t n, m, r, i, hits = 0, at = 0;
    char *out;
    bel_val v;
    bel_want_string_recv(g, s, "replace", line, col);
    bel_method_arg(g, BEL_STRING, "replace", "String", BEL_STRING, from, 1,
                   line, col);
    bel_method_arg(g, BEL_STRING, "replace", "String", BEL_STRING, to, 2, line,
                   col);
    src = s.s == NULL ? "" : s.s;
    needle = from.s == NULL ? "" : from.s;
    repl = to.s == NULL ? "" : to.s;
    n = strlen(src);
    m = strlen(needle);
    r = strlen(repl);
    if (m == 0) {
        return bel_string(NULL, src);
    }
    for (i = 0; i + m <= n;) {
        if (memcmp(src + i, needle, m) == 0) {
            hits++;
            i += m;
        } else {
            i++;
        }
    }
    out = bel_xmalloc(n + hits * r + 1);
    i = 0;
    while (i < n) {
        if (i + m <= n && memcmp(src + i, needle, m) == 0) {
            memcpy(out + at, repl, r);
            at += r;
            i += m;
        } else {
            out[at++] = src[i++];
        }
    }
    out[at] = '\0';
    memset(&v, 0, sizeof v);
    v.tag = BEL_STRING;
    v.s = out;
    return v;
}

bel_val bel_str_starts_with(bel_gym *g, bel_val s, bel_val p, int line,
                            int col) {
    const char *src, *prefix;
    size_t n, m;
    bel_want_string_recv(g, s, "starts_with", line, col);
    bel_method_arg(g, BEL_STRING, "starts_with", "String", BEL_STRING, p, 1,
                   line, col);
    src = s.s == NULL ? "" : s.s;
    prefix = p.s == NULL ? "" : p.s;
    n = strlen(src);
    m = strlen(prefix);
    return bel_bool(NULL, m <= n && memcmp(src, prefix, m) == 0);
}

bel_val bel_str_ends_with(bel_gym *g, bel_val s, bel_val p, int line, int col) {
    const char *src, *suffix;
    size_t n, m;
    bel_want_string_recv(g, s, "ends_with", line, col);
    bel_method_arg(g, BEL_STRING, "ends_with", "String", BEL_STRING, p, 1,
                   line, col);
    src = s.s == NULL ? "" : s.s;
    suffix = p.s == NULL ? "" : p.s;
    n = strlen(src);
    m = strlen(suffix);
    return bel_bool(NULL, m <= n && memcmp(src + n - m, suffix, m) == 0);
}

/* bel_ascii_case upper/lower-cases ASCII letters only, matching interp.mapASCII:
 * non-ASCII bytes pass through (UTF-8 case mapping is deferred). */
static bel_val bel_ascii_case(bel_gym *g, bel_val s, int upper, int line,
                              int col) {
    const char *src;
    char *out;
    size_t i, n;
    bel_val v;
    bel_want_string_recv(g, s, upper ? "upper" : "lower", line, col);
    src = s.s == NULL ? "" : s.s;
    n = strlen(src);
    out = bel_xmalloc(n + 1);
    for (i = 0; i < n; i++) {
        char c = src[i];
        if (upper && c >= 'a' && c <= 'z') {
            c = (char)(c - ('a' - 'A'));
        } else if (!upper && c >= 'A' && c <= 'Z') {
            c = (char)(c + ('a' - 'A'));
        }
        out[i] = c;
    }
    out[n] = '\0';
    memset(&v, 0, sizeof v);
    v.tag = BEL_STRING;
    v.s = out;
    (void)g;
    return v;
}

bel_val bel_str_upper(bel_gym *g, bel_val s, int line, int col) {
    return bel_ascii_case(g, s, 1, line, col);
}

bel_val bel_str_lower(bel_gym *g, bel_val s, int line, int col) {
    return bel_ascii_case(g, s, 0, line, col);
}

/* bel_str_html is the htmx escape verb's compiled twin (interp.htmlEscape,
 * htmx-door chain increment 3): the five metacharacters `<`, `>`, `&`, `"`,
 * and `'` are entity-escaped in ONE pass — each byte replaced at most once,
 * so `&amp;` escapes to `&amp;amp;` and the idempotence is visible — and
 * every other byte passes through unchanged (UTF-8 stays opaque). The verb is
 * the taint discharge's runtime face: the checker discharges a
 * `Tainted<String>` statically (construct/taint.go — the wrapper never exists
 * at runtime), so this helper receives and returns plain strings. */
bel_val bel_str_html(bel_gym *g, bel_val s, int line, int col) {
    const char *src;
    size_t n, i, extra = 0;
    char *out;
    bel_val v;
    bel_want_string_recv(g, s, "html", line, col);
    src = s.s == NULL ? "" : s.s;
    n = strlen(src);
    for (i = 0; i < n; i++) {
        switch (src[i]) {
        case '<': case '>':
            extra += 3; /* &lt; / &gt; */
            break;
        case '&':
            extra += 4; /* &amp; */
            break;
        case '"': case '\'':
            extra += 4; /* &#34; / &#39; */
            break;
        default:
            break;
        }
    }
    out = (char *)bel_xmalloc(n + extra + 1);
    {
        size_t o = 0;
        static const char lt[] = "&lt;";
        static const char gt[] = "&gt;";
        static const char amp[] = "&amp;";
        static const char dquo[] = "&#34;";
        static const char squo[] = "&#39;";
        for (i = 0; i < n; i++) {
            const char *rep = NULL;
            size_t len = 0;
            switch (src[i]) {
            case '<':
                rep = lt;
                len = 4;
                break;
            case '>':
                rep = gt;
                len = 4;
                break;
            case '&':
                rep = amp;
                len = 5;
                break;
            case '"':
                rep = dquo;
                len = 5;
                break;
            case '\'':
                rep = squo;
                len = 5;
                break;
            default:
                out[o++] = src[i];
                continue;
            }
            memcpy(out + o, rep, len);
            o += len;
        }
        out[o] = '\0';
    }
    memset(&v, 0, sizeof v);
    v.tag = BEL_STRING;
    v.s = out;
    (void)g;
    return v;
}

/* bel_list_join concatenates a List<String> with a separator (M17b). The
 * checker proves the element type; a mismatch here means the check was
 * bypassed, so it names the offending index. */
bel_val bel_list_join(bel_gym *g, bel_val list, bel_val sep, int line, int col) {
    bel_buf b;
    int i;
    bel_val v;
    char msg[256];
    const char *hints[2];
    if (sep.tag != BEL_STRING) {
        snprintf(msg, sizeof msg,
                 "argument 1 to `join` must be String, got %s",
                 bel_type_name(sep));
        hints[0] = "signature: `List.join(sep: String) -> String`";
        hints[1] = "built-in method calls are positional";
        bel_die("E_RUNTIME", line, col, msg, hints, 2);
    }
    bel_buf_init(&b);
    for (i = 0; i < list.nitems; i++) {
        bel_val item = list.items[i];
        if (item.tag != BEL_STRING) {
            snprintf(msg, sizeof msg,
                     "`join` requires a List<String>; element %d is %s", i,
                     bel_type_name(item));
            hints[0] = "`join(sep)` concatenates String elements";
            hints[1] = "map the elements to String first, e.g. `[x.to_str() for x in xs]`";
            bel_die("E_RUNTIME", line, col, msg, hints, 2);
        }
        if (i > 0) {
            bel_buf_puts(&b, sep.s);
        }
        bel_buf_puts(&b, item.s);
    }
    v = bel_string(NULL, bel_xstrndup(b.data, b.len));
    free(b.data);
    (void)g;
    return v;
}

bel_val bel_int_to_str(bel_gym *g, bel_val n, int line, int col) {
    char buf[32];
    if (n.tag != BEL_INT) {
        bel_no_method(g, n, "to_str", line, col);
    }
    snprintf(buf, sizeof buf, "%" PRId64, n.i);
    return bel_string(NULL, buf);
}

/* Int.to_time_str: milliseconds since the Unix epoch as UTC in the fixed
 * shape YYYY-MM-DDTHH:MM:SSZ. Pure and total: no gmtime, no locale, no
 * platform time. Values outside year 0001-9999 SATURATE at the representable
 * bounds (the ratified edge ruling): below renders 0001-01-01T00:00:00Z,
 * above renders 9999-12-31T23:59:59Z. This is the same civil-date arithmetic
 * as interp/timeformat.go (Hinnant's days/civil conversion), so the two
 * engines are byte-identical by construction. */

static int64_t bel_floor_div(int64_t a, int64_t b) {
    int64_t q = a / b;
    if (a % b != 0 && ((a < 0) != (b < 0))) {
        q--;
    }
    return q;
}

static int64_t bel_days_from_civil(int64_t y, int64_t m, int64_t d) {
    int64_t era, yoe, mp, doy, doe;
    if (m <= 2) {
        y--;
    }
    era = bel_floor_div(y, 400);
    yoe = y - era * 400; /* [0, 399] */
    mp = (m > 2) ? m - 3 : m + 9; /* March = 0 */
    doy = (153 * mp + 2) / 5 + d - 1; /* [0, 365] */
    doe = yoe * 365 + yoe / 4 - yoe / 100 + doy; /* [0, 146096] */
    return era * 146097 + doe - 719468;
}

static void bel_civil_from_days(int64_t days, int64_t *yp, int64_t *mp,
                                int64_t *dp) {
    int64_t z, era, doe, yoe, y, doy, m, d;
    z = days + 719468;
    era = bel_floor_div(z, 146097);
    doe = z - era * 146097; /* [0, 146096] */
    yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365; /* [0, 399] */
    y = yoe + era * 400;
    doy = doe - (365 * yoe + yoe / 4 - yoe / 100); /* [0, 365] */
    m = (5 * doy + 2) / 153; /* [0, 11], March = 0 */
    d = doy - (153 * m + 2) / 5 + 1;
    m = (m < 10) ? m + 3 : m - 9;
    if (m <= 2) {
        y++;
    }
    *yp = y;
    *mp = m;
    *dp = d;
}

bel_val bel_int_to_time_str(bel_gym *g, bel_val n, int line, int col) {
    int64_t ms, secs, days, sod, hour, minute, second, y, m, d;
    int64_t lower = bel_days_from_civil(1, 1, 1) * INT64_C(86400000);
    int64_t upper = bel_days_from_civil(9999, 12, 31) * INT64_C(86400000) +
                    INT64_C(86399) * 1000 + 999;
    char buf[32];
    if (n.tag != BEL_INT) {
        bel_no_method(g, n, "to_time_str", line, col);
    }
    ms = n.i;
    if (ms < lower) {
        ms = lower;
    }
    if (ms > upper) {
        ms = upper;
    }
    secs = bel_floor_div(ms, 1000);
    days = bel_floor_div(secs, INT64_C(86400));
    sod = secs - days * INT64_C(86400);
    hour = sod / 3600;
    minute = (sod % 3600) / 60;
    second = sod % 60;
    bel_civil_from_days(days, &y, &m, &d);
    snprintf(buf, sizeof buf,
             "%04" PRId64 "-%02" PRId64 "-%02" PRId64 "T%02" PRId64
             ":%02" PRId64 ":%02" PRId64 "Z",
             y, m, d, hour, minute, second);
    return bel_string(NULL, buf);
}

/* ------------------------------------------------------------------ */
/* Collections (M15)                                                   */
/* ------------------------------------------------------------------ */

bel_val bel_list(bel_arena *a, bel_val *items, int n) {
    bel_val v;
    int i;
    memset(&v, 0, sizeof v);
    v.tag = BEL_LIST;
    v.region = a;
    v.nitems = n;
    if (n > 0) {
        v.items = bel_agg_alloc(a, (size_t)n * sizeof *v.items, BEL_RC_KIND_ITEMS);
        /* C2-2 (§6.3): every constructor element crosses the pool boundary
         * through the one dispatch point. A construction TRANSFERS ownership,
         * so bel_pool_store (not bel_store_update) is the right seam. */
        for (i = 0; i < n; i++) {
            v.items[i] = bel_pool_store(a, items[i]);
        }
    }
    return v;
}

bel_val bel_list_empty(bel_arena *a) { return bel_list(a, NULL, 0); }

bel_val bel_list_append(bel_gym *g, bel_val list, bel_val v, int line, int col) {
    bel_val out = list;
    bel_val *fresh;
    size_t bytes;
    (void)g;
    (void)line;
    (void)col;
    /* Never realloc a header-offset pointer: the RC-tier array carries a
     * bel_rc_hdr immediately before it, and realloc may move/free the block
     * out from under that offset. C2-1 allocates a FRESH aggregate array and
     * copies; the old block leaks here, and C2-3's site-directed reuse pairs
     * the drop with this construction to reclaim it in place. */
    bytes = (size_t)(out.nitems + 1) * sizeof *out.items;
    /* C2-2 (§6): the fresh array belongs to the list's pool, so the counted
     * header is minted in the RC tier and the bump block in a region. The old
     * elements are already in that pool (a list never smuggles across it), so
     * the prefix is copied verbatim; only the new element crosses the boundary
     * and must dispatch. */
    fresh = bel_agg_alloc(out.region, bytes, BEL_RC_KIND_ITEMS);
    if (out.nitems > 0 && out.items != NULL) {
        memcpy(fresh, out.items, (size_t)out.nitems * sizeof *fresh);
    }
    fresh[out.nitems] = bel_store_update(out.region, v);
    out.items = fresh;
    out.nitems++;
    return out;
}

/* bel_key_cmp orders two map keys by the canonical key order (the sorted Map
 * semantic): Int numeric, String/Atom byte-lexicographic, Bool false<true,
 * Unit trivial. Keys are homogeneous per map; a cross-type pair returns 0. */
static int bel_key_cmp(bel_val a, bel_val b) {
    if (a.tag != b.tag) {
        return 0;
    }
    switch (a.tag) {
    case BEL_INT:
        if (a.i < b.i) return -1;
        if (a.i > b.i) return 1;
        return 0;
    case BEL_STRING:
    case BEL_ATOM:
        return bel_str_cmp(a.s, b.s);
    case BEL_BOOL:
        if (a.b == b.b) return 0;
        return a.b ? 1 : -1;
    case BEL_UNIT:
        return 0;
    case BEL_DECIMAL:
        if (a.i < b.i) return -1;
        if (a.i > b.i) return 1;
        return 0;
    case BEL_RECORD: {
        /* RK-1: structural-lexicographic over declared fields, composing each
         * field's own order. Records are stored with fields in declared order. */
        int i, n;
        if (b.tag != BEL_RECORD) {
            return 0;
        }
        if (a.type_name != NULL && b.type_name != NULL &&
            strcmp(a.type_name, b.type_name) != 0) {
            return 0;
        }
        n = a.nfields < b.nfields ? a.nfields : b.nfields;
        for (i = 0; i < n; i++) {
            int c = bel_key_cmp(*a.fields[i].val, *b.fields[i].val);
            if (c != 0) {
                return c;
            }
        }
        if (a.nfields < b.nfields) return -1;
        if (a.nfields > b.nfields) return 1;
        return 0;
    }
    default:
        return 0;
    }
}

static int bel_key_eq(bel_val a, bel_val b);

bel_val bel_list_concat(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    bel_val out;
    int i;
    if (a.tag != BEL_LIST || b.tag != BEL_LIST) {
        bel_die("E_RUNTIME", line, col, "`concat` expects two Lists", NULL, 0);
    }
    memset(&out, 0, sizeof out);
    out.tag = BEL_LIST;
    out.region = a.region;
    out.nitems = a.nitems + b.nitems;
    if (out.nitems > 0) {
        out.items = bel_agg_alloc(a.region, (size_t)out.nitems * sizeof *out.items,
                                  BEL_RC_KIND_ITEMS);
        for (i = 0; i < a.nitems; i++) {
            out.items[i] = bel_pool_store(a.region, a.items[i]);
        }
        for (i = 0; i < b.nitems; i++) {
            out.items[a.nitems + i] = bel_pool_store(a.region, b.items[i]);
        }
    }
    (void)g;
    return out;
}

bel_val bel_list_sort(bel_gym *g, bel_val list, int line, int col) {
    bel_val out = list;
    int i;
    if (list.tag != BEL_LIST) {
        bel_die("E_RUNTIME", line, col, "`sort` expects a List", NULL, 0);
    }
    if (list.nitems > 0) {
        out.items = bel_agg_alloc(list.region, (size_t)list.nitems * sizeof *out.items,
                                  BEL_RC_KIND_ITEMS);
        memcpy(out.items, list.items, (size_t)list.nitems * sizeof *out.items);
        /* STABLE insertion sort: equal elements keep positional order. */
        for (i = 1; i < out.nitems; i++) {
            bel_val e = out.items[i];
            int j = i - 1;
            while (j >= 0 && bel_key_cmp(out.items[j], e) > 0) {
                out.items[j + 1] = out.items[j];
                j--;
            }
            out.items[j + 1] = e;
        }
    }
    (void)g;
    return out;
}

bel_val bel_map(bel_arena *a, bel_val *keys, bel_val *values, int n) {
    bel_val v;
    int i;
    memset(&v, 0, sizeof v);
    v.tag = BEL_MAP;
    v.region = a;
    v.nmap = n;
    if (n > 0) {
        v.keys = bel_agg_alloc(a, (size_t)n * sizeof *v.keys, BEL_RC_KIND_KEYS);
        v.values = bel_agg_alloc(a, (size_t)n * sizeof *v.values, BEL_RC_KIND_VALUES);
        /* C2-2 (§6.3): a construction TRANSFERS ownership of each key and
         * value, so every element crosses the pool boundary through
         * bel_pool_store — never a raw memcpy that would copy a foreign
         * region tag into this map's slots. */
        for (i = 0; i < n; i++) {
            v.keys[i] = bel_pool_store(a, keys[i]);
            v.values[i] = bel_pool_store(a, values[i]);
        }
        /* The Map semantic: store keys in canonical order. Insertion-sort the
         * freshly copied parallel arrays, then compact duplicate keys with
         * last-wins (the literal rule). */
        for (i = 1; i < n; i++) {
            bel_val k = v.keys[i], val = v.values[i];
            int j = i - 1;
            while (j >= 0 && bel_key_cmp(v.keys[j], k) > 0) {
                v.keys[j + 1] = v.keys[j];
                v.values[j + 1] = v.values[j];
                j--;
            }
            v.keys[j + 1] = k;
            v.values[j + 1] = val;
        }
        {
            int w = 0;
            for (i = 0; i < n; i++) {
                if (w > 0 && bel_key_eq(v.keys[w - 1], v.keys[i])) {
                    v.values[w - 1] = v.values[i]; /* last-wins */
                } else {
                    v.keys[w] = v.keys[i];
                    v.values[w] = v.values[i];
                    w++;
                }
            }
            v.nmap = w;
        }
    }
    return v;
}

/* bel_key_eq compares map keys by scalar equality. Aggregate keys are not
 * supported, mirroring interp.keyEqual. */
static int bel_key_eq(bel_val a, bel_val b) {
    if (a.tag != b.tag) {
        return 0;
    }
    switch (a.tag) {
    case BEL_INT:
        return a.i == b.i;
    case BEL_STRING:
    case BEL_ATOM:
        return strcmp(a.s == NULL ? "" : a.s, b.s == NULL ? "" : b.s) == 0;
    case BEL_BOOL:
        return a.b == b.b;
    case BEL_UNIT:
        return 1;
    case BEL_DECIMAL:
        return a.i == b.i && a.scale == b.scale;
    case BEL_RECORD: {
        /* RK-1: structural equality; a different record type is unequal even
         * with matching field values. */
        int i, j;
        if (b.tag != BEL_RECORD || a.type_name == NULL || b.type_name == NULL ||
            strcmp(a.type_name, b.type_name) != 0 || a.nfields != b.nfields) {
            return 0;
        }
        for (i = 0; i < a.nfields; i++) {
            int found = 0;
            for (j = 0; j < b.nfields; j++) {
                if (strcmp(a.fields[i].name, b.fields[j].name) == 0) {
                    if (!bel_key_eq(*a.fields[i].val, *b.fields[j].val)) {
                        return 0;
                    }
                    found = 1;
                    break;
                }
            }
            if (!found) {
                return 0;
            }
        }
        return 1;
    }
    default:
        return 0;
    }
}

static int bel_map_index(bel_val m, bel_val k) {
    int i;
    for (i = 0; i < m.nmap; i++) {
        if (bel_key_eq(m.keys[i], k)) {
            return i;
        }
    }
    return -1;
}

bel_val bel_list_len(bel_gym *g, bel_val v, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    return bel_int(NULL, (int64_t)v.nitems);
}

bel_val bel_list_push(bel_gym *g, bel_val v, bel_val x, int line, int col) {
    bel_val out;
    (void)g;
    (void)line;
    (void)col;
    out = v;
    /* C2-2 (§6): push is an UPDATE — the old list stays live and both it and
     * the new list read the prefix, so the fresh array is allocated in the
     * list's pool and the appended element is a bel_store_update store (an RC
     * element gains a second owning reference; a region element is copied
     * across the boundary). A raw bel_xcalloc would mint a headerless array
     * that the RC free path then mistakes for an uncounted block. */
    out.items = bel_agg_alloc(v.region, (size_t)(v.nitems + 1) * sizeof *out.items, BEL_RC_KIND_ITEMS);
    if (v.nitems > 0) {
        memcpy(out.items, v.items, (size_t)v.nitems * sizeof *out.items);
    }
    out.items[v.nitems] = bel_store_update(v.region, x);
    out.nitems = v.nitems + 1;
    return out;
}

/* bel_region_element_out is the element-read boundary for an arena-tagged
 * container. A read after `free_region` is a loud E_REGION_DEAD in EVERY build
 * (not only under BEL_REGION_DEBUG), because the element lives in the freed
 * bump block and reading it is a use-after-free. A live region's element is
 * deep-copied into the GC tier before it is returned, so the Result wrapper
 * never points into region memory and outlives the region safely. */
static bel_val bel_region_element_out(bel_gym *g, bel_val container, bel_val elem,
                                      int line, int col) {
    (void)g;
    if (container.region != NULL) {
        if (!container.region->alive) {
            char msg[192];
            const char *hints[2];
            snprintf(msg, sizeof msg,
                     "region #%u is dead (element read after free_region)",
                     container.region->id);
            hints[0] = "a region's death is wholesale: every element read from it is refused";
            hints[1] = "copy the element out before `free_region()`, or read it earlier";
            bel_die("E_REGION_DEAD", line, col, msg, hints, 2);
        }
        return bel_copy_value(NULL, elem);
    }
    return elem;
}

bel_val bel_list_get(bel_gym *g, bel_val v, bel_val i, int line, int col) {
    char msg[160];
    const char *hints[1];
    int64_t idx;
    if (i.tag != BEL_INT) {
        snprintf(msg, sizeof msg,
                 "`get` expects an Int index, got %s", bel_type_name(i));
        hints[0] = "signature: `List.get(index: Int)`";
        bel_die("E_RUNTIME", line, col, msg, hints, 1);
    }
    idx = i.i;
    if (idx < 0 || idx >= (int64_t)v.nitems) {
        /* Expected failure (M16): an index is data, so a miss is a value. */
        return bel_enum(NULL, "Result", "err", 1,
                        bel_enum(NULL, "LookupError", "out_of_bounds", 0, bel_unit(NULL)));
    }
    return bel_enum(NULL, "Result", "ok", 1,
                    bel_region_element_out(g, v, v.items[idx], line, col));
}

bel_val bel_list_first(bel_gym *g, bel_val v, int line, int col) {
    if (v.nitems == 0) {
        /* Expected failure (M16): emptiness is data, so a miss is a value. */
        return bel_enum(NULL, "Result", "err", 1,
                        bel_enum(NULL, "LookupError", "empty", 0, bel_unit(NULL)));
    }
    return bel_enum(NULL, "Result", "ok", 1,
                    bel_region_element_out(g, v, v.items[0], line, col));
}

bel_val bel_list_sum(bel_gym *g, bel_val v, int line, int col) {
    char msg[192];
    const char *hints[2];
    uint64_t total = 0;
    int i;
    (void)g;
    for (i = 0; i < v.nitems; i++) {
        if (v.items[i].tag != BEL_INT) {
            snprintf(msg, sizeof msg,
                     "sum requires Int elements, got %s at index %d",
                     bel_type_name(v.items[i]), i);
            hints[0] = "`sum()` aggregates `List<Int>`";
            hints[1] = "map the elements to Int first, or use `count()` for cardinality";
            bel_die("E_RUNTIME", line, col, msg, hints, 2);
        }
        total += (uint64_t)v.items[i].i;
    }
    return bel_int(NULL, (int64_t)total);
}

/* IT-3: the reduction family beside sum. An empty list has no value, so
 * avg/min/max return Result.err(LookupError.empty) — never a sentinel. avg is
 * sum / count with Go's truncating division toward zero (Q6). The arithmetic
 * mirrors interp.callCollection byte for byte. */
bel_val bel_list_avg(bel_gym *g, bel_val v, int line, int col) {
    char msg[192];
    const char *hints[2];
    uint64_t total = 0;
    int i;
    (void)g;
    if (v.nitems == 0) {
        return bel_enum(NULL, "Result", "err", 1,
                        bel_enum(NULL, "LookupError", "empty", 0, bel_unit(NULL)));
    }
    for (i = 0; i < v.nitems; i++) {
        if (v.items[i].tag != BEL_INT) {
            snprintf(msg, sizeof msg,
                     "avg requires Int elements, got %s at index %d",
                     bel_type_name(v.items[i]), i);
            hints[0] = "`avg()` aggregates `List<Int>`";
            hints[1] = "map the elements to Int first, or use `count()` for cardinality";
            bel_die("E_RUNTIME", line, col, msg, hints, 2);
        }
        total += (uint64_t)v.items[i].i;
    }
    return bel_enum(NULL, "Result", "ok", 1,
                    bel_int(NULL, (int64_t)total / (int64_t)v.nitems));
}

bel_val bel_list_min(bel_gym *g, bel_val v, int line, int col) {
    bel_val best;
    int i;
    if (v.nitems == 0) {
        return bel_enum(NULL, "Result", "err", 1,
                        bel_enum(NULL, "LookupError", "empty", 0, bel_unit(NULL)));
    }
    best = v.items[0];
    for (i = 1; i < v.nitems; i++) {
        best = bel_rt_min(g, best, v.items[i], line, col);
    }
    return bel_enum(NULL, "Result", "ok", 1, best);
}

bel_val bel_list_max(bel_gym *g, bel_val v, int line, int col) {
    bel_val best;
    int i;
    if (v.nitems == 0) {
        return bel_enum(NULL, "Result", "err", 1,
                        bel_enum(NULL, "LookupError", "empty", 0, bel_unit(NULL)));
    }
    best = v.items[0];
    for (i = 1; i < v.nitems; i++) {
        best = bel_rt_max(g, best, v.items[i], line, col);
    }
    return bel_enum(NULL, "Result", "ok", 1, best);
}

bel_val bel_map_len(bel_gym *g, bel_val m, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    return bel_int(NULL, (int64_t)m.nmap);
}

bel_val bel_map_get(bel_gym *g, bel_val m, bel_val k, int line, int col) {
    int i;
    (void)g;
    (void)line;
    (void)col;
    i = bel_map_index(m, k);
    if (i < 0) {
        /* Expected failure (M16): the key is data, so a miss is a value. */
        return bel_enum(NULL, "Result", "err", 1,
                        bel_enum(NULL, "LookupError", "missing_key", 0, bel_unit(NULL)));
    }
    /* C2-2 (§6): the Result is an RC value, so a value read from a region map
     * must be copied OUT of the bump block before it is wrapped; otherwise the
     * Result dangles the moment `free_region` runs. An RC map's value is
     * already RC and is shared into the Result by descriptor. */
    return bel_enum(NULL, "Result", "ok", 1,
                    bel_region_element_out(g, m, m.values[i], line, col));
}

bel_val bel_map_contains(bel_gym *g, bel_val m, bel_val k, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    return bel_bool(NULL, bel_map_index(m, k) >= 0);
}

bel_val bel_map_set(bel_gym *g, bel_val m, bel_val k, bel_val v, int line, int col) {
    bel_val out = m;
    int i;
    (void)g;
    (void)line;
    (void)col;
    /* C2-2 (§6): set is an UPDATE. The fresh arrays live in the map's pool and
     * every inserted key/value is a bel_store_update store: the old map still
     * holds the previous pair, so an RC child gains a second owning reference
     * and a region child from another pool is copied IN. */
    i = bel_map_index(m, k);
    if (i >= 0) {
        out.values = bel_agg_alloc(m.region, (size_t)out.nmap * sizeof *out.values, BEL_RC_KIND_VALUES);
        memcpy(out.values, m.values, (size_t)m.nmap * sizeof *out.values);
        out.values[i] = bel_store_update(m.region, v);
        out.keys = bel_agg_alloc(m.region, (size_t)out.nmap * sizeof *out.keys, BEL_RC_KIND_KEYS);
        memcpy(out.keys, m.keys, (size_t)m.nmap * sizeof *out.keys);
        return out;
    }
    /* Sorted insertion: find the first existing key that sorts after k. */
    {
        int pos = m.nmap;
        for (i = 0; i < m.nmap; i++) {
            if (bel_key_cmp(m.keys[i], k) > 0) {
                pos = i;
                break;
            }
        }
        out.keys = bel_agg_alloc(m.region, (size_t)(m.nmap + 1) * sizeof *out.keys, BEL_RC_KIND_KEYS);
        out.values = bel_agg_alloc(m.region, (size_t)(m.nmap + 1) * sizeof *out.values, BEL_RC_KIND_VALUES);
        if (pos > 0) {
            memcpy(out.keys, m.keys, (size_t)pos * sizeof *out.keys);
            memcpy(out.values, m.values, (size_t)pos * sizeof *out.values);
        }
        out.keys[pos] = bel_store_update(m.region, k);
        out.values[pos] = bel_store_update(m.region, v);
        if (m.nmap - pos > 0) {
            memcpy(out.keys + pos + 1, m.keys + pos,
                   (size_t)(m.nmap - pos) * sizeof *out.keys);
            memcpy(out.values + pos + 1, m.values + pos,
                   (size_t)(m.nmap - pos) * sizeof *out.values);
        }
        out.nmap = m.nmap + 1;
        return out;
    }
}

bel_val bel_map_merge(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    bel_val out = a;
    int i;
    if (a.tag != BEL_MAP || b.tag != BEL_MAP) {
        bel_die("E_RUNTIME", line, col, "`merge` expects two Maps", NULL, 0);
    }
    /* Right-wins: fold b's entries into a (sorted insert / update). */
    for (i = 0; i < b.nmap; i++) {
        out = bel_map_set(g, out, b.keys[i], b.values[i], line, col);
    }
    return out;
}

bel_val bel_map_keys(bel_gym *g, bel_val m, int line, int col) {
    bel_val out;
    int i;
    (void)g;
    (void)line;
    (void)col;
    memset(&out, 0, sizeof out);
    out.tag = BEL_LIST;
    /* C2-2 (§6): the projection lives in the SAME pool as the map, so the
     * list's items array is allocated there and each key is stored through the
     * pool dispatch (an intra-pool alias is safe; a foreign pool would copy). */
    out.region = m.region;
    out.nitems = m.nmap;
    if (m.nmap > 0) {
        out.items = bel_agg_alloc(m.region, (size_t)m.nmap * sizeof *out.items, BEL_RC_KIND_ITEMS);
        for (i = 0; i < m.nmap; i++) {
            out.items[i] = bel_pool_store(m.region, m.keys[i]);
        }
    }
    return out;
}

bel_val bel_map_values(bel_gym *g, bel_val m, int line, int col) {
    bel_val out;
    int i;
    (void)g;
    (void)line;
    (void)col;
    memset(&out, 0, sizeof out);
    out.tag = BEL_LIST;
    out.region = m.region;
    out.nitems = m.nmap;
    if (m.nmap > 0) {
        out.items = bel_agg_alloc(m.region, (size_t)m.nmap * sizeof *out.items, BEL_RC_KIND_ITEMS);
        for (i = 0; i < m.nmap; i++) {
            out.items[i] = bel_pool_store(m.region, m.values[i]);
        }
    }
    return out;
}

/* R3b: the set helpers. A set is a view over the map machinery: an
 * insertion-ordered association list of elements (the map's keys), with Unit
 * values elided. The tag names it; the ops delegate to key equality. */
static int bel_set_index(bel_val s, bel_val e) {
    int i;
    for (i = 0; i < s.nitems; i++) {
        if (bel_key_eq(s.items[i], e)) {
            return i;
        }
    }
    return -1;
}

bel_val bel_set(bel_gym *g, int line, int col) {
    bel_val v;
    (void)g;
    (void)line;
    (void)col;
    memset(&v, 0, sizeof v);
    v.tag = BEL_SET;
    return v;
}

bel_val bel_set_from_list(bel_gym *g, bel_val list, int line, int col) {
    bel_val out;
    int i;
    if (list.tag != BEL_LIST) {
        bel_die("E_RUNTIME", line, col,
                "`set_from_list` expects a List", NULL, 0);
    }
    memset(&out, 0, sizeof out);
    out.tag = BEL_SET;
    out.items = bel_xmalloc((size_t)(list.nitems == 0 ? 1 : list.nitems) *
                            sizeof *out.items);
    out.nitems = 0;
    for (i = 0; i < list.nitems; i++) {
        if (bel_set_index(out, list.items[i]) < 0) {
            out.items[out.nitems++] = list.items[i];
        }
    }
    /* The Set shares the Map's canonical order: sort the unique elements. */
    for (i = 1; i < out.nitems; i++) {
        bel_val e = out.items[i];
        int j = i - 1;
        while (j >= 0 && bel_key_cmp(out.items[j], e) > 0) {
            out.items[j + 1] = out.items[j];
            j--;
        }
        out.items[j + 1] = e;
    }
    (void)g;
    return out;
}

bel_val bel_set_contains(bel_gym *g, bel_val s, bel_val e, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    return bel_bool(NULL, bel_set_index(s, e) >= 0);
}

bel_val bel_set_insert(bel_gym *g, bel_val s, bel_val e, int line, int col) {
    bel_val out;
    int i;
    (void)g;
    (void)line;
    (void)col;
    memset(&out, 0, sizeof out);
    out.tag = BEL_SET;
    out.region = s.region;
    if (bel_set_index(s, e) >= 0) {
        /* Inserting a present element is a no-op (immutable). */
        return s;
    }
    {
        int pos = s.nitems;
        for (i = 0; i < s.nitems; i++) {
            if (bel_key_cmp(s.items[i], e) > 0) {
                pos = i;
                break;
            }
        }
        out.items = bel_xmalloc((size_t)(s.nitems + 1) * sizeof *out.items);
        if (pos > 0) {
            memcpy(out.items, s.items, (size_t)pos * sizeof *out.items);
        }
        out.items[pos] = e;
        if (s.nitems - pos > 0) {
            memcpy(out.items + pos + 1, s.items + pos,
                   (size_t)(s.nitems - pos) * sizeof *out.items);
        }
        out.nitems = s.nitems + 1;
        return out;
    }
}

bel_val bel_set_union(bel_gym *g, bel_val a, bel_val b, int line, int col) {
    bel_val out = a;
    int i;
    if (a.tag != BEL_SET || b.tag != BEL_SET) {
        bel_die("E_RUNTIME", line, col, "`union` expects two Sets", NULL, 0);
    }
    for (i = 0; i < b.nitems; i++) {
        out = bel_set_insert(g, out, b.items[i], line, col);
    }
    return out;
}

bel_val bel_set_len(bel_gym *g, bel_val s, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    return bel_int(NULL, (int64_t)s.nitems);
}

bel_val bel_set_to_list(bel_gym *g, bel_val s, int line, int col) {
    (void)g;
    (void)line;
    (void)col;
    return bel_list(NULL, s.items, s.nitems);
}

bel_val bel_rt_expect_list(bel_gym *g, bel_val v, int line, int col) {
    char msg[160];
    const char *hints[2];
    (void)g;
    if (v.tag != BEL_LIST) {
        snprintf(msg, sizeof msg,
                 "comprehension source must be a List, got %s",
                 bel_type_name(v));
        hints[0] = "a comprehension is `[expr for x in xs where cond]`";
        hints[1] = "xs must be a List<T>; bind it as `let xs: List<Int> = [...]` first";
        bel_die("E_RUNTIME", line, col, msg, hints, 2);
    }
    return v;
}

bel_val bel_rt_expect_collection(bel_gym *g, bel_val v, int line, int col) {
    char msg[160];
    const char *hints[2];
    (void)g;
    if (v.tag != BEL_LIST && v.tag != BEL_MAP) {
        snprintf(msg, sizeof msg,
                 "loop source must be a List or Map, got %s",
                 bel_type_name(v));
        hints[0] = "a collection loop iterates a `List<T>` or a `Map<K, V>`";
        hints[1] = "a scoped `rows()` result is a List<Row>";
        bel_die("E_RUNTIME", line, col, msg, hints, 2);
    }
    return v;
}

int64_t bel_rt_expect_int(bel_gym *g, bel_val v, int line, int col) {
    char msg[160];
    const char *hints[1];
    (void)g;
    if (v.tag != BEL_INT) {
        snprintf(msg, sizeof msg,
                 "loop range bound must be Int, got %s", bel_type_name(v));
        hints[0] = "a counted loop's range bounds are Int expressions";
        bel_die("E_RUNTIME", line, col, msg, hints, 1);
    }
    return v.i;
}

/* Counted-loop bound semantics (IT-2), mirroring interp.evalFor exactly.
 *
 * The declared at_most(N) is an AFFORDABILITY PRE-CHECK of the loop's header
 * budget, not a deduction: if the remaining fuel is below N, the loop fails
 * with E_FUEL before it starts. It is NOT a reservation of the body's cost.
 * The loop's header ticks and the body's work charge the global fuel budget as
 * they execute, so a body can still exhaust the budget mid-loop after earlier
 * effects. at_most(N) caps trip count, not body cost (P7-013, stated
 * honestly).
 *
 * If the real trip count exceeds N the loop fails closed with
 * LoopError.bound_exceeded (E_RUNTIME, exit 4). It never truncates: silently
 * stopping at N would lose work the program named. */
int64_t bel_rt_loop_trips(bel_gym *g, int64_t lo, int64_t hi, int64_t at_most,
                          int line, int col) {
    char msg[256];
    char hint[192];
    const char *hints[3];
    int64_t trips;

    /* Half-open [lo, hi): hi <= lo is zero trips. Clamp the span so a hostile
     * pair of bounds cannot overflow the subtraction. */
    if (hi > lo) {
        uint64_t span = (uint64_t)hi - (uint64_t)lo;
        trips = span > (uint64_t)INT64_MAX ? INT64_MAX : (int64_t)span;
    } else {
        trips = 0;
    }

    if (g->steps > g->fuel || at_most > g->fuel - g->steps) {
        snprintf(msg, sizeof msg,
                 "counted loop reserves %" PRId64 " ticks but only %" PRId64
                 " remain in the fuel budget",
                 at_most, g->fuel - g->steps);
        snprintf(hint, sizeof hint,
                 "raise --fuel (currently %" PRId64 " steps) so the declared bound can be met",
                 g->fuel);
        hints[0] = hint;
        hints[1] = "or lower the loop's `at_most(N)` bound to its true trip count";
        hints[2] = "the bound is checked before the first step; body work still charges the global fuel";
        bel_die("E_FUEL", line, col, msg, hints, 3);
    }

    if (trips > at_most) {
        snprintf(msg, sizeof msg,
                 "LoopError.bound_exceeded: loop would run %" PRId64
                 " trips, exceeding at_most(%" PRId64 ")",
                 trips, at_most);
        hints[0] = "the declared bound is a safety bound; exceeding it fails closed, it never truncates";
        hints[1] = "raise `at_most(N)` to cover the real trip count";
        hints[2] = "or make the range a collection loop, whose length is the bound";
        bel_die("E_RUNTIME", line, col, msg, hints, 3);
    }

    return trips;
}

void bel_rt_loop_unbounded(bel_gym *g, int line, int col) {
    const char *hints[3];
    (void)g;
    hints[0] = "add the bound: `for i in 0..n at_most(100) { ... }`";
    hints[1] = "or iterate a collection, whose length is the bound: `for x in xs { ... }`";
    hints[2] = "or use recursion with `requires decreases(xs)` when the shape genuinely needs it";
    bel_die("E_RUNTIME", line, col,
            "a counted loop must declare `at_most(N)`; the bound is the loop's fuel",
            hints, 3);
}

/* bel_collection_call dispatches a collection method by the receiver's runtime
 * tag. This mirrors interp.callCollection exactly: same method set, same
 * immutable push/set, same E_RUNTIME wording for bounds and missing keys. */
static bel_val bel_collection_call(bel_gym *g, bel_val recv, const char *method,
                                   bel_val *args, int nargs, int line, int col) {
    char msg[256];
    char hint[256];
    const char *hints[2];
    if (recv.tag == BEL_LIST) {
        if (strcmp(method, "len") == 0 || strcmp(method, "count") == 0) {
            if (nargs != 0) {
                bel_die("E_RUNTIME", line, col, "`len` takes no arguments", NULL, 0);
            }
            return bel_list_len(g, recv, line, col);
        }
        if (strcmp(method, "push") == 0) {
            if (nargs != 1) {
                bel_die("E_RUNTIME", line, col,
                        "`push` takes exactly one argument", NULL, 0);
            }
            return bel_list_push(g, recv, args[0], line, col);
        }
        if (strcmp(method, "concat") == 0) {
            if (nargs != 1) {
                bel_die("E_RUNTIME", line, col,
                        "`concat` takes exactly one argument", NULL, 0);
            }
            return bel_list_concat(g, recv, args[0], line, col);
        }
        if (strcmp(method, "sort") == 0) {
            if (nargs != 0) {
                bel_die("E_RUNTIME", line, col, "`sort` takes no arguments", NULL, 0);
            }
            return bel_list_sort(g, recv, line, col);
        }
        if (strcmp(method, "get") == 0) {
            if (nargs != 1) {
                bel_die("E_RUNTIME", line, col,
                        "`get` takes exactly one argument", NULL, 0);
            }
            return bel_list_get(g, recv, args[0], line, col);
        }
        if (strcmp(method, "first") == 0) {
            if (nargs != 0) {
                bel_die("E_RUNTIME", line, col,
                        "`first` takes no arguments", NULL, 0);
            }
            return bel_list_first(g, recv, line, col);
        }
        if (strcmp(method, "sum") == 0) {
            if (nargs != 0) {
                bel_die("E_RUNTIME", line, col,
                        "`sum` takes no arguments", NULL, 0);
            }
            return bel_list_sum(g, recv, line, col);
        }
        if (strcmp(method, "avg") == 0 || strcmp(method, "min") == 0 ||
            strcmp(method, "max") == 0) {
            if (nargs != 0) {
                bel_die("E_RUNTIME", line, col,
                        "`avg`/`min`/`max` take no arguments", NULL, 0);
            }
            if (strcmp(method, "avg") == 0) {
                return bel_list_avg(g, recv, line, col);
            }
            if (strcmp(method, "min") == 0) {
                return bel_list_min(g, recv, line, col);
            }
            return bel_list_max(g, recv, line, col);
        }
        if (strcmp(method, "join") == 0) {
            if (nargs != 1) {
                bel_die("E_RUNTIME", line, col,
                        "`join` takes exactly one argument", NULL, 0);
            }
            return bel_list_join(g, recv, args[0], line, col);
        }
        snprintf(msg, sizeof msg,
                 "value of type List has no method `%s`", method);
        snprintf(hint, sizeof hint,
                 "available methods on `List`: avg, count, first, get, join, len, max, min, push, sum");
        hints[0] = hint;
        hints[1] = "collection methods resolve on the receiver's type";
        bel_die("E_RUNTIME", line, col, msg, hints, 2);
    }
    if (recv.tag == BEL_SET) {
        if (strcmp(method, "len") == 0) {
            if (nargs != 0) {
                bel_die("E_RUNTIME", line, col, "`len` takes no arguments", NULL, 0);
            }
            return bel_set_len(g, recv, line, col);
        }
        if (strcmp(method, "contains") == 0) {
            if (nargs != 1) {
                bel_die("E_RUNTIME", line, col,
                        "`contains` takes exactly one argument", NULL, 0);
            }
            return bel_set_contains(g, recv, args[0], line, col);
        }
        if (strcmp(method, "insert") == 0) {
            if (nargs != 1) {
                bel_die("E_RUNTIME", line, col,
                        "`insert` takes exactly one argument", NULL, 0);
            }
            return bel_set_insert(g, recv, args[0], line, col);
        }
        if (strcmp(method, "union") == 0) {
            if (nargs != 1) {
                bel_die("E_RUNTIME", line, col,
                        "`union` takes exactly one argument", NULL, 0);
            }
            return bel_set_union(g, recv, args[0], line, col);
        }
        if (strcmp(method, "to_list") == 0) {
            if (nargs != 0) {
                bel_die("E_RUNTIME", line, col,
                        "`to_list` takes no arguments", NULL, 0);
            }
            return bel_set_to_list(g, recv, line, col);
        }
        snprintf(msg, sizeof msg,
                 "value of type Set has no method `%s`", method);
        snprintf(hint, sizeof hint,
                 "available methods on `Set`: contains, insert, len, to_list");
        hints[0] = hint;
        hints[1] = "collection methods resolve on the receiver's type";
        bel_die("E_RUNTIME", line, col, msg, hints, 2);
    }
    if (recv.tag == BEL_MAP) {
        if (strcmp(method, "len") == 0) {
            if (nargs != 0) {
                bel_die("E_RUNTIME", line, col, "`len` takes no arguments", NULL, 0);
            }
            return bel_map_len(g, recv, line, col);
        }
        if (strcmp(method, "get") == 0) {
            if (nargs != 1) {
                bel_die("E_RUNTIME", line, col,
                        "`get` takes exactly one argument", NULL, 0);
            }
            return bel_map_get(g, recv, args[0], line, col);
        }
        if (strcmp(method, "contains") == 0) {
            if (nargs != 1) {
                bel_die("E_RUNTIME", line, col,
                        "`contains` takes exactly one argument", NULL, 0);
            }
            return bel_map_contains(g, recv, args[0], line, col);
        }
        if (strcmp(method, "set") == 0) {
            if (nargs != 2) {
                bel_die("E_RUNTIME", line, col,
                        "`set` takes exactly two arguments", NULL, 0);
            }
            return bel_map_set(g, recv, args[0], args[1], line, col);
        }
        if (strcmp(method, "merge") == 0) {
            if (nargs != 1) {
                bel_die("E_RUNTIME", line, col,
                        "`merge` takes exactly one argument", NULL, 0);
            }
            return bel_map_merge(g, recv, args[0], line, col);
        }
        if (strcmp(method, "keys") == 0) {
            if (nargs != 0) {
                bel_die("E_RUNTIME", line, col,
                        "`keys` takes no arguments", NULL, 0);
            }
            return bel_map_keys(g, recv, line, col);
        }
        if (strcmp(method, "values") == 0) {
            if (nargs != 0) {
                bel_die("E_RUNTIME", line, col,
                        "`values` takes no arguments", NULL, 0);
            }
            return bel_map_values(g, recv, line, col);
        }
        snprintf(msg, sizeof msg,
                 "value of type Map has no method `%s`", method);
        snprintf(hint, sizeof hint,
                 "available methods on `Map`: contains, get, keys, len, set, values");
        hints[0] = hint;
        hints[1] = "collection methods resolve on the receiver's type";
        bel_die("E_RUNTIME", line, col, msg, hints, 2);
    }
    return bel_unit(NULL);
}

/* bel_builtin_call dispatches a type-directed method by the receiver's runtime
 * tag. This mirrors interp.callBuiltin: no static type is needed, so the C
 * backend and the interpreter agree even when a value's type was Unknown at
 * check time. */
static bel_val bel_builtin_call(bel_gym *g, bel_val recv, const char *method,
                                bel_val *args, int nargs, int line, int col) {
    if (recv.tag == BEL_STRING) {
        if (strcmp(method, "len") == 0) {
            bel_builtin_arity(g, BEL_STRING, method, nargs, 0, line, col);
            return bel_str_len(g, recv, line, col);
        }
        if (strcmp(method, "prefix") == 0) {
            bel_builtin_arity(g, BEL_STRING, method, nargs, 1, line, col);
            return bel_str_prefix(g, recv, args[0], line, col);
        }
        if (strcmp(method, "suffix") == 0) {
            bel_builtin_arity(g, BEL_STRING, method, nargs, 1, line, col);
            return bel_str_suffix(g, recv, args[0], line, col);
        }
        if (strcmp(method, "contains") == 0) {
            bel_builtin_arity(g, BEL_STRING, method, nargs, 1, line, col);
            return bel_str_contains(g, recv, args[0], line, col);
        }
        if (strcmp(method, "quote") == 0) {
            bel_builtin_arity(g, BEL_STRING, method, nargs, 0, line, col);
            return bel_str_quote(g, recv, line, col);
        }
        if (strcmp(method, "split") == 0) {
            bel_builtin_arity(g, BEL_STRING, method, nargs, 1, line, col);
            return bel_str_split(g, recv, args[0], line, col);
        }
        if (strcmp(method, "trim") == 0) {
            bel_builtin_arity(g, BEL_STRING, method, nargs, 0, line, col);
            return bel_str_trim(g, recv, line, col);
        }
        if (strcmp(method, "replace") == 0) {
            bel_builtin_arity(g, BEL_STRING, method, nargs, 2, line, col);
            return bel_str_replace(g, recv, args[0], args[1], line, col);
        }
        if (strcmp(method, "starts_with") == 0) {
            bel_builtin_arity(g, BEL_STRING, method, nargs, 1, line, col);
            return bel_str_starts_with(g, recv, args[0], line, col);
        }
        if (strcmp(method, "ends_with") == 0) {
            bel_builtin_arity(g, BEL_STRING, method, nargs, 1, line, col);
            return bel_str_ends_with(g, recv, args[0], line, col);
        }
        if (strcmp(method, "upper") == 0) {
            bel_builtin_arity(g, BEL_STRING, method, nargs, 0, line, col);
            return bel_str_upper(g, recv, line, col);
        }
        if (strcmp(method, "lower") == 0) {
            bel_builtin_arity(g, BEL_STRING, method, nargs, 0, line, col);
            return bel_str_lower(g, recv, line, col);
        }
        if (strcmp(method, "html") == 0) {
            bel_builtin_arity(g, BEL_STRING, method, nargs, 0, line, col);
            return bel_str_html(g, recv, line, col);
        }
        bel_no_method(g, recv, method, line, col);
    } else if (recv.tag == BEL_INT) {
        if (strcmp(method, "to_str") == 0) {
            bel_builtin_arity(g, BEL_INT, method, nargs, 0, line, col);
            return bel_int_to_str(g, recv, line, col);
        }
        if (strcmp(method, "to_time_str") == 0) {
            bel_builtin_arity(g, BEL_INT, method, nargs, 0, line, col);
            return bel_int_to_time_str(g, recv, line, col);
        }
        bel_no_method(g, recv, method, line, col);
    }
    bel_no_method(g, recv, method, line, col);
    (void)args;
    (void)nargs;
    return bel_unit(NULL);
}

/* ------------------------------------------------------------------ */
/* Capability methods                                                  */
/* ------------------------------------------------------------------ */

#define BEL_EPOCH_MS INT64_C(1767225600000) /* 2026-01-01T00:00:00Z */

static int bel_strptr_cmp(const void *pa, const void *pb) {
    const char *a = *(const char *const *)pa;
    const char *b = *(const char *const *)pb;
    return strcmp(a, b);
}

static bel_val bel_call_fs(bel_gym *g, const char *method, bel_val *args,
                           int nargs, int line, int col) {
    char *path;
    int i;
    if (strcmp(method, "write") == 0) {
        const char *content;
        bel_want_args(g, "fs", method, nargs, 2, line, col);
        path = bel_arg_path(g, "fs", method, args, 0, line, col);
        content = bel_arg_string(g, "fs", method, args, 1, line, col);
        return bel_fs_write(g, path, content);
    }
    if (strcmp(method, "read") == 0) {
        bel_want_args(g, "fs", method, nargs, 1, line, col);
        path = bel_arg_path(g, "fs", method, args, 0, line, col);
        i = bel_fs_find(g, path);
        if (i < 0) {
            /* M22: a missing file is an expected failure value, not a crash. */
            return bel_enum(NULL, "Result", "err", 1,
                            bel_enum(NULL, "LookupError", "missing", 0, bel_unit(NULL)));
        }
        return bel_enum(NULL, "Result", "ok", 1, bel_string(NULL, g->files[i].content));
    }
    if (strcmp(method, "exists") == 0) {
        bel_want_args(g, "fs", method, nargs, 1, line, col);
        path = bel_arg_path(g, "fs", method, args, 0, line, col);
        return bel_bool(NULL, bel_fs_find(g, path) >= 0);
    }
    if (strcmp(method, "list") == 0) {
        char **keys;
        int nkeys = 0;
        bel_val out;
        bel_want_args(g, "fs", method, nargs, 1, line, col);
        path = bel_arg_path(g, "fs", method, args, 0, line, col);
        keys = bel_xcalloc((size_t)g->nfiles, sizeof *keys);
        for (i = 0; i < g->nfiles; i++) {
            if (bel_path_under(g->files[i].path, path)) {
                keys[nkeys++] = g->files[i].path;
            }
        }
        qsort(keys, (size_t)nkeys, sizeof *keys, bel_strptr_cmp);
        memset(&out, 0, sizeof out);
        out.tag = BEL_LIST;
        out.nitems = nkeys;
        out.items = bel_xcalloc((size_t)nkeys, sizeof *out.items);
        for (i = 0; i < nkeys; i++) {
            out.items[i] = bel_string(NULL, keys[i]);
        }
        free(keys);
        return out;
    }
    if (strcmp(method, "delete") == 0) {
        char msg[320];
        bel_want_args(g, "fs", method, nargs, 1, line, col);
        path = bel_arg_path(g, "fs", method, args, 0, line, col);
        i = bel_fs_find(g, path);
        if (i < 0) {
            snprintf(msg, sizeof msg, "no such file in the scratch fs: \"%s\"",
                     path);
            bel_die("E_RUNTIME", line, col, msg, NULL, 0);
        }
        free(g->files[i].path);
        free(g->files[i].content);
        memmove(&g->files[i], &g->files[i + 1],
                (size_t)(g->nfiles - i - 1) * sizeof *g->files);
        g->nfiles--;
        return bel_unit(NULL);
    }
    return bel_unit(NULL);
}

static bel_val bel_call_db(bel_gym *g, const char *method, bel_val *args,
                           int nargs, int line, int col) {
    if (strcmp(method, "row") == 0) {
        int64_t id;
        bel_want_args(g, "db", method, nargs, 1, line, col);
        id = bel_arg_int(g, "db", method, args, 0, line, col);
        if (id < 1 || id > BEL_SCRATCH_ROWS) {
            /* M22: a missing row is an expected failure value, not a crash. */
            return bel_enum(NULL, "Result", "err", 1,
                            bel_enum(NULL, "LookupError", "missing", 0, bel_unit(NULL)));
        }
        return bel_enum(NULL, "Result", "ok", 1, bel_db_row(g, id));
    }
    if (strcmp(method, "count") == 0) {
        bel_want_args(g, "db", method, nargs, 0, line, col);
        return bel_int(NULL, BEL_SCRATCH_ROWS);
    }
    if (strcmp(method, "rows") == 0) {
        bel_val out;
        int i;
        bel_want_args(g, "db", method, nargs, 0, line, col);
        memset(&out, 0, sizeof out);
        out.tag = BEL_LIST;
        out.nitems = BEL_SCRATCH_ROWS;
        out.items = bel_xcalloc((size_t)BEL_SCRATCH_ROWS, sizeof *out.items);
        for (i = 0; i < BEL_SCRATCH_ROWS; i++) {
            out.items[i] = bel_db_row(g, (int64_t)(i + 1));
        }
        return out;
    }
    return bel_unit(NULL);
}

int64_t bel_now_millis(const bel_gym *g) {
    if (g == NULL) {
        return BEL_EPOCH_MS;
    }
    return BEL_EPOCH_MS + g->clock_at * INT64_C(1000);
}

static bel_val bel_call_clock(bel_gym *g, const char *method, bel_val *args,
                              int nargs, int line, int col) {
    int64_t ms;
    bel_want_args(g, "clock", method, nargs, 0, line, col);
    ms = BEL_EPOCH_MS + g->clock_at * INT64_C(1000);
    g->clock_at++;
    if (strcmp(method, "now") == 0) {
        return bel_int(NULL, ms);
    }
    if (strcmp(method, "iso") == 0) {
        time_t sec = (time_t)(ms / 1000);
        struct tm tmv;
        struct tm *tmp = gmtime(&sec);
        char buf[64];
        if (tmp == NULL) {
            return bel_string(NULL, "1970-01-01T00:00:00Z");
        }
        tmv = *tmp;
        strftime(buf, sizeof buf, "%Y-%m-%dT%H:%M:%SZ", &tmv);
        return bel_string(NULL, buf);
    }
    (void)args;
    return bel_unit(NULL);
}

static bel_val bel_call_random(bel_gym *g, const char *method, bel_val *args,
                               int nargs, int line, int col) {
    if (strcmp(method, "next") == 0) {
        bel_want_args(g, "random", method, nargs, 0, line, col);
        return bel_int(NULL, (int64_t)(bel_uint64(g) >> 1));
    }
    if (strcmp(method, "int") == 0) {
        int64_t max;
        char msg[256];
        char hint[96];
        const char *hints[2];
        bel_want_args(g, "random", method, nargs, 1, line, col);
        max = bel_arg_int(g, "random", method, args, 0, line, col);
        if (max <= 0) {
            snprintf(msg, sizeof msg, "random.int requires a positive bound");
            snprintf(hint, sizeof hint, "got %" PRId64, max);
            hints[0] = hint;
            hints[1] = "try `random.int(100)`";
            bel_die("E_RUNTIME", line, col, msg, hints, 2);
        }
        return bel_int(NULL, (int64_t)bel_uint64n(g, (uint64_t)max));
    }
    return bel_unit(NULL);
}

static bel_val bel_call_print(bel_gym *g, const char *method, bel_val *args,
                              int nargs, int line, int col) {
    bel_want_args(g, "print", method, nargs, 1, line, col);
    bel_display(stdout, args[0]);
    if (strcmp(method, "print") == 0) {
        fputc('\n', stdout);
    }
    (void)g;
    return bel_unit(NULL);
}

static bel_val bel_call_audit(bel_gym *g, const char *method, bel_val *args,
                              int nargs, int line, int col) {
    if (strcmp(method, "record") == 0) {
        char msg[320];
        const char *hints[1];
        bel_val out;
        bel_audit *entry;
        bel_want_args(g, "audit", method, nargs, 1, line, col);
        if (args[0].tag != BEL_ATOM && args[0].tag != BEL_STRING) {
            snprintf(msg, sizeof msg,
                     "audit.record expects an Atom or String event, got %s",
                     bel_type_name(args[0]));
            hints[0] = "try `audit.record(.report_read)`";
            bel_die("E_RUNTIME", line, col, msg, hints, 1);
        }
        if (g->naudit == g->capaudit) {
            g->capaudit = g->capaudit == 0 ? 8 : g->capaudit * 2;
            g->audit = realloc(g->audit, (size_t)g->capaudit * sizeof *g->audit);
            if (g->audit == NULL) {
                fputs("belay runtime: out of memory\n", stderr);
                exit(1);
            }
        }
        entry = &g->audit[g->naudit];
        entry->seq = (int64_t)g->naudit + 1;
        entry->evtag = args[0].tag;
        entry->evs = bel_xstrdup(args[0].s == NULL ? "" : args[0].s);
        g->naudit++;
        memset(&out, 0, sizeof out);
        out.tag = BEL_AUDIT;
        out.seq = entry->seq;
        out.evtag = entry->evtag;
        out.evs = bel_xstrdup(entry->evs);
        return out;
    }
    if (strcmp(method, "count") == 0) {
        bel_want_args(g, "audit", method, nargs, 0, line, col);
        return bel_int(NULL, (int64_t)g->naudit);
    }
    if (strcmp(method, "entries") == 0) {
        bel_val out;
        int i;
        bel_want_args(g, "audit", method, nargs, 0, line, col);
        memset(&out, 0, sizeof out);
        out.tag = BEL_LIST;
        out.nitems = g->naudit;
        out.items = bel_xcalloc((size_t)g->naudit, sizeof *out.items);
        for (i = 0; i < g->naudit; i++) {
            out.items[i].tag = BEL_AUDIT;
            out.items[i].seq = g->audit[i].seq;
            out.items[i].evtag = g->audit[i].evtag;
            out.items[i].evs = bel_xstrdup(g->audit[i].evs);
        }
        return out;
    }
    return bel_unit(NULL);
}

bel_val bel_dispatch(bel_gym *g, bel_val recv, const char *method,
                     bel_val *args, int nargs, int line, int col) {
    const char *kind = recv.s == NULL ? "" : recv.s;
    char msg[320];
    char hint[256];
    const char *hints[3];

    /* Type-directed built-in methods resolve by runtime tag, exactly as
     * interp.dispatch does (M10). Collections are routed first (M15). */
    if (recv.tag == BEL_LIST || recv.tag == BEL_MAP || recv.tag == BEL_SET) {
        return bel_collection_call(g, recv, method, args, nargs, line, col);
    }
    if (recv.tag == BEL_STRING || recv.tag == BEL_INT) {
        return bel_builtin_call(g, recv, method, args, nargs, line, col);
    }
    if (recv.tag != BEL_CAP) {
        snprintf(msg, sizeof msg, "value of type %s is not callable",
                 bel_type_name(recv));
        hints[0] = "capabilities are called as `cap.method(args)`";
        hints[1] = "fields are read with `.name`, not `(...)`";
        bel_die("E_RUNTIME", line, col, msg, hints, 2);
    }
    if (strcmp(kind, "net") == 0) {
        hints[0] = "the gym profile grants fs, db, clock, random, print, and audit; net is NONE in v0";
        hints[1] = "a demo that needs the network is a demo of the wrong thing";
        hints[2] = "remove the call, or run it outside the gym";
        bel_die("E_RUNTIME", line, col, "no network in the gym", hints, 3);
    }
    if (strcmp(kind, "missing") == 0) {
        snprintf(msg, sizeof msg,
                 "capability `%s` is not part of the gym profile",
                 recv.label == NULL ? "" : recv.label);
        hints[0] = "the gym grants fs, db, clock, random, print, and audit; net is NONE";
        hints[1] = "capability method results are not modeled for this type";
        hints[2] = "remove the call, or declare the demo capability that should back it";
        bel_die("E_RUNTIME", line, col, msg, hints, 3);
    }
    if (!bel_has_method(kind, method)) {
        snprintf(msg, sizeof msg, "capability `%s` has no method `%s`", kind,
                 method);
        snprintf(hint, sizeof hint, "available methods on `%s`: %s", kind,
                 bel_kind_methods(kind));
        hints[0] = hint;
        bel_die("E_RUNTIME", line, col, msg, hints, 1);
    }
    if (strcmp(kind, "fs") == 0) {
        return bel_call_fs(g, method, args, nargs, line, col);
    }
    if (strcmp(kind, "db") == 0) {
        return bel_call_db(g, method, args, nargs, line, col);
    }
    if (strcmp(kind, "clock") == 0) {
        return bel_call_clock(g, method, args, nargs, line, col);
    }
    if (strcmp(kind, "random") == 0) {
        return bel_call_random(g, method, args, nargs, line, col);
    }
    if (strcmp(kind, "print") == 0) {
        return bel_call_print(g, method, args, nargs, line, col);
    }
    if (strcmp(kind, "audit") == 0) {
        return bel_call_audit(g, method, args, nargs, line, col);
    }
    if (strcmp(kind, "identity") == 0) {
        return bel_call_identity(g, method, args, nargs, line, col);
    }
    snprintf(msg, sizeof msg, "capability `%s` has no runtime", kind);
    bel_die("E_RUNTIME", line, col, msg, NULL, 0);
    return bel_unit(NULL);
}
