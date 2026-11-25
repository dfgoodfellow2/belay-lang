# Belay

**Belay** (be-lay, the language, `belay-lang`) is a security-first,
agent-first programming language. The name is the climbing call that grants
permission because someone holds the rope: the language is that rope.
Constraints that hold, so agents climb harder.

This repository is the compiler. It is the **M3 implementation**: the surface
grammar, a hand-rolled lexer and recursive-descent parser, the canonical
formatter, structured JSON diagnostics, a bidirectional body checker with
capability parameters and typed holes, and a **proof gate** that compiles
contracts and central laws into verification conditions, sends SMT-LIB2 to the
`z3` CLI as a subprocess, and reports either a proof or a concrete
counterexample. There is no taint tracker and no cross-file capability
requirement checker yet; those are later by design.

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

## Status: M3

| Piece | State |
|---|---|
| Lexer, parser for all six declaration forms | done |
| Parsed bodies: `let` bindings plus an implicit-return expression | done |
| Canonical formatter with round-trip guarantee | done |
| Structured errors (`E_PARSE`, `E_UNMATCHED_WORD`, `E_COLLISION`, `E_TYPE`, `E_HOLE`) | done |
| CLI driver: `fmt` (`-w`), `parse`, `check`, `proof` | done |
| Route-name collision detection (`E_COLLISION`) | done |
| Bidirectional body checking: env, literals, `let`, symbols, calls | done |
| Capability parameters and effect recording (opaque results) | done |
| Typed holes (`...`) with expected types and in-scope candidates | done |
| VC generation over integer claims, opaque terms, and call sites | done |
| z3 subprocess kernel: SMT-LIB2 out, verdict/model in | done |
| Three-verdict honesty rule: PROVEN / VIOLATED / UNKNOWN | done |
| Counterexample emission (`E_COUNTEREXAMPLE`) with model values | done |
| Central laws bound over matching functions; vacuous laws reported | done |
| VERBS registry: `vSEMVER`, duplicates, append-only use-before-define | done |
| Single-file call requirements composed from the M2 summary | done |
| Cross-file capability requirements, taint tracking | M4+ |
| Routes, foreign harness, demo profile | M5 |
| Kernel-first self-hosting | M6 |

M1 made input parseable and errors machine-readable. M2 makes bodies mean
something: it checks the boring, simply-typed core locally, records the
capability effects a signature grants and a body uses, and turns `...` into a
question the compiler answers instead of a hole it guesses. M3 makes claims
executable: contracts and laws become verification conditions, z3 decides them,
and a failure comes back as a concrete input, not proof-thrash.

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
- Single-file call requirements consume the M2 summary: at `guarded(n)` the
  caller must establish `guarded`'s `requires` with the actual arguments.
  `belay check` surfaces definite violations; `belay proof` also reports
  obligations it cannot decide.
- The interpreted `smt.` pack (`smt.eq`, `smt.ne`, `smt.lt`, `smt.le`,
  `smt.gt`, `smt.ge`) is the M3 escape hatch for integer relations in
  contracts. Every other verb is encoded as an uninterpreted predicate: an
  `unsat` result still proves the claim for all interpretations, but a `sat`
  model is not a counterexample, so the verdict is UNKNOWN.

### `belay check` and `belay proof` exit codes

Diagnostics are structured JSON on stderr. For `check`, exit 0 means the file
checked clean; exit 1 is an I/O failure; exit 2 is a program error (including
a definite single-file call-requirement violation). `E_HOLE` is a program
error with a distinct code: exit 2 means the program is *incomplete* (a hole
awaits an expression), which tooling can distinguish from a wrong program
(`E_TYPE`, `E_UNMATCHED_WORD`, `E_COLLISION`, `E_PARSE`).

For `proof`, the three verdicts map to three exit codes:

| Outcome | Diagnostic | Exit |
|---|---|---|
| Every claim PROVEN (vacuous laws are reported, not errors) | none | 0 |
| A claim VIOLATED with a counterexample | `E_COUNTEREXAMPLE` | 2 |
| A claim UNKNOWN (outside the fragment, opaque, timeout, no z3) | `E_UNKNOWN` | 3 |

A violation outranks an unknown when a file contains both. `E_UNKNOWN` is a
deliberate third state: the gate refuses to call an undecided claim proven.

### What does not exist yet

No taint tracking, no guard coverage, and no cross-file capability requirement
checking. M3 body checking is still deliberately small: bodies are an
operator-free expression language, capability method results are opaque, and
there is no standard library to give them shapes. `belay check` reports holes
as incomplete rather than filling them. The proof gate is honest about its
fragment: integer claims and the `smt.` pack are decided; opaque verbs and
collection membership are UNKNOWN. Composite definition satisfiability,
lemma generalization, and the Lean-formalizable `--verdict` kernel are
reserved for later milestones.

## Quickstart

```sh
go test ./...                                    # lexer, parser, bodies, checker, formatter, errors, CLI
go vet ./...

go run ./cmd/belay fmt -w testdata/*.belay       # rewrite files canonically in place
go run ./cmd/belay parse testdata/report.belay    # {"file":...,"decls":3,"ok":true}
go run ./cmd/belay check testdata/report.belay    # parse + declaration + body checks
go run ./cmd/belay check testdata/holes.belay     # E_HOLE diagnostics, exit 2
go run ./cmd/belay proof testdata/proof_ok.belay  # PROVEN + VACUOUS, exit 0
go run ./cmd/belay proof testdata/proof_violation.belay  # E_COUNTEREXAMPLE, exit 2
go run ./cmd/belay proof testdata/proof_unknown.belay    # E_UNKNOWN, exit 3
go run ./cmd/belay proof --timeout 5s --verdict kernel.lean testdata/proof_calls_ok.belay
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
  cmd/belay/main.go          # CLI driver: fmt, parse, check, proof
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
  check/vc.go                # verification conditions and SMT-LIB2 translation
  check/z3.go                # Solver interface, z3 subprocess, model parser
  check/proof.go             # proof orchestration, laws, call obligations
  fmt/fmt.go                 # canonical formatter
  errors/errors.go           # structured errors, JSON, did-you-mean
  testdata/report.belay      # worked example 1: Apsis student report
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
- Cross-file capability requirements are recorded but not enforced. The proof
  gate consumes the per-function summary for single-file calls only; imported
  functions remain opaque.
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
