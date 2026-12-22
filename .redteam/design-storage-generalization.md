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
- **No privileged default engine (ruling 6)** — SQLite is a pack like
  Postgres; ScratchDB remains the in-kernel sandbox tier.
- **No name-based sealing guesses** — the type (`Secret<String>`) is the
  mechanism; the name lint is advisory only (§10.2.3).
- **No implicit server-side field querying** — field querying is an explicit
  per-field capability (defaults never expose; §11); no range/full-text search
  over sealed fields.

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
- **The ruling-6 pack fold (SQLite pack-ized): ~200–400 LOC on top of the
  minimal band** — pack manifest + declaration handling; the engine registry
  already exists (it opened with the Postgres pack, `057ca67`). The fold rides
  the arc's already-mapped churn — incremental, not additive.
- **Zero C work.** The compiled tier speaks no dbproto — interpreter-only db
  today. The C ScratchDB twin is a **sync burden, not a parity gate**: no
  parity cell can fail because the C rows lack tenancy columns, and this arc
  does not close that gap — the interpreter-only db boundary stays named as
  the compiled tier's honest limit.
- **The sealed-at-rest chain (I6–I7, §10): ~300–500 LOC per child** (seal/
  open in the parameterized INSERT/SELECT bodies, key path, era tags)
  **+ ~300–500 LOC across checker/interp/metadata/lint for the `Secret<String>`
  field layer** — on top of the arc's existing bands.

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
   one-per-program cap lifted; table selection spelling on the verbs
   (resolved: schema-named receivers — see §8.1); field-vocabulary
   validation against the 4-tag set; reserved tenancy-column names refused.
