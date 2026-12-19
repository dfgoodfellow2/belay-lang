> Historical: findings below were open at the time of audit; see docs/HISTORY.md for the fix record. [fixed-since header added 2026-12-18]

# Red-team findings — spec level (attacker #06, MiniMax-M2.7)

**Level:** spec
**Target:** `~/Projects/Personal/belay` @ `82d30f7` (M20 landed) · `docs/GRAMMAR.md` · `builtins/builtins.go` · `migrate/` · `check/interfaces.go` · `syntax/registry.go`
**Docs:** `security-first-agent-first-language-manifest.md` (**on disk: v2.2** — see finding 13), `security-first-agent-first-language-design.md` (core sections only)
**Method:** every finding below is reproduced against the built `belay` CLI. Fixtures live in `.redteam/fixtures/s*.belay`. Negative results are reported too (finding 12, and the idempotence result inside finding 2).

---

## 1. `belay migrate` emits a file the compiler refuses to parse (the documented "self-citation placeholder" is exactly what the registry validator forbids)

- **level:** spec
- **surface:** `migrate/migrate.go:328-330` vs `syntax/registry.go:69-77`; `docs/GRAMMAR.md:358-359`; manifest line 54
- **finding:** Three artifacts agree with each other and are jointly wrong. GRAMMAR says "Arithmetic and other conditions get a generic `is_condition_<params>` proposal whose body is a **self-citation placeholder** for human review"; the manifest repeats it ("a generic `is_condition_<params>` proposal with a self-citation placeholder for human review"); `migrate/migrate.go:328` builds exactly that (`guard := name + "(" + params + ")"` — the verb cites itself). But `syntax/registry.go:69-77` rejects a verb that cites itself (`E_PARSE "verb X cites itself"`), and `migrate/migrate.go:68-69` even asserts the opposite in a comment: "The proposed verbs are real `verb` declarations, so a second migration pass is stable and **the file stays checkable**". The migration path for every arithmetic/generic condition therefore produces a file that `belay check` and `belay proof` both reject with exit 2. The diagnostic blames the verb, not the migration, so an agent following the documented path cannot tell that the tool wrote the bad line.
- **reproduction:**
  - `belay migrate .redteam/fixtures/s04_migrate_generic_condition.belay` →
    ```
    +verb is_condition_a_b(a: Int, b: Int):
    +  ensures is_condition_a_b(a, b)
    -  if a + b > 0 {
    +  when is_condition_a_b(a, b) {
    migrate: ...: 1 if/else rewritten, 0 dollar escape(s), 1 proposed verb(s)
    ```
  - `belay check .redteam/fixtures/s04b_migrated_generic_check.belay` →
    ```
    [{"code":"E_PARSE","line":10,"col":1,"message":"verb `is_condition_a_b` cites itself",
      "hints":["a composite is a conjunction of already-admitted verbs, so it cannot include itself",
               "replace the self-reference with a core verb or an earlier composite"]}]
    Exit code: 2
    ```
    `belay proof` on the same file: identical `E_PARSE`, exit 2.
- **severity:** high
- **recommendation:** Pick one side and make the other match. Smallest fix: in `migrate/migrate.go:328`, emit a **non-self-citing placeholder that the checker admits** — e.g. `ensures is_equal(0, 0)` with a comment marking it "REVIEW: replace with the real definition" — and update GRAMMAR:358-359 and manifest line 54 to say "placeholder for human review", not "self-citation". If the self-citation is genuinely wanted, the registry rule at `syntax/registry.go:69-77` must exempt it instead; that is a larger change and weakens a correct DAG rule.

---

## 2. `belay migrate` cannot migrate any M19 file that has a module header or a `use` import

