# Belay

**Belay** (be-lay, the language, `belay-lang`) is a security-first,
agent-first programming language. The name is the climbing call that grants
permission because someone holds the rope: the language is that rope.
Constraints that hold, so agents climb harder.

This repository is the compiler. It is the **M2 implementation**: the surface
grammar, a hand-rolled lexer and recursive-descent parser, the canonical
formatter, structured JSON diagnostics, a bidirectional body checker with
capability parameters and typed holes, and a CLI that wires them together
(`fmt`, `parse`, `check`). There is no taint tracker, no cross-file capability
requirement checker, and no prover yet. Every one of those is later by design.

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

## Status: M2

| Piece | State |
|---|---|
| Lexer, parser for all six declaration forms | done |
| Parsed bodies: `let` bindings plus an implicit-return expression | done |
| Canonical formatter with round-trip guarantee | done |
| Structured errors (`E_PARSE`, `E_UNMATCHED_WORD`, `E_COLLISION`, `E_TYPE`, `E_HOLE`) | done |
| CLI driver: `fmt` (`-w`), `parse`, `check` | done |
| Route-name collision detection (`E_COLLISION`) | done |
| Bidirectional body checking: env, literals, `let`, symbols, calls | done |
| Capability parameters and effect recording (opaque results) | done |
| Typed holes (`...`) with expected types and in-scope candidates | done |
| Taint tracking, cross-file capability requirements, law proving | M3+ |
| VC generation and the z3 subprocess kernel | M3 |
| Laws and the VERBS registry as a proof gate | M4 |
| Routes, foreign harness, demo profile | M5 |
| Kernel-first self-hosting | M6 |

M1 made input parseable and errors machine-readable. M2 makes bodies mean
something: it checks the boring, simply-typed core locally, records the
capability effects a signature grants and a body uses, and turns `...` into a
question the compiler answers instead of a hole it guesses.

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

### `belay check` exit codes

Diagnostics are structured JSON on stderr. Exit 0 means the file checked
clean; exit 1 is an I/O failure; exit 2 is a program error. `E_HOLE` is a
program error with a distinct code: exit 2 means the program is *incomplete*
(a hole awaits an expression), which tooling can distinguish from a wrong
program (`E_TYPE`, `E_UNMATCHED_WORD`, `E_COLLISION`, `E_PARSE`).

### What does not exist yet

No taint tracking, no guard coverage, no cross-file capability requirement
checking, and no proofs. M2 body checking is deliberately small: bodies are an
operator-free expression language, capability method results are opaque, and
there is no standard library to give them shapes. `belay check` reports holes
as incomplete rather than filling them. Law claims are parsed, not proved.

## Quickstart

```sh
go test ./...                                    # lexer, parser, bodies, checker, formatter, errors, CLI
go vet ./...

go run ./cmd/belay fmt -w testdata/*.belay       # rewrite files canonically in place
go run ./cmd/belay parse testdata/report.belay    # {"file":...,"decls":3,"ok":true}
go run ./cmd/belay check testdata/report.belay    # parse + declaration + body checks
go run ./cmd/belay check testdata/holes.belay     # E_HOLE diagnostics, exit 2
```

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
  cmd/belay/main.go          # CLI driver: fmt, parse, check
  syntax/tok.go              # token kinds and keywords
  syntax/lex.go              # hand-rolled lexer with line/column tracking
  syntax/ast.go              # AST; body expressions; no positions in the tree
  syntax/parse.go            # table-free recursive descent + route-name checks
  syntax/body.go             # body parser, canonical body rendering, block sites
  check/check.go             # bidirectional body checker
  check/types.go             # semantic types, Unknown sentinel, unification
  check/env.go               # lexical scopes, symbols, candidates
  check/summary.go           # effects/calls summary (the M3 seam)
  fmt/fmt.go                 # canonical formatter
  errors/errors.go           # structured errors, JSON, did-you-mean
  testdata/report.belay      # worked example 1: Apsis student report
  testdata/verbs.belay       # registry acme/auth v0.4.1 + three composites
  testdata/laws.belay        # flagship + audit laws
  testdata/laws.expected.belay
  testdata/collision.belay   # two routes deriving student_report (E_COLLISION)
  testdata/holes.belay       # two typed holes: call argument and return (E_HOLE)
  testdata/type_mismatch.belay # String returned where Int is declared (E_TYPE)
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
from commit one, and a `--verdict` path is reserved from the start. Neither is
implemented yet.

## Honest limits of this milestone

- The formatter drops comments outside bodies, because the AST does not retain
  them.
- Body checking is M2-small: expressions are operator-free (a symbol, literal,
  atom, field, call, or hole), there are no block expressions, and capability
  method results are opaque `Unknown` until stdlib and foreign signatures
  exist.
- Cross-file capability requirements are recorded but not enforced: the checker
  writes a per-function summary (grants, effects, unresolved calls) that M3
  consumes.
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
