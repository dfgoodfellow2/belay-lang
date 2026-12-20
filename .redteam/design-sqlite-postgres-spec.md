# SQLite-and-Postgres engine-pack — implementable spec (2026-12-20)

> **STATUS: DESIGN SPEC — ~~DECISIONS PROPOSED, OWNER MENU NARROWED~~ OWNER MENU RULED
> (2026-12-20, see §4's ratification block).** Read-only recon at
> `a9dc8e7` ("redteam: onboarding test #2 archived — the first public-surface reading").
> No product code changed. This pass writes only this file. ~~It rides the next projection;
> it is not committed.~~ It is committed with the owner's rulings + updates (2026-12-20).
>
> **Depends on:** `.redteam/design-pack-format.md` (the pack-format note, written at
> `bd7f507`), the shipped pack machinery in `pack/` + `check/admission.go`, the RUN-3
> RowStore seam (`interp/rowstore.go`, `interp/dbcore.go`, `cmd/belay-db`), the engine-set
> opening already landed in `check/check.go` + `interp/dbcore.go`, and the trusted-foreign
> audit grant (`check/audit.go`).
>
> **Read-only lanes this spec must not touch:** `cmd/belay/` (run/serve/packs wiring),
> `docs/GRAMMAR.md`, `scripts/`. Every cross-file dependency into those directories is
> called out explicitly below as a cross-lane handoff, not a task this lane owns.

---

## 0. The ruling that reshapes §4 (read this first)

The owner's decided rule — recorded in the vault (`personal/systems/agent-findings.md`,
Spec Preferences) — is:

> **The SQLite child stays BUNDLED as the default engine; pack-ize only ALTERNATIVE engines.**

`design-pack-format.md` §4 drafted "SQLite pack-ization" as *extracting the dialect out of
the kernel into a foreign pack*. That drafting is now **superseded**. There is no SQLite
pack. The dialect never moves: `cmd/belay-db` keeps importing `modernc.org/sqlite`, keeps
its DDL and seed, and remains the in-repo, always-available default.

**What §4's goal becomes.** Of the three candidates in the task, the resolution is **(c),
with (a) as its corollary, and (b) rejected**:

- **(c) — adopted.** §4 reframes to: *"the engine-pack FORMAT, proven by Postgres, with the
  bundled SQLite child as the reference implementation of the interface."* The engine-pack
  is a **checked-foreign pack** (§2/§5 of the format note) whose `foreign` declaration names
  an engine via the `engine:` clause, whose `contents` carries `foreign:<name>:<hash>`, and
  whose executable is a deployment artifact the operator pins with `binary_sha256`. SQLite is
  the *reference* against which that interface is defined: its child is the only existing
  implementation, and the Postgres child must match its wire behavior byte-for-byte.
- **(a) — also true, as a consequence.** Because SQLite stays bundled, there is no pack for
  it, no manifest, no `belay/sqlite` pin line. "SQLite pack-ization" closes with *nothing to
  do* at the pack layer; the only SQLite-facing work this lane does is the incidental
  cosmetic rename below (and even that is optional).
- **(b) — rejected.** "Ship the SQLite child SOURCE as pack content so third parties can
  rebuild/vend it" is not a pack thing. A pack carries Belay sources (`.belay`) and
  declarations, never Go source and never binaries (`E_PACK_BINARY`); the executable is
  produced out-of-repo by the sharing build (§2.1 of the format note). The SQLite child's Go
  source is already bundled in-repo, so there is nothing a pack could legitimately carry. The
  "third parties rebuild/vend it" need is met by the repo itself, not by a pack.

**The one thing to not pretend:** §4.2 of the format note ("de-hardcode `go.sqlite`") is
**already landed** in the tree. The engine seam the Postgres lane needs is *open*, not
aspirational. Concretely, at `a9dc8e7` the following already exist:

| Symbol | File | What it is |
|---|---|---|
| `defaultDBEngine = "go.sqlite"` | `interp/dbcore.go:246` | the default when no `engine:` clause |
| `dbEngineDialects` map | `interp/dbcore.go:251` | engine → banner label |
| `engineNameFor` / `dialectForEngine` | `interp/dbcore.go:257/266` | resolve the effective engine + label |
| `Program.DBEngineDecl()` | `interp/dbcore.go:277` | the one-engine-per-program resolution |
| `Gym.SetDBForeign(decl, …)` | `interp/dbcore.go:302` | already uses `engineNameFor` for the banner |
| `knownDBEngines` map | `check/check.go:673` | the closed engine set (`go.sqlite` today) |
| `checkForeignEngine` | `check/check.go:680` | refuses an unknown `engine:` clause |
| `CanonicalForeignText` + `engine` clause | `check/audit.go:374` | the engine name is part of the audited declaration |
| `verifyManifestForeigns` | `check/admission.go:240` | the §2.4 gap is **closed** |

