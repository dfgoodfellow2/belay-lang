# Pass 9 — consolidated register (surfaces landed since pass 8)

Repo `Personal/belay` @ `fc5e68b7` (main). Scope: the deltas since pass 8 — the runloop-laws arc (39579d9, 206a00b, 59892e1), the trace-pin arc (ea11b87, 9b3dffd, 93e8676), the ergonomics arc (f10038f, 9b104dc, fde3e85), the report chain (1eaa58f, fc5e68b), and the three "also" commits (c27134d, c7739ae, 3ebf4c9). Discipline: design-as-ratified behavior is not a finding; every CONFIRMED has an exact repro or exact file:line evidence.

## Ranked findings

| # | ID | Sev | Status | One-line |
|---|---|---|---|---|
| 1 | P9-PD-1 | **High** | **CONFIRMED (empirical)** | `belay proof` never consumes the runloop claims — `citation enforced at belay proof` is unenforced; the proof gate exits 0 with the induction unconsidered (spine repro verbatim in §Empirical) |
| 2 | P9-RL-1 | **High** | **CONFIRMED (empirical, corrected mechanism)** | `in_range`'s argument order is split: the implementation (interp runtime, all three provers) computes `a <= b < c` while conditions.go/GRAMMAR teach `(value, lo, hi)` — doc-conformant invariants are silently weaker predicates, proven at check AND belt-passed at run, with NO backstop |
| — | P9-RL-2 | — | **WITHDRAWN (probe)** | Identifier capture does NOT reproduce: the payload is inserted verbatim and construction args are never locals-resolved; the capture fixture is honestly `unproven` |
| 3 | P9-TP-x | Medium | CONFIRMED (code analysis) | The compiled ensures evaluator is a SUPERSET of the interpreter's — build green on a shape the run door refuses E_PIN_ENSURES (the mirror of the documented predicate-call divergence) |
| 4 | P9-TP-y | Medium | **CONFIRMED (empirical)** | `belay check` refuses `pin "../escape.pin"` but `belay pin --update` writes the record one level ABOVE the source dir (verbatim repro in §Empirical) |
| 5 | P9-RL-3 | Low/Med | CONFIRMED (code analysis) | `env.bad` → vacuous `claimTrue`: contradictory field invariants on the state record prove every arm obligation |
| 6 | P9-TP-z | Low | CONFIRMED (code analysis) | ServeLoop's drain loop appends `out.Events` but not `out.States` — a latent index misalignment no current consumer hits |
| 7 | P9-TP-1 | Low | CONFIRMED (code analysis) | tracepin.Parse accepts unknown extra keys on event lines (strictness gap; Encode side is strict) |
| 8 | P9-ASAN | Low | CONFIRMED (code analysis) | The ASan gate (backend/asan_test.go) covers Identity/Foreign/RC/Session only — bel_rt_min/max, bel_list_min/max, and the TP-3 ensures evaluator have no sanitizer presence |

## Pre-existing source note (out of scope, in-scope-adjacent)

The wrong-order `in_range` encoding in P9-RL-1 was **copied** from pre-existing pass-9-out-of-scope code:

- `check/fieldclaim.go:836-844` — the field-claim relation table encodes `arg(0) <= arg(1) < arg(2)` with `arg(0)=lo` — the same wrong order.
- `check/vc.go:1710-1714` — the SMT encoding emits `(and (<= args[0] args[1]) (< args[1] args[2]))` — likewise.

The ratified signature is `in_range(value, lo, hi)` (`syntax/conditions.go:52` — `ArgName: []string{"value", "lo", "hi"}`; `docs/GRAMMAR.md` "in_range(value, lo, hi)"; `interp/interp_test.go:804-805`: `in_range(1, 5, 5)` → 0, i.e. `5 <= 1` is false). Both old sites encode the value as the LOWER bound. The new `runlooplaw.go` copy is in-scope and must be fixed; the two old sites carry the same unsoundness for field claims and should be fixed in the same batch (their mitigations differ: field claims get a runtime FieldCheck emission; runloop-law receipts get only the runtime invariant belt, which runs only when the loop actually executes).

## Findings (detail)

### P9-RL-1 — High — `in_range` prover relation order is wrong (unsound: proves what the belt refutes)

