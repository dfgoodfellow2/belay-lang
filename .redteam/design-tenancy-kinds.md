# Design — tenancy kinds: agnostic or extensible (RFC)

> **STATUS: RESOLVED (owner, 2026-12-23) — the indexer-prerequisites arc; increments below; NOT YET BUILT.**
> Written at `2c13b14dd53dafa42b3988e212073bf24114aa6d` (clean), 2026-12-23. Read-only
> recon: no product code changed; this pass writes only this file. First customer:
> **agent-records-indexer** (a separate repo; ingests the Obsidian vault into Belay
> app-owned tables).
>
> **Read order:** this note; `check/scope.go` (`checkScopeDecls`, `buildRoleScope`);
> `interp/gym.go` (`scopeFromPrincipal`, `scopeNameForRole`); `interp/rowstore.go`
> (`scopeVisible`); `interp/dbcore.go` (`scopeToWire`); `authcore/claim.go`
> (`ScopeClaim.Canonical`); `cmd/belay-db/main.go` and `cmd/belay-db-pg/main.go`
> (`scopeWhere`); the design-storage-generalization note §1 ruling 5 and §8 ruling 3.
>
> **Non-goals:** predicate semantics (owner/org/admin stay the three fixed predicates),
> route exposure (split per-agent vs shared vs rebuild routes already works), the
> one-scope-per-role rule (unchanged here), attested-tier trust anchors.

---

## §0 The owner direction and the first-customer ask

Owner ruling (2026-12-23), recorded in intent:

> Tenancy should be either **agnostic in basic roles** or **extendable** to match user
> needs; **the role name must not be the runtime kind token.**

First customer: **agent-records-indexer**, a separate repo that ingests an Obsidian
vault into Belay app-owned tables. It needs the owner predicate on **honestly named**
agent roles (`Agent`, `Librarian`, per-agent writer roles), and the org predicate for
a shared index. Its route split — per-agent routes, shared query routes, an Admin
rebuild route — is already expressible and not in question. **The ask is naming
honesty, not new predicate semantics.**

This note is an RFC: it states the problem with receipts (§1), lays out the options
honestly and recommends one (§2), maps the first customer onto it (§3), sketches the
test plan (§4), and names the open questions (§5).

---

## §1 Problem — receipts (all verified at `2c13b14`)

### 1.1 The kind set is closed and hardcoded in string switches, with no extension point

Five sites switch on the literal kind string; every one of them must change for a new
kind, and none is table-driven:

- **Claim canonicalizer** — `authcore/claim.go:157-172`: `switch c.Kind` accepts exactly
  `"Admin", "Student", "Org"`; anything else is refused (`"scope claim has unknown
  kind "`). Per-kind required fields: `Student` requires non-empty `owner`
  (`claim.go:163-167`), `Org` requires non-empty `org` (`claim.go:168-171`). It also
  forces `scope_id == kind` (`claim.go:176-184`).
- **SQLite child** — `cmd/belay-db/main.go:776-784`: `Admin` → no predicate, live;
  `Student` → `owner = ?`; `Org` → `org = ?`; **unknown kind falls through to
  `return "", nil, false`**.
- **Postgres child** — `cmd/belay-db-pg/main.go:953-961`: the same switch, `$1`
  placeholders.
- **Interpreter belt** — `interp/rowstore.go:135-146`: `scopeVisible` repeats the same
  three cases in memory (the re-applied belt for SQLite, the whole filter for
  ScratchDB); unknown kind → `false`.
- **Scope helper** — `interp/gym.go:344-358` `scopeNameForRole` (next receipt).

The unknown-kind fall-through is **fail-closed**: `live=false` means zero rows in every
store, identical to an empty scope — no oracle, no widening. That property is the
design's security spine and every option below must preserve it. But it also means
there is **no extension mechanism**: a program cannot introduce a fourth kind, and the
language has no syntax to ask for one.

### 1.2 The kind is derived solely from the literal role name

`interp/gym.go:344-358`:

```go
func scopeNameForRole(role string) string {
    switch role {
    case "Student": return "Student"   // owner predicate
    case "Teacher": return "Org"       // org predicate
    case "Admin":   return "Admin"     // no predicate
    case "System":  return "System"
    }
    return ""
}
```

