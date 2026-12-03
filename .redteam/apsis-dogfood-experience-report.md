# Apsis Dogfood Experience Report (2026-12-03)

**Context:** `testdata/apsis_spine.belay` (259 lines, 22 declarations) is the
Apsis mastery-spine reference workload: `check` exit 0 (`ok:true`, 4
`field_checks`, 1 honest unproven invariant), `run --events` green on the probe
traces, `build`/`serve` out of scope for this pass. Agent cost: three budgets —
recon-full : build-full : finish-mostly ≈ **1 : 1 : 0.9** (the observed
allocation; no token meter is visible to this agent, and the finish pass was
extended by the audit interruption).

## Good

- **Replay determinism is free of charge.** Three runs over the same 11-event
  trace produced byte-identical stdout (sha256 `0261f149e29f305d…`), 18–22 ms
  per run (median 20 ms). `state(n) = fold(init, handle, events[0..n])` works:
  the input log is truth, and no checkpoint machinery was needed to believe it.
- **Unknown-variant refusal is a model diagnostic.** `{"variant":"Nope"}` gives
  one JSON object, `E_RUNTIME-1`, line 1 col 1, the variant name, and three
  hints — the declared events (`Judged, Timer`), the reserved `Shutdown` role,
  and the one-loop-per-trace rule. Exit 2. This is the shape every other
  refusal should copy.
- **Field-check rows landed as written.** `check` returns exactly four
  `field_checks`: `bump_row.mastery`, `bump_row.interval_idx`,
  `on_judged.mastery`, `on_judged.interval_idx`, each with its claim text and
  the "runtime guard, provable inside a `when` branch" hint. `mastery` 0..100
  and `interval_idx` 0..3 are enforced as declared, not silently dropped.
- **Duration literals compose exactly.** `3d / 1w / 3w / 9w` are ordinary Int
  millis and `due_at = judged_at + interval` held at every step; the ladder is
  indexed by mastery band, never by calendar time. Ruling A held end to end.
- **The due scan reads as intent.** `[r for r in st.queue where
  is_at_most(r.due_at, now)]` and `[mark_surfaced(r, now) for r in st.rows]`
  express "mark what is due, then drop it from future work" without a mutable
  setter or an early return. The R2 shape is legible at the call site.
- **The honesty mechanism works.** The single invariant claim records
  `"status":"unproven"` with `"reason":"citation enforced at belay proof"`. The
  tool does not pretend to have proven the induction, and the fixture does not
  hide the gap.

## Bad

- **`with` is mandatory even for pure loops.** The runloop declares
  `with record: DbCapability` and never names it: the form requires a grant that
  the pure `(state, event)` handlers cannot use. The fixture comment admits
  this; the grammar should not.
- **Single-line constraint friction.** Enum payloads, record constructions, and
  event declarations must be on one line. `on_judged`'s `MasteryRow(...)` is a
  160-character line; splitting it produces a bare `E_PARSE-1` (`expected an
  expression`) with no mention of the single-line rule. The fixture is shaped
  by the parser's line discipline, not by readability.
- **`and` is infix-only.** `and(true, false)` is a parse error
  (`expected an expression` / `found \`and\``). The operator is a form, not a
  function, and the call-site docs do not say so.
- **CLI flag ordering is positional by accident.** `belay run SOURCE --events
  FILE` treats `--events` as a second source: `belay run: read --events: open
  --events: no such file or directory`, exit 1. Flags must precede the source,
  and the failure names the flag as a missing file rather than a misplaced
  option.
- **No map comprehensions.** The natural `Map<(student, skill), MasteryRow>`
  index has no comprehension form; the fixture falls back to
  `List<MasteryRow>` plus filter-and-sum. Fine at classroom scale, but the
  limitation is undocumented at the point of use (the `E_TYPE-1` message at
  least says "a comprehension iterates a `List<T>`").

## Ugly

