# Map

The ranked repo map — the agent's "where to read first" surface, generated from the Go tree and gate-enforced like the other generated docs.

`belay map` regenerates [docs/REPO-MAP.md](../../REPO-MAP.md), a ranked map of the module's Go packages: which packages the tree's entry points converge on, what each exports, and where an agent should start reading. It is a **generated artifact (Pattern C)**: never hand-edited; change the source and regenerate.

## The mechanical core

- **Pure function of the tree.** The same tree renders the same bytes — sorted keys everywhere, fixed-iteration scoring. Pinned by `TestRepoMapDeterministic` (two full regenerations must be byte-identical).
- **The door-rule seed.** Every `main` package is a door — `cmd/*`, the site generator — discovered by `go list ./...`, never a maintained list. Ranking is personalized PageRank over the in-module import graph (importers hand their rank to the packages they import; doors receive the teleport mass), so the shared packages the doors converge on rise to the top. Plain fan-in rides beside the score as the mechanical cross-check. With no doors the score degrades to plain fan-in — the documented fallback.
- **v1 boundary.** The map reads **Go source only** (`go list` for packages and imports, the std-lib `go/parser` for exported top-level symbols; methods fold into their receiver type). The Belay-language sources are a future extension, not v1 coverage — the map header states the boundary so a missing area reads as scope, not oversight.

## The budget

The map is token-budgeted (≤ 400 lines, ~4K tokens): the ranked tail truncates at the cap with an explicit line, never a silent cut. `TestRepoMapBudget` holds the artifact under the budget; `renderRankEntry` caps per-package symbol lists at 12 names with a `+N more` fold. The map is a routing surface, not an API reference.

## The gates

- `TestRepoMapGenerated` (in `cmd/belay/`, the `TestReferencesGenerated` pattern): the checked-in file must be byte-identical to `belay map --stdout`; stale fails closed.
- `TestRepoMapDeterministic`: same tree, same bytes, twice.
- `TestRepoMapBudget`: ≤ 400 lines, ≤ ~4K tokens.
- Public CI: the **`repo-map-drift`** job in `.github/workflows/ci.yml` runs `go run ./cmd/belay map --check` against the published tree, independently of the full suite — the named, greppable form of the same never-drift contract.

## Facts

- Regen: `go run ./cmd/belay map` (writes `docs/REPO-MAP.md`); `--stdout` prints; `--check` verifies without writing. Flags mirror `refs`.
- The map is Go-only, so it has **no diagnostics-then-refs ordering constraint** — but `refs` indexes `docs/*.md` *including* REPO-MAP.md, so landing work that shifts `cmd/belay/main.go`'s comment lines (the verb list) re-pins `docs/REFERENCES.md` line numbers; regen refs in the same commit.
- The verb's flags, dispatch, and usage live in `cmd/belay/map.go` and the one `switch` in `cmd/belay/main.go` (the cli block's house pattern).

**Maintained by:** the lane that lands work in this area updates this block in the same commit (the REFERENCES-drift-pin rule).
