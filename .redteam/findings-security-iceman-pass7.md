# Findings — security-iceman-pass7 (Lane D: cross-cutting surfaces)

- **Agent/model**: `agent:implementation-specialist` (Iceman Free, opencode/iceman-free) — report authored by this agent for pass7 Lane D
- **Repo**: `~/Projects/Personal/belay` (pinned HEAD `0ebb616`)
- **Scope**: read-only against repo except this file. No fixes/commits.
- **Date (run)**: 2026-12-01 (local)

## Evidence environment (repro commands run)
- `git -C ~/Projects/Personal/belay rev-parse --short HEAD` -> `0ebb616`
- `cd ~/Projects/Personal/belay && go build -o /tmp/belay-p7 ./cmd/belay` -> success (no output)
- `sha256sum /tmp/belay-p7` -> `1a90bab4a04fb9844dd39c174362bd2597fb1d1ddc126c598e98222308e10364  /tmp/belay-p7`
- `strings /tmp/belay-p7 | grep -n "http://" | head -15` / `grep -n "https://" | head -15` -> shows stdlib/TLS/banner strings only (see notes below)
- Source greps (non-test, non-telemetry-impl): see per-finding evidence

---

### P7-D1
- **id**: P7-D1
- **lane**: D (cross-cutting)
- **hypothesis (H-D1, time tiers)**: Time capability boundaries leak authority/fork predictably or allow program-side manipulation; `clock.now` vs `time.now` behavior in wall/attested tiers and monotonic floor behavior.
- **verdict**: DEFENSE-HELD (with design notes)
- **evidence**:
  - Code (`interp/gym.go`): `SetWallClock(fn func() int64)` sets `wallClock`, resets `timeLast/timeSeen`; comment states harness-only injection conceptually (no program API exposed). `TimeTier()`: nil wallClock => `logical`; else if `dataTrust.attested()` => `attested` else `wall`. `TimeSource()` human strings. `callTime` (wall/attested): reads `g.wallClock()`, if `timeSeen && ms < g.timeLast` floors to `timeLast`, sets `timeLast/ms`, `timeSeen=true`, returns `Int(ms)` (does **not** increment `clockAt`). In logical: returns `g.nowMillis()` then `g.clockAt++`. `callClock.now()` always computes from `clockAt` then increments `clockAt` (advances in all tiers). `AdvanceRequestClock()` increments `clockAt` per served request (serve path). (`interp/gym.go` around lines shown in read: ~300–520, 1200+)
  - Serve sets wall clock: `cmd/belay/serve.go:517` sets `gym.SetWallClock(func(){ time.Now().UnixMilli() })`; also runs `rt.gym.AdvanceRequestClock()` under lock per request. (`cmd/belay/serve.go` run path)
  - Attested anchor: `interp/dbcore.go` `SetDataTrust` sets wall clock to `time.Now().UnixMilli()` if attested and wallClock nil (so attested tier anchors `time.now` to deployment wall clock). (`interp/dbcore.go` ~230–320)
  - Empirical (logical run): `/tmp/p7_time_run.belay` (uses `ClockCapability, TimeCapability, PrintCapability`) via `/tmp/belay-p7 run /tmp/p7_time_run.belay` produced:
    ```
    1767225600000
    1767225601000
    1767225602000
    1767225603000
    0
    ```
    Interpretation (from code): `clock.now()` first returns base+0*1s (clockAt 0->1)=1767225600000; `time.now()` in logical reads `nowMillis()` at clockAt==1 => base+1000 then increments to 2 => prints 1767225601000; `clock.now()` reads base+2s => 1767225602000 (clockAt 2->3); `time.now()` reads base+3s => 1767225603000 (clockAt 3->4). Confirms both advance logical counter in logical tier (coupled behavior as implemented).
  - Monotonic floor: code enforces `ms = max(ms, timeLast)` when `timeSeen` in wall/attested `callTime`. No program-visible setter exists (setter is harness method). Backward wall steps are floored (cannot observe going backwards). “Program force clock skew”: not exposed via language surface; only harness can set the source function. No evidence of program-controlled skew.
  - Authority/session/CSRF/login-budget: `time.now` returns epoch ms Int only. Session tokens/cookies minted by serve (opaque random), CSRF handled by identity flows, login attempt budget tracked server-side in `serveRuntime` (not program-visible). No code path shows program values extending sessions/resetting budgets; architecture keeps these out of program reach. (Observed by code review of serve/gym identity surfaces.)
