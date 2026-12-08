# Wave-5b Red-Team Findings — Slot 2 (Security)

**Model:** `opencode-go/deepseek-v4.1-flash`
**Pin:** `b6bae5733e8ecd7fa6d5b2c272cb3a84790ee334` (verified before attacking)
**Date:** 2026-11-27
**Corpus:** M22–M39 + manifest v3.1 (verified)
**Binary:** `/tmp/belay-w5b` — sha256 `1b1019710d402375864782bdd36424113590b9dcf576ae50f09a762fa98ecbf2`
**Independence:** no other attacker findings file read.

## Findings

### F1 — High, CONFIRMED: impl-local `requires` discharges the runtime guard, but the gate only enforces the *interface's* contracts

**Root cause.** The field-claim / requires-discharge machinery treats an impl-local `requires` as satisfying the call-site obligation, yet the verification gate resolves the obligation against the **interface's** contract set only. Three surfaces compose the defect:

- `check/interfaces.go:907-917` — the contract union used to build the interface's obligation set includes the *impl's own* `requires`.
- `check/construct.go:305-315` — `decideFieldClaim` sets `RequiresDischarge` for the field claim when the (union) obligations are present, so the construction is credited as discharged.
- `check/vc.go:1819-1841` — `methodContracts` resolves the call-site contracts from the **interface union only**; the impl's own contracts are never consulted.

Net effect: the impl's stronger precondition is consumed to discharge the guard, but the caller is never checked against it, and the runtime guard is not emitted because the claim was marked discharged.

**Reproduction.** Fixture `impl_stronger_requires.belay`:

- interface `requires smt.ge(n, 0)`
- impl `requires smt.ge(n, 10)`
- `type Account { balance: Int where balance >= 10 }`
- impl constructs `Account(balance: n)`
- caller calls `src.fetch(0)`

Result: `check` exit 0, `ok: true`, **no `field_checks`**. The `balance >= 10` invariant is violated with no runtime guard and no diagnostic.

Also `impl_only_requires.belay` (interface has no `requires`; impl `requires smt.ge(n, 0)`; caller passes `-5`) → `ok: true`, no guard.

**Impact.** An impl can silently strengthen a precondition beyond what any caller establishes, converting the M34 discharge into an unchecked assumption.

**Reachability caveat.** The demo interpreter binds world capabilities to Base families and does not invoke user impl bodies through the dotted path. The defect manifests in compiled/deployed impls; severity High (Critical once user impls execute).

### F2 — LEAD REFUTED (defense held): compound `!`-requires do NOT discharge

`lead_compound_iface.belay`: the runtime `field_checks` guard **is** emitted. `requires !…` parses to `NotExpr`; `addClaimAssume` only handles `BinaryExpr`; `plainContracts` excludes `Claim != nil`. The compound-requires framing does not open a hole.

### Probe b — defense held

Taint join through `when` and dispatch value mode preserves taint (`E_TAINT` ×2; `joinIfBranches` / `joinTaint`).

### F3 — Low, known open (S1 F2): concrete-receiver impl call not runnable at runtime

`check` exit 0 / `run` `E_RUNTIME`.

## Defenses held (verified this run)

- Compound `Claim` requires not credited.
- Taint never disappears through a branch join.
- Dotted interface calls with plain-verb `requires` still enforced (the M34 standing controls).
- Carried recon context: `open_account` by design, `runtime_check` guard as designed, IDOR matrix, exhaustiveness.

## Severity summary

| Severity | Count |
| --- | --- |
| Critical | 0 |
| High | 1 (new) |
| Refuted probes | 2 |
| Known-open observations | 1 |

## Recommendation

Save this report. Fix direction: call-site obligation resolution must include the impl's own contracts in the union, **or** an impl-local `requires` that strengthens the interface contract must be a check error. Regression fixture: `impl_stronger_requires.belay`.
