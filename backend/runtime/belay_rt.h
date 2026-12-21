/* belay_rt.h — the Belay C runtime (M5b).
 *
 * This header is the contract between generated C and the runtime that backs
 * the gym capability profile: a virtual in-memory filesystem, a splitmix64
 * ScratchDb, a logical clock, a seeded PCG random source, print, and an
 * append-only audit log. Net is NONE and reports a runtime error, matching the
 * Go gym exactly.
 *
 * The value model mirrors interp/value.go: Int, String, Atom, Bool, Unit, Row,
 * FsNode, AuditEntry, List, and a capability handle. Values are small flat
 * structs; allocation is arena-free (malloc, never freed) because a compiled
 * Belay program is a short-lived process bounded by its fuel budget.
 */
#ifndef BELAY_RT_H
#define BELAY_RT_H

#include <stdint.h>
#include <stddef.h>
#include <stdio.h>

typedef struct bel_gym bel_gym;
typedef struct bel_val bel_val;
typedef struct bel_field bel_field;
typedef struct bel_arena bel_arena;

/* C2-2: reclamation is ON by default.
 *
 * C2-1 compiled the dup/drop primitives but left the actual free disabled,
 * because the pools could still smuggle a payload across the region/RC
 * boundary (the three violations §6 in `.redteam/c2-memory-design.md`). C2-2
 * makes every store dispatch on the region tag, so a region aggregate can no
 * longer alias the RC heap and an RC aggregate can no longer hide a region
 * pointer. With that invariant true, the free path is safe to arm.
 *
 * WHY the flag survives: the no-free build is the comparison arm. Compiling the
 * runtime with `-DBEL_RC_NO_FREE` keeps the count word and the debug ledger but
 * suppresses the release, so a test can prove the two builds are byte-identical
 * (reclamation is program-invisible, design §8.3) while the sanitizer still
 * sees the release path under the default build. */
#ifndef BEL_RC_NO_FREE
#define BEL_RC_FREE 1
#endif

/* M-arc③: the C backend's arena is a real bump allocator. `id` is the debug
 * tag (monotonic, never reused); `cap`/`used` are the spatial bound; `base` is
 * the backing block and `alive` is the wholesale-free flag.
 *
 * The two rules are deliberately asymmetric:
 *   - the spatial bound (`used + n <= cap`) is checked in EVERY build;
 *   - liveness (`alive`) is checked only under BEL_REGION_DEBUG.
 * That is the D-M-8 "bounds, not promises" claim: the C allocator never trusts
 * the checker's proof for a bound. A dead arena has cap = used = 0, so even a
 * release build refuses every non-zero allocation after free_region. */
struct bel_arena {
    uint32_t id;            /* the debug tag; never reused */
    size_t cap, used;       /* the spatial bound */
    unsigned char *base;    /* the bump block */
    int alive;              /* wholesale lifetime flag */
};

typedef enum {
    BEL_UNIT = 0,
    BEL_INT,
    BEL_STRING,
    BEL_ATOM,
    BEL_BOOL,
    BEL_ROW,
    BEL_FSNODE,
    BEL_AUDIT,
    BEL_LIST,
    BEL_MAP,
    BEL_RECORD,
    BEL_ENUM,
    BEL_CAP,
    /* C-1: a Principal is an opaque handle, never a field bag. The tag exists
     * only so a principal can travel through the bel_val ABI (a parameter, a
     * return) and be rendered; the authority behind the handle is the runtime
     * table, and `i` holds the index. There is no emitted constructor. */
    BEL_PRINCIPAL,
    /* C3-3: an opaque session value. `s` is the state text (e.g. "Guest"),
     * `label` is the user id, `b` is the write/CSRF bit, and `i` is the expiry
     * (harness-clock millis; 0 = no expiry). The value never carries the cookie
     * token: the transport owns the token and resolves it server-side (D-SESS).
     * Like BEL_PRINCIPAL there is no emitted constructor; the dispatch and the
     * harness mint it. */
    BEL_SESSION,
    BEL_ARENA,
    /* NT-1: a scaled decimal. `i` holds the scaled Int (N) and `scale` holds
     * the number of fractional digits: the value is N / 10^scale. The wire
     * encoding is the scaled Int (BEL_INT's shape), so a Decimal event payload
     * binds exactly like an Int and no new wire shape is introduced. Appended
     * LAST so every pre-existing tag keeps its pinned numeric value (the
     * identity harness asserts Principal at tag 13). */
    BEL_DECIMAL,
    /* NT-2: a Decimal-endpoint interval [lo, hi]. The endpoints are two
     * same-scale Decimals stored inline (a scalar pair, never a heap aggregate).
     * Appended LAST for the same tag-preservation reason. Intervals are not
     * wire-bindable: they exist for computation, not events. */
    BEL_INTERVAL,
    /* R3b: a set is a VIEW over the map machinery — the same insertion-ordered
     * association list, with Unit values. The tag names it honestly; the ops
     * delegate to the map helpers. Appended LAST for tag stability. */
    BEL_SET
} bel_tag;

struct bel_field {
    char *name;
    bel_val *val;
};

struct bel_val {
    bel_tag tag;
    /* M-arc③: the region tag in the value header. NULL means the GC tier
     * (malloc, never freed); a non-NULL arena means every owned byte of this
     * value lives in that bump block. The region is threaded explicitly
     * through construction; it is never ambient runtime state. */
    bel_arena *region;
    int64_t i;          /* Int; Decimal scaled value */
    int b;              /* Bool */
    int scale;          /* Decimal fractional digits (N / 10^scale) */
    /* NT-2: a Decimal-endpoint interval [lo, hi], stored inline as a scalar
     * pair. Both endpoints share one scale (the checker guarantees it). */
    int64_t ivlo_n;
    int ivlo_scale;
    int64_t ivhi_n;
    int ivhi_scale;
    char *s;            /* String, Atom, capability kind */
    char *label;        /* capability label for diagnostics */
    char *path;         /* FsNode path */
    char *content;      /* FsNode content */
    bel_field *fields;  /* Row fields */
    int nfields;
    bel_val *items;     /* List items; enum payload is items[0] */
    int nitems;
    bel_val *keys;      /* Map keys, in insertion order */
    bel_val *values;    /* Map values, parallel to keys */
    int nmap;
    char *type_name;    /* Record/Enum declared type */
    char *case_name;    /* Enum case */
    int64_t seq;        /* AuditEntry sequence number */
    bel_tag evtag;      /* AuditEntry event tag (String or Atom) */
    char *evs;          /* AuditEntry event payload */
};

/* C2-1: the RC payload header.
 *
 * The counted unit is the shareable payload block — an aggregate's `fields` /
 * `items` / `keys` / `values` array, a value's `s` buffer, a `bel_val` child
 * node, or a name/type string. The header is prepended by `bel_agg_alloc` when
 * the arena is NULL (the RC tier); region allocations are bump-allocated with no
 * header and are never counted. The `rc` word lives on the BLOCK, never in the
 * `bel_val` descriptor: a descriptor is copied by value, and a copied counter
 * counts nothing (design §3.2).
 *
 * WHY the word is reserved even when the linear path never touches it: one
 * layout and one audit surface now beats an ABI fork at the first counted site
 * (design §3.4, ratified at C2-1).
 *
 * `magic` identifies a block allocated by the RC allocator. The drop/dup
 * primitives are emitted ONLY on values the analyzer proved RC-managed, so they
 * may read the header without probing; `magic` is the debug belt that catches a
 * compiler bug rather than a program bug. `bytes` makes the header-aware free
 * possible; `kind` is reserved for the C2-3 reuse policy. */
typedef struct bel_rc_hdr {
    uint32_t rc;      /* the reserved count word: maintained at dup/drop only */
    uint32_t magic;   /* BEL_RC_MAGIC: an RC-allocator block */
    uint32_t kind;    /* BEL_RC_KIND_*: payload class (reuse policy, C2-3) */
    uint32_t pad_;
    size_t bytes;     /* payload size, for the header-aware free */
} bel_rc_hdr;

#define BEL_RC_MAGIC 0xB1A7C0DEu

typedef struct {
    char *path;
    char *content;
} bel_file;

typedef struct {
    int64_t seq;
    bel_tag evtag;
    char *evs;
} bel_audit;

/* C-1: the identity surface. `bel_principal` is opaque: an index into the
 * gym's table. 0 is "no principal" (Guest). Indices start at 1 and are
 * monotonic within a process; they are never reused. This is the seL4
 * capability trick at user level: application code can hold the integer, but
 * it cannot make the table contain a row it did not earn.
 *
 * WHY the handle and not the row: a plain struct by value would make
 * E_IDENTITY_FORGE a check that can drift (any byte writer builds a principal);
 * a struct+MAC moves a key into the TCB and leaks it once. The only writer of
 * the table is the runtime, so forgery holds by representation. */
typedef struct {
    uint32_t idx;
} bel_principal;

typedef struct {
    const char *role;       /* interned role name, e.g. "Student" */
    const char *user;       /* subject id from the seed table or evidence */
    const char *school;     /* "" when the role has no school */
    uint8_t write;          /* the CSRF write bit */
    int64_t expires_at;     /* harness-clock millis; 0 = no expiry */
} bel_principal_row;

struct bel_gym {
    uint64_t seed;
    uint64_t pcg_hi, pcg_lo;
    int64_t clock_at;
    int64_t steps;
    int64_t fuel;
    int depth;
    int max_depth;
    bel_file *files;
    int nfiles;
    int capfiles;
    bel_audit *audit;
    int naudit;
    int capaudit;
    uint32_t region_next;   /* M-arc③ monotonic region id; never reused */
    bel_principal_row *principals; /* C-1 identity table */
    uint32_t nprincipals;
    uint32_t capprincipals;
    uint32_t principal_next;      /* monotonic; starts at 1 */
    int principal_exhausted;      /* latched, fail-closed */
    /* AP-2b-ii: the identity/session dispatch context. `sessions` is the
     * serve's per-process store (borrowed, set per request by the route
     * dispatch; NULL in a gym-only run). `request_token` is the opaque cookie
     * token the transport presented THIS request — runtime knowledge, never a
     * value the program can read (the anti-oracle holds); logout/principal use
     * it because a Session value is tokenless (D-SESS). `login_token` is the
     * request-scoped side channel: the exact token a `identity.login` minted,
     * read by the transport AFTER the body returns (A-S4: the kernel issues the
     * token, the transport carries it). A second mint in one request replaces
     * it (last-mint-wins). All three are cleared per request. */
    struct bel_session_store *sessions;
    const char *request_token;
    char *login_token;
    /* The compiled tier's session TTLs (millis), mirroring interp's
     * DefaultSessionTTLMillis / DefaultSessionIdleTTLMillis (12 h / 30 min).
     * The absolute cap never moves; the idle window slides on resolve. */
    int64_t session_ttl;
    int64_t session_idle_ttl;
    int64_t lineage_next;         /* monotonic; starts at 1 */
};

/* C-1 identity. `bel_rt_principal_mint` is THE ONLY WRITER: it appends a row
 * and returns its monotonic index. The entry binder and the identity
 * capability call it; application code never can, because the emitter has no
 * symbol for it and the language has no constructor.
 *
 * WHY monotonic and never reused: a wrapped or recycled index would alias a
 * new identity onto an old handle — identity forgery through arithmetic. This
 * is the same rule the region-id allocator states (runtime.c, region_next):
 * a stale handle must be rejected, never silently rebound to new authority.
 *
 * `bel_rt_principal_bind` is the compiled entry binder: it scans the constant
 * seed table for the declared role and mints (readers below are the only
 * operations application code can emit). `expires_at` is always 0 at bind. */
bel_principal bel_rt_principal_mint(bel_gym *g, const char *role, const char *user,
                                    const char *school, int write, int64_t expires_at);
bel_val bel_rt_principal_bind(bel_gym *g, const char *role, int write, int line,
                              int col);

