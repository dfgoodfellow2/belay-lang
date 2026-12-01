# Pass 7 — Lane B (transport), slot B2 — findings

- **Slot:** B2
- **Model:** `deepseek-v4.1-flash-free` (opencode)
- **Lane:** B — the transport surface
- **Pin:** `0ebb616075cfbbc0b5087cd6907d300cc7c1aba5` (`0ebb616`)
- **Probe binary:** `/tmp/p7b2/belay`, sha256 `1a90bab4a04fb9844dd39c174362bd2597fb1d1ddc126c598e98222308e10364`
- **Method:** over-the-wire `curl` against served fixtures under a scratch policy root at `/tmp/p7b2/root` (git-init + `.belay-policy` = `grant --listen`), so the audited repo tree was never modified.
- **Scope:** `cmd/belay/jsonbody.go` (caps/duplicate keys/raw numbers), `cmd/belay/serve.go` (preflight/decode order, 413/415, Location, nosniff, reason log), `interp/route.go` (`bindBodyRecord`/`bindBodyValue`, `enforceRouteBounds`, `MapRouteResponse`).

---

## Verdict table

| ID | Hypothesis | Verdict | Severity |
|---|---|---|---|
| P7-B2-001 | H-B2: symbolic `at_most` cap is skipped at runtime and the prover does not cover it | **CRACK** | **High** |
| P7-B2-002 | H-B1: object-member count unbounded within the 1 MiB cap | DEFENSE-HELD / ACCEPTED-DESIGN | Low (bounded ~34× amplification) |
| P7-B2-003 | Taint totality: clean `String` sinks (Location, reason payload) launder a `Tainted<String>` | DEFENSE-HELD | — |
| P7-B2-004 | Location validation misses percent-encoded CR/LF (`%0d%0a`) | ACCEPTED-DESIGN | Low (not attacker-reachable) |
| P7-B2-005 | Decode happens before the identity preflight | DEFENSE-HELD | — |
| P7-B2-006 | nosniff missing on early returns (404/401/413/415/400/204) | DEFENSE-HELD | — |
| P7-B2-007 | 413/415/400 mapping and absent Content-Type parity | DEFENSE-HELD | — |
| P7-B2-008 | Duplicate-key refusal is not nested-scoped | DEFENSE-HELD | — |
| P7-B2-009 | Conflict/unprocessable reason leaks to the body or forges a log line | DEFENSE-HELD | — |
| P7-B2-010 | An unmapped status falls to 500 with a divergent body | DEFENSE-HELD (code-confirmed) | — |
| P7-B2-011 | Pre-auth 400-vs-404 cell leaks route existence (R-13) | KNOWN / ACCEPTED (not new) | Low |
| P7-B2-012 | Compound/named-argument `at_most` shapes are also skipped | UNDECIDED | — |

---

## P7-B2-001 — H-B2: symbolic-cap skip is an unenforced contract (CRACK, High)

**Lane:** B
**Surface:** `interp/route.go:281-325` (`enforceRouteBounds`), `interp/route.go:92-94` (called from `RunRouteAuthJSON`), `check/proof.go` / `cmd/belay` proof output.

**Hypothesis.** The runtime guard only enforces `requires at_most(<int literal>, <sym>)`. Any other shape — notably a symbolic cap `requires at_most(limit, n)` — is `continue`d and the doc (`docs/GRAMMAR.md:3570-3576`) says it is "left to the checker and the prover". If the prover does not actually decide route contracts, the declared precondition is enforced *nowhere*: a concrete request can violate `n <= limit` and still get a 200.

**Fixture** (`/tmp/p7b2/root/sub/bounds.belay`):

```belay
type Page { items: List<Int>  total: Int }

route GET /lit public
  (limit: Int) -> Page
  requires at_most(10, limit)
{ Page(items: [], total: limit) }

route GET /sym public
  (limit: Int, n: Int) -> Page
  requires at_most(limit, n)
{ Page(items: [], total: n) }
```

