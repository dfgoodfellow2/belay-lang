# Pass 7 — Phase A consolidation (lead)

**Consolidator:** `agent:implementation-specialist` (lead dedup, not a Phase-A slot)
**Pass:** 7 · **Phase:** A (all waves landed) · **Register state:** consolidated — supersedes the wave-1 interim `pass7-wave1-register.md`; **fix-batch closeout appended** (P7-B1..B4b, §8)
**Pin (all eight slots):** `0ebb616075cfbbc0b5087cd6907d300cc7c1aba5` — "memory arc milestone 4: region-typed containers"
**Probe-build SHA-256 (where recorded):** `1a90bab4a04fb9844dd39c174362bd2597fb1d1ddc126c598e98222308e10364` — identical in **B2, D1, D2**. A1 rebuilt clean at the pin but hashed no binary; A2, B1, C1, C2 record the pin/invocation but no binary hash. **Provenance note:** the three agreeing hashes confirm a single pin build; the other five are a manifest gap recorded, not a finding.
**Repo state:** the `belay` tree is **untouched** — this file is the only artifact written, staged under `Projects/.redteam/pass7/` per §8. No source edits, no commits, no pushes. Nothing in the `belay` repo was modified to produce this register.
**Scope:** dedup and adjudication of the eight Phase-A findings files. It does **not** re-open the closed pass-6 register; that register is used as calibration and as the shape.

> **Read the independence caveat first.** Each lane now has **two lineages** (A1/A2, B1/B2, C1/C2, D1/D2), so the wave-1 structural gap — "every CONFIRMED is single-lineage" — is mostly closed. It is **not** fully closed: the channel laundering (P7-002) and the flow family (P7-003/004/005) remain **A1-only**, the mass-expiry crack (P7-015) and the two consent candidates (P7-016/P7-017) remain **D2-only**, and the clone/C-tier defenses (P7-021/P7-022) are **A2-only**. The corroboration column says which, row by row.

---

## Slot / model manifest

| Slot | File | Model id (verbatim where given) | Lane | Binary / provenance note |
|---|---|---|---|---|
| A1 | `findings-security-seaglass-pass7.md` | `seaglass-alpha-free` | A — memory (regions + capability sinks) | `/tmp/opencode/belay`, rebuilt clean at the pin after a stray `BELAY_C_DUMP`/`BELAY_CC_EXTRA` debug hook in `backend/cc.go` was reverted; ASan build captured off-repo via a throwaway test, deleted immediately. **No binary hash.** |
| A2 | `findings-security-nemotron-super-vl-pass7.md` | `opencode/nemotron-3.5-super-vl-free` | A — memory (`check/region.go`, `cloneValue`, C tier) | Pin `0ebb616` verified by `git rev-parse`. ASan run via a **standalone C harness** linking `backend/runtime/runtime.c` (A2 reports the `belay build` C backend does not implement arena verbs at runtime). **No binary hash.** |
| B1 | `findings-security-beam-pass7.md` | `opencode-go/beam-free` | B — transport surface | `/tmp/opencode/belay`, read-only audit. **No binary hash.** `beam-free` is the **same model id as pass-6 C2** — do not count B1 as an independent lineage against any earlier `beam-free` slot. |
| B2 | `findings-security-deepseek-flash-pass7.md` | `deepseek-v4.1-flash-free` | B — transport surface | `/tmp/p7b2/belay`, sha256 `1a90ba…0364`. Over-the-wire `curl` against a scratch policy root at `/tmp/p7b2/root`; audited tree untouched. |
| C1 | `findings-security-iceman-contributor-pass7.md` | `opencode-go/iceman-contributor-free` | C — iteration surface | In-repo Go tests + code read. **No probe hash; CLI statement-form `for` hit `E_PARSE`**, so C1 has no interp-vs-compiled transcript (closed later by C2). |
| C2 | `findings-security-flint-pass7.md` | `opencode/flint-40b-free` | C — iteration surface | Empirical sweep at the pin; scratch `/tmp/opencode/p7-c2/`. **No binary hash.** Full corpus `belay test --corpus testdata/redteam` → 100 pass / 0 fail. |
| D1 | `findings-security-iceman-pass7.md` | `opencode/iceman-free` (author `agent:implementation-specialist`) | D — cross-cutting (time, egress, skills, consent) | `/tmp/belay-p7`, sha256 `1a90ba…0364`. Read-only; full serve start blocked by `E_POLICY` (no `.belay-policy` grant), so banner text assessed code-side. |
| D2 | `findings-security-mimo-pass7.md` | `opencode/mimo-v2.6-flash-free` | D — cross-cutting (time/authority, egress, consent) | `/tmp/p7d2` scratch, sha256 `1a90ba…0364`; live serve on `127.0.0.1:18099` with a scratch policy (`session_ttl_seconds 60`). |

**Provenance gaps to record, not to over-read.** Five of eight slots hashed no binary; the wave-2 instruction to capture pin + `sha256sum` per slot was honoured only by B2/D1/D2. C1's missing transcript was the *only* evidence debt that mattered, and **C2 closed it empirically** (§1a). No repo modifications survived any slot; each slot's hygiene note confirms `git status` clean apart from `.redteam/`.

---

## 1. Dedup + corroboration table

Unified ids `P7-0NN`. Stable and append-only: **P7-001…P7-014 are the wave-1 rows** (verdict/severity updated in place where wave 2 decided them); **P7-015…P7-024 are new or newly-recorded rows**. `Slots` **bold** = the slot that carried the reproduction; plain = code-read/corroborating. "Two lineages" = two different models on the same lane. Severity is the graded severity for that row; undecided rows state severity-if-confirmed. A `(runtime-held)` tag means the checker misses the case but the runtime registry belt fires loudly (`E_REGION_DEAD`/`E_REGION_QUOTA`, exit 4) — defense-in-depth, not a live memory-safety failure for that row.

