> Historical: findings below were open at the time of audit; see docs/HISTORY.md for the fix record. [fixed-since header added 2026-12-18]

# Pass 11, Lane A — the auth story (AP-1..4) + the pass-10 fix-batch verification

Repo `Personal/belay` @ `efd7684` (main). Scope: the auth arc — AP-1 the kernel session store (0d71e40, the dual TTLs, both tiers), AP-2a the verify affordance (9b0ebf3), AP-2b-i the `login(p)` contract change (136a8f4), AP-2 the compiled dispatch case (ad70288, the `login_token` side channel), AP-3 the freshness window + rotation lineage (3453abf), AP-4 the auth pack (274a2b9) — plus the pass-10 fix-batch verification (F1 acfc738 the `[null]` stderr filter, F2 f355187 the collision-hint kind, F3 30019e9 the season-two ASan surface). Discipline as pass 10: design-as-ratified behavior is not a finding; every CONFIRMED has a verbatim repro or exact file:line evidence; every REFUTED carries the mechanism that made it unreachable. Method: the nine diffs read line-by-line, `session.c` / `bel_call_identity` / the serve dispatch / `freshness.go` / `route_emit.go` / the pack templates read at HEAD, adversarial fixtures in /tmp/opencode/p11, binary built clean (`go build -o /tmp/opencode/belay ./cmd/belay`, `go vet` clean).

## Ranked findings

