# Projection

The two-repo model, `scripts/refilter.sh` + `project-public.sh` (the loop), the identity ruling, and the standing invariant.

This block is the **public-flip** block: how this private development repo becomes the public `github.com/dfgoodfellow2/belay-lang` repo with a filtered history, and the standing invariant that governs every projection. The mechanism is `scripts/refilter.sh` (the filter) and `scripts/project-public.sh` (the full loop), with the identity scrub enforced by `scripts/scrub-scan.sh` and the `.mailmap` record.

## Load-bearing facts

- **The two-repo model.** The private source repo (this checkout) is only ever *read*; the public repo receives only *filtered* objects. The filtered clone (`/tmp/opencode/belay-refilter/clone` by default) is the projection's working tree, and only the owner's explicit flag pushes it.
- **The loop (`scripts/project-public.sh`).** Six fail-closed phases, each naming the phase on abort: (1) the filter (`refilter.sh` — the clone, the filter, all sweeps, the clone identity); (2) the gates in the clone (`go build ./...` then `go test -count=1 -timeout 30m ./...`, `--skip-tests` for smoke only); (3) the scrub gate (`scrub-scan.sh` green, EXIT=0); (4) the commit-map archival (identity verified as `The Belay Authors` *before* any commit); (5) the push — **explicit only** (without `--push` the exact owner commands are printed and the script exits 0); (6) the tag (only with `--tag vX.Y.Z`).
- **The identity ruling.** Every commit identity maps to `The Belay Authors <contact@belay-lang.dev>` — human and agent alike; the personal email and the vault path leave the *entire* public history (blobs, messages, and `%an/%ae/%cn/%ce`). The account name in a public GitHub URL is exempt (public by nature). `.mailmap` is the checked-in record of the same mapping.
- **The standing invariant.** **GitHub never holds pre-filter objects.** Every phase works on the freshly filtered clone; the push lands the filtered history fresh. There is no partial projection — either the loop reaches the ready state or it stops with the failing phase printed.

## House patterns

- **Re-run the proven recipe on the final tree at flip time.** The filtered clone stays the proof-of-recipe, never the source of truth; the recipe is an executable artifact checked into the repo, not prose in a design note.
- **The commit-map is archived so hash citations stay resolvable.** The filter's old-SHA → new-SHA map lands in `.redteam/public-launch/commit-map` in the clone, so the authority record's hash citations survive the rewrite.
- **A post-filter commit under the machine's default identity is the executed trap.** Verify the clone identity before any commit inside the loop.
- **The identity-audit workflow is red-today, by design.** It is the enforcement of the re-filter ruling in the private repo, and turns green only after the flip sequence completes.

**Maintained by:** the lane that lands work in this area updates this block in the same commit (the REFERENCES-drift-pin rule).
