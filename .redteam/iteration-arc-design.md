# The Iteration Arc — loops and aggregation as provable verbs

> **STATUS: DRAFT — NOT APPROVED.** Design note only, written 2026-11-30. No repository change; no code has been generated from this note. The lead and user ratify §5 before any batch starts.

**Recon date 2026-11-30 against pin 646a728; working tree moving (P6-B1/B2 in flight) — line numbers are pin-referenced.**

**Status:** DRAFT — NOT APPROVED (design note, 2026-11-30).
**Repo:** `~/Projects/Personal/belay` @ `646a728` (the pass-6 register pin), read-only recon; the working tree already carried unrelated repairs and was not touched.
**Vault:** `topics/programming/security-first-agent-first-language-design.md` — sessions 92–96 (the mission, the class × door × exit matrix, M42 grants, the RUN arc), plus the M15 collection record and the session-80 memory-arc reconciliation.
**Deliverable owner:** implementation-specialist. **Decision owner:** the lead + user.
**Scope:** the iteration and aggregation primitives: collection iteration, counted iteration, aggregation over scoped rowsets, the recursion policy, and the deferred run-loop phase. **Not in scope:** the memory model (regions/arenas), joins, grouping/`GROUP BY`, a general `while`, closures, or a second query language.

---

## 0. The frame in one page

**The problem is omission, and a loop is where omission hides best.** A hand-written loop carries four facts the agent can forget: how many times it runs (the bound), what order it visits (the order), what it carries between visits (the accumulator), and why it stops (termination). Today Belay has no general loop at all. A body can express `let`, calls, field reads, `when`/`dispatch`, collection literals, and comprehensions; iteration exists only as `[expr for x in xs where cond]`, recursion is legal and runtime-bounded by fuel plus a call-depth limit of 256 [15][16], and `sum`/`count` exist on `List<Int>` [15]. The `GRAMMAR` says the quiet part plainly: *"Joins, aggregates, and cross-scope reports are **not** in the verb set; they are named, audited foreigns or future verb extensions with their own checker and obligation work"* [16]. This arc is that verb extension.

**The user's direction.** Make the most common loop shapes solid, provable verbs, so the agent reaches for a shape instead of inventing index arithmetic. Start with the provable subset. Both data loops and run loops are in scope, but run loops are a later phase of the same arc. Aggregation comes along if it is logically provable.

**The claim, stated honestly.** The arc proves **totality of the shape**, not the value of the computation:

1. A collection loop is bounded by the collection's length **by construction**; it visits every element exactly once, in the declared order, with no early exit and no loop-carried state. The bound is not a comment; it is the type.
2. A counted loop must declare `at_most(N)`. The declared cap is the loop's fuel; a trip count that cannot be shown to fit the cap is a runtime-checked obligation that fails closed, never a silent truncation.
3. An aggregate over a scoped rowset is computed over exactly the rows the scope already admits. The scope's provider predicate does the proving; the anti-oracle miss rule carries over unchanged.
4. Aggregation is a **closed verb family** (`count`, `sum`, `avg`, `min`, `max`), not a user-facing `fold`. A new aggregation is a named verb with a lemma, not a lambda.
5. Recursion stays legal, but the loop primitives are the default idiom. A recursive function may declare a `decreases` measure to earn a termination claim; without one, termination is an honest runtime obligation.

**What the arc does not prove.** The *value* of an aggregate over a symbolic collection. The SMT translation treats `sum`/`avg`/`min`/`max` as opaque terms unless the collection is a literal; `sum(xs ++ ys) == sum(xs) + sum(ys)` is a candidate lemma pack, not a shipped axiom. The provider's SQL predicate is still the audited boundary. A run loop does not terminate, so its properties are accounting and exhaustiveness, not termination.

**Relationship to the trust arc and the memory arc.** This arc lands **after the trust arc** (the seam must be honest before the language leans on it harder) and **before the memory arc**. The ordering is not cosmetic: iteration over region-typed values is the memory arc's first consumer — a region/arena is a collection you walk, and `for x in region` is the surface that makes arena iteration usable — and C-backend loop emission is the backend-realism milestone the differential matrix needs. The memory arc should not have to invent its own iteration surface.

---

## 1. Best-in-class survey

The survey question: *how do real languages make loops and aggregations safe, what do they actually prove, and which shape should Belay copy?* The design borrows mechanisms, not slogans.

### 1.1 SQL aggregation — the scoped set is the proof

SQL's aggregate functions (`COUNT`, `SUM`, `AVG`, `MIN`, `MAX`) compute one value from a set of rows. Without `GROUP BY`, the whole result is one group; `GROUP BY` partitions the rows into groups and returns one aggregate row per group; `HAVING` filters groups after aggregation [1][2]. The important structural fact for Belay is not the function list — it is that **the aggregate belongs to the set, not to the loop**. The query's `FROM`/`WHERE` defines the set; the aggregate is total over that set. The set membership is the proof boundary.

SQL's semantics also carry two traps Belay must not copy. First, `NULL`: `COUNT(*)` counts rows, `COUNT(col)` counts non-null values, and `SUM`/`AVG`/`MIN`/`MAX` ignore nulls; `SUM` over an empty set is `NULL`, not `0` [1]. Belay has no null, so every empty-set case must be decided explicitly. Second, grouping is implicit in the `SELECT` list; Belay should make the set explicit in the receiver and the aggregate explicit in the verb.

**What is provable.** The aggregate is a total function of the scoped multiset. If the scope predicate is correct, no row outside the scope can influence the result. That is exactly the property Belay's `DbScope` already claims.

**What maps to verbs.** `s.count()` already exists; the family grows to `s.sum(field)`, `s.avg(field)`, `s.min(field)`, `s.max(field)`, with one-shot forms `sum_for(p, field)` et al. beside `count_for(p)`.

**What Belay should steal.** Aggregation as a property of the set; the scope as the proof; the closed function family. **Reject:** `NULL` semantics, implicit `GROUP BY`, SQL text in the language (the dialect-neutral verb position is already canon [17]).

### 1.2 Dafny — bounded loops, invariants, and `decreases`

Dafny is the clearest proof story for loops. A `while` loop needs a loop invariant: an expression that holds on entry and is preserved by the body. Dafny proves two things — the invariant holds on entry, and assuming it holds before the body, it holds after — and after the loop the only facts available are the invariant plus the negated guard [3]. For total correctness it also needs a `decreases` expression: a quantity that gets strictly smaller each iteration and is bounded below (for integers, by zero) [3][4]. Arrays add the quantifier idiom: `invariant forall k :: 0 <= k < index ==> a[k] != key` is the "everything before the cursor has been checked" fact [3]. The agent writes the invariant; the verifier does the induction.

**What is provable.** Partial correctness (the postcondition follows from the invariant and the exit guard) and total correctness (the loop terminates) — but only relative to the invariants the agent wrote. A wrong or weak invariant is a proof of the wrong thing, and Dafny will happily prove it.

**What maps to verbs.** Belay's contract grammar is verb-only: contract lines are symbol citations, not expressions [18]. Copying Dafny's `invariant EXPR` wholesale would add an expression sub-language and put the proof burden back on the agent — the opposite of the arc's goal. What maps instead is the **obligation structure**: every loop shape has a bound, a preserved property, and a termination argument. For the built-in shapes, the checker generates them; the agent does not write them.

**What Belay should steal.** The discipline that a loop is not free: it owes a bound and a preserved property. **Reject:** user-written `while` + arbitrary invariants as the default surface. Keep the door open for a future explicit-invariant form only if real programs need a shape the verbs cannot express.

### 1.3 Whiley — bounded `for` and `where`

