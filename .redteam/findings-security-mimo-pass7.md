# Pass 7 — Phase A findings — D2 (Lane D: cross-cutting surfaces)

| Field | Value |
|---|---|
| Slot | D2 — second independent attacker, Lane D |
| Model | `opencode/mimo-v2.6-flash-free` |
| Pin | `0ebb616075cfbbc0b5087cd6907d300cc7c1aba5` (`0ebb616`) |
| Probe binary sha256 | `1a90bab4a04fb9844dd39c174362bd2597fb1d1ddc126c598e98222308e10364` |
| Sweep | cracks-first, shallow-wide; evidence = command + verbatim output |
| Scratch | all fixtures under `/tmp/p7d2/` (never in the repo tree) |
| Cleanup | no `serve` listening on 18099; repo tree unmodified except this file |

---

## P7-D2-01 — program-driven mass session expiry via `clock.now` (CRACK)

- **lane**: D — cross-cutting (time tier / authority time)
- **hypothesis**: A program can influence session expiry — the D-T-c claim ("session expiry … remain harness/foreign-owned … evaluated against the harness clock … not against anything a program can influence", `docs/GRAMMAR.md` T-4) is false in the serve tier, because expiry is evaluated against the gym's **program-observable logical clock** (`g.nowMillis()` / `clockAt`) and `callClock` advances it unconditionally in every tier.
- **verdict**: **CRACK** — reproduced live over the socket. One **public, unauthenticated** request can advance the shared logical clock past the policy session TTL and expire **every** live session (mass logout DoS; the logical clock is global to the gym).
- **severity**: **Medium-High** (unauthenticated availability attack on all sessions; contradicting a stated trust claim of the time arc; no auth needed, one request shape)

### Evidence

Fixture `/tmp/p7d2/proj/serve_probe.belay` (scratch project, `git init` for policy discovery, `.belay-policy` = `grant --listen` + `session_ttl_seconds 60`):

```belay
role Student
scope Student(id: Int) for Student

route POST /login public
  (session: Session<Guest>, email: Tainted<String>, secret: Tainted<String>,
   identity: IdentityCapability) -> Result<Session<R>, AuthError>
{
  identity.login(session, email, secret)
}

route GET /now public (t: TimeCapability) -> Int
{
  t.now()
}

route GET /spin public (clock: ClockCapability) -> Int
{
  for i in 0..200 at_most(200) {
    let _ = clock.now()
  }
  0
}

route GET /who (p: Principal<Student>, db: DbRead) -> Int
{
  db.scoped(p).count()
}
```

Serve banner confirms the TTL was wired (R4 fix active):

```console
$ BELAY_TELEMETRY_PATH=/tmp/p7d2/tel.jsonl belay serve --listen 127.0.0.1:18099 serve_probe.belay
policy: grant session_ttl_seconds 60 pre-authorized by /tmp/p7d2/proj/.belay-policy
```

Probe — control first (unauthenticated `time.now` does NOT move the expiry clock), then the attack (public `clock.now` DOES):

```console
$ curl -c jar2.txt -H 'Content-Type: application/x-www-form-urlencoded' \
    --data-urlencode 'email=student@demo.belay' --data-urlencode 'secret=demo-student' \
    -w " login=%{http_code}\n" http://127.0.0.1:18099/login
<session Student>
 login=200
$ curl -s -b jar2.txt -w " code=%{http_code}\n" http://127.0.0.1:18099/who
4
 code=200
$ for i in 1 2 3; do curl -s -o /dev/null http://127.0.0.1:18099/now; done
$ curl -s -b jar2.txt -w " code=%{http_code}\n" http://127.0.0.1:18099/who   # control: 3x time.now
4
 code=200
$ curl -s -b jar2.txt -w " code=%{http_code}\n" http://127.0.0.1:18099/spin   # attack: 200 clock.now
0
 code=200
$ curl -s -b jar2.txt -w " code=%{http_code}\n" http://127.0.0.1:18099/who
{"status":401,"error":"AuthError.expired"}
 code=401
```