- **severity**: Info (no security crack found; behavior matches stated split with documented monotonic floor)
- **smallest repair**: N/A (defense held). Optional doc clarity: explicitly state in GRAMMAR/SKILLS that `clock.now` and `time.now` may diverge in wall/attested deployments (clock steps by request/clock calls in logical model context vs wall reads) to reduce operator confusion.

### P7-D2
- **id**: P7-D2
- **lane**: D (cross-cutting)
- **hypothesis (H-D2, zero-egress telemetry)**: Telemetry or runtime dials out; `BELAY_TELEMETRY_PATH` can be abused to exfiltrate by pointing to network-ish locations? (practically local FS) or introduces path traversal concerns.
- **verdict**: DEFENSE-HELD
- **evidence**:
  - `telemetry/telemetry.go` imports: `crypto/rand, encoding/hex, encoding/json, fmt, io, os, path/filepath, strings, sync, time` — **no `net/*`, no `net/http`, no `os/exec`**. `Enabled()` checks `BELAY_TELEMETRY==off` (case-insensitive). `Path()` uses `BELAY_TELEMETRY_PATH` if set, else `XDG_STATE_HOME` or `~/.local/state/belay/telemetry.jsonl`. Writes via `os.MkdirAll/os.WriteFile/os.OpenFile` with bounded trimming (`appendBounded`, `trimOldest`). No network calls anywhere in implementation.
  - `telemetry/egress_test.go` enforces: dependency graph contains no path with prefix `net/`, `net`, or `golang.org/x/net/` (test source confirms this intent). (read `telemetry/egress_test.go`)
  - Source greps (repo): `grep -rn 'net\.Dial\|net\.DialTimeout\|http\.Get\|http\.Post\|http\.NewRequest'` shows only test files (`cmd/belay/serve_test.go`, `serve_json_test.go`, `serve_reply_test.go`) and `net.Dial` used in a test slow-client scenario. No such calls in non-test production sources under `cmd/belay` (verified: `grep -rn 'net\.Dial' cmd/belay | grep -v _test.go` -> empty; `grep -rn 'http\.Get\|http\.Post' cmd/belay | grep -v _test.go` -> empty). Telemetry package has no network symbols.
  - Built binary strings: `strings /tmp/belay-p7 | grep -n 'http://' | head -15` and `https://` show only embedded Go stdlib/TLS/x509/error strings and the serve banner text (`"serve: listening on http://%s ..."`), not outbound dial sites in Belay code. No evidence of Belay telemetry/runtime initiating network connections.
  - `BELAY_TELEMETRY_PATH` override: user-controlled env var writes to local filesystem only (no network). This is a local test/ops override, not an exfiltration channel by code; exfiltration would require separate network code (absent).
- **severity**: Info (zero-egress posture held by code + test guard)
- **smallest repair**: N/A. Consider keeping `egress_test.go` in CI as a hard gate (already present) and documenting that `BELAY_TELEMETRY_PATH` is local-only.