`scopeFromPrincipal` (`interp/gym.go:460-476`, line 468) sets `ScopeValue.Scope =
scopeNameForRole(p.Role)`, and `scopeToWire` (`interp/dbcore.go:867-901`) carries that
string as both `Kind` and `ScopeID` on the wire scope (v1) and as the `authcore.ScopeClaim`
`Kind`/`ScopeID` (v2, `dbcore.go:883-898`). So the **role name literally is the kind
token**, and the kind token is literally the scope name.

The mismatch is observable at both ends:

- **Checker accepts honest names silently.** `role Agent` is a nominal identity role
  with no restriction (`syntax/ast.go:160-173`; parsed as a bare name at
  `syntax/parse.go:736-742`). `checkScopeDecls` (`check/scope.go:217-258`) validates
  `scope ... for <role>` against the declared roles and that the role has **at most one**
  scope — it never constrains the role's *name*. So `role Agent` with
  `scope AgentX(id: Int) for Agent` **passes `belay check`**.
- **Runtime then gives it zero rows.** At run time `scopeNameForRole("Agent")` returns
  `""`; the wire `Kind` is `""`; every child's switch misses and returns `live=false`
  (zero rows). In the attested tier `ScopeClaim.Canonical()` refuses the empty kind
  loudly (`claim.go:158-162`) — a refusal, but still not the declared predicate the
  checker accepted. Honest role names **cannot receive predicates at all**.
- **The declared scope name is not consulted.** For `Teacher` the checker derives
  `DbScope<School>` from `scope School(id: Int) for Teacher` (the GRAMMAR.md:3511-3517
  example), but the claim kind is the hardcoded `"Org"`; for `Student` the two
  coincide only by convention. The scope-declaration name and the claim kind are
  two namespaces coupled only by a hardcoded table in the interpreter.
- **`System` is a ghost kind.** It appears only in the interpreter's role switch
  (`interp/gym.go:354-355`) and is *not* in `ScopeClaim.Canonical`'s accepted set
  (`claim.go:158-159`), so a `System` role cannot mint an attested claim; `Student`/
  `Teacher`/`Admin` are the only roles that reach a predicate, and they do so only
  because their names were chosen to match the closed set.

### 1.3 One scope per role

`check/scope.go:248-255`: a second `scope ... for <role>` is `E_TYPE`
(`"a role has at most one data scope in M36"`). This is part of why the role name
became the only place a kind could be inferred: there is exactly one role→scope edge,
and the runtime had no declaration-side carrier for the kind.

### 1.4 `shared` is designed-but-unscheduled; the base names describe a vertical slice

- `shared` is a binding shape (MAC-bound, predicate-filtered `org = ?`, writes remain
  owner-attributed; **admin stays the only no-predicate kind**) but is explicitly
  **scheduled later** — `.redteam/design-storage-generalization.md:722-731` (§8 ruling
  3). It is also named `shared`, not `public`.
- The closed set's names (`Student`, `Org`, `Admin`) describe the demo vertical
  (`Student` = owner predicate, `Teacher` = org predicate, `Admin` = no predicate).
  A real app that is not a school has no honest name to write even if §1.2 were fixed
  by a mapping table.
- Documentation drift on the same surface: `docs/GRAMMAR.md:4909` still names the claim
  kind list as `Admin`/`Student`/`School` (pre-rename spelling), against the code's
  `Org` at `2c13b14`. Not central to this RFC, but it confirms the kind vocabulary has
  never been stated as a designed, reviewable fact.

**Net:** the kind vocabulary is a closed, implicit, name-derived fact distributed over
five string switches and one interpreter helper. Making it **declared data** is the
minimum the owner's ruling requires; making it **definable by programs** is the larger
question §2 treats separately.

---

## §2 Options

### Option A (recommended first step) — a declared kind binding on the role→scope edge

Make the role→kind mapping **source-level declared data**. The scope declaration already
owns the one role→data-view edge (`check/scope.go:217-258`), so the natural home is a
`kind` clause there:

```belay
scope AgentRows(id: Int) for Agent kind Student    # declared: owner predicate
scope Library(id: Int)   for Librarian kind Org    # declared: org predicate
scope Admin(id: Int)     for Admin                 # absent: legacy name-derived Admin
```

(Equivalently on the role — `role Agent kind Student`. Placement is an open question,
§5; the scope declaration is the better fit because it is where the checker already
validates `for <role>`, enforces one scope per role, and derives `DbScope<ScopeName>`,
and because roles stay purely nominal identity names.)

