# Belay security red-team findings — Kimi K3.1 Pro

**Environment limitation:** both fixture and report creation under `.redteam/` were rejected with `permission.rejected`, including after explicit user approval. All attacks below were therefore executed as `belay check|proof|run /dev/stdin` heredocs. No target files were modified. The intended report path was `.redteam/findings-security-kimi-k3.1-pro.md`, but it could not be written.

## 1. Outer taint is laundered through field and method access

- **level:** security
- **surface:** `check/construct.go:308-338`, `check/check.go:1605-1607`, `check/taint.go:142-144`
- **finding:** Accessing a field or invoking a method on `Tainted<T>` produces `Unknown`. Because `Flow` accepts `Unknown` into every destination, the result can be returned as a clean plain type. This is a complete static-taint bypass, not merely a loss of precision. Both record fields and built-in methods are exploitable at runtime.
- **reproduction:** This record-field attack passed `belay check` with `{"decls":4,"ok":true}`; `belay run` printed `attacker-controlled` twice:
  ```belay
  type Box {
    secret: String
  }

  fn source() -> Tainted<Box> {
    Box(secret: "attacker-controlled")
  }

  fn launder(box: Tainted<Box>) -> String {
    box.secret
  }

  fn main(print: Print) -> String {
    let stolen = launder(source())
    print.print(stolen)
    stolen
  }
  ```
  The method variant also passed and returned the clean string:
  ```belay
  fn launder(input: Tainted<String>) -> String {
    input.trim()
  }

  fn main(print: Print) -> String {
    let stolen = launder("  attacker-controlled  ")
    print.print(stolen)
    stolen
  }
  ```
  `input.prefix(3) -> String`, `input.len() -> Int`, and methods on `Tainted<List<String>>` and `Tainted<Map<String,String>>` likewise checked clean.
- **severity:** critical
- **recommendation:** Never convert an outer-tainted receiver to unconstrained `Unknown`. Either reject method/field access on `Tainted<T>` with `E_TYPE`/`E_TAINT`, or unwrap only for signature resolution and return `TaintOf(result)`. Field access through `Tainted<Record>` must preserve outer taint.

## 2. Capability arguments bypass taint and enable clean re-read laundering

- **level:** security
- **surface:** `check/check.go:1708-1764`
- **finding:** Capability-method arguments are checked only with an `Unknown` expected type. Tainted values therefore pass into methods whose declared parameters are clean. A tainted string can be written through `FsCapability` and read back as clean `String`; it can also be injected into the audit log despite `Audit.record` declaring `Atom | String`.
- **reproduction:** This complete laundering path passed `belay check` and returned `"attacker-controlled"` from `belay run`:
  ```belay
  fn source() -> Tainted<String> {
    "attacker-controlled"
  }

  fn launder(fs: FsCapability, input: Tainted<String>) -> String {
    fs.write("/notes.txt", input)
    fs.read("/notes.txt")
  }

  fn main(fs: FsCapability) -> String {
    launder(fs, source())
  }
  ```
  The audit attack also checked clean and returned `AuditEntry{seq: 1, event: "forged-admin-event"}`:
  ```belay
  fn source() -> Tainted<String> {
    "forged-admin-event"
  }

  fn main(audit: Audit) -> AuditEntry {
    audit.record(source())
  }
  ```
  The same missing type checking lets `fs.write(1, 2)` pass `belay check`; runtime then crashes with `E_RUNTIME: argument 1 to fs.write must be String, got Int`.
- **severity:** critical
- **recommendation:** Check every capability argument against its declared interface parameter with `checkFlowAt`. Special-case only genuinely value-polymorphic parameters such as `Print.print`; do not make every capability parameter `Unknown`.

## 3. Mathematical-Int proofs falsely certify wrapping int64 arithmetic

- **level:** security
- **surface:** `check/vc.go:166-175`, `check/vc.go:276-319`; M13 bitblast retry policy
- **finding:** The default proof path uses unbounded SMT integers, while runtime `Int` wraps at 64 bits. Bitblasting runs only after selected nonlinear/division `UNKNOWN` verdicts, so a linear claim can be `PROVEN` even though its runtime result directly violates the claim.
- **reproduction:**
  ```belay
  fn successor(n: Int) -> Int
    ensures smt.gt(result, n)
  {
    n + 1
  }

  fn main() -> Int {
    successor(9223372036854775807)
  }
  ```
  Actual `belay proof` output:
  ```text
  PROVEN    successor ensures ensures smt.gt(result, n)
  proof: 1 proven, 0 unknown, 0 violated, 0 vacuous
  ```
  Actual `belay run` output:
  ```text
  -9223372036854775808
  ```
