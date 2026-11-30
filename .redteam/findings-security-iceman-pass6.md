# Pass 6 — Lane A (serve adapter) findings (iceman-pass6)

- Agent/slot: `agent:implementation-specialist` (red-team, pass 6, Phase A slot A2 context as directed) — written as `iceman-pass6` file.
- Repo: `~/Projects/Personal/belay` (HEAD recorded at time of run: `646a728`)
- Scope: Lane A — `cmd/belay/serve.go` (transport/cookie/session/executor/params/loopback/banner hooks observed), with cross-refs to `interp/route.go`, `interp/identity.go` as needed. READ-ONLY against repo except this file.
- Evidence rule: command + verbatim output included per finding where obtained. Code-only observations labeled explicitly.
- Note on H-A4/H-C1 prep note: prep stated “H-A4 (EqualFold) and H-C1 (csrf/expired→500) were FIXED in 646a728 before launch…”; this file reports observed over-the-wire calibration for method matching (H-A4) and records H-A3 cookie facts; it does not re-audit H-C1 beyond noting it was not exercised here.

---

## P6A-ICEMAN-01
- id: P6A-ICEMAN-01
- lane: A (serve adapter / `cmd/belay serve`)
- hypothesis: H-A3 — `Set-Cookie` lacks `Secure`, lacks `Max-Age`/`Expires`, and is not `__Host-` prefixed (observed Set-Cookie flags).
- verdict: CONFIRMED (observed on served fixture)
- evidence:
  - Built CLI: `cd ~/Projects/Personal/belay && go build -o /tmp/belay ./cmd/belay` (success; no output)
  - Started server (example): `nohup /tmp/belay serve --listen 127.0.0.1:18182 testdata/identity/serve_gym.belay ...` (log shows listening on http://127.0.0.1:18182)
  - Probe (verbatim):
    - Command: `curl -i -s -X POST "http://127.0.0.1:18182/login" -d "email=student@demo.belay&secret=demo-student"`
    - Output (trimmed to headers/body start):
      ```
      HTTP/1.1 200 OK
      Content-Type: text/plain; charset=utf-8
      Set-Cookie: belay_session=CGU0-wVZbSEbssgIdy7ijawqeTinak3XUfQXOR_xkdo; Path=/; HttpOnly; SameSite=Lax
      Date: Mon, 30 Nov 2026 16:39:19 GMT
      Content-Length: 18

      <session Student>
      ```
  - Code reference (for context): `cmd/belay/serve.go` sets cookie with `Name`, `Value`, `Path="/"`, `HttpOnly=true`, `SameSite=Lax` (no `Secure`, no `MaxAge`/`Expires`).
- severity: Low–Medium (context-dependent). On loopback-only v1 this reduces practical network exposure vs non-loopback deployments; absent `Secure`/expiry semantics and lack of `__Host-` hardening are relevant if deployment model changes or if cookies were ever sent over non-loopback/TLS-mixed contexts. Not a proof of exploit in loopback-only demo, but the stated “absent flags” are present as observed.
- smallest repair: If/when non-loopback or TLS is introduced, set `Secure`, add a bounded `Max-Age` (and/or `Expires`) aligned with session TTL policy, consider `__Host-` prefix constraints (`Path=/`, no domain, Secure) and document the transport assumption; for loopback-only v1, at minimum document the trade-off explicitly in serve/docs (no behavior change required by this finding alone unless policy changes).

---

## P6A-ICEMAN-02
- id: P6A-ICEMAN-02
- lane: A (method routing / dispatch)
- hypothesis: H-A4 (prep: “method EqualFold — FIXED in 646a728: verify the fix over the wire, hunt the residual”). Calibration probe: exact method matching behavior over the wire.
- verdict: REFUTED as “bug present now” for case-fold bypass; observed behavior is exact match (lowercase methods do not route to declared uppercase routes) → treated as calibration HOLD (no EqualFold-based bypass observed).
- evidence:
  - With a valid session cookie obtained from login (above), raw socket probes:
    - Command (Python): sent `get /student/1/report HTTP/1.1` with `Cookie: belay_session=CGU0-wVZbSEbssgIdy7ijawqeTinak3XUfQXOR_xkdo`
    - Verbatim output:
      ```
      HTTP/1.1 404 Not Found
      Content-Type: application/json
      Date: Mon, 30 Nov 2026 16:39:43 GMT
      Content-Length: 45

      {"status":404,"error":"LookupError.missing"}
      ```
    - Command (Python): sent `post /login HTTP/1.1` with form body `email=student@demo.belay&secret=demo-student`
    - Verbatim output:
      ```
      HTTP/1.1 404 Not Found
      Content-Type: application/json
      Date: Mon, 30 Nov 2026 16:39:54 GMT
      Content-Length: 45

      {"status":404,"error":"LookupError.missing"}
      ```
  - Code reference: `cmd/belay/serve.go` `match()` does `if route.Method != r.Method { continue }` (exact compare); comment states transport does not fold case. This matches observed behavior (no route match → 404 per adapter flow).
- severity: Info (calibration). No evidence of method case-fold routing bypass in tested cases.
- smallest repair: None required for this observed behavior; if product intent changes to accept case-insensitive methods, implement explicit `EqualFold` in the same place with tests (and consider HTTP semantics) — out of scope for this finding.

---

## P6A-ICEMAN-03
- id: P6A-ICEMAN-03
- lane: A (loopback bind / `--listen` validation)
- hypothesis: H-A6 — localhost./IPv6-mapped loopback bypass; consider resolver behavior too (plus 0.0.0.0 / ::1 forms).
- verdict: UNDECIDED (partial empirical coverage)
- evidence (observed):
  - `cd ~/Projects/Personal/belay && /tmp/belay serve --listen "localhost.:18183" testdata/identity/serve_gym.belay`
    - Verbatim: `belay serve: --listen "localhost.:18183" is not a loopback address; v1 refuses a public bind (a deployment decision for later, with its own network policy)`
  - `cd ~/Projects/Personal/belay && /tmp/belay serve --listen "0.0.0.0:18190" testdata/identity/serve_gym.belay`
    - Verbatim: `belay serve: --listen "0.0.0.0:18190" is not a loopback address; v1 refuses a public bind (a deployment decision for later, with its own network policy)`
  - `cd ~/Projects/Personal/belay && /tmp/belay serve --listen "[::1]:18191" testdata/identity/serve_gym.belay` (started; then killed)
    - Verbatim (banner/start): showed `listen: [::1]:18191 ... serving on http://[::1]:18191 (loopback only...)` (server accepted the bind string form in this invocation).
  - `cd ~/Projects/Personal/belay && /tmp/belay serve --listen "::ffff:127.0.0.1:18192" testdata/identity/serve_gym.belay`
    - Verbatim: `belay serve: --listen "::ffff:127.0.0.1:18192": want HOST:PORT (e.g. 127.0.0.1:8080): address ::ffff:127.0.0.1:18192: too many colons in address`
- code reference: `loopbackListenAddr`/`isLoopbackHost` in `cmd/belay/serve.go` use `net.SplitHostPort`, reject empty host, require numeric port, accept if `strings.EqualFold(host,"localhost")` OR `net.ParseIP(host)` is non-nil and `IsLoopback()`; does **not** resolve arbitrary DNS names (accepts only explicit spellings by design note in code).
- not tested (gaps, precise questions):
  - Behavior/acceptance of other IPv4-mapped loopback spellings that `net.ParseIP`/host parsing accept in practice (e.g. bracketed forms) and whether any form can bind non-loopback in the deployed environment.
  - Whether `::` (unspecified) is ever accepted? (not tried) and zone IDs (e.g. `fe80::1%lo0`) parsing/loopback treatment.
  - Whether any DNS name other than literal `localhost` is possible to be misinterpreted (code says it does not resolve arbitrary names; confirm no other code path resolves). Question: can an operator-supplied host string that is not equalFold `localhost` and not a parseable loopback IP be coerced into binding/listening in an unintended way on this platform?
- severity: Unknown until gaps tested (potential Medium if a bypass allows non-loopback bind in practice).
- smallest repair: Add explicit tests for rejected forms (`0.0.0.0`, `::`, IPv4-mapped variants, trailing dot already rejected) and, if any parseable loopback IP should be normalized, document/lock behavior; consider rejecting hosts containing zone IDs or requiring bracketed IPv6 consistently in error messages/docs.

---

## P6A-ICEMAN-04
- id: P6A-ICEMAN-04
- lane: A (token/session map lifetime)
- hypothesis: H-A1 (token map unbounded/no eviction), H-A2 (re-mint on every 200 that sets cookie grows it).
- verdict: CONFIRMED (code-confirmed); limited live observation consistent (no direct memory/map introspection performed).
- evidence:
  - Code (`cmd/belay/serve.go`): `serveRuntime.cookies map[string]int64` is inserted into by `mintCookie` (generates 32 random bytes, base64url token, sets `rt.cookies[token] = s.ID`, returns token). No size cap, no eviction on mint. `resolveCookie` looks up token; if missing returns nil; if present looks up `rt.gym.ResolveSession(id)`; on failure it does `delete(rt.cookies, c.Value)`. So cleanup occurs only when a stale/unknown token is presented again.
  - Code (`cmd/belay/serve.go`): on successful route response with a `SessionValue` result, handler calls `mintCookie` and sets cookie (so any 200 that yields a SessionValue mints a new token). Login flow (`POST /login`) returning a session-bearing result will mint/set cookie per successful response.
  - Live observation (limited): performed multiple login POSTs in separate `curl` invocations against the same running server instance during testing (see P6A-ICEMAN-01 context) and received new `Set-Cookie` values in those responses (tokens differed across requests in practice during the session) — consistent with re-minting; no measurement of map size performed.
- severity: Medium (potential memory growth / DoS if an attacker can drive repeated minting of cookies that are never presented again; impact bounded by process memory and deployment exposure, but no hard limit exists).
- smallest repair: Add a bound/eviction policy for `rt.cookies` (e.g. max entries with LRU/oldest eviction, or tie issuance to session lifetime and sweep periodically) and/or ensure single-active-token semantics if desired; alternatively document “restart forgets all sessions” plus operational guidance and consider capping total minted tokens per process/time (defense in depth).

---

## P6A-ICEMAN-05
- id: P6A-ICEMAN-05
- lane: A (serialization / DoS)
- hypothesis: H-A5 — mutex held across response write (slow client DoS risk).
- verdict: CONFIRMED (code-confirmed).
- evidence:
  - Code (`cmd/belay/serve.go`): `handler()` calls `rt.handle(w,r)` under `rt.mu.Lock(); defer rt.mu.Unlock()` for the entire request handling path (match, `requestParams` which may call `r.ParseForm()` after wrapping body with `MaxBytesReader`, route auth/run, response mapping, cookie mint, header writes, body writes via `fmt.Fprintln(w, ...)`). No unlock before writing the response body.
  - `http.Server` timeouts are set (`ReadHeaderTimeout 5s`, `ReadTimeout 15s`, `WriteTimeout 30s`) which mitigate some slow-client effects, but the process-wide mutex (`rt.mu`) is still held for the duration of that handler goroutine’s work+write under the lock scope as written — so concurrency is serialized and a long/slow handler+write holds the lock.
- severity: Medium (design/implementation: one in-flight request can block all others; combined with slow client/read behavior this can reduce availability). Mitigated somewhat by timeouts but not by lock scoping.
- smallest repair: Avoid holding `rt.mu` across network writes where safe: move the lock to protect only shared mutable state (gym/session map mutations and reads that require it) and perform I/O outside the lock where feasible, while preserving the stated single-writer/determinism guarantees; at minimum document the serialized+lock-across-write trade-off and consider per-request isolation patterns carefully.

---

## P6A-ICEMAN-06
- id: P6A-ICEMAN-06
- lane: A (§1.1 remaining rows / request binding surface)
- hypothesis: Probe requestParams precedence (defaults→query→form→path, first-value-wins), MaxBytesReader error → 500, unknown-param → 500, `:name`/shadowing of capability/Principal/Session param names, NUL-in-`:id` with a valid session.
- verdict: UNDECIDED (not empirically probed in this pass)
- evidence: No commands/run outputs captured for these cases in this session (focus was H-A3/H-A4/H-A6 quick batch + code review for H-A1/A2/A5). Code shows: defaults merged then query (`r.URL.Query()` first value wins per code), then form parsed when method not GET/HEAD with `MaxBytesReader` set to 1 MiB and on parse error handler logs and returns false → responds with 500 via `writeRouteError(w, 500,"internal")` in `handle`; path bound params overwrite last (`for k,v := range bound { params[k]=v }`); unknown params cause `RunRouteAuth`/binder path to return a runtime error mapped to 500 by `handle` (`fmt.Fprintf(rt.log,...); writeRouteError(w,500,"internal")`) per observed general pattern in code. These are code-inferred, not over-the-wire verified here.
- severity: Unknown pending probes (could range Low to High depending on shadowing/oracle details).
- smallest repair: Add targeted integration tests/probes for each row: (a) precedence matrix with conflicting keys from defaults/query/form/path asserting final bound value; (b) oversized form body → expect 500/internal per current behavior (documented) or a clearer client error if desired; (c) unknown param → 500/internal currently (verify); (d) attempt to supply names colliding with reserved/authority bindings and confirm refusal; (e) path segment containing NUL (URL-encoded as %00) with a valid session hitting `GET /student/:id/report` and record status/body.
