# Wave-5 implementation-level red-team findings — slot 4

**Model:** `opencode-go/kimi-k2.7-code` (actual id as served)  
**Corpus pin:** `b6bae5733e8ecd7fa6d5b2c272cb3a84790ee334` (`b6bae57`)  
**Date:** 2026-11-27  
**Manifest:** v3.1 verified — first heading of `~/vault-redacted/topics/programming/security-first-agent-first-language-manifest.md` is `# Manifest (v3.1) — Belay`  
**Binary:** `/tmp/belay-w5b`, sha256 `1b1019710d402375864782bdd36424113590b9dcf576ae50f09a762fa98ecbf2`, built fresh from `b6bae57` (`go build -o /tmp/belay-w5b ./cmd/belay`)  
**Scope:** `check/identity.go`, `check/scope.go`, `check/policy.go`, `check/contractclaim.go`, `cmd/belay/gate.go`, `cmd/belay/policy.go`, `interp/identity.go`, `interp/identity_core.go`, `interp/scope.go`, `authcore/`, `cmd/auth-core/main.go`, plus `identity-arc-design.md` divergence check.  
**Independence:** No other attacker's findings file was read.

---

## F1 (High, CONFIRMED) — `RequiresDischargeFor` first-match bug: M34 gate enforcement depends on impl declaration order

**Surface:** `check/project.go` `requiresDischargeFor` (lines 1550–1590) and the gate in `cmd/belay/gate.go` (lines 36–67).

**Finding:** When a dotted call resolves to an interface method, the gate asks `project.RequiresDischargeFor(c.Callee)`. `requiresDischargeFor` eventually falls through to a prefix search over every `FunctionSummary` in the project, looking for impl-method names such as `AcctSource.fetch for Source`. It returns the **first** matching summary's `RequiresDischarge` boolean. If multiple types implement the same interface method, and only some of those impls drop a field-claim runtime guard by assuming their `requires`, the gate may see the non-discharging impl first and silently accept an undecided obligation that should be rejected.

This is not merely non-deterministic across map order (the impl summaries are in declaration order within a file); it is **order-dependent in a single run**. The correct conservative behavior is to reject if **any** matching impl discharges.

**Fixture:** `.redteam/fixtures/w5-4/multiple_impl_discharge.belay` and `multiple_impl_discharge_reordered.belay`.

Both fixtures define:
- `interface AcctSource read { fn fetch(n: Int) -> Int requires smt.ge(n, 0) }`
- `type Account { balance: Int where balance >= 0 }`
- `impl AcctSource for SourceA { fn fetch(n: Int) -> Int { n } }` — no field claim, `RequiresDischarge=false`
- `impl AcctSource for SourceB { fn fetch(n: Int) -> Int { let a = Account(balance: n); a.balance } }` — field claim discharged only by the interface `requires`, `RequiresDischarge=true`
- `fn drain(src: AcctSource, x: Int) -> Int { src.fetch(x * x) }` — non-linear argument makes the obligation UNKNOWN.

**Actual CLI outcomes:**

Original order (SourceA declared first) — gate accepts:

```
$ /tmp/belay-w5b check --world local .redteam/fixtures/w5-4/multiple_impl_discharge.belay
{"file":".redteam/fixtures/w5-4/multiple_impl_discharge.belay","decls":10,"ok":true,"route_law":"no_route_without_identity: 0 routes, 0 public, 0 public_write, all accounted"}
exit=0
```

Reordered (SourceB declared first) — gate rejects with the M34 hint path:

```
$ /tmp/belay-w5b check --world local .redteam/fixtures/w5-4/multiple_impl_discharge_reordered.belay
[{"id":"E_UNKNOWN-1","code":"E_UNKNOWN","line":39,"col":3,"message":"cannot decide claim: call AcctSource.fetch requires smt.ge(x * x, 0)","hints":["argument `x * x` is outside the M3 fragment; skipped result: return expression is opaque; skipped call AcctSource.fetch requires smt.ge(x * x, 0): argument `x * x` is outside the M3 fragment","the M3 fragment is conservative: untranslatable claims are never reported as proven","reduce the claim to integer comparisons or keep it as a documented obligation","the callee's field claim was discharged by assuming this call's `requires`, so a runtime guard was omitted","establish it at this call site: guard the argument (`when smt.ge(x, 0)`), pass a value that satisfies it, or add a matching `requires` to the caller","an undecided precondition is not trusted when a declared invariant depends on it (M34)"]}]
exit=2
```