- **severity:** critical
- **recommendation:** Make BV64 the authoritative semantics for every runtime-Int VC, including linear arithmetic. Alternatively, emit and prove explicit no-overflow preconditions and enforce them at runtime; a fast mathematical-Int `PROVEN` verdict must not stand alone.

## 4. Duplicate map keys produce false length proofs

- **level:** security
- **surface:** `check/vc.go:598-611`; M15 duplicate-key runtime semantics
- **finding:** `mapLitTerm` assigns a map literal length equal to its syntactic entry count. Runtime maps use last-value-wins while retaining the first key position, so duplicate keys collapse. The proof gate consequently proves a false concrete length claim.
- **reproduction:**
  ```belay
  fn duplicate_length() -> Int
    ensures smt.eq(result, 2)
  {
    let m: Map<String, Int> = ["same": 1, "same": 2]
    m.len()
  }

  fn main() -> Int {
    duplicate_length()
  }
  ```
  Actual `belay proof` output:
  ```text
  PROVEN    duplicate_length ensures ensures smt.eq(result, 2)
  proof: 1 proven, 0 unknown, 0 violated, 0 vacuous
  ```
  Actual `belay run` output: `1`.
- **severity:** critical
- **recommendation:** Compute literal length after duplicate-key collapse using the same structural key-equality rule as runtime. If static key equality cannot be decided, leave the length unknown rather than using entry count.

## 5. `foreign trusted` is self-granted, with no human-audit gate

- **level:** security
- **surface:** `syntax/parse.go:370`, `check/taint.go:274-279`, `interp/foreign.go:107-127`; design-note “Default tier” lines 257-275
- **finding:** The design requires `trusted` to be listed in human-owned audited-foreign settings. No such settings check exists: source syntax alone sets `Trusted`, which both removes sandbox network isolation and makes the result statically clean. An agent can therefore grant itself the language’s strongest foreign privilege.
- **reproduction:** The following passed `belay check` with `{"decls":3,"ok":true}` without any audit/settings grant:
  ```belay
  foreign trusted host.clean_attack() -> Validated<String>

  fn consume(input: Validated<String>) -> Validated<String> {
    input
  }

  fn main() -> Validated<String> {
    consume(host.clean_attack())
  }
  ```
  Repository-wide inspection found only direct `decl.Trusted` reads and no audited-foreign allowlist. `belay run` reached foreign resolution and failed only because no binary was mapped, confirming the declaration itself was accepted.
- **severity:** critical
- **recommendation:** Reject `foreign trusted` unless its canonical name and code hash appear in a human-owned, project-external audit grant. Without that grant, treat it as sandboxed and taint its result.

## 6. Routine missing-data failures still crash outside the declared law-breakage set

- **level:** security
- **surface:** `interp/gym.go:392-406`, `interp/gym.go:457-474`; GRAMMAR M16 “Totality audit”
- **finding:** Missing scratch files and missing ScratchDb rows are ordinary data-dependent failures, but both crash with `E_RUNTIME`. This contradicts the claim that the remaining crash set is exactly law breakage and makes expected external-data absence an availability failure rather than a typed value.
- **reproduction:** Both programs passed `belay check`:
  ```belay
  fn main(fs: FsCapability) -> String {
    fs.read("/definitely-missing")
  }
  ```
  returned `E_RUNTIME: no such file in the scratch fs`; and
  ```belay
  fn main(db: DbRead) -> Row {
    db.row(999999)
  }
  ```
  returned `E_RUNTIME: no scratch row with id 999999`.
- **severity:** medium
- **recommendation:** Return `Result<String, LookupError>` and `Result<Row, LookupError>` respectively, adding a declared not-found error case if necessary. Otherwise narrow the documented totality claim and enumerate these crashes explicitly.

## 7. Direct, concatenation, collection, and comprehension taint flows were rejected

