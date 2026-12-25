# Findings — language surface limits from a real consumer (agnostic)

> **STATUS: FINDINGS, NOT DESIGNS** — three surfaced limits, each stated as a general
> language-surface gap with receipts. Consumers appear only as witnesses. Each may fire
> as its own arc or stay named-future; sequencing is the owner's call.
> Filed 2026-12-24 at HEAD cbe87c6 (post indexer-prerequisites + concurrency arcs).
> Context: the dogfood rule (agent-findings.md:414 — limit-hits are recorded with
> consumer evidence) and the agnosticism acceptance test adopted in
> design-tenancy-kinds.md §8 (a structurally different second consumer must be
> servable with zero wire changes). These three did NOT make it into any repo
> record when surfaced 2026-12-23; they lived only in a session summary. This file
> closes that gap.

> **UPDATE 2026-12-24 — F-1 and F-2 substantially overtaken by the record-surface arc** (`.redteam/design-record-surface.md`, STATUS: BUILT, six increments, corpus 182/182, branch tip `d6b92f4`): bulk = collections on the verbs with chunked all-or-nothing transactions; nullable = `?` + checker-proven has-guards, aggregates skip absent; native atomic REPLACE `upsert_for` + `delete_for_key`, scoped. The general statements below were true at the filing HEAD (`98149f8`) and are kept as the record of what was true; the open items are restated in the Update section at the end of this file.

## F-1 No optional/nullable row field spelling

**General statement.** A `rows` schema has no optional or nullable field spelling:
every declared field is required, and "a missing field or JSON `null` is a client
fault" (docs/GRAMMAR.md:3855 at cbe87c6). No `Optional<T>` field type exists in the
tree.

**General why.** Real record sets have sparse shape: a field legitimately does not
apply to some rows (kind-discriminated records with per-kind columns, events with
variant-specific payloads, phased records where a field arrives later). Today the
consumer must either split tables per shape or write sentinel values — sentinels
are dishonest types (a `String` column holding "" as "absent" is a lie the checker
cannot see).

**Witness (one consumer's instance, not the spec).** A derived-index tool with
records/links/sessions tables can get honest types via table granularity — its need
is weak. The general need is any consumer with genuinely sparse rows.

**Open question.** Does the row schema gain an optional-field spelling (with a
check-time story for absence), or is finer table granularity the language's answer?
Both are designs; neither is committed here.

## F-2 No bulk materialization story

**General statement.** Db writes are per-row: `insert_for` is the only insert verb
(docs/BUILTINS.md:180), driven through bounded loops whose bodies charge global
fuel. There is no bulk verb and no measured statement of how many rows a single
fuel budget can materialize.

**General why.** Any consumer that materializes a batch hits this: imports,
migrations, rebuild-from-source (a derived index rebuilt as a pure function of its
source), test seeding at scale. The cost is not known — it may be fine (fuel is
sizeable) or prohibitive; nobody has measured it, and an unmeasured cost is a
design blocker for batch consumers.

**Witness (one consumer's instance, not the spec).** A derived-index tool's full
rebuild claims "seconds at vault scale" — thousands of rows per rebuild. That
claim is load-bearing and unmeasured.

**Open question.** Measure the fuel economics of N-row `insert_for` materialization
at the interpreter tier first. If adequate: document the budget honestly. If not:
design a bounded bulk verb (declared row cap like `at_most`, deterministic order,
per-row sealing unchanged, no new trust surface) — but only after the measurement,
never before.

## F-3 Loop-state durability economics under state-by-replay

**General statement.** The ratified service philosophy is state-by-replay (owner
rulings recorded 2026-12-02: the input log is truth; state = fold(init, handle,
events); checkpoints are cache, never authority; divergent checkpoints are
discarded and regenerated, never patched). Runloop state persists only as the pin
record's per-event state digests; `serve` never loads a pin. What has no record is
the ECONOMICS: at what log length does full replay stop being practical, and what
may legally stand between the log and the loop as a durable summary.

**General why.** Any long-lived loop consumer faces it: a loop that has run for
months has a log whose full replay may cost minutes, not milliseconds. The
philosophy answers WHAT is true (the log); it does not yet answer what a
deployment may do when replay cost grows unbounded — and "checkpoints are
optimization" is a ruling without a defined proof obligation.

**Witness (one consumer's instance, not the spec).** An ingest loop whose inbox is
a full-vault record stream could replay from scratch (vault is small) — but the
same shape at larger sources is the general case.

**Open question.** Design the checkpoint contract: what a checkpoint may claim
(log position + state digest, per the projection pattern's freshness marker), how
it is re-proved (projection == fold before trust), and whether the durable db —
already a derived, regenerable store in the consumer pattern — may serve as the
checkpoint tier without becoming a second source of truth. This is a QUESTION for
a future design note, not a refusal and not scheduled here.

## Cross-cutting

All three statements are consumer-agnostic: remove the witness sections and every
requirement still stands on receipts alone. Any design that fires from this file
must re-state its requirements in the same form and apply the second-consumer
acceptance test (design-tenancy-kinds.md §8) before implementation.

## Update 2026-12-24 — what remains open after the record-surface arc

1. **The db-equality definition (the observation half of idempotent rebuilds).** `upsert_for` + natural keys gives per-key convergence (insert-or-REPLACE, native atomic, scoped). But "same vault → same db" still has no checkable meaning: there is no db dump/export op (op set at `d6b92f4` has no snapshot op); the pin record's per-event digests hash the declared runloop STATE, not db content (tracepin/record.go:25-28); the ScratchDB↔SQLite parity test compares row IDs only (interp/dbcore_test.go:528-543). A rebuild-verifying consumer needs either a defined equality over (natural key → field values, ignoring regenerated identity columns) or a canonical dump op. Open question for a design note.
2. **Measured rebuild economics.** Chunked batch transactions change the per-row constant, but the rows-per-rebuild number is still unmeasured — no documented figure exists for how fast N rows move through the pipe (one set-wide request ID per call, chunked across 1 MiB frames; no measured throughput). Measure before any further design.
3. **F-3 (loop-state durability economics) unchanged** — not touched by the record-surface arc; the replay-economics and checkpoint-contract questions stand as written above.
4. **New hazards found by the 2026-12-24 audits:**
   a. **`created_at` tier divergence:** the gym's ScratchDB stamps `created_at` DECREASING with id (interp/scratchdb.go:207-214) while the SQLite child stamps it from the child clock, increasing. `rows_since(t)` is therefore reverse-chronological in the gym and chronological in SQLite — and the pinned parity test compares IDs only, which masks the divergence. This is a candidate tier-parity crack: same program, different `rows_since` result sets across tiers.
   b. **`id = MAX(id)+1` reuses ids after delete:** deleting the current max row lets the next insert take its id (cmd/belay-db/main.go:1318). Upsert-by-key is immune (keys are content, not identity), but any id-stable external reference is not. Worth a design note only if an id-referencing consumer appears; recorded here so the property is stated, not implicit.
   c. **Ordering guarantee is id-order only:** every scoped read is `ORDER BY id` (insertion order), `rows_since` is a bare time lower bound with no row cap, no LIMIT/keyset exists (keyset/cursor and `sort_by` remain named futures in docs/GRAMMAR.md). Timeline consumers filter by time and sort the full in-scope set themselves.
