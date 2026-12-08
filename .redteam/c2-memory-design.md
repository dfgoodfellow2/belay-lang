# C-2 — memory management: Perceus-style RC in the codegen, over a tracing GC

> **STATUS: DRAFT — NOT APPROVED.** Design note only, written 2026-12-02. **No repository change, no vault write, no dotfile touch; nothing under `Personal/belay` was modified and no code was generated.** This note is the gate the IT-5 chain names: **no decrement emission, no two-pool change, no RC in `belay_rt`** until the lead and user ratify §15. It rules the shape; it does not build it. **Standing directive honored:** every ruling below carries its *why* visibly — a ruling without its reason is not a ruling, it is a preference.

**Status:** DRAFT — NOT APPROVED (design note, 2026-12-02).
**Repo of record:** `~/Projects/Personal/belay` — cited from read-only recon only. **HEAD at recon: `28de864`** (C1-3a, the interpreter mints receipts).
**Deliverable owner:** implementation-specialist. **Decision owner:** the lead + user.
**Authorities read:** `.redteam/c1-identity-design.md` §10.1–§10.6 (the C-2 fork preview, the §10.2 RC↔arena ruling, the §10.3 B-0 prerequisite and its verdict); `.redteam/cycle-constructibility-probe.md` (the empirical NOT-CONSTRUCTIBLE verdict); the three two-pool violations (`backend/runtime/runtime.c` — `bel_record_with`, `bel_map_set`, `bel_list_push`, `bel_val_new_a`); `docs/MEMORY-AUDIT.md` (copy-on-boundary); `.redteam/memory-arc-design.md` §0, §1.1 (D-M-7), §2.6 (the memory arc's rejection of Perceus — which this note must answer, not ignore); `.redteam/iteration-arc-design.md` §1.3/§2.3/§3 (no loop-carried state; no closures); `.redteam/it5-runloop-design.md` §13 (the C-tier chain and the C-2 exit criterion); the Spec Preferences entries in `Obsidian/Brain/personal/systems/agent-findings.md:260–261` (the ratified direction, quoted in §0); `backend/runtime/belay_rt.h`, `backend/runtime/runtime.c`, `backend/emit.go`, `backend/collections.go`, `construct/program.go`, `construct/taint.go`, `construct/fnlike.go`.

---

## 0. The frame in one page

### 0.1 The ratified direction, quoted, and not relitigated

> **2026-12-02 — C-2 memory-management direction (user): 'definitely use the RC'** — the Perceus-style-RC-in-the-codegen fork is the user's chosen direction for C-2, over a precise tracing GC in `belay_rt`. Rationale ratified: RC is determinism-native (reclamation at deterministic program points), shrinks the C-1 TCB concern (the runtime nearly vanishes — memory management moves into the compiler where the checker's nets live), and matches the loop's fold-shaped state (FBIP in-place transitions). The cycle concern is CLOSED empirically (the cycle-constructibility probe: record-level cycles are NOT-CONSTRUCTIBLE — the value graph is a well-founded acyclic DAG by construction: functional record updates, non-recursive let, no mutation surface, operands-before-parent allocation; `.redteam/cycle-constructibility-probe.md`). Root-lifetime caveat: channel/task store contents stay ROOTS under RC (the one cross-store identity loop is rooted by `Gym.chans`, not leaked). Remaining engineering for the C-2 design session: the last-use analysis on shared mutable state across module boundaries (conservative counts where sharing is real — Lobster's middle path noted), the benchmark against the loop's real state shape, and the `bel_region`/`bel_val` region-tag dispatch fix as prerequisite (the three two-pool violations named in the C-1 note §10.2).
> — `Obsidian/Brain/personal/systems/agent-findings.md:261`

This note does not reopen *whether* RC. It rules *how*: where the counts live, what the analyzer proves, where it stops proving, what stays a root, how the pools are kept apart, how blocks are reused, how the claim is measured, and what C-2 refuses to do. The direction is the user's; the mechanics are the design's.

### 0.2 What this note decides, in seven positions

