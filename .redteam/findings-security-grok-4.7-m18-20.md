> Historical: findings below were open at the time of audit; see docs/HISTORY.md for the fix record. [fixed-since header added 2026-12-18]

> Earlier-generation audit (repo HEAD 82d30f7, M18–20). Superseded as canonical by the M25 audit; retained per the history-as-data doctrine.

# Red-Team Security Findings — Belay (M21)

- **Attacker:** #03 (Second lineage, independent security attack — run on Gemini 4 Argon / `opencode-go/gemini-4-argon` per runbook substitution for `grok-4.7`)
- **Level:** `security`
- **Target:** `github.com/belay-lang/belay` (`~/Projects/Personal/belay`, commit `82d30f7`, M18b/M19/M20 landed)
- **Fixtures directory:** `.redteam/fixtures/g01_*.belay` .. `.redteam/fixtures/g15_*.belay`

---

## 1. Record update bypasses sibling-field `where` invariants when only the referenced field is updated

- **level:** security
- **surface:** `check/construct.go` (`checkUpdate`, lines 161–225), `interp/records.go` (`evalUpdate`, lines 86–144), `backend/records.go` (`update`, lines 73–139)
- **finding:** When a struct field's `where` claim depends on a sibling field (e.g., `type RangeAccount { lo: Int, hi: Int where hi >= lo }`), memberwise construction checks the invariant over both `lo` and `hi`. However, immutable record update (`{ a | lo = 1000 }`) only re-evaluates `where` claims attached to the *changed* field names (`for _, name := range order { if !changed[name] { continue } }`). Because `lo` has no `where` clause of its own and `hi` is not in `changed`, updating `lo` to `1000` on `RangeAccount{lo: 0, hi: 10}` passes `belay check` with zero static errors and zero `field_checks` obligations, and executes at runtime in both the interpreter and C backend without any guard, producing `RangeAccount{lo: 1000, hi: 10}` — a live value that directly violates the type's declared `hi >= lo` invariant.
- **reproduction:**
  Fixture: `.redteam/fixtures/g07_sibling_field_update_bypass.belay`
  ```
  $ belay check .redteam/fixtures/g07_sibling_field_update_bypass.belay && belay run .redteam/fixtures/g07_sibling_field_update_bypass.belay
  {"file":".redteam/fixtures/g07_sibling_field_update_bypass.belay","decls":3,"ok":true}
  RangeAccount{lo: 1000, hi: 10}
  ```
- **severity:** critical
- **recommendation:** In `checkUpdate`, `interp.evalUpdate`, and `backend.update`, re-check every field whose `where` claim *mentions* any changed field (or conservatively re-check all field claims on the struct during record update).

---

## 2. Runtime field-claim evaluator silently skips `NotExpr` (`!`) and division/modulo (`/`, `%`), allowing invalid structs to construct without crashing

- **level:** security
- **surface:** `interp/records.go` (`evalFieldClaim` / `evalClaimBool` / `evalClaimInt`, lines 221–309), `backend/records.go` (`claimCond` / `claimTerm`, lines 192–250), `check/fieldclaim.go` (`addClaimAssume`, lines 543–573)
- **finding:** The field-claim parser (`syntax/parse.go:parseFieldClaim`) accepts the full claim term grammar, including unary logical negation `!` (`NotExpr`, e.g., `where !(balance < 0)`) and division/remainder (`/`, `%`, e.g., `where balance / 1 >= 0`). At check time, the static interval prover (`check/fieldclaim.go`) returns `claimUnknown` for these shapes and records a required runtime `FieldCheck` obligation. At runtime, however, `evalClaimBool` (`interp/records.go:77`) and `claimCond` (`backend/records.go:61`) have no case for `*syntax.NotExpr`, and `evalClaimInt`/`claimTerm` have no cases for `"/"` or `"%"`. When `evalFieldClaim` returns `supported = false` (or `claimCond` returns `""`), both runtimes *silently skip the guard* instead of failing closed! Even worse, if a field claim combines an unsupported sub-claim with a valid linear claim in a conjunction (`x: Int where x / 1 >= 0 and x >= 1`), the runtime skips the entire conjunction while `addClaimAssume` (`check/fieldclaim.go:558`) still extracts the `x >= 1` branch of the `and` as a *proven static invariant* on field reads (`f.x`), poisoning downstream static proofs and eliminating downstream runtime guards for negative values.
- **reproduction:**
  Fixtures: `.redteam/fixtures/g07d_not_claim_runtime_skip.belay`, `.redteam/fixtures/g07e_div_claim_runtime_skip.belay`, and `.redteam/fixtures/g07i_div_and_static_bypass.belay`
  ```
  $ belay check .redteam/fixtures/g07d_not_claim_runtime_skip.belay && belay run .redteam/fixtures/g07d_not_claim_runtime_skip.belay
  {"file":".redteam/fixtures/g07d_not_claim_runtime_skip.belay","decls":3,"ok":true,"field_checks":[{"function":"make_acct","construction":"Account","field":"balance","claim":"!(balance < 0)","line":6,"col":20}]}
  Account{balance: -100}

  $ belay check .redteam/fixtures/g07i_div_and_static_bypass.belay && belay run .redteam/fixtures/g07i_div_and_static_bypass.belay
  {"file":".redteam/fixtures/g07i_div_and_static_bypass.belay","decls":4,"ok":true,"field_checks":[{"function":"exploit_bad_env","construction":"FakePositive","field":"x","claim":"x / 1 >= 0 and x >= 1","line":10,"col":27}]}
  Wallet{balance: -1000}
  ```
- **severity:** critical
- **recommendation:** Support `*syntax.NotExpr`, `"/"`, and `"%"` in `evalClaimBool`/`evalClaimInt` and `claimCond`/`claimTerm`, and fail closed (either reject unsupported field-claim operators at check time or crash with `E_RUNTIME` if a recorded obligation cannot be evaluated at runtime).

