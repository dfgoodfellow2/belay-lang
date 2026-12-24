# Agent index

Belay is a security-first, agent-first backend language — the review unit is the signature: checked, pinned, runnable, never "trust the diff".

Module path: `github.com/belay-lang/belay` (go.mod); the repository is `github.com/dfgoodfellow2/belay-lang`.

This is the **router**. It does not teach; it tells a lane which block to read for its role, and where the deep docs live. One routing level: read this, read your role's blocks, read the deep docs only when the work calls for them.

## Role → read

| role | read |
| --- | --- |
| checker-fix | discipline, gates, checker, current |
| docs | discipline, site, current |
| db / pack work | discipline, db, packs, current |
| red-team | discipline, redteam, gates, current |
| release / projection | discipline, projection, gates, current |
| map / tree-surface | discipline, map, gates, current |
| new-agent onboarding | discipline, current — then the tour and the golden path |

## Blocks

- [discipline](agent/blocks/discipline.md): The house rules for how work lands — incremental-write, explicit git add, the resumable chain, the step budget, STOP-after-increment, provenance.
- [gates](agent/blocks/gates.md): The gate ladder — build, tests, the corpus at 182/182 pinned verdicts, vet, the drift pins, the GOOS matrix, the backend-timeout note.
- [checker](agent/blocks/checker.md): The law/proof machinery — the fixpoint, the vacuity rule, guard handling, taint and the sinks, the refusal shapes.
- [db](agent/blocks/db.md): The RowStore seam, ScratchDB vs the foreign child, the insert path, the engine seam.
- [secrets](agent/blocks/secrets.md): The sealed store, era discrimination, the anti-oracle, the tty rule.
- [packs](agent/blocks/packs.md): Pack/v1, the manifest hash enforcement, the three-pin story, the engine-pack format.
- [backend](agent/blocks/backend.md): The C backend — emit/monomorph naming, the parity harness, the platform matrix.
- [cli](agent/blocks/cli.md): The verbs, the flag-ordering rule, the source-positional rule, the refusal shapes.
- [redteam](agent/blocks/redteam.md): The method — probes → findings → fixtures — the severity policy, AUDITS.md, the scrub-gate identity rules.
- [site](agent/blocks/site.md): Sitegen in-repo, the gates in the suite, the llms.txt emission, Pages/deploy.
- [projection](agent/blocks/projection.md): The two-repo model, refilter + project-public, the identity ruling, the standing invariant.
- [map](agent/blocks/map.md): The ranked repo map — the door-rule seed, the PageRank-over-imports ranking, the determinism contract, the token budget, and its three gates plus the `repo-map-drift` CI job.
- [current](agent/blocks/current.md): The living block — today's state; rewritten at each arc start/end by the orchestrator.

## Docs

- [RULES.md](RULES.md): the nine design rules (the pillar key) and the governance monotonicity family.
- [REFERENCES.md](REFERENCES.md): generated — where each rule and milestone is cited in code and docs (`go run ./cmd/belay refs`).
- [REPO-MAP.md](REPO-MAP.md): generated — the ranked, door-seeded map of the module's Go packages, a pure function of the tree (`go run ./cmd/belay map`).
- [DIAGNOSTICS.md](DIAGNOSTICS.md): generated — every stable E-code and its exit class (`go run ./cmd/belay diagnostics`).
- [BUILTINS.md](BUILTINS.md): generated — the built-in verbs and primitives (`belay verbs --markdown`).
- [GRAMMAR.md](GRAMMAR.md): the normative grammar and arc decisions — the truth.
- [TOUR.md](TOUR.md): a working, pinned reading log through the showcase program — the worked path.
- [SKILLS.md](SKILLS.md): the agent-facing golden path — complete, machine-checked programs.
- [HISTORY.md](HISTORY.md): the milestone record, M1 through AUTH-1; the working record after AUTH-1 continues in [.redteam/AUDITS.md](../.redteam/AUDITS.md).
- [DEPLOY.md](DEPLOY.md) / [FRONTEND.md](FRONTEND.md) / [MIGRATIONS.md](MIGRATIONS.md) / [VENDORED.md](VENDORED.md): the deployment, frontend-pairing, migration, and vendored-base guides.

## Maintenance rule

The **drift-pin rule**: the lane that lands work in an area updates that area's block in the same commit. This router changes **only** when a block is added or removed — never for area content; the blocks hold that. The blocks are the single source of per-area truth, the router is the single routing level.

## Deep docs — read on demand, not at start

- **GRAMMAR.md** is the truth (the normative grammar and arcs).
- **TOUR.md** is the worked path (a pinned program you read).
- **SKILLS.md** is the golden path (the machine-checked field guide).

Read the block for your role first; open these only when the work reaches the construct in question.
