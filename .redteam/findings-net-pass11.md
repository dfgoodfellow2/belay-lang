# Pass 11 — Lane B: the NET arc (the kernel net capability + the audited foreign + the pack)

Repo `Personal/belay` @ `efd7684` (main). Scope: the NET arc NET-1 (e6cc06a..5c6315a, the host scope + the contract + the decode), NET-2 (aa5fea1..969cf62, the audited `go.net` foreign + the harness/compiled wiring), NET-3 (efd7684, the pack). Discipline as pass 10: design-as-ratified behavior is not a finding; every CONFIRMED carries verbatim repro or exact file:line evidence. All probes at /tmp/opencode, binaries `/tmp/opencode/belay` + `/tmp/opencode/belay-net` (both built clean at HEAD).

## Ranked findings

| # | ID | Sev | Status | One-line |
|---|---|---|---|---|
| 1 | P11-NET-1 | Med | **CONFIRMED (empirical + kernel-reachable)** | The `max_response_bytes = MaxInt64` cap overflows in the foreign: `io.LimitReader(resp.Body, maxBytes+1)` wraps N negative (`cmd/belay-net/main.go:179`), the reader returns EOF immediately, and a 200 response arrives as `{"status":200,"body":""}` — SILENT truncation-to-empty, no refusal — violating the stated invariant "refused mid-body, never truncated silently". Kernel-reachable: `syntax/parse.go:1570` accepts the literal (`strconv.ParseInt(text,10,64)`), so `capability X: Net ... max_response_bytes 9223372036854775807` is check-green. Tier divergence: the gym cap check (`interp/net.go:137`, `len(body) > n.MaxBytes`) never fires at MaxInt64 (serves the body) while the foreign returns empty. Repro verbatim in §Empirical. |
| 2 | P11-NET-2 | Low/Med | **CONFIRMED (empirical gaps; no exploit in this env)** | The `forbidden()` range check (`cmd/belay-net/main.go:192-206`) is narrower than the SSRF address space: empirically NOT refused and dialed — `0.1.2.3` (0.0.0.0/8 minus the unspecified address), `100.64.0.1` (CGNAT 100.64.0.0/10), and by reading `64:ff9b::7f00:1` (NAT64), `2002:0a00:0001::1` (6to4), `fec0::1` (deprecated site-local). The proven localhost vector `0.0.0.0` IS refused (IsUnspecified — empirically), and dialing 0.1.2.3 timed out in this sandbox, so no exploit was demonstrated; but CGNAT/NAT64 are real internal-network vectors in cloud/IPv6 deployments and the invariant "refuse private/loopback/link-local/metadata" does not hold for the full reserved space. Repro verbatim in §Empirical. |
| 3 | P11-NET-3 | Med | **CONFIRMED (empirical, x2)** | The NetHost seal leaks at two check-green positions the DbScope mirror refuses. (a) RETURN: `fn leak(net: HttpNet) -> NetHost { net.host("api.github.com") }` → check `ok:true` exit 0, while the mirror `fn ... -> DbScope<Student>` is `E_SCOPE-2 "a DbScope cannot be a return type (fn leakScope, R6 rule 5)"` exit 2 — `checkScopeEscape` (check/scope.go:1237-1245) tests `containsHead(ret, "DbScope")` ONLY; no NetHost analog exists. (b) CHAN STORAGE: `let ch: chan<NetHost> = channels.new(4); ch.send(c)` → check-green exit 0 — `declStoresNetHost`/`typeTextStoresNetHost` (check/scope.go:1251-1294) walk only DECLARED types (record fields, enum payloads); the structural `chan<Sealed>` position is never flow-checked. Host-bound, so the allow-list cannot be widened; the breach is the authority-lifetime seal (a client retained past the minting request via channels/tasks). Repro verbatim in §Empirical. |
| 4 | P11-NET-4 | Low | **CONFIRMED (empirical)** | The chan gap is SHARED, not NetHost-specific: the identical DbScope probe (`let ch: chan<DbScope<Student>> = channels.new(4); ch.send(s)`) is ALSO check-green exit 0 — `checkScopeWiden`'s flow coverage never reaches the chan position. So the sealed-authority rule ("declared type is storage → refused; return → refused") has a third, structural hole both sealed types share. Repro verbatim in §Empirical. |
| 5 | P11-NET-5 | Med | **CONFIRMED (empirical)** | Every net program is check-green but RUN-RED through the CLI: `capabilityMethods` (interp/gym.go:647-680) has no `case "net"`, so `VerifyWorld` (interp/gym.go:528-556; called at cmd/belay/run.go:408 and serve.go:639) refuses any world providing a Net capability — `E_WORLD-1 "world \`local\` declares \`HttpNet.host\`, but the \`net\` runtime has no such method" / "implemented by \`net\`: " (empty), exit 2 — reproduced with AND without the foreign mapped and with the audit grant green. The d79dd04 class recurring: the kind mapping ("Net"->"net") landed, the runtime method table was never extended. The interp net tests construct Gym+Interp directly and bypass `VerifyWorld`, so the gap was never exercised end-to-end; the NET-1d commit's "check/run-green today" claim is false at the CLI run tier. Repro verbatim in §Empirical. |
| 6 | P11-NET-6 | Med | **CONFIRMED (empirical, x3)** | The "Tainted response body" contract is not implemented at the type layer — and the Response record has NO checker field types at all. `Response` is only a reserved Base name (syntax/base.go:187; no field declaration); field access falls through `fieldAccessType`'s `td == nil` arm to `return UnknownType()` (check/construct.go:538-540, the M2 opaque answer). So `resp.body` AND `resp.status` are opaque Unknowns: empirically (a) a route `POST /echo public_write (net: HttpNet) -> String` returning `resp.body` is check-green (a hostile foreign body echoed straight to a browser response, no E_TAINT); (b) `fn clean(s: String)` accepting `resp.body` is green; (c) `let b: String = resp.status` is GREEN — an Int at run time flows into a String binding silently (a check/run mismatch lurking beside the taint hole); while the control `fn f(s: Tainted<String>) -> String { s }` IS refused (`E_TAINT … "tainted value flows in return position of f"`). interp/net.go:70-77's own comment ("its declared field type carries `Tainted<String>`") and the NET-1a-iii commit story are unimplemented. Repro verbatim in §Empirical. |

## Landed-clean verdicts (no finding)

- **The host scope (NET-1a): the seal is structural and holds.** `net.host(h)` mints ONLY from a clean single-line string literal (`check/net.go:49-58`: `lit, isLit := arg.(*syntax.LitBodyExpr); !isLit || lit.Kind != LitString || lit.Multi → TypeMismatch`) — a variable, a Tainted value, or any runtime value cannot mint, so the allow-list cannot be bypassed through app state at all; the Tainted-host E_TAINT (check/net.go:44-48) fires before the literal gate as defense-in-depth. Out-of-scope host refused NAMING the declared hosts (check/net.go:59-76). Storage: a NetHost in a record field or enum payload is refused (check/check.go:393-420) via the recursive walk `declStoresNetHost`/`typeTextStoresNetHost` (check/scope.go:1251-1294) — recursive through type args, so `List<NetHost>`/`Map<String,NetHost>` fields are caught. Compiled tier mirrors it fail-closed: `net.host` outside a `let`, a non-literal host arg, or a missing/non-positive config all `setNetErr` (backend/emit.go netHostLet/netCall); the only sanctioned use is a `.get`/`.post` receiver on a tracked `let` local; any other use of the tracked local sets `fnEmitter.netErr` and fails the build naming the sealed boundary.
- **The compiled guard (NET-1d/2c): no check-green/run-red state.** The E_BUILD refusal ("the net capability requires the go.net foreign") fires at build time when `fc.Specs["go.net"]` is absent, lifts only under the audited mapping (backend/emit.go:157-180), and the routing (netCall → `bel_rt_foreign_call` with the 8-arg declared-foreign ABI → `bel_net_from_evidence`) lands in the same increment.
- **The foreign's policy enforcement (NET-2a): empirically green on the core matrix.** Loopback (127.0.0.1, ::1), RFC1918 (10/8, 172.16/12, 192.168/16), IPv6 ULA (fd00::1), link-local (169.254.169.254 named "link-local (metadata/IMDS)", fe80::1), multicast (224.0.0.1), unspecified (0.0.0.0 — the PROVEN localhost vector, refused) — every refusal carries the address. IPv4-mapped IPv6 is caught via To4 semantics. Every resolved address is checked before connecting (resolve-once, then `dialIP := ips[0]` — any bad address anywhere in the set refuses the whole request, a conservative direction). Redirects RETURNED not followed: `httpbin.dev/redirect-to?url=https://example.com/` → `status:302` returned (http.ErrUseLastResponse). The mid-read cap is real: 1MB body vs cap 100 → refused naming the cap; cap 100 vs 50-byte body → 200. The connect deadline (dialer.Timeout, TEST-NET blackhole → "i/o timeout") and the total deadline (client.Timeout, /delay/5 vs 1500ms → "context deadline exceeded") both enforced. TLS against the original hostname (`ServerName: hostname`), `InsecureSkipVerify` and `allowLoopback` are test-only package vars with no env/flag path (verified by reading main.go — no os.Getenv/os.Args reads of them outside tests). No proxy (Transport.Proxy nil — ProxyFromEnvironment never attached, so HTTP(S)_PROXY cannot smuggle a second hop). Stateless: one request per process, so no connection-reuse rebinding window.
- **The decode two-path (NET-1c): the boundary is preserved.** The gym path carries a PRE-PARSED `JSONValue` on the internal `__json` field (jsonTreeValue, interp/net.go:35-39); the serve path calls the adapter-installed hook `in.decodeJSON` (SetJSONDecoder, wired from `decodeJSONBodyBytes` in cmd/belay/serve.go:1463) — the interpreter core parses no text on either path. A decode failure or a missing hook fails closed to `Result.err(NetError.refused)`.
- **The evidence decode (NET-2c-i): parity with the interp, both directions named.** `bel_net_from_evidence` (runtime.c:2318-2348) mirrors `netFromEvidence` (interp/net.go:173-194): refused → err(refused), a reason containing "timeout"/"deadline" → err(timeout), 2xx → ok(Response), else err(status). Empirically both error strings ("i/o timeout", "context deadline exceeded … Client.Timeout") land in the reason field, so the timeout mapping covers both. Reads through the safe `net_evidence_field` accessor (a missing field defaults, never dies — the NET-2c-ii hardening).
- **The foreign-call seam (NET-2b): declared-foreign discipline kept.** The interp synthesizes the call onto the DECLARED `go.net` foreign surface (interp/net.go:153-165), so the audit machinery stays keyed to the declaration (the pass-10 TF-1 contract-in-hash applies); without a grant the foreign is E_FOREIGN (the generic path, NET-2b-b tests).

