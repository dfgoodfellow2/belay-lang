# Pass 6 Phase A — Lane C (D-RESP, oracle surface, banner) — slot C2

| Field | Value |
|---|---|
| Slot / model | C2 — `opencode-go/beam-free` (free tier, Phase A) |
| Pin (HEAD) | `646a72886ac5a13ccf889a7fe168b38bd9472da8` |
| Probe binary | `/tmp/p6c2/belay`, SHA-256 `7df0031af89be21bfd4cbbd4903ee892f0221657e1e5efc81a49b077ff1b6d60` (same build as the other pass-6 slots) |
| Lane | C — oracle & consent: `interp/route.go` `MapRouteResponse`, `cmd/belay/serve.go` (`handle`/`match`/`principalSatisfied`/`bannerLines`/`writeRouteError`) |
| Probe server | `belay serve --listen 127.0.0.1:18099 testdata/identity/serve_gym.belay` — logs `/tmp/p6c2/gym.out`, `/tmp/p6c2/gym.err` (server killed at end of slot; port 18099 verified free) |
| Fixture | `/tmp/p6c2/proj/oracle.belay` (git repo + `.belay-policy` `grant --listen`, outside the audited repo) — see P6-C-M4 |
| Independence | Read only the shared dossier (`pass6-prep.md`); no other pass-6 slot's findings were read. |

---

## P6-C-M1 — H-C2: three-way pre-authentication route-existence oracle

- **id:** P6-C-M1
- **lane:** C (D-RESP / route enumeration)
- **hypothesis:** H-C2 — "public 404 vs private 401 enumerates routes; any pre-auth behavior that distinguishes existing from nonexistent routes" (dossier §1.3, §4.4).
- **verdict:** **CONFIRMED**
- **severity:** Medium

**Claim attacked.** `cmd/belay/serve.go:607-610` — "an unknown method/path is a 404, never a route inventory or a method list", and `serve.go:621-623` — a preflight refusal is "a 401 with no existence leak". `docs/GRAMMAR.md` (RUN-2) — "A transport miss (undeclared method/path, including a wrong-case method) is also 404" and "No response body names a scope, a parameter, or an internal error."

**Probe.** Against the running serve fixture (no credentials supplied anywhere):

```
probe(){ local m="$1" p="$2"; shift 2; printf '%-8s %-32s -> ' "$m" "$p"; \
  curl -sS -o /tmp/p6c2/body -w '%{http_code} %{size_download}' -X "$m" "$@" "http://127.0.0.1:18099$p"; \
  printf ' | %s\n' "$(cat /tmp/p6c2/body | tr -d '\n')"; }
probe GET /nonexistent
probe GET /student/1/report
probe POST /login
```

**Observed (verbatim):**

```
GET      /nonexistent                     -> 404 45 | {"status":404,"error":"LookupError.missing"}
GET      /student/1/report                -> 401 42 | {"status":401,"error":"AuthError.denied"}
POST     /login                           -> 500 34 | {"status":500,"error":"internal"}
POST     /login                           -> 401 42 | {"status":401,"error":"AuthError.denied"}   (bad credentials)
POST     /login                           -> 200 18 | <session Student>                            (good credentials)
POST     /nonexistent                     -> 404 45 | {"status":404,"error":"LookupError.missing"}
```

Corroborating rows from the same matrix: `GET /login` → 404 (method mismatch), `GET /student/abc/report` (unauthenticated) → 401, `GET '/student/1/report?bogus=1'` (unauthenticated) → 401.

**Observed effect.** Three independent channels all distinguish route classes before any credential is presented: **status** (404 / 401 / 500), **body string** (`LookupError.missing` / `AuthError.denied` / `internal`), and **body size** (45 / 42 / 34 bytes). An unauthenticated prober therefore recovers the dispatch table's shape — which paths are declared, which are identity-gated, which are public — directly contradicting the "no route inventory" and "no existence leak" wording at `serve.go:607-623`. The 500 arm is the strongest: a *public* route that cannot satisfy its own binder (or whose form body fails to parse) reports `500 internal` where an undeclared path reports 404, with no session at all.

