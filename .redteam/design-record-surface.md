# Design — the record-surface arc: bulk, nullable, keyed mutation, the pack-SQL seam

> **STATUS: BUILT — the arc's six increments landed 2026-12-24** (I1 keys `d864c07`, I2 keyed mutation `5b3f226`, I3 bulk `799bddb`, I4 nullable `671b538`, I5 the seam `b055252`, I6 the re-pin — corpus **182/182**). The §9 build plan below is the executed record; the landed state is §5.3's landed-state note, the db block's record-surface bullet, and the corpus's `bulk_*`/`nullable_*`/`keyed` family rows. This note is the design the flash lanes executed. It follows the storage arc's §7 build-plan standard (§9 below) and the tenancy RFC's §8 second instance, sized by **pin surfaces** — the storage §7.9 lesson, stated once and applied throughout: *every increment ran 3–6× its LOC estimate because the pins, not the code, are the budget.*
>
> **The six owner rulings are the design inputs, recorded verbatim-in-intent in §0.** This note does not re-decide them; it designs the *mechanics* each ruling names as "the design detail to solve" (the chunked transaction §2, the has-guard proof §3, the native-atomic upsert + keyed-delete spelling §4, the pack-SQL seam's plumbing §5), and sequences them into the §9 build plan.

## §0 The owner's rulings (2026-12-24 — verbatim intent, not redesign)

1. **Bulk = collections on the verbs.** The same verbs taking collections
   (`insert_for(p, [r1, r2, …])`); the family stays complete, bulk is a *form*.
   The parent chunks transparently across the 1 MiB frames.
2. **Bulk atomicity = ALL-OR-NOTHING per call.** Any chunk failing rolls back
   the call's inserts; the failure names the record. The design detail to
   solve: the chunked transaction — the child holds a transaction per call-ID
   across frames, commits on the call's last frame.
3. **Nullable = `?` + has-guards.** `title: String?` on the field; absent = the
   key omitted on the wire (explicit presence by omission — the JSONB natural
   model, the protobuf EXPLICIT lesson learned for free). Read-back access
   requires a **checker-proven has guard** (`when row.has(.title)`) — the taint
   discipline applied to absence. The three-valued trap is structurally avoided
   (absent is NOT a value in Belay — it's the field's absence; no tri-state
   comparisons exist). Aggregates SKIP absent entries (SQL's honest default,
   stated). Serial behavior preserved (non-nullable fields unchanged; the
   corpus untouched).
4. **Natural keys: PLUMB COMPOSITE, SHIP SINGLE.** The metadata carries
   `KeyFields []string` from day one (single = length 1); checker + syntax
   accept single-field keys now (`field: String key`); composite later = a
   validation relaxation, not a plumbing change. The child's generated DDL
   gains the UNIQUE constraint from the metadata (the declare channel carries
   `KeyFields`).
5. **Upsert = NATIVE ATOMIC + REPLACE.** The child implements upsert as a
   native atomic op (Postgres `ON CONFLICT`; SQLite's `ON CONFLICT` clause) —
   NEVER check-then-act in the parent (the researched race). Insert-or-REPLACE-
   all-fields (correct for the derived-index semantics: the record is what the
   source says now). MERGE refused for now (the stale-fields trap — the
   unspecified fields silently persist). **Keyed verbs are SCOPED** (the
   capability's org/owner predicate applies to upsert/delete-by-key exactly as
   to every verb — the tenancy belt applies automatically). The keyed-delete
   sibling (`delete_for_key` or the keyed form of delete — design the spelling).
6. **The pack-SQL seam: PACK-OWNED SQL, VALUES-ONLY — the WHY and the DANGERS
   recorded prominently.** The why: every ORM ships a raw-SQL escape hatch and
   it is where injection returns — so the escape hatch belongs to the TRUSTED
   PACK (the SQL text lives in the pack's audited, manifest-pinned body; the
   program passes only bound values; the injection surface is the pack's
   reviewed surface, adopted once — the same trust shape as go.net). The
   stream/COPY path is PLANNED AND PLUMBED (the child-set's routing policy can
   name a raw-transport route) but NOT programmed. The dangers, recorded in
   §5.

## §1 The problem — the record-shaped workloads the table-shaped brief missed

The vault brief's record-workload requirements (added 2026-12-24 by owner
correction; `~/Obsidian/Brain/personal/projects/belay/multi-table-wire-first-customer-brief.md`
§"Record-workload requirements") name three gaps that the table-shaped R1–R8
requirements did not. Each is stated consumer-agnostically; the
agent-records-indexer appears only as the witness.

- **R9 — Bulk entries.** A consumer that loads a corpus (initial ingest,
  migration, import, seed data) writes MANY records per operation; one row per
  round-trip is the honest slow path, not the surface. The general need is a
  bulk-insert surface shared by migrations, imports, and seed data. *Witness:
  the indexer's rebuild ingests hundreds-to-thousands of records per pass.*
- **R10 — Nullable fields.** Real record sets are heterogeneous — a record
  legitimately lacks a field. Today a record literal must name every declared
  field exactly once (`E_TYPE` on missing — `check/scope.go:1114`), so
  required-exactly-once fields force per-shape schemas or sentinel conventions
  (the dishonest-workaround pattern). *Witness: the indexer's link records have
  no summary; findings may have no owner_note.*
- **R11 — Keyed mutation (file updates).** A consumer whose records correspond
  to external artifacts (files, events, upstream rows) needs update/delete by a
  STABLE NATURAL KEY, not by row id — row-id mutation forces a lookup query per
  mutation and breaks across rebuilds. *Witness: the indexer maps vault files to
  records; files get edited and deleted, so re-ingestion must update changed
  files and remove gone ones.*

These fire from the findings ledger (`.redteam/findings-language-surface-limits-2026-12-24.md`
F-1 "No optional/nullable row field spelling" and F-2 "No bulk materialization
story" — the two of the three that are record-surface shaped; F-3 "loop-state
durability economics" is the runloop checkpoint question, a *different* arc and
not scheduled here). The ruling set above answers F-1 (nullable), F-2 (bulk),
and R11 (keyed mutation), plus the pack-SQL seam the owner demanded be designed
alongside. Every requirement below re-states its need in the agnostic form and
is held to the second-consumer acceptance test (tenancy RFC §8): a structurally
different consumer — different table count, shapes, tenancy mix — is served
with zero wire changes.

## §2 Bulk — the collections form, the chunked transaction, the frame cap math

### 2.1 The form: collections on the verbs

`insert_for(p, row)` is joined by `insert_for(p, [r1, r2, …])` — the SAME verb,
a `List<Row>` argument. No new verb; the family stays complete (brief R5, the
collection-family rule). Bulk is a *form*, not a family member: the checker
admits a `List<Row>` where it today admits a single `Row`, and the verb layer
splits the list into the wire. The one ruled bulk verb is `insert_for` (R9's
ingest surface). The chunking machinery is the general mechanism; a future
bulk-update/bulk-delete is the same machinery over its own op — named, not
scheduled.

### 2.2 The wire: one op, chunked across frames

The child accepts one request frame ≤ **1 MiB** (`dbproto.MaxFrameBytes = 1 <<
20`, `internal/dbproto/dbproto.go:482`; `ReadFrame` discards an over-limit frame
and the child answers `ErrorFrameTooLong` then keeps serving). A bulk insert
whose JSON encoding exceeds that must cross frames. The wire extension keeps
the op `insert_for` and adds three fields to `Request`:

- `Rows []map[string]Value` (`json:"rows,omitempty"`) — this frame's chunk of
  records (the same `Row.Fields` map shape, so the codec is the existing
  4-tag `Value`).
- `Batch string` (`json:"batch,omitempty"`) — the call-ID. Parent-assigned,
  unique per bulk call, set-wide unique (concurrency §5.5 requirement (a): the
  ID allocator stays the child-set manager's; a Batch is minted the same way a
  Request.ID is).
- `Final bool` (`json:"final,omitempty"`) — true on the last frame of the call
  (commit).

A single-row `insert_for` (no `Rows`, no `Batch`) is byte-identical to today:
the child's `insertFor` handler branches on `Rows == nil` and the single-row
path is untouched. The MAC'd scope claim is carried ONCE (the first frame) and
re-sent each frame (the claim is per-frame MAC'd; the child re-verifies each
frame exactly as today — no "batch claim" that would widen the belt across
frames; the scope predicate is re-derived per frame from the verified claim).

### 2.3 The chunked transaction (ruling 2 — the mechanical design)

The child holds **a transaction per call-ID across frames**:

- **State:** a `pendingBatches map[string]*sql.Tx` in the child, guarded by the
  child's existing single-writer serialization (the child processes one
  request frame at a time, one response at a time; the interpreter is a single
  writer per child — concurrency §5.3, db block §Concurrency posture). No new
  lock: the child's write loop is already the serialization point. This is a
  *new mutable cell* in the child, named and guarded exactly like the census's
  other mutable cells.
