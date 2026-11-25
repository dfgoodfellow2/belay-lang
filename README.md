# Belay

**Belay** (be-lay, the language, `belay-lang`) is a security-first,
agent-first programming language. The name is the climbing call that grants
permission because someone holds the rope: the language is that rope.
Constraints that hold, so agents climb harder.

This repository is the compiler. It is the **M4 implementation**: the surface
grammar, a hand-rolled lexer and recursive-descent parser, the canonical
formatter, structured JSON diagnostics, a bidirectional body checker with
capability parameters and typed holes, a **proof gate** that compiles contracts
and central laws into verification conditions, sends SMT-LIB2 to the `z3` CLI
as a subprocess, and reports either a proof or a concrete counterexample, a
**tree-walking interpreter** (`belay run`) that executes bodies against the
**gym** — the demo capability profile with a virtual filesystem, a seeded
ScratchDb, a logical clock, seeded randomness, print, and an audit log — and
**cross-file contract checking**: N files load as one project with a shared
symbol table, calls resolve across files, callee capability parameters must be
satisfied at the call site, callee `requires` claims become caller obligations,
and GET routes may not take write-class capabilities. There is no taint tracker
yet; that is later by design.

## The pitch

Agents now write most of the world's new code, and the results are read by
almost no one. Belay is built for that world: designed so AI systems can write
code confidently and humans can trust it without reading it.

The core idea is that **code is measured by claims, not read line by line.**
Functions carry contracts — named, machine-verified claims about what they do
and what they may touch. A law file states what must always be true of the
whole system. When an agent edits code, the language demands a proof that the
laws still hold, or a concrete counterexample showing exactly which input
breaks them. Humans review the claims; the machine verifies the bodies.

What makes it agent-first: every rejection is local, cheap, and points at a
next move. Structured errors say what is wrong and what was probably meant.
Typed holes let an agent sketch while the compiler states what is expected.
Counterexamples replace proof-thrash. Canonical formatting means every diff
applies cleanly. Feedback is designed to arrive in hundreds of milliseconds.

What makes it security-first: memory safety without a borrow checker.
Capabilities live in the type signatures, so a function's effects are its
security audit. Taint tracking makes injection a type error. Auth is a typed
value, not a runtime check. Laws are backed by an SMT kernel, with the trusted
base kept small and machine-checked.

## Status: M4

| Piece | State |
|---|---|
| Lexer, parser for all six declaration forms | done |
| Parsed bodies: `let` bindings plus an implicit-return expression | done |
| Canonical formatter with round-trip guarantee | done |
| Structured errors (`E_PARSE`, `E_UNMATCHED_WORD`, `E_COLLISION`, `E_TYPE`, `E_HOLE`, `E_NO_CAP`, `E_GET_SAFETY`, `E_FUEL`, `E_RUNTIME`, `E_FOREIGN`, `E_NO_MAIN`) | done |
| CLI driver: `fmt` (`-w`), `parse`, `check`, `proof`, `run` | done |
| Route-name collision detection (`E_COLLISION`) | done |
| Bidirectional body checking: env, literals, `let`, symbols, calls | done |
| Capability parameters and effect recording (opaque results) | done |
| Typed holes (`...`) with expected types and in-scope candidates | done |
| Tree-walking interpreter over the M2 body fragment (`belay run`) | done |
| Gym profile: virtual fs, seeded ScratchDb, logical clock, seeded random, print, audit | done |
| No net and no foreigns in the gym (`E_RUNTIME`, `E_FOREIGN`) | done |
| Fuel-bounded evaluation (`E_FUEL`) and a call-depth guard | done |
| Seeded reproducibility: the same `--seed` gives identical output | done |
| VC generation over integer claims, opaque terms, and call sites | done |
| z3 subprocess kernel: SMT-LIB2 out, verdict/model in | done |
| Three-verdict honesty rule: PROVEN / VIOLATED / UNKNOWN | done |
| Counterexample emission (`E_COUNTEREXAMPLE`) with model values | done |
| Central laws bound over matching functions; vacuous laws reported | done |
| VERBS registry: `vSEMVER`, duplicates, append-only use-before-define | done |
| Multi-file project loading, shared symbol table, cross-file `E_COLLISION` | done |
| Cross-file call resolution: fn, foreign (bounds/risks), external | done |
| Capability requirements at call sites (`E_NO_CAP`) | done |
| Cross-file `requires` obligations composed as caller VCs | done |
| GET-safety enforcement (`E_GET_SAFETY`, heuristic-v1 classification) | done |
| Taint tracking | M5+ |
| Routes, foreign harness, real-data bindings | M5 |
| Kernel-first self-hosting | M6 |