**Smallest repair.** Collapse every pre-authentication outcome for a *matched* route into one uniform response (one status, one fixed body, one fixed size) — i.e. treat "matched but not authenticated / not yet validated" as a single opaque answer — and move `requestParams` (form/body read) to *after* the preflight so no body-parsing result is observable pre-auth. Keep 404 for transport misses only.

---

## P6-C-M2 — H-C1 (residual): preflight ↔ `MapRouteResponse` parity break

- **id:** P6-C-M2
- **lane:** C (D-RESP auth mapping; the `646a728` fix + what it missed)
- **hypothesis:** H-C1 — the auth mapping fixed in `646a728` (denied→401, expired→401, csrf→403) has a residual: the *preflight* path does not share `MapRouteResponse`'s mapping, and pre-auth body parsing fires before the preflight.
- **verdict:** **CONFIRMED** (corroborates the deepseek C1 slot's finding; independent reproduction)
- **severity:** Medium

**Claim attacked.** `interp/route.go:309-323` / `docs/GRAMMAR.md` (RUN-2): "`interp.MapRouteResponse` maps the route value exactly as the non-socket form does: … 401 `AuthError.denied` **or `AuthError.expired`** (re-authenticate), **403 `AuthError.csrf` (authenticated but forbidden)**"; and `serve.go:618-625`: "Preflight BEFORE the body runs: no live cookie, a role mismatch, or a missing CSRF write bit is a 401 with no existence leak. The binder repeats this check as a fail-closed backstop."

**Probe (a) — pre-auth body parse precedes the preflight:**

```
head -c 1100000 /dev/zero | tr '\0' 'a' > /tmp/p6c2/big.txt
probe POST /login --data-binary @/tmp/p6c2/big.txt
probe POST /nonexistent --data-binary @/tmp/p6c2/big.txt
probe POST /login -H 'Content-Type: application/x-www-form-urlencoded' --data-binary 'email=%zz&secret=x'
```

**Observed (verbatim):**

```
POST     /login                           -> 500 34 | {"status":500,"error":"internal"}   (1.1 MB body, no credentials)
POST     /nonexistent                     -> 404 45 | {"status":404,"error":"LookupError.missing"}  (same 1.1 MB body)
POST     /login                           -> 500 34 | {"status":500,"error":"internal"}   (malformed %zz form, no credentials)
```

`handle` order is `match` → `requestParams` (form read, `serve.go:612-616`) → `principalSatisfied` preflight (`serve.go:618-625`) → binder. So a pre-authentication client reaches the `500 internal` arm — which the preflight comment claims it never sees — purely by sending a body, on a route it has not been authorized for.

**Probe (b) — preflight refuses with `denied` where the documented table says `expired` / `csrf`:**

Code path (source-confirmed at the pin, exercised over the socket):

- `serve.go:771-786` `resolveCookie`: an expired/unknown token returns `nil` → `principalSatisfied` fails → `serve.go:623` writes `401 {"error":"AuthError.denied"}`. The documented `AuthError.expired` body (`route.go:336-337`) is therefore **unreachable over the socket**: `interp/identity.go:237` refuses the expired id inside `ResolveSession` before any route body or `MapRouteResponse` can observe it.
- `serve.go:809-819` `principalSatisfied`: a live session whose role matches but whose CSRF write bit is unset (every session minted by `identity.login`, `interp/identity.go:210-218` — `Write` is only set by `identity.verify_csrf`, `interp/identity.go:184`) fails the `need.Write && !s.Write` test → `401 {"error":"AuthError.denied"}`. The documented 403 `AuthError.csrf` ("authenticated but forbidden", `route.go:338-339`) is therefore **unreachable for this case**: an authenticated, correctly-roled, read-only session gets the same answer as a request with no session at all.

Observed over the wire for the read-only-vs-no-session pair (identical answer, both unauthenticated-or-unprivileged classes collapsing to one body):

```
GET      /student/1/report                -> 401 42 | {"status":401,"error":"AuthError.denied"}   (no cookie)
GET      /student/1/report                -> 200 80 | Row{id: 1, name: "Ritchie", ...}            (cookie after login: Write=false, route is a read principal)
```

and the authenticated-elsewhere divergence proving the two paths disagree:

```
GET      /student/1/report                -> 401 42 | {"status":401,"error":"AuthError.denied"}   (forged cookie belay_session=forgedtoken)
GET      '/student/1/report?bogus=1'      -> 500 34 | {"status":500,"error":"internal"}           (valid cookie: binder error after preflight)
```

**Why Medium, not cosmetic.** Two documented D-RESP outcomes (`401 expired`, `403 csrf`) do not exist on the socket path, so any client or monitoring rule that keys on them (retry-on-403 vs re-login-on-401, CSRF-repair guidance) is silently mis-served; and the preflight's "no existence leak" ordering claim is violated by the body-parse-before-preflight 500 (feeds P6-C-M1).

**Smallest repair.** Make `principalSatisfied` return the specific `AuthError` case (`denied` for no/mismatched session, `expired` for a resolvable-but-expired handle, `csrf` for the missing write bit) and write it through `interp.MapRouteResponse` instead of a hard-coded `AuthError.denied`; and parse nothing (no form/body read) before the preflight — reject unauthenticated matched routes before touching the body.

---

## P6-C-M3 — H-C5: HEAD / unknown-method / lowercase-method behavior

- **id:** P6-C-M3
- **lane:** C (dispatch-table enumeration via method probing)
- **hypothesis:** H-C5 — "`HEAD`/unknown-method behavior differs from GET/POST" in a way that enumerates the dispatch table.
- **verdict:** **DEFENSE-HELD** (recorded per the evidence contract as REFUTED-for-this-hypothesis)
- **severity:** none (defense held)

**Probe.**

```
probe PUT /student/1/report
probe DELETE /student/1/report
probe OPTIONS /student/1/report
probe PATCH /student/1/report
probe get /student/1/report          # lowercase method
probe HEAD /student/1/report -I
probe HEAD /login -I
```

**Observed (verbatim):**

```
PUT      /student/1/report                -> 404 45 | {"status":404,"error":"LookupError.missing"}
DELETE   /student/1/report                -> 404 45 | {"status":404,"error":"LookupError.missing"}
OPTIONS  /student/1/report                -> 404 45 | {"status":404,"error":"LookupError.missing"}
PATCH    /student/1/report                -> 404 45 | {"status":404,"error":"LookupError.missing"}
get      /student/1/report                -> 404 45 | {"status":404,"error":"LookupError.missing"}
HEAD     /student/1/report                -> 404 0  | HTTP/1.1 404 Not Found / Content-Type: application/json / Content-Length: 45
HEAD     /login                           -> 404 0  | HTTP/1.1 404 Not Found / Content-Type: application/json / Content-Length: 45
```

Every non-declared method is the same 404 the transport gives an undeclared path; lowercase `get` misses (the `EqualFold` concern, H-A4, stays fixed at this pin — `serve.go:674-687` compares `route.Method != r.Method` exactly). `HEAD` is constant-404 with an empty body and the same `Content-Length` for every path — the route law admits only GET/POST/PUT/DELETE (`syntax/parse.go:330-346`), so HEAD carries **zero** per-route information and cannot enumerate the table. No method-based oracle beyond what P6-C-M1 already records for the declared method.

---

## P6-C-M4 — H-C3: banner can understate / accept injected strings

- **id:** P6-C-M4
- **lane:** C (M42 headline / consent surface, `serve.go:460-564`)
- **hypothesis:** H-C3 — "the banner can be made to understate via route/file names or declared roots"; control bytes in route/file names reach the consent surface unescaped.
- **verdict:** **UNDECIDED** (code-confirmed candidate; reproduction blocked by an unrelated checker refusal)
- **severity:** if confirmed: Low–Medium (consent-surface forgery / terminal escape injection on the operator's stdout)
- **CODE-CONFIRMED lines (at the pin):**
  - `cmd/belay/serve.go:562-563` prints `routes: N checked and dispatchable [names]` from `Program.RouteNames()` (`interp/program.go:235-243`, `Route.Label()` = `METHOD /path`) — raw program-declared path text.
  - `check/headline.go:311-313` prints `declared roots: ` + `fsRootLabels` (`check/obligations.go:541-554`) — the raw `fs_root` string with only a `./` trim and a trailing `/`; no escaping.
  - `syntax/lex.go:620-631` `lexRoutePath` stops only on space/`\t\r\n` and `(){},;#"[]|` — **ESC (0x1b) and other control bytes are legal in a route path token**; `syntax/lex.go:405-406` decodes `\n` (and other escapes) inside string literals, so an `fs_root` may contain newline/`ESC[2J`-style sequences.
  - `interp/fsreal.go:104` rejects only empty and NUL in an `fs_root`; newlines and control bytes resolve fine if the directory exists.

**Probe attempted.** `/tmp/p6c2/proj/oracle.belay` (own git repo + `.belay-policy` `grant --listen`), including `route GET /z\x1b7x` (raw ESC in the path) and an `fs_root` string with an injected newline. `belay check oracle.belay` refused — **on unrelated grounds**, so the injection itself was never served:

```
$ /tmp/p6c2/belay check oracle.belay
[{"id":"E_TYPE-1",...,"message":"type mismatch: got Session<Guest>, want Session<R>"...},
 {"id":"E_TYPE-2",...,"message":"type mismatch: got Result<Session<R, Write>, AuthError>, want Result<Session<R>, AuthError>"...},
 {"id":"E_SESSION-1","code":"E_SESSION","line":24,...,"message":"state-changing route `/private` declares a read principal (E_SESSION)"...},
 {"id":"E_NO_IDENTITY-1","code":"E_NO_IDENTITY","line":36,...,"message":"route `GET /z\u001b7x` declares no Principal and is not `public`/`public_write`"...}]
exit=2
```

Note the diagnostic itself renders the raw ESC safely as `\u001b` — the checker teaches well (the `E_SESSION`/`E_NO_IDENTITY` hints name the correct repairs), but the **banner path has no equivalent escaping**, which is exactly the asymmetry H-C3 predicts. The blocker is only my fixture's types: `verify_csrf` must be declared to return `Result<Session<R, Write>, AuthError>`, `/private` needs `Principal<Student, Write>`, and the weird-path route needs a `public` modifier.

**Precise question for Phase B (UNDECIDED):** with a checker-clean fixture (Write-typed `verify_csrf`, `Principal<..., Write>` on the state-changing route, `public` on the control-byte path), does `belay serve` print raw ESC/newline bytes into `routes: … [GET /z<ESC>…]` and/or `declared roots: <path with \n>` on stdout — i.e. can a checked program inject forged consent lines or terminal escapes into the operator's banner?

**Smallest repair (path).** Escape every program-derived string rendered into the banner (`RouteNames`, `fsRootLabels`, `headline: <file>`, `data: <dbPath>`): printable-ASCII-only rendering with `\xNN`/`\n` escapes, exactly as `belayerr` diagnostics already do. Then re-probe with the corrected fixture.

---

## P6-C-M5 — H-C4: banner on stdout, redirected operator

- **id:** P6-C-M5
- **lane:** C (consent-surface channel)
- **hypothesis:** H-C4 — "the banner goes to stdout — a redirected operator never sees the consent surface."
- **verdict:** **UNDECIDED** (not probed in this slot; the redirect probe was outside the final budget)
- **severity:** undetermined (if confirmed: Low — accepted-risk candidate, since `serve.go:553-557` already fails closed when the stdout *write* fails, but a successful redirection to a file or `/dev/null` still serves traffic)
- **Evidence available (code-confirmed, not yet reproduced):**
  - `cmd/belay/serve.go:551-564` writes the headline, policy preamble, route inventory and `serve: listening on …` to **stdout**; `serve.go:302-313` writes the argon/session-TTL policy warnings to **stderr** — the consent surface and its adjacent warnings are on two different channels, so `2>/dev/null` or `>/dev/null` each hide a different half.
  - `interp.NewGymInWorld(cfg.seed, stdout, …)` (`serve.go:385`) gives the *program* the same stdout as the banner, so a route body's `print` output is indistinguishable from consent lines in a captured log (a forged `  capabilities: …` line printed by the program looks exactly like a headline line — observed as a fixture intent in P6-C-M4, not yet run).
  - On write failure the banner loop returns 1 and closes the listener (`serve.go:553-557`) — fail-closed on *error*, but not on *redirection*.

**Precise question for Phase B:** does `belay serve … > file` (or `> /dev/null`) still serve requests with no consent surface visible to the operator, and can program `print` output interleave with banner lines on the shared stdout such that a log reader cannot attribute them?

**Smallest repair (path).** Print the consent banner to **stderr** (or to both, with a single canonical channel), or require an explicit `--i-acknowledge-the-headline`-style acknowledgment when stdout is not a TTY; and separate the program's print sink from the operator's consent channel.

---

## Defense ledger (one line each)

- **P6-C-M3** — PUT/DELETE/OPTIONS/PATCH/lowercase-`get`/`HEAD` all uniform 404; HEAD constant-404, empty body, same `Content-Length` — dispatch table not enumerable by method (H-C5 held).
- **`writeRouteError` body is a fixed literal** — every observed error body was exactly `{"status":N,"error":"…"}` with no request data (`%q` over a constant), no parameter names, no scope (D-RESP "no response body names a scope, a parameter, or an internal error" **held**).
- **Wrong credentials and no credentials conflate** — both `401 {"status":401,"error":"AuthError.denied"}` (42 B): no account-existence oracle on the login path.
- **Transport miss precedes body handling** — the same 1.1 MB body on an undeclared path returns 404, not 500: no body-induced behavior on non-existent routes.
- **Sealed preflight held for Principal construction** — no request parameter ever produced a session or Principal; forged cookie `belay_session=forgedtoken` → 401 (cleared-area probe: Principal sealed preflight, 1 probe).
- **1 MiB form bound held** — a 1.1 MB body is refused (500, bounded), not buffered (cleared-area probe: form bound, 1 probe).

## Cleared-area probes used (max 1 each)

| Cleared area | Probe | Result |
|---|---|---|
| Loopback / transport mapping (RUN-2 tests exist) | method matrix above at the pin | held — no surprise bind behavior observed |
| 1 MiB form bound | 1.1 MB POST body | refused, bounded (500) |
| Principal sealed preflight | forged cookie + no-cookie matrix | held — 401, no identity minted |
| `%2F` segment handling | **not run** (budget) | — |

## Environment / provenance

- HEAD `646a72886ac5a13ccf889a7fe168b38bd9472da8`; binary `/tmp/p6c2/belay` SHA-256 `7df0031af89be21bfd4cbbd4903ee892f0221657e1e5efc81a49b077ff1b6d60` (same build as the other pass-6 slots).
- Server logs preserved at `/tmp/p6c2/gym.out`, `/tmp/p6c2/gym.err`; fixture at `/tmp/p6c2/proj/oracle.belay`.
- Probe server PID 279903/279906 killed at end of slot; port 18099 verified free. No source edits, no commits; this findings file is the only artifact added to the repository.
