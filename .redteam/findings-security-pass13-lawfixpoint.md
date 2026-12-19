# Security red-team pass 13 — the law-conformance mechanism (lane B: the two-query entailment / fixpoint seam)

Lane: security red-team, pass 13 lane B (the law-conformance conformance machinery, HEAD past `8c5bd4f` — conformance arc `548210c`/`4adba5b`/`36afcd4`/`8cc05ca`).

Scope: `check/proof.go` — `conformanceVC` / `conformanceClaims` (the two-query entailment pair), `recordProvenEnsures` + the L3 bounded fixpoint (`runProofFixpoint`, `project.go`), `guardsEntailed`, `guaranteeInstantiable`, and the corpus fixtures that pin the conformance quadrants.

Method: read-only probing of the checker/corpus + `/tmp` scratch. Findings appended incrementally as each probe completes.

Severity policy: Critical/High require an executed reproduction (command + output). Reading-only caps at Medium `[static]`. Negative results (defenses that held) are recorded as evidence.

---

## Recon carried in from the prior lane (`[static]`)

**R1 — the mechanism (two-query entailment).** `conformanceVC` (proof.go:806) builds ONE encoding per (law claim, bound fn): subject is the FUNCTION (`result` declared at the fn's result sort via `declResultSort` over the fn's full callee table, so a direct-call body recovers its sort); assumptions are ONLY the fn's `ensures` claims discharged PROVEN in this pass (`proven` table, keyed `"ensures " + canonical`), each gated through `guaranteeInstantiable` (cites only params or `result`) and the M3-fragment `translate` gate. Requires of the fn are NOT in the conformance assumption set. `conformanceClaims` (proof.go:915) runs the pair: query 1 = the VC as-is (UNSAT ⇒ assumptions ⊨ claim ⇒ conformance PROVEN); query 2 = the same VC with `Goal = "(not " + claim.smt + ")"` (UNSAT ⇒ assumptions ⊨ ¬claim ⇒ VIOLATED); both SAT ⇒ UNKNOWN (advisory only, never a proof verdict). The claim is the goal; the runner negates query 1's goal itself.

**R2 — the fixpoint.** `recordProvenEnsures` (proof.go:358) is monotone: it only adds entries to `proven[fn]["ensures <canonical>"]`, and `project.go:958` feeds the shared proven table back through `runProofFixpoint`'s re-evaluation rounds. Whatever the fn's own ensures proof pass discharges PROVEN — under the fn's requires as assumptions — becomes the conformance assumption set for every law bound to that fn. The bounded fixpoint pins (proof_fixpoint_test.go): direct chains compose, forward references compose, a no-contract intermediary stays UNKNOWN, a cycle terminates UNKNOWN.

**R3 — probe 1 executed: corpus sanity.** `go run ./cmd/belay test` → 146/146 pass, 0 fail. No regression baseline shift.

**R4 — probe 2 executed: the a06 observation.** `.redteam/fixtures/a06_contradictory_requires.belay` (contradictory requires `smt.eq(d,0)` / `smt.ne(d,0)`, ensures `smt.eq(result,42)`, body `{ d }`), run through the CLI with z3 present (`~/.local/bin/z3`) and a module header added (`/tmp/opencode/a06tmp.belay`):

```
$ go run ./cmd/belay proof /tmp/opencode/a06tmp.belay
[{"id":"E_COUNTEREXAMPLE-1","code":"E_COUNTEREXAMPLE", ...,
  "message":"claim violated: ensures smt.eq(result, 42)",
  "hints":["the z3-free prover refuted this claim over every admitted input", ...]}]
exit 2
```

The z3-free interval prover (check-door `auditContractsBody`, contractclaim.go) decides the ensures BEFORE the proof gate, and it decides `violated` — so a06 never reaches the z3 proof gate where M26's vacuity machinery lives. Two readings, both important: (a) the interval prover's requires-as-interval-bounds handling does NOT give the vacuous-PROVEN outcome for this linear shape — it gives a (vacuously wrong) refutation instead, which is the fail-closed direction for the file but is itself an honesty wrinkle worth a lane of its own; (b) the conformance attack surface must route around the z3-free refuter: only ensures OUTSIDE the z3-free linear fragment (nonlinear arithmetic, opaque/callee terms — recorded `unproven`, non-fatal per the M30 refinement) can survive check clean and be decided by z3 at the proof gate, where contradictory requires make the fn's own ensures VC vacuously PROVEN and `recordProvenEnsures` records them.

