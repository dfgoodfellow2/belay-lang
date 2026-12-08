# Apsis Dogfood Lane — the Spine Shape in Belay (v1)

**status:** RATIFIED 2026-12-03 (user: "lets use your recommendations" — F1/F2/F3 all as recommended)
**date:** 2026-12-03
**framing ruling (user, 2026-12-03):** the APSIS DOGFOOD LANE — dogfooding already-ratified language primitives as the reference workload. NOT new architecture; the completion-backlog item-3 exclusivity rule is satisfied. Spine-future requirements appear only as §8 Destinations, never as build commitments.
**precedents:** `.redteam/it5-runloop-design.md` (ratified 2026-12-02); strategy direction 2026-12-02; spine-scaling correction 2026-12-01; time-surface ruling A 2026-12-01; trust/transport/memory arcs 2026-11-30.
**grounding:** discovery scan 2026-12-03 — IT-5 arc landed (fa995d6→9865de8), compiled scheduler + pure-C serve landed (9bfeb18, 3c5edcb, 9f33838, ef1c1e4→bd22f50, 34c6d1c); `checkpoint`/`E_REPLAY_DIVERGENCE` unimplemented (design-only); `serve` refuses live loop + mapped DB (`E_RUNLOOP_RUNTIME`, serve.go:736).

## 0. Why this note exists

The ratified next item after the C-arc completed is the Apsis dogfood lane: "the reference workload that keeps the primitives honest." Every primitive used here is LANDED — this note invents no language, adds no kernel surface, and defers every spine-tier scaling want to Destinations. The why throughout: Apsis is the first real consumer of the service shape (closed handler loop over a durable stream, typed proven state, deployed behind pinned identity); proving the shape on Apsis's real workload is how every later program inherits the properties for free.

## 1. The service shape (D-FORM)

**Decision:** ONE partition = ONE classroom = ONE runloop process. The single-writer invariant holds per partition (2026-12-01 correction), and the runtime's one-consumer-per-partition stream contract already satisfies it. N classrooms = N deployment processes; the fan-in across them is deployment plumbing.

**Why:** the 2026-12-01 correction refuses single-writer-by-design-forever but pins the invariant per partition; the 2026-12-02 stream-ownership split puts multi-writer intake in the DEPLOYMENT (plumbing), not the kernel. One-loop-per-program is v1 refusal with named names (GRAMMAR.md:5586) — lifting it is a Destination (§8), not a v1 need: the classroom is the real unit of work and one process per classroom deploys today.

## 2. The event grammar (D-E)

**Decision:** v1 events are `Judged` and `Timer` only. No `AttemptSubmitted` in v1.

- `Judged(student, skill, item, verdict, score, judged_at)` — judge verdict as INPUT. Verdict ∈ {correct, partial, incorrect}; `judged_at` is an epoch-millis integer STAMPED BY THE INTAKE (deployment wall time is in the event, i.e. an input — replay-safe per D-T-b: the program never anchors time).
- `Timer(now)` — the ordinary Timer message variant (ratified (h)); the deployment injects cadence, recorded in the trace. Due-ness is app logic over data.
- `Shutdown` — the reserved harness control event; NOT in the program enum (ratified (g)).

**Why judge verdicts are inputs (the load-bearing ruling):** the loop handler must be a PURE function over (state, event) — that is what makes `state(n) = fold(init, handle, events[0..n])` replay byte-identical for free. A judge (teacher decision or auto-judge foreign) is impure; a foreign inside a handler would either diverge replay or force trace-recording of foreign outputs — new machinery. Putting impurity in the intake costs nothing: the stream reader already IS the recorder. The auto-judge foreign runs upstream, in the deployment, and its output lands as `Judged`.

**Why no AttemptSubmitted in v1:** the attempt enters state at `Judged`; a started-without-submitted event adds an open-attempt tracking need the retention queue does not have. The loop-trail/evidence artifact is a spine primitive (loopcore-ecosystem §6.5) — a Destination. Minimal honest core first.

## 3. The state (D-S)