- **First frame of a call** (`Batch` not in the map): `tx.Begin()`, insert
  every row in `Rows` into the tx, store `pendingBatches[Batch] = tx`.
- **Middle frames** (same `Batch`, `Final == false`): insert `Rows` into the
  existing tx.
- **Last frame** (`Final == true`): insert `Rows`, `tx.Commit()`, delete the
  map entry.
- **Any insert error in any frame:** `tx.Rollback()`, delete the map entry, and
  answer a failure **naming the record** — the batch-relative row index plus a
  deterministic rendering of the record's fields (and its natural key when the
  table declares one, §4) — never a bare "failed". The parent maps it to the
  verb's `DbError` (the all-or-nothing guarantee is the child's: *any* chunk
  failing rolls back *the whole call's* inserts, so the caller never sees a
  partial batch).

**The two failure modes the transaction must survive:**

- **Abandoned batch.** The parent is the trusted consumer and always sends
  `Final`; but a child that dies mid-batch rolls back automatically (the
  process exit closes the tx; SQLite and Postgres both discard uncommitted
  work). Within a *live* child, an abandoned tx is impossible by construction:
  the parent holds the db round-trip lock for the WHOLE call (§2.4), so the
  child never receives a different op between a call's frames. Stated, so the
  pool increment (I8) must preserve it: a bulk call is ONE logical round-trip
  expanded over frames, and the routing policy must not interleave a different
  call onto the same child mid-batch.
- **Frame cap per chunk.** The parent never emits a frame whose `Rows` chunk
  alone exceeds the cap (below).

### 2.4 The parent's chunking and the round-trip lock

- **Chunking is measured, not estimated.** The parent serializes each row and
  greedily packs: accumulate `Rows` until adding the next row would push the
  frame past `MaxFrameBytes` (minus the envelope — id/op/table/batch/final and
  the scope claim, ~600 bytes of fixed overhead), then emit the frame. The
  measurement reuses the existing `json.Marshal`/`FrameRequest` path, so the
  cap is exact, not a guess.
- **The round-trip lock is held for the whole call.** The parent's `dbClient`
  already serializes one op/response round-trip at a time (the concurrency
  posture's "one child round-trip at a time"). A bulk call is that same lock
  held across N frames: the parent sends frame 1, awaits its response, sends
  frame 2, … sends `Final`, awaits the commit response. No other op interleaves
  onto the child mid-call — which is exactly what makes §2.3's single in-flight
  batch safe under `--max-in-flight`.

### 2.5 The frame cap math

`MaxFrameBytes = 1,048,576`. Fixed envelope per frame ≈ 600 bytes (the scope
claim's kind/owner/org/scope_id plus the 64-hex-char MAC, the op/table/id/batch/
final keys). Usable payload ≈ 1,047 KB. A row's JSON is its `fields` map of
4-tag values — a 4-field record of short strings/ints ≈ 150–400 bytes; a 50-char
single-string record ≈ 70 bytes. So one frame carries roughly **2,500–15,000
rows**, and a 100k-row ingest is ~7–40 frames — a handful of round-trips, not
100k. The chunk boundary is computed by measurement (never a fixed row-count),
so the cap holds for any row width. The named constant is the one the child
already enforces; the parent reads `dbproto.MaxFrameBytes`, it does not restate
a second number (single source of truth).

### 2.6 What bulk does NOT promise

Bulk is the *wire* form; it does not raise the child's write ceiling (the
store's honest physics — concurrency §5.5). The all-or-nothing guarantee is per
CALL, not a cross-table or multi-verb transaction: one `insert_for(p, [...])`
is one child tx; the parent does not expose begin/commit. The interpreter-side
materialization economics (the fuel cost of building a 100k `List<Row>` in
memory) are the F-2 measurement the findings ledger still owes — named here,
not solved here; the wire no longer forces one round-trip per row, which is
what R9 asked.

## §3 Nullable — the concepts lesson, the `?` + has-guard design

### 3.1 The concepts lesson: null / absent / empty (the owner demanded this framing)

Three distinct facts, of which Belay admits exactly two:

- **empty** — *present with an empty value*: `""` is a real String. The field
  IS on the wire: `{"title":{"s":""}}`.
- **absent** — *the field is not there*: the `title` key is omitted from the
  fields map. This is Belay's nullable. It is the field's **absence**, not a
  value.
- **null** — SQL's *present-but-unknown* on three-valued logic (JSON `null`,
  SQL `NULL`). **Belay structurally has no null.** The wire's 4-tag `Value`
  codec enforces exactly-one-of `i/s/a/b` (`dbproto.go:56-80`): a zero-pointer
  or multi-pointer value is a *protocol error*, refused — so a null tag cannot
  be encoded, and a tri-state comparison cannot be written. The protobuf
  EXPLICIT lesson (protobuf needs an explicit presence bit to distinguish
  absent from present-with-default) is learned for free: the JSONB map's key
  omission IS the presence bit — **explicit presence by omission**.

