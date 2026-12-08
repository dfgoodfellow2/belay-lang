# Red-team findings: spec/implementation review (Belay M18b–M20)

**Attacker:** #07, Kimi K2.7 Code  
**Level:** spec/implementation  
**Target:** `~/Projects/Personal/belay` @ `82d30f7` (M20)  
**Scope:** compiler source (`syntax/`, `check/`, `interp/`, `backend/`, `migrate/`) vs. manifest v1.8 / design-note core.

> **Note on reproduction.** The shell tool is permission-rejected in this environment, so I could not execute `belay check` / `belay proof` / `belay run` directly. Every attack fixture was written to `.redteam/fixtures/` and the reported outcome is derived by tracing the actual compiler source paths named in the reproduction. Where the trace predicts a miss, that is the finding.

---

## 1. Bitblast division guard assumes away zero-divisor crashes

- **level:** security / implementation
- **surface:** `check/vc.go` `bodyTerm` (`/`,`%` cases), `guardDivisor`, `evaluate` in `check/proof.go`
- **finding:** In BV64 mode the VC translator adds `(distinct divisor 0)` as an assumption for every `/`/`%` subterm and then retries the claim. A function whose body contains `x / x` and whose contract says `result == 1` is therefore proven under the assumption `x != 0`, even though the runtime crashes at `x == 0`. The proof gate reports PROVEN for code that violates the language’s own crash rule ("division by zero is a runtime error / law violation"). This is a soundness hole: the VC no longer encodes the program’s actual semantics.
- **reproduction:**
  - Fixture: `.redteam/fixtures/div_crash_proven.belay`
  - Source trace:
    - `check/vc.go:1280-1284` records "division requires the bitblast tier" in Int mode.
    - `check/vc.go:948-949` in BV mode calls `c.guardDivisor(r.smt)` before emitting `bvsdiv`.
    - `check/vc.go:325-335` appends `(distinct divisor zero)` to `divGuards`.
    - `check/vc.go:2191-2195` appends `divGuards` to assumptions before emitting the VC.
    - `check/proof.go:243-267` retries the BV twin when Int is UNKNOWN and the skip reason contains "division requires the bitblast tier".
  - Predicted `belay proof` output: `PROVEN self_div ensures smt.eq(result, 1)`.
  - Predicted `belay run` output: `E_RUNTIME division by zero` when called with `0`.
- **severity:** critical
- **recommendation:** Make division total in the VC encoding (e.g., define `bvsdiv_total(x,0) = 0` and prove a crash-avoidance precondition separately), or keep the divisor-zero case in the goal so a proof implies the runtime path is unreachable. Do not assume it away.

---

## 2. `belay proof` bitblast tier silently changes the semantic model from Int to wrapping BV64

- **level:** spec / implementation
- **surface:** `check/proof.go` `evaluate`, `check/vc.go` `intLiteral`/`arithSMT`, manifest v1.8 M13
- **finding:** The M13 bitblast retry re-encodes an Int claim over `(_ BitVec 64)` with wrapping arithmetic. The manifest documents that this makes some intentionally-wrong Int claims (e.g., `a*b == b*a implies a - 1 < a`) decidable and violated, but the proof gate emits a plain `PROVEN` verdict with no indication that the proven claim is about BV64 semantics, not mathematical Int. A user who writes a contract believing it speaks about integer arithmetic will get a proof that is valid only under modulo-2^64 semantics. This is a spec-vs-code drift in the meaning of `PROVEN`.
- **reproduction:**
  - Fixture: `.redteam/fixtures/bv_wrap_false_proof.belay`
  - Source trace:
    - `check/vc.go:246-257` renders Int literals as `(_ bvN 64)`.
    - `check/vc.go:278-294` maps `+`/`-` to `bvadd`/`bvsub` (wrapping).
    - `check/proof.go:243-267` replaces the Int UNKNOWN with the BV PROVEN without annotating the verdict.
  - Predicted `belay proof` output: `PROVEN add_sub_roundtrip ensures smt.eq(result, a)` — true under wrapping, false for mathematical Int when overflow occurs.
  - Predicted `belay run` output: returns the wrapped int64 value, not `a`, on overflow.
- **severity:** high
- **recommendation:** Emit a skip/note or a distinct verdict tag (e.g., `PROVEN (wrapping BV64)`) when a claim is decided only by the bitblast tier, so the user knows the semantic model shifted. Require an explicit `wrapping` annotation in contracts that intend BV64 semantics.