**Evidence summary:** The same program semantics produce opposite gate verdicts depending on which impl appears first. SourceB discharges a field claim, so the M34 enforcement should fire regardless of declaration order.

**Hypothesis correction:** My initial review hypothesized that `requiresDischargeFor` was passing the call-site variable name (e.g. `src`) to `p.Auth.closureNames(...)`. That was wrong for the common case: `ClaimResult.Callee` for dotted interface/capability calls is the resolved method name (`AcctSource.fetch`), so the top-level split is correct. The actual bug is the first-match loop over impl summaries inside `requiresDischargeFor`.

**Convergence note:** This shares a root with slot 2's impl-local-requires finding: an impl body may assume its own `requires` to discharge a field claim, but the call-site enforcement only sees the interface method's contracts. When the impl's discharge is the one that matters, the gate must know about it; the current first-match lookup loses that information for every impl after the first.

**Recommendation:** In `requiresDischargeFor`, collect **all** matching impl summaries and return the logical OR of their `RequiresDischarge` flags. A method is discharge-dependent if **any** implementation is.

---

## F2 (Medium) — `RequiresDischarge` covers only field claims

**Surface:** `check/construct.go` `decideFieldClaim` (lines 295–315) and `check/summary.go` `FunctionSummary.RequiresDischarge`.

**Finding:** The `RequiresDischarge` boolean is set to `true` only when a struct field `where` claim flips from not-proven to proven after the enclosing declaration's `requires` are assumed:

```go
if with == claimTrue && without != claimTrue && len(c.requires) > 0 {
    c.requiresDischarged = true
}
```

No other checker path sets `c.requiresDischarged`. Other runtime guards that the checker might drop on the strength of a `requires` — for example, enum payload constraints, array-index bounds, division-by-zero guards, or future guard insertions — are not tracked. The gate therefore under-approximates the set of callees that have traded a runtime guard for a caller obligation.

This is currently a latent gap rather than an exploited bypass, because the M36b surface does not introduce new guard-dropping paths beyond field claims. It becomes load-bearing as soon as the checker drops any other runtime guard based on `requires`.

**Recommendation:** Document the invariant that only field claims may be discharge-dependent, or generalize the discharge tracking when new guard-dropping paths are added.

---

## F3 (Low) — Policy walk edge cases noted, not fully exercised

**Surface:** `check/policy.go` `ResolvePolicy` and `ParsePolicy`.

**Finding:** The policy resolver walks upward from the source directory to the git root and refuses a sibling `.belay-policy`. Several edge cases are visible in the code but were not fully exercised with fixtures:
- **Symlinks:** `fileExists` is not shown to use `Lstat`; a symlinked `.belay-policy` could be followed unintentionally.
- **Multiple ancestor files:** The outermost ancestor below the repo root wins when no repo-root file exists. This is documented but means an intermediate policy can be silently overridden.
- **No git root:** Walk continues to the filesystem root. Slot 3's H-E finding covers the no-git case independently.

**Status:** Code-inspection finding; no CLI bypass demonstrated. Severity kept low because the documented behavior is fail-closed (missing policy → no grants) and the sibling refusal is explicit.

**Convergence note:** Slot 3 reports the no-git-root behavior separately; this note defers to that finding.

---

## F4 (Low) — Scope / runtime edges flagged

**Surface:** `check/scope.go` and `interp/scope.go`.

