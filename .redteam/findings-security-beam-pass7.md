# Pass 7 — Lane B (transport surface) — findings

Slot: B1 (model `opencode-go/beam-free`). Pin: `0ebb616075cfbbc0b5087cd6907d300cc7c1aba5`. Environment: audit binary `/tmp/opencode/belay`. Read-only audit; no source edits.

## P7-B-001
- lane: B (transport)
- hypothesis: H-B2 — the symbolic-cap skip in `enforceRouteBounds` is an escape: a route with `requires at_most(limit, n)` (symbolic cap) skips the runtime guard entirely, so an over-cap request is served.
- verdict: CONFIRMED
- severity: High
- evidence: |
  Fixture `hb2.belay` declares `route POST /claims public_write (limit: Int, n: Int) body NewClaim -> Int requires at_most(limit, n)`.  
  `belay run`: `limit=1,n=2` → `7` (success) instead of `E_RUNTIME bound exceeded`; `limit=10,n=11` with the same shape also succeeded.  
  Over the socket (`serve` on 127.0.0.1:8124): `POST /claims?limit=1&n=2` → HTTP 200 body `7`.  
  Control: literal cap `at_most(10, n)` with `n=11` → `E_RUNTIME: route ... parameter n = 11 exceeds its declared bound` (client fault).  
  Source: `interp/route.go:281-332` — `enforceRouteBounds` `continue`s when `capArg.Kind != ArgLiteral`, i.e. any symbolic cap is delegated to checker/prover and never guarded at runtime.
- smallest repair: extend `enforceRouteBounds` to symbolic caps where both operands name bound `Int` parameters, evaluating against the concrete supplied values; or narrow the documented contract so symbolic caps are explicitly checker/prover-only and emit a loud runtime refusal when the contract is unproven. Add a regression fixture mirroring `t1_body_run_ok.belay` with a symbolic cap.

## P7-B-002
- lane: B (transport)
- hypothesis: H-B1 — the object-member-count cap hole: `jsonbody.go` caps array elements and nesting depth but not object member count; a huge-member-count JSON with tiny bytes may cause a resource problem.
- verdict: UNDECIDED
- severity: Medium (candidate)
- evidence: |
  Decode of a ~488 KB object with ~30,000 distinct keys succeeded allocation-wise and was then refused by the binder as an unknown key: HTTP 400 `{"status":400,"error":"BadRequest.json"}`. No panic/OOM observed; the 1 MiB byte cap bounded allocation in this case.  
  The max-key-count generator (targeting the true worst case under 1 MiB) was terminated before completion, so the maximal member count and decode/binder latency were not measured.  
  Source: `cmd/belay/jsonbody.go:69-116` (no member-count check; `seen` map + `v.Object` slice grow with input); `interp/route.go:333-369` (`bindBodyRecord` walks declared fields then scans `v.Object` for unknown keys).
- smallest repair: (if promoted) add an explicit object-member cap symmetric with `serveMaxJSONArray`, and make the unknown-key scan O(keys) (e.g. a set of declared names). Requires the missing measurement to size the cap.
- Phase-B question: is the 1 MiB byte cap an adequate bound for object member count, or is an explicit member-count cap needed? Is the binder's unknown-key walk O(keys) or O(keys × declared-fields)?

## Calibration — DEFENSE-HELD
- P7-B-CAL-01 uniform pre-auth response: matched route with no cookie, bad cookie, and a body-carrying request all returned identical `401 {"status":401,"error":"AuthError.denied"}` (42 bytes). Decode occurs after preflight (`serve.go:855-905`).
- P7-B-CAL-02 token cap/rotation: `TestServeCookieTokenCapAndEviction` and `TestServeCookieRotationInvalidatesOldToken` pass (oldest evicted at cap; rotation invalidates prior tokens).
- P7-B-CAL-03 413/415 mapping: oversized body → `413 PayloadTooLarge`; explicit non-JSON Content-Type → `415 UnsupportedMediaType`; absent Content-Type treated as JSON.
- P7-B-CAL-04 nosniff coverage: `X-Content-Type-Options: nosniff` present on 413, 415, and 404 early-return paths (and set before any write, `serve.go:844-846`).

## Secondaries — DEFENSE-HELD
- P7-B-SEC-01 duplicate object keys refused at top level and across nesting: `{"name":"ada","name":"bob",...}` and nested `{"address":{"street":"x","street":"y"}}` both → `400 BadRequest.json`.
- P7-B-SEC-02 JSON number forms refused: `1e3` and 65-bit `9223372036854775808` → `400 BadRequest.json`; `+1` and `0x10` malformed at parse (`400 BadRequest.json`). `strconv.ParseInt(..., 10, 64)` rejects fractional/out-of-range; no truncation observed.

## UNDECIDED (not probed)
- P7-B-UND-01 percent-encoded CRLF in a `Location` value: does `%0d%0a` (or a Unicode line separator) pass the byte-level `validLocation` check (`serve.go:984-994`) and split a header in a downstream proxy? Phase-B question: test `Reply.created(v, "/x%0d%0aY")` end-to-end and inspect the emitted `Location` header bytes.
- P7-B-UND-02 conflict/unprocessable reason log injection: `mapReplyEnum` builds `LogReason` via `Render(enumPayloadAt(...))` (`route.go:686-698`) and `serve.go:924-926` logs it with `fmt.Fprintf`. Can a reason containing newlines/control bytes forge a log line, or can timing/body-size distinguish conflict reasons? Phase-B question: construct a route returning `Reply.conflict(<attacker string>)` and observe the operator log and response body/timing.
- P7-B-UND-03 full Reply vocabulary wire parity: `created`/`no_content`/`conflict`/`unprocessable`/`err` mapping, including the invalid-Location 500 path, was not exercised over the socket. Phase-B question: drive each case through `serve` and assert status, body, headers, and absence of reason text in the body.

## Verdict counts
1 CONFIRMED (P7-B-001, High) · 1 UNDECIDED candidate (P7-B-002) · 4 DEFENSE-HELD (calibration) · 2 DEFENSE-HELD (secondaries) · 3 UNDECIDED (not probed).