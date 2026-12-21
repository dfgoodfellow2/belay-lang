# C-Parity Arc — Design Note

Status: **CLOSED — LANDED (increments 1–4), 2026-12-20.** The close-out block is below; the
body stands as written (the design ratified was the design landed).
Author: `agent:implementation-specialist`
Lane: the C-parity arc (backend + runtime + interp + cmd/belay cross-lane).
Head: `9bc7356` at close-out (this note rides the next projection; not committed).

> **Close-out (2026-12-20).** The four-increment chain landed, each a land-commit-report-STOP
> increment against §4: **increment 1** — the parity harness (`backend/parity_test.go`), the
> same capability world driven through both doors, four divergences found and named as skips
> (`0e6a851`); **increment 2** — the compiled tier's network rule, the interpreter's ABI ≥ 4
> `BIND_TCP` pin mirrored on the resolved served port, C-P2-1 closed (`466e79d`); **increment
> 3a** — the `enumConstruction` fix (named-arg and multi-payload enum cases lower correctly)
> plus the three harness-found response divergences — the D-RESP JSON flag, the 204's empty
> body, the result-ok/created shapes (`0a7a34a`); **increment 3b** — the compiled `Hx` branch,
> `map_route_value`'s `map_hx_enum`, the `text/html` fragment door with the validated four-slot
> `HX-*` channel (`9bc7356`); **increment 4** — the close-out: the claim-strikes (the route
> emitter's confinement comment was already struck to the landed truth at increment 2;
> GRAMMAR's self-Landlock section and its C-3 wire-parity claim now name the compiled mirror;
> the agent blocks' stale "the compiled tier serves no routes" and "routes are not entry
> points" claims struck), the site's Frontends honest-limit rewritten to the shipped truth,
> and the agent blocks moved to the landed state (this commit). **Final state: all four
> harness-found divergences closed, zero skips remain, the six-world matrix
> (`fs-sandbox`, `fs-real`, `scratch`, `secrets`, `network`, `response`) hard-asserting, and
> the harness stands behind as the next arc's measuring stick.** This note rides the next
> projection per §6.

Thesis (owner): **catch the C versions up to the interpreter — capability parity, not
performance parity.** Every increment asks one question: does the compiled tier now do what
the interpreter already does, byte-identically where observable, and with the same honest
degradation where the kernel cannot? Nothing here makes the compiled tier *faster*, *richer*,
or *more capable* than the interpreter — it makes it *equal*.

---

## §0 The thesis + the landed state

The arc is **capability parity**. The compiled serve tier and the interpreter already agree on
the value model, the RNG stream, the emitter, and the response shapes for the surfaces both
already answer (the 72-subtest differential suite and `TestServeParity` pin those). What is
open is a short list of places the compiled tier is *weaker than the interpreter* — where the
interpreter applies a confinement or a mapping the C tier omits. Two of the three pass-13
findings are already closed; one plus a mapping and a standing measuring stick remain.

**Landed (note as landed, do not redo):**

- **C-P2-2** — scratch `"."` granting the whole deployment directory RW — **FIXED** at
  `bd7f507` ("capability: the scratch grant scoped to its own subtree with the
  sensitive-path deny-list"). Two layers: the emitted mains name `.belay-scratch` directly
  (`backend/route_emit.go`, `scratchGrantPath`), and the runtime scopes the legacy `"."`
  spelling to the same subtree plus refuses any grant that names or directly contains a
  sensitive store (`backend/runtime/foreign.c`, `BEL_RT_SCRATCH_SUBDIR`,
  `bel_sensitive_stores[]`, `grant_names_store`, `scratch_holds_store`).
- **C-P3-1** — `monoTypeIdent` collision (record `A_Int` vs `A<Int>`) — **FIXED** at
  `10db630` ("backend: the monomorph name collision fixed — type applications encode with a
  deterministic hash tail"). Bare identifiers pass through; type applications get a
  deterministic FNV-1a-64 tail.

**What remains (the arc's three increments):**

1. **C-P2-1** — the compiled Landlock ruleset confines **no network at all**. `landlock_handled()`
   (`foreign.c:1837-1852`) sets FS bits 0–14 only; there is no `handled_access_net` field, no
   16-byte create, and no `LL_RULE_NET_PORT` rule. After a clean `confine: rc=0`, a fresh
   `connect(127.0.0.1:19999)` and a non-loopback `bind(0.0.0.0:19998)` both succeed. "Loopback
   only" rests entirely on the user-space `sockaddr_is_loopback` check in
   `bel_rt_serve_open` (`serve.c:1881-1894`). The interpreter *does* pin its bound TCP port on
   ABI ≥ 4 (`interp/selfconfine_linux.go:94-128` — `handledNet=BIND_TCP`,
   `landlockAddNetPort`), so the compiled tier is the weaker of the two despite
   `route_emit.go:323-324` claiming "the same Landlock confinement the interpreter's serve
   applies". Egress (`CONNECT_TCP`) is unpinned in **both** tiers — a shared residual, not a
   divergence. The *bind-port pin* is the divergence. (§2)
2. **The compiled Hx mapping.** `serve.c`'s `map_route_value` (`serve.c:1424-1472`) handles
   `Result` and `Reply` only; an `Hx` value falls through to the generic "200 body" path and is
   rendered as JSON — the interpreter maps `Hx.fragment`/`Hx.headers` to a `text/html` body +
   the four `HX-*` headers (`interp/route.go` `mapHxEnum`, `hxHeaderFields`). (§3)
3. **The standing parity harness** — the measuring stick that finds *future* divergences
   systematically, so an arc like this one never has to rediscover them by red-team. (§1)

**The anti-goal, stated once:** performance parity is out of scope. The compiled tier is
already the faster of the two; nothing in this arc chases, measures, or guarantees speed. The
only parity that counts is *observable behavior*: the same response bytes, the same confinement
outcome, the same degradation note, under the same capability world and request sequence.

---

## §1 The parity harness (increment 1 — the measuring stick)

The harness is the arc's own instrument, and it lands **first**: it must be able to *name* the
current divergences (red), then turn green as §2 and §3 close them, and it stays behind
afterward to catch the *next* divergence before a red-team pass has to. It is the standing
answer to "did the C tier silently fall behind again?"

**Shape — reuse what already exists.** Two existing tests are the template, and the harness is
their union:

- `backend/differential_test.go` — build both doors, run the same seed, diff stdout/stderr
  byte-for-byte (`runInterpreted` / `runCompiled`, `TestDifferential`).
- `backend/serve_parity_test.go` — spin up the *real* `belay serve` (interpreter) and the
  compiled C harness, drive both through real loopback sockets, and compare `canonicalWire`
  (status line + sorted surviving headers + body; Date/Connection dropped).

The parity harness is `TestServeParity` generalized from *one program* to *one capability world
per subtest*, with the interpreter door promoted from a hand-built C harness to the **actual
emitted serve main** (`EmitProgram` → `Build`), so the thing under test is the real deliverable,
not a stand-in.

**What each door runs.**

- **Interpreter door:** the real `belay serve --listen 127.0.0.1:0 <src>` in a fake repo whose
  human-owned `.belay-policy` grants the listener (the `writeParityRepo` shape already in
  `serve_parity_test.go`). This exercises `interp.SelfConfine`, `MapRouteResponse`, and
  `writeRouteResult` — the reference.
- **Compiled door:** `EmitProgram`/`Build` the same construct into the serve binary, run it, and
  reach the listener the same way. This exercises `route_emit.go`'s emitted main,
  `bel_rt_self_confine`, `map_route_value`, and `bel_rt_serve_format_response` — the subject.

**What the harness pins, per capability world.** Each world is a subtest that drives the same
operations through both doors and diffs two observable things: the **confinement outcome**
(which tier the banner/note announces, and a probe that the denied operation actually fails with
`EACCES`/`EPERM`) and the **response bytes** (canonicalized wire). The world list (§5 item 4 is
the owner ruling; this is the proposed initial set):

| world | the operation sequence | the observable it pins |
|---|---|---|
| `fs-sandbox` | read a path inside scratch; read a path outside | `confine: rc=0`; inside read ok, outside `errno=13` |
| `fs-real` | open a declared root; open a path outside the root | root ok, outside `E_FS_CONFINE`/refused |
| `scratch` | write + read-back inside `.belay-scratch`; read the cwd itself | write ok, cwd read denied (`errno=13`) |
| `secrets` | read a planted `.belay-secrets` after confinement | refused/denied — never readable |
| `network` | bind the declared port; bind a *second* port; connect egress | bind-port pin holds (ABI≥4); egress is the shared residual (documented, not pinned as closed) |
| `response` | drive a route returning `Result.ok`/`Reply.*`/`Hx.*` | canonical wire byte-identical (the Hx cell turns green in §3) |

The `secrets`/`scratch` worlds re-pin C-P2-2's fix; `network` re-pins C-P2-1's (red until §2);
`response` re-pins the response mapping and turns green with §3.

**Where it runs.** A new `backend/parity_test.go` (package `backend`), in the Go test suite
alongside `serve_parity_test.go` — *not* a new binary and *not* inside `cmd/belay`. Rationale:
it needs `EmitProgram`, `Build`, `requireCC`, and the `writeParityRepo`/`buildBelayCLI` helpers
that already live in package `backend`'s test files, and the differential suite already owns the
"build both doors" cadence there. It gates on `requireCC(t)` (skips, loudly, when no C toolchain)
exactly as the differential suite does.

**The known-divergence discipline.** The harness is written against the *target* behavior (the
interpreter), not the current C behavior. The cells that are red *today* — `network` (until §2)
and the `Hx` row of `response` (until §3) — are marked `t.Run`-with-`t.Skipf("known divergence
C-P2-1 / compiled-Hx; closed by §2/§3")` **with a comment naming the increment that closes
them**. This makes the red state visible in `go test -v` output without failing the build, and
each increment's job is literally "delete the skip, the test now passes." A skip that outlives
its increment is a finding — the comment is the tripwire.

**Verdict-diff cadence integration.** The corpus (`go run ./cmd/belay test`) already reports
`counts.pass`/`counts.fail` with zero verdict diffs (163/163 at head). The parity harness does
not bolt onto that JSON — it is a Go test — but it feeds the same claim the differential suite
feeds: "compiled ≡ interpreted." Its cadence is the differential suite's cadence: run in
`go test ./backend/ -count=1`, and its pass count is reported in the same gate the other parity
tests use. There is no separate report tier for it; the arc's gates state "parity harness green"
as one line alongside "differential green" and "corpus 163/163, zero verdict diffs."

**What the harness does *not* do.** It does not measure speed, does not compare memory, does not
require a live DSN or network beyond loopback, and does not invent new capability kinds. It is
byte-parity + confinement-outcome parity, nothing else.

---

## §2 Network confinement (C-P2-1's fix)

The finding, restated precisely: the compiled tier's `landlock_confine` builds an FS-only
ruleset. `landlock_handled()` (`foreign.c:1837-1852`) sets bits 0–14 and never a
`handled_access_net`; `landlock_create` (`:1854-1864`) always passes the 8-byte ABI-1 attr; no
`LL_RULE_NET_PORT` rule is ever added. After a clean `confine: rc=0`, a fresh egress `connect`
and an arbitrary non-loopback `bind` both succeed. The interpreter's `selfConfinePlatform`
(`interp/selfconfine_linux.go:85-143`) does the FS ruleset **plus**, on ABI ≥ 4 and `Port > 0`,
a `handled_access_net = BIND_TCP` field and a `landlockAddNetPort(rulesetFD, Port, BIND_TCP)`
rule. That is the entire divergence: a **single-port bind pin**, nothing else.

**The three options, as researched from the code.**

**(a) Mirror the interpreter's *user-space* enforcement — a bind-port pin in the emitted main.**
Concretely: after `bel_rt_serve_open`, the main reads `bel_rt_serve_port(srv)` and a user-space
check refuses any *future* bind to a different port. This is **not** what the interpreter does,
and it is insufficient on its own. The serve main binds exactly one socket (the listener) before
confinement; the threat C-P2-1 names is a *subsequent* socket opened by a foreign/FFI or
redirected control flow *after* confinement — code the emitted main does not own and cannot
guard with a user-space check. A user-space pin would also be a claim the kernel does not
enforce, contradicting `docs/GRAMMAR.md:4436-4437`'s "confined by the kernel, not by our code."
Rejected as the *sole* fix; the user-space loopback check (`sockaddr_is_loopback`) already
exists and is not the point.

**(b) Landlock network — `LANDLOCK_ACCESS_NET_BIND_TCP` (and optionally `CONNECT_TCP`).**
The kernel mechanism, ABI ≥ 4 (kernel 6.7+). The runtime's plumbing already carries what it
needs: `landlock_version()` (`foreign.c:1820-1833`) returns the full ABI (11 on the finding's
7.3.8 host), and `confine_syscall_nums` already pins `add`=445 for `landlock_add_rule`, the
syscall `LL_RULE_NET_PORT` rides. What is missing is exactly three small things, mirroring
`interp/selfconfine_linux.go`: a `handled_access_net` field in a 16-byte create when the net
mask is nonzero (`landlockCreateNet`), a `landlock_add_net_port` wrapper, and a `BIND_TCP`
grant for the bound port. This is the parity-by-construction fix: it is the interpreter's own
mechanism, applied to the same process in the same position (after bind, before accept).

**(c) The combination — user-space pin always + Landlock-net as depth.**
This is a mislabel in the handoff, and worth calling out honestly: the interpreter is *already*
the combination — a user-space loopback check (which the C tier already has) **plus** the
Landlock `BIND_TCP` kernel rule (which the C tier lacks). So "the combination" is not a third
option; it is the **steady-state truth** of (b) plus the existing check.

**Recommendation: (b) — mirror the interpreter's Landlock `BIND_TCP` rule exactly, scoped to
the bound port.** No `CONNECT_TCP` (egress stays the shared residual the interpreter also
leaves unpinned — adding it would be a divergence *beyond* parity, which this arc explicitly
does not do). The fix is the interpreter's `selfConfinePlatform` net half, ported to
`foreign.c`, plumbed through `bel_rt_self_confine` only (not the foreign shim — see the
cross-lane boundary below).

**The degradation matrix (mirror `linuxConfinementStatus`, `interp/selfconfine_linux.go:184-196`).**
The compiled tier's `bel_rt_self_confine` already degrades loudly on unavailable kernels
(returns 0 with a note, `foreign.c:2158-2162`). The fix extends that note with the ABI < 4
case, so the two tiers' announcements agree:

| kernel / platform | FS ruleset | bind-port pin | the note (matches the interpreter's) |
|---|---|---|---|
| Landlock unavailable (ABI 0, or non-Linux) | none | none | `landlock unavailable … serving unconfined` (interp: "paths only … not kernel-enforced") |
| ABI 1–3 (5.13 – 6.6) | yes | **none** (user-space loopback check only) | `landlock ABI N — paths only (bindable-port pin needs ABI 4, kernel 6.7+)` |
| ABI ≥ 4 (6.7+) | yes | `BIND_TCP` on the bound port | (clean — no note) |

**The honest statement for Windows / non-Linux.** The compiled tier's confinement is Landlock,
which is Linux-only. On Windows and other non-Linux platforms `bel_rt_self_confine` returns 0
with the "serving unconfined" note, exactly as the interpreter's `selfconfine_other.go` degrades
(non-Linux → `Mechanism: "path-check"`, `PortRuled: false`, a loud note). The fail-closed shape
is the one the portability fixes (`interp/osconfine_windows.go`, `interp/selfconfine_other.go`)
already established: no confinement is *claimed*, the degradation is loud, and the loopback-only
user-space check is the remaining boundary. This arc does **not** add a Windows confinement
mechanism (there is none to add; that is not a parity gap, it is a platform fact both tiers
share).

**The cross-lane boundary (follow the C-P2-2 pattern — emitter + runtime).** The runtime's
`landlock_confine(scratch, exe, extra, nextra)` (`foreign.c:2006-2117`) is shared by two
callers: `bel_rt_self_confine` (the serve's self-confinement) and `bel_rt_foreign_sandbox_main`
(the foreign exec shim, which uses `unshare -n` for network isolation, *not* Landlock). The net
rule must therefore **not** ride the shared function; it is a new `port` parameter that
`bel_rt_foreign_sandbox_main` passes as 0 and `bel_rt_self_confine` passes as the bound port.
The emitter (`route_emit.go`, both serve mains) changes its call from
`bel_rt_self_confine(".belay-scratch", argv[0])` to
`bel_rt_self_confine(".belay-scratch", argv[0], bel_rt_serve_port(srv))` — the port is known
because the listener is bound before confinement (the pinned bind < confine < accept order,
`route_emit.go:328-335`). No interp-lane change; the interpreter is already correct.

---

## §3 The compiled Hx mapping

The interpreter maps the closed `Hx` enum (`baseHxType = "Hx"`, `interp/route.go:715`) through
`mapHxEnum` (`:836-860`):

- `Hx.fragment(html)` → 200, `text/html; charset=utf-8` body `html\n`, no extra headers.
- `Hx.headers(html, trigger, redirect, push_url, retarget)` → 200, same body, plus the four
  `HX-*` headers, an **empty string payload = that header omitted**, and each non-empty value
  re-validated with `ValidHeaderValue` (`:869-876`: no CR/LF, no `< 0x20`, no `0x7f`) as
  defense-in-depth — a bad value is a coarse 500 with an operator-only `LogReason`, never
  sanitized and never emitted.

The compiled tier's `map_route_value` (`serve.c:1424-1472`) matches only `Result` and `Reply`;
an `Hx` value falls through to the generic "200 body" branch and is rendered as **JSON** — a
wire divergence, and a content-type divergence.

**Design.** Extend the emitted D-RESP mapper in the runtime, not the emitter:

1. **`map_route_value` gains an `Hx` branch** mirroring `mapHxEnum`: `enum_is(v, "Hx",
   "fragment")` → status 200 with `html = enum_payload_string(v, 0)`; `enum_is(v, "Hx",
   "headers")` → status 200 with the html body plus the four header slots
   (`HX-Trigger`=1, `HX-Redirect`=2, `HX-Push-Url`=3, `HX-Retarget`=4 — `hxHeaderFields`,
   `interp/route.go:815-823`), empty-string omitted, each re-validated by a new
   `valid_header_value()` helper (the `valid_location` sibling already at `serve.c:538-552`).
   A bad value returns the coarse 500 `internal`, exactly the interpreter's `mapHxEnum`
   fallthrough.
2. **`route_result` carries the html body + a four-slot header channel** instead of forcing the
   value through `bel_render_json`. The dispatcher's body build (`serve.c:1728-1742`) grows a
   text/html branch: body = `html`, content-type = `text/html; charset=utf-8`, `json = 0`.
3. **`bel_http_response` gains an Hx header channel.** The struct today (`belay_rt.h:1340-1365`)
   has no arbitrary-header field — only `set_cookie`, `location`, `body`, `json`,
   `body_type_json`, `error`. Add a fixed four-slot `const char *hx[4]` (name + value pairs, or
   a small array of `bel_http_header`), owned copies for the non-empty values. The renderer
   (`render_response`/`bel_rt_serve_format_response`, `serve.c:616-769`) emits them in sorted
   ASCII order **before** `X-Content-Type-Options: nosniff`, exactly as the existing
   Connection/Content-Length/Content-Type/Location/Set-Cookie sort does.

**The `ValidHeaderValue` check: re-implement in C, do not hoist to the emitter.** The Hx header
values are runtime data — a route body produces them at serve time, they are not compile-time
literals — so the emitter cannot fold the check. The check belongs at the mapping/render seam
in `serve.c` (a `valid_header_value` mirroring `valid_location`), which is also where the
interpreter's defense-in-depth twin lives (`writeRouteResult`, `serve.go:1482-1491`). This is
not a second source of truth; it is the compiled tier's one copy of the same rule the checker
already refuses at construction.

**What the emitted C needs vs what the emitter generates.** Nothing new from the emitter: the
route body's `Hx.fragment(html)` / `Hx.headers(html, …)` already lower to ordinary
`bel_enum(NULL, "Hx", "fragment", …)` constructions through the existing enum emitter, so the
value arrives at `map_route_value` with `type_name="Hx"` and the right `case_name`. The change
is entirely runtime-side (serve.c + belay_rt.h) plus one verification step in the increment:
confirm the checker/loader already admits an `Hx`-typed route body (the interpreter's
`hx_fragment_route.belay` corpus fixture proves the interpreter does; the compiled tier must
not refuse it at `deriveRoutePlan` — which it should not, since `Hx` is not a JSON `body`).

**The wire contract (byte-identical, pinned by the parity harness).** Status line
`HTTP/1.1 200 OK`; sorted headers `Connection: close`, `Content-Length: <html+1>`,
`Content-Type: text/html; charset=utf-8`, the declared `HX-*` headers (sorted, empty omitted),
`X-Content-Type-Options: nosniff`; body `html\n`. The interpreter's `writeRouteResult` emits
the same shape (`serve.go:1477-1500`), differing only in Go's header *order*, which the
harness's `canonicalWire` normalizes away. The parity harness's `response` world (§1) is the
pin; `hx_fragment_route.belay` becomes the corpus-adjacent differential fixture if the owner
wants the run-door parity too (its current corpus kind is `run`, the interpreter only).

---

## §4 The implementation chain

Each increment lands, commits, reports, and **stops** (the arc rides the next projection). The
cross-lane boundary follows C-P2-2's pattern — the *runtime* (`backend/runtime/*.c`) carries
mechanism, the *emitter* (`backend/route_emit.go`) carries the call-site plumbing, and
`interp/` is touched only to read its behavior (the interpreter is already correct and is not
modified). LOC estimates are honest order-of-magnitude, tests included.

**Increment 1 — the parity harness (`backend/parity_test.go`). ~450–550 LOC.**
Land the measuring stick *before* the fixes, with the known-divergence skips (§1). Reuse
`writeParityRepo`, `buildBelayCLI`, `buildServeBinary`, `canonicalWire`, `parityExchange`. Gate:
`go test ./backend/ -count=1 -run TestParity` green *with* the two skips visible. No runtime or
emitter change. Commits and reports; the red cells are the arc's punch-list.

**Increment 2 — network confinement (C-P2-1). ~80–120 LOC runtime + ~6 LOC emitter + ~150 LOC
tests.**
`backend/runtime/foreign.c`: `landlock_handled` gains the net bit path; a 16-byte create when
the net mask is nonzero; `landlock_add_net_port`; a `port` parameter threaded through
`landlock_confine`; `bel_rt_self_confine` gains the port argument, applies the `BIND_TCP` rule
on ABI ≥ 4, and extends the degradation note for ABI < 4. `backend/route_emit.go`: both serve
mains pass `bel_rt_serve_port(srv)`. Tests: `backend/selfconfine_net_test.go` (the executed
C-P2-1 repro, reversed: bind-the-pinned-port ok, bind-a-second-port `EPERM` on ABI ≥ 4, skips
loudly below ABI 4), and the `route_emit_test.go` pins updated to the three-argument
`bel_rt_self_confine`. Flip the parity harness's `network` skip to a hard assert. Gate: `go
test ./backend/ -count=1` + corpus `163/163`.

**Increment 3 — the compiled Hx mapping. ~90 LOC serve.c + ~15 LOC belay_rt.h + ~150 LOC tests.**
`backend/runtime/serve.c`: the `Hx` branch in `map_route_value`, `valid_header_value`, the
`route_result` html/header channel, the dispatcher's text/html body branch, and the renderer's
`HX-*` emission. `backend/runtime/belay_rt.h`: the `bel_http_response` header channel + owned
fields. Verification: an `Hx`-typed route body emits and builds (no `deriveRoutePlan` refusal).
Tests: extend `serve_parity_test.go` (or the parity harness's `response` world) with
`Hx.fragment` and `Hx.headers` sequences, byte-identical across tiers; a control-byte header
value maps to the coarse 500. Flip the parity harness's `Hx` skip. Gate: `go test ./backend/
-count=1`, `go test ./check/ ./interp/ -count=1`, corpus `163/163`.

**Increment 4 — close-out + flash. ~50–100 LOC, mostly docs.**
Strike the two stale claims the finding named (`route_emit.go:323-324`'s "same Landlock
confinement", `docs/GRAMMAR.md:4436-4437`'s "confined by the kernel, not by our code") to the
now-true wording; update `docs/DEPLOY.md`'s confinement paragraph to name the bind-port pin and
the ABI < 4 degradation; run `go vet ./...`, full `go test ./...`, corpus `163/163`, and
confirm the parity harness is green with **zero** skips remaining. Mechanical (flash-tier): the
doc edits and the claim-strikes.

The increments are deliberately ordered harness → network → Hx → close-out: the harness
arrives first so each fix has a red→green gate, network is the security-relevant divergence and
goes before the ergonomics of Hx, and close-out is the only increment with no mechanism.

---

## §5 The owner menu

The genuinely open decisions, with a recommendation on each. Everything else in this note is
mechanically determined by "mirror the interpreter"; these four are not.

**1. The kernel floor — is Landlock-net (6.7+, ABI ≥ 4) a support floor or an optional depth?**
*Recommendation: optional depth, never a floor.* The interpreter already treats ABI < 4 as a
*loud degradation* ("paths only … bindable-port pin needs ABI 4"), not a refusal — a host on
5.13–6.6 still serves, FS-confined, with no port pin. Making 6.7 a floor would *exceed* the
interpreter (refuse where the interpreter serves), which is the opposite of parity. The compiled
tier must reproduce the exact degradation matrix in §2: full confinement on 6.7+, FS-only with a
loud note on 5.13–6.6, "serving unconfined" below 5.13. The only floor that ever moves is the
existing Landlock floor (5.13, ABI ≥ 1), already shared by both tiers.

**2. The bind-pin shape — what exactly does the interpreter pin today?**
*Recommendation: ports only — a single TCP bind port, nothing else.* The interpreter pins
`BIND_TCP` for exactly the bound port (`interp/selfconfine_linux.go:124-128`): no host/address
rule, no port *range*, and no `CONNECT_TCP` egress pin. The compiled tier must pin the same
single port and stop there. Pinning hosts would be a new capability surface neither tier has;
pinning egress would be a divergence beyond the interpreter. The one thing to confirm at
implementation time is that the emitted main passes the *resolved* port
(`bel_rt_serve_port(srv)`, the kernel-chosen port when `--port 0`), not the requested spelling
— the interpreter does exactly this (`listenerPort`, `serve.go:357-370`).

**3. Is compiled-Hx v1 now, or does it wait for the interpreter's Hx to mature?**
*Recommendation: v1 now.* The interpreter's Hx is already landed and pinned: `baseHxType`,
`mapHxEnum`, `hxHeaderFields`, `writeRouteResult`'s `text/html` branch, and a corpus fixture
(`hx_fragment_route.belay`, passing at head). It is a *closed* enum — the four headers are a
fixed vocabulary, so the compiled mapping cannot drift behind a moving target. Waiting gains
nothing and leaves a wire divergence open. The only "wait" already in the design is the
incremental one: Hx is §3, after the harness and the network fix, because parity-of-confinement
outranks parity-of-a-response-header.

**4. The parity matrix's initial world list.**
*Recommendation: the six-world set in §1* — `fs-sandbox`, `fs-real`, `scratch`, `secrets`,
`network`, `response` — where `response` is the cross-cutting row that carries the
`Result`/`Reply`/`Hx` sequence. This is the minimal set that makes every *current* divergence
(C-P2-1, the Hx mapping) plus every *already-fixed* one (C-P2-2 scratch/secrets) a named,
re-pinnable cell. The owner may add a `foreign` world later (the sandbox shim + pin-before-exec)
but that is out of this arc's scope — the differential foreign tests already cover the run-door
foreign seam, and the serve tier does not host foreigns yet.

---

## §6 Scope guards

What this arc does **not** build — each refusal names the need it declines to pay for.

- **No performance parity.** No benchmark equalization, no "compiled must be ≥ N× faster"
  target, no allocation/reclamation tuning. The differential is byte-parity and
  confinement-outcome parity only. Performance is already the compiled tier's win and is owned
  elsewhere.
- **No concurrent serve.** The compiled listener is serialized (one connection at a time,
  `serve.c`'s bounded accept loop), and the interpreter serializes the run under one lock. This
  arc does not add threads, an event pool, or concurrent request handling. Concurrency is a
  *capability* the interpreter does not have in v1; adding it to the C tier would be a
  divergence, not parity.
- **No new capability kinds.** No new fs-real, network, or secrets *surface* — the arc only
  makes the compiled tier's existing surfaces match the interpreter's. Specifically: no egress
  (`CONNECT_TCP`) pinning (the interpreter leaves it unpinned), no host-based network rules, no
  Windows confinement mechanism, and no new foreign hosting on the serve tier.
- **No JSON request-body binder.** `deriveRoutePlan` already refuses a route declaring a `body`
  honestly ("the compiled serve tier's body binder is a later link"). This arc does not build
  that binder; it is a later chain link, not a parity gap.
- **No interp-side change.** The interpreter is the reference and is not modified. Any drift the
  harness finds is a C-tier bug to fix, never a "correct" the interpreter to match.
- **No commit by this note.** It rides the next projection (the parent session commits the
  increment that implements it).

---

## Deliverable summary

- Created: `.redteam/design-c-parity-arc.md` (this note, §0–§6).
- Recommended §2 option: **(b) — mirror the interpreter's Landlock `BIND_TCP` rule exactly,
  scoped to the bound port**, with the ABI < 4 / non-Linux degradation matrix reproduced (the
  user-space loopback check is already present; no `CONNECT_TCP`).
- Chain shape: **harness → network (C-P2-1) → compiled-Hx → close-out**, four
  land-commit-report-STOP increments, emitter+runtime as the cross-lane boundary (C-P2-2's
  pattern), `interp/` read-only.
- Owner-menu items: (1) Landlock-net is an **optional depth, not a floor**; (2) the bind pin is
  **ports only — one BIND_TCP port**; (3) compiled-Hx is **v1 now**; (4) the parity matrix starts
  with the **six-world set** (`fs-sandbox`, `fs-real`, `scratch`, `secrets`, `network`,
  `response`).
- Sanity: `go run ./cmd/belay test` → **163/163 pass, 0 fail, 0 verdict diffs**.