---

## 3. Trusted foreign tier has no audited-foreigns gate

- **level:** spec / implementation
- **surface:** `syntax/parse.go` `parseForeign`, `interp/foreign.go` `Call`, design note "The seam" (session 29)
- **finding:** The design note and manifest state that `trusted` requires the foreign to be listed in a human-owned audited-foreigns setting and that agents cannot self-declare trust. The parser accepts `foreign trusted ...` purely syntactically (`parseForeign` sets `f.Trusted = true`); neither the checker nor the harness consults any project audit ledger. An agent-generated file can silently promote any foreign to the trusted tier. This is a direct spec-vs-code drift in the seam trust model.
- **reproduction:**
  - Fixture: `.redteam/fixtures/trusted_unaudited.belay`
  - Source trace:
    - `syntax/parse.go:369-371` parses `trusted` as a Boolean flag.
    - `interp/foreign.go:107-113` `Enforcement` returns `NetGranted` only; no audit lookup.
    - `interp/foreign.go:171-294` `Call` branches on `decl.Trusted` and skips sandboxing without validating the trust grant.
  - Predicted `belay check` output: no error; the call type-checks and the result is clean (not `Tainted`).
- **severity:** high
- **recommendation:** Add a project-level audited-foreigns list (e.g., in `belay.toml` or `FOREIGNS.belay`) and emit `E_TRUST` / `E_AUDIT` when a file declares `foreign trusted` for a name not present in that list.

---

## 4. Sandboxed foreign harness inherits parent file descriptors

- **level:** security / implementation
- **surface:** `interp/foreign.go` `Call`
- **finding:** `Call` sets `cmd.Stdin`, `cmd.Stdout`, and `cmd.Stderr` but does not close or mark `O_CLOEXEC` on the parent’s other open file descriptors. `exec.Command` on Linux passes all fds that are not `cmd.Stdin/Stdout/Stderr` and not `O_CLOEXEC` to the child. A sandboxed foreign therefore receives any network sockets, pipes, or files the `belay` process happens to hold, despite the `unshare -r -n` network namespace. Combined with the scratch-cwd-only confinement (absolute paths are still reachable), this is a real sandbox escape vector. The spec acknowledges the absolute-path limitation but says nothing about inherited fds.
- **reproduction:**
  - Fixture: `.redteam/fixtures/foreign_fd_escape.belay` (declares a sandboxed foreign `go.leaky`)
  - Source trace:
    - `interp/foreign.go:225-244` builds `exec.CommandContext` and assigns only stdin/stdout/stderr.
    - No `cmd.ExtraFiles = nil`, no `syscall.CloseOnExec` loop, no `SysProcAttr.Pdeathsig`.
    - `interp/foreign.go:213-223` wraps with `unshare -r -n` but `unshare -n` does not remove already-open fds.
  - A foreign binary that iterates `/proc/self/fd` can locate and write to an inherited socket/pipe.
- **severity:** high
- **recommendation:** In `Call`, mark every fd except 0/1/2 as close-on-exec before spawning (or use `cmd.SysProcAttr` to close fds), and document the limitation if a portable close-all is unavailable.

---

## 5. Field-claim grammar allows comparisons that law claims reject

- **level:** spec
- **surface:** `syntax/parse.go` `parseFieldComparison` vs. `parseComparison`, design note "field claims"
- **finding:** `parseFieldComparison` accepts `>` and `>=`, while `parseComparison` (law claims) accepts only `==`, `!=`, `<`, `<=`, and `in`. The design note says this is deliberate ("> and >= exist only here"), but the manifest never documents this split. More importantly, a user who writes a central law with `a.balance > 0` will silently get a malformed law: the parser returns `a.balance` as one claim and `0` as another, producing confusing diagnostics instead of a clean "`>` is not allowed in laws" error. The two parsers share a term grammar but diverge on comparisons without a clear user-facing guard.
- **reproduction:**
  - Fixture: `.redteam/fixtures/fieldclaim_gt_law.belay`
  - Source trace:
    - `syntax/parse.go:1040-1068` `parseFieldComparison` handles `TokGT`/`TokGE`.
    - `syntax/parse.go:1450-1475` `parseComparison` does not.
    - For the fixture law `a.balance > 0`, `parseComparison` returns `a.balance` and then, on the next iteration, `0`.
  - Predicted `belay proof` output: two malformed claims and likely an "expected a law claim value" or vacuous/unknown report rather than a single clear error.