**Probe + verbatim output.**

```
$ /tmp/p7b2/belay serve --listen 127.0.0.1:18080 --param limit=100 bounds.belay   # cwd /tmp/p7b2/root/sub
$ curl -s -i 'http://127.0.0.1:18080/lit?limit=11'
HTTP/1.1 400 Bad Request
Content-Type: application/json
X-Content-Type-Options: nosniff
{"status":400,"error":"BadRequest.parameter"}

$ curl -s -i 'http://127.0.0.1:18080/sym?n=1000000'      # default limit=100
HTTP/1.1 200 OK
Content-Type: text/plain; charset=utf-8
X-Content-Type-Options: nosniff
Page{items: [], total: 1000000}

$ curl -s -i 'http://127.0.0.1:18080/sym?limit=3&n=999999'
HTTP/1.1 200 OK
Content-Type: text/plain; charset=utf-8
X-Content-Type-Options: nosniff
Page{items: [], total: 999999}
```

The literal cap (`/lit`) is enforced (101 → `400 BadRequest.parameter`); the symbolic cap (`/sym`) is not: `n=999999` against `limit=3` — a 333,333× violation of the declared `n <= limit` — returns `200`.

**The prover is silent.** `docs/GRAMMAR.md:3562` claims "The checker proves the contract over the signature". It does not:

```
$ /tmp/p7b2/belay check bounds.belay
{"file":"bounds.belay","decls":3,"ok":true,"route_law":"no_route_without_identity: 2 routes, 2 public, 0 public_write, all accounted"}
check exit=0

$ /tmp/p7b2/belay proof bounds.belay
proof: 0 proven, 0 unknown, 0 violated, 0 vacuous
proof: nothing considered (no contract claims or laws in the input)
proof exit=0
```

So the stated mitigation for the skip ("left to the checker and the prover") is **vacuous**: the prover considers *nothing* — not UNKNOWN, not a skip, an empty VC set — and `check` accepts the route. The two escape hatches are both empty.

**Run/serve parity of the gap** (the socket is not uniquely at fault; the interpreter binder shares it):

```
$ /tmp/p7b2/belay run --route 'GET /sym' --param limit=3 --param n=999999 bounds.belay
routes: 2 checked and dispatchable [GET /lit, GET /sym]
Page{items: [], total: 999999}
exit=0
```

**Why High.** The declared page-bound contract is the T-3 anti-DoS / anti-clamp invariant ("over-cap is a client fault, never a clamp", `docs/GRAMMAR.md:3562-3568`). The documented workaround for non-literal shapes ("the prover proves it") does not exist. A route that takes the server's page size as a deployment default (`--param limit=100`) and a client-supplied `n`, and writes the natural contract `requires at_most(limit, n)`, binds an arbitrarily large subject and returns 200. The size of the over-run is client-chosen, bounded only by process memory/fuel, not by the declared bound.

**Verdict:** CRACK — contract violated at runtime with 200 **and** proof-vacuity; the mitigation claim is false.

**Smallest repair.** In `enforceRouteBounds` (`interp/route.go:289-296`), also accept `capArg.Kind == syntax.ArgSym`: if the cap symbol names a bound `Int` parameter (the same `idx` machinery used for the subject), read both `IntValue`s from `args` and refuse when `subject > cap`. That covers both-symbolic and default-cap shapes with no expression evaluation. If route `requires` is instead intended to be advisory, then the doc must say so and the enforced shape must require a literal cap — but "the prover proves it" must be removed, because `proof` emits zero VCs for route contracts. Add regression fixtures: `/sym?limit=3&n=999999` must 400; `belay run --route 'GET /sym' ... n=999999` must exit 4.

---

## P7-B2-002 — H-B1: object-member count (DEFENSE-HELD / ACCEPTED-DESIGN, Low)

**Surface:** `cmd/belay/jsonbody.go:81-112` (object branch: `depth` + per-array length capped, member count not capped), `:113-135` (array), `interp/route.go:333-369` (`bindBodyRecord`).

