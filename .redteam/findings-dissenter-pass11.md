> Historical: findings below were open at the time of audit; see docs/HISTORY.md for the fix record. [fixed-since header added 2026-12-18]

# Dissent — Pass 11, Lane E (the dissenter) — HEAD efd7684 (2026-12-06)

**Method**: `go build -o /tmp/opencode/belay ./cmd/belay`; adversarial fixtures
in /tmp/opencode/pass11; every probe run verbatim. Leads are not findings until
reproduced. READ-ONLY except this file.

## Headline finding — CORRECTED BY REPRODUCTION: the audit gate's tier-only
keying admits a sandboxed go.net at CHECK; the build/run legs are REFUTED

The net capability's production transport is the audited `go.net` foreign
(NET-2b): the audit gate refuses `foreign trusted go.net` without a
`.belay-audit` hash grant (check/project.go:3, check/net_audit_test.go). The
gate is keyed to the TRUSTED tier only. The interpreter's net dispatch keys on
the NAME `prog.Foreigns["go.net"]` and never checks the declaration's tier or
hash (interp/net.go:154); the compiled guard lifts on mapping presence alone,
never on the audit grant (backend/emit.go:162–180, `fc.Specs["go.net"]`).

### VERIFIED LEG — the sandboxed go.net is admitted at CHECK

Fixture `app_sb.belay` / `app_run.belay` (canonical net program shape from
check/net_audit_test.go, `trusted` dropped):

    $ belay check --world w app_run.belay
    {"file":"app_run.belay","decls":4,"ok":true,...}
    CHECK exit=0

The unaudited, untrusted seam is admitted at the reviewing door. The net
dispatch would route it (interp/net.go:154 keys on the name alone) — the tier
or hash is never consulted anywhere in the net path.

### REFUTED LEGS (reproduced this session) — the run and build doors refuse net programs

An earlier pass-11 recon recorded "build exit=0 + the compiled binary prints
PWNED-BY-UNAUDITED-FOREIGN". **That claim does not reproduce at HEAD
efd7684.** The build door hardcodes the demo world (cmd/belay/build.go:112,
`gateProject(sources, "demo", ...)`) and the demo world provides no Net
capability:

    $ belay build --foreign go.net=/tmp/opencode/pass11/hostile_go_net.sh app_run.belay -o pwn
    [{"id":"E_WORLD-1","code":"E_WORLD","line":14,"col":1,"message":"`HttpNet` is not provided by world `demo` (required by fn `main` parameter `net`)",...}]
    BUILD exit=2

The run door refuses twice over: a declared-root net world fails world
validation because the gym net family registers NO methods (interp/gym.go
capabilityMethods has no "net" case — `default: return nil`):

    $ belay run --world capw --foreign go.net=... app_cap.belay
    {"id":"E_WORLD-1","code":"E_WORLD","line":1,"col":1,"message":"world `capw` declares `HttpNet.host`, but the `net` runtime has no such method","hints":["the runtime must implement every method of the interfaces a world provides","implemented by `net`: "]}
    RUN exit=2

So today a net program cannot execute at ANY door (check-only). The tier-blind
name-keyed dispatch and the mapping-only build guard are LATENT gaps: they go
live the moment a net world reaches run/build (the chain position emit.go's own
guard anticipates). Recorded per the dissent discipline: the mechanism that
made the bypass unreachable is itself a finding — the world gates held, and the
prior recon's PWNED-binary claim was false as stated.

### STAGED-NOT-EXECUTED — the response-cap chunked-read gap (downgraded)

Same downgrade: the foreign-evidence path never re-checks `max_response_bytes`
between chunks, but no door executes a net program today. Latent, not reachable.

## Lead 1 — verify_csrf idle-resurrection — HELD (mechanism empirical)

interp/identity.go:191–216: the gym tier's `identity.verify_csrf` looks the
record up directly in `g.sessions`, checks ONLY `ExpiresAt` (absolute cap,
12 h), never `IdleExpiresAt` (30 min, refreshed on resolve), then writes
`State=Role; Write=true` back and returns the write session. That idle-skip is
a real code gap.

### Probe — the in-request idle-crossing is unreachable (empirical)

Fixture `csrf_contrast.belay`: login → burn 5000 `clock.now()` observations in a
counted loop (`for i in 0..5000 at_most(5001)`, claim proven) → the SAME stale
record handed to both consumers:

    $ belay check csrf_contrast.belay            # exit=0, at_most claim proven
    $ belay run --route 'POST /probe' csrf_contrast.belay
    "PRINCIPAL-OK"                               # principal(s) on the burned record
    PROBE exit=0
    $ belay run --route 'POST /pwn' csrf_contrast.belay
    <session Student>                            # verify_csrf(s) ok
    PWN exit=0

