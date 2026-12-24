# Belay

**Mission:** Trustworthy backends, built by agents, governed by humans.
**Product line:** Reads like a spec. Executes like a backend.
**North star:** No silent security regressions.

Belay is a language for code that agents write and people approve without reading it line by line. It is for teams where an agent writes the backend and a human signs off the claims. Contracts and laws are machine-checked; authority lives in parameter types; anything undecided is reported, never assumed.

The omission sentence is the thesis: the step nobody wrote is the bug — a forgotten login check, an unaccounted route, a missing claim, an unowned resource. In Belay those omissions are compile errors or explicitly accounted entries, never silent defaults.

Status: **public** — v0.1.1 is tagged and released at belay-lang.dev; the repo is `github.com/dfgoodfellow2/belay-lang` (flipped public 2026-12-19). The Postgres engine landed — the pack-ization chain complete, the two engines (bundled SQLite and the `belay-db-pg` child) parity-proven 9/9 on the wire — and the C-parity arc (increments 1–4) landed: the parity harness's six-world matrix hard-asserts with zero skips, and compiled Hx is at full parity with the interpreter. `go test ./...` is green, the red-team corpus is **172/172 pinned verdicts pass**. (A generated `STATUS.md` becomes a wiki Pattern C artifact; this sentence is the front-door status.)

Legend: **[today]** means shipped and tested; **[planned]** means decided but not built.

## What works today