The trap is avoided structurally, not by convention: because absent is not a
value, there is no `row.title == null` to write, no `is_null` verb, no
three-valued `AND`/`OR` — absence is a fact about the *record shape*, decided at
check time by the has-guard, never a runtime value comparison.

### 3.2 The syntax: `?` on the field

`rows Entry { title: String?, summary: String? }` — a trailing `?` on the field
type marks the field nullable. The parser's field-type grammar gains the `?`
suffix; `syntax.Type` gains a `Nullable bool` (or the field carries it), so
`construct.FromSyntax` propagates it into `RowsSchema.Fields[name].Nullable`.
Serial behavior preserved: a field without `?` is exactly today's required
field — the "missing field" refusal (`check/scope.go:1114`) still fires for it,
and the corpus (172/172) is untouched by the addition of an *optional* spelling.

### 3.3 The checker: required-vs-optional in the record constructor

`checkRowRecord` (`check/scope.go:1082`) today refuses a record literal missing
any declared field. The relaxation is exactly one branch: a field whose type is
nullable is *not* required in the record literal — its omission is legal, and
the wire simply omits the key. A non-nullable field's omission still refuses.
Presence rules otherwise unchanged: a nullable field named twice is still the
duplicate refusal; a value named is still type-checked against the declared
inner type (`String`, not a widened `String?`).

### 3.4 The wire: absence by omission — no wire change

A nullable field's absence is the key's omission from the row's `fields` map.
The map is sparse by construction (the `Row.Fields map[string]Value`), so no
new tag, no new codec, no claim bump. The child stores the blob as-is (JSONB
naturally holds a missing key); the 4-tag codec needs no change. The declare
metadata **reserves** `Nullable map[string]bool` on `SchemaMeta` (parallel to
`Secrecy`/`Queryable`, `dbproto.go:181-182`) so the future field-query arc has
the flag without a channel reshape — the storage §10 "reserve the bit now"
pattern. The child's DDL is unchanged (JSONB, no column per field).

### 3.5 The read-back: a checker-proven has-guard

Reading a nullable field requires a **proven presence guard**. The spelling is
the `when` idiom the language already has (`when ok(v) { … v has type T … }`,
GRAMMAR §narrowing):

```
when row.has(.title) {
  # row.title is provably present here
  let t = row.title
}
```

- `row.has(.field)` is a **guard predicate** on the Row receiver — a *citation*,
  not a value-returning call that the program could smuggle into a comparison.
  It is checked, not evaluated: the checker records `has(title)` as a fact in
  the `when` body's assumption set.
- The **field access** `row.title` on a nullable field carries the obligation
  `has(title)`; the checker proves it is implied by the assumption set
  (the existing `guardsEntailed`/guard-asymmetry machinery, `check/proof.go` —
  the M34 seam the taint discipline already owns). An unguarded `row.title` on
  a nullable field is a **check refusal**, never a runtime nil dereference —
  **the taint discipline applied to absence**: a `Tainted<T>` may not flow into
  a clean position without a declared conversion; an absent-able field may not
  be read without a proven presence guard.
- A **non-nullable** field's access carries no obligation (it is always
  present) — serial behavior preserved.
- The runtime face is unchanged where it already exists: `field()`/`getField`
  on a Row errors on a missing key; the checker-proven guard means the error
  path is unreachable for a guarded access, so the runtime needs no new
  tri-state.

The `.title` in `row.has(.title)` is the **field-atom** spelling (the aggregate
verbs take `field: Atom`). On a `DbTable`-bound handle the atom is held to the
declared fields (E_AGG_FIELD, checker block); `has` reuses that resolution so a
misspelled field is refused, never a silent false.

### 3.6 Aggregates skip absent entries

`sum_for`/`avg_for`/`min_for`/`max_for` over a nullable Int field **skip absent
entries** — SQL's honest default, stated: the fold runs over exactly the
in-scope rows whose named field is present, and an empty fold keeps the
existing empty-set semantics (sum→0; avg/min/max→`LookupError.empty`). The
current "AggBadField" (`rowstore.go:99-102`, "never silently skips a
non-numeric row") is NOT weakened: a *present but non-Int* field is still a
fail-closed `E_RUNTIME`; only *absent* is skipped, because absence is not a
type error, it is the field's absence. This is the one place the three-valued
trap would otherwise sneak back in (SUM skipping NULLs is honest; SUM erroring
on a present `"x"` is still required).

### 3.7 The no-echo interaction (the nullable × Secret corner)

A nullable `Secret<String>?` field composes the two layers: the has-guard
`row.has(.secretField)` is a *presence* fact, never a *value* — the no-echo belt
(storage §9.2.3) still wraps the read-back value as the opaque runtime token, so
the guard leaks presence, never content (presence is already the record's
public shape; the value is the secret). The corpus pins this interaction
(§9 fixtures): the has-guard on a Secret field must not echo, and the
unguarded-read refusal must fire identically for a Secret field as for a plain
one.

## §4 Keyed mutation — natural keys, native-atomic upsert, keyed delete

### 4.1 The natural-key declaration: plumb composite, ship single

`rows Entry { path: String key, title: String }` — the `key` keyword on exactly
one field (single-key now). The plumbing carries `KeyFields []string` from day
one, length 1:

- `syntax.FieldDecl` gains `Key bool`; the parser accepts the `key` suffix.
- `RowsSchema` (`construct/scope.go:94`) gains `KeyFields []string` (in
  declaration order, length 1).
- `SchemaMeta` (`dbproto.go:165`) gains `KeyFields []string` on the declare
  channel — the child derives its DDL from it.
- The checker admits exactly one `key` field per schema and refuses a `key` on
  a `Secret` field (a secret key is a derived-index contradiction: the key is
  the record's *public identity*). **Composite = a validation relaxation
  later** (allow `len(KeyFields) > 1`), not a plumbing change — the slice is
  already a slice, the child's DDL already handles a list.

### 4.2 The child's DDL: UNIQUE from the metadata

The key field lives INSIDE the fields blob (the model is tenancy columns +
JSONB fields; no per-field columns). So the child derives the uniqueness as an
**expression index on the key extraction**, not a column constraint:

- SQLite: `CREATE UNIQUE INDEX ... ON <table> (json_extract(fields, '$.<key>'))`.
- Postgres: `CREATE UNIQUE INDEX ... ON <table> ((fields->>'<key>'))`.

The dialect-specific expression is child-local (the parity harness compares
byte-identical *responses*; the SQL diagnostic text is the one dialect-specific
field, deleted before compare — `cmd/belay-db-pg/parity_test.go`). A
single-field key's extraction is deterministic from `KeyFields[0]`. The
identifier allowlist (`dbproto.ValidIdentifier`) already guards the table name;
the key name is a declared field name, held to the same allowlist at declare.

### 4.3 Upsert: native atomic + replace

The child implements upsert as a **native atomic op** — never check-then-act in
the parent (the researched race: a parent-side `SELECT` then `INSERT`/`UPDATE`
has a window where another writer changes the row between the two; the child's
single SQL statement closes it). Postgres `INSERT … ON CONFLICT … DO UPDATE`;
SQLite's `ON CONFLICT` clause. **Replace, not merge:**

- `INSERT INTO <table> (id, owner, org, fields, created_at) VALUES (…) ON
  CONFLICT (<key-expr>) DO UPDATE SET fields = excluded.fields` — the whole
  fields blob is replaced by the incoming record. **The record is what the
  source says now** (the derived-index semantics R11: a file's current content
  IS its record; a field the source dropped is dropped from the record).
- **MERGE is refused** (for now): a merge would leave unspecified fields'
  old values silently persisting — the stale-fields trap. The existing
  `update_for` (MERGE semantics, `rowstore.go:78-82`) stays as it is: it is the
  *id-addressed partial update*, a different verb, and its merge is correct for
  its use; the upsert's replace is correct for re-materialization. The two are
  not conflated.
- The upsert row names every non-nullable field (checker-enforced, §3.3) and
  may omit nullable fields (which become absent under replace — consistent with
  "the record is what the source says now").

The verb spelling: **`upsert_for(p, row)`** — `db.upsert_for(p, Notes(path:
"/x", title: "T"))`. The row's `Table` tag (§2 of `gym.go:1335-1344`'s comment)
rides through, so the table resolves exactly as `insert_for`'s does. On a table
with NO key, `upsert_for` is a check refusal (an upsert needs a key to conflict
on) — never a silent insert.

### 4.4 Keyed delete and the scoped-keyed-verbs rule

**The keyed-delete spelling: `delete_for_key(p, key)`** — `db.delete_for_key(p,
"/x")`, the key value typed to the key field's type. (The alternative — folding
it into `delete_for` as a keyed overload — is refused: an id and a key are
different types and different failure stories; a distinct verb is the honest
surface. Composite later widens the argument to a key record, not a new verb.)