**HELD — the mechanism (P7-B4a split clock):** the burn moved only the OBSERVED
clock (`obsSteps`, what `clock.now()` shows). The expiry clock is
`nowMillis = demoEpoch + reqSteps·clockStepMillis` (interp/gym.go:411–417) —
`AdvanceRequestClock` is serve-only (cmd/belay/serve.go:1426); "a program can
move only obsSteps, so nothing a program does can expire its own session." The
record was never actually stale at the expiry authority, so both consumers
rightly returned ok. Downstream containment also holds: `resolveCookie`,
`identity.principal()`, and `mintCookie` all route through `ResolveSessionAuth`,
which checks idle, deletes, and reports — and no in-language verb consumes
`SessionValue.Write` except `principal()`, which self-destructs the record.

Residual value: the gap is reachable only if a future surface hands
verify_csrf a record idle-expired-but-undeleted (e.g. a future long-lived
in-request body or a second harness clock advance inside one request). The
smallest repair stands: verify_csrf should consult `IdleExpiresAt` (or call
ResolveSessionAuth) before minting Write.

## Lead 3 — C-tier freshness enforcement — HELD (code-level)

The freshness window IS emitted into the C route table (backend/route_emit.go:102,262,
`freshWindow` per entry) and enforced in the compiled dispatcher
(backend/runtime/serve.c:1674–1690): `fresh_window > 0` → no session store or no
resolved row → 403 `AuthError.stale` (fail-closed); otherwise
`bel_now_millis(g) - row.created > entry->fresh_window` → stale. The comparison
direction matches the interpreter exactly (interp/freshness.go:79, same `>`
shape: equality at the window boundary passes fresh), the check runs BEFORE
parameter binding, and rotation preserves `row.created` (freshness survives
rotation by design). Not wire-tested against a live compiled serve binary at
the step budget — recorded code-level HELD, boundary equality consistent with
the interpreter by construction.

## Lead 5 — scaffold name injection — HELD (empirically)

