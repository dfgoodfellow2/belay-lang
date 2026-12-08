# Pass 8 — B5: the cheap confirmations (settling the SUSPECTEDs)

Repo `Personal/belay` @ `612e662`; probe harness + fresh binary under /tmp/opencode/pass8-b5/. Repo untouched; nothing staged.

| Item | Verdict | Evidence |
|---|---|---|
| **P8-S2-2 (route shadow via `as`)** | **SETTLED: CONFIRMED, Medium — consumer-first** | In-process: routes `[app_admin, pack_admin]`, `GET /admin -> 1` (consumer wins); pack-vs-pack `[auth_admin, billing_admin]`, `-> 111` (lexicographically first admitted pack wins). OUT-OF-PROCESS corroboration: real `belay serve` + curl `/admin` → HTTP 200 body `1`, banner `2 routes, 2 public`. Impact: the pack's same-path route silently never serves (unreachable, evaded E_COLLISION) — not a smuggled takeover. Fix stays B1-adjacent: `(method, path)` project-wide uniqueness. |
| **P8-S2-4 (type-annotation exposure)** | **SETTLED: CONFIRMED — general M19 gap, Low** | The ordinary `use mod` control is equally GREEN — the unexposed-type-in-applied-annotation gap is not pack-specific. Fix belongs to a general M19 type-position exposure pass (named future), not B1. |
| **Law-capture** | **SETTLED: no silent capture** | Consumer re-declares `route_binds_identity` → `E_COLLISION` naming BOTH provenances (`acme/auth@v0.1.0 (module auth, acme/auth/src/auth.belay)` and consumer `app.belay:5:1`). No capture: the collision is fatal. |
| **Principal forge** | **CONFIRMED: E_IDENTITY_FORGE** | `principal-forge`/`principal-forge-bare` → `E_IDENTITY_FORGE` ("`Principal` cannot be constructed; minted only by `identity.login`/`identity.bind`"). Caveat: the runs also emitted an orthogonal E_FOREIGN (ungranted foreign) because the fixture pinned only the pack; the grant-isolated rerun is NOT VERIFIED (the forge verdict itself stands on the pre-edit run). |
| **Foreign hash mismatch** | **CONFIRMED: honest gate** | Granting a different declaration hash under `go.google_oauth` → `E_FOREIGN` printing BOTH hashes (declared `971d4785…3049` vs pinned `abab…ab`), hint "a grant binds the audited declaration, not just its name". Correct-grant control GREEN. |

## New finding
- **P8-B5-1 | Info/Low | CONFIRMED (source-verified)** — `Project.VerbParams` is LAST-writer-wins (`construct/load.go:82-84`, no first-wins guard) while pack sources append after consumer sources (`check/project.go:203-209`); on a verb-name collision the PACK's parameter names overwrite the consumer's, though E_COLLISION calls the consumer "first declared". `check/namedarg.go:28` reads this table, so named-arg validation uses the pack's list. Not exploitable (collision is fatal) but a construct-layer inconsistency; aligns with P8-S3-2. Fix: first-wins guard or collision-time table freeze.

## Digest
1. P8-S2-2 settled: consumer-first in-process AND through the real serve door — Medium, silent unreachable pack route.
2. Pack-vs-pack: lexicographic-first admitted pack wins the path.
3. P8-S2-4 settled: general M19 type-position gap (control green) — named future, not B1.
4. Law-capture: E_COLLISION names both provenances — no silent capture.
5. BUT the merged VerbParams table is pack-wins (P8-B5-1, last-writer-wins) — inconsistency to fix with B1b/B3.
6. Principal forge: E_IDENTITY_FORGE confirmed (minted only by identity.login/bind).
7. Foreign hash mismatch: honest dual-hash refusal; correct-grant control green.
8. Register updates: S2-2 → CONFIRMED Medium; S2-4 → CONFIRMED general; P8-B5-1 added.
9. Grant-isolated forge rerun: NOT VERIFIED (orthogonal E_FOREIGN noise in the fixture).
10. Repo untouched; nothing staged.