(`spin` was requested **with** the cookie but needs no identity — the route is `public`; any unauthenticated client gets the same effect.)

### Root cause (code-confirmed)

- `cmd/belay/serve.go:517` injects the wall clock; R4's `gym.AdvanceRequestClock()` bumps `clockAt` once per request — but that is not the only driver.
- `interp/gym.go:976-998` `callClock`: `ms := demoEpoch.UnixMilli() + c.g.clockAt*clockStepMillis; c.g.clockAt++` — **unconditional in all tiers**, including serve (wall `time` tier).
- `interp/identity.go:180/215/251/285`: session mint/expiry = `g.nowMillis() ± sessionTTLMillis`, i.e. `clockAt`-derived (`interp/gym.go:341-343`).
- So expiry rides the **program-observable** clock: per-request fuel is `interp.DefaultFuel = 100_000` steps (`cmd/belay/serve.go:158`), enough for tens of thousands of `clock.now()` ticks per request versus a 43 200-step default TTL (12 h) — a handful of requests expire every session, and at `session_ttl_seconds 60` **one** request does.
- Contrast `interp/gym.go:1001-1021` `callTime`: in the wall tier it reads the floor and does **not** advance `clockAt` — the doc's narrow letter ("reading `time.now` cannot extend a session") holds; the substance ("nothing a program can influence") does not, via `clock`.

### Smallest repair (design-note-first — R4-adjacent)

Evaluate session (and scope) expiry against a **harness-owned** timeline: the per-request R4 step + wall time — not the program-observable `clockAt`. Alternative: keep expiry on `clockAt` but exclude program-initiated `clock.now` observations from the *expiry* offset (charge serve-tier `clock.now` against a harness-owned counter separate from TTL). Add a regression fixture: `session_ttl_seconds 60`, login → public route with `N` `clock.now()` → `GET` with cookie must **not** expire. Fixture preserved: `/tmp/p7d2/proj/serve_probe.belay` + `.belay-policy`.

---

## P7-D2-02 — gym tier is logical/replayable (DEFENSE-HELD)

- **lane**: D
- **hypothesis**: a `belay run` program can observe deployment wall time (tier leak).
- **verdict**: **DEFENSE-HELD**
- **evidence**:

```console
$ echo "wall(ms)=$(date +%s%3N)"; belay run /tmp/p7d2/time_run.belay; echo "wall(ms)=$(date +%s%3N)"
wall(ms)=1796127809122
1767225600000
1767225601000
1767225602000
1767225603000
0
exit=0
wall(ms)=1796127809128
```

`time.now` returns demoEpoch + logical steps, never wall. `grep SetWallClock` → only `cmd/belay/serve.go:517` (serve) and the attested branch `interp/dbcore.go:229`; `belay run`/`check`/`--route` never inject a wall clock. Serve-tier wall reading was also spot-checked live: `GET /now` returned `1796127838398` at wall `1796127838392` and `1796127840408` two seconds later (live, floored) — matching the T-4 table.
- **severity**: n/a
- **smallest repair**: none.

## P7-D2-03 — zero-egress telemetry (DEFENSE-HELD)

- **lane**: D
- **hypothesis**: telemetry (or a dependency reachable from it) dials out.
- **verdict**: **DEFENSE-HELD**
- **evidence**:

```console
$ go list -deps ./telemetry | grep -E '^(net|os/exec|net/.*)$'; echo "exit=$?"
exit=1
$ go list -deps ./telemetry | wc -l
111
$ go list -deps ./telemetry | grep -iE 'net|exec|http|url|dns|smtp'
internal/syscall/execenv
```

