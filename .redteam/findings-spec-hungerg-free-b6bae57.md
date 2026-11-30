# Belay spec/implementation review — b6bae57

**Level:** spec  
**Target verified:** `.git/refs/heads/main` = `b6bae5733e8ecd7fa6d5b2c272cb3a84790ee334`.

**Execution limitation:** the sandbox rejected `./belay --version` with `permission.rejected: Permission denied: shell`; therefore no CLI fixture was executed and no target/vault file was edited. Reproductions below are minimal Belay inputs plus exact code paths (and existing tests where relevant). CLI outcomes described as “would” are static traces, not claimed command output.

## 1. `DbScope` escapes through records, channels, and spawn despite R6

- **level:** spec
- **surface:** `docs/GRAMMAR.md:3052-3060`; `check/scope.go:831-876`; `check/check.go:2397-2399,2618-2626`; `interp/value.go:173-184`; `interp/sched.go:253-289`
- **finding:** R6 explicitly says a scope is “not a return type, record field, channel payload, spawn argument, or stored closure.” The checker only rejects return types and mismatched scope flows. Same-typed `DbScope` values pass `checkScopeWiden`, so construction into a `DbScope` field, `chan<DbScope<S>>` send, and `spawn("worker", scope)` all pass. The runtime represents a scope as an ordinary copyable `ScopeValue` and spawn stores argument values without a scope guard. This defeats the documented request-lifetime boundary and S3.
- **reproduction:** fixture (expected `belay check`: clean; `belay run`: exits 0 with the scope delivered to the task):

  ```belay
  role Student
  scope Student(id: Int) for Student

  fn worker(s: DbScope<Student>) -> Int {
    s.count()
  }

  fn main(p: Principal<Student>, db: DbRead, spawner: SpawnCapability) -> TaskStatus {
    let s = db.scoped(p)
    let t: task = spawner.spawn("worker", s)
    spawner.poll(t)
  }
  ```

  Static path: `checkSpawnCall` calls `checkFlowAt`; `checkScopeWiden` accepts identical scope text; `spawnTask` passes the `ScopeValue` into `newTask`. `check/scope_test.go` covers return/widening but has no record/channel/spawn escape tests.
- **severity:** critical
- **recommendation:** add one contextual `DbScope` escape predicate and invoke it for struct fields, collection/channel element types, record construction/update, and spawn arguments; retain same-scope ordinary fn parameters. Add runtime refusal as defense in depth and one regression per R6 escape position.

## 2. Migration turns a legal no-`else` `if` skip into a runtime crash

- **level:** spec
- **surface:** `migrate/migrate.go:303-369`; `docs/GRAMMAR.md:265-269,327-338`; `interp/interp.go:415-467`
- **finding:** Legacy statement-position `if` may omit `else` and a false condition means “do nothing” (`evalIf` returns Unit). M9a `when` without `else` instead fails at runtime. The migrator preserves the missing `else`, so an automatic migration changes control-flow semantics and can turn a working program into `E_RUNTIME "when fell through"`.
- **reproduction:** fixture:

  ```belay
  fn main() -> Int {
    if 1 < 0 { 1 }
    7
  }
  ```

  `rewriteIf` reaches line 368 and emits `when is_less_than(1, 0) { 1 }` with no else. The migrated body checks as a statement followed by final `7`, but `evalWhen` lines 459-465 errors on the false condition; the legacy path returns Unit and then returns `7`. Every migration test in `migrate/migrate_test.go` uses an `else`, so this is unpinned.
- **severity:** high
- **recommendation:** when migrating a statement-position no-else `if`, emit an explicit empty `else {}` (or a reviewed Unit branch). Keep expression-position no-else as a parse error. Add a legacy-vs-migrated runtime equivalence test.

## 3. `.belay-policy` ownership is convention-only; an agent-created ancestor policy is accepted