- **level:** spec
- **surface:** `migrate/migrate.go:441-461` (`insertProposedVerbs`) vs `docs/GRAMMAR.md:55` (`File := ModuleHeader? UseDecl* Decl*`); manifest line 66
- **finding:** `insertProposedVerbs` splices the proposed `verb` block at the **top of the file**, with exactly one special case: a file whose first bytes are `"registry "`. It has no case for the M19 `module NAME exposing (...)` header, which GRAMMAR requires to be the first thing in a file, nor for the M19 `use NAME` import line. So the proposed verbs land *before* the module header and the migrated file no longer parses. The M19 explicit module header is, per the manifest, "**the idiom**" ("the implicit legacy boundary; the explicit header is the idiom"), and `use` imports are the M19 import mechanism — so the migration tool is frozen at the M9b file shape and fails on the shape the project now mandates. The error the user sees ("the module header must be the first declaration") points at a rule the user did not break.
- **reproduction:**
  - `belay migrate .redteam/fixtures/s01_migrate_module_header.belay` →
    ```
    [{"code":"E_PARSE","line":12,"col":1,"message":"the module header must be the first declaration",
      "hints":["move `module NAME exposing (...)` to the top of the file","a file declares exactly one module"]}]
    Exit code: 2
    ```
  - `belay migrate .redteam/fixtures/s02_migrate_use_import.belay` → same `E_PARSE`, exit 2.
  - **Negative result:** idempotence holds where it is claimed — `belay migrate testdata/migrate/expected_ifelse.belay` → `0 if/else rewritten, 0 dollar escape(s), 0 proposed verb(s)`, no diff. The idempotence claim (manifest line 54, GRAMMAR:361-362) holds; the file-shape coverage does not.