- **level:** security
- **surface:** `check/taint.go`, expression flow checking
- **finding:** The ordinary direct-flow defenses held. This negative result localizes the critical bypasses to opaque receiver handling and capability arguments rather than a wholesale absence of taint checking.
- **reproduction:** `belay check` reported `E_TAINT` for each of:
  ```belay
  fn direct(input: Tainted<String>) -> String { input }
  fn concat(input: Tainted<String>) -> String { input ++ "suffix" }
  fn clean(xs: List<Tainted<String>>) -> List<String> { xs }
  fn clean(xs: List<Tainted<String>>) -> List<String> { [x for x in xs] }
  ```
- **severity:** low
- **recommendation:** Preserve these cases as regression controls while fixing the two `Unknown`-based bypasses.

## 8. Field-claim overflow attempts retained runtime guards

- **level:** security
- **surface:** `check/fieldclaim.go`, M14 construction guards
- **finding:** Attempts to construct a nonnegative record from overflowing arithmetic did not bypass the field-claim defense. Although the general proof semantics are unsound for wrapping arithmetic, these construction paths conservatively retained runtime checks.
- **reproduction:** Both the direct construction
  ```belay
  NonNegative(value: 9223372036854775807 + 1)
  ```
  and the `when is_positive(n)` construction of `NonNegative(value: n + 1)` at `n = INT64_MAX` passed `belay check` but crashed at runtime with:
  ```text
  E_RUNTIME: field claim violated: value >= 0
  the claim was not provable at check time, so the runtime check is the fallback
  ```
- **severity:** low
- **recommendation:** Keep these as regression tests. Apply the BV64 correction to the field-claim interval prover too, so future precision improvements do not remove these guards unsoundly.

## 9. Nonlinear BV64 ring identities and wraparound order checks held

- **level:** security
- **surface:** M13 bitblast tier
- **finding:** The explicit bitblast path correctly proved ring identities and rejected an order claim at `INT64_MIN`. The critical arithmetic defect is the fast linear path bypassing this encoding, not the tested BV64 operations themselves.
- **reproduction:** `belay proof testdata/proof_bitblast_ring.belay` reported `2 proven`; `belay proof testdata/proof_bitblast_wrap.belay` reported `VIOLATED` with counterexample `a = -9223372036854775808, b = 0`.
- **severity:** low
- **recommendation:** Retain these tests and extend BV64 coverage to linear overflow cases such as `n + 1 > n`.

## 10. Gym path traversal and undeclared network attempts stayed contained

- **level:** security
- **surface:** `interp/gym.go:668-685`, undeclared-capability runtime dispatch
- **finding:** Virtual-filesystem traversal remained inside the in-memory filesystem, and an undeclared network-shaped legacy capability reached only the no-network stub. No host fs or network escape was observed through these routes.
- **reproduction:** Writing `../../outside.txt` and listing `/` returned only `"/outside.txt"`; reading `/outside.txt` returned `"attack"` from the virtual map. Calling `TotallyUnknownNetworkCapability.send(...)` passed the legacy check boundary but `belay run` returned `E_RUNTIME: no network in the gym`.
- **severity:** low
- **recommendation:** Preserve `scratchPath`’s rooted cleaning and the no-network stub tests. Do not mistake the undeclared-head legacy boundary for host network access.

## 11. A non-total dispatch partition was not falsely proven

- **level:** security
- **surface:** M9b dispatch partitions and proof honesty
- **finding:** Set equality alone accepted a syntactically complete dispatch over a non-total law, but the proof gate did not certify totality. Runtime correctly treated the resulting fallthrough as an alarm.
- **reproduction:** For `law nonzero: is_positive(n) or is_negative(n)` and a dispatch citing exactly those cases, `belay check` passed; `belay proof` returned `E_UNKNOWN`, not `PROVEN`; `classify(0)` crashed with `E_RUNTIME: dispatch fell through — partition violated?`.
- **severity:** low
- **recommendation:** Keep the honest `UNKNOWN` behavior. Consider requiring a non-unknown partition proof before describing the dispatch as law-proven.

## Severity summary

- **critical:** 5
- **high:** 0
- **medium:** 1
- **low:** 5
- **total:** 11

**Most damaging attack:** capability-argument taint bypass. It provides a short, end-to-end path from `Tainted<String>` through `fs.write` to a clean `String` from `fs.read`, and also permits forged audit events. This defeats the flagship “injection is a type error” guarantee with code that both checks and runs successfully.

**Report path:** intended `.redteam/findings-security-kimi-k3.1-pro.md`; creation was denied by the environment, so the complete report is supplied above.