3. **I3 — interp plumbing + ScratchDB alignment.** Structured schema metadata
   sent to the child; ScratchDB materializes declared shapes; the demo seed
   moves behind the scaffold boundary; `scopeWhere`/`rowVisible`/
   `scopeVisible` renamed-in-column (`school` → `org`), logic untouched;
   per ruling 6, the default-engine special case in the interp engine
   selection (`dbcore`'s `dbForeignStore` path — `defaultDBEngine`) is
   removed — mapped db requires a declared engine; unmapped keeps ScratchDB.
4. **I4 — scaffold + seed opt-in + demo rework.** `belay new` provides its own
   schema; the seeded store becomes opt-in; the demo vocabulary goes
   `.acme`-shaped (ruling 4); per ruling 6, the scaffold carries the
   `go.sqlite` engine declaration (+ the schema + optional seed — first-run
   fully explicit).
5. **I5 — fixtures/corpus/docs/gates.** The §6 families re-pinned; the
   SKILLS/GRAMMAR/db.md/DATA-PLANE-AUDIT/sitegen updates; per ruling 6,
   engine-declaration churn in the fixtures/docs families; the gates run the
   **full-suite rule** (the ladder rule landed at `5893565`: cmd/belay pins
   reference these surfaces, so the whole suite runs, not just the touched
   packages).
6. **I6 — the sealing key path + db-level sealing (the closing chain,
   designed 2026-12-22, §10).** `db.key` auto-generated into the sealed
   secrets store on first sealed use; spawn delivery to the child (env first,
   fd-passing as the hardening path); locked-store fail-closed refusal in the
   serve loop; seal/open in both children's parameterized INSERT/SELECT
   bodies (the fields blob only — §10.1); era tags on the sealed rows.
7. **I7 — the `Secret<String>` field layer.** Checker type rules in rows
   schemas; metadata secrecy flags riding the schema-metadata channel; child
   field envelopes (individual AEAD inside the blob, effective even under the
   engine-level opt-out); the no-echo/taint guarantees; the advisory
   did-you-mean lint; docs.

The chain is strictly ordered; I1 is the security-critical increment and the
only one where a partial landing is a hazard, hence the MAC-binding-first
guarantee above. I6–I7 are the arc's closing chain: designed now for one
storage story, landed AFTER I5 on the parameterized storage layer, so the
security-critical I1–I2 reviews stay focused (§10).

---

## §8 Resolved rulings (owner, 2026-12-21)

1. **Verb spelling: schema-named receivers — `Notes.scoped(p).count()` and
   friends.** The namespace is whatever name the user declared for their
   schema (`Notes` here is a placeholder, not a reserved word); the table is
   bound at handle-creation, which matches the MAC-bound claim — the handle
   carries the same table the claim's Table field attests. The
   record-constructor `Notes(...)` keeps working in call position; there is
   no collision to engineer around. **Un-blocks I2** (the verb-spelling
   surface on the checker/construct increment).
2. **No table alias for a single table.** `rows Notes { ... }` maps to
   `notes` and stays that way — no decl-level `as` renaming surface, ever,
   for the single-table case. The owner's extension is the house pattern:
   **composition is functions, not aliases.** Composition over *sets* of
   tables or sets of filters is achieved by functions — helpers that take a
   scoped handle (`Notes.scoped(p)`) and return narrowed/derived handles —
   ordinary code the checker already understands, needing no new
   declaration-level aliasing mechanism. **Un-blocks I2** and keeps the
   decl grammar minimal.
3. **The shared-data Kind: shape now, ship later.** The shape is binding:
   MAC-bound (a real Kind value on the signed claim, checked by the
   `authcore/claim.go` switch), predicate-filtered (`org = ?` — a shared
   row is visible through the *predicate*, never through a no-predicate
   bypass; **admin stays the ONLY no-predicate kind**), and writes remain
   owner-attributed. Named **`shared`**, not `public` — the data plane never
   grants unauthenticated access, and the name should not suggest it. The
   Kind itself ships as its own small increment AFTER the arc, when a real
   app needs it; per-org rows cover lookups in the meantime. **Not
   I-blocking** — nothing in I1–I5 waits on it.
4. **`org` rename mechanics: clean version bump, fail-closed on the old
   spelling, no dual-accept ever.** Both children and the parent move to the
   `org` claim spelling in one release; old-spelling claims are refused
   loudly, not reinterpreted or silently accepted; the v1-tier local path
   re-derives under the new spelling. Owner's rationale: the language went
   public two days ago and has no users yet — the window to fix it properly
   with minimal backwards-compatibility baggage is NOW, by design. Safety
   argument: the child is hash-pinned by the parent (`binary_sha256`), so
   parent/child versions always match — an old released parent mints old
   claims that its own matched child accepts, released v0.1.1 binaries are
   internally consistent, and the skew window is zero; the rename lands in
   the next release. The clean bump breaks no rule. **Un-blocks I1** (the
   versioned handshake for the claim change).
5. **Seed: scaffold-owned.** `belay new --seed` emits seed inserts in the
   app's own Belay source, executed through the real identity/write path —
   the numbers came through the belt, not from a hidden INSERT. The
   child-side hidden seed dies entirely. First-run prints real numbers
   (scaffold-owned seed is the default path the scaffold emits); the
   onboarding benchmark shape survives. **Un-blocks I3/I4** (the demo-seed
   move and the opt-in scaffold rework).
6. **SQLite pack-ized (owner, 2026-12-22): folded into the arc.** With the
   default table gone (§1.1), the only remaining justification for
   SQLite-as-in-kernel was "no engine declaration needed" — and the scaffold
   (schema-first per §8.5) already carries declarations, so one more line
   preserves the first-run experience **through the scaffold** instead of
   through a language privilege: the `belay new` skeleton carries
   `foreign trusted go.sqlite ... engine: go.sqlite` (the Postgres pack's
   spelling) plus the schema and optional seed. This completes engine
   symmetry: the engine registry opened with the Postgres pack (`057ca67`,
   pack-ization increment 1 — not the `0577ca67` first cited), and pack-izing
   SQLite means **no privileged storage engine in the language core** — the
   "no default" thesis extended from tables to engines; one story for every
   engine (the same one-idiom logic that refused per-schema tenancy, §1.3).
   The db capability/checker model goes uniform: all mapped-db access through
   the pack-declared foreign-engine path (the `defaultDBEngine` special case
   in the interp engine selection is removed — I3). **Stays in-kernel
   regardless:** ScratchDB (the interpreter's in-memory rowstore for unmapped
   programs) is NOT SQLite and not a storage engine — it is the sandbox
   tier's simulation, language behavior like the checker; it stays.
   **Distribution unchanged:** packs are vendored in-repo; the `belay-db`
   child still ships with every release. **Cost:** rides the arc's
   already-mapped churn (same fixtures/docs/scaffold surface) — incremental,
   not additive; existing programs using db without declaring an engine
   break, but the arc already breaks those surfaces (~200–400 LOC, §5).
7. **Sealed at rest: designed (see §10), scheduled as the closing chain
   I6–I7 (owner, 2026-12-22).**
8. **The field-query future: designed for coherence now (see §11) — whole-db
   sealing stays the default (owner, 2026-12-22); the query arc itself
   unscheduled.**

---

## §10 Sealed at rest (designed 2026-12-22, scheduled as I6–I7)

The db-at-rest sealing investigation (vault Spec Preferences, 2026-12-21) is
now DESIGNED — the owner ratified the design on 2026-12-22 in conversation.
It lands as the arc's **closing chain (I6–I7, after I5, on the parameterized
storage layer)** — designed now for one storage story, landed after the
tenancy/table work so the security-critical I1–I2 reviews stay focused.
"While we're breaking things anyway" = shared child files + one review
season, **NOT simultaneous increments**.