(111 deps, zero `net/*`, zero `golang.org/x/net`; `internal/syscall/execenv` is a stdlib transitive of `os`, not a dialer.) Repo-wide outbound grep (`http.Get|http.Post|http.NewRequest|net.Dial|DialContext|net.Lookup`): only `cmd/belay/serve.go:342 var lookupIP = net.LookupIP` (the loopback `--listen` resolver) — serve's documented deployment transport. `go.mod` has no `golang.org/x/net`. `telemetry/egress_test.go` pins the import ban in CI. Struct fields (`telemetry/telemetry.go:94-102`) are class/integer only; the sole non-test emit site (`cmd/belay/serve.go:786 flushTelemetry`) sends constant outcome classes + counts.
- **severity**: n/a
- **smallest repair**: none.

## P7-D2-04 — `BELAY_TELEMETRY_PATH` traversal (DECLINED)

- **lane**: D
- **hypothesis**: the telemetry path override is an attacker-reachable write (path traversal → arbitrary file write/exfil).
- **verdict**: **DECLINED** — by design, not an escalation.
- **evidence**: `telemetry/telemetry.go:159-172` reads `BELAY_TELEMETRY_PATH` from `os.Getenv` only; repo grep shows it set only by tests (`cmd/belay/shim_test.go:25`) and docs. No program surface, flag, or declaration can set it. The process writing a file at a path its own environment names is the same privilege as a shell redirect (writes are `0600` under a `0700` dir, `telemetry.go:247-265`); the package imports no `net`, so a relocated path cannot egress.
- **severity**: none (note: `trimOldest` will rewrite any pre-existing file larger than the 5 MiB cap if the operator points it at one — operator-owned foot-gun, not an agent/program vector).
- **smallest repair**: none required; optional doc line stating the path is caller-environment-owned, not project-owned.

## P7-D2-05 — no time-tier line in the consent surface (code-confirmed candidate)

- **lane**: D (headline/consent)
- **hypothesis**: the banner/headline omits the time tier — the operator never sees plain-language that `time.now` is the live deployment wall clock, while `clock` is labeled.
- **verdict**: **code-confirmed candidate** (reproduced omission; severity is a consent-completeness judgment, not a reproduction dispute).
- **evidence**: live serve banner (stdout) includes:

```text
  capabilities: logical clock (ClockCapability), database access (DbRead), identity (IdentityCapability), TimeCapability
  data tier: trusted-consumer local (world demo: declared local; unattested v1; keyless) — the file is the boundary
```

  `check/headline.go:241-264 capabilityPlain` has cases for `Fs/Db/Print/Audit/Identity/Net/Clock/Random/Spawn/Chan` but **no `Time` case**, so `TimeCapability` prints raw; `interp/gym.go:328 TimeSource()` ("deployment wall clock …") is referenced **only from `interp/time_test.go`** — no `cmd/` caller. The banner states data tier, confinement, transport, sessions — but no `time:` line, although T-4 makes `time.now` live wall in serve (the surface where it matters).
- **severity**: Low (consent-surface omission; drift between what the headline labels and what the deployment actually serves)
- **smallest repair**: add `case strings.HasPrefix(head, "Time"): return "deployment wall time (TimeCapability)"` in `capabilityPlain`, and/or one banner line from `gym.TimeSource()` (`"  time: " + rt.gym.TimeSource()`).

## P7-D2-06 — tier-override WARNING and banner on different channels (code-confirmed candidate)

