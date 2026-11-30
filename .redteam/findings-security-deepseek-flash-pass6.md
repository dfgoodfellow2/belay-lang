# Findings — security deepseek-v4.1-flash-free — pass 6, Lane C (slot C1)

**Lane:** C — D-RESP, the oracle surface, and the banner
**Model:** `deepseek-v4.1-flash-free` (verbatim: provider `opencode`, model ID `deepseek-v4.1-flash-free`)
**Repo:** `~/Projects/Personal/belay`
**Pin:** HEAD `646a72886ac5a13ccf889a7fe168b38bd9472da8` ("Post-audit repair batch: D-RESP auth mapping (expired 401, csrf 403), derived governed-flag hint, exact method match, sealed-data anchored")
**Date:** 2026-11-30

## Environment

- Probe binary built from the pin: `go build -o /tmp/opencode/belay-c1 ./cmd/belay` (SHA-256 not recorded — see note).
- Fixture served on `127.0.0.1:18080`: `testdata/identity/serve_gym.belay` (repo `.belay-policy`/`.belay-audit`, both TEST-ONLY, already grant `--listen` / pin `go.auth_core`).
- Controlled fixture served on `127.0.0.1:18081`: `/tmp/opencode/p6c1/p6c1.belay`, inside a throwaway `/tmp/opencode/p6c1/` workspace carrying its own `.git/` directory and `.belay-policy` (grant `--listen`). **The repo tree was never modified**; all fixtures live under `/tmp/opencode/`.
- Controlled fixture routes: `POST /login public`, `GET /expired public`, `GET /csrflit public`, `GET /private-report` (`Principal<Student>`), `POST /private-write` (`Principal<Student, Write>`). `belay check` green: `{"file":"p6c1.belay","decls":6,"ok":true,...}`.
- Probe tool: `curl` against both listeners; outputs captured inline below.
- Note on binary hash: the SHA-256 of `/tmp/opencode/belay-c1` was not recorded before the slot's step budget expired; the pin commit and the exact `go build` invocation are recorded instead. This is a provenance gap, not a finding.

---

## H-C1 — csrf/expired → 500 while denied → 401

**Surface:** `interp/route.go:309-347` (`MapRouteResponse`), `cmd/belay/serve.go:617-624` (preflight), `cmd/belay/serve.go:809-819` (`principalSatisfied`).

**Claim attacked:** "`Result.err(AuthError.expired)` → 401 … `Result.err(AuthError.csrf)` → 403" (docs/GRAMMAR.md:3252-3255; interp/route.go:311-316), and "Preflight BEFORE the body runs: no live cookie, a role mismatch, or a missing CSRF write bit is a 401" (serve.go:620-622).

**Verdict: REFUTED-with-residual** — the 646a728 mapping lands over the wire; but the *live preflight path* still conflates CSRF refusal with denial, and the `csrf→403` branch is unreachable on any served write route.

**Probe (expired mapping):**
```
$ curl -s -w "\nstatus=%{http_code}\n" http://127.0.0.1:18081/expired
{"status":401,"error":"AuthError.expired"}
status=401
```

**Probe (csrf mapping):**
```
$ curl -s -w "\nstatus=%{http_code}\n" http://127.0.0.1:18081/csrflit
{"status":403,"error":"AuthError.csrf"}
status=403
```
→ The two mapping branches are confirmed over the HTTP adapter.

**Probe (residual: preflight maps missing CSRF write bit → 401, not 403):**
```
$ curl -s -D h2 -o /dev/null -X POST -d 'email=student@demo.belay&secret=demo-student' http://127.0.0.1:18081/login
$ curl -s -w "\nstatus=%{http_code}\n" -X POST -H "Cookie: belay_session=<TOK>" -d 'id=7' http://127.0.0.1:18081/private-write
{"status":401,"error":"AuthError.denied"}
status=401
```
A request that *is* authenticated (valid live Student cookie) but lacks the CSRF write bit is reported as `401 AuthError.denied` — the same shape as an unauthenticated request. This is the exact conflation the 646a728 fix set out to remove, still present on the preflight path (`principalSatisfied` → `writeRouteError(…, 401, "AuthError.denied")`, serve.go:617-624).

**Probe (write-bit deadlock — `csrf→403` unreachable on served routes):** The checker refuses a non-GET route that calls `identity.verify_csrf` with a read principal and refuses a GET route that carries the write-class `IdentityCapability`:
```
E_SESSION: state-changing route `/csrf` declares a read principal (E_SESSION)
  hints: "use `p: Principal<Role, Write>`; the harness mints it only from a CSRF-verified session"
E_GET_SAFETY: GET route `csviaverify` takes write-class capability `identity: IdentityCapability`
```
`principalSatisfied` then requires `session.Write` for any `Principal<...,Write>` route (`serve.go:809-819`), and `session.Write` is set **only** by `identity.verify_csrf` (`interp/identity.go:170-186`). So no route can both (a) satisfy the write-principal preflight and (b) call the only function that sets the write bit. The write bit is unattainable over HTTP; therefore the `AuthError.csrf → 403` branch is unreachable on every served write route, and live CSRF failures always surface as `401 denied` via preflight.