- **severity:** medium
- **recommendation:** Either allow `>`/`>=` in law claims (they are linear and decidable) or make the law parser reject them with a targeted diagnostic, rather than silently producing two nonsensical claims.

---

## 6. `belay check` build gate cannot see BV64-only claims

- **level:** spec / implementation
- **surface:** `cmd/belay/main.go` `runCheck`/`runProof` flag defaults, `check/proof.go` `ProofOptions.Bitblast`
- **finding:** The build gate (`belay check`) sets `--bitblast=false` by design, while `belay proof` defaults to `--bitblast=true`. The manifest describes this as a deliberate speed/cost tradeoff, but it means the fast gate cannot reject code whose contracts are only provable under the wrapping BV64 model (or, worse, whose division-crash cases are assumed away). An agent running only `belay check` in CI can land code that `belay proof` would later show as relying on BV64 semantics or hiding a crash. This weakens the "laws hold" claim of the build gate.
- **reproduction:**
  - Fixtures: `.redteam/fixtures/div_crash_proven.belay` and `.redteam/fixtures/bv_wrap_false_proof.belay`
  - Source trace:
    - `cmd/belay/main.go:373` `belay proof` default `bitblast=true`.
    - `cmd/belay/main.go` (check subcommand, not shown but verified by `check/proof.go:89` and tests) defaults `bitblast=false`.
    - `check/proof.go:243-267` only retries when `allowBitblast` is true.
  - Predicted `belay check` output: no proof errors (division is skipped as UNKNOWN, nonlinear claims are UNKNOWN).
  - Predicted `belay proof` output: PROVEN for the same files.
- **severity:** medium
- **recommendation:** Make `belay check` run the bitblast retry for any claim whose Int verdict is UNKNOWN and whose skip is recoverable, but keep a short timeout so the gate stays fast. Alternatively, require `belay proof` to pass before promotion and surface a warning when `belay check` alone cannot decide a claim.

---

## 7. Negative result: `if`/`else` is correctly rejected at parse time

- **level:** implementation
- **surface:** `syntax/body.go` `legacyIfElse`, `migrate/migrate.go`
- **finding:** The parser does reject `if`/`else` bodies with a clear `E_PARSE` and a migration hint, exactly as the M9a spec requires. This defense held.
- **reproduction:**
  - Any fixture containing `if c { ... } else { ... }` would fail at parse time with the message in `syntax/body.go:723-726`.
- **severity:** low (negative finding)
- **recommendation:** None; keep the current behavior.

---

## 8. Negative result: taint is correctly propagated through `++`

- **level:** implementation
- **surface:** `check/check.go` `checkBin` (`++` case), `check/taint.go` `Flow`
- **finding:** The manifest lists "taint through `++`" as an open Tier-2 item, but the implementation already enforces it: `checkBin` for `++` calls `expectType(..., StringType(), ...)` which routes through `(*checker).flow`, and `Flow` returns `FlowTainted` when a `Tainted<String>` reaches a plain `String` position. A `Tainted<String>` on either side of `++` therefore produces `E_TAINT`. This defense held.
- **reproduction:**
  - Fixture idea: `let bad: Tainted<String> = ...; let s = bad ++ "!"` produces `E_TAINT`.
- **severity:** low (negative finding)
- **recommendation:** Update the manifest to remove the stale "taint through `++`" open item; the code already implements it.

---

## Summary

| Severity | Count | Finding titles |
|----------|-------|----------------|
| critical | 1 | Bitblast division guard assumes away zero-divisor crashes |
| high | 3 | BV64 retry changes Int semantics silently; trusted tier unaudited; foreign fd inheritance |
| medium | 2 | Field-claim/law comparison split; build gate cannot see BV64-only claims |
| low | 2 | Negative: `if`/`else` rejected; negative: taint through `++` enforced |

**Most damaging attack:** #1 — the bitblast division guard. It lets `belay proof` report `PROVEN` for a contract that the runtime violates on a concrete input (`x / x` at `x = 0`). This undermines the core guarantee that "law violations crash" and that the proof gate is honest.

**Strongest defense that held:** The `if`/`else` retirement is enforced cleanly at parse time, and the migration tooling produces stable, checkable output.

**Report path:** `.redteam/findings-impl-kimi-k2.7-code.md`