**Hypothesis.** Object member count is bounded only by the 1 MiB byte cap; a very wide object may blow up tree allocation or the binder walk.

**Probe + verbatim output.** Fixture `body.belay` (route `POST /json public_write (n: Int) body Claim ...`, `body Claim { s: Tainted<String>, n: Int }`). Generated wide object: 86,666 distinct unknown keys, 1,039,993 bytes (< 1 MiB).

```
$ grep VmHWM /proc/<server>/status     # before
VmHWM:   14084 kB

$ curl -s -o resp -w 'status=%{http_code} bytes=%{size_download} time=%{time_total}\n' \
    -X POST 'http://127.0.0.1:18081/json?n=1' -H 'Content-Type: application/json' --data-binary @wide.json
status=400 bytes=41 time=0.043466
$ cat resp
{"status":400,"error":"BadRequest.json"}

$ grep -E 'VmHWM|VmRSS' /proc/<server>/status   # after
VmHWM:   48932 kB
VmRSS:   48932 kB
```

**Result.** Fail-closed: first undeclared key is a `400 BadRequest.json`, in ~43 ms wall. Peak RSS grew ~34.8 MB for one ~1 MB body (~34× amplification, dominated by the `JSONValue`/`JSONMember` tree plus the per-object `seen` map). The binder walk is **not** super-linear: `bindBodyRecord` scans declared fields first (each `Member` is O(N)), then returns on the first unknown member, so the cost is bounded by the 1 MiB cap. There is no unbounded path.

**Verdict:** DEFENSE-HELD for "unbounded"; the ~34× amplification is a bounded, documented-by-omission trade-off (the byte cap is the floor, `cmd/belay/jsonbody.go:18-22`). Grade ACCEPTED-DESIGN / Low if a per-request memory multiplier is a concern on the serialized server; not a correctness escape.

**Smallest repair (if accepted as a gap):** add `if len(v.Object) > serveMaxJSONObject { ... }` beside the array cap, or lower the byte cap for nested objects. Otherwise record the amplification as an accepted spatial bound.

---

## P7-B2-003 — Taint totality at the two "validated position" sinks (DEFENSE-HELD)

**Surface:** `check/bodydecl.go:77-117` + the taint sink checker; `interp/route.go:409-420` (clean `String` refused in the binder).

**Hypothesis.** A `Tainted<String>` body leaf can be laundered into a clean `String` at a `Reply.created` `location` or a `Conflict` reason payload, giving attacker control of the `Location` header or the operator log.

**Probes + verbatim output.**

```belay
// launder_loc.belay — route POST /launder ... { Reply.created(value: n, location: body.s) }
$ /tmp/p7b2/belay check launder_loc.belay
[{"id":"E_TAINT-1","code":"E_TAINT","line":15,"column":37,"message":"tainted value flows into validated position: got `Tainted<String>`, want `String`", ...,
  "tainted value flows in payload `location` of case `Reply.created`"}]
exit=2
```

```belay
// reason_inject.belay — enum Conflict { bad(reason: String) } ... Reply.conflict(Conflict.bad(body.s))
$ /tmp/p7b2/belay check reason_inject.belay
[{"id":"E_TAINT-1","code":"E_TAINT","line":15,"column":31,"message":"tainted value flows into validated position: got `Tainted<String>`, want `String`", ...,
  "tainted value flows in payload `reason` of case `Conflict.bad`"}]
exit=2
```

Both launders are refused statically. The runtime binder is the matching backstop (`interp/route.go:410-416` refuses a clean `String` leaf outright). **DEFENSE-HELD.** This also kills the attacker-controlled `Location`/reason vectors below.

---

## P7-B2-004 — Location validation: percent-encoded CR/LF (ACCEPTED-DESIGN, Low)

**Surface:** `cmd/belay/serve.go:984-994` (`validLocation`).