The significance is that the Postgres lane is **purely additive**: it adds one name to two
maps, builds one child, wires one secret, authors one manifest, and writes tests. It does not
re-architect the engine seam, because the seam is already there and already engine-neutral
(the `sqliteStore` adapter in `interp/dbcore.go` is dialect-indifferent in everything but its
name).

---

## 1. The resolved decisions

Each open question from the format note's §5/§7, answered or narrowed to a named owner-menu
item (§4 of this spec).

### 1.1 The Postgres child: `belay-db-pg`, a distinct binary, reusing the protocol verbatim

**Resolved: `belay-db-pg` is a distinct executable that speaks the *exact* newline-JSON child
protocol, op-for-op.** It is **not** a `--driver postgres` flag on the generic child.

**Why distinct and not a flag:**

1. **The binary-pin story demands it.** `startDBClient` resolves the executable per
   declaration name (`h.Binaries[decl.Name]`, `interp/dbcore.go:790`), and the consumer pins
   it per name (`binary_sha256`). One binary serving two engines means one `binary_sha256`
   grant covers both, so a Postgres-only consumer would be pinning (and trusting) the sqlite
   dialect too, and a bug in the shared shell would be shared by both engines with no pin
   boundary between them.
2. **The Landlock spawn is per-declaration-name.** The child is launched through the sandbox
   shim keyed on the mapped foreign name; a flag would conflate two engine grants under one
   argv.
3. **The three-pin story is per-pack.** The `belay/postgres` pack's `foreign:go.postgres`
   declaration names `go.postgres`, and its executable is `belay-db-pg`. A flag would make
   "which binary does this pack pin" ambiguous.

**The protocol is reused verbatim — it is not forked.** The wire is already dialect-neutral:
`{id, op, scope, row_id, row, field, since}` requests, tagged `i/s/a/b` values, v1/v2 scope
MAC tiers, `health`/`close` control ops. The ops the child must implement are the exact set
`cmd/belay-db` dispatches today: `row, rows, count, rows_for, rows_since, count_for, row_for,
update_for, insert_for, delete_for, sum_for, avg_for, min_for, max_for, health, close`. SQL
never crosses the seam in the program direction on either engine; every value is a bind
parameter; the scope pushes into the WHERE clause; the interpreter re-applies the
`scopeVisible`/`rowVisible` belt on the way back. That contract is inherited unchanged.

**The one structural choice this forces:** `belay-db-pg` and `belay-db` share the protocol
codec and the scope machinery (frame reading, the `i/s/a/b` codec, `verifyScope`,
`scopeWhere`, `rowVisible`, `readFrame`, the seed row generation). The clean way to do that
is an extraction into a shared package (increment 2 below); the alternative is a straight
copy. This spec recommends the extraction; it is *not* strictly required to land the
Postgres dialect.

### 1.2 The schema/migration story: the child owns DDL at init; no migrations framework

**Resolved: the child owns the DDL, idempotently, at init — exactly as `belay-db` does today.**
`initSchema` (`cmd/belay-db/main.go:436`) is the pattern: `CREATE TABLE IF NOT EXISTS
students (…)`, then an idempotent column-add-and-backfill (`ensureCreatedAt`) for the
`created_at` evolution. `belay-db-pg` mirrors this with Postgres DDL:

```sql
CREATE TABLE IF NOT EXISTS students (
    id         BIGINT PRIMARY KEY,
    owner      TEXT NOT NULL,
    school     TEXT NOT NULL,
    fields     JSONB NOT NULL DEFAULT '{}',
    created_at BIGINT NOT NULL DEFAULT 0
)
```

The `fields` column is `JSONB` (Postgres) rather than `TEXT` holding JSON (SQLite), but the
**wire shape is identical**: the child still scans `fields` into the same `wireRow`/tagged
value map and re-serializes it the same way, so `db.row_for` is dialect-identical on both
engines (§5.2 of the format note). The `owner`/`school` columns hold bare ids ("s1", "sch1")
and the codec re-adds the leading-dot atom spelling on read-back, exactly as `scanRow` does
today.

**There is no migration framework and none is designed.** A fresh database is created at
first connect; an evolved database is brought forward by idempotent, additive DDL in the
child (the `ensureCreatedAt` idiom), never by a migration runner. See §5 (what not to build).