| # | ID | Sev | Status | One-line |
|---|---|---|---|---|
| 1 | P11-A-1 | **High** | **CONFIRMED (empirical x3, escalated)** | `identity.bind(evidence)` matches the evidence against `u.Email` — the PUBLIC identifier — and returns a verified Principal; `bind(email) → identity.login(p)` mints a full authenticated session for any seeded user with NO credential check. The AP-2 contract ("the kernel does not know passwords"; login mints for a VERIFIED principal) is structurally right in `login` but defeated one verb upstream: bind is an unauthenticated principal-granting oracle. The AP-4 pack's `device.belay` institutionalizes the exact chain as the remember-device route. Escalation verbatim in §Empirical: a route with NO input at all — a body literal — mints `<session Admin>` check-green. The compiled tier is unaffected (`bel_call_identity` has no `bind` case; it dies "`identity` method is not compiled"). |
| 2 | P11-A-2 | Med | **CONFIRMED (empirical; one leg mitigated)** | The freshness guard is fail-OPEN on an in-shape overflow window: `requires fresh(p, 99999999999999999999)` is check-green, `RouteFreshWindow`'s `strconv.ParseInt` overflows → `continue` → the claim is silently DISABLED in both tiers (the emit path shares `interp.RouteFreshWindow` → `fresh_window = INT64_C(0)` = "no claim"), and a request with NO session executed the body (verbatim `1`, exit 0). The negative-literal leg is mitigated: `fresh(p, -1)` is refused at PARSE (`E_PARSE "unexpected `-` (did you mean `->`?)"`, exit 2) — the grammar has no negative Int literal in the claim position. The fail-open shape is thus exactly one adversarial/two-wide literal away from the enforced shape. |
| 3 | P11-A-2b | Med | **CONFIRMED (empirical)** | The enforced freshness refusal maps to the coarse `500 "internal"`, not the documented `403 AuthError.stale`: `mapRouteErr` (`interp/route.go:802-817`) handles only `AuthError.denied/expired/csrf` (+ LookupError.missing, DbError) — `stale` falls through to `RouteResponse{Status: RouteStatusInternal, Error: "internal"}`. GRAMMAR: "Over the socket the interpreter maps it to `403`"; the `MapAuthError` doc comment claims a preflight refusal and a body-returned AuthError "cannot disagree about the outward status/body." Fail-closed (the body never ran) but doc-vs-bytes dishonest, and a 500 misleads clients and monitors about an authorization boundary. The compiled tier is 403-correct (`serve.c`: `set_owned_error(resp, 403, "AuthError.stale")`). |
| 4 | P11-A-3 | Med | **CONFIRMED (code-read; socket repro not pinned)** | The legacy login shape still mints ZERO records, so the AP-2 commit's "closing the AP-1 deviation where the serve transport minted an idle=0 record" is only half-true: `serve.c`'s fallback branch (a guest-accepting route whose 200 value is a bare Session that did NOT call `identity.login`) still `memset(&srow, 0, …)`s and mints a record with `created=0, lineage=0, idle_ttl=0, idle_expires_at=0`. Consequences: the record has NO idle deadline (`idle_expires_at == 0` is the C resolve's "no idle deadline" sentinel → an IMMORTAL-idle session; only the absolute cap bounds it), it is not lineage-revocable (`revoke_lineage(st, 0)` refuses `lineage == 0` — `bel_rt_session_revoke_lineage` returns 0 for it; only revoke-by-holder reaches it), and freshness fails closed (`created=0` → `bel_now_millis(g) - 0 > window` always → every `requires fresh` route refuses it forever). Reachable from source: a guest-accepting route returning its own bound session value (the presenter's live session role is what the param carries), i.e. a "re-issue my session" app route mints an immortal-idle, lineage-less record. The side-channel branch (the honest AP-2 path) wins whenever the body called `identity.login`; the legacy branch is the residue. |
| 5 | P11-LOW-1 | Low | CONFIRMED (code-read) | The compiled demo `verify` compares with early-exit `strcmp` over the 5-row seed table (`bel_call_identity`, AP-2a: `strcmp(email, seeds[i].email) == 0 && strcmp(secret, seeds[i].secret) == 0`) — it leaks which email exists and how many leading secret bytes match, while README:1187's constant-time claim ("`identity.verify` compares every table entry in constant time") names the gym implementation (Go `subtle.ConstantTimeCompare`, which IS table-wide constant-time). The interp half of the claim is true; the compiled half is not covered by the sentence — a reader cannot tell the claim is gym-only. |
| 6 | P11-LOW-2 | Low | CONFIRMED (code-read) | Cross-tier divergence: compiled `identity.principal(session)` and `identity.logout(session)` IGNORE the session argument and act on `request_token` (the presented cookie — runtime knowledge, `bel_call_identity` AP-2b-ii), while the interp resolves/deletes `session.ID` from the passed value. Honest usage (the handler passes its own session) makes the two coincide, and the compiled shape is forced (a Session value is tokenless, so the argument cannot name a store row) — but the signature `principal(session)` promises argument-directed behavior that the compiled tier does not deliver, and nothing in GRAMMAR's verb table records the divergence. |
| 7 | P11-LOW-3 | Low | CONFIRMED (code-read) | The pack's `revoke_session_lineage` fn (`packs/belay/auth/src/revocation.belay`) is verify → `identity.login(p)` → `identity.revoke_lineage(s)`: it mints a NEW session (a new lineage) and revokes THAT — the template labeled "logout everywhere" revokes the just-created lineage, not the caller's existing sessions, and leaves the freshly minted session live in the store. The credential-change flow (`revoke_all_sessions`) is the correct verb for the intent. |
| 8 | P11-LOW-4 | Low | REFUTED as a finding (noted) | The session record's device/profile tag is carried end-to-end (`slot_fill`/resolve `out->device`, the interp record's device field) but nothing validates or sets it from app code — `srow.device = ""` at every compiled mint. This is the DISCLOSED v1 boundary: GRAMMAR 4952 ("a device/profile tag … the remember-device credential carries its own TTL profile") and the pack's device.belay comment ("v1 has no app-code verb that sets the tag from a login; … Device-binding ATTESTATION … is a named future"). Design-as-ratified; recorded because the field is a loaded gun waiting for the AP future that aims it. |

## Landed-clean verdicts (no finding)

