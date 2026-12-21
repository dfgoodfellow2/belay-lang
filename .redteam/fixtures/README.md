# Red-team fixture corpus (raw attack probes)

These are the agent-authored attack programs behind the findings in
`../findings-*.md`. Each file is a standalone Belay source file that
demonstrates (or fails to demonstrate) a specific unsoundness in the
checker, the proof gate, the seam, or the spec tooling.

## Two corpora, two jobs

| Path | Shape | Purpose |
| --- | --- | --- |
| `testdata/redteam/` | `.belay` + `.belay.expect` sidecars | The curated regression corpus executed by `belay test --corpus testdata/redteam`. Every fixture has an expected outcome so CI can pin it. |
| `.redteam/fixtures/` (here) | plain `.belay` files | The raw probe set as written during red-team waves. No sidecars: a probe's intent lives in its header comment and in the finding that cites it. |

Probes graduate to `testdata/redteam/` with an `.expect` sidecar once the
fix lands and the behavior is pinned. Do not "fix up" a file here to make
the suite pass — these record what the attacker actually wrote.

## Do not move or rename

150 references in `../findings-*.md` point at exactly these paths
(`.redteam/fixtures/<name>.belay`). The top level stays flat so those
citations stay valid; the one exception is `waves/`, the wave-archive probes
kept as historical raw material — those live under it because the findings do
not cite them by flat path. Add new probes here with a fresh family prefix
instead of introducing subdirectories.

## Families

| Prefix | Count | Focus |
| --- | --- | --- |
| `a*` | 16 | Checker / VC-generation soundness and panics: parenthesized literals reaching unchecked type assertions, division by zero through `law` / `let` / `requires`, contradictory `requires` (composite vs. Ordered laws), foreign result and parameter type confusion, `List<T>` builtin over-generality (`join`, `sum`). |
| `s*` | 17 | Spec tooling and contract surface: `belay migrate` against M19 module headers / `use` imports / dotted and arithmetic operands; composite definition-time validation (unsatisfiable, core-verb collision); M18a capability argument typing; unmatched contract verbs degrading the proof gate; M20 compound claims and `Ordered` name reservation. |
| `g*` | 65 | Generic-taint laundering and contract-claim bypasses: tactics that keep `Tainted<T>` flowing into clean parameters, field and sibling-update invariant bypasses, vacuous partition field claims, capability/struct smuggling, integer-overflow and duplicate-key unsound proofs. |
| `kimi*` | 9 | Wave-2 panel probes from the kimi review: arity, legacy capability taint, negated field guards, partition type confusion, enum/record printing, route taint laundering, sibling-update invariants, unary negation wrap. |
| `m_*` | 2 | `m_caller.belay` / `m_generic.belay`: a two-module pair for cross-module call and `use` behavior; keep them side by side, the caller imports `m_generic`. |

`probe.txt` is a stray one-word artifact from a manual capability probe, not
a Belay source file. It is tracked in the repository (it ships with the
corpus, so public clones see it too); it is kept only because the corpus
snapshot should match what the waves actually ran against. Delete it whenever
convenient — nothing cites it.

## Running a probe

```sh
# parse + declaration/body checks (exit 2 on a program error)
go run ./cmd/belay check        .redteam/fixtures/a03_div_zero_law.belay

# generate VCs and decide them with z3 (exit 3 = Unknown, not a proof)
go run ./cmd/belay proof        .redteam/fixtures/a03_div_zero_law.belay

# spec tooling
go run ./cmd/belay migrate -w   .redteam/fixtures/s01_migrate_module_header.belay

# gym execution
go run ./cmd/belay run          .redteam/fixtures/g01_generic_taint_launder.belay
```

Exit codes are load-bearing: `0` success, `1` I/O, `2` program error,
`3` undecided proof, `4` runtime stop in the gym. A probe that exits `0` on a
path the finding claims is unsound is the bug, not a passing test.

## Known gaps

Three findings cite a `.redteam/fixtures/harness` directory that was never
committed here (out-of-process foreign harness inputs). The harness itself
lives in Go (`cmd/belay`, `foreign`); recreate the fixtures from the finding
if a reproducer is ever needed again.