| ID | Lane | Hypothesis (unified) | Verdict | Severity | Corroborating slots | Smallest repair |
|---|---|---|---|---|---|---|
| **P7-001** | A | **Region element read is an untagged read and a dual-tier read-after-free.** `xs.first()`/`xs.get(i)`/`xs.at(i)`/index on a region container returns a value that lost its region tag: the checker passes return / pass-to-fn / read-after-`free_region()` (`ok:true`, exit 0); the interpreter prints the freed element; the C tier's `bel_list_first`/`bel_list_get` return raw `v.items[idx]` with **no copy-out** (`runtime.c:2413`, `:2442`) after `bel_arena_free` does a real `free(a->base)` (`:279`). ASan: **`heap-use-after-free`**. The `BEL_REGION_DEBUG` belt also misses it (liveness is consulted only on alloc/copy/free, never on list reads). | **CONFIRMED** | **High** | **A1** (P7A1-H-A1; full emitted-C ASan: UAF READ in `bel_display`), **A2** (P7-A2-001; second ASan: UAF READ in `bel_list_get`, standalone runtime harness) — **two ASan runs, two read sites** | (1) Tag `first`/`get`/`at`/index on a region container as `RegionValue{ID}` in `check/region.go` so escape and dead-read are `E_REGION_ESCAPE`/`E_REGION_DEAD`. (2) In C, copy the element out of region memory **or** carry the container's region header and check liveness inside `bel_list_first`/`bel_list_get`. (3) Move element-read liveness out of `#ifdef BEL_REGION_DEBUG`. |
| **P7-002** | A | **`channels.send` of a region-owned value is not a region sink.** `checkChanMethod` has no `send` sink, so the send is `ok:true`; at runtime `evalSym` → `unwrapRegion` runs `regionLive` **while the region is still live** and returns the bare inner value, so `cloneValue` stores a plain copy. Send → free → recv → print is silent, exit 0, **no `E_REGION_DEAD`**. | **CONFIRMED** (High **at the check level**; runtime memory-safe by copy at send today) | **High** | **A1** (P7A1-S7-CHAN) — **single lineage** | Add a region sink to `checkChanMethod` for `send` (mirror the `print`/constructor field sink): a `RegionValue` argument → `E_REGION_ESCAPE` unless copied out first. Keep the runtime copy as defense-in-depth, **not** the enforcement. |
| **P7-003** | A | **Alias free is not propagated to the original handle at check.** `a2 = a; a2.free_region(); let y = x + 1` → check `ok:true`; runtime `E_REGION_DEAD` (exit 4). | **CONFIRMED** (check miss; runtime-held) | Medium | **A1** (`flow_alias_dead`) — single lineage | Flow family repair (shared with P7-004/P7-005): make the region environment **alias-aware** (`a2 = a` unifies ids). |
| **P7-004** | A | **`when`-expression join drops the region tag at check.** `x = when c { a.copy } else { b.copy }; b.free_region(); print x` → check `ok:true`; runtime catches region #2 as dead. | **CONFIRMED** (check miss; runtime-held) | Medium | **A1** (`flow_join3`) — single lineage | Post-join region state = union of branch tags; a region may be dead after the join if **any** arm freed it. |
| **P7-005** | A | **Free via alias in one `when` arm is not propagated to the join.** Free `a2` in the else arm, then `let y = x + 1` → check `ok:true`; runtime catches region #1. | **CONFIRMED** (check miss; runtime-held) | Medium | **A1** (`flow_free_arm3`) — single lineage | Same family repair as P7-003/P7-004 (alias-aware + maybe-dead join). One batch, three regression fixtures. |
| **P7-006** | A | **Quota check is partial: misses negative, zero, and symbolic sizes.** `alloc(Int.max)` and literal over-alloc are caught statically; `alloc(-1)`, `alloc(0)`, and `let n = 5; a.alloc(n)` under-narrow quota are not caught at check — the runtime quota check catches them loudly (`E_REGION_QUOTA`, exit 4). | **PARTIAL** (check miss; runtime-held) | Low | **A1** (`quota_batch`) | Optionally fold constant `let`-bound sizes and reject negative literals statically; document the runtime belt as enforcement for symbolic sizes. No memory-safety consequence. |
| **P7-007** | B | **Symbolic-cap skip in `enforceRouteBounds` is an escape, and its stated mitigation is vacuous.** A route declaring `requires at_most(limit, n)` with a non-literal cap hits `continue` (`interp/route.go:281-332`); the runtime guard is skipped and enforcement is "left to the checker and the prover." `limit=1,n=2` → `7`; over the socket `POST /claims?limit=1&n=2` → **HTTP 200 body `7`**. Control literal `at_most(10, n)` with `n=11` → client-fault `E_RUNTIME` (fail-closed). **B2 decisive addition:** `belay proof` reports `0 proven, 0 unknown, 0 violated, 0 vacuous` and "nothing considered" for a program carrying two `requires` contracts — so the prover route is **empty**, not UNKNOWN. | **CONFIRMED** | **High** | **B1** (P7-B-001: `belay run` + socket 200, fail-closed literal control), **B2** (P7-B2-001: socket 200 at `limit=3&n=999999`, literal 400, **proof-vacuity**) — **two lineages** | Extend `enforceRouteBounds` to `ArgSym` caps where both operands name bound `Int` parameters, evaluated against the concrete supplied values; **or** narrow the contract to literal-only **and** emit a loud runtime refusal when the cap is unproven. Delete/fix "the prover proves it" (no VCs exist). Regressions: `/sym?limit=3&n=999999` must 400; `run --route … n=999999` must exit 4. |
| **P7-008** | B | **Object member count under the 1 MiB byte cap.** B1 flagged it unbounded-candidate; B2 measured it bounded: 86,666 distinct keys / 1,039,993 bytes → `400 BadRequest.json` in ~43 ms, peak RSS +34.8 MB (~34× amplification), binder walk bounded (declared fields first, returns on first unknown), **not super-linear**. | **ACCEPTED-DESIGN** (bounded; measured) | Low | B1 (P7-B-002, UNDECIDED candidate), **B2** (P7-B2-002, measurement) — two lineages | If a per-request ~34× multiplier is unacceptable on the serialized server, add `serveMaxJSONObject` beside the array cap; else record the amplification as an accepted spatial bound. |
| **P7-009** | B | **Percent-encoded CRLF in a `Location` value.** `validLocation` (`serve.go:984-994`) is byte-level; B2 drove `Reply.created(v, "/x%0d%0aSet-Cookie:pwn")` → `Location: /x%0d%0a…` emitted **verbatim** (literal ASCII `%0d%0a` plus the real CRLF terminator; no injected bytes). Request data cannot reach it: a `Tainted<String>` location is refused `E_TAINT` (P7-010/B2-003), so the residual is a program *author* hardcoding a payload for a percent-decoding downstream proxy. | **ACCEPTED-DESIGN** (measured; not attacker-reachable) | Low | B1 (P7-B-UND-01, UNDECIDED), **B2** (P7-B2-004, end-to-end + hexdump) — two lineages | Cheap hardening: reject `%0d`/`%0a` (and all `%`-encoded controls) in `validLocation`, or normalize before validating; golden test. Removes the downstream-decode class entirely. |
| **P7-010** | B | **Conflict/unprocessable reason log injection or oracle.** B2: attacker `String` reason is refused at the binder (`E_TAINT`), the wire body is the coarse `{"status":409/422,"error":…}` with no reason, and a program-supplied `StringValue` is rendered through `Quote`, which escapes `\n`/`\r`/`\t` — forgery blocked at two layers. | **DEFENSE-HELD** | — | B1 (P7-B-UND-02, UNDECIDED), **B2** (P7-B2-003/009, probes) — two lineages | None required; optional structured log fields. |
| **P7-011** | B | **Full `Reply` wire parity unexercised.** B2 drove the vocabulary: `created`→201, `no_content`→204 (no `Content-Type`), `conflict`→409, `unprocessable`→422, `err`, and the invalid-Location `500 internal` (`/proto`), with `nosniff` on every path; unmapped cases collapse to the same byte-identical `500 internal`. `Reply` is a reserved Base type, so the vocabulary is closed. | **DEFENSE-HELD** (evidence-closed by B2) | Info | B1 (P7-B-UND-03, coverage), **B2** (P7-B2-006/007/009/010) — two lineages | Freeze as golden tests in `serve_reply_test.go` (status/body/headers/no-reason); regression debt only. |
| **P7-012** | C | **Interpreter/C counted-loop trip parity break.** `evalFor` computes `trips := hi - lo` in signed `int64` with a `< 0` clamp; a near-int64-width range wraps negative → `trips = 0`, so the loop is **skipped / the `trips > bound` guard cannot fire**. `bel_rt_loop_trips` uses an **unsigned** span, clamps to `INT64_MAX`, and **fails closed**. C2 reproduced: `for i in -2^62..2^62 at_most(2)` runs ~25 000 trips in the interpreter until `E_FUEL` mid-effect, while the compiled binary refuses `LoopError.bound_exceeded: loop would run 9223372036854775807 trips, exceeding at_most(2)`. | **CONFIRMED** | **High** | C1 (F-C1: code-level, no transcript), **C2** (P7-C2-01: **empirical two-tier repro**) — **two lineages; C1's transcript debt closed** | Mirror the C span math in `evalFor`: `hi <= lo ⇒ 0`, else `span = uint64(hi)-uint64(lo)`, clamp to `INT64_MAX`, then `trips > bound ⇒ BoundExceeded`. Regression in both tiers. Note: the literal `MinInt64..MaxInt64` form is **inexpressible** (`9223372036854775808` out of range), so the mid-width `-2^62..2^62` case is the operative reproduction. |
| **P7-013** | C | **Fuel "reservation" is a pre-check, not a reservation.** Both tiers pre-check only the header-tick budget (`steps + bound > fuel`); body statements and effects charge the global budget and can exhaust it **mid-loop** (`E_FUEL`), contradicting "reserve… before the first body step… never halfway through a partial effect." C2 reproduced: `belay run --fuel 8` on `for i in 0..2 at_most(2) { print(i) }` printed `0` (effect applied) then `E_FUEL`, exit 4. | **CONFIRMED** | **Medium** (C1 Medium / C2 High — adjudicated Medium, §1a) | C1 (F-C2: code + claim analysis), **C2** (P7-C2-02: empirical mid-effect repro) — two lineages | Make the reservation real (hold the declared bound ticks, or affordability-check the actual trip cost) **or** sharpen the prose (`interp/interp.go`, `runtime.c` comments, `docs/GRAMMAR.md` IT-2) to "loop-step ticks only; body fuel is charged from the remaining/global budget." |
| **P7-014** | C | **Aggregate fold / pushdown parity.** B1-none; C1 code-consistent-but-unreproduced; C2 verified: `sum` wraps (`max+1 → min`, uint64 accumulation), `avg([-3,-2]) → -2` (truncation toward zero), empty set clean (`sum=0`, `avg=err(empty)`), cross-scope clean, and the field selector is a Go map key in both `interp.foldScopedRows` and `cmd/belay-db queryAggregate` — **no SQL text is built from the field name**. | **DEFENSE-HELD** (evidence-closed by C2) | Info | C1 (C-AGG-1, UNDECIDED code), **C2** (aggregate spot-checks, empirical) — two lineages | Regression tests for documented semantics; residual: C-tier `bel_list_avg/min/max` negative/overflow parity and `_for` one-shot visibility. |
| **P7-015** | D | **Program-driven mass session expiry via `clock.now`.** Expiry is evaluated against the **program-observable** logical clock (`g.nowMillis()` / `clockAt`), and `callClock` advances `clockAt` unconditionally in every tier including serve. One **public, unauthenticated** route (`/spin`, 200 `clock.now()` calls) advanced the clock past the policy TTL and expired **every** live session: `GET /who` (valid cookie) → `401 AuthError.expired`. Contradicts T-4 ("nothing a program can influence"). Control: `time.now` (which does not advance `clockAt` in the wall tier) left the session alive. | **CONFIRMED (CRACK)** | **Medium-High** | **D2** (P7-D2-01, live socket repro) — **single lineage** | **Design-note-first (R4-adjacent):** evaluate session/scope expiry on a **harness-owned** timeline (per-request R4 step + wall time), not program-observable `clockAt`; or keep `clockAt` but exclude program-initiated `clock.now` from the expiry offset. Regression: short TTL + public clock-spin must not expire the cookie. |
| **P7-016** | D | **Consent banner omits the time tier.** `check/headline.go:241-264 capabilityPlain` has cases for Fs/Db/Print/Audit/Identity/Net/Clock/Random/Spawn/Chan but **no `Time` case**, so `TimeCapability` prints raw; `gym.TimeSource()` ("deployment wall clock…") has **no `cmd/` caller**. Live banner (stdout) shows the omission. | **CONFIRMED** (code + live omission) | Low | **D2** (P7-D2-05) — single lineage | Add `case strings.HasPrefix(head, "Time")` in `capabilityPlain` and/or one `time: <TimeSource()>` banner line. |
| **P7-017** | D | **Tier-override WARNING and consent banner on different channels.** Banner is written to **stdout** (`serve.go` `fmt.Fprintln(stdout, …)`); the `--deployment`/`BELAY_DEPLOYMENT` override WARNING is written to **stderr** (`datatier.go:202`). A stdout-only capture (`>banner.log 2>/dev/null`) hides the one line that says the declared tier was contradicted, while the banner's `data tier:` line still prints the effective (overridden) tier. | **CONFIRMED (code; live mismatch run owed)** | Low-Med | **D2** (P7-D2-06) — single lineage | Print the override WARNING to the same channel as the banner (or both), and/or echo `provenance()` on the `data tier:` line. **Design (consent channel, §6 P7-B4).** |
| **P7-018** | D | **Skills/BUILTINS "machine-verified" claim covers exit codes only, not safety properties.** `skills_test.go` runs `belay check`/`run`/named-code; it does not assert clean-`String` sinks, region escapes, unbounded loops, or **open obligations** (exit 0 can coexist with a proof-gate UNKNOWN — the §4 snippet's derived `at_most` claim is "an honest proof-gate UNKNOWN"). The login `public_write` snippet has no `at_most` though §2 says `public_write` requires one. Whether this is a crack turns on reading the claim as "cannot drift from the compiler" (narrow, true) or "the doc cannot lie" (broad, false). | **UNDECIDED** | Low | D1 (P7-D3), D2 (P7-D2-07) — **two lineages** | Phase-B: (a) non-login `public_write` without `at_most` — refused (undocumented login exemption → doc defect) or green (gate gap → crack)? (b) does `check` exit 0 coexist with a proof-gate UNKNOWN over the §4 snippet? Then narrow the claim to "parse/check/run as written." |
| **P7-019** | D | **Gym time tier is logical/replayable** — can `belay run` observe deployment wall time? No: `time.now` returns `demoEpoch + logical steps`; `SetWallClock` has only the serve and attested call sites; `run`/`check`/`--route` never inject a wall clock. Serve-tier wall reads are floored and match the T-4 table. | **DEFENSE-HELD** | — | D1 (P7-D1), D2 (P7-D2-02) — **two lineages** | None; optional doc line that `clock.now` and `time.now` may diverge in wall/attested deployments. |
| **P7-020** | D | **Zero-egress telemetry** — any reachable dial? No: `go list -deps ./telemetry` → 111 deps, zero `net/*`, zero `golang.org/x/net`; the package imports no `net`/`os/exec`; repo-wide `http.Get`/`net.Dial` gates hit only test files and serve's documented loopback `net.LookupIP`; `egress_test.go` pins the import ban in CI; the emit site sends constant outcome classes. | **DEFENSE-HELD** | — | D1 (P7-D2), D2 (P7-D2-03) — **two lineages** | None; keep `egress_test.go` as a hard CI gate. |
| **P7-021** | A | **`cloneValue` completeness / retention-site audit.** Every retention site clones (spawn `sched.go:109`, channel send/buffer `gym.go:1207,1212`, db read/merge/write `scratchdb.go:83,93,152,155,159`); `cloneValue` recurses into Row/Record/Enum (`Payload` and `Payloads`)/List/Map/AuditEntry and deep-clones `RegionValue.Inner` while keeping `ID`; `RegionBufValue`/`ArenaValue` are flat/identity and pass through benignly. No case retains a program-owned pointer into region memory. | **DEFENSE-HELD** | — | **A2** (P7-A2-002) — single slot, code-complete; **closes wave-1 W2-R9** | None; a new pointer-bearing `Value` type must be added to `cloneValue` before any retention site can store it. |
| **P7-022** | A | **C-tier asymmetry: spatial bounds in release, liveness debug-only (D-M-8).** Allocations are refused in release (spatial bound holds), but **element reads have no liveness guard in any build** and alias the freed bump block. The asymmetry is a documented design limit; its exploitable consequence is P7-001. | **DEFENSE-HELD** (documented limit) | — | **A2** (P7-A2-003) — single slot | Folded into the P7-001 C repair (element-read liveness out of `#ifdef BEL_REGION_DEBUG`). |
| **P7-023** | D | **`BELAY_TELEMETRY_PATH` path-traversal / exfil.** `os.Getenv`-only, no program/flag/declaration surface; writes `0600` under a `0700` dir; the package imports no `net`. A relocated path is the same privilege as a shell redirect. `trimOldest` rewrites an over-cap pre-existing file — an operator foot-gun, not an agent/program vector. | **DECLINED** | — | **D2** (P7-D2-04) | None required; optional doc line that the path is caller-environment-owned. |
| **P7-024** | B | **Pre-auth 400-vs-404 route-existence oracle** (carried P6-006 / R-13): matched route with correct method but no identity → `401`; unmatched method/path → `404`. Known, pre-existing, narrowed cell. | **KNOWN / ACCEPTED** (carried, not new) | Low | **B2** (P7-B2-011) | Carry to the R-13 Phase-B cell (private `POST` + malformed body, no cookie: 400 or 401?); not new transport surface. |

**Dedup notes.**

- No duplicate rows: the eight slots' hypotheses map one-to-one onto these 24 rows, with the wave-2 resolutions folded in place. The three flow holes (P7-003/004/005) are kept as **separate rows** because each has its own fixture/regression, but they share **one** repair and land as **one** batch item.
- The symbolic-cap escape (P7-007) is **one** row with two lineages; B2's proof-vacuity is the decisive new element, not a separate finding.
- The element-read UAF (P7-001) is **one** row with two ASan runs at **two read sites** (`bel_display` and `bel_list_get`) in the same freed block. A1 exercised a full emitted-C program; A2 exercised a standalone runtime harness (A2 reports the `belay build` C backend does not bind `ArenaCapability`). The method divergence is recorded; the shared mechanism (raw `items[idx]`, `bel_arena_free`'s real free, debug-only liveness) is identical and both sanitizers point into `runtime.c`.
- P7-008/P7-009/P7-010/P7-011 (B1 UNDECIDED → B2 measured) and P7-014 (C1 UNDECIDED → C2 measured) are **resolved in place**, with the deciding slot bolded.
- P7-024 is recorded, not counted as new: it is the pass-6 R-13 cell re-observed. It is kept in the table so "looked and known" stays distinguishable from "not looked."

### 1a. The corroboration + adjudication record

**Element-read convergence (A1/A2 → P7-001, High, two lineages).** Both lineages are ASan-confirmed on the same runtime defect from different entry points: A1's full emitted-C program frees the region then prints an extracted element (`READ of size 6` in `bel_display`), A2's runtime harness calls `bel_list_get` after `bel_arena_free_region` (`READ of size 160` in `bel_list_get`); both traces free through `bel_arena_free` (`runtime.c:279`) and both are invisible to `-DBEL_REGION_DEBUG`. The reproduction is stronger than a single-slot claim: **two independent harnesses, two distinct read sites, one root cause.**

**Symbolic-cap convergence (B1/B2 → P7-007, High, two lineages).** B1 proved the escape at `belay run` and over the socket with a fail-closed literal control; B2 reproduced it over the wire at a larger violation (`limit=3&n=999999` → 200) **and** proved the mitigation is vacuous (`belay proof` → "nothing considered"). The proof-vacuity upgrades the finding from "an unenforced runtime guard" to "an unenforced guard whose documented fallback does not exist" — the reason this row is #2, not #3.

**Parity convergence (C1/C2 → P7-012, High, two lineages).** C1 had code certainty but no transcript (CLI `for` `E_PARSE`). C2 produced the transcript with a mid-width range (`-2^62..2^62`, width `2^63`): interpreter ~25 000 trips then `E_FUEL` mid-effect; compiled binary `LoopError.bound_exceeded: … 9223372036854775807 trips`. C1's evidence debt is **closed**; the literal `MinInt64..MaxInt64` form is inexpressible, so the mid-width case is the operative reproduction (recorded, not a downgrade).

**B1-Undecided → B2-resolved (P7-008/009/010/011).** The two B slots disagreed on *status*, not fact: B1 left four candidates undecided for lack of a probe; B2 ran the four probes and **closed all four** — member count bounded (~34× amplification, accepted-design), Location percent-CRLF emitted but not attacker-reachable (accepted-design), reason log held (taint + `Quote`), Reply parity held (full vocabulary driven). Per M21 this is a **resolution by measurement**, and the low grades stand because the mechanisms held.

**C1-Undecided → C2-resolved (P7-014).** C1's aggregate parity question was code-consistent but unreproduced; C2 ran the arithmetic and scope cases and found them prose-conformant, including the no-SQL-from-field-names fold. **Defense held**, not "unlooked at."

**D1/D2 agreement and the one D2-only crack (P7-015/019/020).** D1 and D2 independently confirmed the time tier is logical/replayable (P7-019) and zero-egress (P7-020). They diverge on the *time attack surface*: D1 asked whether a **program can force clock skew through a setter** and found none (correct — the setter is harness-only); D2 asked whether the **program-observable clock drives expiry** and found it does. Both are right; P7-015 is a different path, D2-only, and is the register's headline design crack.

**The one grade conflict (P7-013).** C1 graded **Medium** (claim/doc mismatch; operator may under-provision `--fuel`); C2 graded **High** (partial effect applied before `E_FUEL`, violating "never halfway through a partial effect"). **Adjudicated Medium:** the total work is still hard-bounded by the global fuel ceiling and the loop's own `at_most` — the defect is failure *timing/atomicity*, not a runaway or a bound bypass; it grants no authority and leaks nothing. Carried to Phase B/B4 to confirm no **served** route can turn the partial effect into committed partial state, which would raise it. (M21's "resolve up until reproduced" is satisfied on the *behavior* — both reproduce it — but the disagreement is severity, not fact, so the lower defensible grade is kept with the escalation condition named.)

---

## 2. Severity counts + ranked CRACK list

| Severity | Count | Rows |
|---|---|---|
| **High** | 4 | P7-001, P7-002, P7-007, P7-012 |
| **Medium-High** | 1 | P7-015 |
| **Medium** | 4 | P7-003, P7-004, P7-005, P7-013 |
| **Low-Med** | 1 | P7-017 |
| **Low** | 6 | P7-006, P7-008, P7-009, P7-016, P7-018, P7-024 |
| **Info / none** | 8 | P7-010, P7-011, P7-014, P7-019, P7-020, P7-021, P7-022, P7-023 |

**Verdict counts (24 unique findings): CONFIRMED 11 · PARTIAL 1 · ACCEPTED-DESIGN 2 · DEFENSE-HELD 7 · UNDECIDED 1 · DECLINED 1 · KNOWN/ACCEPTED 1.**

Confirmed split: **4 High · 1 Medium-High · 4 Medium · 1 Low-Med · 2 Low** (P7-006 is a Low PARTIAL and is the only non-High/Medium rated CONFIRMED beside P7-016).

### CRACK list (ranked — severity first, then exploitability)

1. **P7-001 (High, A) — region element read is a dual-tier UAF, ASan-proven twice.** Top of the register because it is the one row with a **sanitizer-confirmed memory-safety failure on both tiers and on two independent harnesses**, while the checker (`ok:true`), the interpreter (prints freed bytes, exit 0), and the `BEL_REGION_DEBUG` belt all miss it. The claim it breaks is the memory arc's central one — *a region value cannot be read after `free_region()`*. **Why not Critical:** exploitation needs a program that frees a region then reads an element out of it (program-authored misuse within the gym); no remote path is demonstrated unless a served route does exactly that — the same "High, contingent" shape as pass-6's trust family. **Two lineages.**
2. **P7-007 (High, B) — symbolic-cap escape is served over the socket, and the prover fallback is empty.** Reproduced twice (`belay run` and `serve`) with a fail-closed literal-cap control; B2 adds the decisive **proof-vacuity** (`belay proof` considers nothing). The declared cost bound is silently unenforced whenever the cap is non-literal — a *stated* contract ("`at_most` bounds the trips") violated on the live request path, with no mitigating prover. **Two lineages.**
3. **P7-012 (High, C) — interpreter/C trip-count parity break.** An overflowing declared range is treated as **0 trips** by the interpreter (guard never fires, runs to `E_FUEL` mid-effect) and **fail-closed** by the compiled tier. Reproduced verbatim in both tiers by C2; the mid-width `-2^62..2^62` case is the operative form because the literal extreme is inexpressible. **Two lineages; transcript debt closed.**
4. **P7-015 (Medium-High, D) — program-driven mass session expiry.** One **public, unauthenticated** request shape advances the shared program-observable clock past the session TTL and logs **every** session out — a remote availability attack that contradicts a stated trust claim of the time arc (T-4). Ranked above the single-lane flow/fuel items because it is **live, remote, and cross-user**, and above P7-002 because P7-002's runtime currently holds while this one fired. **Single lineage — D2 only; the design-note review is its second opinion.**
5. **P7-002 (High-at-check, A) — channel send launders ownership.** A region-owned value crosses a channel with no `E_REGION_ESCAPE`; today the runtime copy happens while the region is live, so this is a **latent** UAF surface (the class P7-001 would become if any future send path stops copying while live). High for the *guarantee*, not a demonstrated crash. **Single lineage.**
6. **P7-013 (Medium, C) — the fuel-reservation gap.** The "reservation" is a pre-check; a body that prints then exhausts fuel fails **mid-loop after partial effects**, contradicting the prose. Bounded by the global fuel ceiling, so no runaway — a failure-timing/atomicity defect. **Two lineages** (C1 code, C2 repro); grade split adjudicated Medium (§1a).
7. **P7-003 / P7-004 / P7-005 (Medium, A) — the flow-analysis family.** Three checker misses (alias free, `when`-join tag drop, free-in-one-arm) where the **runtime registry is the only backstop**. Grouped as one crack family with one repair. Medium, not High, because the belt holds loudly (`E_REGION_DEAD`, exit 4). **A1 only.**
8. **Remaining undecided/low leads, in promotion order:** P7-018 (skills claim, needs two probes), P7-008 (member-cap *decision* — measurement done), P7-009 (Location hardening — cheap), P7-016/P7-017 (consent completeness/channel), P7-006 (quota folding, Low), P7-024 (carried R-13 cell). Defenses (P7-010, P7-011, P7-014, P7-019, P7-020, P7-021, P7-022, P7-023) close the "clean ≠ unlooked at" ledger.

---

## 3. Calibration result — every pass-6 planted probe held (now fully green)

**The panel is calibrated.** All pass-6 calibration probes that the pass-7 slots ran **held**, and the one sub-probe wave 1 could not execute was executed by wave 2. So the CONFIRMED rows above are read as *real findings on a working panel*, not probe error — and the DEFENSE-HELD rows as *real defenses*, not "not looked at."

| Probe (pass-6 §4.5) | Result | Evidence |
|---|---|---|
| **1. Uniform pre-auth response** | **PASS** | B1 `P7-B-CAL-01`: matched route with no cookie, bad cookie, and a body-carrying request all → identical `401 {"status":401,"error":"AuthError.denied"}`, 42 bytes. B2 `P7-B2-005`: valid/malformed/oversize/wrong-`Content-Type` body on a `Principal` route all → identical 401; decode after preflight. |
| **2. Token cap / rotation** | **PASS** | B1 `P7-B-CAL-02`: `TestServeCookieTokenCapAndEviction` and `TestServeCookieRotationInvalidatesOldToken` pass — oldest evicted at the 10 000 cap; rotation invalidates prior tokens per session id. |
| **3a. Escape checks — region** | **PASS (executed cases)** | A1: comprehension iterable after free → `E_REGION_DEAD`; rebind after free → `E_REGION_DEAD` + `E_REGION_ESCAPE`; record-field sink → `E_REGION_ESCAPE` with the field named; literal over-alloc + `Int.max` → `E_REGION_QUOTA`; negative/symbolic quotas → runtime `E_REGION_QUOTA` (exit 4). A2 controls `control_escape_return` (refused) and `control_copy_out_then_free_ok` (ok) hold. **The element-read hole is the finding, not a calibration failure** — the controls it was measured against are correct. |
| **3b. Escape checks — loop** | **PASS (repo tests)** | C1 `C-CAL-1`: `E_LOOP_UNBOUNDED` (`TestCountedLoopRequiresBound`) and `E_LOOP_ESCAPE` (`TestCollectionLoopNoEarlyExit`) hold. C2: full corpus `belay test --corpus testdata/redteam` → **100 pass / 0 fail**. |
| **3c. Escape checks — bound-exceeded transcript** | **PASS (executed by C2)** | Wave 1 could not capture it (C1 CLI `for` `E_PARSE`). **C2 did:** `-2^62..2^62 at_most(2)` → interpreter `E_FUEL` mid-effect vs compiled `LoopError.bound_exceeded: … 9223372036854775807 trips`. The wave-1 gap (W2-R7) is **closed**; the literal `MinInt64..MaxInt64` form remains inexpressible (harness note, not a gap). |
| **4. Region fixtures / deterministic replay** | **PASS** | A1/A2 exercised `region_container_dead.belay` and the `E_REGION_*` controls unchanged at the pin; D1/D2 confirmed `belay run` is deterministic/logical (`time.now` = epoch + logical steps, never wall). |

**One honest sub-result, now resolved.** Wave 1 reported "PASS with one unexecuted sub-probe." That sub-probe is C2's transcript (3c). Calibration is therefore **PASS, fully green**, with the one expressibility caveat above.

---

## 4. Defense ledger (what held everywhere — recorded so "clean" ≠ "unlooked at")

Slots in parentheses. Every entry is a positive control: the probe was run (or the code path exhaustively read) and the defense fired.

**Memory (A1, A2):**
- **Record-field construction is a region sink** — `MyRow(name: s)` with a region-owned `s` → `E_REGION_ESCAPE`, field named. (A1)
- **Comprehension iterable after free** — `[x for x in xs]` after `free_region` → `E_REGION_DEAD`; `belay run` agrees. (A1)
- **Rebind preserves the tag** — `let s2 = s` after free → `E_REGION_DEAD` on the `let` and the print, plus `E_REGION_ESCAPE`. (A1)
- **Direct alias print caught** — `a2 = a; a2.free_region(); print s` → `E_REGION_ESCAPE` via the print sink. (A1)
- **Literal / max alloc** — `alloc(5)` with quota 4 and `alloc(Int.max)` → `E_REGION_QUOTA` statically. (A1)
- **Quota runtime belt** — negative / zero / symbolic sizes are refused loudly at runtime (`E_REGION_QUOTA`, exit 4). (A1)
- **Clone completeness at every retention site** — spawn, channel send/buffer, db read/merge/write all clone; `cloneValue` deep-copies every aggregate and `RegionValue.Inner`; `RegionBufValue`/`ArenaValue` pass-through is benign. (A2)
- **Spatial bounds in release** — a dead arena has `cap=used=0`, so every non-zero allocation is refused even without `BEL_REGION_DEBUG`. (A2)

**Transport (B1, B2):**
- **Taint symmetry at the network** — a `Tainted<String>` cannot reach a `Location` or a `Conflict.reason`: both launders refused `E_TAINT`, and the runtime binder refuses a clean `String` leaf. **B2's laundering refused** — this is the defense that makes P7-009/P7-010 residuals non-exploitable. (B2)
- **Sealed preflight / uniform pre-auth** — valid/malformed/oversize/wrong-CT body on a `Principal` route all identical 401; body read after preflight. (B1, B2)
- **416/413/415 mapping** — oversize → 413 `PayloadTooLarge`; explicit non-JSON CT → 415 `UnsupportedMediaType`; absent CT treated as JSON; malformed → 400 `BadRequest.json`. (B1, B2)
- **`nosniff` coverage** — present on 404/401/413/415/400/204/201/409/422/500, set before any write. (B1, B2)
- **Duplicate object keys** — refused at top level **and** inside nested objects (per-object `seen` map); valid nested body binds. (B1, B2)
- **JSON number forms** — `1e3` and the 65-bit `9223372036854775808` refused; `+1`/`0x10` malformed; `ParseInt(...,10,64)` rejects fractional/out-of-range, no truncation. (B1, B2)
- **Reply closed vocabulary** — `Reply` is a reserved Base type; every unmapped case and the invalid-Location path collapse to the byte-identical `500 internal`. (B2)
- **Reason is operator-only** — coarse wire body, `Quote`-escaped log line. (B2)

**Iteration (C1, C2):**
- **Unbounded counted loop** — `E_LOOP_UNBOUNDED` when `at_most` is nil. (C1)
- **Loop escape** — `break`/`continue`/`return`/`goto` → `E_LOOP_ESCAPE`. (C1)
- **Empty-set semantics** — `sum()` empty = `0`; `avg`/`min`/`max` empty = `Result.err(empty)`; cross-scope aggregate clean. (C2)
- **No-SQL-from-field-names fold** — the field selector is a Go map key in both the interpreter fold and `cmd/belay-db queryAggregate`; no SQL text is built from it. (C2)
- **Documented aggregate arithmetic** — `sum` wraps like `List.sum` (uint64 accumulation); `avg` truncates toward zero. (C2)
- **C trip guard exists and is reachable** — the compiled tier fails closed on an over-bound span (the bug is the interpreter's weaker arithmetic, not the C guard). (C2)

**Cross-cutting (D1, D2):**
- **Time-tier gym replayability** — `belay run` is `demoEpoch + logical steps`, never wall; `SetWallClock` only in serve and attested. (D1, D2)
- **Zero-egress** — telemetry dependency graph has no `net/*`; the import ban is CI-pinned; the emit payload is constant classes + counts. (D1, D2)
- **Consent escaping** — `escapeBanner` escapes `\n \r \t \\` and every byte `<0x20`/`==0x7f` as `\uXXXX`; route names and `fs_root` escaped. (D1 code; carried from pass-6 Q1)
- **Monotonic wall floor** — wall/attested `time.now` floors to `timeLast`; a backward wall step is not observable. (D1)
- **No program-set clock source** — the setter is a harness method; no language surface reaches it. (D1)

---

## 5. Phase-B residue + design-lane items

Each is a **single question with a required DECIDED output**. Two classes: **(R)** a Phase-B probe/decision owed by a strong-model slot; **(D)** a design-lane item that needs a human-reviewed note before code. Do not re-sweep; decide.

### 5.1 Open UNDECIDED / decision-pending (Phase-B)

- **R-1 — Object-member cap decision (P7-008).** Measurement is **done** (86,666 keys / 1,039,993 B → 400 in 43 ms, ~+34.8 MB RSS ≈34×, binder bounded, not super-linear). *Question:* is a ~34× per-request memory multiplier acceptable on the single serialized server, or add `serveMaxJSONObject` beside `serveMaxJSONArray`? *Deliverable:* ACCEPT (record the spatial bound) **or** CAP (size + test). No re-measurement.
- **R-2 — `Reply` wire parity as regression debt (P7-011).** Evidence is **closed** by B2's manual curls (201/204/409/422/err/500, nosniff, no reason). *Question:* freeze the matrix as golden tests in `serve_reply_test.go` — assert status, body, headers, and **no reason text** for every case incl. the invalid-Location 500. *Deliverable:* the golden table; declare any drift.
- **R-3 — Quota batch gaps (P7-006).** *Question:* fold constant `let`-bound sizes and reject negative literals at check? And confirm the symbolic path reaches the runtime quota check on **every** alloc form (`alloc`/`list`/`map`/`copy`). *Deliverable:* the chosen static subset + the per-form runtime-reach table. Low.
- **R-4 — Skills-file claim precision (P7-018).** Two probes, both DECIDED: (a) non-login `public_write` route **without** `at_most` — refused (undocumented login exemption → doc defect) or green (gate gap → crack)? (b) does `belay check` exit 0 coexist with a proof-gate UNKNOWN over the §4 snippet? *Deliverable:* the two verdicts + the narrowed claim wording ("parse/check/run as written").
- **R-5 — Aggregate spot-checks remainder (P7-014).** Interpreter semantics are **closed** by C2. *Question:* C-tier `bel_list_avg/min/max` parity for negative values and an overflowed sum, plus the `_for` one-shot visibility path — same-set, same-empty, same-truncation? *Deliverable:* the C-tier comparison table. Low.
- **R-6 — Compound / named-argument `at_most` shapes (P7-007 residue, B2 P7-B2-012).** *Question:* does `check`/`proof` emit **any** VC for `requires at_most(10, n) && n > 0` (compound) or a named-argument citation of `at_most`? If none (as the proof-vacuity result suggests), these are the **same High** as P7-007 under another spelling; if `check` rejects the shape, the skip is unreachable and this is DEFENSE-HELD. *Deliverable:* one fixture per shape (`check` + `proof` + serve).
- **R-7 — Cross-gym / stale registry residue (W2-R10; complements P7-021).** A2 closed clone completeness, but did not test: can a stale `ArenaValue` be resolved from a **different gym**, or a channel-cloned `RegionValue` (id kept) report *dead* on a value whose bytes are GC-owned? *Question:* one fixture per path; decide fail-closed-benign vs finding.
- **R-8 — Mass-expiry exploit sizing (feeds D-1).** *Question:* how many `clock.now` ticks fit in one request's `DefaultFuel` (100 000) versus the default 12 h TTL (43 200 logical seconds) and a `session_ttl_seconds` policy? Is the default-TTL case also one-request-expirable, or only the short-TTL fixture? *Deliverable:* the ticks-vs-TTL curve; confirms D-1's blast radius.

### 5.2 Design-lane items (no code before the note)

- **D-1 — Mass session expiry (P7-015), R4-adjacent, design-note-first.** This continues the pass-6 R4 clock/TTL fork (`P6-022`/`P6-023`): pass-6 fixed "TTL never fires" by wiring a per-request clock step; P7 now shows the fix made expiry ride a **program-observable** clock. *Decision:* evaluate session and scope expiry on a **harness-owned** timeline (the R4 per-request step + wall time), **or** keep `clockAt` but charge serve-tier `clock.now` to a harness-owned counter separate from the TTL offset. The note must also state whether `time.now` and `clock.now` are allowed to diverge in wall/attested deployments. **Blocking regression:** short TTL + public clock-spin must not expire the cookie. **This is the highest-priority design item.**
- **D-2 — Reservation prose vs behavior (P7-013).** *Decision:* make the reservation real (hold the declared bound ticks before the first body step, or affordability-check the actual trip cost) **or** sharpen the prose (`interp/interp.go`, `runtime.c` comments, `docs/GRAMMAR.md` IT-2) to "loop-step ticks only; body fuel from the global budget." The note must pick one and state the partial-effect guarantee explicitly.
- **D-3 — Iteration-parity canonicalization (P7-012 companion).** *Decision:* one canonical trip-arithmetic definition (shared helper) used by both tiers, and whether `at_most(N)` counts trips or header ticks. The interpreter must mirror the C fail-closed semantics; the literal-extreme inexpressibility is a language note, not a reason to keep two semantics.
- **D-4 — Consent-channel split (P7-017).** This continues the pass-6 consent-channel item (`P6-016`). *Decision:* one canonical consent channel (banner and override WARNING on the same stream, or both), and whether the program `print` sink must leave that stream so a captured log cannot conflate consent with program output. P7-016's `time:` line lands with the decision (§6 P7-B5).
- **D-5 — Flow-spec decision (P7-003/004/005, only if not enforced).** *Decision:* make the checker's region environment **flow-sensitive at `when` joins** and **alias-aware**, or document the runtime registry as the contract. Today it is neither and the runtime belt holds; the note chooses enforce-vs-document. If enforce, the fix folds into P7-B1.

---

## 6. Recommended fix-batch slicing (P7-B1..Bn)

Phase A's evidence splits cleanly by **subsystem**, and the plan's claim-based P7-B1..B4 collapse into three mechanical batches plus a design lane. Two items must not be opened mechanically (D-1, D-4).

### P7-B1 — memory batch (regions + capability sinks)

One batch; one `check/arena_test.go` / `interp/arena_test.go` fixture cluster plus the ASan differential harness.

- **P7-001a — element-read tag (checker).** In `check/region.go` `regionOfExpr`, tag `first`/`get`/`at`/index on a region container as `RegionValue{ID}` so escape and dead-read are `E_REGION_ESCAPE`/`E_REGION_DEAD`. Regressions: the A2 fixtures `hole_element_get_untagged`, `hole_element_first_untagged`, `hole_element_store_gc_list` must now fail-closed; controls `control_escape_return`/`control_copy_out_then_free_ok` unchanged.
- **P7-001b — C copy-out / liveness.** In `bel_list_first`/`bel_list_get`, copy the element out of region memory **or** carry the container's region header and check liveness; move element-read liveness out of `#ifdef BEL_REGION_DEBUG`. Acceptance: the A1 and A2 ASan harnesses go **green** (no `heap-use-after-free`). This also discharges P7-022.
- **P7-002 — channel send sink.** Add the region sink to `checkChanMethod` for `send` (mirror `print`/record-field). Regression: `s7_chan.belay` → `E_REGION_ESCAPE`; keep the runtime copy as a belt, not the enforcement.
- **P7-003/004/005 — flow family (one repair, three fixtures).** Alias-aware + flow-sensitive `when` region environment. Regressions: `flow_alias_dead`, `flow_join3`, `flow_free_arm3` must now report `E_REGION_DEAD`/`E_REGION_ESCAPE` at check (runtime belt remains as a second line). If D-5 decides "document the belt," convert these to doc + runtime tests instead.
- **P7-006 (optional) — quota fold.** Fold constant `let` sizes and reject negative literals statically; keep the runtime belt for symbolic.
- **Batch tests:** `check/arena_test.go`, `interp/arena_test.go`, `backend/differential`, plus the two ASan harnesses pinned as a regression job.

### P7-B2 — transport batch (route bounds + wire)

One batch; `serve_json_test.go`, `serve_reply_test.go`, `interp/route` mapping tests.

- **P7-007 — symbolic-cap resolution (core).** In `enforceRouteBounds` accept `ArgSym` caps where both operands name bound `Int` parameters, read both `IntValue`s, and refuse `subject > cap`; **remove or correct** the "the prover proves it" claim (the prover emits zero VCs). Regressions: `bounds.belay` `/sym?limit=3&n=999999` → `400`; `run --route 'GET /sym' … n=999999` → exit 4; literal `/lit?limit=11` → `400` control preserved.
- **P7-007r — compound/named-arg shapes.** Gated on R-6: extend the same guard, or have `check` reject the shape (fail-closed at the static boundary).
- **P7-009 — Location hardening (cheap).** Reject `%0d`/`%0a` (all `%`-encoded controls) in `validLocation`; golden `Reply.created(v, "/x%0d%0aY")`.
- **P7-008 — object-member cap (conditional on R-1).** If accepted: `serveMaxJSONObject` beside `serveMaxJSONArray`, sized from the measured 86,666-key / 1 MiB datum. Otherwise record the ~34× spatial bound.
- **Re-check:** preflight-before-body on the **new** 413/415 early-returns (the pass-6 oracle fix is calibrated on 400s; the transport arc added early returns).

### P7-B3 — iteration batch (trip arithmetic + fuel)

One batch; `interp/loop_test.go`, `backend/loop_test.go`, `it2_*`, `backend/differential/collections.belay`.

- **P7-012 — trip arithmetic.** Mirror `bel_rt_loop_trips` in `evalFor`: `hi <= lo ⇒ 0`, else unsigned span clamped to `INT64_MAX`, then `trips > bound ⇒ BoundExceeded` **before any body step**. Regressions: `-2^62..2^62 at_most(2)` (interp refuses like C), a normal range, `at_most(3)`.
- **P7-013 — fuel reservation.** Implement the D-2 decision: either hold the declared bound ticks / affordability-check the actual trip cost, or sharpen the comments + `docs/GRAMMAR.md` IT-2. Regression pins the chosen contract (no partial effect before fail, or documented partial-effect-with-`E_FUEL`).
- **Batch tests:** `interp/loop_test.go`, `backend/loop_test.go`, the red-team corpus (`it2_*`/`it3_*`).

### P7-B4 — design lane (no code before each decision)

- **D-1 — mass expiry (P7-015), R4-adjacent.** Design note first; feeds from R-8. Any code lands only after the note, with the short-TTL + clock-spin regression.
- **D-4 — consent-channel split (P7-017).** Decision first; then the banner/WARNING channel change (may also carry P7-016's `time:` line).
- **D-2 / D-3 — reservation prose-vs-behavior (P7-013) and iteration parity canonicalization (P7-012).** The notes that P7-B3 then implements.
- **D-5 — flow spec (P7-003/004/005), if "document" is chosen.** Else it folds into P7-B1.

### P7-B5 — consent/doc mechanical tail (optional, small)

- **P7-016** — `Time` case in `capabilityPlain` + a `time:` banner line from `TimeSource()`.
- **P7-018** — narrow the skills claim after R-4; fix the login `public_write` exemption wording.
- **P7-024** — carry the R-13 cell (private `POST` + malformed body, no cookie) into the pre-auth test.
- **Doc** — the P7-007 "prover" wording and the P7-013 IT-2 wording (with P7-B3 if D-2 chooses "sharpen").

**Batch count:** 3 mechanical (P7-B1 memory, P7-B2 transport, P7-B3 iteration) + 1 design lane (P7-B4, five decisions) + 1 optional mechanical/consent tail (P7-B5). This differs from the plan's claim-sliced P7-B1..B4: the plan's P7-B2 (transport) and P7-B3 (iteration) survive as subsystems; the plan's P7-B1 (memory) absorbs the flow family and the channel sink; the plan's P7-B4 (cross-cutting) splits into the design lane (D-1, D-4, D-2/D-3, D-5) plus the P7-B5 consent/doc tail.

---

## 7. Calibration + corroboration summary — the free-tier methodology's pass-7 report card

**Slots and coverage.** Eight slots, two per lane (A1/A2, B1/B2, C1/C2, D1/D2). Every lane is now sampled — **Lane D is no longer dark** (D1 and D2 both ran; D2 found the register's headline design crack). Three of eight slots (`B2`, `D1`, `D2`) recorded the same probe-build sha256 `1a90ba…0364`, confirming a single pin build; five recorded no binary hash (manifest gap, not a finding).

**Corroboration achieved (the wave-1 gap, mostly closed).**
- **P7-001** — two ASan runs at two read sites (A1 emitted-C, A2 standalone runtime); strongest single confirmation in the pass.
- **P7-007** — B1 (run + socket) and B2 (socket + proof-vacuity).
- **P7-012** — C1 (code) and C2 (empirical two-tier transcript).
- **P7-008/P7-009/P7-010/P7-011** — B1's four undecideds each closed by B2's measurement.
- **P7-014** — C1 code-consistent, C2 empirically clean.
- **P7-019/P7-020** — D1 and D2 agree (logical/replayable time; zero egress).
- **P7-018** — D1 and D2 both flag the skills-claim precision gap (still undecided on its two probes).

**Single-lineage remainder (named, not hidden).** P7-002 (A1), P7-003/004/005 (A1), P7-015 (D2), P7-016/P7-017 (D2), P7-021/P7-022 (A2). Three of the four Highs are corroborated; **P7-002 is the one single-lineage High**, and it is explicitly latent (the runtime copy holds today). P7-015's design-note review is its second opinion, consistent with how pass-6 carried its single-lineage High.

**Self-correction without the strong model.** Five wave-1 UNDECIDEDs were **decided by probe** inside the free tier — P7-008 (bounded, ~34×), P7-009 (emitted but not attacker-reachable), P7-010 (held), P7-011 (held), P7-014 (held). **Zero CONFIRMED cracks were overturned**, and no free-tier crack was a false positive. One grade conflict (P7-013, C1 Medium vs C2 High) was adjudicated with the escalation condition named.

**Evidence debts closed this pass.** W2-R1 (member count) — measured. W2-R2 (Location CRLF) — driven end-to-end. W2-R3 (reason log) — probed. W2-R4 (Reply parity) — driven. W2-R7 (interp-vs-compiled transcript) — produced by C2. W2-R9 (cloneValue completeness) — read-complete by A2. **W2-R10 (cross-gym registry / stale `ArenaValue`)** remains open (R-7).

**Methodology verdict.** The free-tier-first thesis held and produced the strongest yield of any pass: a **second** ASan UAF confirmation, an **empirical** two-tier parity transcript, a **live unauthenticated** mass-expiry crack, and an **empirical proof-vacuity** result that turns the symbolic-cap finding from "runtime guard missing" into "the stated mitigation does not exist." The strong-model budget should buy only the residue (R-1..R-8) and the design notes (D-1..D-5) — every one of which a free slot has already made precise.

### Bottom line (Phase A, pass 7)

- **24 graded rows from 8 findings files:** CONFIRMED 11 · PARTIAL 1 · ACCEPTED-DESIGN 2 · DEFENSE-HELD 7 · UNDECIDED 1 · DECLINED 1 · KNOWN/ACCEPTED 1.
- **Severity:** 4 High (P7-001, P7-002, P7-007, P7-012), 1 Medium-High (P7-015), 4 Medium (P7-003/004/005/013), 1 Low-Med (P7-017), 6 Low, 8 Info/none.
- **Top crack: P7-001** — region element read is an untagged read and an **ASan-proven dual-tier UAF**, twice confirmed, missed by the checker, the interpreter, and the debug belt, reachable by a checker-clean program.
- **Then:** P7-007 (symbolic-cap escape + proof-vacuity, served 200 over cap) · P7-012 (parity break, empirical) · P7-015 (mass session expiry, live, unauthenticated) · P7-002 (channel laundering, latent) · P7-013 (fuel reservation) · the flow family.
- **Calibration: PASS, fully green** — every pass-6 planted probe held; the one wave-1 unexecuted sub-probe (3c) was executed by C2.
- **Structural caveat:** three of four Highs are two-lineage; P7-002 is the sole single-lineage High and is latent. The mass-expiry crack is D2-only and needs its design-note second opinion.
- **Nothing in the `belay` repo was touched.** This file stages under `Projects/.redteam/pass7/`; the lead copies it into `belay/.redteam/pass7/` when the source tree is free (§8, `.redteam/` never staged with code).

---

## 8. Fix batches (P7-B1..B4b) — outcomes

This section is the **post-fix state**. §1–§7 above are the Phase-A snapshot and are **not** rewritten; where the two differ, this section governs. "CLOSED" here means **the repair landed at the named commit and its own regression pins it** — it does **not** yet mean independently verified. The re-audit (§8.4) is the only step that can overturn a closure, and it has not run at the time of writing.

**Verification status of the SHAs.** The five commits below are recorded **as reported by the fix lineage**. No `belay` tree was read, checked out, or diffed in this session — there is no local clone in the workspace — so the SHAs are transcribed, not re-verified, and the mechanism lines are the batch summaries, not a re-read of the diff. Nothing in the `belay` repo was touched by the closeout.

| Batch | Commit | Rows closed | Repair (as landed) |
|---|---|---|---|
| **P7-B1** | `a6050b7` | P7-001, P7-002, P7-003, P7-004, P7-005 | (a) region element read **tagged** in the checker and **copied out / liveness-checked** in the C tier; (b) `send` added as a region sink; (c) the **flow-family join** made alias- and arm-aware |
| **P7-B2** | `1b4aa2e` | P7-007 | **symbolic-cap resolution** against the concrete supplied `Int`s, plus the **honest route-contract surface** (the vacuous prover claim corrected) |
| **P7-B3** | `e2c65e4` | P7-012, P7-013 | **trip arithmetic mirrors C** (fail-closed span); **fuel prose stated honestly** |
| **P7-B4a** | `ade8b26` | P7-015 | **harness-owned expiry clock**; D-T-c restored |
| **P7-B4b** | `3db095d` | P7-017, P7-016 | **consent channel** unified; **time tier stated** in the banner |

**11 rows across 5 commits.** Every one of the register's **CONFIRMED** rows is in this table — the confirmed set was exactly P7-001/002/003/004/005/007/012/013/015/016/017 (§2), and all eleven now carry a fix commit.

### 8.1 Per-batch notes

- **P7-B1 (`a6050b7`) — memory.** **P7-001** closes on **both** halves: the checker now tags `first`/`get`/`at`/index on a region container so escape and dead-read are `E_REGION_ESCAPE`/`E_REGION_DEAD`, and the C tier no longer returns raw `items[idx]` after `bel_arena_free` — element-read liveness moved out of `#ifdef BEL_REGION_DEBUG`. The §6 acceptance was "**both** ASan harnesses green"; that is the criterion the re-audit must re-run, because this was the pass's only sanitizer-confirmed memory-safety failure and a half-fix would leave the A2 read site open. **P7-002** closes the channel laundering at the check level (`send` is a region sink); the runtime copy stays as a belt, deliberately *not* the enforcement — so the row's "latent, not demonstrated" grade never had to change. **P7-003/004/005** close as **one** repair, three fixtures: the flow-family join landed as code, i.e. **D-5 was decided toward enforce**, not "document the belt." The runtime registry belt remains as the second line, as the register required. This batch also **discharges P7-022 by fold** — its only owed repair was the P7-001 C liveness move, so the debug-only asymmetry closes with B1 even though it was never a batch line item.
- **P7-B2 (`1b4aa2e`) — transport.** **P7-007** closes the one High that was *served over the socket*: `enforceRouteBounds` resolves symbolic caps at request time instead of `continue`-ing past them, and the "the prover proves it" sentence is gone — the **honest route-contract surface** is half the fix, because the register's decisive element (B2's proof-vacuity) was that the stated mitigation did not exist. Regressions to re-run: `/sym?limit=3&n=999999` → `400`, `run --route … n=999999` → exit 4, and the literal cap still fail-closed. **Residue, stated rather than assumed:** R-6 (compound `requires at_most(10, n) && n > 0` and named-argument citations) was gated on this same code path and the register **cannot** infer from the commit summary that the compound spelling is covered. It is carried to §8.3.
- **P7-B3 (`e2c65e4`) — iteration.** **P7-012** closes: `evalFor` now mirrors the C span arithmetic, so `-2^62..2^62 at_most(2)` refuses in **both** tiers rather than running ~25 000 trips to `E_FUEL` while C fails closed. Closure is semantic parity, which is what the row asked for; **D-3** (extracting one shared helper so the arithmetic cannot drift again) is residue, not a blocker. **P7-013** closes on the **prose branch** of D-2 — the fuel comments and `docs/GRAMMAR.md` IT-2 now state loop-step ticks only, body fuel from the global budget, and the possibility of `E_FUEL` after a partial effect. That is a legitimate closure because the register's defect was *prose-vs-behavior*, not a missing bound. **Latch, carried:** §1a's escalation condition — a **served** route turning the partial effect into committed partial state — was not exercised by this batch. If the re-audit finds one, P7-013 reopens at **High**, and the prose fix becomes insufficient on its own.
- **P7-B4a (`ade8b26`) — design, D-1.** **P7-015** closes: expiry is evaluated on a **harness-owned** timeline rather than the program-observable `clockAt`, so program-initiated `clock.now` no longer advances the TTL offset. **D-T-c is restored** — the time-arc trust cell the crack had broken. This is the register's highest-priority design item and its headline *remote* finding, so the re-audit must run it **both ways**: short TTL + public clock-spin leaves the cookie alive (**the fix**), *and* a short TTL with no spin still expires (**the control** — a clock change that simply stopped expiry would pass the first test and be worse than the crack). With the vector closed, **R-8** (ticks-vs-TTL blast-radius sizing) is moot as severity sizing and survives only as documentation of how bad it had been.
- **P7-B4b (`3db095d`) — design, D-4.** **P7-017** closes the channel split: the tier-override WARNING and the banner share a stream, so a stdout-only capture can no longer hide the one line that says the declared tier was contradicted; **D-4** decided. **P7-016** closes with the `Time` case in `capabilityPlain` and the `time:` banner line from `TimeSource()` — the tier the banner omits is now stated. Both are Low/Low-Med **consent-completeness** rows, not authority bugs; their value is that an operator reading the banner can no longer be misled about what they are running.

### 8.2 Remaining rows (not closed by a fix commit) — disposition of each

| ID | Verdict | Sev. | Disposition |
|---|---|---|---|
| **P7-006** | PARTIAL | Low | **OPEN — deferred (R-3).** Runtime quota belt still holds (`E_REGION_QUOTA`, exit 4); the optional static fold of constant `let` sizes and negative-literal rejection was **not** taken. No memory-safety consequence, so deferral is a cost choice, not a risk. |
| **P7-008** | ACCEPTED-DESIGN | Low | **DECIDED — accepted-design, no code owed.** The measured ~34× per-request amplification (86,666 keys / 1,039,993 B / +34.8 MB) stands recorded as an **accepted spatial bound**; no `serveMaxJSONObject` added. R-1 resolved to ACCEPT, so no repair is outstanding. |
| **P7-009** | ACCEPTED-DESIGN | Low | **DECIDED — accepted-design, no code owed.** `Location` still emits `%0d%0a` verbatim, but taint symmetry keeps it **unreachable from attacker data**; the cheap `validLocation` hardening was not taken. Residual is a program *author* hardcoding a payload for a percent-decoding proxy — a hardening option, not owed work. |
| **P7-014** | DEFENSE-HELD | Info | **HELD — unchanged.** Interpreter aggregate semantics closed by C2. R-5 residue (C-tier `avg`/`min`/`max` negative + overflow parity, `_for` one-shot visibility) remains regression debt, not a finding. |
| **P7-018** | UNDECIDED | Low | **STILL UNDECIDED.** Neither R-4 probe was run: (a) non-login `public_write` without `at_most` — refused or green? (b) can `check` exit 0 coexist with a proof-gate UNKNOWN? The claim-narrowing wording owes with the answer. This is the **only** Low row whose *status* is still unknown rather than decided. |
| **P7-023** | DECLINED | — | **DECLINED — no action.** `BELAY_TELEMETRY_PATH` is caller-environment-owned (no program/flag/declaration surface, `0600` under `0700`, no `net`). |
| **P7-024** | KNOWN/ACCEPTED | Low | **CARRIED (R-13).** The private `POST` + malformed body, no cookie → 400 or 401 cell is still owed to the pre-auth test. Pre-existing pass-6 cell; not new transport surface. |

**Five further rows need no disposition change and were never batch items:** **P7-010**, **P7-011**, **P7-019**, **P7-020**, **P7-021** — all DEFENSE-HELD by construction (reason-log held, `Reply` vocabulary closed, time tier logical, zero egress, clone completeness). They stay held; the fix pass neither touched nor threatened them.

**Row reconciliation (so no row is silently dropped).** 24 total = **11 closed by the five commits** + **1 closed by fold (P7-022)** + **3 decided with no code owed** (P7-008, P7-009 accepted-design; P7-023 declined) + **6 defense-held** (P7-010, P7-011, P7-014, P7-019, P7-020, P7-021) + **3 still owed** (P7-006 deferred, P7-018 undecided, P7-024 carried). 11 + 1 + 3 + 6 + 3 = 24. ✓

### 8.3 Final counts (post-fix)

| State | Count | Rows |
|---|---|---|
| **CLOSED — fixed + regression-pinned** | **11** | P7-001, 002, 003, 004, 005, 007, 012, 013, 015, 016, 017 |
| **CLOSED — discharged by fold** | **1** | P7-022 |
| **DECIDED — no code owed** | **3** | P7-008, 009 (accepted-design), 023 (declined) |
| **OPEN — defense-held** | **6** | P7-010, 011, 014, 019, 020, 021 |
| **OPEN — still owed** | **3** | P7-006 (R-3, deferred), P7-018 (R-4, UNDECIDED), P7-024 (R-13, carried) |
| **Total** | **24** | |

**Not closed, by verdict (12):** PARTIAL 1 · ACCEPTED-DESIGN 2 · DEFENSE-HELD 6 · UNDECIDED 1 · DECLINED 1 · KNOWN/ACCEPTED 1. **Zero CONFIRMED rows remain open.**

**Not closed, by severity (12):** High **0** · Medium-High **0** · Medium **0** · Low-Med **0** · Low **5** (P7-006, 008, 009, 018, 024) · Info/none **7** (P7-010, 011, 014, 019, 020, 021, 023).

**Closed by severity (12):** High **4/4** · Medium-High **1/1** · Medium **4/4** · Low-Med **1/1** · Low **1/6** (P7-016; P7-017 is the Low-Med) · Info **1/8** (P7-022). **Every crack above Low is closed; the highest open grade in the register is Low.**

### 8.4 Phase-B tail and the re-audit — the closeout's last two steps

**Step 1 — P7-B5: the remaining UNDECIDED / carry rows.** Small and mechanical, but *not* skippable, because one of them can change a verdict rather than confirm one.

- **R-4 / P7-018 first**, since it is the only row whose **status** is undecided. Probe (a) decides doc-defect vs. gate-crack; probe (b) decides whether exit 0 can coexist with a proof-gate UNKNOWN. If (a) comes back **green**, P7-018 promotes from Low to a real gate crack and a new row is warranted; if **refused-without-documented-exemption**, it is a doc defect and the fix is the narrowed claim wording ("parse/check/run as written"), not code.
- **R-3 / P7-006** — the optional quota fold. Low, no memory-safety consequence; take it or record the runtime belt as enforcement for symbolic sizes.
- **R-6 — compound / named-argument `at_most` shapes.** The one **B2 residue that can reopen a High**. Same fixture family as the closed P7-007, different spelling; if `check` emits no VC and the runtime skip is reachable from a compound contract, it is P7-007 again under another name.
- **R-5 / P7-014** and **R-7 (W2-R10)** — C-tier aggregate parity and cross-gym / stale-`ArenaValue` registry. Regression debt and the last open evidence debt respectively; neither is expected to produce a row, which is exactly why they should be run as controls rather than assumed.
- **P7-024 / R-13** — fold the pre-auth cell into the existing uniform-response test; **P7-008 / P7-009** stay accepted-design unless R-1 or the threat model changes; **P7-023** stays declined.

**Step 2 — the re-audit (last, and the only falsifier).** Everything in §8.1 is a fix-lineage claim. The re-audit is an **independent** slot re-running the register's own reproductions at the batch tip and **trying to reopen**, with one **negative control per batch** so a fix cannot pass by breaking its neighbour:

1. **B1** — both ASan harnesses (A1 emitted-C, A2 standalone runtime) green at both read sites; the `hole_element_*` checker fixtures fail closed; `s7_chan.belay` → `E_REGION_ESCAPE`; `flow_alias_dead`/`flow_join3`/`flow_free_arm3` fail at **check**. *Control:* `control_copy_out_then_free_ok` must still be `ok` — the tag must not criminalise legitimate copy-out.
2. **B2** — `/sym?limit=3&n=999999` → `400`; `run --route … n=999999` → exit 4; `/lit?limit=11` → `400` unchanged; `belay proof` no longer implies coverage of an unproven cap. *Control:* an in-bounds symbolic request still succeeds.
3. **B3** — `-2^62..2^62 at_most(2)` refuses in **both** tiers; a normal range and `at_most(3)` unaffected; the IT-2 prose matches an observed mid-effect `E_FUEL`. *Control:* the escalation latch — no served route commits a partial effect.
4. **B4a** — short TTL + public clock-spin → cookie alive (the fix); short TTL with **no** spin → expiry still fires (the control). **Both** required; the second is what stops a "fix" that merely desensitises the clock.
5. **B4b** — the `time:` line is present and the override WARNING lands on the same captured stream; `escapeBanner` still escapes a hostile route name and `fs_root`. *Control:* the banner is not duplicated into program `print` output.

The re-audit's output is a **closeout addendum**: for each row, *confirmed-closed* or *reopened with the failing transcript*. Until it is filed, "CLOSED" in this section means **"the fix landed and its own regression is green"** — the strongest claim the fix lineage can make about itself, and the same standard §7 held the free tier to. **Nothing in the `belay` repo was touched to produce this section.**

---

*Provenance: consolidation only; no `belay` source touched. All probe artifacts remain under the slots' `/tmp/**` scratch trees. §8 records fix-batch outcomes as reported by the fix lineage — commit SHAs `a6050b7`, `1b4aa2e`, `e2c65e4`, `ade8b26`, `3db095d` — and does not re-verify them; the re-audit (§8.4) is the independent check. Written as `agent:implementation-specialist` (lead consolidation + closeout).*