- **DOOR DRIFT (the headline).** A handler-local `let qlen: Int =
  st.queue.len()` — no intermediate binding — **passes `belay check`** (exit 0,
  `ok:true`, the same 4 field_checks) and **fails at `run`** (exit 4):

  ```json
  {"id":"E_RUNTIME-1","code":"E_RUNTIME","line":213,"col":28,
   "message":"value of type MasteryState is not callable",
   "hints":["capabilities are called as `cap.method(args)`",
            "fields are read with `.name`, not `(...)`"]}
  ```

  The audit confirmed the mechanism at source level: the dotted chain
  `st.queue.len` is resolved as **one** method call on the head symbol
  (`interp/interp.go` `evalCall` ~1100–1230, dispatch ~1236), so a
  `MasteryState` Box is asked to be callable. The checker type-checks the
  chain; the runtime resolves it as a single dotted symbol. It needs a
  populated state Box — an empty-state single-event run did not trip it — which
  makes the crack look intermittent. The same expression inside
  `spine_consistent` passes `run` too, because the gym door never evaluates the
  declared invariant. This is a genuine check/runtime semantic divergence and a
  fail-closed surface (spec rule 10 candidate). Audit closure: chained dotted
  calls fail on plain records too (general evaluation defect, not Box-specific);
  the fixture's local-binding discipline is the correct portable workaround.
- **Bare exit-4 payload diagnostic.** A missing or wrong-type event field gives
  no structured diagnostic:

  ```
  runloop event payload is not an Int: <nil>
  ```

  exit 4 — no code, no line, no field name, no hints. A wrong string type gives
  `runloop event payload is not an Int: "x"` with the same bare shape. This is
  asymmetric with the excellent unknown-variant `E_RUNTIME-1` diagnostic, and
  in a 15-field event it does not tell you which field to fix.
