# Design — the storage-generalization arc: rows schemas become real tables

> **STATUS: DESIGN — DESIGNED 2026-12-21, RATIFIED BY OWNER (§1's five rulings);
> ARC UNSCHEDULED.** INVESTIGATION → DESIGN note only; nothing in this file is
> scheduled to build. This note supersedes nothing. It **composes with**:
> - `.redteam/design-sqlite-postgres-spec.md` — the **child-owned DDL model**.
>   That arc's ruling stands: the child owns `CREATE TABLE IF NOT EXISTS` at
>   init, idempotently, and SQL never crosses the seam program-ward. This arc
>   changes *who describes the shape* (the program now sends structured schema
>   metadata; the child still writes every byte of dialect), not *who owns DDL*.
> - The **db-at-rest sealing investigation** — it seals the `fields`-blob
>   boundary (row payloads at rest are an opaque sealed blob + scope columns).
>   That boundary **survives generalization**: a named rows schema describes the
>   *field vocabulary inside* the blob; the at-rest shape stays blob-plus-columns.
>
> Written at `5893565` (clean). Product code unchanged by this pass; this note
> is the pass.

---

## §1 The rulings (owner, 2026-12-21 — recorded verbatim in intent)

Five rulings came down in conversation on 2026-12-21. They are the spine of
this design; everything in §3 derives from them.

1. **No default table.** Belay is a general web-backend language; users make
   and build what they need. The premade scoped table (`id/owner/school/
   created_at/fields`, seeded students) is a **v1 vertical slice** — a demo
   surface — and it **must generalize**. No `students` table is a language
   fact; it is scaffolding.
2. **Tenancy = AUTO-INJECT (ruled).** Every app-declared table automatically
   gets `id / owner / org / created_at`. The app declares its business fields;
   the tenancy columns are structural, present before the app names a single
   one. The scope belt stays uniform across every table.
3. **Per-schema tenancy REFUSED (ruled) — the one-idiom violation.** The scope
   Kind on the signed claim already varies tenancy (`admin`/`owner`/`shared`);
   a schema-level opt-out would be a **second, competing mechanism for the same
   job**. Tenancy variation belongs to **TOKENS** (signed, reviewable,
   revocable), not schema declarations (silent, mis-declarable). This is the
   design's core security argument, stated once here and leaned on everywhere
   below: **uniform injection makes tenancy STRUCTURAL** — the child writes the
   predicate; the app cannot forget it. **Per-schema would make it
   DECLARATIVE** — a table can be mis-declared public, and instead of one
   audited predicate path there are N per-table audit paths, one per opt-out
   table, each silently wrong in its own way.
4. **`school` → `org` (ruled; name chosen by the lead).** Rationale: agents
   reach for `org` first — it is the shared-container concept they already know
   from Stripe, GitHub, Clerk, and WorkOS. `tenant` implies configurable
   tenancy, which ruling 3 just refused. `workspace` and `team` are
   product-specific vocabulary. `org` also reads naturally in demo code
   (`.acme`).
5. **Shared/global data (config, lookups, public content) is handled by a
   scope kind** (token-level, e.g. a public/shared kind on the signed claim),
   **NOT a schema-level opt-out**. This is the same one-idiom logic as ruling
   3 applied to the other direction: the token says what a principal may see;
   the schema never does. **Flagged as an open design item** (new Kind
   value(s) on the claim — designed when the arc is scheduled, §8).

---

## §2 The problem — the four hardcoded copies, and the wire that forces them

The v1 vertical slice's `students` table exists as a **byte-for-byte (or
shape-for-shape) copy in four places**, and the wire protocol is **shape-bound
to one table**, so today no program can address a second one.

### 2.1 The four copies

