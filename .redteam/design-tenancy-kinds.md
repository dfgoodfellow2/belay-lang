# Design — tenancy kinds: agnostic or extensible (RFC)

> **STATUS: RESOLVED (owner, 2026-12-23) — the indexer-prerequisites arc; increments below. BUILT: I1+I2+I3 landed (`e5abc42` / `bb05ee8` / `a0fa670` on `design/tenancy-kind-agnosticism`, each green) — the zero-row trap closes at check; next: the agent-records-indexer.**
> Written at `2c13b14dd53dafa42b3988e212073bf24114aa6d` (clean), 2026-12-23. Read-only
> recon: no product code changed; this pass writes only this file. First customer:
> **agent-records-indexer** (a separate repo; ingests a document corpus into Belay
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

First customer: **agent-records-indexer**, a separate repo that ingests a document
corpus into Belay app-owned tables. It needs the owner predicate on **honestly named**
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

The indexer is a separate repo that ingests a document corpus into Belay app-owned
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

---

## §8 The build plan (the indexer-prerequisites arc)

> **BUILD-PLANNED (agent:implementation-specialist, 2026-12-23) at `eb0bdfb`.**
> §8 is the build plan the flash lanes execute. It follows the storage arc's §7
> standard: file-level work lists verified at HEAD, the version-bump decision
> pinned, per-increment gates/commits/risk registers, the dependency spine, and
> sizing by **pin surfaces** (not LOC) — the storage §7.9 lesson, stated once
> here and applied throughout: *every increment ran 3–6× the LOC estimate
> because the pins are the budget.*
>
> **Agnosticism note (the anti-lesson, held).** The three mechanisms below are
> consumer-agnostic by construction: the `kind` clause, the program-derived
> binding, and the honest-role refusal hold for any adopter that needs the three
> fixed predicates (`owner`/`org`/`admin`) over honestly-named roles. The
> agent-records-indexer appears only as the *witness* (§3) — one adopter's
> numbers, never a load-bearing assumption. The acceptance test is the vault
> brief's: the design is agnostic iff a structurally different second consumer
> (different table count, shapes, tenancy mix) is served with zero wire changes.
> Nothing here names the owner's setup; the demo school vocabulary
> (Student/Teacher roles, seeded rows) stays shipped demo *content*, and the
> legacy name-derived role mapping is a compatibility shim whose end-date logic
> is exactly I3's check-time refusal.

### 8.0 Dependency spine, parallelism, pause points

- **Strict order: I1 → I2 → I3.** I1 is the runtime foundation (multi-table
  wire); I2 is the language/claim surface (kind clause + rename) — it does not
  *code-depend* on I1 but is sequenced after so the I1 wire review stays
  focused (the storage arc's "one review season" reasoning); I3 **does** depend
  on I2 (the `roleKind` map + program-derived binding must exist before the
  "no kind" refusal can fire).
- **Parallelism within an increment:** file-level lanes are safe (single repo,
  no concurrent *commits* — discipline §parallel-file-etiquette). I2's rename
  is **atomic** — one increment, one commit: claim + wire + interp + both
  children + the golden re-pin sweep land together (the storage I1 lesson; a
  half-landed rename leaves a child verifying `owner` against a `Student`
  token).
- **Pause points:** after I1 (a green, releasable multi-table wire — the first
  customer's table set is expressible), after I2 (the kind clause + rename),
  after I3 (the honest-role refusal closes the zero-row trap). Each increment
  is independently green; never pause mid-increment.
- **Resume prompt per increment:** "verify `git log --oneline -1` is
  `<increment commit>`; land `<next>`." Each increment's report names the next
  increment's first file and its gate.
- **The dogfood gates the arc's end:** the agent-records-indexer launches after
  I3 — it needs multi-table (I1) + honest roles (I2) + the refusal so an
  unmapped role refuses loudly rather than silently zero-rowing (I3). The
  C-parity arc follows, after the indexer.

### 8.1 I1 — the multi-table wire

The one product-code increment of the arc: the interpreter sends N declares and
the single-schema refusal dies. No wire/claim change — `OpDeclare` + `SchemaMeta`
are already per-table (`internal/dbproto`), and the child's `tableSet` is already
a map keyed by table name (`cmd/belay-db/main.go:133-175`,
`cmd/belay-db-pg/main.go:312-359`) with declare-ONCE = re-declaration refused
byte-identically. The whole increment is interpreter-side.

**Files (exact, verified at `eb0bdfb`):**

- `interp/dbcore.go` —
  - `dbSchemaMeta` (383–436) reshapes into `buildSchemaMeta(schema *construct.RowsSchema,
    foreignName string)` (the existing body applied to one schema) plus a new
    `dbSchemaMetas(prog *Program, foreignName string) ([]*dbproto.SchemaMeta,
    *belayerr.Err)` that loops `prog.RowsSchemas` in sorted name order and
    returns N metas. The ≥2-schemas `E_FOREIGN` branch (387–397) dies.
  - `SetDBForeign` (291–325): call `dbSchemaMetas`, pass the slice to
    `startDBClient`, and build the **per-table** read-back map (the `for name,
    rs := range g.prog.RowsSchemas { ...; break }` single-schema pick at
    312–319 loses the `break` and keys by lowered table name).
  - `dbForeignStore` (492–507): `schema string` / `secrets map[string]bool` →
    `schemas map[string]secrecySet` (lowered table name → name + Secrecy set);
    `decodeRow`/`decodeRows` (514–534) take the table; `wrapSecretReadback`
    (542–554) is unchanged (it already takes `schema`+`secrets` params — the
    caller now resolves them per table).
  - `startDBClient` (995–1234): signature `schema *dbproto.SchemaMeta` →
    `schemas []*dbproto.SchemaMeta`; the declare send (1224–1232) loops N;
    the `decl.Plain && schemaHasSecretField(schema) && seal.Key == ""` backstop
    (1059) becomes `decl.Plain && anySchemaHasSecretField(schemas) && seal.Key
    == ""` (the disjunction over tables).
- `interp/db_multischema_test.go` — **flip** `TestMultiSchemaForeignRunIsRefused`
  into `TestMultiSchemaForeignRunDeclaresBoth`: a two-schema program + a mapped
  foreign starts, both tables declare, the registry holds both names. Add
  `TestMultiSchemaRedeclareRefused` (a second declare of the SAME table is
  refused byte-identically — `dbproto.ErrorRedeclaredTable`).
- `interp/dbcore_test.go` — a two-table declare/CRUD round-trip (insert/select/
  update across both tables on one child).
- `cmd/belay-db/main_test.go` + `cmd/belay-db-pg/main_test.go` — a two-table
  declare/CRUD + re-declare-refusal test (the child-side face).
- `cmd/belay-db-pg/parity_test.go` — a two-table parity cell (drive both
  children through two declares + the CRUD sequence, assert byte-identical
  responses). **Recommended, cheap** (shared `dbproto`, ~20 lines); the wire is
  proven by the SQLite child, the cell pins the shared declare path.
- `docs/agent/blocks/db.md` — the "one declare per child" fact (and the
  "multi-table wire surface is a future extension" note) flips to N declares.

**Gates:** `go build ./...`; `go test -count=1 -timeout 30m ./...` (full suite —
`interp/` and both children are shared surface); `go vet ./...`;
`go run ./cmd/belay test` (169/169 — no verdict change; I1 is a re-pin not a
re-verdict, and it adds no fixture).

**Commit:** `db: the multi-table wire lands — N declares per child, per-table read-back secrecy, the single-schema refusal dies`

**Risk register:** (a) a half-landed per-table read-back — a `Secret<String>`
field on table B echoed plaintext on table A (the `schema`/`secrets` pick is
single-schema today and must become per-table) — caught by a new two-table
Secret read-back test (declare `Notes{title: Secret<String>}` + `Salaries{
amount: Int}`, insert a Secret into Notes, read back Salaries, assert no-echo,
then read back Notes and assert the wrap fires); (b) declare ordering — a CRUD
op on table B before its declare — caught by the existing child
undeclared-table refusal plus the two-table test; (c) the `plain`+secret
backstop fires per-schema instead of disjunction — caught by a two-schema test
where only one schema is secret-bearing under `plain` (must still demand the
key).

### 8.2 I2 — the kind clause + the rename (A+C paired, rulings Q1/Q2)

**The version-bump decision (pinned): claim domain `scope/v2` → `scope/v3`,
wire `Scope.Version` 2 → 3 in lockstep.** The kind-token rename
(`Admin`→`admin`, `Student`→`owner`, `Org`→`org`) changes the canonical
`kind`/`scope_id` *values* and the per-kind required-field rules in
`ScopeClaim.Canonical`, so every MAC changes. Storage §11.3's ruling applies
verbatim: an explicit, nameable version is what makes the fail-closed ruling
enforceable — children refuse `scope/v2` claims; "the MAC field list IS the
version" is implicit and uncheckable, refused. No dual-accept. The wire
lockstep: v1=plain local, v2=MAC'd `scope/v2` (dies), v3=MAC'd `scope/v3`; the
children's `sc.Version >= 2` gates (`cmd/belay-db/main.go:659`,
`cmd/belay-db-pg/main.go:818`) and the `verifyScope`/`scopeWhere` liveness
gates already treat ≥2 uniformly, so the only literal version constant to move
is `scopeToWire`'s `Version: 2` (`interp/dbcore.go:897`) → 3. The child refuses
a `scope/v2` claim two ways — the rebuilt claim's kind token fails `Canonical`'s
new switch ("unknown kind `Student`"), and the MAC fails over the bumped domain.

**Files (exact, verified at `eb0bdfb`):**

- `syntax/ast.go:186–190` — `ScopeDecl` gains `Kind string` (the declared kind
  token, `""` when absent).
- `syntax/parse.go:745–772` — `parseScope` accepts the optional `kind TOKEN`
  after `for ROLE` (and positionally on a no-`for` scope; the checker refuses
  that).
- `construct/scope.go:23–32` — `ScopeInfo` gains `Kind string`; `collectScopes`
  (46–50) carries `Kind: x.Kind`. Add `buildRoleKind(scopes map[string]
  *ScopeInfo) map[string]string` (the `buildRoleScope` twin at 168–185),
  exposed as `BuildRoleKind`.
- `construct/program.go:233` / `construct/load.go:60` — the `Scopes` map
  already carries `ScopeInfo`; no structural change beyond the `Kind` field.
- `check/aliases.go:94–96` — delegate `buildRoleKind` to construct.
- `check/check.go:253` + the checker fields at 468–469 — add `roleKind
  map[string]string` built from `buildRoleKind(scopes)`.
- `check/scope.go:217–258` — `checkScopeDecls` validates the kind token against
  the closed set `{owner, org, admin}`; a non-member is `E_TYPE` naming the set
  (same shape as the existing `"scope ..."` errors); `kind` on a legacy
  no-`for` scope is `E_TYPE` (no role edge to bind). Add the closed-set
  constant beside `knownDBEngines`.
- `fmt/fmt.go:238–244` — `formatScope` emits ` kind <token>` when `Kind != ""`.
- `interp/program.go:57–68` — `Program` gains `RoleKinds map[string]string`
  (role → declared kind); `LoadProgram` (148–165) lowers `cp.Scopes` into it
  (the storage arc's `RowsSchemas` pattern).
- `interp/gym.go:346–358` — `scopeNameForRole` **dies**; `scopeFromPrincipal`
  (460–475) reads the declared kind via `g.roleKind(p.Role)` with a
  `legacyRoleKind` fallback (`Student`→`owner`, `Teacher`→`org`, `Admin`→
  `admin`, else `""`). `System` is no longer returned as a token — it was never
  in `Canonical`'s closed set, so a `System` role already answered zero rows;
  `System`→`""` is behavior-preserving (see §8.5 flag).
- `interp/rowstore.go:131–146` — `scopeVisible` switches `admin`/`owner`/`org`.
- `interp/dbcore.go:867–907` — `scopeToWire` `Version: 2` → `3` (897);
  `ScopeID: sv.Scope` stays (now the kind token).
- `authcore/claim.go:71` — `ScopeDomain = "scope/v2"` → `"scope/v3"`;
  `Canonical` switch (158–172) → `case "admin", "owner", "org"` with `owner`→
  requires non-empty owner, `org`→ requires non-empty org; the header comment
  (15–24) updates.
- `internal/dbproto/dbproto.go:94–104` + the `Scope` comment — the v3 narrative.
- `cmd/belay-db/main.go:765–785` + `cmd/belay-db-pg/main.go:942–961` —
  `scopeWhere` switches `admin`/`owner`/`org`; the `verifyScope` prose
  ("v2 claim", `main.go:648–649, 662–663`, the pg twin) → "MAC'd claim".
- `cmd/belay/datatier.go:272` — the stale "scope/v1 MAC verified" banner → v3.

**Pin surfaces (THE budget — the storage §7.9 lesson):**

- `authcore/claim_test.go` — the `scope/v2` golden (line 79 `kind:7:Student…`)
  → `scope/v3` + `kind:5:owner`; the `scope/v1`-refusal test (227–233) →
  `scope/v2`-refusal; the field-order test (191+); **add** a dual-accept case
  (a `Student`-spelled claim fails `Canonical`/`VerifyScopeMAC`).
- `interp` — `scratchdb_test.go` (44, 155), `scope_test.go`, `dbcore_test.go`
  (189), `aggregate_test.go` (indirect via `scopeFromPrincipal`): the
  `ScopeValue{Scope:"Student"}` literals → `"owner"` (etc.). `identity_test.go`
  (banner `Org(sch1)` at 112) and `m37_test.go` (`evidenceScope` `Org(sch1)`)
  are **scope names, not kind tokens** — VERIFY, expected unchanged.
- `cmd/belay-db/main_test.go` (637, 979: `Kind:"Student"`→`"owner"`,
  `Version:2`→`3`), `cmd/belay-db-pg/main_test.go` (467, 583, 591),
  `cmd/belay-db-pg/parity_test.go` (743).
- `syntax/parse_test.go` (50, 54, 1033, 1037) + `check/scope_test.go` (new kind
  clause tests: accepted; unknown token refused; `kind` on no-`for` refused).
- `fmt/fmt_test.go` — a format→parse→format round-trip pin for the `kind`
  clause.
- **Corpus:** no re-pin expected — the rename is behavior-preserving at the
  corpus level (rows still render `owner`/`org`, unchanged since the storage
  arc's `school`→`org` rename; the kind token is internal to predicate
  selection and never appears in a program-visible value). **New fixtures:**
  `kind_clause_ok.belay` (a `kind owner`/`kind org`/`kind admin` declaration,
  check-green) and `kind_unknown_token.belay` (an unknown kind token → `E_TYPE`
  refusal). Count 169 → 171; `README.md` + `docs/agent/blocks/gates.md` +
  `sitegen/skill.go` update in the same commit (all three are pinned by
  `cmd/belay/corpus_count_pin_test.go`).
- **Docs:** `docs/GRAMMAR.md` — the kind list at 4909 **and the surrounding
  stale claim section** (see the §8.5 flag: 4896–4922, 4967, 4994, 5039, 5112
  still document `scope/v1` + `school` + `Student/Admin/School`); the
  scope-decl examples (3345, 3357, 3511–3513, 5209) gain the `kind` clause.
  `docs/agent/blocks/db.md` + `docs/agent/blocks/checker.md` — the scope-belt
  kind tokens.

**Gates:** full suite (`authcore/`, `check/`, `interp/`, both children are
shared surface); `go run ./cmd/belay test` (171/171 after the count update);
diagnostics-then-refs regen is **not** required (no new E-code — `E_TYPE`
only).

**Commit:** `check: the kind clause and the owner/org/admin rename — declared kind on the role→scope edge, claim domain scope/v3, program-derived binding`

**Risk register:** (a) a half-landed rename (a child verifying `owner` against
a `Student` token, or a claim golden left on `scope/v2`) — caught by the
`authcore/claim_test.go` goldens + the two child `scopeWhere` pins + the
atomic-increment rule; (b) dual-accept (a child still accepting `Student`) —
caught by the new claim_test.go case asserting a `Student`-spelled claim fails
`Canonical`/`VerifyScopeMAC`; (c) the legacy fallback drops `System` silently —
caught by an explicit note + the `scopeFromPrincipal` unit (System→"" zero rows,
unchanged); (d) the formatter drops the `kind` clause — caught by the fmt
round-trip pin.

**The C-tier parity cell (ruling Q4).** The `kind` clause is AST/checker state;
the C backend skips `ScopeDecl` (`backend/channels.go:169`) and speaks no
dbproto, so the compiled tier has no kind token and no scoped db ops. **Zero C
work in I2.** The parity cell — the compiled tier's db surface (a C dbproto
client, MAC'd claims, the declare channel, the sealing via vendored crypto) — is
the C-parity arc, sequenced **after the indexer**. Recorded here, not closed.

### 8.3 I3 — the honest-role refusal (ruling Q3)

**The diagnostic design (pinned): `E_TYPE` via `belayerr.IdentityType`** — the
same family as `checkScopeDecls`'s existing scope-defect refusals, so no new
E-code and no diagnostics/refs regen. Message shape: `` scope `X` is for role
`R`, which has no kind binding and no legacy mapping; a db scope over this role
would answer zero rows `` with hints naming the repair (`` declare the kind:
scope X(id: Int) for R kind owner|org|admin ``) and the legacy exemption
(`` legacy roles Student/Teacher/Admin keep their name-derived mapping ``).

**Files (exact, verified at `eb0bdfb`):**

- `check/scope.go` — the refusal fires at the **db-scope derivation point** (the
  place a `Principal<R>` resolves to a `DbScope`: `scopeForRoles` 1061–1080 /
  `scopeKeyForRoles` 605–618 / the db-head dispatch), which is the only point
  "db-reaching" is knowable: role R has a scope, `c.roleKind[R] == ""`, and
  `!legacyRoleKind(R)` → `E_TYPE`. A `legacyRoleKind` helper (`Student`/
  `Teacher`/`Admin`) lives beside it. `checkScopeDecls` already refuses
  `kind`-on-no-`for` (I2) and one-scope-per-role (unchanged).
- `check/scope_test.go` — `role Agent` + `scope AgentRows(id: Int) for Agent` +
  a db-reaching fn → `E_TYPE`; `role Student` + `scope S(id: Int) for Student`
  (no `kind`) → accepted (the legacy exemption).
- `testdata/redteam/kind_unbound_role.belay` — a new corpus fixture (honest
  role, scope, no `kind`, reaches a db scope → check refusal). Count 171 → 172;
  the three-surface count pin updates in the same commit.
- `docs/agent/blocks/checker.md` + `docs/GRAMMAR.md` (the kind-clause section) —
  the new refusal.

**Gates:** full suite (`check/` is shared surface); `go run ./cmd/belay test`
(172/172).

**Commit:** `check: the honest-role refusal — a db-reaching role with a scope but no kind binding refuses at check time`

**Risk register:** (a) the refusal over-fires (a legacy role or a declared kind
wrongly refused) — caught by the legacy-acceptance test + the I2
`kind_clause_ok` fixture staying green; (b) the refusal under-fires (an honest
role with no `kind` slips through to zero rows) — caught by the
`kind_unbound_role` fixture; (c) the "db-reaching" gate is too narrow (a role's
scope reached indirectly — through a helper fn, not the direct verb) — caught by
a fixture that reaches the db through a call chain.

### 8.4 Definition of done (the arc)

- I1+I2+I3 landed on the design branch, each green: build, full suite (30m),
  vet, corpus (172/172), sitegen.
- The multi-table wire: N declares per child, per-table read-back secrecy, the
  single-schema refusal dead; the two-table child test + parity cell green.
- The kind clause: `scope X(...) for R kind owner|org|admin` parses, checks,
  formats, and reaches the wire; the claim domain is `scope/v3` with wire
  `Version` 3 in lockstep; `scope/v2` claims fail closed.
- Program-derived binding: `scopeNameForRole`'s switch is dead; the interpreter
  reads the declared `ScopeDecl`s (`RoleKinds`), with the legacy fallback as the
  compatibility shim.
- The honest-role refusal: a db-reaching role with a scope, no `kind`, and no
  legacy mapping refuses `E_TYPE` at check; legacy `Student`/`Teacher`/`Admin`
  keep name-derived mapping.
- The corpus re-pinned + recounted (169 → 172) in `README.md` +
  `docs/agent/blocks/gates.md` + `sitegen/skill.go` (the three pinned surfaces).
- `db.md`, `checker.md`, `GRAMMAR.md` (kind clause + the claim section) updated
  in the increments that touched them.
- The C-parity cell is **recorded** (kind clause is AST-only in C; the C
  db-parity arc is sequenced after the indexer).

### 8.5 Sizing (calibrated against the storage arc's honest actuals)

| increment | LOC band | lanes | step budget | the pin surfaces that ARE the budget |
|---|---|---|---|---|
| I1 | 250–450 | 1 | 60–110 | flip `db_multischema_test.go`; two-table declare/CRUD + re-declare tests (interp + both children); the parity cell; `db.md` |
| I2 | 600–900 | 3–4 | 250–400 | `claim_test.go` goldens (scope/v3); 2 child `scopeWhere` + parity + datatier pins; the `ScopeValue` re-pins across interp tests; 2 new corpus fixtures + three-surface count pin; the GRAMMAR claim section (incl. the pre-existing `scope/v1` drift); the fmt round-trip |
| I3 | 150–300 | 1 | 50–90 | `check/scope_test.go` acceptance + refusal; 1 new fixture + count pin; `checker.md` + GRAMMAR |

Total ~1,000–1,650 LOC, ~5–6 lane-increments. I2 is the arc's mass — the atomic
rename fanned across claim/wire/interp/both-children plus the golden re-pin
sweep — mirroring storage I1's 4-lane/700-step actual but smaller (no C
attribute rename, no org *column* rename: only the kind *token*, which is
internal to predicate selection and never program-visible, so the corpus
re-pin sweep the storage org-rename needed is **not** expected here).

**The `System` flag (for the owner, non-blocking).** Today `scopeNameForRole`
returns `"System"` for a `System` role (`gym.go:354–355`), a token that was
never in `Canonical`'s closed set — so `System` always answered zero rows. I2
deletes the function; this plan's `legacyRoleKind` maps `Student`/`Teacher`/
`Admin` and leaves `System`→`""`, which is behavior-preserving. If the owner
wants `System` to keep a distinct ghost token for the `shared` scheduling work
(storage §8 ruling 3, sequenced later), that is a one-line decision in I2 —
flagged, not silently decided.
