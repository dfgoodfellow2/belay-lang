> Earlier-generation audit (repo HEAD 82d30f7, M18–20). Superseded as canonical by the M25 audit; retained per the history-as-data doctrine.

# Red-team findings — spec review (attacker #05, GLM-5.3-Flash, Second lineage)

- **Date:** 2026-11-26
- **Corpus:** belay @ `82d30f7` (M18b/M19/M20 landed); manifest self-reports **v2.2** (the task prompt's "manifest v1.8" is stale — noted in the preamble, not a finding against the corpus).
- **Method:** GRAMMAR.md diffed against `builtins/builtins.go`, `syntax/tok.go`, `check/check.go`, `check/proof.go`, `migrate/migrate.go`; every executable claim re-run through a checker/migrate/prove harness at `.redteam/fixtures/harness/` (`go test -v .` in that directory; it imports the belay packages via a replace directive and edits nothing in the target).
- **Second pass:** every finding was re-run for reproducibility, and each drift class was swept for sibling instances — that sweep found the dotted-operand migration hard failure and the unchecked contract lines (folded into findings 1 and 5), and the `Ordered`/Base-table staleness (folded into finding 2). One suspected sibling was checked and *cleared*: `Ordered` is correctly reserved in code (`IsBaseName` true).
- **Level run:** spec.

## 1. `belay migrate` emits wrong-typed proposed verbs — and hard-fails on dotted operands

- **level:** spec
- **surface:** `docs/GRAMMAR.md` "belay migrate" (lines ~347-362) + `migrate/migrate.go` (`insertProposedVerbs` line 449, `freeIdents` line 371) + `check/check.go` (verb-citation checking)
- **finding:** The migrate spec says a non-comparison condition "gets a generic `is_condition_<params>` proposal whose body is a self-citation placeholder for human review" and that migration is mechanical, deterministic, and idempotent. The implementation breaks that in two ways:
  1. **Wrong types, silently.** Every proposed parameter is hardcoded `: Int` (`params[i] = name + ": Int"`). For a String condition the emitted verb cites against the wrong type — and the checker accepts it, because a user-declared verb citation in a `when` condition is never type- or arity-checked (see finding 5). The migrated file passes `belay check` clean while citing `is_condition_s(s: Int)` with a `String` argument.
  2. **Hard failure on dotted operands.** `freeIdents` keeps dotted `TokPath` texts as parameter names, so migrating `if db.ready < n` inserts `verb ...(db.ready: Int)` — not a legal parameter — and the whole migration aborts with `E_PARSE: expected parameter name`. The doc promises a mechanical rewrite of exactly this legacy surface (`acct.balance < 0` is ordinary pre-M9 code); instead the tool errors out and produces nothing.
- **reproduction:** `.redteam/fixtures/harness/harness_test.go`:
  - `TestMigrateCases/string-comparison` — `if s == "x"` (s: String) migrates to `verb is_condition_s(s: Int)` + `when is_condition_s(s)`.
  - `TestMigratedOutputChecks` / `TestVerbCallArgTyping` — the migrated shape and wrong-type/arity citations are **OK (no errors)**.
  - `TestMigrateCases/dotted-comparison` — `if db.ready < n` → `MIGRATE ERROR: 1:26: E_PARSE: expected parameter name, hint: found path 'db.ready'`.
- **severity:** high (a spec'd tool emits semantically wrong code for one input class and fails outright on another; the checker the spec trusts as the gate is blind to the first class)
- **recommendation:** Type proposed-verb parameters from the condition operands' inferred types, emit dotted operands as sanitized names with the receiver passed as a parameter (or fall back to the generic `is_condition` shape), and add verb-citation signature checking to the citation path.

## 2. The normative one-page grammar is stale against M20 (and the M18a Base table against M20)

- **level:** spec
- **surface:** `docs/GRAMMAR.md` lines 54-81 (normative block) vs lines 1064-1075 (M20 section) and lines 885-895 (M18a rule 8 table) vs lines 1112-1120 (M20 rule 6)
- **finding:** The document's self-description says the first block is "the design's compact spec" and it was updated for M19 (`File := ModuleHeader? ...`), but M20 was only added to the supplemental M20 section. The normative block still has:
  - `FnDecl := "fn" NAME "(" Params? ")" "->" Type CONTRACTS? Block` and `VerbDecl := "verb" NAME "(" Params? ")" ":" ENSURES+` with no `TypeParams?`;
  - `ENSURES := "ensures" VerbInstance`, which cannot express the M20 `!`-compound claim (`ensures !less(b, a)`);
  - `Type := ident | ident"["Type"]" ...`, the bracket spelling ambiguity 1 explicitly demoted (`<...>` is canonical).
  Separately, M18a rule 8's Base-interface table (Audit, Clock, DbRead, DbWrite, FsRead, FsWrite, NetSend, Print, Random) omits **`Ordered`**, which M20 rule 6 declares "the first Base value-type interface" and which the code ships as a reserved Base interface (`syntax.BaseInterfaces()` includes it; the checker's did-you-mean list prints it). The same document therefore contains two disagreeing grammars for the same productions and two disagreeing Base tables — and in each pair the first-seen (normative/M18a) one is the stale one.
- **reproduction:** fixture `generic-fn` (`fn sort<T: Ordered>(xs: List<T>) -> List<T>`) — parses and checks **OK**, contradicting the normative `FnDecl`; `Ordered` appears in the checker's declared-interface candidates (fixture `iface-read-after-extends` output) but not in the doc's table.
- **severity:** medium
- **recommendation:** Update the normative block's `FnDecl`, `VerbDecl`, `ENSURES`, and `Type` productions to the current forms, and add `Ordered` (read: no, methods `less`) to the M18a Base table — or state explicitly that per-milestone sections supersede the earlier blocks.

## 3. The reserved-word list omits the eight M18a/M18b/M19 keywords

- **level:** spec
- **surface:** `docs/GRAMMAR.md` "Reserved words" (lines 166-170) vs `syntax/tok.go` `keywords` (lines 104-151)
- **finding:** The doc's reserved list has 30 words; the lexer's table — which its own comment calls "the language's entire reserved-word table" — has 38: `interface`, `impl`, `extends`, `capability`, `world`, `module`, `exposing`, `use` are reserved but unlisted. The doc carefully documents the *contextual* modifiers (`read`, `trusted`) but not the eight newly reserved words, so a reader of GRAMMAR.md alone would write a parameter named `world` and get a parse error the doc tells them cannot happen.
- **reproduction:** fixtures `kw-world`, `kw-interface`, `kw-impl`, `kw-extends`, `kw-module`, `kw-use`, `kw-exposing`, `kw-capability` — all `E_PARSE: expected parameter name`.
- **severity:** medium
- **recommendation:** Add the eight words to the doc's reserved list (with the same per-milestone annotations used elsewhere).

## 4. `TypeParams` is defined twice with conflicting shapes, and enums reject the M20 form

- **level:** spec
- **surface:** `docs/GRAMMAR.md` line 1363-1364 (M14a: `TypeParams := "<" ident ("," ident)* ">"`) vs lines 1073-1074 (M20: `TypeParam := NAME (":" NAME ("," NAME)*)?`)
- **finding:** The same production name is given two different definitions in one normative document. The code resolves the conflict by using the M14a (no-bounds) form for `enum` and the M20 form for `fn`/`verb`, but the document never says the bounds form is fn-only. A reader who applies the M20 `TypeParams` to an enum (the natural reading — M20 is later) writes code that does not parse.
- **reproduction:** fixture `enum-bounded-typeparam` (`enum Box<T: Ordered> { some(value: T) none }`) — `E_PARSE: expected '>' closing the type parameters, found ':'`.
- **severity:** medium
- **recommendation:** Rename the two productions (`EnumTypeParams` vs `TypeParams`) or state in the M20 section that bounds are accepted only on `fn`/`verb`.

## 5. Verb citations and contract lines are never resolved: unknown words pass silently, wrong type/arity pass silently

- **level:** spec
- **surface:** `docs/GRAMMAR.md` M9a rule 1 (condition = "a Bool verb instance ... or a Bool-typed symbol"), "Contract rules" rule 6 ("Unmatched words are rejected loudly ... with the `E_UNMATCHED_WORD` diagnostic"), and "One dictionary, three roles" vs `check/check.go` citation and contract handling
- **finding:** Three promises, none enforced:
  1. **Citations in `when` conditions.** A citation to a verb that does not exist is silently recorded as a bare call (no `E_UNMATCHED_WORD`), a declared verb cited with the wrong arity or wrong argument types is accepted, and nothing verifies the verb is Bool. Base verbs are typed (`is_positive(s)` with a String is `E_TYPE`), so the enforcement exists in the codebase — it just does not apply to the user-declared verbs the "one dictionary" rule says share the same vocabulary. The docs never state this asymmetry.
  2. **Contract lines.** Rule 6 says explicitly: "Unmatched words are rejected loudly. Contract words are recorded and checked with the `E_UNMATCHED_WORD` diagnostic (did-you-mean candidates plus the two legal next moves)." No such check exists: `requires no_such_verb(n)` / `ensures no_such_guarantee(n)` on an `fn` reports **zero errors**, and a `requires` line citing a declared verb with the wrong arity is also accepted. `E_UNMATCHED_WORD` is raised only for body symbols, `use` imports, and expose-list entries — never for contract words.
  3. **The design-note ledger rule.** "Every axiom assumed must be a theorem proved somewhere" has no enforcement mechanism for user verbs — an unknown `requires` is assumed opaque, not rejected or ledgered.
  The proof layer stays honest (an unknown `ensures` comes out UNKNOWN, never PROVEN — verified), so this is a loudness/diagnostic drift, not a soundness break; but the spec's core agent-first promise ("every rejection is local, cheap, and points at a next move") is exactly what is missing here, and rule 6 as written is false.
- **reproduction:** `.redteam/fixtures/harness/harness_test.go`:
  - `TestVerbCallArgTyping` — `when is_totally_unknown(n)`, `when is_pos(s)` (String for an Int param), `when is_pos(s, s)` (arity 2 on a 1-param verb): all **OK (no errors)**.
  - `TestInlineCases/contract-unknown-verb` and `contract-wrong-arity` — unknown contract words and wrong contract arity: **OK (no errors)**.
  - `TestWrongTypedBaseVerbCitation` — contrast: `when is_positive(s)` (Base verb, String arg) is `E_TYPE: got String, want Int`.
  - `TestUnknownContractWordProof` — the unknown `ensures` is verdict=UNKNOWN (honest, not falsely proven).
- **severity:** medium
- **recommendation:** Resolve citation and contract-line callees against declared verbs/Base verbs (the verb declarations already exist in the file/project tables) and report `E_UNMATCHED_WORD` with the promised did-you-mean candidates; or rewrite rule 6 to state the actual contract-word trust boundary.

## 6. "One dictionary": two roles, three roles, and nine rules vs seven

- **level:** spec
- **surface:** `docs/GRAMMAR.md` "Contract rules" rule 2; manifest "The seven spec rules" rule 3; design note "Design rules (dictionary spec)" rule 3 and section length
- **finding:** Three documents disagree on the dictionary's own constitution. GRAMMAR rule 2 says "**One dictionary, three roles**" and then enumerates only two ("contracts (attached to signatures) and central laws") — the third role (Base condition verbs in `when` citations) is never named. The manifest's rule 3 says "One dictionary, **two roles**". And the rule *sets* themselves diverge: the design note's "Design rules" section has **nine** rules (including "Two-directional contracts", "Provability is monotone", "Ergonomics are agent-relative"), while the manifest claims "The seven spec rules" and substitutes a rule ("Evolution monotonicity — shrinking requires human sign-off") that appears in neither spelling of the design-note list. Since the manifest is the external distillation and GRAMMAR the normative syntax doc, a reader cannot reconstruct the actual rule count or membership from any one document.
- **reproduction:** the three locations quoted above; no fixture needed.
- **severity:** low
- **recommendation:** Pick one count and one list: name the third role in GRAMMAR (or say "two roles"), and make the manifest's rule list an explicit subset/superset statement relative to the design note's nine.

## 7. The M9b `DispatchCase` production predates enum/Result payload binding

- **level:** spec
- **surface:** `docs/GRAMMAR.md` "M9b dispatch and migration" (lines 309-313) vs M14a rule 9 (lines 1425-1435) and M16 rule 5 (lines 617-634)
- **finding:** The only EBNF for dispatch cases is `DispatchCase := "when" Citation "{" Body "}"` with `Citation := NAME ("(" CondArgs ")")?` and `CondArg := sym | atom | STRING | INT`. Enum dispatch (M14a rule 9) and Result handling (M16 rule 5) require `when ok(v)` / `when authed(p)` where `v`/`p` are *fresh binders* substituted from the subject's type arguments — a reading the M9b production and `CondArgs` rules do not express (and which contradicts the citation-only "no nested expressions" comment). The parser implements the M14a/M16 semantics; the grammar block was never updated, so the document's only normative dispatch production describes a subset of the accepted syntax with the wrong binding discipline.
- **reproduction:** fixtures `dispatch-result-payload2` (`dispatch r on Result { when ok(v) ... }`) and `dispatch-enum-payload` (`when authed(p) { p }`) — both parse and check **OK**.
- **severity:** low
- **recommendation:** Add the enum-case production to the M9b block (`DispatchCase := "when" EnumCaseBinding "{" Body "}"`) or cross-reference the M14a/M16 rules from it.

## 8. Parser accepts `read` after `extends`, contradicting the `InterfaceDecl` production

- **level:** spec
- **surface:** `docs/GRAMMAR.md` lines 814 (`InterfaceDecl := "interface" NAME ["read"] ["extends" ...]`) vs `check`/`syntax` interface parsing
- **finding:** The production pins `read` before `extends`. The parser accepts `read` in either position, so the documented grammar is stricter than the implementation. A program that only the doc's grammar rejects parses fine, and the canonical formatter's output order for such a program is unspecified.
- **reproduction:** fixture `iface-read-after-extends` — `interface Foo extends Bar read { fn m() -> Int }` parses (checker proceeds to the unknown-`Bar` error, `unknown interface 'Bar' in 'extends'`, proving the parse succeeded with `read` after `extends`).
- **severity:** low
- **recommendation:** Either accept and canonicalize both orders in the doc, or reject `read` after `extends` in the parser.

## 9. Undeclared bounds are accepted at declaration time

- **level:** spec
- **surface:** `docs/GRAMMAR.md` M20 rules 1/4 ("Bounds are interface names"; bound satisfaction checked at call sites) vs `check/check.go` declaration checking
- **finding:** M20 rule 4 specifies bound checking at call sites, but is silent on declaration-time validation of the bound names themselves. The checker accepts a generic declaration whose bounds name interfaces that do not exist anywhere (`E_INTERFACE`, which M18a rule 11 applies to `extends` targets, is never raised). The error is deferred to the first call site — or never surfaces at all for an uncalled generic, leaving a declaration whose stated bound is meaningless. Contrast: an unknown `extends` target is an immediate `E_INTERFACE` (verified in the same fixture run).
- **reproduction:** fixture `generic-multibound` — `fn f<T: A, B>(x: T) -> Int { 0 }` with no interfaces `A`/`B` declared: **OK (no errors)**.
- **severity:** low
- **recommendation:** Validate bound names against declared interfaces (Base + project) at declaration time with `E_INTERFACE`, matching the `extends` rule.

## Negative results (defenses held — reported per the verification requirement)

- **builtins.go vs GRAMMAR method tables: full match.** All 11 String methods, `Int.to_str`, 7 List methods, 5 Map methods, and the `LookupError` case set (`out_of_bounds`/`empty`/`missing_key`) agree between `docs/GRAMMAR.md` (M10/M15/M17b tables) and `builtins/builtins.go` lines 59-95. The checker's extra element constraints (`sum` → `List<Int>`, `join` → `List<String>`) exist in code (`check/check.go` lines 1818-1846) exactly as the doc's table annotations claim. The "single source of truth" claim held under diff.
- **The migrate comparison naming rule matches the doc exactly.** `if a < b` → `verb is_a_under_b(a: Int, b: Int): ensures is_less_than(a, b)` — GRAMMAR's naming rule and the manifest's M9b bullet both reproduce byte-for-byte (fixture `comparison-under`); integer-literal operands slug correctly (`is_n_under_10`, fixture `int-literal-comparison`).
- **The proof layer is honest about unresolvable contract words.** An `ensures` citing an unknown verb is verdict UNKNOWN, never PROVEN (`TestUnknownContractWordProof`) — the drift in findings 1/5 is diagnostic loudness, not soundness.
- **`Ordered` is a reserved Base interface in code** (`syntax.IsBaseName("Ordered")` true; the `syntax/generics_test.go` test pins it), matching M20 rule 6 — the drift is only that the M18a rule 8 table omits it (finding 2).
- **`TestCrashSetIsLawBreakage` exists** (`interp/result_test.go` line 94) as M16 rule 7 claims, and `go test ./check ./syntax ./migrate` is green.

---

## Summary

| Severity | Count | Findings |
|---|---|---|
| critical | 0 | |
| high | 1 | #1 (migrate: wrong-typed verb proposals accepted silently; dotted-operand conditions abort migration) |
| medium | 4 | #2, #3, #4, #5 |
| low | 4 | #6, #7, #8, #9 |
| negative results | 5 | builtins tables match; migrate naming rule matches (incl. int-literal slugs); unknown contract words proof-honest (UNKNOWN); Ordered reserved as docs intend; crash-set test exists |

**Most damaging attack:** #1 — the migration tool, the component the spec holds out as the mechanical path off retired syntax, emits code that mis-types condition parameters as `Int` (silently accepted by a checker that never validates verb citations), and aborts outright on dotted-operand comparisons like `if db.ready < n`. The fix is one line in `migrate.go` plus one check in the citation path.
