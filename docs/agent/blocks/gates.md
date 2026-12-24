# Gates

The ladder a change must climb before it is "done" — build, tests, the corpus, vet, and the drift pins.

This block is the **definition of green**. When a lane says "green", it means this ladder; when a lane says "red", it names the rung that failed. The gates are run from the repository root, in this order, and a red rung stops the climb — the lane fixes the failing rung before advancing. The gate commands are the same ones the CI workflows and `scripts/project-public.sh` run, so a local green is the same green the public repo enforces.

## The ladder

1. **`go build ./...`** — the whole module compiles. First, because it is the cheapest total check.
2. **`go test -count=1 -timeout 30m ./...`** — every package test. The `-timeout 30m` matters: the C backend's tests (ASan harnesses, differential parity, the compile tier) are slow and will exceed Go's default 10m timeout on a cold cache. This rung *includes* the drift pins and the generated-doc parity tests.
3. **`go vet ./...`** — the static-analysis pass.
4. **`go run ./cmd/belay test`** — the red-team corpus, **172/172 pinned verdicts** (the count grows; the README and this block state it, and they must agree — pinned by `cmd/belay/corpus_count_pin_test.go`, which re-counts the sidecars and refuses doc drift). The corpus is the verdict oracle: every fixture carries a human-owned `.belay.expect` sidecar pinning its verdict, so a verdict change is a hard failure, not a warning.
5. **`go run ./sitegen`** — the site builds clean and `public/llms.txt` emits (a docs/drift failure fails the build, never publishes a stale page).

## The full-suite rule (shared-surface increments)

The ladder is `./...` — the **whole module** — and a package subset is not a green run. An increment that touches anything the `cmd/belay` pins reference — `docs/`, `sitegen/`, the red-team corpus (`.redteam/`, `testdata/redteam/`), or a shared runtime surface (`interp/`, `backend/`, `errors/`) — runs the **full suite** (`go test -count=1 -timeout 30m ./...`), not a package subset. The reason is concrete: `TestSkillsSnippets` and `TestReferencesGenerated` live in `cmd/belay/`, and a lane that runs `go test ./backend/ ./sitegen/` never sees them. Executed finding (2026-12-21, the body-binder catch-up's increments 2–3): increment 2 flipped `E_BUILD` on body routes — `docs/SKILLS.md`'s build snippet went stale (it pinned the old exit-2 refusal) and only the owner's projection caught it; increment 3 struck GRAMMAR lines and left `docs/REFERENCES.md` stale with the regen never committed — both aborts were fail-closed (the projection refused to claim green), so the design worked, but the misses were the gate list's, not the tests'. If an increment cannot afford the full suite (~800s, `backend/` dominates), it is too big to land — split it, or name the subset risk in the increment's report and let the next full-suite gate absorb it.

## Drift pins (diagnostics-then-refs)

Three docs are **generated**, and a test fails if any is stale:

- `go run ./cmd/belay diagnostics --markdown` → `docs/DIAGNOSTICS.md` (the E-code reference, from the errors registry).
- `go run ./cmd/belay refs` → `docs/REFERENCES.md` (the citation index, from Go comments + `docs/*.md`).
- `go run ./cmd/belay map` → `docs/REPO-MAP.md` (the ranked, door-seeded repo map, from the Go tree; deterministic, token-budgeted — see the map block). Its public regen-check is the named `repo-map-drift` job in `ci.yml`, which runs `belay map --check` against the published tree independently of the full suite; `TestRepoMapGenerated`/`TestRepoMapDeterministic`/`TestRepoMapBudget` pin it in-suite.

**Regen order is diagnostics-then-refs**: `refs` indexes `docs/*.md`, which *includes* `DIAGNOSTICS.md`, so refs must run after diagnostics to index the fresh content. When a change adds an E-code or a rule citation, regen diagnostics first, then refs, then re-run the tests. Never hand-edit either file — change the source and regenerate.

## The -race rung (the concurrency arc's witness)

The concurrency arc's posture is evidence-backed, so the race detector is a NAMED rung, not an optional extra: the concurrent surfaces — the serve door's gate/store/login-budget pins, the concurrent-serve harness (`serve_concurrent_test.go`, the program-identity pin), and the runloop trace-equivalence pin — run green under `-race` with **zero data races**. A box that cannot run the whole suite under the detector concurrently (the ASan+race peak) runs it with `-p 1` — serial packages, same coverage. A new concurrent surface lands with its race witness in the same commit; a race report is a red rung, never a fix-up note.

## Cross-platform

The `GOOS` matrix is the honest-platform story, not a uniform promise: **linux** is full (Landlock foreigns, `openat2` fs-real, the termios tty prompt); **darwin** gets the fs-real gate and the tty prompt via TIOCGETA/TIOCSETA; **windows** fails closed where the OS cannot prove the confinement (no race-proof path resolution, no echo-off tty) — `interp/fsreal_windows.go` and `interp/osconfine_windows.go` refuse loudly rather than pretend. The build tags live in `interp/fsreal_{linux,windows,other}.go`, `interp/osconfine_*.go`, and `cmd/belay/prompt_{linux,darwin,other}.go`.

## The backend-timeout note

`go test ./...` needs `-timeout 30m` specifically because `backend/` compiles and runs real C (cc/gcc/clang) and ASan under the differential/parity harness. A lane that runs `go test ./...` without the timeout and sees a timeout is not broken — it hit the default limit. `scripts/project-public.sh` already bakes the timeout into its phase-2 test gate.

## The corpus + verdict-diff story

The corpus is not just "tests pass". The **verdict-diff gate** (`.github/workflows/verdict-diff.yml`) runs the corpus on every push, every PR, and a nightly cron, and diffs the JSON verdict artifact against the previous day's. Any verdict change — a fixture that newly passes or newly fails — fails the run loudly. This is the enforcement of P3 ("no silent security regressions"), and the corpus's `.expect` sidecars are the human-owned pin that makes `belay test` itself the verdict oracle.

**Maintained by:** the lane that lands work in this area updates this block in the same commit (the REFERENCES-drift-pin rule).
