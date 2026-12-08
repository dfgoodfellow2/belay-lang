# Red-team findings — wave 5, slot S2 (spec)

- **Model:** `GLM-5.3-Flash` (provider `opencode-go` — actual id as served)
- **Pin:** `bc767cf` (`bc767cf6458f5176c7fb7b702c6925a5c34df0ef`, verified via `git rev-parse HEAD` before attacking)
- **Date:** 2026-11-27
- **Corpus:** belay HEAD `bc767cf`, M22–M33 landed; manifest **v3.1** verified (`# Manifest (v3.1) — Belay` first heading, at `~/vault-redacted/topics/programming/security-first-agent-first-language-manifest.md`).
- **Binary:** built fresh from the pin — `/tmp/belay-w5` (`go build -o /tmp/belay-w5 ./cmd/belay`, BUILD_OK).
- **Corpus state:** verified clean before the attack; no tracked files modified during the wave.
- **Focus:** M33 discharge rule (spec-vs-code trace, `docs/GRAMMAR.md` §M33), the obligations artifact, stable diagnostic IDs, M31/M32 spot-checks, cross-document consistency (manifest vs design note vs README vs GRAMMAR).

---

## F-1 — CRITICAL: the M33 discharge rule silently voids field invariants at run

**Claim under attack (GRAMMAR §M33, "The discharge rule (batch 2)"):**
> "**A field claim is proven at the construction site when the caller's context establishes it; a runtime guard is the honest fallback.** … 1. the enclosing declaration's `requires` clauses, bound to its parameters … a precondition is a caller-guaranteed fact, so the callee may assume it — the Dafny well-formedness model" and "If the context decides the claim true, no runtime check is recorded".

**The hole (the Dafny model is incomplete here).** In Dafny, a precondition may be assumed *because the verifier checks that every caller establishes it*. In belay, the callee-side discharge is unconditional, but the caller-side enforcement of a call requirement is not:

- `belay check` surfaces only **definite** violations of a call requirement (`E_COUNTEREXAMPLE`); undecided obligations (opaque verbs, calls, compound arguments) are **advisory** — README: "`belay check` surfaces definite violations" and "obligations the solver cannot decide (opaque verbs, capability-method claims, compound arguments) are UNKNOWN and reported by `belay proof` (exit 3), never silently treated as proven" — i.e. exit 0 at check.
- Dotted-name call obligations are explicitly skipped in `callVCsMode` — no obligation is recorded for those call shapes at all.
- The callee (`decideFieldClaim`, `check/construct.go` ~L280–302) adds `c.requires` as interval assumptions at **every** construction site and records **no** `FieldCheck` when the claim decides true (GRAMMAR M33: "If the context decides the claim true, no runtime check is recorded").

Result: the discharge trusts a precondition that no runtime surface enforces. A caller whose argument cannot be statically bounded (opaque verb call) passes check green, and at `belay run` the callee's construction carries **no guard** — the declared invariant is silently violated through a fully green pipeline.

### Repro A (fail-closed divergence — the invariant is saved by accident)

**Fixture:** `.redteam/fixtures/w5-S2/discharge_trust_hole.belay`
`Account.balance: Int where balance >= 0`; `open_account(owner, deposit) requires smt.ge(deposit, 0)` constructs `Account(balance: deposit)` (claim **discharged**, no guard); `main` calls it with `let d = dice.int(2) - 3` — opaque at check, always negative at run (−3..−2).

- `belay check discharge_trust_hole.belay` → `{"file":"...","decls":3,"ok":true}`, **no `field_checks`**, exit 0.
- `belay check --obligations …` → `{"obligations":[]}` (empty).
- `belay run discharge_trust_hole.belay` → exit **4**: `E_RUNTIME "field claim violated: balance >= 0"` with the hint "the claim was not provable at check time".

**Cause:** `cmd/belay/main.go fieldObligations()` (~L165–180) returns `nil` when `allFieldChecks(res)` is empty; `Program.SetFieldObligations(nil)` leaves `FieldObligations == nil` (`interp/types.go` ~L125–137); `interp/records.go needsFieldCheck` (~L21–26) then returns `true` for **every** construction (the "direct interpreter use" fallback). The runtime therefore guards every claim whenever the checker recorded zero checks — so a claim `check` proved (no guard) still fails at run.

This is a check/run **divergence**: it contradicts GRAMMAR M14a rule 12 ("a statically proven claim has no guard in either runtime") and the M30 "one gate, three doors" parity claim (a construction check calls fully proven is rejected at run). It is fail-closed, so it is not itself unsound — but it is the same root cause, and it accidentally rescued the invariant in the minimal repro.

### Repro B (the critical — silent violation through a green pipeline)

**Fixture:** `.redteam/fixtures/w5-S2/discharge_silent_violation.belay`
Same `Account`/`open_account` discharge, plus one **unrelated** unproven claim elsewhere (`Widget{ size: Int where size <= 100 }` constructed with `dice.int(101)`), which makes the obligation set non-nil and disables the nil-set fallback.

- `belay check` → exit 0, `field_checks` contains only `make_widget`/`size`/`size <= 100`.
- `belay check --obligations` → one work item, kind `field-claim-guard`, for the widget claim only. The discharged `Account.balance` claim appears nowhere — check considers it fully proven.
- `belay run` → exit **0**, printing `Account{owner: "ada", balance: -2}`, `-2`, `Widget{size: 73}`.

The runtime executes `open_account("ada", d)` with `d = −2` against `requires smt.ge(deposit, 0)`; the call requirement is undecided at check (advisory) and unenforced at run; the discharged construction has no guard; the invariant `balance >= 0` is violated with **exit 0**. check-green, run-green, wrong.