**Every keyed verb is SCOPED** (ruling 5's load-bearing half): the child's
`upsert`/`delete_for_key` handlers apply `scopeWhere` — the SAME
`owner`/`org`/expiry predicate as every other verb — before touching a row. The
key is a *within-scope* selector, never a cross-tenant key: an `owner`-scoped
upsert by key `"/x"` affects only the owner's own row carrying that key, and a
key that exists only on a *different* owner's row answers `denied` exactly like
an out-of-scope id. The tenancy belt applies automatically because the keyed
verbs ride the same verified claim + `scopeWhere` path as `insert_for`/`delete_for`
— no new trust surface, the belt is the one audited path (db block).

`delete_for_key` on an absent key: the scoped delete affects zero rows and
answers the same `denied`-or-missing shape as `delete_for` on an absent id —
the scope must not become an existence oracle (db block, RUN-3).

### 4.5 The duplicate-key story (the sibling refusal)

`insert_for` on a keyed table inserts; a duplicate key fires the child's UNIQUE
constraint and the child answers a **duplicate-key error naming the record**
(loud, not silent). This is what makes `insert_for` (insert-only) and
`upsert_for` (insert-or-replace) a coherent pair: one refuses on the duplicate,
the other replaces on it — the consumer chooses per workflow, and neither
silently drops or silently overwrites.

## §5 The pack-SQL seam — PACK-OWNED SQL, VALUES-ONLY

> **This section exists because the owner demanded it exist.** Every ORM ships a
> raw-SQL escape hatch, and the escape hatch is where injection returns. Belay's
> answer is not to refuse the hatch (a language that cannot express a join or a
> bulk COPY is not honest about real backends) but to put the hatch where the
> trust already is. The WHY and the DANGERS are recorded prominently because
> the danger of a raw-SQL seam is that it is *adopted casually*.

### 5.1 The why — the escape hatch belongs to the trusted pack

- The SQL text lives in the **pack's audited, manifest-pinned body**, not in the
  program. The program passes **only bound values** (typed parameters), never
  SQL text. The injection surface is therefore the pack's *reviewed* surface —
  adopted once, pinned by the manifest hash, re-audited on re-adoption — the
  same trust shape as `go.net`'s `net.Conn` (a trusted stdlib surface programs
  call with data, not with code).
- The seam is **values-only**: the wire carries bound parameter values in the
  existing 4-tag `Value` codec; it never carries SQL text program-ward. A
  program cannot interpolate a string into a query because the query is not a
  program value at all — it is a pack constant.

### 5.2 The dangers (recorded verbatim-in-intent)

- **(a) The injection surface moves into the pack body — manifest-pinned, but a
  pack UPDATE re-opens it.** The manifest hash is the gate; a pack update that
  touches the SQL re-runs the adoption audit. The trust is *as strong as the
  re-audit discipline* — no stronger. Stated, so nobody credits the seam as
  "safe because pack-owned" without the re-audit step.
- **(b) THE TENANCY BELT DOES NOT AUTOMATICALLY APPLY TO RAW SQL.** A pack's
  SQL bypasses the child's automatic `scopeWhere` injection unless it is
  *designed* to include it: a raw query can touch ANY table in its connection,
  and the scoping responsibility **shifts from the child's automatic belt to
  the pack's reviewed code**. This is the honest statement — and it is the
  reason values-only is mandatory (if the program could pass SQL text, it could
  pass a query that drops the belt; with SQL as a pack constant, the belt's
  presence-or-absence is a property of the *reviewed* text). The pack author,
  not the child, must write the scope predicate; that is a *reviewed* property,
  and the review checklist must name it.
- **(c) The raw surface is outside the family-complete verb guarantees.** No
  parity pin, no corpus coverage, no `insert_for`-style all-or-nothing story —
  the pack SQL is an honest-limits surface: reviewed code, not a proven verb.
  Stated up front; the corpus does not pretend to cover it.
- **(d) The concurrency story: pack SQL runs through the same child-set.** A
  pack SQL op is an op on the child-set like any other: guarded, scoped-to-the-
  child semantics, the same request/response loop and the same frame discipline.
  The pool increment (I8) routes pack SQL through the same routing policy — the
  seam is not a second connection path.

### 5.3 The plumbing (plumbed I5, NOT programmed)

