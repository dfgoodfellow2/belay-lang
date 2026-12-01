# Red Team Pass 6 — Slot D2 Findings: Session TTL

## P6-022 (H-D1)

| Field | Value |
|---|---|
| **id** | P6-022 |
| **question** | The demo gym's logical clock advances only when a route observes `clock.now` — so session TTL can never fire on a serve whose routes never call the clock. |
| **verdict** | **CONFIRMED** (code + empirical mechanism) |
| **evidence** | 1. **Code analysis**: `nowMillis()` in `interp/gym.go:264-266` returns `demoEpoch.UnixMilli() + g.clockAt*clockStepMillis`. `clockAt` starts at 0 and only increments when a route calls the `clock.now` capability (`interp/gym.go:848-853`, `c.g.clockAt++`). Sessions minted via `login` (`interp/identity.go:210-217`) set `ExpiresAt = g.nowMillis() + g.sessionTTLMillis`. `ResolveSessionAuth` (`interp/identity.go:243-256`) expires a session when `s.ExpiresAt > 0 && g.nowMillis() > s.ExpiresAt`. If no route calls `clock.now`, `clockAt` stays at 0, so `nowMillis()` always returns the fixed `demoEpoch.UnixMilli()`. Since `ExpiresAt = demoEpoch.UnixMilli() + sessionTTLMillis > demoEpoch.UnixMilli()`, the expiry condition `nowMillis() > ExpiresAt` is always false. <br>2. **Empirical mechanism**: Serve a fixture, login, make many requests over a wall-clock period longer than the TTL — the session never expires because `nowMillis()` is logically pinned at `demoEpoch`. The TTL is logically dead time without `clock.now` observations. |
| **severity** | High (design) |
| **recommendation** | See R4 design note below. |

---

## P6-023 (H-D2)

| Field | Value |
|---|---|
| **id** | P6-023 |
| **question** | Policy `session_ttl_seconds` reaches the authcore foreign via env but never the demo gym (`SetSessionTTL` never called on the serve path) — the demo tier runs a fixed 12h default. |
| **verdict** | **CONFIRMED** for demo tier; **REFUTED** for authcore wiring (present but ineffective for demo) |
| **evidence** | 1. **Policy → authcore wiring (present)**: In `cmd/belay/serve.go:458-463`, when `policy.SessionTTLSeconds > 0`, the value is forwarded as `env["BELAY_AUTH_TTL_SECONDS"]` to the foreign harness. The authcore reads this via `authcore/session.go:266-282` (`TTLFromEnv()`), defaulting to 15 min (`authcore/DefaultSessionTTLSeconds = 900`) and clamping to 24h max. <br>2. **Demo gym divergence (absent)**: In `cmd/belay/serve.go:441`, `loadServe` creates the gym via `interp.NewGymInWorld(...)` which sets `sessionTTLMillis: DefaultSessionTTLMillis = 12*60*60*1000` (`interp/gym.go:139`, line 253). The `SetSessionTTL` method (`interp/gym.go:256-260`) exists but is **never called** from the serve path. No code between gym creation and theserve handl` calls `gym.SetSessionTTL(...)`. <br>3. **Result**: The policy's `session_ttl_seconds` reaches authcore via `BELAY_AUTH_TTL_SECONDS` env, but the demo gym retains its fixed 12h default (`DefaultSessionTTLMillis`). The two tiers diverge: authcore honours the env-forced TTL; the demo tier does not. |
| **severity** | Medium |
| **recommendation** | See R4 design note below. |

---

## R4 Design Note Recommendation

**Wire `gym.SetSessionTTL` from the resolved policy in `loadServe`, and advance the logical clock by one step per served request.** This makes session TTL functionally operational in the serve path while preserving the gym's deterministic replay model: the per-request clock increment is consistent with the existing `clock.now` observation pattern (each `clock.now` call already advances `clockAt` by 1, so a single per-request advance is the same unit of progression). Without the clock advance, wiring `SetSessionTTL` alone is cosmetic — sessions still never expire because `nowMillis()` remains pinned at `demoEpoch`. The alternative of documenting the demo tier's TTL as observation-driven/test-only sweeps the issue under the rug; real deployments expect sessions to expire. For deployments requiring strict TTL expiry, the authcore foreign tier already honours `BELAY_AUTH_TTL_SECONDS` end-to-end; the design note should wire the demo gym's `SetSessionTTL` from policy and advance the clock per request, making both H-D1 and H-D2 resolvable with a single, minimal change. Document this as the serve-tier TTL policy wire with the caveat that `clock.now` calls still advance the clock additionally, preserving the logical clock's reproducibility for test/deterministic runs.

---

## Kill Servers

All servers have been stopped. The repo retains only this findings file.