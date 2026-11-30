# Pass 6 — Lane A (serve adapter), slot A1 — findings

**slot / model-id (verbatim) / pin / lane**
- slot: A1
- model-id: seaglass-alpha-free (provider `opencode`, model `seaglass-alpha-free`; no aliasing)
- pin: `646a72886ac5a13ccf889a7fe168b38bd9472da8` (`git rev-parse HEAD`, verbatim; clean tree except pre-existing `.redteam` noise noted below; repo read-only; no source edits, no commits, no pushes)
- lane: **A — transport & identity** (`cmd/belay/serve.go`, `interp/route.go`, `interp/identity.go`, `interp/program.go`)
- build: `go build -o /tmp/opencode/belay ./cmd/belay`, Go `go1.27.4-X:nodwarf5 linux/amd64`, binary sha256 `7df0031af89be21bfd4cbbd4903ee892f0221657e1e5efc81a49b077ff1b6d60`
- fixture: `testdata/identity/serve_gym.belay`, launched `belay serve --listen 127.0.0.1:18099 testdata/identity/serve_gym.belay` in repo cwd; repo `.belay-policy` (TEST-ONLY) `grant --listen`. Server self-confined Landlock ABI 11. Probe scratch repo `/tmp/opencode/p6a1/` (+ its own `.belay-policy`, `git init`) — outside the audited repo.
- method: shallow-wide sweep, not a proof session. Evidence contract per §4.5. **Verdict mapping used: my task's CONFIRMED/UNDECIDED/REFUTED** (pass6 §6.1 grade names in `(grade:…)`; a DEFENSE-HELD row = attack refused, `REFUTED` = hypothesis does not land).
- pre-existing repo state at start (untouched): ` M .redteam/agent-review-handoff.md`, `?? .redteam/dissent/dissent-2026-11-30-run-arc.md`.

---

## Verdict table (Lane A hypotheses)