- **exit 0 with handler errors.** A 1100-student trace ended `1024 ok / 76 err`
  (the 76 are the `QueueFull` guard) and **exit 0**. Audit-verified at source:
  `runloopHandleEvent` (`interp/runloop.go:396–398`) converts a handler
  `Result.err` into `le.OK=false` ("terminal rejection per §6: state unchanged,
  folding continues") and `RunLoop` returns a nil error, so the process exits 0.
  Refusal is visible per event on stdout but invisible at the process boundary:
  an all-accepted trace and a 76-refused trace look identical to a shell.
- **`drained` / `settled` are unreachable under `run --events`.** The gym run
  always prints `drained: 0` / `settled: 0`; drain and settle are live/serve
  concepts. The two-mode split is coherent, but the fixture's own numbers
  (`capacity 4096`, `drain at_most(8192)`) cannot be exercised on the gym door,
  so the drain contract is asserted by design and checked only on `serve`.
- **`score` is bound but unused.** `on_judged` takes `score: Int` and never
  reads it: mastery bumps on `verdict` only (`mastery_delta(v)`). The design
  note (§4) says "adjust mastery from verdict+score"; the fixture implemented
  verdict-only. The score Int is carried, validated by nothing, and consumed by
  nothing. Recorded as a divergence for the note's next revision, not as a
  runtime failure.

## Pitfalls (actionable, for the next agent)

- **Bind field paths to locals before calling methods on them.** The
  local-binding workaround is mandatory not because binding is elegant but
  because the direct form is a check-green/run-red trap until the dotted-method
  divergence is fixed. Binding for collection receivers is the safe pattern;
  the checker accepting the direct form is the crack, not the workaround.
- **Keep every declaration and constructor on one line.** Enums, record
  constructions, and event declarations; a multi-line layout fails with a
  generic expression error, not a layout error.
- **Put flags before the source path, always.** `--events` after the source is
  parsed as another source file.
- **Fuel grows O(rows) per event.** Measured 139 fuel on event 1, 295 by event
  11; the audit corroborates 139 → 4874 over 5000 events and 2.7 s total. Long
  traces are quadratic overall. Classroom-scale volume is fine; this is a real
  cost-model observation for the projection tier.
- **Unknown variants give great diagnostics; payload errors give bare ones.**
  Test payload shape deliberately (wrong type, missing field, extra field) —
  the harness will not localize the failure for you.
- **State is not observable on the run door.** `run --events` prints event
  outcomes plus `drained/settled`, never the final state; state verification
  needs a throwaway Go probe or a serve/metrics path. Do not assume stdout
  proves the fold.

## Metrics

**Fixture shape.** 259 lines, 22 declarations, 4 `field_checks`, 1 unproven
claim (`init establishes spine_consistent`).

| Handler | Contract lines (`requires`/`ensures`) | Field-check rows |
|---|---|---|
| `bump_row` | 0 | 2 (`mastery`, `interval_idx`; construction line 169) |
| `on_judged` | 0 | 2 (`mastery`, `interval_idx`; construction line 207) |
| `on_timer` | 0 | 0 |
| `init_state` / helpers | 0 | 0 |
| runloop `invariant` | 1 declared claim (unproven) | — |

No handler carries `requires`/`ensures`; the only contract claim is the
runloop invariant.

**Door wall-clock.** `check` 18–24 ms over three runs (20/24/18); `run` 18–22
ms over three runs (20/22/18), 11-event trace. The audit's 5000-event trace is
2.7 s, consistent with O(rows) per event.

**Refusal inventory.** Prior = the seven carried from recon/build (verbatim
where retained this pass); New = finish/audit. "Actionable" means the message
alone tells you what to change.

| # | Diagnostic (verbatim or closest retained form) | Actionable? | Classification |
|---|---|---|---|
| P1 | `runloop inbox \`SpineMsg\` has no arm for variant \`Timer\`` + hints (`the dispatch is total…`, `add \`when SpineMsg.Timer(...)…\``, `declared variants: Judged, Timer`) | yes | checker limit |
| P2 | `expected \`with <name>: <CapType>, ...\`` (`found \`{\``) | yes | grammar gap |
| P3 | `expected an expression` (`found end of line`) at the split constructor line | no | grammar gap |
| P4 | `expected an expression` (`found \`and\``) | no | grammar gap / doc drift |
| P5 | `type mismatch: got Map<String, Int>, want List<T>` + `a comprehension iterates a \`List<T>\`` | yes | checker limit |
| P6 | `runloop event payload has type \`V\`, which is not event-bindable` (exit 4, no hints) | no | runtime limit |
| P7 | `belay run: read --events: open --events: no such file or directory` (exit 1) | no | agent error / doc drift |
| N1 | `E_RUNTIME-1` `value of type MasteryState is not callable` after `check` `ok:true` | no (the check lies) | checker limit (High) |
| N2 | `runloop event payload is not an Int: <nil>` (exit 4) | no | runtime limit (diagnostic gap) |
| N3 | none; `event: Judged err …` lines, 1024 ok / 76 err, exit 0 | no | runtime limit (exit semantics) |
| N4 | `drained: 0` / `settled: 0` under `run --events` | n/a | doc drift |
| N5 | none; `score` bound at line 193, passed at 257, read nowhere | n/a | doc drift (design divergence) |

**Reuse rate (judgment, not measured).** ≈45% structural reuse from
`it5_cadence_loop.belay` and `report.belay`: the header scaffold (`on inbox`,
`capacity 4096`, `drain at_most(8192)`, `with record: DbCapability`), the
`Timer` variant, the `Result<State, Error>` handler signature, and the
per-role `Principal` convention came from the cadence loop; `report.belay`
supplied the `Principal<Student> | Principal<Teacher>` and "a Result binds and
passes" style, though its scoped `DbCapability` shape was deliberately not
copied. The domain logic (ladder, band, mastery delta, retention queue) is new.

**Invariant honesty.** 1 unproven claim; reason verbatim:
`citation enforced at belay proof`.

**Proof-door handoff (second confirmed crack).** `belay proof` on BOTH runloop
fixtures (`apsis_spine`, `it5_cadence_loop`) prints
`proof: nothing considered (no contract claims or laws in the input)` while
`check` records the runloop-invariant claim as `citation enforced at belay
proof` — the handoff gap is class-wide (issue (i); now confirmed on both
fixtures).

**Design-note accuracy.** R1–R4 survived as recorded: R1 wire `verdict: Int`
with enum dispatch, R2 comprehension due-scan, R3 queue bound as runtime guard
(not a type refinement), R4 invariant unproven-by-design. New reconciliations
beyond R1–R4:

- **Queue-drain-on-surface is a fixture-made decision.** `on_timer` sets
  `queue_next = [r for r in st.queue where r.due_at > now]`, dropping due rows;
  a row re-enters at the next `Judged` (the `in_queue` miss pushes `fresh`).
  Design note §3 did not specify drain-on-surface. Recorded for the note
  amendment, which the lead is doing separately.
- **Map-comprehension absence** forced the `List<MasteryRow>` fallback.
- **Single-line constraints** shaped every declaration and constructor.
- **`with` is mandatory** even when no capability is named.
- **Score divergence:** "verdict+score" in §4 became verdict-only in the
  fixture.

**State-transition verification.** The run door does not print state, so these
are fold-derived and corroborated by per-event `ok`/`err` (the audit used a
throwaway Go probe for direct state observation).

| Scenario | Events | Result (derived) |
|---|---|---|
| A — one correct | `Judged(verdict=0)` | mastery 12, band 0, interval `3d`, `due_at = judged_at + 3d`, `surfaced=false` |
| B — eight correct, same key | 8 × `Judged(verdict=0)` | mastery 96, ladder `0,0,0,1,1,2,2,3`, band 3, interval `9w`, `due_at = last_judged + 9w` |
| C — partial / incorrect / timer | `Judged(verdict=1)` on a fresh skill; `Judged(verdict=2)` on another; `Timer(now)` past all due dates | partial +6 (mastery 6), incorrect +0 (mastery 0); `Timer` marks due rows `surfaced=true`, drops them from `queue`, `surfaced_count += due.len()` (10 in the 11-event probe) |

## Language/repo issues filed from this dogfood

- **(a) chained field-then-method dotted calls — High.** `r.xs.len()` fails at
  runtime on **plain records** while `belay check` accepts it — `E_RUNTIME-1`
  `value of type Rec is not callable` (exit 4), col points at the base
  receiver; the runtime loses the intermediate `r.xs` (`interp.go`
  evalCall/dispatch mechanism). Bare `xs.len()` and sequential let-binding both
  run clean. Broader than the documented Low/S1-F2 open item; check-soundness /
  fail-closed (rule 10) candidate.
- **(b) run-door exit-code semantics on handler refusal — High.** `run
  --events` exits 0 when every event was refused; decide whether any `err`
  should make the process nonzero (and how `serve` signals the same).
- **(c) bare payload diagnostic — Medium.** Wrong/missing event field gives
  exit 4 with no code, line, field name, or hints; align it with
  `E_RUNTIME-1`.
- **(d) enum payload binding in traces — Medium (named future, R1).** Wire
  enums must be encoded as Int today; `bindEventPayload` should take the enum.
- **(e) map comprehensions — Medium (named future).** Needed for a natural
  `(student, skill)` index; `List` fallback is a scale tax.
- **(f) state observability on the run door — Medium.** `LoopOutcome` carries
  no final state; verification required a throwaway Go probe.
- **(g) single-line grammar constraints — Low (ergonomics).** Enum payloads,
  constructors, event declarations; the parse error does not name the rule.
- **(h) `with`-clause mandatory for pure loops — Low (form friction).** A
  declared-but-unused grant is required by the form.
- (i) check→proof handoff: the runloop invariant claim check records never reaches belay proof ("nothing considered") and is not runtime-evaluated — the honesty mechanism's citation has no consumer yet. (audit finding R7) — **High**.

## Verdict

Yes — the dogfood lane supports the claim, with named cracks. The shape works:
one closed handler loop over a durable event stream, pure `(state, event)`
transitions, exact replay, declared field checks, and an honest unproven
invariant all landed on the first real workload without new language surface.
The doors agree except for **two semantic cracks** — the check/runtime
dotted-method divergence (a check-green expression the runtime cannot call) and
the run door's exit-0-on-refusal — plus three narrower disagreements: the bare
payload diagnostic, `drained`/`settled` being unreachable on the gym door, and
the `score`-in-mastery divergence from the design note. Named futures:
enum payload binding, map comprehensions, state observability on the run door,
exit-code semantics on handler error, and score-in-mastery. None of these
blocks the reference workload at classroom scale; each is a place where the
next agent should not have to rediscover the trap.