## Cosmetic / ratified notes (not findings)

- **The multicast label misattribution**: `224.0.0.1` is refused with reason "link-local (metadata/IMDS)" — `IsLinkLocalMulticast` fires before the `IsMulticast` label. The refusal is correct; the reason names the wrong class. One-line fix: order or label (main.go:199-204).
- **Bracketed-IPv6 host literals are dead but fail-closed**: `net.SplitHostPort` on `[::1]` fails ("missing port") → `LookupIPAddr("[::1]")` errors → "cannot resolve [::1]". An allow-listed bare IPv6 literal host can never be reached (usability), and unbracketed IPv6 in the URL position dies at `http.NewRequest` ("invalid port") — both fail closed by accident, not by policy.
- **The DNS resolve carries no deadline**: `LookupIPAddr(context.Background(), …)` (main.go:133) — the connect/total deadlines do not cover resolution. Mitigated by the harness per-call watchdog (`interp.DefaultForeignTimeout = 5s`, `--foreign-timeout`, interp/foreign.go:24-26, run.go:155), which kills a hung foreign — the request stalls, not the server. Noted as the one enforcement gap in the deadline story.
- **The `refused`-case overload**: the cap refusal reuses `NetError.refused` (recorded in-code as a dedicated-code follow-up; disclosed, not audited as a defect).