### P7-D3
- **id**: P7-D3
- **lane**: D (cross-cutting)
- **hypothesis (H-D3, skills/BUILTINS claims)**: `docs/SKILLS.md` claims “every snippet machine-verified — the doc cannot lie” (`skills_test.go`); test verifies parse/check/run and named error codes only, not safety properties (no clean-String sink misuse in shown forms beyond compiler, no region escape, no unbounded loop beyond pinned cases). Also BUILTINS drift risk.
- **verdict**: UNDECIDED (claim/coverage gap; not a proven exploitable crack in snippets)
- **evidence**:
  - `cmd/belay/skills_test.go` (read): extracts fenced `belay`/`belay run`/`belay error=CODE` blocks from `docs/SKILLS.md`, writes temp files, runs `belay check` (and `run` if marked), asserts failing blocks exit 2 with the named code. Comments state: “every fenced `belay` block ... written to a temp file and checked with the real driver...” and “A fragment ... would fail here, so the doc's fences stay complete programs.” It does **not** assert safety properties beyond what compiler/checker rejects (e.g. it does not scan for forbidden patterns). The doc text says “every snippet machine-verified — the doc cannot lie” (SKILLS.md line ~285 in read: “7. Where truth lives” section mentions BUILTINS regeneration; the exact phrase “machine-verified — the doc cannot lie” appears in the file header/context in repo text shown earlier? Let us be precise: in the SKILLS.md content I read, the top comment in skills_test.go says “keeps the agent-facing skills card from lying...” and SKILLS.md says “cmd/belay/skills_test.go extracts each one and runs `belay check` (or `belay run`) against it, so this card cannot drift from the compiler.” — this is a strong claim of “cannot drift from compiler behavior” for those snippets, not a claim of “no unsafe patterns possible in general”. So the risk is over-interpretation; I did not find an unsafe-but-compiling snippet in the current SKILLS.md text reviewed.
  - BUILTINS: `docs/BUILTINS.md` is described as machine-derived/regenerated from verbs table (`belay verbs --markdown` per SKILLS.md). No direct drift test shown here beyond normal builds; not re-verified empirically in this pass.
- **severity**: Low (documentation/claim precision gap) unless an unsafe snippet is found; none found in reviewed snippets.
- **smallest repair**: Clarify SKILLS.md/skills_test.go comments: “machine-verified to parse/check/run as written” (not “cannot lie” about all safety properties). Optionally add a safety-lint pass over skills snippets for banned sinks/patterns if desired.

### P7-D4
- **id**: P7-D4
- **lane**: D (cross-cutting)
- **hypothesis (H-D4, headline/consent + deployment tier surface)**: Banner/tier lines spoofable via route/file names or omission; deployment override warnings behavior.
- **verdict**: DEFENSE-HELD (code-reviewed)
- **evidence**:
  - Serve banner: `cmd/belay/serve.go` builds `bannerLines()` using `check.RenderHeadline(...)`, then escapes via `escapeBanner(...)` for base/head lines; route names escaped via `escapedRouteNames(...)`. `escapeBanner` escapes `\\, \n, \r, \t` and control chars `<0x20 or ==0x7f` to `\uXXXX` (prevents terminal/control injection). (`serve.go` ~602–820)
  - Data/tier lines: `rt.dataBannerLine()` and `rt.dataTier` come from runtime-resolved state (`loadServe`/`dataTierLine`, `chooseTier`) not from raw attacker-controlled route text except being displayed; override warnings printed via `fmt.Fprintf(stderr, ...)` in `chooseTier` when mismatch/override (e.g. “WARNING: ... overrides world ...”). These go to stderr/log channels in code paths shown; banner goes to stdout via `fmt.Fprintln(stdout, ...)`. So override warnings are emitted (loud) on stderr when detected in `chooseTier` (see `cmd/belay/datatier.go`: prints to `stderr` passed in). Not silently dropped in the shown path.
  - Empirical limitation: full serve start blocked in this env by `E_POLICY` (no `.belay-policy` grant for `--listen`) when testing `/tmp/p7_minserve.belay`, so runtime banner text not captured here; assessment is code-based.
- **severity**: Info
- **smallest repair**: N/A. Consider adding a small test that a route name containing `\n`/ESC renders escaped in banner output (regression guard).