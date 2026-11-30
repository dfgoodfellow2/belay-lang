# Belay repository and Obsidian-spec audit — `b6bae57`

**Date:** 2026-11-27  
**Target:** `~/Projects/Personal/belay` at `b6bae5733e8ecd7fa6d5b2c272cb3a84790ee334`  
**Vault:** `~/vault-redacted/Brain`  
**Method:** repository tests, static source inspection, current-source CLI reproductions, Obsidian CLI reads/searches, and cross-checking against current-pin wave-5 material.

## Executive summary

Belay has an unusually coherent security-first language core, and its existing automated suite is green. However, the suite currently misses several confirmed soundness and trust-boundary defects. The most serious are paths where the checker accepts code that the language's own rules say must be impossible.

The highest-priority fixes are:

1. Prevent `DbScope` from escaping through records, channels, and spawn.
2. Bound policy/audit resolution to the repository, including root-level source files.
3. Prevent ordinary functions from minting `Validated<T>` through `Unknown`.
4. Route `belay build` through the shared project gate.
5. Make impl-contract discharge complete and declaration-order independent.

## Validation baseline

All of the following passed:

- `go test -count=1 ./...`
- `go test -race ./...`
- `go vet ./...`
- `gofmt -l .` — no output
- `go build ./...`
- `go run ./cmd/belay test` — 68/68 corpus records passed
- `go test -cover ./...`

Coverage highlights:

| Package | Coverage |
|---|---:|
| `authcore` | 66.3% |
| `backend` | 72.6% |
| `check` | 76.8% |
| `cmd/belay` | 75.8% |
| `interp` | 69.3% |
| `syntax` | 72.2% |

No fuzz or benchmark tests were found. No CI workflow is checked in.

---

## Confirmed correctness and soundness defects

### C1 — Critical: `DbScope` escapes its request lifetime

R6 says a `DbScope` cannot be returned, stored in a record, sent through a channel, or passed to `spawn`. The checker only rejects returns and widening. Same-typed scopes pass ordinary flow checking, and the runtime copies and executes them without another guard.

**Current-source reproduction:**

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

Observed:

```text
check: ok
run:   TaskStatus.ok
```

**Evidence:**

- `check/scope.go:865-876` checks only return types.
- `check/check.go:2397-2399` checks channel sends as ordinary flow.
- `check/check.go:2618-2625` checks spawn arguments as ordinary flow.
- `interp/sched.go:253-289` stores and executes the scope without a scope-escape guard.

**Impact:** request-scoped authority can outlive its request, directly defeating R6/S3.

**Fix:** add one contextual scope-escape predicate and invoke it for record fields, record construction/update, collection/channel element types, and spawn arguments. Retain legal same-scope ordinary function parameters. Add runtime refusal as defense in depth and one regression per forbidden position.

---

### H1 — High: root-level sources can escape the policy/audit repository boundary

When `srcDir == repoRoot`, the resolver marks the root policy as a refused "sibling," starts walking at the parent, and never reaches its `dir == repoRoot` stop condition. It can therefore ignore the repository's own grant and honor a grant outside the repository.

**Evidence:**

- `check/policy.go:206-230`
- `check/audit.go:214-247`

**Impact:** all five governed flags and trusted-foreign authorization can be selected from an out-of-repository file for root-level sources.

**Fix:** treat `srcDir == repoRoot` as the canonical root case. Never walk above the nearest `.git` root. Add policy and audit tests for sources located directly at the repository root.

---

### H2 — High: `Validated<T>` can be minted through `Unknown`

A normal function can declare a `Validated<T>` return and return an unresolved capitalized call. The call becomes `Unknown`, and `Unknown` flows into every type.

**Current-source reproduction:**

```belay
type Sql { text: String }

fn fake_sanitize(raw: Tainted<String>) -> Validated<Sql> {
  TotallyFake.parse(raw)
}

fn sink(q: Validated<Sql>) -> Int {
  1
}

fn main(input: Tainted<String>) -> Int {
  sink(fake_sanitize(input))
}
```