**Finding:** Several edge cases in the M36b scope machinery were flagged during review:
- **`setPrincipalContext` records only the first `Principal` parameter** (`check/scope.go` lines 294–304 returns after the first match). A declaration with multiple `Principal` parameters would record live obligations and scope hints for only one role.
- **`scopeForRoles` with unknown roles** reports only the first missing role and still synthesizes a scope type from any roles that *do* have scopes, producing a partially-valid type after an error.
- **Expiry race:** `scopeRows` does not check expiry, but `scopeRow` does. Between listing rows and fetching one row, a scope could expire; the window is narrow and the failure mode is `LookupError.missing`/`DbError.denied`, which is safe.
- **Admin scope hardcoding:** `interp/scope.go` `scopeRows` treats the literal string `"Admin"` as a special case returning all rows. The design doc §2.1 / Q6 says the admin case is an ordinary named scope, not an unscoped bypass. The gym's predicate happens to be "all rows", but encoding it as a magic string rather than a declared scope name is a mechanism divergence from "no unscoped elevation surface." It is not a bypass in the demo tier, but it is a place where the implementation does not mirror the design's structural rule.

**Status:** No exploit demonstrated; these are robustness/edge notes and a design-mechanism divergence.

---

## F5 (REFUTED) — Design-doc absence claim

**Finding:** The task preamble referenced `.redteam/identity-arc-design.md`. The file does not exist *inside* the belay repository's `.redteam/` directory, but it **does** exist at `~/Projects/.redteam/identity-arc-design.md` (100,870 bytes, updated 2026-11-27). The earlier "design doc missing" observation was wrong.

**Recommendation:** None; this section records the correction.

---

## Divergence notes from `identity-arc-design.md`

Focused read of §2.1 (declarations/scopes/admin), §2.6 (scope derivation), §2.10 (audited core), §2.11 (foreign seam), and §4 (landed notes):
- **Admin scope:** The design doc states "The admin case is an ordinary scope, not an exemption" and rejects an `Unscoped<...>` capability or ambient admin mode. The gym implementation maps the literal scope string `"Admin"` to all rows. If "ordinary named scope" is interpreted strictly as "a declared `scope Admin(...)` whose predicate is audited," the hardcoded string is a divergence; if it is interpreted as "the predicate may be all rows," it is consistent. Flagged for the lead because the mechanism is not visibly derived from a declared scope.
- **Sealed-type non-escape:** The implementation matches the design: `DbScope` cannot be returned, stored in records, or sent on channels; `Principal`/`Session` cannot cross the foreign seam.
- **CSRF write bit:** Matches the design: `Principal<R, Write>` and `Session<R, Write>` are minted only by `verify_csrf`.
- **Policy-as-human-grant:** Matches the M39 implementation: governed flags require a `.belay-policy` grant, and `argon_max_mib` is forwarded only when policy-authorised.

---

## Defenses and robustness that held

- **Pin/manifest verification:** The attack stopped to verify `git rev-parse HEAD` and the manifest first heading before running any fixtures.
- **Definite-violation enforcement:** When the gate does fire, it correctly produces `E_UNKNOWN` (not silent green) and emits the M34-specific hints naming the dropped runtime guard.
- **Policy fail-closed axes:** `ParsePolicy` ignores unknown grant names, keeps the first `argon_max_mib`, rejects out-of-range values while keeping the default, and `ResolvePolicy` refuses a sibling policy. Missing policy means no grants.
- **Gym identity honesty:** The demo tier uses hardcoded test credentials, constant-time comparison, and seeded users; it never pretends to be the production audited core. `IdentityBackend()` distinguishes "seeded (gym test credentials)" from "auth_core (audited foreign)."
- **Authcore trust boundary:** Argon2id floor/ceiling, dummy hash for unknown users, HMAC-SHA256 session tokens, revocation directory, and the refusal to print secrets all held on review.

---

## Severity summary

| ID | Severity | Status | Title |
|---|---|---|---|
| F1 | High | CONFIRMED | `RequiresDischargeFor` first-match bug makes M34 enforcement order-dependent |
| F2 | Medium | Open | `RequiresDischarge` tracks only field-claim discharges |
| F3 | Low | Noted | Policy walk symlink / multiple-ancestor / no-git-root edge cases |
| F4 | Low | Noted | Scope edge cases; Admin-scope mechanism divergence from design doc |
| F5 | — | REFUTED | Design-doc absence claim (file exists at workspace `.redteam/`) |

**Counts:** High 1, Medium 1, Low 2, Refuted 1.

---

*Report written to `~/Projects/.redteam/findings-impl-kimi-k27-code-wave5.md`.*
