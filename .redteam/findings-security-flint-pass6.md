# Pass 6 — Lane D findings (flint, slot D1, H-D1…H-D6 coverage)

- lane: D — taint, login, TTL, and grants
- slot: D1 (`opencode-go/iceman-contributor-free` pairing lane; second opinion lane D2 = `beam-free`)
- HEAD: `7067962` (P6-B1/B2 fixes included; freshest truth to probe)
- Built binaries: `/tmp/opencode/belay`, `/tmp/opencode/belay-auth-core` (from `./cmd/belay`, `./cmd/auth-core`)
- Probe outputs: `/tmp/opencode/d1-serve.out`, `/tmp/opencode/d1-serve.err`, `/tmp/opencode/d1-noenforce.out/.err`, `/tmp/opencode/d1-authcore.out/.err`
- Method: build → `belay serve --listen 127.0.0.1:8099 testdata/identity/serve_gym.belay` (granted policy) → curl probes (login, brute force, auth'd scoped read, governed flags)
- Servers killed at end of slot; no repo source edits, no commits, no pushes.

## Findings

### P6-D-001 — H-D1 (gym logical clock never advances in serve; TTL never fires)

- id: P6-D-001
- lane: D
- hypothesis: H-D1 — the gym's logical clock never advances in serve, so the session TTL never fires.
- verdict: CONFIRMED (demo tier, serve path)
- evidence:
  - Code: `interp/gym.go:21-24` (`demoEpoch`, `clockStepMillis=1000`); `interp/gym.go:262-266` (`nowMillis` reads `demoEpoch + clockAt*clockStepMillis` **without** advancing); `interp/gym.go:848-858` (`callClock` is the **only** place `clockAt` advances); `interp/gym.go:215` (`login` mints `ExpiresAt = g.nowMillis() + g.sessionTTLMillis`).
  - Serve path: `cmd/belay/serve.go` handler/run never observes the clock; `testdata/identity/serve_gym.belay` declares no clock-using route.
  - Empirical: served fixture → login → session minted at `demoEpoch + 12h`; no route observes `clock.now`, so the logical clock stays frozen and `ExpiresAt` can never come due during the serve process → TTL never fires.
- severity: High (design)
- smallest repair: DESIGN NOTE FIRST per user ruling R4 (2026-11-30) — the determinism thesis is at stake. Options: (a) have the serve runtime advance/refresh the logical clock per request, or (b) document the demo tier's TTL as test-only and keep the logical clock observation-driven.

### P6-D-002 — H-D2 (`SetSessionTTL` never called from policy on the serve path; demo vs authcore TTL divergence)

- id: P6-D-002
- lane: D
- hypothesis: H-D2 — `SetSessionTTL` is never called from policy on the serve path; authcore consumes the forwarded TTL env but the demo gym tier uses its 12h default; verify both tiers and where they diverge.
- verdict: CONFIRMED for the demo tier; REFUTED (wiring present) for the authcore tier.
- evidence:
  - Demo tier: `cmd/belay/serve.go:458-463` forwards `policy.SessionTTLSeconds` → env `BELAY_AUTH_TTL_SECONDS` only for the authCore-backed foreign; `cmd/belay/serve.go` never calls `gym.SetSessionTTL`. `interp/gym.go:139` fixes `sessionTTLMillis: DefaultSessionTTLMillis` (12 h, `interp/gym.go:253`) in `NewGymInWorld`; only tests call `SetSessionTTL` (`interp/gym.go:255-259`).
  - Authcore tier: `authcore/session.go:31` (`SessionTTL=15min`), `:59` (`MaxSessionTTL=24h`), `TTLFromEnv` (`:266-282`) reads `BELAY_AUTH_TTL_SECONDS`; `cmd/auth-core/main.go:97,128` pass `authcore.TTLFromEnv()` into login/oidc. Serve forwards the policy value when > 0 (`cmd/belay/serve.go:452-463`).
  - Divergence: demo gym tier = 12h default, policy override unreachable; authcore tier = sealed 900 s default (15 min) / policy override honored via env.
- severity: Medium
- smallest repair: fold into the single R4 design note — wire `gym.SetSessionTTL` from the resolved policy on the serve path (demo tier), and/or document the demo tier's test-only TTL loudly; keep authcore env forwarding as the production path.

### P6-D-003 — H-D3 (no login throttle/lockout — brute-force feasibility)

- id: P6-D-003
- lane: D
- hypothesis: H-D3 — no login throttle/lockout; brute-force the seeded logins over the wire.
- verdict: CONFIRMED
- evidence:
  - Probes: 23 failed-login attempts over the wire against the served fixture → all returned verbatim `401 {"status":401,"error":"AuthError.denied"}`; after failures, correct credentials (`student@demo.belay` / `demo-student`) still authenticated (HTTP 200, new `Set-Cookie: belay_session=…; Path=/; HttpOnly; SameSite=Lax`) → no lockout/attempt budget engaged.
  - Code: `interp/identity.go:196-219` (`login`: constant-time compare over all seeded users, session mint, no throttle); `cmd/belay/serve.go` handler path applies no rate limit.
- severity: Medium
- smallest repair: add a login attempt budget (mechanical fix); note the design vocabulary already has the hook (`at_most` / `public_write` iteration arc) for consuming it without a new policy mechanism.

### P6-D-004 — H-D4 (seeded credentials live on any served fixture)

- id: P6-D-004
- lane: D
- hypothesis: H-D4 — the seeded credentials are live on any served fixture.
- verdict: CONFIRMED (by design, demo tier)
- evidence:
  - Probe: successful seeded login → session → authed scoped read `200 Row{id: 1, name: "Ritchie", …}`.
  - Code: `interp/identity.go:33-40` (`SeededUsers` — fixed demo table, emailed as "test credentials, not secrets").
- severity: Low
- smallest repair: doc note that demo credentials are test-tier only; production tier requires the `go.auth_core` foreign (authcore) — the authcore-over-serve probe could not be completed in this slot (fixture world resolution E_WORLD).

### P6-D-005 — H-D5 (Tainted<Int>/Tainted<Bool>/union-typed params bypass clean-String E_TAINT)

- id: P6-D-005
- lane: D
- hypothesis: H-D5 — `Tainted<Int>`/`Tainted<Bool>`/union-typed params bypass the clean-String E_TAINT rule.
- verdict: REFUTED
- evidence:
  - Code: `check/scope.go:791-804` (`routeParamCleanString` flags clean `String` params **including union alternatives**); `interp/route.go:217-254` (`bindRequestValue`), `:266-271` (`requestType` unwraps `Tainted<T>`), `:275-288` (`isTaintedType` unions); `errors/errors.go:966-978` (`RouteParamTaint`).
  - Design: typed params (`Int`, `Bool`) parse from the request and need no taint mark; unions are refused at bind as "not request-bindable".
- severity: — (no crack)
- smallest repair: none — no bypass found; closed.

### P6-D-006 — H-D6 (serve enforces --listen but maybe not the other governed grants)

- id: P6-D-006
- lane: D
- hypothesis: H-D6 — serve enforces `--listen` but maybe not the other governed grants; probe each governed flag's enforcement on the serve path.
- verdict: REFUTED
- evidence:
  - Probes (all against `belay serve --listen … testdata/identity/serve_gym.belay`, granted policy):
    - No `--listen` → `belay serve: --listen HOST:PORT is required …`, exit 2.
    - `--listen 0.0.0.0:8098` → `belay serve: --listen "0.0.0.0:8098" is not a loopback address; v1 refuses a public bind …`, exit 2.
    - `--fs-real` → `flag provided but not defined: -fs-real`, exit 2.
    - `--as student` → `flag provided but not defined: -as`, exit 2.
    - `--foreign-env FOO` (unset) → `belay serve: --foreign-env FOO: not set in the environment`, exit 2.
    - `--no-enforce` (granted) → serve started (`serve: listening on http://127.0.0.1:8098 …`).
  - Code: `cmd/belay/serve.go:344-357` — `governed := []string{"--listen"}` plus conditionally `--allow-unaudited-trusted` / `--foreign-env` / `--no-enforce`, each passed through the same `enforcePolicy` gate used by `run`.
- severity: — (no crack)
- smallest repair: none found on the flag surface; keep the single-conjunction behavior as regression-pinned.

## Open questions / residue (→ Phase B)

- The production authcore tier over `belay serve` could not be exercised in this slot: serving `testdata/identity/auth_core.belay` with `--foreign go.auth_core=/tmp/opencode/belay-auth-core` failed pre-serve with `E_WORLD-1` (`DbReadCapability` not provided by world `demo`; fixture declares world `apsis_web` with `fs_root: "./data"`). The **production-tier TTL-over-serve path therefore remains UNDECIDED** — scoped Phase-B follow-up.

## Verdict summary (Lane D)

| ID | Hypothesis | Verdict |
|---|---|---|
| P6-D-001 | H-D1 logical clock never advances in serve → TTL never fires | **CONFIRMED** (High, design) |
| P6-D-002 | H-D2 `SetSessionTTL` never called from policy on serve (demo vs authcore TTL divergence) | **CONFIRMED** (demo) / wiring-refuted (authcore) (Medium) |
| P6-D-003 | H-D3 no login throttle/lockout | **CONFIRMED** (Medium) |
| P6-D-004 | H-D4 seeded credentials live on served fixture | **CONFIRMED** (Low, by design) |
| P6-D-005 | H-D5 tainted-typed/union param bypass of clean-String E_TAINT | **REFUTED** |
| P6-D-006 | H-D6 serve governed-flag enforcement gap | **REFUTED** |
| — | Authcore-tier-over-serve TTL probe | **UNDECIDED** (fixture/world resolution failure; Phase B)
