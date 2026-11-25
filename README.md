# Belay

**Belay** (be-lay, the language, `belay-lang`) is a security-first,
agent-first programming language. The name is the climbing call that grants
permission because someone holds the rope: the language is that rope.
Constraints that hold, so agents climb harder.

This repository is the compiler. It is the **M1 implementation**: the surface
grammar, a hand-rolled lexer and recursive-descent parser, the canonical
formatter, structured JSON diagnostics, and a CLI that wires them together
(`fmt`, `parse`, `check`). There is no type checker, no prover, and no code
generation yet. Every one of those is later by design.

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

## Status: M1

| Piece | State |
|---|---|
| Lexer, parser for all six declaration forms | done |
| Canonical formatter with round-trip guarantee | done |
| Structured errors (`E_PARSE`, `E_UNMATCHED_WORD`, `E_COLLISION`) | done |
| CLI driver: `fmt` (`-w`), `parse`, `check` | done |
| Route-name collision detection (`E_COLLISION`) | done |
| Name resolution, type checking, capabilities, taint | M2+ |
| VC generation and the z3 subprocess kernel | M3 |
| Laws and the VERBS registry as a proof gate | M4 |
| Routes, foreign harness, demo profile | M5 |
| Kernel-first self-hosting | M6 |

The M1 milestone is the cheapest, highest-value slice for the agent loop:
every later rejection depends on parseable input and machine-readable errors.

### What works today

- `syntax` lexes and parses: `fn`, `route`, `foreign`, `verb`, `law`, `scope`,
  plus the `registry` file pragma.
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
  check` parses and reports route names that expand to the same function
  (`E_COLLISION`).

### What does not exist yet

No semantics. No symbol resolution. No arity checking. No type checking, no
capability checks, no taint flow, no guard coverage, no proofs. Function bodies
are captured as opaque, brace-balanced text. `check` is only parse plus
declaration-time route-name collision detection; it does not yet check types.

## Quickstart

```sh
go test ./...                                    # lexer, parser, formatter, errors, CLI
go vet ./...

go run ./cmd/belay fmt -w testdata/*.belay       # rewrite files canonically in place
go run ./cmd/belay parse testdata/report.belay    # {"file":...,"decls":3,"ok":true}
go run ./cmd/belay check testdata/*.belay        # parse + route-name checks
```

`fmt` reads stdin when no files are named. Diagnostics are written as
structured JSON to stderr: exit 1 is an I/O failure, exit 2 is a parse error,
a route-name collision, or bad usage. Because canonical formatting is
comment-dropping outside bodies, `fmt -w` on a commented fixture rewrites it
to its canonical (comment-free) form.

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
  syntax/ast.go              # minimal AST; no positions in the tree
  syntax/parse.go            # table-free recursive descent + route-name checks
  fmt/fmt.go                 # canonical formatter
  errors/errors.go           # structured errors, JSON, did-you-mean
  testdata/report.belay      # worked example 1: Apsis student report
  testdata/verbs.belay       # registry acme/auth v0.4.1 + three composites
  testdata/laws.belay        # flagship + audit laws
  testdata/laws.expected.belay
  testdata/collision.belay   # two routes deriving student_report (E_COLLISION)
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
implemented in M1.

## Honest limits of this milestone

- The formatter drops comments outside bodies, because the M1 AST does not
  retain them.
- A foreign declaration is single-signature; the design's multi-row auth
  foreigns arrive with the M5 harness.
- The canonical "named arguments at arity >= 3" rule cannot be enforced until
  verb signatures are resolvable; M1 preserves the author's argument form.
- `docs/GRAMMAR.md` records every production the one-page spec left implicit
  and every ambiguity resolved on first contact with the worked examples.

## Related prior art

Bend 2 (laws and proofs, but no capability model), Swift (stable ABI and
runtime safety), Go (canonicalism, boring tooling, fast builds), Rust (type
system discipline), Dafny (auto-verifiable fragments), Unison
(content-addressed code). The design note has the full comparison.