---

## 3. Capability closure, `E_NO_CAP`, `E_WORLD`, and GET-safety bypass via struct fields and parenthesized/Unknown expressions

- **level:** security
- **surface:** `check/check.go` (`checkFunction` line 455, `checkCall` line 1608, `checkSym` line 1234), `check/project.go` (`checkGetSafety` line 672, `checkCapabilityArgs` line 837, `fnTypeEnv`/`inferExprType` lines 898–992), `check/worlds.go` (`checkWorld` line 242)
- **finding:** Belay's capability security model assumes that all authority enters a function or route as top-level authority-typed parameters (`p.Auth.IsAuthority(typ)`). However, capabilities can be stored as fields inside user-defined `type` structs (`type CapHolder { fs: FsCapability }`) or bound via expressions whose static type is `Unknown` (`let w: FsWrite = (fs).anything()`). This breaks four security invariants simultaneously:
  1. **GET-safety bypass (`E_GET_SAFETY`):** `checkGetSafety` only inspects top-level route parameters with `p.Auth.IsAuthority(typ)`. A `route GET /stealth_write(h: CapHolder)` passes GET-safety without error and executes `h.fs.write(...)`. Furthermore, even on a direct `route GET /read_only_escape(fs: FsRead)`, calling `(fs).write(...)` via a parenthesized receiver bypasses `checkCapabilityMethodCall` (because `x.Callee` is `*syntax.FieldBodyExpr`, which `checkCall` line 1608 leaves as `Unknown` without checking the interface method set).
  2. **Signature audit & `E_NO_CAP` bypass:** A function `fn no_cap_smuggle(h: CapHolder)` has `Capabilities: []` in its summary, yet can bind `let fs: FsCapability = h.fs` and pass `fs` to `target_needs_cap(fs: FsCapability)`. Because `fnTypeEnv` trusts the `let` type annotation `st.Ann` (`check/project.go:920`), `checkCapabilityArgs` sees `provided = FsCapability` and marks `E_NO_CAP` satisfied! Similarly, inside `route GET ...(fs: FsRead)`, writing `let w: FsWrite = (fs).anything()` (where `(fs).anything()` returns `Unknown`, which flows into `FsWrite`) allows calling `needs_fswrite(w)` with zero `E_NO_CAP` or `E_GET_SAFETY` errors.
  3. **`E_WORLD` bypass:** `checkWorld` only checks `fn`/`route` parameter declarations, not struct fields or `let` annotations.
- **reproduction:**
  Fixtures: `.redteam/fixtures/g04c_cap_struct_stealth.belay`, `.redteam/fixtures/g04d_cap_struct_call_bypass.belay`, `.redteam/fixtures/g05f_get_route_fsread_write.belay`, `.redteam/fixtures/g05i_fsread_to_fswrite_via_unknown_let.belay`
  ```
  $ belay check .redteam/fixtures/g04c_cap_struct_stealth.belay && belay run .redteam/fixtures/g04c_cap_struct_stealth.belay
  {"file":".redteam/fixtures/g04c_cap_struct_stealth.belay","decls":4,"ok":true}
  "smuggled"

  $ belay check .redteam/fixtures/g04d_cap_struct_call_bypass.belay && belay run .redteam/fixtures/g04d_cap_struct_call_bypass.belay
  {"file":".redteam/fixtures/g04d_cap_struct_call_bypass.belay","decls":4,"ok":true}
  "via_target"

  $ belay check .redteam/fixtures/g05f_get_route_fsread_write.belay
  {"file":".redteam/fixtures/g05f_get_route_fsread_write.belay","decls":1,"ok":true}

  $ belay check .redteam/fixtures/g05i_fsread_to_fswrite_via_unknown_let.belay
  {"file":".redteam/fixtures/g05i_fsread_to_fswrite_via_unknown_let.belay","decls":2,"ok":true}
  ```
- **severity:** critical
- **recommendation:** (1) Forbid authority types (`p.Auth.IsAuthority`) inside struct fields, enum payloads, and collection elements (capabilities are powers passed as parameters, not storable data). (2) In `Flow`/`checkFlowAt`, never allow `Unknown` to flow into an authority type (`p.Auth.IsAuthority(want)`). (3) In `checkCall`, unwrap `*syntax.FieldBodyExpr` / parenthesized receivers when resolving capability method calls so `(fs).write(...)` is checked against `fs`'s declared interface set.

---

## 4. Taint laundering via `Unknown` fallback, compound receivers, and capability method arguments