Observed: `check` returns `ok: true`.

The flagship sanitizer uses the same shape with `Sql.parse(raw)`.

**Evidence:**

- `check/check.go:1991-1994` returns `Unknown` for unresolved type-namespace calls.
- `check/taint.go:142-145` accepts `Unknown` into any position.
- `testdata/taint/sanitized.belay:11-13`

**Impact:** tainted input can become validated without proving validation, weakening Belay's central injection-safety claim.

**Fix:** ordinary functions must not mint `Validated<T>` through `Unknown`. Require a checked validator with a proof-bearing contract or an audited foreign. Longer term, make validation sink-specific (`Validated<Sql>`, `Validated<Html>`, etc.).

---

### H3 — High: `belay build` bypasses the shared project gate

`check` and `run` reject `testdata/redteam/w3_call_requires.belay` with `E_COUNTEREXAMPLE`, but `build` succeeds.

**Reproduction:**

```sh
go run ./cmd/belay check testdata/redteam/w3_call_requires.belay
# exit 2, E_COUNTEREXAMPLE

go run ./cmd/belay run testdata/redteam/w3_call_requires.belay
# exit 2, E_COUNTEREXAMPLE

go run ./cmd/belay build testdata/redteam/w3_call_requires.belay -o /dev/null
# exit 0
```

**Evidence:**

- `cmd/belay/build.go:79-83` calls standalone `check.CheckWithOptions`.
- `cmd/belay/gate.go:25-68` defines the shared gate used by check/run/test.
- `cmd/belay/build.go:17-19` incorrectly claims build's check pipeline is identical to run.

**Fix:** run `gateProject` before lowering, then apply backend-specific eligibility refusals. Extend the three-doors agreement test to include build.

---

### H4 — High: impl-local `requires` can discharge guards that callers never establish

An impl body assumes the union of interface and impl-local `requires`. That can suppress a field-claim runtime guard. Call-site obligation resolution, however, reads only interface contracts.

Confirmed current fixtures:

- `w5-2/impl_stronger_requires.belay` — checks clean.
- `w5-2/impl_only_requires.belay` — checks clean.

**Evidence:**

- Union includes impl contracts: `check/interfaces.go:906-915`
- Discharge occurs: `check/construct.go:295-314`
- Call-site resolver uses interface only: `check/vc.go:1819-1840`

**Fix:** include impl-local contracts in call-site obligations, or reject an impl that strengthens the interface precondition.

---

### H5 — High: M34 enforcement depends on impl declaration order

`RequiresDischargeFor` returns the first matching impl summary. If the first impl does not discharge a guard, a later impl that does is ignored.

Confirmed:

- `w5-4/multiple_impl_discharge.belay` — accepted.
- `w5-4/multiple_impl_discharge_reordered.belay` — rejected with `E_UNKNOWN`.

**Evidence:** `check/project.go:1576-1585`.

**Fix:** return the logical OR across every matching impl. Add order-permutation tests.

---

### H6 — High: declared scope key types are not enforced

A scope may declare a String key, and `s.row("abc")` checks clean. At runtime the interpreter accepts only `int64` and fails with `E_RUNTIME`.

