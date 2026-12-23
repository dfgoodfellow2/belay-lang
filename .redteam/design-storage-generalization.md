# Design — the storage-generalization arc: rows schemas become real tables

> **STATUS: DESIGN — DESIGNED 2026-12-21, RATIFIED BY OWNER (§1's five rulings);
> ARC UNSCHEDULED, BUILD-PLANNED 2026-12-22 (see §7).** INVESTIGATION → DESIGN
> note only; nothing in this file is scheduled to build. This note supersedes
> nothing. It **composes with**:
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
> Written at `5893565` (clean); §7 reworked into the build plan, §8→§10
> renumbered (§9 sealed, §10 field-query), and §11 review findings added at
> `7a21d99`. Product code unchanged by this pass; this note is the pass.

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

**The schema-metadata channel: a `declare` op inside the MAC'd op stream
(RESOLVED by the owner, 2026-12-22).** The child learns the schema metadata —
table names, field names/types, secrecy flags, and the reserved queryable
flag — via a new `declare` op, authenticated like every op: it rides the
MAC'd op stream after the handshake, and the same-UID threat model covers
socket attackers. Declare-ONCE semantics: re-declaration is refused. The
child's table-name allowlist is **exactly the declared names** — that is the
SQL-injection defense of §11.5, since identifiers cannot be bind parameters.
The DDL derivation from the metadata is **deterministic and DOCUMENTED in
this note** (§3.1): the old `binary_sha256` pin covered fixed DDL;
runtime-generated DDL is covered by the documented derivation + the MAC'd
declare. This is not a CRUD op — the "no new CRUD ops" refusal (§4) stands
for the sixteen-row vocabulary; `declare` is a separate, one-shot
metadata op.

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
  partial, interpreter-only test backend (§5: zero C *db-protocol* work) —
  but its hardcoded demo shape is no longer a *contract*, only a test
  convenience.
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
- **No compiled-tier *db-protocol* work** — the compiled tier speaks no
  dbproto; the interpreter-only db boundary holds (§5). Amended per the
  owner's ruling of 2026-12-22 (§11.1/§11.2 RESOLVED): the full `org` rename
  adds a small **MECHANICAL identity rename** in the C tier — the
  `bel_rt_principal_school` attribute, the C role spelling, the mint banner,
  and 4 backend test files — riding I1's rename window. No db-protocol
  behavior in `backend/runtime` changes; the ScratchDB twin's *documentation*
  statement stands.
- **No new CRUD ops** — §3.2. One selector field on `Request`, not sixteen
  `*_table` op variants.
- **No privileged default engine (ruling 6)** — SQLite is a pack like
  Postgres; ScratchDB remains the in-kernel sandbox tier.
- **No name-based sealing guesses** — the type (`Secret<String>`) is the
  mechanism; the name lint is advisory only (§9.2.3).
- **No implicit server-side field querying** — field querying is an explicit
  per-field capability (defaults never expose; §10); no range/full-text search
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
- **Zero C *db-protocol* work** (amended 2026-12-22, §11.1/§11.2 RESOLVED).
  The compiled tier speaks no dbproto — interpreter-only db today. The C
  ScratchDB twin is a **sync burden, not a parity gate**: no parity cell can
  fail because the C rows lack tenancy columns, and this arc does not close
  that gap — the interpreter-only db boundary stays named as the compiled
  tier's honest limit. The full `org` rename adds a small MECHANICAL identity
  rename (the `bel_rt_principal_school` → org attribute, the mint banner, 4
  backend test files) riding I1 — that is identity-surface churn, not
  db-protocol work.
- **The sealed-at-rest chain (I6–I7, §9): ~300–500 LOC per child** (seal/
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

## §7 The build plan

Seven increments, land-commit-report-STOP each, the resumable-chain pattern.
File paths below are from the tree at `7a21d99`, verified, not from memory.
One correction to the sketch that preceded this plan is folded in: **the
`school` → `org` rename is one ATOMIC increment**, not split across I1
(claim) and I3 (belt). §8.4's "clean version bump, no dual-accept" and the
MAC-field-list reality demand it: the claim's `school`/`org` field, the wire
`Scope.School` tag, the row field key `"school"`, and the child's `school`
column all rename in the SAME commit or a claim's `org` value fails to match
the row's `org` key. The plan below therefore lands the rename inside I1,
and I3's belt work shrinks to "already renamed".

### 7.0 Dependency spine, parallelism, resumption

- **Strict order:** I1 → I2 → I3 → I4 → I5 → I6 → I7. I1 is the
  security-critical cutover (the only partial-landing hazard); I2–I3 are the
  checker/interp spine; I4 depends on I3; I5 depends on I1–I4; I6–I7 land
  on the parameterized layer after I5 (§9). I6 → I7 is ordered (I7's field
  envelopes nest inside I6's blob seal; the layering must exist first).
- **Parallelism within an increment:** file-level lanes are safe (single
  repo, no concurrent *commits* — discipline §parallel-file-etiquette). I2
  and I3 can be drafted in parallel lanes, but each LANDS alone (no
  interleaved commits), because I2's checker must accept what I3's interp
  emits.
- **Pause points:** the arc can stop cleanly after I1 (a releasable, fully
  green wire/claim change), after I5 (the storage arc is user-visible), and
  after I7 (the sealed chain). Never mid-increment.
- **Resume prompt per increment:** "verify `git log --oneline -1` is
  `<increment commit>`; land `<next>`." Each increment's report names the
  next increment's first file and its gate.

### 7.1 I1 — wire + claim + the atomic org rename (column, claim field, row key, Kind, C attribute)

**Files (exact):**

- `internal/dbproto/dbproto.go` — add `Table string \`json:"table,omitempty"\``
  to `Request`; rename `Scope.School` → `Scope.Org` (json `"org"`); add the
  schema-metadata message struct (`SchemaMeta{Table, Fields []FieldMeta,
  Secrecy map[string]bool, Queryable map[string]bool}`) and one new op
  `OpDeclare = "declare"` (the transport §7.1 note; RESOLVED 2026-12-22,
  §11.4 — authenticated like every op in the MAC'd stream, **declare-ONCE:
  re-declaration refused**, the child's table-name allowlist = exactly the
  declared names). Comment the selector-is-MAC-bound invariant.
- `authcore/claim.go` — `ScopeClaim.School` → `Org`; canonical TLV field
  `school` → `org`; add `table` to the fixed field order in both `Canonical`
  and `ParseScopeClaim`; **PIN the claim-domain bump `scope/v1` → `scope/v2`**
  (RESOLVED 2026-12-22, §11.3 — the wire `Scope.Version` bumps in lockstep;
  children refuse `scope/v1` claims at handshake by domain string, loudly);
  rename the scope **Kind `School` → `Org`** in the `Canonical` switch
  (RESOLVED 2026-12-22, §11.1/§11.2 — the Kind programs spell must be `Org`).
- `cmd/belay-db/main.go` — parameterize every op→SQL body over the table
  (the 12 literal `students` sites: `tableDDL`, `initSchema` seed, `selectSQL`,
  `queryCount`, `updateFor`, `insertFor`, `deleteFor`, `ensureCreatedAt`,
  `scopeWhere` `school = ?` → `org = ?`, `rowVisible`, `scanRow`); the
  `OpDeclare` handler (DDL-from-metadata, child-owned); org rename in the
  seed/DDL/read-back.
- `cmd/belay-db-pg/main.go` — the same twin work, `$n` placeholders, `JSONB`,
  `org` column, `OpDeclare` handler.
- `interp/dbcore.go` — `scopeToWire` org rename (both v1 and v2 arms);
  thread the table through `dbForeignStore`'s request builders; send
  `OpDeclare` metadata at spawn (after the `health` handshake).
- `interp/scratchdb.go`, `interp/rowstore.go`, `interp/value.go` (`ScopeValue`
  .School → .Org), `interp/identity.go` (`schoolForUser` → `orgForUser`,
  `PrincipalValue.School` → .Org, the `School(sch1)` scope spelling →
  `Org(sch1)`), `interp/gym.go` (mint line) — the ScratchDB/interp half of
  the rename (the C half is RESOLVED — the mechanical rename below,
  §11.1/§11.2).
- **The C mechanical identity rename (RESOLVED 2026-12-22 — rides I1's
  rename window, atomic with the rest):** `backend/runtime/identity.c` —
  `bel_rt_principal_school` → the org attribute, the C role `School` →
  `Org`, the mint banner `… school=sch1 …` → `org=sch1`; plus the 4 backend
  test files (`backend/session_runtime_test.go`,
  `backend/serve_parity_test.go`, `backend/asan_session_test.go`,
  `backend/route_dispatch_test.go` — `row.school` and the role spellings)
  and the mint-banner pins (`backend/identity_runtime_test.go:281`,
  `cmd/belay/run_test.go:50`). Mechanical identity-surface churn only —
  zero C *db-protocol* work (the C tier speaks no dbproto; the
  interpreter-only db boundary holds).
- `authcore/claim_test.go`, `internal/dbproto/dbproto_test.go` (if absent,
  create) — new pins for the field list and the selector.

**Gates:** `go build ./...`; `go test -count=1 -timeout 30m ./...` (full
suite — `interp/` is shared surface); `go vet ./...`;
`go run ./cmd/belay test` (corpus still 163/163 — no verdict change; I1 is a
re-pin not a re-verdict). The parity harness
`cmd/belay-db-pg/parity_test.go` re-pins its scope helpers (`schoolScope` →
`orgScope`, `sch1`/`sch2` → org ids) and drives BOTH children with the table
selector.

**Commit:** `db: the table selector is MAC-bound and the claim bumps to org — wire, claim, Kind, C attribute, both children, one atomic rename`

**Risk register:** (a) a half-landed rename leaves a child verifying `org`
against a `school` column — caught by `TestSeedParityWithInterp` +
`TestRowVisibleBelt`; (b) an unMACed selector replay across tables — caught by
a new fixture (below) that mints an owner-scoped `notes` token and replays it
against `salaries`; (c) the claim-domain question is ANSWERED — `scope/v2`
(2026-12-22); this increment still refuses to land if the bump is not pinned
in the code, but the decision no longer blocks; (d) a half-landed Kind or C
rename (`School` over an `org` column, or `bel_rt_principal_school` beside an
org attribute) — the atomic-increment rule covers it: claim + column +
row-key + Kind + c-attribute land in the SAME commit.

### 7.2 I2 — checker + construct: many schemas, schema-named receivers

**Files (exact):**

- `construct/scope.go` — `collectRowsSchema`/`mergeRowsSchema` (the
  lexicographic-smallest pick, lines 77–108) die; replaced by a plural
  `collectRowsSchemas` returning `map[string]*RowsSchema` with NO name pick;
  `RowsSchema` gains a `Table` (the lowered name) and a `Secrecy`/`Queryable`
  flag map.
- `construct/load.go` (line 146) + `construct/program.go` (line 234) — the
  plural table flows through the project context.
- `check/check.go` — `CheckOptions.Rows *RowsSchema` (line 102) →
  `map[string]*RowsSchema`; `checker.rowsSchema` (line 466) → a map;
  `collectRowsSchema` (line 219) → plural; the `Notes(...)` constructor
  branch (line 2693) resolves against the map by name.
- `check/scope.go` — new dispatch: a callee whose head names a rows schema
  and whose tail is `scoped` produces a **table-scoped handle type** (distinct
  from `DbScope<S>`); `checkRowRecord`/`checkAggSchema`/`checkAggField` take
  the schema explicitly instead of reading `c.rowsSchema`; reserved-name
  refusal (a field or schema named `id`/`owner`/`org`/`created_at` is
  E_ROW_RESERVED, naming the reserved set).
- `syntax/ast.go` — the "at most one rows schema" doc text (lines 239–244)
  dissolves; `RowsDecl` may carry an explicit table name if §8's "open item"
  spelling is resolved (else `rows Notes` → `notes` only).
- `syntax/parse.go` — `parseRowsDecl` (line 783) accepts the field vocabulary
  unchanged; reserved-name check is the checker's job, not the parser's.

**Gates:** full suite; new checker tests (`check/insert_test.go`,
`check/aggregate_test.go` re-point to the named-schema spelling); the
`163/163` corpus unchanged.

**Commit:** `check: named rows schemas become real tables — many schemas, schema-named receivers, reserved-column refusal`

**Risk register:** (a) the `Notes` dispatch shadows the existing
`Notes(...)` constructor — a schema named like a builtin verb (`rows`,
`count`) or a declared type; caught by a new reserved-name fixture; (b) the
plural map drops the deterministic order diagnostics relied on — re-pin
`E_AGG_FIELD` ordering in `check/aggregate_test.go`.

### 7.3 I3 — interp plumbing + ScratchDB materialization + engine symmetry

**Files (exact):**

- `interp/dbcore.go` — `dbForeignStore` becomes table-parameterized (each
  method takes/derives the table); `OpDeclare` metadata is built from the
  program's declared schemas and sent once at spawn; **`defaultDBEngine`
  dies** (lines 142–192, 225, 742): `DBEngineDecl()` refuses a mapped foreign
  with no `engine:` clause (E_ENGINE_UNDECLARED) instead of defaulting to
  `go.sqlite`; `dbEngineChildren`/`dbEngineDialects` drop the special case.
- `interp/scratchdb.go` — ScratchDB materializes whatever schemas the program
  declared (empty = no rows, no seeded `students`); the `OwnerSchool`/seed
  permutation move behind the scaffold boundary (I4) — ScratchDB keeps a
  determinism-only test fixture, not a contract.
- `interp/rowstore.go` — the `RowStore` seam gains a table dimension (or the
  store is keyed by table); `scopeVisible`/`scopeExpiredAt` unchanged in
  logic (the rename already landed in I1).
- `cmd/belay-db/main.go` + `cmd/belay-db-pg/main.go` — the `OpDeclare`
  handler is the ONLY DDL path now (the hardcoded `students` table + hidden
  seed die); `initSchema` runs from received metadata, idempotently.
- `interp/dbcore_test.go`, `interp/scratchdb_test.go`, `interp/insert_test.go`
  — re-pin to the materialized-shape model.

**Gates:** full suite; the parity harness drives both children through
`OpDeclare` then the CRUD sequence; `go run ./cmd/belay test` stays 163/163
(existing db fixtures re-pin their engine declaration if they map a foreign).

**Commit:** `interp: the store is table-parameterized and ScratchDB materializes declared shapes — metadata channel, no default engine`

**Risk register:** (a) a program that mapped a foreign without `engine:`
silently now refuses at run — this is the intended ruling-6 break; caught by
the `db_sqlite.belay`/`serve_db.belay` identity fixtures re-pinned to declare
the engine; (b) `OpDeclare` ordering — a CRUD op before declare must refuse,
never guess; caught by a new "declare-first" fixture.

### 7.4 I4 — scaffold + seed opt-in + `.acme` demo

**Files (exact):**

- `cmd/belay/new.go` — `skeletonTemplate` (lines 317–416) gains a scaffold-
  owned `rows` schema and the `foreign trusted go.sqlite ... engine: go.sqlite`
  declaration (ruling 6); routes re-point from the implicit seed to the
  declared table (`Notes.scoped(p)`); `--seed` emits the seed inserts as
  Belay source run through the real identity/write path (§8.5).
- `cmd/belay/new_test.go` (and the golden fixture dir
  `cmd/belay/testdata/new/demoapp/`) — re-pin the emitted skeleton.
- The demo vocabulary goes `.acme`-shaped (the IDOR map becomes org ids).

**Gates:** full suite; the `new` golden-fixture test; corpus unchanged.

**Commit:** `cli: the scaffold owns its schema and seed — belay new --seed, .acme demo, go.sqlite declaration`

**Risk register:** (a) the golden skeleton drifts from the checker's accepted
surface — caught by the golden-fixture byte-compare; (b) `--seed` writes a
secret/credential into generated source — the seed is demo-only, never a real
credential; the report names this explicitly.

**Amendment (I5, 2026-12-22) — the `.belay-audit` birth-grant discovery.** I4's
scaffold work surfaced a fact the design under-specified: the scaffolder ships
the human-owned `.belay-audit` itself — `auditTemplate` (`cmd/belay/new.go`)
emits ONE grant line, `trusted go.sqlite hash <ForeignHash>`, where the hash is
`check.ForeignHash` over the declaration's canonical text (`CanonicalForeignText`),
computed at emit time and never hand-maintained (template drift would fail the
scaffolder's own check). So a fresh scaffold admits its own engine declaration
out of the box: the audit gate is satisfied by the birth grant, and any refusal
a fresh scaffold shows is a real ruling, never the audit gate. The arc's corpus
record `testdata/redteam/st2_engine_undeclared/` leans on exactly this: its
`.belay-audit` is the birth-grant shape, so its pinned `E_ENGINE_UNDECLARED`
refusal is the ENGINE ruling. The honesty note stands: a birth grant is the
scaffolder vouching for the declaration it itself emitted; re-audits after
edits stay human (`grant` / the mismatch labels).

### 7.5 I5 — fixtures / corpus / docs / gates

**Files (exact):**

- Corpus fixtures under `testdata/redteam/`: `db_insert_readback`,
  `r2_rows_since`, the `it3_*` aggregate family, the 18 `w40_*` files, the
  `pg_*` fixtures, `kimi_missing_db_row` — re-pinned to the named-schema +
  engine-declaration spelling. **New fixtures:** a table-name-injection
  refusal (a table name carrying a quote/space is refused by the child
  allowlist), a MAC-cross-table replay refusal, an `E_ROW_RESERVED` case, an
  `E_ENGINE_UNDECLARED` case. **The 163 count WILL change** — update
  `README.md` + `docs/agent/blocks/gates.md` (both pinned by
  `corpus_count_pin_test.go`) AND the hardcoded "163/163" in
  `sitegen/content.go:127` (see Review findings: the sitegen count is NOT
  covered by the pin).
- `testdata/identity/` `db_sqlite.belay` / `serve_db.belay` /
  `serve_project_db.belay` — re-pin for engine declaration.
- `docs/SKILLS.md` data section, `docs/GRAMMAR.md` shared-table + "at most one
  rows schema" text, `docs/agent/blocks/db.md`, `docs/DATA-PLANE-AUDIT.md`,
  `sitegen/` mirrors.

**Gates:** the full ladder including `go run ./cmd/belay test` (the re-pinned
count) and `go run ./sitegen` (the STATUS.md sentence). Regen
diagnostics-then-refs if an E-code is added.

**Commit:** `docs: the storage arc re-pins fixtures, docs, and the corpus — full-suite gates, re-counted verdicts`

**Risk register:** (a) a verdict change (a fixture that newly passes/fails)
lands silently — the verdict-diff gate catches it; (b) the sitegen "163/163"
drift the pin misses — update it in the same commit.

### 7.6 I6 — sealed at rest (the key path + db-level sealing)

**Files (exact):**

- `secretsstore/store.go` + a new `cmd/belay` resolver — `db.key`
  auto-generated on first sealed use (the `postgres.dsn` pattern, §9.2.1);
  locked-store fail-closed refusal in the serve/run doors.
- `interp/dbcore.go` — spawn delivery of the db key (env first, fd-passing as
  the hardening path, mirroring `BELAY_DB_KEY_FD`).
- `cmd/belay-db/main.go` + `cmd/belay-db-pg/main.go` — seal/open around the
  fields blob in the parameterized INSERT/SELECT bodies; era tags on the
  sealed rows; wrong-key = loud refusal (canary), never silent garbage.
- New tests: `cmd/belay-db/*seal*_test.go` (seal/open round-trip, wrong-key
  refusal, era read-current-write-current, the engine-level `plain` opt-out).

**Gates:** full suite; the parity harness's response diff is byte-identical
(the seal is invisible on the wire — the child opens before `fill*`). The
exact-SQL pins survive UNCHANGED (the SELECT column list is still
`fields`/`fields::text`; only the stored bytes differ).

**Commit:** `db: sealed at rest — db.key auto-gen, era-tagged AEAD on the fields blob, locked-store fail-closed`

**Risk register:** (a) a scope predicate now runs on plaintext `owner`/`org`
while the blob is opaque — unchanged by design (§9.1); (b) the double-seal
interaction with I7 is unresolved until I7 — the plan pins it there.

### 7.7 I7 — the `Secret<String>` field layer

**Files (exact):**

- `check/` — `Secret<String>` admitted as a rows-schema field type (the
  `Secret` head is already a type-level wrapper); `checkRowRecord`/the
  memberwise constructor accept a `Secret<String>` field value as a `String`
  at the seam, carrying the secrecy flag.
- `internal/dbproto/dbproto.go` + both children — the metadata `Secrecy`
  flag rides the `OpDeclare` channel; a Secret field is individually
  enveloped (AEAD) INSIDE the blob, first, before the whole-blob seal —
  **the double-seal resolution: field-envelope always, blob-seal unless
  `plain`** — so ciphertext survives the engine-level opt-out.
- `interp/dbcore.go` — `valueToWire`/`wireToValue` carry the secrecy flag
  (Secret rides as the `s` tag + flag, the 4-tag map is unchanged).
- The no-echo guarantee: a Secret field is never logged/rendered (the taint
  face already exists for `Secret<String>`); the advisory did-you-mean lint
  (a sensitive-looking name declared plain `String` warns).
- Docs: `docs/GRAMMAR.md`, `docs/SKILLS.md`, the db block.

**Gates:** full suite; new `Secret`-field fixtures (at-rest ciphertext under
`plain`; a Secret field refused to echo).

**Commit:** `check: the Secret<String> field layer — per-field envelopes, metadata secrecy flags, no-echo guarantee`

### 7.8 Definition of done (the whole arc)

- The six-world parity harness is green with BOTH children driven through
  `OpDeclare` + the CRUD sequence + the org scope.
- The corpus is re-pinned (a NEW count, stated in README + gates.md +
  sitegen STATUS.md, all three in the same commit) and `go run ./cmd/belay
  test` is N/N.
- `go build ./...`, `go test -count=1 -timeout 30m ./...`, `go vet ./...`,
  `go run ./sitegen` all green; diagnostics-then-refs regenerated if any
  E-code changed.
- `db.md` / `backend.md` / `gates.md` / `SKILLS.md` / `GRAMMAR.md` /
  `DATA-PLANE-AUDIT.md` updated in the increments that touched them (the
  drift-pin rule).
- The four hardcoded copies (§2.1) are ONE: no literal `students` remains in
  any child; ScratchDB materializes declared shapes; the C ScratchDB twin is
  DOCUMENTED as the interpreter-only demo convenience it already is (the gap
  stays named, §5).

### 7.9 Estimates

| increment | LOC band | lanes | step budget |
|---|---|---|---|
| I1 | 700–1,100 | 1 (atomic, no split) | 150–200 |
| I2 | 500–800 | 1–2 (draft-parallel) | 120–160 |
| I3 | 600–900 | 1–2 | 130–170 |
| I4 | 250–450 | 1 | 60–90 |
| I5 | 400–700 | 1 | 100–140 |
| I6 | 300–500/child + 300–500 | 1–2 | 140–180 |
| I7 | 300–500 | 1 | 100–140 |

Total: ~3,000–5,400 LOC, ~9–12 lane-increments. This matches §5's "full arc"
band (evolution + scaffold rework + the sealed chain), with the tenancy
redesign already refused (ruling 3) so the upper band stays honest.

**The honest actuals (reconstructed from the session records, 2026-12-22):**

| increment | estimated lanes / steps | actual lanes / steps | reading |
|---|---|---|---|
| I1 | 1 / 150–200 | 4 / ~700 | the atomic rename fanned into more surfaces than the wire estimate saw (checker, claim, Kind, C attribute, both children, the rename pins); the 1-lane estimate was the design error |
| I2 | 1–2 / 120–160 | 3 / ~550 | many-schemas + schema-named receivers + the reserved-column refusals crossed checker/construct/interp |
| I3 | 1–2 / 130–170 | 5 / ~1,000 | the plumbing (table-parameterized seam, ScratchDB materialization, engine symmetry, DSN tests) was the arc's real mass; per-surface re-pins dominate the step count |
| I4 | 1 / 60–90 | 2 / ~350 | scaffold + golden fixture + the `.acme` demo + the `--seed` route through the real write path; plus the verify_csrf state-variance checker finding the seed route surfaced |
| I5 | 1 / 100–140 | 5 lanes / steps not recorded | de-seed both children + re-pins, identity fixtures' seed routes, the csrf state-variance checker amendment, two new corpus fixtures, the docs sweep, the full gates ladder — landed at `b086525` |
| I6 | 300–500/child + 300–500 | 3 lanes / steps not recorded | the sealed chain's mass was the mode CONTRACT and its evidence, never the AEAD: the fail-closed `ResolveMode` shared by both children, the `plain` spelling decision, both children's seal tests + the parity sealed cell, FOUR pre-existing tests the sealed DEFAULT surfaced, goldens regenerated byte-for-byte, five doc mirrors + design §9.3; one lane went RED mid-flight (3 mechanical build blockers) and the resume + landing lanes closed it — landed at `c396842` |
| I7 | 300–500 | 5 lanes / steps not recorded | the field layer crossed construct→check→interp→dbproto→both children→doors→corpus→six doc mirrors in one increment: the seam admissions, no-echo threaded at all seven read-backs, a six-test seal matrix across both children, three new corpus fixtures with claim-sidecar re-pins, and the count re-pin sweep — landed at `5ce5ed6` |

(I6–I7 reconstructed from the vault resumption maps — the OpenCode session
records carry no lane-level data, and the maps record lanes, not steps; I5's
lane count is the maps' lane-5 landing note.)

Pattern, stated plainly: the estimate under-counted by ~3–6× on every
increment — now on all seven — and the error is systematic — **the pins, not
the code, are the budget**: each touched surface carries test re-pins, golden
fixtures, and doc mirrors whose step cost the LOC-band sizing never modeled.
I5's own estimate (100–140 steps) was already a ~3× under-count by the time the
landing stretch began; the corpus + docs + gates ladder, not the fixture
writing, is the mass. I7 closes the evidence with the starkest case: one
estimated lane, five actual, and the AEAD-sized band (300–500 LOC) dwarfed by
the seam admissions and the re-pin sweep. A future arc should size in *pin
surfaces touched*, not LOC.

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
7. **Sealed at rest: designed (see §9), scheduled as the closing chain
   I6–I7 (owner, 2026-12-22).**
8. **The field-query future: designed for coherence now (see §10) — whole-db
   sealing stays the default (owner, 2026-12-22); the query arc itself
   unscheduled.**

---

## §9 Sealed at rest (designed 2026-12-22, scheduled as I6–I7)

The db-at-rest sealing investigation (vault Spec Preferences, 2026-12-21) is
now DESIGNED — the owner ratified the design on 2026-12-22 in conversation.
It lands as the arc's **closing chain (I6–I7, after I5, on the parameterized
storage layer)** — designed now for one storage story, landed after the
tenancy/table work so the security-critical I1–I2 reviews stay focused.
"While we're breaking things anyway" = shared child files + one review
season, **NOT simultaneous increments**.

### 9.1 Fixed points (forced)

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

### 9.2 The owner's rulings (2026-12-22)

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

### 9.3 The I6/I7 build-time amendments (landed 2026-12-22; the §9.2.2 spelling, the delivered-mode contract, the hybrid ruling, the I7 fields-only mode)

**The opt-out spelling (ruling 2 resolved): `plain`.** The engine declaration
opts out with the bare word `plain` immediately after the engine clause
(`engine: go.sqlite plain`); the parser accepts it only attached to an engine
clause (a stray `plain` on a non-engine foreign is a targeted parse refusal
naming the repair), and it rides `CanonicalForeignText` (`\n  engine <name>
plain`), so adopting or retiring it re-audits — flipping the at-rest
protection level changes the `ForeignHash`, exactly the retarget rule. The
word was landed rather than deferred: the ruling demands the opt-out exist,
and NO locked-in-by-missing-opt-out landing was acceptable.

**The delivered-mode fail-closed contract (risk register (c), landed).** The
child's at-rest mode comes ONLY from its delivered configuration — spawn env
`BELAY_DB_SEAL=plain` (the declared opt-out, delivered by the interpreter) or
`BELAY_DB_SEAL_KEY` (the sealed mode, plus the optional
`BELAY_DB_SEAL_KEY_PREV` of the dual-era window). `internal/dbseal`'s
`ResolveMode` is the shared rule (the proven-once-used-twice pattern, both
children byte-for-byte): a child started with NEITHER refuses loudly at
startup (`ErrNoMode` — a missing delivery must never become a silent
plaintext store), BOTH refuse as contradictory (`ErrContradictory`), a
sealed row meeting a plaintext child is `ErrPlainMode` (the sealed store is
unreadable without the key, by design — the refusal says exactly that), and
a blob that fails to unseal under the loaded key is the wrong-key canary
(`ErrWrongKey`) — loud, specific, never silent garbage. The key path is
`cmd/belay/db_key.go`'s `resolveDBKey`: `db.key` auto-generated into the
unlocked store on the first sealed use (the `postgres.dsn` pattern,
ruling 1), `db.key.prev` optional with era exactly current−1.

**The hybrid ruling (owner, 2026-12-22, folded in at the scaffold step).**
The scaffold ALWAYS spells the at-rest mode explicitly in its emitted
declaration — generated code never relies on the sealed default — while
hand-written declarations keep sealed-as-default and the language accepts an
explicit `sealed` word. Landed shape: the emitted declaration spells the
mode in its comment (SEALED, the auto-generating `db.key`, the audited
`plain` opt-out) and the README carries the store step (`belay secrets init`
once; `db.key` auto-generates; the passphrase prompt or `--secrets-key-file`
on headless hosts). The grammar does NOT yet accept an explicit `sealed`
word on the engine clause — per the step's check, extending the grammar
mid-increment was declined in favor of prose, and the explicit `sealed`
word is the RECORDED FOLLOW-UP (a later increment adds it beside `plain`;
until then a generated sealed declaration leans on prose, not grammar, to
state its mode).

**The I7 fields-only amendment (the delivery contract's evolution).** With the
Secret field layer landed (§7.7, §9.2.3), the delivered-mode pair is no longer
two mutually exclusive spells. `plain` **with** a delivered key is now
**fields-only sealing**: the whole-blob seal is opted out, but every declared
`Secret<String>` field is still individually enveloped inside the blob — the
owner's ruling 3 verbatim ("ciphertext at rest EVEN under the engine-level
opt-out"), now mechanically real. The interpreter delivers `BELAY_DB_SEAL=plain`
AND `BELAY_DB_SEAL_KEY`/`_PREV` together in that shape, and `ResolveMode`'s
`ErrContradictory` is dead: the both-set shape is the fields-only mode, a child
that starts and serves (pinned by the sqlite child's
`TestSecretFieldsOnlyModeAtRest`/`plain_plus_key_is_fields_only` and the pg
framing twins `TestSecretFieldsOnlyAtRestFraming`/
`TestSecretSealedModeAtRestFraming` — the stored-byte evidence is per-child,
not shared). `plain`
**without** a key remains legal only for a no-secret schema: a secret-bearing
schema arriving with neither the fields mode nor a refusal is
`ErrorSecretFieldNoKey`, byte-identical in both children via
`internal/dbproto`'s helpers, refused at declare BEFORE the registry take — an
unenvelopable Secret field must never silently store plaintext. The at-rest
evidence is split honestly across the tiers: the wire-facing door refuses
behind the gate (dbseal unit tests own the write-path belt), and the corpus
carries the program-facing half (the no-echo read-back).

**The field-envelope key decision (risk register (a), decided + documented).**
Field envelopes are AEAD under the SAME db key over a distinct AAD domain —
`belay-db-seal-field/v1 <table>.<field>` against the blob seal's
`belay-db-seal/v1 <table>` — so the layers share no associated-data space and
a ciphertext spliced across layers cannot cross-open (documented in
`docs/GRAMMAR.md`'s RUN-3 item 6 and the db block).

---

## §10 The field-query future (designed 2026-12-22 for coherence; the arc itself unscheduled)

The owner raised the slow-db concern: "if all things are encrypted the db is
largely unusable or very slow." The answer has two halves. **The v1 data plane
has no server-side field queries** — addressing is `id` + plaintext scope
columns; aggregates fold in Go over opened rows; apps parse client-side — so
blob sealing (§9) costs one AEAD op per row and **removes nothing that
exists**. The real tension is the *future* query arc: if it is designed later
without reference to sealing, it either breaks the at-rest story or forces a
rework. So it is **designed now, for coherence** — the interaction is pinned
today so that "least work later" holds. The arc itself remains unscheduled.

### 10.1 The principle: defaults never expose; capabilities are explicit

The same asymmetry as the rest of the arc (§1.3): **tenancy protection is
structural because forgetting = a leak; server-side field querying is an
explicit per-field capability because implicit querying = the same leak from
the other side** — a field sealed by default and implicitly queryable is a
field stored in an index the app never consented to. Sealing and querying
compose under one rule: the default is opaque, the capability is declared.

### 10.2 The field-class model (pinned NOW so the query arc is purely additive)

Three classes in rows schemas:

- plain `String` — **blob-sealed by default** (§9), not individually
  addressed;
- `Secret<String>` — **always sealed, never queryable, never echoed** (the
  §9.2.3 taint face);
- a **queryable mark** — the concept is pinned now; the **spelling is decided
  at build**. An explicitly marked field is the only field the future query
  arc ever touches.

The **schema-metadata channel carries a RESERVED queryable flag from day
one** (the channel this arc builds for table names/types/secrecy flags,
§3.1/§9.2.3). Consequence: when the query arc is built there is **no
wire/claim version bump for the flag, no schema-syntax reshape, and no
migration of declared schemas** — the reserved bit flips from ignored to
consumed. The additive guarantee is the point of pinning the classes now.

**The advisory lint's closed trigger list (landed I7, 2026-12-22).** The
did-you-mean lint of ruling 3 normalizes the field name (lowercase, strip
non-alphanumerics) and exact-matches against exactly ten triggers:
`password`, `passwd`, `userpassword`, `username`, `email`, `token`,
`accesstoken`, `secret`, `apikey`, `privatekey`. A hit records a green,
exit-neutral `ClaimAdvisory` contract row suggesting `Secret<String>` — the
advisory never refuses, never changes an exit code, and a `Secret<String>`-
declared field never emits one (the type already spoke). The corpus pins the
claim rows' exact text via the `db_secret_lint_advisory` sidecar `claims`
array, so the advisory going silent or drifting is a hard failure. The list
is closed BY DESIGN — name lists are incomplete and fail silently, so the
lint teaches but never protects (ruling 3: the type is the mechanism);
extending the list is a deliberate, diff-visible edit to this section.

### 10.3 The query arc's two-tier contract

1. **Base tier — scope predicate FIRST, then decrypt-and-filter in Go.** The
   child applies the scope predicate on the plaintext columns (`id/owner/org/
   created_at`, §9.1), the store opens the candidate rows' blobs and filters
   on field values in Go. The cost is **O(scope-narrowed candidate set), not
   O(table)** — and it is **correct with sealing by construction**: the
   accidental-slow-db scenario is bounded by the scoped model itself, not by
   an extra mechanism.
2. **Fast tier — blind-index derivatives for explicitly marked fields.** An
   **HMAC of the field value** is stored alongside the row, keyed by an
   **era-tagged key derived from the db key**; equality lookup runs on the
   ciphertext-side index (**no plaintext at rest, no decrypt** to answer an
   equality query). Indexes are **re-derived on rotation with the existing
   era machinery** (§9.2.4) — same rule as the sealed blobs themselves.

### 10.4 The honest limits (stated up front)

**No range queries and no full-text search over sealed fields.** Order-
preserving schemes leak, and inverted full-text indexes are the leak from the
other side — both are outside the design's boundary, named here in the house
honest-limits style. Marked fields get equality only; everything richer stays
client-side or unsealed-by-declaration.

### 10.5 What the query arc adds when scheduled

The **verb surface for field filtering**, the **child-side blind-index
machinery**, and the **mark spelling** — nothing else moves. Metadata is
already reserved (§10.2), schema syntax is stable, sealing is untouched. That
short list is the "least work later" payoff of designing the interaction now.

---

## §11 Review findings (the stronger-tier lane, 2026-12-22)

Critical review of §1–§10 against the tree at `7a21d99`. Each finding →
resolution, or FLAG for the owner. The FLAGs were the items that needed an
OWNER decision before scheduling; **all four FLAGs (§11.1–§11.4) are
RESOLVED by the owner's rulings of 2026-12-22** — each section records the
ruling verbatim in intent below its original FLAG statement. Nothing was
silently re-decided.

### 11.1 FLAG → RESOLVED — the `school` → `org` rename collides with "zero C work"

§8.4 says "both children AND the parent move to the org claim spelling …
fail-closed, no dual-accept." §4 and §5 say "zero C work; no compiled-tier
work." But the compiled tier carries the tenancy concept as a first-class
Principal attribute: `bel_rt_principal_school` and
`bel_rt_principal_mint(&G, "Student", "s1", "", …)` (the `""` is the school/
org arg) in `backend/runtime/identity.c`; `row.school` in
`backend/session_runtime_test.go`, `backend/serve_parity_test.go`,
`backend/asan_session_test.go`, `backend/route_dispatch_test.go`; and the
mint banner `… school=sch1 …` pinned in `backend/identity_runtime_test.go:281`
and `cmd/belay/run_test.go:50`. If the rename is "everywhere", the C identity
runtime renames too — C churn, contradicting "zero C." If it is NOT
everywhere, the Principal attribute stays `school` while the tenancy column
becomes `org` — one concept, two spellings. **Resolution needed (owner):
(a) scope the rename to the db tenancy column/claim/wire only, leaving the
Principal `school` attribute and the C identity runtime as-is (document the
seam-local spelling split), or (b) accept a small C identity churn inside I1
(breaks "zero C" as stated).** The plan's I1 currently assumes (b) is at
least *audited*; it refuses to claim "zero C" until the owner picks.

**RESOLVED (owner, 2026-12-22): FULL RENAME EVERYWHERE — option (b), and the
"zero C" claims amend rather than the rename narrows.** `school` → `org`
reaches the db column, the claim field, the wire json tag, the row field
key, the scope Kind programs spell (`School(sch1)` → `Org(sch1)`), the C
Principal attribute (`bel_rt_principal_school` → org), and the mint banner.
One concept, one name — the dual-name wart is refused across layers exactly
as it was refused across versions (§8.4). The note's "zero C work" claims
amend to: **zero C *db-protocol* work** (the C tier speaks no dbproto) + a
small **MECHANICAL identity rename** (the attribute + banner + 4 backend
test files) riding the rename window. Owner rationale: the `org` name was
chosen as what agents reach for first — agents write the Kind in program
code too, so the Kind must be `Org`; the no-users window applies to the
language surface as it did to the wire (§8.4). Plan impact: I1 (the atomic
rename cutover) gains the Kind spelling + the C mechanical rename; I5's
corpus churn already covers the fixture updates.

### 11.2 FLAG → RESOLVED — does the scope Kind `School` rename to `Org`?

§1.4/§8.4 rename `school` → `org` for the column and the claim spelling, but
never say whether the scope **Kind** `School` renames. The Kind is a wire
constant in `authcore/claim.go`'s `Canonical` switch (Admin/Student/School,
line 140), and the demo scope spelling is `School(sch1)` (SeededUsers
`Scope` strings in `interp/identity.go:41-42`, `schoolForUser`'s parser at
`interp/identity.go:320-322`, `identity_core.go:230/282`, `evidenceScope`'s
`"School(sch1)"` in `interp/m37_test.go`, and the C role `School`). If the
Kind stays `School` over an `org` column, the scope is named School over an
org column — incoherent. If Kind → `Org`, then the `School(sch1)` spelling,
the `schoolForUser` parser, and the C role all rename — another C-identity
touch. **FLAG: owner decides Kind-only-column, or Kind+attribute+spelling.**
This is the same decision surface as §11.1 and should be answered together.

**RESOLVED (owner, 2026-12-22): Kind + attribute + spelling — all rename.**
The scope Kind programs spell renames `School` → `Org` (`School(sch1)` →
`Org(sch1)`): the Kind is a wire constant in `authcore/claim.go`'s
`Canonical` switch, the demo scope spelling in `interp/identity.go`,
`schoolForUser`'s parser (→ `orgForUser`), and the C role — every one
renames with the column. Owner rationale: agents write the Kind in program
code, and the `org` name was chosen as what agents reach for first, so the
Kind must be `Org` too; a Kind named `School` over an `org` column is
exactly the one-concept-two-spellings wart the full rename exists to kill.
Answered together with §11.1; the C touches are the same MECHANICAL
identity rename (zero C *db-protocol* work) riding I1's rename window.

### 11.3 FLAG → RESOLVED — the claim version semantics are under-specified (I1)

Two distinct version axes exist: (a) wire `Scope.Version` (1=plain local,
2=MAC'd attested — `dbproto.go:88-104`), and (b) the claim domain label
`scope/v1` (`authcore/claim.go` `ScopeDomain`). Adding a `table` field to
`ScopeClaim` + renaming `school`→`org` changes the canonical TLV field list,
so every MAC changes; `roundTrip` re-encodes and refuses the old shape. The
note's "versioned handshake" (§7 sketch, §8.4 "clean version bump") never
pins WHICH constant bumps. **FLAG: does `scope/v1` → `scope/v2` (a new domain
label) when the field list changes, or does the domain stay `scope/v1` with
"the MAC field list IS the version" (enforced by roundTrip + the hash-pinned
parent/child)?** The plan's I1 refuses to land until this is answered; there
is no separate claim-version constant today beyond the domain label.

**RESOLVED (owner, 2026-12-22): the claim domain BUMPS to `scope/v2`, the
wire version bumps in lockstep.** An explicit, nameable version is what
makes the fail-closed ruling (§8.4: old claims refused LOUDLY) enforceable —
children refuse `scope/v1` claims at handshake by domain string. "The MAC
field list IS the version" is implicit and uncheckable, refused. Plan
impact: I1's `authcore/claim.go` work pins the new domain label and the
lockstep `Scope.Version` bump; the roundTrip refusal becomes the
*v2-accepts, v1-refuses-loudly* pin.

### 11.4 FLAG → RESOLVED — the schema-metadata channel has no transport specified

`dbproto`'s op set is the 16 CRUD/health/close ops; there is NO
schema/metadata op, and the spawn handshake is a bare `health` (§3.1 says
"sends structured schema metadata" but not HOW). Options: a new `declare` op
(the plan's I1/I3), a spawn-env `BELAY_DB_SCHEMA` (argv is dropped by the
Landlock shim, and a multi-field schema is JSON), or a pre-query handshake
frame. Also unresolved: **is the metadata MAC-bound?** §3.2 binds only the
per-request selector into the claim; the DDL-time metadata (table name +
field list + secrecy/queryable flags) is a separate, currently-unauthenticated
channel. **Resolution (buildable, but pin it):** the metadata is carried on
the `declare` op and the child validates the table name itself (finding
§11.5) — the checker is NOT the child's trust boundary. Whether the metadata
additionally rides a signed handshake is an owner-level call; the plan keeps
it unauthenticated but allowlist-gated unless the owner says otherwise.

**RESOLVED (owner, 2026-12-22): a `declare` op inside the MAC'd op stream.**
The child learns the schema metadata (table names, field names/types,
secrecy flags, the reserved queryable flag) via a new `declare` op,
authenticated like every op (after the handshake; the same-UID threat model
covers socket attackers) — the metadata is NOT an unauthenticated channel.
Declare-ONCE semantics: re-declaration is refused. The child's table-name
allowlist = exactly the declared names (the SQL-injection defense of §11.5;
identifiers can't be bind params). The DDL derivation from the metadata is
deterministic and DOCUMENTED in the note (§3.1/§3.2) — the old
`binary_sha256` pin covered fixed DDL; runtime-generated DDL is covered by
the documented derivation + the MAC'd declare, stated honestly. Plan
impact: §3.2 and I1's work list carry the op + its declare-once gate; I3's
"declare-first" fixture re-pins the re-declaration refusal.

### 11.5 Finding — table-name interpolation is a new SQL-injection surface; pin the allowlist as a gate

Today every value crosses as a bind parameter. A table name CANNOT be a bind
parameter — `FROM <table>` is a new, checker-authored interpolation. `rows
Notes` → `notes` is parse-restricted (a bare identifier), but the metadata
arrives on a wire frame the child cannot trust the checker to have sanitized.
**Resolution:** the child refuses any table name outside a strict allowlist
(e.g. `^[a-zA-Z_][a-zA-Z0-9_]*$` after canonicalization) before ANY
interpolation, and a new refusal fixture (a table name carrying a
quote/space/semicolon) pins it. This is defense-in-depth, not a replacement
for the checker's identifier rule.

### 11.6 Finding — the org rename's interp/key surface is bigger than §3.3 implies

§3.3 says `school = ?` → `org = ?` is "the entire diff to the belt's shape."
The verified surface is larger: the row field KEY `"school"` in
`interp/scratchdb.go` (Row/Update/InsertFor), `interp/rowstore.go`
(`scopeVisible`), `interp/dbcore.go` (`scopeToWire`, the provider guard
`[]string{"owner","school"}`), `interp/value.go` (`ScopeValue.School`),
`interp/identity.go` (`schoolForUser`, `PrincipalValue.School`),
`interp/gym.go` (the mint line), plus the claim TLV tag, the wire
`Scope.School` json tag, both children's `school` column/`school = ?`/
`school = $1`/`scanRow`/seed, and the `School(sch1)` scope spelling. The
plan's I1 enumerates these; the note understated them as "one column rename."

### 11.7 Finding — "at most one rows schema" is a structural slot, not just prose

The single-schema cap is enforced by more than `syntax/ast.go:239-244`: it is
`construct/scope.go`'s lexicographic pick (`collectRowsSchema`/`mergeRowsSchema`,
lines 77–108), `check/check.go`'s single `CheckOptions.Rows` (line 102) and
`checker.rowsSchema` (line 466), `construct/program.go:234`, and
`interp/program.go:67` (`Rows *construct.RowsSchema`). I2 pluralizes the WHOLE
construct→check→interp pipeline, not just the checker. The note's §6 lists
GRAMMAR + ast.go but misses these five sites.

### 11.8 Finding — the sitegen STATUS count is a third drift pin the count test misses

`corpus_count_pin_test.go` checks `README.md` + `docs/agent/blocks/gates.md`,
but `sitegen/content.go:127` hardcodes `163/163 pinned verdicts pass` in the
STATUS sentence and is NOT covered by the pin. When I5 changes the count, all
THREE must move in the same commit (the plan's I5 and §7.8 already say so).

### 11.9 Finding — I6's SQL pins survive unchanged; the note's own question answers "no churn"

The `fields` blob is selected as `fields`/`fields::text` in the exact-SQL pins
(`cmd/belay-db-pg/main_test.go:780`); sealing changes only the stored BYTES,
not the column list, and `queryAggregate` folds over already-opened rows. So
I6 changes no SQL column list — the exact-SQL pins that move are I1/I3's
table re-pins, not I6's. The `sql` debug field is only emitted on `trace`,
which the interpreter never sets. Confirmed: no additional I6 SQL-pin churn.

### 11.10 Finding — the `Notes.scoped(p)` dispatch needs a NEW type, not a re-route

`Notes(...)` is a memberwise Row constructor (check.go:2693, the
`c.rowsSchema.Name` match). `Notes.scoped(p)` is a dotted call that today
falls through to unknown-symbol. I2 introduces a **table-scoped handle type**
distinct from `DbScope<S>` (which is scope-typed, with no table dimension),
and the checker dispatches `head = schema-name, tail = scoped` BEFORE the
struct/enum/constructor branches. Schema names live in their own namespace
and a collision with a type name or a builtin verb is refused (E_ROW_RESERVED).
The note's §8.1 "no collision to engineer around" understates the dispatch:
the constructor-vs-handle disambiguation and the reserved-name namespace are
the real I2 work.

### 11.11 Finding — the note's own §7 split the org rename across I1 and I3

The prior §7 sketch put the claim-level rename in I1 (§8.4 "un-blocks I1")
but the belt/column rename in I3 (§7 I3). Those cannot be separate commits:
the claim's `org` value must match the row's `org` key, or verification fails.
The reworked §7 lands the rename atomically in I1 and shrinks I3's belt work.
Resolved in the plan; recorded here so the inconsistency is on the record.

## Sanity

This pass changes no product code: `go build ./...` and
`go run ./cmd/belay test` are unaffected by committing this note. The
file:line citations added in §7 and §11 were read at `7a21d99`; the counts
(12 `students` sites per child, 18 `w40_*` files, 163 corpus sidecars, the
4-tag wire map, the MAC field list) are from the tree, not from memory. The
numbering skip (§8 → §10) is fixed: §10 is now §9, §11 is now §10, and the
review findings are §11. When the arc is scheduled, this note plus
`docs/AGENT-INDEX.md`'s db block is the read order; §8 is resolved (owner
rulings); the four FLAGs in §11.1–§11.4 are RESOLVED (owner rulings,
2026-12-22 — full org rename everywhere, the `scope/v2` bump in lockstep,
the `declare` op in the MAC'd stream) and recorded in their sections; the
arc is decision-complete and schedulable.


