# RC soundness (C-2: the analyzer, the two pools, and the reuse)

> **The compiler owns the lifetime proof; the runtime owns four local
> primitives.** Counts are maintained only where ownership is shared. A block
> the analyzer proves linear is moved and dropped at last use; a block it cannot
> prove is counted, never leaked. Reclamation happens at deterministic program
> points, and the compiled tier's memory remains invisible to programs.

This document is the written soundness argument for the reference-count
mechanism landed across C2-1 (the analyzer and the emission), C2-2 (the
two-pool fix), and C2-3 (site-directed reuse). It states the theorem, maps the
design's four obligations to the mechanisms that discharge them, fixes the
counted/unproven boundary, rules the reuse cases, and records the TCB-shrink
claim with its measured evidence. It supersedes the C2-1 draft: the mechanism
now reclaims by default, the pool boundary is enforced at every store, and the
reuse path is live.

The code is four pieces:

- `backend/rc.go` — the per-body last-use analysis, the whole-program
  freshness fixpoint, and the drop-then-construct adjacency.
- `backend/emit.go` — the `bel_rc_dup` / `bel_rc_drop` / `bel_rc_reuse`
  emission.
- `backend/runtime/runtime.c` — the four primitives, the `bel_agg_alloc` seam
  and its same-kind stash, and the pool dispatch (`bel_pool_store`,
  `bel_store_update`).
- `backend/two_pool_test.go`, `backend/rc_test.go`, `backend/asan_test.go`,
  `backend/bench_c2_test.go` — the behavioral, sanitizer, and benchmark
  evidence.

## The theorem, stated once

> **Theorem (informal).** If (i) the value graph is a well-founded DAG, and
> (ii) every block's count equals the number of live owning references, then a
> `drop` reaches zero exactly when the block is unreachable from any live root;
> and the recursive `drop` terminates.

Premise (i) is empirical and structural: the cycle-constructibility probe found
record-level cycles NOT-CONSTRUCTIBLE, because `evalConstruction` evaluates
operands before allocating the parent, `let` is non-recursive, and there is no
mutation surface. Sharing is real (`bel_record_with` reuses unchanged payloads),
so the graph is a DAG, not a tree, but every edge points at a strictly older
value. C2-1 re-ran the probe's paths against the emitted C, so the premise is
not an interpreter-only fact. Premise (ii) is the analyzer's job, and the four
obligations below are the proof split into auditable pieces.

## The four obligations (design §4.2) and what discharges each

### 1. No under-count — every additional live reference is a `dup` or a copy

`bel_rc_dup` is the only increment, and it is emitted only for a value the
analyzer proved RC-managed. A tracked binding read at more than one consuming
site is `dup`'d at every use but the last; the last use consumes the original
reference. An **escaping** use — call argument or receiver, constructor operand,
list/map element, alias, loop source, branch body, returned result — is not
silently dropped: it sets the binding's escape flag and the binding becomes
COUNT.

The two-pool fix is the other half of this obligation. A store that crosses a
region boundary is a **deep copy**, not a shared pointer: a region destination
copies a foreign-pool value in, and an RC destination copies a region value out
(`bel_pool_store`). An update site (`bel_store_update`) takes a `dup` for an RC
value because the old and new aggregates can both read the child. A missed
`dup` is observable: under `BEL_RC_DEBUG`, `bel_rc_drop` below zero and
`bel_rc_dup` of a zero-count block both die with `E_RC_LEDGER`.

### 2. No over-count / no leak — every death is a `drop` at its last use

A tracked binding with zero uses is dropped immediately after its defining
statement. A linear binding is dropped after the statement of its last use. The
shared prefix is `dup`'d and the single final `drop` follows the last read.

Reclamation is armed in the default build (`BEL_RC_FREE`); `-DBEL_RC_NO_FREE`
is the benchmark's comparison arm, not the shipping configuration. At zero, a
drop frees the counted payload array. C2-3's reuse path additionally frees the
headerless metadata a uniquely owned aggregate carried (record field names and
child nodes, enum type/case names) before stashing its payload block.