- **level:** spec
- **surface:** Obsidian manifest `:64`; design note `:1551`; `check/policy.go:12-17,164-176,193-236`; `cmd/belay/policy_test.go:109-120`
- **finding:** The manifest says an agent-created policy is refused, but the implementation only refuses a policy in the source file’s own directory. Any `.belay-policy` in an accepted ancestor is loaded based on path and contents; there is no ownership, signature, permission, or human-approval check. The code itself calls ownership “by convention.” An agent with repo-root write access can create `/repo/.belay-policy`, authorize all five governed flags, and satisfy M39 without human action.
- **reproduction:** place source at `/repo/src/app.belay` and write `/repo/.belay-policy` containing `grant --fs-real`, `grant --foreign-env`, etc. `ResolvePolicy` walks to the git root, `LoadPolicy` reads it, and `GrantsFlag` returns true. `TestPolicyHumanOwnedAncestorWorks` creates the policy with ordinary `os.WriteFile` and treats location alone as sufficient.
- **severity:** high
- **recommendation:** bind the policy to a genuinely human-controlled trust root outside agent-writable paths (for example a signed/tracked grant artifact), or explicitly downgrade the claim to “location-restricted convention” and record the residual. A same-user ownership/mode bit alone is not a strong agent boundary.

## 4. Declared scope key types are collected but never enforced

- **level:** spec
- **surface:** `check/scope.go:24-33,559-569`; `interp/scope.go:107-119`; `check/scope_test.go`
- **finding:** `scope NAME(key: Type)` records `ScopeInfo.Key`, and its comment says scoped verbs take “exactly this key,” but `checkScopeKey` checks every key against `Unknown`. The runtime accepts only `int64`. A scope declared with a String key therefore checks clean with `s.row("...")` and crashes at runtime. The in-code comment acknowledges only a well-formedness check; the language docs do not disclose this limitation.
- **reproduction:** fixture (expected check clean; run reaches `argInt` and returns `E_RUNTIME`):

  ```belay
  role Student
  scope Student(code: String) for Student

  fn f(p: Principal<Student>, db: DbRead) -> Int {
    let s = db.scoped(p)
    let _ = s.row("abc")
    0
  }
  ```

  `checkDbScopedMethod` returns `DbScope<Student>` but discards the key type; `checkScopeMethod` calls `checkScopeKey`; `dispatchScope` calls `argInt`. No test uses a non-Int scope key.
- **severity:** high
- **recommendation:** thread the resolved `ScopeInfo.Key` into scope-method checking (including one-shot verbs), or restrict scope keys to Int at declaration time. Add a String-key negative test and a runtime/checker parity test.

## 5. The “normative” top-level grammar is stale relative to the parser

- **level:** spec
- **surface:** `docs/GRAMMAR.md:1-3,60-94,145-157,205-212`; `syntax/parse.go:94-106,359-371,590-600,664-675,950-957`; `syntax/tok.go:133-134`
- **finding:** The document still labels itself the M28b surface and calls lines 60-94 the normative one-page production set, but that set omits landed syntax: `role`, optional `scope ... for ROLE`, `public`/`public_write`, `binds_identity` on interfaces/capabilities, and the sealed/new Base types. Its reserved-word list omits `true`/`false`, although the lexer reserves them and the body grammar later calls them reserved. Later milestone sections describe the features, so a reader gets two incompatible specs.
- **reproduction:** side-by-side locations: `Decl` at GRAMMAR 66-67 has no `RoleDecl`, while `parseFile` handles top-level `role` at parse.go 94-106; `ScopeDecl` at GRAMMAR 76 ends after `")"`, while parse.go 590-600 accepts `for ROLE`; GRAMMAR 205-212 omits `true`/`false`, while tok.go 133-134 maps both to keywords.
- **severity:** medium
- **recommendation:** regenerate the compact production set from the parser/AST (or mark it explicitly historical), update the status line, and add grammar-conformance tests for every contextual modifier and reserved atom.

## 6. Migration mis-types dotted fields because its sort scan ignores struct bodies