/* CS-2: the runloop's per-event mint. It has NO tick and NO receipt because
 * interp.Gym.principalForRole is a pure value builder: the compiled tier must
 * match the interpreter's output and fuel accounting above the cut line. It
 * appends one invisible table row (so the handle validates) and boxes it as a
 * BEL_PRINCIPAL. A latched space yields the zero handle; a reader rejects it. */
bel_val bel_rt_principal_mint_event(bel_gym *g, const char *role, int write);

/* C3-3: the session-principal mint. It is the dispatch's identity path: a live
 * server-side session row (already resolved from the opaque cookie token) is
 * turned into a validated Principal handle. Like the runloop event mint it is
 * PURE — no fuel tick, no receipt — because minting from a stored row is not a
 * program-visible effect. `user` and `school` come from the row, never from
 * request data. A latched handle space yields the zero handle, which a reader
 * rejects. */
bel_val bel_rt_principal_mint_session(bel_gym *g, const char *role,
                                      const char *user, const char *school,
                                      int write, int64_t expires_at);

/* C3-3: the Session value constructor. `state` is the state text the renderer
 * prints; `user` is the subject id (label); `write` is the CSRF bit; `expires`
 * is the harness-clock expiry (0 = none). The value owns its strings in the
 * value's pool; it never carries the bearer token. */
bel_val bel_session(bel_arena *a, const char *state, const char *user, int write,
                    int64_t expires_at);

/* Readers emitted from app code. Each validates the index (bounds + row alive)
 * and fails closed with E_IDENTITY_INVALID on a bypassed handle. `live` reads
 * the recorded authority step (`now`), never a wall clock; `expires_at == 0`
 * means no expiry, matching interp/gym.go's nowMillis comparison. */
int         bel_rt_principal_live(bel_gym *g, bel_principal p, int64_t now, int line, int col);
int         bel_rt_principal_has_role(bel_gym *g, bel_principal p, const char *role, int line, int col);
const char *bel_rt_principal_role_name(bel_gym *g, bel_principal p, int line, int col);
int         bel_rt_principal_write(bel_gym *g, bel_principal p, int line, int col);
const char *bel_rt_principal_user(bel_gym *g, bel_principal p, int line, int col);
const char *bel_rt_principal_school(bel_gym *g, bel_principal p, int line, int col);

/* The 2^32-1 handle latch. Fuel makes it unreachable in a normal run; it is
 * the belt for a runtime bug, never a wraparound. */
int bel_rt_principal_exhausted(bel_gym *g);

/* The canonical mint receipt (`mint: h=… role=… user=… school=… write=… exp=…`).
 * Evidence, not a bearer credential: no secret, no token, no wall time. The
 * string is malloc'd; both renderers share this exact shape so a diff is a
 * parity break. */
char *bel_rt_principal_receipt(bel_gym *g, bel_principal p, int line, int col);

/* Lifecycle and evaluation guards. */
void bel_gym_init(bel_gym *g, int64_t seed);
/* AP-2b-ii: install session TTLs (millis) for tests/policy. Zero or negative
 * leaves the existing value; both fields default to interp's 12 h / 30 min. */
void bel_rt_gym_set_session_ttl(bel_gym *g, int64_t absolute_ms, int64_t idle_ms);

/* AP-3: the one millisecond instant the session record and freshness use,
 * BEL_EPOCH_MS + g->clock_at*1000. The interpreter's nowMillis is the same
 * shape, so `created`/`expires_at`/freshness are unit-coherent across tiers. */
int64_t bel_now_millis(const bel_gym *g);
void bel_enter(bel_gym *g, int line, int col);
void bel_leave(bel_gym *g);
void bel_tick(bel_gym *g, int line, int col);

/* Value constructors. M-arc③: every constructor takes the explicit owning
 * arena FIRST. NULL is the GC tier (malloc, never freed); a non-NULL arena
 * allocates every owned byte from that bump block and stamps the tag into the
 * value header. The region is threaded by the emitter; there is no ambient
 * current arena. */
bel_val bel_unit(bel_arena *a);
bel_val bel_int(bel_arena *a, int64_t n);
/* NT-1: a scaled decimal constructor. `n` is the scaled Int and `scale` the
 * fractional digits (value = n / 10^scale). */
bel_val bel_decimal(bel_arena *a, int64_t n, int scale);
/* NT-2: an interval constructor from two Decimal endpoints. Validates tags,
 * shared scale, and lo <= hi (a programming error is refused; v1 intervals are
 * never empty by construction). */
bel_val bel_interval(bel_gym *g, bel_val lo, bel_val hi, int line, int col);
/* NT-2: the explicit escalation. The guaranteed enclosure of the exact quotient
 * a/b at the operands' scale, half-open outward: [floor, ceil]. */