**Semantics.**

- **Declared:** checker validates the kind token against the closed set
  (`Admin | Student | Org` at this HEAD). A non-member is a diagnostic in the
  `scope`-decl family (E_TYPE, same shape as `checkScopeDecls`'s existing `"scope ..."`
  errors), with the repair naming the closed set. A `kind` clause on a legacy
  contract scope (no `for`) is refused — there is no role edge to bind.
- **Carried:** the declared kind is what the runtime puts in `ScopeValue` / the wire
  `Kind` and (per `claim.go:176-184`) `ScopeID`; the runtime reads the program's
  declared table instead of `scopeNameForRole`'s literal switch. The `DbScope` type
  name (`AgentRows`) remains a compile-time label; the claim's `Kind`/`ScopeID` is
  the declared kind.
- **Absent:** bit-identical to today's name-derived mapping (`Student`→`Student`,
  `Teacher`→`Org`, `Admin`→`Admin`, `System`→`System` in the interpreter, else `""`).
  Existing corpus, pinned claim goldens, and the gym demo are untouched.
- **Foreigns:** unchanged. The closed set still selects the same three fixed
  predicates (`owner = ?`, `org = ?`, none); unknown kinds still fall through to
  `live=false` / `false` and `Canonical` still refuses. No new wire kind, no
  `scope/v2` field change, no MAC change. A claim minted under a declared kind is
  byte-identical to one today's hardcoded mapping would have produced for the old
  role name.

**What it costs.**

- `syntax`: `ScopeDecl.Kind string` + optional `kind` clause in `parseScope`
  (`syntax/parse.go:745-772`), a contextual keyword like `for` (`for` is already
  accepted there; check token classification).
- `check`: `checkScopeDecls` validates the token; `buildRoleScope`
  (`check/aliases.go:94`, stored at `check/check.go:253`) carries the kind beside the
  scope name; diagnostic + pinned test.
- `interp`: the program's declared role→kind table must reach the `Gym` (today the
  kind is a package-level switch in `scopeNameForRole`; the Gym is constructed
  alongside the interpreter — §5 Q2). `scopeFromPrincipal` (`gym.go:460-476`) reads
  it; absent entry falls back to today's switch. Attested minting (`dbcore.go:867-901`)
  is unchanged once `sv.Scope` carries the declared kind.
- No child or wire change.

**Honest weaknesses.**

- With the closed set as named today, an honest role declares
  `scope AgentRows(id: Int) for Agent kind Student` — the **role** name is now honest,
  but the **kind** token still reads "Student" for the owner predicate. That is the
  residual naming debt Option C addresses; A removes the coupling the owner ruled
  against ("the role name must not be the runtime kind token") without forcing a wire
  break in the same step.
- A `kind Admin` on a non-`Admin` role grants the no-predicate view. That is no new
  authority — a program can already declare `role Admin` today — but it is now
  explicit, reviewable source rather than a hidden consequence of the role's spelling.
  The review unit is the signature/declaration; this makes the fact visible there.
- One kind per role is inherited from one-scope-per-role (`check/scope.go:248-255`);
  a role that needs two data views (owner + shared) still needs the one-scope rule
  relaxed, which A does not do.

### Option B (later, only if needed) — an extensible kind registry

Programs define new kinds with predicate expressions. What it actually requires:

- **Grammar/AST:** a kind declaration (`kind Name ...`) with a predicate over the
  row's structural columns (`owner`, `org`, `id`, `created_at`?), or a closure over
  allowed fields.
- **Wire:** a new claim/scope version (v3) or extension carrying the kind token plus
  a **definition binding** — the predicate's canonical bytes (or a hash of them) must
  be bound into the MAC, so the foreign evaluates exactly the checked predicate against
  claims minted under it; otherwise a program edit silently reinterprets old tokens, or
  the foreign cannot know which predicate to apply. `scope_id == kind` and the closed-set
  switches (`claim.go:158-172`, `cmd/belay-db/main.go:776-784`,
  `cmd/belay-db-pg/main.go:953-961`, `interp/rowstore.go:135-146`) all become
  table-driven.
- **Foreign-side evaluation:** the SQL children cannot evaluate Belay source today.
  Either the parent ships a canonical predicate AST that each child compiles to its
  dialect (two emitters + the Go in-memory belt: **three implementations that must
  agree** — a parity burden on the exact surface that cannot diverge), or the child
  embeds an evaluator (then every row evaluation crosses/executes program-supplied
  logic in the child).