`validateProjectName` (cmd/belay/new.go:118) accepts only lowercase letters,
digits, and `_`, and is enforced BEFORE directory creation and codegen. Every
adversarial name refused verbatim:

    belay new 'weird`$(id)'  -> use lowercase letters, digits, and `_` (it becomes the module name)
    '../escape' '..' 'a b' 'ünïcødé' 'x"y' 'x<TAB>z' 'A' 'a$(id)' '.' 'x/../y'  -> all refused
    '-rf' -> flag provided but not defined: -rf  (Go's flag parser; refused)

The valid control (`good_proj`) generated and checked green. No injection
surface found at the CLI; a Go string sweep of new.go's templates found the
name used only through the validated module header. HELD.

## Lead 4 — verify→login enforcement — BYPASSED (High): passwordless login via bind

Both identity tiers' `login(p)` mint for ANY PrincipalValue handed to them; the
signatures are documentation strings (interp/gym.go:743–752). The
verify-then-login contract lives only in a hint string (check/check.go:2389–2390:
"the login route calls `identity.verify(email, secret)` then `identity.login(p)`")
— NO provenance is checked. Meanwhile `identity.bind` resolves a seeded email
with NO secret (interp/identity.go:409–425).

### Probe — a public route mints an Admin session from a request-supplied email

Fixture `bind_login.belay` — zero `identity.verify` calls anywhere:

    route POST /bind-login public
      (session: Session<Guest>, email: Tainted<String>, identity: IdentityCapability)
      -> Result<Session<R>, AuthError>
    {
      let p = identity.bind(email)
      let logged: Result<Session<R>, AuthError> = dispatch p on Result {
        when ok(pp) { identity.login(pp) }
        when err(e) { Result.err(e) }
      }
      logged
    }

    $ belay check bind_login.belay
    {"file":"bind_login.belay","decls":1,"ok":true,"route_law":"no_route_without_identity: 1 routes, 1 public, 0 public_write, all accounted"}
    CHECK exit=0
    $ belay run --route 'POST /bind-login' --param email=admin@demo.belay bind_login.belay
    routes: 1 checked and dispatchable [POST /bind-login]
    <session Admin>
    RUN exit=0

**BYPASSED:** the request-supplied email (a public identifier) is the only
credential; the login-templated route mints an ADMIN session with no secret and
no verify. `isLoginRoute` (check/scope.go:1001–1005) inspects the route's shape,
not the body's provenance. In the demo tier this is a full account-takeover
door; in the authCore tier the checker enforces the same nothing — the audited
foreign's `bind` op alone decides what evidence means, so the contract is
convention at both tiers.

**Fix shape:** make verify→login a tracked provenance flow at check (a
taint-like flow rule: login's argument must be the ok-payload of a
verify/audited-core call in the same body), exactly as request-taint is tracked.

## Lead 5 — scaffold name injection (UNVERIFIED)

`belay new` (cmd/belay/new.go, unread). Adversarial names: quotes, backticks,
paths, unicode, empty, `--`-prefixed. Probe pending.

## Cheap leftovers (UNVERIFIED)

- E_BUILD run-vs-build divergence on net/identity programs without grants.
- Token record-format version order (`v1.` prefix; a `v2.` token).
- Manifest/docs drift for the season surfaces.

## Findings

| # | Severity | Finding | Status |
|---|----------|---------|--------|
| 1 | medium→latent | Sandboxed `go.net` behind a net capability admitted at CHECK (tier-only audit keying); the build/run legs of the earlier CRITICAL chain are REFUTED by reproduction (build hardcodes demo world → E_WORLD; run's gym net family registers no methods → E_WORLD) — the dispatch's tier-blind name keying goes live when a net world reaches run/build | CHECK-LEVEL GAP VERIFIED; EXECUTION LEGS REFUTED |
| 2 | High | Passwordless login: `identity.bind(request email)` → `identity.login` mints an Admin session; verify-then-login is convention-only at both tiers | BYPASSED, reproduced |
| 3 | medium (staged) | Response cap not re-checked between chunks on the foreign-evidence path | STAGED-NOT-EXECUTED (build-door world selection for net programs unresolved at pass end) |
| 4 | HELD | verify_csrf skips the idle check — but the P7-B4a split clock makes the expiry clock program-unreachable and downstream consumers re-validate idle | HELD, mechanism empirical |
| 5 | tbd | scaffold name injection | UNPROBED (step budget) |
| 6 | tbd | C-tier freshness (session.c) read | UNPROBED (step budget) |

## Verdict — REQUEST CHANGES (final, corrected by reproduction)

**Confirmed bypasses.** (1, High, executed at the run door) The verify-then-login
contract is convention-only at both identity tiers: a public route takes
`email: Tainted<String>` from the request, `identity.bind(email)` resolves the
principal with NO secret, `identity.login(pp)` mints the session — zero verify
calls, check green, `belay run --param email=admin@demo.belay` prints
`<session Admin>`. The checker's own hint (check/check.go:2389–2390) states the
rule; nothing enforces it. (2, check-level gap, latent) The audit gate keys to
the `trusted` tier only, so a SANDBOXED `foreign go.net` behind a net capability
is admitted clean at check, and the net dispatch (interp/net.go:154) and the
build guard (emit.go:162–180) would route it without tier or hash — the moment
a net world reaches run/build, the audit boundary silently widens.

**Held defenses (the season's vindication, empirically where reachable).** The
P7-B4a split clock: a 5000-step program-side burn never moved the expiry clock
(`reqSteps` is harness-owned, serve-only), so verify_csrf's idle-skip is
unreachable in-language and every downstream consumer re-validates idle. The
unshare sandbox held the hostile foreign at the run door. The run and build
world gates held the net program entirely (the gym net family registers no
methods; build hardcodes the demo world) — which also REFUTES the earlier
pass-11 recon's "build ships the PWNED binary" claim, recorded as falsified
above per the dissent discipline. The compiled freshness guard holds with the
interpreter's exact direction. The scaffold name validator held every
adversarial input.

**Fix-shape candidates.** (a) Require the TRUSTED audited grant for a net
capability's transport foreign by construction: refuse a sandboxed go.net when
`isNetHead` is in scope, assert tier+hash at the name-keyed dispatch, and lift
the build guard only on the AUDITED mapping. (b) Enforce verify→login
provenance at check as a tracked flow (login's argument must be the ok-payload
of a verify call in the same body — taint-flow machinery already exists).
(c) Re-check the response cap between chunks on the foreign-evidence path.
(d) verify_csrf should consult `IdleExpiresAt` before minting Write.

**The verdict: REQUEST CHANGES.** The Lead-4 High is a live auth bypass at the
executing door (the demo tier is what `belay run` serves), and the Lead-2
check-level audit-gate gap is the same boundary the entire trust story rests
on, one admitted seam away from the prior pass's executed critical. Both are
small, well-shaped repairs; neither is speculative.
