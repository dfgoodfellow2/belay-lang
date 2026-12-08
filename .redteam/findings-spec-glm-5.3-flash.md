# Red-team findings — spec level (attacker #05, GLM-5.3-Flash)

**Corpus state at attack time.** Manifest verified at v2.4 (`# Manifest (v2.4) — Belay`, line 18 of the note). Git HEAD in `~/Projects/Personal/belay` is `9503d37` ("M25: Base verbs in value position"), **one commit ahead of the stated corpus `9b6925f`** — M25 landed on top of it. Nothing is stale: the attacked surfaces (docs/GRAMMAR.md, builtins/builtins.go, syntax/, migrate/, check/interfaces.go) are current at `9503d37`, and the manifest-vs-design-note drift this creates is itself finding 7. I proceeded rather than stopping because the contract is fresher, not older, than stated.

**Verification-environment note (required disclosure).** Three stale `belay` installs shadowed HEAD: `~/.local/bin/belay` (on PATH), `~/go/bin/belay`, and the repo-root `./belay` (gitignored build artifact). Against the stale binary, M24's `E_UNKNOWN_TYPE` and M25's value-position Base calls both "failed" — artifacts, not findings. I rebuilt all three to HEAD (`go build -o <path> ./cmd/belay`); **no tracked target file was edited**. Every CLI result below is from the HEAD build; library claims are additionally pinned by `go test ./syntax/ ./builtins/ ./migrate/ ./check/ ./interp/` — all green. Attack fixtures live in `.redteam/fixtures/`.

---

## 1. `in_range`'s declared parameter names invert the verb's semantics — a named call the checker accepts and the runtime answers wrongly

- **level:** spec
- **surface:** `syntax/conditions.go:52` vs `interp/interp.go:617-633`, `check/vc.go:1673-1677`, `docs/GRAMMAR.md:266` (M9a rule 5), `docs/GRAMMAR.md:1663` (M25 rule 1), manifest line 56
- **finding:** The Base table declares `in_range` with `ArgName: []string{"value", "lo", "hi"}` — position 0 is named `value`. But the executable semantics everywhere — interpreter (`lo, ok := intArg(0); x, ok := intArg(1); hi, ok := intArg(2)`; returns `lo <= x && x < hi`), the SMT encoding (`(and (<= arg0 arg1) (< arg1 arg2))`), and both docs (`in_range(lo, x, hi)` — manifest line 56 and GRAMMAR M9a rule 5 spell the value in the *middle*) — treat position 0 as `lo` and position 1 as the value. The M24 named-argument gate (`E_NAMED_ARG`) reads exactly the scrambled table, so: (a) the documented spelling `in_range(lo: 0, x: 5, hi: 10)` is **rejected** with a nonsense did-you-mean ("did you mean `hi`?" for `lo`, which *is* a declared name); and (b) the table-correct spelling `in_range(value: 5, lo: 0, hi: 10)` is **accepted** and evaluates to `false` (it computes `5 <= 0`), while the names tell the reader `value=5 ∈ [0, 10)` → `true`. Every other Base verb's names (`expired(now, t)`, `divisible_by(value, divisor)`, `is_positive(value)`) match its semantics; `in_range` is the one scrambled entry, and it sits on the flagship condition verb the branch-assumption proof boost runs through.
- **reproduction:** fixture `.redteam/fixtures/spec_inrange_order.belay`
  - `belay run` on `in_range(lo: 0, x: 5, hi: 10)` → exit 2: `E_NAMED_ARG: named argument 'lo' is not a parameter of 'in_range'` (hint: `in_range` declares: value, lo, hi).
  - `belay run` on `in_range(value: 5, lo: 0, hi: 10)` → accepted, prints `in_range(value: 5, lo: 0, hi: 10) -> false` — the accepted spelling computes the opposite of what its labels state.
  - Positional cross-check: `in_range(5, 0, 10)` → `false` (code reads arg0=`lo`), matching the docs' `(lo, x, hi)` order and contradicting the table's `(value, lo, hi)`.
