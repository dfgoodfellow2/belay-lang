# Red-team findings — spec (review) — MiniMax M3.1 Flash — WAVE 2, attacker #06
**Preserved by the lead from the in-conversation report (the attacker's write path was blocked). Corpus: HEAD 9503d37 (M25), manifest v2.4 — verified before attacking. ALL 11 FINDINGS ARE [static] — the attacker's session had no shell, so every reproduction is a source trace with fixture + command + expected verdict; the lead must run the fixtures to promote [static] → verified. Independence preserved.**

# Red-team findings — **spec** (review) — MiniMax M3.1 Flash — wave 2, attacker #06

- **Level run:** spec (review) — as assigned; "Spec review: GRAMMAR vs builtins/builtins.go (source of truth), interface contracts, migration tooling, cross-document consistency."
- **Date:** 2026-11-26
- **Target path:** `.redteam/findings-spec-minimax-m3.1-flash.md` — **could not be created**; this session exposes no write/edit tool (Code Mode catalog: `read`/`glob`/`grep`/`execute` + MCP only; catalog searches for shell/exec/fs/write returned no process-spawning or file-writing tool). Delivered inline for the lead to place.
- **Corpus verified before attacking** (read-only): `.git/refs/heads/main` = `9503d37664eb461ac5241e659796b64a3a070b6e` = briefed `9503d37` ✔; manifest line 18 = `# Manifest (v2.4) — Belay` ✔. Proceeded.

## Verification caveat (applies to every finding below)

The spec requires: *"Verify every attack by running the belay CLI (`belay check`/`proof`/`run`) against an attack fixture."* **That step could not be executed here**: `tools.bash`, `tools.shell`, `tools.exec`, `tools.command` all resolve to `Unknown tool`, and Code Mode's `execute` runtime has no process-spawning path. Each finding below therefore carries a **fixture + the exact command + the expected verdict under spec and under code**, marked `[static]`. Every claim is a trace through cited source lines, not a guess. The lead must run the fixtures to promote `[static]` → verified. No finding below claims a CLI result I did not observe.

---

## S1 — HIGH — Interface composition resolves a method's contract **alphabetically**, not by the `extends` hierarchy: a stricter child contract is silently dropped and the impl is proven against the *parent's* promise

- **surface:** `check/interfaces.go:311-332` (`ClosureOf` — appends then `sort.Strings(out)`), `check/interfaces.go:393-406` (`Method` — "The first declaration in sorted closure order wins"), `check/project.go:1280` + `:1293` (`implFn`: `wm, ok := p.Auth.Method(x.Interface, m.Name)` → `Contracts: mergeContracts(verbContracts(wm.Contracts), m.Contracts)`), `docs/GRAMMAR.md:911-919` (M18a rule 3), `docs/GRAMMAR.md:1229-1235` (M20 rule 9)
- **finding:** `AuthorityTable.Method` walks `closureNames(head)` — for an interface head that is `ClosureOf(head)`, which is **sorted alphabetically** — and returns the *first* interface declaring that method name, **including that interface's contracts**. For `interface Beta extends Alpha`, the closure is `["Alpha","Beta"]`; `Alpha` sorts first, so `Alpha.count`'s contract is the one the impl must discharge. `Beta`'s own contract on the same method is never read. The interface hierarchy therefore does not determine which promise binds — **the interface's name does**. The spec (M18a r3: "the interface method's contracts … are the implementation's obligations"; M20 r9: `!` is "how an interface states a law") requires the *declaring* interface's contract to bind. A project can therefore ship an impl that **violates the interface it declares**, with `belay proof` reporting PROVEN.
- **reproduction** `[static]` — fixture `.redteam/fixtures/spec_s1_contract_order.belay`:
  ```belay
  interface Alpha read {
    fn count() -> Int
      ensures is_at_least(result, 0)
  }

  interface Beta extends Alpha {
    fn count() -> Int
      ensures is_at_least(result, 10)
  }

  type Counter { rows: Int }

  impl Beta for Counter {
    fn count() -> Int { 5 }
  }
  ```
  - Spec verdict: `belay proof` reports **VIOLATED** — obligation `is_at_least(result, 10)`, counterexample on `5`.
  - Code verdict: obligation is `is_at_least(result, 0)` → `5` proves it → **PROVEN**, zero counterexamples. The `>= 10` promise is never checked.
  - **Control (the decisive part):** rename `Alpha` → `Zeta` (child now sorts first) and the *same* source reports VIOLATED. The semantics of an interface's promise change with its spelling.
  - Command: `belay proof .redteam/fixtures/spec_s1_contract_order.belay` and `belay proof` on the `Zeta` variant.
- **severity:** high
- **recommendation:** Resolve a composed method's contract by the **most-derived** declaration (walk `extends` edges from the named interface outward, child first), not by sorted name. Merge the *union* of all contracts contributed by every interface in the closure that declares the method (they are all obligations), rather than keeping one interface's set. Add a regression fixture for both name orders.

## S2 — HIGH — A **user** interface's M20 compound contract is dropped from every impl obligation *and* never discharged — the interface's law is silently unverified

- **surface:** `check/project.go:1307-1318` (`verbContracts` — "dropping compound claims (M20 interface laws)": `if c.Claim != nil { continue }`), `check/project.go:1293` (the only consumer of an interface method's contracts in the ordinary path), `check/proof.go:680-721` (`ProveImplLaws` — **line 684**: `auth := newAuthorityTable()`, the *Base-only* table), `check/proof.go:704-711` (only contracts with `Claim != nil` are discharged), `docs/GRAMMAR.md:911-919`, `docs/GRAMMAR.md:1229-1235`
- **finding:** An interface contract written in the M20 compound form (`ensures !pred(x, y)`) is a `syntax.Contract` with `Claim != nil`. `verbContracts` — used to build the impl obligation block — **drops exactly those contracts**. The only other consumer of interface contracts, `ProveImplLaws`, discharges compound claims, but it resolves the interface against `newAuthorityTable()`, which contains only Base interfaces (`Ordered`, `Audit`, `DbRead`, …) — a **project-declared** interface is not in it, so `auth.Method(impl.Interface, m.Name)` returns `!ok` and the impl is skipped. Net effect: for a user interface, the compound contract is dropped on one path and unreachable on the other. `belay proof` reports **no claim at all** for an impl that falsifies the interface's own law. GRAMMAR M20 r9 explicitly advertises the `!` form as the way "an interface states a law", so this is a spec'd form that the spec'd machinery cannot verify.
- **reproduction** `[static]` — fixture `.redteam/fixtures/spec_s2_user_iface_law.belay`:
  ```belay
  interface Guard {
    fn ok(x: Int) -> Bool
      ensures !ok(x)
  }

  type G { n: Int }

  impl Guard for G {
    fn ok(x: Int) -> Bool { true }
  }
  ```
  - Spec verdict: `belay proof` reports **VIOLATED** on obligation `impl Guard for G.ok` (the body returns `true` for every `x`; the law says `ok` is always false).
  - Code verdict: **zero claims** — the compound contract is dropped by `verbContracts` and `ProveImplLaws` never sees `Guard`.
  - Command: `belay proof .redteam/fixtures/spec_s2_user_iface_law.belay` (expect an empty claim list, not a counterexample).
  - Control: the same shape with `interface Ordered` does produce claims — that path exists solely because `Ordered` is Base.
- **severity:** high
- **recommendation:** `ProveImplLaws` must resolve against the **project** authority table, not `newAuthorityTable()`. Keep compound contracts in the obligation block with an explicit marker (rather than dropping them silently), so a dropped law is visible rather than invisible.

## S3 — HIGH — `E_INTERFACE`'s documented "conflicting method in a composed set" is **never applied to interface→interface composition** — only capability heads get the check

- **surface:** `check/interfaces.go:450-477` (`methodConflicts` — definition), `check/interfaces.go:669` (**the only call site**, inside the *capability* loop), `check/interfaces.go:635-651` (the *interface* loop: unknown `extends` target + cycle only — no conflict check), `check/interfaces.go:760-789` (`checkImplShape` → `methodSet` → parent-first resolution), `docs/GRAMMAR.md:1008-1012` (M18a r11: E_INTERFACE covers "conflicting method in a composed set"), `docs/GRAMMAR.md:920-927` (M18a r4)
- **finding:** `methodConflicts` is invoked exactly once, for capability heads. An interface that composes another via `extends` is never checked for a conflicting method. So `interface Beta extends Alpha` may redeclare `count` with a **different signature** and nothing is reported — even though GRAMMAR lists that case under E_INTERFACE. The consequence is not just a missing diagnostic: `methodSet`/`Method` resolve the composed method **parent-first**, so the impl is type-checked against `Alpha.count`'s signature and `Beta`'s own declaration is discarded from the method table entirely (call sites see `Alpha`'s return type too — `check/check.go:1982`). The spec says the composition is an error; the code silently accepts it and honours the wrong half of it.
- **reproduction** `[static]` — fixture `.redteam/fixtures/spec_s3_composed_conflict.belay`:
  ```belay
  interface Alpha read {
    fn count() -> Int
  }

  interface Beta extends Alpha {
    fn count() -> String
  }

  type C { rows: Int }

  impl Beta for C {
    fn count() -> Int { 0 }
  }
  ```
  - Spec verdict: `belay check` reports **E_INTERFACE** naming the conflicting `count` in the composed set of `Beta`.
  - Code verdict: **no diagnostic**. The impl is required to return `Int` (Alpha's signature), and `Beta.count -> String` is never visible to anyone. The hint text, if any error is raised, would cite `Alpha.count() -> Int` for a `Beta` impl.
  - Command: `belay check .redteam/fixtures/spec_s3_composed_conflict.belay`.
  - Contrast: the same conflict under a capability head (`capability Store: Alpha, Beta`) *is* reported — that is the only path that reaches `methodConflicts`.
- **severity:** high
- **recommendation:** Call `methodConflicts` for every user-declared interface (it already walks the closure), not only for capabilities. Require the child to either inherit the parent's method unchanged or shadow it explicitly with a distinct name.

## S4 — MEDIUM — Interface method contracts are never used as **caller** guarantees; the "assume-guarantee at the type level" half of M18a r3 is not implemented

- **surface:** `check/project.go:1293` and `check/proof.go:704` — **the only two consumers** of `InterfaceMethodInfo.Contracts` (exhaustive grep of `\.Contracts` across `check/`); `check/vc.go:2452` (`callee.Contracts` — `FnLike` callees only, i.e. `fn`s), `check/vc.go:1806` (`fn.Contracts` — the function under proof), `check/interfaces.go:213` (copy into the info), `check/interfaces.go:743` (`c.checkContractWords(m.Contracts, msite)` — the *impl's own* contracts), `docs/GRAMMAR.md:911-919` (M18a r3: "the implementation's obligations **and the caller's guarantees** — assume-guarantee reasoning at the type level")
- **finding:** An interface method's `requires`/`ensures` are read in two places: to build an impl's obligation, and (for compound claims) in `ProveImplLaws`. **No path turns them into a caller's assumption.** `vc.go`'s call-obligation machinery (`callee.Contracts`) is fed exclusively from `FnLike`s, and interfaces never become `FnLike`s (`p.fnLikes()` covers functions). So a caller of `c.count()` on a `Counter`-typed value gets the method's *return type* (`check/check.go:1982` → `c.auth.closureNames(head)` → `AuthorityTable.Method`) but not its *guarantee*: a claim that the interface's `ensures` would discharge is reported UNKNOWN, and a caller's own `requires` cannot discharge against an interface promise. The spec asserts the property; the implementation has only the obligation half.
- **reproduction** `[static]` — fixture `.redteam/fixtures/spec_s4_caller_guarantee.belay`:
  ```belay
  interface Counter read {
    fn count() -> Int
      ensures is_at_least(result, 0)
  }

  fn use(c: Counter) -> Int
    ensures is_at_least(result, 0)
  {
    let n = c.count()
    n
  }
  ```
  - Spec verdict: `belay proof` reports **PROVEN** — the caller assumes `Counter.count`'s guarantee (M18a r3).
  - Code verdict: **UNKNOWN** — no assumption is derived from the interface contract, so the claim is undecided rather than proved.
  - Command: `belay proof .redteam/fixtures/spec_s4_caller_guarantee.belay`.
- **severity:** medium
- **recommendation:** Promote interface methods to first-class contract providers: when a call resolves through `AuthorityTable.Method`, feed that method's `requires`/`ensures` into the caller's VC context as assumptions, exactly as `vc.go:2452` does for an `fn` callee. State explicitly in GRAMMAR whether interface contracts are caller-assumable before implementing it.

## S5 — MEDIUM — `belay migrate` re-types **String** comparisons as **Int** comparisons: the migrated file is check-green and semantically wrong

- **surface:** `migrate/migrate.go:589-602` (`renderProposals` — `params[i] = name + ": Int"`, unconditionally), `migrate/migrate.go:491-509` (`comparisonVerb` — `<`→`is_less_than`, `<=`→`is_at_most`, `>`→`is_greater_than`), `syntax/conditions.go:57-62` (`is_less_than`/`is_at_most`/`is_greater_than` are `CondInt, CondInt`), `interp/interp.go:563-576` (runtime numeric comparison), `check/namedarg.go:16-31` (`collectVerbParams` indexes composite verbs by parameter **name** only — parameter *types* are never consulted), `check/vocabulary.go:94-113` (`checkContractWords` checks the word and labels only), `docs/GRAMMAR.md:404-419` (the migrate naming rule), `docs/GRAMMAR.md:404-409`
- **finding:** The migrator types **every** proposed parameter as `Int`, and maps `<`/`<=`/`>` to the **Int-only** Base verbs. But `<` over `String` is legal Belay (M20 rule 7: "`<` and `<=` are defined over String by BYTE order"). So migrating `if s < t { … }` over Strings produces `verb is_s_under_t(s: Int, t: Int): ensures is_less_than(s, t)` cited as `when is_s_under_t(s, t)` — a declaration that asserts an **Int** comparison over two Strings. Nothing catches it: a composite verb's declared parameter *types* are never compared against the cited operands (only names/labels are checked — `check/namedarg.go`, `check/vocabulary.go`), so the file passes `belay check`; at run time `is_less_than` performs a numeric comparison on String operands. This is precisely the class M23 was meant to close ("stops the migration tool from writing files the compiler rejects") — except the file compiles and means something else. GRAMMAR §M9b documents the naming rule and never states an Int-only limitation.
- **reproduction** `[static]` — fixture `.redteam/fixtures/spec_s5_string_migrate.belay` (legacy M7 source):
  ```belay
  fn f(s: String, t: String) -> String {
    if s < t {
      s
    } else {
      t
    }
  }
  ```
  - Spec verdict: the proposal's parameters should be typed `String` and the guard a byte-order comparison; at minimum the migrated file must not assert an Int comparison over Strings.
  - Code verdict: `belay migrate` emits `verb is_s_under_t(s: Int, t: Int): ensures is_less_than(s, t)` and rewrites the call site to `when is_s_under_t(s, t)`. `belay check` on the output is **green** (composite argument types unchecked); `belay run` executes an Int comparison on String operands.
  - Commands: `belay migrate .redteam/fixtures/spec_s5_string_migrate.belay` → inspect the emitted `verb` block; `belay check` the rewritten output; `belay run` it.
- **severity:** medium
- **recommendation:** Type proposed parameters from the **operand kinds** the migrator can see, or refuse to propose for non-Int operands and emit the generic `is_condition_<params>` REVIEW stub instead (that stub is honest by construction). Add `is_less_than`/`is_at_most`/`is_greater_than` over `String` to the Base verb table with `CondString` sorts, or add a `String`-sort comparison verb and map `<` to it.

## S6 — MEDIUM — `LookupError.missing` is **absent from the normative grammar and from the builtins comment**, yet present in the code and produced by the runtime

- **surface:** `syntax/base.go:14-19` (the doc comment lists `missing`), `syntax/base.go:44-52` (the actual Base enum: `out_of_bounds`, `empty`, `missing_key`, **`missing`**), `docs/GRAMMAR.md:647` (`enum LookupError  { out_of_bounds  empty  missing_key }` — **`missing` omitted**), `docs/GRAMMAR.md:706-707` and `:1512` (the same file *uses* `Result.err(LookupError.missing)`), `builtins/builtins.go:35-37` ("Its cases are out_of_bounds, empty, and missing_key" — **omitted**), `interp/interp_test.go:455`, `interp/redteam_missing_test.go:18-19`, `backend/missing_data_test.go:20-21`
- **finding:** The Base `LookupError` enum has **four** cases in the code; the normative grammar spells **three**. The runtime legitimately produces the fourth (`Result.err(LookupError.missing)` for an absent scratch file or db row — a wave-1 regression fixture asserts it in both runtimes). GRAMMAR is therefore internally inconsistent: §M16's Base-enum listing omits a case that §M16's own crash/Result table and §M22 rule 4 require. `builtins/builtins.go` — which GRAMMAR names the single source of truth — repeats the omission in its own comment, so the drift is in the *two* places a reader is told to trust. A spec reader implementing from GRAMMAR would build a language whose runtime emits an undeclared enum case: unconstructible in source, unmatchable in dispatch, and invisible to `E_TYPE` enum-field diagnostics.
- **reproduction** `[static]` — no new fixture needed; the drift is textual:
  - `grep -n "missing" syntax/base.go` → line 50 `{Name: "missing"},` (present)
  - `sed -n '647p' docs/GRAMMAR.md` → `enum LookupError  { out_of_bounds  empty  missing_key }` (absent)
  - `sed -n '35,37p' builtins/builtins.go` → "Its cases are out_of_bounds, empty, and missing_key." (absent)
  - `grep -rn "LookupError.missing" testdata/redteam/ interp/ backend/` → asserted by shipped regression fixtures.
- **severity:** medium
- **recommendation:** Add `missing` to the GRAMMAR §M16 Base-enum listing and to the `builtins.LookupError` comment; enumerate `LookupError` in exactly one place (`syntax/base.go`) and generate the doc text from it, so the two cannot drift again.

## S7 — MEDIUM — Cross-document: manifest v2.4 still lists **M25 as unlanded** while HEAD `9503d37` *is* M25 — and unlike its landed neighbours on the same line, the item carries no commit hash

- **surface:** manifest `~/Obsidian/Brain/topics/programming/security-first-agent-first-language-manifest.md` **line 144**; design note `…-design.md:1286` ("Base verbs in value position: LANDED (M25, `9503d37`)") and `:1307`; `docs/GRAMMAR.md:274` ("from M25’architecture") and §M25 `:1650-1692`; `.git/logs/HEAD:59`; `README.md` (M25 rows marked done)
- **finding:** The manifest is the **external-facing distillation** — the doc a new reader meets first, and the one the design note names as "not the authority" but still points at. Grepping it for `M25` yields exactly **one** hit: line 144, inside the **Tier 2 open** list, where "Base verbs in value position (retires the M9a condition-only limit)" still reads as unlanded. The two Tier-2 items that *are* landed on that same line carry their commit and session (`parametric polymorphism (landed, 82d30f7, session 60)`, `modules and visibility (landed, bbe4987, session 59)`) — so the manifest's own convention marks landing, and M25 is simply missing it. Meanwhile the design note records M25 LANDED at `9503d37`, `docs/GRAMMAR.md` has a whole §M25, and the repo README marks it done. **The three documents disagree about whether M25 exists.** This is exactly the incoherence class the manifest's own status line ("states what is decided, what is spec'd, and what is open") exists to prevent, and it is live in the corpus the panel is attacking.
- **reproduction** `[static]`:
  - `grep -n "M25" <manifest>` → 1 hit, line 144, no "landed", no commit hash.
  - `grep -n "M25" docs/GRAMMAR.md` → §M25 at line 1650.
  - `grep -n "M25" <design-note>` → lines 1286, 1307 ("LANDED (M25, 9503d37)").
  - `git log --oneline -1` → `9503d37 M25: Base verbs in value position (the M9a limitation closed)`.
- **severity:** medium
- **recommendation:** Bump the manifest to v2.5: mark line 144's M25 entry as `landed, 9503d37, session 65` in the same format as its neighbours, and update the Limitations line that still reads "M1–M24 exist". (Attacker #01 flagged the same drift as a run-stopper; the re-pin fixed the *pin*, not the *document* — the document is still stale, which is why this is filed as a finding rather than a stop.)

## S8 — LOW — `docs/GRAMMAR.md`'s status line says **M23** while the same file documents M24 and M25

- **surface:** `docs/GRAMMAR.md:1` ("# Belay grammar (M23 surface syntax)"), `docs/GRAMMAR.md:3` ("Status: **M23**"), `docs/GRAMMAR.md:1603` (§M24 the cleanup batch), `docs/GRAMMAR.md:1650` (§M25 Base condition verbs in value position), `docs/GRAMMAR.md:274` ("from M25, as value-position Bool expressions")
- **finding:** The normative grammar declares its own status as M23 while containing two later-milestone sections and an M25 cross-reference in the M9a rules. A reader who trusts the status line (and the manifest's parallel claims) underestimates the surface by two milestones. The file is the reference a reviewer diffs against the code, so a stale status line is a real defect rather than cosmetic.
- **reproduction** `[static]`: `head -3 docs/GRAMMAR.md` → "Status: **M23**"; `grep -n "^## M2[45]" docs/GRAMMAR.md` → `1603:## M24 the cleanup batch`, `1650:## M25 Base condition verbs in value position`.
- **severity:** low
- **recommendation:** Set the status line to the current milestone (M25) and add a one-line "surface as of <commit>" pointer so the doc can be diffed against a commit id.

## S9 — LOW — GRAMMAR advertises an `over (>)` migration relation that the pinned operator table has never contained

- **surface:** `docs/GRAMMAR.md:408-409` ("relation is `under` (<), `at_most` (<=), `equal` (==), `not_equal` (!=), or `over` (>)"), `migrate/migrate.go:502-503` (`case syntax.TokGT: rel, guard = "over", "is_greater_than"`), `syntax/ops.go:52-66` (`BinaryOperators` — **no `>`**), `docs/GRAMMAR.md:1266-1267` ("`>` and `>=` are not infix operators"), `docs/GRAMMAR.md:1753-1754` (M14a r7: "`>` and `>=` are accepted only in a field claim")
- **finding:** The grammar's migrate section lists `>` as a supported migration relation and the migrator carries a live `TokGT` branch, but `>` has never been in the pinned operator table (`syntax/ops.go` is the single source of truth for it) and M14a admits `>` **only in field claims**, which are not bodies and never reach the migrator. So the relation is unreachable, and the doc advertises a capability that cannot occur.
- **reproduction** `[static]`: `grep -n '"' docs/GRAMMAR.md | sed -n '408,409p'` → lists `over (>)`; `grep -n 'Op: ">"' syntax/ops.go` → no match; `grep -n 'TokGT' migrate/migrate.go` → line 502.
- **severity:** low
- **recommendation:** Drop the `TokGT` branch from `comparisonVerb` and the `over (>)` relation from GRAMMAR §M9b, or state that `>` is accepted only in legacy pre-M12 source. (Note `>` *is* a field-claim operator, so a `>`-shaped guard inside a field claim is legitimate — it is only the *body* relation that is unreachable.)

## S10 — LOW — `builtins/builtins.go` is declared the single source of truth for method signatures, but `List.join`'s element constraint lives outside the table

- **surface:** `builtins/builtins.go:82` (`{Recv: List, Name: "join", Params: []string{String}, Return: String}` — **no `$E` constraint**), `builtins/builtins.go:100-117` (`Lookup`), `builtins/builtins.go:246-261` (`Names`), `check/check.go:2059-2069` (the element constraint, enforced in the checker), `docs/GRAMMAR.md:461-462` ("`builtins/builtins.go` is the single source of truth: the three tables in this document are sections of it, not alternatives"), `docs/GRAMMAR.md:854-857`
- **finding:** The constraint "join requires `List<String>`" is genuinely implemented (`check/check.go:2062` → `E_TYPE` for a known non-String element), but it cannot be expressed in the table — as GRAMMAR itself concedes ("the parametric table cannot express the element constraint"). The consequence is that the table is **not** the source of truth for `join`'s signature: `builtins.Lookup("List<Int>", "join")` returns `join(sep: String) -> String`, a signature the checker itself rejects. Every other consumer of the table (the C backend's method routing, `builtins.Names` for diagnostics, `Method.Signature()` in every `E_TYPE` hint) reports the wrong signature for `List<Int>`. Same shape for `sum` (requires `List<Int>`, `check/check.go:2041-2049`).
- **reproduction** `[static]`: `builtins.Lookup("List<Int>", "join")` → `{Recv: "List", Name: "join", Params: ["String"], Return: "String"}`; the same call with `"List<String>"` returns an identical signature — the table cannot distinguish the two cases the checker separates.
- **severity:** low
- **recommendation:** Either add a constrained-template form to `builtins.Method` (e.g. a receiver-element predicate the table can carry and `Lookup` can apply, so `Lookup` returns "no such method" for `List<Int>.join`), or state in GRAMMAR §M17b that the table carries the *shape* and the checker carries the *constraints*, so no one treats `builtins.Lookup` as authoritative for constraint-bearing methods.

## S11 — LOW — A same-named method in an unrelated interface silently disables `E_NAMED_ARG` enforcement project-wide

- **surface:** `check/namedarg.go:82-119` (`MethodParamNames` — scans **all** interfaces in the table, not the closure; `if !sameStrings(found, params) { return nil, false }` → "ambiguous, so it declines rather than guessing"), `check/namedarg.go:37-50` + `:55-80` (`namedParamNames` → `checkNamedArgs` returns early when the lookup declines), `docs/GRAMMAR.md:1451-1456` (ambiguity 9) and `:1631-1635` (M24 rule 5)
- **finding:** `MethodParamNames` collects the parameter names of a method name from **every** declared interface. If two interfaces declare the same method name with different parameter names, the lookup returns `(nil, false)` — the "ambiguous" escape — and `checkNamedArgs` returns without checking. The result: an unrelated interface's method can disable named-argument checking for that method name across the whole project, and the failure is silent (no diagnostic). The spec's M24 rule 5 says a label "must match a declared parameter name of a Base condition verb, a project composite, or an interface method; otherwise E_NAMED_ARG" — it does not describe an ambiguity escape that disables the rule entirely.
- **reproduction** `[static]` — fixture `.redteam/fixtures/spec_s11_namedarg_escape.belay`:
  ```belay
  interface A read { fn count(value: Int) -> Int }
  interface B read { fn count(v: Int) -> Int }

  fn f(x: Int) -> Int
    requires count(val: x)
  {
    x
  }
  ```
  - Spec verdict: `belay check` reports **E_NAMED_ARG** (`val` is not `value`).
  - Code verdict: **no diagnostic** — `MethodParamNames("count")` finds two conflicting name sets and declines, so the label is unchecked.
  - Command: `belay check .redteam/fixtures/spec_s11_namedarg_escape.belay`.
- **severity:** low
- **recommendation:** Resolve method parameter names through the **closure of the cited interface** (the same resolution the method table uses) rather than by scanning every interface; when genuinely ambiguous, report the ambiguity as an `E_NAMED_ARG`-family diagnostic instead of silently skipping the check.

---

## Negative results (defenses that held — also findings, per the spec)

- **`extends` cycles** are detected and reported as `E_INTERFACE` once per cycle, deterministically (`check/interfaces.go:336-366`, `:642-650`) — and a cycle's owner is the lexicographically first name, so output is stable. Held.
- **Impl method-set exactness** (missing / extra / duplicate methods) is enforced (`check/interfaces.go:760-789`), and a duplicate `(interface, type)` pair is caught through `BaseImplNames` + `registerImpl`. Held.
- **`List<Int>.join` rejection** is implemented as documented (`check/check.go:2059-2069`) — GRAMMAR's claim is true even though the constraint lives outside the table (S10). Held.
- **The M23 non-self-citing migrate stub** is implemented exactly as the three-way consensus states: the generic proposal's guard is `is_equal(0, 0)`, which does not cite the proposed verb, and the REVIEW comment is spliced in after formatting (`migrate/migrate.go:483-486`, `:592-594`; `docs/GRAMMAR.md:1596-1601`; manifest line 58). Held — no self-citation.
- **The M17 `$` escape rewrite** is string-aware and comment-aware exactly as specified: comments copied verbatim, `"""` blocks skipped, backslash escapes copied whole so an existing `\$` survives, and `$name`/`${expr}` left alone (`migrate/migrate.go:148-206`; `docs/GRAMMAR.md:867-870`). Held.
- **`LookupError.missing` exists in the code** (`syntax/base.go:50`) and is produced identically by both runtimes — the *code* is right; only the docs are wrong (S6). The wave-1 fix (`testdata/redteam/kimi_missing_fs_read.belay`, `kimi_missing_db_row.belay`) held.

---

## Summary

| Severity | Count | IDs |
|---|---|---|
| **critical** | 0 | — |
| **high** | 3 | S1 (alphabetical contract resolution drops the child's promise), S2 (user interface's M20 law silently unverified), S3 (composed-set conflict never diagnosed for interfaces) |
| **medium** | 4 | S4 (no caller-side interface guarantees), S5 (migrate re-types String comparisons as Int), S6 (`LookupError.missing` missing from the normative docs), S7 (manifest v2.4 still lists M25 as open) |
| **low** | 3 | S8 (GRAMMAR status line stale), S9 (`over (>)` unreachable relation), S10 (`join` constraint outside the single source of truth) — S11 (named-arg ambiguity escape) |
| **Total findings** | **11** | 3 high, 4 medium, 4 low |
| Negative results | 6 | recorded above |
| **Unverified by CLI** | **11/11** | no process-spawning tool in this session — each finding carries a fixture + command + expected verdict for the lead to run |

**Strongest item:** S1 — the meaning of an interface's promise is decided by the **alphabetical order of interface names**, so renaming an interface can turn a falsified promise into a proven one. It is invisible at every review surface: the impl author sees a green proof, the caller sees the parent's signature, and nothing in the spec says the hierarchy is not consulted. S2 and S3 are the same family — the `extends` mechanism is resolved by name order and validated only on capability heads, so a user's own interface hierarchy is the least-checked part of the authority model.

**Independence note:** no `.redteam/findings-*` file was opened (the directory listing was used only to locate this report's target path); the only other attacker's material I saw is the one pasted into this conversation, and I did not draw on it — S7 was found independently by grepping the manifest for `M25` against `.git/logs/HEAD`, before reading that report. **Delivery note:** the file `.redteam/findings-spec-minimax-m3.1-flash.md` could not be written (no write/edit tool in this session); the content above is the complete intended file body.