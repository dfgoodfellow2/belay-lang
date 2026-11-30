# Belay repository exploration — `b6bae57`

**Date:** 2026-11-28  
**Target:** `~/Projects/Personal/belay` at `b6bae5733e8ecd7fa6d5b2c272cb3a84790ee334` (`main...origin/main`)  
**Method:** Read README/grammar/CLI/source, inspected architecture and tests, ran build/test/vet/race/gofmt/corpus/proof, and reproduced selected audit claims against current source. No tracked files were modified; this report was written at user request and was **not committed**.

## Bottom line

Belay is a substantial **security-first, agent-first language implementation** in Go: hand-rolled parser, bidirectional checker, SMT proof gate (Z3), tree-walking interpreter, deterministic scheduler, sandboxed foreign harness, C backend, and an audited auth core. The project has strong engineering discipline — explicit `PROVEN / VIOLATED / UNKNOWN`, a soundness-retraction ledger, structured diagnostics, and a pinned red-team corpus.

Current evidence supports treating it as a **research prototype, not a production backend platform**. The green suite is real, but several important soundness/contract defects remain reproducible, including a `build` gate bypass and request-scope escape.

## Repository at a glance

| Item | Value |
|---|---|
| HEAD | `b6bae57` M39 batch 2 (`.belay-policy` / governed grants) |
| Tracked files | 541 |
| Go LOC | ~62,903 (`git ls-files '*.go' | xargs wc -l`) |
| Top-level Go tests | ~765 (`func Test...`) |
| Red-team corpus | 68/68 pass (`go run ./cmd/belay test`) |
| Module | `github.com/belay-lang/belay`, Go 1.27.4 |
| Dependencies | `golang.org/x/crypto`, `golang.org/x/sys` |
| Working tree before this report | clean tracked tree; 5 untracked `.redteam/` artifacts already present |

## Architecture

| Area | Responsibility |
|---|---|
| `syntax/` | Lexer, recursive-descent parser, AST, operator table, body grammar |
| `fmt/` | Canonical formatter (round-trip/fixed-point oriented) |
| `errors/` | Structured JSON diagnostics, stable IDs, did-you-mean hints |
| `check/` | Project loading, bidirectional type checking, capabilities/worlds/modules, taint, identity/scope rules, contracts, VC generation |
| `check/z3.go` | Z3 subprocess SMT-LIB2 solver; BV64 bitblast retry for selected UNKNOWNs |
| `interp/` | Tree-walking evaluator, gym, seeded scheduler/channels, identity core, real-fs confinement, foreign sandbox shim dispatch |
| `backend/` | Belay-to-C lowering, embedded C runtime, differential parity target |
| `authcore/` + `cmd/auth-core/` | Argon2id, HMAC sessions/CSRF/revocation, optional OIDC; audited foreign boundary |
| `cmd/belay/` | CLI: `fmt`, `parse`, `check`, `proof`, `run`, `test`, `build`, `migrate` |
| `migrate/` | Raw-text legacy `if/else` rewrite |
| `testdata/`, `.redteam/` | Fixtures, differential cases, attacker corpus/expect sidecars, review artifacts |

Execution pipeline:

```text
source -> parse/fmt/check -> gateProject (check/run/test) -> interp or backend
                           \-> proof VCs -> Z3 (PROVEN / VIOLATED / UNKNOWN)
```

Notable implemented surface: modules/visibility, generics, records/enums, collections, `Result`, interpolation/multiline strings, capability interfaces/worlds, scoped identity + CSRF-by-type, taint tracking, typed channels, deterministic simulated concurrency, and `.belay-policy`/`.belay-audit` human-owned trust artifacts.

## Validation performed

Passed:

```sh
go test -count=1 ./...
go test -race ./...
go vet ./...
go build ./...
gofmt -l .                      # no output
go run ./cmd/belay test         # 68 pass, 0 fail, 0 sampled, 0 unproven, 0 unsampleable
go run ./cmd/belay proof testdata/proof_law_len_concat.belay  # PROVEN
```

Environment notes: `go1.27.4 linux/amd64`; `z3` present at `~/.local/bin/z3`.

## Reproduced findings

### 1. `build` bypasses the shared project gate (confirmed)

`cmd/belay/build.go:79` uses `check.CheckWithOptions` directly, while `check/run/test` use `gateProject` (`cmd/belay/gate.go`). The build file comment claims the check pipeline is identical to `run`.

Repro with existing fixture:

```sh
go run ./cmd/belay check testdata/redteam/w3_call_requires.belay
# E_COUNTEREXAMPLE, exit 2

go run ./cmd/belay build testdata/redteam/w3_call_requires.belay -o /dev/null
# exit 0
```

Impact: a program rejected by check/run can still be compiled.

### 2. `DbScope` escapes through `spawn` (confirmed)

R6 states scopes are request-scoped and must not escape through record fields, channels, spawn, etc. Scope return/widening are checked, but ordinary flow checking accepts identical scope types.

Minimal repro:

```belay
role Student
scope Student(id: Int) for Student

fn worker(s: DbScope<Student>) -> Int { s.count() }

fn main(p: Principal<Student>, db: DbRead, spawner: SpawnCapability) -> TaskStatus {
  let s = db.scoped(p)
  let t: task = spawner.spawn("worker", s)
  spawner.poll(t)
}
```