| Surface | State | One honest limit |
|---|---|---|
| `fmt`, `parse` | [today] | Formatter drops comments outside bodies; the AST does not retain them. |
| `check` | [today] | Decidable fragment is z3-free; body checking is deliberately small. |
| `proof` | [today] | Requires `z3` on `PATH`; three verdicts — opaque predicates and nonlinear/division claims stay UNKNOWN (exit 3), never failures. |
| Law conformance | [today] | Central laws demand per-binding conformance: a bound function's PROVEN `ensures` must entail the law claim at its parameters (two-query entailment — PROVEN on entailment-UNSAT, VIOLATED = hard error, UNKNOWN = advisory), three verdicts, never failures. Proofs compose through the call chain: a bounded fixpoint over the declaration graph propagates each function's proven guarantees to its callers — forward references included, in any declaration order. The honest gaps are exactly two: a cycle in the call graph leaves every member permanently UNKNOWN, and a contract-less intermediary leaves its callers UNKNOWN. Pinned by `check/proof_fixpoint_test.go`. |
| `run` | [today] | Deterministic gym; runloops replay from the committed `pin` under four door rules (check refuses an unpinned/malformed/uncovered record, run compares, build bakes, serve never loads). Still no real OS threads. |
| `build` | [today] | C backend, differential-tested against `run` on the compiled fragment (full ability-parity is the named post-flip arc — see the honest limits in [docs/DEPLOY.md](docs/DEPLOY.md)); still refuses channels/tasks, real-fs worlds, and unmapped net/foreigns with `E_BUILD`. |
| `test` | [today] | 172/172 pinned verdicts, plus sampled laws — a sample is evidence, never a proof. |
| `serve` | [today] | Routes, in-memory sessions, and transport config; route bodies run CONCURRENTLY behind the admission gate — `--max-in-flight`, default 64 (the named constant; `0` is the operator's explicit unbounded opt-out) — with the program-identity property pinned under `-race` (each response equals its serial twin; `random`/`clock` derive from the admission order) and the runloop trace pinned admission-order-equivalent. The honest ceilings: db throughput stays one child round-trip at a time, the compiled tier stays serialized, and a mapped db live loop is refused. C-3 compiles it to one Landlock-confined C binary. |
| Net capability | [today] | Kernel `net.host(...)` scope; the audited `go.net` foreign does resolve-once, private/metadata range checks, body caps, and deadlines. The SSRF story is in the types: a `Tainted` host cannot choose the target. |
| Auth | [today] | `go.auth_core` (Argon2id, HMAC sessions) plus `packs/belay/auth`: login, revocation, device exchange. A trusted foreign still needs a human `.belay-audit` grant; OIDC is a named rider. |
| `belay secrets` | [today] | The human's store: `init`/`set`/`list`/`get`/`generate` over `.belay-secrets`, sealed at rest — ciphertext-only on disk, the wrong-passphrase canary refusal, each entry AEAD-bound to its name (a spliced entry refuses as corrupt, not decrypts), empty values refused, and pre-AAD era-1 stores diagnosed as an era mismatch that migrates on write. The `Secret<T>` anti-oracle refuses leaks at the checker (the corpus's eight leak spellings, plus the build door's honest refusal of secrets-declaring programs), and run/serve unlock a provisioned store fail-closed — key-file or prompt, wrong passphrase is a loud exit, no store is no run. Pinned by `secretsstore/secretsstore_test.go`, `cmd/belay/secrets_cli_test.go`, `cmd/belay/secrets_unlock_test.go`, and the `testdata/redteam/secret_*` fixtures. The interactive tty prompt is human-only by design — the agent refusal is the contract (the help's standing rule, pinned), not a unit-tested path. |
| `belay new` | [today] | The golden-path scaffold: stage-and-rename atomic, toolchain pin stamped at birth. The template is a small skeleton, versioned with the language. |
| Collections | [today] | Lists, maps, sets, flat record keys, comprehensions, and sorted-key iteration. No bracketed indexing; map keys are scalars or one-level flat records. |
| Numeric pair | [today] | `Decimal<scale>` and `Interval` are exact and deterministic. There is no decimal solver: a decimal claim is concrete, not symbolic. |
| Migrations | [today] | The schema-migration deployment lane: ordered `migrations/`, a manifest, re-run-safe rules. The compiler reads data and never applies a migration. |
| `belay migrate` | [today] | Mechanical rewrites only; a proposed generic claim is a `REVIEW` stub, and every migrated file is re-checked, not certified. |
| `belay packs` | [today] | Installs a local pack tree, pins the content hash, and verifies the closure. Remote fetch and a curated index are deferred (Q1). |
| `belay verbs` | [today] | Machine-derived canonical list; `--markdown` regenerates `docs/BUILTINS.md`, pinned by a test. Presence says a verb exists, not that it is right for a claim. |
| Foreign harness | [today] | Out-of-process, Landlock-confined to a scratch directory, per-call timeout; the trusted tier is human-audit-pinned. Still no virtual-tree view or per-endpoint net grant. |
| Plain-language claim rendering | [planned] | The review surface humans actually need; see [Trust and limits](#trust-and-limits). |
| Deploy guide | [today] | [docs/DEPLOY.md](docs/DEPLOY.md) is the full deployment guide — Docker, bare-binary + systemd, nfpm packages, secrets — backed by `release.yml`, the `Dockerfile`, and `nfpm.yaml`. It is a guide, not a hosted platform. |
| LSP, `belay surface --ts` (Tier 4) | [planned] | Decided; not built. |

The table is the current surface, not a roadmap; the `[planned]` rows are the only forward claims in this file. Every `[today]` row is exercised by the test suite or the pinned corpus.

Editor support: the TextMate grammar and a VS Code extension with check-on-save diagnostics live in [`editors/`](editors/README.md) — the LSP is Tier 4 ([planned]).

## 60-second example

A route's contract is the review surface. From `testdata/report.belay`:

```belay
fn student_report(p: Principal<Student> | Principal<Teacher>,
                  student_db: DbCapability<School("apsis")>,
                  id: Int) -> Report<Private>
  requires live(p)
  requires lawful_student_data_access(p, id)
  ensures safe_report_render(result, student_db, id)
{
  let row_result = student_db.row_for(p, id)
  Report.render(row_result)
}
```

The two composite citations are defined in `testdata/verbs.belay`, the project's checked registry. Today a reviewer reads the citations. **[planned]** the same contract renders in plain language: *"The caller must be a currently valid student or teacher; the database authority is scoped to one school; the result may only be rendered from that scope."* That rendering is the work that makes "review claims, not code" true for a non-programmer.

```sh
go run ./cmd/belay check testdata/verbs.belay testdata/report.belay   # registry + program
go run ./cmd/belay proof testdata/proof_len_concat.belay              # PROVEN
go run ./cmd/belay proof testdata/proof_violation.belay               # E_COUNTEREXAMPLE, exit 2
```

## How it works

- **Contracts are citations.** `requires` and `ensures` name symbols from one shared dictionary; laws state what must always hold across the project.
- **Authority is in the signature.** Capabilities and scopes are parameter types. `db.scoped(p)` is the only producer of a `DbScope`; an unscoped row verb is `E_SCOPE`, and an out-of-scope id is indistinguishable from a missing row.
- **Taint is a type error.** `Tainted<T>` cannot flow into `Validated<T>` or a plain sink without an explicit sanitizer. Untrusted foreign results are tainted by default; zero runtime cost.
- **Three verdicts, not two.** `belay proof` reports PROVEN (0), VIOLATED with a counterexample (2), or UNKNOWN (3). An undecided claim is never counted as proven.
- **Trust is a file, not a flag.** Dangerous flags only select among grants pre-authorized in a human-owned `.belay-policy`; a trusted foreign needs a hash-pinned `.belay-audit` grant. Both files live above the source and agents must not edit them.
- **Omissions are accounted.** A route with no identity check fails the route law; a runloop arm with no handler is `E_RUNLOOP_UNMATCHED`; a capability the selected world does not grant is `E_WORLD`. The gap becomes an error or a named entry, never a default.
- **Determinism is a language property.** A runloop replays byte-identically from its pinned trace; a divergence is the first changed event, named by index, arm, and state digest. `belay pin --update` is the only regeneration door.

## Trust and limits

**Proof of claims, not proof of safety.** The checker proves that a body satisfies its written claim. It cannot prove that the claim captures what a human intended. That gap is why the claim vocabulary is part of the review surface.

**Provability only grows.** A claim proven yesterday stays proven today. The one permitted regression is a named soundness retraction, recorded in [docs/GRAMMAR.md § Soundness retractions (P3)](docs/GRAMMAR.md#soundness-retractions-p3): M22 (overflow claims are conditional), M26 (a vacuous law is not a proof), M34 (an undecided discharge requirement is an error). Each is pinned by a test.

**The trusted base** is small but real: the VC generator, the verdict parser, the `z3` CLI, the foreign harness, and the human-owned policy/audit files. Foreigns are bounded and auditable, never proven; no proof crosses the seam. Read [docs/AUTH-AUDIT.md](docs/AUTH-AUDIT.md) for the production auth tier and its accepted risks.

**What is not trusted:** user code, whose claims are reviewed rather than assumed; a foreign's behavior beyond the contract it was audited for; and the host environment, where TLS termination, the reverse proxy, and OS confinement are deployment properties, not language guarantees.

**Other limits:**

- The body language has two checked loops (`for x in xs`, `for i in 0..n at_most(N)`) plus comprehensions, built-in folds, and guarded recursion. There is no bracketed indexing (`xs.get(i)` is the lookup) and no user-defined operator.
- Capability method results are typed for declared heads. An undeclared `…Capability` head is `E_UNKNOWN_TYPE`; `Print.print` stays value-polymorphic and a taint sink.
- The proof fragment is linear integer arithmetic plus an opt-in BV64 retry. Nonlinear and division claims stay UNKNOWN on the fast path, and there is no decimal solver.
- The C backend reclaims reference-counted values at zero and moves provably-linear blocks; it has no cycle collector because record-level cycles are not constructible. It still refuses channels/tasks, real-fs worlds, and unmapped net/foreigns with `E_BUILD`, and has no mapped-db live loop. Real-data C bindings and a virtual-tree foreign view remain future work.
- The foreign harness is out-of-process and confined to its scratch directory by Landlock. Still deferred: a virtual-tree view for portable absolute paths, per-endpoint net grants, and a generic in-process trusted tier.
- `belay packs` installs from a local directory only; remote fetch and a curated index are deferred (Q1).
- Channels and tasks are deterministic under a seeded scheduler, but the channel-aware proof is declared axioms, not encoded; delivery stays outside the value contract.
- `?`/unwrap remains deferred.
- Telemetry has zero egress: nothing in the binary dials out, and no setting flips that in v1.

Full details live in [docs/GRAMMAR.md](docs/GRAMMAR.md).

## How this project stays honest

- **Three verdicts, never two.** PROVEN, VIOLATED with a counterexample, or UNKNOWN. An undecided claim is never counted as proven — by the checker, not by policy.
- **Weakening is recorded.** Claims only grow. The one permitted regression is a named soundness retraction in [docs/GRAMMAR.md](docs/GRAMMAR.md), each pinned by a test.
- **The audits are adversarial and public.** The `.redteam/` corpus carries the findings from multi-lane audits — including the ones that turned out wrong: one reported CRITICAL was falsified by reproduction and the falsification is recorded beside it. The audit exists to test the project too.
- **No silent gaps.** Wherever two doors disagree (check vs run vs build vs serve), the difference is a loud refusal naming the door — never a silent pass.
- **Honest degradation across the seam.** A foreign claim is never upgraded to proof: `audit-verified` means "we did what we can, and this is the honest truth of the situation," and it never becomes ClaimProven.

## Compatibility

The D-V1 promise is deliberately stricter than most languages promise:

- **Within a major version, source compatibility.** A program that checks today keeps checking.
- **Diagnostic codes and hint texts are API.** Agents key retry and repair policy on both, so renaming a code or rewording a hint is a compatibility event, not a message tweak.
- **Replay records carry an explicit format version;** a record from a newer toolchain is refused loudly, naming the toolchain — never replayed incorrectly. Older records are read by newer toolchains (pinned).
- **The foreign wire codec is versioned.** `scope/v1` and its successors are named, not inferred.
- **Fuel counts are measurements, not API.** The pinned replay record's format, version header, and check/fraud verdicts are API (the format is explicitly versioned). The fuel and step counts recorded inside a pin are execution measurements — a toolchain upgrade can change them without any semantic change. A pin that breaks on upgrade is therefore stale, not violated: it is regenerated with review (`belay pin --update`).
- **Pending audit — not yet a claim.** The key/value stability rule for the remaining JSON surfaces (check records, parse summaries, test counts, verbs listings, telemetry) is stated after the API-surface audit completes — the claim is added only when the audit has verified it.
- **Editions exist if a break ever demands one**, not pre-committed. A break without an edition is a bug.

A break is a release event, not a patch: it ships as a named edition with a migration path, and `belay migrate` performs only the mechanical rewrites it can. The rest is review.

Compatibility is semver plus tagged releases, with the red-team corpus as the net. Pin the toolchain per project (`belay.toml`) so "works on my machine" names its machine.

## Run it

```sh
go test ./...                                                  # all packages; add -timeout 30m on a slow host
go run ./cmd/belay fmt -w <file>                               # canonical form
go run ./cmd/belay parse testdata/report.belay                 # one-line JSON summary
go run ./cmd/belay check testdata/verbs.belay testdata/report.belay   # parse + declaration + body checks
go run ./cmd/belay proof testdata/proof_len_concat.belay       # needs z3 on PATH
go run ./cmd/belay test                                        # 172/172 pinned verdicts
go run ./cmd/belay run --seed 42 testdata/run_demo.belay       # deterministic gym
go run ./cmd/belay run --route 'GET /ping' testdata/redteam/f5_runloop_route_dispatch.belay   # replay settles, then the route dispatches
go run ./cmd/belay build --seed 42 testdata/run_demo.belay -o /tmp/run_demo
go run ./cmd/belay new demo-app                                # golden-path scaffold; name: lowercase letters, digits, _
```

`check`: exit 0 clean, 1 I/O failure, 2 program error (including a typed hole or a violated claim).
`proof`: 0 all proven, 2 counterexample, 3 unknown. A missing `z3` is honestly UNKNOWN, never a silent pass.
`run`: exit 4 is a runtime guard failure (`E_RUNTIME`) or a failed `ensures`; exit 2 is `E_REPLAY_DIVERGENCE`.

## Working in this repo

Agents write most of the code here, so these rules load before the first edit:

1. Read [docs/RULES.md](docs/RULES.md) for the pillar key and rule definitions, then [docs/GRAMMAR.md](docs/GRAMMAR.md) for the grammar and the sections it cites. Cite rules by pillar+letter (P1–P4, S1–S3, A1–A2).
2. Never create or edit `.belay-policy` or `.belay-audit`; they are human-owned. A grant in agent-writable territory is self-service authority.
3. Never edit a generated block (for example `docs/BUILTINS.md`). Change the source and re-generate.
4. Diagnostic codes and hint texts are stable forever — agents key retry policy on both.
5. A proof verdict change requires a named soundness retraction and a pinned test. "No silent security regressions" is enforced by a verdict-diff gate, not by convention: the pinned corpus runs on every push, every PR, and a nightly cron (`.github/workflows/verdict-diff.yml`), and any verdict change fails the run loudly.
6. Run `go test ./...` and `go run ./cmd/belay test` before claiming anything landed.

## Layout

```
cmd/belay/     CLI: fmt, parse, check, proof, run, pin, serve, test, build, migrate, new, packs, verbs, refs, secrets, telemetry
syntax/        lexer, parser, AST, body grammar, conditions, operators
construct/     multi-file resolution into one neutral Program (MF)
fmt/           canonical formatter
check/         body checking, capabilities, taint, loops, VC generation, z3 gate
interp/        deterministic gym, scheduler, fs/auth/net/data tiers, foreign harness, runloops
backend/       C emitter, RC memory model, serve/runloop lowering, runtime
builtins/      one method table shared by checker, interp, and C
errors/        stable structured diagnostics and next-move hints
authcore/      auditable Argon2id + HMAC production auth foreign
migrate/       raw-text rewrites for retired syntax
pack/          pack manifest, lock, and pin parsing
packs/         the pack trees: belay/auth, belay/net, belay/postgres, acme/auth
tracepin/      committed replay record format
internal/      internal/dbproto — the shared db-child wire protocol (the sqlite twin and belay-db-pg speak it)
telemetry/     zero-egress telemetry scaffold
editors/       TextMate grammar + VS Code extension with check-on-save diagnostics (the LSP is Tier 4 [planned])
sitegen/       the site generator: builds public/ from docs/ + the check gate (the gate imports the compiler in-module); public/ is CI-generated and not committed
scripts/       project-public.sh, refilter.sh, scrub-scan.sh — the projection and identity-scrub lane
scratch/       the kata scratch programs with learner expectation notes
go.mod         module path github.com/belay-lang/belay; the repository is github.com/dfgoodfellow2/belay-lang
docs/          GRAMMAR, AUTH-AUDIT, DATA-PLANE-AUDIT, MEMORY-AUDIT, VENDORED, TOUR, FRONTEND, SKILLS, MIGRATIONS
testdata/      the red-team corpus, worked projects, and pinned fixtures
```

## Canonical sources

- Grammar and resolved ambiguities: [docs/GRAMMAR.md](docs/GRAMMAR.md).
- Production auth tier and accepted risks: [docs/AUTH-AUDIT.md](docs/AUTH-AUDIT.md).
- Data-plane trust boundary: [docs/DATA-PLANE-AUDIT.md](docs/DATA-PLANE-AUDIT.md).
- Memory and retention audit: [docs/MEMORY-AUDIT.md](docs/MEMORY-AUDIT.md).
- Vendored trusted components: [docs/VENDORED.md](docs/VENDORED.md).
- A working, pinned reading log: [docs/TOUR.md](docs/TOUR.md).
- Frontend contract: [docs/FRONTEND.md](docs/FRONTEND.md).
- Agent golden path: [docs/SKILLS.md](docs/SKILLS.md).
- Schema migrations: [docs/MIGRATIONS.md](docs/MIGRATIONS.md).
- Canonical verb list: `belay verbs`; generated reference: [docs/BUILTINS.md](docs/BUILTINS.md).
- The wiki mirrors `docs/` and carries the extended material (work log, audit archive) — generated from this repository, never hand-edited there.

The full design record lives outside the repository by design.