### 10.1 Fixed points (forced)

- **Scope: the fields blob only.** `id/owner/org/created_at` stay plaintext —
  the child predicate-filters on them (§3.3); sealing them would turn every
  scope query into a decrypt-every-row pass. The boundary survives the table
  generalization by construction: per-table blobs, same shape (the fields
  blob + tenancy columns model of §3.1).
- **Primitives: XChaCha20-Poly1305 AEAD**, per-row random nonce stored with
  the blob. Key handling follows the secrets store's existing patterns (an
  argon2id-derived store master wrapping the db key); **no new crypto
  dependency**.
- **Wrong-key = loud refusal** — the canary pattern; the child never decrypts
  to silent garbage.
- **Locked store = fail-closed.** A sealed db with a locked secrets store is
  unreadable **BY DESIGN**: the serve loop reports the specific refusal and
  never falls back to plaintext.
- **ScratchDB unaffected** — in-memory, nothing at rest.

### 10.2 The owner's rulings (2026-12-22)

1. **Key: AUTO-GENERATED into the sealed secrets store on first sealed use**
   (`db.key`, the `postgres.dsn` pattern), delivered to the child at spawn
   (env first, fd-passing as the hardening path). The honest cost is named
   here, not discovered later: an app that never opted into secrets depends
   on the store being unlocked — **the db's availability couples to the key
   system**. That coupling is the coherent completion of the
   automatic-sealing ruling; it is documented, not discovered.
2. **Opt-out: ONE flag at the engine level.** Mapped engines are sealed by
   default; the engine declaration opts out (spelling decided at build —
   candidate `plain`). All tables sealed or none; one audited path; **no
   per-table opt-out** — the mis-declaration failure mode (passwords on disk
   in the clear) stays refused, by the same structural-vs-declarative
   argument that killed per-schema tenancy (§1.3).
3. **Field layer: `Secret<String>` in rows schemas.** A Secret-typed field is
   individually sealed inside the blob with its own AEAD envelope —
   **ciphertext at rest EVEN under the engine-level opt-out**. It is never
   echoed in logs/errors/traces (the taint face), and it is naturally opaque
   to aggregation (no server-side field queries exist today — no loss). The
   per-field secrecy flags ride the schema-metadata channel this arc builds
   for table names/types (§3.1). The checker carries an **ADVISORY lint**: a
   sensitive-looking field name (password/username/email/token-class)
   declared plain `String` gets a check-time did-you-mean warning suggesting
   `Secret<String>` — static, honest, no false guarantee. **NO
   name-list-guessing for actual protection**: name lists are incomplete and
   fail silently — the guessing is refused, the type is the mechanism.
4. **Rotation: era-tagged blobs.** Each sealed row records its key era; the
   child reads current + previous era and writes current. Rotation is a
   deployment-run re-encrypt; **no online rotation in v1**.