1. **Counts are maintained only where ownership is *shared*; the linear path carries no count.** The count word is reserved in the layout so both disciplines share one ABI (§3). This is the honest reading of "Perceus," not the slogan version, and §3 says why.
2. **The analyzer proves per-body linearity and whole-program ownership summaries; everything it cannot prove is *counted*, never leaked** — Lobster's middle path with the leak fallback removed (§4).
3. **The identity stores (channels, tasks, sessions) are explicit root containers, torn down wholesale**; there is no runtime-wide scan and no naive per-node counting across a store (§5).
4. **The region tag is the pool dispatch key: non-`NULL` is region-owned (never counted, never RC-freed); `NULL` is RC-managed; every cross-pool store deep-copies.** The three violations are prerequisites, not cleanups (§6).
5. **Reuse is site-directed (Perceus's token), not a global free list**; region blocks are bump-allocated and untouched by RC (§7).
6. **The claim is measured on the review-desk fold's real state shape**, against the interpreter's Go GC as the executable tracing baseline; allocation stays program-invisible and fuel-neutral (§8).
7. **C-2 does not add threads, does not collect regions, does not touch the interpreter tier** — and §10 explains why that independence is honest rather than convenient.

### 0.3 The one-page reason this is coherent with a language that "has no ownership surface"

`memory-arc-design.md` §2.6 rejected Perceus because it is *per-object free*, "the operation this design excludes," and because "Belay has no mutation and no ownership surface to hang that on." **That rejection was of a user-facing operation.** C-2 does not give the program a `free`; it gives the *compiler* a static analysis. The memory-arc's own boundary is exact: it refuses per-object free *in the application surface* because that needs a liveness proof the language cannot give to a programmer. Perceus is a compiler transformation over a language with immutable values (D-M-7: aliasing is unobservable). The application surface does not change; the emitted C does. **The refusal was of a verb; this is a codegen pass.** The note records the distinction here so a later reader does not think C-2 contradicts the memory arc. It also must satisfy D-M-7 rather than fight it: because aliasing is unobservable, the compiler is free to choose any reclamation schedule that preserves value semantics — which is exactly the license RC needs.

---

## 1. The mandate and the exit criterion

### 1.1 The chain row for C-2 (IT-5 §13, verbatim)

> **C-2 — precise GC** | A precise mark-sweep or copying collector over the tagged `bel_val` union (agent-findings 251: the union makes precise GC easy; no conservative scan, compaction possible); regions are never traced; GC-owned values are never held in regions (the two-pool rule) | A compiled **serve** loop is long-running; the current malloc-never-free leak is fuel-bounded (~64 B/tick), and a long-running serve invalidates that bound — exactly the trigger recorded 2026-12-01. GC before compiled serve, not after | A compiled loop processes N million events under a fixed heap cap without unbounded growth; the region/GC cooperation tests pass; interp-vs-C behavior is identical
> — `it5-runloop-design.md:516`

The row is written for the tracing-GC branch ("mark-sweep or copying"). The user's ratified direction replaces the *mechanism* with Perceus RC and keeps the *exit criterion* intact: **N million events, fixed cap, no unbounded growth, the two-pool tests pass, interp-vs-C behavior identical.** A C-2 that meets the criterion by RC is C-2. The note re-words the row's mechanism, not its proof obligation.

### 1.2 The trigger, restated

C-1 §7 leaves the runtime `malloc`-never-free and calls the leak honest because a compiled `run` is a short-lived, fuel-bounded process. **A compiled serve loop invalidates that sentence.** C-2 lands *before* C-3 because a compiled serve loop that leaks per event is a **miscompile** (IT-5 §13.1: "a C backend that accepts a loop and cannot mint, cannot drain, or leaks per event is a miscompile"). C-2's job is to make "leaks per event" false by construction, at deterministic program points, without adding a collector to the TCB.

### 1.3 Why RC and not the tracing GC the row names — the three ratified reasons, concretely

| Reason | What it means in this codebase | Where it bites |
|---|---|---|
| **Determinism-native** | Reclamation happens at statically known points in the emitted code, so the memory *schedule* is a function of the program, not of a collector's heuristics or a wall-clock trigger. The differential net and IT-5's replay equation want a memory story that cannot vary by run. | §8 (benchmark reproducibility), §11 (C-3 replay) |
| **Shrinks the TCB** | A tracing GC adds a collector, a root scanner, a write barrier, and a heap layout to `belay_rt` — a new audited surface. RC adds `dup`/`drop`/`reuse` primitives and an *analyzer* that lives in the compiler, where the checker's nets already are. The runtime's memory surface nearly vanishes. | §6 (the runtime stays small), §10.2 (C-1's audit artifact) |
| **Matches the fold-shaped state** | The runloop is `state(n+1) = handle(state(n), event(n))`. Each transition builds a new state and drops the old at a known point; FBIP reuse can make the transition in place. Refcounts follow the data; there is no heap scan to find the state. | §13 (the worked example), §12 (C2-3) |

The cycle objection — RC's classic weakness — is **closed empirically**, not assumed. §2.3 quotes the verdict and §4 turns it into the soundness argument.

---

## 2. The ground truth: what the runtime actually is

A design note that rules refcounts without reading `bel_val` would get the central question wrong. This section records the machine facts the rulings rest on.

### 2.1 `bel_val` is a by-value descriptor, not a heap object

```c
/* belay_rt.h:70–95 (abridged) */
struct bel_val {
    bel_tag tag;
    bel_arena *region;   /* NULL = RC/GC tier; non-NULL = region-owned */
    int64_t i; int b;
    char *s; char *label; char *path; char *content;
    bel_field *fields; int nfields;
    bel_val *items; int nitems;
    bel_val *keys; bel_val *values; int nmap;
    char *type_name; char *case_name;
    int64_t seq; bel_tag evtag; char *evs;
};
```

`bel_val` is **returned and assigned by value everywhere** (`static bel_val bel_record(...)`, `bel_val out = ...`). The heap objects are *not* the `bel_val`; they are (i) the arrays (`fields`, `items`, `keys`, `values`), (ii) the separately allocated child nodes (`bel_val_new_a` mallocs one `bel_val` per field/element), and (iii) the char buffers (`s`, names, `type_name`, …). A `bel_val` copy duplicates the descriptor; both copies point at the same blocks. **This single fact decides the counts fork (§3): a counter stored in the `bel_val` struct would be copied, not shared, and would therefore count nothing.**

### 2.2 The arena is a real bump allocator, and the tag is already the pool key

`bel_arena` is `{id, cap, used, base, alive}` (`belay_rt.h:36–41`); `bel_alloc(a, n)` selects `malloc` for `a == NULL` and the bump allocator otherwise (`runtime.c:85–90`); `bel_arena_free` resets the block with **no per-object free** (`runtime.c:286–303`). The `region` field is already in every header and is already threaded explicitly through every constructor. C-2 does not invent the pool boundary; it **enforces the one C-1 §10.2 already ruled** — and the violations in §6 are the places where the current code fails to enforce it.

### 2.3 The probe verdict, quoted, and exactly what it licenses

> **Overall verdict:** Record-level reference cycles are NOT-CONSTRUCTIBLE in Belay. For the C-2 fork: **Perceus-style RC is safe AS-IS for the language value graph — no E_CYCLE-at-the-store is needed, no style incentive, no value-model change.** Koka's situation (no cyclic mutable types) is Belay's, achieved structurally rather than by style.
>
> **The one qualifier**: the identity-store cross-store loop (a record holding a channel/task handle, sent into that channel) is ROOTED by `Gym.chans` — under a future RC, channel/task store contents must stay ROOTS (or be explicitly torn down), never handed to naive per-node counting.
> — `cycle-constructibility-probe.md:24–28`

**What the verdict licenses:** no cycle collector; a recursive `drop` terminates; "last use" is well-defined for the value graph. The decisive fact is that the graph is a **well-founded DAG**: sharing is real (`RecordValue.Fields` are pointers; `bel_record_with` shares unchanged payloads), but every edge points to a **strictly older** value (`evalConstruction` evaluates operands before allocating the parent; `let` is non-recursive; no mutation). A recursive drop therefore descends a strictly decreasing allocation order and cannot loop — the property that makes RC *sound* here where it is merely *pragmatic* in a language with cycles.

**What the verdict does not license, and C2-1 must close:** the probe's own named gaps — cross-**module** A→B→A, the spawn-boundary identity loop (code-read only), and **"the C backend's construction-order/shallow-copy discipline confirmation."** The last one is C-2's obligation: the proof rests on allocation-order discipline *in the emitted C*, not only in the interpreter. C2-1 ships a compiled-tier re-run of the probe's paths (§12) before it trusts the theorem. The verdict is empirical and HEAD-relative (`9865de8` at probe time); the note treats it as a load-bearing premise that must stay re-tested, not a one-time fact.

### 2.4 The three two-pool violations (prerequisites, with current lines)

The C-1 note cited recon-time lines (599 / 2675 / 2483). At HEAD `28de864` the same functions sit at:

| Site | Line at HEAD | The defect | § |
|---|---|---|---|
| `bel_record_with` | `runtime.c:848` | Copies headers with **shared payload pointers** and inherits `rec.region`; can smuggle another pool's payloads under one region tag. | §6.1 |
| `bel_map_set` | `runtime.c:2960` | Allocates with `bel_xcalloc` **regardless of `v.region != NULL`**, producing region-tagged values whose arrays live on the RC heap. | §6.2 |
| `bel_list_push` | `runtime.c:2768` | Same: `bel_xcalloc` ignores `v.region`. | §6.2 |
| `bel_val_new_a` | `runtime.c:106` | `*p = v` copies the whole header **including `region`**, so a slot in arena A can hold a value tagged arena B (or an RC value tagged as region-owned). | §6.3 |

These are not style defects. Each one breaks one of the two guarantees RC and the arena each depend on: **wholesale-free safety** (a region value's payload must never alias the RC heap) and **RC accounting** (an RC-looking block must actually be RC-owned). RC cannot be sound until they are fixed, which is why C2-2 is a correctness gate, not a cleanup.

---

## 3. Ruling 1 — where the counts live (the central fork)

**RULING.** Reference information lives **only where ownership is shared**. A block that the analyzer proves is linearly owned carries **no maintained count**: it is moved (ownership transferred) and freed at last use. A block that is genuinely shared — used twice, stored into a longer-lived structure, or crossing a boundary the analysis cannot resolve — carries a count in a **reserved word in its heap header**, maintained only at the `dup` and `drop` sites the analyzer inserts. The `bel_val` *descriptor* never carries the count, because the descriptor is copied by value and a copied counter counts nothing.

This is the honest form of "Perceus," and it matters that the note says so plainly, because the fork as often stated is not what the paper implements.

### 3.1 The fork table

| | Option | What it buys | What it costs | Verdict |
|---|---|---|---|---|
| **(a)** | **Always-paid inline count**: box every value so copies share a counted header; increment on every escape, decrement on every scope exit. | Trivially sound; no analysis to trust; every ownership transfer is counted. | Every value pays a header word *and* a heap indirection; every copy pays an atomic-free but cache-hostile touch; the fold's in-place transition pays a count touch per field. Defeats unboxing, which the current `bel_val` design relies on. | **Refused — taxes the linear 90% to protect the shared 10%, and its "inline" premise is false for a by-value descriptor.** |
| **(b-literal)** | **No count anywhere; copy on every share.** | Zero refcount traffic; dead simple. | Sharing is *real* (probe; `bel_record_with` shares unchanged fields), so every alias becomes a deep copy at every update; a fold over a map copies the map each event. Asymptotically worse than tracing. | **Refused — the probe proves sharing, not its absence.** |
| **(b′)** | **Perceus with `dup`**: count word reserved in the heap header; **maintained only at sharing sites**; `move` (no count) for linear values; `drop` at last use; `reuse` token where a drop immediately precedes a same-shape construct. | Linear path is count-free; the fold's unique-state transition can be in-place; shared children cost one increment, not a copy; one ABI covers both. | The analyzer must be sound (the whole point of §4); a missed `dup` is an under-count (caught by the debug invariant in §4.4). | **Adopted.** |

### 3.2 Why (b′), and why the brief's "no counter field" is corrected rather than repeated

The brief frames (b) as "NO counter field; the compiler emits standalone decrement/free calls at provably-last-use points." Two facts force a correction, and the correction is the design:

1. **A count in the `bel_val` struct cannot work** (§2.1). `bel_val` is a by-value descriptor; `bel_val b = a;` copies the struct. A counter in that struct would give each copy its own count, so the two copies would each think they own the block. To make an *inline struct* count shared, you must box every value behind a pointer — which is option (a)'s cost and undoes the unboxed representation the runtime already has. The count must live on the **heap block**, not in the descriptor.
2. **Sharing is real and structural.** The probe's value-model verdict is "DAGs, not trees," and `bel_record_with` (`runtime.c:877–888`) explicitly reuses `*rec.fields[j].val` for unchanged fields. A record update therefore produces two records pointing at the same child block. With no count and no copy, dropping the old record would free a child the new record still reads. So the choice is not "count vs no-count"; it is **"count at the sharing site vs copy at the sharing site,"** and `dup` is strictly cheaper than a deep copy.

Therefore (b′) is not a dilution of the ratified direction; it is the direction made executable. The determinism and TCB arguments survive intact: the *schedule* is still static (every `dup`/`drop`/`reuse` is a site the compiler chose), and the runtime's memory surface is still just four primitives (`bel_rc_dup`, `bel_rc_drop`, `bel_rc_reuse`, `bel_rc_alloc`) instead of a collector.

### 3.3 What "allocation at provably-first-use" means here

The brief's phrase is honored through the **reuse token**, not through deferred allocation. A constructor allocates at its source site; when the analyzer has just dropped a block of the same shape (the fold's `state(n)`), the constructor consumes the token and updates the block in place. This is Perceus's reuse analysis and the practical form of "materialize only when the value first becomes live." A general "float allocation to first use" pass is *not* required by this note and is not claimed.

### 3.4 The ABI consequence (one word, reserved)

The counted unit is the **shareable payload block** — the `fields` / `items` / `keys` / `values` arrays and the char buffers (a field name, `type_name`, `case_name`, `s`, …). A child `bel_val` node is owned by exactly one parent array and is **not itself counted**; dropping the node drops the payload it names, and the payload's count decides whether the bytes are freed. (A node is counted only in the one place the emitter aliases a node rather than a payload — a region store — and the analyzer knows which block each `dup` targets.) Scalars (`Int`, `Bool`, `Unit`, `Principal`) are unboxed values with no block and are never counted. The `uint32_t rc` word exists in every shareable payload header from C2-1 so a later optimizer that proves more sharing does not change the ABI. The runtime surface is four primitives — `bel_rc_dup(v)` (increment the payload block(s) `v` names), `bel_rc_drop(v)` (decrement; free and recurse when zero), `bel_rc_reuse(v)` (consume a just-dropped block for an in-place construct), and `bel_rc_alloc` (the RC-tier allocator) — and the analyzer chooses every call site. **Why four primitives and not a collector:** each is a local, auditable operation with no heap traversal of the live set; the TCB-shrink claim is exactly this surface, named. **Why reserve it even when untouched:** an ABI that appears only at the first counted site would fork the layout and every constructor; one reserved word keeps one layout and one audit surface, which is the TCB-shrink argument applied to the representation.

---

## 4. Ruling 2 — the conservatism boundary

**RULING.** The analyzer has exactly one job: prove, for each heap block at each program point, whether ownership is linear (one live reference) or shared (≥2), and emit `move`/`dup`/`drop` accordingly. **Where it can prove, it does not count. Where it cannot prove, it counts — it never leaks and never guesses linear.** The boundary is defined by the *kinds of position*, not by a heuristic threshold.

### 4.1 What the analyzer proves (the precise contract)

Run on the `construct` IR after monomorphization (so the call graph is whole-program and complete; the surface has **no closures or anonymous functions** — `iteration-arc-design.md:79`, "Belay has no closures"), the analysis computes:

| Proof | The claim | Why it is tractable here |
|---|---|---|
| **Per-body last use** | For each local binding, the last program point at which it is read on each control-flow path; a value whose last read is a move site is freed there. | `let`-only, no reassignment, no loop-carried state (`iteration-arc-design.md:158`), so a binding's liveness is a lexical interval per path. |
| **Per-function ownership summary** | For each parameter: *consumed* (callee owns and drops it) or *borrowed* (caller retains); for the return: *owned* (caller owns) or *borrowed*. Computed as a monotone fixpoint, like the existing whole-program signature pass (`construct/taint.go:253,371`). | Whole-program emission; recursion is handled by the fixpoint, and a recursive parameter that could alias is conservatively *borrowed*. |
| **Shared-field duplication** | At an update that reuses unchanged children (`bel_record_with`), whether the old aggregate dies at this site; if so, `reuse`; if not, `dup` the shared children, then `drop` the old. | The well-founded order makes "does the old die here" a local question over the access path, not a global reachability search. |
| **Escape** | Whether a value is stored into a longer-lived position (state, channel, task, DB store, session) or passed to a consuming parameter. | These are the enumerated retention sites; the copy-on-boundary table already lists them. |

### 4.2 The well-founded ordering *is* the soundness argument

State it once, because it is the whole reason RC is sound here:

> **Theorem (informal).** If (i) the value graph is a well-founded DAG (probe verdict), and (ii) every block's count equals the number of live owning references, then `drop` reaches zero exactly when the block is unreachable from any live root; and the recursive `drop` terminates.

The proof has four obligations, and each maps to a deliverable:

| # | Obligation | Where it is discharged |
|---|---|---|
| 1 | **No under-count.** Every additional live reference is a `dup` (or the value is deep-copied). | The analyzer (§4.1); a missed dup is a debug-invariant failure (§4.4). |
| 2 | **No over-count / no leak.** Every death is a `drop`; the last use emits it. | The analyzer; the benchmark's flat-RSS assertion (§8). |
| 3 | **Termination.** Recursive `drop` follows edges to strictly older values. | The probe's well-foundedness; re-tested in the compiled tier (§2.3). |
| 4 | **Roots are complete.** No live block is unreachable from an enumerated root. | §5's roots rule (locals, loop state, channel/task buffers, store copies, session rows). |

Obligation 3 is the one the probe buys and a tracing GC would not need; obligation 4 is the one the probe's *qualifier* warns about; obligations 1–2 are ordinary RC correctness, and the debug mode makes them observable rather than assumed.

### 4.3 What it counts conservatively (the boundary, by position)

| Position | Why it cannot always be proven linear | What the analyzer does |
|---|---|---|
| **A local read more than once on a path** | The second read extends liveness past the first; if both copies can escape, sharing is real. | `dup` at the second use; `drop` at the last. (If the first copy provably dies before the second, `move`.) |
| **A value stored into the loop state / a durable structure** | The state outlives the handler; the local may also still use it. | The store `dup`s; the state root owns one reference until the next transition drops the old state. |
| **A value passed to a parameter with no *consumed* proof** | The call could retain or alias it. | Treat as borrowed: caller keeps ownership, callee does not drop; if the callee *does* consume, the summary says so and the caller moves. |
| **A value captured by `spawn` / channel send / foreign args** | It crosses into a runtime-owned store (copy-on-boundary). | RC value → `dup` into the store's root list; region value → **deep copy** (§6). Foreign args are marshalled to bytes (a copy, no ownership). |
| **A recursive call that may alias a parameter** | The fixpoint cannot prove uniqueness through the cycle. | Conservatively borrow; the caller drops at its own last use. |
| **A value inside a region-tagged aggregate** | Never counted at all; region lifetime is wholesale. | Emit **no** `dup`/`drop`; the region's death is the only reclamation (§6, §7). |

This is Lobster's middle path with the part that matters changed: Lobster "skips ~95% of provable count adjustments" and inserts real counts elsewhere, with an exit-time report as a backstop. Belay does the same **but the backstop is a correctness invariant, not a leak report**: the analyzer's unproven cases are counted, so "elsewhere" is finite and explicit; the debug mode (`BEL_RC_DEBUG`) checks counts and reports residue, and the differential net catches behavior. **Why not just count everything?** Because always-paid counts are option (a) (§3.1), and the fold's in-place transition is the ratified win; counting the linear path would spend the win to avoid trusting an analyzer that the whole-program IR makes trustworthy. **Why not prove everything?** Because shared-mutable-record passes make some aliasing real and the proof would be a research project; the boundary is where the proof stops, and the count is the honest fallback.

### 4.4 The debug invariant (the backstop, made executable)

Under `BEL_RC_DEBUG`, every block carries its count and its pool tag; `bel_rc_dup`/`bel_rc_drop` assert count consistency (no dup of a zero-count block, no drop below zero, no drop of a region block, no dup of a region block), and a per-gym ledger asserts that the live block set at a quiescent point is exactly the root set. This is net 4 (sanitizers/audit) extended to memory: **ASan catches use-after-free; the ledger catches accounting drift.** A leaked block in a debug run is a *finding* (an over-count), not a permitted steady state — unlike C-1's reviewed leak budget, which C-2 retires for RC-class values.

---

## 5. Ruling 3 — the roots rule

**RULING.** Channel and task store contents (and `Gym.chans` / `Gym.tasks`) are **ROOTS**. There is no runtime-wide scan and no scanner thread. The identity stores are **explicitly-rooted containers**: the gym owns a root registry; a value stored into a channel buffer or task argument list is `dup`'d and recorded in that container's owned set; when the channel closes, it **drops every buffered element and frees the buffer wholesale**; when the gym tears down, it closes every channel/task in its table. The store's lifetime is the gym's lifetime; the channel's is shorter in practice.

### 5.1 Why roots, and not "just count the elements"

The probe found exactly one rooted cross-store loop: a record holding a channel handle, sent into that same channel (`cycle-constructibility-probe.md:16`). Under naive per-node counting, that knot never reaches zero. Under the roots rule, it does not need to: the channel's buffer is an owned set, and closing the channel drops the set. **The cycle is broken by teardown, not by counting** — which is the only honest use of a root set in an RC design, and exactly the caveat the ratified direction names ("channel/task store contents stay ROOTS under RC").

### 5.2 The root set, enumerated (completeness is obligation 4)

| Root | Owner | Reclaimed how | Why it is a root |
|---|---|---|---|
| **Locals + temporaries** | the emitted function frame | `drop` at last use / move | The analyzer's linear core. |
| **The runloop's threaded state** | the loop frame, rebound per event | the next transition drops the old state (or reuses it) | The fold's single accumulator; it *is* the live set. |
| **Channel buffers** | `Gym.chans` entry | channel close → drop elements, free buffer wholesale | Rendezvous/buffered sends must outlive the sender's statement. |
| **Task argument lists** | `Gym.tasks` entry | task completion/teardown → drop args | A task outlives `spawn` (copy-on-boundary today). |
| **DB store copies** | per-request scratch / session | request end → wholesale free; session end → drop | Copy-on-boundary already owns them (`MEMORY-AUDIT.md`). |
| **Session rows (C-3)** | the session table | expiry → drop row; restart → forget all | §11; the table is the C-1 principal table. |
| **Foreign decoded results** | the current frame | last use | They are ordinary values once decoded; a `Tainted` tag is a value property, not an ownership class. |

### 5.3 The teardown story, ruled

- **Channel close is the unit of reclamation.** In practice channels are per-request or per-session (short-lived), so the buffer's death is a deterministic, small, wholesale free — the same shape as a region free, applied to the store's element list. There is no "eventually the GC gets it."
- **Gym teardown closes every entry in order** (the table's iteration order is the deterministic insertion order), so a process exit under `BEL_RC_DEBUG` can assert the root set empties exactly.
- **A task that outlives its channel** is a store-lifetime question, not an RC question: the task's args are roots of their own entry; closing the channel does not free a value the task holds, because the send `dup`'d it into the buffer's set and the spawn `dup`'d it into the task's set. Two owners, two drops. **Why this is not a leak:** both owners are enumerated and both tear down; the count reaches zero when the later of the two dies.

---

## 6. Ruling 4 — the two-pool fix (prerequisites)

**RULING.** Carry C-1 §10.2 forward verbatim as C-2's pool rule, and make the three violations enforce it. **The region tag is the dispatch key.**

> **§10.2, quoted:** RC keys on the **`region` tag**:
> - **non-`NULL` ⇒ region-owned**: never retained, never decremented; freed wholesale as a unit.
> - **`NULL` ⇒ RC-managed**: retained/dropped by the Perceus discipline.
> - **All derived allocations dispatch on the tag**, so a region-owned aggregate never produces a GC-heap child.
> - **Every store into a region-owned aggregate is a deep copy**, mirroring the interpreter's `copy(v)` boundary.

### 6.1 `bel_record_with` (`runtime.c:848`)

**Defect.** It builds the output with `rec.region` and stores `nv` (which may be an RC-heap value, or a value from a different arena) via `bel_val_new_a(rec.region, nv)`, which copies the header — payload pointer and all — under the destination's tag. When `rec.region != NULL`, an RC-owned replacement value becomes a region-tagged field pointing into the RC heap: the region's wholesale free then leaves the RC heap intact (fine) but the region's field still points at an RC block that RC may free (dangling read), and RC's ledger never saw the reference (under-count if RC tries to free it, or leak if it cannot).

**Fix (dispatch on the tag).**

```c
bel_val bel_record_with(...) {
    /* destination pool = rec.region (may be NULL) */
    for each field j:
        nv = updated ? vals[i] : *rec.fields[j].val;
        if (rec.region != NULL) {
            /* region destination: share ONLY a value already in this arena */
            if (nv.region != rec.region) nv = bel_copy_value(rec.region, nv);
        } else {
            /* RC destination: new record and old record co-own; analyzer may
             * replace this dup/drop pair with a reuse token (see below) */
            nv = bel_rc_dup(nv);
        }
        ...
}
```

- **Region destination:** a value whose tag is already `rec.region` is shared *within* the arena — safe, because the arena dies as one unit. Any other value (RC-pool, or another arena) is **deep-copied in**; if the source is region-owned and dead, `E_REGION_DEAD`; if it is region-owned from a different live arena, still deep-copy (never retag — a retag is the smuggle). **Why the unchanged-field check matters:** it closes the case where an already-corrupt record propagates its cross-tag payload through a further update; the store re-establishes the invariant instead of trusting it.
- **RC destination:** the new record and the old record both own the unchanged children, so each is `dup`'d; the old record is dropped at its last use. If the analyzer proves the old record dies *at this site* and is uniquely owned, the emitter selects the **reuse** path (`bel_record_reuse`) instead and the dup/drop pair disappears (§7).
- **Why deep copy, not retag:** a retag would claim a block belongs to a pool it does not; the block's freeing would then be attributed to the wrong lifetime. The copy is the only operation that makes ownership true.

### 6.2 `bel_map_set` (`runtime.c:2960`) and `bel_list_push` (`runtime.c:2768`)

**Defect.** Both call `bel_xcalloc` for the new arrays regardless of `v.region`. A region-tagged map/list therefore owns arrays on the RC heap: the region's wholesale free frees the bump block but not those arrays (a leak that survives every region), and the RC ledger sees no ownership (it cannot free them either). Under RC this is simultaneously a leak and a missed count.

**Fix.** Replace `bel_xcalloc` with `bel_alloc(v.region, ...)`, and dispatch the inserted element:

```c
/* bel_list_push */
out.items = bel_alloc(v.region, (v.nitems + 1) * sizeof *out.items);
if (v.region != NULL) out.items[v.nitems] = bel_copy_value(v.region, x);
else                  out.items[v.nitems] = bel_rc_dup(x);   /* old list still owns it */

/* bel_map_set: same for keys and values; use bel_alloc(m.region, ...) */
```

**Why this ordering matters:** the array allocation must go to the same pool *before* the element is placed, because a region-owned list must never contain an RC pointer even transiently (a concurrent reader — or a debug invariant — must never observe the smuggle). The element is copied *into* the region, or `dup`'d *in* the RC pool.

### 6.3 `bel_val_new_a` (`runtime.c:106`)

**Defect.** `*p = v` copies `v.region` into the destination slot, so a slot allocated in arena A can hold a value tagged arena B. This is the header-copy smuggle that makes 6.1 and 6.2 possible.

**Fix.**

```c
static bel_val *bel_val_new_a(bel_arena *a, bel_val v) {
    bel_val *p = bel_alloc(a, sizeof *p);
    if (a == NULL) {
        /* RC pool: the slot owns an RC reference; never inherit a region tag. */
        *p = (v.region == NULL) ? v : bel_copy_value(NULL, v);  /* copy a region value OUT */
        p->region = NULL;
    } else {
        /* Region pool: the slot is region-tagged; a foreign-pool value is copied in. */
        *p = (v.region == a) ? v : bel_copy_value(a, v);
        p->region = a;
    }
    return p;
}
```

**Why "copy out" is allowed and "alias out" is not:** `bel_region_element_out` (`runtime.c:2789–2806`) already establishes the direction — reading a region element into the RC tier deep-copies it, so the result can outlive the region. `bel_val_new_a` must do the same at every store, not only at element reads. Copying *out* is the `a.copy` boundary the memory arc already defines; aliasing *out* is the dangling-read bug.

### 6.4 The parity obligation this creates

The interpreter achieves the same contract by **copy-on-boundary + checker refusals**; the compiled tier achieves it by **tag dispatch + deep-copy stores** (C-1 §10.2's parallel). The differential corpus must therefore pin the boundary explicitly: a program that uses a region and then reads/updates it must produce **byte-identical** allocation accounting receipts, wholesale-free ordering, and refusal codes across tiers. A divergence is a C-2 parity break even when stdout matches. **Why receipts, not just stdout:** the pool boundary is exactly the part the two tiers implement by different mechanisms, so stdout equality cannot prove it; the receipt is where the mechanism becomes observable without changing program semantics.

---

## 7. Ruling 5 — the reuse policy

**RULING.** Reuse is **site-directed** (Perceus's `reuse` token), decided by the compiler at the drop-then-construct site. A freed block is reused when the analyzer proves that the very next construction at that site has the same shape/size class; otherwise the block returns to the allocator. **No global free list in v1.** Region blocks are bump-allocated and never participate in RC reuse.

### 7.1 The fork

| | Option | What it buys | What it costs | Verdict |
|---|---|---|---|---|
| **(a)** | **Site-directed reuse only** (Perceus token) | Deterministic by construction; the fold's unique-state transition is in place; no new runtime state; nothing to audit beyond the four primitives. | Only reuses where the compiler can pair a drop with a construct; misses cross-site reuse. | **Adopted.** |
| **(b)** | **Global size-class free list** (LIFO) | Reuses across sites; fewer `malloc`s on allocation-heavy programs. | A new runtime structure (free lists, size classes, a policy) in the TCB; allocator state makes memory profiles depend on execution history; a bug in the list is a use-after-free the differential net may not see. | **Refused for v1.** |

### 7.2 Why site-directed, stated against the temptation

The determinism argument is easy to state and easy to misapply: *program output* is already deterministic under RC because programs cannot observe addresses (D-M-7). So a nondeterministic allocator would not change stdout. **The real reason is narrower and honest:** the benchmark's *memory profile* (peak RSS, allocation counts, reuse ratio) is a claim artifact (§8), and a global free list makes that profile a function of the program's allocation history and the environment's allocator — unreproducible across ASan builds and machines. A claim you cannot reproduce is not a claim. Site-directed reuse keeps the profile a function of the code. The second reason is TCB: a free list is a second lifetime mechanism to audit, and the narrow-kernel taste the user applies everywhere applies here.

### 7.3 The arena interplay

Region allocation is a bump pointer with a spatial bound (`runtime.c:206–238`); `bel_arena_free` resets it wholesale. RC never `dup`s, `drop`s, or `reuse`s a region block. A reuse token whose candidate is region-tagged is **discarded** (the region's allocator does not need it, and mixing the two would let a region block enter the RC free path — the smuggle §6 closes). **Why this is not a missed optimization:** a region's whole point is that its blocks die together; per-block reuse would reintroduce exactly the per-object lifetime the region exists to avoid.

---

## 8. Ruling 6 — the benchmark requirement

**RULING.** C-2's build proves the memory claim on the **review-desk fold's real state shape** and reports four numbers: peak RSS, total allocation bytes, live bytes at quiescence, and the proven-linear/counted ratio. The tracing baseline is the **interpreter's Go GC running the same event trace** — the executable stand-in for the thought experiment — with its caveats stated. Allocation is **not program-observable**, and the RC is **fuel-neutral**; both are hard constraints the differential net enforces.

### 8.1 What is measured, and against what

The fold is `state(n+1) = handle(state(n), event(n))` over the `ReviewDesk` shape (`it5-runloop-design.md:683–687`): a due list, a nested failure map, a proposal list. The compiled runloop does not exist until C-3, so the C-2 benchmark drives the **emitted `handle` ABI** from a **test-only C harness** under `backend/testdata/c2/` (a driver, not a language feature; it is compiled only by the benchmark target and is named in the audit as such). The harness loops `state = handle(g, state, synth(i))` for N = 10^6, threading state as an ordinary C local — which is precisely the RC ownership pattern C-3 will emit. **Why this is honest:** it benchmarks the generated code's ownership behavior (the thing C-2 changes), not a C-3 feature that does not exist; and C-3 replaces the harness driver with the emitted runloop and re-runs the identical measurement, so the number carries forward rather than being discarded.

The baseline is the **same trace through `belay run --events`** (the interpreter's gym fold, which exists). It is a tracing-GC reference in the only sense that matters: the same semantics, a real collector (Go's), and a measurable peak. **Caveats stated, not hidden:** Go's allocator, interface boxing of `Value`, and `GOGC` tuning mean this is not a controlled A/B of *our* GC vs *our* RC; it is the reference implementation's memory behavior, and the note says so. An analytic mark-sweep model is reported alongside as the theory.

### 8.2 The expected shape (the design's prediction, the build's measurement)

| Quantity | RC (predicted) | Tracing (predicted) |
|---|---|---|
| **Live bytes at quiescence** | `\|state\|` + `\|msg\|` | `\|state\|` + `\|msg\|` (same live set) |
| **Peak RSS** | flat after warmup: `\|state\|` + one transition's transient | sawtooth: grows to ~live × (1 + GOGC/100) before a cycle; peak ≈ 2× live at the default |
| **Allocation total** | grows with events (one transition's blocks, mostly reused) | grows with events; collection frees the garbage |
| **Peak determinism** | deterministic given N (site-directed reuse) | a function of GOGC and collection timing; not byte-reproducible |
| **Pauses** | none | stop-the-world/pacing per Go's collector |

The claim is the **flat peak**, not a smaller constant factor: under RC the old state dies at the transition's last use, so the live set never includes the history; under tracing the history is garbage until a collection, so the peak includes the floating garbage. §13 works this through on the desk's actual fields.

### 8.3 Allocation is not observable — the argument

A Belay program cannot observe allocation because it cannot observe addresses, pointers, identity, or a heap size (D-M-7: "aliasing is unobservable… no pointer or identity surface except channel/task handles"). There is no allocation-introspection builtin; rendering is structural; equality is structural. Reuse is likewise unobservable: whether a block is recycled or freshly `malloc`'d produces the same values. **Therefore RC changes neither the language's observable semantics nor its output bytes.** The differential corpus is the proof obligation: every fixture must be byte-identical across tiers after C-2, including the region receipts (§6.4).

### 8.4 Fuel neutrality — the constraint that keeps the differential net meaningful

The runtime charges fuel for region allocation (`runtime.c:348–350`) and the interpreter charges per `let` and per call; **GC-tier `malloc` is already fuel-invisible.** RC must preserve that: `dup`, `drop`, and `reuse` charge **zero** fuel, and ordinary allocation keeps its current (zero) charge. **Why this is non-negotiable:** if RC charged fuel, an `E_FUEL` boundary could move differently between tiers, and the differential net would report a "divergence" that is really a memory-mechanism artifact. Fuel is a *deterministic program budget*, not an allocation meter; the note forbids conflating them. The corpus catches any violation because fuel exhaustion is observable and byte-compared.

---

## 9. Ruling 7 — the RC↔arena interaction (carried forward)

**RULING.** §6 is the pool rule, and it is C-1 §10.2 carried forward without amendment. Restated as C-2's invariant:

> **A value is either region-owned (freed as a unit, never counted) or RC-managed (counted where shared, dropped at last use). Crossing the boundary is a copy at a named site. There is no third state and no retag.**

**Why carrying it forward is the right move rather than re-deriving it:** the two-pool contract was already ratified as a prerequisite in C-1 §10.2, and the interpreter already implements its other half (copy-on-boundary). C-2's contribution is to make the *compiled* half true (the three violations) and to make RC respect the tag. Re-deriving the boundary would risk a second, subtly different rule — the exact failure mode of two implementations of one contract.

---

## 10. What C-2 does NOT do

| Not done | Why it is refused, stated | Where it goes |
|---|---|---|
| **Threads / atomic counts** | A shared count across threads needs atomics, a memory ordering, and a concurrency model. Adding atomics now would be a design decision without a consumer — the concurrency arc's to own, not C-2's to prejudge. RC is single-threaded and says so. | the concurrency arc (named; not on the C-tier chain) |
| **A collector for region memory** | Regions are wholesale-freed by construction; tracing them would reintroduce the per-object lifetime the arena exists to avoid, and would let the GC touch region memory (violating the two-pool rule). | never — this is a permanent refusal |
| **Any change to the interpreter tier** | Go's GC continues to own interpreter values. See below. | never for v1 |
| **A cycle collector / `E_CYCLE`** | The probe closed constructibility; a cycle collector would be a tracing GC by another name, against the ratified direction. The root caveat (§5) is the only cycle-like case, handled by teardown. | re-open only if a future surface admits cycles (a new mutation primitive would) |
| **Compaction / a moving heap** | RC does not move blocks; a move would invalidate raw pointers in the emitted C and the region tag. | not on the chain |
| **A user-facing `free`** | The memory arc's permanent refusal (D-M-5); C-2 is a compiler pass, not a verb (§0.3). | never |

### 10.1 Why "the interpreter's GC continues" is honest, not convenient

The interpreter is the **reference**; the compiled tier is the **artifact**. The differential net is meaningful only if the reference is *semantically* identical and *mechanically independent*: if the reference used the same RC, a bug in the analyzer would be invisible to the oracle (both sides wrong the same way). Keeping Go's GC on the reference side makes the C-side RC falsifiable. **This is the honesty argument:** the two memory stories are independent *by design*, because the oracle must not share the mechanism under test. It is not that the interpreter "gets away with" a GC; it is that the interpreter's job is to define behavior, and behavior is memory-mechanism-independent. Stating this plainly prevents a later reader from treating the divergence as debt.

---

## 11. The C-3 relationship

**RULING.** Compiled serve needs C-2's RC to be sound for long-lived loops, and the C-3 session store rides the same handles and the same root discipline.

- **Soundness for long-lived loops.** A serve loop runs unbounded events with a bounded root set. RC's peak is `|state| + one transition`; the benchmark (§8) proves the flatness. C-2 is therefore C-3's memory prerequisite, exactly as C-1's identity is C-3's mint prerequisite — the chain order is not ceremonial.
- **The session store rides the same handles/table.** C-1 §3.4 already says the principal table is per-process and forgotten on restart; C-3's session store is that table with a transport adapter. Under RC, a session's *state values* (not just the handle) are roots: the session row owns them, expiry drops the row, restart forgets all. **Why this composes:** the root registry is the same mechanism as channels (§5.2), so C-3 adds a container to an existing root set rather than a new memory model.
- **The replay equation.** IT-5 requires byte-identical replay; RC's deterministic schedule is what makes the memory side of replay reproducible (the GC's schedule would not be). C-3 inherits that property from C-2 rather than re-establishing it.

---

## 12. The build order

| Step | Deliverable | The gate it must pass | Why this order |
|---|---|---|---|
| **C2-1** | The analyzer (per-body last use, whole-program ownership summaries) + `dup`/`drop`/`reuse` emission + the **well-founded soundness proof** written down + the compiled-tier re-run of the probe paths. | A linear program frees at last use; a shared program counts correctly; `BEL_RC_DEBUG` ledger is clean; the probe's paths are NOT-CONSTRUCTIBLE in the *emitted* C too. | The soundness argument is the thing everything else trusts; it lands first so a later failure is a bug, not a design question. |
| **C2-2** | The three two-pool fixes (`bel_record_with`, `bel_map_set`/`bel_list_push`, `bel_val_new_a`) + the region parity fixtures. | No region-owned aggregate holds an RC child; no RC aggregate aliases a region child; receipts identical across tiers. | RC cannot be sound while the pools can smuggle; the fix is a correctness prerequisite, not an optimization. |
| **C2-3** | Site-directed reuse + the fold benchmark (the test-only C harness + the in-language per-transition fixture). | Flat peak RSS over N = 10^6; the four numbers reported; the tracing baseline measured with caveats. | Reuse is a performance property; it is proven only after correctness (C2-1) and pool integrity (C2-2). |
| **C2-4** | The docs: `docs/MEMORY-AUDIT.md` gains the RC section; the TCB-shrink statement; `.belay-audit` updated; the analyzer's proof and the benchmark numbers are the audit artifact. | The claim "the runtime nearly vanishes" is written down with the four primitives and the analyzer named. | A claim is only true if the audit exists; C-1 §8.4 set that discipline. |

**A note on parallelization (a small fork, δ.i):** C2-2 is independent of C2-1 and is a correctness prerequisite for turning on *any* free; if the user prefers, C2-2 may start in parallel with C2-1, but C2-3 must not land until both are green. The table's order is the safe default, not a hard barrier.

---

## 13. Worked example — the review-desk fold under RC

### 13.1 The state and the transition

`ReviewDesk` (`it5-runloop-design.md:683–687`): `due: List<Due>`, `failures: Map<StudentId, Map<SkillId, Int>>`, `proposals: List<Proposal>`. Take a `GateFailed(s, k, i)` event → `note_failure(d, s, k, i)`:

```
n = d.failure_count(s, k) + 1          # a borrow: reads two nested maps, returns an Int
n < 3  -> d.record_failure(s, k, n)    # nested map update: outer map, inner map, one Int
n >= 3 -> d.flag_review(s, k, [i])     # proposals list append
```

### 13.2 Where the counts land

| Value | Ownership at entry | At the update | At the handler's return |
|---|---|---|---|
| `d` (old state) | **root**, owned by the loop frame | last use is the update call | `drop` (or reuse), after the new state is bound |
| `d.due` (unchanged) | owned by `d` | `dup`'d into the new state, or moved if `d` is reused | stays at count 1 |
| `d.failures` outer map | owned by `d` | a new outer map shares the other students' inner maps (`dup` each) and the old outer map is dropped | old outer map count → 0; shared inner maps count 1 |
| the changed inner map | owned by the outer map | a new inner map shares the other skills; the changed `Int` is unboxed (no count) | old inner map count → 0 |
| `msg` (`GateFailed(s,k,i)`) | **root**, owned by the event frame | borrowed by the handler | `drop` after the handler |
| `i` (Int) | scalar | unboxed, no count | — |

### 13.3 What reuses (the FBIP win)

At `record_failure`, the old outer map and the old inner map are dead **at the update site** (their last use is the construction of the replacements). The analyzer pairs the `drop` with the `bel_map_set`/`bel_record_with` construction and emits a **reuse token**:

- `drop(old_inner)` → `bel_map_reuse(old_inner, s, n)` updates the block in place; **zero allocation** for the inner map.
- `drop(old_outer)` → `bel_map_reuse(old_outer, s, new_inner)` updates the outer block in place; **zero allocation** for the outer map.
- The unchanged students' inner maps keep count 1 and are shared, not copied.
- The unchanged `due` list is **moved** (not `dup`'d) because the old state is dead; ownership transfers to the new state.

**Net allocation for the transition: zero** for the maps, in the common unique-state case. If the old state is *not* uniquely owned (e.g., a diagnostic or an audit path still holds it), the analyzer falls back to `dup` the shared children + allocate + `drop` the old — correct, just not in place. **This is the calibrated statement of the "FBIP in-place transitions" rationale:** in-place when unique, counted when shared, never wrong.

### 13.4 Peak memory over N events

| Point | RC live set | RC peak | Tracing live set | Tracing heap (illustrative) |
|---|---|---|---|---|
| after event n | `\|S(n)\| + \|msg\|` | `\|S(n)\| + transient` | same | live + floating garbage |
| event n→n+1 | `S(n)` + new blocks, then old dropped | **flat** across n | same live, garbage grows until a cycle | sawtooth up to ~2× live |
| quiescence | `\|S(N)\|` | `\|S(N)\|` | `\|S(N)\|` | after a final collection, `~\|S(N)\|` |

The **shape** is the claim: RC's peak is a function of the *state*, tracing's peak is a function of the *state plus the garbage since the last cycle*. The C2-3 harness fills the constants (bytes, N, GOGC); the note does not invent them. **What would falsify the claim:** peak RSS growing linearly in N, or a `BEL_RC_DEBUG` ledger that does not empty at quiescence — either is a C2-1/C2-3 finding, not a design nuance.

### 13.5 The tracing thought-experiment, concretely

The same 10^6-event trace through `belay run --events` (the interpreter's gym fold) gives the executable baseline. Its heap peak is governed by GOGC: at the default 100, the collector targets ~2× the live set before a cycle, and the *timing* of the peak relative to events is not reproducible. That is the honest contrast: **RC's peak is tight and deterministic; the tracing GC's peak is a tuning parameter and a schedule.** The note claims the former, measures it, and does not claim a smaller constant than the measurement shows.

---

## 14. Honest refusals, consolidated

| Refusal | The reason, stated | Where it goes |
|---|---|---|
| Always-paid counts (option a) | Taxes the linear path and misreads a by-value descriptor (§3.1). | never (unless profiling proves the analyzer wrong) |
| Copy-on-share (b-literal) | The probe proves sharing is real; copying each alias is asymptotically worse than tracing (§3.1). | never |
| A global free list | Unreproducible memory profiles + a second lifetime mechanism in the TCB (§7.1). | a later measured need, with its own audit |
| Runtime-wide scan / root scanner | It is a tracing GC by another name; the identity stores are enumerable roots (§5). | never for C-2 |
| Cycle collector / `E_CYCLE` | Constructibility closed empirically; a collector contradicts the ratified direction (§10). | re-open only with a new mutation primitive |
| Threads / atomics | A concurrency-arc decision, not a memory-mechanism one (§10). | the concurrency arc |
| Interpreter tier change | The oracle must not share the mechanism under test (§10.1). | never for v1 |
| Per-object `free` in the surface | The memory arc's permanent refusal (D-M-5); C-2 is a compiler pass (§0.3). | never |

---

## 15. Decisions requested

Each row has a recommendation so a "yes" is a word.

| | Decision | Recommendation | If refused |
|---|---|---|---|
| **(α)** | **Where the counts live.** (a) always-paid inline counts; (b-literal) no count, copy-on-share; (b′) Perceus with `dup` — a reserved count word on the heap block, maintained **only** at sharing sites, no count on the linear path. | **Adopt (b′).** It is the executable form of "Perceus," keeps the fold's in-place transition, and one ABI covers the counted and uncounted cases. The brief's "no counter field" is corrected: a count in the by-value `bel_val` descriptor cannot be shared (§3.2). | (a) is sound but pays on every value and misreads the representation; (b-literal) deep-copies every alias and is asymptotically worse than tracing. If refused, the note must be re-ruled rather than silently diverged. |
| **(β)** | **The conservatism boundary's shape.** (i) *Minimal*: count at every boundary, prove nothing interprocedurally — simplest, most counts; (ii) *Middle*: prove per-body linearity + whole-program consumed/borrowed summaries; count where unproven; **never leak** — Lobster's path with a correctness backstop; (iii) *Maximal*: full interprocedural uniqueness inference. | **Adopt (ii).** The whole-program, closure-free IR makes the summaries cheap (`construct/taint.go` is the precedent), and "count where unproven" is the honest fallback. (i) throws away the FBIP win; (iii) is a research project for the 5% the middle path already counts safely. | (i) is a correct fallback if the analyzer slips; (iii) should be a later optimization, not this build. The boundary must be written down either way (§4.3). |
| **(γ)** | **The reuse policy.** (a) site-directed Perceus token only; (b) a global size-class free list. | **Adopt (a).** Deterministic, no new runtime state, and the fold gets its in-place transition. | (b) buys cross-site reuse at the cost of a second lifetime mechanism and non-reproducible memory profiles; it would need its own audit and a measured need. |
| **(δ.i)** | **The build order's parallelism.** Keep C2-2 (two-pool fixes) strictly after C2-1, or start it in parallel? | **Keep the table order, allow C2-2 to start in parallel, forbid C2-3 until both are green.** The fixes are independent of the analyzer and are a correctness gate for turning on any free. | Strictly serial is safe; the only cost is schedule. |
| **(δ.ii)** | **The benchmark driver.** A test-only C harness over the emitted `handle` ABI (the recommended route, because C-3 does not exist yet), or defer the end-to-end number to C-3 and ship only an in-language per-transition microbenchmark at C-2. | **Ship both:** the harness for the N-million fold, the in-language fixture for parity, and label the harness as a test driver (not a language feature). C-3 re-runs the same measurement through the emitted runloop. | Deferring the end-to-end number to C-3 leaves C-2's claim unmeasured at its own gate; the harness is the honest way to measure the generated code now. |
| **(δ.iii)** | **Fuel neutrality (a constraint, not a fork).** `dup`/`drop`/`reuse` charge zero fuel; ordinary allocation stays fuel-invisible. | **Confirm.** It is what keeps the differential net from reporting a memory-mechanism artifact as a divergence. | If RC charged fuel, the `E_FUEL` boundary would move between tiers and the oracle would become ambiguous; this should not be refused. |
| **(δ.iv)** | **The tracing baseline's honesty.** Use the interpreter's Go GC as the executable tracing baseline (with stated caveats), plus an analytic model — or model a hypothetical mark-sweep only. | **Use the interpreter, caveats stated.** It is the real reference implementation and the only executable tracing baseline; an analytic-only comparison would be a thought experiment with no oracle. | An analytic-only baseline is weaker but not wrong; it should be labeled as a model, not a measurement. |

**One smaller confirmation, recorded so it does not resurface:** the `bel_val` ABI gains **one reserved `uint32_t rc` word** in aggregate headers at C2-1, even though the linear path never touches it — one layout, one audit surface, no ABI fork later (§3.4).

---

*End of note. DRAFT — NOT APPROVED. No repository change; no code generated. Ratification of §15 unblocks C-2's build order: C2-1 the analyzer + decrement emission and the written soundness proof → C2-2 the three two-pool fixes → C2-3 site-directed reuse + the fold benchmark → C2-4 the docs and the TCB-shrink statement. C-3 (compiled serve) remains a separate design session, and its session store rides the handles and roots this note defines.*