**Hypothesis.** `validLocation` rejects literal control bytes but a percent-encoded `%0d%0a` passes and can split a header in a downstream proxy.

**Probe + verbatim output.** Fixture route `GET /pct` returns `Reply.created(value: 1, location: "/x%0d%0aSet-Cookie:pwn")`.

```
$ curl -s -D - -o - 'http://127.0.0.1:18082/pct' | sed -n '1,8p'
HTTP/1.1 201 Created
Content-Type: application/json
Location: /x%0d%0aSet-Cookie:pwn
X-Content-Type-Options: nosniff

$ curl -s -D - -o /dev/null 'http://127.0.0.1:18082/pct' | grep -a -i '^Location' | xxd | head -4
00000000: 4c6f 6361 7469 6f6e 3a20 2f78 2530 6425  Location: /x%0d%
00000010: 3061 5365 742d 436f 6f6b 6965 3a70 776e  0aSet-Cookie:pwn
00000020: 0d0a                                     ..
```

The header bytes contain the literal ASCII `%0d%0a` and then the real CRLF terminator — no literal CR/LF is injected by the server. For contrast, protocol-relative is rejected (`/proto` → `500 internal`), and a valid literal is emitted (`/created` → `201`, `Location: /items/1`).

**Why not a crack.** `validLocation` guards a value the route author writes as a **clean `String` literal**; P7-B2-003 shows request data cannot reach it. The residual risk is a program *author* hardcoding a percent-encoded payload that a percent-decoding downstream proxy forwards as a split; that is defense-in-depth, not an attacker-controlled input path here.

**Verdict:** ACCEPTED-DESIGN / Low. **Smallest repair:** reject `%0d`/`%0a`/`%0D`/`%0A` (and maybe all `%`-encodings of controls) in `validLocation`, or normalize before validating; cheap and removes the downstream-decode class entirely.

---

## P7-B2-005 — Decode-after-preflight order (DEFENSE-HELD)

**Surface:** `cmd/belay/serve.go:858-896`.

**Hypothesis.** A malformed or oversized body on an unauthenticated request reaches the decoder before the identity preflight, producing a distinguishable 400/413.

**Fixture:** `edge.belay` — `route POST /p (p: Principal<Student, Write>, n: Int) body Claim ...`; served on `127.0.0.1:18082`. No cookie sent.

```
$ curl -s -D - -o - -X POST 'http://127.0.0.1:18082/p?n=1' -H 'Content-Type: application/json' --data '{"s":"hi","n":7}'
HTTP/1.1 401 Unauthorized
{"status":401,"error":"AuthError.denied"}          # valid body

$ ... --data '{"s":'                                # malformed body
HTTP/1.1 401 Unauthorized
{"status":401,"error":"AuthError.denied"}

$ ... --data-binary @oversize.json                  # 2.1 MB
HTTP/1.1 401 Unauthorized
Content-Length: 42
Connection: close
                                                    # (401 body)

$ ... -H 'Content-Type: text/plain' --data 'x'      # wrong media type
HTTP/1.1 401 Unauthorized
{"status":401,"error":"AuthError.denied"}
```