M1 made input parseable and errors machine-readable. M2 makes bodies mean
something: it checks the boring, simply-typed core locally, records the
capability effects a signature grants and a body uses, and turns `...` into a
question the compiler answers instead of a hole it guesses. M3 makes claims
executable: contracts and laws become verification conditions, z3 decides them,
and a failure comes back as a concrete input, not proof-thrash. M3.5 makes code
executable: `belay run` interprets the same checked bodies against the gym,
where every effect is a capability the signature grants, every run is
reproducible from its seed, and a step budget makes non-termination visible
instead of hanging. M4 makes the seams hold: N files are one project, calls
resolve across files, callee capability requirements are checked at the call
site, callee `requires` claims become caller obligations decided by the same
proof gate, and GET routes are barred from write-class capabilities.

### What works today

- `syntax` lexes and parses: `fn`, `route`, `foreign`, `verb`, `law`, `scope`,
  plus the `registry` file pragma.
- Function and route bodies are parsed as `let` bindings followed by one
  implicit-return expression. `...` is a typed hole.
- Contracts use symbol citations only (`requires` / `ensures`), never an
  expression sub-language.
- Law claims support `== != < <= in and or implies`, plus `->` as a synonym
  for `implies`.
- The formatter is canonical: two-space indent, requires before ensures,
  alphabetical sections, one claim per line, a single trailing newline.
- Round-trip is tested on every fixture:
  `parse -> format -> parse` yields an equal AST, and `format` is a fixed
  point.
- Errors marshal to JSON with a stable code, exact line/column, and actionable
  hints (including did-you-mean candidates).
- `belay fmt` formats files or stdin canonically and rewrites files in place
  with `-w`; `belay parse` prints a one-line JSON summary per file; `belay
  check` parses, reports route-name collisions (`E_COLLISION`), and checks
  every body.
- Body checking is bidirectional and local: parameters and earlier `let`
  bindings form a lexical environment; literals, symbols, field selections,
  and calls infer against the declared return type and `let` annotations.
  Unknown symbols are `E_UNMATCHED_WORD` with candidates from the environment;
  known-vs-known mismatches are `E_TYPE` with both positions.
- Capability parameters (any type head containing `Capability`) grant their
  method calls. Every such call is recorded as an effect in the per-file
  summary; its result is an opaque `Unknown` type that unifies with anything,
  because stdlib and foreign interfaces do not exist yet.
- Typed holes (`...`) report `E_HOLE` with the expected type from context
  (return position, `let` annotation, or call argument) and the in-scope
  symbols whose types fit. Holes are never filled automatically.
- `belay run` parses, checks, and then interprets one file. It runs `fn main`,
  or the sole function when there is no `main`; capability-typed parameters are
  bound from the gym, and non-capability entry parameters are refused
  (`E_RUNTIME`) rather than invented. Printed effects go to the run's stdout;
  the final value is rendered on its own line.
- The gym is the demo capability profile from the design note: an in-memory
  filesystem scoped under a virtual root (`fs`), a seeded deterministic
  ScratchDb (`db`), an append-only audit log (`audit`), a logical clock
  (`clock`), seeded randomness (`random`), and a print sink (`print`). `net`
  has no grant; any call reports "no network in the gym". Foreigns are not
  available; a foreign call is `E_FOREIGN` with the M5 sandbox hint.
- Runs are reproducible: the same `--seed` produces identical ScratchDb rows,
  random values, and clock readings, so two runs of the same program are
  byte-identical. `belay run --seed 42 FILE` twice compares equal.
- Totality is a language guarantee, and the interpreter still enforces a hard
  fuel budget (default 100k steps, `--fuel N`). Exhaustion is `E_FUEL`, never a
  hang. A separate call-depth guard keeps a raised fuel value from exhausting
  the host stack.