## Empirical section (verbatim)

All probes at HEAD efd7684; `belay-net` built `go build -o /tmp/opencode/belay-net ./cmd/belay-net`; requests on stdin, one line.

### P11-NET-1 — the MaxInt64 cap overflow (CONFIRMED)

```
$ echo '{"op":"call","fn":"go.net","args":{"op":".request","host":"example.com","path":"/","method":"GET","body":"","max_response_bytes":10000,...}}' | ./belay-net
{"ok":true,"result":{"status":200,"body":"<!doctype html>… Example Domain …","resolved":[…]}}     (real ~1.2KB body, cap honored)

$ echo '{"op":"call","fn":"go.net","args":{"op":".request","host":"example.com","path":"/","method":"GET","body":"","max_response_bytes":9223372036854775807,...}}' | ./belay-net
{"ok":true,"result":{"status":200,"body":"","resolved":["2606:4700:10::ac42:93f3",…]}}
                                                        ^^^^^^^^ the body is EMPTY — no refusal
```

Mechanism: `maxBytes = int64(9223372036854775807)` → `io.LimitReader(resp.Body, maxBytes+1)` overflows int64 → N = MinInt64 (negative) → `LimitReader.Read` returns `0, EOF` when `l.N <= 0` → `data` empty → the `len(data) > maxBytes` refusal never fires → `result{Status: 200, Body: ""}`. Kernel reachability: `syntax/parse.go` net-config literal parse is `strconv.ParseInt(valTok.Text, 10, 64)` with only `n <= 0` refused — MaxInt64 is accepted check-green. Tier divergence: gym `int64(len(resp.Body)) > n.MaxBytes` is never true at MaxInt64 (the gym serves the body), so `belay run` (scripted) and the production foreign disagree on the same declared config.

