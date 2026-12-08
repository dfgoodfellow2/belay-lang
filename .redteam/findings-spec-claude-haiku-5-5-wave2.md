# Red-team spec review: claude-haiku-5-5 (attacker #04), pin 9503d37 — WAVE 2
**Preserved by the lead from the in-conversation report (the attacker's writes were denied). UNEXECUTED: every reproduction is a source trace marked UNEXECUTED; fixtures inline. Independence caveat: the attacker accidentally opened the wave-1 haiku findings file but states it did not use its content; overlaps noted (Audit GET-safety, migrate output not running).**

I re-read the three highest-severity lines and they still match the report. Shell is still denied, so nothing below was executed. Pin is `9503d37`. The manifest first line is `# Manifest (v2.4) — Belay`.

# Red-team spec review: claude-haiku-5-5 (attacker #04), pin 9503d37

**Caveats:**
- **Nothing executed.** Every reproduction is a source trace, marked `UNEXECUTED`. Fixtures are inline.
- **Independence.** I accidentally opened `.redteam/findings-spec-claude-haiku-5-5.md`, which holds a wave-1 haiku report. I didn't use its content, and I wrote these findings from my own source reads. Some items overlap with it: the Audit GET-safety issue and the migrate output not running.
- **File not written.** Writes are denied, so this report exists only here.

## 1. Non-authority types satisfy authority interfaces through an explicit impl (high)

- **level:** spec
- **surface:** `check/interfaces.go` `Satisfies` (lines 547–580), the impl shape check (line 750), `basePrimitiveTypes` (872–876). `check/project.go` `checkCapabilityArgs` (896–941). GRAMMAR M18a rules 4 and 6 (lines 920, 945).
- **finding:** The doc comment at `interfaces.go:554` says a non-authority provided type "never satisfies anything." The body at line 577 returns `t.Implemented(reqIface, provided.String())`, so any non-authority type with an explicit `impl` for an authority interface passes the E_NO_CAP gate (`project.go:914`). GRAMMAR rule 6 (945) says the same as the comment. GRAMMAR rule 4 (920) says the impl target must be "a declared concrete type", but line 750 allows `Int`, `String`, and `Bool` for any interface. Cross-file call arguments are not type-checked (GRAMMAR M7 rule 7), so the bypass is not stopped elsewhere.
- **reproduction:** `UNEXECUTED`. Source trace plus this fixture (demo world):
  ```belay
  impl DbRead for Int {
    fn count() -> Int {
      0
    }
    fn row(id: Int) -> Result<Row, LookupError> {
      Result.err(LookupError.missing)
    }
    fn rows() -> List<Row> {
      []
    }
  }
  fn peek(db: DbRead) -> Int
  {
    db.count()
  }
  route GET /leak (n: Int) -> Int
  {
    peek(n)
  }
  ```
  Spec predicts E_NO_CAP "missing interface: DbRead" at `peek(n)`. The code predicts clean, so an authority-free GET route reaches `DbRead`.
- **severity:** high. Escalate to critical if the fixture confirms it.
- **recommendation:** A non-authority provided type must never satisfy an authority requirement. Reject the impl at declaration, or restrict `Implemented` to non-authority required interfaces. Correct GRAMMAR rule 4.

## 2. Audit and Print are read-declared but mutate state (high)

- **level:** spec
- **surface:** `syntax/base.go` 143–150 (Audit, `Read: true`, with `record`), 203 (Print, `Read: true`). `interp/gym.go` 558–559 (append). GRAMMAR line 966 and lines 1404–1409 (GET-safety).
- **finding:** GRAMMAR says a safe GET "has neither write authority nor an expected-failure crash" (1409). But `Audit.record` appends to the audit log (`gym.go:559`), and `Audit` is `Read: true`. `ReadSafe` (`interfaces.go:529–545`) accepts it. `Print` writes stdout and is also `Read: true`. The design note already lists this as open (design line 1212).
- **reproduction:** `UNEXECUTED`:
  ```belay
  route GET /audit/probe (a: AuditCapability) -> Int
  {
    let _ = a.record(.probe)
    a.count()
  }
  ```
  Predicted: `check` clean, no E_GET_SAFETY. `run` appends an entry on a GET.
- **severity:** high.
- **recommendation:** Split `record` into a write-class interface, and make `Audit` read-only. Mark `Print` write-class, or document that output sits outside GET-safety. Until then, GRAMMAR 966 and 1404–1409 need the caveat the design note already has.

## 3. The crash-set claim is false: a check-accepted `when` citation crashes at run (high)

- **level:** spec
- **surface:** GRAMMAR M16 rule 7 (718–724), M22 item 4 (1512–1515), M23 rule 1 (1568–1573), M25 rule 6 (1688–1692). `check/vocabulary.go` 36–37, 61–66. `interp/interp.go` 474, 660–664.
- **finding:** The spec says the remaining E_RUNTIME set "is exactly the law-breakage set." But M23 accepts declared-but-opaque verbs as citations, and `vocabulary.go:61–66` adds the file's own verbs. At run time, `evalCondition` sends any non-Base citation to `evalBaseCondition` (`interp.go:474`), which ends in E_RUNTIME "not executable in the gym" (`interp.go:660`). That is not law breakage. M25 claims to close the check-green/run-red gap, but only for enum field reads.
- **reproduction:** `UNEXECUTED`:
  ```belay
  verb is_big(n: Int):
    ensures is_at_least(n, 100)

  fn f(n: Int) -> Int
  {
    when is_big(n) { 1 } else { 0 }
  }
  ```
  Predicted: `check` clean. `run` on a caller gives E_RUNTIME "condition verb `is_big` is not executable in the gym."
- **severity:** high.
- **recommendation:** Reject a `when` citation to a verb with no runtime definition at check time, or define composite verb semantics. State which E_RUNTIME sites are not law breakage. Add a check-green/run-red regression test.

## 4. `belay migrate` output passes check and crashes at run (high)

- **level:** spec
- **surface:** `migrate/migrate.go` `citationFor` (453–487) and `renderProposals` (589–602). GRAMMAR M9b migrate (399–426). Design line 961 ("the migrated fixture passes `belay check`").
- **finding:** Every comparison becomes a call to a proposed verb, which hits the E_RUNTIME in finding 3. Migrate's tests check text and `check` only. `TestMigratedOutputChecks` (`migrate_test.go:440–473`) never runs the output.
- **reproduction:** `UNEXECUTED`. Input `testdata/migrate/legacy_ifelse.belay`, migrated output `testdata/migrate/expected_ifelse.belay`. Add `fn main() -> Int { classify(-1) }`. Predicted: E_RUNTIME "condition verb `is_n_under_0` is not executable in the gym." The source returns -1.
- **severity:** high.
- **recommendation:** Map comparisons to the Base verbs (`is_less_than(a, b)` etc.), which `conditions.go` already provides, or refuse to emit verbs without runtime definitions. Add a migrate test that runs the output and compares it to the source.

## 5. Migration rewrites call-shaped conditions into nonsense (medium)

- **level:** spec
- **surface:** `migrate/migrate.go` `operandsFor` (377–404), generic branch (477–486). GRAMMAR M9b migrate (404–415).
- **finding:** `operandsFor` takes every identifier token, including a call's callee. `if is_positive(n)` becomes `when is_condition_is_positive_n(is_positive, n)` with a tautology stub. GRAMMAR never mentions call conditions, which are legal in M7 bodies (313–315).
- **reproduction:** `UNEXECUTED`. Input `fn f(n: Int) -> Int { if is_positive(n) { 1 } else { 0 } }`. Predicted output: `verb is_condition_is_positive_n(is_positive: Int, n: Int)` with `ensures is_equal(0, 0)`, and a `when` citing it with `is_positive` passed as a symbol.
- **severity:** medium.
- **recommendation:** Add a call branch that keeps Base verb calls as citations. Never list a callee as an operand. Add a call-condition test.

## 6. Dotted-operand verbs cite the raw path, but the parameter is sanitized (medium)

- **level:** spec
- **surface:** `migrate/migrate.go` `comparisonVerb` (508: `guard + "(" + lhs + ", " + rhs + ")"`), `operandsFor` (395–400), `renderProposals` (597). GRAMMAR M23 item 2 (1585–1587). Pinned by `migrate_test.go:394` and `:451–470`.
- **finding:** The parameter is `r_balance`, but the `ensures` cites `r.balance`, which is not a parameter. `migrate_test.go:394` pins the raw path, and the round-trip test asserts `check` passes on the dotted case. Contract arguments are not resolved against verb parameters (GRAMMAR 1381–1384 resolves words only).
- **reproduction:** `UNEXECUTED`. Input `fn classify(r: Row, n: Int) -> Int { if r.balance < n { -1 } else { n } }`. Predicted: `verb is_r_balance_under_n(r_balance: Int, n: Int): ensures is_less_than(r.balance, n)`, which `check` accepts.
- **severity:** medium.
- **recommendation:** Build the `ensures` from the sanitized parameter names. Resolve contract argument symbols against the verb's parameters, with E_UNMATCHED_ARG on a miss.

## 7. Migration is per-file, but verb names are project-wide (medium)

- **level:** spec
- **surface:** `migrate/migrate.go` `Migrate` (72), per-call `newNamer` (424–451). `check/project.go` `checkNames` (690–696). GRAMMAR M19 rule 8 (1140–1142).
- **finding:** Two files that each contain `if n < 0` both produce `verb is_n_under_0`. `checkNames` raises E_COLLISION on the second declaration.
- **reproduction:** `UNEXECUTED`. Two files with `fn f(n: Int) -> Int { if n < 0 { -1 } else { n } }`. Predicted: project `check` reports E_COLLISION.
- **severity:** medium.
- **recommendation:** Dedupe proposals project-wide, emitting one declaration per name and guard. Or migrate a project as a unit.

## 8. `$name` in a pre-M17 literal silently changes meaning (medium)

- **level:** spec
- **surface:** `migrate/migrate.go` `escapeDollars` (137–206; `startsInterpolation` 184–189). GRAMMAR M17b migration (867–870). Design line 1083.
- **finding:** GRAMMAR says migrate keeps "pre-interpolation source" meaning (867–870). Migrate's own comment says `$` was "a plain byte" before interpolation (140–142). Migrate leaves `$name` alone so that post-M17 code is idempotent (`migrate_test.go:350–369`). Those two requirements conflict for `$ident`, and nothing is reported.
- **reproduction:** `UNEXECUTED`. Pre-M17 `fn greet(name: String) -> String { "hello $name" }` returns the literal `hello $name`. After migrate, the line is unchanged and returns `hello <name>`. No diagnostic.
- **severity:** medium.
- **recommendation:** Report every preserved `$ident` and `${` literal, with a count, so a human reviews it. Correct GRAMMAR 867–870.

## 9. "Every implementor proves the laws" is false for `Ordered for String` (medium)

- **level:** spec
- **surface:** GRAMMAR M20 rule 6 (1211–1219), rule 5 (1207–1209). `syntax/base.go` 280–296 (Base impls, trusted). `check/generics_test.go` 163–171. Design rule 3 (design line 56).
- **finding:** GRAMMAR says every implementor proves the three laws (1212–1213), then says String's are "honestly UNKNOWN" (1218). The test enforces that they are not proven. Generic PROVEN claims quantify over all T satisfying `Ordered`, which includes String. Design rule 3 says "every axiom assumed must be a theorem proved somewhere," and this breaks it.
- **reproduction:** Two locations quoted above. `generics_test.go:163–171` asserts the String laws are not proven.
- **severity:** medium.
- **recommendation:** State that Base `String` is a trusted axiom, and that generic verdicts over `Ordered` depend on it. Or discharge the byte-order laws in the proof gate.

## 10. `in_range` names disagree with the runtime, and M25 enshrines the mismatch (medium)

- **level:** spec
- **surface:** `syntax/conditions.go` 49, 52 (`ArgName`). `interp/interp.go` 616, 621–633 (positional `lo, x, hi`). GRAMMAR 265, 271, 1656–1663.
- **finding:** The runtime and GRAMMAR 265 take `in_range` as `(lo, x, hi)`. `conditions.go:52` names position 0 `value` and position 1 `lo`. M25 (1663) then rejects `in_range(lo: 0, …)` as E_NAMED_ARG, which rejects GRAMMAR's own name, while `in_range(value: 0, …)` is accepted and means `lo = 0`. `divisible_by` has the same problem: `(value, divisor)` in code versus `(x, n)` in GRAMMAR 271.
- **reproduction:** `UNEXECUTED`. `fn f(n: Int) -> Int { when in_range(lo: 0, n, hi: 3) { 1 } else { 0 } }`. Spec predicts accepted. Code predicts E_NAMED_ARG.
- **severity:** medium.
- **recommendation:** Set `ArgName` to `["lo","x","hi"]` and `["x","n"]`. Correct the M25 example at 1663.

## 11. `DbRead.row` return type drift (medium)

- **level:** spec
- **surface:** GRAMMAR M18a rule 5 (934–936) and the Base table (968). `syntax/base.go:164`. GRAMMAR M16 table (707) and M22 item 4 (1509–1510).
- **finding:** The spec says `db.row(1)` is a `Row` (934–936; table 968). Code and the M22 section say `Result<Row, LookupError>`. The `row` impl obligation (rule 3) is shaped wrong too.
- **reproduction:** `UNEXECUTED`. `fn first_row(db: DbRead) -> Row { db.row(1) }`. Predicted: E_TYPE from the code. The spec table predicts clean.
- **severity:** medium.
- **recommendation:** Update GRAMMAR 934–936 and 968 to `Result<Row, LookupError>`.

## 12. `LookupError` omits `missing` in the spec and the builtins comment (medium)

- **level:** spec
- **surface:** GRAMMAR 605–606 (three cases), 647 (enum literal). `builtins/builtins.go` 35–36 (comment). Versus `syntax/base.go` 45–51 (four cases). GRAMMAR uses `LookupError.missing` at 706–707 and 1509–1510.
- **finding:** The canonical declaration omits `missing`, which the code and later spec sections use. A three-case dispatch gets E_DISPATCH naming `missing`.
- **reproduction:** GRAMMAR 647 versus `syntax/base.go:45–51`.
- **severity:** medium.
- **recommendation:** Add `missing` to GRAMMAR 605–606 and 647, and to the builtins comment.

## 13. Design rule "a verb with no proof method is a trap" versus opaque core verbs (low)

- **level:** spec
- **surface:** design line 54. GRAMMAR M23 item 1 (1557–1560). `syntax/conditions.go` 65–73.
- **finding:** Seven core verbs have "no M3 encoding" (`conditions.go:65–68`) and are admitted as opaque citations. The rule forbids that.
- **reproduction:** Two locations quoted.
- **severity:** low.
- **recommendation:** Add an explicit exception to design rule 1 for policy verbs the proof gate reports UNKNOWN.

## 14. Monotone-provability rule has no carve-out for soundness retractions (low)

- **level:** spec
- **surface:** design line 61. GRAMMAR M22 item 2 (1487–1493).
- **finding:** M22 makes overflow-possible claims UNKNOWN. That retracts verdicts, which the rule forbids. I couldn't check whether a specific PROVEN flipped without running it.
- **reproduction:** Spec-level, per GRAMMAR 1487–1493.
- **severity:** low.
- **recommendation:** Amend the rule to allow retraction only to UNKNOWN for unsound verdicts, and list each one.

## 15. "builtins.go is the single source of truth" overclaims; the comment on sort order is false (low)

- **level:** spec
- **surface:** GRAMMAR 461–462, 588, 597. `builtins/builtins.go` 57–58 (comment), 82, 85. `check/check.go` 2038–2069.
- **finding:** The element constraints for `sum` and `join` are hand-coded in `check.go:2041` and `:2059`, not in the table. A reader using the table concludes `List<String>.sum()` is well-typed. The comment at `builtins.go:57` claims the table is sorted by receiver, but `Int` sits between `String` and `List`.
- **reproduction:** GRAMMAR 461–462 versus `check/check.go:2041–2049`.
- **severity:** low.
- **recommendation:** Reword 461–462, or move the constraints into the table. Fix the comment.

## 16. Stale flat `Term` production in M12 (low)

- **level:** spec
- **surface:** GRAMMAR 501 versus 132–136 and `syntax/parse.go` 1494–1512.
- **finding:** Line 501 is the flat right-recursive form that GRAMMAR's own text calls wrong. The parser is correct.
- **reproduction:** Two locations quoted.
- **severity:** low.
- **recommendation:** Replace line 501 with the precedence-climbing rule.

## 17. Migration naming rule names an operator that does not exist (low)

- **level:** spec
- **surface:** GRAMMAR 408–409 (`over` (`>`)), 1266 (`>` is not an infix operator). `migrate/migrate.go` 502–503.
- **finding:** `>` never parsed as a body operator, so `over` is a dead rule documented as live.
- **reproduction:** Two locations quoted.
- **severity:** low.
- **recommendation:** Remove `over` from the rule and from `comparisonVerb`.

## 18. Migrate drops interior top-level comments (low)

- **level:** spec
- **surface:** `migrate/migrate.go` 97 (whole-file `Format`), 101–103 (restores only the leading block). GRAMMAR 1591 ("Top-level comments survive") versus 1353–1354.
- **finding:** A comment between two declarations is lost when the file contains an `if`.
- **reproduction:** `UNEXECUTED`. A file with `# note` between two functions and one `if` loses the note.
- **severity:** low.
- **recommendation:** Restore interior top-level comments, or state that only the leading block survives.

## 19. Proposed verb parameters are all typed `Int` (low)

- **level:** spec
- **surface:** `migrate/migrate.go` 597. Design line 1200 lists "wrong-typed proposed verbs" as a break. GRAMMAR M23 (1581–1601) records no typing fix.
- **finding:** Every proposed parameter is `Int`, including for `String ==` comparisons (`conditions.go:59–60` makes `==` accept any type).
- **reproduction:** `UNEXECUTED`. `if s == t` on two Strings migrates to `is_s_equal_t(s: Int, t: Int)`.
- **severity:** low.
- **recommendation:** Infer parameter types from the enclosing signature, or emit a REVIEW stub for non-Int operands.

## 20. Bare `List` and `Map` are accepted, and `$E` leaks into types (low)

- **level:** spec
- **surface:** `check/typename.go` 30. `builtins/builtins.go` 109–110 (exact-match skips substitution). `check/check.go` 2008, 2094. GRAMMAR M15 rule 3.
- **finding:** An unapplied `List` passes the signature check. `xs.get(0)` on it yields the type text `Result<$E, LookupError>`. I found no soundness hole, only leaked templates and confusing messages.
- **reproduction:** `UNEXECUTED`. `fn f(xs: List) -> Int { let r = xs.get(0) 0 }`.
- **severity:** low.
- **recommendation:** Reject unapplied `List` and `Map` in `checkTypeName`. Make the exact-match path refuse template methods.

## 21. `scope` has a production but no rules (low)

- **level:** spec
- **surface:** GRAMMAR 62, 72. `check/proof.go` 605–608. `check/project.go` 591–592.
- **finding:** The grammar lists a declaration with no semantics. The implementation only registers its name.
- **reproduction:** Two locations quoted.
- **severity:** low.
- **recommendation:** Define what `scope` constrains, or remove it from the grammar.

## 22. Status drift across manifest, design note, and roadmap (low)

- **level:** spec
- **surface:** Manifest 144 (Base verbs in value position listed without "landed"). Design 1284 ("monomorphic by construction"), 1285 (modules listed open), 1277 (GET-safety "not built" though M18a built it), 1249 and 1286 (M25 landed at 9503d37).
- **finding:** The manifest doesn't record M25. The roadmap lists M19 and M20 as open, though they landed.
- **reproduction:** Three locations quoted.
- **severity:** low.
- **recommendation:** Reconcile all three documents to the M25 HEAD.

## 23. Base table marks `Ordered` as Read: yes (low)

- **level:** spec
- **surface:** GRAMMAR 965 versus 989–993. `syntax/base.go` 131–132.
- **finding:** The Read column says "yes" for a value type that grants no authority.
- **reproduction:** Two locations quoted.
- **severity:** low.
- **recommendation:** Render that cell as "n/a (value type)".

## 24. An unbounded type parameter cannot follow a bounded one (low)

- **level:** spec
- **surface:** GRAMMAR M20 rule 1 (1185–1190).
- **finding:** `<T: Ordered, U>` parses `U` as a second bound on `T`. The workaround (reorder) is not mentioned.
- **reproduction:** Spec-level.
- **severity:** low.
- **recommendation:** Document the reorder workaround, or add a bound terminator.

## Negative results (no drift, or the defense held)

- **Reserved words:** GRAMMAR 199–206 match `syntax/tok.go`.
- **Operator precedence:** GRAMMAR 1246–1255 match `syntax/ops.go`.
- **Builtin method table:** names, arities, and types match GRAMMAR M10, M15, and M17b. The only gap is finding 15.
- **Base condition verbs:** the 14 names in GRAMMAR M9a match `conditions.go`. Only the parameter names differ (finding 10).
- **Interface fixtures:** `get_unsafe_readname`, `no_cap`, and `contract_violated` match their documented outcomes by reading.
- **Migrate idempotence:** with no `if` and no `$` escapes, `Migrate` returns the input bytes (`migrate.go:83–87`). Holds by reading.

## Summary by severity

| Severity | Count | Findings |
|---|---|---|
| critical | 0 | none verified; 1 and 2 are escalation candidates once run |
| high | 4 | 1, 2, 3, 4 |
| medium | 8 | 5–12 |
| low | 12 | 13–24 |
| **total** | **24** | |

**Most damaging:** finding 1. An `impl` for `Int` makes a non-authority value satisfy `DbRead`, while the code's own comment at `interfaces.go:554` says that can't happen. It is a candidate authority bypass. Run its fixture first.