> **Landed-state note (I5, 2026-12-24):** this section is now the LANDED
> plumbing: the `dbRoutePolicy` contract (`interp/dbcore.go`) names the
> **rawTransport route** and its doc comment records the signature-admits-it
> verification (the which-child decision is the `childRef` return; the
> which-transport decision is the policy implementation plus its child-side
> handler — `TestDBRoutePolicyRawTransportSeamPlumbed` pins the seam's
> presence and v1's unchanged behavior). The pack itself is **NOT built** —
> pack-owned SQL is a future pack design, and §5 remains the recorded contract
> that future arc executes against. Nothing was programmed: no op, no wire
> tag, no child handler. The db block (`docs/agent/blocks/db.md`, concurrency
> posture) mirrors this paragraph.

The **stream/COPY path** is plumbed and named but not programmed: the child-set's
routing policy (`dbRoutePolicy`, concurrency §5.5 requirement (e)) may name a
**raw-transport route** — a child-side route that takes a high-throughput
stream (a bulk COPY / a direct SQL batch) instead of the JSON frame loop. The
plumbing is exactly: the policy interface already carries the "which child /
which route" decision point, so a future COPY route is a new `dbRoutePolicy`
implementation plus its child-side handler — an extension of the landed seam,
not a rework. **No op, no wire tag, no child code lands in this arc** for the
pack SQL itself; §5 is the recorded contract the future arc executes against.

## §6 The increment chain sketch (dependency spine, sized in pins)

| # | increment | what it lands | pin surfaces (the budget) |
| --- | --- | --- | --- |
| I1 | natural keys — plumb composite, ship single | `key` on one field; `KeyFields []string` through syntax→construct→check→declare; the child's UNIQUE expression index from metadata | the declare-channel golden (KeyFields on the wire), the checker single-key/secret-key refusals, the child DDL test (both children), the parity declare cell |
| I2 | keyed mutation — native-atomic upsert + keyed delete + the keyed read | `upsert_for` (ON CONFLICT, replace) + `delete_for_key` + `row_for_key` (the owner's flag ruling joins the read to the family); scoped-keyed-verbs (scopeWhere on all three) | the child upsert/delete/read tests (both children, the ON CONFLICT SQL), the scoped-keyed-verb pin (an owner's key answering denied against another owner's row), the parity keyed cells |
| I3 | bulk — collections on the verbs + the chunked transaction | `insert_for(p, [r…])`; `Rows`/`Batch`/`Final` on the wire; the child's per-call tx; the parent's measured chunking + round-trip lock | the bulk round-trip test, the all-or-nothing rollback test (names the record), the cross-frame tx test, the frame-cap test (a chunk never exceeds 1 MiB) |
| I4 | nullable — `?` + has-guards | `String?` syntax; required-vs-optional in the record constructor; `row.has(.field)` guard + the proven field access; aggregate skip | the nullable record fixtures, the has-guard pass/refuse fixtures, the aggregate-skip fixture, the no-echo-with-has-guards fixture (Secret × nullable) |
| I5 | the pack-SQL seam — plumb, don't program | the raw-transport route named in the routing policy seam + the §5 contract in the docs | the routing-policy seam comment/test-double (a raw-transport route name is accepted), the db block's honest-limits mirror |
| I6 | fixtures / corpus / docs / gates | the re-pin sweep + new fixtures + the count update | the corpus count (172 → N) in README + gates.md + skill.go (+ content.go:127 the un-pinned fourth) |

The dependency spine: **I1 → I2** (upsert/delete_for_key need the key); **I3
and I4 are independent** of I1/I2 and of each other (bulk touches the insert
path + wire framing + child tx; nullable touches syntax + checker + read-back +
aggregates); **I5 is independent** (a seam-name + docs); **I6 depends on all**.
Parallel drafting is safe within an increment (file-level lanes); each increment
LANDS alone (discipline §parallel-file-etiquette). Pause points: after I2 (the
keyed surface is user-visible), after I4 (the record surface is complete), never
mid-increment.

## §7 The four flags — resolved by the owner (2026-12-24), recorded

> Each was an open question before I1; the owner's rulings are recorded here
> verbatim-in-intent and the affected sections above carry them. The plan
> below (§9) is amended accordingly.

1. **Keyed read — IN.** `row_for_key(p, key)` joins the keyed-mutation surface:
   the READ completes the keyed family (upsert + delete_for_key alone would
   leave a keyed WRITE-only surface — the family-completeness rule the
   collection family taught). It rides I2's plan (§9.2 amended): the op on the
   wire, the scoped RowStore/ScratchDB read, the verb signature (key arg typed
   to the key field's type; the same scopeWhere belt), the child handlers, the
   parity cells. Scoped like every keyed verb (§4.4); absent key answers the
   same denial shape as a scoped miss (never an existence oracle).
2. **`upsert_for` on a keyless table — refuses at check** (the plan's
   assumption confirmed; §4.3's "never a silent insert" stands).
3. **The has-guard spelling — `row.has(.field)`** (the field-atom form
   confirmed; §3.5 stands unchanged).
4. **Nullable on the declare channel — reserved, not consumed** (confirmed;
   §3.4's reserve-the-bit-now pattern stands — `Nullable map[string]bool` rides
   `SchemaMeta`, the child does not consume it yet).

## §8 Sanity

This note changes no product code: `go build ./...` and `go run ./cmd/belay
test` are unaffected by committing it. Every file:line citation was read at
HEAD `98149f8` (the concurrency arc closed at `cbe87c6`; this branch
fast-forwarded main's findings commit `98149f8`). The build plan's §9 file
paths are verified against the tree at that HEAD, not from memory. The one
number this note rests on — `MaxFrameBytes = 1 << 20` — was read at
`internal/dbproto/dbproto.go:482`.

---

## §9 The build plan

> **BUILT (the arc's six increments landed 2026-12-24; I6 `46bc74d`; this section is the executed record).**
> §9 is the build plan the flash lanes execute. It follows the storage §7 and
> tenancy RFC §8 standard: file-level work lists verified at HEAD, per-increment
> gates/commits/risk registers, the dependency spine, and sizing by **pin
> surfaces**, not LOC. The five feature rulings (§0: 1/2 bulk, 3 nullable, 4/5
> keyed, 6 the seam) distribute across I1–I5; I6 is the closing re-pin sweep.
> **The C-tier boundary note stands for the whole arc:** these surfaces are
> interpreter-first — the compiled tier speaks no dbproto (db block: the C
> ScratchDB twin is a partial, interpreter-only demo convenience), so every
> increment is interpreter + child only; the C-parity arc carries the compiled
> tier's db surface later, and the audit's matrix grows a row per ruling when it
> does.

### 9.0 Dependency spine, parallelism, pause points

- **Strict order: I1 → I2 → I6; I3 and I4 are independent leaves; I5 is an
  independent leaf.** I1 (keys) must precede I2 (keyed mutation). I3 (bulk) and
  I4 (nullable) touch disjoint surfaces and land in either order. I5 (the seam)
  touches only the routing-policy comment + docs. I6 (the sweep) depends on all
  five.
- **Parallelism within an increment:** file-level lanes are safe (single repo,
  no concurrent *commits*). I3 and I4 *may* be drafted in parallel lanes, but
  each LANDS alone.
- **Pause points:** after I2 (keyed surface user-visible), after I4 (the record
  surface complete), after I6 (the arc closed). Never mid-increment.
- **Resume prompt per increment:** "verify `git log --oneline -1` is
  `<increment commit>`; land `<next>`." Each report names the next increment's
  first file and its gate.

### 9.1 I1 — natural keys: plumb composite, ship single

**Files (exact, verified at `98149f8`):**

- `syntax/ast.go:217` — `FieldDecl` gains `Key bool`; `syntax/ast.go:257`
  `RowsDecl` doc text gains the `key` spelling.
- `syntax/parse.go:811` (`parseRowsDecl`) → the struct-field grammar in
  `parseStructFields` — accept a `key` suffix on one field; refuse two `key`
  fields in one schema (parse-time or check-time — the checker is the authority,
  per the storage arc's "reserved-name check is the checker's job").
- `syntax/parse_test.go` + `fmt/fmt.go` (`formatStructField`) + `fmt/fmt_test.go`
  — parse/format round-trip for `key`.
- `construct/scope.go:94` — `RowsSchema` gains `KeyFields []string` (declaration
  order); `collectRowsSchemas` (127–164) fills it from `field.Key`.
- `check/scope.go:118` (the field loop in `checkRowsDecls`) — validate: at most
  one `key` field; a `key` on a `Secret<String>` field is refused (a secret key
  is a contradiction — the key is the record's public identity). A `key` field
  is implicitly required (a key cannot be nullable — it is the identity; a
  nullable key is a check refusal).
- `internal/dbproto/dbproto.go:165` — `SchemaMeta` gains `KeyFields []string
  \`json:"key_fields,omitempty"\``; the `FieldTypes`/`TenancyFields` vocabulary
  is unchanged (the key is a *field name*, already allowlist-gated).
- `interp/dbcore.go:383-436` (`dbSchemaMeta`) — render `KeyFields` into each
  `SchemaMeta` from the schema's declared key.
- `cmd/belay-db/main.go` (`tableDDL`/`initSchema`, the `OpDeclare` handler) and
  `cmd/belay-db-pg/main.go` (the twin) — derive the UNIQUE expression index from
  `KeyFields[0]` (SQLite `json_extract(fields, '$.<key>')`, Postgres
  `(fields->>'<key>')`), alongside the existing idempotent DDL.
- `cmd/belay-db/main_test.go`, `cmd/belay-db-pg/main_test.go`,
  `cmd/belay-db-pg/parity_test.go` — the declare channel carries `KeyFields`;
  the DDL creates the unique index; a parity declare cell asserts byte-identical
  responses.
- `check/rows_*_test.go` (new or extended) — the single-key accepted, two-`key`
  refused, `key` on Secret refused, nullable-key refused pins.

**Gates:** `go build ./...`; `go test -count=1 -timeout 30m ./...` (full suite —
syntax/check/interp/both children are shared surface); `go vet ./...`;
`go run ./cmd/belay test` (172/172 — no verdict change; I1 adds no fixture).

**Commit:** `db: natural keys plumb composite and ship single — the key field, KeyFields on the declare channel, the child's UNIQUE expression index`

**Risk register:** (a) a `key` field whose extraction index the child fails to
create (a schema with a key but a missing/empty `KeyFields`) — caught by the
child DDL test; (b) a key name that collides with a tenancy column or is not a
legal identifier — caught by the existing `TenancyFields`/`ValidIdentifier`
gates at declare; (c) the formatter drops the `key` suffix — caught by the fmt
round-trip pin.

### 9.2 I2 — keyed mutation: native-atomic upsert + keyed delete + the keyed read

> **Amended (the owner's flag ruling 1):** the keyed read `row_for_key` joins
> I2 — the READ completes the keyed family. Every line below that said
> "upsert + delete_for_key" now means all three keyed verbs; the added files
> are named inline.

**Files (exact, verified at `98149f8`):**

- `internal/dbproto/dbproto.go:234-259` — three new ops `OpUpsertFor = "upsert_for"`, `OpDeleteForKey = "delete_for_key"`, and `OpRowForKey = "row_for_key"`; `Request` gains `Key map[string]Value
  \`json:"key,omitempty"\`` (the key value(s), a single-field map for the
  single-key form) — the key rides as a tagged value, not a string, so a typed
  key cannot be confused with SQL text.
- `interp/rowstore.go:45-103` — `RowStore` gains `UpsertFor(table, sv, nowMillis,
  row) (*RowValue, bool)` (replace-all, scoped), `DeleteForKey(table, sv,
  nowMillis, key *RowValue) bool` (scoped), and `RowForKey(table, sv, key
  *RowValue) (*RowValue, bool)` (scoped — the read sibling, same denial
  contract); all documented with the same denial contract as
  `InsertFor`/`DeleteFor`.
- `interp/scratchdb.go` — the three new methods on the deterministic backend
  (in-memory, key extraction from the row's fields, replace-all, scoped; the
  keyed read returns the row or the scoped miss).
- `interp/dbcore.go:895-990` — `dbForeignStore.UpsertFor`/`DeleteForKey`/
  `RowForKey` (the `OpUpsertFor`/`OpDeleteForKey`/`OpRowForKey` builders,
  mirroring `UpdateFor`/`DeleteFor`); `dbcore.go:167` (the scoped-op dispatch)
  admits the three ops.
- `interp/gym.go:858` (`dbScopedVerbs`) + the `callDb` switch (1296–1374) —
  three new cases: `upsert_for` (row arg, keyed by the declared key field),
  `delete_for_key` (key arg), and `row_for_key` (key arg → the Row or the
  scoped miss); the table resolves via the row's `Table` tag
  (`gym.go:1335-1344`) exactly as `insert_for` (the keyed read resolves via the
  declared table's key field type).
- `check/` — the three verb signatures: `upsert_for(p: Principal<R, Write>, row:
  Row) -> Result<Row, DbError>`, `delete_for_key(p: Principal<R, Write>, key:
  K) -> Result<Unit, DbError>`, and `row_for_key(p: Principal<R, Read>, key: K)
  -> Result<Row, DbError>` where `K` is the declared key field's type; a
  `upsert_for`/`row_for_key`/`delete_for_key` on a table with NO `KeyFields`
  is a check refusal (`E_TYPE` naming the missing key); the key arguments are
  type-checked against the key field's type.
- `cmd/belay-db/main.go:1051-1110` (`insertFor`) + the sibling `cmd/belay-db-pg/main.go`
  — `upsertFor` (the `INSERT … ON CONFLICT (<key-expr>) DO UPDATE SET fields =
  excluded.fields`, then the scope-belt read-back), `deleteForKey` (`DELETE …
  WHERE <key-expr> = ? AND <scopeWhere>`), and `rowForKey` (`SELECT … WHERE
  <key-expr> = ? AND <scopeWhere>` — the same scope belt; absent key answers
  the same denial shape as `delete_for` on an absent id), all applying
  `scopeWhere` (§4.4).
- `cmd/belay-db/main_test.go`, `cmd/belay-db-pg/main_test.go`,
  `cmd/belay-db-pg/parity_test.go` — upsert-insert, upsert-replace (a field
  dropped by the source is dropped from the record), delete-by-key,
  row-for-key (hit + the scoped miss), and the scoped-keyed-verb pin (an
  owner's key answering `denied` against another owner's row).

**Gates:** full suite; `go run ./cmd/belay test` (172/172 — I2 adds no fixture;
  the keyed verbs pin at the unit + parity surface first).

**Commit:** `db: native-atomic upsert, keyed delete, keyed read — ON CONFLICT replace-all, delete_for_key, row_for_key, keyed verbs scoped like every verb`

**Risk register:** (a) the check-then-act race sneaking back — caught by the
  SQL-shape assertion (the ONE-statement native-atomic shape, the
  `TestKeyedUpsertInsertsThenReplaces` SQL diagnostic: no SELECT rides the
  upsert path) plus the parity `keyed_upsert` cell — the guarantee holds
  structurally via the single statement and the child's single-writer serve
  loop, and by the review rule "never check-then-act in the parent"; (b)
  the scope belt dropped on a keyed verb (a cross-tenant key leak) — caught by
  the scoped-keyed-verb pin; (c) replace vs merge conflation (a dropped field
  persisting) — caught by the upsert-replace test; (d) a keyless-table
  `upsert_for` slipping to a silent insert — caught by the check refusal pin.

### 9.3 I3 — bulk: collections on the verbs + the chunked transaction

**Files (exact, verified at `98149f8`):**

- `internal/dbproto/dbproto.go:179-206` — `Request` gains `Rows []map[string]Value
  \`json:"rows,omitempty"\``, `Batch string \`json:"batch,omitempty"\``, `Final
  bool \`json:"final,omitempty"\`` (the op stays `insert_for`).
- `interp/dbcore.go` — `dbForeignStore.InsertFor` (944) gains the bulk branch: a
  `BulkInsertFor(table, sv, nowMillis, rows []*RowValue)` that (i) chunks by
  measured size against `dbproto.MaxFrameBytes`, (ii) mints a set-wide `Batch`
  ID, (iii) sends the frames sequentially holding the round-trip lock, `Final`
  on the last, (iv) maps the child's named-record failure to `DbError`.
- `interp/gym.go:1322-1353` (`insert_for`) — the `List<Row>` argument form: a
  `ListValue` of `*RowValue` dispatches to `BulkInsertFor`; a single `RowValue`
  stays the single-row path. The checker admits `List<Row>` where it admits
  `Row`.
- `cmd/belay-db/main.go:1051-1110` (`insertFor`) — the bulk branch: `Rows` present
  → the per-`Batch` transaction (§2.3): `pendingBatches map[string]*sql.Tx`
  guarded by the write loop; first-frame `Begin`, middle frames insert, `Final`
  commits; any error rolls back and answers `ErrorBulkRecord(batch, index,
  record-render)` (a new `dbproto` helper, byte-identical across children).
- `cmd/belay-db-pg/main.go` — the twin (the same helper; Postgres's
  `json`/`JSONB` insert path).
- `interp/dbcore_test.go`, `cmd/belay-db/main_test.go`,
  `cmd/belay-db-pg/main_test.go`, `cmd/belay-db-pg/parity_test.go` — the bulk
  round-trip, the all-or-nothing rollback (a mid-batch failure rolls back the
  earlier frames and names the record), the cross-frame tx (a batch spanning
  two frames commits atomically), the frame-cap test (no chunk's frame exceeds
  1 MiB), the abandoned-batch note.

**Gates:** full suite; `go run ./cmd/belay test` (172/172 — I3 adds no fixture;
  the chunking/tx pins at the unit + parity surface).

**Commit:** `db: bulk is collections on insert_for — Rows/Batch/Final on the wire, the per-call transaction across frames, all-or-nothing`

**Risk register:** (a) an interleaved op onto a child mid-batch (a torn batch)
  — caught by the round-trip-lock invariant + a concurrent-serve test; (b) a
  frame that exceeds the cap (the child answering `ErrorFrameTooLong` mid-batch
  → a rollback) — caught by the frame-cap test; (c) a partial commit (the
  all-or-nothing guarantee broken) — caught by the rollback test; (d) the
  single-row path regressing (a `Row` now taking the bulk branch) — caught by
  the existing `db_insert_readback` corpus fixture staying byte-identical.

### 9.4 I4 — nullable: `?` + the checker-proven has-guard

**Files (exact, verified at `98149f8`):**

- `syntax/ast.go` (`Type` or `FieldDecl`) — a `Nullable bool`; `syntax/parse.go`
  (the field-type grammar) accepts the trailing `?`; `fmt/fmt.go` + `fmt_test.go`
  round-trip.
- `construct/scope.go:94` — `RowsSchema.Fields[name].Nullable` (or a `Nullable
  map[string]bool`, parallel to `Secrecy`/`Queryable`).
- `internal/dbproto/dbproto.go:165` — `SchemaMeta` gains `Nullable map[string]bool`
  (reserved; the child does not consume it yet — JSONB needs no column change).
- `check/scope.go:1082-1136` (`checkRowRecord`) — a nullable field's omission in
  the record literal is legal (the required check skips it); a non-nullable
  field's omission still refuses (the §3.3 relaxation).
- `check/` (new `has` support) — `row.has(.field)` as a guard *citation*: the
  checker records `has(field)` in the `when` body's assumption set; a field
  access `row.<field>` on a nullable field carries the `has(field)` obligation,
  proven via the existing guard-entailment machinery (`check/proof.go`
  `guardsEntailed`); an unguarded access refuses (`E_`-shaped, the taint
  discipline applied to absence). The `.field` atom resolves via the
  `DbTable`-bound handle (E_AGG_FIELD) so a misspelled field is refused.
- `interp/interp.go:1431` (`getField`/`field`) — a Row method `has` (or the
  field-presence evaluation) returns the presence fact; a guarded access is
  runtime-reachable only when present (the checker proved it), so the missing-
  key error path is unreachable there.
- `check/rows_nullable_test.go` (new) — the nullable-record fixture (omit is
  legal), the has-guard pass (guarded access checks green), the has-guard
  refuse (unguarded access refuses), the aggregate-skip (a fold over a nullable
  Int skips absent, still refuses a present non-Int).
- `interp/scratchdb.go` + `cmd/belay-db/*` — the aggregate fold skips absent
  fields (the `AggregateFor` paths, `rowstore.go:102`); a present non-Int still
  `AggBadField`.

**Gates:** full suite; `go run ./cmd/belay test` (172/172 — I4 adds no fixture;
  the nullable/has-guard pins at the unit surface).

**Commit:** `check: nullable fields — String? plus the checker-proven has guard, absence by wire omission, aggregates skip absent`

**Risk register:** (a) the three-valued trap sneaking back (a null tag or a
  tri-state comparison) — caught by the 4-tag codec's exactly-one-pointer
  refusal (unchanged) + a nullable fixture asserting no null representation
  exists; (b) the has-guard under-proving (an unguarded access slipping through)
  — caught by the has-guard refuse fixture; (c) the has-guard over-proving (a
  non-nullable field wrongly demanding a guard) — caught by the serial-behavior
  pin (non-nullable access carries no obligation); (d) a nullable Secret field
  echoing — caught by the no-echo-with-has-guards fixture (§3.7).

### 9.5 I5 — the pack-SQL seam: plumb, don't program

**Files (exact, verified at `98149f8`):**

- `interp/dbcore.go` — the `dbRoutePolicy` doc comment (§5.5 (e)) names the
  **raw-transport route** as a future policy target (a COPY/stream route), so
  the seam is plumbed (a route name the policy *may* return) without a second
  connection path; no op, no wire tag, no child handler lands.
- `docs/agent/blocks/db.md` — the pack-SQL seam paragraph (pack-owned SQL,
  values-only, the four dangers §5.2, the not-programmed status).
- `.redteam/design-record-surface.md` — §5 IS the contract the future arc
  executes against (this increment verifies it is prominent and complete, not
  a stub).

**Gates:** full suite (the doc-only + comment-only increment; `dbcore.go`'s
  comment change is a build-neutral edit); `go run ./cmd/belay test` (172/172).

**Commit:** `docs: the pack-SQL seam plumbed and recorded — pack-owned SQL values-only, the four dangers named, the raw-transport route named in the policy seam`

**Risk register:** (a) the seam being credited as "safe because pack-owned"
  without the re-audit step — caught by the §5.2 wording landing verbatim and
  the db block mirroring it; (b) a raw-transport route being programmed here —
  caught by the review rule "I5 plumbs, does not program" (no op, no wire tag).

### 9.6 I6 — fixtures / corpus / docs / gates

**Files (exact):**

- Corpus fixtures under `testdata/redteam/` — **new:** `bulk_insert_many.belay`
  (a multi-row `insert_for(p, [...])` round-trips), `bulk_rollback_names_record.belay`
  (a mid-batch failure rolls back and names the record), `nullable_absent.belay`
  (a nullable field omitted, read back under a has-guard), `nullable_has_guard_refuse.belay`
  (an unguarded nullable read refuses at check), `nullable_aggregate_skip.belay`
  (a fold skips absent, refuses a present non-Int), `key_declare.belay` (a
  `key` field declares), `upsert_replace.belay` (an upsert replaces, a dropped
  field is dropped), `delete_for_key.belay` (a keyed delete), `upsert_scoped.belay`
  (a keyed verb is scoped — another owner's key answers denied),
  `secret_nullable_no_echo_has_guard.belay` (the §3.7 interaction). Each with a
  `.belay.expect` sidecar; **the 172 count WILL change** — update `README.md` +
  `docs/agent/blocks/gates.md` + `sitegen/skill.go` (the three pinned surfaces,
  `corpus_count_pin_test.go:85-90`) **and** the un-pinned `sitegen/content.go:127`
  fourth surface in the same commit (storage §11.8).
- `docs/agent/blocks/db.md`, `docs/agent/blocks/checker.md`, `docs/GRAMMAR.md`
  (the nullable/`?`, the has-guard, the key field, the bulk + upsert +
  delete_for_key verbs, the pack-SQL seam), `docs/BUILTINS.md` (regenerated),
  `docs/SKILLS.md` (the data section gains the new verbs), `sitegen/` mirrors.

**Gates:** the full ladder — `go build ./...`; `go test -count=1 -timeout 30m
  ./...`; `go vet ./...`; `go run ./cmd/belay test` (N/N, the re-counted
  verdicts); `go run ./sitegen`. Regen diagnostics-then-refs if any E-code
  changed (nullable/keyed refusals may add one — regen in that increment, not
  here, per the drift-pin rule).

**Commit:** `docs: the record-surface arc re-pins fixtures, docs, and the corpus — bulk, nullable, keyed, the seam, recounted verdicts`

**Risk register:** (a) a verdict change landing silently — caught by the
  verdict-diff gate; (b) the fourth un-pinned count surface (`content.go:127`)
  drifting — updated in this same commit; (c) a new refusal without its
  diagnostics/refs regen — caught by the drift pins.

### 9.7 Definition of done (the whole arc)

- I1–I6 landed on the design branch, each green: build, full suite (30m), vet,
  corpus (N/N), sitegen.
- **Bulk:** `insert_for(p, [r…])` is a form of the verb; the child holds a
  per-call transaction across frames and commits on the last frame;
  all-or-nothing per call (any chunk failing rolls back the call and names the
  record); no chunk's frame exceeds 1 MiB.
- **Nullable:** `String?` parses, checks, formats; absent = key omitted on the
  wire; read-back requires a checker-proven `has` guard; aggregates skip absent;
  serial (non-nullable) behavior unchanged; the corpus's pre-arc 172 fixtures
  are untouched except the deliberate re-pin sweep.
- **Keyed:** `field: String key` declares; `KeyFields` rides the declare channel
  (single = length 1); the child's DDL carries the UNIQUE expression index;
  `upsert_for` is native-atomic replace (ON CONFLICT); `delete_for_key` deletes
  by key; `row_for_key` reads by key (the owner's flag ruling); all scoped
  like every verb.
- **The seam:** §5 records the why + the four dangers prominently; the routing
  policy names the raw-transport route; nothing is programmed.
- **The C-tier boundary:** recorded — these surfaces are interpreter-first; the
  compiled tier's db surface is the C-parity arc's future, and the audit's
  matrix grows a row per ruling when it lands.
- The corpus re-pinned + recounted in all four count-carrying surfaces in one
  commit.

### 9.8 Sizing (pin-surface-led, the storage §7.9 3–6× lesson applied up front)

| increment | LOC band | lanes | step budget | the pin surfaces that ARE the budget |
|---|---|---|---|---|
| I1 | 250–450 | 1–2 | 120–180 | the declare-channel golden (KeyFields on the wire); the checker single-key/secret-key/nullable-key refusals; the child DDL test ×2 children; the parity declare cell; the fmt round-trip |
| I2 | 400–700 | 2–3 | 180–280 | the upsert/delete tests ×2 children (the ON CONFLICT SQL + the scopeWhere belt); the scoped-keyed-verb pin; the replace-vs-merge pin; the keyless-upsert refusal; the parity keyed cells |
| I3 | 400–700 | 2 | 180–280 | the bulk round-trip; the all-or-nothing rollback (names the record); the cross-frame tx; the frame-cap test; the byte-identical single-row regression pin |
| I4 | 500–800 | 2–3 | 200–300 | the nullable record fixtures; the has-guard pass + refuse fixtures; the aggregate-skip fixture; the no-echo-with-has-guards fixture; the serial-behavior pin |
| I5 | 100–200 | 1 | 30–60 | the routing-policy seam comment/test-double; the db block mirror |
| I6 | 400–700 | 2 | 140–200 | 10 new corpus fixtures + sidecars; the four-surface count re-pin; the docs/BUILTINS/SKILLS/sitegen mirrors; diagnostics-then-refs |

Total ~2,050–3,550 LOC, ~10–13 lane-increments. The 3–6× calibration is
*baked into* the bands above (not applied after): the checker's has-guard
proof, the child's two-dialect ON CONFLICT + expression-index DDL, and the
chunked transaction are each "one seam that fans across syntax/construct/check/
interp/dbproto/both-children/corpus" — the exact shape the storage I7 lesson
named as the 5-lane reality. A lane that sees I2/I3/I4 as "one lane each" is
re-reading the storage actuals wrong; they are the arc's mass and are sized
accordingly.