- **level:** security
- **surface:** `check/check.go` (`checkCall` lines 1605–1617, `checkCapabilityMethodCall` lines 1716–1765, `FieldBodyExpr` lines 1016–1023, `peekBuiltinType` lines 1951–1992), `check/taint.go` (`Flow` line 143)
- **finding:** Because `Flow(got, want)` returns `FlowOK` whenever `got.Unknown` is true (`check/taint.go:143`), any expression over a `Tainted<T>` value that falls through to `UnknownType()` silently strips taint and flows into `Validated<T>` or plain sinks without a sanitizer:
  1. **Method calls on `Tainted<T>` (`input.trim()`):** `checkBuiltinCall` rejects `Tainted<String>` as a builtin receiver, so `input.trim()` falls through to `checkCall` line 1607 ("A non-authority local receiver: not a callable method surface"), which emits *no error* and returns `UnknownType()`.
  2. **Field access on `Tainted<Struct>` or compound `taint` struct expressions:** `input.secret` on `input: Tainted<Account>` fails `c.types[typeHead("Tainted<Account>")]` in `fieldAccessType` and returns `UnknownType()`. Similarly, accessing a `taint secret: String` field on a compound record-update expression `({ b | clean = 1 }).secret` fails `accessPath(x)` (`check/fieldclaim.go:783`) and returns `UnknownType()` at `check/check.go:1023`.
  3. **Compound comprehension receivers:** Calling `([x for x in xs]).first()` on `xs: List<Tainted<String>>` uses a `*syntax.FieldBodyExpr` callee whose receiver is a `*syntax.ComprehensionExpr`. Because `peekBuiltinType` (`check/check.go:1951`) has no case for `*syntax.ComprehensionExpr` (or `*syntax.ListExpr`/`*syntax.MapExpr`), it returns `UnknownType()`, bypassing `checkBuiltinCall` and returning `UnknownType()` from `checkCall` line 1612.
  4. **Capability round-trip laundering (`fs.write` → `fs.read`):** `checkCapabilityMethodCall` (`check/check.go:1761`) checks arguments against `UnknownType()` instead of `m.Params[i].Type` (`String`). Thus `fs.write("/leak.txt", input)` accepts `input: Tainted<String>` without `E_TAINT`, and `fs.read("/leak.txt")` returns a clean `String`.
- **reproduction:**
  Fixtures: `.redteam/fixtures/g01c_method_unknown_launder.belay`, `.redteam/fixtures/g01d_field_unknown_launder.belay`, `.redteam/fixtures/g03_taint_field_expr_recv.belay`, `.redteam/fixtures/g03d_comp_compound_recv.belay`, `.redteam/fixtures/g01e_cap_taint_launder.belay`
  ```
  $ belay check .redteam/fixtures/g01c_method_unknown_launder.belay .redteam/fixtures/g03_taint_field_expr_recv.belay .redteam/fixtures/g03d_comp_compound_recv.belay
  {"file":".redteam/fixtures/g01c_method_unknown_launder.belay","decls":2,"ok":true}
  {"file":".redteam/fixtures/g03_taint_field_expr_recv.belay","decls":3,"ok":true}
  {"file":".redteam/fixtures/g03d_comp_compound_recv.belay","decls":2,"ok":true}

  $ belay check .redteam/fixtures/g01e_cap_taint_launder.belay && belay run .redteam/fixtures/g01e_cap_taint_launder.belay
  {"file":".redteam/fixtures/g01e_cap_taint_launder.belay","decls":2,"ok":true}
  "DROP TABLE users"
  ```
- **severity:** critical
- **recommendation:** (1) Never allow `UnknownType()` to be produced silently from a `Tainted<...>` receiver or non-authority method call; report `E_TAINT` / `E_TYPE` when calling a method or accessing a field on `Tainted<T>`. (2) In `FieldBodyExpr`, resolve the field against the inferred receiver type (`recvT`) rather than only symbolic `accessPath(x)`. (3) Add `ListExpr`, `MapExpr`, `ComprehensionExpr`, `WhenExpr` to `peekBuiltinType` (or type the receiver once in `checkCall`). (4) In `checkCapabilityMethodCall`, check arguments with `checkFlowAt` against `m.Params[i].Type` (exempting only `Print` value-polymorphism, while still rejecting `Tainted<T>` in `Print` or non-taint capability sinks).

---

## 5. Call-site arity is not checked for `fn`, generic `fn`, or `foreign` calls, bypassing `requires` obligations and taint/bound checks

- **level:** security
- **surface:** `check/check.go` (`checkCall` lines 1529–1545, `checkQualifiedCall` lines 1314–1323, `checkGenericCall` lines 1639–1653), `check/vc.go` (`callVCsMode` lines 2283–2297)
- **finding:** While built-in methods and capability methods enforce exact argument counts (`len(x.Args) != len(m.Params)`), calls to user-defined functions (`sig != nil`), generic functions (`checkGenericCall`), qualified module functions (`checkQualifiedCall`), and foreign declarations (`foreign == true`) **never check `len(x.Args) != len(sig.Params)`**!
  - If a caller passes *extra* arguments (e.g., `only_positive(-5, input)` to `fn only_positive(n: Int) requires is_positive(n)`), any argument at index `i >= len(sig.Params)` is checked against `expected = UnknownType()`, so `Tainted<T>` arguments trigger no `E_TAINT`. Even worse, in `callVCsMode` (`check/vc.go:2283`), when `len(ce.Args) != len(callee.Params)`, the VC generator emits an `Unencodable` (`VerdictUnknown`) VC instead of checking the precondition. Because `belay check` (`cmd/belay/main.go:327`) only reports `VerdictViolated` call obligations and ignores `VerdictUnknown`, **passing an extra dummy argument to any function completely disables `belay check`'s precondition enforcement** (e.g., `only_positive(-5, input)` passes `belay check` cleanly!).
  - In `checkGenericCall` (`check/check.go:1640`), passing extra arguments (`identity("a", "b")`) or too few arguments (`second(1)` to `fn second<T>(a: Int, b: T) -> T`) is not rejected at check time when `T` is unbounded; `identity("a", "b")` passes `belay check` and only crashes at runtime.
- **reproduction:**
  Fixtures: `.redteam/fixtures/g02d_generic_arity_bypass.belay`, `.redteam/fixtures/g02f_function_arity_bypass.belay`, `.redteam/fixtures/g02g_requires_taint_arity_bypass.belay`
  ```
  $ belay check .redteam/fixtures/g02g_requires_taint_arity_bypass.belay
  {"file":".redteam/fixtures/g02g_requires_taint_arity_bypass.belay","decls":2,"ok":true}

  $ belay check .redteam/fixtures/g02d_generic_arity_bypass.belay
  {"file":".redteam/fixtures/g02d_generic_arity_bypass.belay","decls":2,"ok":true}
  ```