- **AP-1 the dual-TTL session store: the order, the write-back, and the cap held in both tiers.** The C resolve (`session.c:319-347`) checks idle FIRST (`s->idle_expires_at != 0 && now > s->idle_expires_at` → `slot_clear` + "expired"), then absolute; the interp `ResolveSessionAuth` mirrors the order and both delete-on-observation. The idle write-back (`resolve is the one path every request crosses`) refreshes ONLY the idle deadline (`s->idle_expires_at = now + s->idle_ttl` / interp `now + g.sessionIdleTTLMillis`) — the absolute cap never moves in either tier. No immortal-idle path exists through `resolve` itself (the immortal-idle record in P11-A-3 is minted, not evolved). The `idle == 0` sentinel (deadline disabled) is consistent across mint and refresh in both tiers.
- **The store's credential hygiene: digest-at-rest, constant-time lookup, fail-closed entropy.** The token is 32 OS-entropy bytes (`getrandom`, short-read completed from /dev/urandom, ANY failure → mint returns NULL — no predictable fallback), BLAKE2b-256'd at rest (`crypto_blake2b`), the wire digest stack-wiped, lookup by `crypto_verify32` (constant time over all live slots), `slot_fill` rolls back on strdup failure, `slot_clear` zeroes the slot, eviction order free → revoked-reclaim → oldest-born, cap-bounded. `promote_write`/`revoke_lineage`/`revoke_holder` are bounded O(cap) sweeps; `revoke_lineage(0)` and empty-user `revoke_holder` refuse.
- **The anti-oracle (A-S4 / D-SESS) held END TO END.** The token never enters the value model: the compiled `bel_session` carries only (state, user, write, expires) — no token field; both tiers render the Session as `<session Role>` (`runtime.c` BEL_SESSION case: "The token is never part of the value and never prints"; interp `value.go:517`). The side-channel discipline: `g->login_token` is request-scoped, cleared at dispatch ENTRY and again at dispatch EXIT, consumed by the adapter on the 200-Session shape, freed (token dropped, slot left to expiry/reclamation) when the body returned non-200 — no cross-request leakage; a second mint in one request replaces it (last-mint-wins). `request_token` is set once from the presented cookie and cleared with the same discipline. The serve runtime is a documented single-run loop (`serve.c`: "a deterministic single-run runtime, not a concurrent server" + the c3-serve-design §8 thread refusal), so the gym-side context fields have no concurrent-writer race.
- **The `login(p)` contract itself is right.** `login` mints from the passed Principal's row only — no credential table inside `login` in ANY tier (the seeded table serves `verify` alone; `TestGymLoginIgnoresSeededCredentials` pins it). The verified→login chain is type-led: a Principal is an opaque capability value the program cannot fabricate (`argPrincipal`: "a non-principal argument is a checker bypass (app code cannot construct one)"), so the only sources are verify (secret-gated), bind (THE HOLE — P11-A-1), `principal` (self-scope), and the preflight (request-scoped). The contract's one defect is that bind is a second, unauthenticated source.
- **The seed-table compare in the interp tier is genuinely constant-time**: `Gym.verify` runs `subtle.ConstantTimeCompare` against EVERY entry for both email and secret (`eqEmail&eqSecret`), no early return — unknown user and wrong secret share one `AuthError.denied` (the negative control preserved; the wrong-secret denial re-verified in the compiled dispatch harness and the `--param device_credential=demo-student` probe returning 401).
- **The JWT-tier `unavailable` deviation is honest and disclosed twice**: `interp/identity_core.go:170-175` returns `AuthError.unavailable` for revoke_lineage/revoke_all with the in-code reason ("the v1 JWT store has no lineage index and no subject → token listing"), and GRAMMAR carries the same deviation with the dispatch guidance ("an app dispatches on `unavailable`"). The gym and compiled stores implement both verbs fully (`bel_rt_session_revoke_lineage`/`revoke_holder`).
- **The F1/F2/F3 fix batch is verified landed.** F1 (acfc738): `cmd/belay/main.go` gained the nil-Err guard + `pass10_f1_test.go` — the advisory-proof `[null]` stderr artifact is dead. F2 (f355187): the collision hint now takes the FIRST declaration's kind — `errors.NameCollision` takes the kind parameter, both call paths updated (`check/construct.go`, `check/project.go`, `check/worlds.go`) + `pass10_f2_test.go` pinning both cross-kind collision shapes. F3 (30019e9): `backend/asan_season2_test.go` (218 lines) adds the sanitizer harness for the season-two C surfaces (BEL_DECIMAL/BEL_INTERVAL/BEL_SET/bel_key_cmp/bel_list_sort/bel_map_merge) — the pass-10 process lesson ("each arc extends the ASan gate in the same increment") is now institutionalized and was honored again by this arc (AP-1 shipped `asan_session_test.go`, AP-2 `TestASanIdentityLoginDispatch`, AP-3 its ASan variant, in the same commits).
- **The AP-4 pack shape**: the login template is the canonical verify→login flow (the same shape as the shipped fixtures), the revocation fns' `fn`-not-route boundary is explained honestly in-file ("the rigid-R boundary … a checker boundary, not a kernel change"), the README's manifest matches the bytes, and the pack is check-green with the route_law accounting satisfied (§Empirical).