- **level:** spec
- **surface:** `migrate/migrate.go:559-631`; `check/valuecall.go:41-62`; `docs/GRAMMAR.md:1728-1748`; `migrate/migrate_test.go:284-327,516-542`
- **finding:** The migrator’s “modern files” claim says dotted operands are handled and output round-trips through `belay check`. Its sort heuristic scans declaration-level tokens only; struct bodies are opaque `TokBody`s, so field types are absent and dotted operands default to Int. A valid String/String field comparison is migrated to the Int-only `is_less_than`, then rejected by the checker. Existing tests cover direct String parameters and an opaque `Row`, not declared String fields.
- **reproduction:** fixture:

  ```belay
  type R {
    balance: String
    limit: String
  }

  fn f(r: R) -> Int {
    if r.balance < r.limit { 1 } else { 0 }
  }
  ```

  `operandType` returns Int for both paths; `intComparison` is true; output cites `is_less_than(r.balance, r.limit)`. `checkBaseConditionValueCall` requires Int and reports `E_TYPE` for each String field.
- **severity:** medium
- **recommendation:** parse struct fields into the migration sort table or conservatively emit a REVIEW stub whenever a dotted operand’s sort is unknown. Add a declared-record String-field migration test that must check clean.

## 7. Applied unknown `Capability` schemes pass check but are rejected at runtime

- **level:** spec
- **surface:** `check/typename.go:107-179`; `check/interfaces.go:275-293`; `check/worlds.go:249-277`; `interp/gym.go:310-336`; `README.md:211-212`
- **finding:** M24 intentionally permits applied unknown heads as opaque schemes, and M26’s regression tests cover only unapplied names. An applied unknown head containing `Capability` therefore bypasses `E_UNKNOWN_TYPE`; the authority table still treats it as authority, and world checking skips it as “legacy.” The runtime, however, refuses undeclared heads. The result is a check-green/run-red contract, not a coherent opaque type and not the documented closed capability boundary.
- **reproduction:** fixture:

  ```belay
  fn main(x: FileCapability<String>) -> Int {
    let _ = x.read("/x")
    0
  }
  ```

  `checkTypeName` takes the applied-opaque return at typename.go 172-175; `IsAuthority` accepts the `Capability` substring; `checkWorld` continues at worlds.go 272-277. `Gym.Bindable`/`kindFor` then refuses the undeclared head and `RunEntry` returns `E_RUNTIME`. `TestWave2UndeclaredCapabilityClosed` and `TestWorldMissingDeclaredCapability` use only bare `FileCapability`/`AuthCapability`.
- **severity:** medium
- **recommendation:** decide the rule explicitly: reject every unknown head containing `Capability` before the opaque-scheme exemption, or stop classifying it as authority. Add applied-form check/run/build agreement tests.

## 8. Invalid Argon policy is loud only at `run`, not at `check`/`proof`

- **level:** spec
- **surface:** `check/policy.go:68-74,130-143`; `cmd/belay/main.go:350-359,545-554`; `cmd/belay/run.go:156-168`; `docs/GRAMMAR.md:3336-3344`; `cmd/belay/policy_test.go:154-167`
- **finding:** Policy parsing records invalid and duplicate `argon_max_mib`, but only `runRun` prints those records. `runCheck` and `runProof` merely check governed flags and never inspect `InvalidArgon` or `DuplicateArgon`. This contradicts the unqualified “reported loudly” contract and the M39 statement that policy is enforced at all three doors.
- **reproduction:** policy `argon_max_mib 16` plus a claim-free source: `runRun` emits the “invalid … using the 128 MiB default” stderr line; `runCheck`/`runProof` return clean with no policy warning. The only invalid-policy CLI test invokes `run`.
- **severity:** low
- **recommendation:** centralize policy validation/reporting and call it from check/proof/run; add static-door tests for invalid and duplicate Argon entries.

## Validated defenses and intentional limits

- `builtins/builtins.go:62-98` matches the String/Int/List/Map method names, arities, parameter types, and returns documented in GRAMMAR’s M10/M15/M17b tables; no builtin-table drift found.
- The absent `scan` command, cross-file runtime execution, C support for channels/tasks/foreigns/auth, `?`/unwrap, and opaque contract vocabulary are explicitly documented deferrals, not defects.
- The source-directory policy refusal is explicitly tested (`cmd/belay/policy_test.go:80-107`), including the repo-root-source case; it is a documented location rule, though a real root-source project cannot use a root policy without relocating source.

## Summary

- **critical:** 1
- **high:** 3
- **medium:** 3
- **low:** 1
- **total:** 8
