# Design — the concurrency arc: per-request concurrency and the language

> **STATUS: DESIGN — INVESTIGATION → DESIGN note; ARC UNSCHEDULED.**
> This note is the philosophy proof and the mutable-surface census for the
> concurrency arc. It **composes with**:
> - `.redteam/design-storage-generalization.md` — the honest-limits and
>   designed-futures style (§9/§11), the startup-immutable/runtime-mutable
>   axis, and the "pins are the budget" calibration (§7.9).
> - `.redteam/design-tenancy-kinds.md` — the kind clause, the program-derived
>   role→kind binding, and the per-request authority posture.
> - the **CONCURRENCY-ARC DESIGN INPUTS** finding (vault `agent-findings.md`,
>   2026-12-23) — the seven inputs this note is written against.
>
> Nothing in this file is scheduled to build. It is the record the lead
> reviews with the owner before a build plan finalizes. Written at `6f80681`
> (the indexer-prerequisites arc is built; I2 `bb05ee8` and I3 `a0fa670` are
> in HEAD); product code unchanged by this pass.
>
> **UPDATED 2026-12-23 at `d621bc4`** (the concurrency philosophy doc landed):
> the prior-context sweep digest added (§0.5), the owner's five rulings
> recorded (§0; folded into §3.3, §4.3, §5.2, §5.3, §6, §8), and the
> writer-pool-ready child-set shape designed (§5.5) with its increment
> distribution (§7). Product code still unchanged by this pass.

---

## §0 The owner's demands + rulings to date

Five demands were handed to this pass. Each must be PROVEN or honestly
flagged; no claim here is asserted without a checkable test/pin naming what
demonstrates it.

1. **The philosophy proof** — is per-request concurrency *within* the
   language's philosophy? State the philosophy from the records and prove
   per-request concurrency fits. (§1)
2. **The immutability question** — does a guarded session store break the
   idiom ("a guard on a function containing a mutable table")? Resolve the
   distinction between language-level immutability and host infrastructure,
   and choose (a) host-guarded store vs (b) sessions-in-the-db on *philosophy
   fit*. (§3)
3. **The program-identity property — THE load-bearing proof.** Prove the
   NEGATIVE: the same corpus program behaves identically under serial and
   concurrent serving. Enumerate what would break it, prove each absent or
   bounded, and design the pin. (§4)
4. **Full concurrency scope (ruled)** — ScratchDB, the runloop, packs, and the
   secrets unlock. (§5)
5. **The knobs ruling (Q5)** — zero language surface confirmed; design the
   optional host flag and its Belay-honest default. (§6)

**Rulings to date that this note inherits (from the records):**

- **The philosophy** (RULES.md's nine rules, and the executed history's
  invariants): *the step nobody wrote is the bug; fail closed; one idiom (no
  second competing mechanism for the same job); the review unit is the
  signature; defaults never expose; provenance over assertion.*
- **Sequencing (already ruled):** the concurrency arc's design conversation
  happens AFTER the tenancy surface stabilizes and after the records-indexer
  exists — the indexer is its first honest workload. (Input 6.)
- **The per-request authority posture (input 1):** declared kinds make
  authority PER-REQUEST data — N requests carry N principals with N declared
  kinds; scope/identity is per-request immutable state, never shared mutable
  state.
- **The axis the tenancy work made explicit (input 5, and the db block's
  CONCURRENCY POSTURE section):** every structure is IMMUTABLE-PER-REQUEST or
  SHARED-MUTABLE, never in between.
- **The calibration (storage §7.9):** the pins, not the code, are the budget.
  This note sizes the increment chain in *pin surfaces touched*, not LOC.

### The owner's five rulings (2026-12-23)

The §8 open questions were put to the owner and ruled this session. Each
ruling is recorded here and folded into the section it owns.

1. **RNG/clock = ADMISSION-ORDER-SEEDED** (resolves §8.1; §4.3 carries it).
   Each request's `random`/`clock` stream derives deterministically from its
   **admission sequence number** — seeded per request from (gym seed,
   admission seq). Values are admission-order-dependent, **never
   goroutine-lottery-dependent**: two serves of the same request sequence in
   the same admission order produce identical observations, however the OS
   interleaves the goroutines. The serialized-shared-`rng` alternative is dead.
2. **`--max-in-flight` DEFAULT 64** (resolves §8.2; §6 carries it). The
   Belay-honest default is the named constant `serveMaxInFlight = 64`;
   `--max-in-flight 0` is the deployment's **explicit unbounded** opt-out —
   an explicit choice, never a default.
3. **Sessions = ONE RWMutex** (resolves §8.3; §3.3 carries it). The §3(a)
   ruling is confirmed at one mutex, unsharded — the honest lesson is the
   point; sharding is declined until a measured workload demands it.
4. **The single-writer ceiling: DESIGN THE WRITER-POOL-READY SHAPE NOW**
   (resolves §8.4; §5.5 is the shape, §7 its distribution). The pool is NOT
   implemented; the shape must make it an easy extension, not a rework. The
   owner's stated reason is the I2 lesson: missed shaping costs later.
5. **The db + live-loop refusal STANDS** (resolves §8.5; §5.2 carries it).
   Confirmed not silently re-opened: a mapped database and a live runloop
   remain mutually refused under concurrency — a second db client on the same
   file is *more* wrong concurrently, not less.

---

## §0.5 Prior concurrency context — the sweep digest

The owner: "it has come up many times already." This is the sweep. Surfaces
grep'd (2026-12-23, at `d621bc4`): the vault (`agent-findings.md`,
`projects/belay/{research,passes,launch}`, `personal/projects/belay/`) and
`.redteam/*.md`. Every prior concurrency statement that carries a decision,
a named limit, or a deferred design is digested below with its source and its
standing. The design must be consistent with every STILL-BINDING row; the
superseded rows are kept so nobody re-asserts what was replaced.

### Still binding — the design must be consistent with these

1. **The pack-menu Postgres-pool rider (owner, 2026-12-20).**
   `.redteam/design-sqlite-postgres-spec.md` §"the future arc this chain does
   not include" + the §4.3 ruling: the v1 pool is sized for the **serialized
   serve** (low single digits — resilience, not throughput); **pool behavior
   under a concurrent serve joins the unstarted concurrency arc**. The same
   rider is the db block's own line (`docs/agent/blocks/db.md`:18): the
   bounded `pgxpool` (MaxConns 4) is sized for *reconnection resilience under
   the serialized v1 serve, not concurrency*. **Standing: the rider matures
   HERE** — §5.5 is its answer's shape, and the Postgres pool re-sizing rides
   the future pool increment (§7 I8).
2. **The CONCURRENCY-ARC DESIGN INPUTS finding (2026-12-23, the owner's
   seven inputs).** `agent-findings.md`:419 — per-request authority (declared
   kinds make scope/identity PER-REQUEST IMMUTABLE state), the multi-table
   wire makes the child's state shared (table registry, seal keyring, secrecy
   sets read concurrently), sealing under concurrency (era rotation in
   flight, post-I6), the org-predicate shared index (the indexer's first
   stress), the IMMUTABLE-PER-REQUEST vs SHARED-MUTABLE axis as the inherited
   design rule, the sequencing (design AFTER the tenancy surface stabilizes
   and the indexer exists), and the concurrency-preparing shapes already
   landed (startup declares, read-mostly registries, pure per-request
   resolution, load-immutable `RoleKinds`). **Standing: this note is written
   against them (§0); §5.5 must not violate the axis.**