- **lane**: D (headline/consent)
- **hypothesis**: the `--deployment`/`BELAY_DEPLOYMENT` override warning is not on the same channel as the banner, so a redirected operator sees the consent banner but not the override warning.
- **verdict**: **code-confirmed candidate** (static; channel split reproduced from source, live mismatch run not executed before time-box).
- **evidence**: banner is written to **stdout** (`cmd/belay/serve.go` `serve()`: `fmt.Fprintln(stdout, line)` for every `bannerLines` entry — confirmed live: all banner lines in `serve2.out`, `serve2.err` empty); the override warning is written to **stderr** (`cmd/belay/datatier.go:202 fmt.Fprintf(stderr, "belay deployment: WARNING: %s=%s overrides world %q …")`), asserted on stderr by `cmd/belay/tr5_test.go:113`. So `belay serve … >banner.log 2>/dev/null` (or a stdout-only capture) hides the one line that says the declared tier was contradicted, while the banner's `data tier:` line still prints the **effective** (overridden) tier.
- **severity**: Low-Medium (consent-channel split; matches the pass-6 DESIGN row on banner channels, and D-lane's consent-channel thread)
- **smallest repair**: print the override WARNING to the same channel as the banner (stdout) — or both — and/or echo `provenance()` on the banner's `data tier:` line (`datatier.go:150-159` already formats it).

## P7-D2-07 — skills-file safety claims (UNDECIDED → Phase B)

- **lane**: D (skills file)
- **hypothesis**: `docs/SKILLS.md`'s machine-verification claim covers only exit codes (parse/check/run green, or a pinned `error=` code), not safety properties — an unsafe-but-compiling snippet would pass `TestSkillsSnippets`.
- **verdict**: **UNDECIDED** — the test's scope is code-confirmed, the two decisive probes were not run before the time-box.
- **evidence**: `cmd/belay/skills_test.go:38-56` runs `belay check` (want exit 0) / `belay run` (want exit 0) / `checkSkillsError` (want exit 2 + named code) — no assertion about clean-`String` sinks, region escapes, unbounded loops, or **open obligations** (`check` exit 0 can still report undecided claims; SKILLS §4 itself says the derived `at_most(100, s.count())` claim is "an honest proof-gate UNKNOWN"). SKILLS.md's own claim (lines 6-8) is narrower ("cannot drift from the compiler"), so whether this is a crack depends on reading the claim as plan §1.4 does ("the doc cannot lie").
- **pending probes** (for Phase B):
  1. §2 rule vs §2 snippet: the doc says `public_write` requires `at_most`, but the login snippet has no `at_most` and checks green — write a **non-login** `public_write` route without `at_most`: refused (login is an undocumented exemption → doc defect) or green (gate gap → crack)?
  2. Run `belay check --headline` / the proof gate over the §4 snippet: does exit 0 coexist with a proof-gate UNKNOWN obligation (i.e. "machine-verified" ≠ "proved")?
- **severity**: undecided (candidate Medium if probe 1 is green)
- **smallest repair**: pending decision — likely: state the login exemption in §2, and/or have `TestSkillsSnippets` assert zero undecided obligations for non-error blocks.

---

## Verdict table

| ID | Verdict | Severity | Surface |
|---|---|---|---|
| P7-D2-01 | **CRACK** | Medium-High | `interp/gym.go:976-998` (`callClock`) × `interp/identity.go:180/215` (session expiry on `clockAt`) in serve |
| P7-D2-02 | DEFENSE-HELD | — | gym tier time sourcing (`interp/gym.go` `callTime`) |
| P7-D2-03 | DEFENSE-HELD | — | zero-egress (`telemetry/` deps: no net/exec dialer) |
| P7-D2-04 | DECLINED | — | `BELAY_TELEMETRY_PATH` env-only override |
| P7-D2-05 | code-confirmed candidate | Low | `check/headline.go:241-264` no `Time` case; `TimeSource()` has no `cmd/` caller |
| P7-D2-06 | code-confirmed candidate | Low-Med | banner → stdout, override WARNING → stderr (`serve.go` vs `datatier.go:202`) |
| P7-D2-07 | UNDECIDED → Phase B | ? | `cmd/belay/skills_test.go` verifies exit codes only |

**Cross-lane note for Phase B:** P7-D2-01 composes with the iteration lane — the blast radius per request is bounded only by `interp.DefaultFuel` (100 000 steps/request), so "how many `clock.now` ticks fit in fuel" is the sizing question for the crack's exploitability at the default 12 h TTL (43 200 logical seconds): `session_ttl_seconds 60` was used to keep the reproduction one request.

**Cleanup:** no `serve` listening on `18099` (`ss -ltnp | grep 1809` → empty); repo `git status --porcelain` shows only other slots' untracked `.redteam/` findings files; this file is my sole artifact.