bel_val bel_wide_div(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_bool(bel_arena *a, int b);
bel_val bel_string(bel_arena *a, const char *s);
bel_val bel_atom(bel_arena *a, const char *s);
bel_val bel_cap(bel_arena *a, const char *kind, const char *label);

/* M-arc③ arena primitives. bel_arena_new validates the quota and prints the
 * interpreter's `region:` preamble line; bel_arena_alloc is the bump allocator
 * (spatial bound checked in every build, liveness under BEL_REGION_DEBUG);
 * bel_arena_free is the wholesale reset; bel_arena_copy deep-copies a value
 * INTO the arena, which is the GC-interop boundary (a region allocation is
 * never traced by the host allocator). */
bel_arena *bel_arena_new(bel_gym *g, int64_t quota, int line, int col);
bel_val bel_arena_handle(bel_arena *a);
void *bel_arena_alloc(bel_arena *a, size_t n);
bel_val bel_arena_alloc_val(bel_gym *g, bel_arena *a, int64_t sz, int line,
                            int col);
void bel_arena_free(bel_arena *a);
bel_val bel_arena_free_region(bel_gym *g, bel_arena *a, int line, int col);
bel_val bel_arena_copy(bel_arena *a, bel_val v);

/* C2-1: the Perceus memory primitives (design §3.4).
 *
 * There are exactly four operations and no collector:
 *
 *   bel_rc_dup(v)   — v gains one live owning reference. This is the ONLY place
 *                     the count word is incremented, and the analyzer emits it
 *                     only at a sharing site it could not prove linear.
 *   bel_rc_drop(v)  — v loses one owning reference; at zero the block is the
 *                     deterministic reclamation point. A region-owned value is
 *                     never touched: its death is wholesale (`bel_arena_free`).
 *   bel_rc_reuse(v) — the site-directed reuse token (design §7). It is the drop
 *                     at a site the analyzer proved is immediately followed by a
 *                     same-kind construction. At zero the block is STASHED, not
 *                     freed: the next same-kind `bel_agg_alloc` consumes it. A
 *                     shared value (count > 1) falls back to an ordinary
 *                     decrement. There is NO global free list.
 *   bel_agg_alloc   — the aggregate allocation seam, internal to runtime.c. It
 *                     consults the same-kind one-slot stash before malloc.
 *
 * FUEL NEUTRALITY (design §8.4, ratified δ.iii): none of the three emitted
 * primitives charges a tick. Fuel is a deterministic program budget, not an
 * allocation meter; if RC charged fuel the E_FUEL boundary could move between
 * tiers and the differential net would report a memory artifact as a
 * divergence.
 *
 * C2-1 is the analyzer and the emission. Reclamation itself is armed behind
 * BEL_RC_FREE, because the two-pool fixes (C2-2) are the ratified prerequisite
 * for turning on any free (design §15 δ.i). In the default build the primitives
 * maintain the count word and the debug ledger but do not release payload
 * bytes; the linear subset's release path is compiled and tested under
 * BEL_RC_FREE, and C2-2 flips the default once the pools cannot smuggle. */
bel_val bel_rc_dup(bel_val v);
bel_val bel_rc_drop(bel_val v);
bel_val bel_rc_reuse(bel_val v);

/* C2-3: the payload classes the site-directed stash distinguishes. A stash slot
 * is per class, so an items array is never handed to a fields allocation. The
 * classes follow the element type, not the aggregate tag: a list and an enum
 * payload both hold `bel_val` slots, while a map needs a keys slot and a values
 * slot. `BEL_RC_KIND_NONE` is the default for headerless/scratch payloads. */
typedef enum {
    BEL_RC_KIND_NONE = 0,
    BEL_RC_KIND_FIELDS = 1,
    BEL_RC_KIND_ITEMS = 2,
    BEL_RC_KIND_KEYS = 3,
    BEL_RC_KIND_VALUES = 4,
    BEL_RC_KIND_COUNT = 5
} bel_rc_kind;

/* C2-3 benchmark instrumentation. Compiled only under BEL_RC_STATS so the
 * production runtime keeps its four-primitive surface. The counters are plain
 * increments on the allocation path; the benchmark harness compiles both arms
 * with the flag and reports the difference as the reuse evidence. */
#ifdef BEL_RC_STATS
uint64_t bel_rc_stat_allocs(void);
uint64_t bel_rc_stat_mallocs(void);
uint64_t bel_rc_stat_reuse_hits(void);
uint64_t bel_rc_stat_stashes(void);
#endif

/* M14b user-defined values. Records carry their declared type and field table
 * (declaration order); enums carry type, case, and an optional payload. */
bel_val bel_record(bel_arena *a, const char *type, const char *const *names,
                   bel_val *vals, int n);
bel_val bel_record_with(bel_gym *g, bel_val rec, const char *const *names,
                        bel_val *vals, int n, int line, int col);
bel_val bel_enum(bel_arena *a, const char *type, const char *case_name,
                 int has_payload, bel_val payload);
/* T-2 multi-payload cases: `Reply.created(value, location)` and the named
 * spelling `Reply.created(value: v, location: "/x")` carry every payload in
 * declaration order. `items` is a caller-built array of n payload values; a
 * non-positive n lowers the payloadless shape. bel_enum is this entry with
 * n==1 (or the payloadless shape). */
bel_val bel_enum_multi(bel_arena *a, const char *type, const char *case_name,
                       int n, bel_val *items);
int bel_enum_is(bel_gym *g, bel_val v, const char *case_name, int line, int col);
bel_val bel_enum_payload(bel_gym *g, bel_val v, int line, int col);
/* One payload by index (T-2 multi-payload cases). */
bel_val bel_enum_payload_at(bel_gym *g, bel_val v, int i, int line, int col);
bel_val bel_rt_field_check(bel_gym *g, bel_val cond, const char *claim,
                           int line, int col);
bel_val bel_rt_enum_dispatch_fallthrough(bel_gym *g, int line, int col);

/* Evaluation helpers used by generated code. Every diagnostic-producing
 * helper either returns a value or terminates the process with a structured
 * JSON runtime error on stderr and exit code 4, matching `belay run`. */
bel_val bel_get_field(bel_gym *g, bel_val v, const char *name, int line, int col);

/* NET-2c-ii: the canonical JSON encoder, shared by the serve tier and the
 * emitted net lowering (one encode, one escaping discipline). Returns a
 * malloc'd NUL-terminated string the caller owns, or NULL on overflow/alloc. */
char *bel_render_json(bel_gym *g, bel_val v, size_t *out_len);
bel_val bel_dispatch(bel_gym *g, bel_val recv, const char *method,
                     bel_val *args, int nargs, int line, int col);
bel_val bel_rt_type_namespace(bel_gym *g, const char *ns, const char *method,
                              int line, int col);
bel_val bel_rt_unknown_symbol(bel_gym *g, const char *name, int line, int col);
bel_val bel_rt_unknown_call(bel_gym *g, const char *name, int line, int col);
bel_val bel_rt_not_callable(bel_gym *g, bel_val v, int line, int col);
bel_val bel_rt_not_a_callable_expr(bel_gym *g, int line, int col);
bel_val bel_rt_bad_int(bel_gym *g, const char *text, int line, int col);
bel_val bel_rt_hole(bel_gym *g, int line, int col);

/* A called foreign in the compiled tier. The sandboxed harness is a subprocess
 * protocol the C runtime does not host, so this is an HONEST PENDING LIMIT,
 * never a silent stub: the program compiles (so an unused declaration costs
 * nothing and the diff stays truthful), but a call dies loudly, naming C1-2 —
 * the subprocess harness port. Emitting a success value here would forge a
 * foreign reply; refusing at build time would hide the chain position. */
bel_val bel_rt_foreign_pending(bel_gym *g, const char *name, int line, int col);

/* C1-2: the foreign declaration table. One static bel_foreign_decl per declared
 * foreign is emitted into main.c, so a compiled program carries the same
 * declaration surface the checker audited — there is no runtime registry and no
 * name lookup that could disagree with the source.
 *
 * WHY this lives in the runtime header and not in generated code: the harness
 * body is C (runtime.c, C1-2a-ii), and generated code and the runtime must agree
 * on the exact layout, byte for byte, or the declaration the auditor read is not
 * the declaration the harness executes. That identity is the β2 identical-harness
 * contract: `belay run` and the compiled tier drive the same fields, so a foreign
 * cannot behave differently just because it was compiled.
 *
 * String fields point at string literals in the emitted translation unit and
 * live for the whole (short-lived) process. Counts are int because they bound
 * loop indices in the harness and the declaration arrays are compile-time
 * constants. timeout_ms is the resolved budget; timeout_str is the human form
 * the preamble records. trusted/enforce/net_bound are the tier decisions, not
 * promises: the harness body re-derives isolation and records what it actually
 * applied. */
typedef struct bel_foreign_decl {
    const char *name;                 /* the declared foreign name */
    const char *binary;               /* resolved executable path */
    const char *binary_sha256;        /* pinned lowercase-hex digest, or NULL */
    const char *timeout_str;          /* human form of the budget, for the preamble */
    int timeout_ms;                   /* resolved per-call budget in milliseconds */
    int trusted;                      /* declared trusted tier (audit-facing) */
    int enforce;                      /* apply OS isolation to the sandboxed tier */
    int net_bound;                    /* the declaration grants the network */
    const char *const *bounds;        /* rendered declared bounds (e.g. "net.allow .x") */
    int nbounds;
    const char *const *risks;         /* accepted risks named by the declaration */
    int nrisks;
    const char *const *env_names;     /* trusted-tier env allowlist names */
    const char *const *env_values;    /* ...and their values (never in the preamble) */
    int nenv;
    const char *const *params;        /* declared parameter names, in order */
    int nparams;
} bel_foreign_decl;

/* The compiled tier's harness entry points (C1-2). They are the stable ABI the
 * emitter targets in C1-2a-ii: the declaration tables and the third translation
 * unit land now, the bodies next. Until then each is an honest stub that dies
 * naming C1-2a-ii — returning a success value would forge a foreign reply, and
 * omitting the symbol would make the emitter's target invisible.
 *
 * bel_rt_foreign_preamble records the tier/isolation plan for one declaration
 * (WHAT the run will actually apply, not what was declared). It returns no value
 * because a preamble is a diagnostic side effect; the harness call follows it.
 * bel_rt_foreign_call is the sandboxed dispatch for a normal call.
 * bel_rt_foreign_sandbox_dispatch is the explicit sandbox path (used when the
 * declaration is trusted but the run was asked to confine it anyway). */
void bel_rt_foreign_preamble(bel_gym *g, const bel_foreign_decl *d, int line,
                             int col);
bel_val bel_rt_foreign_call(bel_gym *g, const bel_foreign_decl *d,
                            bel_val *args, int nargs, int line, int col);
bel_val bel_rt_foreign_sandbox_dispatch(bel_gym *g, const bel_foreign_decl *d,
                                        bel_val *args, int nargs, int line,
                                        int col);

/* NET-2c-i: map a go.net evidence Row to Result<Response, NetError>. */
bel_val bel_net_from_evidence(bel_gym *g, bel_val row, int line, int col);

/* The public die wrappers. Generated code and the harness entry points above
 * must raise the same structured E_* diagnostic (JSON on stderr, exit 4) that
 * every other runtime helper raises, without depending on the internal
 * bel_die's hints machinery. bel_rt_die_at keeps the call-site position the
 * harness is given; bel_rt_die is the position-free spelling. They keep the
 * identical-harness contract (β2) true across the TU boundary: one die path,
 * one diagnostic shape. */
void bel_rt_die_at(const char *code, int line, int col, const char *msg);
void bel_rt_die(const char *code, const char *msg);

/* C1-2a-ii harness primitives. The call itself is the two entry points above;
 * these are the pieces it is built from, exposed so the runtime tests can pin
 * the FIPS SHA-256 vectors, the byte-identical request builder, and the
 * response shapes directly rather than through a spawned process. */
char *bel_rt_foreign_sha256_hex(const void *data, size_t n);
char *bel_rt_foreign_sha256_file(const char *path);
char *bel_rt_foreign_request_json(const bel_foreign_decl *d, bel_val *args,
                                  int nargs, int line, int col);
bel_val bel_rt_foreign_decode_response(const char *json, const char *name,
                                       int line, int col);

/* The Landlock exec shim. The compiled binary's main MUST dispatch
 * argv[1] == "__belay-fs-sandbox" to this function BEFORE bel_gym_init; the
 * shim applies the ruleset to itself and execs argv[3] (the foreign), returning
 * only on failure (125 = ruleset could not be applied, 126 = exec failed).
 * A successful call replaces the process, exactly as interp.RunForeignSandbox. */
int bel_rt_foreign_sandbox_main(int argc, char **argv);

/* C3-4: the compiled serve confines ITSELF — the same Landlock ruleset the
 * foreign shim applies (the scratch grant RW, the running binary RX, the
 * read-only system runtime grants) with no_new_privs and
 * landlock_restrict_self. `scratch_path` is the server's writable root and
 * `binary_path` is the running executable.
 *
 * C-P2-2 scopes the scratch grant: the "." spelling — the deployment cwd —
 * means the dedicated subtree ".belay-scratch" under the cwd, created on
 * demand (0700) when absent, so the secret-bearing paths of the deployment
 * are never inside the grant. A scratch path that names a sensitive store
 * (.belay-secrets, .belay-audit, .belay-policy) or a directory that directly
 * contains one is refused (-1, loud note): Landlock rules are allow-only, so
 * refusal — not narrowing — is the honest enforcement.
 *
 * C-P2-1: `bind_port` pins the network half the interpreter pins — on
 * Landlock ABI >= 4 (kernel 6.7+) the ruleset handles BIND_TCP and grants
 * exactly the served port, so every other bind is denied by the kernel. Pass
 * the RESOLVED port (bel_rt_serve_port, the kernel-chosen one when --port 0),
 * not the requested spelling. A port of 0 (or an ABI below 4) builds the
 * FS-only ruleset: the foreign exec shim passes 0 (its network isolation is
 * `unshare -n`), and on ABI 1-3 the call still returns 0 — the FS ruleset
 * applied, the port unruled — with the interpreter's own loud degradation
 * note ("paths only ... bindable-port pin needs ABI 4"). No CONNECT_TCP:
 * egress stays the shared residual both tiers leave unpinned.
 *
 * The pinned startup order is gym init -> bind the listener -> this call ->
 * first accept. Binding first is what makes the resolved port known, so the
 * net rule can be scoped to exactly the served port (the listener socket
 * itself already exists), and confining before accept means the ruleset is
 * fixed before any request byte is parsed. Returns 0 when applied, when
 * Landlock is unavailable (degraded, noted), or on ABI 1-3 with a port
 * requested (FS-only, noted); and -1 when a capable kernel refuses. The
 * caller must treat -1 as fatal: never serve while claiming confinement. */
int bel_rt_self_confine(const char *scratch_path, const char *binary_path,
                        int bind_port);

/* The note or failure text from the last bel_rt_self_confine call. Empty after
 * a clean application; a degradation note when Landlock is unavailable; the
 * failure reason when the call returned -1. */
const char *bel_rt_self_confine_note(void);

bel_val bel_rt_arity(bel_gym *g, const char *fn, int want, int got,
                     int line, int col);
bel_val bel_rt_when_fallthrough(bel_gym *g, int line, int col);
bel_val bel_rt_dispatch_fallthrough(bel_gym *g, int line, int col);
bel_val bel_rt_condition_verb(bel_gym *g, const char *name, int line, int col);

/* Body operators (M7.2). Arithmetic is 64-bit and wraps in two's complement
 * (computed through uint64_t so C signed-overflow UB never applies); operands
 * are already evaluated by generated code, so every helper is strict. A
 * mistyped operand is the same structured E_RUNTIME diagnostic as `belay run`.
 * The operator semantics are shared verbatim with interp.evalBin. */
bel_val bel_add(bel_gym *g, bel_val a, bel_val b, int line, int col);
/* EG-3 scalar min/max: total, pure, allocation-free selectors over the
 * runtime-pinned Ordered `<` (Int and String byte order). The result is one of
 * the argument values (no new allocation); an unsupported pair is a loud
 * E_RUNTIME, never a silent pick. */
bel_val bel_rt_min(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_rt_max(bel_gym *g, bel_val a, bel_val b, int line, int col);

bel_val bel_sub(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_mul(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_div(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_rem(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_neg(bel_gym *g, bel_val a, int line, int col);
bel_val bel_rt_div_zero(bel_gym *g, int line, int col);
bel_val bel_eq(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_ne(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_lt(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_le(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_not(bel_gym *g, bel_val a, int line, int col);
bel_val bel_and(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_or(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_implies(bel_gym *g, bel_val a, bel_val b, int line, int col);
int bel_cond(bel_gym *g, bel_val v, int line, int col);

/* NT-1: the named scale conversion. Rescales a Decimal to `target` fractional
 * digits with half-up (away-from-zero) rounding, matching interp.convertDecimal
 * exactly. The only Decimal method; there is no implicit widening. */
bel_val bel_decimal_to_scale(bel_gym *g, bel_val recv, bel_val target, int line,
                             int col);

/* Strings (M10). A Belay string is a UTF-8 byte sequence: concatenation and
 * the type-directed String methods are byte-level, `len` is byte length, and
 * prefix/suffix clamp (n <= 0 is "", n >= len is the whole string). The
 * interpreter implements exactly these rules; the differential suite pins
 * byte-identical output. */
bel_val bel_concat(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_str_len(bel_gym *g, bel_val s, int line, int col);
bel_val bel_str_prefix(bel_gym *g, bel_val s, bel_val n, int line, int col);
bel_val bel_str_suffix(bel_gym *g, bel_val s, bel_val n, int line, int col);
bel_val bel_str_contains(bel_gym *g, bel_val s, bel_val sub, int line, int col);
bel_val bel_str_quote(bel_gym *g, bel_val s, int line, int col);
bel_val bel_str_split(bel_gym *g, bel_val s, bel_val sep, int line, int col);
bel_val bel_str_trim(bel_gym *g, bel_val s, int line, int col);
bel_val bel_str_replace(bel_gym *g, bel_val s, bel_val from, bel_val to,
                        int line, int col);
bel_val bel_str_starts_with(bel_gym *g, bel_val s, bel_val p, int line,
                            int col);
bel_val bel_str_ends_with(bel_gym *g, bel_val s, bel_val p, int line, int col);
bel_val bel_str_upper(bel_gym *g, bel_val s, int line, int col);
bel_val bel_str_lower(bel_gym *g, bel_val s, int line, int col);
/* The htmx escape verb (htmx-door chain increment 3): the five metacharacters
 * entity-escaped in one pass, byte-identical to interp.htmlEscape. The taint
 * discharge is static (construct/taint.go), so both the receiver and the
 * result are plain strings. */
bel_val bel_str_html(bel_gym *g, bel_val s, int line, int col);
bel_val bel_list_join(bel_gym *g, bel_val list, bel_val sep, int line, int col);
bel_val bel_interp(bel_gym *g, bel_val v, int line, int col);
bel_val bel_int_to_str(bel_gym *g, bel_val n, int line, int col);
bel_val bel_int_to_time_str(bel_gym *g, bel_val n, int line, int col);

/* Collections (M15). Lists are ordered sequences; maps are insertion-ordered
 * (parallel key/value arrays), so `keys()`/`values()` and rendering agree with
 * the interpreter without a hash order. `push` and `set` are immutable: they
 * return a new collection. malloc-never-free applies as everywhere. */
bel_val bel_list(bel_arena *a, bel_val *items, int n);
bel_val bel_list_empty(bel_arena *a);
bel_val bel_list_append(bel_gym *g, bel_val list, bel_val v, int line, int col);
bel_val bel_list_concat(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_list_sort(bel_gym *g, bel_val list, int line, int col);
bel_val bel_map(bel_arena *a, bel_val *keys, bel_val *values, int n);
bel_val bel_list_len(bel_gym *g, bel_val v, int line, int col);
bel_val bel_list_push(bel_gym *g, bel_val v, bel_val x, int line, int col);
bel_val bel_list_get(bel_gym *g, bel_val v, bel_val i, int line, int col);
bel_val bel_list_first(bel_gym *g, bel_val v, int line, int col);
bel_val bel_list_sum(bel_gym *g, bel_val v, int line, int col);
/* IT-3: the reduction family beside sum. avg/min/max return
 * Result<Int, LookupError>: an empty list is err(LookupError.empty), never a
 * sentinel. avg is truncating integer division pinned to Go's `/`. */
bel_val bel_list_avg(bel_gym *g, bel_val v, int line, int col);
bel_val bel_list_min(bel_gym *g, bel_val v, int line, int col);
bel_val bel_list_max(bel_gym *g, bel_val v, int line, int col);
bel_val bel_map_get(bel_gym *g, bel_val m, bel_val k, int line, int col);
bel_val bel_set(bel_gym *g, int line, int col);
bel_val bel_set_from_list(bel_gym *g, bel_val list, int line, int col);
bel_val bel_set_contains(bel_gym *g, bel_val s, bel_val e, int line, int col);
bel_val bel_set_insert(bel_gym *g, bel_val s, bel_val e, int line, int col);
bel_val bel_set_union(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_set_len(bel_gym *g, bel_val s, int line, int col);
bel_val bel_set_to_list(bel_gym *g, bel_val s, int line, int col);
bel_val bel_map_contains(bel_gym *g, bel_val m, bel_val k, int line, int col);
bel_val bel_map_set(bel_gym *g, bel_val m, bel_val k, bel_val v, int line, int col);
bel_val bel_map_merge(bel_gym *g, bel_val a, bel_val b, int line, int col);
bel_val bel_map_len(bel_gym *g, bel_val m, int line, int col);
bel_val bel_map_keys(bel_gym *g, bel_val m, int line, int col);
bel_val bel_map_values(bel_gym *g, bel_val m, int line, int col);
bel_val bel_rt_expect_list(bel_gym *g, bel_val v, int line, int col);
/* Loop-source guards (IT-1): a collection loop iterates a List or Map, and a
 * counted loop's range bounds are Int. Both fail closed with the same
 * E_RUNTIME diagnostic as the interpreter. */
bel_val bel_rt_expect_collection(bel_gym *g, bel_val v, int line, int col);
int64_t bel_rt_expect_int(bel_gym *g, bel_val v, int line, int col);

/* Counted-loop bound semantics (IT-2). bel_rt_loop_trips reserves the declared
 * at_most(N) ticks before the first body step (E_FUEL) and fails closed with
 * LoopError.bound_exceeded (E_RUNTIME) when the real trip count exceeds N. It
 * never truncates, and it returns the clamped trip count the loop must run.
 * bel_rt_loop_unbounded refuses a counted loop with no at_most(N): the same
 * hard error the checker reports, kept fail-closed for an unchecked program. */
int64_t bel_rt_loop_trips(bel_gym *g, int64_t lo, int64_t hi, int64_t at_most,
                          int line, int col);
void bel_rt_loop_unbounded(bel_gym *g, int line, int col);

/* ------------------------------------------------------------------ */
/* CS-1: the compiled scheduler substrate (IT-5 §3/§5/§11)             */
/* ------------------------------------------------------------------ */
/* The runloop's C port, part 1. This is the scheduler *substrate*, not the
 * runloop lowering: a task table with owner-loop tags, the live inbox, the
 * bounded settle, and the per-handler fuel seam. CS-2 emits the derived
 * dispatch over this surface; CS-3 adds the compiled serve harness. Until then
 * nothing in the emitter names these symbols, so a program without runloops
 * compiles exactly as before.
 *
 * The model mirrors interp/sched.go and interp/loopinbox.go clause for clause:
 *
 *   - A TASK IS NAMED, NOT CAPTURED. Belay has no function values and no
 *     closures, so a task is a C function pointer (the emitted named fn) plus
 *     an opaque context the emitter owns. spawn appends the task and returns;
 *     the body starts at the next step (spawn does not preempt).
 *   - THE OWNER TAG IS SCHEDULING METADATA. Every task records the loop whose
 *     handler (transitively) spawned it, or nil for a main/top-level spawn. The
 *     tag is copied on spawn, never rendered to the program, and is what the
 *     drain's join reads. It is the interp/sched.go taskState.owner port.
 *   - THE PICK IS FIFO. The interpreter's seeded pick is its one model choice
 *     (M28a); the compiled tier has one deterministic order and says so:
 *     ready tasks run in creation order. There is no PRNG in the scheduler, so
 *     replay needs no pick trace on this tier.
 *   - FUEL IS THE GYM'S. A body receives the bel_gym and charges bel_tick like
 *     any other emitted code; the per-handler reset is a separate seam
 *     (bel_rt_sched_fuel_begin/end) that CS-2 wraps around each dispatch,
 *     exactly as interp.runloopHandleEvent snapshots fuel/steps.
 *   - THE SETTLE IS BOUNDED AND NEVER HANGS. Pump ready tasks until the loop's
 *     children are terminal; an exhausted budget or an empty ready queue with
 *     live children is E_DEADLOCK (exit 4), the same deterministic failure the
 *     interpreter's pumpUntilBudget raises.
 *
 * SINGLE-THREADED, DELIBERATELY. C2 §10 rules that RC is single-threaded and
 * that threads/atomics belong to the concurrency arc; CS-1 does not add a
 * thread. The inbox's "blocking" pop is therefore a *scheduler* operation
 * (IT-5 §3.2: "block on receive (a scheduler operation, not a busy loop)"):
 * it pumps ready tasks and fails closed if nothing can ever produce. A real
 * OS-blocking wait belongs to the compiled serve harness (CS-3), not here. */

/* bel_loop_id is the scheduler-level identity of a runloop instance: its name,
 * which is also its partition key. A loop declares at most one instance and
 * nested loops are refused, so the name identifies the owner. NULL means
 * main/top-level. The struct is copied by spawn so a later mutation of the
 * caller's value cannot retag an attributed task (interp/sched.go does the
 * same). */
typedef struct bel_loop_id {
    const char *name;
} bel_loop_id;

typedef struct bel_sched bel_sched;
typedef struct bel_inbox bel_inbox;

/* A task body's outcome. DONE is the ordinary return; PARKED is a rendezvous
 * the task cannot satisfy yet (it stays RUNNING and leaves the ready queue);
 * FAILED is a value-level crash (terminal CRASHED). Run-wide guards (E_FUEL,
 * E_DEADLOCK) never travel through FAILED: they die through bel_rt_die, the
 * same fail-closed path as every other runtime guard. */
typedef enum {
    BEL_TASK_DONE = 0,
    BEL_TASK_PARKED = 1,
    BEL_TASK_FAILED = 2
} bel_task_result;

typedef enum {
    BEL_TASK_RUNNING = 0,
    BEL_TASK_OK = 1,
    BEL_TASK_CRASHED = 2
} bel_task_status;

typedef bel_task_result (*bel_task_body)(bel_gym *g, bel_sched *s, void *ctx);

/* The dynamic owner-loop tag and the fuel snapshot are opaque marks: the
 * caller holds one on the C stack, the runtime fills it, and the restore call
 * puts the saved value back. This is withLoop's save/restore in C form. */
typedef struct bel_loop_mark {
    int has_loop;
    bel_loop_id loop;
} bel_loop_mark;

typedef struct bel_fuel_mark {
    int64_t fuel;
    int64_t steps;
} bel_fuel_mark;

/* Scheduler lifecycle. The scheduler borrows the gym (it does not own it), so
 * the harness initializes the gym first and keeps it alive for the scheduler's
 * lifetime. bel_rt_sched_free releases the task table and ready queue; task
 * contexts are caller-owned and are not freed. */
bel_sched *bel_rt_sched_new(bel_gym *g);
void bel_rt_sched_free(bel_sched *s);

/* spawn appends one task and returns its 1-based id (ids are stable for the
 * scheduler's lifetime; there is no reuse). The tag comes from the dynamic
 * owner (bel_rt_sched_with_loop) or from an explicit owner. body must be
 * non-NULL. */
int64_t bel_rt_sched_spawn(bel_sched *s, const char *name, bel_task_body body,
                           void *ctx, int line, int col);
int64_t bel_rt_sched_spawn_owned(bel_sched *s, const bel_loop_id *owner,
                                 const char *name, bel_task_body body,
                                 void *ctx, int line, int col);

/* The dynamic owner tag. with_loop installs loop (NULL clears the tag) and
 * saves the previous tag in mark; restore_loop puts it back. The loop runtime
 * wraps a handler dispatch in with/restore so every task the handler spawns —
 * and every task those spawn, transitively — carries the tag. */
void bel_rt_sched_with_loop(bel_sched *s, const bel_loop_id *loop,
                            bel_loop_mark *mark);
void bel_rt_sched_restore_loop(bel_sched *s, const bel_loop_mark *mark);

/* step runs one ready task in FIFO creation order and returns its id, or 0
 * when nothing is ready. This is the pump's unit. */
int64_t bel_rt_sched_step(bel_sched *s);

/* Diagnostics. task_owner returns 1 and fills *out when the task is tagged;
 * 0 for main/top-level or an unknown id. task_status returns the
 * bel_task_status value, or -1 for an unknown id. */
int bel_rt_sched_task_owner(bel_sched *s, int64_t id, bel_loop_id *out);
int bel_rt_sched_task_status(bel_sched *s, int64_t id);

/* The loop's child closure, in creation order. children_of writes up to cap
 * ids and returns the TOTAL child count, so a caller sizes a buffer with
 * ids == NULL, cap == 0. children_settled is the drain's done-predicate: every
 * child of loop has reached OK or CRASHED. A NULL loop names no one (count 0,
 * settled true). */
int bel_rt_sched_children_count(bel_sched *s, const bel_loop_id *loop);
int bel_rt_sched_children_of(bel_sched *s, const bel_loop_id *loop,
                             int64_t *ids, int cap);
int bel_rt_sched_children_settled(bel_sched *s, const bel_loop_id *loop);

/* The settle: pump ready tasks until the loop's children are terminal
 * (IT-5 §3.2 step 3; interp.settleChildren). budget bounds the number of
 * scheduled tasks; a non-positive budget is unbounded, mirroring
 * pumpUntilBudget. Exhaustion and an empty ready queue with live children are
 * E_DEADLOCK at line:col, never a hang. Returns 0 when settled. */
int bel_rt_sched_settle(bel_sched *s, const bel_loop_id *loop, int budget,
                        int line, int col);

/* The per-handler fuel discipline (IT-5 §11). fuel_begin snapshots the gym's
 * fuel and steps and zeroes steps (keeping the configured budget); fuel_end
 * restores both and returns the steps the handler used. CS-2 wraps each
 * handler dispatch in these two calls. A handler that exhausts the budget dies
 * E_FUEL inside bel_tick, so fuel_end is never reached on that path. */
void bel_rt_sched_fuel_begin(bel_sched *s, bel_fuel_mark *mark);
int64_t bel_rt_sched_fuel_end(bel_sched *s, const bel_fuel_mark *mark);

/* The inbox — the LoopInbox port, the serve seam. It is a bounded FIFO whose
 * capacity is the runloop's declared capacity; the program never sees it. The
 * harness's stream reader is the only producer in serve (the LoopHandle send
 * path is CS-2). push is non-blocking and reports admitted / full / stopped.
 * close is Shutdown: it refuses all later pushes and leaves the already-
 * admitted events for the bounded drain (the drain's primitive is
 * bel_inbox_pop_ready). A popped event whose variant is the reserved
 * "Shutdown" also stops admission, matching interp/loopinbox.go. */
typedef enum {
    BEL_ADMITTED = 0,
    BEL_INBOX_FULL = 1,
    BEL_INBOX_STOPPED = 2
} bel_admission;

typedef struct bel_loop_event {
    const char *variant; /* the message variant; "Shutdown" is reserved */
    void *payload;       /* opaque; owned by the harness/lowering */
} bel_loop_event;

typedef enum {
    BEL_POP_EVENT = 0,
    BEL_POP_CLOSED = 1,
    BEL_POP_EMPTY = 2
} bel_pop_status;

bel_inbox *bel_inbox_new(int capacity);
void bel_inbox_free(bel_inbox *b);
bel_admission bel_inbox_push(bel_inbox *b, bel_loop_event ev);

/* The polled pop: EVENT, CLOSED (closed, even if events remain — the drain
 * uses pop_ready), or EMPTY (open and empty: the would-block point). */
bel_pop_status bel_inbox_pop(bel_inbox *b, bel_loop_event *out);

/* The drain's non-blocking pop. It serves events even after close, so a
 * Shutdown never drops admitted work; empty (open or closed) reports a
 * non-event status. */
bel_pop_status bel_inbox_pop_ready(bel_inbox *b, bel_loop_event *out);

void bel_inbox_close(bel_inbox *b);
int bel_inbox_closed(const bel_inbox *b);
int bel_inbox_stopped(const bel_inbox *b);
int bel_inbox_len(const bel_inbox *b);
int bel_inbox_capacity(const bel_inbox *b);

/* The blocking-or-polled pop. The polled form is bel_inbox_pop. The blocking
 * form is a scheduler operation, not a busy loop (IT-5 §3.2): while the inbox
 * is open and empty it runs one ready task; if no task is ready and no event
 * arrived, no future event can be produced from inside the program, so it is
 * the deterministic E_DEADLOCK at line:col (exit 4). */
bel_pop_status bel_inbox_pop_blocking(bel_sched *s, bel_inbox *b,
                                      bel_loop_event *out, int line, int col);

/* ------------------------------------------------------------------ */
/* CS-2: the runloop runtime layer (IT-5 §3/§4/§11)                    */
/* ------------------------------------------------------------------ */
/* The lowering (CS-2-ii) derives one bel_runloop_spec from a declaration and
 * one arm function per inbox variant; this layer runs it. The semantics are a
 * clause-for-clause port of interp.RunLoop / runloopHandleEvent:
 *
 *   - init is invoked once through the normal fn path. The runner charges the
 *     call-entry tick (interp.invoke ticks at entry) before the init wrapper,
 *     which then ticks its own body exactly like any emitted fn.
 *   - each event: snapshot/zero fuel (option B), charge the call-entry tick,
 *     mint the per-event Principal when the arm names a role, dispatch, restore
 *     fuel, capture the used delta, then fold the Result. Rejections (err)
 *     leave the state untouched and the loop continues.
 *   - Shutdown is the reserved harness marker: events queued behind it are
 *     drained FIFO up to `drain`, and one beyond is E_DRAIN_EXCEEDED naming the
 *     loop. The children settle bounded by `capacity`.
 *   - the outcome is BUFFERED, because renderRunloopOutcome prints the header,
 *     events, drain and settle counts only after handler effects have run. The
 *     runner prints at the end for byte parity with the interpreter.
 *
 * WHY the arm carries the role and not a value: the role is compile-time
 * metadata from the handler's leading Principal annotation, so it lives in the
 * dispatch table. The runner mints with bel_rt_principal_mint_event (pure) and,
 * when the role is non-NULL, PREPENDS the principal to the arm's payload array.
 * The emitted arm therefore treats payloads[0] as the leading Principal and
 * state separately, exactly interp.runloopHandleEvent's arg order. */

/* One arm call. `payloads` are the typed event payloads in declaration order;
 * when the dispatch entry names a principal role the runtime prepends the
 * minted principal, so payloads[0] is that Principal and np includes it. The
 * arm's own body must not charge the call-entry tick: the runner does. */
typedef bel_val (*bel_loop_arm_fn)(bel_gym *g, bel_val state, bel_val *payloads,
                                   int np, int line, int col);
/* The init wrapper. It receives the loop's provenance position; the runner
 * charges the call-entry tick before invoking it. */
typedef bel_val (*bel_loop_init_fn)(bel_gym *g, int line, int col);

/* The invariant wrapper. It is the declared `invariant fn` as the emitted fn
 * (an ordinary fn taking the folded state and returning Bool). The runner calls
 * it after every `ok` fold, outside the per-event fuel window: the interpreter's
 * runloopStep evaluates the same fn through interp.invoke after the handler
 * returns, so the emitted fn's own bel_enter is the one call-entry tick and the
 * runner adds none. NULL when the loop declares no invariant. */
typedef bel_val (*bel_loop_invariant_fn)(bel_gym *g, bel_val state, int line,
                                         int col);

/* The ensures wrapper (TP-3). It is the declared `ensures` law compiled into
 * the static replay's calling shape: it binds the law's single state
 * quantifier to the final folded state and returns Bool. `bel_rt_loop_run`
 * calls it once after the baked trace and before rendering; a false verdict
 * stops the process with E_PIN_ENSURES. The live host never calls it: serve
 * never loads a pin, so a served loop pays nothing for a gym artifact. NULL
 * when the loop declares no ensures. */
typedef bel_val (*bel_loop_ensures_fn)(bel_gym *g, bel_val state, int line,
                                       int col);

/* C3-4: the per-arm payload DESCRIPTORS. The static trace binds payloads at
 * compile time (the emitter knows every type), but the live serve path reads
 * JSON lines at run time and must bind them generically. Rather than teach the
 * generated C a second binder, the dispatch table carries the type shape of
 * each arm: one descriptor per declared payload, in declaration order, with the
 * JSON field name. `elem` is non-NULL only for BEL_PAYLOAD_LIST and describes
 * the element type (nested lists are a chain of descriptors). Tainted<T> is
 * static-only at run time, so the emitter unwraps it and no TAINTED kind
 * exists: the descriptor is exactly the runtime shape. */
typedef enum {
    BEL_PAYLOAD_INT = 0,
    BEL_PAYLOAD_STRING = 1,
    BEL_PAYLOAD_BOOL = 2,
    BEL_PAYLOAD_TIME = 3,
    BEL_PAYLOAD_LIST = 4
} bel_payload_kind;

typedef struct bel_loop_payload_desc {
    bel_payload_kind kind;            /* the runtime shape to bind */
    const char *name;                 /* JSON field name; NULL for list elems */
    const struct bel_loop_payload_desc *elem; /* LIST element, else NULL */
} bel_loop_payload_desc;

typedef struct bel_loop_dispatch_entry {
    const char *variant;        /* the bare inbox variant, e.g. "Placed" */
    const char *principal_role; /* role to mint, or NULL when the handler takes
                                 * no leading Principal */
    bel_loop_arm_fn arm_fn;     /* the emitted handler wrapper */
    const bel_loop_payload_desc *payloads; /* declaration-order descriptors, or
                                            * NULL when the arm takes none */
    int npayloads;              /* the descriptor count (payloads may be NULL
                                 * only when this is 0) */
} bel_loop_dispatch_entry;

/* One event in the input trace. Payloads are already typed Values: the
 * lowering binds them (the compiled analogue of bindEventPayload), so this
 * layer never parses JSON. A Shutdown trace entry carries no payloads. */
typedef struct bel_loop_trace_event {
    const char *variant;
    bel_val *payloads;
    int np;
} bel_loop_trace_event;

/* The derivation the emitter hands the runner. `name` is the compile-time
 * partition key AND the name E_DRAIN_EXCEEDED reports; `drain`/`capacity` are
 * the declared at_most bounds; `line`/`col` are the declaration's provenance. */
typedef struct bel_runloop_spec {
    const char *name;
    bel_loop_init_fn init;
    const bel_loop_dispatch_entry *arms;
    int narms;
    int capacity;
    int drain;
    int line, col;
    /* The declared invariant wrapper, or NULL when the loop declares none.
     * Trailing so positional initializers that predate it still compile (the
     * zero fill covers it). The runner calls it after every `ok` fold and stops
     * the run on a false verdict. */
    bel_loop_invariant_fn invariant;
    /* TP-3: the compiled ensures wrapper and the law name it reports, or
     * NULL/NULL when the loop declares no ensures. Trailing so positional
     * initializers that predate the field still compile (zero fill covers it).
     * The static replay evaluates it once over the final state; the live host
     * never does (serve never loads a pin). */
    bel_loop_ensures_fn ensures;
    const char *ensures_law;
} bel_runloop_spec;

/* One handled event's accounting, exactly interp.LoopEvent: the variant, the
 * fold outcome, the handler's fresh-budget usage, and the role the dispatch
 * minted (NULL/"" when the handler has no leading Principal). */
typedef struct bel_loop_event_record {
    const char *variant;
    int ok;
    int64_t fuel;
    const char *principal_role;
} bel_loop_event_record;

/* The run's outcome, exactly interp.LoopOutcome. `events` is malloc'd in
 * creation order; the process is short-lived, matching the runtime's arena
 * ethos. */
typedef struct bel_loop_outcome {
    bel_loop_event_record *events;
    int nevents;
    int drained;
    int settled;
    /* The fold's final state, exactly interp.LoopOutcome.State; both printers
     * render it through bel_render_value. */
    bel_val state;
} bel_loop_outcome;

/* Fold one handler Result. Returns 1 and copies items[0] into *state for
 * Result.ok; 0 for Result.err (state unchanged); anything else is the
 * checker-guaranteed internal E_RUNTIME, never a silent fold. */
int bel_rt_loop_fold_result(bel_gym *g, bel_val res, bel_val *state, int line,
                            int col);

/* Run one loop over a static trace (the gym fold). Creates its own scheduler,
 * installs the loop's owner tag, pushes the trace, dispatches through the arms,
 * takes the bounded drain and settle, then prints the outcome to `out` (NULL
 * means stdout) IN THE INTERPRETER'S ORDER: handler effects first, then
 * `runloop:`/`event:` lines/`drained:`/`settled:`/`state:`. Returns the
 * buffered outcome for the caller (and tests). */
bel_loop_outcome bel_rt_loop_run(bel_gym *g, const bel_runloop_spec *spec,
                                 const bel_loop_trace_event *events, int nevents,
                                 FILE *out);

/* ------------------------------------------------------------------ */
/* C3-4: the live loop host (the serve substrate)                      */
/* ------------------------------------------------------------------ */
/* A host is one long-lived loop: it owns its scheduler, its live inbox, and the
 * folded state, initialized ONCE from the spec (the init runs at new, exactly
 * bel_rt_loop_run's init). The serve tick feeds it; the host pumps. There is no
 * second init and no re-entry: a host handles many events over the listener's
 * lifetime.
 *
 * Backpressure never drops. The inbox is bounded by the loop's declared
 * capacity, so feed pumps already-admitted events when it finds the inbox FULL
 * and retries the push. That pump is single-threaded and safe: the same caller
 * owns the scheduler, so the only work it can do is the program's own. A feed
 * whose variant is the reserved "Shutdown" is admitted like any event; when it
 * leaves the FIFO it stops admission and the pump takes the bounded drain.
 * bel_rt_loop_host_shutdown is the process-stop seam: it closes the inbox the
 * way the interpreter's harness does, leaving admitted events for the drain.
 *
 * pump_live dispatches ahead-of-Shutdown events. Only after a Shutdown marker
 * (or a close) does it take the bounded drain, the settle, and the outcome
 * render — byte-identical to bel_rt_loop_run. It returns 1 once the loop has
 * completed (and rendered), 0 while it is still live. A later call is
 * idempotent: the outcome is rendered once and the loop stays done. */
typedef struct bel_loop_host bel_loop_host;

bel_loop_host *bel_rt_loop_host_new(bel_gym *g, const bel_runloop_spec *spec);
void bel_rt_loop_host_free(bel_loop_host *h);

/* Admit one event. The host COPIES the payloads (a bel_val is a value), so the
 * caller's array may die when feed returns. Returns ADMITTED, or STOPPED when
 * the loop has shut down (the caller logs/skips, matching the stream reader).
 * FULL is never returned: feed pumps to make room, then retries. */
bel_admission bel_rt_loop_host_feed(bel_loop_host *h, const char *variant,
                                    const bel_val *payloads, int np);

/* Run the loop forward as far as the queued events allow. Returns 1 when the
 * loop is done (Shutdown or close was observed and the drain/settle/render
 * completed), 0 while live. `out` NULL means stdout at render time. */
int bel_rt_loop_host_pump_live(bel_loop_host *h, FILE *out);

/* The process-stop seam: mark Shutdown by closing the inbox. Idempotent. */
void bel_rt_loop_host_shutdown(bel_loop_host *h);

int bel_rt_loop_host_done(const bel_loop_host *h);
bel_val bel_rt_loop_host_state(const bel_loop_host *h);

/* ------------------------------------------------------------------ */
/* C3-4: the generic JSON event binder                                */
/* ------------------------------------------------------------------ */
/* Bind one --loop-events line into a typed event, using the arm's descriptors.
 * The line shape is the run door's: {"variant": "...", "fields": {...}}.
 * Int/String/Bool/Time bind directly; List binds elementwise through its
 * descriptor chain. This is NON-FATAL by contract: a malformed line, a missing
 * field, or a wrong shape returns -1 and writes a human message retrievable
 * from bel_rt_json_bind_last_error. The caller logs the message and skips the
 * line, exactly the Go reader's "line N: ... (line skipped)" discipline. On
 * success (0), out_event owns a malloc'd variant string and payload array:
 * release both with bel_rt_json_bind_event_free. */
int bel_rt_json_bind_loop_event(const bel_loop_payload_desc *descs, int ndescs,
                                const char *line_json,
                                bel_loop_trace_event *out_event);

/* C3-4d: bind one stream line against a whole loop SPEC. The compiled combined
 * main knows the spec (the emitted dispatch table), not which arm a line names,
 * so it cannot hand the binder one descriptor array. This looks the arm up by
 * the line's `variant`, handles the reserved `Shutdown` marker (no arm, no
 * payloads), and delegates to bel_rt_json_bind_loop_event with that arm's
 * descriptors. An unknown variant is a normal non-fatal error: -1 with the
 * message in bel_rt_json_bind_last_error, exactly the stream reader's contract. */
int bel_rt_json_bind_loop_event_spec(const bel_runloop_spec *spec,
                                     const char *line_json,
                                     bel_loop_trace_event *out_event);
void bel_rt_json_bind_event_free(bel_loop_trace_event *event);
const char *bel_rt_json_bind_last_error(void);

/* ------------------------------------------------------------------ */
/* C3-3: the opaque session store (D-SESS)                             */
/* ------------------------------------------------------------------ */
/* Sessions are an opaque random bearer token backed by a server-side,
 * per-process revocation table. The table stores the BLAKE2b-256 DIGEST of the
 * token, never the token itself: a memory disclosure of the table does not
 * yield a usable credential. The token is minted from OS entropy
 * (`getrandom(2)`, falling back to `/dev/urandom`), and the vendored Monocypher
 * provides the hash and the constant-time compare. The γ split is explicit:
 * "Monocypher supplies integrity; the OS supplies entropy (getrandom)."
 *
 * The design is D-SESS preserved: the store is in memory and per process, so a
 * restart forgets every session. Rotation mints a fresh token for the SAME row
 * and revokes the old one; a revoked, unknown, or expired token resolves to
 * "denied"/"expired" and is deleted on observation, so the table cannot retain
 * dead handles. At the 10000-slot cap the OLDEST-BORN row is evicted.
 *
 * `bel_session_row` is the row a resolved token yields. Its strings point into
 * the store and are valid only while the row is live (until the next mutation
 * that frees it). The dispatcher copies what it needs before the next call. */
#define BEL_SESSION_CAP 10000
#define BEL_SESSION_TOKEN_BYTES 32u
#define BEL_SESSION_TOKEN_HEX (BEL_SESSION_TOKEN_BYTES * 2u)

typedef struct bel_session_row {
    const char *role;       /* the resolved role, e.g. "Student" */
    const char *user;       /* subject id from the store's row */
    const char *school;     /* "" when the role has no school */
    uint8_t write;          /* the CSRF write bit */
    int64_t expires_at;     /* absolute TTL in clock millis; 0 = no expiry */
    /* AP-1: the session record. Lineage groups rotated descendants; created is
     * the mint instant; idle_ttl is the sliding window duration and
     * idle_expires_at its current deadline; device is the profile/remember tag
     * (a caller-owned string, copied into the store). */
    int64_t lineage;
    int64_t created;
    int64_t idle_ttl;
    int64_t idle_expires_at;
    const char *device;
} bel_session_row;

typedef struct bel_session_store bel_session_store;

/* Allocate an empty store (the cap is fixed at BEL_SESSION_CAP). NULL on
 * allocation failure. */
bel_session_store *bel_rt_session_store_new(void);
void bel_rt_session_store_free(bel_session_store *st);

/* Mint a fresh token for `row`. Returns a malloc'd NUL-terminated token the
 * caller owns, or NULL on an entropy/allocation failure (fail closed: a caller
 * must never substitute a predictable token). */
char *bel_rt_session_mint(bel_session_store *st, const bel_session_row *row);

/* Rotate: mint a fresh token for the row behind `token`, then revoke `token`.
 * Returns the new token, or NULL when `token` is not live. A rotation is
 * atomic from the caller's view: the new token is inserted before the old is
 * revoked, so the row has at least one live token at every instant. */
char *bel_rt_session_rotate(bel_session_store *st, const char *token);

/* Resolve `token` at `now`. Returns "" (live), "denied" (absent/revoked), or
 * "expired" (TTL passed). On live the row is copied into *out (when non-NULL).
 * A revoked or expired slot is deleted on observation. The returned strings
 * are static literals; the row's strings alias the store. */
const char *bel_rt_session_resolve(bel_session_store *st, const char *token,
                                   int64_t now, bel_session_row *out);

/* Revoke `token` if present. A revoked slot is deleted on the next observation
 * (or reclaimed for a new mint). */
void bel_rt_session_revoke(bel_session_store *st, const char *token);

/* AP-2b-ii: promote a live session's CSRF write bit in place (interp parity —
 * interp.Gym.verify_csrf sets the stored row's Write and writes it back, it does
 * not rotate). Returns 1 when the token resolved to a live, non-revoked slot and
 * was promoted; 0 otherwise (absent/revoked/expired). Expiry is NOT checked
 * here; a caller resolves first (the dispatch resolves the request token before
 * promoting). */
int bel_rt_session_promote_write(bel_session_store *st, const char *token);

/* AP-3: revoke every live session in a lineage (rotated descendants die with
 * the logical session). Returns the number revoked. */
int bel_rt_session_revoke_lineage(bel_session_store *st, int64_t lineage);

/* AP-3: revoke every live session held by user+role (the credential-change
 * rule). Returns the number revoked. */
int bel_rt_session_revoke_holder(bel_session_store *st, const char *user,
                                 const char *role);

/* The number of live (non-revoked, used) slots. Diagnostics only. */
int bel_rt_session_count(const bel_session_store *st);

/* Canonical rendering. `bel_render_value` matches interp.Render; the final
 * line of a compiled program is this form. Display (raw strings) is internal
 * to print. `bel_render_canon` is the same renderer with a malloc'd string
 * return — the serve tier's text/plain body renderer (writeRouteResult's
 * Render branch: a form route's plain 200 and a no-body Result.ok). */
void bel_render_value(FILE *out, bel_val v);
char *bel_render_canon(bel_val v, size_t *out_len);

/* ------------------------------------------------------------------ */
/* C3-2: the serve perimeter (sockets + HTTP parsing)                  */
/* ------------------------------------------------------------------ */
/* The compiled serve tier's lowest layer: a loopback listener, a serialized
 * one-connection-at-a-time accept loop, picohttpparser for the request, and the
 * interpreter's response-rendering discipline ported into C. This is the
 * transport/parse surface only; routes, sessions, cookies, the loop host, and
 * Landlock self-confinement are C3-3/C3-4. `serve.c` is the translation unit.
 *
 * WHY picohttpparser and not a hand parser: it allocates nothing and returns
 * slices into the caller's receive buffer (c3-serve-design §1). Every input
 * bound is therefore the caller's: the header count, the header byte cap, the
 * body cap, and the receive-buffer cap are all enforced around it. The vendored
 * pin and call sites are recorded in docs/VENDORED.md.
 *
 * THE REQUEST MODEL. `bel_http_request` is a borrowed view: every pointer
 * points into the caller's buffer and is valid only until that buffer is
 * reused. That is exactly the lifetime the socket loop and the replay driver
 * give it — parse, dispatch, render, reuse — and it keeps the parser
 * allocation-free. C3-3's route dispatch consumes these slices to match paths
 * and bind parameters.
 *
 * Response rendering ports cmd/belay/serve.go's writeRouteResult exactly:
 *   - 204: no body and no Content-Type (and no Content-Length, RFC 9110);
 *   - 201: a validated Location, Content-Type application/json;
 *   - 200: application/json for a JSON route/Reply, else text/plain; charset=utf-8;
 *   - every other status: the D-RESP coarse error JSON;
 *   - every response: X-Content-Type-Options: nosniff.
 * Content-Type is DERIVED, never chosen by the handler; a 201 with an invalid
 * Location is refused as a 500 internal (defense in depth), exactly as the Go
 * renderer does.
 *
 * DETERMINISM. The renderer emits a canonical, sorted-header HTTP/1.1 response
 * with no Date header (the Go harness's replay renderer matches this shape).
 * The replay driver is the differential net's serve extension: the same
 * recorded request sequence through both implementations must produce
 * byte-identical framed responses (c3-serve-design §7). */

#define BEL_HTTP_MAX_HEADERS 64
#define BEL_HTTP_MAX_HEADER_BYTES (64u * 1024u)
#define BEL_HTTP_MAX_BODY (1u * 1024u * 1024u)
#define BEL_HTTP_MAX_REQUEST (BEL_HTTP_MAX_HEADER_BYTES + BEL_HTTP_MAX_BODY)

/* Parse outcomes. Positive values are the total bytes consumed (status line +
 * headers + body); the negative values are the bounded failure classes. They
 * deliberately do not collide with picohttpparser's -1/-2. */
#define BEL_HTTP_PARSE_MALFORMED (-1)
#define BEL_HTTP_PARSE_INCOMPLETE (-2)
#define BEL_HTTP_PARSE_TOO_LARGE (-3)

typedef struct bel_http_header {
    const char *name;
    size_t name_len;
    const char *value;
    size_t value_len;
} bel_http_header;

typedef struct bel_http_request {
    const char *method;
    size_t method_len;
    const char *path;       /* request-target as sent, query included */
    size_t path_len;
    int minor_version;      /* the HTTP/1.x minor digit */
    bel_http_header *headers;
    size_t nheaders;
    const char *body;       /* borrowed; NULL-safe with body_len == 0 */
    size_t body_len;
    int chunked;            /* Transfer-Encoding: chunked (body NOT decoded) */
    const char *raw;        /* the whole request bytes, borrowed */
    size_t raw_len;
} bel_http_request;

/* Parse one complete request from buf[0..len). Returns the total consumed
 * bytes, or BEL_HTTP_PARSE_INCOMPLETE when more input is needed (headers or a
 * Content-Length body), BEL_HTTP_PARSE_MALFORMED for an unparseable or
 * ambiguous framing (Content-Length + Transfer-Encoding, conflicting duplicate
 * Content-Length values), or BEL_HTTP_PARSE_TOO_LARGE when the header block,
 * declared body, or total request exceeds the caps above. `headers` is
 * caller-owned storage; at most max_headers entries are written. `consumed`,
 * when non-NULL, receives the same total on success. */
int bel_rt_http_parse(const char *buf, size_t len, bel_http_request *out,
                      bel_http_header *headers, size_t max_headers,
                      size_t *consumed);

/* Case-insensitive first-match header lookup. Returns NULL when absent. */
const bel_http_header *bel_rt_http_header(const bel_http_request *req,
                                          const char *name);

/* C3-3 cookie helpers. `bel_rt_cookie_get` parses the exact cookie `name` out
 * of the request's `Cookie:` header (semicolon-separated `name=value` pairs,
 * surrounding whitespace trimmed) and returns a malloc'd NUL-terminated value
 * the caller owns, or NULL when the cookie is absent or malformed. The match
 * is on the exact name; a suffix or prefix is not a match.
 *
 * `bel_rt_cookie_render` builds the Set-Cookie header VALUE
 * `name=value; Path=/; HttpOnly; SameSite=Lax`, malloc'd and caller-owned, or
 * NULL when either part contains a byte that could split the header. The
 * transport stores the result in bel_http_response.set_cookie and the renderer
 * emits it. */
char *bel_rt_cookie_get(const bel_http_request *req, const char *name);
char *bel_rt_cookie_render(const char *name, const char *value);

/* The closed Hx HX-* header channel's width (C-parity increment 3b). The
 * vocabulary is FIXED — HX-Trigger, HX-Redirect, HX-Push-Url, HX-Retarget, in
 * that payload order (hxHeaderFields, interp/route.go) — so a route can never
 * reach an arbitrary header, and the channel is four named slots, not a map. */
#define BEL_HTTP_RESPONSE_HX_SLOTS 4

/* One response as the handler produces it. `body` is borrowed (valid only for
 * the formatting call). `json` is the Reply/MappedResponse JSON shape;
 * `body_type_json` is the route's declared JSON body (either makes a 200
 * application/json); `body_type_html` is an Hx fragment outcome (a 200
 * text/html). `error` is the coarse D-RESP literal used by every status
 * other than 200/201/204; it is never request data. */
typedef struct bel_http_response {
    int status;
    const char *location;   /* 201 only; validated by the renderer */
    /* C3-3: the Set-Cookie header value (e.g. the bel_rt_cookie_render result),
     * or NULL. The renderer emits it in sorted order after Location and before
     * X-Content-Type-Options. */
    const char *set_cookie;
    /* C-parity increment 3b: the closed Hx HX-* channel, one value per fixed
     * slot in payload order (0=HX-Trigger, 1=HX-Redirect, 2=HX-Push-Url,
     * 3=HX-Retarget). NULL is that header omitted (an empty payload). Each
     * value is validated by the mapper and re-validated by the renderer; a bad
     * one is the coarse 500, never sanitized. A 200 text/html fragment carries
     * them; no other status does (the interpreter's writeRouteResult emits the
     * channel only on the resp.HTML branch). */
    const char *hx[BEL_HTTP_RESPONSE_HX_SLOTS];
    const char *body;
    size_t body_len;
    int json;
    int body_type_json;
    int body_type_html;
    const char *error;

    /* C3-3b-i: ownership for a dispatch-built response. The borrowed pointers
     * above stay the renderer's read path; a caller that MANUFACTURED a string
     * (the JSON body, a copied 201 Location, the rendered Set-Cookie, or an
     * error literal) also records the allocation here, so the transport can
     * release exactly what it owns. A borrowed literal (a static error string,
     * a stack buffer) leaves the matching owned field NULL. The two pointers
     * name the same bytes when both are set; `bel_rt_http_response_free` frees
     * only the owned field and clears both. */
    char *body_owned;
    char *location_owned;
    char *set_cookie_owned;
    char *error_owned;
    /* C-parity increment 3b: owned copies of the dispatcher's Hx channel
     * values, positionally parallel to `hx` (NULL when the slot is omitted or
     * borrowed). `bel_rt_http_response_free` releases them and clears both. */
    char *hx_owned[BEL_HTTP_RESPONSE_HX_SLOTS];
} bel_http_response;

/* Render one canonical HTTP/1.1 response. Returns a malloc'd buffer and its
 * length in *out_len, or NULL on allocation failure. The caller owns the
 * buffer. The status line, the sorted headers, the Content-Length framing, the
 * 201 Location validation, the derived Content-Type, and the always-present
 * X-Content-Type-Options: nosniff are the whole discipline; the body is
 * followed by exactly one '\n' for every non-204 response, matching the Go
 * renderer's Fprintln/Fprintf. A 200 `body_type_html` response is
 * `text/html; charset=utf-8` and carries the validated HX-* channel in sorted
 * ASCII order (after Content-Type, before Location, where Go's sorted header
 * writer puts it); a bad channel value is refused loud as the coarse 500. */
char *bel_rt_serve_format_response(const bel_http_response *resp,
                                   size_t *out_len);

/* Release the owned strings of a response and clear every borrowed pointer.
 * Safe on NULL and on a response whose owned fields are NULL (a borrowed
 * literal). The transport calls it after rendering; it never frees a borrowed
 * pointer. */
void bel_rt_http_response_free(bel_http_response *resp);

/* The serialized listener. `dispatch` is the route seam C3-3 fills: it receives
 * the parsed request and produces a response; a non-zero return is a server
 * fault rendered as 500 internal. `ctx` is opaque to the runtime. */
typedef struct bel_serve_server bel_serve_server;
typedef int (*bel_serve_dispatch)(void *ctx, const bel_http_request *req,
                                  bel_http_response *resp);

/* Bind and listen on host:port. Only loopback addresses are accepted, matching
 * serve.go's RUN-2 v1 policy; a non-loopback resolved address is refused. Port
 * 0 lets the kernel choose and bel_rt_serve_port reports the real one. Returns
 * NULL on failure (errno set). */
bel_serve_server *bel_rt_serve_open(const char *host, int port,
                                    bel_serve_dispatch dispatch, void *ctx);

/* The serialized accept loop: poll with a bounded timeout, accept one
 * connection, read one request, dispatch, write one response, close, repeat.
 * One connection at a time is deliberate (the interpreter serializes the run;
 * c3-serve-design §8 refuses threads). Returns 0 after a graceful stop and -1
 * on a listener fault (errno set). */
int bel_rt_serve_run(bel_serve_server *srv);

/* Graceful stop: the loop finishes the in-flight connection, then exits at the
 * next poll boundary. Idempotent and safe to call from a dispatch handler. */
void bel_rt_serve_stop(bel_serve_server *srv);

/* C3-4: the serve tick hook — the stream advances the loop. The hook is called
 * at the TOP of each poll iteration, BEFORE the listener is polled, so a tick
 * that feeds and pumps the loop cannot be starved by a busy listener. It
 * returns nonzero once the loop has shut down; the runtime then stops calling
 * it, but the LISTENER KEEPS RUNNING — a loop Shutdown ends the stream, not the
 * server, exactly the interpreter's --serve + --loop-events behaviour. `ctx` is
 * opaque to the runtime. Passing hook == NULL clears the hook. */
typedef int (*bel_serve_tick_fn)(void *ctx);
void bel_rt_serve_set_tick(bel_serve_server *srv, bel_serve_tick_fn hook,
                           void *ctx);

/* SIGINT/SIGTERM install a process-wide stop flag the loop polls, and SIGPIPE
 * is ignored. The flag is checked on every poll wakeup, so a signal is the
 * same graceful stop as bel_rt_serve_stop. */
void bel_rt_serve_install_signal_handlers(void);

/* The kernel-assigned port, or -1. */
int bel_rt_serve_port(const bel_serve_server *srv);

/* Close the listener and release the server. Safe on NULL. */
void bel_rt_serve_free(bel_serve_server *srv);

/* One entry in a recorded request trace: the exact bytes a client sent. The
 * driver owns the bytes; the request view is valid only for its turn. */
typedef struct bel_serve_replay_request {
    const char *data;
    size_t len;
} bel_serve_replay_request;

/* The replay driver (test-only mode; c3-serve-design §7). It feeds each trace
 * entry through the SAME parse → dispatch → respond pipeline as the socket
 * loop, then writes a frame to out: a 4-byte big-endian length followed by the
 * canonical response bytes. No socket, no clock, no Date header, no reused
 * state. A malformed/incomplete trace entry becomes a 400 BadRequest frame and
 * a too-large one a 413 PayloadTooLarge frame, so the driver is total over the
 * trace. Returns 0 on success and -1 on an I/O or allocation failure. */
int bel_rt_serve_replay(bel_serve_dispatch dispatch, void *ctx,
                        const bel_serve_replay_request *trace, int nrequests,
                        FILE *out);

/* ------------------------------------------------------------------ */
/* C3-3b-i: the route dispatch (the compiled serve answers)            */
/* ------------------------------------------------------------------ */
/* The compiled tier's route table is a hand-built (and, from C3-3b-ii, emitted)
 * array of entries. One request is matched by exact method and `:param` path
 * segments, its parameters are bound by kind, its handler runs, and the
 * handler's value is mapped through D-RESP exactly as interp.MapRouteResponse
 * and serve.go's writeRouteResult do. The dispatcher is transport-free: the
 * replay driver and the socket loop call it through bel_serve_dispatch.
 *
 * PATH MATCHING is the serve.go port: `:name` binds exactly one non-empty
 * segment, every other segment is literal, no globbing and no optional
 * segments. Segments are percent-decoded BEFORE matching, so `%2F` stays inside
 * one segment instead of forging a new one.
 *
 * AUTH is the transport preflight: a route with `needs_principal` resolves the
 * request's opaque `belay_session` cookie against the table's session store and
 * refuses a missing/expired handle with 401 and a live handle missing the
 * required role or write bit with the documented AuthError status (401 denied /
 * 403 csrf) BEFORE the handler runs. A route with no Principal needs no store
 * (`sessions` may be NULL).
 *
 * RESPONSE MAPPING is the D-RESP table: Result.ok -> 200/body; Result.err and
 * Reply.err -> the AuthError/LookupError/DbError mapping; Reply.ok -> 200,
 * Reply.created -> 201 + a validated Location, Reply.no_content -> 204,
 * Reply.conflict -> 409, Reply.unprocessable -> 422; anything unmapped -> a
 * coarse 500. A 200/201 body is interp.RenderJSON's deterministic encoder
 * (record DECLARATION order, Row key SORT, List order, Map INSERTION order,
 * encoding/json string escaping), bounded by BEL_HTTP_MAX_BODY.
 *
 * LOGIN SHAPE: a route that `accepts_guest` and whose 200 value is a Session
 * mints (or rotates) a session-store token and sets the `belay_session` cookie
 * through bel_rt_cookie_render. The token never enters the value model (D-SESS).
 *
 * OWNERSHIP: strings the dispatcher manufactures are recorded in the response's
 * owned fields; the transport frees them with bel_rt_http_response_free after
 * rendering. A borrowed literal leaves the owned field NULL. */

typedef enum bel_param_kind {
    BEL_PARAM_STRING = 0,   /* Tainted<String>: the decoded segment as a String */
    BEL_PARAM_INT,          /* Int: a 64-bit signed decimal */
    BEL_PARAM_BOOL,         /* Bool: exactly "true" or "false" */
    BEL_PARAM_PRINCIPAL,    /* Principal<Role[, Write]>: the live session's row */
    BEL_PARAM_SESSION,      /* Session<State>: the live session, else Guest */
    BEL_PARAM_CAP           /* a declared capability handle */
} bel_param_kind;

/* One declared route parameter. `role`/`write` are the identity requirements of
 * a PRINCIPAL parameter; `cap_kind`/`cap_label` describe a CAP parameter. A
 * SESSION parameter uses `role` as the state/role it binds when live. */
typedef struct bel_route_param {
    const char *name;
    bel_param_kind kind;
    const char *role;
    int write;
    const char *cap_kind;
    const char *cap_label;
} bel_route_param;

/* ------------------------------------------------------------------ */
/* The JSON body binder (the body-binder arc): the emitted schema      */
/* tables and the schema-directed parser                               */
/* ------------------------------------------------------------------ */
/* A route that declares a nominal `body` schema lowers (from the emitter) to a
 * static body-schema table, and the runtime binds the request's JSON object
 * AGAINST that table directly — a pull/binding walk, no intermediate DOM
 * (design .redteam/design-body-binder-catchup.md §2). The table is the
 * grammar: field names in declaration order, one type tag per field, and —
 * for `List<E>` and `Decimal<scale>` — the element type and the scale. A named
 * body reference is a pointer to that schema's table, so nested bodies walk
 * the emitted DAG (the checker refuses recursion, so the graph is finite).
 *
 * TAINT IS NOT A RUNTIME FACT. The checker discharges it statically (T-1): a
 * `Tainted<String>` leaf lowers to the same BEL_BODY_STRING tag as a plain
 * string and binds to a plain BEL_STRING value; the only runtime trace of the
 * taint rule is the BEL_BODY_CSTRING tag, which the emitter never emits (the
 * checker refuses a clean String leaf) but a hand-built table may spell, and
 * which the binder refuses fail-closed exactly as interp.bindBodyValue does.
 *
 * Every refusal is fail-closed at the offending byte, and the refusal struct
 * carries the fields the dispatcher's error mapping needs (the exact 400
 * literals and the operator-log shapes are that arc's increment 2). The input
 * is already bounded at the HTTP parse layer (BEL_HTTP_MAX_BODY); the binder
 * adds the two caps the interpreter's decoder enforces — nesting depth 8 and
 * one array's element count 1024 — plus the binder's own 64 record-descent
 * backstop, mirroring interp.bindBodyRecord. */

typedef enum bel_body_tag {
    BEL_BODY_STRING = 0,  /* Tainted<String>: a JSON string -> BEL_STRING */
    BEL_BODY_INT,         /* Int: an integer JSON number -> BEL_INT */
    BEL_BODY_BOOL,        /* Bool: true/false -> BEL_BOOL */
    BEL_BODY_DECIMAL,     /* Decimal<scale>: exact capture at `scale` */
    BEL_BODY_CSTRING,     /* a clean String leaf (checker backstop; the
                           * emitter never emits it — the checker refuses a
                           * clean String field; hand-built tables may) */
    BEL_BODY_LIST,        /* List<E>: a JSON array, elements bound by `elem` */
    BEL_BODY_RECORD       /* a named body reference: a JSON object bound
                           * against `ref`'s schema table */
} bel_body_tag;

/* One field's declared type. `scale` carries the Decimal scale, `elem` the
 * LIST element type, `ref` the RECORD's referenced schema table. The unused
 * members are ignored per tag. */
typedef struct bel_body_type {
    bel_body_tag tag;
    int scale;                       /* BEL_BODY_DECIMAL */
    const struct bel_body_type *elem;   /* BEL_BODY_LIST */
    const struct bel_body_schema *ref;  /* BEL_BODY_RECORD */
} bel_body_type;

/* One declared body field: its name (compared exactly, byte for byte, like
 * interp.Member's key lookup) and its type node. */
typedef struct bel_body_field {
    const char *name;
    const bel_body_type *type;
} bel_body_field;

/* One named body schema: the fields in declaration order (the bound record's
 * field order, matching interp.RecordValue). */
typedef struct bel_body_schema {
    const char *name;             /* the bound record's declared type */
    const bel_body_field *fields;
    int nfields;
} bel_body_schema;

/* The cap set, mirroring cmd/belay/jsonbody.go and interp/route.go. 8 is the
 * decoder's nesting cap (serveMaxJSONDepth), 1024 one array's element cap
 * (serveMaxJSONArray), 64 the binder's record-descent backstop. A hand-built
 * table is refused past 512 declared fields — the emitted tables are far
 * below it; the bound keeps the parser's per-object bookkeeping on the stack. */
#define BEL_BODY_MAX_DEPTH 8
#define BEL_BODY_MAX_ARRAY 1024
#define BEL_BODY_MAX_RECORD_DEPTH 64
#define BEL_BODY_MAX_FIELDS 512

/* One fail-closed binder refusal, resolved internally. `kind` selects the
 * parity table row (the 400 BadRequest.json family, plus the decode-level
 * MALFORMED/DEPTH/ARRAY rows); `path` is the field path the interpreter's
 * diagnostic names (a bare field name for record fields, `name[0]` for a list
 * element — the interp does NOT prefix nested record paths); `detail` carries
 * the raw evidence (the number text, the duplicate key, the decoder's own
 * phrasing). Both buffers are bounded; a longer path truncates. `scale`
 * carries the Decimal scale for a BEL_BODY_SCALE refusal (the interp's message
 * spells `Decimal<scale>`), zero for every other kind — bel_rt_body_bind
 * zeroes it with the refusal, and only the SCALE site sets it. */
typedef enum bel_body_fault {
    BEL_BODY_OK = 0,
    /* decode-level (the adapter decoder's refusals: they fire before any
     * binding fault, exactly as the interp's decode-then-bind order does) */
    BEL_BODY_MALFORMED,   /* not JSON, empty, trailing token, bad literal */
    BEL_BODY_DEPTH,       /* nesting exceeds BEL_BODY_MAX_DEPTH */
    BEL_BODY_ARRAY,       /* one array exceeds BEL_BODY_MAX_ARRAY elements */
    BEL_BODY_DUP,         /* a declared key appears twice */
    /* bind-level (interp.bindBodyRecord / bindBodyValue's refusals) */
    BEL_BODY_NOT_OBJECT,  /* the top level (or a record position) is not {} */
    BEL_BODY_MISSING,     /* a declared field is absent */
    BEL_BODY_UNKNOWN,     /* an undeclared key */
    BEL_BODY_NULL,        /* a field is null */
    BEL_BODY_TYPE,        /* a mistyped leaf / list / object position */
    BEL_BODY_CLEAN_STRING,/* a clean String leaf (the checker backstop) */
    BEL_BODY_FRACTION,    /* an Int leaf that is not a 64-bit integer */
    BEL_BODY_SCALE,       /* a Decimal leaf that does not fit the scale */
    /* table-level (a hand-built malformed table; the emitted tables cannot) */
    BEL_BODY_TABLE
} bel_body_fault;

typedef struct bel_body_refusal {
    bel_body_fault kind;
    char path[256];
    char detail[192];
    int scale;
} bel_body_refusal;

/* Bind one JSON request body against one emitted schema table. On success
 * returns 0 and writes the bound value — a BEL_RECORD with `type_name` =
 * schema->name and its fields in declaration order (matching
 * interp.RecordValue), BEL_LIST for arrays, plain leaves below. On refusal
 * returns -1 and fills *refusal (when non-NULL). Values are constructed on the
 * GC tier (arena NULL), the same tier the dispatcher's bind_param uses. The
 * walk is bounded end to end: input length by the caller's buffer, nesting by
 * BEL_BODY_MAX_DEPTH, arrays by BEL_BODY_MAX_ARRAY, record descent by the 64
 * backstop, and every allocation by a cap (a string by its own raw length, a
 * list by the element cap, a record's temp slots by the field cap). */
int bel_rt_body_bind(const bel_body_schema *schema, const char *json,
                     size_t len, bel_val *out, bel_body_refusal *refusal);

/* The body-binder arc's increment 2: the interpreter's operator-log shapes.
 *
 * bel_rt_body_fault_is_decode reports whether a refusal is a DECODE-level one
 * (malformed JSON, the depth/array caps, a duplicate key — the adapter
 * decoder's refusals, which beat every later fault in the document and, over
 * HTTP, beat a typed-parameter fault because the interpreter decodes the whole
 * body before binding any parameter). TABLE counts as decode-level: a
 * hand-built malformed table is refused immediately. Everything else is
 * BIND-level and resolves after the route's parameters (the synthetic `body`
 * is bindRouteArgs's LAST parameter).
 *
 * bel_rt_body_fault_text renders one refusal in the interpreter's log shape:
 * a bind-level fault renders the bodyFieldErr message ("route `POST /claims`
 * JSON body field `value` must be a JSON integer"; a FRACTION/SCALE leaf
 * quotes the raw number text exactly as strconv.Quote does for the JSON-safe
 * number alphabet), and a decode-level fault renders the adapter decoder's
 * one-line error text ("malformed: duplicate object key a", "depth: object
 * nesting exceeds 8", "array: an array exceeds 1024 elements"). `route_label`
 * is the route's declared label ("METHOD /path"). The text is written into
 * `buf` (capacity `cap`, truncating) and returned; the coarse network body is
 * the caller's — the wire literal stays the single "BadRequest.json". */
int bel_rt_body_fault_is_decode(bel_body_fault kind);
const char *bel_rt_body_fault_text(const bel_body_refusal *refusal,
                                   const char *route_label, char *buf,
                                   size_t cap);

/* One route handler. It receives the gym and the bound parameters in the
 * entry's declared order and returns the route body's value. The dispatcher owns
 * the parameter array; the handler must not free or retain it. A handler builds
 * its result with the ordinary value constructors (bel_record, bel_enum,
 * bel_session, ...). */
typedef bel_val (*bel_route_handler)(bel_gym *g, bel_val *params, int nparams);

/* One route table entry. `needs_principal`/`accepts_guest` are the precomputed
 * signature facts (interp.RoutePrincipalNeeds / RouteAcceptsGuestSession) so the
 * transport does not walk the parameter list to decide whether to preflight or
 * to mint a login cookie. */
typedef struct bel_route_entry {
    const char *method;   /* exact, case-sensitive: "GET", "POST", ... */
    const char *path;     /* "/items", "/widgets/:id", ... */
    const char *name;     /* the declared route label, for diagnostics */
    const bel_route_param *params;
    int nparams;
    int needs_principal;
    int accepts_guest;
    bel_route_handler handler;
    /* AP-3: the freshness window in milliseconds (0 = no freshness claim). When
     * nonzero, the preflight refuses a presented session whose `created` is
     * older than this window with 403 AuthError.stale — the enforcement of a
     * route's `requires fresh(p, window)` claim. Last field so positional
     * hand-built tables keep compiling (omitted -> 0). */
    int64_t fresh_window;
    /* The body-binder arc: the declared JSON request body's schema table, or
     * NULL for a route that declares none (form/path-parameter routes). Last
     * field for the same reason: a positional hand-built table that omits it
     * compiles with the member zero-filled. When non-NULL the dispatcher runs
     * bel_rt_body_bind on the request's body and appends the bound record as
     * the LAST parameter — the synthetic `body` binding order interp/program.go
     * appends, so the emitted wrapper forwards it positionally. */
    const bel_body_schema *body_schema;
} bel_route_entry;

/* The dispatch table. `sessions` is the per-process session store the Principal
 * preflight and the login cookie mint resolve against; it may be NULL for a
 * program with no auth-bearing routes. */
typedef struct bel_route_table {
    const bel_route_entry *entries;
    int nentries;
    bel_session_store *sessions;
} bel_route_table;

/* Dispatch one parsed request. Fills `resp` (which the caller then renders and
 * frees). Returns 0 on a completed dispatch (including a mapped 4xx/5xx); a
 * non-zero return means the dispatcher could not produce a response at all and
 * the caller must render its own 500 internal. `g` is the run's gym (used by
 * Principal minting and the handler). */
int bel_rt_serve_route_dispatch(bel_gym *g, const bel_http_request *request,
                                const bel_route_table *table,
                                bel_http_response *resp);

#endif /* BELAY_RT_H */