Observed:

```text
check: ok
run:   TaskStatus.ok
```

Relevant paths: `check/scope.go` (return/widen checks only), `check/check.go` spawn arg flow path, `interp/sched.go` stores task args without scope-escape guard. Record/channel payload escapes were not executed here but follow the same missing contextual restriction.

### 3. Ordinary functions can mint `Validated<T>` via `Unknown` (confirmed)

An unresolved capitalized call is typed as `Unknown` (`check/check.go:1991-1994`), and `Unknown` flows into any expected type (`check/taint.go:142-145`). This allows a normal function to claim validation without a real validator.

Minimal repro:

```belay
type Sql { text: String }
fn fake_sanitize(raw: Tainted<String>) -> Validated<Sql> { TotallyFake.parse(raw) }
fn sink(q: Validated<Sql>) -> Int { 1 }
fn main(input: Tainted<String>) -> Int { sink(fake_sanitize(input)) }
```

Observed: `belay check` returned `ok: true`.

Impact: the static taint-to-validation story can be bypassed by opaque unresolved calls; this weakens the injection-safety claim.

### 4. Declared scope key type is not enforced by checker (confirmed)

`scope Student(code: String)` declares a String key, but `checkScopeKey` checks the argument against `Unknown` (`check/scope.go:564-569`); runtime dispatch requires `Int` (`interp/scope.go:111`).

Repro:

```belay
role Student
scope Student(code: String) for Student
fn f(p: Principal<Student>, db: DbRead) -> Int {
  let s = db.scoped(p)
  let _ = s.row("abc")
  0
}
```

Observed:

```text
check: ok: true
run:   E_RUNTIME — argument 1 to `DbScope.row` must be Int, got String
```

### 5. `migrate` changes no-`else` statement semantics (confirmed)

Legacy statement-position `if` without `else` is a no-op when false. `migrate` emits `when` with no `else` (`migrate/migrate.go:339-368`), and runtime `when` without `else` is `E_RUNTIME "when fell through"` (`interp/interp.go` evalWhen).

Repro:

```belay
fn main() -> Int {
  if 1 < 0 { 1 }
  7
}
```

Migrated form runs as:

```text
E_RUNTIME — when fell through — add an else branch
```

Expected legacy behavior would be returning `7`.

## Source-confirmed / not fully reproduced

These were inspected in code; I did not create external files or craft all fixtures needed for end-to-end repro:

- **Policy/audit root-boundary escape:** when `srcDir == repoRoot`, resolver marks root grant as refused sibling and walks upward from parent, potentially accepting a grant outside the repo (`check/policy.go:206-236`, `check/audit.go:214-247`).
- **Impl-local requires discharge gap:** impl bodies assume union of interface+impl requires (`check/interfaces.go:906-915`), but call-site method obligation resolution reads interface closure contracts only (`check/vc.go:1819-1840`).
- **RequiresDischargeFor declaration-order dependence:** returns first matching impl summary (`check/project.go:1576-1585`), not OR across matching impls.
- **Z3 trust/supply chain:** solver is located on `PATH` with no version/hash pin recorded in verdict evidence (`check/z3.go`).
- **Foreign sandbox limits:** Landlock/openat2 confinement exists with honest degraded fallback; per-endpoint network grants remain coarse/coarsened by design in places.

## Gaps and maintenance risks

- **Not deployable as a web backend yet:** routes not runnable entry points; no real HTTP/SQL vertical slice.
- **C backend limited:** refuses foreigns, identity, channels/tasks, and real-fs worlds; C runtime is short-lived/malloc-never-free by design.
- **Foreign performance model:** one process per foreign call; strong isolation, costly for production.
- **Human trust boundary partly conventional:** `.belay-policy`/`.belay-audit` are above-source by convention; repo write access can still alter them. Repo grants are TEST-ONLY.
- **No checked-in CI workflow, license, CONTRIBUTING, fuzz tests, or benchmarks.**
- **Large checker files:** `check/check.go` (~2996 lines), `check/vc.go` (~2840 lines).
- **Documentation drift:** README calls itself M32 in header but contains M39 status; GRAMMAR labels M28b; README says "no third-party dependencies" and old corpus count (46) while actual corpus is 68; some limitation text lags landed features.

## Suggested next steps (priority order)

1. **Close confirmed soundness/gate defects first:** build gate parity, DbScope escape positions, `Validated<T>` minting through `Unknown`, scope-key type enforcement, migrate no-else semantics, impl-requires discharge/call-site parity, and RequiresDischargeFor order-independence. Pin each with adversarial regressions.
2. **Add CI with agreement gates:** require `check/run/test/build` agreement, `go test`, `go vet`, `gofmt`, and corpus; add fuzz/property tests for parser, VC translator, sandbox, and feature composition.
3. **Build one narrow deployable vertical slice:** authenticated HTTP endpoint, parameterized SQL, scoped reads, CSRF-protected writes, audit events, deployable artifact.
4. **Make trust boundaries enforceable and reproducible:** pin solver identity, strengthen human-owned policy/audit provenance, and separate TEST-ONLY grants from production policy resolution.
5. **Reduce doc drift:** generate status/grammar/capability surfaces from machine-readable sources; keep README as a short pointer to generated status.