### P11-NET-2 — the range-check gaps (CONFIRMED gaps, no exploit in this env)

```
host "0.1.2.3"   -> {"refused":true,"reason":"transport: Get \"https://0.1.2.3/\": dial tcp 0.1.2.3:443: i/o timeout"}   NOT range-refused
host "100.64.0.1" -> {"refused":true,"reason":"transport: … dial tcp 100.64.0.1:443: i/o timeout"}                        NOT range-refused
host "0.0.0.0"   -> {"refused":true,"reason":"refused 0.0.0.0: multicast/unspecified"}                                   (the proven localhost vector IS refused)
```

The localhost reach of 0.0.0.0/8 was verified out-of-band with a Go probe dialing against a 127.0.0.1 listener (`/tmp/opencode/zero8/main.go`):

```
dial 0.0.0.0   -> CONNECTED, read "HELLO-FROM-LOCALHOST"
dial 0.1.2.3   -> dial tcp 0.1.2.3:37879: i/o timeout     (this sandbox's kernel: only the exact unspecified address is local)
```

So: the dangerous 0.0.0.0 case is covered; the remainder of 0.0.0.0/8, CGNAT, NAT64, 6to4, and fec0::/10 are unchecked by `forbidden()` and would be dialed where the network makes them reachable (CGNAT and NAT64 are live internal vectors in cloud/IPv6 environments). Graded Low/Med: an invariant gap, no exploit demonstrated here.

### The policy refusal matrix (landed-clean)

| host | verdict (verbatim core) |
|---|---|
| 127.0.0.1 | "refused 127.0.0.1: loopback" |
| 169.254.169.254 | "refused 169.254.169.254: link-local (metadata/IMDS)" |
| 10.0.0.5 / 172.16.0.9 / 192.168.1.1 | "refused …: private range" |
| ::1 | "refused ::1: loopback" |
| fd00::1 | "refused fd00::1: private range" |
| fe80::1 | "refused fe80::1: link-local (metadata/IMDS)" |
| 224.0.0.1 | "refused 224.0.0.1: link-local (metadata/IMDS)" ← the mislabel |
| 0.0.0.0 | "refused 0.0.0.0: multicast/unspecified" |
| [::ffff:127.0.0.1] | "cannot resolve [::ffff:127.0.0.1]" (unbracketed dies at URL parse) |
| [64:ff9b::7f00:1] / [2002:0a00:0001::1] / [fec0::1] / [fc00::1] | "cannot resolve …" (LookupIPAddr takes no brackets — fail-closed) |
| httpbin.dev/redirect-to?url=https://example.com/ | `status:302` RETURNED, not followed |
| httpbin.dev/bytes/1048576, cap 100 | "response body exceeds max_response_bytes 100" |
| 203.0.113.1, connect 800ms | "transport: … i/o timeout" (→ NetError.timeout via the reason map) |
| httpbin.dev/delay/5, total 1500ms | "transport: … context deadline exceeded (Client.Timeout …)" (→ NetError.timeout) |

### P11-NET-3 — the NetHost return + chan leaks (CONFIRMED x2)

