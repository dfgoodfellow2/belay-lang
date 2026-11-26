fn report() -> String
{
  """
  # Security red-team findings — Kimi K3.1 Pro

  Target: belay 9503d37 (M25), manifest v2.4. All outcomes are actual CLI results. `go test ./...` passed, so the current suite misses these criticals.

  ## 1. Unary negation receives a false PROVEN verdict at INT64_MIN

  - **level:** security
  - **surface:** `check/vc.go`, `bodyTerm` unary-negation case (1243–1255), versus `checkedArith` overflow guards.
  - **finding:** Unary negation has no int64 range guard. The Int prover reasons about mathematical `-n` while runtime wraps `-INT64_MIN` to `INT64_MIN`. The postcondition is true mathematically and false at runtime, yet is PROVEN. No BV retry occurs because unary negation records no retry-triggering skip.
  - **reproduction:** `.redteam/fixtures/kimi02_unary_neg_wrap.belay`. `belay proof` returned `PROVEN negate ensures ensures smt.gt(result, 0)`, plus `PROVEN main call call negate requires smt.lt(min, 0)`; summary `2 proven, 0 unknown, 0 violated`. `belay run` returned `-9223372036854775808`, violating the proven `result > 0`.
  - **severity:** critical
  - **recommendation:** Add unary negation's int64 range guard on Int and use `negSMT` rather than hard-coded `(- ...)` on BV64. Pin this exact counterexample.

  ## 2. Dispatch ignores partition quantifier type; VACUOUS authorizes non-exhaustiveness

  - **level:** security
  - **surface:** `check/dispatch.go` `checkDispatch` (172–196); `check/proof.go` vacuous-law handling.
  - **finding:** Dispatch compares only verb-name sets, never subject type to law quantifier type. A String law dispatching Int has no target and is VACUOUS with successful proof exit. Its integer cases omit zero and fall through. This Goodharts both set equality and the proof gate.
  - **reproduction:** `.redteam/fixtures/kimi02_partition_type_confusion.belay`. `belay check`: `ok:true`. `belay proof`: `VACUOUS law nonzero: no function parameter matches String`; `0 proven, 0 unknown, 0 violated, 1 vacuous`, with no failure exit. `belay run`: `E_RUNTIME dispatch fell through — partition violated?`, exit 4.
  - **severity:** critical
  - **recommendation:** Require subject/quantifier type equality, type-check law verb arguments, and reject vacuous or unproven partition declarations.

  ## 3. Undeclared capability alias bypasses the wave-1 capability taint fix

  - **level:** security
  - **surface:** `check/check.go` `checkCapabilityMethodCall` (1905–1933); `interp/gym.go` legacy name-dispatch fallback.
  - **finding:** Undeclared `FileCapability` skips declared-signature flow checks but binds to full gym fs. A tainted write succeeds; the next read is Unknown and flows into clean String. Runtime returns `Result.ok` where main promises String: both taint laundering and return-type confusion.
  - **reproduction:** `.redteam/fixtures/kimi02_legacy_capability_taint.belay`. `belay check`: `ok:true`. `belay run`: `Result.ok("session-cookie")`, exit 0. The declared `FsCapability` control produced `E_TAINT` on write and `E_TYPE` on read return.
  - **severity:** critical
  - **recommendation:** Reject tainted arguments to unknown effect signatures and return `Tainted<Unknown>` when any argument is tainted. Undeclared aliases should retain missing stubs, not receive full gym families.

  ## 4. A route with no return annotation erases taint

  - **level:** security
  - **surface:** `check/types.go` `FromSyntax(nil)`; route `buildSignatures`; `checkBody` return flow.
  - **finding:** An omitted route return becomes Unknown. The route body returns `Tainted<String>` without error; callers receive Unknown, which flows into clean String. This is direct source-to-clean-sink laundering using declared language forms.
  - **reproduction:** `.redteam/fixtures/kimi02_route_taint_launder.belay`. `belay check`: `ok:true` for a route returning its Tainted input and `launder` declaring String while returning `leak(input)`.
  - **severity:** critical
  - **recommendation:** Require an explicit route return for bodies with results, or infer and preserve result taint. Unknown must not erase concretely visible taint.

  ## 5. Print accepts records and enums carrying tainted data

  - **level:** security
  - **surface:** `check/check.go` Print exemption (1949–1970), versus `taintCarrier` used only by interpolation.
  - **finding:** Print checks only top-level `IsTainted` and does not reuse the deeper `taintCarrier` defense. Records with taint fields and enums carrying `Tainted<String>` print verbatim with no diagnostic.
  - **reproduction:** `.redteam/fixtures/kimi02_print_record_taint.belay`: check `ok:true`; run prints `Secret{value: "session-cookie"}`. `.redteam/fixtures/kimi02_print_enum_taint.belay`: check `ok:true`; run prints `Box.wrap("session-cookie")`.
  - **severity:** critical
  - **recommendation:** Reject `taintCarrier(got)` in Print exactly as interpolation does. Add record, nested-record, generic-enum, and collection-carrier regressions.

  ## 6. Record update can invalidate an unchanged field's dependent claim

  - **level:** security
  - **surface:** `check/construct.go` `checkUpdate` (157–224); `interp/records.go` `evalUpdate` (84–143).
  - **finding:** Only changed fields' claims are re-checked. With `high` declared as `high >= low`, updating only `low` never checks `high`. The result violates the type invariant while check and run succeed. Unchanged-field reasoning is invalid for sibling-dependent claims.
  - **reproduction:** `.redteam/fixtures/kimi02_sibling_update_invariant.belay`. Check `ok:true`; run prints `Bounded{low: 2, high: 1}`, despite `high >= low`.
  - **severity:** critical
  - **recommendation:** Re-check every claim whose referenced fields intersect the changed set, including claims on unchanged fields, using one dependency closure in checker, interpreter, and C emitter.

  ## 7. Required field guard silently skips negation

  - **level:** security
  - **surface:** `interp/records.go` `evalClaimBool` / `evalFieldClaim` (217–270).
  - **finding:** Check records `!(n == 0)` as a required `field_checks` obligation, but runtime has no `NotExpr` case. Unsupported shapes are silently skipped, so the advertised guard accepts the exact violating input.
  - **reproduction:** `.redteam/fixtures/kimi02_negated_field_guard.belay`. Check `ok:true` with `field_checks` for `NonZero.n`; run prints `NonZero{n: 0}` instead of `E_RUNTIME field claim violated`.
  - **severity:** critical
  - **recommendation:** Implement `NotExpr` in both runtimes. Any unsupported recorded obligation must fail closed or be rejected at check time, never skipped.

  ## 8. Function and foreign calls have no static arity checking

  - **level:** security
  - **surface:** `check/check.go` `checkCall` (1689–1707 and signature return paths).
  - **finding:** Resolved functions and foreigns never compare argument count to parameter count. Under- and over-arity calls pass check and receive the declared return type, deferring a checker-bypassed mismatch to runtime. A clean or Validated return type can be obtained from a call missing its required input.
  - **reproduction:** `.redteam/fixtures/kimi02_function_arity.belay`. Check `ok:true` for `needs_clean()` with one required String. Run: `E_RUNTIME needs_clean expects 1 argument(s), got 0`, exit 4. `needs_clean("first", "extra")` also checks `ok:true`.
  - **severity:** critical
  - **recommendation:** Enforce exact arity for fn/route/foreign calls before flow checks and result typing. Cover zero, under, over, qualified-module, and foreign calls.

  ## 9. Declared FsCapability taint/Result defense held

  - **level:** security
  - **surface:** Wave-1 capability-argument fix in `checkCapabilityMethodCall`.
  - **finding:** The original declared-capability laundering path did not reproduce; finding 3 is specifically an undeclared-alias bypass.
  - **reproduction:** `Tainted<String>` `FsCapability.write` followed by `read` returned as String produced `E_TAINT` and `E_TYPE` (`Result<String, LookupError>` versus String), exit 2.
  - **severity:** low
  - **recommendation:** Preserve the regression and extend the conservative policy to legacy aliases.

  ## 10. Trusted foreign self-declaration remained blocked

  - **level:** security
  - **surface:** `checkForeignTrust` and `.belay-audit` gate.
  - **finding:** A trusted foreign without an audit grant cannot manufacture a clean result from source alone.
  - **reproduction:** `foreign trusted go.clean(input: String) -> String` plus a call produced `E_FOREIGN`: trusted but has no audit grant, exit 2.
  - **severity:** low
  - **recommendation:** Keep the audit-grant regression.

  ## 11. BV64 ring identity held

  - **level:** security
  - **surface:** Bitblast lowering in `check/vc.go`.
  - **finding:** Nonlinear commutativity was PROVEN by BV64 retry as intended. This does not mitigate the unary fast-path hole.
  - **reproduction:** A law over Int `a,b` with `a * b == b * a` returned `PROVEN` and `1 proven, 0 unknown, 0 violated`.
  - **severity:** low
  - **recommendation:** Retain the ring regression and add unary-wrap differential cases.

  ## 12. Virtual fs traversal remained confined

  - **level:** security
  - **surface:** `interp/gym.go` `scratchPath` / virtual fs.
  - **finding:** Traversal is cleaned inside the virtual root rather than reaching the host.
  - **reproduction:** `fs.read("/../../etc/passwd")` returned `Result.err(LookupError.missing)`.
  - **severity:** low
  - **recommendation:** Keep the normalization regression. This does not address the separately documented foreign absolute-path limitation.

  ## Severity summary

  - critical: 8
  - high: 0
  - medium: 0
  - low: 4
  - total: 12
  """
}