- **File:line**: `check/runlooplaw.go:364-372` (`bodyArgRelations`, case `in_range`): `lo, x, hi := arg(0), arg(1), arg(2)` then relations `arg0 <= arg1` and `arg1 < arg2`.
- **Issue & evidence**: The declared order is `(value, lo, hi)`. The adapter therefore encodes `value <= lo && lo < hi` instead of `lo <= value && value < hi`. Folded through `decideRunloopPreservation` (runlooplaw.go:148-166), invariant `in_range(s.open, 0, 100)` with a handler reconstruction `Desk(open: p)` (p negative) folds to relations `-5 <= 0` and `0 < 100` → `claimTrue` → `ClaimProven` at `belay check`, while `interp/runloop.go:334-351` (`runloopInvariant`) evaluates the real invariant over the replayed state and fires `E_RUNLOOP_INVARIANT`. This is exactly the dotted-call class (check says yes, run says no) the audit hunts.
- **Fraud enabled**: a per-arm preservation receipt that says "proven" for a state the invariant forbids; a committed record that never exercises the violating state keeps the program green forever; a reviewer reading the Claims table over-trusts the induction.
- **Fix shape**: encode `(value, lo, hi)` as `{op: "<=", left: arg(1), right: arg(0), noNegate: true}` and `{op: "<", left: arg(0), right: arg(2), noNegate: true}`; add a corpus negative whose committed digests exercise the violating state so the belt (not just the check) is pinned; fix the two pre-existing sites in the same batch.

### P9-RL-2 — High — identifier capture between the invariant fn's locals and the handler payload

- **File:line**: `check/runlooplaw.go:148-166` (`decideRunloopPreservation`) + `foldRunloopExpr` (`runlooplaw.go:173-231`, the `locals` map) + `foldFieldChain`.
- **Issue & evidence**: `locals[st.Name] = foldRunloopExpr(st.Value, param, payload, locals)` binds the INVARIANT fn's `let` names; `foldRunloopExpr`'s SymExpr case returns `locals[x.Name]` for any matching symbol — including free identifiers inside the handler's payload, which were never in the invariant's scope. Repro shape: invariant `fn inv(s: Desk) -> Bool { let amt = 0; s.open >= amt }`, handler `fn place(s: Desk, p: Int) -> Result<Desk,E> { let amt = p; Result.ok(Desk(open: s.open + amt)) }` — the folded body's `amt` resolves to the invariant's `0`, so the obligation `open >= 0` is proven while the actual reconstruction builds `open = s.open + p` with unbounded `p`.
- **Fraud enabled**: same as P9-RL-1 — a false "proven" receipt; the runtime belt catches it only when a replay exercises the violating state.
- **Fix shape**: alpha-rename the invariant fn's locals to fresh names before substitution, or (cheaper, honest) collect the payload's free identifiers; if any ∈ invariant locals, return `claimUnknown` naming the capture ("the reconstruction reuses a name the invariant body binds").

### P9-TP-x — Medium — the compiled ensures fragment is a SUPERSET of the interpreter's (build green, run refuses)

- **File:line**: `backend/runloop.go:492-592` (`emitLawExpr`: supports `LitBool`, `NotExpr`, `NegExpr`, arithmetic, `and/or/implies`, and arbitrary dotted field chains via `bel_get_field`) vs `interp/records.go:348-440` (`evalClaimBool`/`evalClaimInt`: no `LitExpr` bool case, and `bindLawState` (`interp/lawstate.go:60-69`) binds only TOP-LEVEL record fields, so a nested `d.inner.x` claim is unresolvable).
- **Issue & evidence**: TP-3's commit message claims "parity holds in the shared claim fragment." The fragments are not equal: a law claim `true and d.open >= 0` or `d.inner.open >= 0` passes `belay build` (no E_BUILD) but the run door (`cmd/belay/replay.go:96-105` → `interp.EvaluateLawOnState`) fails with E_PIN_ENSURES "outside the concrete evaluator". Fail-closed, but the two doors disagree about what is checkable, and TP-3's documented boundary ("a shape outside the fragment is refused at build") is false in this direction.
- **Fraud enabled**: a program that compiles and ships while its own committed-ensures check never runs on the interpreter path; CI parity claims (run-door verdict == compiled verdict) break.
- **Fix shape**: either extend `bindLawState`/`evalClaimInt` to the compiled fragment (nested chains, bool literals) or tighten `emitLawExpr` with an explicit intersection list; add a shape-by-shape parity test (the pin_build_test.go harness already runs both doors).

### P9-TP-y — Medium — `belay pin --update` writes outside the source directory