**Why the child owns it, not a declared in-source story:** the RowStore contract hands the
child whole rows and scopes, never column shape; the child is the only process that sees
SQL, so it is the only place a DDL statement can legally exist. Declaring schema in Belay
source would put dialect (and SQL) into the audited Belay surface, which the RUN-3 "SQL
never crosses the seam in the program direction" rule forbids. The child's DDL is covered by
the child's `binary_sha256` pin, which is the right trust boundary for a schema.

### 1.3 The connection secret: `Secret<String>` → spawn-env, never the wire, never argv

**Resolved (ratified in the format note §7 Q3): the DSN/password rides the secrets store as
a `Secret<String>`, provisioned via `belay secrets set`, unlocked at serve.** This spec
narrows the *delivery* question the note left open:

- **How the child receives it:** as a **spawn-time environment variable** (`BELAY_DB_DSN`),
  the same channel `BELAY_DB_PATH` / `BELAY_DB_SEED` / `BELAY_DB_TIER` already use
  (`interp/dbcore.go:833`). It is **never on the wire** — the child protocol has no op for it
  and none is added — and **never in argv** (the Landlock shim drops argv beyond its own
  arguments, and `ps` must not show a connect string). The value is **never recorded**: the
  harness records foreign *names* and the banner derives a label, never the secret's value.
- **How the parent obtains it:** the parent resolves the value from the **unlocked store
  handle** at serve/run — the same `Handle` `unlockSecrets` opens (`cmd/belay/secrets_unlock.go`)
  and installs via `gym.SetSecrets`. The DSN value leaves the handle exactly once, into the
  child's env; it does not enter `Harness.Env` (the `--foreign-env` allowlist map, which is
  name-recorded and shell-sourced, is the *wrong* channel for a store-sourced secret).
- **Which secret name holds the DSN:** narrowed to an owner-menu item (§4.2), with a
  recommendation. The two candidates are a fixed engine-derived name (`postgres.dsn`) or an
  audited `secret NAME` clause on the foreign declaration.

**The cross-lane boundary this creates (stated, not hidden):** the DSN is resolved in
`cmd/belay/` (read-only for this lane) but delivered through `interp/dbcore.go`'s
`startDBClient` (this lane). Concretely the seam is a new parameter on
`SetDBForeign`/`startDBClient` (e.g. a `dbDSN string` or a small `DBConn struct`) that
`interp` owns and `cmd/belay` fills. This is a two-lane increment (§2.4) and is called out
as such rather than scheduled as if one lane could land it alone.

**The honest exposure note:** an environment variable is readable by the same UID via
`/proc/<pid>/environ`. This is the *accepted* channel class for the sqlite path/seed today;
the DSN riding it is consistent, not a regression. The `BELAY_DB_KEY_FD` fd-3 pattern (the
attested-tier scope key) is the available hardening if the owner later wants the DSN off the
env surface entirely — flagged, not built for v1.

**Ruling recorded (2026-12-20):** the cross-lane boundary and the honest exposure note above
are the owner-confirmed framing of the DSN seam, restated here so the record is explicit and
dated. **The boundary, verbatim in substance:** the DSN is resolved in `cmd/belay/` (read-only
for this lane) but delivered through `interp/dbcore.go`'s `startDBClient` — the seam is a new
parameter on `SetDBForeign`/`startDBClient` (a `dbDSN string` or a small `DBConn struct`) that
`interp` owns and `cmd/belay` fills; this is a **two-lane increment (§2.4)** and is called out
as such rather than scheduled as if one lane could land it alone. **The honest exposure note,
verbatim in substance:** an environment variable is readable by the same UID via
`/proc/<pid>/environ` — the accepted channel class for the sqlite path/seed today; the DSN
riding it is consistent, not a regression. The `BELAY_DB_KEY_FD` fd-3 pattern (the attested-tier
scope key) is the available hardening if the owner later wants the DSN off the env surface
entirely — flagged, not built for v1.

### 1.4 The engine-set opening: `knownDBEngines` + `go.postgres`

**Resolved, and nearly free:** add two names to two closed sets.

- `check/check.go:673` — `knownDBEngines` gains `"go.postgres": true`. This makes
  `foreign trusted go.postgres (…) \n engine go.postgres` **accepted at check**, and keeps
  every other name (`go.mysql`, a typo like `go.postgrs`) refused by `checkForeignEngine`
  naming the closed set — the "silent fallback to sqlite" cannot happen.
