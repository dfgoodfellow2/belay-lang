# The Memory Arc — confined regions and an opt-in arena

> **STATUS: DRAFT — NOT APPROVED.** Design note only, written 2026-11-30. No repository change; no code has been generated from this note. The arc opens with this note: the lead and user ratify §3 and §6 before any batch starts. Nothing under `Personal/belay` was modified during recon — read-only at `3640f02`.

**Status:** DRAFT — NOT APPROVED (design note, 2026-11-30).
**Repo:** `~/Projects/Personal/belay` @ `3640f02` (T-4, "the time capability"), read-only recon; this pass wrote nothing under the repo.
**Vault:** `topics/programming/security-first-agent-first-language-design.md` — session 80, the memory-model arc, at **1479–1497**; the **2026-11-29 aliasing correction** at **1498**; Q4 (memory safety, under discussion) at **681**; the stale "No manual memory" line at **1786**. `topics/programming/security-first-agent-first-language-manifest.md` carries the same stale line at **162**.
**Inputs (read-only):** `interp/rowstore.go` (the `RowStore` seam, 28–64; `scopeExpiredAt`/`scopeVisible`, 82–107); `interp/scratchdb.go` (`Update` 115–145, the retention point; `Row` 72–95; `RowsFor` 160–172; `RowFor` 220–230); `interp/gym.go` (`callDBInner` 803–945; `rows`/`rows_for` 824–857; `update_for` 904–925; `capabilityMethods`/`methodSignature` 549–620); `check/scope.go` (`checkScopeWiden` 1149–1198; `checkScopeEscape` 1200–1212); `check/check.go` (`checkFlowAt` 1479–1500); `check/defaults.go` (the sealed-default register); `backend/runtime/runtime.c` (`malloc`-never-free, 14; `bel_xmalloc`, 31); `backend/runtime/belay_rt.h` ("allocation is arena-free", 11); `backend/collections.go` (15); `docs/BUILTINS.md` (generated); `cmd/belay/verbs.go` (18–62); `interp/interp.go` (fuel, 13–17, 244, 304–340); `cmd/belay/serve.go:52` (`serveMaxFormBytes = 1 << 20`); `docs/DATA-PLANE-AUDIT.md` (the boundary pattern).
**Deliverable owner:** implementation-specialist. **Decision owner:** the lead + user.
**Scope:** the memory-model arc named by session 80 and corrected 2026-11-29: GC default untouched; an opt-in, confined, quota-bounded region capability; the checker's one-directional escape rule; the C backend's real bump allocation; container phasing. **Not in scope:** replacing the GC, a borrow checker, per-object free, raw byte pointers in application code, real threads (a consumer, not this arc), cross-region copies, a process-wide heap quota.

---

## 0. The frame in one page

**One decision, one mechanism, one rule.**

- **The decision.** The GC stays the default and is untouched. Agents never think about memory unless they opt in. The arena is an **opt-in capability for measured tasks** — per-request scratch, per-task work, a parse pass, a render buffer — not a new default and not a replacement.
- **The mechanism.** **Confinement, not ownership.** A region-allocated value cannot escape its region's lifetime; the checker refuses the escape at check time. That is the `DbScope` one-directional pattern already shipped (`check/scope.go:1149–1198`: a scope may be used and derived, never widened, returned, or stored), not a borrow checker. Session 80's founding claim — "single ownership comes for free from no-shared-mutable-state" — is **false** and is superseded: immutable values can still be aliased (Go slices/maps/pointers, C shallow copies). The correction is exact: *aliasing is unobservable at the language level* (no mutation primitives, structural equality/rendering, no pointer or identity surface except channel/task handles), so wholesale-free regions need confinement, not ownership (design.md:1498).
- **The rule.** **The two-pool cooperation rule.** The GC never traces region memory. Regions never hold GC-owned values unless copied. The pools share no bytes: a value is either GC-owned or region-owned, and crossing between them is a copy at a named boundary.

**The surface.** `ArenaCapability` — the same skeleton as `Db`, `Time`, and `Fs`: a world-declared authority whose `new(quota)` mints an **`Arena` handle that IS the region's identity** (a witness, not a strategy object). The handle carries three verbs: `alloc(sz)` (the size is checked against the region's remaining bound), `free_region()` (wholesale, O(1), deterministic), and nothing else. There is **no per-object free** — not in v1, not later. The handle itself is sealed and confined: it cannot be forged, widened, or extended from outside.

**Why this is the right shape, in one sentence.** Per-object allocation is safe (each size is a spatial check), per-object free is the impossible operation (it requires proving a negative about unobservable aliasing), and the region is the one unit whose death the escape check *can* prove — so the free granularity is the whole region, the GC remains the per-object answer (paid in tracing), and the arena is the design that avoids the liveness question entirely (paid in confinement, refunded as an O(1) deterministic free).

**What the arc buys, honestly.** Three things of different sizes:

1. **A contract and a checker** that make region misuse unwritable — the piece that must exist before any backend can be trusted.
2. **The C backend's longevity** — today every value is `malloc`'d and never freed (`runtime.c:14`, `belay_rt.h:11`, `backend/collections.go:15`), so a long-running C program leaks per request. Regions are the smallest fix that stays memory-safe.
3. **The foundation for region containers and real threads** — the per-task region is the unit a real-thread runtime needs, and it needs no borrow checker.

It buys **little for the Go interpreter's throughput** in v1: the host GC already collects the request's scratch, and `a.copy` is one copy, not an allocation-site builder. The interp milestone is the contract, the diagnostics, and the registry — not a speedup. Saying otherwise would oversell it.

---

## 1. The pulled record — decided, and open

### 1.1 The locked items (ratified 2026-11-30; grounded in session 80 + the 2026-11-29 correction)

| # | Locked | The claim | Provenance |
|---|---|---|---|
| **D-M-2** | **GC default, arena opt-in** | "The default is GC. Agents never think about memory unless they opt in." The arena is for measured tasks; no default path changes. | design.md:1482 |
| **D-M-3** | **Spatial safety, verbatim** | "An arena allocated with 1024 bytes cannot write byte 1025 of any other memory. Writes beyond a region's bounds must be structurally impossible, checked at allocation and not trusted to the callee." "Region-bounds enforcement is a named design requirement of this arc." | design.md:1490–1492 |
| **D-M-5** | **The surface, no per-object free** | `arena_new / alloc / free_region`; per-object `free` is excluded permanently, not deferred. | design.md:1498 |
| **D-M-6** | **Confinement, not ownership** | A one-directional escape check of the `DbScope` pattern; **no borrow checker, ever**. | design.md:1498; `check/scope.go:1149–1212` |
| **D-M-7** | **Aliasing is unobservable** | Immutable values may be aliased; the language cannot observe the alias. Therefore ownership cannot be inferred, and free must be region-granular. | design.md:1498 |
| **D-M-8** | **C backend: bounds, not promises** | The emitted allocator re-checks every bound; the checker's proof is an optimization, never the safety mechanism. The memory-safety rows must stay NOT-APPLICABLE on C. | design.md, session-82 block ("bounds, not promises") |

Two further decisions govern delivery and are recorded here but are not part of the six:

- **D-M-1 — the tracking spelling.** Region membership is **flow-tracked in the checker** (zero new type syntax; the region-in-type spelling arrives with containers). Recommendation in §3.9; the ratification question is §6 Q-A.
- **D-M-4 — the slicing.** ① copy-on-boundary → ② the interp capability → ③ the C backend → ④ containers (b) and the open-problem phase (c). §5.

### 1.2 The open problems (named, not solved)

1. **Deep region tags inside containers.** The analogue of deep taint: a `List<Row>` whose element is region-allocated has no place on the element type to carry the region. v1 forbids the case; phase (b) gives the container the region; phase (c) is the deep-tag research. This is the correction's last sentence and the arc's hardest problem (design.md:1498).
2. **Copy-on-boundary in the Go gym.** The correction names `ScratchDB.Update` as retaining a program-owned `*RowValue`; recon confirms it: `Update` merges the program's field map into a new row and stores it (`scratchdb.go:135–144`), and `Row` hands `d.overrides[id]` back out (`72–78`). Both directions alias. This must be fixed **before** any region exists, because the store is the first retention site that would outlive a region.
3. **Region threading through the C constructors.** Every C value constructor is currently region-less; adding an optional arena parameter is a whole-emitter change (`backend/runtime/runtime.c`, `backend/emit.go`). Explicit threading, not an ambient context (Odin's mistake).
4. **Checked size arithmetic + a per-region quota (CWE-770).** The session-82 scorecard's exact edge: "no memory quota (CWE-770 — allocation is fuel-accounted, not capped)". The quota is spatial safety's allocation half.
5. **The `region_id` debug tag.** Without it, use-after-free in the interpreter is an aliased Go value with no diagnostic. The tag is what makes the gym's failure loud.
6. **No surface syntax.** There is no grammar for the capability yet; `arena_new` is a design name, and the dotted surface (`arena.new`) is a proposal (§3.2), not a parsing fact.
7. **Q4 is still under discussion.** design.md:681 records memory safety as "Under discussion … Lean GC-first … regions later." This note *narrows* Q4 (GC remains; the borrow-checker question is answered "no" for this surface) but does not close it: the process memory cap, real-thread transfer, and the C GC-less default remain open.
8. **The manifest drift.** "No manual memory" at design.md:1786 and manifest.md:162 was never superseded by session 80. It is now half-true: *unmanaged, ambient* manual memory stays deliberately not needed; a confined, opt-in, quota-bounded region capability is not that. The correction is proposed in §6 Q-I and belongs to this arc's docs batch.

Named futures, deliberately not in this arc: cross-region copies, region transfer across threads (`iso`-like move), a process-wide heap quota, and a region-aware GC that traces from region roots.

---

## 2. Best-in-class survey

The survey question: *how do real systems give a program manual or region memory without losing the safety the language already has, and what does each model prove?* The design borrows mechanisms, not slogans.

### 2.1 Go's arena proposal — the cautionary tale

Go proposed an experimental `arena` package (issue #51317, 2022, behind `GOEXPERIMENT=arenas`): `arena.NewArena()`, `arena.Alloc[T](a, x)`, `a.Free()`. The review declined it. The reason is the whole lesson: `Free` is documented "the arena must not be used after Free", and *that promise is the one the compiler cannot check*. Go's escape analysis is a performance heuristic, not a soundness proof; it cannot enumerate the aliases of an allocated pointer, so it cannot prove non-escape. The API therefore rested on the caller's discipline — the exact class Belay exists to eliminate.

**What Belay takes:** the shape (an explicit arena object, typed allocation, wholesale free) and the diagnosis. **Belay's answer is the escape check Go could not retrofit:** a new language can make non-escape a check-time property because it controls every retention site from commit one. Go could not, because a decade of code already aliases freely.

### 2.2 Java 22 FFM — the closest shipped proof of coexistence

JEP 454 (final in JDK 22, March 2024) ships `Arena.ofConfined()`, `ofShared()`, `ofAuto()` and `MemorySegment`. A segment has **spatial bounds** (`byteSize()`, checked `asSlice(offset, size)`) and **temporal bounds** (the arena's scope); `Arena.close()` is structural; a use after close throws `IllegalStateException`, and a confined arena touched from another thread throws `WrongThreadException`. This is arena + GC coexistence, shipped, **with a GC still running**: the arena is an explicit, confined allocation context beside the managed heap, and crossing is an explicit copy (`MemorySegment.copy`).

**What Belay takes:** the coexistence proof, the spatial-bounds check on every access, the structural close, and the "explicit bridge" discipline. **What Belay rejects:** runtime-only temporal safety. Java's use-after-close is a runtime exception; Belay's escape check refuses the escape at check time and keeps the runtime tag as a belt, not the mechanism.

### 2.3 Cyclone — regions + types, proved, at an annotation cost

Cyclone (AT&T/Bell Labs, 2001–2006) added region-based memory management to a C dialect: `region` declarations, `mkregion`/`rmregion`, region types, and a type-and-effect system that proved **no dangling pointers** for well-typed programs (Grossman et al., "Region-Based Memory Management in Cyclone", PLDI 2002; "Cyclone: A Safe Dialect of C", USENIX 2002). The proof is real and the annotation burden is real: the programmer writes region names and effects throughout, and inference is limited.

**What Belay takes:** the proof that a region discipline can be *typed and sound*, and the one-directional containment idea. **What Belay rejects:** annotation-heavy effect syntax in the default surface. Belay's v1 keeps the region in the checker's flow state, not in the type text (D-M-1), and adds the type spelling only where containers need it.

### 2.4 MLKit / Tofte–Talpin — the dream, and why it is not v1

Tofte and Talpin's region inference ("Implementation of the typed call-by-value λ-calculus using a stack of regions", POPL 1994) infers regions and their lifetimes for a whole program, and MLKit is the compiler that proved it practical. It is the dream: no annotations, regions placed by the compiler, stack-like lifetime discipline.

**What Belay takes:** the long-term hint source. Once a program uses an arena, the checker could *suggest* a region boundary the agent did not choose (an `--obligations`-style hint, not a silent rewrite). **What Belay rejects for v1:** whole-program region inference as the mechanism. It is compile-heavy, it changes allocation behavior silently (the opposite of "the signature is the review surface"), and it is a research project, not a milestone.

### 2.5 Zig — the right shape, the absent safety

Zig passes `std.mem.Allocator` explicitly and ships `std.heap.ArenaAllocator`; the arena's `free` is a no-op and only `deinit()` releases the whole region. The shape is right: allocator-as-capability, explicit at the call site, wholesale free only.

**What Belay takes:** the handle-as-witness shape, and the confirmation that per-object free is not merely hard but *not offered* by a serious arena. **What Belay rejects:** the safety model. Zig's `alloc(u8, n)` trusts the caller's size arithmetic, and `deinit()` followed by a use is undefined behavior the compiler does not prevent. Belay's spatial requirement is exactly the stronger claim (D-M-3): checked at allocation, not trusted to the callee — and the escape check is what Zig's type system does not attempt.

### 2.6 Koka / Perceus — per-object RC, excluded by our surface

Perceus (Reinking, Xie, de Moura, Leijen, PLDI 2021) gives Koka garbage-free reference counting with reuse: precise, deterministic per-object drop. It is excellent — and it is **per-object free**, which is the operation this design excludes, because it needs per-object ownership accounting and a drop decision at every site. Belay has no mutation and no ownership surface to hang that on.

**What Belay takes:** the determinism goal (an arena free is deterministic too). **What Belay rejects:** the mechanism. RC is the per-object answer this language does not want to ask for.

### 2.7 Odin — rejected

Odin's allocator is an implicit context parameter (`context.allocator`); `arena_alloc` and `make` use it. It is ergonomic and it is **ambient**: allocation authority is a global-ish context, and the size arithmetic is trusted. The owner's requirement is the opposite: "checked at allocation and not trusted to the callee."

**What Belay takes:** nothing at the mechanism level. **What Belay rejects:** ambient allocator context and trust-the-callee. The handle is an explicit parameter, and the size check is structural.

### 2.8 The decision table

| Model | Mechanism | What it proves | What it costs | Belay's use |
|---|---|---|---|---|
| **Go arena** (declined) | explicit `Arena`, typed `Alloc`, `Free` | nothing statically about escape; runtime promise | safety rests on "do not use after Free" | **rejected**; its failure is the arc's thesis — the escape check is the retrofit Go could not make |
| **Java 22 FFM** | `Arena` + `MemorySegment`, confined/shared/auto, structural `close` | spatial + temporal bounds at runtime; thread confinement | runtime exceptions, not check-time refusal | **adopted as the coexistence proof**; spatial bounds and structural close copied; temporal safety moved to check time |
| **Cyclone** | region types + effects, proved | no dangling pointers for well-typed programs | annotation burden, limited inference | **adopted**: sound region discipline, one-directional containment; syntax not copied |
| **MLKit / Tofte–Talpin** | whole-program region inference | inferred regions and lifetimes | compile-heavy, silent allocation changes | **future hint source**, not the v1 mechanism |
| **Zig** | allocator parameter + `ArenaAllocator` | nothing about escape; wholesale free only | size arithmetic and lifetime are the caller's | **adopted**: handle-as-witness, wholesale free; **rejected**: trust-the-callee |
| **Koka / Perceus** | per-object RC with reuse | deterministic per-object liveness | ownership accounting at every site | **rejected**: per-object free is the excluded operation |
| **Odin** | ambient `context.allocator` | nothing structural | ambient authority, trusted sizes | **rejected**: ambient + trust-the-callee |
| **Belay's synthesis** | sealed `Arena` handle + checker escape rule + per-allocation quota + runtime tag | non-escape (check time), spatial bound (every allocation), wholesale death (O(1)) | one capability, one verb set, one check rule | **this arc** |

---

## 3. The language design, made precise

### 3.1 The two objects

The capability family has exactly two objects, and they are different in kind:

- **`ArenaCapability`** — the world-declared *allocator authority*. It is the same skeleton as `Db`/`Time`/`Fs`: it must be provided by the target world (`E_WORLD` otherwise), it is a parameter, and a program cannot obtain one ambiently. One capability may mint many regions (Q-B).
- **`Arena`** — the handle returned by `new(quota)`. It is **the region's identity**, a witness: an unforgeable, sealed token naming one region, its quota, its used bytes, and its liveness. It is stronger than Zig's allocator parameter because the type is sealed and the escape rule is checked; it is not a strategy interface a program can implement.

`Arena` is a sealed Base opaque head, in the `Principal`/`Session` family: there is no literal, no constructor, and no `impl` (a program that tries to name one is `E_REGION_FORGE`, the mirror of `E_IDENTITY_FORGE`).

### 3.2 The interface

```belay
# The world declares the authority; there is no ambient allocator.
world backend {
  capability ArenaCapability: ArenaFactory
  capability Db: DbRead
  capability Fs: FsReadWrite
}

interface ArenaFactory {
  new(quota: Int) -> Arena          # design name: arena_new(quota)
}

interface Arena {
  alloc(sz: Int) -> T               # the primitive; T by context (see Q-D)
  free_region() -> Unit             # wholesale, O(1), deterministic
  # free(x)  — deliberately absent. There is no per-object free, ever.
}
```

The checked (dotted) surface, as an agent writes it:

```belay
fn export(p: Principal<Student>, db: DbRead, arena: ArenaCapability)
    -> Reply<String, DbError> {
  let a: Arena = arena.new(4 * 1024 * 1024)   # explicit quota, or omit for the sealed default
  let rows: List<Row> = db.rows_for(p)
  let doc: String = a.copy(join_names(rows))  # region-owned bytes: alloc(len) under the hood
  let head: Row = a.copy(rows.first()?)       # a flat record, deep-copied into the region
  let out: String = doc ++ " (" ++ head.name ++ ")"   # copy-out: an ordinary constructor
  a.free_region()                             # O(1); `doc` and `head` are dead
  Reply.ok(out)
}
```

Three things about this surface are load-bearing:

1. **`alloc(sz)` is the primitive, `copy(v)` is the front door.** `alloc` is the quota-enforcement point: it reserves `sz` bytes, checks `sz >= 0`, `sz <= max_alloc`, and `sz <= quota - used`, then charges fuel. `copy(v)` is the typed constructor most code uses: it deep-copies a flat value into the region by computing its size and calling `alloc`. Application code never writes raw bytes, never does pointer arithmetic, and never sees a `RegionBuf` it can index — the lead brief's "typed allocation, never raw bytes" is enforced by the surface, not by a convention.
2. **Allocation site decides ownership, not value lineage.** The default allocator is the GC, so an ordinary constructor *always* produces a GC value. `doc ++ " ("` allocates fresh GC bytes even though `doc` is region-owned. Copy-out therefore needs no special verb: any ordinary constructor copies. Only `a.copy` produces a region-tagged value. This one rule makes "the pools share no bytes" true by construction.
3. **No per-object free is visible in the type.** `Arena` has two verbs. There is nothing to type, autocomplete, or copy from a forum that frees one object.

### 3.3 Why per-object free is impossible (the teaching section)

This is the section to give a user who asks "why can't I just free it when I'm done?"

**The GC's contract is reachability, not liveness.** At runtime, a reachable pointer and a dangling pointer are the same bits. `free(p)` must answer a question about the *future*: "will any reference to `p` ever be used again?" That is a negative claim about every alias of `p` — including aliases the language cannot see. Go copies slice headers into maps; C copies structs by value; a channel send copies a value while the sender keeps its own. The language has no pointer equality, no identity surface, no way to enumerate the aliases (design.md:1498). So the compiler cannot enumerate them, and the runtime cannot distinguish "the last reference" from "one of an unknown number of references."

**"The GC patrols" secretly means moving the check to runtime, where it is too late.** The GC does not prove liveness either. It preserves *reachability* — it keeps what is reachable and lets the unreachable die — and "reachable" is an over-approximation of "will be used." That is the right trade for an automatic collector, because a false positive (keeping garbage) costs memory, while a false negative (freeing live data) is corruption. Per-object manual free inverts the trade: a false negative is exactly what `free` does. So a safe per-object free can only be a *promise* — "the caller will not use it again" — and the promise is the bug class.

**The region avoids the question.** An arena never asks whether one object is dead. It asks whether the *whole region* is dead, and a region's contents share one lifetime and one witness (the sealed handle). The checker can prove "no region-tagged value flows out of the enclosing body" with the same one-directional rule that proves "no `DbScope` is returned" today. That proof is a *positive* fact about the program's flows, not a negative fact about unseen aliases. So the free granularity is the whole region — **the one unit the escape check can prove dead.**

**Stated as the design's two answers:**

| Question | Answer | Paid in |
|---|---|---|
| "When is *this object* dead?" | the GC (reachability, not liveness) | tracing |
| "When is *this region* dead?" | the escape check at check time; `free_region` at run time | confinement, one check rule |

The arena is not a better GC and not a faster `free`. It is the design that does not ask the unanswerable question. Per-object **allocation** is fine — each size is a spatial check, local and decidable. Per-object **free** is the impossible operation, so it is not in the surface.

### 3.4 The escape refusal

The rule is one-directional, exactly the `DbScope` shape:

- **Allowed:** reading a region value; deriving a new GC value from it by an ordinary constructor (a copy); allocating into the region; `free_region`.
- **Refused:** *retaining* a region value past the region's free — return position, a field of a GC record, a container element (phase a), a channel send, a spawn argument, a DB write, an audit record, or any untyped/opaque destination.

The untyped/opaque refusal is copied verbatim from `checkScopeWiden`'s fail-closed branch (`check/scope.go:1165–1182`): a destination whose type is not explicit may copy the value into something that outlives the region, so it is an escape, not a permission.

```belay
fn make_name(a: Arena) -> String {
  let s: String = a.copy("hello")   # s is region-tagged @a
  s                                  # E_REGION_ESCAPE: returning it outlives free_region
}
```

```text
E_REGION_ESCAPE  app.belay:14:3  in fn make_name
  `s` is allocated in region `a` (arena.new at app.belay:8) and cannot be returned:
  returning it would outlive `a.free_region()`.
  next moves:
    - return a GC value built from it: `s ++ ""` (an ordinary constructor copies)
    - or take the caller's arena `b: Arena` and return/allocate into `b`
    - or call `a.free_region()` inside this body and return a copy first
```

```belay
fn store(a: Arena, cache: Cache) -> Cache {
  let s: String = a.copy("hi")
  Cache(name: s)                     # E_REGION_ESCAPE: a GC record would retain region bytes
}
```

The checker also tracks a region's **liveness per program point** inside the owning body: after `a.free_region()`, any read of a value tagged `@a`, and any `a.alloc`, is `E_REGION_DEAD` at check time. Across a branch join, a value is dead if any path freed it (fail closed). This catches the common use-after-free statically; the runtime tag (§3.6) is the belt for what the checker cannot see.

In v1, region values also may **not cross a call boundary** (Q-J): they are body-local, which is what keeps the check rule to one body and the surface free of type syntax. A helper takes the `Arena` and allocates inside; it cannot hand a region value back. Phase (b)'s `R<@a, T>` is what lifts that limit.

### 3.5 The quota

The quota is spatial safety's allocation half and closes CWE-770 **for region memory**. Three enforcement points, one sealed register:

1. **Declaration.** `arena.new(quota)` validates `0 < quota <= RegionQuotaCeilingBytes`. A constant quota is checked at check time (`E_REGION_QUOTA`); a symbolic one is a runtime refusal. An omitted quota takes the sealed default with a loud preamble line.
2. **Per allocation.** `alloc(sz)` checks `sz >= 0`, `sz <= RegionMaxAllocBytes`, and `sz <= quota - used` (the subtraction form avoids the overflow case; the session-82 "overflow guards on the fast Int path" is the precedent). A refusal is `E_REGION_QUOTA` naming the region, the requested size, and the remaining bound.
3. **Static fold (a fast path, never the mechanism).** Along straight-line allocations with literal sizes, the checker folds `used + sz` against the literal quota and reports the refusal at check time. Symbolic sizes become an obligation (`belay check --obligations`, kind `runtime`) and are enforced at run time. The C backend enforces every case, proved or not (D-M-8).

The sealed defaults live in `check/defaults.go`, the register that already pins `ArgonMaxMiB` and `SessionTTLMaxSeconds`, and follow its rule: a default is a maintainer decision, pinned by a test, not a tuning constant.

```go
// check/defaults.go — sealed region posture (proposed)
const (
    DefaultRegionQuotaBytes   = 1 << 20   // 1 MiB: the form/frame bound, one region
    RegionQuotaCeilingBytes   = 64 << 20  // 64 MiB: hard ceiling; a policy cannot exceed it
    RegionMaxAllocBytes       = 1 << 20   // one allocation may not exceed 1 MiB
)
```

Preamble, always printed when a region exists:

```text
  region: arena_new quota 1 MiB (sealed default) — 0/1048576 bytes used, id 1
  region: arena_new quota 8 MiB (declared at app.belay:42) — 0/8388608 bytes used, id 2
```

**What the quota does not close.** GC-owned memory still has no cap: a program that never opts in is exactly as it is today. The quota introduces the *mechanism* (a declared, enforced byte cap with a public error); extending it to the managed heap, or to the process RSS, is a separate item. Say "CWE-770 closed for region memory," not "closed."

### 3.6 The region registry and the `region_id` debug tag

- **IDs.** A monotonic `uint32`, assigned at `new`, **never reused**. A wrap is a refusal (a process that has minted 2^32 regions has a different problem). The ID is printed in the preamble and appears in every region diagnostic.
- **The registry.** The gym holds `regions map[regionID]*region{id, quota, used, alive, site}`. `free_region` sets `alive = false` and releases the backing store; it does not delete the entry, so a later use can name the ID and both sites.
- **The tag.** In the interpreter, a region-tagged value is a `*regionValue{id, v}` wrapper (or an equivalent side table); every read unwraps and checks `alive`. A dead read is `E_REGION_DEAD` naming the region, the allocation site, and the free site. In C, the tag is a `uint32_t` in the value header (or a `bel_arena *`), and the liveness check is compiled in for debug builds and out for release — the **bounds** check is never compiled out.
- **Purpose.** The tag is the answer to "is use-after-free detectable in the deterministic interpreter?" Yes: the registry makes it a loud, reproducible `E_REGION_DEAD`, not an aliased Go value that silently does the wrong thing. §6 Q-F.

### 3.7 The two-tier runtime

**Go interpreter — region-tagged values, a registry, copy-on-boundary.**

- `Arena` is a `gym`-held object; `new` registers a region and returns a sealed handle value; `alloc` checks and charges fuel; `free_region` marks dead.
- Region values are wrappers; reads check liveness; ordinary constructors produce GC values (the copy-out rule).
- **Retention sites copy.** The interpreter's own store, channels, tasks, and audit log must never retain a region-tagged value. §6 Q-K audits every site; `ScratchDB.Update` is the known one (`scratchdb.go:135–144` merges the program's values into the stored map; `Row` hands the stored pointer out at `72–78`). Milestone ① fixes it independently of arenas.
- The interp's win is the contract and the diagnostics; the host GC still owns the heap.

**C backend — real bump allocation, explicit threading, bounds not promises.**

```c
typedef struct bel_arena {
  uint32_t id;             /* the debug tag; never reused */
  size_t   cap, used;
  unsigned char *base;
  int      alive;
} bel_arena;

void *bel_arena_alloc(bel_arena *a, size_t n) {
  if (!a->alive)                 bel_panic_region(a->id, "alloc after free_region");
  if (n > a->cap - a->used)      bel_panic_quota(a->id, n, a->cap - a->used);
  void *p = a->base + a->used;
  a->used += n;
  return p;
}

void bel_arena_free(bel_arena *a) {
  if (!a->alive) bel_panic_region(a->id, "double free_region");
  a->alive = 0;
  free(a->base);
  a->base = NULL;
  a->used = a->cap = 0;
}
```

Values carry `bel_arena *region`; **every constructor takes the arena explicitly** (the emitter threads the region from the `Arena` binding — no ambient context, no global). The union of the two rules is the D-M-8 claim: the checker's proof is an optimization; the emitted allocator re-checks every bound and fails closed. **Honest limit:** the C backend's default path is still `malloc`-never-free (`runtime.c:14`, `belay_rt.h:11`); a program that never opts into a region still leaks per request. Regions unlock *long-running C programs that use them*, and nothing more.

### 3.8 What wholesale death means for the user

`free_region()` is one operation with one meaning: **everything allocated in the region becomes invalid at once.** There are no destructors (Belay has none), no finalizers, no per-object callbacks, and no ordering to reason about. The free is O(1) and deterministic — it does not interact with the GC, it cannot trigger a pause, and it runs at the same point on every execution.

The user's obligation is the dual: choose region boundaries where *"all of it dies together" is true*. A request body, a parse pass, a render buffer, a task's working set — yes. A cache that outlives one request — no (that is GC memory or a longer-lived region). The checker enforces the lifetime; it cannot enforce that the boundary is *useful*. That is a design judgement the agent makes and the reviewer reads, and §4 says so.

### 3.9 Containers: the three phases

**(a) v1 — region values are forbidden inside containers.** A `List`, `Map`, `chan`, or `task` element may not be region-tagged:

```belay
let s: String = a.copy("hi")
let xs: List<String> = [s]        # E_REGION_CONTAINER
```

The reason is the deep-tag problem, named and not solved: the element type `String` has no place to carry `@a`, so the escape check cannot see a region value that has been tucked into a list and then returned. The diagnostic names the open problem and the two escapes (copy out, or keep it local). Nested containers inside a copied record are the same refusal.

**(b) next — region-typed containers.** The container carries the region, monomorphically:

```belay
let xs: R<@a, Row> = a.list<Row>()      # every element lives in `a`
for x in xs at_most(1024) { ... }        # the iteration arc's bounded walk
```

The container's type names its region, so the escape check is shallow again: an `R<@a, T>` cannot escape `a` any more than a single `@a` value can. This is where the type spelling (D-M-1's second form) earns its syntax, and where `for x in region` from the iteration arc becomes the natural walk.

**(c) research — deep region tags.** Every value carries its region through arbitrarily nested containers; the deep-taint analogue. It needs per-element tags that survive opaque element types, a variance/containment rule, and an inference story. Named, not scheduled.

### 3.10 The tracking spelling (D-M-1), both forms

**Form 1 — flow-tracked membership (recommended for v1).** The region lives in the checker's flow state, exactly as `DbScope` derivation does today (`checkFlowAt` calls `checkScopeWiden` before the flow rule, `check/check.go:1479–1500`). No new type syntax, no grammar change, no annotation burden.

```belay
fn build(a: Arena) -> Unit {
  let s: String = a.copy("hi")        # checker side table: s ↦ @a
  let t: String = s ++ "!"            # t is NOT tagged: `++` allocates in the GC (a copy)
  print(t)                            # OK: print retains nothing
  let r: Row = a.copy(Row(id: 1))     # r ↦ @a, flat record
  a.free_region()                     # OK: s and r die here; t survives (it is a copy)
}
```

Sketch of the checker state (one side table and one expression tag, not a type rewrite):

```text
Symbol{name: "s", type: String, region: @a}      # bound at `let`
exprRegion(call to Arena.copy)  = region-of(receiver)
exprRegion(call to ordinary ctor) = GC            # copy-out, always
exprRegion(if/dispatch)         = join(arms)      # @a wins over GC (fail closed)
sink(return|field|container|send|spawn|db|audit):
    if exprRegion(v) != GC  ->  E_REGION_ESCAPE
```

**Form 2 — the region in the type (arrives with containers).** The value's type names its region:

```belay
type Cache = R<@a, Row>              # or R<'a, Row>, if the lexer prefers a lifetime glyph

fn build(a: Arena) -> R<@a, Row> {
  a.copy(Row(id: 1))                 # legal: the return type names the same region
}

fn use(b: Arena) -> Int {
  let c: R<@b, Row> = build(b)       # the caller supplies the region; no widening
  c.id
}
```

Honest note: `@a` is **a region identity value, not a lifetime in the Rust sense.** There is no subtyping, no variance, no borrow tracking; the rule is containment (a value may flow only where the same region is named), checked one-directionally. No borrow checker appears in either form. The type form exists because a container needs somewhere to put the tag; it is not a new ownership system.

**Why flow first.** Zero new syntax; the escape machinery is already written; and the type form cannot name a region that is a local `let` binding without new generic surface. Flow is the smaller, monotone addition (no prior program changes), and it carries v1's whole surface.

### 3.11 What is explicitly NOT in the arc

A borrow checker; per-object free; raw byte buffers or pointer arithmetic in application code; a GC replacement; region inference as the default mechanism; cross-region copies; region transfer across threads; a process-wide heap quota; a region-aware GC that treats region pointers as roots; and any change to the default (non-arena) allocation path. Each is named, not silently dropped.

---

## 4. The agent-first story

### 4.1 What the agent writes

The agent writes one capability parameter and two-to-four lines:

```belay
fn export(p: Principal<Student>, db: DbRead, arena: ArenaCapability)
    -> Reply<String, DbError> {
  let a: Arena = arena.new(4 * 1024 * 1024)
  let rows: List<Row> = db.rows_for(p)
  let doc: String = a.copy(join_names(rows))
  let out: String = doc ++ ""
  a.free_region()
  Reply.ok(out)
}
```

The signature says the memory behavior: tile `arena: ArenaCapability` is the review surface for memory, the way `p: Principal` is the review surface for identity. The body is the policy: one region, one boundary, one free.

### 4.2 What the compiler catches

1. **`E_REGION_ESCAPE`** — a region value returned, stored in a GC record, sent, spawned, written, audited, or passed to an untyped destination. The hint names the region's `new` site and the three next moves.
2. **`E_REGION_QUOTA`** — a quota above the sealed ceiling, a non-positive quota, or an allocation that cannot fit. Constant cases at check; symbolic cases as obligations plus a runtime refusal.
3. **`E_REGION_CONTAINER`** — a region value in a container in v1, naming the deep-tag open problem.
4. **`E_REGION_DEAD`** — a read or `alloc` after `free_region()` in the same body (check time), or a dead-region read at run time (the registry belt).
5. **`E_REGION_FORGE`** — an attempt to name or construct an `Arena` outside `arena.new`.

Each is one error with one next move, and the loop is shallow: add the arena, copy in, copy out, free. An agent that has never seen the language can recover from the diagnostic text alone — the house contract.

### 4.3 What the compiler does not catch (the honest list)

- **The boundary choice.** The checker proves the region dies with its body; it cannot prove the body is the right lifetime. An arena around a cache is legal and wrong. Review reads the signature and the `new` site.
- **The runtime allocator's arithmetic** beyond the belt. The checker proves constant cases; the C allocator re-checks all of them, but its own bookkeeping is audited code, not a proof (the same boundary as the SQL driver).
- **Deep containers.** v1 refuses them; an agent that needs one must wait for phase (b) or copy out.
- **Use-after-free in a release C build.** The liveness tag is debug-only; bounds stay. Stated in the docs and in the C tier's preamble.
- **GC memory.** No quota applies to the default path. A program that never opts in is exactly as capped as today (not at all).
- **What v1 buys.** In the Go interp, the arena is a contract and a diagnostic surface, not a speedup; `a.copy` is one copy. The throughput win is the C backend's, and the ergonomic win is phase (b)'s.

---

## 5. The milestone plan

Gate for every milestone: `gofmt`, `go vet`, `go test ./...`, the corpus (68/68), the differential matrix, no changed verdict on any existing program (rule 8, monotone), `docs/BUILTINS.md` regenerated from `belay verbs --markdown`, and the docs batch in the same commit range.

### M-arc① — the copy-on-boundary fix (no language change)

Fix the retention site the correction names, before any region exists.

- `ScratchDB.Update` (`scratchdb.go:115–145`) must deep-copy the program's field values into store-owned values; `Row`/`Rows`/`RowFor`/`RowsFor` (`72–95`, `98–108`, `160–172`, `220–230`) must copy out rather than hand `d.overrides[id]` or the generated row's pointer to the caller.
- `gym.callDBInner`'s `rows`/`rows_for` (`gym.go:824–857`) build a `ListValue` of `*RowValue`; the list is a GC container, so it is legal for GC memory — the fix is that the pointers must not alias store state.
- Audit every other program-owned retention point in the interpreter (§6 Q-K) and fix or document each.

**Exit criteria.** A Go test mutates a handed-in/handed-out row after the call and proves the store is unchanged; a Go test mutates the store after a `Row`/`Rows` read and proves the program's value is unchanged; all seven `RowStore` methods are copy-in/copy-out; the corpus and the differential matrix are unchanged; no surface change, no new diagnostic.

### M-arc② — the interpreter `ArenaCapability`

`arena.new`/`alloc`/`free_region` + the quota + the escape checks + `region_id`.

- The world declaration and `E_WORLD`; the sealed `Arena` head and `E_REGION_FORGE`; `capabilityMethods`/`methodSignature` entries (`gym.go:549–620`).
- The checker: the flow tag, the sink rule, the liveness-per-point rule, `E_REGION_ESCAPE`/`E_REGION_QUOTA`/`E_REGION_CONTAINER`/`E_REGION_DEAD`; `check/defaults.go` carries the three sealed constants and their pinning test.
- The gym: the registry, the wrapper, the preamble line, fuel charging per allocation, the debug `E_REGION_DEAD`.
- Fixtures: `testdata/arena/` positives (copy in, read, copy out, free) and negatives (escape, quota, container, dead, forge), each with a `.belay.expect` sidecar.

**Exit criteria.** All five diagnostics fire on their fixtures and none fires on the positives; `check` and `run` agree on every fixture; a quota-exceeding run is `E_REGION_QUOTA` with the region id; a use-after-free is `E_REGION_DEAD` naming both sites; the preamble shows the quota and the source; `docs/BUILTINS.md` contains the three verbs and no `free`; the corpus is green; no existing program's verdict changes.

### M-arc③ — the C backend's regions

Real bump allocation, region-tagged values, constructor threading, bounds-not-promises.

- `bel_arena` and `bel_arena_alloc`/`bel_arena_free`; the region tag in the value header; every constructor takes `bel_arena *` and the emitter threads it from the `Arena` binding; `bel_xmalloc` stays for non-region values.
- `bel_panic_region`/`bel_panic_quota` are fail-closed, never silent; the release build keeps the bounds checks and drops the liveness check, and the docs say so.

**Exit criteria.** Differential parity with the interpreter on every arena fixture (values, diagnostics, fuel parity); a test allocates to the quota and reads `E_REGION_QUOTA`; a test frees and a debug build reads `E_REGION_DEAD`; an ASan/valgrind run of the arena fixtures shows no out-of-bounds and no leak **for region-allocated memory**; the emitted source contains no per-object free; non-arena programs emit byte-identical C.

### M-arc④ — containers (b), then the open-problem phase (c)

- **Phase (b):** `R<@a, T>` containers (`a.list`, `a.map`), the shallow escape rule, `for x in xs` over a region container, the C representation, and the type-spelling diagnostics. Exit: the container escapes are refused; the walk matches the iteration arc's bounded semantics; differential parity.
- **Phase (c):** a design note only — deep region tags as the deep-taint analogue, with the variance and inference questions named. No implementation.

**Exit criteria (b).** A region container cannot escape; a GC container cannot hold a region value; a `for` over a region container is deterministic and bounded; the type spelling and the flow spelling coexist (a container's type names its region, and the checker's flow tag agrees).

### 5.5 The slice map, and why this order

| Milestone | Depends on | Why here |
|---|---|---|
| ① copy-on-boundary | nothing | It is a correctness precondition for *every* region and a latent alias today. It ships without language change, so it cannot be blocked by the design questions. |
| ② interp capability | ① | The checker contract is backend-agnostic; land it once, against the interpreter, where diagnostics and the registry are cheap to iterate. |
| ③ C regions | ② | The C emitter needs the checker's tag semantics and the fixture set; the bump allocator is the payoff, but it is more expensive to debug than the interpreter. |
| ④ containers (b) | ②, ③ | The type spelling needs a runtime that carries a region identity (③) and a checker that already refuses escapes (②). It is the largest surface change. |
| (c) research | ④ | Deep tags are a design problem, not a batch. |

The order is also the risk order: each milestone's failure is contained. ① can land and help even if the arena is never ratified; ② can land behind the capability and change no default; ③ is bounded by the differential; ④ is the only one that adds type syntax, and it is last.

---

## 6. Open questions for ratification

Each has a recommendation, so a "yes" is enough. The twelve are the ones the discussion left open; the rest of §3 is the lead's to confirm or amend.

**Q-A. The tracking spelling: flow-tracked membership, or region-in-the-type?**
**RECOMMENDED: flow-tracked in v1 (D-M-1), with the type spelling arriving in phase (b) where a container needs it.** Zero new syntax; the escape machinery is the shipped `DbScope` pattern (`check/scope.go:1149–1212`, hooked at `checkFlowAt`, `check.go:1479–1500`); no prior program changes. *Alternative:* `R<@a, T>` from day one — rejected for v1 because it cannot name a local `let` region without new generic surface, and because v1's values cannot cross a call boundary, so there is nowhere for the type to travel. *See §3.9 for both spellings.*

**Q-B. Can one `ArenaCapability` mint multiple arenas?**
**RECOMMENDED: yes — each `new(quota)` is a distinct region with its own quota, id, and lifetime.** One capability is one allocator authority; a request may want a body region and a render region with different lifetimes, and forcing one region per capability would push agents to widen a lifetime. *Alternative:* one region per capability — rejected: it makes the capability a singleton and conflates authority with storage.

**Q-C. What does a second `free_region()` mean?**
**RECOMMENDED: a loud error (`E_REGION_DEAD` at check in the same body; `bel_panic_region` in C; `E_RUNTIME` in the interp), not a no-op.** A double free is a lifetime bug, and the arc's whole point is to make lifetime bugs loud. There is no `defer`-like cleanup path that needs idempotence: `free_region` is a statement the agent writes once. *Alternative:* pinned idempotent no-op — rejected: it hides the bug the tag exists to reveal.

**Q-D. What exactly does `alloc` return?**
**RECOMMENDED: the checked surface is typed — `a.alloc(sz)` is the primitive that returns an opaque, non-indexable `RegionBuf`, and `a.copy(v)` is the typed constructor most code uses; application code never writes raw bytes.** This keeps the lead brief's "typed allocation, never raw bytes" and the owner's "checked at allocation, not trusted to the callee." *Alternative:* `alloc<T>(sz)` returning an arbitrary `T` — rejected as magic (what fills the bytes?) and as a raw-buffer hole if `T` is `Bytes`. *Open sub-question:* whether `RegionBuf` is exposed at all, or `alloc` is interpreter/C-internal and only `copy` is user-visible — recommend the latter if it costs no capability.

**Q-E. Does `free_region()` refund fuel?**
**RECOMMENDED: no. Allocation accounting stays spent; the free charges one fixed tick and refunds nothing.** Fuel is the compute/time budget; refunding it would let a loop allocate-and-free without bound, which is the `at_most` lesson (a bound must be monotone). Allocation charges fuel in proportion to size (proposal: one tick per allocation plus one per 64 bytes), so "allocation is a measured effect" (design.md:1494) becomes literal. *Named future:* a separate memory ledger that refunds bytes but still not fuel; the refund question is recorded, not answered.

**Q-F. Is use-after-free detectable in the deterministic interpreter?**
**RECOMMENDED: yes, via the region registry — a debug-mode `E_REGION_DEAD` naming the region id, the allocation site, and the free site; the tag's purpose is exactly this.** The checker catches the same-body case statically; the registry catches anything that survived a branch join or an opaque path. In C, the check is debug-only and the docs say so; bounds stay in release. *Alternative:* no runtime tag — rejected: the interp would silently alias a Go value, which is the worst outcome for a teaching language.

**Q-G. The quota default.**
**RECOMMENDED: a sealed 1 MiB default, a 64 MiB hard ceiling, a 1 MiB max single allocation, all overridable at `arena.new` up to the ceiling, with a loud preamble naming the value and its source.** 1 MiB is the form/frame bound already in the language (`serveMaxFormBytes`, `serve.go:52`), so the default matches an existing bound rather than inventing a policy. The register is `check/defaults.go`, pinned by a test. *Alternative:* no default (require an explicit quota) — rejected: it makes the safe path the verbose one; and an unlimited default — rejected: it does not close CWE-770.

**Q-H. Does `free_region` appear in the verbs reference / `docs/BUILTINS.md`?**
**RECOMMENDED: yes — machine-derived, never hand-written.** `capabilityMethods`/`methodSignature` (`gym.go:549–620`) feed `interp.BuiltinVerbs` and `belay verbs --markdown` (`verbs.go:18–62`); the generated header is already pinned by `TestBuiltinsMarkdownIsGenerated`. The reference must show `arena.new`, `arena.alloc`, `arena.free_region`, and must not show any `free`.

**Q-I. The manifest correction wording.**
**RECOMMENDED: replace the stale "No manual memory" line in both places (design.md:1786, manifest.md:162) with:**
> **No *unmanaged* manual memory.** The GC is the default and agents never think about memory. Opt-in region arenas (`arena_new` / `alloc` / `free_region`) are sealed, confined, and quota-bounded; there is no per-object free (session 80; corrected 2026-11-29).
The phrase "Deliberately not needed" stays true for *ambient/unmanaged* manual memory; the confined capability is a different thing. The correction is a docs-batch item of this arc, applied by the lead in the vault, not by an agent.

**Q-J. Where may region values be stored in v1?**
**RECOMMENDED: locals of the body that owns the arena, and fields of a flat record constructed by `a.copy` — nothing else. No GC-record fields, no containers, no channel sends, no spawn arguments, no DB writes, no audit records, no returns, and no call arguments.** Call-boundary prohibition is what keeps the check rule to one body and the surface syntax-free; it is the price of flow-only tracking, and phase (b) lifts it with the type spelling. *Alternative:* allow region values as arguments to helpers — rejected for v1: the callee's parameter type is plain, so retention is unknowable (the `DbScope` untyped-destination fail-closed rule would refuse it anyway).

**Q-K. Copy-on-boundary: which retention sites?**
**RECOMMENDED: audit the whole interpreter, not just `ScratchDB`.** The list to walk (each fixed or documented in ①): `ScratchDB.Update` (program→store, `scratchdb.go:135–144`); `Row`/`Rows`/`RowFor`/`RowsFor` (store→program, `72–95`, `98–108`, `160–172`, `220–230`); `gym.callDBInner`'s `rows`/`rows_for` lists (`gym.go:824–857`); `update_for`'s `args[2].(*RowValue)` (`904–925`); channel send/recv and task results (`poll` retains until polled); `spawn` arguments; `audit.record`; `fs.write` (serializes — verify it copies); and the route return (a check-time escape; the adapter renders, it must not retain). `print` and the clocks retain nothing.

**Q-L. The C backend's `region_id` threading.**
**RECOMMENDED: an explicit `bel_arena *` parameter on every constructor, threaded by the emitter from the `Arena` binding; a `uint32_t` id in the value header (or the arena pointer); a liveness check in debug builds, compiled out in release; the bounds check in both.** No ambient arena, no global current-region pointer (Odin's mistake and a thread hazard). *Alternative:* a global "current arena" — rejected: it is ambient authority, it is not reentrant, and it is exactly what the two-pool rule forbids.

---

## 7. Sequencing and the interfaces with the other arcs

**Position in the order.** Session 99 orders the work: the skills file, the transport arc, the time-capability note, the memory arc, then pass 7. The transport arc has landed T-1 through T-4 (the current HEAD, `3640f02`, is T-4); the memory arc follows it, and its consumer — real concurrency — exists but is still interpreter-only.

**After iteration, before real threads.** The vault's session-80 recommendation is exact: take this arc after the pack ecosystem and **before real threads**; "real threads combined with arenas is the serious-deployment-target combination." The iteration arc's note agrees from its side: the memory arc's first consumer is iteration over region-typed values, and building iteration first means the memory arc inherits a bounded, deterministic walk instead of inventing one.

**The iteration arc's bounded loops as region consumers.** `at_most(N)` is the tick bound; the region quota is the byte bound; the region is the lifetime bound. One loop, three bounds, all declared in the signature or the body. Phase (b)'s `for x in xs` over `R<@a, T>` is the concrete join.

**The trust arc's attested tiers.** Orthogonal, and the note should say so plainly. Attestation answers *who the caller is* (the scope claim, the signed grant); the arena answers *how much memory and when it dies*. `deployment: local | ci | shared` does not gate `arena.new`, and an arena does not broaden the authority closure. Two honest parallels: (a) `ArenaCapability` is world-declared and deny-by-default, like `Fs` and `Time` — a program cannot obtain one ambiently; (b) the attested tier's "the foreign trusts its caller" has a local analogue — "the region trusts the audited allocator," which is why the allocator is small, and why bounds are re-checked in C rather than promised (D-M-8). Do not sell the arena as an attested boundary; it is not one.

**The transport arc's request body is the canonical consumer.** A declared JSON body is copied into a per-request region and freed at the response; the transport's 1 MiB body bound (`serveMaxFormBytes`) and the region's 1 MiB sealed default are the same bound. That is the first real program that wants an arena, and it is a natural demo once phase (b) can hold parsed values.

**Real threads.** A per-task region is the unit: the task allocates its working set, frees it at task end, and the region does not cross the thread boundary in v1. The deterministic scheduler makes task lifetime a proof obligation the checker can reason about; real threads make the region the ownership unit *without* a borrow checker. Cross-thread transfer (an `iso`-like move) is a named future, not v1.

**The C backend's longevity.** The concrete blocker is the state the runtime states about itself: "allocation is arena-free (`malloc`, never freed)" (`belay_rt.h:11`; `runtime.c:14`). Regions are the smallest memory-safe fix for opted-in request/task scopes.

**Packs and pass 7.** `Arena` is a Base opaque head; a pack may declare the capability but cannot widen it (the monotone exposure rule). Pass 7 should seed its attack panel with the new surface: quota arithmetic (the `cap - used` form), the escape rule's opaque-destination branch, `region_id` wrap, double free, and the audited allocator.

---

## Appendix A — sources

**Primary sources (read-only at `3640f02`, 2026-11-30):**

1. `~/Obsidian/Brain/topics/programming/security-first-agent-first-language-design.md` — session 80, the memory-model arc, **1479–1497** (GC default; allocation as a capability; the spatial-safety requirement verbatim; region-typed values; the generational rationale; the C backend; allocation as a measured effect; the survey; the before-real-threads sequencing); the **2026-11-29 aliasing correction at 1498** (single ownership is false; aliasing is unobservable; confinement not ownership; `arena_new / alloc / free_region`, no per-object free; copy-on-boundary, C threading, checked arithmetic + quota, `region_id`; deep tags open); Q4 at **681**; the stale line at **1786**.
2. `~/Obsidian/Brain/topics/programming/security-first-agent-first-language-manifest.md` — the stale "manual memory" line at **162**.
3. design.md, the session-82 scorecard block — the memory-safety rows NOT-APPLICABLE, "no memory quota (CWE-770 — allocation is fuel-accounted, not capped)", and "the session-80 arena arc must keep it that way on the C backend (bounds, not promises)".
4. `interp/rowstore.go` — the `RowStore` seam (28–64); `scopeExpiredAt`/`scopeVisible` (82–107).
5. `interp/scratchdb.go` — `Update` (115–145, the program→store retention), `Row` (72–95, the store→program alias), `Rows` (98–108), `RowsFor` (160–172), `RowFor` (220–230).
6. `interp/gym.go` — `callDBInner` (803–945), `rows`/`rows_for` (824–857), `update_for` (904–925), `capabilityMethods`/`methodSignature` (549–620).
7. `check/scope.go` — `checkScopeWiden` (1149–1198, including the untyped-destination fail-closed branch) and `checkScopeEscape` (1200–1212): the one-directional pattern this arc reuses.
8. `check/check.go` — `checkFlowAt` (1479–1500), the hook where the scope rule runs before the flow rule.
9. `check/defaults.go` — the sealed-default register (`GovernedFlags`; `DefaultArgonMaxMiB`; the "maintainer decision, pinned by a test" rule).
10. `backend/runtime/runtime.c` (14; `bel_xmalloc` 31), `backend/runtime/belay_rt.h` (11), `backend/collections.go` (15) — the `malloc`-never-free state.
11. `docs/BUILTINS.md` (generated header) and `cmd/belay/verbs.go` (18–62) — the machine-derived verb reference.
12. `interp/interp.go` — fuel (13–17, 244) and the bounded-loop fuel reservation (304–340).
13. `cmd/belay/serve.go:52` — `serveMaxFormBytes = 1 << 20`, the bound the 1 MiB region default matches.
14. `docs/DATA-PLANE-AUDIT.md` — the trusted-consumer boundary pattern and the "the file is the boundary AND the foreign trusts its caller" wording, as the honest-boundary model for §7.
15. `~/Projects/.redteam/transport-arc-design.md` — the request-body/response surface that is the arena's first real consumer; §7 sequencing.
16. `~/Projects/.redteam/iteration-arc-design.md` — `at_most` as the tick bound; "the memory arc's first consumer is iteration over region-typed values" (§6).
17. `~/Projects/.redteam/identity-arc-design.md` — the sealed-token / constructor-only-source pattern (`E_IDENTITY_FORGE`) the `Arena` handle mirrors.
18. `~/Projects/.redteam/trust-arc-design.md` and `docs/DATA-PLANE-AUDIT.md` — the attested tiers, for §7's orthogonality claim.

**Referenced prior art (canonical citations; not re-fetched in this read-only pass):**

19. Go issue #51317, *arena: add experimental arena package* (2022; `GOEXPERIMENT=arenas`; declined) — the cautionary tale: `Free` rests on a non-escape promise the compiler cannot check.
20. JEP 454, *Foreign Function & Memory API* (final, JDK 22, March 2024) — `Arena.ofConfined/ofShared/ofAuto`, `MemorySegment` spatial bounds, structural `close`, `IllegalStateException`/`WrongThreadException`.
21. Cyclone: Grossman, Morrisett, et al., "Region-Based Memory Management in Cyclone" (PLDI 2002); "Cyclone: A Safe Dialect of C" (USENIX 2002) — proved region safety at an annotation cost.
22. Tofte & Talpin, "Implementation of the typed call-by-value λ-calculus using a stack of regions" (POPL 1994); the MLKit compiler — region inference.
23. Zig `std.mem.Allocator` and `std.heap.ArenaAllocator` — allocator-as-capability; wholesale `deinit` only; size arithmetic trusted.
24. Reinking, Xie, de Moura, Leijen, "Perceus: Garbage Free Reference Counting with Reuse" (PLDI 2021) — per-object RC, the excluded operation.
25. Odin's `context.allocator` / `arena_alloc` — ambient allocator context, the rejected model.
26. CWE-770, *Allocation of Resources Without Limits or Throttling* — the scorecard row the per-region quota narrows.