- **severity:** high
- **recommendation:** Change `syntax/conditions.go:52` to `ArgName: []string{"lo", "value", "hi"}` (or rename per the docs' `x`), and pin it with a table-vs-semantics test (`TestBaseVerbNamesMatchSemantics`) so the next verb cannot ship name-inverted.

## 2. `belay migrate` hard-codes `Int` for every proposed verb parameter — it emits wrong declarations for String/Bool conditions and `belay check` stays green

- **level:** spec
- **surface:** `migrate/migrate.go:589-602` (`renderProposals`, line 597: `params[i] = name + ": Int"`) vs `docs/GRAMMAR.md:399-426` (M9b migrate rules), `docs/GRAMMAR.md:1601` ("Migrate output round-trips through `belay check`"), manifest line 58
- **finding:** The migration spec presents the comparison rewrite as a general mechanical rule (`a < b` → `verb is_a_under_b(a: Int, b: Int): ensures is_less_than(a, b)`), but `<` over `String` is legal since M20 (byte order) and legacy `if s < t` was legal M7 surface. The tool emits **every** proposed parameter as `Int`, unconditionally, and comparison-shaped proposals get **no** `# REVIEW` comment (only the generic `is_condition_*` placeholder does). So migrating `if s < t { s } else { t }` (Strings) produces `verb is_s_under_t(s: Int, t: Int): ensures is_less_than(s, t)` while the call site passes Strings — a declared Int verb guarding a String ordering. The output passes `belay check` (`ok: true`), so the documented round-trip claim holds only because composite-verb citation arguments are not sort-checked (Base verbs are — see the contrast in finding 3's notes), and the wrongness enters the reviewed ledger looking mechanical and verified. The same `Int` hard-coding mis-types the Bool-valued generic case: `if s.contains("$5 total")` proposes `verb is_condition_s_contains(s_contains: Int)` with a Bool-typed call argument.
- **reproduction:** fixture `.redteam/fixtures/pick.belay` → `belay migrate -w` → emitted file:
  ```
  verb is_s_under_t(s: Int, t: Int):
    ensures is_less_than(s, t)

  fn pick(s: String, t: String) -> String
  {
    when is_s_under_t(s, t) { s } else { t }
  }
  ```
  `belay check` on the migrated file → `{"ok":true}` (exit 0). Bool case: `.redteam/fixtures/legacy.belay` → `verb is_condition_s_contains(s_contains: Int)` cited with `s.contains` → also `ok: true`.
- **severity:** high
- **recommendation:** Type the proposed parameter from the operand's kind (String/Bool/Int) in the migrate pre-pass — the tool already knows the legacy condition text — or at minimum emit the REVIEW comment for *every* proposal whose operand sort it cannot prove is `Int`.

## 3. Interface method contracts skip `E_UNMATCHED_WORD` — the M23 "typos are errors" rule has a hole exactly on the surface M18a added, and the pre-M23 failure mode returns through it

- **level:** spec
- **surface:** `check/interfaces.go:720-745` (`checkImpl` vocabulary-checks only the *impl's* contracts, line 743) and `check/check.go:271-301` (the declaration loop has no `InterfaceDecl` case) vs `docs/GRAMMAR.md:1553-1575` (M23 rule 1: "A contract citation (`requires`/`ensures`, plain or M20 compound) ... A word matching nothing is `E_UNMATCHED_WORD`")
- **finding:** M23's headline rule — a contract typo is a loud error with did-you-mean candidates, replacing the old behavior where "the proof gate blamed 'the M3 fragment'" — is enforced for `fn`/`route`/impl-method contracts but **not** for the contracts written on interface methods themselves. The same typo that is `E_UNMATCHED_WORD` on an `fn` passes `belay check` silently inside an `interface` and surfaces only at proof time as an honest-but-wrongly-attributed UNKNOWN ("the M3 fragment is conservative"). The interface contract is also the impl's obligation and the caller's guarantee (assume-guarantee), so the typo'd axiom propagates: every impl of the interface inherits an unprovable obligation spelled with a word that does not exist. `testdata/interfaces/` has no fixture exercising a typo'd interface contract, which is why the M23 sweep missed it.
- **reproduction:** fixture `.redteam/fixtures/spec_iface_typo.belay`:
  ```
  interface Temp read
  {
    fn hot(t: Int) -> Bool
      ensures is_positve(t)
  }

  impl Temp for Int
  {
    fn hot(t: Int) -> Bool
    {
      is_positive(t)
    }
  }
  ```
  - `belay check` → `{"ok":true}` (no `E_UNMATCHED_WORD`).
  - `belay proof` → exit 3, `E_UNKNOWN: cannot decide claim: ensures is_positve(t)` with hint "the M3 fragment is conservative".
  - Contrast (fixture `.redteam/fixtures/spec_fn_typo.belay`): the identical `ensures is_positve(t)` on an `fn` → exit 2, `E_UNMATCHED_WORD: unmatched contract word: is_positve`, hint `did you mean 'is_positive'?`.
- **severity:** high
- **recommendation:** In `checkImpl` (or the decl loop), also call `c.checkContractWords` over each `InterfaceMethod`'s declared contracts, anchored at the interface declaration site — and add a `testdata/interfaces/` fixture with a typo'd interface contract as the regression.

## 4. `belay proof` and `belay build` are pinned to the `demo` world — a project-world program cannot pass the proof gate, including the repo's own flagship M18a fixture

- **level:** spec
- **surface:** `docs/GRAMMAR.md:1034-1038` (M18b rule 2: "`belay check --world NAME` ... `belay proof` and `belay build` use the default world") vs `check` (which accepts `--world`) vs the corpus fixture `testdata/interfaces/precise.belay` (declares `world local`)
- **finding:** Worlds were introduced so a deployment profile is a declaration, and the proof gate is the system's core promise ("the machine verifies the bodies"; manifest: "the documented agent loop runs both" check and proof). But only `check` takes `--world`; `belay proof` has no `--world` flag and always runs the default `demo` world, so any function whose signature requires an authority provided by a project world is **structurally unprovable** — proof fails with `E_WORLD` (exit 2) before a single VC is generated. The repo's own flagship precise-capability-typing fixture demonstrates the break: `testdata/interfaces/precise.belay` checks clean under `--world local` but `belay proof` exits 2 with `E_WORLD: 'RowStore' is not provided by world 'demo'`. `belay build` fails the same file with a *different* code (`E_BUILD: cannot build 'first_row': parameter 'src' has type 'RowStore'`), so the same root cause produces two different diagnostics on the two commands. The spec states the demo-world pin as a bare rule without acknowledging that it removes the proof promise from every project-world program — the one place the assume-guarantee machinery is supposed to pay off.
- **reproduction:**
  - `belay check --world local testdata/interfaces/precise.belay` → `{"ok":true}`.
  - `belay proof testdata/interfaces/precise.belay` → exit 2, `E_WORLD ... 'RowStore' is not provided by world 'demo'` (and `belay proof --world` is "flag provided but not defined").
  - `belay build -o ... testdata/interfaces/precise.belay` → exit 2, `E_BUILD ... cannot build 'first_row'`.
- **severity:** medium
- **recommendation:** Either give `belay proof`/`belay build` a `--world` flag (worlds are declarations; the proof gate only needs the interface tables, not a runtime), or document explicitly that project-world authority signatures are check-only today and record it as a roadmap item — and note the E_WORLD/E_BUILD diagnostic split.

## 5. Narrowed method sets are enforced only at run time — "no db writes in the demo realm" is a runtime surprise, contradicting the worlds promise the manifest sells

- **level:** spec
- **surface:** `docs/GRAMMAR.md:1048-1049` (M18b rule 3: "The runtime enforces the narrowed set") and `docs/GRAMMAR.md:1075-1079` (rule 8's E_WORLD coverage list omits method-level narrowing) vs manifest line 122 ("'no network in the demo realm' is a type-level fact rather than a runtime surprise") and manifest M18b bullet ("the narrowed method set is enforced at the call")
- **finding:** The worlds pitch is declaration-time safety: authority the world does not provide is `E_WORLD` at declaration. That holds for an **absent** capability (`NetCapability` in `demo` → `E_WORLD` at check). It does **not** hold for a **narrowed** one: `DbCapability` is provided by `demo` but narrowed to `DbRead` (read-only ScratchDb), and a call to `db.delete(1)` — authority the demo world does not provide — is **check-green** and refuses only at run time with `E_RUNTIME`. So the spec's own slogan ("same interfaces, safer implementations" as a type-level fact) is kept for capability presence and silently dropped for capability narrowing, with no documented acknowledgment of the asymmetry. A checked-ok program is guaranteed to die at run time in the selected world — precisely the "runtime surprise" the manifest line claims worlds eliminated.
- **reproduction:** fixture `.redteam/fixtures/spec_narrow_delete.belay` (`fn main(db: DbCapability) -> Int { let _ = db.delete(1); db.count() }`):
  - `belay check` → `{"ok":true}` (exit 0).
  - `belay run` → exit 4, `E_RUNTIME: capability 'db' has no method 'delete'` (available: count, row, rows).
  - Contrast (`.redteam/fixtures/spec_net_demo.belay`): `fn main(net: NetCapability)` → `E_WORLD` at check, as promised.
- **severity:** medium
- **recommendation:** Cheapest: extend the world check to method level — a call whose method is outside the world's narrowed closure for the receiver head is `E_WORLD`/`E_TYPE` at check time (the declared tables already carry `prog.Methods`). If runtime-only is deliberate for v1, say so in M18b rule 3 and qualify the manifest's "type-level fact" claim.

## 6. GRAMMAR contradicts itself on `DbRead.row`'s return type — the M18a Base table was never updated for M22, and README repeats the stale form

- **level:** spec
- **surface:** `docs/GRAMMAR.md:968` (M18a rule 8 table: `row(id: Int) -> Row`) vs `docs/GRAMMAR.md:1511` (M22 rule 4: `DbRead.row(id: Int) -> Result<Row, LookupError>`) vs `syntax/base.go:164` (`Return: resultOf("Row")`); also `README.md:202` ("`db.row(1)` is a `Row`")
- **finding:** The M22 soundness arc changed `DbRead.row` (and `FsRead.read`) to return `Result<..., LookupError>`; the code and the M22 section agree, and `FsRead.read` in the M18a table was updated (line 970 says `Result<String, LookupError>`) — but `DbRead.row` in the **same table** still reads `-> Row`. A reviewer or agent reading the M18a table writes `let name = db.row(1).name`, which M25 rule 6 rejects at check time (`E_TYPE: 'Result' is an enum and has no field 'name'`), so the stale line documents a program shape the compiler refuses. The internal contradiction (line 968 vs line 1511) is exactly the grammar-vs-code drift class the M24 cleanup batch claimed to have reconciled.
- **reproduction:** grep of GRAMMAR.md — line 968 `row(id: Int) -> Row` vs line 1511 `DbRead.row(id: Int) -> Result<Row, LookupError>`; code `syntax/base.go:164` `resultOf("Row")`. Verified consequence: fixture `.redteam/fixtures/spec_dbrow_field.belay` → `belay check` exit 2, `E_TYPE: 'Result' is an enum and has no field 'name'`.
- **severity:** medium
- **recommendation:** Update GRAMMAR line 968 (and README line 202) to `row(id: Int) -> Result<Row, LookupError>`; a one-line grep for `-> Row` in docs would have caught it.

## 7. Manifest v2.4 is one milestone behind the design note and the code — its "citation only" rule is now false, and a roadmap item it lists as open has landed

- **level:** spec
- **surface:** manifest lines 20, 56, 144, 164 vs design note lines 1280, 1286, 1307 vs the M25 landing `9503d37`
- **finding:** The design note records "M25 landed (session 65); next is red-team pass 2 (wave 2)" and marks "Base verbs in value position: LANDED (M25, `9503d37`)". The manifest — the external-facing distillation that "states what is decided" — still ends its milestone list at M24 (lines 20, 164), still states the M9a rule as "A `when` condition is a **citation only**" (line 56, now false: M25 made Base condition verbs Bool-valued call expressions, verified by fixture), and still lists "Base verbs in value position (retires the M9a condition-only limit)" as an open Tier-2 item (line 144). A reader trusting the manifest gets the pre-M25 language: the exact staleness the red-team spec level exists to catch, in the document whose job is to be current.
- **reproduction:** the three quoted locations vs design note 1280/1286 and the verified behavior (fixture `.redteam/fixtures/spec_inrange_order.belay`: `let a = is_positive(3)` in value position — check ok, run returns `true`).
- **severity:** medium
- **recommendation:** Bump the manifest to v2.5 for M25 (milestone line, the when-rule wording, Tier-2 state) — the design note already carries the record.

## 8. GRAMMAR's M12 section still prints the flat right-recursive `Term` production that the same document declares "wrong"

- **level:** spec
- **surface:** `docs/GRAMMAR.md:501` (M12: `Term := Unary (("+" | "-" | "++" | "*" | "/" | "%") Term)*` — right-recursive) vs `docs/GRAMMAR.md:132-135` ("Term is **precedence-climbing**, not right-recursive ... an earlier flat production that grouped to the right was wrong")
- **finding:** The supplemental section explicitly states the flat right-recursive production was a bug that was fixed (mirroring `parseTermPrec`), and the M12 section — added later — reintroduces the flat form as the law-claim term grammar while its own rule 1 says the law tier "reuses the pinned operator table and climbing rule". The parser is left-associative; only the M12 ebnf block is stale. A reader implementing from the M12 block would rebuild the grouping bug M24 fixed for `implies`.
- **reproduction:** fixture `.redteam/fixtures/spec_term_assoc.belay` (law `x - y + z == x + z - y`): `belay proof`'s overflow-guard trace shows `(+ (- x y) z)` — left-associative — so the parser follows the climbing rule, not the M12 ebnf.
- **severity:** low
- **recommendation:** Replace the M12 block with the climbing productions (or a pointer to the supplemental block) so one term grammar is printed once.

## 9. Composite verb grammar: design note says `ENSURES*`, GRAMMAR and the parser say `ENSURES+`

- **level:** spec
- **surface:** design note line 104 (`verb NAME(param: Type, ...):  ENSURES*`) vs `docs/GRAMMAR.md:68` (`VerbDecl := "verb" NAME TypeParams? "(" Params? ")" ":" ENSURES+`)
- **finding:** The design note is the authority for the language, and it allows a composite with zero constituents; GRAMMAR requires at least one and the parser enforces it ("verb declaration requires at least one `ensures` line"). The two documents disagree on whether an empty composite is legal. The parser's choice is defensible (an empty conjunction is vacuous), but the authority document says otherwise — a reader migrating a design-note example with no ensures line hits an unexplained rejection.
- **reproduction:** fixture `.redteam/fixtures/spec_verb_zero.belay` (`verb empty_verb(x: Int):` with no ensures) → `belay check` exit 2, `E_PARSE: verb declaration requires at least one 'ensures' line`.
- **severity:** low
- **recommendation:** Fix the design note to `ENSURES+` (or make the parser accept zero with a VACUOUS verdict — the M12 translation-level precedent already exists).

## 10. There is no way to write a Boolean literal, and the docs never say so — `fn f() -> Bool { true }` is a confusing "unknown symbol"

- **level:** spec
- **surface:** `docs/GRAMMAR.md:228-229` (M9a `Atom` production: `sym | string | int | atom | "(" Expr ")" | WhenExpr | "..." | ListLit | MapLit | Comprehension` — no Bool literal) vs `docs/GRAMMAR.md:799-801` (M17 rule 8: Bool "renders `true`/`false`"), vs `syntax` (no `true`/`false` keyword or literal anywhere; grep over the package returns nothing)
- **finding:** Bool is a first-class type with canonical `true`/`false` rendering (interpolation, audit output), but the body grammar has no Bool literal and no Base verb or reserved word produces one by spelling. A body that must *return* a constant Bool (`fn is_valid() -> Bool { true }` — a shape the crash/Result and GET-safety examples naturally suggest) is rejected with `E_UNMATCHED_WORD: unknown symbol: true` and did-you-mean hints that point nowhere useful. The only spellings are computations (`1 == 1`, `is_equal(0, 0)`, `is_positive(1)`), which the docs never state. The grammar and the code agree (this is not grammar-vs-code drift); the drift is between the documented display rule ("true/false are the canonical form") and the absence of any documented way to author that form.
- **reproduction:** fixture `.redteam/fixtures/spec_bool_lit.belay` (`fn main() -> Bool { true }`) → `belay check` exit 2, `E_UNMATCHED_WORD: unknown symbol: true`; `belay parse` on the same file is `ok:true` (the rejection is checker-side, with no repair hint naming the actual spelling).
- **severity:** low
- **recommendation:** Add `true`/`false` as body atoms (they are already runtime values in both backends), or document the `is_equal(0, 0)` spelling at the M9a rules where holes and citations are taught.

---

## Defenses that held (negative results, verified)

- **builtins tables vs GRAMMAR — no drift.** All three method tables (M10 baseline, M15 parametric, M17b surface) match `builtins/builtins.go:59-95` method-for-method, signature-for-signature, including the `Result<..., LookupError>` returns and `join`'s element constraint. The "single source of truth" claim holds.
- **Reserved words.** GRAMMAR's inline list plus the separately noted `if`/`else` equals the lexer's 40-entry table (`syntax/tok.go:104-151`), matching manifest v2.4's version-note claim.
- **Migration idempotence and byte-preservation.** Re-running `belay migrate` on its own output rewrites nothing; `fmt -w` on migrated output round-trips and still checks green (`migrate.go`, verified on `.redteam/fixtures/legacy.belay` and `pick.belay`).
- **Citation sort-checking for Base verbs.** `when is_positive(s)` with a String is `E_TYPE` naming the expected sort — the gate exists where the table declares sorts (the hole is composite citations, finding 2's enabler).
- **Opaque-verb named-argument exemption.** `ensures smt.eq(a: x, b: y)` passes as documented (M24 rule 5).
- **Runtime narrowing enforcement exists** (finding 5 is about the missing *check-time* enforcement, not the runtime one): `belay run` refuses `db.delete` with the narrowed method list as the hint.
- **M24/M25 mechanisms verified at HEAD:** `E_UNKNOWN_TYPE` on unapplied unknown heads (with did-you-mean), value-position Base calls in check/run interp.

## Summary

| severity | count | findings |
|---|---|---|
| critical | 0 | — |
| high | 3 | 1 (in_range name inversion), 2 (migrate Int hard-coding), 3 (interface contract words skip E_UNMATCHED_WORD) |
| medium | 4 | 4 (project worlds unprovable), 5 (narrowing runtime-only), 6 (row return-type contradiction), 7 (manifest behind M25) |
| low | 3 | 8 (M12 flat Term), 9 (ENSURES* vs +), 10 (no Bool literal) |

**Most damaging attack:** finding 1 — `in_range`'s declared parameter names invert its semantics. It is not a doc typo: the E_NAMED_ARG gate enforces the wrong names, the docs' spelling is rejected, the table's spelling is accepted and computes the opposite of what its labels claim, and it sits on the condition verb every branch-assumption proof runs through. One line in `syntax/conditions.go:52` fixes it.