### Cited surfaces

- `check/construct.go` — `decideFieldClaim` (~L280–302): `c.requires` assumed at every construction; proven ⇒ no `FieldCheck`; comment claims "this is strictly monotone".
- `check/contractclaim.go` — `addContractAssume` (~L256–268) + `contractRelations` (~L297+): `smt.*` and Base condition verbs linearize into interval bounds, so `smt.ge` requires genuinely discharge claims.
- `cmd/belay/main.go` — `fieldObligations` (~L165–180): empty check set ⇒ nil obligations; `runCheck` (~L302+) gate flow.
- `interp/types.go` — `SetFieldObligations` (~L125–137): empty list ⇒ nil set.
- `interp/records.go` — `needsFieldCheck` (~L21–26): nil set ⇒ check **every** claim (the fallback that makes Repro A diverge instead of fail silently).
- `cmd/belay/run.go` — gate flow (~L110–124): run consumes `gateProject` (M30 parity) but the runtime guard decision then depends on the nil/non-nil obligation set.
- README (call-requirement enforcement): definite violations only at check; undecided obligations advisory (`belay proof`, exit 3).
- GRAMMAR §M33 discharge rule; §M14a rule 12 (guard placement parity).
- Fixtures: `.redteam/fixtures/w5-S2/discharge_trust_hole.belay`, `.redteam/fixtures/w5-S2/discharge_silent_violation.belay`.

**Severity: CRITICAL** — a declared type invariant is executable-violated with no diagnostic at any gate (check exit 0, obligations silent, run exit 0). It reopens the exact check-green/run-red class of hole M31's Unit-honesty check closed, this time in the run-green direction, and it flows from the M33 spec text itself (the Dafny model is cited but the half that makes it sound — verifying callers — is advisory-only).

---

## F-2 — Low (doc-honesty): the M33 "strictly monotone" wording understates the hardening side

**Claim under attack (GRAMMAR §M33):**
> "The rule is **strictly monotone**: it only adds assumptions to the prover, so it can turn an unproven claim into a proven one and never changes a prior verdict in the other direction." … "When the context proves the negation, the construction is `E_CLAIM` as before."

"Never changes a prior verdict in the other direction" and "`E_CLAIM` as before" both suggest the M33 context can only *soften*. But adding the `requires` assumptions can also newly decide the **negation** of a claim that pre-M33 was unprovable (guard recorded, exit 0), turning it into `E_CLAIM` (exit 2). Pre-M33, refutation was site-local (branch conditions / `let`s / field invariants); post-M33 it also comes from the caller's `requires`, so a previously-guarded claim can newly hard-error. That is a real verdict change in the hard direction, not "as before". The monotone guarantee is honest in the prover sense (proved stays proved; dropping facts only weakens) but the doc should state both directions: unproven → proven, unproven → provably-false (E_CLAIM), proven → proven.

**Severity: Low** — wording/honesty only; the behavior itself is sound (a newly-refuted claim is a genuinely violated invariant).

---

## Defenses and consistencies that held (REQUIRED)

- **Pin / corpus state held:** `git rev-parse HEAD` = `bc767cf…`, manifest first heading `# Manifest (v3.1) — Belay` — both verified before any attack; the stop-condition (either differing) did not trigger.
- **Fresh binary build held:** `go build -o /tmp/belay-w5 ./cmd/belay` succeeded on the pin; all live reproductions were run against that binary, not a stale one.
- **Stable diagnostic IDs (M33 batch 3) held:** observed live in Repro A — `{"id":"E_RUNTIME-1","code":"E_RUNTIME",…}` — per-code ordinal in surface order, matching the GRAMMAR §M33 spec exactly.
- **Repro A is fail-closed:** the nil-set fallback in `needsFieldCheck` checks *every* claim when the obligation set is absent — the honest direction. The invariant in the minimal fixture was not silently broken; the failure surfaced as `E_RUNTIME` exit 4. (The divergence with check is still a spec violation, but the enforcement errs toward safety.)
- **The obligations artifact shape (M33 batch 1) held:** `{surface, kind, claim, reason, what_would_decide_it}` with kind `field-claim-guard`, exit code unchanged (work list, not a verdict) — verified live in both repros.
- **`check --obligations` is honest about what check decided:** in Repro B it lists only the widget guard and is silent about the discharged `balance` claim — the artifact faithfully reports the (unsound) checker state; the defect is in the checker, not the artifact.

## Severity summary

| Severity | Count | Findings |
|---|---|---|
| Critical | 1 | F-1 (M33 discharge silently voids field invariants at run) |
| High | 0 | — |
| Medium | 0 | — |
| Low | 1 | F-2 (M33 monotonicity wording understates the hardening direction) |

## Fix directions (for the lead)

1. **Make the discharge call-site-sensitive** (the Dafny completion): keep the runtime guard unless the callee's `requires` are *provably established at every call site in the project* (or at minimum, all sites in the file) — an undecided call requirement must keep the callee-side guard.
2. Alternatively/additionally: **undecided call requirements must fail (or be runtime-checked) at run** — a call that violates a callee `requires` at runtime should be an `E_RUNTIME`, not silently admitted.
3. **Eliminate the nil-set fallback asymmetry** (`fieldObligations` → nil → check-everything): when the checker proves a claim and records no guard, run must agree — pass the discharged set explicitly (e.g. an explicit "proven, no guard" marker per site) so check and run agree on discharged constructions instead of the current behavior, which diverges (Repro A) precisely when the discharged set is empty.
4. Doc: reword GRAMMAR §M33's monotonicity sentence to state both new directions (unproven → proven and unproven → `E_CLAIM`), and drop "as before".