## Empirical section (verbatim)

All probes at HEAD efd7684, binary `/tmp/opencode/belay` (built clean: `go build -o /tmp/opencode/belay ./cmd/belay` exit 0; `go vet ./interp/ ./backend/ ./check/` clean). Scratch rigs under /tmp/opencode/p11.

### P11-A-1 — the bind-for-email hole (CONFIRMED x3, escalated)

**(1) The pack's own template is the exploit.** `device.belay` copied verbatim from `packs/belay/auth/src/`:

```
$ belay check device.belay
{"file":"device.belay","decls":2,"ok":true,"route_law":"no_route_without_identity: 1 routes, 1 public, 0 public_write, all accounted"}
exit 0
$ belay run --route 'POST /device/exchange' --param device_credential=student@demo.belay device.belay
routes: 1 checked and dispatchable [POST /device/exchange]
<session Student>                                    <- full authenticated session; NO secret anywhere
exit 0
```

**(2) The negative controls prove bind's credential IS the email:**

```
$ ... --param device_credential=stranger@demo.belay   (unknown email)
{"status":401,"error":"AuthError.denied"}             exit 0
$ ... --param device_credential=demo-student          (the actual SECRET, as evidence)
{"status":401,"error":"AuthError.denied"}             exit 0   <- bind matches u.Email ONLY
```

**(3) The escalation — no input at all, the Admin minted from a body literal** (`bind_admin.belay`: route body `identity.bind("admin@demo.belay")` → dispatch ok → `identity.login(p)`; no params, no tainted input):

```
$ belay check bind_admin.belay
{"file":"bind_admin.belay","decls":2,"ok":true,"route_law":"no_route_without_identity: 1 routes, 1 public, 0 public_write, all accounted"}
exit 0
$ belay run --route 'POST /admin/exchange' bind_admin.belay
routes: 1 checked and dispatchable [POST /admin/exchange]
<session Admin>                                       <- the ADMIN identity, from a public route, zero input
exit 0
```

Mechanism: `interp/identity.go` `Gym.bind` — `if subtle.ConstantTimeCompare([]byte(evidence), []byte(u.Email)) == 1 { match = i }` → returns `PrincipalValue{Role: u.Role, User: u.ID, …}`; `Gym.login(p)` mints from the passed principal's Role/User with no re-check. The compiled tier is unaffected: `bel_call_identity` (backend/runtime/runtime.c) dispatches verify/login/principal/logout/verify_csrf/revoke_lineage/revoke_all — there is no `bind` case, so a compiled program's bind dies "`identity` method is not compiled" (fail-closed divergence, gym-only hole).