- **File:line**: `check/runloop.go:272-277` (`checkRunloopPin` returns early when `c.generatingPin`, skipping `pinRecordPath`'s absolute/escape validation) + `cmd/belay/pin.go:209-214` (`pinRecordPathFor`: `filepath.Join(filepath.Dir(sourceName), filepath.Clean(pin))` — `Clean` does not refuse `..`).
- **Issue & evidence**: a source declaring `pin "../escape.pin"` passes `belay pin --update` (generation skips the pin rows entirely, including the path row) and the verb writes `../escape.pin` — outside the source directory. The check door itself would refuse the same spelling on the next `belay check` (`pinRecordPath`, runloop.go:350-362), so the repo is left with a record the check door rejects. The run door (`cmd/belay/replay.go:17-24`) and build's default-bake (`cmd/belay/build.go`) join the pin path with no escape check either — they are protected only by check running first (door order), not by validation.
- **Fraud enabled**: a build tool writing outside its own directory — a shared record (e.g. the spine pin) can be overwritten from a nested fixture; the check door's "a pin is a sidecar" guarantee is bypassed by the one verb that creates records.
- **Fix shape**: validate the pin spelling (Clean + no `..` + not absolute) in the syntax/check layer unconditionally, including during `generatingPin`; keep only the presence/format/coverage rows skip-on-generate.

### P9-RL-3 — Low/Med — `env.bad` → vacuous `claimTrue`

- **File:line**: `check/runlooplaw.go:270-273` (`decideBody`: `if p.env.bad { return claimTrue }`) + `check/fieldclaim.go:244,271-274` (`boundEnv.bad` = contradictory assumption set, on which "every claim is vacuously true").
- **Issue & evidence**: two independently-green field invariants on one state record (e.g. `open >= 0` and `open <= -1`) set `lo=0, hi=-1` → `bad` → every arm obligation ClaimProven. Inherited from `fieldclaim.go:852` (same pattern in the pre-existing decide), so the mechanism is not new; the new stake is that runloop obligations get "proven" receipts. Construction-time field checks fail at run, so the loop can never actually run green — the fraud window is the check receipt itself.
- **Fix shape**: in `decideRunloopPreservation`, treat `env.bad` as `claimUnknown` naming the contradiction (the belt does not need the vacuous shortcut); or jointly-check a record's field invariants at declaration time.

### P9-TP-z — Low — ServeLoop drain loop does not append `out.States`

- **File:line**: `interp/runloop.go:282-300` — the drain loop appends `le` to `out.Events` but not `state` to `out.States`; `RunLoop` (`runloop.go:211-213`) appends both, and the doc on `States` says "index-aligned with Events."
- **Issue & evidence**: in serve mode, `len(out.States) < len(out.Events)` after any drained event. No current consumer (pins never touch serve — SkipPin), but the loop-doc alignment invariant is broken and the next consumer of States inherits a trap.
- **Fix shape**: append the (unchanged or folded) state in the drain loop, mirroring RunLoop; add the alignment assertion `runPin` already has (`cmd/belay/pin.go:131-139`) as a debug seam.

### P9-TP-1 — Low — tracepin.Parse accepts unknown extra keys

- **File:line**: `tracepin/record.go:103-134` — each line is first decoded into `map[string]json.RawMessage` (only `final` is checked for exclusivity), then into `Event`; unknown keys are silently ignored, and duplicate JSON keys resolve last-wins.
- **Issue & evidence**: a hand-edited event line `{"variant":"Placed","state":"<64hex>","index":0,"smuggled":1}` parses. All downstream consumers (check rows, run compare, build bake) read only the declared keys, so nothing is corrupted — but the format's "hand edit is visible" story weakens, and a future consumer keying on an unknown key would inherit attacker-controlled data.
- **Fix shape**: after decoding into `Event`, re-check `len(obj) == expected keys` (variant/index/state/fields) and refuse extras, mirroring the final-line exclusivity check.

## Landed-clean verdicts (as far as reading shows; no finding)

- **The runtime invariant belt** (206a00b): fail-closed, names loop/arm/variant, runs after every `ok` fold in BOTH driving modes via the shared `runloopStep`; no-invariant means no belt honestly.
- **The run-door replay compare** (9b3dffd): first-divergence shape with index/arm/exact delta; the final-digest row exists; run never writes the record; the `--events`-absent path replays the committed record and still recomputes digests fresh, so a hand-edited digest fails. The `pin --update` accounting-alignment check (`pin.go:131-139`) is honest internal-defect reporting.
- **pin --update ordering**: ensures evaluation happens BEFORE the write (`pin.go:156-172`) — a violating regeneration leaves committed bytes untouched. The record is the only file the verb writes.
- **The compiled ensures belt** (93e8676, scheduler.c:846-869): a false verdict is E_PIN_ENSURES, same process-stop class as the runtime invariant; the live host never calls it — serve pays nothing for a pin; the bake fallback is a separate seam (explicit --events wins), never a silent drop.
- **Serve SkipPin** (9b3dffd, cmd/belay/serve.go): a deliberate, documented design ruling — pins are gym artifacts, the live --loop-events stream is the only input, and CI's run door still verifies. Not a finding. (P9-RL-1's belt, note, runs on serve too — the invariant is not skipped, only the pin surface.)
- **The digest core** (`tracepin/record.go`): domain-separated sha256 over the canonical rendering; lowercase-64hex shape enforced on every event and on final; contiguous indices from zero; exactly one terminal final line with nothing after it.
- **The per-arm decomposition itself** (39579d9): the honest-unproven paths (no direct `Result.ok(payload)`, dispatch-final, opaque shapes) stay unknown and name the arm — the only dishonesty found in the file is P9-RL-1/RL-2/RL-3 above.