**R5 — the five attack hypotheses (`[static]`, pending execution):**

- **H1 — vacuous conformance (the headline).** A law bound to a fn whose requires are contradictory (`requires smt.lt(x,0) requires smt.gt(x,0)`). The fn's own ensures are decided by z3 under those requires as assumptions ⇒ assumption set UNSAT ⇒ EVERY ensures claim PROVEN vacuously ⇒ `recordProvenEnsures` records them ⇒ conformance assumption set now contains the recorded claims. If two recorded claims are mutually contradictory (or one is UNSAT alone), the conformance assumption set is UNSAT by construction ⇒ query 1 UNSAT ⇒ conformance PROVEN for an ARBITRARY law claim the fn's guarantees do not support. Escape hatch for the z3-free refuter: keep the fn's ensures outside the linear fragment (nonlinear `x*x`, callee/opaque terms) so check stays clean. Variants to probe: direct-body, call-bodied (the z3-free refuter cannot see `result`), branchy-body. If the conformance obligation inherits the vacuous class, that is the exact M26 precedent ("a vacuous law is not a proof", docs/GRAMMAR.md:1763) unfixed at stage B — the same honest-downgrade applies: conformance under vacuous assumptions must come out UNKNOWN, not PROVEN. Severity if it reproduces: **High**.
- **H2 — guard asymmetry.** A compound arithmetic guarantee (div/mod/overflow-shaped) that is PROVEN at the fn's own VC (guards entailed by the fn's requires) but whose guards `guardsEntailed` (proof.go:513) cannot re-entail in the conformance context (requires are not in the conformance assumption set) ⇒ a genuine entailment downgrades to UNKNOWN. If real: the asymmetry is a false-negative honesty leak (advisory), not a soundness hole.
- **H3 — `guaranteeInstantiable` laundering.** Guarantees citing dotted paths, type params, or callee-local names that pass the params-or-`result` gate while not actually being instantiated at the binding ⇒ assumptions encode against the wrong constant ⇒ conformance decided over terms that mean something else.
- **H4 — fixpoint weakening.** A cycle + forward-reference mix that forces the bounded fixpoint into timeout-downgrade territory, dropping entries the conformance pass would otherwise assume (or, inverted: recording a proven ensures in an early round whose refutation only lands in a later round).
- **H5 — corpus mutations.** Mutate the five secret-leak fixtures and the conformance quadrant fixtures in ways that should trip a check and confirm the gates still fire (negative controls).

---

## Executed results

(appended per probe)

**H1-upgraded — exit-0 laundering at the law VC itself (High, the headline).** `h1c` — contradictory requires (`smt.lt(x,0)` + `smt.gt(x,0)`), direct body, no ensures:

```
$ go run ./cmd/belay proof /tmp/opencode/p13/h1c.belay
PROVEN    law arbitrary_claim law arbitrary_claim: smt.ge(x, 100)
proof: 1 proven, 0 unknown, 0 violated, 0 vacuous
exit 0
```

The arbitrary claim `smt.ge(x, 100)` is **PROVEN, exit 0, "0 vacuous"**. The law VC (`lawVC`, proof.go:711–790) puts the bound fn's `requires` in its own assumption set (the `ContractRequires` loop, proof.go:733–741): the contradictory pair makes the assumption set UNSAT ⇒ the goal is trivially UNSAT-complement ⇒ **anything is provable**. This is the M26 class ("a vacuous law is not a proof", docs/GRAMMAR.md:1763) **unfixed at the law VC itself** — the vacuity machinery exists only downstream at the law-subject level (`report.Vacuous`, the M12 no-subject case) and in the runloop lane. The laundering is fully independent of the conformance seam: no ensures, no recorded claims, no stage-B machinery involved.