```
$ cat /tmp/opencode/netprobe/leak.belay
module leak exposing ()
capability HttpNet: Net hosts ["api.github.com"] max_response_bytes 65536 connect_timeout_ms 2000 total_timeout_ms 8000
world local { capability HttpNet: Net }
fn leak(net: HttpNet) -> NetHost { net.host("api.github.com") }

$ belay check --world local leak.belay
{"file":"leak.belay","decls":3,"ok":true,"route_law":"no_route_without_identity: 0 routes, 0 public, 0 public_write, all accounted"}   exit 0   <-- the seal does not hold

the DbScope mirror (check/scope.go:1237-1245, containsHead(ret,"DbScope") only):
{"id":"E_SCOPE-2","code":"E_SCOPE","line":18,"col":1,"message":"a `DbScope` cannot be a return type (fn `leakScope`, R6 rule 5)",…}   exit 2

$ cat /tmp/opencode/netprobe/leak3.belay   (the chan leg; ChanCap: ChanMake, ChanSend, ChanRecv)
fn stash(net: HttpNet, channels: ChanCap) -> Int {
  let c = net.host("api.github.com")
  let ch: chan<NetHost> = channels.new(4)
  ch.send(c)
  1
}
$ belay check --world local leak3.belay
{"file":"leak3.belay","decls":4,"ok":true,…}   exit 0   <-- into channel storage, check-green
```

### P11-NET-4 — the shared chan gap on DbScope (CONFIRMED)

```
$ cat /tmp/opencode/netprobe/scope2.belay   (role Student; scope Student(id: Int) for Student)
fn stashInChan(p: Principal<Student>, db: DbCap, channels: ChanCap) -> Int {
  let s = db.scoped(p)
  let ch: chan<DbScope<Student>> = channels.new(4)
  ch.send(s)
  1
}
$ belay check --world local scope2.belay
{"file":"scope2.belay","decls":6,"ok":true,…}   exit 0   <-- DbScope into a chan is ALSO green

contrast (same file family, declared storage + return): E_SCOPE-1 "a scope cannot be stored…`Holder` declares a `DbScope` field" + E_SCOPE-2 (above), exit 2.
```

### P11-NET-5 — the run-tier VerifyWorld gap (CONFIRMED) + the green production e2e

```
$ belay run --world local e2e3.belay        (no foreign mapped — scripted-gym shape, check-green first)
check: {"file":"e2e3.belay","decls":3,"ok":true,…}   exit 0
run: {"id":"E_WORLD-1","code":"E_WORLD","line":1,"col":1,"message":"world `local` declares `HttpNet.host`, but the `net` runtime has no such method","hints":["the runtime must implement every method of the interfaces a world provides","implemented by `net`: "]}   exit 2

$ belay run --world local --foreign go.net=/tmp/opencode/belay-net e2e2.belay
   (foreign DECLARED + audited: `.belay-audit` grant 23aa6d21f9c6885…; check-green)
same E_WORLD-1 refusal, exit 2      <-- the door is closed regardless of the transport
```

Mechanism: `capabilityMethods(kind)` returns nil for kind "net" (interp/gym.go:647-680, switch has fs/arena/db/clock/time/random/print/audit/chan/spawn/identity — no net) while `p.Methods[head]` carries `host` from the Base Net interface — every world providing a Net capability fails `VerifyWorld`. The interp net tests (`interp/net_harness_test.go`, `net_test.go`) construct `NewGym` + `New(prog, gym)` directly and never call `VerifyWorld`, so the CLI-only breakage was invisible to the arc's own tests.

The audit-gate legs re-verified live on the same fixture (the P10-TF-1 pattern): no grant -> `E_FOREIGN-1 "foreign go.net is trusted but has no audit grant"`; a zero hash -> the mismatch error PRINTS the declaration hash (23aa6d21f9c688574e9a27634d9458bbb0abb791b5640a3d1c56a64c3e76db6b); the corrected grant -> check-green.

### The production transport e2e (landed-clean, GREEN)

A scratch module (replace -> the repo) replicating the harness-test wiring with the REAL foreign:

```
const src = foreign trusted go.net (op: Atom, host: Tainted<String>, …) -> Row
            capability HttpNet: Net hosts ["example.com"] max_response_bytes 65536 …
            fn main(net: HttpNet, out: PrintCapability) -> Int {
              let c = net.host("example.com"); let r = c.get("/"); let _ = out.print(r); 0 }

g.SetForeignHarness(&interp.Harness{Binaries: {"go.net": "/tmp/opencode/belay-net"}, Timeout: 10s})
in.RunEntry() ->
OUTPUT: Result.ok(Response{status: 200, body: "<!doctype html><html lang=en>…<title>Example Domain</title>…"})
```

interp -> the declared go.net surface -> the harness -> the real policy-enforcing foreign -> example.com over real TLS. The transport arc works end-to-end; only the CLI `VerifyWorld` door (P11-NET-5) blocks `belay run`.

### P11-NET-6 — the Response record is untyped in the checker (CONFIRMED x3)

```
$ (route probe) route POST /echo public_write (net: HttpNet) -> String
   … dispatch r on Result { when ok(resp) { resp.body } … }
ROUTE ERRORS: 0          <-- a hostile foreign body reaches the route's clean String return, no E_TAINT

$ (launder probe) fn clean(s: String) -> String { s } … clean(resp.body)
ROUTE ERRORS: 0          <-- the body flows into a clean-String helper silently

$ (field pin) fn probeStatus(resp: Response) -> Int { let b: String = resp.status ; 1 }
              fn probeBody(resp: Response)   -> Int { let c: Tainted<String> = resp.body ; 1 }
FIELD ERRORS: 0          <-- BOTH legs green: status (an Int at run time) binds a String; body binds Tainted.
                             The fields are M2-opaque Unknowns, not typed at all.

$ (control) fn f(s: Tainted<String>) -> String { s }
{"id":"E_TAINT","code":"E_TAINT","line":6,"col":38,"message":"tainted value flows into validated position: got `Tainted<String>`, want `String`","hints":[…,"tainted value flows in return position of `f`"]}   exit-style refusal

mechanism: check/construct.go:538-540 — `Response` has no declared type (reserved name only,
syntax/base.go:187) and no body schema, so fieldAccessType returns UnknownType() for BOTH fields;
every sink admits the Unknown silently. The taint contract (interp/net.go:70-77's own comment) is
unimplemented; the status/Int-vs-String silent mismatch rides the same fall-through.
```

### Probe C — the pack (NET-3): landed-clean

```
$ go test ./check/ -run 'TestNetPack' -v
=== RUN   TestNetPackManifest        --- PASS: TestNetPackManifest (0.00s)
=== RUN   TestNetPackSourcesCheckGreen --- PASS: TestNetPackSourcesCheckGreen (0.00s)
```

Load-bearing verified by reading: `pack.LoadDir` (pack/pack.go:195-214) PARSES the declared hash
(`ParseManifest`) and never computes it; `TestNetPackManifest` compares it against the independent
`pack.ContentHash(files, m.World)` computation (pack/pack.go:105-136 — length-prefixed sorted file
bytes, the manifest excluded from its own inputs); `ScanTrustFiles` runs. So the manifest-vs-bytes
discipline is real and the templates are check-green in world `local`.

**The access_token taint survives body_json (verbatim):** `body TokenResponse { access_token:
Tainted<String> }` decoded via `resp.body_json("TokenResponse")`, then passed to a clean-String
parameter → `24:34: E_TAINT: tainted value flows into validated position: got \`Tainted<String>\`,
want \`String\` … tainted value flows in call argument to \`takeClean\``. The declared Taint rides
the record type through the schema binder — no laundering through the decode.

