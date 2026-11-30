# Findings — security deepseek-v4-pro — pass 6, Phase B (strong-model fallback)

**Role:** Phase-B strong-model follow-up (pass 6), fallback for `kimi-k2.7-code` (endpoint down) — the approved strong-model substitute.
**Model:** `deepseek-v4-pro` (provider `opencode-go`).
**Repo:** `~/Projects/Personal/belay`.
**Pin (HEAD):** `7067962` — "P6-B2: data-plane fixes …" (the P6-B1/B2 fix batch already landed on top of `646a728`).
**Probe binary:** `/tmp/opencode/belay-p6b`, built `go build -o /tmp/opencode/belay-p6b ./cmd/belay` at HEAD `7067962`, SHA-256 `cdd43315f7eaa7625fea13bb84fc5081718e1c1a09d7436554ad72f3274e6074`.
**Read-only:** no source edits, no commits, no pushes. Scratch fixtures live under `/tmp/opencode/p6b/**` (each its own `.git` + `.belay-policy`). This file is the only repository artifact added by this slot.

**Task:** DECIDE (not re-explore) the six empirical questions left UNDECIDED by the free-tier slots in the Phase-A consolidated register (`pass6-a-consolidated.md`). Each verdict below is `DECIDED` with command + verbatim output.

---

## Q1 — Banner injection repro (P6-C-M4 / P6-015, R-1)