All four are the identical `401 AuthError.denied`; the body is never parsed and `Content-Type` is never consulted before the preflight. **DEFENSE-HELD.** (An oversized unauth body yields the same status/body; the extra `Connection: close` is Go's connection handling, not a distinct envelope.)

---

## P7-B2-006 — nosniff coverage (DEFENSE-HELD)

**Surface:** `cmd/belay/serve.go:846` (set before any write).

Probed headers on every path: `404 LookupError.missing`, `401 AuthError.denied`, `413 PayloadTooLarge`, `415 UnsupportedMediaType`, `400 BadRequest.json`, `204 No Content`, `201`, `409`, `422`, invalid-Location `500`. Every response carried `X-Content-Type-Options: nosniff`:

```
HTTP/1.1 413 Request Entity Too Large
Content-Type: application/json
X-Content-Type-Options: nosniff
...
HTTP/1.1 415 Unsupported Media Type
Content-Type: application/json
X-Content-Type-Options: nosniff
...
HTTP/1.1 204 No Content
X-Content-Type-Options: nosniff
```

The 204 correctly carries no `Content-Type`. **DEFENSE-HELD.**

---

## P7-B2-007 — 413 / 415 / 400 mapping and absent Content-Type (DEFENSE-HELD)

**Surface:** `cmd/belay/serve.go:877-895`, `:1113-1148`.

```
$ ... --data-binary @oversize.json (2,100,015 bytes), Content-Type application/json
HTTP/1.1 413 Request Entity Too Large   {"status":413,"error":"PayloadTooLarge"}

$ ... -H 'Content-Type: text/plain' --data '{"s":"hi","n":1}'
HTTP/1.1 415 Unsupported Media Type    {"status":415,"error":"UnsupportedMediaType"}

$ ... -H 'Content-Type:' --data '{"s":"hi","n":1}'          # header truly absent
HTTP/1.1 200 OK                        (JSON body bound; route ran)

$ ... -H 'Content-Type: application/json; charset=utf-8' --data '{"s":"hi","n":1}'
status=200

$ ... --data '{"s":'                                         # malformed
HTTP/1.1 400 Bad Request               {"status":400,"error":"BadRequest.json"}
```

> Note on method: a first "absent Content-Type" attempt used bare `curl --data`, which auto-adds `Content-Type: application/x-www-form-urlencoded` and correctly produced 415. Removing the header (`-H 'Content-Type:'`) produced 200, confirming the documented "absent ⇒ JSON" rule.

**DEFENSE-HELD.**

---

## P7-B2-008 — Duplicate-key refusal is nested-scoped (DEFENSE-HELD)

**Surface:** `cmd/belay/jsonbody.go:85-98` (`seen := make(...)` is created per object frame).

Fixture `body.belay`: `body Outer { inner: Inner  note: Tainted<String> }`, `body Inner { a: Tainted<String> }`; route `POST /nested`.

```
$ curl ... /json  --data '{"s":"a","s":"b","n":1}'                 # duplicate at top level
{"status":400,"error":"BadRequest.json"}  status=400

$ curl ... /nested --data '{"inner":{"a":"x","a":"y"},"note":"z"}'  # duplicate nested one level
{"status":400,"error":"BadRequest.json"}  status=400

$ curl ... /nested --data '{"inner":{"a":"x"},"note":"z"}'          # nested valid control
1  status=200
```

The per-object `seen` map catches duplicates inside a nested object, and the valid nested body binds. **DEFENSE-HELD.**

---

## P7-B2-009 — Reason log: anti-oracle and no log injection (DEFENSE-HELD)

**Surface:** `interp/route.go:686-699` (`LogReason = "Reply.conflict(" + Render(payload) + ")"`), `cmd/belay/serve.go:924-926`.

```
$ curl -s -D - -o - 'http://127.0.0.1:18082/conflict'
HTTP/1.1 409 Conflict
Content-Type: application/json
X-Content-Type-Options: nosniff

{"status":409,"error":"Conflict"}          # coarse envelope, no reason

$ curl -s -D - -o - 'http://127.0.0.1:18082/unproc'
HTTP/1.1 422 Unprocessable Entity
{"status":422,"error":"Unprocessable"}

$ grep 'conflict\|unprocessable' /tmp/p7b2/serve3.err
belay serve: GET /conflict: Reply.conflict(Conflict.duplicate)
belay serve: GET /unprocessable: Reply.unprocessable(Conflict.duplicate)
```

The reason is operator-only. An attacker cannot supply it as a `String` payload (P7-B2-003, E_TAINT); and even a program-supplied `StringValue` is rendered through `interp/value.go:604-621` `Quote`, which escapes `\n`/`\r`/`\t` (log-line forgery blocked at two layers). **DEFENSE-HELD.**

---

## P7-B2-010 — Status vocabulary coherence (DEFENSE-HELD, code-confirmed)

**Surface:** `interp/route.go:647-726`; `cmd/belay/serve.go:939-978`.

`MapRouteResponse` switches on `e.Type` (`Result`/`Reply`); `Reply` is a **reserved Base type** (`syntax/base.go:59,170`; a user re-declaration is `E_COLLISION`), so the enum vocabulary is genuinely closed and cannot be re-spelled by a program. Every unmapped case falls to `{Status:500, Error:"internal"}`, and the invalid-Location 500 uses the same `writeRouteError(..., "internal")` envelope — the two 500 shapes are byte-identical (`{"status":500,"error":"internal"}`, observed on `/proto`). No divergent unmapped body was found. Code-confirmed; the wire sample for the 500 path is P7-B2-004's `/proto`.

---

## P7-B2-011 — 400-vs-404 pre-auth enumeration (KNOWN / ACCEPTED, Low)

```
$ curl -s -o - -w ' status=%{http_code}\n' 'http://127.0.0.1:18082/nope'
{"status":404,"error":"LookupError.missing"}  status=404

$ curl -s -D - -o - -X POST 'http://127.0.0.1:18082/p'    # matched, wrong/no identity
HTTP/1.1 401 Unauthorized  {"status":401,"error":"AuthError.denied"}
```

A matched route with the correct method but no identity is `401`; an unmatched method/path is `404`. That is a route-existence oracle, but it is the pre-existing, narrowed P6-006 / R-13 cell (documented), not new transport-arc surface. Recorded so the register can distinguish "looked and known" from "not looked". **ACCEPTED (carried), Low.**

---

## P7-B2-012 — Compound / named-argument `at_most` shapes (UNDECIDED)

**Surface:** `interp/route.go:283-295` — `c.Claim != nil` (compound) and `subjArg.Kind != syntax.ArgSym` / non-`ArgLiteral` cap are all `continue`d. This is the same root cause as P7-B2-001, but for shapes I did not construct over the wire.

**Precise question for Phase B:** Does the checker/prover emit *any* VC for a route contract of the form `requires at_most(10, n) && n > 0` (compound), or for a named-argument citation of `at_most`? If it does not (as P7-B2-001's "nothing considered" result suggests for the plain form), these shapes are unenforced at runtime **and** unproven at check time, i.e. the same High-severity escape as P7-B2-001 under a different spelling. If `check` rejects a compound route `requires`, then the skip is unreachable and this is DEFENSE-HELD.

**Verdict:** UNDECIDED — needs one fixture per shape (`check` + `proof` + serve), not reproduced here.

---

## Cleared-area spot checks (one probe each)

| Cleared area | Probe | Result |
|---|---|---|
| Uniform pre-auth refusal | 401 for valid/malformed/oversize/wrong-CT body on a Principal route | held (P7-B2-005) |
| 413/415/400 parity | oversize→413, text/plain→415, malformed→400, absent CT→200 | held (P7-B2-007) |
| nosniff on every early return | headers on 404/401/413/415/400/204/201/409/422/500 | held (P7-B2-006) |
| Reply closed vocabulary | `Reply` reserved Base type; `/proto` invalid-Location→500 internal | held (P7-B2-010) |

---

## Notes / residue

- P7-B2-001 is the only confirmed crack. Its decisive new element (beyond the H-B2 seed) is the **proof-vacuity**: `belay proof` reports "nothing considered (no contract claims or laws in the input)" for a program that carries two route `requires` contracts. The skip and the "prover covers it" claim are both empty.
- The H-B1 amplification (~34×) and percent-encoded Location (P7-B2-004) are bounded/defense-in-depth, not attacker-controlled escapes; listed for the register rather than as batch blockers.
- All scratch fixtures and the probe binary live under `/tmp/p7b2/` (outside the repo). The audit repo tree was not modified; only this findings file was added under `.redteam/`.