Whiley's verifying compiler is the closest prior art to what Belay wants: a `for i in 0..n` loop over a range, an invariant written with `where`, and static verification of the loop against the function's specification [5][6]. Whiley's lesson is the **shape**: a bounded `for` over a range or array, with the bound in the header, is the common case; a general `while` is the exception. Its loop-invariant rules are the standard three: holds on entry, preserved by the body, holds on exit [6]. Whiley also demonstrates the ergonomic cost: the invariant is still a proof the programmer must supply, and getting it strong enough is the hard part.

**What is provable.** The same partial/total correctness as Dafny, with the bound built into the `for` form.

**What maps to verbs.** The bounded-`for` shape, the bound in the header, and the `where` position for a filter. Belay already has the filter in its comprehension (`where cond`), so the missing half is the effect loop and the counted loop.

**What Belay should steal.** The bounded-`for` default and the header bound. **Reject:** making the invariant the agent's job for the common shapes.

### 1.4 Rust iterators and `fold` — the pipeline, and the escape hatch

Rust's iterator chain is the collection-verb pipeline: a source, lazy adapters (`map`, `filter`), and a consumer (`sum`, `collect`, `fold`). The adapters are lazy and fused into one pass; `sum` returns the zero value for an empty iterator; `fold(init, f)` is the general accumulation, and `try_fold` is its fallible cousin [7][8]. The borrow checker prevents iterator invalidation and mutation-during-iteration, and "zero-cost abstraction" means the chain compiles to roughly the hand-written loop [9].

**What is provable.** Nothing about the result, by the type system; the value of `sum` is whatever the implementation computes. What Rust *does* prove is the absence of the memory and aliasing errors that make hand-written loops dangerous: no out-of-bounds index, no use-after-free, no concurrent mutation.

**What maps to verbs.** The pipeline shape: source → filter/map → terminal. Belay's comprehension is already the source+filter+map half; the missing half is the terminal verb family. The empty-set conventions (`sum([]) == 0`) are the right defaults.

**What Belay should steal.** The single-pass pipeline shape, the terminal-verb distinction, and `sum`'s empty identity. **Reject:** `fold` as a user-facing universal combinator. `fold` is the escape hatch that makes every claim opaque: once the agent can write an arbitrary accumulator function, the loop's bound and its preserved property are gone, and the checker cannot say anything. Belay has no closures, so a `fold` would need a named reducer anyway; at that point it is a verb, and a verb needs a lemma. This is the single most important design rejection in the note.

### 1.5 Java streams — separate the set from the aggregate

A Java stream pipeline is a source, zero or more lazy intermediate operations, and one terminal operation. `reduce(identity, accumulator)` and the three-argument form are the general reductions; `collect` builds containers; `Collectors.counting()`, `summingInt()`, `averagingInt()`, `minBy()`, and `maxBy()` are the named aggregate family; `groupingBy` is the `GROUP BY` shape [10][11]. The design lesson is the **separation of concerns**: the source and filter decide *which set*; the terminal decides *which aggregate*. That separation is exactly a scoped receiver plus a verb.

**What is provable.** Nothing formal; the value depends on the lambdas. The API is a vocabulary, not a logic.

**What maps to verbs.** `Collectors.counting/summingInt/averagingInt/minBy/maxBy` is the exact verb list. `groupingBy` is a later, named extension.

**What Belay should steal.** "Which set" and "which aggregate" are different syntactic positions. **Reject:** arbitrary lambdas and mutable collectors; they are the same escape as `fold`.

### 1.6 Go `range` — the simplicity bar

Go's `for i, v := range xs` is the simplicity benchmark: one keyword, a fixed pair of loop variables, and a small set of rangeable types (array, slice, string, map, channel; functions since 1.23) [12][13]. Counted iteration is the C-shaped `for i := 0; i < n; i++`. There are no loop invariants and no termination proof; the compiler does not try. Two Go details matter for Belay: map iteration order is deliberately randomized, and `range` over a channel is the receive-until-close shape [12][13].

**What is provable.** Nothing; Go's bet is simplicity plus a memory-safe runtime.

**What maps to verbs.** The surface `for x in xs`; the two-value map range (`for k, v in m`) if Belay wants it; the counted form, but with the bound made structural.