- `interp/dbcore.go:251` — `dbEngineDialects` gains `"go.postgres": "postgres"`, so the run
  banner reads `db: go.postgres (postgres foreign, persistent)` the moment the child exists.

Because `CanonicalForeignText` already includes the `engine` clause (`check/audit.go:374`),
declaring `engine go.postgres` changes the `ForeignHash`, which is exactly right: the engine
name is part of the audited declaration, so a human re-audit is required to retarget a
program from sqlite to postgres. No grammar change is needed — the `engine:` clause already
parses (`syntax.ForeignDecl.Engine`).

### 1.5 The pack manifest shape: one `foreign` content + the three-pin story

**Resolved, and already spec'd by the format note §2:** the `belay/postgres` pack is an
ordinary `pack/v1` pack whose `contents` includes exactly one `foreign` entry:

```
foreign:go.postgres:<ForeignHash>
```

where `ForeignHash` is `sha256(CanonicalForeignText(decl))` — the same value the consumer's
`trusted` line pins. The **three pins live in two audit lines** (a refinement of the note's
"three pins, three lines" once the actual audit grammar is read — `check/audit.go` carries
`hash` and `binary_sha256` on the *same* `trusted` line):

```
pack belay/postgres sha256:<pack-content-hash>
trusted go.postgres hash <ForeignHash> binary_sha256 <sha256-of-belay-db-pg>
```

Pin 1 is the pack identity; pin 2 is the audited declaration text; pin 3 is the executable.
All three are already-enforced by shipped code: `pack.Resolve` + `checkPin` (pin 1),
`checkForeignTrust`'s `ForeignHash` compare (pin 2), and `startDBClient`'s
`ExpectedBinaryHash`/`fileSHA256` compare (pin 3).

**The §2.4 gap is closed — do not re-open the question.** The format note flagged "nothing
enforces that the manifest's authored `contents` foreign hash equals the resolved
declaration's `ForeignHash`." That enforcement now exists as `verifyManifestForeigns`
(`check/admission.go:240`), which runs at admission in *both* directions: an authored hash
that does not match the declaration, *and* a foreign declaration with no `contents` entry,
both refuse the closure. The engine lane therefore does **not** carry a "close the gap" task;
it inherits the check and only needs to author the manifest correctly.

---

## 2. The implementation chain

Each increment is land-commit-report-STOP sized; "flash" marks the mechanical ones that a
flash-tier executor can run unattended. Sizes are honest estimates, not commitments. The
chain is strictly ordered; only increment 7 is parallel-safe.

### Increment 1 — the engine-set opening (flash, ~1 commit, ~100 LOC)

Add `go.postgres` to the two closed sets and prove the acceptance/refusal surface.

- `check/check.go`: `knownDBEngines["go.postgres"] = true`.
- `interp/dbcore.go`: `dbEngineDialects["go.postgres"] = "postgres"`.
- Tests: a `check` test that a `foreign trusted go.postgres (…) \n engine go.postgres`
  declaration checks green and that `engine go.mysql` is refused naming `go.sqlite,
  go.postgres` as the closed set; a `interp` test that `dialectForEngine("go.postgres")` is
  `"postgres"` and `engineNameFor` resolves it.

**The "no child yet" refusal path is already correct.** With the engine set open but no
`belay-db-pg` binary, a mapped `--foreign go.postgres=<missing>` fails loudly at
`startDBClient` (`ForeignNoBinary` or the health handshake failure), never a silent ScratchDB
fallback. No new refusal is needed; the honest state is "check accepts the name, run refuses
for want of a binary."

### Increment 2 — extract the shared child protocol (flash, ~1 commit, ~450 LOC moved)

Move the dialect-neutral protocol out of `cmd/belay-db` into a shared package (this lane
owns both `cmd/belay-db/` and the new package) so `belay-db-pg` does not copy it:

- New package (e.g. `internal/dbproto` or `cmd/internal/dbchild`): `wireValue`,
  `wireScope`, `wireRow`, `request`, `response`, the tagged-value `UnmarshalJSON` contract,
  `readFrame`/`trimFrameNewline`/`maxFrameBytes`, `verifyScope`, `scopeWhere`, `combine`,
  `rowVisible`, `sameWire`, `atomString`, `ownerSchool`/`mix`/`scratchNames`/`scratchTags`
  (the deterministic seed), and the `health`/`close` dispatch skeleton.
- `cmd/belay-db` re-imports it; behavior is byte-identical. Proven by
  `go run ./cmd/belay test` staying at 161 and every db test staying green.