- **Trust story for predicates in the foreign:** the invariant "admin is the ONLY
  no-predicate kind" (design-storage-generalization §8 ruling 3, line 726) is replaced
  by "every kind has a checked predicate, and `true` is representable only as an
  explicit admin-class kind." The checker must prove the predicate is closed over
  structural scope fields, cannot widen beyond the claim's own table, cannot read
  program state/taint, and is deterministic — and the parent/child versions must agree
  on the checked subset (hash-pinned child helps, but the predicate set is now a
  versioned language surface).
- **Hazards named:** predicate widening by a mis-declared kind (a declarative opt-out
  by another name — the same objection that killed per-schema tenancy in storage §1
  ruling 3: *N auditable predicate paths instead of one*), dialect-divergence between
  SQLite/Postgres/Go belt, cost/DoS via expensive predicates in the foreign, definition
  drift over time, and scope/v2→v3 migration for every minted claim.

**Verdict:** strictly larger than the first customer's ask ("naming honesty, not new
predicate semantics"). Do not schedule with A. Keep as the follow-on if a customer needs
a predicate the three built-ins cannot express (e.g. a different shared key), and design
it with the trust story above before any code.

### Option C — rename/restructure the base kinds (owner/shared/admin explicit)

Rename the closed tokens so semantics are explicit: `Admin` → `admin` (no predicate),
`Student` → `owner` (owner predicate), `Org` → `org` (org predicate), with `shared` added
when scheduled. This is a wire-visible token change under the MAC: the pre-rename
precedent (storage §1 ruling 4) is a **clean version bump, fail-closed on the old
spelling, no dual-accept**. It has no backwards-compatibility burden while there are no
users, and it fixes both `Student`-for-owner and the stale `GRAMMAR.md:4909` list.

**But C alone does not solve the problem:** a renamed `owner` kind is still selected by
a hardcoded role-name switch; `role Agent` still derives nothing. C is **subsumed by A
for the naming problem**: once the kind is a declared clause, the declaration is where
honest naming lives, and renaming the tokens is then a mechanical (corpus/tests/wire
bump) change to the same clause rather than a change to the mechanism. If the owner
wants honest kind tokens for the first customer too, fold the rename into A's shipping
pass (or run it immediately after) rather than treating C as an alternative.

### Recommendation

**A first, with the existing closed tokens and no wire change** — it is small (one
clause, one checker validation, one runtime table lookup), backwards compatible, keeps
every fail-closed property, and directly satisfies the owner's ruling for
agent-records-indexer. **C as an optional naming pass paired with A** (owner decision,
§5 Q1). **B not now** — the first customer does not need new predicate semantics, and B
is the design that would reintroduce predicate plurality in the foreign.

---

## §3 First-customer requirements (agent-records-indexer)

The indexer is a separate repo that ingests an Obsidian vault into Belay app-owned
tables. What it needs from Belay, as requirements on this RFC:

1. **Owner-filtered rows under honest role names.** Roles such as `Agent`,
   `Librarian`, and per-agent writer roles must receive the owner predicate
   (`owner = ?` / `row.Fields["owner"] == "."+user`) while keeping their honest names.
   Under A: `scope AgentRows(id: Int) for Agent kind Student` (or `kind owner` if C
   ships alongside) — checker-validated, carried into the wire claim as `Kind`/`ScopeID`,
   enforced by the same three store switches as today's `Student`.
2. **Org-filtered rows for a shared index.** A shared library role/view needs
   `org = ?`. Under A: `... for <role> kind Org` (the closed-set org predicate). The
   `shared` kind of storage §8 ruling 3 remains unscheduled and is not requested here —
   the org predicate covers the shared index.
3. **Split-route exposure is already satisfied.** Per-agent routes (`Principal<Agent>`),
   shared query routes, and an `Admin` rebuild route are expressible with the existing
   identity/scoped-verb surface (`Principal<R>`, `db.scoped(p)`, routes; no new
   semantics). The indexer does **not** ask for a second predicate language, a new
   claim version, or foreign-side predicate evaluation.