3. **The db block's CONCURRENCY POSTURE (the prereq arc's I2 owner
   addition).** `docs/agent/blocks/db.md` §Concurrency posture —
   startup-immutable (declares, kind table, seal keyring, materialized
   shapes) vs runtime-mutable (exactly three things: table row data, session
   state, ScratchDB in-memory rows); per-request `dbTableFor` resolution is
   pure. "This section is the contract the future concurrency arc audits
   against." **Standing: the census (§2) is that audit; it re-derives the
   three-item mutable set and it holds.**
4. **The runloop's stream-ownership ruling (IT-5, ratified 2026-12-02).**
   `it5-runloop-design.md` (the repo note; the vault research copy): *the
   language never sees a concurrent writer* — single writer per partition,
   fan-in is deployment plumbing; the trace records the resolved pick order;
   every nondeterminism source must be traced or replay breaks. **Standing:
   §5.2 preserves it — admission order IS the trace order; the concurrency
   arc must not add an untraced choice.**
5. **The trace-pin purity rule (ratified 2026-12-03, the five pitfalls).**
   `agent-findings.md`:349 — a pinned replay is only reproducible if the loop
   folds over the trace ALONE; loops with external state are not
   pin-eligible. **Standing: under concurrency the same rule names the
   boundary — the concurrent harness (§4.4) replays request sequences, not
   wall-clock schedules.**
6. **The serialized run's session re-validation (P6-B1).**
   `.redteam/pass6-a-consolidated.md` (Q6 verification) +
   `.redteam/rule-compliance-2026-11-30-r4.md`:27 — after the lock narrowed,
   "the serialized run re-validates the session (no stale-identity run)".
   **Standing: the §2.1 narrowing (the guard moves to the cookie/session map
   + the login budget) must preserve re-validate-under-the-lock semantics —
   a session resolved once and reused across a concurrent window is a
   stale-identity regression, and the rule-compliance S1 verdict that named
   it is still on the record.**
7. **The C-tier concurrency deferrals (the C-parity chain's honest
   exclusions).** `.redteam/c1-identity-design.md` (channels `chan/Chan*` and
   tasks `task/Spawn*`: "Not on the C-tier chain — a future concurrency
   design"; the differential table: channels refused, tasks refused — no
   deterministic C substrate); `.redteam/c2-memory-design.md` (threads /
   atomic counts: "a concurrency-arc decision, not a memory-mechanism one";
   RC is single-threaded and says so); `.redteam/c3-serve-design.md` (real
   threads named and deferred — the compiled scheduler is a runloop, not a
   thread pool); `.redteam/c1-audit.md` (the compiled tier single-threaded by
   construction; `bel_rt_serve_run` single-threaded and serialized — no
   shared-state race exists to audit *until* threads land, then they own a
   new threat model); `.redteam/design-c-parity-arc.md` §scope ("**No
   concurrent serve**" — the compiled listener is serialized
   one-connection-at-a-time; adding threads to the C tier would be a
   divergence, not parity). **Standing: the interpreter-tier concurrency this
   note designs must NOT widen the parity contract — the C tier stays
   serialized until its own concurrency arc, and the parity harness gains no
   concurrently-served compiled cell the compiled side cannot honestly
   assert.**
8. **The single-writer-per-partition invariant (the Apsis spine, 2026-12-01
   correction).** `.redteam/apsis-dogfood-spine-design.md`:
   single-writer-by-design-forever was refused; the invariant pins PER
   PARTITION; N classrooms = N deployment processes; multi-writer intake is
   deployment fan-in. **Standing: the same shape governs the pool — the
   parent may hold N children, but each child's wire keeps its own
   serialization (§5.5(f)).**
9. **The sequencing (ruled twice).** `agent-findings.md`:419 input 6 and
   :412/:420 ("the concurrency arc (the indexer is its first customer)"; the
   storage arc's unscheduled follow-ups): the design conversation happens
   after the tenancy surface stabilizes and the records-indexer exists.
   **Standing: satisfied this session — the prereq arc landed (`6f80681`),
   the tenancy surface is stable, this note exists; the BUILD remains
   sequenced behind the indexer.**
10. **The I2 shaping lesson.** `agent-findings.md`:412 (the storage arc's
    discoveries: shaping retrofitted mid-arc ran every increment 3–6× its
    estimate) — the basis of the owner's ruling 4. **Standing: this is why
    §5.5 designs the pool-ready shape now instead of retrofitting it at the
    pool increment.**

### Superseded

- **The single-schema foreign-surface limit** (`agent-findings.md`:414, the
  indexer's day-one startup `E_FOREIGN` refusal on a second declared rows
  schema): superseded by the multi-table wire (prereq I1 `e5abc42`) — N
  declares per child land, and that wire surface is exactly what §5.5 builds
  the child-set on.
- **The serialized-executor DoS stall (P6-005)**
  (`findings-security-seaglass-pass6.md` — the 14.21 s measured stall;
  `findings-security-iceman-pass6.md`; `pass6-a-consolidated.md` P6-005:
  `rt.mu` across body-read + exec + write): superseded by the P6-B1
  lock-scope fix (the write happens after `rt.mu` releases; 0.001 s
  re-measured ×4) — what remains is the documented serialized-executor
  trade-off, which THIS arc lifts.
- **"The deterministic replay depends on the shared-runtime lock"**
  (`design-sqlite-postgres-spec.md`:368, the true-concurrency rider's
  description of the then-present): superseded by this note — determinism is
  re-derived from the admission order (§4.4, the PIP pin), not from the lock;
  cited so nobody re-asserts the lock as the determinism source.

### Informational (context, not binding)

- **The beam review's crack**
  (`findings-beam-agent-review-2026-11-28.md`:235): "the current execution
  model assumes bounded, short-lived programs; a production backend is a
  persistent service with concurrent requests, resource exhaustion,
  cancellation, timeouts" — the original motivating crack this arc answers.
- **The differential exclusions** (`design-c-parity-audit.md` §(b): the
  stale `TestScratchDBParity` skip text; six unreferenced fixtures) and the
  parity harness's honest-limit gap list (§(a): db, runloops,
  channels/tasks, packs, auth-core not covered by `parity_test`):
  C-parity-chain coverage hygiene, not concurrency decisions — but the
  concurrent harness (§4.4) inherits the same fixtures the differential
  drives, so the exclusions do not silently bound the concurrent pin either.
- **The pass-6 timing-channel review question** (vault
  `passes/pass6-prep.md`:122: "can the single mutex be used as a covert
  timing channel — serialized requests make timing comparisons cleaner, not
  noisier?"): with the serialization lifted, comparisons get noisier; the
  owner's admission-order ruling (§4.3) completes the honest answer — the
  observable `random`/`clock` stream is a function of admission order, not of
  wall-clock interleaving.
- **The `--fs-real` no-trace / S1 lineage** (`rule-compliance.md`:150,
  `rule-compliance-2026-11-30-r4.md`:27): configuration intent must leave a
  trace — the concurrent serve's flag follows it (§6: a named, documented
  constant, never a silent bound).