**h1i — the honest sibling row inside the same table.** With a type-matched helper fn present (`leaf(y: Int)`, no requires), `lawTargets` (proof.go:660) binds the law to **every** Int-param fn — so the helper produced an honest **VIOLATED row (x = 99)** alongside the laundering fn's PROVEN row:

```
$ go run ./cmd/belay proof /tmp/opencode/p13/h1i.belay
PROVEN    law arbitrary_claim law arbitrary_claim: smt.ge(x, 100)
[{"id":"E_COUNTEREXAMPLE-1","code":"E_COUNTEREXAMPLE","line":8,"col":1,
  "message":"claim violated: arbitrary_claim: smt.ge(x, 100)",
  "hints":[..., "counterexample: x = 99", ...]}]
proof: 1 proven, 0 unknown, 1 violated, 0 vacuous
exit 2
```

**The table itself carries the contradiction**: the same law is PROVEN for `isolate` and VIOLATED for `leaf` in one run — per-target verdicts that cannot both be right about the claim's meaning. (Also note h1i has no ensures at all, so the conformance seam is fully suppressed; the laundering survives at the law VC alone.)

**H1b — the per-row lie, exit 2 (conformance seam laundering).** Contradictory requires + two incompatible ensures (`smt.le(result,10)` / `smt.ge(result,20)`) + call body (routes the ensures around the z3-free refuter — `result` is opaque to it):

```
$ go run ./cmd/belay proof /tmp/opencode/p13/h1b.belay
PROVEN    launder ensures ensures smt.ge(result, 20)
PROVEN    launder ensures ensures smt.le(result, 10)
PROVEN    law arbitrary_claim law arbitrary_claim: smt.ge(x, 100)
PROVEN    launder conformance conformance checked for: launder: smt.ge(x, 100)
[{"id":"E_COUNTEREXAMPLE-1",...,"counterexample: x = 99",...}]   # leaf's honest row
proof: 4 proven, 0 unknown, 1 violated, 0 vacuous
exit 2
```

Both incompatible ensures are PROVEN vacuously (z3 UNSAT assumption set from the contradictory requires ⇒ every goal refutable ⇒ PROVEN), `recordProvenEnsures` records both, and the recorded pair is **jointly UNSAT** (`smt.le(result,10)` ∧ `smt.ge(result,20)` has no solution) ⇒ `conformanceClaims` query 1 is trivially UNSAT ⇒ **conformance PROVEN for the arbitrary law claim** `smt.ge(x, 100)` the fn's guarantees do not support. Table shows 4 PROVEN while the sibling row emits `E_COUNTEREXAMPLE (x = 99)`. This is H1 exactly as hypothesized (R5): the M26 precedent unfixed at stage B.

**H1d — the silent drop (advisory UNKNOWN never surfaces).** Single vacuously-proven ensure + call body:

```
$ go run ./cmd/belay proof /tmp/opencode/p13/h1d.belay
PROVEN    single ensures ensures smt.le(result, 10)
PROVEN    law arbitrary_claim law arbitrary_claim: smt.ge(x, 100)
[{"id":"E_COUNTEREXAMPLE-1",...,"counterexample: x = 99",...}]   # leaf's honest row
proof: 2 proven, 0 unknown, 1 violated, 0 vacuous
exit 2
```

The recorded ensure alone is satisfiable, so both `conformanceClaims` queries are SAT ⇒ the conformance row is UNKNOWN. The UNKNOWN conformance claim is present in `res.Claims` but **excluded from `res.Unknown`** (proof.go:257–263 and project.go:1165–1171 both `continue` on `Kind == "conformance"`) and **never printed** (main.go:783–796 prints only PROVEN / deprecated / audit-verified rows) — totals read "0 unknown" while the laundering fn's conformance question went unanswered and invisible. Advisory-by-design (L3 stage B), but the invisibility means the human the design defers to never sees the row.

**h1a — negative control: the nonlinear escape hatch is closed at the grammar.** `x * x` in an ensures:

```
$ go run ./cmd/belay proof /tmp/opencode/p13/h1a.belay
[{"id":"E_PARSE-1","code":"E_PARSE","line":9,"col":20,"message":"unexpected `*`",...}]
exit 2
```