| # | Site | What is copied | Fidelity |
|---|---|---|---|
| 1 | `cmd/belay-db/main.go:88-96` | `tableDDL` — `CREATE TABLE IF NOT EXISTS students (id/owner/school/fields/created_at)` | **12 literal `students` sites** in the file (DDL, seed inserts, the op→SQL bodies, the column-evolution ALTER) |
| 2 | `cmd/belay-db-pg/main.go:139-145` | `tableDDL` — the Postgres twin (`BIGSERIAL`, `JSONB`), plus `createdAtColumnDDL` | **12 literal `students` sites** — byte-for-byte the same column list, dialect-renamed |
| 3 | `interp/scratchdb.go:53-73` | The seed: `scratchNames`, `scratchTags`, and `OwnerSchool` (the deterministic IDOR map: s1 owns 1-4, s2 owns 5-10, sch1 covers 1-8, sch2 covers 9-10) | the third copy of the seed/shape — the reference the twins pin against |
| 4 | `backend/runtime/runtime.c:2013-2059` | `bel_mix` + `bel_scratch_names` + `bel_scratch_tags` + `bel_db_row` — the C ScratchDB twin | a **PARTIAL** copy: the C rows carry `id/name/tag/value` only — **no owner/school columns, no scoped ops** — the compiled tier speaks no dbproto |

Copies 1-3 are a maintenance sync burden today (the `TestSeedParityWithInterp`
pin in `cmd/belay-db-pg/main_test.go:360-382` exists precisely because the seed
is triplicated). Copy 4 is a *lesser* twin by design — the interpreter-only db
boundary — but it is the same demo shape hardcoded in a fourth language.

### 2.2 The wire is shape-bound — the structural reason there is one table

The protocol the children speak cannot name a table, so no program can ask for
one:

- `internal/dbproto/dbproto.go:117-129` — `Request` carries `{id, op, scope,
  row_id, row, trace, field, since}`. **No table/schema field.** Every request
  implicitly addresses the child's one table.
- `syntax/ast.go:239-244` — "**At most one rows schema is used per program**
  (the first in deterministic order when several are declared); it is the row
  shape every DbScope sees." The checker caps the vocabulary at one table by
  rule.
- `check/scope.go:863-956` — the full `DbScope` method switch (`rows`,
  `rows_since`, `count`, `sum/avg/min/max`, `count_by/..._by`, `row`,
  `update`, `insert`, `delete`, `narrow`). **No verb takes a table argument**;
  each returns the one `Row` type (`ListType(Type{Text: "Row"})`).

So the vertical slice is not an accident of styling — it is *enforced* by three
layers: the wire has no selector, the checker allows one shape, and the verbs
have nowhere to put a table name. Generalizing the store means opening all
three, in that order, with the security requirement of §3.2 attached to the
first.

---

## §3 The design (the ratified shape)

### 3.1 Named rows schemas become real tables

A `rows Notes { title: String, done: Bool }` declaration **is** a table
declaration. The compiler/interpreter does not send SQL and never will; it
sends **structured schema metadata**:

- the **table name** — `rows Notes` maps to table `notes`, or an explicit
  table name if the decl carries one (the spelling is an open item, §8);
- the **field names and types**, in declaration order, drawn from the existing
  4-tag wire map (`interp/dbcore.go:669-702` — `valueToWire`/`wireToValue`:
  Int → `i`, String → `s`, Atom → `a`, Bool → `b`; anything else already
  refuses with "has no db wire representation", and that refusal is the
  field-type vocabulary gate);