### P11-A-2 — the freshness window matrix (overflow fail-open CONFIRMED; negative mitigated)

Fixture shape (per `interp/ap3_test.go`'s `TestFreshnessWindow` source), three windows:

```
=== window: 2000 ===
check: {"file":"fresh_2000.belay","decls":2,"ok":true,"route_law":"... 1 routes, 0 public, ... all accounted"}  exit 0
run:   routes: 1 checked and dispatchable [GET /fresh]
       mint: h=1 role=Student user=s1 school= write=0 exp=0
       {"status":500,"error":"internal"}              <- the guard FIRES (no session -> stale) — but see P11-A-2b
       exit 0

=== window: -1 ===
check: [{"id":"E_PARSE-1",...,"line":1,"col":14,"message":"unexpected `-` (did you mean `->`?)",...}]  exit 2
       <- MITIGATED: the grammar has no negative Int literal in the claim position

=== window: 99999999999999999999 ===
check: {"file":"fresh_99999999999999999999.belay","decls":2,"ok":true,"route_law":"... all accounted"}  exit 0
run:   routes: 1 checked and dispatchable [GET /fresh]
       mint: h=1 role=Student user=s1 school= write=0 exp=0
       1                                              <- THE BODY RAN — unauthenticated, no session, guard disabled
       exit 0
```

Mechanism: `interp/freshness.go` `RouteFreshWindow` — `n, err := strconv.ParseInt(w.Value, 10, 64); if err != nil || n < 0 { continue }` → a 20-digit literal overflows ParseInt → the claim is skipped → the guard never applies; `backend/route_emit.go` shares the same function, so the compiled table emits `INT64_C(0)` ("no freshness claim") too. The run harness passes `nil` RouteAuth (`cmd/belay/run.go:595`), so the overflow case is the FULL bypass demonstrated: a `requires fresh(p, …)` route executed its body for a request with no session at all. The 2000 case fired the guard (the mint line is the Principal binder's, before the guard) but surfaced as P11-A-2b's 500.

### P11-A-2b — the stale refusal's wrong status (CONFIRMED)

The enforced-window run above printed `{"status":500,"error":"internal"}` — GRAMMAR (AP-3 section): "Over the socket the interpreter maps it to `403`"; `MapAuthError`'s doc comment (`interp/route.go`): "a preflight refusal and a body-returned AuthError cannot disagree about the outward status/body." `mapRouteErr` maps only `denied`/`expired`/`csrf` (+ LookupError.missing, DbError.conflict/stale); `AuthError.stale` falls through to `RouteResponse{Status: RouteStatusInternal, Error: "internal"}`. The compiled preflight is correct (`serve.c`: `set_owned_error(resp, 403, "AuthError.stale")`). Fail-closed (the body never ran in the 2000 case) — the defect is the dishonest status, not a bypass.

### P11-A-3 — the legacy zero-record (code-read confirmed; socket repro not pinned)

The socket repro mirroring `TestCompiledLoginServe` (guest route returning its own session value → assert the store row's idle deadline) was scoped but not executed before the budget closed; the finding stands on the code: `serve.c`'s fallback branch — `memset(&srow, 0, sizeof srow); srow.role = rr.value.s; …; srow.expires_at = rr.value.i;` then `bel_rt_session_mint` — produces `created=0, lineage=0, idle_ttl=0, idle_expires_at=0`. Resolve semantics (`session.c:319-347`): `idle_expires_at == 0` → the idle deadline is DISABLED (immortal-idle); `lineage == 0` → `bel_rt_session_revoke_lineage` refuses (`if (st == NULL || lineage == 0) return 0;`); `created == 0` → freshness always stale (fail-closed). Reachable from a guest-accepting route whose body returns its bound session value without calling `identity.login` — the "re-issue my session" pattern. The honest side-channel branch takes precedence whenever `g->login_token` is set, so the legacy branch only fires for handlers that mint nothing themselves.

### The fix-batch verification + the targeted gate

```
$ go test -count=1 -run 'TestAP3|TestAp3|TestFresh|TestSession|TestIdentityLogin|TestGymLogin|
    TestAuthCoreMint|TestVerifyPrincipal|TestIdentityVerify|TestBelayAuthPack|TestPass10F1|TestPass10F2|TestLogin' ./...
ok  github.com/belay-lang/belay/authcore   0.322s
ok  github.com/belay-lang/belay/backend    18.332s      <- identity_login, session, AP-3 C harness, ASan variants
ok  github.com/belay-lang/belay/check      0.038s       <- pass10_f2
ok  github.com/belay-lang/belay/cmd/belay  0.025s
ok  github.com/belay-lang/belay/interp     0.389s       <- ap3, freshness, login, auth pack
ok  github.com/belay-lang/belay/pack       0.014s
```

The binary's own negative controls (from the repros above): unknown bind evidence → 401 denied; wrong verify secret → 401 denied; enforced-window no-session → refusal (guard fires); missing/bogus cookie → 401 (pinned by `TestCompiledLoginServe`, green in the run).

## Per-surface verdicts

| Surface | Verdict | Driven by |
|---|---|---|
| 1 — AP-1 the kernel session store (both tiers) | **APPROVE-WITH-NOTES** | The dual-TTL order, the write-back scope, the cap, delete-on-expiry, and the digest/entropy/eviction hygiene held under both code-read and the store tests; the note is P11-A-3 (the legacy zero-record branch mints immortal-idle, lineage-less records — the AP-1 "recorded deviation" was closed for the side-channel path only). |
| 2 — AP-2/AP-2b-i the dispatch case + the login(p) contract | **APPROVE-WITH-NOTES** | The contract is right in every tier: login mints from a Principal row only, no credential table, last-mint-wins, the side-channel discipline is clean, the anti-oracle holds end to end; the notes are the enforcement hole one verb upstream (P11-A-1 — bind is an unauthenticated principal source the contract's "VERIFIED" assumption silently trusts) and P11-LOW-2 (the argument-directed-vs-request-scoped divergence undocumented). |
| 3 — AP-3 the freshness window + rotation lineage | **APPROVE-WITH-NOTES** | Rotation lineage (same lineage + created survives rotation; revoke-lineage kills the family; revoke-by-holder scoped to user+role) is faithful to OWASP and pinned by tests; the notes are P11-A-2 (the overflow window silently disables the guard in BOTH tiers — fail-open on an in-shape literal) and P11-A-2b (the interp stale refusal is a 500, not the documented 403). |
| 4 — AP-2a the verify affordance | **APPROVE** | The seeded compare is table-wide constant-time in the gym tier (no early return, one denied for unknown-user and wrong-secret), the compiled dispatch harness re-pins the wrong-secret denial, the seed tables are parity-pinned, and the unused-secret probe (bind(demo-student) → denied) confirms the secret is not bind's credential. The compiled strcmp timing asymmetry is recorded as P11-LOW-1 (a claim-scope note, not a defect in the gym claim). |
| 5 — AP-4 the auth pack | **APPROVE-WITH-NOTES** | The pack is check-green, the manifest matches, the login and revoke_all templates are the right shapes and the fn-not-route boundary is explained in-file; the note is P11-A-1's institutionalization — `device.belay` ships the bind-for-email chain as the canonical remember-device route, and P11-LOW-3 (`revoke_session_lineage` revokes the just-minted lineage). The template needs the bind fix in the same increment that fixes the verb. |
| 6 — the pass-10 fix batch (F1/F2/F3) | **APPROVE** | All three landed with their pinning tests; the targeted gate is green; the ASan-in-the-same-increment rule F3 institutionalized was honored by this arc's own commits. |

## Fix candidates (priority order — the design decisions route to the lead)

- **F-A — P11-A-1 (High): bind's credential must be a SECRET.** Two shapes, lead's call: (1) the seeded table gains a device-secret column (each user a long-lived remember-device credential distinct from the login secret — the OWASP separate-credential shape the pack comment actually describes), and `Gym.bind` compares against THAT constant-time, table-wide; or (2) bind delegates to the verify affordance (bind ≡ verify under a different intent label) until the device surface lands. Either way: the pack's `device.belay` and its README row are updated in the same increment, the demo CSRF/docs get the same treatment, and a redteam fixture pins "bind with the login email → denied." If the lead instead ratifies the demo bind as a stand-in, the disclosure must be as loud as the `demo-csrf-*` one ("a documented test convenience, not a security claim") — and the pack template must NOT ship it as a production-shaped route.
- **F-B — P11-A-2 (Med): the enforced-shape window must be refused, never silently disabled, when it cannot be enforced.** `RouteFreshWindow`'s overflow/`n < 0` legs should surface a check-time E_CLAIM-style diagnostic ("the freshness window must fit Int64 milliseconds") instead of `continue`-ing into "no claim" — the at_most precedent covers OTHER SPELLINGS (compound claims, non-symbols), not literals that parse as the enforced shape but fail the range. Pin: `fresh(p, 99999999999999999999)` → exit 2, and a socket/run assertion that a no-session request to a fresh-gated route never executes the body.
- **F-C — P11-A-2b (Med): `mapRouteErr` gains `case e.Type == "AuthError" && e.Case == "stale": → 403 "AuthError.stale"`.** Pin with a run-socket assertion that the interp stale refusal and the compiled preflight refusal carry the same status/body (the `MapAuthError` "cannot disagree" property, now actually true for the case AP-3 added).
- **F-D — P11-A-3 (Med): the legacy zero-record branch is deleted or made honest.** Preferred: delete it (every emitted route mints through `identity.login`; the fallback exists only for hand-built C tables — if it must survive for those, mint with `created = bel_now_millis(g)`, the gym TTLs, and a real lineage). Pin: a guest route returning its own session value mints a record with a live idle deadline and a nonzero lineage.
- **F-E — P11-LOW-1 (Low): scope README:1187's constant-time sentence** ("the gym tier's `identity.verify`") or extend the compiled demo's compare to the gym's table-wide shape.
- **F-F — P11-LOW-2 (Low): document the compiled `principal`/`logout` request-scoped semantics** in GRAMMAR's verb table (one sentence each), or thread the session argument's store row where the compiled tier can name one.
- **F-G — P11-LOW-3 (Low): the pack's `revoke_session_lineage` becomes the caller-revokes-their-presented-session shape** (a route-adjacent fn taking the presented session) or is re-labeled to say it re-authenticates-and-kills-the-new-lineage; the credential-change intent belongs to `revoke_all_sessions`, which the template already ships.

## Final verdict

**APPROVE-WITH-BLOCKING-FINDINGS (P11-A-1 must fix before the auth story is called closed).** The auth story's STORE and CONTRACT half is sound: the dual-TTL discipline, the digest-at-rest store, the fail-closed entropy, the side-channel token discipline, and the anti-oracle all held end to end under adversarial probing — the kernel issues the token and only the transport carries it, exactly as the commits claim. The holes are in the AFFORDANCES and the ENFORCEMENT EDGE, not the kernel: bind grants the verified Principal the contract assumes for the price of a public email (and the pack ships that chain as a template), the freshness guard silently disables itself on one overflow literal in both tiers, and the interp tier betrays its own documented 403 with a 500. This is the pass-9 lesson recurring at the auth arc: the demo tier and the boundary parse are where the claims and the bytes diverge — the gym's "stand-in" verbs need the same adversarial standard as the kernel they stand in for, because programs (and templates) are written against them. The compiled tier, the session store, and the contract shape need no rework; the fix batch is five small diffs (F-A..F-D plus the two one-line docs/verb notes), of which F-A is a design decision the lead owns.