The leak proof is empirical as well as static: `TestC2FoldBenchmark` asserts the
default arm's peak does not grow with N while the no-free arm demonstrably does
(§ The benchmark below). A leaked proven block would fail the flatness
assertion, and a residue under `BEL_RC_DEBUG` is a finding, not a steady state.

### 3. Termination — recursive `drop` follows edges to strictly older values

Because the value graph is well-founded and acyclic, a drop that descends into a
payload cannot revisit a block. This is the obligation the probe buys and the
one a tracing collector would not need. It is also why no cycle collector and no
`E_CYCLE` exist: a new mutation primitive would be the only surface that could
re-open constructibility, and none exists.

### 4. Roots are complete — no live block is unreachable

In the compiled fragment the enumerated roots are the emitted function frame's
locals and temporaries, the caller-owned threaded state (the fold's accumulator,
which C-3's runloop will own), the foreign decoded results in the current frame,
and the region handles. A value stored into a longer-lived container is `dup`'d
into that container's ownership, so the container is a root, not an alias.

The interpreter's channel and task stores remain ROOTS by the design's roots
rule: a send or spawn copies at the boundary and the store owns its copy until
teardown. Channels and tasks are interpreter-only today; when the compiled tier
gains them, they join the same root registry rather than introducing a scan. The
one cross-store identity loop the probe found (a record holding a channel handle,
sent into that channel) is broken by channel teardown, never by counting.

## The counted unit and the reserved `rc` word

`bel_rc_primary(v)` names the one header-bearing block a value owns: an
aggregate's `fields` / `items` / `keys` / `values` array. The header
(`bel_rc_hdr`) is prepended by `bel_agg_alloc` **only when the arena is NULL**
(the RC tier). A region allocation is bump-allocated headerless and is never
counted; its lifetime is wholesale (`bel_arena_free`). Scalars, strings, atoms,
capabilities, principals, and the runtime's headerless projections have no
counted block and are never touched.

The count word lives on the **block**, never in the `bel_val` descriptor: a
descriptor is copied by value, and a copied counter counts nothing. This is why
`bel_rc_dup` / `bel_rc_drop` take the value, resolve its primary block, and only
then touch the word. The `uint32_t rc` word is reserved in every shareable
payload header from C2-1 even where the linear path never touches it: one
layout and one audit surface now beats an ABI fork at the first counted site.

The payload classes are fixed (`BEL_RC_KIND_FIELDS`, `ITEMS`, `KEYS`, `VALUES`)
and follow the element shape, not the aggregate tag: a list and an enum payload
both hold `bel_val` slots, while a map owns a keys array and a parallel values
array. A fields array is never handed to an items allocation.

## The conservatism boundary, by position

The analyzer proves linearity for one body at a time and consumes whole-program
freshness summaries. **Where it proves, it does not count. Where it cannot
prove, it counts — it never leaks and never guesses linear.**

**Counted (proven).** A top-level `let` whose initializer is a fresh RC-tier
aggregate: a literal record construction, `Type.case(...)`, a dotted nullary
enum case, a list/map literal, a record update, a comprehension, a branch whose
every arm returns a fresh value, or a call whose callee summary proves
`ResultFresh` — with no region arena — whose every use in the body is a
consuming read.

**Unproven (COUNT).** The count word is left untouched and no drop is emitted
for:

- parameters (borrowed; owned by the caller);
- a call result whose callee cannot prove `ResultFresh` (fresh-or-borrowed);
- aliases (`let y = a`): ownership is shared with the new name, so the original
  escapes and the count path follows the alias;
- any binding used in a call argument or receiver, constructor operand, list or
  map element, interpolation that stores, loop source/bound, branch body, or the
  returned result;
- any binding named by a condition verb (name matching is the only sound join
  for a symbol-string argument);
- shadowed names, region/arena values, and every scalar/string/capability.

Rendering, equality, and pattern matching are structural, so whether a block is
counted, reused, or freed produces identical values and identical output. The
count word and the debug ledger are the only things that move.

## The reuse ruling (C2-3)

Reuse is **site-directed**: the compiler marks a drop as a reuse site when the
very next top-level statement constructs a fresh aggregate whose payload class
intersects the dropped value's class (`rcAdjacency` in `backend/rc.go`). The
emitter's stage order is the proof — the drop is emitted after statement `i`, the
construction evaluates during statement `i+1` — so no value-flow analysis is
needed.

At run time, `bel_rc_reuse` checks the count. Three cases make the ruling safe:

1. **A uniquely owned block (count 1) is stashed, not freed.** The next
   same-kind `bel_agg_alloc` drains the one-slot stash. There is one slot per
   payload class and no global free list: the profile remains a function of the
   code, not of allocation history.
2. **A shared block (count > 1) falls back to an ordinary decrement.** Reusing a
   block another owner still reads would be a use-after-free; the `rc > 1`
   fallback is the correctness guard, not a missed optimization.
3. **A region block is never reused.** `bel_rc_reuse` returns early for a
   non-`NULL` region tag; a region's blocks die together by construction, and a
   reuse token whose candidate is region-tagged is discarded (design §7.3).

### Last-use update receivers are reusable

A record update reads its receiver: `bel_record_with` copies every field into
the fresh record, and stored slots gain their own owner through
`bel_store_update` (`dup` for an RC value). The receiver's own block is never
retained past the call, so a **top-level, last-use receiver is consuming** and
the finalize pass drops it after the update statement. That is what makes
`let b = a with ...` a reuse site: the old record's fields block is handed
straight to the new record's construction.

### The alias discipline

The update-receiver ruling is only sound with the alias discipline, and the
implementation states both guards:

- **A stored field that is the receiver or a child of it raises the count.** The
  store goes through `bel_store_update` / `bel_rc_dup`, so a construction such
  as `{ a | self = a }` leaves `rc > 1`; `bel_rc_reuse` then falls back to the
  decrement and frees nothing a live field still reads.
- **Any alias of the receiver in the body marks it escape.** `let y = a` sets
  the binding's escape flag (`Unproven`), so no drop — and therefore no reuse —
  is emitted at all. The ASan shared and alias fixtures pin both guards.

## The two-pool rule (C2-2)

The region tag is the dispatch key, and there is no third state and no retag:

> **A value is either region-owned (freed as a unit, never counted) or
> RC-managed (counted where shared, dropped at last use). Crossing the boundary
> is a copy at a named site.**

Every aggregate store dispatches on the tag:

- `bel_pool_store(a, v)` — the construction seam. A `NULL` destination copies a
  region value **out**; a non-`NULL` destination copies a foreign-pool value
  **in**; a value already owned by the destination pool is shared (a region
  shares intra-arena safely because the arena dies as one unit).
- `bel_store_update(a, v)` — the update seam (push/set/record_with). The old
  aggregate is still live, so an RC value is `dup`'d; a region value is copied
  across the boundary exactly as above.
- `bel_val_new_a(a, v)` — a child slot never inherits the source's region tag;
  it stores the pool-dispatched value and stamps the destination tag.

These are the fixes for the three C-1 §10.2 violations (`bel_record_with`,
`bel_map_set` / `bel_list_push`, `bel_val_new_a`). They are a correctness
prerequisite for arming reclamation: a region-owned aggregate must not hold an
RC child (its wholesale free would leave the child dangling), and an RC
aggregate must not alias a region child (the bump block's death would dangle
it). `TestTwoPool*` and the ASan `rc` modes drive both directions, including a
copy that outlives `free_region`.

## The TCB-shrink statement

**Memory management moved out of the runtime and into the compiler.** Before
C-2, the runtime allocated and never freed; the only alternative on the table
was a tracing collector — a root scanner, a write barrier, a heap layout, and a
collection policy added to `belay_rt`, which is a new audited surface. C-2 adds
no collector. It adds an **analyzer** in the compiler (`backend/rc.go`) and an
**emitter** that places `dup` / `drop` / `reuse` at statically chosen sites
(`backend/emit.go`), where the checker's nets already live.

The runtime's memory surface is now:

| Surface | What it is | Why the TCB does not grow |
|---|---|---|
| `bel_rc_dup`, `bel_rc_drop`, `bel_rc_reuse` | local count operations on one block | no traversal of the live set, no root scan, no policy |
| `bel_agg_alloc` + its one-slot-per-class stash | the RC allocation seam, drained by the next same-kind construct | bounded state; no global free list; the profile stays a function of the code |
| `bel_pool_store` / `bel_store_update` | the two-pool dispatch on the region tag | enforces the rule C-1 §10.2 already ratified; a copy, never a retag |

Lifetime **decisions** are all compiler decisions. The audited lifetime story
is therefore the analyzer proof plus four local primitives and two dispatch
functions — not a collector whose behavior depends on timing, heap pressure, and
a tuning parameter. The claim is evidence-backed, not asserted:

- `TestC2FoldBenchmark` — flat peak over 10^6 transitions, 2 aggregate payload
  mallocs, 999,999 reuse hits (§ below).
- `TestRCNoFreeByteIdentity` — the default and `BEL_RC_NO_FREE` builds produce
  byte-identical output: reclamation is a memory mechanism, not program
  behavior.
- The differential corpus — 114/114, byte-identical interpreted vs compiled.
- `TestASanRCSurface` — ASan + UBSan clean over the allocator, the pool
  crossings, and the reuse path; the armed-free build is the audited one.

What remains reasoned rather than mechanically proved is stated in the last
section; the shrink claim is about the **size and locality** of the audited
surface, not about having eliminated all residual assumptions.

## The benchmark (C2-3)

The claim is the **flat peak**, not a smaller constant factor. The design's fold
is `state(n+1) = handle(state(n), event(n))` over the review-desk state shape.
Because the compiled runloop does not exist until C-3, the benchmark drives the
emitted per-transition function from a test-only C harness
(`backend/testdata/c2/fold_harness.c`); the in-language fixture
(`review_desk_fold.belay`) pins byte parity with `belay run`. The harness is a
measurement driver, not a language feature.

Measured at N = 1,000,000 (`TestC2FoldBenchmark`):

| Arm | Peak RSS | Aggregate allocs | Payload mallocs | Stashes | Reuse hits |
|---|---|---|---|---|---|
| **compiled default** (`BEL_RC_FREE`, reuse armed) | **12,856 KB (~12 MB)** | 1,000,001 | **2** | 1,000,000 | **999,999** |
| compiled no-free (`-DBEL_RC_NO_FREE`) | **501,784 KB (~501 MB)** | 1,000,001 | 1,000,001 | 0 | 0 |
| interpreter baseline | 14,116 KB | — | — | — | — |

**Flatness:** the default arm is 12,856 KB at N = 100,000 and 12,856 KB at
N = 1,000,000 — a delta of 0 KB against an 8 MB tolerance. The no-free arm grows
by more than 20 MB above the default at 10^6 transitions, so the comparison is
not vacuous. Two payload mallocs total mean every transition after the first
reuses the previous state's block instead of allocating.

**The interpreter baseline is a different runtime, and is labeled as one.** It
is `belay run` on a bounded recursive fold: a tree-walking interpreter over Go's
heap, with every call frame live, capped by the interpreter's call-depth guard
(256; the measured fold runs K = 200). It is the only executable tracing-GC
reference the codebase has, and its 14,116 KB is reported with the depth-guard
caveat — it is **not** an RC measurement and is **not** graded as one. The RC
measurement is the compiled default's flatness; the analytic model in the design
(§8.2, §13.4) is the theory beside it.

## What C-2 deliberately does not prove

- **Deep payload reclamation outside reuse.** A plain drop frees the counted
  payload array; headerless strings, names, and child nodes are reclaimed only
  at a reuse site's metadata release. This is the narrow schema's stated
  boundary, not an unbounded leak in the fold's shape.
- **Ownership beyond freshness.** Parameters are always borrowed and a call
  result is owned only when the callee proves `ResultFresh`. A callee that
  consumes a parameter would need a consumed/borrowed summary pair; C-2 keeps
  the borrowed rule, which is sound and conservative.
- **Region memory is never traced or collected.** Wholesale free is the only
  reclamation; there is no per-object region free and no GC pass over a bump
  block.
- **Channels/tasks in the compiled tier.** They are interpreter-only today; C-3
  will bring the root registry, and the rules above reserve the seam.
- **Threads, atomics, compaction, and a user-facing `free`.** Each is a named
  refusal in the design (§10, §14), not an omission.