**What Belay should steal.** The surface simplicity — one loop keyword, one binder, no ceremony. **Reject:** randomized map order (Belay's maps are insertion-ordered for interpreter/C determinism [15]), implicit index variables, and `break`/`continue`/`goto`. Those are the early-exit surface that destroys the "every element exactly once" property.

### 1.7 Elixir `Enum` — the closed verb library

Elixir's `Enum` is the verb-library pattern in its purest form: `map`, `filter`, `reduce`, `sum`, `count`, `min`, `max`, `frequencies`, `group_by`, and friends, all operating on an enumerable via a protocol [14]. `Enum.reduce/3` is the universal fold underneath most of them, but the *public* surface is a named library; the agent picks a verb, not a lambda. Streams add laziness; the eager `Enum` is the default.

**What is provable.** Nothing formal; the value is the library's contract and tests.

**What maps to verbs.** The closed named family, and the discipline that a new aggregation is a new named function.

**What Belay should steal.** The **closed verb library** and the incentive shape: the easiest thing to reach for is a named verb with a known meaning. **Reject:** `reduce` as the public universal (same reason as `fold`), dynamic protocols, and closures.

### 1.8 The decision table

| Model | What it proves | What it cannot prove | Belay's use |
|---|---|---|---|
| SQL aggregation | the aggregate is total over the scoped set | that the scope predicate is the intended policy | `count`/`sum`/`avg`/`min`/`max` over `DbScope`; the scope is the proof |
| Dafny | partial + total correctness, given invariants and `decreases` | that the invariants say the right thing | the obligation structure; checker-generated VCs for built-in shapes; optional `decreases` for recursion |
| Whiley | the same, with a bounded `for` | the invariant's adequacy | the bounded-`for` shape and the header bound |
| Rust iterators | memory/aliasing safety, single pass | the aggregate's value | the pipeline shape; `sum([]) == 0`; reject `fold` |
| Java streams | nothing formal | the lambdas' meaning | set/aggregate separation; the named collector family |
| Go `range` | memory safety, simplicity | bounds, order, termination | the surface simplicity; reject randomized order and early exit |
| Elixir `Enum` | the library contract | the reducer's meaning | the closed named verb family |

---

## 2. The language design, made precise

### 2.1 What exists today (the baseline the arc builds on)

| Surface | Status at `646a728` | Source |
|---|---|---|
| `[expr for x in xs where cond]` | landed (M15); list comprehension, one fuel tick per element | GRAMMAR M15 [15] |
| `List<T>.len/count/push/get/first/sum` | landed (M15); `sum` requires `List<Int>`; empty `sum` is `0` | GRAMMAR M15 [15] |
| `Map<K,V>.get/set/len/keys/values` | landed; insertion-ordered, deterministic | GRAMMAR M15 [15] |
| `DbScope<S>.rows/row/count/update/delete` | landed (M36b); `count` is the only aggregate | GRAMMAR R5/R6 [16] |
| `rows_for/row_for/count_for/update_for/delete_for` | landed (M36b) | GRAMMAR R5 [16] |
| General `while` / `for` statement | **does not exist**; no token, no parser production | `syntax/parse.go`, `syntax/lex.go` (read-only recon) |
| Recursion | legal; bounded by fuel (default 100,000) and call depth 256 | README "Fuel" [16] |
| `at_most` | a known citation, required on `public_write`, **opaque** (no SMT encoding) | GRAMMAR R7 / M36b notes [16] |
| Deterministic scheduler (spawn/channels) | landed (M28); FIFO ready queue, rendezvous FIFO, seeded pick, drain, `E_DEADLOCK` | `interp/sched.go` |

The arc adds **two loop forms**, **one loop-bound annotation**, **one aggregation family**, **one optional recursion measure**, and **one deferred run-loop form**. It removes no existing surface.

### 2.2 (a) Collection iteration: `for x in xs { ... }`

**Form.**

```belay
for row in s.rows() {
  audit.record(.student_data_read, by: p)
  out.print(row.name)
}
```

**Rules (normative).**

1. **The source is a collection or a scoped rowset.** `xs` must be `List<T>`, a `Map<K,V>` (iterating `(K,V)` pairs in insertion order), or a `List<Row>` produced by a `DbScope`/`_for` read. A range is the counted-loop form (§2.3), not this one.
2. **One binder, no early exit.** The body binds `x: T` (or `k: K, v: V` for a map). There is no `break`, no `continue`, no `return` from inside the loop, and no `goto`. The loop's own type is `Unit`.
3. **No loop-carried state.** Belay has no general mutation; the body cannot rebind `x`, mutate `xs`, or write a variable that survives into the next iteration. This is deliberate: it makes the "every element exactly once" property true by construction and removes the accumulator from the agent's hands. Accumulation is the aggregation family (§2.4).
4. **Effect-only body.** Body statements must be `Unit`-typed: capability calls (`audit`, `out.print`, `net.send`), `let _ = ...` bindings, `when` dispatch returning `Unit`, or calls to `Unit`-returning helpers. A non-`Unit` expression must be bound (`let y = ...`) or explicitly discarded into a typed hole (`let _ = ...`); the existing rules apply.
5. **Bound by construction.** The trip count is exactly `len(xs)` (or `len(m)`); the checker emits the derived claim `iterations == len(xs)` and the interpreter charges fuel per element, exactly as the comprehension already does [15]. For a scoped rowset, the bound is the number of rows in the scope (the provider's `count`), and the loop is charged accordingly.
6. **Order is declared.** `List` order is the list's order; `Map` order is insertion order [15]; a `DbScope` order is the provider's declared order (the SQLite backend orders by `id` [16]; ScratchDB is deterministic). There is no randomized order, and the checker does not sort for you. A future `sorted_by` verb may wrap a list; it is not part of phase 1.
7. **Nesting is legal; the product is the bound.** A loop inside a loop has trip count `len(outer) * len(inner)`; the free variable is still bounded, but the fuel cost is the product. The checker does not prove a numeric fuel bound for nested loops unless both lengths are literals; the runtime fuel budget remains the backstop. A nested loop whose outer bound is `at_most(N)` caps only the outer trips; the product is still the cost, and the note says so in the docs.
8. **No escape of the binder.** `x` is scoped to the body; it cannot be stored in a record, captured by a channel send as a closure (there are no closures), or returned. A row read inside the body is a normal value and follows the existing storage rules.
9. **A scoped loop requires the scope.** `for row in s.rows()` is legal in a function with `s: DbScope<...>` and needs no separate `Principal` (R4: the scope is the proof). A raw `db.rows()` in a function with a `Principal` is still `E_SCOPE` (R5) [16]; the loop does not create a new unscoped path.

**Per-element checking, precisely.** The body is typechecked **once**, with `x` bound to a symbolic `T`. Every call in the body is checked against its own contract under that symbolic binding; every field read is typed by `T` (or by the row schema, §2.4.6). This is universal quantification by construction: the body is correct for every element, not tested on one. A contract inside the body that cannot be discharged for symbolic `x` is UNKNOWN (P2), not silently assumed. The loop itself has no user-written invariant because the shape fixes the invariant: *all elements, once, in order, within the bound*.

**Why effect-only.** The alternative — a loop with an accumulator, `let total = for x in xs with acc = 0 { acc + x.amount }` — is a `fold` with syntax. It restores the arbitrary reducer, makes the result's value opaque, and gives the agent a second way to write the same aggregation. The arc rejects it. The two legitimate accumulation shapes are already covered: build a new list with the comprehension, or reduce to a scalar with an aggregation verb.

**What the agent writes for the common cases.**

```belay
# audit every row in scope
for row in s.rows() { audit.record(.row_read, by: p) }

# render every line
for row in s.rows() { out.print(row.name) }

# fan out every message (run-loop phase; see §2.6)
for msg in batch { handle(msg) }

# build a filtered/mapped list (existing comprehension)
let names = [r.name for r in s.rows() where r.active]
```

### 2.3 (b) Counted iteration: `for i in 0..n at_most(N) { ... }`

**Form.**

```belay
for i in 0..n at_most(100) {
  let r = fetch_page(i)
  dispatch r on Result {
    when ok(page) { store(page) }
    when err(e)   { out.print("page failed") }
  }
}
```

**Rules (normative).**

1. **Every numeric loop declares `at_most(N)`.** A counted loop without it is `E_LOOP_UNBOUNDED`: *"a counted loop must declare `at_most(N)`; the bound is the loop's fuel."* There is no unbounded counted loop. This is the arc's sharpest rule, and it is the one that makes fuel structural rather than ambient.
2. **`at_most` is a structural bound in the header, and it emits a contract clause.** The header position is not a citation line; it is a bound annotation with the same meaning as the condition verb (`trips <= N`). The checker emits the derived claim `ensures loops.trips <= N` into the function's obligation surface, so the bound is visible in the signature's claims without the agent writing a second line (P1). The existing `requires at_most(cap, symbol)` policy use (the `public_write` rate cap) is unchanged [16]; the word now has two positions, one meaning: "at most N".
3. **Semantics: a runtime guard, never a silent truncation.** If `n > N`, the loop does **not** quietly stop at N and return success. The declared bound is a safety bound; exceeding it is a failure. The loop's runtime behavior is:
   - Statically, if `n` is a literal or a proven-bounded expression `<= N`, the claim is PROVEN at `check`/`proof`; the loop runs `n` times.
   - Otherwise the claim is UNKNOWN at `check` (advisory), and at `run` the interpreter checks the trip count against `N` **before** the body runs; if it would exceed, the run stops with `E_RUNTIME`/`LoopError.bound_exceeded` (exit 4), naming the loop and the declared/actual bound. It does not truncate.
   - At `build`, the C backend emits the same guard (a compare and a fail-closed abort), or refuses the program if it cannot emit the guard. It never emits a truncating loop.
4. **The matrix gets a row.** `at_most` on a loop is a **field-claim-guard-class** obligation, not a contract-claim-class one: advisory at `check`, no VC at `proof` (or UNKNOWN/SMT where the bound is symbolic), a runtime stop at `run`, and a guard at `build`. This is the same shape as a declared field guard, and it avoids the M34 trap where every symbolic loop would be a gate error at `run`. §2.7 records the matrix addition.
5. **The range surface is loop-only.** `lo..hi` is a loop header expression, not a first-class range value: it cannot be stored, returned, or passed. This avoids a `Range` type and its methods. `lo` and `hi` are `Int` expressions; `hi < lo` is zero trips (not an error), matching the empty-collection case; `n` is evaluated once, before the loop.
6. **No early exit.** Same as the collection loop: no `break`/`continue`/`return`. A retry that wants to stop early is expressed as a comprehension over the candidate attempts plus a `first` on the result, or as a recursive function with a `decreases` measure; the loop itself is a fixed-trip shape.
7. **No loop-carried state.** The index `i` is read-only. An accumulator is an aggregation or a recursive function, not a loop variable.
8. **Fuel accounting.** The declared `N` is a sub-budget; the run-wide `--fuel` remains the global cap. A loop may reserve `N` ticks at entry (so a loop cannot start if the remaining fuel is below its declared bound); the per-iteration charge is the body's cost. This makes the loop's maximum cost visible and prevents a late `E_FUEL` from being the first signal that the bound was wrong.
9. **What it is for.** Pagination, retries with a fixed attempt count, fixed-size grids, seeded simulations. It is not a data-structure walk; that is the collection loop.

**Why `at_most` is the right shape.** Dafny needs `decreases n - i`; Whiley puts the bound in `for i in 0..n`; Go's counted loop has no bound at all. Belay's version is the honest middle: the bound is *declared* (so it is reviewable), *structural* (so the checker and runtime can use it), and *fail-closed* (so a wrong bound cannot silently lose work). The card says "A2: knobs are declared, not ambient"; the loop bound is the knob, and it is in the source.

### 2.4 (c) Aggregation over scoped rowsets

**The family.**

| Receiver | Verb | Signature | Empty set |
|---|---|---|---|
| `List<Int>` | `sum` | `sum() -> Int` (exists) | `0` (exists) |
| `List<Int>` | `count` | `count() -> Int` (exists) | `0` |
| `List<Int>` | `min` | `min() -> Result<Int, LookupError>` | `err(empty)` |
| `List<Int>` | `max` | `max() -> Result<Int, LookupError>` | `err(empty)` |
| `List<Int>` | `avg` | `avg() -> Result<Int, LookupError>` | `err(empty)` |
| `DbScope<S>` | `count` | `count() -> Int` (exists) | `0` |
| `DbScope<S>` | `sum` | `sum(field: Atom) -> Int` | `0` |
| `DbScope<S>` | `avg` | `avg(field: Atom) -> Result<Int, LookupError>` | `err(empty)` |
| `DbScope<S>` | `min` | `min(field: Atom) -> Result<Int, LookupError>` | `err(empty)` |
| `DbScope<S>` | `max` | `max(field: Atom) -> Result<Int, LookupError>` | `err(empty)` |
| `DbRead` (raw) | `sum_for` | `sum_for(p: Principal<R>, field: Atom) -> Int` | `0` |
| `DbRead` (raw) | `avg_for` | `avg_for(p, field) -> Result<Int, LookupError>` | `err(empty)` |
| `DbRead` (raw) | `min_for` / `max_for` | same shape | `err(empty)` |

**Rules (normative).**

1. **The scope does the proving.** The aggregate's row set is **exactly** `rows()`'s set: same provider predicate, same role→scope derivation, same `Principal`, same `live(p)` check, same write-bit rules (reads only). There is no aggregate-specific widening path and no "aggregate over all rows" verb. `s.sum(.amount)` is `rows()` folded; the fact that it is pushed into SQL does not change the set.
2. **The anti-oracle carries over.** `min`/`max`/`avg` on an empty scope return `LookupError.empty`, not `0` and not `denied`; a cross-scope miss is still `LookupError.missing` (or, for aggregates, the row simply is not in the set). An aggregate cannot be used to test whether a row exists outside the scope, because it never sees one. The provider must use the same predicate for the aggregate as for `rows()`; the audit and the IDOR fixtures check this.
3. **Empty-set semantics are decided, not inherited.** `sum(empty) == 0` (monoid identity; differs from SQL `NULL`, and that is deliberate); `count(empty) == 0`; `avg`/`min`/`max` on empty are `Result.err(LookupError.empty)`. There is no null and no sentinel. A report that wants to distinguish "no rows" from "sum is zero" calls `count()` first or matches the `Result`.
4. **All arithmetic is `Int`; `avg` truncates.** `/` is pinned to Go truncation everywhere (M13) [16], so `avg` is `sum / count` with `count > 0`, truncating toward zero. This is documented, not "mathematically exact"; a future rational/decimal type is a separate arc. `avg` never divides by zero because the empty case is a `Result` before the division.
5. **Field selection is an atom literal.** `s.sum(.amount)` names the field with an atom (`Atom`), consistent with the contract-arg discipline (symbols or literals only) [18]. A missing or non-`Int` field is a checked error when a row schema is declared (below), otherwise a runtime `E_RUNTIME` field-guard stop. The runtime never silently skips a non-numeric row: skipping would turn a type error into a wrong number.
6. **The row schema question.** `Row` is a Base opaque value [16]; fields are currently read by name and are dynamic at the seam. Typed aggregates want a declared schema. Phase 1 offers an **optional** `rows` declaration:
   ```belay
   rows Entry { id: Int, name: String, amount: Int, owner: Atom, school: Atom }
   ```
   With a declared schema, `s.sum(.amount)` is `E_TYPE` if `.amount` is absent or not `Int`; without one, the field check is a runtime `E_RUNTIME` (fail closed) and the docs say so. The schema also gives `row.name` a static type, which is a general improvement; the cost is one declaration and a provider binding. §5 Q5 asks the user to ratify optional-vs-required.
7. **Pushing down is an optimization, not a new trust.** The SQLite foreign may compute `SUM(amount) WHERE owner = ?`; the in-memory ScratchDB computes the same by folding. Both are the same verb, and the differential matrix checks they agree. The pushdown is audited (the same `WHERE` as `rows()`); a pushdown that omits the predicate is a provider bug, exactly as `rows()` would be.
8. **What is proven, and what is not.**
   - **Proven by construction:** the aggregate is total over the scoped set; the empty cases are exact; `sum([]) == 0` and `count([]) == 0`; the receiver's scope is the same as `rows()`.
   - **Not proven in phase 1:** the numeric value over a symbolic collection. The SMT encoding does not give `sum` an algebraic theory; `sum(xs)` is an opaque term unless `xs` is a literal list. The arc ships the verbs with honest obligations (P2) and names a **lemma pack** as a follow-up: `sum(xs ++ ys) == sum(xs) + sum(ys)`, `min(xs) <= x` for `x in xs`, `avg(xs) == sum(xs) / count(xs)` under `count > 0`. Adding those axioms is a P3-monotone extension only if it adds no new proofs of false claims; it must be designed with the SMT owner, not smuggled in.
9. **Grouping is deferred and named.** `GROUP BY` is a real reporting need, but it is a second shape (a key selector + a per-group aggregate + a map result) and it brings ordering and key-collision questions. Phase 1 covers the single-scope aggregate; a `group_by` verb is the next extension, with its own note. §5 Q7.
10. **Joins and cross-scope reports remain out.** The `GRAMMAR` already says so [16]. An aggregate over two scopes would be a cross-scope report; the language has no verb for it, and this arc does not add one.

**The agent-facing shape.**

```belay
route GET /student/:id/summary
  (p: Principal<Student>, db: DbCapability, id: Int) -> Summary
{
  let s = db.scoped(p)
  let total = s.sum(.amount)
  let best  = s.max(.amount)
  Summary { count: s.count(), total: total, best: best }
}
```

No `WHERE`, no `GROUP BY`, no loop. The scope names the set; the verb names the aggregate; the anti-oracle miss rule is already in the scope.

### 2.5 (d) Recursion: legal, but deliberate

Recursion is legal today and stays legal. The arc does not ban it, because tree-shaped data is naturally recursive and because a ban would break existing programs and the self-hosting direction (P3: no gratuitous regression). What changes is the **default and the evidence**:

1. **The loop primitives are the default idiom.** The canonical examples (and therefore the agent's training surface, per the "examples are the real spec" rule [18]) use `for` and the aggregation verbs. A recursive function is the exception you choose when the data is recursive.
2. **A recursion advisory, not an error, at `check`.** `W_RECURSION` (a new advisory, M33-stable ID) fires on a recursive call cycle and names the loop alternative when one exists: *"recursive call in `walk`; if this is a list walk, use `for x in xs` or `[f(x) for x in xs]`."* Warnings do not block; they teach (A1). A tail-recursive list walk should almost always be a loop; a tree fold should stay recursive.
3. **An optional `decreases` measure for a termination claim.** The contract grammar is verb-only, so the measure is a **verb**, not an expression:
   ```belay
   fn walk(xs: List<Row>) -> Int
     requires decreases(xs)
   { ... }
   ```
   `decreases(param)` is type-directed: a `List<T>` measure is its length; an `Int` measure is its value; a record measure is not allowed in phase 1 (no user-defined ordering). The checker proves that every recursive call passes a strictly smaller measure, or reports UNKNOWN honestly. A recursive function **without** `decreases` is still legal; its termination is a runtime obligation (`terminates` in `--obligations`, kind `runtime`, reason `fuel/depth`), exactly like `live(p)` is a runtime obligation. This preserves every existing program and gives a path to a proof.
4. **`E_TERMINATION` only for a lying measure.** If a function declares `decreases(xs)` and a recursive call cannot be shown to decrease, that is a proof obligation; it is UNKNOWN at `check` (advisory), and at the gate doors it follows the contract-claim row (undecided -> error at `run`/`build`). It is **not** a new hard error at `check` for existing code, because existing code declares nothing.
5. **Mutual recursion is out of phase 1.** A call-graph SCC with a measure per cycle is a real design (Dafny handles it); this arc does not. A mutually recursive pair without a measure is legal and runtime-bounded; the advisory names the cycle. §5 Q9.
6. **No `while`.** A general `while` with a user-written invariant is not added. If a real program needs a shape the two loop forms and recursion cannot express, that is a future design note with its own VC story; the default answer is "reshape the data so a verb fits."

### 2.6 (e) The run loop — deferred to the arc's later phase

**The shape.** A run loop is `wait -> handle`, repeated: receive one message from a channel, dispatch it exhaustively, do the work, wait again. Belay already has the ingredients: `spawn`, channels, and a deterministic scheduler with a FIFO ready queue, FIFO rendezvous waiters, a seeded pick, run-to-completion, drain-on-main-return, a shared fuel budget, and `E_DEADLOCK` instead of a hang [19]. `belay serve` is already an event loop at the harness level. What is missing is a **language surface** for the loop itself.

**Sketch (not a phase-1 surface).**

```belay
runloop on inbox {
  when Msg.Ping(p)  { handle_ping(p) }
  when Msg.Stop(id) { stop(id) }
  when Msg.Job(j)   { handle_job(j) }
}
```

The form would desugar to: wait on `inbox`; receive one `Msg`; dispatch exhaustively over the enum (the same exhaustiveness the `when` machinery already gives); run the handler; repeat. The handlers are **named fns** (there are no closures), and the dispatch table is derived, like the route table. Shutdown is a distinguished message or a `shutdown` capability, with an explicit drain policy. There is no hot spin: each iteration blocks on a channel, which is a scheduler operation, not a fuel-burning busy loop.

**Why it is a later phase, not this one.** The proof story is different in kind:

- **Termination is not a property.** A server runs until stopped; `decreases` does not apply. The properties are *message accounting* (every received message is handled exactly once, or explicitly rejected), *dispatch exhaustiveness* (the enum is covered; the checker already proves this shape), *fairness/ordering* (the scheduler's declared axioms), *shutdown/drain* (no message dropped on stop), and *per-handler contracts* (each handler is an ordinary fn).
- **Identity per message.** A long-lived loop with a per-message `Principal` must re-check `live(p)`; a loop that owns one `Principal` for its lifetime is the lifetime-monotonicity hazard the identity arc deferred. The run loop needs its own rule for which one it is.
- **Determinism.** The gym scheduler is deterministic, but a run loop's interleaving with `spawn`ed tasks, channel closure, and shutdown needs an analysis of its own (what is the quiescence condition? what happens to in-flight tasks on stop? is the pick order still the only nondeterminism?). The machinery exists; the surface contract does not.
- **Not parsing an unenforced form.** The M36a lesson is explicit: do not accept syntax the checker does not enforce, because a green parse reads as a guarantee [20]. The run loop is therefore **design-only** until its phase; no `runloop` token, no parse-only acceptance.

**What the later phase inherits.** The scheduler's axioms (`interp/sched.go`), the `serve` accept loop's shutdown/fail-closed behavior, the route-table derivation pattern (the route law IS the dispatch table [21]), and the `live(p)` runtime obligation. The phase's first deliverable is a determinism note, then the form.

### 2.7 Error surfaces, the vocabulary ledger, and the matrix

**Compile-time codes (new, stable).**

| Code | Trigger | The next move the message names |
|---|---|---|
| `E_LOOP_UNBOUNDED` | A counted loop with no `at_most(N)` | Add `at_most(N)`; or iterate a collection (bounded by its length); or use recursion with `decreases` |
| `E_LOOP_ESCAPE` | `break`/`continue`/`return`/`goto` inside a loop body | Remove the early exit; use a filtered comprehension, or a recursive fn with `decreases` |
| `E_ITER_NOT_COLLECTION` | `for x in e` where `e` is not `List`/`Map`/scoped rows | Iterate a collection; use `0..n at_most(N)` for a numeric loop |
| `E_AGG_TYPE` | `sum/avg/min/max` on a non-`Int` field or a non-numeric receiver | Select an `Int` field; or aggregate in a comprehension and sum the mapped list |
| `E_AGG_FIELD` | A field atom not in the declared row schema | Name a declared field (did-you-mean candidates); or declare the `rows` schema |
| `E_TERMINATION` | A declared `decreases` that a recursive call cannot satisfy | Pass a smaller measure; or remove the claim (termination stays a runtime obligation) |
| `W_RECURSION` (advisory) | A recursive call cycle | If this is a list walk, use `for`/comprehension; keep recursion for recursive data |

**Runtime values (never crashes for expected failures).**

```belay
enum LoopError { bound_exceeded }          # E_RUNTIME at the run door, exit 4
# LookupError.empty is the existing Base case for an empty aggregate
```

A non-`Int` field without a schema is `E_RUNTIME` (a field-guard stop), not a wrong number; the check door is advisory and the run door stops. This is the matrix's field-claim-guard row, not a contract claim.

**The vocabulary ledger.**

| Word | Before | After this arc | Status |
|---|---|---|---|
| `for` | comprehension only | collection loop + counted loop header | new semantics, two forms |
| `at_most` | opaque `public_write` policy claim | + structural loop bound with an emitted `ensures` | two positions, one meaning |
| `sum` | `List<Int>` method | + `DbScope`/`_for` field aggregate | family grows |
| `count` | `List` + `DbScope` | unchanged (the anchor of the family) | already semantic |
| `avg`/`min`/`max` | absent | new aggregate verbs | new |
| `decreases` | absent | optional recursion measure (type-directed verb) | new, optional |
| `runloop` | absent | deferred; no surface in this arc | deferred |

**The matrix addition.** The class × door × exit matrix [22] gains one row:

| Class | `check` | `proof` | `run` | `test` | `build` |
|---|---|---|---|---|---|
| **Loop bounds** (`at_most`) | 0 advisory | 0 / 3 (symbolic) | 4 `E_RUNTIME` on exceed | 1 fail record / unproven non-fatal | 2/4 emitted guard |

The reason is the same as `live(p)` and the field-claim guards: a safety bound is enforced at the door that can see the value, not turned into a gate error that would reject every symbolic loop. `proof` reports PROVEN when the bound is literal or SMT-decidable, UNKNOWN otherwise.

---

## 3. The agent-first story

### 3.1 What the vibe-coder writes

**Walk and audit.**

```belay
fn audit_all(p: Principal<Teacher>, db: DbCapability) -> Int
  requires live(p)
{
  let s = db.scoped(p)
  for row in s.rows() { audit.record(.school_row_read, by: p) }
  s.count()
}
```

**Aggregate a report.**

```belay
fn school_total(p: Principal<Teacher>, db: DbCapability) -> Result<Int, LookupError>
  requires live(p)
{
  let s = db.scoped(p)
  s.avg(.amount)
}
```

**Bounded pagination.**

```belay
fn fetch_all(url: Url, net: NetCapability) -> List<Page>
  requires at_most(50)
{
  let pages = [fetch_page(url, i) for i in 0..50]
  [p for p in pages where p.ok]
}
```

(The counted-loop form is for effects; an accumulation over a fixed range is a comprehension over `0..50`, which is also bounded. The two shapes share the bound vocabulary.)

**Recursion with a measure.**

```belay
type Tree { value: Int, kids: List<Tree> }

fn depth(t: Tree) -> Int
  requires decreases(t.kids)
{
  let ds = [depth(k) for k in t.kids]
  dispatch ds.max() on Result {
    when ok(m) { m + 1 }
    when err(e) { 1 }
  }
}
```

### 3.2 What the compiler catches

**Catch 1 — the unbounded counted loop.**

```belay
for i in 0..n { fetch_page(i) }
```

```text
E_LOOP_UNBOUNDED  fn fetch_all
  a counted loop must declare `at_most(N)`; the bound is the loop's fuel.
  hint: for i in 0..n at_most(100) { ... }
  hint: or iterate a collection, whose length is the bound
```

**Catch 2 — the early exit that breaks "exactly once".**

```belay
for row in s.rows() {
  when row.flag { break }
}
```

```text
E_LOOP_ESCAPE  fn report
  `break` is not part of the loop shape; every element is visited exactly once.
  hint: filter the collection first: [r for r in s.rows() where r.flag]
  hint: or use a recursive fn with `requires decreases(xs)`
```

**Catch 3 — the aggregate on the wrong field.**

```belay
s.sum(.name)
```

```text
E_AGG_TYPE  route /report
  `sum` requires an Int field; `.name` is String in `rows Entry`.
  hint: sum `.amount`; or count the rows
```

**Catch 4 — the missing scope.**

```belay
db.sum(.amount)
```

```text
E_SCOPE  fn report
  `db.sum(...)` is an unscoped aggregate; `db: DbRead` is identity-bound (R5).
  hint: `let s = db.scoped(p)` then `s.sum(.amount)` (scope: Student)
  hint: or `db.sum_for(p, .amount)` for a one-shot call
```

Each error names the exact next move. The loop is at most two errors deep: add the bound, or add the scope. Green means the shape is total and the set is the scope.

### 3.3 What the compiler does not catch (the honest list)

- **The aggregate's numeric value over symbolic data.** `sum(xs)` is opaque to SMT unless `xs` is a literal. The algebra is a named lemma pack (§2.4.8), not a phase-1 axiom.
- **The provider's predicate.** A correct `s.sum(.amount)` around a `WHERE` that forgets `owner = ?` is a correct type around a broken query; the audit + the IDOR/aggregate fixtures are the guard, exactly as with `count`.
- **The row schema.** Without a declared `rows`, a field typo is a runtime stop, not a compile error. With one, it is `E_AGG_FIELD`.
- **The loop's intent.** "Sum the right field", "page the right URL", "retry the right number of times" are policy. The type proves the shape, not the choice.
- **Run-loop liveness.** Not in this phase; no surface.
- **Fuel exhaustion in a nested loop.** The product bound is documented; the global fuel budget is the backstop, and a late `E_FUEL` is still possible.

### 3.4 Migration

- **Existing comprehensions:** unchanged. `[e for x in xs where c]` keeps its type, order, and per-element fuel [15].
- **Existing `sum`/`count`:** unchanged; the new verbs are additive.
- **Recursion:** unchanged and still legal. `W_RECURSION` is advisory; no existing program fails.
- **`at_most`:** the existing `requires at_most(cap, symbol)` on `public_write` is unchanged. The loop-header form is new syntax; no existing program has it.
- **C backend:** loops are new emission, not a migration. The differential matrix gains loop/aggregate fixtures; the C backend currently refuses identity-bound programs (`E_BUILD`) [16], and it must not silently miscompile a loop.
- **Fixtures to pin:** the unbounded loop, the escape, the wrong field, the empty aggregate (`count=0`, `sum=0`, `avg/min/max=err(empty)`), the scoped aggregate IDOR (a teacher's sum excludes another school), the pushdown-vs-scratch differential, the recursive depth/tree, and the fuel-bound nested loop.

---

## 4. The milestone plan

Estimates are in **implementation batches** (the repo's commit rhythm) and **agent-days**, honest ranges, not promises. The arc is **IT-1..IT-4** for the data loops and aggregation; the run loop is **IT-5** (design-only, deferred).

### IT-1 — the two loop forms and the bound

**Scope:** parser/AST/fmt for `for x in xs { ... }` and `for i in lo..hi at_most(N) { ... }`; the `E_LOOP_UNBOUNDED` / `E_LOOP_ESCAPE` / `E_ITER_NOT_COLLECTION` diagnostics; the collection bound (`len`) and the counted bound (`at_most`) in the checker; fuel accounting; the interpreter; the C-backend emission with the fail-closed guard; the derived `ensures loops.trips <= N` claim; docs.

**Deliverables:**
1. Syntax/AST/fmt: the two forms; the loop-only range expression; no first-class `Range` type; round-trip and canonical formatting.
2. Checker: binder typing (`T`, `(K,V)`, `Int`); the no-early-exit rule; the effect-only body rule (`Unit`); the bound derivation; the `at_most` guard obligation; the nesting/product note.
3. Runtime: per-element fuel; the pre-body bound check (fail closed); `LoopError.bound_exceeded`; deterministic order for list/map/scope.
4. C backend: loop emission, the same guard, the same order, the differential fixtures.
5. Docs: the canonical loop examples, the error gallery, the "no `fold`" rationale.

**Exit criteria:** the two positive fixtures run identically in interpreter and C; the unbounded/escape/not-a-collection negatives are the expected codes; a loop over a 1,000-row ScratchDB is byte-deterministic; `go test ./...`; corpus green plus the new pins.

**Estimate:** 4 batches, **3–4 agent-days**. **Risk:** the loop form in the parser/checker (medium); C emission and fuel parity (medium); the "no loop-carried state" restriction versus existing fixtures (low).

### IT-2 — aggregation over scopes

**Scope:** `sum/avg/min/max` on `List<Int>` and `DbScope`; `sum_for/avg_for/min_for/max_for` on the raw capability; the empty-set `Result` cases; atom field selection; the optional `rows` schema; the provider pushdown in `cmd/belay-db`; the ScratchDB fold; the anti-oracle fixtures; docs.

**Deliverables:**
1. Builtins/checker: the aggregate templates; the `Atom` field argument; the `Int` constraint; the schema check or the runtime field guard; the R5 unscoped rejection.
2. Runtime: `DbScope` aggregate dispatch; the `_for` one-shots; empty-set values; the field type stop; the pushdown path.
3. Foreign: `sum/avg/min/max` ops over the same scoped request; parameterized `WHERE`; the same anti-oracle miss; a version bump if the wire changes.
4. Fixtures: literal-list aggregates, empty scopes, teacher/student cross-scope sums, a non-Int field, the pushdown-vs-scratch differential, the R5 negative.
5. Docs: the family table, the empty-set table, the "scope does the proving" paragraph, the honest "value not proven" limit.

**Exit criteria:** `s.count()` and `s.sum(.amount)` agree with the folded `rows()` in both stores; the empty cases are exact; a cross-school sum excludes the other school; `db.sum` without a scope is `E_SCOPE`; `go test ./...`.

**Estimate:** 4 batches, **4–5 agent-days**. **Risk:** the row schema declaration (medium — it touches the type surface); pushdown parity (medium); the empty/`avg` semantics (low, decided here).

### IT-3 — the recursion policy

**Scope:** `W_RECURSION` advisory; the optional `decreases(param)` verb with type-directed measures (`List.len`, `Int` identity); the termination obligation (`terminates` in `--obligations`); `E_TERMINATION` for a lying measure; docs and canonical examples.

**Deliverables:**
1. Checker: the recursion cycle detection; the measure typing and the strict-decrease check; the obligation emission; the `W_RECURSION` hint (loop alternative).
2. Proof: `decreases` as a contract claim only when declared; UNKNOWN otherwise; no change to existing programs.
3. Fixtures: a list walk with `decreases`, a tree fold with `decreases`, a wrong measure, a mutually recursive pair (advisory only), an existing recursive fixture that stays green.
4. Docs: "recursion is legal but deliberate"; the tree-vs-list guidance.

**Exit criteria:** existing recursion fixtures unchanged; the declared-measure positives prove; the wrong measure is UNKNOWN/`E_TERMINATION` at the gate doors as specified; no new hard error at `check`.

**Estimate:** 3 batches, **2–3 agent-days**. **Risk:** the measure's type-directed semantics (medium); mutual recursion deferral (documented, low).

### IT-4 — fixtures, docs, and the honesty pass

**Scope:** the red-team fixtures (unbounded loop, escape, aggregate field, cross-scope aggregate, fuel/product, C differential), the attack-taxonomy update (the loop class is availability/omission, not a CWE), the docs sweep, and the corpus count.

**Estimate:** 2 batches, **1–2 agent-days**.

### IT-5 — the run loop (design-only, deferred)

**Scope:** a determinism-and-accounting note for the `runloop` form: message accounting, exhaustive dispatch, shutdown/drain, per-message `live(p)`, the scheduler interaction, and whether the form is a language form or a library verb. **No code, no parse surface** until that note is ratified.

**Estimate:** one design note + review, **1–2 agent-days**. **Risk:** the determinism analysis (high); identity lifetime (high); the temptation to parse it early (mitigate by the M36a lesson).

### Cross-cutting

- **Sequencing:** after the trust arc; IT-1 -> IT-2 -> IT-3 -> IT-4; IT-5 later. The memory arc waits for IT-1/IT-2 because its first consumer is iteration over region-typed values and its differential needs loop emission.
- **Total:** **10–14 agent-days** for IT-1..IT-4, plus the IT-5 note.
- **Test strategy:** every new form gets a positive, a negative, and a "silent skip" negative (a malformed header cannot evade the bound); every aggregate gets an empty case, a one-row case, a cross-scope case, and a differential case; loops run twice for determinism.
- **What is NOT in this arc:** joins, `GROUP BY`, cross-scope reports, a general `while`, user-written invariants, `fold`/`reduce` as public surface, closures, first-class ranges, sets, `product`/`median`/percentiles, a decimal/rational type, run-loop code.

---

## 5. Open questions for ratification

Each question states the recommended option first. The lead/user decides; the note is not decision-complete until §5 is resolved.

**Q1. Is the collection loop effect-only, with accumulation pushed to the aggregation verbs?**
**RECOMMENDED: yes.** A loop with an accumulator is `fold` with syntax; it restores the arbitrary reducer and makes the value opaque. The comprehension covers list-building; the aggregate family covers scalar reduction; the loop covers effects. *Cost:* the agent cannot write a custom fold in one place. *Benefit:* one shape, one bound, no opaque reducer. (If a real app needs a custom fold, the answer is a named verb with a lemma, not a lambda.)

**Q2. What does `at_most(N)` do when `n > N`: guard, truncate, or reject statically?**
**RECOMMENDED: a runtime guard that fails closed (`E_RUNTIME`/`LoopError.bound_exceeded`, exit 4), with an advisory at `check` and PROVEN/UNKNOWN at `proof`.** Silent truncation loses work; a static-only rule rejects every symbolic loop and would make the form useless. The guard is the same shape as a field-claim guard. *Alternative:* make `n <= N` a `requires` contract claim (static, gate error at `run`/`build` when undecided) — cleaner in theory, but it collides with the M34 matrix and rejects legitimate dynamic pagination.

**Q3. Is a counted loop without `at_most` a hard error?**
**RECOMMENDED: yes, `E_LOOP_UNBOUNDED`.** The whole point is that fuel is structural. A counted loop with no cap is the omission the arc exists to catch. The hint offers the collection loop or recursion.

**Q4. Empty-set semantics for the aggregate family.**
**RECOMMENDED: `sum=0`, `count=0`, `avg/min/max = Result.err(LookupError.empty)`.** This is monoid-honest and null-free. *Alternative:* `avg/min/max` return `0` with a flag — rejected (a sentinel is a null by another name).

**Q5. Is the row schema (`rows Entry { ... }`) optional or required for field aggregates?**
**RECOMMENDED: optional in phase 1, required for a compile-time field check.** Without it, `sum(.amount)` is allowed and a bad field is a runtime `E_RUNTIME` (fail closed); with it, the field is `E_TYPE`/`E_AGG_FIELD`. *Alternative:* require the schema for every scoped aggregate — cleaner, but it is a bigger type-surface change and would block the first report demo.

**Q6. `avg` rounding.**
**RECOMMENDED: truncating integer division, pinned to Go (M13), documented.** `avg` is `sum/count`; no rounding mode, no decimal type in this arc. A future decimal/rational type is a separate arc.

**Q7. Is `group_by` in this arc?**
**RECOMMENDED: no; name it as the next extension.** Grouping is a second shape (key selector, per-group aggregate, map result) with ordering and collision questions. Phase 1's single-scope aggregate covers the first reports. If the user wants a per-school report in phase 1, grouping moves up and the arc grows by one batch.

**Q8. Do the loop forms allow nesting and early exit?**
**RECOMMENDED: nesting yes (the product is the bound, documented); no `break`/`continue`/`return`.** Early exit is the property-destroying surface. A filtered comprehension or a recursive fn with `decreases` is the escape. *Alternative:* allow `break` with a law — rejected for phase 1 (it reintroduces the invariant problem).

**Q9. The recursion measure: `decreases(param)` verb vs an expression vs no measure.**
**RECOMMENDED: the type-directed verb (`decreases(xs)`), optional.** It fits the verb-only contract grammar, covers the common list/int cases, and keeps existing recursion legal. An expression form (`decreases n - i`) is Dafny's power but adds an expression sub-language; defer. Mutual recursion: defer, advisory only.

**Q10. The run loop: language form or library verb, and when?**
**RECOMMENDED: design-only in this arc (IT-5), no parse surface; then a language form (like `route`) if the determinism note supports it.** A library verb would need function values, which Belay does not have; a form with a derived dispatch table is the only shape that composes. The note must answer: per-message vs per-loop `Principal`, shutdown/drain, and the scheduler interaction. *Alternative:* make `serve` the only event loop and never expose `runloop` — cheaper, but it leaves the channel/actor loop without a language surface.

**Q11. Is `at_most` one word with two positions, or a new word for the loop bound?**
**RECOMMENDED: one word, two positions, one meaning ("at most N").** The loop header is a structural bound and emits a contract clause; the contract line is a policy claim. Both are the same inequality. *Alternative:* `bound N` for the loop — clearer, but it adds a word for one concept and breaks the user's requested spelling.

**Q12. Does a scoped aggregate require a `Principal` (R3)?**
**RECOMMENDED: yes, exactly like `count_for`.** An aggregate reads rows; R3's logic applies. A `DbScope` receiver is self-identifying (R4); a raw `db.sum` without `p` is `E_NO_IDENTITY`, and with `p` but unscoped is `E_SCOPE`.

**Q13. C backend: emit loops now, or refuse?**
**RECOMMENDED: emit now.** Loop emission is the backend-realism milestone; refusing loops would make the C backend a toy and leave the differential matrix without the most common control flow. The guard must be emitted (or the program refused), never a truncating loop.

**Q14. Fuel: local `at_most` sub-budget, global `--fuel` only, or both?**
**RECOMMENDED: both.** The local bound makes the loop's maximum cost visible and lets the interpreter reserve ticks at entry; the global budget remains the backstop for nested loops and the rest of the run. A loop that cannot reserve its declared bound fails before it starts (`E_FUEL`), not halfway.

---

## 6. Sequencing, and the interfaces with the trust and memory arcs

**After the trust arc.** The trust arc (its own note) closes the seam's "authority asserted, not attested" gap. Iteration makes the language lean harder on the seam (aggregates push into SQL; loops read scopes), so the seam's honesty comes first.

**Before the memory arc.** The memory arc's first consumer is iteration over region-typed values: an arena/region is a collection you walk, and `for x in region` (or `for x in arena.values()`) is the surface that makes the memory model usable without a per-object pointer. The memory arc also needs the C backend to emit loops for its differential. Building iteration first means the memory arc inherits a bounded, deterministic walk instead of inventing one. The session-80 reconciliation (aliasing is unobservable, not absent; `arena_new/alloc/free_region`, never per-object free; copy-on-boundary in the Go gym [23]) is downstream of this note, not a dependency of it.

**Backend realism.** C loop emission (with the guard and the deterministic order) is the concrete payoff: the differential matrix gets its most common control-flow shape, and the C backend stops being a subset that cannot express the canonical programs.

**What this arc deliberately leaves for later:** `GROUP BY`, joins, cross-scope reports, a general `while`, run-loop code, and the aggregate lemma pack. Each is named, not silently dropped.

---

## Appendix A — sources

**Primary sources (fetched or searched 2026-11-30):**

1. PostgreSQL, *Aggregate Functions* — https://www.postgresql.org/docs/current/tutorial-agg.html — aggregates over a set; `count`/`sum`/`avg`/`max`/`min`; null handling and the empty-set `NULL`.
2. PostgreSQL, *GROUP BY and HAVING* — https://www.postgresql.org/docs/current/queries-table-expressions.html#QUERIES-GROUP — the partition semantics.
3. Dafny, *Getting Started with Dafny: A Guide* — https://dafny.org/latest/OnlineTutorial/guide — loop invariants (entry + preservation), post-loop facts, `decreases`, arrays and `forall` invariants.
4. Dafny, *Termination* — https://dafny.org/latest/OnlineTutorial/Termination — the `decreases` conditions (strictly decreases; bounded below).
5. Whiley, *Designing a verifying compiler: Lessons learned from developing Whiley* — https://whileydave.com/publications/PG15_SCP_preprint.pdf — bounded `for`, `where` invariants, static verification.
6. Whiley, *Understanding Loop Invariants in Whiley* — https://whileydave.com/2013/01/29/understanding-loop-invariants-in-whiley — the three invariant conditions.
7. Rust, `std::iter::Iterator` — https://doc.rust-lang.org/std/iter/trait.Iterator.html — `sum`, `fold`, `try_fold`, empty-iterator zero.
8. The Rust Programming Language, *Processing a Series of Items with Iterators* — https://doc.rust-lang.org/book/ch13-02-iterators.html — lazy adapters and consumers.
9. The Rust Programming Language, *Comparing Performance: Loops vs. Iterators* — https://doc.rust-lang.org/book/ch13-04-performance.html — zero-cost abstraction.
10. Oracle, *Reduction (The Java Tutorials)* — https://docs.oracle.com/javase/tutorial/collections/streams/reduction.html — `reduce`, `collect`, the identity/accumulator/combiner shape.
11. Oracle, `java.util.stream.Stream` — https://docs.oracle.com/javase/8/docs/api/java/util/stream/Stream.html — source/intermediate/terminal; `Collectors` family.
12. The Go Programming Language Specification, *For statements / Range clause* — https://go.dev/ref/spec#For_range — rangeable types; the counted `for`.
13. A Tour of Go, *Range* — https://go.dev/tour/moretypes/16 — the surface simplicity.
14. Elixir, `Enum` — https://hexdocs.pm/elixir/Enum.html — the closed verb family (`map`, `filter`, `reduce`, `sum`, `count`, `min`, `max`, `frequencies`, `group_by`).
15. Belay `docs/GRAMMAR.md`, *M15 collections and comprehensions* (lines 582–673) — comprehension, `List`/`Map` methods, `sum`, insertion order, one fuel tick per element; read-only at `646a728`.
16. Belay `docs/GRAMMAR.md`, *R5/R6/R7 and the M36b/M40 notes* (lines 3120–3200, 3370–3450); `README.md` *Fuel* (lines 2218–2222) and the C-backend `E_BUILD`; the `at_most` opacity note (GRAMMAR line 3575); the CRUD-limit paragraph (lines 3442–3446).
17. Belay vault, session 96 (RUN-3): the dialect-neutral verb protocol; SQL never in-language.
18. Belay vault, *Contract grammar* (verb instances are symbols or literals; no expression sub-language) and the grammar's agent-pleasantness checklist.
19. Belay `interp/sched.go` (read-only) — the deterministic scheduler: FIFO ready queue, rendezvous FIFO, seeded pick, run-to-completion, drain, shared fuel, `E_DEADLOCK`.
20. Belay vault, session 95/96 and the M36a lesson — do not parse an unenforced form; a green parse reads as a guarantee.
21. Belay vault, session 96 (RUN-1) — the route law IS the dispatch table; check and run share one derivation.
22. Belay vault, *The class × door × exit matrix* (session 93) — the five classes, five doors, exits 0–4.
23. Belay vault, session 80 (memory-arc reconciliation) and session 91 — aliasing unobservable; `arena_new/alloc/free_region`; copy-on-boundary in the Go gym.

**Repo facts read (read-only, no modification):** `docs/GRAMMAR.md` (M15, R5/R6/R7, RUN-1..5, the CRUD-limit paragraph, the `at_most` opacity note); `README.md` (fuel/call-depth, the C-backend refusal); `syntax/parse.go`, `syntax/lex.go` (no `while`/`for` statement); `interp/collections.go` (`sum`/`count`), `interp/scope.go`, `interp/gym.go`, `interp/dbcore.go` (the row/scope wire), `interp/sched.go`, `interp/interp.go` (depth limit).

**What was not verified:** the exact SQLite `SUM`/`AVG` overflow and integer-affinity behavior for every column type (the foreign's SQL is audited; the note's semantics are Belay's, not SQL's); the C backend's current loop-emission scaffolding (no loops exist to emit); the precise fuel cost of a scoped `rows()` vs a pushed-down aggregate (to be measured in IT-2); whether a `rows` schema declaration interacts with the existing `type`/`enum` namespace in a way that needs a new collision rule (IT-2 design detail).

---

*Provenance: design note only. No `belay` source touched; no `.redteam` fixture or corpus file written. Drafted as `agent:implementation-specialist`, 2026-11-30, for lead/user ratification.*