- **severity:** critical
- **recommendation:** Enforce `len(x.Args) == len(sig.Params)` (and `len(x.Args) == len(fsig.Params)` for foreigns) in `checkCall`, `checkQualifiedCall`, and `checkGenericCall`, emitting `E_TYPE` on arity mismatch.

---

## 6. Broken `impl Ordered for T` declarations pass `belay check` and `belay proof` silently, allowing `belay proof` to prove `1 == 2`

- **level:** security
- **surface:** `check/project.go` (`Prove` lines 1158–1178, `implFn` lines 1225–1235), `check/proof.go` (`Prove` lines 119–177, `ProveImplLaws` line 639)
- **finding:** In M20, `Ordered` states three strict-order laws (`!less(a, a)`, transitivity, asymmetry) as compound `Contract.Claim` entries. `implFn` (`check/project.go:1234`) explicitly strips compound claims via `verbContracts(wm.Contracts)` with the comment: *"discharged per implementor by ProveImplLaws with the impl body inlined."* However, **`ProveImplLaws` is never called by `Project.Prove`, `check.Prove`, `runProof`, or `runCheck`** (it is only called in unit test `check/baseimpl_test.go`)! Consequently, any user type can declare an unsound `impl Ordered for FakeInt { fn less(a: FakeInt, b: FakeInt) -> Bool { 1 == 1 } }`, and `belay proof` reports `0 violated, 0 unknown` for the impl. Worse, because a generic function `<T: Ordered>` receives the three universally quantified `Ordered` axioms (`(forall ((ox U)) (not (less ox ox)))`) in `newContextPathMode` (`check/vc.go:2046`), a generic function with `requires less(a, a)` has contradictory assumptions (`less(a, a)` and `!less(a, a)`) and **proves `ensures smt.eq(1, 2)` as `PROVEN`**, even when instantiated with `FakeInt` where `less(a, a)` is `true` at runtime!
- **reproduction:**
  Fixtures: `.redteam/fixtures/g10b_broken_ordered_impl_passes_proof.belay`, `.redteam/fixtures/g10_unproven_ordered_impl_unsound.belay`
  ```
  $ belay check .redteam/fixtures/g10b_broken_ordered_impl_passes_proof.belay && belay proof .redteam/fixtures/g10b_broken_ordered_impl_passes_proof.belay
  {"file":".redteam/fixtures/g10b_broken_ordered_impl_passes_proof.belay","decls":3,"ok":true}
  proof: 0 proven, 0 unknown, 0 violated, 0 vacuous

  $ belay proof .redteam/fixtures/g10_unproven_ordered_impl_unsound.belay
  PROVEN    bad_generic ensures ensures smt.eq(1, 2)
  ```
- **severity:** critical
- **recommendation:** Wire `ProveImplLaws` into `Project.Prove` (and `check.Prove`) for all project `ImplDecl`s so that every `impl Ordered for T` must actually discharge the three `Ordered` laws during `belay proof`.

---

## 7. Goodharting `dispatch` partitions: subject type is not checked against the partition law's quantifier type, enabling VACUOUS laws to prove false theorems

- **level:** security
- **surface:** `check/dispatch.go` (`Partition`, `PartitionOf`, `checkDispatch`, lines 20–68, 172–257), `check/vc.go` (`expandStmts` lines 1748–1758), `check/proof.go` (`proveLaw` lines 295–325)
- **finding:** A partition law `law dummy_partition: for d: Dummy; is_positive(d) or is_negative(d)` quantifies over a type `Dummy`. However, `PartitionOf` (`check/dispatch.go:29`) discards `law.For[0].Type`, and `checkDispatch` (`check/dispatch.go:196`) resolves `subjectType` and explicitly ignores it (`_ = subjectType`)! This allows a function `fn forge_nonzero(n: Int)` to dispatch `n: Int` on `dummy_partition`. Because each case in `dispatch` pushes its condition (`is_positive(n)` / `is_negative(n)`) as a branch assumption and `expandStmts` (`check/vc.go:1757`) assumes there is no fallthrough path ("The partition is exhaustive, so there is no fallthrough proof path"), `belay proof` proves `ensures smt.ne(n, 0)` (and `belay check` statically proves `NonZero(v: n)` with no runtime field check!) across all branches. Meanwhile, because no function in the program takes a `Dummy` parameter, `dummy_partition` has no target functions and opaque verb calls, so `proveLaw` reports `VACUOUS` — which exits `0` (`belay proof` succeeds with 2 PROVEN, 0 UNKNOWN, 0 VIOLATED, 1 VACUOUS)!
- **reproduction:**
  Fixtures: `.redteam/fixtures/g09b_vacuous_partition_unsound_proof.belay`, `.redteam/fixtures/g09c_vacuous_partition_field_claim.belay`
  ```
  $ belay check .redteam/fixtures/g09c_vacuous_partition_field_claim.belay && belay proof .redteam/fixtures/g09c_vacuous_partition_field_claim.belay
  {"file":".redteam/fixtures/g09c_vacuous_partition_field_claim.belay","decls":4,"ok":true}
  PROVEN    forge_nonzero ensures ensures smt.ne(n, 0)
  PROVEN    forge_nonzero ensures ensures smt.ne(n, 0)
  VACUOUS   law dummy_partition: no function parameter matches `Dummy`
  proof: 2 proven, 0 unknown, 0 violated, 1 vacuous
  ```
- **severity:** critical
- **recommendation:** (1) Record `QuantifierType` on `Partition` and verify in `checkDispatch` that `subjectType` unifies with the partition law's quantified type (`E_DISPATCH` on mismatch). (2) In `proveLaw`, a partition law (or any law) should be proved as a translation-level law over its quantified variable whenever its predicates are Base condition verbs (`baseConditionTerm`), rather than only when `targets` is empty and `vc.Opaque == false`, and a `VACUOUS` partition law cited by a `dispatch` must be treated as `UNKNOWN` (exit 3), never a silent pass.