- **The host-ops lessons** (`agent-findings.md`:150 vault-backup
  serialization; :156 the seven-tab RAM crash → waves of 2–3; :159 the
  mid-measurement HEAD move → snapshots record HEAD): process rules for
  parallel lanes; the §7 chain obeys them (parallel file-level work within an
  increment, each LANDS alone, never concurrent commits).
- **The indexer's workload shape**
  (`personal/projects/belay/multi-table-wire-first-customer-brief.md`:36):
  ~3–5 record kinds, single writer (batch rebuild), org-scoped shared index
  plus owner-scoped records — one consumer's numbers; §5.5 does not design to
  them (no "exactly 2 children", no writer count baked into the wire).
- **The onboarding record** (`.redteam/onboarding-2026-12-19.md`: `belay pin
  --update` is the only writer of the derived pins): the pin-update path the
  concurrent harness's sidecars must respect — regeneration is mechanical,
  never hand-edited.

---

## §1 The philosophy proof — per-request concurrency IS the philosophy

### 1.1 The philosophy, stated from the records

The language's philosophy is a small set of load-bearing invariants, each
with a record in the executed history:

1. **The step nobody wrote is the bug.** A defect is not "the code that is
   wrong" but "the path that was never written, checked, or pinned." Concurrency
   is therefore not an *optimization* to be added; it is a *gap* to be closed
   against a specification — the program-identity property (§4) is that
   specification.
2. **Fail closed.** A structure that cannot prove its own safety refuses; it
   never guesses. A shared store that cannot name its guard refuses to serve
   concurrently — the honest posture.
3. **One idiom.** No second competing mechanism for the same job. Tenancy is
   structural (auto-inject), not declarative; the scope is the *token's*
   claim, not the schema's opt-out. Concurrency must arrive the same way: the
   *host* owns scheduling, exactly as the *host* owns tenancy. There is no
   "concurrent way" to write a program — there is one way, and the host
   chooses how many run at once.
4. **The review unit is the signature.** A program is reviewed by its
   signature; a route's behavior is a function of its declared parameters and
   the capability values bound at the harness. Concurrency does not add a
   review surface if it does not add a language surface (§6: zero language
   surface confirmed).
5. **Defaults never expose.** The default serves one request at a time today;
   the concurrent default must be *bounded*, not unbounded (§6).

### 1.2 The proof: five facts, each checkable

Per-request concurrency fits the philosophy because the language has the five
properties that make "run N requests at once" *meaning-preserving* rather than
*meaning-changing*:

**(P1) The program is a pure declaration.** `interp.Program` (program.go:57)
is a load-immutable value: every map (`Fns`, `Foreigns`, `Types`,
`RowsSchemas`, `RoleKinds`, `Bodies`, `Runloops`, the world tables, `Secrets`)
is built in `LoadProgram` and only ever *read* afterward. `RoleKinds` is
assigned once in the `Program` literal (program.go:169, `roleKindsFromScopes`)
— load-immutable by construction, the property the tenancy arc's I2 landed
(gym.go:387). **Test/pin:** a `-race` run over the corpus with the concurrent
harness (§4.4) plus a static invariant — there is no `func (p *Program)` that
writes a field after `LoadProgram` returns (grep-verifiable; the census §2
confirms it).

**(P2) The host owns scheduling — already.** The serve loop serializes today
under `rt.mu` (serve.go:1589); the runloop runs on its own goroutine over its
own gym (serve.go:1212); the interpreter's task scheduler (sched.go) already
owns task interleaving deterministically. Widening "one request at a time" to
"N at a time" changes the *host's* scheduling policy, not the language.

**(P3) The belt is per-request.** A request's scope/identity is minted at the
harness boundary from its own session (`principalForSession`, route.go:215)
and never shared. Input 1 makes this the posture: authority is per-request
immutable data. The scope handle (`dbTableFor`) is a pure function of the
request's minted scope and the declared schema map (db block: "a concurrent
serve needs no resolution-state locking").

**(P4) The child owns mutability.** The db block's contract: the store never
retains a caller's pointer, never exposes an interior pointer (copy-on-
boundary). Row data lives in the store (ScratchDB's overlay, or the foreign
child); the program never touches it directly — it flows through the
`RowStore` seam and the scope predicate. "The child owns row data" is exactly
"the mutable thing lives in the HOST, not the language" (§3).

**(P5) ZERO mutable global state in the language.** The census (§2) enumerates
every mutable structure in the serve path; every one is HOST infrastructure
(the adapter, the gym, the store, the child), not a language value. There is
no `var` of mutable interpreter state reachable from program text, no global
memoization, no lazy table built mid-evaluation. **Test/pin:** the
`go vet`/`-race` corpus run under the concurrent harness; a program's value
cannot depend on anything outside (program, its inputs, the store it observes)
— the property §4 makes this precise.

### 1.3 The consequence: concurrency is a HOST-side concern, provably

Because P1–P5 hold, "is per-request concurrency within the philosophy?" has a
single answer: **yes — it is the philosophy's own statement about where
mutation lives.** The language is non-mutable across the board; the host is
where mutation lives; therefore *how many requests the host runs at once* is a
host parameter the language is provably indifferent to, exactly as *how many
requests the host has served* (the `reqSteps` counter) already is. The
remaining burden is to prove the host's own mutation does not leak schedule
into the program's value (§4), and to name the one structure where that
requires a decision (§4.3, the RNG).

---

## §2 The mutable-surface census — every host-side mutable structure, justified

The discipline the finding inherits (input 5): *specify, per structure, what
is IMMUTABLE-PER-REQUEST vs SHARED-MUTABLE.* This section is that census for
the serve path. Each structure is classified and either **justified as-is**,
**justified but needing a guard**, or **flagged for redesign**. The census is
the contract §4 audits against.

### 2.1 The serve adapter (`cmd/belay/serve.go`)

| structure | classification | disposition |
| --- | --- | --- |
| `rt.mu`, `cookies`, `cookieBorn`, `cookieNext`, `cookieCap` (serve.go:134-138) | SHARED-MUTABLE (host) | **needs a guard** — this is the "one RWMutex structure in the door" of §3(a). Today `rt.mu` also serializes route *execution*; the concurrency design narrows it to guard *only* the cookie/session-token map and the login budget, releasing it before the body runs. |
| `loginFail`, `loginSeq`, `loginCap` (serve.go:139-141) | SHARED-MUTABLE (host) | **needs a guard** — same lock; the demo-tier attempt budget is hygiene, not a rate limiter (serve.go:64). |
| `telMu`, `telCounts`, `telRunID` (serve.go:148-150) | SHARED-MUTABLE (host) | **justified as-is** — already mutex-guarded; outcome *counts* are order-independent and flushed once at shutdown (flushTelemetry sorts outcomes). No redesign. |
| `log io.Writer` | IMMUTABLE (host) | justified — an `io.Writer` reference; `*os.File`/stderr writes are safe for concurrent use. |

### 2.2 The Gym (`interp/gym.go:30-163`) — the crux

The Gym is one bag of per-run state. It is **not** already internally
synchronized; today the serve adapter's `rt.mu` makes it effectively
single-threaded. Under concurrency it must be split. Per field:

| field | classification | disposition |
| --- | --- | --- |
| `seed`, `stdout`, `world` | IMMUTABLE | justified — set at construction. |
| `db RowStore` | SHARED-MUTABLE (host) | **needs a guard** — §5.1 (ScratchDB) / §5.3 (the child's serialized wire). |
| `dataTrust`, `foreign *Harness`, `secrets`, `wallClock`, `fsRoots`, `fsReal`, `authCore`, `caps/kinds/methods/netConfig` | IMMUTABLE-after-load | justified — set before serving; the harness is read-only (foreign.go:79). |
| `fs map[string]string` | SHARED-MUTABLE (host) | **needs a guard** — the scratch filesystem; today serialized under `rt.mu`. |
| `audit []AuditEntryValue` | SHARED-MUTABLE (host) | **needs a guard** — the audit log is an append-only sink, but `audit.entries()` reads it back, so reads and appends must be synchronized. |
| `rng *rand.Rand` | SHARED-MUTABLE (host), **PROGRAM-OBSERVABLE** | **FLAG for redesign** — see §4.3. This is the one structure whose shared mutation leaks schedule into a program value. |
| `reqSteps`, `obsSteps` | SHARED-MUTABLE (host); `reqSteps` is the expiry authority, `obsSteps` is program-observable (`clock.now`) | **needs a guard / split** — §4.3. |
| `principalNext`, `lineageNext`, `sessionNext` | SHARED-MUTABLE (host) | **needs a guard** — mint counters; assign under the session lock. |
| `timeLast`, `timeSeen` | SHARED-MUTABLE (host) | **needs a guard** — the wall-clock monotonic floor. |
| `chans`, `chanNext`, `regions`, `regionNext` | SHARED-MUTABLE (host) | **needs a guard** — channel and arena registries. |
| `tasks`, `ready`, `sched`, `prog`, `in` | SHARED-MUTABLE (host); `in` is the **back-pointer** | **FLAG for redesign** — `in *Interp` (gym.go:114) is overwritten by every `interp.New` (`SetInterp`, gym.go:251); N concurrent requests each call it → last-writer-wins on a shared field. §4.2. |
| `sessions`, `sessionTTLMillis`, `sessionIdleTTLMillis`, `asRole`, `asUser` | SHARED-MUTABLE (host) | **the session store** — the named rule's subject, §3. |
| `netResponses` | SHARED-MUTABLE (test-only) | justified — installed only by `SetNetResponses` in tests, never on the serve path. |

### 2.3 The stores

| structure | classification | disposition |
| --- | --- | --- |
| `ScratchDB.tables`, `scratchTable.{count,deleted,overrides,createdAt}` (scratchdb.go:42-75) | SHARED-MUTABLE (host) | **needs a guard** — §5.1. The mutation overlay is the store's own; copy-on-boundary means no interior pointer escapes. |
| `dbForeignStore.schemas` (dbcore.go:540) | IMMUTABLE-after-load | justified — built at `SetDBForeign`, read-only. |
| `dbForeignStore.mu`, `pending` (dbcore.go:542-543) | SHARED-MUTABLE (host) | **justified as-is** — already guarded; the parked backend error. |
| `dbClient.mu`, `nextID`, `closed`, `waitOnce` (dbcore.go:82-85) | SHARED-MUTABLE (host) | **justified as-is** — `call` (dbcore.go:1298) already serializes the whole request/response round-trip under `c.mu`. The child's wire is a serialized channel *today*. |
| `secretsstore.Handle.values` (store.go:163) | SHARED (host), read-only during serve | **justified, with an invariant** — unlocked once at load; read-only during serving (a concurrent `map` read is safe with no concurrent write); `Close()` mutates, so it must sequence after the last request — §5.4. |

### 2.4 The loop

| structure | classification | disposition |
| --- | --- | --- |
| `LoopInbox.mu/cond/events/stopped/closed` (loopinbox.go:33-44) | SHARED-MUTABLE (host) | **justified as-is** — already internally synchronized; admission order IS the trace order (§5.2). |

### 2.5 The immutable spine (verified load-immutable)

`interp.Program` (§1.2 P1), `interp.Harness` (foreign.go:79, read-only after
build), the `construct.Program` behind them — all built at load, read-only
during serve. **Pin:** the census is grep-verifiable; the §4.4 harness runs the
corpus under `-race` and the property assertion is the witness.

### 2.6 The census's single sentence

**Every mutable structure in the serve path is HOST infrastructure (adapter,
gym, store, child, inbox); the language surface (`Program`) is load-immutable;
the only structures whose shared mutation can leak schedule into a *program
value* are `rng`, `obsSteps` (clock.now), and the `gym.in` back-pointer — the
three §4.2/§4.3 redesign items.** Nothing else is a defect; everything else is
a guard or a read-only spine.

---

## §3 The session resolution — the named rule

### 3.1 The distinction (resolving the owner's framing)

The owner's framing: "the language is non-mutable across the board... a
guarded session store sounds like a guard on a function containing a mutable
table." The distinction that resolves it is **which layer owns the table**:

- **Language-level values are immutable.** A `Session<Guest>` value is bound
  at the harness boundary (route.go:225) and never mutated by the program.
  `SessionValue` is a *value*; the program holds it, reads its state/role,
  and passes it to capability methods. There is no language surface that
  mutates a session.
- **The host's session table is host infrastructure.** `gym.sessions`
  (gym.go:123) is the server-side store keyed by a monotonic id. The program
  never touches it directly: it flows through the `identity.*` capability
  methods (`login`, `logout`, `principal`, `verify_csrf`, `revoke_*`) and the
  `Session<...>` parameter binder. The guard on it is a guard on *the host's
  table*, exactly as the open-file-descriptor table and the TCP listen queue
  are host tables a process carries — never "a mutable table inside a
  language function."

So "a guarded session store" is not a guard on a function containing a mutable
table; it is a guard on **host infrastructure behind a capability seam**. The
mutable thing lives in the HOST; the language's only view of a session is an
immutable value minted at the boundary.

### 3.2 The two options, compared on philosophy fit

**(a) Host-guarded store.** One `sync.RWMutex` structure in the door guards
`gym.sessions` (and its counters). The session table stays in the host, like
the cookie-token map already is (serve.go:135). **Philosophy fit:** *perfect.*
It is the honest lesson in what shared state costs — the ONE place the host
admits it holds mutable state, guarded by name. It keeps "the host owns ALL
mutable state" as a *mechanical* fact, not an aspiration.

**(b) Sessions-in-the-db.** The session table becomes a declared `rows`
schema; the db assumes the mutations. **Philosophy fit:** *worse, and
circular.* (i) A db round-trip per request on the *auth* path — the session
lookup happens before the route runs, so every request pays a child round-trip
to read the session that authorizes the child round-trip. (ii) A bootstrapping
circularity: the session table needs an identity to be read (the scope
predicate filters by `owner`), but the identity IS what the session lookup is
resolving — the first login cannot read the table that records the login. The
db assumes the mutations, but it does so by *breaking the identity bootstrap*
and *turning a capability seam into a data dependency.* That is a second
mechanism for the same job — the one-idiom violation.

### 3.3 The ruling — (a), and the NAMED RULE

The answer is **(a)**: the host-guarded store, with the guard formalized as a
named rule:

> **THE HOST-OWNS-MUTATION RULE.** *The host owns ALL mutable state; the
> program owns none. Every mutable structure in a running program is host
> infrastructure — the adapter's session/cookie table, the gym's scratch
> filesystem and audit log and clock, the store's rows, the child's wire —
> and it lives behind a capability seam the program reads but never mutates.
> A mutable structure that cannot name its host-side guard is a defect, not a
> feature. The language contributes no mutable state to guard.*

This is the concurrency arc's *named* rule, in the house style of the other
named invariants (RUN-3's copy-on-boundary, the one-idiom rule). It does two
things: it gives the session store its *positive* justification (the host owns
mutation, so a guarded host table is *the* idiom, not a violation of it), and
it gives the census (§2) its audit contract — any structure the census found
mutable but unguarded is a violation of the rule, and any structure that leaks
schedule into a program value is a violation of the program-identity property
(§4), which is the rule's *observable* consequence.

**Checkable form:** the pin is the concurrent harness (§4.4) run under
`-race` — a race in any host structure is a violation of the rule surfaced
mechanically; and the property assertion — a program value changing with the
schedule is a violation surfaced semantically. The rule is proven by the
census (§2) plus the harness (§4.4), not asserted.

**Owner confirmation (2026-12-23, ruling 3): the session guard is ONE
`sync.RWMutex`, unsharded.** The one-mutex answer is the chosen lesson (the
host admits it holds mutable state, guarded by name); sharded-by-session-id
is declined for v1 and revisits only if the indexer's measured workload shows
contention.

---

## §4 The program-identity property — THE load-bearing proof

### 4.1 The property, stated

The owner's Q5: "the programmer would need to program for concurrency as
opposed to serial — different ways to write the program?" Prove the negative.

> **PROGRAM-IDENTITY PROPERTY (PIP).** For a fixed program P and a fixed
> *request* R = (method, path, bound parameters, JSON body, session/principal),
> the response R yields is a **deterministic function of (P, R's own inputs,
> the store state R observes)**. The schedule — which other requests run
> concurrently, and in what order — affects only **which** store state R
> observes (the database's own serialization semantics), never **how** P
> evaluates R. Therefore there is no "concurrent way" to write a program:
> the same corpus program behaves identically under serial and concurrent
> serving, up to the store state each request sees and the two
> scheduling-sensitive environment observations named in §4.3.

The formal content is a *function* claim: `eval(P, R, state) → response` is a
pure function. The schedule enters only through `state`, and `state`'s
interleaving is the store's semantics (last-write-wins on the wire, the scope
predicate on read-back) — which is *identical* to what a serial server serving
the requests in some order would observe. The program is indifferent to
scheduling because its only coupling to the world is (a) its inputs, (b) the
store, (c) the two environment streams — and the store's coupling is already
the database's job, not the program's.

### 4.2 What breaks it — enumerated, each proven absent or bounded

Five candidate breakers. Each is either **absent**, **bounded**, or a **named
redesign item** that the arc must land before concurrency ships.

**B1. Shared interpreter state.** The `Interp` is fresh per request
(`interp.New`, serve.go:1631): `fuel/steps/depth/fnName/current/loop/decodeJSON`
are per-Interp. **BUT** the Gym's back-pointer `in *Interp` (gym.go:114) is a
shared field overwritten by every `interp.New` (`SetInterp`, gym.go:251). Under
N concurrent requests, `gym.in` is racy — a spawned task resumed by request A
could pump through request B's `in`. **REDESIGN ITEM:** the scheduler's
"interpreter whose pump runs tasks" must become per-task or per-request, not a
single gym field. This is the one structural change the property *forces*, and
it is already named in the code's own split ("state in the gym, control in the
interpreter", gym.go:100) — the concurrency arc completes that split.

**B2. Lazy initialization leaking schedule.** `ScratchDB.Materialize`
(SetProgram → Materialize), `resolveDBKey`'s `db.key` auto-generation, and
`SetDBForeign`'s child spawn are all **load-time**, before `rt.serve` binds the
socket. There is no per-request lazy table. **Proven absent** by inspection
(§2.5) and by the startup-banner contract (the child is spawned before the
socket opens, serve.go:808).

**B3. Caches.** The interpreter has no memoization cache. `allowedMethods`
(gym.go:575) builds a fresh map per call; `dbTableFor` is a pure function of
(scope, declared-schema map). **Proven absent.**

**B4. Telemetry ordering.** `telCounts` are per-outcome *counts*, flushed once
at shutdown with sorted outcomes (serve.go:1075). A count is order-independent;
no program value reads it. **Proven bounded** — telemetry cannot leak schedule
into a response.

**B5. The runloop trace.** The runloop runs on its own goroutine over its own
gym (serve.go:1212), never sharing mutable state with the request runtime; the
two meet only at the synchronized `LoopInbox`. The committed trace
(tracepin) records (index, variant, fields, per-event state digest); replay
(`RunLoop`) reproduces `state(n) = fold(init, handle, events[0..n])` exactly,
and an unpinned runloop is a check refusal. **Proven bounded** — the runloop's
determinism is a *security property* (§5.2), and it holds under concurrency
because the loop owns its state and the inbox serializes admission.

### 4.3 The one honest flag: the program-observable shared streams (`rng`, `obsSteps`)

`random.next`/`random.int` (gym.go:1312) and `clock.now`/`time.now`
(`obsSteps`, gym.go:1266/1291) are **program-observable** and today **shared**:
their value on request *i* depends on how many observations requests *1..i−1*
made. This is *already* true in serial mode — the same request yields different
random/clock values depending on what ran before it. So these two streams are
**not** a concurrency regression; they are the environment the program already
sees, and the honest answer is to *name* them, not to pretend the property
covers them.

The design's choice (flagged for the owner, §8.1): **make the per-request
`rng`/`obsSteps` a fresh stream seeded from (gym seed, the request's admission
sequence number)** — so a request's random/clock observations are a pure
function of its *admission order* (a defined, logged order the harness owns),
not of the arbitrary interleaving. This preserves the property in its strong
form (same request, same admission order → same random/clock) and keeps the
serial door byte-identical (in serial, admission order ≡ execution order).
The alternative — serialize the `rng` under a mutex — preserves "same stream
as serial" but makes `random` a contended serialization point.

**RULED (owner, 2026-12-23, ruling 1): ADMISSION-ORDER-SEEDED.** The flagged
choice is made: the per-request `rng`/`obsSteps` derives deterministically
from the request's admission sequence number, seeded from the gym seed.
Values are admission-order-dependent, **never goroutine-lottery-dependent**:
two serves of the same request sequence in the same admission order produce
identical observations regardless of OS interleaving. The serialized-shared-
`rng` alternative is dead — it was rejected for exactly the reason §2.2 flags:
it would couple every request's streams to every other request's progress.

**The property, restated with the flag named:** PIP holds for the
deterministic core (parameters, body, db/fs/session through the belt, audit,
spawn); the two environment streams (`random`, `clock`) are
scheduling-sensitive *by design in both modes*, and the concurrency arc
documents them as such rather than claiming a guarantee the language never
made.

### 4.4 THE PIN — the concurrent-serve harness with an interleaving assertion

The property is checkable, and the pin is the harness:

1. **A concurrent-serve harness** drives the SAME corpus fixtures through the
   real serve door with N clients, under `-race`, asserting each request's
   response matches the serial serve of the same request sequence.
2. **A deterministic admission order.** The harness feeds requests through a
   FIFO admission queue (or a fixed barrier schedule), so "the order requests
   are admitted" is a defined, logged input — not the OS's goroutine lottery.
   The concurrent serve then runs them with real parallelism (the `--max-in-flight`
   semaphore, §6) but a *pinned* admission order.
3. **The interleaving assertion.** For a fixed admission order and fixed
   fixtures, assert: (a) each per-request response equals the serial response
   for that request, modulo the db-visible state it observes (the same
   fixtures, N clients, the same per-request outputs); (b) the store's final
   state equals the serial final state for the same *committed* write order
   (last-write-wins reproduced); (c) `random`/`clock` observations equal the
   per-admission-order seeded values (§4.3), not the schedule.
4. **The race witness.** The whole harness runs under `go test -race`; any
   race is a HOST-OWNS-MUTATION violation and fails the pin.

This pin is the corpus-level verdict, in the house style: a `.belay.expect`-
style sidecar pins the *property* (the response set is schedule-invariant),
and the `-race` run pins the *rule* (no host structure is unguarded). It is
the arc's single "it ships" proof.

---

## §5 Full-concurrency scope (ruled)

### 5.1 ScratchDB under concurrency — the honest demo-tier framing

ScratchDB is the *sandbox* tier's deterministic fixture (scratchdb.go:1), not
a production store. Its mutation overlay (`deleted`, `overrides`, `createdAt`,
`count`) is shared across requests. The honest ruling: **a single
`sync.RWMutex` over the ScratchDB** (or per-table locks if the census shows
contention — it will not on the demo tier). The framing is the demo tier's
honesty: ScratchDB is a *deterministic simulation*, and a coarse lock is the
honest statement of what a simulation's shared state costs — it is NOT the
place to teach fine-grained concurrency. Copy-on-boundary (the memory-arc
contract) already means no interior pointer escapes, so the lock covers only
the overlay mutation, never a returned row.

### 5.2 The runloop under concurrency — baked-trace replay is a security property

The runloop is already concurrency-shaped, and the arc's job is to *preserve*
it, not to build it:

- **The loop owns its gym** (serve.go:1212, `serveLoopPlan` builds a second
  gym). It shares no unsynchronized harness state with requests.
- **The trace records the actual order.** Concurrent event arrival (N requests'
  `LoopHandle.send`) lands in the `LoopInbox`, whose mutex serializes `push` —
  **admission order IS the trace order** (loopinbox.go:73). The committed
  `tracepin.Record` then records (index, variant, fields, per-event state
  digest), and `RunLoop` reproduces `state(n) = fold(...)` exactly.
- **Replay is a faithful reproduction (a security property).** An unpinned
  runloop is a check refusal; `belay pin --update` owns regeneration; `run
  --events` replays the recorded interleaving and the pin comparison refuses a
  divergence (run.go:801). Under concurrency nothing changes: the loop's
  determinism is a function of its *admitted* sequence, and the inbox defines
  that sequence.
- **Per-event reset preserves isolation.** Each handled event resets fuel and
  mints a fresh principal (runloop.go:400), so a handler's outcome is a pure
  function of (folded state, event) — never of what another request is doing.

The one new surface: the **db + live loop refusal** (serve.go:884, "cannot
serve a live loop with a mapped database yet") stays refused under concurrency
— a second db client on the same file is *more* wrong concurrently, not less.
The concurrency arc does not silently re-open it. **RULED (owner, 2026-12-23,
ruling 5): the refusal STANDS** — confirmed as a standing refusal, not an
open question.

### 5.3 Packs under concurrency — construct-expanded at load; the mapped foreigns

- **Construct expansion is load-time.** Packs resolve into the project at
  `gateProject` (before `LoadProgram`); the declared foreigns, world tables,
  and engine declarations are load-immutable (§2.5). Verified: no per-request
  pack resolution exists on the serve path.
- **The mapped foreign engines' host-side state:**
  - `go.sqlite` / `go.postgres` → the persistent `dbClient` (dbcore.go:73),
    **already serialized** by `c.mu` over its request/response wire
    (dbcore.go:1298). One child, one serialized wire: SQLite's single-writer
    reality, and the Postgres pool's reconnection-resilience sizing (db block:
    pool sizing under concurrency "joins the unstarted concurrency arc").
  - `go.net`, `go.auth_core`, and every trusted/sandboxed foreign → **a fresh
    process per call** (`Harness.callWith`, foreign.go:258, `exec.CommandContext`).
    Stateless per call, no shared host-side state.
- **Conclusion:** no new guarding is required for packs. The `dbClient`'s
  existing mutex is the serialization point; the honest limit is named: a
  concurrent serve does **not** raise db throughput past one child round-trip
  at a time (the child is single-writer), so the concurrency dividend is
  CPU-bound routes and interleaved slow foreigns — not db parallelism. That
  is a later arc (the pool increment, §7 I8) — and per the owner's ruling 4,
  its SHAPE is designed now, not built now: **§5.5**.

### 5.4 The secrets store unlock-at-serve under concurrent first-uses

`unlockSecrets`, `resolveDBDSN`, and `resolveDBKey` (including the `db.key`
auto-generation — a store *write*) all run at **load time**, single-threaded,
before the socket binds (serve.go:606-672). Under concurrency there is no
per-request unlock: the unlocked `Handle` is shared read-only (store.go:169,
a plain map read). The one invariant to state: **`Handle.Close()` mutates the
map, so it must sequence after the last request** — which `defer rt.close()`
after `srv.Shutdown` already guarantees (serve.go:171/1158). The ruling:
unlock-at-serve is already load-immutable; the arc *documents* the
Close-sequencing invariant and adds a `-race` assertion that no request reads
the handle after `Close`.

---

## §5.5 The writer-pool-ready shape — the child-set abstraction (designed, not built)

The owner's ruling 4: the child's single-writer ceiling is real (§5.3 — a
concurrent serve does not raise db throughput past one child round-trip at a
time), and the FIX is not this arc's to build. But the shape must make the
future pool an **extension, not a rework** — the I2 lesson (§0.5, item 10):
missed shaping costs later; the storage arc paid it, and every increment ran
3–6× its estimate where shaping was retrofitted mid-arc.

**The rework to avoid.** If the parent's `dbClient` is shaped as *one pipe* —
one child process, one per-pipe ID counter, one declare state, a "the child"
singular baked into the call path and the framing — then N children means
touching the ID allocator, the declare path, the claim verification, the
keyring delivery, and the framing: five seams at once, under a concurrency
pin. Shaped as a **child-set** from day one, the pool increment touches
exactly one seam: the routing policy.

**The abstraction.** The parent's `dbClient` (dbcore.go:73) becomes a
**child-set manager**: it owns 1..N child pipes, sends each op to one child
chosen by a routing policy, and matches every response by `Request.ID` **over
the set**, not over a pipe. The v1 set is size 1 — the pool increment changes
the set's size and the policy, nothing else.

**The seven requirements the shape states now:**

- **(a) `Request.ID` uniqueness across the SET, never per-pipe.** The ID
  allocator stays a single per-client counter owned by the child-set manager
  (a client-id-prefixed ID is the alternative form; either satisfies the
  requirement — the property is set-wide uniqueness, not the mechanism).
  A per-pipe counter is the exact bake-in the pool must not have to unwind:
  response matching is `map[ID] → pending call` over the set, so a collision
  between two pipes' counters is a correctness bug the day the set grows.
  **v1 behavior unchanged**: one counter, one pipe, same wire bytes.
- **(b) Declares broadcast to EVERY child in the set.** The declare op
  (`OpDeclare`, the storage arc's startup machinery) is a **set operation**
  from day one: sent to each child, not recorded once — each child must hold
  ALL tables so any child can serve any op. This is what keeps the child's
  `tableSet` self-contained (the db block's startup-immutable machinery,
  `docs/agent/blocks/db.md` §Concurrency posture) under a set: a child never
  learns "I am child 2 of 3, I own table B." **v1 behavior unchanged**: one
  child, one declare; the broadcast degenerates to the current send.
- **(c) The MAC'd claims are child-AGNOSTIC.** The scope/v3 claim binds
  (table, kind, org) — the facts the claim's MAC covers — and carries NO
  child identity. Verified by reading the claim's coverage: the tenancy
  arc's claim token names the table and the role's kind binding; nothing in
  it names a pipe or a process, so the same claim verifies identically
  against any child in the set, and the child's verification code needs no
  set-awareness. **Standing rule:** if a future change ever adds a
  child-identifying field to a claim, that change is a design-epoch break —
  claims are minted at check time and verified at serve time, and a portable
  claim must survive the set's size changing between the two.
- **(d) The seal keyring is shared by all children — already true.** The
  `db.key` eras are resolved at load (§5.4's unlock-at-serve) and delivered
  to each child identically through spawn env, exactly as the DSN is today.
  Under a set, every child seals/unseals with the same era tags; a child
  that cannot resolve the current era fails closed (the canary refusal), and
  the sealed-at-rest rulings carry over unchanged. **No new design; stated
  so the pool increment does not re-open the keyring.**
- **(e) The read/write routing policy is a PLUGGABLE function — the
  interface is named now.** Go-side, parent-owned:

  ```go
  type dbRoutePolicy func(op dbOp, set childSet) childRef
  ```

  v1: `routeAll` — every op to the single child. The future pool: reads →
  any idle child (all children hold all tables by (b)); writes → a
  designated writer child, or round-robin under SQLite's cross-process WAL
  serialization with `busy_timeout` doing the tail serialization. Naming the
  interface now means the pool increment is a new function plus its tests,
  not a rewrite of the call path — and the framing never learns which pipe
  carried an op (routing stays parent-side, per (g)).
- **(f) The child's own internal dispatch is UNCHANGED.** Inside a child,
  reads parallel in its Go loop and writes serialized against the store —
  that structure is per-child, load-bearing, and the pool is a PARENT-side
  abstraction: the child protocol, the codec (`internal/dbproto`,
  proven-once-used-twice), and the child's own concurrency posture (the db
  block's three-item mutable set) are untouched. A child-set is N copies of
  the same child, not a new kind of child.
- **(g) What nothing in this shape may bake in.** (i) Single-pipe
  assumptions in the call path — no "the child" singular in code comments,
  error text, or diagnostics; the subject is "the child set". (ii)
  Per-pipe-only ID uniqueness (per (a)). (iii) One-child declare state —
  declare is a set operation from day one, even at set size 1 (per (b)).
  (iv) Routing baked into the framing — the wire never carries a
  "which child" field; routing is parent-side policy over identical children
  (per (e)). A code review against this list is part of the increment that
  lands the abstraction.

**What the pool does NOT solve — stated so nobody credits it wrongly:**

- **Cross-process SQLite write contention.** N children writing one SQLite
  file contend at the file lock; WAL + `busy_timeout` serializes them with
  retries, and under real contention the honest design is a **parent-side
  writer gate** (all writes routed to one designated writer child — the (e)
  policy's writer form) or accepting SQLite's lock-wait tail. That decision
  is the FUTURE pool increment's design question (§7 I8), named here, not
  made here. This arc's statement (§5.3) stands: the concurrency dividend of
  v1 is CPU-bound routes and interleaved slow foreigns, not db parallelism.
- **The Postgres child's pool already exists.** The `pgxpool` (MaxConns 4)
  inside `belay-db-pg` is the pack-chain's resilience pool — the 2026-12-20
  rider (§0.5, item 1). Under a parent-side pool it is re-sized (more
  children × the existing pool) as part of the I8 owner question. The
  child's pool and the parent's child-set are different layers, and this
  design keeps them that way — the rider matures at I8, not here.
- **Throughput is not promised.** The pool exists to (i) interleave slow
  child round-trips behind CPU-bound work and (ii) survive one slow op
  blocking one pipe. A write-heavy workload's ceiling is still the store's —
  that is the store's honest physics, not the parent's.

**Proof/pin:** the child-set shape's pin is the v1 behavior-identity test —
the corpus's db fixtures produce byte-identical wire traffic (same IDs, same
declare sequence, same claim verification) under the child-set refactor with
set size 1; and the `dbRoutePolicy` interface is exercised by a two-child
test-double policy in the same increment that lands the abstraction (test
doubles, not real pool children — the pool increment's harness work is I8's).

---

## §6 The knobs ruling (Q5)

**Zero language surface — confirmed.** The concurrency arc adds no keyword, no
verb, no type, no annotation. A program cannot *name* concurrency; it cannot
declare "run this route concurrently" (the route already is a pure fn); it
cannot observe the schedule except through the two documented streams (§4.3).
The checker's surface, the corpus's vocabulary, and the signature review unit
are untouched.

**The host flag: `--max-in-flight N`.** An optional semaphore bounding how
many route executions run concurrently. Semantics:

- `--max-in-flight N` (N ≥ 1): at most N route bodies execute at once; the
  adapter queues beyond that. The per-request *preflight* (cookie/session
  resolution) and the response *write* are outside the bound — only the
  run-serialized body (§2.1) counts against it.
- **Default: bounded, not unbounded** — research (the honest-limits style)
  says cap it, and the language's own "defaults never expose" says the same.
  An unbounded serve is a goroutine-and-memory leak with a fixed response
  cost. **RULED (owner, 2026-12-23, ruling 2): the default is the named
  constant `serveMaxInFlight = 64`**, chosen to bound a single process's
  concurrent evaluation while letting a deployment raise it through the flag.
  The value is *named in code and documented*, so the default is a
  reviewable constant, not a magic number.
- `--max-in-flight 0` is the *deployment's* deliberate opt-out to unbounded —
  **RULED: explicit unbounded** — an explicit choice, never the default.

**Why this is honest, not arbitrary:** the bound is a *host resource* knob,
not a *language* guarantee. It does not create authority (it selects among the
human's grants like `--listen`, not a new one), so it is a plain flag, not a
governed one. And because §5.3 names the child's single-writer ceiling, the
flag's honest effect is stated: it bounds *evaluation* concurrency; db
throughput stays one round-trip at a time regardless. The flag governs the
interpreter, not the database — and says so.

---

## §7 The increment chain sketch (dependency spine, sized in pins)

Sized by the calibration (storage §7.9: the pins, not the code, are the
budget; every increment ran 3–6× its LOC estimate). The spine is ordered by
the property's dependencies: the two §4.2 redesign items (the `gym.in` split)
come first (they are the only *structural* change); the store guards second;
the program-observable stream split third; the pin fourth; the flag fifth;
docs last. Each increment lands green and is a resumable-chain stop.

| # | increment | what it lands | pin surfaces (the budget) |
| --- | --- | --- | --- |
| I1 | the gym split — `gym.in` → per-task interpreter pump | the B1 redesign; the scheduler owns its task pump, no shared back-pointer | sched tests, spawn/channel tests, the `-race` corpus |
| I2 | the session store guard + the HOST-OWNS-MUTATION rule in code | the door's one RWMutex over `sessions`/counters; narrow `rt.mu` to the adapter map | identity/session tests, the login-budget tests, serve adapter tests |
| I3 | the store guards — ScratchDB + `dbForeignStore` + `fs`/`audit`/`chan`/`region`, **and the child-set abstraction (§5.5)** | per-store locks; the census's remaining SHARED-MUTABLE cells guarded; **the `dbClient` becomes the child-set manager: 1..N pipes, set-wide `Request.ID` (a), broadcast declare (b), child-agnostic claims verified unchanged (c), the shared keyring stated (d), the `dbRoutePolicy` interface with `routeAll` as v1 (e), the framing carries no routing (g)** | db/scoped/aggregate tests, the child-set wire-identity pin (§5.5), the two-child test-double policy test, the parity harness, `-race` |
| I4 | the program-observable stream split — per-admission-order `rng`/`obsSteps` | the §4.3 ruling; serial door byte-identical | random/clock fixtures, the determinism pins |
| I5 | the concurrent-serve harness + the PIP pin | the §4.4 harness and the property assertion; N clients, deterministic admission order | the corpus under concurrent serve, the `.expect`-style sidecar |
| I6 | `--max-in-flight N` + the runloop trace under concurrency | the flag; the runloop's admission-order trace preserved | flag tests, the runloop pin/replay fixtures |
| I7 | docs + the CONCURRENCY POSTURE rewrite | db block §concurrency rewritten to the landed posture; GRAMMAR/SKILLS/sitegen mirrors | the drift pins, the corpus count |
| I8 | **the db pool — routing policy + N children (UNSCHEDULED, the owner's later arc; the shape is §5.5, built here)** | the second `dbRoutePolicy` (reads → any idle child, writes → the designated writer / round-robin under WAL + `busy_timeout`); the set grows to N children; the cross-process SQLite contention decision (the writer gate vs WAL-only); the `pgxpool` re-sized (the 2026-12-20 rider matures) | the two-child wire-identity pin, the routing-policy tests, the N-child harness fixture |

**Parallelism:** file-level lanes are safe within an increment; each LANDS
alone (discipline §parallel-file-etiquette). I1 and I2 are the security-critical
cutovers; I3–I4 depend on I1's split; I5 depends on I1–I4; I6–I7 are the
closing docs/flag work. **I8 is UNSCHEDULED** — the owner's later arc; the
child-set shape (§5.5) exists precisely so I8 is an extension of the landed
abstraction, not a rework of it.

### The writer-pool-ready distribution (ruling 4 in the chain)

The §5.5 requirements are distributed so the pool is an extension, not a
rework:

- **The child-set abstraction (§5.5, requirements a–g) attaches to the SEAM,
  not to a number:** it lands with the increment that first touches the
  parent's db seam — **I3 in this chain** (the store guards; `dbClient` and
  the child-set manager live in the same file, `dbcore.go`). If the serve
  door is reworked before I3 in build, the abstraction moves to that
  increment as its rider — the binding rule is *no increment may land a
  single-pipe assumption forward*.
- **I8 — the pool increment (UNSCHEDULED):** the routing policy gains its
  second implementation, the set grows to N children, and the Postgres pool
  is re-sized (the 2026-12-20 rider matures there, §0.5 item 1). Nothing in
  I1–I7 pre-bakes the size-1 set: declare is a set operation from I3 onward
  even while the set is exactly one child.
- **The pins are the budget, restated:** I3's wire-identity pin (byte-identical
  db wire traffic under the refactor) is the cheap pin that makes I8's N-child
  wire-identity pin a comparison rather than a redesign.

**Pause points:** after I2 (the named rule is mechanical), after I5 (the
property is pinned), never mid-increment.

---

## §8 The open questions — RULED (owner, 2026-12-23)

The five questions of the design conversation were ruled this session (the
rulings are recorded in §0 and folded into the sections they own); this
section is the closure record:

1. **RNG/clock — RULED: ADMISSION-ORDER-SEEDED.** §4.3 carries it: each
   request's stream derives from (gym seed, admission sequence number);
   values are admission-order-dependent, never goroutine-lottery-dependent.
   The serialized-shared-`rng` alternative is dead.
2. **`--max-in-flight` default — RULED: 64** (the named constant
   `serveMaxInFlight = 64`; §6). `0` = explicit unbounded, never a default.
3. **Session granularity — RULED: ONE RWMutex.** §3(a) confirmed unsharded
   (§3.3); sharding is declined until the indexer's measured workload
   demands it.
4. **The single-writer ceiling — RULED: design the writer-pool-ready shape
   now, do not implement the pool.** §5.5 is the shape; §7 carries the
   distribution (I3 the abstraction, I8 the pool). The pool increment's
   internal decisions (the writer gate vs WAL-serialization-only; the
   re-sized `pgxpool` numbers) are I8's design questions, named in §5.5 —
   not deferred silently.
5. **The db + live-loop refusal — RULED: it STANDS.** §5.2; not silently
   re-opened.

**What remains open (honest):** nothing in this note's scope. The owner's
five rulings close every question the note raised; the arc is now
decision-complete and schedulable (behind the indexer, per the sequencing
ruling, §0.5 item 9).

---

## Sanity

This pass changes no product code: `go build ./...` and
`go run ./cmd/belay test` are unaffected by committing this note. The
file:line citations in §1–§5 were read at `6f80681` (branch
`design/tenancy-kind-agnosticism`, HEAD past `bb05ee8`, I3 `a0fa670` landed).
The census enumerates every `sync.`/mutable site on the serve path, verified
against the tree, not from memory. The seven inputs (vault `agent-findings.md`,
2026-12-23) are reproduced in §0's inherited rulings. The three §4.2 redesign
items (`gym.in`, `rng`, `obsSteps`) are named from the code's own comments, not
invented. **Updated 2026-12-23 at `d621bc4`:** the §0.5 sweep digest was
grep'd against the named vault and `.redteam` surfaces this session; the five
§0 rulings are the owner's of 2026-12-23 (each folded into the section it
owns); §5.5 is the writer-pool-ready child-set shape — designed, not built,
per the owner's ruling; every §0.5 STILL-BINDING row is consistent with the
rulings and the shape (the C-tier deferrals and the parity contract are
explicitly untouched by §5.5 — it is a parent-side abstraction, §5.5(f)).
The arc is decision-complete (§8) and unscheduled (sequencing, §0.5 item 9).