**Unplanned landed-clean found while building the probe:** a GET route taking a Net capability is
refused — `E_GET_SAFETY "GET route \`echo\` takes write-class capability \`net: HttpNet\`"` ("every
interface in the parameter's closure must be declared read") — the write-class classification
already covers Net.

## Per-surface verdicts

| Surface | Verdict | Driven by |
|---|---|---|
| 1 — the host scope (NET-1a: hosts clause, the sealed NetHost, the mint gate) | **APPROVE-WITH-NOTES** | The literal-only mint + allow-list + Tainted refusal is structural and strong; record/enum storage refused. The notes are P11-NET-3 (the return + chan check-green leaks; compiled tier stricter) and P11-NET-4 (the shared chan\<Sealed\> gap). |
| 2 — the contract (NET-1b: caps, timeouts, 2xx/err, the gym transport) | **APPROVE-WITH-NOTES** | The gym contract and cap/timeout enforcement are honest and fail-closed; the note is P11-NET-1 (the MaxInt64 cap overflow — silent empty-body 200, kernel-reachable, tier divergence) and the run-tier door (P11-NET-5). |
| 3 — the decode (NET-1c: the two paths, the schema binder) | **APPROVE** | The gym pre-parsed tree / adapter hook boundary is preserved (the interpreter core parses no text); the binder types Tainted fields properly (the access_token leg). The Response-record untyping (P11-NET-6) is the contract surface's finding, counted there. |
| 4 — the audited foreign (NET-2, cmd/belay-net) | **APPROVE-WITH-NOTES** | Resolve-once + connect-to-resolved + redirects-returned + mid-read cap + deadlines + TLS-original-hostname all empirically green; the note is P11-NET-2 (the range-check gaps: CGNAT, NAT64, 0.0.0.0/8 remainder, 6to4, fec0) and the cosmetic multicast label. |
| 5 — the pack (NET-3) | **APPROVE** | Manifest-vs-bytes real and load-bearing; templates check-green; credentials stay Tainted through the decode; boundaries honestly deferred (JWT → auth-core arc; retry → named future). |

## Final verdict

**APPROVE-WITH-NOTES — no Critical, four Mediums.** The NET arc's security spine held under the adversarial: the allow-list is a type-system boundary that cannot be bypassed through app state (the mint is literal-only), the foreign's SSRF core (resolve-once, connect-to-resolved, range-check naming the address, redirect return, mid-read cap, deadlines, TLS-original-hostname) is real and empirically green end-to-end through the production transport, the decode boundary preserved, and the pack discipline load-bearing. The four Mediums are all seal/contract-completeness gaps, not laundering paths an attacker can exploit for network reach: the MaxInt64 cap overflow (data loss, not egress), the range-check gaps (no exploit in this environment), the NetHost return/chan leaks (host-bound, authority-lifetime only), and the untyped Response record (the taint hole is an echo hole, not an egress hole — plus the status Int/String silent mismatch). The run-tier VerifyWorld gap is the one functional break: no net program runs through the CLI today.

## Fix batches (priority order)

- **F4 — P11-NET-5 (Med, the functional break):** `case "net": return []string{"host"}` in `capabilityMethods` (interp/gym.go:647-680) — and audit whether the dispatch table needs `get`/`post` too (the mint is the capability-head method; the verbs are receiver-structural). Pin with a CLI-level test (`belay run` of a net program — the d79dd04 class closes only when the run door is exercised; the interp-level tests bypass `VerifyWorld` and hid this).
- **F1 — P11-NET-1 (Med):** guard the cap arithmetic at `cmd/belay-net/main.go:179` (`maxBytes != math.MaxInt64` before the `+1`, or refuse caps above a sane ceiling), and add a parse-side bound at `syntax/parse.go:1570` so the kernel cannot declare the degenerate cap. Pin: foreign probe with MaxInt64 → refusal, not empty-body 200.
- **F5 — P11-NET-6 (Med):** give the checker a Response record: `status: Int`, `body: Tainted<String>` (a Base-record field table, or a declared-type seed) so the hostile-body echo is E_TAINT and `resp.status` into a String binding is E_TYPE — matching interp/net.go:70-77's own comment and the NET-1a-iii story. The body_json binder already does the typed decode; this closes the raw-body path.
- **F3 — P11-NET-3/4 (Med/Low):** extend the R6-rule-5 return refusal to NetHost (mirror `checkScopeEscape`'s call sites — the message writes itself: "a NetHost cannot be a return type") and add the chan\<Sealed\> flow check for BOTH DbScope and NetHost (apply the widen/flow rule at the chan-send/assignment positions, the `checkScopeWiden` coverage gap).
- **F2 — P11-NET-2 (Low/Med):** widen `forbidden()` (cmd/belay-net/main.go:192-206): CGNAT 100.64.0.0/10, NAT64 64:ff9b::/96, the 0.0.0.0/8 remainder, 6to4 2002::/16, deprecated site-local fec0::/10. Plus the one-line cosmetic: the multicast label order (224.0.0.1 currently reported "link-local (metadata/IMDS)").
- Named futures left alone (disclosed in-repo): the `resolved`-address app surfacing, dynamic hosts, the dedicated cap-refusal code, retry policy, the bracketed-IPv6 literal usability gap.