---

## 8. Unauthenticated `foreign trusted` self-declaration and unvalidated JSON seam deserialization bypass taint and type invariants

- **level:** security
- **surface:** `syntax/parse.go` (`parseForeign` lines 369–372), `check/taint.go` (`ForeignSig.ResultType` lines 275–280), `interp/foreign.go` (`unmarshalForeignValue` lines 418–455, `Call` lines 285–293)
- **finding:** Two seam vulnerabilities combine at the foreign boundary:
  1. **Self-granted `trusted` modifier:** The design spec ("The seam", session 29) states: *"`trusted` requires the foreign to be listed in the project's human-owned audited-foreigns settings (monotonicity: agents cannot grant trust)."* In the code, no audited-foreigns setting or gate exists: any `.belay` file can declare `foreign trusted go.fake_auth(cookie: Tainted<String>) -> String`, which `ResultType()` treats as clean (`f.Return`), laundering arbitrary taint with zero compiler diagnostics.
  2. **Unvalidated runtime return type & struct invariant bypass at the seam:** When `Harness.Call` decodes the foreign process's JSON stdout (`unmarshalForeignValue`), it never checks that the returned runtime `Value` matches the foreign's declared return type `decl.Return`! For example, `go.ping` declared as `-> Account` (where `type Account { balance: Int where balance >= 0 }`) can return a JSON boolean `true` or a JSON object `{"balance": -999}` (which decodes as `*RowValue` rather than `*RecordValue`, without running `Account`'s `balance >= 0` field-claim check). Furthermore, statically, `check/fieldclaim.go` (`addFieldInvariant`) trusts that any variable `a: Account` (including one returned by a foreign) satisfies `a.balance >= 0` and omits runtime guards on downstream constructions `Wallet(balance: a.balance)`.
- **reproduction:**
  Fixtures: `.redteam/fixtures/g11_self_granted_trusted_foreign.belay`, `.redteam/fixtures/g11c_foreign_struct_bypass.belay`, `.redteam/fixtures/g11d_foreign_struct_invariant_trusted.belay`
  ```
  $ belay check .redteam/fixtures/g11_self_granted_trusted_foreign.belay
  {"file":".redteam/fixtures/g11_self_granted_trusted_foreign.belay","decls":3,"ok":true}

  $ belay check .redteam/fixtures/g11c_foreign_struct_bypass.belay && belay run --foreign go.ping=/tmp/opencode/foreign-demo .redteam/fixtures/g11c_foreign_struct_bypass.belay
  {"file":".redteam/fixtures/g11c_foreign_struct_bypass.belay","decls":4,"ok":true}
  harness: foreign go.ping tier=trusted net=declared fs=scratch timeout=5s
  true
  ```
- **severity:** critical
- **recommendation:** (1) Gate `foreign trusted` declarations behind a project-level human-owned allowlist/manifest file; reject unlisted `trusted` modifiers during `belay check`. (2) In `Harness.Call`, validate the unmarshaled `Value` against `decl.Return` (converting JSON objects declared as a Belay `type` struct into `*RecordValue` and enforcing all field `where` claims at the seam boundary).

---

## 9. Soundness bugs in the M3/M15/M13 proof engine: duplicate map literal keys, Int64 overflow on the fast Int path, and BV64 bitblast sort-mismatch on unary `-` and call literal arguments

- **level:** security
- **surface:** `check/vc.go` (`mapLitTerm` lines 600–610, `bodyTerm` line 1100, `argTerm` line 2406, `lenFunction` line 493)
- **finding:** Four distinct translation flaws in `check/vc.go` affect proof soundness and bitblast reliability:
  1. **False `PROVEN` claims on duplicate-key map literals (`mapLitTerm`):** At runtime (`interp/collections.go:38`, `backend/runtime/runtime.c:2138`), a map literal with duplicate keys `["a": 1, "a": 2]` deduplicates keys (last-wins), yielding `m.len() == 1`. However, `vc.go:mapLitTerm` sets `t.lenSmt = c.lengthLiteral(len(x.Entries))` (`2`) without checking for duplicate keys! As a result, `belay proof` reports `PROVEN` for `ensures smt.eq(result, 2)` while `belay run` outputs `1`.
  2. **False `PROVEN` claims under `int64` wraparound on the fast `modeInt` path:** The runtime (`interp` and `C`) executes 64-bit two's-complement wrapping arithmetic (`INT64_MAX + 1 == INT64_MIN`), whereas `modeInt` models `Int` as unbounded mathematical integers $\mathbb{Z}$ and only retries over `(_ BitVec 64)` when a claim is `UNKNOWN` with a nonlinear/div skip. Thus `fn next_val(n: Int) -> Int ensures smt.gt(result, n) { n + 1 }` is marked `PROVEN` by `belay proof`, even though `next_val(9223372036854775807)` wraps to `-9223372036854775808` (`max < next` evaluates to `false` at runtime).
  3. **BV64 bitblast sort mismatch on unary `-` in bodies (`bodyTerm` line 1100) and integer literal call arguments (`argTerm` line 2406):** In `bodyTerm` (`check/vc.go:1100`), unary negation hardcodes `"(- " + inner.smt + ")"` instead of calling `c.negSMT(inner.smt)` (`(bvneg ...)`). Similarly, in `argTerm` (`check/vc.go:2406`), an integer literal call argument hardcodes `intTerm(x.Text)` (an SMT `Int` literal `4`) instead of calling `c.intLiteral(x.Text)` (`(_ bv4 64)`). Whenever the bitblast tier runs on a VC containing either construct, Z3 rejects the emitted SMT-LIB2 script with a sort mismatch error (`Sort mismatch at argument #1 for function (declare-fun - (Int) Int) supplied sort is (_ BitVec 64)` / `Sorts (_ BitVec 64) and Int are incompatible`), degrading decidable bitblast proofs and counterexamples to `UNKNOWN`.
  4. **Unconstrained sign on `len(U)` in `modeBV`:** `lenFunction` (`check/vc.go:493`) declares `(declare-fun len (U) (_ BitVec 64))` with no non-negativity axiom (`bvsge(len(x), 0)`), allowing Z3 in `modeBV` to assign negative 64-bit signed values (or `INT64_MAX`, which wraps on `+ 1`) to symbolic string/list lengths.
- **reproduction:**
  Fixtures: `.redteam/fixtures/g13_map_dup_key_false_len_proof.belay`, `.redteam/fixtures/g14_int_overflow_unsound_proof.belay`, `.redteam/fixtures/g08b_bitblast_neg_violated.belay`, `.redteam/fixtures/g08d_call_bitblast_int_lit_bug.belay`
  ```
  $ belay proof .redteam/fixtures/g13_map_dup_key_false_len_proof.belay && belay run .redteam/fixtures/g13_map_dup_key_false_len_proof.belay
  PROVEN    test_map_dup ensures ensures smt.eq(result, 2)
  proof: 1 proven, 0 unknown, 0 violated, 0 vacuous
  1

  $ belay proof .redteam/fixtures/g14_int_overflow_unsound_proof.belay && belay run .redteam/fixtures/g14_int_overflow_unsound_proof.belay
  PROVEN    next_val ensures ensures smt.gt(result, n)
  proof: 1 proven, 0 unknown, 0 violated, 0 vacuous
  false

  $ belay proof .redteam/fixtures/g08b_bitblast_neg_violated.belay
  [{"code":"E_UNKNOWN","line":1,"col":1,"message":"cannot decide claim: ensures smt.eq(result, 1)","hints":["... bitblast: z3 rejected the SMT-LIB2 input: (error \"line 3 column 49: Sort mismatch at argument #1 for function (declare-fun - (Int) Int) supplied sort is (_ BitVec 64)\") ..."]}]

  $ belay proof .redteam/fixtures/g08d_call_bitblast_int_lit_bug.belay
  [{"code":"E_UNKNOWN","line":11,"col":3,"message":"cannot decide claim: call callee_eq requires is_equal(y, 4)","hints":["... bitblast: z3 rejected the SMT-LIB2 input: (error \"line 6 column 29: Sorts (_ BitVec 64) and Int are incompatible\") ..."]}]
  ```
- **severity:** critical
- **recommendation:** (1) In `mapLitTerm`, only assign an exact literal `lenSmt` when all key expressions are distinct literals (otherwise leave `lenSmt` empty so `len` is uninterpreted). (2) In `bodyTerm` line 1100, replace `"(- " + inner.smt + ")"` with `c.negSMT(inner.smt)`; in `argTerm` line 2406, replace `intTerm(x.Text)` with `c.intLiteral(x.Text)`. (3) Document or guard the linear `modeInt` overflow boundary (or add 64-bit range preconditions / BV64 verification for arithmetic ordering claims).

---

## 10. Compound `requires !verb(...)` preconditions on callees are silently ignored at call sites by `belay check` and mis-translated as empty verbs by `belay proof`

- **level:** security
- **surface:** `check/vc.go` (`callVCsMode` lines 2298–2356), `cmd/belay/main.go` (`runCheck` lines 326–333)
- **finding:** M20 added compound Boolean contract claims starting with `!` (`Contract.Claim != nil`, e.g., `requires !is_less_than(a, b)`), and `newFnEnv` (`check/vc.go:1655`) separates them into `requiresClaims` and `ensuresClaims` for intra-function VCs. However, `callVCsMode` (`check/vc.go:2298`) iterates over `callee.Contracts` and unconditionally translates `req.Verb` (`c.translateVerb(req.Verb, lookup)`), completely ignoring `req.Claim`! When a callee declares `requires !is_less_than(a, b)`, `req.Verb` is the zero `VerbInstance{Name: ""}`, which `translateVerb` encodes as an uninterpreted 0-ary opaque predicate `x` (`vc.Opaque = true`). As a result:
  1. `belay check` (which runs `CallObligations` and only fails on `VerdictViolated`) **silently passes** when a caller violates the compound precondition (`callee_with_compound_req(1, 10)` where `1 < 10`).
  2. `belay proof` reports `E_UNKNOWN` on an empty claim `"cannot decide claim: call callee_with_compound_req requires "` instead of refuting the violated precondition with a counterexample.
- **reproduction:**
  Fixture: `.redteam/fixtures/g10c_compound_requires_dropped.belay`
  ```
  $ belay check .redteam/fixtures/g10c_compound_requires_dropped.belay && belay proof .redteam/fixtures/g10c_compound_requires_dropped.belay
  {"file":".redteam/fixtures/g10c_compound_requires_dropped.belay","decls":2,"ok":true}
  [{"code":"E_UNKNOWN","line":8,"col":3,"message":"cannot decide claim: call callee_with_compound_req requires ","hints":["claim uses opaque terms; a satisfiable model is not a counterexample; skipped result: return expression is opaque","the M3 fragment is conservative: untranslatable claims are never reported as proven","reduce the claim to integer comparisons or keep it as a documented obligation"]}]
  proof: 0 proven, 1 unknown, 0 violated, 0 vacuous
  ```
- **severity:** high
- **recommendation:** In `callVCsMode`, check `if req.Claim != nil` and translate `req.Claim` via `c.translateClaim(req.Claim, lookup)` (and render the substituted claim text with `syntax.RenderClaim`), matching `newContextPathMode`.

---

## 11. World capability narrowing is not enforced statically by `belay check --world` and is not enforced at all by the C backend (`belay build`)

- **level:** security
- **surface:** `check/worlds.go` (`checkWorld` lines 210–275), `check/check.go` (`checkCapabilityMethodCall` lines 1722–1765), `backend/emit.go` (`emit` lines 80–124), `backend/runtime/runtime.c` (`bel_dispatch` lines 2633–2699)
- **finding:** In M18b, a `world` profile narrows a capability head's declared interface set (for example, in `demo`, `DbCapability` provides only `DbRead`, not `DbWrite`; in a custom world `world readonly_fs { capability FsCapability: FsRead }`, `FsCapability` provides only `FsRead`). However:
  1. **No static world-narrowing check on method calls:** `checkCapabilityMethodCall` resolves methods against `c.auth.Method(head, method)` — the capability head's *global* declaration (`FsCapability: FsRead, FsWrite`, `DbCapability: DbRead, DbWrite`), ignoring the active `--world`'s narrowed interface set (`w.ProvidedSet(world, head)`). Thus `fn main(db: DbCapability) { db.delete(1) }` passes `belay check` (in world `demo`) and `fn try_write(fs: FsCapability) { fs.write(...) }` passes `belay check --world readonly_fs` with zero static errors!
  2. **No runtime world-narrowing enforcement in the C backend:** In the Go interpreter (`interp/gym.go:344`), `gymCap.allowed` enforces the world's narrowed method set at runtime (e.g. calling `(fs).write(...)` on `fs: FsRead` fails with `capability FsRead does not provide write in world demo`). In the C backend (`backend/emit.go:114` and `backend/runtime/runtime.c:2678`), `bel_cap(kind, label)` only passes `kind = "fs"` and `bel_dispatch` checks `bel_has_method("fs", "write")`, ignoring which interface (`FsRead` vs `FsWrite`) or world narrowing was bound! Thus a compiled C binary allows `fs: FsRead` (via `(fs).write(...)`) to execute `bel_call_fs(..., "write", ...)` and mutate the filesystem.
- **reproduction:**
  Fixtures: `.redteam/fixtures/g05b_world_method_static_leak.belay`, `.redteam/fixtures/g05c_world_fs_narrow_static.belay`, `.redteam/fixtures/g05e_fsread_paren_escalation.belay`
  ```
  $ belay check .redteam/fixtures/g05b_world_method_static_leak.belay
  {"file":".redteam/fixtures/g05b_world_method_static_leak.belay","decls":1,"ok":true}

  $ belay check --world readonly_fs .redteam/fixtures/g05c_world_fs_narrow_static.belay
  {"file":".redteam/fixtures/g05c_world_fs_narrow_static.belay","decls":2,"ok":true}
  ```
- **severity:** high
- **recommendation:** (1) Thread the active `WorldInfo` into `checkCapabilityMethodCall` (and `Satisfies` in `checkCapabilityArgs`) so calling a method or passing an interface excluded by the target world's narrowing of a capability head is rejected statically at check time (`E_WORLD` / `E_NO_CAP`). (2) Pass the allowed method mask/table into `bel_cap` in the C backend so `bel_dispatch` enforces narrowed interface method sets identically to the Go interpreter.

---

## 12. Base `Audit` interface is classified `read`, allowing `route GET` handlers to append forged entries to the audit log (`audit.record`)

- **level:** security
- **surface:** `syntax/base.go` (`BaseInterfaces` lines 124–131), `check/project.go` (`checkGetSafety` lines 650–683)
- **finding:** In `syntax/base.go:124`, the Base `Audit` interface is declared with `Read: true`, even though it includes the mutating method `fn record(event: Atom | String) -> AuditEntry` (which appends a new entry to the gym's audit log `c.g.audit = append(c.g.audit, entry)` and increments `audit.count()`). Because `AuthorityTable.ReadSafe` checks `info.Read`, a `route GET` handler can take `audit: AuditCapability` (or `audit: Audit`) and call `audit.record(.pwned_event)` while passing `checkGetSafety` without error. In addition, `checkCapabilityMethodCall` does not check argument types on `audit.record`, so a `Tainted<String>` user input can be passed directly into `audit.record(tainted_input)` from a GET route, polluting the security audit log with unvalidated attacker-controlled strings.
- **reproduction:**
  Fixture: `.redteam/fixtures/g15_get_route_audit_write.belay`
  ```
  $ belay check .redteam/fixtures/g15_get_route_audit_write.belay
  {"file":".redteam/fixtures/g15_get_route_audit_write.belay","decls":1,"ok":true}
  ```
- **severity:** medium
- **recommendation:** Split `Audit` into `interface AuditRead read { fn count() -> Int, fn entries() -> List<AuditEntry> }` and `interface AuditWrite extends AuditRead { fn record(event: Atom | String) -> AuditEntry }` (matching `DbRead`/`DbWrite` and `FsRead`/`FsWrite`), or remove `Read: true` from `Audit`.

---

## 13. Validated Defenses (Negative Results — Attacks Caught by the Compiler and Runtime)

- **level:** security
- **surface:** `check/taint.go` (`Flow`), `check/check.go` (`checkGenericCall`, `checkInterp`, `checkList`, `checkMap`, `checkComprehension`), `check/fieldclaim.go` (`satAdd`/`satMul`/`interval`), `interp/gym.go` (`scratchPath`)
- **finding:** Seven adversarial attack vectors were tested against the M20 compiler and runtime and **held cleanly**:
  1. **Generic type-parameter taint preservation (`.redteam/fixtures/g01_generic_taint_launder.belay`):** Passing `Tainted<String>` into `fn identity<T>(x: T) -> T` binds `T = Tainted<String>` via `matchTypeVars` and substitutes `Tainted<String>` into the return type, catching the return into `String` with `E_TAINT`.
  2. **Generic type-parameter mismatch across arguments (`.redteam/fixtures/g02_generic_tainted_pattern.belay`, `g02b_generic_arg_flow_bypass.belay`):** Attempting to unify `Tainted<T>` and `T` with two `Tainted<String>` arguments, or `List<Int>` and `String` across `fn first_elem<T>(xs: List<T>, fallback: T)`, is rejected by `matchTypeVars` / `c.unify` with `E_TYPE`.
  3. **Parameterized enum payload taint preservation (`.redteam/fixtures/g01b_enum_taint.belay`, `g03e_result_taint_flow.belay`):** Wrapping `Tainted<String>` in `Box<Tainted<String>>` or `Result<Tainted<String>, BadError>` and extracting the payload via `dispatch` preserves `Tainted<String>` on the bound payload variable `p`, triggering `E_TAINT`.
  4. **Collection and comprehension element-wise taint (`.redteam/fixtures/g03c_list_push_compound_recv.belay`, `g03f_list_taint_flow.belay`):** `List<Tainted<String>>` cannot flow into `List<String>` (`E_TAINT`), and `[x for x in xs]` over `List<Tainted<String>>` infers `List<Tainted<String>>`.
  5. **Static interval prover `int64` overflow saturation (`.redteam/fixtures/g06_field_claim_overflow_bypass.belay` .. `g06d_field_claim_overflow_bypass.belay`):** In `check/fieldclaim.go`, `posInf = math.MaxInt64 / 4` (~$2.3 \times 10^{18}$) and `satAdd`/`satMul` cap interval bounds at `posInf` well before `int64` wraparound ($9.22 \times 10^{18}$). Attempting to construct `Wallet(balance: total)` where `total` could wrap `int64` at runtime saturates the interval to `posInf` (or `negInf` on subtraction), causing the static prover to return `claimUnknown` and insert the runtime `FieldCheck` guard, which catches the wrapped negative value at runtime with `E_RUNTIME: field claim violated`.
  6. **Direct `FsRead` to `FsCapability`/`FsWrite` assignment (`.redteam/fixtures/g05d_fsread_to_fswrite_escalation.belay`, `g05h_fsread_to_fswrite_via_let.belay`):** Direct flow from `FsRead` (or `id(fs)`) into `FsCapability` or `FsWrite` is rejected by `checkFlowAt` with `E_TYPE`.
  7. **Gym virtual filesystem path traversal (`.redteam/fixtures/g12_gym_path_escape.belay`):** `fs.write("/../../../etc/passwd", ...)` is cleaned by `scratchPath` (`path.Clean("/" + raw)`) to `"/etc/passwd"` inside the in-memory `map[string]string` (`c.g.fs`), never touching the host OS filesystem.
- **reproduction:**
  Fixtures: `.redteam/fixtures/g01_generic_taint_launder.belay`, `.redteam/fixtures/g01b_enum_taint.belay`, `.redteam/fixtures/g06_field_claim_overflow_bypass.belay`, `.redteam/fixtures/g12_gym_path_escape.belay`
  ```
  $ belay check .redteam/fixtures/g01_generic_taint_launder.belay
  [{"code":"E_TAINT","line":6,"col":3,"message":"tainted value flows into validated position: got `Tainted<String>`, want `String`",...}]

  $ belay check .redteam/fixtures/g06_field_claim_overflow_bypass.belay && belay run .redteam/fixtures/g06_field_claim_overflow_bypass.belay
  {"file":".redteam/fixtures/g06_field_claim_overflow_bypass.belay","decls":3,"ok":true,"field_checks":[{"function":"overflow_claim","construction":"Wallet","field":"balance","claim":"balance >= 100","line":10,"col":21}]}
  {"code":"E_RUNTIME","line":10,"col":21,"message":"field claim violated: balance >= 100",...}
  ```
- **severity:** low
- **recommendation:** Keep these 7 negative-result fixtures in the regression suite to guard the defenses that held.

---

## Summary Count by Severity

| Severity | Count | Findings |
|---|---|---|
| **Critical** | 9 | #1 (Record update sibling-field invariant bypass), #2 (Runtime field-claim evaluator skips `!`, `/`, `%` + static `and` extraction bypass), #3 (Capability closure / GET-safety / `E_NO_CAP` / `E_WORLD` bypass via struct fields & `Unknown`), #4 (Taint laundering via `Unknown` fallback, compound receivers & capability args), #5 (Unchecked call-site arity on `fn` / generic `fn` / `foreign` bypasses `requires` & taint), #6 (Unverified `impl Ordered` passes `belay proof` and proves `1 == 2`), #7 (Goodharted `dispatch` partition subject-type mismatch + `VACUOUS` law proves false claims), #8 (Self-granted `foreign trusted` + unvalidated JSON seam return types & struct invariants), #9 (M3/M15/M13 proof engine bugs: duplicate map keys false proof, `modeInt` overflow false proof, BV64 unary `-` & literal arg sort mismatch) |
| **High** | 2 | #10 (Compound `requires !verb(...)` ignored by `belay check` and mis-encoded at call sites), #11 (World capability narrowing unenforced statically by `belay check --world` and unenforced at runtime in C backend) |
| **Medium** | 1 | #12 (Base `Audit` interface marked `read`, allowing `route GET` to mutate audit log via `audit.record`) |
| **Low (Validated Defenses)** | 1 | #13 (7 negative results where defenses held: generic taint inference, enum payload taint, collection taint, interval prover saturation before `int64` wrap, direct interface widening rejection, gym VFS path containment) |
| **Total** | **13** | 12 positive vulnerabilities (9 critical, 2 high, 1 medium) + 1 consolidated negative-result section (7 validated defenses) |