- the **scope-column policy** — which tenancy columns the child must enforce
  (§3.3: always all of them; the policy field exists so the contract is
  explicit on the wire, not implicit in the child's guess).

The checker validates the fields against the existing rows-decl machinery
(`E_AGG_FIELD`/`E_AGG_TYPE` today) and additionally refuses anything outside
the 4-tag vocabulary, so a field that cannot cross the wire never reaches a
child.

**Each child emits its own dialect `CREATE TABLE IF NOT EXISTS`** from that
metadata — child-owned DDL per RUN-3 (`docs/GRAMMAR.md:4340-4343`: "SQL never
appears in-language, so SQL injection is not merely filtered — it is
inexpressible"). `cmd/belay-db` emits the SQLite spelling, `belay-db-pg` the
Postgres spelling (`BIGSERIAL`, `JSONB`), and any future engine child its own.
The child's DDL stays covered by the `binary_sha256` pin — the trust boundary
the engine-pack arc already established. The `fields`-blob model is retained:
app fields serialize into the blob column exactly as the seed's
`name/tag/value` map does today; the tenancy columns (§3.3) are real columns
beside it, because they are what the predicate reads.

### 3.2 No new CRUD ops — a table selector, MAC-bound

**The 16 dbproto ops are table-agnostic in intent** (`row, rows, count,
rows_for, rows_since, count_for, row_for, update_for, insert_for, delete_for,
sum_for, avg_for, min_for, max_for, health, close`) and **stay exactly as
they are**. The arc adds a **table/schema selector to `Request`** — one field
— and **binds it into the signed `ScopeClaim`**.

**The sharp security requirement, stated as a gate:** today the v2 scope MAC
covers `Kind/Owner/School/Write/ExpiresAt/ScopeID` **only**
(`cmd/belay-db-pg/main.go:644-655` — the `authcore.ScopeClaim` literal fed to
`VerifyScopeMAC`; the MAC input field list is `authcore/claim.go:180`). A
table selector that rides `Request` **unMACed** would mean a scope token
minted for table A is verifiable and replayable against table B — **scope-token
replay across tables**: an `owner`-scoped token over `notes` would authenticate
the same MAC over `salaries`. The selector **MUST be inside the MAC input** —
the claim gains a Table/Schema field (see §8 for the versioned-handshake
consequence), `VerifyScopeMAC` binds it, and the child refuses any request
whose selector disagrees with the verified claim. Uniform injection (§3.3) and
the MAC-bound selector are the two halves of the same property: **tenancy and
reach are both facts about the signed token, never about the unsigned
request.**

### 3.3 Tenancy auto-inject — the belt stays ONE audited path

Every app-declared table gets `id / owner / org / created_at` **automatically**
— ruling 2. The app declares business fields; the tenancy columns are not
declared, not optional, and not nameable by the app (a business field named
`org` collides and is refused at check, naming the reserved set).

Consequently:

- `scopeWhere` / `rowVisible` / `scopeVisible` — the pushdown predicate, the
  row re-check, and the set re-check — are **unchanged in logic, renamed in
  column**: `school = ?` becomes `org = ?`. That is the entire diff to the
  belt's *shape*.
- The belt stays **ONE audited path**: one predicate family, written once in
  the shared protocol package (proven-once, used-twice by both children since
  the dbproto extraction), re-applied in memory on the way back by every
  store. There is no second mechanism for a table that "opted out", because
  there is no opt-out — ruling 3.
- The seed table and every future table sit under the *same* admin/owner/
  shared semantics the RowStore seam already defines
  (`docs/agent/blocks/db.md`: admin sees all; owner sees its `owner` atom;
  org sees its `org`; every other scope sees none; expired sees nothing and
  grants no write; out-of-scope reads report exactly like missing rows —
  never an existence oracle). Generalization does not touch those semantics;
  it multiplies the tables they run over.

### 3.4 The demo seed becomes opt-in scaffold

The `belay new` skeleton currently relies on the seeded store: its routes call
`db.scoped(p).count()` / `db.row_for(p, id)` / `s.rows_since(since)` against
the vertical slice's pre-seeded rows (`cmd/belay/new.go:317-414`). Under the
generalized store, the scaffold **provides its own rows schema** — a small
app-declared table in the skeleton source, with the demo seed (the
`OwnerSchool` IDOR map and the deterministic name/tag/value permutation)
becoming an **opt-in** artifact for `belay new` (the seed flag/spelling is an
open item, §8).

- The four-copy problem collapses toward **one**: ScratchDB and the children
  stop *owning* a hardcoded table and start *materializing* whatever the
  program declared. The C ScratchDB twin (`runtime.c:2013-2059`) stays a
  partial, interpreter-only test backend (§5: zero C work) — but its hardcoded
  demo shape is no longer a *contract*, only a test convenience.
- The seed's deterministic IDOR map (`s1`/`s2`, `sch1`/`sch2`) is a **demo
  fixture**, not a semantic: with org renames, the demo vocabulary becomes
  `.acme`-shaped (ruling 4), and it exists only when the scaffold asks for it.

---

## §4 What is explicitly refused / out of scope

Enumerated so the lane does not gold-plate, and so the refusals are on record:

- **Per-schema tenancy** (ruling 3) — refused. §1's ruling 3 is the argument;
  §3.3 is
  the shape that makes the refusal enforceable rather than aspirational.
- **SQL/DDL in-language** (RUN-3) — refused, unchanged. The program sends
  structured metadata; the child owns every byte of dialect. A table name is
  a value the checker validates, never a fragment the program authors.
- **ORM** (the 2026-12-02 ruling — intact). No ORM, no query builder, no
  dialect surface above the child seam. The engine-pack spec's "No ORM" guard
  (§5 of that note) carries forward verbatim: hand-written parameterized
  statements in the children, every value a bind parameter.
- **Compiler-side migration ownership** (`docs/MIGRATIONS.md`) — deployment
  owns schema evolution; `migrate/` is a language-source rewriter and is
  unrelated to storage. This arc does not create a migrations framework, does
  not add a version table, and does not give the child an up/down runner. The
  child's idempotent `CREATE TABLE IF NOT EXISTS` + additive column evolution
  (the `ensureCreatedAt` idiom, spec §1.2) remains the whole story.
- **No compiled-tier work (zero C)** — the compiled tier speaks no dbproto;
  the interpreter-only db boundary holds (§5). Nothing in this arc touches
  `backend/runtime` beyond what the ScratchDB twin's *documentation* says
  about it.
- **No new CRUD ops** — §3.2. One selector field on `Request`, not sixteen
  `*_table` op variants.

---

## §5 Sizing

- **Minimal arc: ~900–2,000 LOC** including tests and docs — the wire+claim
  selector with MAC binding, both children parameterized over declared
  schemas, checker/construct support, interp plumbing, scaffold rework,
  fixtures and docs.
- **~500–1,000 LOC** if `rows` only **selects deployment-created tables**
  (the program names tables that exist; the child never creates them) — the
  child-owned-DDL path is what costs the extra ~400–1,000.
- **Full arc (evolution + tenancy redesign): ~2,500–4,500 LOC** — *the
  tenancy redesign is now REFUSED* (ruling 3), which **shrinks the arc**:
  the upper band priced a per-table tenancy mechanism and a redesign of the
  belt; both are deleted. The remaining full-arc band is evolution
  (additive column changes on declared tables across dialects) plus the
  scaffold/demo rework.
- **Zero C work.** The compiled tier speaks no dbproto — interpreter-only db
  today. The C ScratchDB twin is a **sync burden, not a parity gate**: no
  parity cell can fail because the C rows lack tenancy columns, and this arc
  does not close that gap — the interpreter-only db boundary stays named as
  the compiled tier's honest limit.

---

## §6 Blast radius (from the investigation)

Surfaces the arc touches when scheduled, with the families named so the
scheduling conversation can size the fixture work:

- **`belay new` scaffold** — `cmd/belay/new.go:317-414`: the skeleton gains a
  scaffold-provided rows schema; routes re-pointed off the implicit seeded
  store.
- **~25–40 corpus/identity fixtures** under `testdata/`:
  - `db_insert_readback` (the insert-path pin),
  - `r2_rows_since` (the scoped range-query pin),
  - `it3_*` (the aggregate family: bad-field, empty-set, cross-scope),
  - `w40_*` (the scope-spawn family, 18 files),
  - `pg_*` (`pg_engine_declared/`, `pg_dsn_missing_refusal/`),
  - `testdata/identity/`: `db_sqlite.belay`, `serve_db.belay`,
    `serve_project_db.belay`,
  - `report_stage/` (the report projector fixtures).
- **Onboarding receipts #1/#2** (`.redteam/onboarding-2026-12-19.md`,
  `onboarding-2026-12-20.md`): the receipts are **HISTORICAL records — do not
  rewrite them**. They describe the surface as it was at their dates. Future
  onboarding tests run against the new surface; the old receipts stay as
  written.
- **`docs/SKILLS.md` data section** (and its sitegen mirror).
- **`docs/GRAMMAR.md`** shared-table sections (the rows-decl text and the
  "at most one rows schema per program" rule at `syntax/ast.go:239-244`
  dissolve together — one rule, two documents).
- **`docs/agent/blocks/db.md`** — the block is the data-plane record; the
  lane that lands each increment updates it in the same commit (the
  REFERENCES-drift-pin rule).
- **`docs/DATA-PLANE-AUDIT.md`** — the audit's owner/school predicate rows and
  the scope-claim field list (`kind, owner, school, write, expires_at, now`).
- **sitegen mirrors** — the public-site pages that restate the db story.
- **Child test suites pinning exact SQL/DDL** — `cmd/belay-db-pg/main_test.go:308-379`
  (`TestTableDDL`, `TestSQLShapesUsePlaceholders`): these pins assert literal
  `students` SQL; they re-pin against the parameterized shape. The
  seed-parity pin (`TestSeedParityWithInterp`) re-scopes to the opt-in seed.

---

## §7 Increment sketch (for when scheduled)

Land-commit-report-STOP sized, each landing green, resumable-chain pattern:

1. **I1 — wire + claim.** The selector on `dbproto.Request`; the Table field
   on `ScopeClaim` and inside the MAC input (`authcore/claim.go`); the
   versioned handshake for the claim change; **both children parameterized**
   (the op→SQL bodies take the table as a parameter — 12 literal `students`
   sites each collapse). The single-increment guarantee: an unMACed selector
   never exists on the wire, not even for one commit.
2. **I2 — checker + construct.** Multiple named rows schemas accepted; the
   one-per-program cap lifted; table selection spelling on the verbs (the §8
   open question resolved before this increment lands); field-vocabulary
   validation against the 4-tag set; reserved tenancy-column names refused.
3. **I3 — interp plumbing + ScratchDB alignment.** Structured schema metadata
   sent to the child; ScratchDB materializes declared shapes; the demo seed
   moves behind the scaffold boundary; `scopeWhere`/`rowVisible`/
   `scopeVisible` renamed-in-column (`school` → `org`), logic untouched.
4. **I4 — scaffold + seed opt-in + demo rework.** `belay new` provides its own
   schema; the seeded store becomes opt-in; the demo vocabulary goes
   `.acme`-shaped (ruling 4).
5. **I5 — fixtures/corpus/docs/gates.** The §6 families re-pinned; the
   SKILLS/GRAMMAR/db.md/DATA-PLANE-AUDIT/sitegen updates; the gates run the
   **full-suite rule** (the ladder rule landed at `5893565`: cmd/belay pins
   reference these surfaces, so the whole suite runs, not just the touched
   packages).

The chain is strictly ordered; I1 is the security-critical increment and the
only one where a partial landing is a hazard, hence the MAC-binding-first
guarantee above.

---

## §8 Open questions (for the scheduling conversation)

1. **Table-name spelling on the verbs.** `db.scoped(p).rows()` → which table?
   Candidate: **schema-named receivers** — `Notes.scoped(p)` (the schema is
   the namespace the scope is derived *for*), or `db.Notes(p)` (the db object
   carries the selection). The receiver shape determines whether `narrow`
   stays table-safe and whether the `count_by` family reads naturally.
2. **Explicit table name in the rows decl.** `rows Notes { ... }` → `notes`
   today; does the decl ever carry an explicit name (`rows Notes as
   archive_notes`), and is it worth the surface?
3. **The public/shared scope Kind.** Ruling 5's mechanism: new Kind value(s)
   on the signed claim for shared/global data (config, lookups, public
   content). Design when the arc is scheduled — it interacts with the
   Kind-check switch in `authcore/claim.go:140-151` and with the child's
   predicate family (a shared kind must still be non-oracle: rows visible to
   everyone are visible to the *predicate*, not to a bypass).
4. **`org` rename mechanics.** The wire `Scope.School` field
   (`dbproto.go:98`, `json:"school"`) and the `ScopeClaim` MAC input
   (`authcore/claim.go:180`, the `{"school", c.School}` field list) both
   spell `school` today — the rename is a **versioned handshake change**:
   both children and the parent must agree on claim spelling, and v1-tier
   claims (the local-only downgrade path) must be handled honestly rather
   than silently accepted under the new spelling.
5. **Seed default for `belay new`.** Opt-in seed (the scaffold is schema-first,
   seed on request) vs no seed (empty table, the first write is the demo).
   The skeleton's routes currently return counts over seeded rows; the choice
   decides whether `belay new && belay run` prints numbers or zeros.

---

## Sanity

This pass changes no product code: `go build ./...` and
`go run ./cmd/belay test` are unaffected by committing this note. Every
file:line cited above was read at `5893565` before being written here; the
counts (12 `students` sites per child, 18 `w40_*` files, the 4-tag wire map,
the MAC field list) are from the tree, not from memory. When the arc is
scheduled, this note plus `docs/AGENT-INDEX.md`'s db block is the read order;
the scheduling conversation resolves §8 first — question 1 blocks I2,
question 4 blocks I1, and the rest are decidable in-flight.