**Decision:** the loop state is the mastery state: per (student, skill) — mastery scalar, interval index, due_at, surfaced flag — plus the retention queue. Pure record, functional updates.

- The retention ladder 3d / 1w / 3w / 9w composes from exact-duration literals by arithmetic (ruling A: `3d + 4h` legal; `1d * 365` legal and equals 365 days, never "a year"). The app may name `year = 1d * 365` and own the drift; the kernel never names calendar units.
- Schedule arithmetic: `due_at = judged_at + interval` — both data, no clock read in the handler.
- State invariant: declared as an `invariant` on the runloop (mastery bounds, queue bounds, schedule sanity) — optional-but-declared per ratified (a note): a declared invariant is a contract claim, proven at the check door.
- Functional record updates keep the value graph a DAG (cycle-constructibility probe: cycles NOT constructible) — the state shape is exactly the fold/Perceus-FBIP shape C-2 was chosen for.

**Why:** state-by-replay (ratified (b)) — the input log is truth; the state is the fold; a divergent checkpoint is discarded, never served. The mastery state is small, immutable-valued, and transition-pure, so replay recovery is exact and checkpointing (§6) stays a pure optimization.

## 4. The closed handler set (D-H)

- `Judged` → SM-2-style transition: adjust mastery from verdict+score, select the next interval from the ladder by mastery band, set `due_at = judged_at + interval`, clear `surfaced`.
- `Timer(now)` → compute the due set (`due_at <= now`), mark `surfaced` in state.
- `Shutdown` → typed bounded drain (ratified (f): drain settles, never cancels; fuel as the deterministic exit).
- Unmatched event → check-time error (dispatch totality, the derived law).

**Decision — handlers emit nothing.** The loop mutates state only. Projections do not flow out of the loop via LoopHandle.send in v1.

**Why (the projection fork, resolved):** two options existed. (i) the loop emits projection events through the enqueue seam; (ii) the projection tier RE-FOLDS the same log independently. Recommended: (ii). It matches the vault architecture verbatim ("events are the truth; the database and the website are opinions about the record, regenerated on demand" — mastery-data-loop-architecture v4), it needs zero new runtime surface (the enqueue seam stays exercised by the cadence fixture instead), and derived flags (`surfaced`) are recomputable by the projector's own fold of the same deterministic handlers. The loop's deployed v1 job is to be the AUTHORITY over the log: every event is validated against the proven state machine; an invalid event is refused and the intake is told. The report tier is unchanged — a separate serve stage reading the GENERATED sqlite via DbReadCapability, shaped already by `testdata/identity/auth_core.belay`.

## 5. Identity (D-I)

**Decision:** per-event minting. Each event carries the actor's pseudonymous id; the harness mints a fresh `Principal` per event via the sealed mint (landed 97c18a2). Roles: `Teacher` (the judge for teacher-judged items), `Student`, `Reviewer`. Handler contracts require the judge be authorized for the partition (classroom). Student identity is FERPA-grade pseudonymous: ids are ints/hashes, never names.

**Why:** the run loop is identity-bound by construction (strategy ruling 2026-12-02 — per-event minting was the ratified shape). Minting fresh per event means the loop holds NO session state — durable sessions live on the stream as events (2026-12-01 spine-future: durable sessions are spine-tier; Destination, and the event-stream shape already gives them a home).

## 6. What stays out of the program (deployment-owned)

Intake fan-in (teacher UI, auto-judge foreign → events); wall-clock stamping (`judged_at`); projection generation (sqlite + site, regenerated on demand); the report serve stage; checkpoints (attested-tier cache, deployment-only, no program read/write — ratified; UNIMPLEMENTED: zero hits repo-wide — v1 recovery is stream re-read replay, which IS state-by-replay working, unoptimized); `E_REPLAY_DIVERGENCE` (named, unimplemented — required before any checkpoint ships); metrics pull.

**Why:** the stream-ownership split and tenancy-in-app-structure rulings put all plumbing on the deployment side; the honest-dialect seam keeps Postgres/ORM out of the kernel. Naming the unimplemented pieces here is the honesty pass: a spine design that leans on state-by-replay leans on shipped replay (real: `TestRunLoopReplayDeterministic` + the stream reader), not on shipped checkpoints (not real yet).