4. **No silent zero-row failure for an honest role.** Today `role Agent` +
   `scope ... for Agent` checks and then yields zero rows at run time (§1.2). A's
   declared binding (or, at minimum, a checker refusal for roles with no declared kind
   in a program that reaches a db scope) closes that trap. Whether an *undeclared*
   non-Student/Teacher/Admin role should keep the legacy zero-row fallback or be refused
   at check time is §5 Q3.

Out of scope for the first customer: `shared`/public data, multi-org membership,
cross-table kinds, predicate expressions.

---

## §4 Test-plan sketch

Every pin lives where the behavior lives; existing pinned tests must not change except
where a new clause is added.

**Checker**
- `scope X(id: Int) for Agent kind Student` with `role Agent` declared → accepted.
- Unknown kind token (`kind Owner`/`kind Ghost` at this HEAD) → refused with a pinned
  `E_TYPE` diagnostic naming the closed set (exact message pinned; same shape as
  `checkScopeDecls` errors in `check/scope_test.go:116+`).
- `kind` on a legacy scope with no `for` → refused (pinned diagnostic).
- Duplicate scope for a role still refused (existing one-scope-per-role pin,
  `checkScopeDecls`), and `kind` does not create a second edge.
- Absent clause: zero diagnostics; existing `scope` tests byte-unchanged.

**Runtime / claim construction**
- A declared binding reaches `ScopeFromPrincipal`/`scopeToWire`: `Kind` and `ScopeID`
  carry the declared kind, and v1/v2 goldens (MAC included, fixed clock/key) pin the
  bytes.
- `role Agent` + `scope AgentRows(id: Int) for Agent kind Student` yields exactly the
  owner-filtered rows (`owner = ?`, belt `owner == "."+user`), NOT zero rows; a second
  agent's rows are not visible.
- `role Librarian ... kind Org` yields `org = ?` visibility.
- Absent clause on `Student`/`Teacher`/`Admin`/`System`: identical ScopeValue/claim
  bytes to HEAD; existing interpreter/ScratchDB/SQLite pins unchanged.
- Attested tier: `ScopeClaim.Canonical()`/`MAC` accepts the declared kind
  (`scope_id == kind`), refuses unknown kinds loudly, and the child verifies the same
  claim. v2 claim for a declared-kind program is byte-identical to the legacy role
  name it maps to.

**Foreigns / fail-closed invariants**
- `cmd/belay-db` and `cmd/belay-db-pg` `scopeWhere` and `interp/rowstore.go`
  `scopeVisible` unchanged for the closed set; a direct wire request with an unknown
  kind still returns zero rows / `live=false` on both children and ScratchDB (no
  oracle), and a nil/expired scope still zero rows.
- Anti-oracle: an unknown declared kind that somehow reached the wire is
  indistinguishable from "not yours".

**Regression surface**
- The 169 corpus untouched; one new fixture for the `kind` clause; compile/build/vet
  ladder per `AGENT-INDEX` gates. Compiled tier: the clause is parser/AST state, so the
  compiled tier must at least parse and ignore it (or implement it — §5 Q4).

---

## §5 Open questions — RESOLVED (owner, 2026-12-23)