- Runtime failures are structured JSON on stderr and exit 4: `E_FUEL`, a
  runtime `E_HOLE`, `E_FOREIGN`, `E_NO_MAIN`, and `E_RUNTIME` (unknown
  capability method with a did-you-mean list, bad capability argument, missing
  scratch file, empty or unprovided capability). Parse and check failures stay
  exit 2.
- `belay proof` generates a verification condition per `ensures` line, per
  same-file call whose callee has `requires`, and per central law claim. The
  function's `requires` and typed `let` bindings become assumptions; the claim
  is the goal, negated for the solver.
- z3 is run as a subprocess on a temporary SMT-LIB2 file (`z3 -smt2
  -T:<seconds>`). There are no bindings: the kernel is a translator plus a
  verdict/model parser. `--timeout` defaults to 5 seconds.
- A `sat` model becomes `E_COUNTEREXAMPLE` with the failing input values, the
  violated claim text, its line and column, and a repair hint. `unsat` means
  PROVEN. Anything else is UNKNOWN.
- **Unknown is never silently proven.** A claim outside the integer fragment,
  a satisfiable model over opaque verbs, a solver timeout, or a missing z3 all
  produce `E_UNKNOWN`; `belay proof` exits 3, distinct from exit 2 for a real
  violation.
- Central laws bind over every function whose parameter types match the
  quantifiers (exact match, same head, or a union alternative). A law with no
  matching function is reported as VACUOUS, not as proven and not as an error.
- The VERBS registry validates `registry NAME vSEMVER`, rejects duplicate verb
  names (`E_COLLISION`), and enforces append-only ordering: a verb may cite
  only verbs defined earlier, and self-reference is `E_PARSE`.
- Call requirements consume the per-function summary: at `guarded(n)` the
  caller must establish `guarded`'s `requires` with the actual arguments.
  `belay check` surfaces definite violations; `belay proof` also reports
  obligations it cannot decide.
- **Multi-file projects.** `belay check FILE...` and `belay proof FILE...` load
  every named file as one project. Functions, routes, foreigns, verbs, and
  scopes share a single top-level namespace; a duplicate name in two files is
  `E_COLLISION` with both file and line positions. The VERBS registry and the
  foreign table are project-wide.
- **Cross-file resolution.** Each recorded call resolves against the project
  table: another `fn`/route yields its summary (capability parameters and
  `requires` contracts), a declared foreign yields its bounds and accepted
  risks, and anything else is recorded as external, never rejected. A call to a
  project foreign (`net.to(...)`) is accepted by body checking instead of
  becoming an unknown-symbol error.
- **Capability requirements at call sites.** A callee capability parameter must
  receive a compatible capability argument. Compatibility is a match on the
  capability head and its type arguments; a bare `DbCapability` accepts any
  `DbCapability<...>`. Missing, unknown, or incompatible arguments are
  `E_NO_CAP` at the call, with a did-you-mean over the caller's in-scope
  capabilities. Satisfied requirements are recorded in the caller's summary.
- **Cross-file obligations.** A callee's `requires` lines become caller
  obligations with the actual arguments substituted, exactly as for same-file
  calls. `belay check` surfaces a definite violation at the call site
  (`E_COUNTEREXAMPLE`, exit 2); obligations the solver cannot decide (opaque
  verbs, capability-method claims, compound arguments) are UNKNOWN and reported
  by `belay proof` (exit 3), never silently treated as proven.
- **GET-safety.** A `GET` route may not take a write-class capability parameter.
  The M4 classifier is heuristic v1: read-only iff the capability type name or
  one of its type arguments carries a `Read`/`read` marker or a standalone `ro`
  token (so `DbCapability<Read>` is safe and `DbCapability` is not).
  Violations are `E_GET_SAFETY` at declaration time.
- The interpreted `smt.` pack (`smt.eq`, `smt.ne`, `smt.lt`, `smt.le`,
  `smt.gt`, `smt.ge`) is the M3 escape hatch for integer relations in
  contracts. Every other verb is encoded as an uninterpreted predicate: an
  `unsat` result still proves the claim for all interpretations, but a `sat`
  model is not a counterexample, so the verdict is UNKNOWN.

### `belay run` and the gym