**Current-source reproduction:**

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
check: ok
run:   E_RUNTIME — argument 1 to DbScope.row must be Int, got String
```

**Evidence:**

- `check/scope.go:564-569` checks the key against `Unknown`.
- `interp/scope.go:111` calls `argInt`.

**Fix:** thread `ScopeInfo.Key` into scoped-method checking, including one-shot verbs, or restrict scope keys to `Int` at declaration time.

---

### H7 — High: migration changes no-`else` control-flow semantics

A legacy statement-position `if` without `else` means "do nothing when false." The migrator emits `when` without `else`, which fails at runtime.

**Current-source reproduction:**

```belay
fn main() -> Int {
  if 1 < 0 { 1 }
  7
}
```

Migration emits a no-else `when`; executing that form returns `E_RUNTIME "when fell through"` instead of continuing to `7`.

**Fix:** emit `else {}` for statement-position no-else `if`. Keep expression-position no-else as a parse error. Add legacy-versus-migrated execution equivalence tests.

---

## Additional confirmed divergences

### M1 — Applied unknown capabilities split check/run behavior

`FileCapability<String>` checks clean but cannot be bound at runtime.

```text
check: ok
run:   E_RUNTIME — parameter x has type FileCapability<String>
```

The applied-opaque type exemption bypasses the M26 undeclared-capability closure. Decide explicitly whether every unknown head containing `Capability` is rejected, or stop classifying it as authority.

### M2 — Migration mis-types declared record fields

The migrator's sort scan treats struct bodies as opaque, so String field comparisons default to Int. A valid String/String field comparison migrates to `is_less_than`, then fails `E_TYPE`.

**Fix:** parse struct fields into the migration sort table or emit a conservative REVIEW stub for unknown dotted sorts.

### M3 — Proof verdicts trust ambient `z3`

`check/z3.go:89-96` selects the first `z3` on `PATH`. No solver version, path, or hash is pinned or recorded in proof output.

**Risk:** a substituted solver can forge `unsat`/PROVEN verdicts.

**Fix:** add an explicit solver path plus version/hash pinning, record solver identity in proof evidence, and ultimately verify proof certificates through the planned kernel path.

### M4 — Binary pinning is optional

`binary_sha256` is enforced only when present (`interp/foreign.go:283-291`). S2 says trust binds the executing artifact, but declaration-only trusted grants remain legal.

**Fix:** require a binary hash for trusted production grants; isolate test-only declaration-only grants from normal policy resolution.

### M5 — Network bounds coarsen to full network access

Any declared `net.to(...)` bound grants the whole network (`interp/foreign.go:152-155`). The signature looks endpoint-scoped while enforcement is not.

**Fix:** fail closed for sandboxed endpoint bounds until a per-foreign egress proxy/firewall exists, or require a distinct whole-network grant.

### M6 — Human ownership is convention-only

`check/policy.go:15-17` explicitly says "human-owned by convention." Location is the only ownership signal. An agent with repository write access can modify the canonical grant.

**Fix:** use a signed or external trust anchor that source-writing agents cannot modify. At minimum, restrict policy resolution to the repository root and downgrade the documentation claim until authorship is enforceable.

### M7 — No CI mode requires critical claims to be proven

`belay test` exits successfully with `unproven` and `unsampleable` records. P2 intentionally makes undecided guarantees advisory, but there is no project policy selecting claims that must be proven before deployment.

**Fix:** add `--require-proven` and/or policy-marked critical claims. Keep advisory mode for exploration.

### M8 — Canonical formatting drops comments outside bodies

`README.md:2183-2185` documents that `fmt -w` removes comments outside bodies. This can erase security rationale and human review context.

**Fix:** implement comment-preserving canonical formatting with stable comment attachment, or make `fmt -w` refuse commented files until preservation is correct.

### M9 — Missing fuzz, benchmark, and incremental-validation infrastructure

No fuzz or benchmark tests were found. The design's sub-second feedback goal has no measured latency budget or incremental cache.

**Fix:** add grammar fuzzing, proof-translator metamorphic tests, sandbox escape fuzzing, interpreter-vs-C differential fuzzing, and p50/p95 compiler latency benchmarks.

---

## Obsidian documentation drift

The implementation journal is current through M39, but the public manifest and canonical summaries were only partially updated.

| Document | Drift |
|---|---|
| `topics/programming/INDEX.md:58` | Calls the manifest v1.9 / M18a; HEAD is M39. |
| `security-first-agent-first-language-manifest.md:18` | Still titled v3.1 / M31. |
| Manifest `:66`, `:178` | Says "implemented through M20" and limitations stop at M31. |
| Design note `:102` | Says `.belay-policy` is "DECIDED, not landed," while `:1552` says that status is superseded by M39. |
| Design note `:1584`, `:1611` | Roadmap still says "M27 landed; next is M28." |
| Design note `:1603` | Says "No manual memory," contradicting the session-80 GC + arena/manual-memory arc. |
| Manifest `:82-83` | Still describes undeclared capability heads as opaque/name-dispatched; M26 closed that boundary. |
| Manifest `:181`, `:184` | Still describes old real-fs TOCTOU and foreign cwd-only limitations; M32 added `openat2`, hard-link/special-node rejection, and Landlock. |
| Repo `README.md:8` | Calls the repository the "M32 implementation" despite M39 status sections. |
| Repo `docs/GRAMMAR.md:1-3` | Still labels itself the M28b surface. |
| `README.md:220-223`, `:1633-1634` | Still says capability argument types are unchecked; M22 closed that. |
| `docs/GRAMMAR.md` M36a table | Still says `Principal<Student, Write>` is `E_TYPE`; M36b made it legal. |

Additional stale repository statements:

- `README.md:2166` says the corpus has 46 pinned verdicts; it now has 68.
- `README.md:2187` says there are no third-party dependencies; `go.mod` declares `golang.org/x/crypto` and `golang.org/x/sys`.

### Why the drift happens

Milestone sessions append new truth to the design journal, while the manifest, index, roadmap, README status blocks, and grammar headers are manually duplicated. The latest manifest sync changed only the `.belay-policy` paragraph, not the version, limitations, or status sections. Historical text is sometimes left inside canonical sections without a visible superseded marker.

### Documentation remediation

- Maintain one machine-readable landed-milestone/status file.
- Generate the manifest title, status, limitations, and index summary from it.
- Add a CI check comparing HEAD milestone, documentation version, and status headers.
- Mark historical sections explicitly and keep normative sections short.
- Add grammar-conformance tests for every top-level declaration and reserved word.

No Belay-specific broken wikilinks were found. The programming index is substantively stale, and `topics/programming/red-team-m21` lacks an index.

---

## What would make Belay strongest

### Priority 0 — close trust and soundness holes

1. `DbScope` contextual escape checks.
2. Repository-bounded policy/audit resolution.
3. `Validated<T>` earned-through-validation semantics.
4. Four-door gate parity including `build`.
5. Complete, order-independent impl-contract discharge.
6. Scope-key type enforcement.
7. Migration semantic-equivalence tests.

### Priority 1 — bind trust artifacts and proofs

- Pin and record the solver executable.
- Require production foreign binary hashes.
- Sign or externally anchor policy/audit files.
- Add a critical-claims proof gate for CI/promotion.
- Implement endpoint-scoped network enforcement or fail closed.
- Give opaque security verbs real semantics or stop treating them as security claims.

### Priority 2 — one production vertical slice

- Multi-file `run`, `test`, and `build`.
- A real HTTP route runner.
- One persistent database/world adapter.
- A deployment artifact and explicit backend support matrix.
- Real identity/auth execution through the audited foreign boundary.

### Priority 3 — memory and resource model

- Arena/region types with spatial safety.
- Allocation quotas.
- Fix the C backend's `malloc`-never-free behavior.
- Complete this before real threads.

### Priority 4 — agent leverage and ecosystem

- Comment-preserving formatter.
- LSP and incremental compiler daemon.
- Package manifest, lockfile, and verb-pack distribution.
- Fuzzing and differential fuzzing.
- Proof automation, caching, and proof-coverage metrics.
- Stable diagnostic IDs across differing diagnostic streams.

## Final assessment

Belay's differentiator is real: capabilities, taint, identity, deterministic execution, and machine-checked claims fit together unusually well. The next gains should come from making those guarantees total and unavoidable, not from adding more surface area.

The current green suite is a good baseline, but it should not be read as proof of the language's security claims until the Critical and High findings above are fixed and pinned.