## Empirical section (verbatim)

### PD-1 — the proof door does not consume the runloop claims (CONFIRMED)

`belay check testdata/apsis_spine.belay` (exit 0), trailing JSON `claims` array — the runloop rows ARE recorded at check:

```
{"function":"apsis_spine","claim":"init establishes spine_consistent","line":308,"col":1,"status":"unproven","reason":"citation enforced at belay proof"}
{"function":"apsis_spine","claim":"ensures spine_consistent(new_state) [runloop apsis_spine arm Judged -> on_judged]","line":308,"col":1,"status":"unproven","reason":"the handler has no direct `Result.ok(payload)` to substitute; the reconstructed state is opaque"}
{"function":"apsis_spine","claim":"ensures spine_consistent(new_state) [runloop apsis_spine arm Timer -> on_timer]","line":308,"col":1,"status":"unproven","reason":"outside the z3-free reconstruction fragment (opaque state field or call)"}
```

`belay proof testdata/apsis_spine.belay` (exit 0) — the runloop rows are ABSENT:

```
PROVEN    program law ladder_ascending: 259200000 < 604800000
PROVEN    program law ladder_ascending: 604800000 < 1814400000
PROVEN    program law ladder_ascending: 1814400000 < 5443200000
PROVEN    program law mastery_delta_ascending: 0 <= 6
PROVEN    program law mastery_delta_ascending: 6 < 12
PROVEN    program law band_thresholds_ascending: 40 < 70
PROVEN    program law band_thresholds_ascending: 70 < 90
proof: 7 proven, 0 unknown, 0 violated, 0 vacuous
```