- **severity:** high
- **recommendation:** In `insertProposedVerbs`, insert the verb block **after** any leading `module …` header and after any `use …` lines (the same insertion point GRAMMAR's `File := ModuleHeader? UseDecl* Decl*` implies), instead of prepending to the whole file.

---

## 3. `belay migrate` fails on a condition whose operand is a dotted path

- **level:** spec
- **surface:** `migrate/migrate.go:371-388` (`freeIdents`) + `migrate/migrate.go:447-451` (`insertProposedVerbs`) vs `docs/GRAMMAR.md:89` (`Param := ident ":" Type`)
- **finding:** `freeIdents` keeps path tokens whole (`r.balance`), and `insertProposedVerbs` renders every proposed parameter as `name + ": Int"`. The result is `verb is_r_balance_under_n(r.balance: Int, n: Int):` — but a parameter name must be an `ident`, and `r.balance` lexes as a PATH token. The migrated file therefore fails to parse, and `Migrate` returns the parse error instead of the migration. Any legacy condition that reads a struct field (the common case in real code) is unmigratable.
- **reproduction:** `belay migrate .redteam/fixtures/s03_migrate_dotted_operand.belay` →
  ```
  [{"code":"E_PARSE","line":1,"col":27,"message":"expected parameter name","hints":["found path `r.balance`"]}]
  Exit code: 2
  ```
- **severity:** medium
- **recommendation:** In `freeIdents`, split a path token on `.` and keep only the **root** identifier as the parameter (`r`), then render the original path in the guard text (the guard is already free text). Alternatively, bind the path expression as a whole via a `let` in the migrated body.

---

## 4. GRAMMAR's Route rules still document the **retired** M4 GET-safety heuristic and call the declared classification "a follow-up"

- **level:** spec
- **surface:** `docs/GRAMMAR.md:1290-1297` (Route rules, GET-safety bullet) vs `docs/GRAMMAR.md:869-879` (M18a rule 7) and manifest line 64
- **finding:** GRAMMAR contains two contradictory statements of the same rule. The Route-rules section says GET-safety "**M4 enforces** the declaration-time write-class prohibition as `E_GET_SAFETY` using **heuristic-v1** classification (read-only iff the capability type name or one of its type arguments carries a `Read`/`read` marker or a standalone `ro` token)" and that "M14 named a declared read/write classification as the successor to the heuristic; **it is not part of M14 and remains a follow-up**". GRAMMAR's own M18a section says the opposite: "This **replaces** the M4 name heuristic (`Read`, `read`, a standalone `ro`) **structurally**", and the manifest says the heuristic "is **retired**". The Route-rules text is the section a reader consults for route rules, and it still teaches the retired, name-based rule — which is precisely the rule that would let a write capability through if a reader implemented from the spec.
- **reproduction:** `belay check testdata/interfaces/get_unsafe_readname.belay` →
  ```
  [{"code":"E_GET_SAFETY","line":8,"col":1,
    "message":"GET route `interfaces_false_read` takes write-class capability `db: FalseReadCapability`",
    "hints":["write-class interfaces reachable from `FalseReadCapability`: DbWrite",
             "GET routes may only take read-authority capabilities: every interface in the parameter's closure must be declared `read`", ...]}]
  ```
  The code applies the **structural** rule; GRAMMAR's Route rules still describe the heuristic.
- **severity:** medium
- **recommendation:** Rewrite `docs/GRAMMAR.md:1290-1297` to state the structural rule and point at M18a rule 7, deleting the `Read`/`read`/`ro` heuristic sentence and the "remains a follow-up" clause.

---

## 5. An unmatched verb in a contract line is **not** rejected — `E_UNMATCHED_WORD` is specified twice and implemented nowhere

- **level:** spec
- **surface:** `docs/GRAMMAR.md:1273-1276` (Contract rules, rule 6); design note line 98 (Verb instances); no implementation in `check/` or `syntax/`
- **finding:** GRAMMAR's normative "Contract rules (from the design record)" says "**Unmatched words are rejected loudly.** Contract words are recorded and checked with the `E_UNMATCHED_WORD` diagnostic (did-you-mean candidates plus the two legal next moves)". The design note says the same: "An unmatched word is rejected with did-you-mean candidates and the two legal next moves: define a composite in VERBS.belay, or propose an atomic verb." The compiler implements neither: an arbitrary unknown identifier in a `requires` or `ensures` line is accepted silently, and the proof gate then treats it as an opaque predicate. The check is the load-bearing one for "one dictionary, two roles" (a contract line is supposed to cite a *named, proven symbol*) and for the agent-first promise that "every rejection must be local, cheap, and point at a next move" — here there is no rejection at all.
- **reproduction:**
  - `belay check .redteam/fixtures/s09_unmatched_contract_verb.belay` (`requires no_such_verb_at_all(x)`) → `{"file":"...","decls":1,"ok":true}`
  - `belay check .redteam/fixtures/s11_unmatched_ensures_verb.belay` (`ensures totally_made_up_predicate(x)`) → `{"file":"...","decls":1,"ok":true}`
  - **The agent-first damage, with a control.** Same program shape, only the `requires` verb differs:
    - `belay proof .redteam/fixtures/s09c_known_verb_control.belay` (`requires smt.eq(x, 5)`) → `PROVEN    caller ensures ensures smt.eq(result, 5)` / `proof: 1 proven, 0 unknown, 0 violated, 0 vacuous`
    - `belay proof .redteam/fixtures/s09b_unknown_verb_degrades_proof.belay` (`requires no_such_verb_at_all(x)`) → `E_UNKNOWN "cannot decide claim: ensures smt.eq(result, 5)"`, hints `["claim uses opaque terms; a satisfiable model is not a counterexample", "the M3 fragment is conservative: untranslatable claims are never reported as proven", …]`, exit 3.
    A one-word typo in a contract line turns a **PROVEN** claim into an **UNKNOWN**, and the diagnostic blames "the M3 fragment" — it never mentions that the verb does not exist. This is the exact failure the specified `E_UNMATCHED_WORD` diagnostic (did-you-mean candidates + the two legal next moves) was designed to prevent.
- **severity:** high
- **recommendation:** Resolve every contract verb against the symbol table (declared composites + Base verbs + interface methods + pack-qualified names) at check time and raise `E_UNMATCHED_WORD` with did-you-mean candidates when it is not found. The Base verb list already exists in `syntax/base.go` and the composite list in the parsed file, so the resolution set is available at `check` time.

---

## 6. The design note's composite definition-time validation — the satisfiability check and the core-name collision check — is not implemented

- **level:** spec
- **surface:** design note line 107 and line 533 vs `syntax/registry.go` (the whole composite validator)
- **finding:** The design note specifies composite validation at definition time: "(1) every constituent admitted (decidability inherited); **(2) satisfiability check — the expanded conjunction must be SAT, else the composite is rejected as logically impossible; (3) no collision with core verb names**". The registry's "eight rules" section repeats it: "Definition-time validation (session 13): constituents admitted, **satisfiability check (UNSAT rejected), core-name collisions**. Failed appends never enter the ledger." `syntax.CheckRegistry` implements only duplicate-verb collision, self-citation, and use-before-define. Rules (2) and (3) are absent: an UNSAT composite is accepted, and a composite may take a **Base verb's name**. Rule (2) matters because a composite is an *axiom* under "one dictionary, two roles" — an unsatisfiable composite makes every contract that assumes it vacuously true, so the check the design note specifies is exactly the guard that would prevent a silently-vacuous proof obligation.
- **reproduction:**
  - `belay check .redteam/fixtures/s05_unsat_composite.belay` — `verb impossible(): ensures is_less_than(1, 0)` → `{"file":"...","decls":2,"ok":true}`. The composite is UNSAT and is accepted.
  - `belay check .redteam/fixtures/s06b_core_verb_collision.belay` — `verb is_equal(x: Int, y: Int): ensures is_less_than(x, y)` → `{"file":"...","decls":2,"ok":true}`. `is_equal` is a Base condition verb (`syntax/base.go` / `check/vc.go:1505` `baseConditionTerm`), and the composite shadows that name.
- **severity:** high
- **recommendation:** Add the two checks to `syntax.CheckRegistry`: (2) translate the expanded conjunction and reject it if the solver finds it UNSAT (the VC machinery in `check/` already produces this shape); (3) reject a composite whose name is a Base verb name. If (2) is deferred for cost, record it as an explicit open item in the manifest's "Open (honest)" section, which currently does not mention it.

---

## 7. The design note — declared "the authority for the language" — still forbids the contract form M20 shipped

- **level:** spec
- **surface:** design note lines 84 and 98 vs `docs/GRAMMAR.md:1257-1263` and manifest line 67
- **finding:** The manifest says the design note "remains **the authority for the language**". The design note's "Contract grammar (spec v1.0)" says: "Every line is exactly one verb instance: a citation of a named, proven symbol — a core dictionary verb, a project composite, or a pack verb. **There is no expression sub-language.**" and, under Verb instances: "**No free logic in contract lines** — only verb instances. Contract words are symbol citations". M20 landed a compound contract claim (a line starting with `!` parsed with the claim grammar), documented in GRAMMAR as an explicit "M20 exception" and in the manifest as "Compound contract claims enter through a leading `!`". The authority was never updated, so the document the project calls its authority now states a rule the compiler violates, and the design note's composite grammar (`verb NAME(param: Type, ...):`) is also stale with respect to M20's `verb sorted<T: Ordered>(xs: List<T>):` (GRAMMAR:1083).
- **reproduction:** `belay check .redteam/fixtures/s12_compound_contract_claim.belay` →
  ```
  {"file":".redteam/fixtures/s12_compound_contract_claim.belay","decls":1,"ok":true}
  ```
  `belay proof` on the same file → `PROVEN    promised ensures ensures !less(b, a)` — a compound claim line the design note says cannot exist.
- **severity:** medium
- **recommendation:** Amend the design note's "Contract grammar (spec v1.0)" section with the same M20 exception GRAMMAR carries (leading `!` → claim grammar), and amend the composite grammar to `verb NAME[<T: Bound>](param: Type, ...):`. One paragraph each.

---

## 8. The manifest's "seven spec rules" is a lossy, divergent distillation of the design note's nine

- **level:** spec
- **surface:** manifest lines 38-46 vs design note lines 50-62 (and the separate registry rules at design note lines 527-536)
- **finding:** Three documents carry three different rule sets with three different counts. The manifest's "The seven spec rules" lists: Useful constraints, Incentive alignment, One dictionary two roles, **Evolution monotonicity**, Compiler as exemplar, Knobs not constants, Primitive reuse. The design note's "Design rules (dictionary spec)" lists **nine**: Useful constraints, Incentive alignment, One dictionary two roles, **Two-directional contracts**, Compiler as exemplar, Knobs not constants, Primitive reuse, **Provability is monotone**, **Ergonomics are agent-relative**. The manifest drops three rules and adds one that is not in the authority's list at all. The dropped rules are load-bearing: "Two-directional contracts" (design note:57 — "a contract has both a *requires* side … and a *guarantees* side") is the foundation of the entire contract system the manifest pitches in the first paragraph, and "Provability is monotone" is the governing rule of the whole body/proof arc the manifest spends a bullet on. The added rule, "Evolution monotonicity", is the registry rule "Upgrading is explicit and diffable … weakening = human sign-off (monotonicity)" (design note:534) promoted into the top-level spec rules, blurring the boundary between the language rules and the VERBS-registry rules — which the design note itself keeps in a separate "eight rules" section (design note:527).
- **reproduction:** The two conflicting locations, side by side:
  - `security-first-agent-first-language-manifest.md:38-46` — "## The seven spec rules" (7 items, "Evolution monotonicity" at line 43).
  - `security-first-agent-first-language-design.md:50-62` — "- **Rule: Useful constraints.** … - **Rule: Two-directional contracts.** … - **Rule: Provability is monotone.** … - **Rule: Ergonomics are agent-relative.**" (9 items; "Evolution monotonicity" appears nowhere in this list).
  - `security-first-agent-first-language-design.md:527-536` — "## The eight rules" (the VERBS registry rules: Append-only, Whole-registry versions, DAG only, Declaration order, Definition-time validation, Upgrading, Publishing a pack, No `for` in composites).
- **severity:** medium
- **recommendation:** Make the manifest's rule list a faithful nine-item copy of the design note's "Design rules (dictionary spec)" section (same names, same order), and label the registry's eight rules separately as the VERBS-registry rules. The manifest is the "external-facing distillation"; it should not silently drop the requires/guarantees rule.

---

## 9. `builtins/builtins.go` is **not** the single source of truth for two of the twenty-five method rows

- **level:** spec
- **surface:** `docs/GRAMMAR.md:397-398` vs `builtins/builtins.go:82,85` vs `check/check.go:1810-1846`
- **finding:** GRAMMAR states: "**`builtins/builtins.go` is the single source of truth: the three tables in this document are sections of it, not alternatives.**" Two rows are not. The table entry for `join` is `{Recv: List, Name: "join", Params: []string{String}, Return: String}` and for `sum` is `{Recv: List, Name: "sum", Return: Int}` — neither carries the element-type constraint that GRAMMAR's own table states ("`sum() -> Int` (**requires `List<Int>`**)", and "M17b adds `List<String>.join(sep: String) -> String` … it needs the element constraint the parametric template cannot express"). The constraint actually lives in `check/check.go:1810-1846`, as a hand-written `switch` with hand-written diagnostics. So a reader who follows GRAMMAR's instruction and consults `builtins/builtins.go` concludes that `List<String>.sum()` and `List<Int>.join()` are well-typed method calls — the opposite of the language's rule — and the "single source of truth" claim that lets the table be trusted is false for exactly the two rows where it matters most.
- **reproduction:**
  - `belay check .redteam/fixtures/a12_list_int_join.belay` → `E_TYPE` "`join(sep)` concatenates a `List<String>`" — the diagnostic is `check/check.go:1843`, not a table lookup.
  - `belay check .redteam/fixtures/a13_list_string_sum.belay` → `E_TYPE` "`sum()` aggregates Int elements" — `check/check.go:1823`.
  - The two conflicting locations: `docs/GRAMMAR.md:397-398` ("single source of truth") vs `builtins/builtins.go:82` (`{Recv: List, Name: "join", …}` — no element constraint) and `:85` (`{Recv: List, Name: "sum", Return: Int}` — no element constraint).
- **severity:** medium
- **recommendation:** Either (a) teach the table to carry the constraint (e.g. a `RecvElem` field the substitution step checks, so `Substitute` returns "not applicable" for `List<Int>.join`) and delete the special case in `check/check.go`, or (b) amend GRAMMAR:397-398 to say "the single source of truth for **signatures**; the element-type constraints for `sum`/`join` live in `check/check.go`". (a) is the smaller long-term change and keeps the table authoritative.

---

## 10. GRAMMAR's normative Base-interface table omits `Ordered`, and the `T` self-type convention is undocumented

- **level:** spec
- **surface:** `docs/GRAMMAR.md:885-895` vs `syntax/base.go:88-199` (and `syntax/base.go:96-103`)
- **finding:** GRAMMAR's M18a rule 8 "**Base tables.** These ship in the Base position (no declaration needed); their names are **reserved** in the same namespace as Base types and enums, so a user `interface`, `capability`, `type`, or `enum` reusing one is `E_COLLISION`" is followed by a nine-row table (`Audit`, `Clock`, `DbRead`, `DbWrite`, `FsRead`, `FsWrite`, `NetSend`, `Print`, `Random`). The code's Base interface table has **ten** — `Ordered` (M20's Base value-type interface) is missing from the normative list, even though it is reserved exactly as the table promises. The `Ordered` interface is described only in GRAMMAR's M20 prose (GRAMMAR:1112-1120) and in the implementation; it is absent from the table that is supposed to enumerate the reserved names. Separately, the interface method's **self-type convention** — a Base interface may spell the implementing type as `T`, and an impl substitutes its `for` type for every `T` — is documented *only* in a Go comment (`syntax/base.go:96-103`: "This is the one self-type convention, and it is documented friction"). No normative document states it.
- **reproduction:**
  - `belay check .redteam/fixtures/s10_ordered_is_base.belay` → `E_COLLISION "Ordered` is a reserved Base name"` — confirming `Ordered` is a reserved Base interface that GRAMMAR's Base table omits.
  - The two conflicting locations: `docs/GRAMMAR.md:885-895` (nine rows) vs `syntax/base.go:112-122` (the `Ordered` entry in `BaseInterfaces()`), and `syntax/base.go:96-103` (the only statement of the `T` convention anywhere).
- **severity:** medium
- **recommendation:** Add an `Ordered` row to GRAMMAR's Base-interface table (`Ordered | yes | fn less(a: T, b: T) -> Bool` — three strict-order laws), and add one sentence to GRAMMAR's M18a rule 4 stating the self-type convention ("an interface method may spell the implementing type as `T`; an impl substitutes its `for` type for every `T`").

---

## 11. GRAMMAR promised M18b would deliver exact capability argument typing; M18b did not deliver it

- **level:** spec
- **surface:** `docs/GRAMMAR.md:909-915` (M18a rule 9) vs the M18b section (`docs/GRAMMAR.md:927+`) and manifest line 65
- **finding:** GRAMMAR's M18a rule 9 records the v0 gap honestly ("Capability-method **arity** is checked against the declared signature. **Argument types are not rejected yet**") and then names the successor: "**Exact argument typing is part of M18b**, where declared runtime tables drive both the checker and the runtime." M18b landed (manifest line 65) and its bullet claims declared-table runtime dispatch, narrowed method sets, and world conformance — but **not** argument typing. The promised work is not in M18b's scope as the manifest states it, and it is not in the code either: passing a `Row` to `Print.print(value: String)` is accepted. The obligation has therefore silently evaporated between two documents, which is exactly the shape of "a spec claim that outruns the mechanism" but in the opposite direction: a deferred commitment with no owner.
- **reproduction:** `belay check .redteam/fixtures/s07_capability_arg_type.belay` —
  ```
  fn main(db: DbCapability, out: PrintCapability) -> Int
  { let row = db.row(1)
    let _ = out.print(row)
    0 }
  ```
  → `{"file":"...","decls":1,"ok":true}`. `Print.print` is declared `print(value: String) -> Unit` (`syntax/base.go:186`, GRAMMAR:894); the argument is a `Row`. The same holds for the precisely-typed variant (`db: DbRead`, fixture `s08`): `ok:true`.
- **severity:** medium
- **recommendation:** Either implement the argument check (the declared parameter type is already in `AuthorityTable.Method`, so the comparison is a `Flow` call), or amend GRAMMAR:914-915 to drop the "part of M18b" sentence and record the gap in the manifest's "Open (honest)" section — where it currently does not appear.

---

## 12. Negative result — the retired GET-safety heuristic is genuinely gone from the code, and `belay migrate` is idempotent

- **level:** spec
- **surface:** `check/interfaces.go:506-526` (`ReadSafe`), `check/interfaces.go:460-504` (`TypeRefs`/`addRefs`); `migrate/migrate.go:93-146` (`escapeDollars`)
- **finding:** Two spec claims that could have been false are true, and the lead should know the defenses hold. (a) GET-safety is structural, not heuristic: `AuthorityTable.ReadSafe` walks the *declared* interface closure (`TypeRefs`/`addRefs`) and rejects any interface not declared `read`, so the M4 name heuristic is genuinely gone — `FalseReadCapability` (name says "Read") is refused because it declares `DbWrite`. (b) `belay migrate` is idempotent on already-migrated code, and the M17a `$`-escape rewrite is idempotent too (`escapeDollars` copies an existing `\$` whole). The migration tool's *file-shape* coverage is what fails (findings 1-3), not its idempotence.
- **reproduction:** `belay check testdata/interfaces/get_unsafe_readname.belay` → `E_GET_SAFETY … "write-class interfaces reachable from `FalseReadCapability`: DbWrite"` (exit 2) — the structural rule, not the name heuristic. `belay migrate testdata/migrate/expected_ifelse.belay` → `0 if/else rewritten, 0 dollar escape(s), 0 proposed verb(s)`, no diff, exit 0.
- **severity:** low
- **recommendation:** No change. Record these as pinned behaviors so a future refactor does not reintroduce the name heuristic.

---

## 13. The panel runbook points at a manifest version that does not exist on disk

- **level:** spec
- **surface:** `~/Obsidian/Brain/topics/programming/red-team-m21/00-runbook.md:21,99` and all seven attacker prompts (e.g. `.../06-spec-minimax-m2.7.md:41,46`) vs `security-first-agent-first-language-manifest.md:18`
- **finding:** The runbook and every attacker prompt state "the manifest (**v1.8**) is the decided state" and "manifest v1.8 — the decided state". The file on disk is `# Manifest (v2.2) — Belay` (line 18), with the v2.2 version note at line 146 ("v2.2 is the M20 polymorphism landing bump"). Seven independent attackers were briefed against a version label that has been superseded twice (v2.0 → v2.2). The content on disk is correct, so no finding here is wrong for reading the wrong bytes — but the brief invited attackers to skip the version note that carries the M20 semantics, and the runbook's "Related" link will send a reader looking for a v1.8 that is not there.
- **reproduction:** The two conflicting locations: `security-first-agent-first-language-manifest.md:18` — `# Manifest (v2.2) — Belay`; `red-team-m21/00-runbook.md:21` — "the manifest (v1.8) is the decided state".
- **severity:** low
- **recommendation:** Update the runbook's version reference to v2.2 before the next panel, and make the runbook read the version from the manifest's first line rather than hard-coding it.

---

## 14. The migration naming rule documents a relation (`over` / `>`) that Belay does not have

- **level:** spec
- **surface:** `docs/GRAMMAR.md:356-357` and manifest line 54 vs `syntax/ops.go:50-64` and `docs/GRAMMAR.md:1162`
- **finding:** The documented migration naming rule is `is_<lhs>_<under|at_most|equal|not_equal|over>_<rhs>`, where `over` is defined as `>`. But `syntax.BinaryOperators` — "the single source of truth for expression precedence" — contains no `>` and no `>=`, and GRAMMAR:1162 says so explicitly: "`>` and `>=` are not infix operators; write `b < a` or extend the table deliberately." `migrate/migrate.go:346-347` nonetheless carries a `case syntax.TokGT:` branch. The `over` branch is unreachable for any source that could have been legal Belay, and the documented naming rule advertises a relation the language cannot express — a reader who writes a migration proposal by hand from the rule may produce a verb name the tool would never have produced.
- **reproduction:** `syntax/ops.go:50-64` — the pinned table contains `implies, or, and, ==, !=, <, <=, +, ++, -, *, /, %` and no `>`. `docs/GRAMMAR.md:1162` — "`>` and `>=` are not infix operators". `docs/GRAMMAR.md:357` — "relation is `under` (`<`), `at_most` (`<=`), `equal` (`==`), `not_equal` (`!=`), or `over` (`>`)".
- **severity:** low
- **recommendation:** Drop `over` from the documented naming rule (GRAMMAR:357 and manifest line 54) and delete the `TokGT` branch in `migrate/migrate.go:346-347`, or state that `over` is retained only for pre-M7 legacy text and note that `>` has never been a Belay operator.

---

## Summary by severity

| Severity | Count | Findings |
|---|---|---|
| critical | 0 | — |
| high | 4 | 1 (migrate emits an uncompilable file), 2 (migrate cannot handle M19 files), 5 (unmatched contract words not rejected), 6 (composite satisfiability + core-name collision unimplemented) |
| medium | 7 | 3 (migrate dotted operand), 4 (GET-safety rule stale in GRAMMAR), 7 (design note forbids the M20 contract form), 8 (manifest's seven rules vs the authority's nine), 9 (builtins is not the single source of truth), 10 (`Ordered` missing from the Base table), 11 (M18b argument typing not delivered) |
| low | 3 | 12 (negative results), 13 (runbook manifest version), 14 (`over` / `>` naming rule) |

**Total: 14 findings** (0 critical, 4 high, 7 medium, 3 low).

### Notes for the consolidator

- Fixture index (all under `.redteam/fixtures/`): `s01` module header + migrate; `s02` `use` import + migrate; `s03` dotted operand + migrate; `s04`/`s04b` generic condition → self-citing verb; `s05`/`s05b` UNSAT composite; `s06`/`s06b` core-verb-name collision; `s07`/`s08` capability argument typing; `s09`/`s09b`/`s09c` unknown contract verb (+ proof control); `s10` `Ordered` is a reserved Base name; `s11` unknown verb in `ensures`; `s12` M20 compound contract claim. `a12`/`a13` are the `List<Int>.join` / `List<String>.sum` element-constraint fixtures used by finding 9.
- Findings 1, 2, 3, 5, 6 are **reproducible with the shipped binary** and need no new tooling; the fixtures are under `.redteam/fixtures/s*.belay`.
- Finding 6's downstream consequence (an UNSAT composite is an axiom, so it makes every contract that assumes it vacuously true) intersects the implementation-level attacker's territory; the **spec-level** finding is only that the design note specifies the check (design note:107 and :533) and the compiler has none (`syntax/registry.go` implements only duplicate-verb collision, self-citation, and use-before-define).
- Findings 4, 7, 8, 10, 13 are pure document-vs-document contradictions: the fix is text, not code.
- Finding 9 is a "the declared source of truth is not the source of truth" drift; the constraint for `sum`/`join` lives in `check/check.go:1810-1846`.