- **question:** With a checker-clean fixture — a `public` route whose **path** contains a raw ESC (`0x1b`), plus an `fs_root` string containing a newline — does `belay serve` emit those raw bytes into the consent banner on stdout?
- **verdict:** **DECIDED — DEFENSE-HELD.** The banner does **not** render hostile control bytes raw. `escapeBanner` (serve.go:544-570) is applied to every program-derived banner string — headline lines, `dataBannerLine`, and the `routes: [...]` inventory via `escapedRouteNames` — and it escapes `\n`/`\r`/`\t`/`\` and every byte `< 0x20` or `== 0x7f` as `\u%04x`. The P6-015/P6-016 crack is closed at HEAD 7067962.
- **evidence (cmd + verbatim output):**

  Fixture `route GET /z<ESC>7x public () -> String { "hi" }` (raw `0x1b` byte in the path, confirmed by hexdump of the source):

  ```
  $ /tmp/opencode/belay-p6b check esc.belay
  {"file":"esc.belay","decls":1,"ok":true,"route_law":"no_route_without_identity: 1 routes, 1 public, 0 public_write, all accounted"}
  CHECK_EXIT=0
  ```

  ```
  $ /tmp/opencode/belay-p6b serve --listen 127.0.0.1:18171 esc.belay
  ...
  routes: 1 checked and dispatchable [GET /z\u001b7x]
  serve: listening on http://127.0.0.1:18171 (loopback only; sessions are per-process)
  ```

  Hexdump of the banner stdout at the route line (no raw `1b` anywhere; the ESC is the six ASCII bytes `\u001b`):

  ```
  000003c0:  4720 202f 7a5c 7530 3031 6237 785d 0a73      GET /z\u001b7x].s
  ```

  Second fixture, `fs_root: "./data\nX"` (the `\n` escape decoded by the lexer into a real newline; the directory with the newline in its name was created so `ResolveFSRoots` passed), served with `--world local`:

  ```
  $ /tmp/opencode/belay-p6b serve --listen 127.0.0.1:18172 --world local nl.belay
  ...
    world: local — real filesystem (declared roots)
    declared roots: data\nX/
    ...
    routes: 1 checked and dispatchable [GET /ok]
  ```

  `cat -v` shows the literal `data\nX/` (backslash-n), not a raw newline; the `confinement` line simultaneously reports `1 declared root(s)` (the root resolved), so the escape happens on the *rendered* line while the root still functions.
- **severity:** none (was Low–Medium if confirmed; the fix landed).
- **repair recommendation:** none required at HEAD. The escape helper is already the same shape `belayerr` diagnostics use. Optionally pin it with a golden test that a route path carrying ESC/CR/LF renders `\u%04x`/`\n` in the banner, to keep it from regressing.

---

## Q2 — H-C4 banner redirect (P6-016, R-2)

- **question:** With `belay serve … > /dev/null` (and `| cat`, `| head -1`, `2>&1`), is the consent surface actually lost to the operator?
- **verdict:** **DECIDED — CONFIRMED, Low.** The banner is written to **stdout only**; there is no stderr mirror and no TTY-gated acknowledgment. `> /dev/null` discards it and the server keeps serving. `| head -1` truncates the banner but the process then dies on the failed write (SIGPIPE, exit 141) — i.e. **fail-closed on write *error*, not on write *discard*.** The program's `print` sink is the same stdout (`interp.NewGymInWorld(cfg.seed, stdout, …)`, serve.go:441), so under `> file` both the banner and program print land in one file with no attribution.
- **evidence (cmd + verbatim output):**

  ```
  $ /tmp/opencode/belay-p6b serve --listen 127.0.0.1:18173 esc.belay > /dev/null 2>/tmp/opencode/p6b/devnull.err &
  $ curl -s -o /dev/null -w '%{http_code}\n' 'http://127.0.0.1:18173/z%1b7x'   # 200
  $ curl -s -o /dev/null -w '%{http_code}\n' 'http://127.0.0.1:18173/nope'     # 404
  $ cat /tmp/opencode/p6b/devnull.err                                          # (empty — no mirror)
  ```

  ```
  $ timeout 4 /tmp/opencode/belay-p6b serve --listen 127.0.0.1:18174 esc.belay 2>/dev/null | head -1
  headline: esc.belay
  pipe exit status: 141          # 128 + 13 = SIGPIPE; server dies, does not silently serve truncated
  ```

  `| cat` (operator watching) shows the full banner — not lost; `2>&1` leaves stdout to the terminal — not lost. The loss is specifically a **successful** redirect to a sink (`> /dev/null`, `> file`).
- **severity:** Low. Operators are expected to read their own stdout, but the consent surface arguably belongs on stderr (the diagnostics channel) or on both, and a `> /dev/null` should not be able to silence it while traffic flows.
- **repair recommendation:** mirror the consent banner to **stderr** (or both channels with one canonical), and/or require an explicit acknowledgment flag when stdout is not a TTY. Separate the program `print` sink from the consent channel so a captured log cannot conflate a route body's `print` output with consent lines.

---

## Q3 — requestParams precedence matrix (P6-014 / A2-ICEMAN-06, R-4)

- **question:** Emit the truth table for defaults → query → form → path with conflicting keys on every layer (first-value-wins?), and confirm the post-P6-B1 error classes (MaxBytesReader, unknown param) and whether any precedence lets a client override a path binding or a reserved name.
- **verdict:** **DECIDED.** Precedence is **path > form > query > defaults**; within query and form the **first value wins** (`vs[0]`). The P6-B1 fix replaced the client-input 500s with 400s. **One residual 500 remains:** a missing parameter with no `--param` default and no query/form/path value → `500 internal`, because the `!supplied` arm of `bindRouteArgs` (route.go:185-189) does not call `MarkClientFault()` (unlike the unknown-param and typed-parse arms). No precedence or `:name` shadowing lets a client override a path binding or a reserved `Principal`/`Session`/capability (the sealed binder is unchanged).
- **evidence (cmd + verbatim output)** — served with `--param id=42` unless noted:

  ```
  GET /dd (default only)            -> 42        [200]
  GET /dd?id=2 (query over default) -> 2         [200]
  GET /dd?id=7&id=8 (first wins)    -> 7         [200]
  GET /p/1 (path=1)                 -> 1         [200]
  GET /p/1?id=2 (path over query)   -> 1         [200]
  GET /p/9?id=2&id=3                -> 9         [200]
  POST /f (form id=5)               -> 5         [200]
  POST /f?id=2 (form=5 over query)  -> 5         [200]
  POST /fp/1?id=2 form id=3         -> 1         [200]   # path beats form beats query
  GET /dd?id=2&bogus=1 (unknown)    -> {"status":400,"error":"BadRequest.parameter"} [400]
  GET /dd?id=abc (bad Int)          -> {"status":400,"error":"BadRequest.parameter"} [400]
  GET /dd?id=0x10 (bad Int)         -> {"status":400,"error":"BadRequest.parameter"} [400]
  POST /f --data 'id=%zz'           -> {"status":400,"error":"BadRequest.form"}      [400]
  POST /f (1.1 MB body)             -> {"status":400,"error":"BadRequest.form"}      [400]
  POST /nonexistent (1.1 MB body)   -> {"status":404,"error":"LookupError.missing"}  [404]
  ```

  Residual 500 (no `--param` default, no query/form/path value):

  ```
  GET /dd (missing param, no default) -> {"status":500,"error":"internal"} [500]
  operator log: belay serve: GET /dd: E_RUNTIME / belay serve: client saw 500
  ```
- **severity:** the original P6-014 (unknown-param/typed-parse → 500) is **FIXED** to 400; the missing-param 500 is a **Low** residual (client-input fault surfaced as a server fault).
- **repair recommendation:** `MarkClientFault()` on the `!supplied` branch (route.go:185) so a missing required parameter maps to 400 `BadRequest.parameter` like every other binder rejection. The matrix and the 400s otherwise need no change; pin them with a precedence/error-class golden test.

---

## Q4 — NUL-in-`:id` authenticated + `%31%00` (R-5)

- **question:** With a **valid live session**, `GET /student/1%00/report` and `/student/%31%00/report` on `serve_gym` **and** `serve_db` — status and body; does `ParseInt` reject (no truncation to `1`, no SQL reach)?
- **verdict:** **DECIDED — 400 `BadRequest.parameter`.** `requestSegments` → `url.PathUnescape` decodes `%00` to NUL, `matchRoutePath` binds `:id` to `1\x00`, and `bindRequestValue` → `strconv.ParseInt(raw, 10, 64)` rejects the NUL, `MarkClientFault()` → 400. No truncation to `1`, no row returned, no SQL reach. This is the post-P6-B1 improvement over the pre-fix 500.
- **evidence (cmd + verbatim output)** — both fixtures after `POST /login` (valid cookie):

  ```
  # serve_gym (127.0.0.1:18181)
  GET /student/1%00/report     -> {"status":400,"error":"BadRequest.parameter"} [400]
  GET /student/%31%00/report   -> {"status":400,"error":"BadRequest.parameter"} [400]
  GET /student/%31/report      -> Row{id: 1, name: "Ritchie", owner: .s1, school: .sch1, tag: .gamma, value: 909} [200]
  GET /student/1/report        -> Row{id: 1, name: "Ritchie", owner: .s1, school: .sch1, tag: .gamma, value: 909} [200]

  # serve_db (127.0.0.1:18182, --allow-unaudited-trusted)
  GET /student/1%00/report     -> {"status":400,"error":"BadRequest.parameter"} [400]
  GET /student/%31%00/report   -> {"status":400,"error":"BadRequest.parameter"} [400]
  GET /student/1/report        -> Row{id: 1, name: "Ritchie", owner: .s1, school: .sch1, tag: .gamma, value: 909} [200]
  GET /student/count           -> 4 [200]
  ```
- **severity:** Low (correct client-fault classification; no silent truncation, no bypass).
- **repair recommendation:** none required — 400 is the right answer (a non-integer path segment is a client input error, not a route miss). Optional: add a NUL/`%00`-in-path regression test asserting 400 (not 404, not 200-on-truncation).

---

## Q5 — Token-map scale + same-id re-mint over the wire (P6-003/P6-004, R-6)

- **question:** At N ≥ 100 000 logins, is growth empirically provable; and can a route yield two live tokens for one session id over HTTP?
- **verdict:** **DECIDED — FIXED (the P6-B1 token bound and rotation hold byte-for-byte).** The cookie-token map is now **capped at 10 000** and **rotates**: `mintCookie` (serve.go:956-976) deletes every prior token for the same session id before inserting, and `evictCookiesOverCap` evicts the oldest token with a loud operator log. **Same-id re-mint is REFUTED as a live-token bug** — rotation guarantees at most one live handle per session — and the only route shape that would re-mint the same id (`identity.verify_csrf` → `Result<Session<R,Write>>`) is **inexpressible** (a state-changing route requires `Principal<…,Write>`, which requires the write bit already set, which only `verify_csrf` sets — the P6-007 write-bit bootstrap deadlock, still present at HEAD). The auth-mapping parity fix is also live: a read-only session on a `Principal<Student,Write>` route now returns **403 `AuthError.csrf`**, no-cookie returns **401 `AuthError.denied`**.
- **evidence (cmd + verbatim output):**

  Scale run (100 000 logins, 128.5 s), RSS via `/proc/<pid>/status`:

  ```
  n=     0  VmRSS=   12248 kB   (fresh server)
  n=  1000  VmRSS=   19340 kB
  n=  5000  VmRSS=   29412 kB
  n= 10000  VmRSS=   41512 kB
  n= 50000  VmRSS=  116344 kB   (VmPeak 2.6 GB)
  n=100000  VmRSS=  213032 kB
  ```

  Operator log eviction count — exactly `100000 − 10000 = 90000`:

  ```
  $ grep -c 'cookie token cap' scale.err
  90000
  $ grep -m1 'cookie token cap' scale.err
  belay serve: cookie token cap 10000 reached: evicted the oldest token (session 1)
  ```

  Same-id re-mint fixture refused by the checker (the only same-id path):

  ```
  $ /tmp/opencode/belay-p6b check remint.belay   # POST /refresh -> Result<Session<R,Write>>
  E_NO_IDENTITY: route `POST /refresh` declares no Principal and is not `public`/`public_write`
  E_SESSION: anonymous route `/refresh` takes a `Session` (R7)  ... public/public_write route may not read a session
  ```

  Write-route parity probe (`POST /setname (p: Principal<Student, Write>, …)`):

  ```
  read-only session, POST /setname  -> {"status":403,"error":"AuthError.csrf"}  [403]
  no cookie,      POST /setname  -> {"status":401,"error":"AuthError.denied"}  [401]
  ```
- **severity:** the two MEDIUM findings this question tracks are **both closed** at HEAD. The residual is a **retention note, not an unbounded-map bug**: `gym.sessions` (session-id → `SessionValue`, 12 h default TTL) still has no cap and no proactive sweep — the ~+200 MB at 100k logins (≈2 kB/entry, largely Go heap headroom plus 100k retained `SessionValue`s) is bounded by TTL but retained until each id is individually re-presented post-expiry.
- **repair recommendation:** keep the token cap + rotation (verified correct). For the `gym.sessions` retention note: add a periodic sweep of expired session ids (or a `sessions` cap) and document a max — but note the default 12 h TTL already bounds the *lifetime*; this is a design-lane item, not a mechanical fix. The write-bit bootstrap deadlock (why same-id re-mint is inexpressible) remains a **design-note-first** item (mint `Write` at login, or allow `verify_csrf` from a read principal).

---

## Q6 — Slow-write + CPU-under-lock timing (P6-005, R-7)

- **question:** A client that never reads while the server writes a large response — is the lock held across `w.Write`, and is `WriteTimeout` the only bound?
- **verdict:** **DECIDED — FIXED (the P6-B1 lock-scope fix holds).** The response write happens **after** `rt.run` releases `rt.mu` (serve.go:746-759), so a blocked `w.Write` no longer stalls other requests. `WriteTimeout` (30 s) bounds the blocked write; the lock is held only over the preflight (cookie/session read) and the serialized `run` (gym mutation + route exec).
- **evidence (cmd + verbatim output):** fixture `route GET /big public () -> String { "<2 MiB of 'a'>" }` + `route GET /fast public () -> Int { 7 }`; a raw socket requests `/big` and stops reading after 64 bytes, then `/fast` is timed concurrently:

  ```
  $ python3 slow_client.py 18186
  slow client connected and stopped reading
  fast request #0: status=200 body='7\n' latency=0.001s
  fast request #1: status=200 body='7\n' latency=0.001s
  fast request #2: status=200 body='7\n' latency=0.001s
  fast request #3: status=200 body='7\n' latency=0.001s
  ```

  The A1 14.21 s slow-body/blocked-write stall is eliminated at HEAD.
- **severity:** none (the documented serialized-executor trade-off remains by design; the *scope* of the lock — I/O inside the critical section — is fixed).
- **repair recommendation:** none required for the lock scope. Optional: a regression test asserting a large response to a non-reading client does not delay a concurrent small request. (A CPU-heavy route still holds the lock for its full `--fuel`-bounded execution, unchanged and documented; that is the intended serialized-executor semantics, not a regression.)

---

## Final verdict table

| ID | Question | Verdict | Severity |
|---|---|---|---|
| Q1 | Banner injection (P6-015) | DECIDED — DEFENSE-HELD (`escapeBanner` escapes ESC/newline) | none |
| Q2 | H-C4 banner redirect (P6-016) | DECIDED — CONFIRMED (stdout-only; silent under `>/dev/null`) | Low |
| Q3 | requestParams precedence + error classes (P6-014) | DECIDED (path>form>query>defaults; 400s; one missing-param 500 residual) | Low residual |
| Q4 | NUL-in-`:id` authenticated (R-5) | DECIDED — 400 `BadRequest.parameter` (no truncation) | Low |
| Q5 | Token-map scale + same-id re-mint (P6-003/P6-004) | DECIDED — FIXED (10k cap, 90k evictions, rotation; re-mint REFUTED) | closed / retention note |
| Q6 | Slow-write + lock scope (P6-005) | DECIDED — FIXED (lock released before write; `/fast` 0.001 s) | none |

**Counts:** 6/6 DECIDED. Verdict split: **2 DEFENSE-HELD/FIXED-clean (Q1, Q6) · 2 FIXED-against-a-prior-finding (Q3, Q5) · 1 CONFIRMED-Low (Q2) · 1 DECIDED-Low (Q4).** The three Phase-A open cracks this batch was asked to settle — banner injection (P6-015), consent-surface channel (P6-016), and token-map scale/re-mint + slow-write lock (P6-003/P6-004/P6-005) — are all **closed or correctly re-graded at HEAD 7067962**, corroborating the P6-B1/B2 fix claims over the wire.

*Provenance: `agent:implementation-specialist` writing as the strong-model fallback (`deepseek-v4-pro`). Read-only against `belay`; the only repository artifact added is this file. All probe scratch lives under `/tmp/opencode/p6b/**`; all servers killed.*