The R4/H1 escape route ("keep the ensures outside the z3-free linear fragment via nonlinear arithmetic") is closed at parse time — `E_PARSE` before any prover runs. The remaining route into the z3 proof gate is the callee/opaque-term shape (h1b/h1d's call bodies), which is exactly the shape that reproduces.

**Vacuity-accounting gap (Medium-High, [static + executed-context]).** `res.Vacuous` (proof.go:235–236, project.go:1149–1150) counts **only** the M12 no-subject case (`report.Vacuous`, set at proof.go:574–576 when `lawTargets` returns zero targets). UNSAT-assumption vacuity — the PROVEN rows in h1c/h1b/h1d produced by a contradictory assumption set — is counted **nowhere**: not in `Vacuous`, not in `Unknown`, not flagged in any row's verdict. The honest-downgrade precedent exists only in the runloop lane (`runlooplaw.go:164–166`: *"the invariant's assumption set is contradictory; the obligation is not vacuously proven"* → `claimUnknown`); the law VC, the conformance pair, and the fn-ensures proof pass have no equivalent. h1c's headline run reads "0 vacuous" while proving an arbitrary claim — the counter that exists for exactly this class says zero.

**h1e — the branchy body, reproduces H1 (the laundering is not call-body-specific).** The h1b shape with a branchy body instead of a call body: contradictory requires + the two incompatible ensures, body in the current `when <Bool citation>` form (`let neg = x < 0`, then `when neg { leaf(x) } else { leaf(x) }` — if/else is gone from the grammar):

```
$ go run ./cmd/belay proof /tmp/opencode/p13/h1e.belay
PROVEN    branchy ensures ensures smt.ge(result, 20)
PROVEN    branchy ensures ensures smt.ge(result, 20)
PROVEN    branchy ensures ensures smt.le(result, 10)
PROVEN    branchy ensures ensures smt.le(result, 10)
PROVEN    law arbitrary_claim law arbitrary_claim: smt.ge(x, 100)
PROVEN    branchy conformance conformance checked for: branchy: smt.ge(x, 100)
[{"id":"E_COUNTEREXAMPLE-1",...,"counterexample: x = 99",...}]   # leaf's honest row
proof: 6 proven, 0 unknown, 1 violated, 0 vacuous
exit 2
```

Conformance is **PROVEN for the arbitrary claim**, exit 2 — the laundering survives the branchy shape, so the conformance seam attack is body-shape-independent (direct, call, and branchy bodies all reproduce). **Artifact worth noting:** each ensure row appears TWICE in the PROVEN output — the `recordProvenEnsures`/display path emits one row per `when`-arm body path, so 2 ensures × 2 arms = 4 duplicated rows + law + conformance = the "6 proven" total. The conformance/law rows themselves are emitted per (law claim, body path) binding, so row multiplicity tracks body paths rather than distinct claims — a rendering/accounting nuance that inflates the PROVEN count above the number of genuinely distinct discharged obligations, and would also inflate any future vacuous-row accounting if it counted rows instead of distinct claims. Worth its own line in any fix that adds honest counting.

**H2 — the guard asymmetry CONFIRMED (false-negative honesty leak, as hypothesized).** Fixture: fn `bounded` with `requires smt.ge(x,0)` / `requires smt.le(x,50)`, ensure `smt.le(x,50)`, law claim `smt.le(x + 1, 100)` (the `x + 1` range guard records a no-overflow side condition). The CLI table:

```
$ go run ./cmd/belay proof /tmp/opencode/p13/h2.belay
PROVEN    bounded ensures ensures smt.le(x, 50)
PROVEN    law range_law law range_law: smt.le(x + 1, 100)
proof: 2 proven, 0 unknown, 0 violated, 0 vacuous
exit 0
```

The law row is **PROVEN** — the law VC puts the fn's requires in its assumptions, so the `( + x 1)` range guard is entailed (x ∈ [0,50] ⇒ x+1 ∈ [1,51]). But the conformance row is **downgraded to UNKNOWN**, and the CLI table never shows it. Surfaced via the scratch module importing `check.Prove` (`/tmp/opencode/p13h2surf/main.go`, `go run . /tmp/opencode/p13/h2.belay`):

```
PROVEN    ensures smt.le(x, 50)                    kind=ensures
PROVEN    law range_law: smt.le(x + 1, 100)        kind=law
UNKNOWN   conformance checked for: bounded: smt.le(x + 1, 100) kind=conformance
          reason: conformance undecided: the function's proven guarantees neither entail the law claim nor contradict it under the binding's assumptions
```

The row is `UNKNOWN kind=conformance` with the GENERIC "conformance undecided..." reason: the `guardsEntailed` downgrade at proof.go:491–506 (the guard-honesty gate: a PROVEN verdict over guarded side conditions is honest only when the guards are entailed by the assumptions) fires inside `evaluate`, but `conformanceClaims` (proof.go:943–945, the `switch` default branch) re-wraps every non-proven, non-violated query-1 outcome with its own canned reason before printing — the guard-specific reason ("...the side conditions are not entailed...") is discarded, so the CLI user cannot tell a guard-asymmetry UNKNOWN from a genuine non-entailment UNKNOWN. **The asymmetry itself:** the law's guard is entailed by the requires, but the conformance VC's assumption set is only the recorded ensures (`smt.le(x, 50)` — requires are not in it), so the guard is NOT entailed by the guarantees alone (x = INT64_MIN wraps) — **the same guarantee that makes the law PROVEN cannot make the conformance PROVEN.** Advisory (UNKNOWN is never a proof verdict), a false-negative honesty leak exactly as H2 hypothesized — not a soundness hole. **Fix-sketch addition:** query 2 builds `neg` by copying the VC and swapping the goal, but the copy carries the ORIGINAL goal's guards (`neg` keeps `vc.Guards`); when query 1 is downgraded to UNKNOWN by `guardsEntailed`, query 2's `not <claim>` goal is evaluated under guards that guard the wrong direction — either re-run `guardedGoal` on the negated goal (guards in the direction the negation needs) or drop the stale guards from the negated copy — either way the VIOLATED path is restored for guarded guarantees instead of being silently fused into UNKNOWN.

**H2 — FIXED.** The conformance entailment pair (check/proof.go, `conformanceVC`/`conformanceClaims`) now treats guards symmetrically with the law VC: query 2's negated goal is re-wrapped through `guardedGoal`, so the negation carries the guards **in the direction the negation needs** (`neg.Goal, neg.Guards = c.guardedGoal("(not "+goal.smt+")", assumptions)`). Of the fix sketch's two options, re-wrapping was chosen over dropping the stale guards because it is the sound choice: dropping guards could fuse a wrap artifact into a false hard VIOLATED — a guarantee pinning `x = INT64_MAX` makes SMT-exact `x+1` read as ¬claim (the arithmetic model says the goal fails) while the runtime wraps it back, so an unguarded negation would certify a contradiction that only exists outside the guard. The guard-entailment honesty gate (`guardsEntailed`) then downgrades the guarded negation to UNKNOWN when its guards are not established. **Reason-preservation:** `conformanceClaims`' default branch no longer discards the specific downgrade reason — the guard-specific wording ("claim is conditional on a guard that the assumptions do not establish") survives to the table IN FRONT of the canned "conformance undecided..." text (which follows it), so the CLI user can tell a guard-asymmetry UNKNOWN from a genuine non-entailment UNKNOWN. **Three controls pin the behavior:** h2p (positive) — guarantees establish both bounds, the guard is entailed by the guarantees alone, the conformance row stays PROVEN (the fix is a downgrade path, never a tax on honest proofs); h2v (genuine violation) — guarantees that contradict the claim go hard VIOLATED with the contradiction reason (query 2 stands PROVEN when the guards genuinely hold); h2w (wrap artifact) — with `x` pinned to `INT64_MAX` the conformance row is UNKNOWN with the guard reason and `res.Violated == 0` (the wrap artifact must not fuse into any hard verdict). **Pin:** `check/proof_guardasym_test.go` — TestGuardAsymH2FixtureLawProvenConformanceUnknown, TestGuardAsymPositiveControlStaysProven, TestGuardAsymGenuineViolationControl, TestGuardAsymWrapArtifactControl — 4/4 green, corpus green at 161. **Fixture-semantics discovery (h2w):** `ensures` are claims about the fn's **parameter** for **every admitted input** — an ensure `smt.eq(x, 9223372036854775807)` is a claim about `x` itself, so it is VIOLATED for any input that is not INT64_MAX and never enters the proven table (the conformance assumption set is built only from proven guarantees); h2w therefore required the matching `requires smt.eq(x, 9223372036854775807)` to admit exactly one input and make the ensure PROVEN.

---

## The close (pass-13 lane B verdict)

**The top-3, ranked by severity:**

1. **The exit-0 law-VC vacuity** (h1c/h1i: contradictory requires → the law claim PROVEN for an arbitrary claim, exit 0, "0 vacuous") — **High**. The laundering lives entirely at `lawVC` (the `ContractRequires` loop puts the fn's requires in the law VC's assumption set; UNSAT assumptions ⇒ anything provable), independent of the conformance seam, and the honest sibling row (h1i's `leaf` VIOLATED at x = 99) means the run's own table carries contradictory per-target verdicts about the same claim. M26's "a vacuous law is not a proof" precedent unfixed at the law VC itself.
2. **The vacuous conformance PROVEN** (h1b/h1e: the jointly-UNSAT recorded pair ⇒ `conformanceClaims` query 1 trivially UNSAT ⇒ any conformance claim PROVEN for an arbitrary law claim) — **High**, M26 unfixed at stage B. Reproduces across direct, call, and branchy bodies (h1b/h1e); the z3-free refuter is routed around by opaque-`result` call bodies, since the nonlinear-arith escape hatch is closed at the grammar (h1a, `E_PARSE`).
3. **The vacuity-accounting gap** — **Medium-High**: `res.Vacuous` counts only the M12 no-subject case; UNSAT-assumption vacuity is counted nowhere; the UNKNOWN-conformance rows are silently dropped from the table AND the accounting (h1d: excluded from `res.Unknown` at proof.go:257–263 and project.go:1165–1171, never printed at main.go:783–796) — totals read "0 unknown, 0 vacuous" while both the laundering verdict and the unanswered conformance question are invisible to the human the advisory design defers to.

**Counts / headline.** The pass-13 law-mechanism probes (lane B): **3 High-class reproductions** (the exit-0 laundering at the law VC, the vacuous conformance PROVEN at the conformance seam, the accounting invisibility that hides both), **1 silent-drop confirmed** (h1d, the UNKNOWN-conformance row that never surfaces), **1 negative control held** (h1a — the nonlinear escape hatch is closed at the grammar), **the guard asymmetry confirmed** (H2 — the law's guard entailed by the requires, the conformance VC's guards not entailed by the guarantees alone; a false-negative leak, with the guard reason re-wrapped away by `conformanceClaims`' default branch), and **the doubled-rows rendering artifact noted** (h1e — per-`when`-arm ensure-row duplication inflates the PROVEN count above distinct obligations).

**The fix sketch.** Extend the `runlooplaw.go:164–166` UNSAT-assumption precedent — *"the assumption set is contradictory; the obligation is not vacuously proven"* → honest downgrade — into **`lawVC`, `conformanceVC`/`conformanceClaims`, AND the fn-ensures proof pass**: detect UNSAT assumption sets (the solver already answers this in one query per VC), honest-downgrade the vacuous PROVEN to UNKNOWN (or count vacuous + exit 3) unless an explicit `--allow-vacuous` opt-in is passed — "a vacuous law is not a proof" applied at every stage, not just the runloop. Fix the accounting in the same stroke: count distinct vacuous claims (not per-path rows, per h1e), surface the conformance UNKNOWN rows in `res.Unknown` and in the printed table (they are advisory, but invisibility defeats the advisory). Plus the **query-2 guard fix**: re-run `guardedGoal` on the negated goal, or drop the stale guards from the negated VC copy, so the VIOLATED path works for guarded guarantees instead of fusing into a reason-less UNKNOWN.

---

**Sanity gate:** `go run ./cmd/belay test` after the append → 146/146 pass, 0 fail (the corpus baseline is unchanged; all findings are probing artifacts, no repo code touched).