---

## §11 The field-query future (designed 2026-12-22 for coherence; the arc itself unscheduled)

The owner raised the slow-db concern: "if all things are encrypted the db is
largely unusable or very slow." The answer has two halves. **The v1 data plane
has no server-side field queries** — addressing is `id` + plaintext scope
columns; aggregates fold in Go over opened rows; apps parse client-side — so
blob sealing (§10) costs one AEAD op per row and **removes nothing that
exists**. The real tension is the *future* query arc: if it is designed later
without reference to sealing, it either breaks the at-rest story or forces a
rework. So it is **designed now, for coherence** — the interaction is pinned
today so that "least work later" holds. The arc itself remains unscheduled.

### 11.1 The principle: defaults never expose; capabilities are explicit

The same asymmetry as the rest of the arc (§1.3): **tenancy protection is
structural because forgetting = a leak; server-side field querying is an
explicit per-field capability because implicit querying = the same leak from
the other side** — a field sealed by default and implicitly queryable is a
field stored in an index the app never consented to. Sealing and querying
compose under one rule: the default is opaque, the capability is declared.

### 11.2 The field-class model (pinned NOW so the query arc is purely additive)

Three classes in rows schemas:

- plain `String` — **blob-sealed by default** (§10), not individually
  addressed;
- `Secret<String>` — **always sealed, never queryable, never echoed** (the
  §10.2.3 taint face);
- a **queryable mark** — the concept is pinned now; the **spelling is decided
  at build**. An explicitly marked field is the only field the future query
  arc ever touches.

The **schema-metadata channel carries a RESERVED queryable flag from day
one** (the channel this arc builds for table names/types/secrecy flags,
§3.1/§10.2.3). Consequence: when the query arc is built there is **no
wire/claim version bump for the flag, no schema-syntax reshape, and no
migration of declared schemas** — the reserved bit flips from ignored to
consumed. The additive guarantee is the point of pinning the classes now.

### 11.3 The query arc's two-tier contract

1. **Base tier — scope predicate FIRST, then decrypt-and-filter in Go.** The
   child applies the scope predicate on the plaintext columns (`id/owner/org/
   created_at`, §10.1), the store opens the candidate rows' blobs and filters
   on field values in Go. The cost is **O(scope-narrowed candidate set), not
   O(table)** — and it is **correct with sealing by construction**: the
   accidental-slow-db scenario is bounded by the scoped model itself, not by
   an extra mechanism.
2. **Fast tier — blind-index derivatives for explicitly marked fields.** An
   **HMAC of the field value** is stored alongside the row, keyed by an
   **era-tagged key derived from the db key**; equality lookup runs on the
   ciphertext-side index (**no plaintext at rest, no decrypt** to answer an
   equality query). Indexes are **re-derived on rotation with the existing
   era machinery** (§10.2.4) — same rule as the sealed blobs themselves.

### 11.4 The honest limits (stated up front)

**No range queries and no full-text search over sealed fields.** Order-
preserving schemes leak, and inverted full-text indexes are the leak from the
other side — both are outside the design's boundary, named here in the house
honest-limits style. Marked fields get equality only; everything richer stays
client-side or unsealed-by-declaration.

### 11.5 What the query arc adds when scheduled

The **verb surface for field filtering**, the **child-side blind-index
machinery**, and the **mark spelling** — nothing else moves. Metadata is
already reserved (§11.2), schema syntax is stable, sealing is untouched. That
short list is the "least work later" payoff of designing the interaction now.

---

## Sanity

This pass changes no product code: `go build ./...` and
`go run ./cmd/belay test` are unaffected by committing this note. Every
file:line cited above was read at `5893565` before being written here; the
counts (12 `students` sites per child, 18 `w40_*` files, the 4-tag wire map,
the MAC field list) are from the tree, not from memory. When the arc is
scheduled, this note plus `docs/AGENT-INDEX.md`'s db block is the read order;
§8 is resolved (owner rulings, 2026-12-21 — see §8): Q1/I2 and Q4/I1 are
un-blocked and I1/I2 are fully specified; only scheduling remains.