`belay run [--seed N] [--fuel N] [file]` is the first command that executes
code. It parses and checks first: a parse error, a declaration error, a body
check error, or a hole stops the run at exit 2, exactly as `belay check`. Only
a checked program is interpreted. Proof obligations are *not* re-run: the M3
gate is a separate step, and running a program should not depend on `z3`.

The gym is the demo capability profile (session 21, "same world, less
permissions"). It is selected by capability type head:

| Capability | Gym grant |
|---|---|
| `FsCapability` | an in-memory scratch tree, read/write/list/exists/delete, scoped under `/` |
| `DbCapability` | `ScratchDb`: 10 deterministic rows with generic v0 fields (`id`, `name`, `tag`, `value`) |
| `ClockCapability` | a logical clock: fixed 2026-01-01T00:00:00Z epoch, +1s per observation |
| `RandomCapability` | a seeded PCG stream (`next`, `int(max)`) |
| `PrintCapability` | `print` (newline) and `write` (no newline) to the run's stdout |
| `AuditCapability` | an append-only demo audit log (`record`, `count`, `entries`) |
| `NetCapability` | NONE: every call reports `no network in the gym` |
| anything else | not provided: the first call names the gap |
| foreign | not available: `E_FOREIGN`, with the M5 sandbox hint |

The mapping is name-based (`FsCapability`, `DbCapability`, `PrintCapability`,
...). Capability declarations are not a first-class stdlib yet, so the
substring is the honest v0 stand-in, not a type-system derivation.

**Reproducibility.** `--seed` (default 1) drives the ScratchDb rows and the
random stream. The clock is logical, not wall-clock: it starts at a fixed
instant and advances one second per observation, so identical programs observe
identical timestamps. Two runs with the same seed are byte-identical; the
promotion re-check can then show only the capability change, not data noise.

**Fuel.** The interpreter counts every evaluation step against a budget
(default 100,000, `--fuel N`). Totality argues that evaluation terminates in
principle; the budget is the runtime backstop that keeps an interpreter bug or
a pathological composite from hanging a run. Exceeding it is `E_FUEL`. A
separate call-depth limit (256) bounds recursion even when fuel is raised.

**What bodies can express today.** The interpreter evaluates exactly the M2
fragment: `let` bindings (effects bind to `_`), symbols, string and integer
literals, atoms, field selection, calls, parentheses, and holes. There is no
arithmetic, comparison, string concatenation, branching, indexing, or loop
syntax, and there are no expression statements — a body is `let` bindings plus
one final expression. A real program today is therefore a pipeline of
capability calls and field reads, plus same-file function calls and recursion.
Recursion without conditionals is only a way to not terminate, which the fuel
counter reports. Arithmetic in bodies is a future language change, not an
interpreter feature: claims have operators, bodies compose via calls.

`belay run` exit codes:

| Outcome | Diagnostic | Exit |
|---|---|---|
| The program ran; effects on stdout, final value as the last line | none | 0 |
| Parse, declaration, body, or hole error (incomplete program) | `E_PARSE`, `E_COLLISION`, `E_TYPE`, `E_UNMATCHED_WORD`, `E_HOLE`, ... | 2 |
| The program stopped at run time | `E_FUEL`, `E_HOLE`, `E_FOREIGN`, `E_NO_MAIN`, `E_RUNTIME` | 4 |

I/O failures exit 1. Exit 4 is deliberately distinct from exit 2: a stopped
program is not necessarily a wrong program, and a driver can retry with more
fuel without treating the source as ill-typed.

### `belay check` and `belay proof` exit codes

Diagnostics are structured JSON on stderr. For `check`, exit 0 means every file
checked clean; exit 1 is an I/O failure; exit 2 is a program error (including a
definite same-file or cross-file call-requirement violation, `E_NO_CAP`, or
`E_GET_SAFETY`). `E_HOLE` is a program error with a distinct code: exit 2 means
the program is *incomplete* (a hole awaits an expression), which tooling can
distinguish from a wrong program (`E_TYPE`, `E_UNMATCHED_WORD`, `E_COLLISION`,
`E_PARSE`).

For `proof`, the three verdicts map to three exit codes:

| Outcome | Diagnostic | Exit |
|---|---|---|
| Every claim PROVEN (vacuous laws are reported, not errors) | none | 0 |
| A claim VIOLATED with a counterexample | `E_COUNTEREXAMPLE` | 2 |
| A claim UNKNOWN (outside the fragment, opaque, timeout, no z3) | `E_UNKNOWN` | 3 |

A violation outranks an unknown when a file contains both. `E_UNKNOWN` is a
deliberate third state: the gate refuses to call an undecided claim proven.
`belay proof` prints a `cross-file obligations:` section when a project has
call obligations whose callee lives in another file, with each resolved call
site and its verdict.

### What does not exist yet

No taint tracking and no guard coverage. Body checking is still deliberately
small: bodies are an operator-free expression language, capability method
results are opaque, and there is no standard library to give them shapes. The
interpreter inherits that fragment, so demo programs compose capability calls
but cannot compute over their results. `belay check` reports holes as
incomplete rather than filling them. The proof gate is honest about its
fragment: integer claims and the `smt.` pack are decided; opaque verbs and
collection membership are UNKNOWN. Composite definition satisfiability, lemma
generalization, and the Lean-formalizable `--verdict` kernel are reserved for
later milestones. The gym has no net, no foreigns, no real-data bindings,
generic (not schema-derived) ScratchDb rows, and a name-based capability
mapping; routes are not runnable entry points yet. Capability read/write
classification for GET-safety is a name/token heuristic, not a declared
property of a capability type.

## Quickstart

```sh
go test ./...                                    # lexer, parser, bodies, checker, formatter, errors, interpreter, CLI
go vet ./...

go run ./cmd/belay fmt -w testdata/*.belay       # rewrite files canonically in place
go run ./cmd/belay parse testdata/report.belay    # {"file":...,"decls":3,"ok":true}
go run ./cmd/belay check testdata/report.belay    # parse + declaration + body checks
go run ./cmd/belay check testdata/holes.belay     # E_HOLE diagnostics, exit 2
go run ./cmd/belay proof testdata/proof_ok.belay  # PROVEN + VACUOUS, exit 0
go run ./cmd/belay proof testdata/proof_violation.belay  # E_COUNTEREXAMPLE, exit 2
go run ./cmd/belay proof testdata/proof_unknown.belay    # E_UNKNOWN, exit 3
go run ./cmd/belay proof --timeout 5s --verdict kernel.lean testdata/proof_calls_ok.belay
go run ./cmd/belay check testdata/project/contracts/callee.belay testdata/project/contracts/caller_ok.belay
go run ./cmd/belay proof testdata/project/contracts/callee.belay testdata/project/contracts/caller_ok.belay
go run ./cmd/belay check testdata/project/caps/callee.belay testdata/project/caps/caller_miss.belay  # E_NO_CAP
go run ./cmd/belay check testdata/project/get/unsafe.belay  # E_GET_SAFETY
go run ./cmd/belay check testdata/project/collide/a.belay testdata/project/collide/b.belay  # cross-file E_COLLISION
go run ./cmd/belay run testdata/run_demo.belay           # gym effects + final value, exit 0
go run ./cmd/belay run --seed 42 testdata/run_demo.belay # reproducible; run twice, compare
go run ./cmd/belay run --fuel 1000 testdata/run_demo.belay # small step budget
```

`belay proof` requires the `z3` CLI on `PATH`. A missing binary is itself an
honest UNKNOWN (exit 3), never a silent pass.

`fmt` reads stdin when no files are named. Diagnostics are written as
structured JSON to stderr: exit 1 is an I/O failure, exit 2 is a parse error,
a route-name collision, an unknown symbol, a type mismatch, a body parse
failure, or a typed hole. Because canonical formatting is comment-dropping
outside bodies, `fmt -w` on a commented fixture rewrites it to its canonical
(comment-free) form; comments inside bodies survive.

There are no third-party dependencies. Module path:
`github.com/belay-lang/belay`.

## Layout

```
belay/
  go.mod
  README.md
  docs/GRAMMAR.md            # EBNF + canonical form + resolved ambiguities
  cmd/belay/main.go          # CLI driver: fmt, parse, check, proof, run
  cmd/belay/run.go           # `run`: check, then interpret in the gym
  syntax/tok.go              # token kinds and keywords
  syntax/lex.go              # hand-rolled lexer with line/column tracking
  syntax/ast.go              # AST; body expressions; no positions in the tree
  syntax/parse.go            # table-free recursive descent + route-name checks
  syntax/body.go             # body parser, canonical body rendering, block sites
  syntax/registry.go         # VERBS append-only and duplicate-name checks
  check/check.go             # bidirectional body checker
  check/types.go             # semantic types, Unknown sentinel, unification
  check/env.go               # lexical scopes, symbols, candidates
  check/summary.go           # effects/calls summary (the proof-gate seam)
  check/project.go           # multi-file project loading, cross-file resolution,
                             #   capability requirements, GET-safety, project proof
  check/vc.go                # verification conditions and SMT-LIB2 translation
  check/z3.go                # Solver interface, z3 subprocess, model parser
  check/proof.go             # proof orchestration, laws, call obligations
  interp/interp.go           # tree-walking evaluator, fuel, call depth, dispatch
  interp/value.go            # runtime values, canonical rendering, capability
  interp/env.go              # lexical runtime environments
  interp/program.go          # positioned body loading and entry selection
  interp/gym.go              # gym: fs, db, clock, random, print, audit, net stub
  interp/scratchdb.go        # deterministic seeded ScratchDb rows
  fmt/fmt.go                 # canonical formatter
  errors/errors.go           # structured errors, JSON, did-you-mean
  testdata/report.belay      # worked example 1: Apsis student report
  testdata/run_demo.belay    # the first `belay run` fixture (the gym end to end)
  testdata/verbs.belay       # registry acme/auth v0.4.1 + three composites
  testdata/laws.belay        # flagship + audit laws
  testdata/laws.expected.belay
  testdata/collision.belay   # two routes deriving student_report (E_COLLISION)
  testdata/holes.belay       # two typed holes: call argument and return (E_HOLE)
  testdata/type_mismatch.belay # String returned where Int is declared (E_TYPE)
  testdata/proof_ok.belay    # one PROVEN law + one VACUOUS law
  testdata/proof_violation.belay # 0 <= n refuted with n = -1
  testdata/proof_unknown.belay   # opaque law, E_UNKNOWN (exit 3)
  testdata/proof_calls.belay     # unproven call requirement (exit 2)
  testdata/proof_calls_ok.belay  # discharged call requirement (exit 0)
  testdata/registry_use_before.belay # append-only use-before-define
  testdata/invalid/registry_bad_version.belay # non-vSEMVER version
  testdata/project/contracts/        # cross-file callee/caller obligations
  testdata/project/caps/             # capability pass/miss at a call site
  testdata/project/get/              # GET-safety safe/unsafe routes
  testdata/project/collide/          # cross-file top-level name collision
  testdata/project/foreign/          # foreign call resolution (bounds/risks)
  testdata/project/external.belay    # an external call is recorded, not an error
```

## Example

From `testdata/report.belay`, canonical form:

```belay
scope School(id: SchoolId)
scope Student(id: S)

fn student_report(p: Principal<Student> | Principal<Teacher>, student_db: DbCapability<School("apsis")>, id: S) -> Report<Private>
  requires lawful_student_data_access(p, id)
  requires live(p)
  ensures safe_report_render(result, student_db, id)
{
  let row = student_db.row(id)                    # Private<T> flows — guarded
  Report.render(row.mastery)
}
```

The contract block replaces a middleware stack. Each line is a symbol
citation, not an expression: the same dictionary powers contracts and central
laws.

## Design record

The internal design record lives in the Obsidian vault. The manifest is the
public-facing distillation; the design note is the full session-by-session
record, including the worked examples that `testdata/` encodes.

- Manifest:
  `~/vault-redacted/Brain/topics/programming/security-first-agent-first-language-manifest.md`
- Design note:
  `~/vault-redacted/Brain/topics/programming/security-first-agent-first-language-design.md`
- Grammar (this repo): [`docs/GRAMMAR.md`](docs/GRAMMAR.md)

The compiler follows its own rules: kernel-adjacent code is human-reviewed
from commit one, and a `--verdict` path is reserved from the start. The flag
and its plumbing exist in M3 (the path is read and recorded); the
Lean-formalizable kernel behind it is not built yet.

## Honest limits of this milestone

- The formatter drops comments outside bodies, because the AST does not retain
  them.
- Body checking is M2-small: expressions are operator-free (a symbol, literal,
  atom, field, call, or hole), there are no block expressions, and capability
  method results are opaque `Unknown` until stdlib and foreign signatures
  exist.
- The interpreter runs exactly that fragment. There is no arithmetic, string
  concatenation, comparison, branching, indexing, or loop syntax, and no
  expression statements: effects bind with `let _ = ...` and the body ends in
  one expression. Expressiveness is pipelines of capability calls, field
  reads, and same-file calls; recursion is expressible but useless without a
  conditional, so the fuel counter is what makes it terminate honestly.
- Runtime dispatch is dynamic while the checker is opaque. A call that checks
  clean can still fail at run time: an unknown capability method, a namespace
  call such as `Report.render`, or a field that a v0 row does not have. The
  interpreter's errors are the M2 opacity becoming visible, not a checker bug.
- Capability-to-gym mapping is name-based (type head contains `Fs`, `Db`,
  `Clock`, `Random`, `Print`, `Audit`, or `Net`). Capability declarations are
  not first-class yet, so this is a stand-in. A capability outside the profile
  is bound as a stub whose first call names the gap.
- ScratchDb rows are generic v0 columns (`id`, `name`, `tag`, `value`), not
  schema-derived. Session 35's name corpus, in-range ids, and field-shaped
  generators are a later refinement; the rows are deterministic and seeded
  today, which is what reproducibility needs.
- The gym clock is logical, not wall-clock: a fixed 2026-01-01T00:00:00Z epoch
  with +1s per observation. The design note permits real time when it can be
  seeded-stable; a logical clock was chosen so same-seed runs are exactly
  reproducible. Programs that need real timestamps are outside the gym.
- Net is NONE and foreigns are absent at run time, not in the type system.
  Binding a `NetCapability` parameter succeeds; the first call errors with
  "no network in the gym". A foreign call is `E_FOREIGN`. Compile-time absence
  arrives with the real capability declarations and the M5 sandbox harness.
- `belay run` entry parameters must be capabilities; there is no seedable
  source for `Int` or `String` entry parameters yet. Routes are not runnable
  entry points; `fn` only.
- Cross-file capability requirements are enforced at the call site, with three
  deliberate conservatisms. First, an arity mismatch is not a separate error:
  a missing capability argument is `E_NO_CAP`, while other argument mismatches
  are left to the proof gate and body checking. Second, an argument whose type
  is `Unknown` (a capability-method result, a compound expression, or a
  receiver-based value) never satisfies a requirement: `E_NO_CAP` is the
  honest answer until stdlib signatures give those expressions shapes. Third,
  a callee `requires` claim that mentions a capability method is an opaque
  predicate in the VC; an `unsat` result can still PROVE it, but a satisfiable
  model is UNKNOWN, surfaced by `belay proof` (exit 3), never by `belay check`
  as a violation. GET-safety classification is heuristic v1: read-only is a
  name/token check (`Read`, `read`, or a standalone `ro`), not a declared
  property of a capability type, so `DbCapability<Read>` is safe and bare
  `DbCapability` is not.
- The proof fragment is conservative on purpose: only integer comparisons, the
  `smt.` relation pack, and Boolean combinations are decided. Opaque predicates
  can prove (an `unsat` result is valid for every interpretation) but a
  satisfiable model over them is reported UNKNOWN, never as a counterexample.
- Law binding is a heuristic: a law applies to functions whose parameter types
  match its quantifiers. A law with no matching function is reported VACUOUS.
- A body that uses syntax outside the M2 grammar (for example a nested `if`)
  stays opaque for formatting and is reported by `belay check` as `E_PARSE`
  with absolute positions, rather than rejected at `belay parse` time. This
  preserves M1 formatting round-trips.
- A foreign declaration is single-signature; the design's multi-row auth
  foreigns arrive with the M5 harness.
- The canonical "named arguments at arity >= 3" rule cannot be enforced until
  verb signatures are resolvable; M1/M2 preserve the author's argument form.
- `docs/GRAMMAR.md` records every production the one-page spec left implicit
  and every ambiguity resolved on first contact with the worked examples.

## Related prior art

Bend 2 (laws and proofs, but no capability model), Swift (stable ABI and
runtime safety), Go (canonicalism, boring tooling, fast builds), Rust (type
system discipline), Dafny (auto-verifiable fragments), Unison
(content-addressed code). The design note has the full comparison.