1. **Token names for the first customer — RESOLVED: PAIR C.** The kind clause ships
   with **renamed tokens**: `kind owner` / `kind org` / `kind admin` (A+C paired, as
   §2's recommendation anticipated). Clean wire bump, **fail-closed on the old
   spelling, no dual-accept** — the storage §1 ruling 4 precedent. This fixes both
   `Student`-for-owner and the stale `GRAMMAR.md:4909` list in the same pass. The
   no-users window applies: no backwards-compatibility burden. `shared` joins when
   its storage-§8 scheduling arrives; it is not a fourth token today.
2. **Where the runtime reads the declared binding — RESOLVED: DERIVED FROM THE
   PROGRAM.** The interpreter reads the declared `ScopeDecl`s (the same pattern the
   storage arc used for `RowsSchemas`/`dbTableName`) — **no new checker channel, no
   second source of truth**. The parsed/checked table is not threaded separately; the
   program's own declarations are the table, so the two sources cannot disagree.
3. **Undeclared honest roles — RESOLVED: the ZERO-ROW TRAP CLOSES.** A db-reaching
   program whose role has a scope but **no kind binding and no legacy name-derived
   mapping refuses at CHECK time**. Legacy `Student`/`Teacher`/`Admin` keep their
   name-derived mapping (the absent-clause fallback is bit-identical to today, §2's
   semantics). `System` remains a ghost — handled with the `shared` scheduling
   (storage §8), not by this arc.
4. **Compiled-tier parity — RESOLVED as a DIRECTION RULING: the compiled tier MUST
   REACH PARITY WITH THE GO INTERPRETER.** That is a major future arc — a dbproto
   client in C, MAC'd v2 claims, the declare channel, the sealing via vendored
   crypto — larger than the storage arc's C work (which was zero). It gets **its own
   design pass** and is **sequenced AFTER the indexer**. For this RFC, the clause is
   AST/checker state in C until the db surface reaches C.
5. **One-scope-per-role — RESOLVED: unchanged.** M36's rule stands (§1.3); a second
   data view per role stays a separate design.
6. **`shared` and `System` — RESOLVED: later for both.** Neither enters this arc;
   both ride the shared scheduling (storage §8 ruling 3) named in Q3/Q1.

**Sequencing ruled:** the indexer-prerequisites arc (I1 the multi-table wire
extension, I2 the kind clause, I3 the honest-role refusal) → the
agent-records-indexer (the dogfood proof, the public feedback vehicle) → the
C-parity arc.

---

## §6 The multi-table wire extension (increment I1 of the indexer-prerequisites arc)

**Ruling shape:** the owner assessed the multi-table blocker as large; the storage
arc already built most of it. What remains is mostly the interpreter sending N
declares and the single-schema refusal dying. All facts below verified at HEAD
(`d6fca46` on the RFC branch; code identical to `2c13b14` — the RFC commit touched
only this note).

**Today's refusal.** `dbSchemaMeta` (`interp/dbcore.go:379-397`) builds exactly ONE
`dbproto.SchemaMeta`: it loops `prog.RowsSchemas` and refuses **two or more** schemas
with a loud `E_FOREIGN` startup failure ("the db foreign takes one declare per
child"), naming every declared schema in the house sorted order. The pinned
refusal lives in `interp/db_multischema_test.go` (`TestMultiSchemaForeignRunIsRefused`).

**The reshape.**

- **Per-schema metadata.** `dbSchemaMeta(prog, foreignName)` reshapes to
  `buildSchemaMeta(schema)` per schema: the same body (the lowered table name, the
  4-tag field vocabulary, the `Secret<String>`-only secrecy mapping) applied to each
  declared `RowsSchema`, yielding one `SchemaMeta` per table instead of one per
  program.
- **N declares on the stream.** `startDBClient` (`interp/dbcore.go:~1200-1231`)
  already sends the `OpDeclare` after the `health` handshake. It now sends **N
  `OpDeclare`s** — one per schema — in the same position. The declare op rides the
  MAC'd op stream like every other op, so N ops on the stream are fine; no new op,
  no wire version change.
- **The refusal dies.** The ≥2-schemas `E_FOREIGN` branch is deleted; multi-schema
  foreign runs become **legal**. The per-field vocabulary refusals stay per table
  (an illegal field names its table).

**The child: declare-ONCE becomes declare-PER-TABLE.** `tableSet`
(`cmd/belay-db/main.go:123-175`) is already a **map** (`secrets:
map[string][]string`); the registry is a declared-name allowlist, not a single
table. The rule reshapes, not the structure:

- The **first declare of a table registers** it (create-EMPTY, storage I5 —
  unchanged).
- A **second declare of the SAME table is refused byte-identically** to today's
  declare-ONCE refusal (`tableSet.declare` returns false on a re-registered name;
  the refusal text is unchanged).
- **Different tables are fine** — N declares of N distinct names all succeed.
- The **fields-key rule (I7) evaluates per table's secrecy set**:
  `DBEngineNeedsFieldKey` (`interp/dbcore.go`) already iterates every schema's
  `Secrecy` map; it becomes the disjunction over tables — any declared `Secret<String>`
  field anywhere still forces the key. The child-side half
  (`schemaHasSecretField`) is per-`SchemaMeta` already.

**Already built by the storage arc (verified, no work).**

- **The table selector is MAC-bound per request** — every request carries `Table`
  (`interp/dbcore.go:586-728`: `OpRow`/`OpRows`/`OpCount`/`OpRowsFor`/`OpCountFor`/
  `OpRowsSince`/the `_for` verbs all carry the table), and the attested tier's
  ScopeClaim covers the selector, so a scope token minted for one table cannot be
  replayed on another (storage I1).
- **The verbs resolve per-handle** — the gym's `dbTableFor` resolves the table per
  verb (`interp/gym.go:991-1119`), and its ambiguity refusal (two schemas matching
  a verb's selector → refuse, never a silent pick) landed at the verbs in storage
  I2/I3. With N tables declared, `Notes.scoped(p)` resolves to `Notes` unambiguously;
  an ambiguous selector still refuses loudly.
- **ScratchDB already materializes plural shapes** (storage I3) — the interpreter's
  in-memory tier needs no change for a second table.
- **Sealing composes with zero dbseal change** — the blob seal is **already
  per-table** under the same db key (`dbseal.Seal`/`Mode.StoreRow` take `table` and
  bind it into the blob AAD, `internal/dbseal/dbseal.go:330-359`), and the field
  envelopes already bind **`table.field` AAD** (`fieldAAD(table, field)`,
  `dbseal.go:511-512`). Two tables under one child = two AAD namespaces under one
  key; nothing to design here.

**The `foreignName` parameter question.** `dbSchemaMeta`'s `foreignName` today only
names the failing foreign in the refusal. After the reshape it stays exactly that:
a per-schema failure still names the one foreign child; the declare's `Table` is
the **schema's lowered name per table** (`strings.ToLower(rows.Name)`, the
identical derivation the single-schema path uses) — no renaming, no collision rule
beyond the child's existing per-table registry.

**Tests.**

- **Flip** `interp/db_multischema_test.go`: the refusal pin becomes the **positive
  multi-schema pin** — a two-schema program + a foreign db starts, both tables
  declare, the registry holds both names.
- A **two-table declare/CRUD child test**: insert/select/update across both tables
  on one child; re-declare of the same table still refused byte-identically.
- Parity (Postgres) **optional** for I1: the SQLite child proves the wire; the
  Postgres twin's parameterization already landed and rides the same declare op.

---

## §7 The increment chain (ruled sequencing)

The indexer-prerequisites arc precedes the agent-records-indexer; the C-parity arc
follows it. Three increments:

- **I1 — the multi-table wire extension.** Designed in §6. The one product-code
  increment of the arc (interp sends N declares; the child's per-table registry is
  already a map; the refusal dies; sealing composes as-is).
- **I2 — the kind clause + the rename** (A+C paired, §5 Q1): the declared
  `kind owner/org/admin` clause on the role→scope edge, carried from the program's
  `ScopeDecl`s (program-derived, §5 Q2), with the clean claim-domain bump.
  **Version-bump question:** renaming the kind token strings changes the **MAC
  inputs** (the kind tokens ride the claim's MAC; `ScopeClaim.Canonical`'s
  per-kind field rules change too). This is the **same shape as the storage arc's
  §11.3 decision** (the rename under the MAC); the **clean-bump ruling applies:
  bump the claim domain (`scope/v2` → `scope/v3`), fail-closed on the old
  spelling, no dual-accept** — the no-users window decides it.
  **Documentation drift rides I2:** the stale `docs/GRAMMAR.md:4909` kind list
  (`Admin`/`Student`/`School`, pre-rename spelling) is **NOT fixed now** — it
  changes to `owner/org/admin` in the same increment as the rename; fixing it
  separately would restate a list I2 immediately rewrites.
- **I3 — the honest-role refusal** (§5 Q3): the check-time diagnostic for a
  db-reaching program whose role has a scope but no kind binding and no legacy
  name-derived mapping. The zero-row trap closes at CHECK time; legacy
  `Student`/`Teacher`/`Admin` mappings are untouched.

**Sequencing:** I1 → I2 → I3 → **the agent-records-indexer** (the dogfood proof,
the public feedback vehicle) → **the C-parity arc** (§5 Q4: compiled tier reaches
parity with the Go interpreter — a dbproto client in C, MAC'd v2 claims, the
declare channel, the sealing via vendored crypto; its own design pass, larger than
the storage arc's zero-C-work).

`shared` and `System` ride the storage-§8 shared scheduling, outside this chain
(§5 Q6). One-scope-per-role (M36) unchanged throughout (§5 Q5).

---

*End of RFC — resolved. Written at `2c13b14`, resolved on the RFC branch at
`d6fca46` + this note; no product code, no wire change yet. First build increment:
I1 (§6), then I2 (the clause + the rename + the claim-domain bump), then I3 (the
check-time refusal).*