## 7. Contracts and proof claims (check-green targets)

- The runloop `invariant` (mastery bounds, queue bounds, schedule sanity) — proven at the check door.
- Per-handler contracts citing named symbols only (contracts are symbol citations — no expression sub-language).
- Dispatch totality: the derived law; unmatched event is a check-time error.
- Replay determinism fixture: same stream → same final state, byte-identical (extends `TestRunLoopReplayDeterministic` to the Apsis cadence).
- Caps: inbox capacity 4096, drain at_most(8192) — the cadence fixture's precedent numbers, revisited against classroom volume.
- Bounded loops only (`at_most`) in the due-set scan; no break/continue; filter, don't early-return.

## 8. Destinations (per the 2026-12-01 spine-future correction — NOT commitments)

1. Multi-writer intake across classrooms — deployment fan-in; already the shape; kernel untouched.
2. Tenancy/namespace — app structure (the partition key names the loop); multi-loop-per-program is a later language lift.
3. Projection-tier scaling — "extract, don't greenfield": harden Apsis, extract the shared core when the second real consumer exists (the elective's data loop, post-semester per the January data plan).
4. Durable sessions, retry/requeue/DLQ, cancellation, checkpointing — named futures from the ratified notes.
5. The spine service compiled: the C-arc landed (pure-C serve, wire-identical); `identity.login` compile is the named limitation; the auth pack v1 (PK arc) lands before the spine's auth tier compiles. (UPDATE 2026-12-05: AP-2 landed — the compiled identity/session tier compiles, the named limitation closed; the auth pack v1's remaining scope is the lifecycle completion — freshness/lineage AP-3 — and the pack templates AP-4.)

## 9. Build order (post-ratification, per the user's design-note-first ruling)

SP-1 event grammar + state types (checker rows) → SP-2 handlers + contracts/laws → SP-3 the Timer cadence + due-set logic → SP-4 fixtures (replay determinism, bounded drain, invalid-event refusal) → SP-5 docs honesty pass. Target fixture: `testdata/apsis_spine.belay` alongside `report.belay` and the cadence loop.

## 10. Forks — ratified 2026-12-03

- F1: v1 event set = {Judged, Timer} as decided, or keep AttemptSubmitted for the trail? (recommended: drop; Destination §8.3)
- F2: projection-by-refold (recommended, §4) vs projection-by-loop-output.
- F3: Timer cadence owner: deployment config (recommended) — confirming due-ness stays app logic and cadence stays in the trace.

**Ratified (user, 2026-12-03, all as recommended):**
- F1: v1 event set is {Judged, Timer}; AttemptSubmitted is dropped — trail/evidence artifacts stay a Destination (§8.3).
- F2: projection-by-refold — the projection tier re-folds the same log independently; handlers emit nothing; the loop is the authority over the log.
- F3: Timer cadence is deployment configuration — due-ness stays app logic, cadence stays recorded in the trace.
- F4 (location, confirmed by user 2026-12-03): the design note and the SP fixture live in the language repo (.redteam/ + testdata/, conformance-reference class); Apsis-the-product stays in its own repo and extracts from the fixture via the pack seam when the spine tier productizes.

## 11. Landed-surface reconciliation (lead architect, 2026-12-03)

The SP recon (no code written) found four places where the ratified grammar outruns the landed surface. Resolved within the design's spirit — record honestly, build what IS expressible:

- **R1 — event payloads:** wire events carry `verdict: Int` (0=correct, 1=partial, 2=incorrect); the internal `Verdict` enum governs transitions. `bindEventPayload` (interp/runloop.go:476–525) binds only Int/String/Bool/Time + Tainted/List — enum payloads in `--events` traces are a NAMED FUTURE (event-binding grammar), not a v1 need.
- **R2 — due scan:** the due-set sweep is a comprehension (`[r for r in q where r.due_at <= now]`, bounded by `len`) — counted/collection loops are effect-only and Unit-returning (GRAMMAR IT-1), so value-carrying `at_most` sweeps are inexpressible. The comprehension IS the philosophy's "filter, don't early-return." The counted-loop phrasing in §7 is superseded by this shape; bounded recursion (`decreases`) named as the alternative if ever needed.
- **R3 — bounds:** `at_most(1024)` on the queue is a runtime guard + invariant helper, not a type refinement — the state-authority walk (check/runloop.go:305–412) is deny-by-default; records with Int/Bool/String fields in List/Map are the expressible state.
- **R4 — invariant honesty:** the runloop invariant records as `unproven` with citation enforced at `belay proof` (check/runloop.go:67–73) — that is the designed state, reported as such. Durations land as real literals (3d/1w/3w/9w, T-4 sugar over Int millis). Trailing capability params on handlers are a known-broken seam (interp/runloop.go:350) — the pure handlers sidestep it; per-event authorization rides the minted Principal, not a trailing param.
- **R5 — mastery adjustment (audit finding, lead ruling):** v1 mastery adjusts from verdict only (correct +12, partial +6, incorrect +0, SM-2-flavored); `score` stays carried-for-future — score-weighted mastery is a NAMED FUTURE. §4's "adjust mastery from verdict+score" is amended by this ruling; the fixture header documents it.
- **R6 — queue drain-on-surface (fixture decision, ratified):** `on_timer` drops due rows from the queue when surfacing; a row re-enters at the next `Judged`. §3 did not specify drain-on-surface; the fixture's decision stands and is documented in the fixture header.
- **R7 — check→proof handoff gap (audit finding):** the runloop invariant claim recorded by `check` ("init establishes spine_consistent") does not reach the proof door (`belay proof` prints "nothing considered"), and the invariant is not runtime-evaluated on the run door. Named issue, not a v1 blocker — the "citation enforced at belay proof" honesty mechanism currently has no proof-door consumer. Fix belongs to the language, not the fixture.

## 12. Landed-surface reconciliation (lead architect, 2026-12-04)

The spine-hardening batch (a36d4f0 → d053bf4) and the runloop-laws arc
(39579d9 → 59892e1) landed after §11 was written; the open items above
reconcile as follows, with the WHYs carried:

- **R5 (score carried, verdict-only mastery)** — landed as written: `score`
  is bound at the dispatch and consumed by nothing by design (R5 ruling; the
  fixture header records it).
- **R6 (drain-on-surface)** — landed as the fixture-made decision §11 recorded;
  the header states it.
- **R7 (the proof-door handoff)** — structurally closed by the laws arc: the
  invariant claim now flows into `res.Claims` (check/check.go Result) and the
  per-arm obligations are synthesized in check/runlooplaw.go, so `belay proof`
  consumes the citation. The claims remain honestly UNPROVEN — the threaded
  state is opaque to both provers — which is the recorded honest constraint,
  not a gap.
  ERRATUM (pass 9, 2026-12-04): "structurally closed" above is WRONG — the claims flow into check Result.Claims but Project.Prove never consumes them; `belay proof` on the spine exits 0 with the induction unconsidered (P9-PD-1, High, empirically confirmed). The citation "enforced at belay proof" was unenforced until the pass-9 remediation lands.
- **Report item (a), the dotted-call crack** — FIXED (c27134d): chained
  field-then-method calls resolve in all three tiers; the fixture header now
  says so.
- **Report items (b) and (f), exit-0-on-refusal and state observability** —
  FIXED (c7739ae): refused events exit nonzero; the final state prints on
  `run --events`.
- **The Agent's voice items** (repo copy of the experience report, lines
  270–289): the #1 ask (check green = run green) is the dotted-call fix; state
  observability is c7739ae. Still open, filed as board candidates: the `with`
  grant on pure loops (least-authority consistency — the philosophy upgrade),
  multi-line constructors and enum payloads, scalar min/max, and/or as
  callables (docs-first), and the citation-only `when` friction (a desugar is
  a named future; the citation discipline stands).
- **The trace-pin arc** — ratified 2026-12-04 (see
  `trace-pin-design.md` in the working .redteam); the pin becomes language.
  TP-1 in flight.