**Severity:** Low (401-vs-403 preflight mismatch) + Medium (write-bit deadlock — functionality: no write route is ever reachable).

**Smallest repair:**
- Make `principalSatisfied` distinguish "no session / wrong role" (401) from "live session, write bit missing" (403), matching `MapRouteResponse`; or
- break the deadlock by allowing `verify_csrf` from a read-principal session, or mint the CSRF write bit at login — this is a design change (per R4-style caution, design-note-first, since it changes the typestate bootstrap).

---

## H-C2 — public 404 vs private 401 / endpoint enum

**Surface:** `cmd/belay/serve.go:600-624` (`handle`), `serve.go:676-704` (`requestParams`), `serve.go:696` (form parse), `serve.go:823-830` (`writeRouteError`).

**Claim attacked:** "Coarse outward: an unknown method/path is a 404, never a route inventory" (serve.go:605-607) and "Preflight BEFORE the body runs: no live cookie, a role mismatch, or a missing CSRF write bit is a 401 with no existence leak" (serve.go:620-622).

**Verdict: CONFIRMED**

**Vector (a) — 401 vs 404 discloses private route existence:**
```
GET /private-report        -> 401 {"status":401,"error":"AuthError.denied"}
GET /private-reportX       -> 404 {"status":404,"error":"LookupError.missing"}
```
A private route that exists answers 401; a path that does not answer 404. The dispatch table's *private* entries are enumerable.

**Vector (b) — STRONGER: pre-auth 500 enumeration of private POST routes (body parsed before preflight):**
```
$ head -c 1200000 /dev/zero | tr '\0' 'a' > /tmp/opencode/big.txt
$ curl -s -w "\nstatus=%{http_code}\n" -X POST -H 'Content-Type: application/x-www-form-urlencoded' --data-binary @/tmp/opencode/big.txt http://127.0.0.1:18081/private-write
{"status":500,"error":"internal"}
status=500
$ curl -s -w "\nstatus=%{http_code}\n" -X POST -H 'Content-Type: application/x-www-form-urlencoded' --data-binary @/tmp/opencode/big.txt http://127.0.0.1:18081/nope
{"status":404,"error":"LookupError.missing"}
status=404
$ curl -s -w "\nstatus=%{http_code}\n" -X POST -H 'Content-Type: application/x-www-form-urlencoded' --data-binary @/tmp/opencode/big.txt http://127.0.0.1:18081/login
{"status":500,"error":"internal"}
status=500
```
`requestParams` (which reads and parses the form body under `MaxBytesReader`) runs **before** `resolveCookie`/`principalSatisfied`. A malformed/oversized body to an *existing* POST route returns `500 internal`; the same body to a *nonexistent* path returns `404`. This enumerates private POST routes **without any credential**, directly contradicting the "Preflight BEFORE the body runs … with no existence leak" comment. (Public `/login` also returns 500, consistent with the same pre-auth parse path.)

**Path-decoding spot checks (defense held):** `/./private-report`, `/x/../private-report`, `/%70rivate-report` all matched (go normalized) → 401; `/private-report/`, `//private-report`, `/private-report%2F`, `/PRIVATE-REPORT` → 404. No decoding bypass found.

**Severity:** Medium (information disclosure / endpoint enumeration of private write routes, pre-auth; violates a stated no-existence-leak claim).

**Smallest repair:** Move `requestParams`/body-read *after* `resolveCookie`/`principalSatisfied`, or return the same coarse `401 AuthError.denied` for any matched-but-unauthenticated route *before* the body is parsed.

---

## H-C3 — banner can be made to understate via route/file names or roots

**Surface:** `cmd/belay/serve.go:456-481` (`bannerLines`), `cmd/belay/serve.go:568-572` (route list), `check/headline.go:297-344` (`RenderHeadline`).

**Verdict: UNDECIDED (incomplete — step budget exhausted)**

**Evidence gathered:** The banner was captured in full at startup (stdout), including the per-route inventory:
```
headline: testdata/identity/serve_gym.belay
  listen: 127.0.0.1:18080 — loopback only in v1 (deployment transport, D-NET)
  data: ScratchDB — deterministic in-memory rows; no database file
  confinement: kernel-enforced by Landlock ABI 11 — fs read/write only beneath 0 declared root(s); bind TCP port 18080 only
  routes: 2 routes, 1 public, 0 public_write — no_route_without_identity: 2 routes, 1 public, 0 public_write, all accounted
  ...
routes: 2 checked and dispatchable [GET /student/:id/report, POST /login]
serve: listening on http://127.0.0.1:18080 (loopback only; sessions are per-process)
```
The route list is printed raw from `rt.prog.RouteNames()` (`route.Label()` = `Method + " " + Path`). `lexRoutePath` (`syntax/lex.go:620-632`) breaks on `isSpace` and on `(){},;#"[]|`, so **newline/space injection through a route path is blocked by the lexer**. Non-space control bytes (e.g. ESC `\x1b`, which `isSpace` does not classify as space) were **not** empirically tested for terminal-escape injection into the banner.