| id | hypothesis | verdict | severity | grade |
|---|---|---|---|---|
| P6A1-01 / H-A1 | token map `rt.cookies map[string]int64` unbounded, never evicted | **CONFIRMED** | medium (local-only, slow memory DoS; no authz break) | ACCEPTED-CANDIDATE (P6-B1) |
| P6A1-02 / H-A2 | re-mint on every 200 session-bearing result grows the map | **CONFIRMED** (code + empirical non-invalidation; same-id re-mint code-confirmed) | medium (compounds P6A1-01) | ACCEPTED-CANDIDATE (P6-B1) |
| P6A1-03 / H-A3 | `Set-Cookie` lacks `Secure` / `Max-Age` (+ no `__Host-`) | **CONFIRMED (transport fact)**; real-exposure-on-loopback part **UNDECIDED** (needs a browser; not a violated stated claim) | low/info on v1 loopback | ACCEPTED-DESIGN / UNDECIDED residual |
| P6A1-04 / H-A4 | method `EqualFold` lets `get`/`post` reach a route — **FIXED at pin** | **REFUTED / DEFENSE-HELD** (calibration probe holds); residual `Program.Route` EqualFold still present (defense-in-depth note) | none / informational | DEFENSE-HELD + note |
| P6A1-05 / H-A5 | mutex held across response write / body read; one slow client = DoS | **CONFIRMED** (slow-body-under-lock empirically measured; slow-write-under-lock code-confirmed; bounded by Read/WriteTimeout) | medium (local single-tenant DoS; serialized executor already documented) | ACCEPTED-CANDIDATE (P6-B1) / overlaps documented serialized executor |
| P6A1-06 / H-A6 | `localhost.` / IPv6-mapped loopback bypasses loopback check | **REFUTED** for `localhost.` + mapped-IPv6; **CONFIRMED residual**: bare name `localhost` accepted without verifying resolution → poisoned resolver can bind non-loopback; no post-bind re-check | medium (requires resolver control = already local admin; still breaks "v1 serves loopback only"; Landlock can't rescue address) | REFUTED + residual ACCEPTED-CANDIDATE |

Cross-lane observations (NOT Lane-A hypotheses; flagged, not graded here):
- **X-1 CSRF token is forgeable**: gym `identity.verify_csrf` accepts literal `"demo-csrf-"+session.User` (`interp/identity.go:173`); subjects `s1,s2,t1,t2,a1` are public (`interp/identity.go:32-40`, `docs/GRAMMAR.md` §demo table). docs say test-tier, production `go.auth_core` uses HMAC, "not a security claim". Lane D. (One `grep` + read.)
- **X-2 `Program.Route` still `strings.EqualFold`** (`interp/program.go:226`) although serve `match()` now exact-matches `route.Method != r.Method` (`serve.go:677`) and passes canonical `route.Method`. Transport-closed; inner layer not tightened. (One read.)
- Also observed (not a claim violation): absolute-form request-target `GET http://other/student/1/report` routes by `r.URL.Path`, `Host` ignored (still needs valid session); NUL-in-`:id` → 500 not silent truncation; `AuthError.expired→401`, `AuthError.csrf→403`, `LookupError.missing→404`, `AuthError.locked/missing/unavailable→500`, transport-miss→404 (already fixed at pin, H-C1; not re-graded).

---

## Findings (contract shape)

### P6A1-01 / H-A1 — token map unbounded, no eviction — **CONFIRMED**
- **surface:** `cmd/belay/serve.go:76-79` (`mu sync.Mutex; cookies map[string]int64`), `mintCookie` `serve.go:792-803`, `resolveCookie` `serve.go:771-786`.
- **claim attacked:** docs `docs/GRAMMAR.md:3331-3348` "opaque token … session-scoped … Sessions are per-process … bounded"; code comment `serve.go:48-49,55-56`; no cap/rotation is documented. Hypothesis H-A1: map unbounded + never evicted.
- **claim verbatim:** `// opaque cookie token -> gym session id` / `// The token is 32 random bytes, **never the gym's predictable integer session id** … On each request the adapter resolves token → per-process session store → live SessionValue`. No "bounded" wording; H-A1 says unbounded.
- **probe + observed (command + verbatim):**
```
POST /login  body: email=student@demo.belay&secret=demo-student   (repeated N times)
HTTP/1.1 200 OK
Set-Cookie: belay_session=<43-char base64url>; Path=/; HttpOnly; SameSite=Lax
```
```
python3 ... N=5000 loop over http.client POST /login ...
minted 5000 logins in 2.8s; VmRSS 2092 -> 2092 kB (+0)
distinct tokens: 5000
sample status codes (mix of early/late tokens): [200] n= 25     # tokens[0] (minted 1st) STILL 200 after 5000 logins
```
  - `GET /student/1/report` with `Cookie: belay_session=<tokens[i]>` → `(200, b'Row{id: 1, name: "Ritchie", owner: .s1, school: .sch1, tag: .gamma, value: 909}\n')` for both earliest and latest tokens.
  - `id=1 -> (200, …)`; first token valid right after: `200`.
- **code path (why):** `mintCookie` only ever `rt.cookies[token]=s.ID`; nothing iterates to drop; the **only** `delete(rt.cookies, c.Value)` is `serve.go:783` inside `resolveCookie`, lazily, only for the *same* token on a later request *after* `ResolveSession` returns `!ok` (logged-out / TTL-expired / unknown id `id==0` / `s.Role==""`). No cap, no LRU, no TTL sweep, no `logout` hook, no cleanup goroutine. Tokens for a **dead session id** linger in memory until presented again. Map is per-process, restart clears (D-SESS).
- **not an authz break:** old tokens still only resolve a *live* session; `ResolveSession` re-checks `ExpiresAt` (`identity.go:237-239`) and logout deletes `g.sessions[id]`. The issue is unbounded memory retention, not authority.
- **severity:** **medium.** Local-only (loopback v1), needs a session-returning 200 route reachable repeatedly; growth ~43 bytes/token + map overhead per request; my 5000 run's RSS delta was 0 kB at this N (not provably leaking pages at 5k; **the absence of any bound in code is the finding**; measured RSS at higher N not confirmed — see UNDECIDED note).
- **smallest repair:** cap the map; on `mintCookie`, first **remove any existing token(s) mapping to the same session id** (or store session→token reverse map); `delete` on logout/expiry; periodic sweep of `rt.cookies` whose `ResolveSession` fails; document a max. (One mutex already held; no concurrency change.)

### P6A1-02 / H-A2 — re-mint on every 200 grows it — **CONFIRMED**
- **surface:** `cmd/belay/serve.go:639-657`; `interp/route.go:326-347` (`MapRouteResponse` `case "ok": Value=e.Payload`, then `resp.Value.(interp.SessionValue)`); `interp/identity.go:186,218` (`resultOK(s)`); `interp/program.go` route results.
- **claim attacked (verbatim):** `serve.go:641-657` comment `// D-SESS: a session-bearing result sets the cookie. The cookie carries an opaque random token, never the predictable integer.` and docs `GRAMMAR.md:3331` "**A route that returns a session-bearing value (`Result.ok(session)` or a bare `Session`) sets `Set-Cookie: belay_session=<opaque token>`**". `MapRouteResponse` returns `Value: e.Payload` for `Result.ok`. Hypothesis H-A2: re-minting on every 200 grows the map.
- **mechanism:** on `resp.Status==200`, `if s, ok := resp.Value.(interp.SessionValue); ok { mintCookie(s) }`. `mintCookie` always `rand.Read(32)` + insert; **never removes**. `MapRouteResponse` unwraps `Result.ok(session)` → `resp.Value=SessionValue`, so **`Result.ok(session)`, a bare `Session`, and `Result<Session<R,Write>,…>` all trigger re-mint**. `resp.Value` for `Result.ok(<non-session>)` does not. No route-law restriction on which routes may return a session.
- **which routes in serve_gym:** only `POST /login` returns session (`Result.ok(Session)`, `identity.login` mints a **new** session id `g.sessionNext++`, `identity.go:209-218`). `GET /student/:id/report` returns `Result<Row,…>`. In `testdata/identity/serve_db.belay`, same + `GET /student/count` (`Int`). So on the stock fixture, growth comes from repeated `POST /login`, not from a stable-session re-mint. **Same-id re-mint path exists in code:** `identity.verify_csrf` returns `resultOK(s)` with **unchanged `s.ID`**, `s.Write=true` (`identity.go:173-187`), docs `GRAMMAR.md:3531` "`identity.verify_csrf(session, token)` returns `Result<Session<R, Write>, AuthError>`… on success it returns the session with its write bit set" + `GRAMMAR.md:3331` session-bearing→Set-Cookie → **a verify-csrf-style route would mint a second token for the *same* session id on every 200**. On serve_gym the route law (`E_NO_IDENTITY`, `E_GET_SAFETY`, `E_SESSION`, write-Principal preflight `principalSatisfied`) blocked my minimal attempt to *express* such a route in a 2-route scratch fixture — so **same-id empirical double-mint is CODE-CONFIRMED, not over-the-wire reproduced**; flagged honestly.
- **probe + observed:** repeated `POST /login` → `200` + new `Set-Cookie` each time; `distinct tokens: 5000`; earliest token still `200`. (Same output as P6A1-01.) Old token is **not invalidated** on re-mint (no `delete` in `mintCookie`).
- **severity:** **medium** (compounds P6A1-01; on serve_gym each login also creates a *new* session id in `g.sessions`, a second unbounded store; `g.sessions` itself has no eviction except `logout`/`ResolveSession`-failure-check which doesn't delete on TTL-expiry! `ResolveSession` returns `!ok` on expiry but does NOT `delete(g.sessions[id])` — `identity.go:237-239`. Cross-note.)
- **smallest repair:** replace `rand`-fresh-insert with rotation: `delete` old token(s) for `s.ID`, insert new; or mint-once per session; cap map; sweep. (`identity.go` `ResolveSession`: `delete(g.sessions,id)` on TTL-expiry; logout already deletes.)

### P6A1-03 / H-A3 — `Set-Cookie` lacks `Secure` / `Max-Age` (+ no `__Host-`) — **CONFIRMED fact; exposure UNDECIDED**
- **surface:** `cmd/belay/serve.go:650-656`; `serveCookieName` `serve.go:44`.
- **claim attacked (verbatim):** docs `GRAMMAR.md:3333-3334` "`Set-Cookie: belay_session=<opaque token>`; `HttpOnly`, `SameSite=Lax`, `Path=/`, and session-scoped." `serve.go:650-655` sets only `Name,Value,Path,HttpOnly,SameSite`. `grep -rn "Secure|Max-Age|__Host-|Expires" docs/ cmd/belay/serve.go` → no cookie `Secure`/`Max-Age`/`__Host-`. Hypothesis H-A3.
- **probe + observed (verbatim header):**
```
$ curl -s -D - -o /dev/null -X POST -d 'email=student@demo.belay&secret=demo-student' http://127.0.0.1:18099/login
HTTP/1.1 200 OK
Content-Type: text/plain; charset=utf-8
Set-Cookie: belay_session=uVJ0h5X8ckVE8m4S6AMDlwbbzh7qCeJBreTJXKAJ1SI; Path=/; HttpOnly; SameSite=Lax
Content-Length: 18
```
  token = 32 random bytes base64url-raw (`rand.Read`, `serve.go:796-800`), 43 chars, never the integer id; **un-fixable:** server only accepts tokens it minted (`rt.cookies` lookup; unknown→no session→401 on Principal / Guest on Session; `mintCookie` requires `ResolveSession`, `serve.go:793`). **unreusable across restart** (restart=re-login, in-memory map + `g.sessions`, D-SESS). Not re-verifying any part of this beyond one live login + `strings` inspection.
- **absent flags analysis:** no `Secure` — cookie would be sent over cleartext; v1 is **loopback-only HTTP** and docs name **public-bind deferred, requires TLS** (`GRAMMAR.md:3306-3313` "public bind … requires TLS termination (the session cookie and the CSRF write bit cross the wire)"). `SameSite=Lax` not `Strict`. No `Max-Age`/`Expires` — **session-scoped** (docs explicitly say session-scoped); server-side lifetime is `ExpiresAt = nowMillis + sessionTTLMillis` (`identity.go:215`; `ResolveSession` re-checks, `identity.go:237-239`), independent of cookie persistence. No `__Host-`; no `Domain` → **host-only** cookie. `Path=/`.
- **"can a cookie be scoped/overwritten by another path?"** Cookie is `Path=/`. Belay only emits `Path=/`. Overwriting requires same host+path; **cookies are not port-scoped** and **`localhost` and `127.0.0.1` are different hosts**. On `http://localhost:PORT`, another same-site page on `http://localhost:OTHERPORT` shares the host and `SameSite=Lax` (same-site ignores port) — a "cookie-tossing / session-fixation" residual. **Not proven here** (no browser automation in scope; Lane-A transport probe only). No `__Host-` would harden. Docs don't claim `Secure`/`__Host-`; they *do* claim no public bind.
- **severity:** **low/info** on documented v1 loopback. **UNDECIDED** sub-item: real exposure of missing `Secure`/`__Host-`/no-Max-Age via cookie tossing or same-site-localhost needs a browser-level test; blocking question: "In the target browser, can a same-site page on another localhost port set/override `belay_session`, and does `SameSite=Lax` still send it on same-site requests?" (feeds Phase B.)
- **smallest repair:** set `Secure` (or `__Host-belay_session` + `Secure` + `Path=/` + no `Domain`) once public-bind/TLS lands; keep session-scoped; consider `SameSite=Strict`; document; ensure `__Host-` name; re-test. Given v1 loopback + documented no-TLS-public-bind, not a current claim violation.

### P6A1-04 / H-A4 — method `EqualFold` — **REFUTED / DEFENSE-HELD** (fixed at pin; residual noted)
- **surface:** `cmd/belay/serve.go:668-687` `match()`, `serve.go:677` `if route.Method != r.Method`; `interp/program.go:220-227`; `syntax/parse.go:331-345`; `check/scope.go`. Fix diff `git show 646a728`.
- **claim attacked (verbatim, fixed commit message + docs):** `646a728` "**exact method match** … the transport does not fold case, so a lowercase `get` is not the declared `GET` and must miss"; docs `GRAMMAR.md:3323-3325` "A transport miss (undeclared method/path, including a wrong-case method) is also 404, and the adapter matches the method exactly as the route law declares it." `serve.go:671-673` comment. Hypothesis H-A4 **stated as already-fixed; verify + hunt residual.**
- **probe + observed:** fixture routes `GET /student/:id/report`, `POST /login`. `parseRoute` canonicalizes to `GET/POST/PUT/DELETE`; no lowercase declaration possible; `syntax/tok.go` keyword `GET`/`POST`. Go `http.Server` does **not** case-fold `r.Method`. Verbatim:
```
GET      401 {"status":401,"error":"AuthError.denied"}        # match ok; auth then 401 (no session)
get      404 {"status":404,"error":"LookupError.missing"}
Get      404 {"status":404,"error":"LookupError.missing"}
gEt      404 {"status":404,"error":"LookupError.missing"}
GETX     404 ...  POST 404 ... PUT 404 ... DELETE 404 ... HEAD 404 ... OPTIONS 404      (on GET route)
POST     200 <session Student>                                 (on POST /login)
post     404 {"status":404,"error":"LookupError.missing"}
Post 404  pOsT 404  PUT 404  DELETE 404  GET 404               (on POST /login)
# raw socket (python socket):
get /student/1/report HTTP/1.1   -> HTTP/1.1 404 Not Found  {"status":404,"error":"LookupError.missing"}
GET  /student/1/report (2 spc)   -> HTTP/1.1 400 Bad Request  (Go net/http, pre-handler)
GET\t/student/1/report           -> HTTP/1.1 400 Bad Request
 GET /student/1/report (lead sp) -> HTTP/1.1 400 Bad Request
GET /student/1/report (control)  -> HTTP/1.1 401 Unauthorized {"status":401,...}
```
  matching order: `match()` runs **before** `principalSatisfied`, so a 404 (method miss) is distinguishable from a 401 (route hit, no session) — that's **Lane-C** (H-C2 oracle), not method case. Note `requestParams` `if r.Method != http.MethodGet && r.Method != http.MethodHead` only runs *after* match; no `HEAD` routes exist; can't be reached with non-canonical method.
- **hunt residual (code-read, empirically bounded):** (a) `Program.Route` `strings.EqualFold(r.Method, method) && r.Path==path` (`program.go:226`) — **not reached with non-canonical method via serve** (`match` exact-first + `route.Method` passed; parser canonicalizes). Same `EqualFold` *is* used by **`belay run --route 'get /x'`** (RUN-1 non-socket, `interp/route.go:58-72`, `strings.ToUpper` in `want`) and any direct `Program.Route` caller — outside serve transport. (b) `requestParams` uses exact `http.MethodGet`/`http.MethodHead`. (c) `requestSegments` splits `EscapedPath`, `url.PathUnescape` per segment — a method-cased path can't be smuggled. (d) `matchRoutePath` literal segments **case-sensitive**, `%72eport`→`report`, `%31`→`1`, `%2F` stays in-segment, `..`/`%2e%2e` don't escape, `//`,trailing-`/`,trailing-`%20`,`report%2F`,`1%2Freport`,NUL-trailing→no match; **absolute-form** `GET http://other/...` matches by path (see cross-note; not method). (e) `Program.Route` also `strings.TrimSpace`+`ToUpper` in `want` (diagnostic only).
- **severity:** none. **DEFENSE-HELD.** Residual `X-2` is defense-in-depth, not exploitable on serve at the pin.
- **smallest repair:** (optional) make `Program.Route` exact `r.Method==method` (keep EqualFold only at RUN-1 boundary intentionally, or not); document `PUT`/`DELETE` routes + no-HEAD; nothing required for H-A4.

### P6A1-05 / H-A5 — mutex held across response write / body read; slow client = DoS — **CONFIRMED**
- **surface:** `cmd/belay/serve.go:597-666` `handle`, `rt.mu.Lock(); defer rt.mu.Unlock()`, `requestParams` `r.ParseForm()` under lock `serve.go:703-714`, `fmt.Fprintln(w,…)` `serve.go:660`, `writeRouteError` under lock; `http.Server{ReadHeaderTimeout:5s, ReadTimeout:15s, WriteTimeout:30s, IdleTimeout:60s}` `serve.go:566-572`; `serveMaxFormBytes=1<<20`; `handler` comment `serve.go:593-596` ("one mutex per request… honest v1 trade-off; throughput is not the thesis"); serialized executor also **documented** `GRAMMAR.md` RUN-2 + pass6 §6.1 ACCEPTED-DESIGN.
- **claim attacked (verbatim):** `serve.go:593-596` "**Every request runs under one mutex**… throughput is not the thesis, determinism and a small auditable surface are." Hypothesis H-A5: can one request hold the lock unboundedly (slow body, blocked write) and deny service? Is the lock held across response write? **Code: yes — `defer rt.mu.Unlock()` runs after `w.Write`.** It is bounded, not unbounded, by server timeouts.
- **probe + observed (slow trickling body; verbatim):**
```
# thread S: POST /login, Content-Length: 100, Content-Type form, send "email=st" (9 of 100 bytes), then STALL (hold socket 25s)
# t=0.8s main thread measures concurrent request:
concurrent GET while slow POST holds lock: status=401 body=b'{"status":401,"error":"AuthError.denied"}\n' latency=14.21s
concurrent login after: latency=0.00s
```
  Concurrent request latency **14.21 s** (blocked on `rt.mu`, then proceeds once slow ParseForm hits `ReadTimeout`≈15 s → `ParseForm` error → `500` → unlock; slow's own `recv` then `Bad file descriptor` after we closed). Second concurrent call after unlock: **0.00 s**. Slow request **cannot** make the client's other traffic permanently hang; it can **hold the single global lock ~ReadTimeout (15s)** per slow request, and (by code) **~WriteTimeout (30s)** on a blocked response write.
- **1 MiB bound + failure path (observed):** `POST /login` with 1.1 MB `pad=` body → `(500, {"status":500,"error":"internal"})`, `MaxBytesReader`, then server responsive; `serve.err` logs `belay serve: parse form: …` (operator-side; `rt.log`, never client). `1 MiB` = `serveMaxFormBytes=1<<20`. Also reached only for non-GET/HEAD *after match*, and **under lock**. Blocked/oversized body still holds lock until `ReadTimeout`/`MaxBytesReader`.
- **GET/HEAD:** no body read (`requestParams` skips `ParseForm`); but GET still runs the full interpreter under lock (`in.RunRouteAuth`) — **a slow/expensive route under fuel `--fuel N` (default `interp.DefaultFuel`) holds the lock for its full execution; `--fuel` bounds steps, not wall-clock; `WriteTimeout` bounds write; `RunRouteAuth` has no per-request context/timeout tied to lock** → a CPU-heavy request under lock stalls all others (not separately timed; code-confirmed; `--fuel` bounds eval steps; `foreign-timeout` bounds foreign calls `serve.go:112,411`; `interp` `E_FUEL`). Serialized = no concurrent gym use; correctness trade.
- **slow WRITE part:** `fmt.Fprintln(w,…)` + `writeRouteError` are called under lock; a client that never reads + a response > socket buffer → `w.Write` blocks under lock until `WriteTimeout` (30s) then errors (`serve.go:660-662` logs `write response`; error not propagated to lock). **Not independently timed** (responses here are small `<session Student>`/`Row{…}`; no large-output route on fixture; Go still returns `w.Write` error). Code-confirmed.
- **`ReadHeaderTimeout` 5s** slow-header protection is **outside** the lock (net/http applies before `handle`); not holding `rt.mu`.
- **severity:** **medium** local single-tenant DoS. Availability only; no authority/data leak; recoverable; **already partly accepted** ("serialized executor … ACCEPTED-DESIGN"; documented). **Confirmed delta:** lock spans body-read *and* response-write *and* full route exec; per-slow-request ~15s/30s stall; repeatable ⇒ effective outage; no separate cheap-path. 
- **smallest repair:** do **not** hold `rt.mu` across body read or response write: read+`ParseForm` body **before** `rt.mu.Lock()`, render response body **before** lock, `w.Write` after `Unlock`; hold lock **only** around `gym` mutation + route exec; add `context.WithTimeout` on request; consider `http.Server.BaseContext`; keep `ReadTimeout/WriteTimeout/MaxBytesReader/ReadHeaderTimeout`; note Go's per-conn write already has `WriteTimeout`. (Even simpler minimal: `w` buffered then single `w.Write` after unlock.)

### P6A1-06 / H-A6 — `localhost.` / IPv6-mapped loopback bypass — **REFUTED**; residual **`localhost` name not resolution-verified** — **CONFIRMED**
- **surface:** `cmd/belay/serve.go:239-272` `loopbackListenAddr`, `isLoopbackHost`; `net.Listen("tcp", addr)` `serve.go:181`; `net.SplitHostPort`; `net.ParseIP(...).IsLoopback()`; then `listenerPort(ln.Addr())`, `banner` prints `ln.Addr()`; `interp.SelfConfine(...Port...)`.
- **claim attacked (verbatim):** `serve.go:239-241` "**v1 refuses a non-loopback bind loudly**"; `serve.go:262-265` "**accepts only the explicit loopback spellings** … **does not resolve arbitrary names**"; docs `GRAMMAR.md:3301-3303` "**The default and the only accepted bindings are loopback (`127.0.0.1`, `::1`, `localhost`, or `:0`…). A non-loopback bind is refused loudly.**" + `serve.go:488` "loopback only in v1". Hypothesis H-A6.
- **code:** `isLoopbackHost(host) = strings.EqualFold(host,"localhost") || (net.ParseIP(host)!=nil && ip.IsLoopback())`. Go `net.ParseIP` is strict; `IP.IsLoopback()` = `To4()!=nil ? ip4[0]==127 : ip.Equal(::1)`; `::ffff:a.b.c.d`.`To4()`→`a.b.c.d`. **No post-`net.Listen` re-verification that `ln.Addr()` is loopback.** Go `net.Listen("tcp", …)` resolves names through the **system resolver** (`/etc/hosts`, NSS, `nss-myhostname`). Landlock `PortRuled` restricts **port**, not **address** (`serve.go:503-512`), can't rescue.
- **probe + observed:** launched `belay serve --listen <X>:PORT testdata/identity/serve_gym.belay`, captured exit + stderr; killed `belay`. Verbatim:
```
LISTEN=localhost.:PORT        REFUSED: ... "localhost." is not a loopback address; v1 refuses a public bind
LISTEN=0.0.0.0:PORT           REFUSED ...                 LISTEN=[::]:PORT            REFUSED ...
LISTEN=[::ffff:127.0.0.1]:P   STARTED  (::ffff:127.0.0.1 IS loopback; binds 127.0.0.1)
LISTEN=[::ffff:8.8.8.8]:P     REFUSED ...                 LISTEN=[::1%lo]:P           REFUSED ...
LISTEN=127.1:P                REFUSED ...                 LISTEN=2130706433:P         REFUSED ...
LISTEN=0x7f.0.0.1:P           REFUSED ...                 LISTEN=127.0.0.1.:P         REFUSED ...
LISTEN=127.0.0.1.:P           REFUSED ...                 LISTEN=LOCALHOST:P          STARTED
LISTEN=:P                     REFUSED: ... names every interface; v1 serves loopback only
LISTEN=localhost.:P           REFUSED ...                 (trailing-dot FQDN NOT accepted)
```
- **name `localhost` accepted; not `localhost.`.** `getent hosts localhost` → `::1 localhost`, `/etc/hosts` has `127.0.0.1 localhost` + `::1 localhost`; `localhost` starts on 127.0.0.1/::1 in stock env. **`127.1`, `2130706433`, `0x7f.0.0.1`, `127.0.0.1.`, `::1%lo`, `::ffff:8.8.8.8`, `0.0.0.0`, `::`, `:`, `localhost.` all REFUSED** (refusal direction safe; even though `127.1`/`2130706433` *would* dial loopback in Go, the check refuses them). `::ffff:127.0.0.1` starts but is itself loopback.
- **residual CONFIRMED (sandboxed mount namespace, `unshare -Urm`, bind-mount fake `/etc/hosts`, no repo change; non-root):**
```
== ONLY `8.8.8.8 localhost` in /etc/hosts ==
REFUSED: belay serve: listen localhost:18097: listen tcp 8.8.8.8:18097: bind: cannot assign requested address
   # net.Listen targeted NON-LOOPBACK 8.8.8.8; isLoopbackHost("localhost")==true passed; FAILED ONLY because 8.8.8.8 isn't a local address here
== `127.0.0.2 localhost` in /etc/hosts ==
SERVE_STARTED; listening on http://127.0.0.2:18097 (loopback only...)   # bound address != validated name; still loopback here; no re-check
```
  On a host where the poisoned target **is a local interface address** (e.g. a public IP assigned to eth0; `nss-myhostname`/DNS order; `localhost`→real IP in `/etc/hosts`), **`net.Listen` would bind it → public listener despite the loopback check**, while the banner claims "loopback only". Needs control of name resolution = **already local admin** in practice; recorded as a gap in the *stated invariant*, not a remote attack. `localhost.`/mapped-IPv6 attacks proper are **refuted**.
- **severity:** **medium** (conditional; invariant gap; no elevation from remote; Landlock doesn't cover address; banner/consent could misstate). **Hypothesis H-A6 as phrased: REFUTED**; residual separately CONFIRMED.
- **smallest repair:** don't accept `localhost` by name without proof; either bind literal `127.0.0.1`/`::1`, or resolve once and require **every** returned `net.IP.IsLoopback()`, **and after `net.Listen`, re-check `ln.Addr()`** (`net.TCPAddr.IP.IsLoopback()`, also reject `To4()==nil&&!Equal(::1)`), fail-closed + `ln.Close()`. Keep `localhost.`/zone/`::ffff:nonloopback`/`127.1`/`0.0.0.0`/`::`/empty refused. (If accepting name `localhost`, document resolver trust.)

---

## Cleared-area spot-checks (pass6 §3 — ONE probe each; PASS = one line; **no** re-enumeration; the rest of §3 untouched in Lane A)

**Loopback validation (cleared row):** restart probes above (`localhost.`,`0.0.0.0`,`::`,`::ffff:*`,`::1%lo`,`127.1`,`2130706433`,`0x7f`,`127.0.0.1.`,`:`,`LOCALHOST`); `localhost.`→REFUSED; mapped non-loopback→REFUSED; mapped loopback→loopback. **HELD** + residual noted in P6A1-06.
**1 MiB form bound (cleared):** 1.1 MB `pad=` on POST /login → `(500, {"status":500,"error":"internal"})`, server responsive after; `MaxBytesReader`, `serveMaxFormBytes=1<<20`. **HELD.**
**`%2F` segment handling (cleared):** `/student/1%2Freport`→404, `/student/1%2Freport`-in-`:id`… `1%2Freport`→404, `report%2F`→404, `1%2Freport`→404, `%2e%2e`→no escape; encoded `%72eport`→`report`, `%31`→`1`. **HELD.**
**Principal sealed preflight (cleared):** valid session; `GET /student/1/report?p=x&role=Admin`→500, `?p=Principal&role=Admin`→500, `?s=Student`→500, `?p=…`+unknown→500; **no request source can supply `Principal`/`Session`/capability** (`bindRouteArgs` `if supplied`→`routeParamErr`, `serve.go` `matchRoutePath` `bound` only `:name`, `principalSatisfied` reads session-only, preflight before body + binder backstop); `unknown ?foo=bar`→500. **HELD.**
**Runtime scope filtering / S3 (cleared, "one out-of-scope `row_for`; empty, not denied"):** s1 (`Student(s1)`) `GET /student/5/report`(s2-owned)→`(404, LookupError.missing)`; s2→id=1(s1-owned)→404; s2→id=2→404; non-existent id=999999→404; **same as missing; NOT 401 denied; no cross-user data; in-scope id=1→200.** **HELD.** (My first probe accidentally hit in-scope id=2; corrected.)
**Determinism (cleared):** `belay test --seed 1` ×2 → `diff` clean, both exit 0. **HELD.** (Read-only; no source touched.)
**(not a §3 row, observed) `unknown param → 500`, `PUT/DELETE/HEAD/OPTIONS → 404`, `AuthError.expired→401`, `AuthError.csrf→403`, `AuthError.locked/missing/unavailable→500`, `LookupError.missing→404`, coarse-500 literal `{"status":500,"error":"internal"}`, `writeRouteError` fixed literal `%q`, `D-RESP` no scope/param/internal leak** — Lane-C items; one-line corroboration only.

---

## Cross-layer questions / UNDECIDED residue (for Phase B; never dropped)

1. **P6A1-01 scale:** is RSS growth empirically provable at high N (e.g. 100k/1M logins) on a serve fixture? My 5000-run: `distinct tokens: 5000`, **VmRSS +0 kB**, early+late tokens `[200]`. **No bound in code is the finding**; page-level leak not measured. **Blocking question:** run N≥100k + `/proc/PID/status` VmRSS + `runtime.MemStats`? (Go heap retained map entries should grow ~50B/entry; GC won't reclaim because map holds refs.) → Phase B sizing.
2. **P6A1-02 same-id re-mint over the wire:** route-law blocked my scratch attempt (`E_NO_IDENTITY`, `E_GET_SAFETY`, `E_SESSION`, write-Principal preflight) to express `identity.verify_csrf→Result<Session<R,Write>>`. **CODE-CONFIRMED** `identity.verify_csrf`→`resultOK(s)`+docs; **not over-the-wire double-minted.** **Blocking question:** is there a route-law-legal program where one session yields two tokens on two 200s? If not, growth on stock = repeated login + `g.sessions` growth; does `g.sessions` unboundedness (no expiry sweep in `ResolveSession`, `identity.go:229-241`) matter? → Phase B.
3. **P6A1-03 cookie tossing / same-site-localhost + `Secure`/`__Host-`:** **UNDECIDED.** Needs browser. **Blocking question:** in target browser, can a same-site `http://localhost:OTHERPORT` page (or another local origin) set/override `belay_session`, and does `SameSite=Lax` still transmit it on same-site requests? Plus `Secure` viability on `http://localhost`. → Phase B.
4. **P6A1-05 slow-write + CPU-heavy-under-lock:** slow-body measured (14.21s); **blocked `w.Write` and CPU-under-lock not separately timed.** **Blocking question:** construct large-response route + non-reading client to measure `WriteTimeout=30s` blocked-write stall; measure `--fuel`-bounded-but-wall-clock-heavy route stall. → Phase B.
5. **P6A1-06 `localhost`-poison to a *local* public address:** proved net.Listen targets poisoned IP + no post-bind re-check; couldn't `ip addr add` inside namespace (no `ip`). **Blocking question:** on a host with a non-loopback local interface address, poison `localhost`→it (root), confirm public bind; then confirm proposed re-check refuses. → Phase B / local-admin precondition. `localhost.` & mapped-IPv6 refuted.
6. **`NUL-in-:id` / `id` typed-binding nuance:** `id=1%00`→500, `%31%00`→500, `1%2500`→500 (not 404, no silent truncation); `999999`→404. Could `NUL`-suffixed value reach SQL/identity? No (ParseInt rejects; ScratchDB; go.sqlite bound param — not tested on serve_db). **Noted**; not Lane-A method. 
7. **X-1 CSRF `demo-csrf-<user>` + public subjects** (Lane D): cleared elsewhere ("write-bit laundering refused"), docs say test-tier; **production `go.auth_core` HMAC** path not exercised. Not re-graded here.
8. **X-2 `Program.Route` EqualFold** residual + **`belay run --route` case-insensitive** (RUN-1, non-socket): not serve; recorded.

---

## Smallest-repair rollup (no fixes applied — read-only)
- **P6-B1 transport & session:** P6A1-01 cap + `delete`-old-token-per-session + sweep; P6A1-02 rotation + `mintCookie` remove-old; `ResolveSession` `delete` on TTL-expiry; `g.sessions` sweep; P6A1-05 `ParseForm` before lock + render before lock + `w.Write` after `Unlock` + per-request `context.WithTimeout` + (keep timeouts); P6A1-06 resolve-once + all-`IsLoopback` + post-`Listen` re-check + fail-closed; P6A1-03 `Secure`/`__Host-`/`SameSite=Strict` (when public+TLS); P6A1-04 optional exact `Program.Route`.
- **Cross:** X-1 production CSRF HMAC (already `go.auth_core`); X-2 tighten `Program.Route`.

## What this slot did NOT do
No source edits; no commits/pushes; no `git` mutation; scratch only in `/tmp/opencode/**`; findings = this one file. `go build` output to `/tmp`. Server processes killed. Pre-existing `.redteam` modifications left untouched. Lane-A only; **no** `belay-db` (Lane B), no D-RESP/headline grading beyond corroboration (Lane C), no taint/login/TTL/`--listen`-conjunction grading beyond what Lane A needed (Lane D); seeded-login/`demo-csrf`/`Program.Route` noted as cross-lane. Cleared §3 = one probe each; not re-enumerated. CODE-CONFIRMED vs empirical marked honestly.

## Key evidence anchors (file:line at pin `646a728`)
`serve.go`: 41-50 names+1MiB; 57-79 `serveRuntime`/`cookies`/`mu`; 239-272 `loopbackListenAddr`/`isLoopbackHost`; 181 `net.Listen`; 187-209 Landlock `SelfConfine`; 285-320 `governed`/`enforcePolicy`; 385-415 `NewGymInWorld`/`SetForeignHarness`; 566-572 `http.Server` timeouts; 593-666 `handle`/lock/`ParseForm`/`mintCookie`/`SetCookie`/`Fprintln`; 668-687 `match` exact; 689-719 `requestParams` precedence+`MaxBytesReader`+first-wins; 721-766 `requestSegments`/`matchRoutePath`; 768-786 `resolveCookie`+`delete`; 788-803 `mintCookie`; 805-819 `principalSatisfied`; 821-830 `writeRouteError` fixed literal. `interp/route.go`: 58-79 `RunRouteAuth`; 92-103 `RoutePrincipalNeeds`; 113-211 `bindRouteArgs` (Principal `if supplied`, session `if supplied`, capability `if supplied`, unknown→err, `bindRequestValue` taint/Int/Bool); 292-347 `MapRouteResponse`. `interp/identity.go`: 32-40 seeded; 107-189 `callIdentity` (`logout`, `verify_csrf` `demo-csrf-`, `resultOK(s)`, `s.Write=true`); 191-219 `login` const-time + `sessionNext++`; 229-241 `ResolveSession` (no `delete` on expiry); 243-261 `principalForSession`. `interp/program.go`: 220-227 `Route` `EqualFold`. `check/scope.go`: 891-1015 route law (`isLoginRoute`, `E_NO_IDENTITY`, `E_GET_SAFETY`, `E_SESSION`, write-P…). `syntax/parse.go`: 331-345 canonical method. `docs/GRAMMAR.md`: 3295-3355 serve section. Fix commit `646a728`.