This is the enabling refactor. It changes no behavior and is the only increment that touches
`cmd/belay-db` substantially; the dialect-specific SQL and `initSchema` stay in the mains.

### Increment 3 — the `belay-db-pg` child (the dialect work, ~2 commits, ~700 LOC)

A new `cmd/belay-db-pg/main.go` that consumes the shared package and speaks Postgres:

- Driver: `github.com/jackc/pgx/v5` (stdlib `database/sql` + `pgx` stdlib adapter, or bare
  `pgxpool` — see the owner menu §4.3). **No SQLite import**; this command is to Postgres
  what `cmd/belay-db` is to SQLite (the single dialect importer).
- `initSchema`: the `CREATE TABLE IF NOT EXISTS students` DDL from §1.2 plus the same
  `ensureCreatedAt`-style idempotent column add/backfill, and the same deterministic 10-row
  seed (the `ownerSchool`/`mix`/`scratchNames` permutation) so a fresh Postgres reproduces
  ScratchDB byte-for-byte.
- The op→SQL bodies: `selectSQL`, `queryMany/One/Count`, `queryAggregate` (fold in Go, never
  `SUM()` — the JSONB field atom must not become a query string and a non-Int field must be
  `BadField`, not a silently-skipped NULL), `updateFor` (MERGE semantics), `insertFor`
  (`COALESCE(MAX(id),0)+1` in a transaction, identity stamped from the verified scope),
  `deleteFor`. Placeholders are `$1`-numbered, `created_at >= ?` becomes `>= $n`.
- Wire: identical `request`/`response`; the `i/s/a/b` codec and v1/v2 scope verification come
  from the shared package, so the MAC logic is proven-once, used-twice.

**Sub-increments, so each is reviewable:** 3a = `health` + `initSchema` + the raw
`row/rows/count` (admin) surface; 3b = the scoped `*_for` family; 3c = the aggregates. Each
lands with a unit test of its SQL shape against the shared `scopeWhere`/`rowVisible`.

### Increment 4 — the secrets-store wiring for the DSN (cross-lane, ~2 commits, ~150 LOC split)

The two-lane increment §1.3 names. **This lane owns the `interp` half only; the `cmd/belay/`
half is a handoff.**

- `interp/dbcore.go` (this lane): add a DSN slot to the `SetDBForeign`/`startDBClient`
  signature (a `dbDSN string` or a small `DBConn` struct), and emit `BELAY_DB_DSN=<value>`
  into the child env when the engine is `go.postgres`. Never log it, never put it in
  `Records()`, never in argv. Add the refusal: an engine that needs a DSN but got none fails
  loudly at spawn (no silent empty-connect).
- `cmd/belay/` (handoff, other lane): after `unlockSecrets` returns the `Handle`, resolve
  the DSN secret name (per §4.2) and pass it into `SetDBForeign`; refuse `E_SECRET_MISSING`
  when the name is undeclared/unprovisioned, before the child spawns.

The split is honest: neither lane can land the full increment, so it is scheduled as a
two-party change with the `interp` half first (a nil DSN is a no-op for sqlite, so landing
it first is safe and keeps 161 green).

### Increment 5 — the `belay/postgres` pack manifest + three pins (~1 commit, ~150 LOC)

Author the pack and prove the pin story end-to-end at the *check* surface (no live Postgres
needed):

- The pack tree: a `pack.manifest` (name `belay/postgres`, world `none`, `contents`
  `foreign:go.postgres:<hash>`), the `.belay` module declaring
  `foreign trusted go.postgres (op: String) -> Row \n engine go.postgres`, and nothing else.
- A corpus fixture consumer with `use pack belay/postgres as pg` (or the equivalent
  consumer-declared foreign), plus its `.belay-audit` carrying the two lines from §1.5.
- Tests: admission verifies the manifest (`verifyManifestForeigns`), the `engine: go.postgres`
  clause checks green, and the three-pin grant is accepted. A wrong `contents` hash or a
  mismatched `binary_sha256` is refused with the existing diagnostics.

### Increment 6 — the differential tests (Postgres vs ScratchDB parity, ~2 commits, ~400 LOC)

The RowStore-contract parity harness (§3). This increment is gated on a live Postgres (§3.1)
and on increment 3; it can land before 4/5 if the DSN is supplied by the test harness's own
env rather than the store.

### Increment 7 — docs + corpus fixtures (~1 commit, ~200 LOC, parallel-safe)