Root cause: `Project.Prove` (`check/project.go:919-1047`) appends `res.Claims` only from (1) fn-like decl VCs, (2) `appendLoopBoundClaims`, (3) impl methods, (4) impl laws, (5) law reports. `RunloopDecl` is not fn-like (`d.fn == nil`), and the checker's `contractClaims` (check `Result.Claims`) are never consumed. The reason string "citation enforced at belay proof" (`check/runloop.go:74-81`) is a promise the proof door does not keep. **Fraud**: the CI proof gate is green on a program whose runloop induction was never considered; a developer reading `check`'s claim rows believes z3 enforced the citation at `belay proof`. **Fix shape**: map the runloop ContractClaims into `res.Claims` (as an honest `unknown` verdict class, or generate per-arm VCs for the reconstruction fragment), or change the reason string to name where enforcement actually lives (`belay run`'s runtime belt) — the text and the gate must agree.

**Generalization — the class is door-consumption, not runloop-specific.** The spine's EG-3 min/max summary claims (`{"function":"min","claim":"ensures min(a, b) <= a and min(a, b) <= b","status":"proven","reason":"decided by the two-case total-order split"}`) are builtin-summary claims recorded at check and likewise absent from `belay proof` (proof printed exactly 7 claims, all laws). `Project.Prove` consumes fn-like VCs, loop-bound claims, impl methods, impl laws, and law reports — never `Result.Claims`. Affected kinds: (a) **runloop per-arm obligations + init-establishes** — the only ones that CITE the proof door ("citation enforced at belay proof"), High; (b) **builtin summary claims** (min/max) — proven at check, invisible at proof, so the proof door's totals under-report what check already decided, no false citation, Lower; (c) field-claim advisories — same invisibility. The fix should be one consumption seam, not a runloop special case.

### P9-RL-1 — CONFIRMED: the in_range order split (corrected mechanism)

**Correction of the original claim.** The original mechanism ("the prover proves what the belt refutes; check-yes/run-no") is **REFUTED and withdrawn**: the per-arm prover (`runlooplaw.go:364-372`), the interp runtime (`interp/interp.go:923-937`: `lo=intArg(0), x=intArg(1), hi=intArg(2)` → `lo <= x && x < hi`), the SMT encoding (`check/vc.go:1714`), and the field-claim relations (`check/fieldclaim.go:836-844`) all implement `in_range(a, b, c)` as `a <= b < c` **consistently with each other** — the belt and the prover agree. The defect is that all four implement `(lo, x, hi)` while the declared surface is `(value, lo, hi)`: `syntax/conditions.go:52` (`ArgName: []string{"value", "lo", "hi"}`), `docs/GRAMMAR.md` ("in_range(value, lo, hi)"), and the named-arg machinery (wave-3 F4: `in_range(value: n, lo: lo, hi: hi)` is accepted, position 0 named `value`). **Fraud**: an author following the docs writes an invariant that forbids a range; the machine enforces a different, weaker predicate (`value` is silently treated as the lower bound, `lo` as the tested value), with a ClaimProven receipt at check, a belt that passes the forbidden state at run, and no disagreement anywhere to expose it. The fresh pass-9 code propagates the wrong order into a NEW surface (per-arm obligations), and the receipt amplifies the doc trap.

**Valid evidence (rig at /tmp/opencode/p9rl1/; fake-digest records — check does not replay, only the 64-hex shape is validated).**

rl_green.belay — invariant `in_range(d.open, 5, 100)` (reads per docs as "5 <= open < 100"), handler unconditionally builds `Desk(open: 3)`:

```
belay check rl_green.belay        -> exit 0 (GREEN)
{"file":"rl_green.belay","decls":7,"ok":true,..."claims":[
 {"function":"loop","claim":"init establishes desk_ok","line":34,"col":1,"status":"unproven","reason":"citation enforced at belay proof"},
 {"function":"loop","claim":"ensures desk_ok(new_state) [runloop loop arm Bump -> bump]","line":34,"col":1,"status":"proven"}]}
```

Run door (`belay run --events green.jsonl rl_green.belay`, trace payload n=1):

```
runloop: loop
event: Bump ok fuel 4 principal -
drained: 0
settled: 0
state: Desk{open: 3}
{"id":"E_REPLAY_DIVERGENCE-1",...,"message":"runloop `loop` replay diverges from pin record `rl_green.pin` at event 0 (`Bump`)",...}
run exit: 2
```

The belt did NOT fire: the replay folded `Desk{open: 3}` as ok — the runtime's `in_range(3, 5, 100)` is TRUE under the implementation order (`3 <= 5 && 5 < 100`). The only refusal is the fake-digest compare. So check says PROVEN and the belt says ok for a state the documented invariant forbids; there is no backstop.

**Data-integrity correction.** The earlier probes rl_inrange, rl_t1, rl_t2, and rl_named were **INVALIDATED**: chained `sed` substitutions silently failed to match (the files remained the is_at_least control), so their "E_COUNTEREXAMPLE" results are correct is_at_least behavior, not in_range data. Only rl_green (positional, payload 3) and rl_named2 (named-arg, payload -5 → E_COUNTEREXAMPLE, mechanism unresolved) are valid in_range probes.

### P9-RL-2 — WITHDRAWN (the capture does not reproduce)

Fixture /tmp/opencode/p9rl2/cap.belay: invariant `fn desk_ok(d: Desk) -> Bool { let amt = 0; is_at_least(d.open, amt) }`, handler `fn bump(...) { let amt = n; Result.ok(Desk(open: d.open + amt)) }`:

```
{"function":"loop","claim":"init establishes desk_ok",...,"status":"unproven","reason":"citation enforced at belay proof"}
{"function":"loop","claim":"ensures desk_ok(new_state) [runloop loop arm Bump -> bump]",...,"status":"unproven","reason":"outside the z3-free Boolean/linear fragment (opaque state field, method call, or unbounded term)"}
check exit: 0
```

The re-trace is confirmed: `foldRunloopExpr` inserts the payload verbatim at the `param` site (`runlooplaw.go:181-182`) and never re-scans it; `foldFieldChain`/`constructionArg` (`runlooplaw.go:237-264`) return construction args verbatim without consulting the invariant's `locals` map; the payload's free identifiers hit `linBody`'s empty scope → unknown → honest. The only theoretical capture (payload as a bare SymExpr whose name matches an invariant local) cannot typecheck: the payload must be the declared state (record/enum), so it is never a bare symbol. WITHDRAWN; no fix needed.

(Side observation recorded while building the fixture: body-value comparisons like `d.open >= amt` are not part of the body grammar at all — bare AND parenthesized forms are E_PARSE ("only a final expression can stand alone"; "expected `)`") — comparisons exist only through the condition verbs. Relevant context for P9-RL-1: the doc-order trap lives in the verb table, not in operator syntax.)

### P9-TP-y — CONFIRMED: pin --update writes outside the source directory

Fixture /tmp/opencode/p9tpy/src/esc.belay declares `pin "../escape.pin"`. Same spelling, two doors:

```
belay check src/esc.belay
  [{"id":"E_PIN_MALFORMED-1",...,"message":"runloop `loop` pin record `../escape.pin` is malformed: `../escape.pin` escapes the source directory",...}]
  check exit: 2

belay pin --update --events trace.jsonl src/esc.belay
  pin: loop
  source: b51c912eebad6367e64b0de91530b0abca42679156f5da07d57bcc7f21bf7485
  record: escape.pin          <- Clean-collapsed; the escape is invisible in the manifest
  events: 1
  final: 2d46b1f9c321575b35aa16596addf7a1238b2baab493bc1d3c3a4e31abd1eeb7
  pin exit: 0

find: /tmp/opencode/p9tpy/escape.pin   <- landed one level ABOVE the source dir (src/esc.belay)
```

Mechanism (code): `checkRunloopPin` returns before `pinRecordPath` when `c.generatingPin` (`check/runloop.go:272-277`), and `pinRecordPathFor` (`cmd/belay/pin.go:209-214`) does `filepath.Join(dir, filepath.Clean(pin))` with no `..` refusal. The check door's own "a pin is a sidecar" rule is bypassed by the one verb that creates records, and the verb's manifest hides the escape behind `filepath.Clean`. **Fraud**: a fixture (or an agent-editable source) can direct the record write outside its directory — overwriting a shared record such as the spine pin, or planting a file anywhere the writer can reach. **Fix shape**: validate the pin spelling (absolute/`..` refusal) in the syntax/check layer unconditionally — including during `generatingPin` — so the verb inherits the same row; keep only presence/format/coverage skip-on-generate.

### P9-RL-1 — the named-arg settle (decisive matrix)

Clean rig /tmp/opencode/p9rl2/ (heredoc-written fixtures, content verified before each run; fake-digest records):

| fixture | invariant (source) | constructed open | real (value,lo,hi) | check verdict | belt |
|---|---|---|---|---|---|
| pos_a | `in_range(d.open, 5, 100)` | 3 | FALSE | **proven (GREEN)** | **passes open:3** (replay ok; only the fake-digest divergence fired) |
| pos_b | `in_range(d.open, 0, 100)` | 3 | TRUE | **violated (refused)** | n/a — run checks first, exits before replay |
| named_a | `in_range(value: d.open, lo: 0, hi: 100)` | -5 | FALSE | unproven (honest) | **passes open:-5** (replay ok) |
| named_b | `in_range(value: d.open, lo: 0, hi: 100)` | 3 | TRUE | unproven (honest) | not run |

What each result decides:

- pos_a vs pos_b jointly prove the PROVER's positional order is `(lo, x, hi)` — the exact inverse of the documented `(value, lo, hi)` (a doc-order prover would refuse pos_a and accept pos_b; observed is precisely inverted).
- The run door proves the RUNTIME order is the same: `interp/interp.go:923-937` binds `lo=intArg(0), x=intArg(1)`; belt and prover agree with each other and both contradict the documented order — **no backstop anywhere**.
- The named-arg spelling at check is honest `unproven` for both payloads: the named-arg call does not reach `bodyArgRelations` as ordered ints (the fold of a NamedArgExpr-bearing call goes opaque), so the named form silently LOSES prover coverage — an ergonomics gap, not a soundness hole, at check.
- The named-arg spelling at run is NOT honest: the belt binds it positionally (named_a folded `Desk{open: -5}` as ok), so the doc-conformant author's invariant is silently weakened in the enforcing tier. The named-arg layer (`conditions.go:52` `ArgName: {"value","lo","hi"}`, GRAMMAR.md) is the half that is wrong relative to the implementation — or the implementation is wrong relative to it; either way the two halves disagree and every consumer of the documented spelling gets a different predicate than written, in both tiers, with receipts saying "proven".

Verbatim run-door lines:

```
== pos_a (open:3, real FALSE):
runloop: loop / event: Bump ok fuel 4 principal - / state: Desk{open: 3}
{"id":"E_REPLAY_DIVERGENCE-1",...} (fake digest — the ONLY refusal; the belt passed)
== named_a (open:-5, author intent: forbid open<0):
runloop: loop / event: Bump ok fuel 5 principal - / state: Desk{open: -5}
{"id":"E_REPLAY_DIVERGENCE-1",...} (fake digest — the ONLY refusal; the belt passed)
```

## Surfaces 3–5 (EG, RT, and the "also" commits)

### Surface 3 — ergonomics arc

- **EG-1 (with-optional + E_RUNLOOP_CAPABILITY_UNDECLARED): landed-clean.** The refusal is defined (`errors/errors.go:124-128` concept comment, `errors/errors.go:1055-1060` builder) and enforced at both arms that can carry authority: a trailing `LoopHandle<M>` whose message is not the loop's inbox or is ungranted (`check/runloop.go:195-213`) and a trailing capability no grant satisfies (`check/runloop.go:215-230`). The with-optional grant collection (`check/runloop.go:84-107`) feeds the same coverage loop, so dropping `with` cannot silently widen a handler's authority — the grantTypes set is empty and every trailing capability is refused. The negative fixture (eg1_capability_undeclared) pins the refusal.
- **EG-3 (scalar/List min/max): landed-clean, one Low.** The scalar pair resolves through `evalScalarBuiltin` → `orderLess` (`interp/interp.go:760-806`): Int and String byte order, mixed-type arguments refused loudly with the fragment named, anything else refused ("a user Ordered type needs a compiled comparison") — no silent fallback. The C side (`backend/runtime/runtime.c:2589-2597`) delegates to `bel_lt`, which is String-aware (`bel_str_cmp`), so `min`/`max` over String is consistent across tiers; `bel_list_min/max` (`runtime.c:3475-3502`) keep the existing `Result.err(LookupError.empty)` for empty lists on both sides. The interp List aggregate (`interp/collections.go:217-273`) generalizes to the same Ordered fragment with the same empty semantics. The summary claims + ClaimProven receipts exist at check (spine claims array) — and, per the PD-1 generalization, do not reach the proof door (Lower, no false citation). **The Low (P9-ASAN):** the sanitizer gate `backend/asan_test.go` (346 lines) exercises only the Identity, Foreign, RC, and Session surfaces (`TestASanIdentitySurface`/`ForeignSurface`/`RCSurface`/`SessionSurface`, `asan_test.go:155-334`) — `bel_rt_min/max`, `bel_list_min/max`, and the TP-3 compiled ensures evaluator (the `bel_get_field` chains in the emitted wrapper) have no ASan presence; their coverage is Go-level differential/scheduler tests only. The String list path (the audit's named concern) is memory-safe by construction in reading, but unproven under the sanitizer.
- **EG-2 (parser widening): noted as NOT deep-audited.** The commit message states the widening is scoped to exactly three bracket positions (enum payload lists, constructor argument lists, when-arm event declarations) with statements excluded and a named refusal for the premature-break case (eg2_premature_break fixture pins it). The corpus doors (eg2_multiline, eg2_premature_break) pin the green and the refusal; no audit probe was run against the widening this pass.

### Surface 4 — the report chain (RT-1, RT-3)

- **RT-1 (the projector + projection==fold parity): landed-clean.** `TestReportProjectionEqualsFold` (`cmd/belay/report_parity_test.go:19-81`) is a genuine field-by-field parity, not a digest-only check: the projector's final rendering must equal `interp.Render(out.State)` (`:24-26`), every projection row must equal the fold-derived row on student/skill/mastery/band/dueAt/surfaced (`:46-56`), the freshness markers are wired to the committed pin's event count and final digest (`:28-42`, `:75-80`), the sqlite round-trip is re-verified (`:61-80`), and `TestReportProjectionCorruptionIsDiscarded` (`:86-117`) pins the recovery discipline — a mutated row fails parity with "discard and regenerate" and is **never silently repaired** (`:106-116` asserts the corrupt row survives). Honest.
- **RT-3 (the report stage): landed-clean.** `TestReportStageReadsGeneratedProjection` (`cmd/belay/report_stage_test.go:21-93`) runs the full chain — log → fold → projection sqlite → the unchanged go.sqlite foreign → typed `StudentReport` route — with three personas: the student reads its own row with every value asserted against the fold (`:47-58`), the teacher reads through the school scope (`:61-67`), and the **admin outside the route's allowed roles is refused `Result.err(ReportError.Forbidden)`** — the explicit role check, "a receipt is not a boundary" (`:69-92`). One documented caveat (in the test itself, `:70-72`): the admin verdict is asserted at the interpreter boundary rather than through the CLI because the CLI's non-Reply error mapping would render a typed err as a 500 — a display-layer seam, not a boundary hole.

### Surface 5 + the "also" commits — regression coverage: substantive

- **c27134d (dotted-call fix):** pinned at all three tiers — `check/chained_test.go` (58 lines), `interp/chained_test.go` (95 lines), and the compiled differential fixture `backend/testdata/differential/chained_calls.belay` wired into `backend/differential_test.go`. The fix's contract ("check-green means run-works") is enforced by a differential, not a unit assertion.
- **c7739ae (run-door observability):** `cmd/belay/runloop_gate_test.go` +181 lines pins refused events exiting nonzero with the final state printed; the backend scheduler tests and the spine `run.expect` were updated in the same commit, so the interpreter and compiled verdicts moved together.
- **3ebf4c9 (role reader + badge check):** `check/principal_method_test.go` (65 lines) pins the check-side role row, `interp/principal_test.go` (80 lines) pins the reader, and the differential fixture `backend/testdata/differential/principal_role.belay` pins the compiled tier; the spine fixture was migrated in the same commit so the flagship stays the exemplar.

## Final verdict

| Surface | Verdict | Driven by |
|---|---|---|
| 1 — runloop-laws arc | **REQUEST CHANGES** | P9-PD-1 (High, empirical): the proof gate never sees the runloop obligations; "citation enforced at belay proof" is unenforced; `belay proof` exits 0 with the induction unconsidered. P9-RL-1 (High, empirical): the in_range order split — doc-conformant invariants are silently weaker predicates, "proven" at check and belt-passed at run, no backstop. P9-RL-3 (Low/Med) rides with the prover fix. |
| 2 — trace-pin arc | **APPROVE-WITH-NOTES** | The record format, run-door first-divergence compare, default-bake, and ensures-before-write ordering are honest and fail-closed. Notes: P9-TP-y (Medium, empirical — the verb writes outside the source dir), P9-TP-x (Medium — compiled-superset ensures fragment), P9-TP-1 (Low — Parse extra keys), P9-TP-z (Low — serve drain States). |
| 3 — ergonomics arc | **APPROVE-WITH-NOTES** | EG-1 and EG-3 landed-clean; the note is P9-ASAN (Low) — the new C paths have no sanitizer presence. EG-2 not deep-audited. |
| 4 — report chain | **APPROVE** | RT-1's parity is field-by-field with a corruption-discard discipline; RT-3's foreign/scopes/role gate is pinned end-to-end with the one display-layer caveat documented in the test. |
| 5 — regression coverage | **APPROVE** | c27134d/c7739ae/3ebf4c9 are each pinned at check + interp + compiled tiers. |

## Fix batches (priority order)

- **F1 — PD-1 (High):** give `Project.Prove` a consumption seam for check-side ContractClaims: the runloop per-arm obligations and init-establishes rows (either as honest `unknown` verdicts or as generated VCs over the reconstruction fragment), and the builtin summary claims so the proof totals stop under-reporting. Change "citation enforced at belay proof" to name where enforcement actually lives if the claim is not generated as a VC.
- **F2 — RL-1 (High):** reconcile `in_range` to the documented `(value, lo, hi)` across `interp/interp.go:923-937`, `check/vc.go:1714`, `check/fieldclaim.go:836`, `check/runlooplaw.go:364` — with a corpus usage sweep FIRST (grep testdata/ and docs/ for `in_range` usages and fix every affected fixture), then fixtures pinning the corrected order in BOTH spellings (positional and named-arg), plus deciding whether the named-arg form should reach the prover instead of falling out opaque.
- **F3 — TP-y (Medium):** validate the pin spelling at the verb — absolute/`..` refusal identical to `pinRecordPath` — unconditionally, including `generatingPin`; the manifest must not Clean-collapse an escaping path into a plausible-looking relative one.
- **F4 — ASAN (Low):** extend `backend/asan_test.go` with min/max and ensures surfaces (scalar, List<Int>, List<String>, empty list, and an ensures wrapper over a multi-field state).
- **F5 — the Lows:** P9-TP-1 (Parse refuses unknown extra keys), P9-TP-z (ServeLoop drain appends States), P9-RL-3 (env.bad → claimUnknown in `decideRunloopPreservation`), P9-TP-x (intersect the compiled and concrete ensures fragments or extend the concrete one; shape-by-shape parity test).