**Precise open question for Phase B:** Can a route path containing a non-space control byte (e.g. `\x1b`, `\x00`) pass `lexRoutePath` + `parseRoute` and be emitted verbatim in the banner `routes: [...]` line, permitting ANSI/terminal-control injection that obscures the consent surface? And can the headline's `routes:` count / `public` count diverge from the *dispatchable* `prog.Routes` set (omission of a live route)?

**Severity if confirmed:** Low–Medium (consent-surface integrity / terminal injection).

**Smallest repair (candidate):** Sanitize control bytes in `RouteNames()`/`RenderHeadline` output before printing; assert banner route count equals `len(prog.Routes)`.

---

## H-C4 — banner goes to stdout; a redirected operator never sees the consent surface

**Surface:** `cmd/belay/serve.go:555-572` (`serve` banner loop writes to `stdout`), `serve.go:589` (`fmt.Fprintf(stdout, "serve: listening …")`).

**Verdict: UNDECIDED (incomplete — step budget exhausted)**

**Evidence gathered:** The banner is confirmed to be written to **stdout**, not stderr (captured in `/tmp/opencode/sg.out`; `/tmp/opencode/sg.err` was empty on a clean start). Operational logs go to stderr (`rt.log = stderr`, serve.go:452). A failed banner write is fatal (`write banner` → close listener → exit 1), so a closed/broken stdout fails closed.

**Not yet tested:** the actual redirect behaviors (`> /dev/null`, `2>/dev/null`, `| cat`, `| head`). The hypothesis that a redirected operator "never sees" the banner is plausible when stdout is discarded or truncated, but was not empirically demonstrated in this slot.

**Precise open question for Phase B:** With `belay serve … > /dev/null 2>&1` (or `| head -1`), does the process still serve while the consent banner is invisible, i.e. is stdout the *only* channel carrying the consent surface with no stderr mirror and no mandatory acknowledgement?

**Severity if confirmed:** Low (accepted-design-ish: operators are expected to read their own stdout, but the consent surface arguably belongs on stderr or both).

**Smallest repair (candidate):** Mirror the headline/banner to stderr (or emit it on whichever channel diagnostics use), so `> /dev/null` does not silently drop the consent surface.

---

## H-C5 — HEAD/unknown-method behavior differs from GET/POST paths

**Surface:** `cmd/belay/serve.go:668-687` (`match` — exact `route.Method != r.Method`), `serve.go:312-357` (`parseRoute` methods).

**Claim attacked:** methods are compared exactly; an unknown method is a 404 with no method list (serve.go:666-668).

**Verdict: REFUTED** (defense held — no method-list leak, exact matching confirmed live).

**Probes:**
```
GET  /csrflit      -> 403   (declared GET)
HEAD /csrflit      -> 404
get  /csrflit      -> 404   (lowercase)
PUT  /csrflit      -> 404
DELETE /csrflit    -> 404
OPTIONS /csrflit   -> 404

GET  /private-write  -> 404
HEAD /private-write  -> 404
PUT  /private-write  -> 404
post /private-write  -> 404
```
`HEAD`/lowercase/unknown methods are uniformly 404, matching the nonexistent-path response — no method list, no method-dependent dispatch leak. `HEAD` on a GET route differs from `GET` (404 vs the route's status) but this is a uniform "method not declared" miss, not an enumerator (all non-declared methods collapse to 404).

**Severity:** none (DEFENSE-HELD).

**Smallest repair:** none required.

---

## Summary

| ID | Verdict | Severity | One-line |
|---|---|---|---|
| H-C1 | REFUTED-with-residual | Low + Medium | expired→401 / csrf→403 land, but preflight sends missing-write-bit → 401 (not 403), and the write-bit deadlock makes csrf→403 unreachable on served write routes |
| H-C2 | CONFIRMED | Medium | 401-vs-404 discloses private routes; body-parse-before-preflight gives a **pre-auth 500** enumeration of private POST routes |
| H-C3 | UNDECIDED | Low–Med if confirmed | route-path control-byte injection into the banner untested; newline blocked by lexer |
| H-C4 | UNDECIDED | Low if confirmed | banner is stdout-only; redirect behavior (>/dev/null, | cat) untested |
| H-C5 | REFUTED | — | exact method match confirmed; HEAD/other methods uniformly 404, no method-list leak |

**Highest-value crack:** H-C2 vector (b) — the pre-auth `500` on oversized body is a credential-free existence oracle that contradicts the source's stated "no existence leak" invariant, and is trivially reachable with a large POST body.