- This spec document (committed with the lane's projection).
- The corpus fixture program (a `.belay` under a test-data directory this lane owns — **not**
  `docs/GRAMMAR.md`, which is read-only) that exercises every db verb against both engines.
- A short `docs/` note **outside** GRAMMAR.md if this lane is granted a docs slice; otherwise
  the grammar note is a handoff to the GRAMMAR lane.

**Size honesty:** the real work is increment 3 (the Postgres dialect) and increment 6 (the
live-Postgres tests). Increments 1, 2, and 5 are mechanical. Increment 4 is small but blocked
on a lane boundary. Total is on the order of ~1,600–2,100 LOC plus tests, with ~60% of it in
the child and its tests.

### The future arc this chain does not include — true concurrency (the owner's rider, recorded 2026-12-20)

The owner asks whether the **true concurrency arc** has been done: **it has not.** Today's
`serve` executes routes under a **shared-runtime lock** — serialized, on `cmd/belay/serve.go`'s
run path — and the deterministic replay depends on that serialization. Concurrent route
serving, and its interaction with runloop state, is an **unstarted future arc**; no increment
above touches it and none may.

**Ruling recorded:** Postgres concurrency — the bounded pool's behavior under a concurrent
serve — **joins that future arc.** The pool for v1 (§4.3) is sized for the **serialized serve**
(low single digits; resilience, not throughput). When the concurrency arc lands, it re-opens
pool sizing and delivery; nothing in this lane pre-builds for it, and no v1 surface depends on
it.

---

## 3. The testing story

### 3.1 What requires a live Postgres

The dialect-specific surface cannot be proven without a reachable server:

- `initSchema` against a real Postgres (JSONB column, `CREATE TABLE IF NOT EXISTS`,
  `ensureCreatedAt`).
- The op→SQL bodies with `$n` placeholders (a bind-mismatch or a JSONB scan error only shows
  against the real driver).
- `insert_for`'s `COALESCE(MAX(id),0)+1` transaction under the real isolation model.
- The end-to-end parity matrix (§3.3) — the whole point of the lane.

**The owner provides the instance: docker or a homelab.** The concrete ask, narrowed: either
(a) a `docker compose`/`docker run postgres:16` fixture the test harness can launch with a
`BELAY_TEST_POSTGRES_DSN` env override, or (b) a named homelab DSN the owner injects. The
tests **skip cleanly** (`t.Skip`) when no DSN is present, so `go run ./cmd/belay test` stays
green (and at 161) on a machine without Postgres. A docker helper lands in the lane's test
corpus, not in `scripts/` (read-only).

### 3.2 What is testable without Postgres (the fake-child pattern)

Almost everything except the SQL bodies:

- **The interp side of the wire** is already exercised by the existing sqlite-child tests
  (`cmd/belay/run_db_test.go`, `serve_db_test.go`) — and the interp adapter is
  dialect-neutral, so those tests *are* the interp coverage for Postgres too. No new interp
  tests are strictly required for the codec.
- **A fake child** (the `foreign-demo` / test-double pattern from
  `backend/differential_test.go`): a Go test binary that speaks the protocol and records the
  requests it receives, used to assert the interpreter emits the right ops/scopes and maps
  the responses correctly. This proves the *harness* without any SQL.
- **The shared-package units** (`verifyScope`, `scopeWhere`, `rowVisible`, `readFrame`,
  `sameWire`, the tagged-value codec) are dialect-neutral and tested once, in the shared
  package, after increment 2 — and they are the exact code both children run.
- **The check surface** (engine set, manifest admission, three-pin grant, `binary_sha256`
  mismatch) is pure `check` + `pack`, no server.

### 3.3 The parity matrix (Postgres child vs ScratchDB on the RowStore contract)

The differential harness runs the **same** `.belay` program (or a table of
`(verb, scope, args) → expected`) against two backends and asserts byte-equal results:
ScratchDB (the deterministic in-process reference) and the Postgres child (via
`--foreign go.postgres=…` + the DSN). The matrix is the full RowStore surface
(`interp/rowstore.go`), not a subset:

| Contract method | Verb / op | Parity assertion |
|---|---|---|
| `Row(id)` | `db.row` / `row` | same row or `false` |
| `Rows()` | `db.rows` / `rows` | same id-ordered list |
| `Count()` | `db.count` / `count` | same count |
| `RowsFor(scope)` | `db.rows_for` / `rows_for` | same scoped set (Student/School/Admin/expired) |
| `RowsSince(scope, t)` | `db.rows_since` / `rows_since` | same range; time bound never widens scope |
| `CountFor(scope)` | `db.count_for` / `count_for` | same count |
| `RowFor(scope, id)` | `db.row_for` / `row_for` | same row or `false` (no existence oracle) |
| `UpdateFor(…)` | `db.update_for` / `update_for` | MERGE semantics; identity pinned; out-of-scope → `false` |
| `InsertFor(…)` | `db.insert_for` / `insert_for` | store-stamped owner/school/id/created_at; scope's own |
| `DeleteFor(scope, id)` | `db.delete_for` / `delete_for` | same denial set |
| `AggregateFor(op, field)` | `sum/avg/min/max_for` | same value/`AggEmpty`/`AggBadField` |

Each row asserts three properties, not just "equal output": **(i)** the scoped set is
identical (the pushdown `scopeWhere` produces the same predicate on both), **(ii)** the
belt (`rowVisible`/`scopeVisible`) re-check produces the same in-memory filter, and **(iii)**
the anti-oracle holds — an out-of-scope/expired/deleted read is the same `false`/empty on
both, never a distinct denial. The existing sqlite tests (`migrations_test.go`,
`report_projector_test.go`, `serve_db_test.go`) already encode this contract for sqlite;
the parity harness re-runs the same fixtures against Postgres and diffs the outputs.

---

## 4. The owner menu

The genuinely open decisions, each with a recommendation. These are **not** blocked on by the
spec: increments 1–3 and 5 can land under the recommendations, and only increment 4 and 6
need the answers.

### 4.1 Postgres schema shape — shared-table + scope-columns (recommended) vs schema-per-scope

**Recommendation: shared-table + scope-columns** — one `students` table with `owner` and
`school` columns, the pushdown predicate `owner = ?`/`school = ?`, exactly mirroring the
sqlite child. **Why:** it is the only shape that makes the RowStore parity matrix (§3.3)
*byte-for-byte* meaningful — the scope is a filter over rows, not a namespace, and the
anti-oracle ("out-of-scope reads look like missing rows") is a predicate, not a
per-schema permission check. Schema-per-scope would add a namespace concept the RowStore
contract does not have, force the child to know the full scope vocabulary, and break the
"the store re-applies the belt" symmetry. It is also the honest minimal checked-foreign
surface: one table, one predicate family.

### 4.2 How the DSN secret is *named* — fixed convention (recommended) vs audited clause

**Recommendation: a fixed, engine-derived secret name `postgres.dsn` for v1.** The world
declares `secret postgres.dsn`; when the resolved engine is `go.postgres`, the driver looks
up `postgres.dsn` in the unlocked store. **Why:** zero new syntax, zero new check rows, and
the trust boundary is the sealed store anyway — the secret *name* is an addressing detail,
not an audited fact; what matters (the sealed value, the `binary_sha256` of the child that
consumes it) is already pinned. The cost is that the name is magic.

**Alternative (flag for later):** a `secret NAME` clause on the foreign declaration, folded
into `CanonicalForeignText` so the audited declaration *names* the secret it consumes.
More explicit and re-auditable, but it is new syntax + a check-layer change, and it does not
buy security over the fixed name (the value is sealed either way). Worth doing only if the
owner wants the audited declaration to record "which secret," not just "which engine."

### 4.3 Connection handling in the child — a small pool (recommended) vs a single connection

**Recommendation: a small bounded pool (`pgxpool` with `MaxConns` in the low single digits),
kept for the child's lifetime.** The sqlite child is single-connection because the loop is
serialized (`SetMaxOpenConns(1)`); the Postgres child is also serialized on its read loop, so
a pool is **not** for concurrency — it is for **resilience** (a dropped/recovered server
connection is re-established by the pool, matching Postgres's reconnection expectations).
**Why not per-op connections:** spawning a connection per request would re-pay TLS/auth per
verb and break the "the child holds the connection open so a route's writes are visible to
the next route" model that RUN-3 documents. **Why not a big pool:** the request loop is
serial, so extra connections are dead weight and a wider blast radius if the pool is
compromised. One or two connections is the honest minimum.

### 4.4 The live-Postgres instance for increment 6 — docker (recommended) vs homelab

**Recommendation: the owner supplies a docker Postgres the parity harness can launch (or a
DSN env override).** The tests skip cleanly without it. The ask is stated in §3.1; the
decision is *whose* instance and *how* the DSN reaches the harness — a one-line owner answer,
not a design.

### 4.5 `sqliteStore` → `dbForeignStore` rename — do it (recommended, cosmetic) or defer

**Recommendation: do it, as part of increment 1's commit.** The adapter name is now a lie
(it serves any engine), and the name shows up in stack traces and docs. It is a pure rename
with no behavior change, proven by the 161 count. **Why this is optional:** it changes
nothing observable to a program, so it can be deferred without cost; it is listed only
because the format note's §4.2 named it.

### Ratification — owner rulings, 2026-12-20

The owner menu above is **ruled** (2026-12-20). Nothing above is deleted — the
recommendations stand as written, now confirmed. Each ruling:

1. **§4.1 — shared-table + scope-columns: CONFIRMED.** One `students` table with `owner` and
   `school` columns; the scope is a filter predicate over rows, not a namespace. This is what
   keeps the parity matrix (§3.3) byte-for-byte meaningful and the anti-oracle a predicate.
2. **§4.2 — the fixed, engine-derived secret name `postgres.dsn`: CONFIRMED.** Zero new
   syntax, zero new check rows; the sealed store is the trust boundary, the secret name is
   addressing. The audited `secret NAME` clause alternative stays flagged for later, un-built.
3. **§4.3 — the small bounded pool: CONFIRMED, with the owner's concurrency rider recorded**
   (the future-arc note at the end of §2): the pool for v1 is sized for the **serialized
   serve**; pool behavior under concurrent serve joins the unstarted concurrency arc and is
   re-opened by it — not pre-built here.
4. **§4.4 — the live Postgres: the owner installs it.** Per §3.1's shape (docker fixture or a
   named DSN env override); the tests skip cleanly when it is absent.
5. **§4.5 — the `sqliteStore` → `dbForeignStore` rename: CONFIRMED.** Do the rename;
   behavior-neutral, proven by the 161 count.

**The tag: `v0.1.0` stays as-is.** It is identity-clean at upload; the artifacts re-ship when
Postgres lands. No re-tag and no re-cut for this lane.

---

## 5. What NOT to build (the scope guards)

The honest minimal checked-foreign surface, enumerated so the lane does not gold-plate:

- **No ORM.** The child uses `database/sql` + the `pgx` driver (or bare `pgx`), with
  hand-written parameterized statements — exactly as `cmd/belay-db` does. An ORM would be a
  second dialect surface to audit and would not survive the "every value is a bind parameter"
  review.
- **No migrations framework.** No `golang-migrate`, no version table, no up/down runner. The
  child's `initSchema` + idempotent additive DDL (`ensureCreatedAt`) is the whole story.
  §1.2.
- **No pooling beyond the child's needs.** The pool is bounded, low-single-digit, and exists
  for reconnection resilience, not throughput. No external pool, no pgBouncer story. §4.3.
- **No new manifest fields or artifact kinds.** The pack is `pack/v1` with one `foreign`
  content. The format note §1 ruled this already: the "extension" is discipline on the
  declaration and the response, not schema. Nothing here changes `pack/pack.go` or
  `pack/manifest.go`.
- **No new child-protocol ops.** The DSN is a spawn-env input, not a wire op; no
  `connect`/`dsn`/`config` op is added to the `{id, op, …}` surface. The protocol is
  verbatim.
- **No in-language db syntax.** `db sqlite` / `db postgres` do **not** become Belay syntax.
  The engine is selected by the `engine:` clause + the operator's `--foreign` mapping + the
  audit grant, exactly the existing trusted-foreign seam. The format note §4.2 ruled this;
  the ruling reaffirms it.
- **No `Secret<String>` foreign *parameter* for the DSN.** A `dsn: Secret<String>` parameter
  would put the secret on the per-call wire, which is the wrong channel (the DSN is a
  spawn-time connect string, not a per-op argument). The `Secret<String>` type is about how
  the operator *provisions* it, not how the child *receives* it.
- **No touching the read-only lanes.** `cmd/belay/`, `docs/GRAMMAR.md`, and `scripts/` are
  other lanes'; the DSN wiring there is a handoff (§1.3, §2.4), not a task this lane opens.
- **No weakening the sandbox.** The child inherits the same Landlock ruleset + path
  confinement as the sqlite child; the Postgres DSN does **not** add a network grant beyond
  what the child needs to reach its server, and the confinement story is the sqlite child's
  story plus "the DSN names the one server."

---

## Sanity

At the end of the lane, `go run ./cmd/belay test` must still report **161** — this spec
changes no product code, so the count is unchanged by this pass. Increments 1–3 and 5–7 are
required to keep it at 161 (they are additive or behavior-preserving); increment 6's
live-Postgres tests skip when no DSN is present and therefore also leave it at 161.
