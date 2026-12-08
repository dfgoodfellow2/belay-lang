# Pass 7 — Wave 1 register (interim, lead consolidation)

**Consolidator:** `agent:implementation-specialist` (lead dedup, not a Phase-A slot)
**Pass:** 7 · **Wave:** 1 (A1 / B1 / C1) · **Register state:** interim — wave 2 and wave 3 unlanded
**Pin (all three slots):** `0ebb616075cfbbc0b5087cd6907d300cc7c1aba5` — "memory arc milestone 4: region-typed containers"
**Repo state:** `belay` tree **untouched** — this file is the only artifact written, staged under `Projects/.redteam/pass7/` per §8. No source edits, no commits, no pushes. Nothing in the `belay` repo was modified to produce this register.
**Scope:** dedup of the three wave-1 findings files only. It does **not** re-open the closed pass-6 register; that is used as calibration and shape.

> **Read the independence caveat first.** Wave 1 ran **one attacker per lane** (A1 memory, B1 transport, C1 iteration). Pass 6 ran two lineages per lane. Therefore **every CONFIRMED row below is single-lineage**; no row yet has the two-model corroboration that pass 6 required for its Highs. That is the structural gap wave 2 must close (see §6), not a defect in these findings.

---

## Slot / model manifest

| Slot | File | Model id (verbatim where given) | Lane | Binary / provenance note |
|---|---|---|---|---|
| A1 | `findings-security-seaglass-pass7.md` | `seaglass-alpha-free` | A — memory (regions + capability sinks) | `/tmp/opencode/belay`, **rebuilt clean at the pin after a stray `BELAY_C_DUMP`/`BELAY_CC_EXTRA` debug hook in `backend/cc.go` was reverted** (`git checkout`; `git status` clean apart from `.redteam/`). ASan build captured off-repo via a throwaway test, deleted immediately. |
| B1 | `findings-security-beam-pass7.md` | `opencode-go/beam-free` | B — transport surface | `/tmp/opencode/belay`; read-only audit. |
| C1 | `findings-security-iceman-contributor-pass7.md` | `opencode-go/iceman-contributor-free` | C — iteration surface | In-repo Go tests + code read. **No probe-binary SHA recorded; CLI statement-form `for` hit `E_PARSE`**, so C1 has no interp-vs-compiled transcript (see P7-012 caveat). |

**Provenance gaps to record, not to over-read:**
- **No wave-1 slot recorded a probe-build SHA-256.** A1 and B1 name the same binary path and both rebuilt/used it at the pin; C1 records neither pin-hash nor binary hash. This mirrors the pass-6 C1/A2 gap — a manifest consistency gap, **not** a finding. Wave 2 must capture pin + `sha256sum` per slot.
- **`beam-free` (B1) is the same model id as pass-6 slot C2.** They share no finding here, but a future pass must not count B1 plus any later `beam-free` slot as two independent lineages.
- A1's `backend/cc.go` debug-hook incident was **fully reverted before the reported runs** and the ASan evidence is against a clean `0ebb616` build. Recorded because it touches the memory lane directly; no tracked-file modification survives.

---

## 1. Dedup + corroboration table

Unified ids `P7-0NN`. **`Slots` is the corroboration column; all wave-1 rows are single-slot (see caveat).** A `(runtime-held)` tag means the checker misses the case but the runtime registry belt fires loudly (`E_REGION_DEAD`/`E_REGION_QUOTA`, exit 4) — i.e. **defense-in-depth, not a live memory-safety failure** for that row. Severity is the graded severity; undecided rows state severity-if-confirmed.

| ID | Lane | Hypothesis (unified) | Verdict | Severity | Corroborating slots | Smallest repair |
|---|---|---|---|---|---|---|
| **P7-001** | A | **Region element read is an untagged read and a dual-tier UAF.** `xs.first()`/`xs.get(i)` on a region container returns a value that has lost its region tag: the checker passes return / pass-to-fn / read-after-`free_region()` (`ok:true`, exit 0); the interpreter prints the freed element (exit 0, no `E_REGION_DEAD`); the C tier's `bel_list_first`/`bel_list_get` return raw `v.items[idx]` with **no copy-out** (`runtime.c:2413`, `:2442`) after `bel_arena_free` does a real `free(a->base)` (`:279`). ASan: **`heap-use-after-free` READ in `bel_display`**, freed by `bel_arena_free`. The `BEL_REGION_DEBUG` belt **also misses it** (liveness is only consulted on alloc/copy/free, never on list reads). | **CONFIRMED** | **High** | **A1** (P7A1-H-A1; ASan + both tiers) | (1) Tag `first`/`get`/`at`/index on a region container as `RegionValue{ID}` in `check/region.go` so escape and dead-read are `E_REGION_ESCAPE`/`E_REGION_DEAD`. (2) In C, copy the element out of region memory **or** carry the container's region header and check liveness inside `bel_list_first`/`bel_list_get`. (3) Move element-read liveness out of `#ifdef BEL_REGION_DEBUG`. |
| **P7-002** | A | **`channels.send` of a region-owned value is not a region sink.** `checkChanMethod` has no `send` sink, so the send is `ok:true`; at runtime `evalSym` → `unwrapRegion` (`interp/interp.go:983`) runs `regionLive` **while the region is still live** and returns the bare inner value, so `cloneValue` stores a plain copy (`gym.go:1212`). The region tag never reaches the channel: send → free → recv → print is silent, exit 0, **no `E_REGION_DEAD`**. | **CONFIRMED** (High **at the check level**; runtime memory-safe by copy at send) | **High** | **A1** (P7A1-S7-CHAN) | Add a region sink to `checkChanMethod` for `send` (mirror the `print`/constructor field sink): a `RegionValue` argument → `E_REGION_ESCAPE` unless copied out first. Keep the runtime copy as defense-in-depth, **not** the enforcement. |
| **P7-003** | A | **Alias free is not propagated to the original handle at check.** `a2 = a; a2.free_region(); let y = x + 1` → check `ok:true`; runtime `E_REGION_DEAD` (region #1, "freed at 5:3"). | **CONFIRMED** (check miss; runtime-held) | Medium | **A1** (`flow_alias_dead`) | Make the region environment **alias-aware**: `a2 = a` unifies ids so `a2.free_region()` marks `a` dead. |
| **P7-004** | A | **`when`-expression join drops the region tag at check.** `x = when c { a.copy } else { b.copy }; b.free_region(); print x` → check `ok:true`; runtime catches region #2 as dead. | **CONFIRMED** (check miss; runtime-held) | Medium | **A1** (`flow_join3`) | Make the join **flow-sensitive**: post-join region tag is the union of branch tags; a region may be dead after the join if **any** arm freed it. |
| **P7-005** | A | **Free via alias in one `when` arm is not propagated to the join.** Free `a2` in the else arm, then `let y = x + 1` → check `ok:true`; runtime `E_REGION_DEAD` (region #1, "freed at 9:5"). | **CONFIRMED** (check miss; runtime-held) | Medium | **A1** (`flow_free_arm3`) | Same family repair as P7-003/P7-004 (alias-aware + maybe-dead join). One batch, three regression fixtures. |
| **P7-006** | A | **Quota check is partial: misses negative, zero, and symbolic sizes.** `alloc(Int.max)` and literal over-alloc (`sz == remaining+1`) are caught statically; `alloc(-1)`, `alloc(0)`, and `let n = 5; a.alloc(n)` under-narrow quota are **not** caught at check — the runtime quota check catches them loudly (`E_REGION_QUOTA`, exit 4). | **PARTIAL** (check miss; runtime-held) | Low | **A1** (`quota_batch`) | Optionally fold constant `let`-bound sizes and reject negative literals statically; document the runtime belt as the enforcement for symbolic sizes. No memory-safety consequence. |
| **P7-007** | B | **Symbolic-cap skip in `enforceRouteBounds` is an escape.** A route declaring `requires at_most(limit, n)` where the cap is **not** an `ArgLiteral` hits `continue` (`interp/route.go:281-332`) — the runtime guard is skipped entirely and the checker/prover is assumed to have discharged it. `limit=1,n=2` → `7` (success) instead of bound-exceeded; same shape `limit=10,n=11` succeeds. **Over the socket** `POST /claims?limit=1&n=2` → **HTTP 200 body `7`**. Control: literal `at_most(10, n)` with `n=11` → client-fault `E_RUNTIME` bound exceeded (fail-closed). | **CONFIRMED** | **High** | **B1** (P7-B-001) | Extend `enforceRouteBounds` to symbolic caps where **both** operands name bound `Int` parameters, evaluated against the concrete supplied values; **or** narrow the contract to checker/prover-only **and** emit a loud runtime refusal when the cap is unproven. Add a regression fixture mirroring `t1_body_run_ok.belay` with a symbolic cap. |
| **P7-008** | B | **Object member count is unbounded** — `jsonbody.go` caps array elements, nesting depth, and 1 MiB bytes, but not object members. A ~488 KB / ~30 000-key object decoded allocation-wise and was then refused `400 BadRequest.json` (unknown key). **No panic/OOM observed**; the 1 MiB byte cap bounded this case. The true worst-case key count under 1 MiB and decode/binder latency were **not measured** (generator terminated). Secondary: unknown-key scan may be O(keys × declared-fields). | **UNDECIDED** (candidate) | Medium if confirmed | **B1** (P7-B-002) | If promoted: explicit object-member cap symmetric with `serveMaxJSONArray`, and an O(keys) unknown-key scan (declared-name set). Requires the missing measurement to size the cap. |
| **P7-009** | B | **Percent-encoded CRLF in a `Location` value.** `validLocation` (`serve.go:984-994`) is byte-level: `%0d%0a` (or a Unicode line separator) may pass and split a header in a downstream proxy. | **UNDECIDED** (not probed) | Medium if confirmed | **B1** (P7-B-UND-01) | Percent-decode before validation, then reject CR/LF/control bytes **and** U+2028/U+2029. Add a `Reply.created(v, "/x%0d%0aY")` golden test. |
| **P7-010** | B | **Conflict/unprocessable reason log injection.** `mapReplyEnum` builds `LogReason` via `Render(enumPayloadAt(...))` (`route.go:686-698`); `serve.go:924-926` logs it with `fmt.Fprintf`. An attacker string in `Reply.conflict(...)` may contain newlines/control bytes and forge a log line; reason-specific timing/body-size may also distinguish reasons. | **UNDECIDED** (not probed) | Low–Med if confirmed | **B1** (P7-B-UND-02) | Sanitize/escape `LogReason` (control + `\n`/`\r`/ESC) before logging, as `belayerr` diagnostics already do; or log structured fields. Assert no reason text in the network body. |
| **P7-011** | B | **Full `Reply` wire parity not exercised.** `created`/`no_content`/`conflict`/`unprocessable`/`err`, plus the invalid-Location 500 path, were not driven through `serve`; status/body/header parity and "reason never in body" are unverified end-to-end. | **UNDECIDED** (coverage) | Info until proven | **B1** (P7-B-UND-03) | Drive each case over the socket; assert status, body, headers, and absence of reason text; golden-test the invalid-Location 500. |
| **P7-012** | C | **Interpreter/C counted-loop trip parity break.** `evalFor` computes `trips := hi - lo` in signed `int64` with a `< 0` clamp; for `lo = MinInt64, hi = MaxInt64` the mathematical span `2^64-1` wraps to `-1` → `trips = 0`, so the loop is **skipped** and the `trips > bound` guard cannot fire. `bel_rt_loop_trips` uses an **unsigned** span, clamps to `INT64_MAX`, and **fails closed** (`LoopError.bound_exceeded`). Same source program ⇒ skip in interpreter, refusal in compiled C. | **CONFIRMED** (code-level; **no captured interp-vs-compiled transcript** — C1's CLI hit `E_PARSE` on statement-form `for`) | **High** | **C1** (F-C1) | Mirror the C span math in `evalFor`: `hi <= lo ⇒ 0`, else `span = uint64(hi)-uint64(lo)`, clamp to `INT64_MAX`, then `trips > bound ⇒ BoundExceeded`. Regression: `MinInt64..MaxInt64` with `at_most(3)` in both tiers. |
| **P7-013** | C | **Fuel "reservation" is narrower than the prose claims.** "Reserve the declared `N` ticks **before** the first body step… never halfway through a partial effect": both tiers pre-check only the header-tick budget (`steps + bound > fuel`); body statements and effects charge the global budget and can exhaust it **mid-loop** (`E_FUEL`). Code-consistent with the comments' *intent*, but the quoted phrase is misread as "no fuel failure inside any loop body". | **CONFIRMED** (claim/doc mismatch; **not** memory-safety) | Medium | **C1** (F-C2) | Sharpen `interp/interp.go` + `runtime.c` comments and `docs/GRAMMAR.md` IT-2: reservation covers the declared at-most **loop-step** ticks; body fuel is charged from the remaining/global budget. Or (harder) reserve a stated body-cost upper bound. |
| **P7-014** | C | **Aggregate fold / pushdown parity untested.** Code is an in-memory fold over `RowsFor` (same set as `rows()` by construction), `sum` wraps like `List.sum` (uint64 accumulation), `avg` truncates toward zero; empty → `0` for sum, `result.err(empty)` for avg/min/max. The SQLite/pushdown path and negative/overflow semantics were **not** audited end-to-end or reproduced at runtime. | **UNDECIDED** (code-consistent; no runtime repro) | Medium if confirmed | **C1** (C-AGG-1) | Tests: (a) `avg` of negatives / truncation sign, (b) `sum` overflow/wrapping documented vs actual, (c) SQLite/pushdown parity, (d) `_for` one-shot path re-applies visibility. |

**Dedup notes.**
- No duplicates across slots — wave 1 gave one attacker per lane, so `P7-001…P7-014` are fourteen distinct hypotheses. The three flow holes (P7-003/004/005) are kept as **separate rows** because each has its own fixture/regression, but they share one repair and should land as **one** batch item (flow-sensitive + alias-aware region environment).
- P7-002 is graded **High at the check level** and is **not** overstated as a live UAF: the runtime copy at send happens while the region is live, so this particular path is memory-safe. The defect is the absent checker sink and the silent ownership escape — a latent UAF surface, not a demonstrated one.
- P7-012 is graded High on code certainty, but the **evidence is code-read only**; C1 explicitly records no compiled-vs-interp transcript. Wave 2 owes that transcript before the grade is treated as empirical (not a downgrade — a debt).

---

## 2. Severity counts + ranked CRACK list

| Severity | Count | Rows |
|---|---|---|
| **High** | 4 | P7-001, P7-002, P7-007, P7-012 |
| **Medium** | 4 | P7-003, P7-004, P7-005, P7-013 |
| **Low (partial)** | 1 | P7-006 |
| Medium if confirmed | 3 | P7-008, P7-009, P7-014 |
| Low–Med if confirmed | 1 | P7-010 |
| Info (coverage) | 1 | P7-011 |

**Verdict counts (14 unique findings): CONFIRMED 8 · PARTIAL 1 · UNDECIDED 5.**
Confirmed split: **4 High · 4 Medium** (P7-006 is the only non-High/Medium CONFIRMED and is a check-coverage partial).

### CRACK list (ranked)

1. **P7-001 (High, A) — region element read is a dual-tier UAF, ASan-proven.** Top of the register because it is the one row with a **sanitizer-confirmed memory-safety failure on both tiers**, and the debug belt (`BEL_REGION_DEBUG`) does **not** catch it either. A checker-clean program (`ok:true`) reads freed heap. The claim it breaks is the memory arc's central one — *a region value cannot be read after `free_region()`*. **Why not Critical:** exploitation needs a program that frees a region then reads an element out of it (program-authored misuse within the gym); there is no demonstrated remote path unless a served route does exactly that. That is the same "High, contingent" shape as pass-6's trust family — high at the boundary, not a remote drive-by. **Single lineage; wave 2 must reproduce.**
2. **P7-007 (High, B) — symbolic-cap escape is served over the socket.** Reproduced twice (`belay run` and `serve`) with a fail-closed literal-cap control. The declared cost bound is silently unenforced whenever the cap is non-literal — a *stated* contract ("`at_most` bounds the trips") violated on the live request path. Ranked below P7-001 only because it is a bound/availability contract, not memory corruption. **Single lineage.**
3. **P7-002 (High-at-check, A) — channel send launders ownership.** A region-owned value crosses a channel with no `E_REGION_ESCAPE`; today the runtime copy masks it, so this is a **latent** UAF surface (the same class as P7-001 would become if any future send-path stops copying while live). Ranked third because the runtime currently holds; it is High for the *guarantee*, not for a live crash.
4. **P7-012 (High, C) — interpreter/C trip-count parity break.** An enormous/overflowing declared range is treated as **0 trips** by the interpreter and **fail-closed** by the compiled tier. High on code certainty; **evidence is code-read with no transcript** (CLI `for` parse friction), so it carries the largest evidence debt of the four Highs and is the first thing wave 2 must nail to a verbatim two-tier transcript.
5. **P7-003 / P7-004 / P7-005 (Medium, A) — the flow-analysis family.** Three checker misses (alias free, `when`-join tag drop, free-in-one-arm) where the **runtime registry is the only backstop**. Grouped as one crack family with one repair. Medium, not High, precisely because the belt holds loudly (`E_REGION_DEAD`, exit 4).
6. **P7-013 (Medium, C) — reservation prose overclaims.** A documentation/claim mismatch that can surprise an operator into under-provisioning `--fuel`; not an integrity bypass.
7. **Undecided leads, in promotion order:** P7-008 (member-count, needs one measurement), P7-009 (CRLF-in-Location, needs one end-to-end), P7-014 (aggregate parity, needs sign/overflow/pushdown tests), P7-010 (log injection), P7-011 (Reply parity coverage), P7-006 (quota folding, Low).

---

## 3. Calibration result — every pass-6 planted probe that was executed **held**

**The panel is calibrated.** All pass-6 calibration probes (§4.5 of the prep) that wave-1 slots actually ran **held**, so the CONFIRMED rows above are read as *real findings on a working panel*, not probe error — and the DEFENSE-HELD entries in §4 as *real defenses*, not "not looked at".

| Probe (pass-6 §4.5) | Result | Evidence |
|---|---|---|
| **1. Uniform pre-auth response** | **PASS** | B1 `P7-B-CAL-01`: matched route with no cookie, bad cookie, and a body-carrying request all → **identical `401 {"status":401,"error":"AuthError.denied"}`, 42 bytes**. Decode occurs **after** preflight (`serve.go:855-905`). |
| **2. Token cap / rotation** | **PASS** | B1 `P7-B-CAL-02`: `TestServeCookieTokenCapAndEviction` and `TestServeCookieRotationInvalidatesOldToken` pass — oldest evicted at the 10 000 cap; rotation invalidates prior tokens per session id. |
| **3a. Escape checks — region** | **PASS (executed cases)** | A1: comprehension iterable after free → `E_REGION_DEAD`; rebind after free → `E_REGION_DEAD` + `E_REGION_ESCAPE`; record-field sink → `E_REGION_ESCAPE` at field `name`; literal over-alloc + `Int.max` → `E_REGION_QUOTA`; negative/symbolic quotas → `E_REGION_QUOTA` at runtime (exit 4). |
| **3b. Escape checks — loop** | **PASS (repo tests)** | C1 `C-CAL-1`: `E_LOOP_UNBOUNDED` (`TestCountedLoopRequiresBound`) and `E_LOOP_ESCAPE` (`TestCollectionLoopNoEarlyExit`) hold in-repo. |
| **3c. Escape checks — bound-exceeded transcript** | **NOT EXECUTED** | C1 could not capture a fresh `belay run`/compiled `it2_*` baseline: the CLI returned `E_PARSE` ("expected an expression… found 'for'") on statement-form `for` fixtures. **This is a method gap logged as W2-R7, not a defense failure.** |

**One honest sub-result.** The pass-6 probes held *where run*. The only planted sub-probe not reproduced was the **interp-vs-compiled bound-exceeded transcript** (3c), blocked by the same CLI `for`-parse friction that limits P7-012's evidence. A wave-2 slot must produce it through a Go-level harness that uses the package test parse path. Until then, calibration is "PASS with one unexecuted sub-probe", not "fully green".

---

## 4. Defense ledger (what held — recorded so "clean" ≠ "unlooked at")

Slots in parentheses. Every entry is a positive control: the probe was run and the defense fired.

**Transport (B1):**
- **Sealed preflight / uniform pre-auth** — matched route with no cookie / bad cookie / carrying body → identical 42-byte `401 denied`; body read after preflight. **(B1)**
- **Token cap + rotation** — repo tests pass; oldest evicted at 10 000; rotation invalidates prior tokens. **(B1)**
- **413 / 415 mapping** — oversized body → `413 PayloadTooLarge`; explicit non-JSON `Content-Type` → `415 UnsupportedMediaType`; absent `Content-Type` treated as JSON. **(B1)**
- **`nosniff` coverage** — `X-Content-Type-Options: nosniff` present on the 413, 415, and 404 early-return paths and set before any write (`serve.go:844-846`). **(B1)**
- **Duplicate object keys** — refused at top level **and** across nesting (`{"name":"ada","name":"bob"}`, `{"address":{"street":"x","street":"y"}}`) → `400 BadRequest.json`. **(B1)**
- **JSON number forms** — `1e3` and 65-bit `9223372036854775808` → `400`; `+1`/`0x10` malformed → `400`; `ParseInt(...,10,64)` rejects fractional/out-of-range, **no truncation**. **(B1)**

**Memory (A1):**
- **Record-field construction is a region sink** — `MyRow(name: s)` with a region-owned `s` → `E_REGION_ESCAPE`, **field named** in the hint. (The `Row` form in the handoff is a reserved base name: with a declaration it is `E_COLLISION`, without one `E_TYPE` — not a finding.) **(A1)**
- **Comprehension iterable after free** — `[x for x in xs]` after `free_region` → `E_REGION_DEAD` at check; `belay run` agrees (exit 2). **(A1)**
- **Rebind preserves the tag** — `let s2 = s` after free → `E_REGION_DEAD` on the `let` and on the later print, plus `E_REGION_ESCAPE`. **(A1)**
- **Direct alias print caught** — `a2 = a; a2.free_region(); print s` → `E_REGION_ESCAPE` ("escapes in argument 1 to `PrintCapability.print`") — caught by the **escape sink** before the dead-check matters. **(A1)** *(This is why the isolated flow probes P7-003/004/005 use an `Int` read to avoid the print sink masking the dead check.)*
- **Literal over-alloc / max-alloc** — `alloc(5)` with quota 4 and `alloc(Int.max)` → `E_REGION_QUOTA` statically. **(A1)** *(negative/zero/symbolic are the miss → P7-006)*

**Iteration (C1):**
- **Unbounded counted loop** — `E_LOOP_UNBOUNDED` when `at_most` is nil (`TestCountedLoopRequiresBound` passes). **(C1)**
- **Loop escape** — `break`/`continue`/`return`/`goto` in a loop body → `E_LOOP_ESCAPE` (`TestCollectionLoopNoEarlyExit`). **(C1)**

---

## 5. UNDECIDED residue (wave-2 scoped questions)

Each is a **single question with a required DECIDED output**. Do not re-sweep; decide.

- **W2-R1 — Object member count (P7-008).** Generate the maximal distinct-key object that fits under 1 MiB; measure key count, decode time, binder time, peak RSS. Decide whether the 1 MiB byte cap is an adequate bound or an explicit member cap is required; measure whether the unknown-key walk is O(keys) or O(keys × declared-fields).
- **W2-R2 — CRLF in `Location` (P7-009).** Drive `Reply.created(v, "/x%0d%0aY")` (and a U+2028 variant) end-to-end; hexdump the emitted header bytes. Decide whether the byte-level `validLocation` admits a header split.
- **W2-R3 — Reason log injection (P7-010).** Construct a route returning `Reply.conflict(<attacker string with `\n`/ESC>)`; capture the operator log line and the response body; measure whether timing/body-size separates conflict reasons. Decide escape-vs-structured-log.
- **W2-R4 — Full `Reply` wire parity (P7-011).** Drive `created`/`no_content`/`conflict`/`unprocessable`/`err` and the invalid-Location 500 through `serve`; assert status, body, headers, and no reason text.
- **W2-R5 — Quota check gaps (P7-006).** Decide whether to fold constant `let` sizes and statically reject negative literals, or document the runtime belt as the only enforcement; confirm the symbolic path reaches the runtime quota check on **every** alloc form.
- **W2-R6 — Flow / comprehension spec decision (the A1 flow items not finished).** *Should* the checker's region environment be **flow-sensitive at `when` joins** (post-join = "maybe dead" if any arm frees) and **alias-aware** (`a2 = a` unifies ids)? Today it is neither, and the runtime registry is the only backstop (P7-003/004/005). Decide: enforce at check, or document the runtime belt as the contract. The comprehension path held — decide whether to close it as defense.
- **W2-R7 — Interp-vs-compiled loop transcript (P7-012).** Build a Go-level harness that parses the way package tests do; capture verbatim `belay run` vs compiled output for `MinInt64..MaxInt64`, a normal range, and `at_most(3)`. Close C1's CLI `for` `E_PARSE` friction as a harness note.
- **W2-R8 — Aggregate parity (P7-014).** `avg` of negatives/truncation sign, `sum` wrap, empty-set verbs, and the SQLite/pushdown **and** `_for` one-shot paths — decide same-set, same-empty, same-truncation.
- **W2-R9 — Clone completeness (A1 did not enumerate).** `cloneValue` on `RegionValue`, `RegionBufValue`, nested `EnumValue.Payloads`, `AuditEntryValue`; and every retention site (audit, print capture, db write, `scoped_to`, spawn) — does any case retain a pointer instead of copying? Surface-map §1.1 "deep copy"/"retention sites", unattacked in wave 1.
- **W2-R10 — Arena registry liveness / other release read paths.** Can a stale `ArenaValue` be resurrected, an id resolved from a **different gym**, or a channel-cloned `RegionValue` (id kept) report *dead* on a value whose bytes are GC-owned? And beyond element reads (P7-001), does any **release** path touch freed memory without a bound (the liveness branch is debug-only)?
- **W2-R11 — Lane D is dark.** **No wave-1 slot touched the attested/trust surface** — deployment-tier downgrade, re-domained claim, agent-writable key provenance, a world-declared tier contradicted silently, signed `BELAY_GRANTS`, `E_DEPLOYMENT`, TTL/clock. This is the largest coverage gap in wave 1 and the primary reason wave 2 seeds D1 and wave 3 seeds D2.

---

## 6. Wave-2 seeding note

Wave 2 is **A2 (`nemotron-3.5-super-vl-free`, lane A), B2 (`deepseek-v4.1-flash-free`, lane B), D1 (`iceman-free`, lane D)**. Pin stays **`0ebb616`** — no repair has landed, so every fixture is valid unchanged. Seed each slot as follows; the **corroboration duty is first**, extension second.

**All wave-2 slots first:**
1. **Capture pin + `sha256sum` of the probe binary** and put both in the manifest (wave 1 left the hash unrecorded).
2. **Reproduce the lane's wave-1 High before extending.** A2 must reproduce P7-001 (ASan) and P7-002; B2 must reproduce P7-007 over the socket. A matching second lineage is the only thing that upgrades these from single-slot to pass-6-grade corroboration — and a **non-match is itself a finding** to report, not to paper over.
3. **Do not re-sweep §4.** Spot-check one defense per slot (one line each) so "clean" stays distinguishable from "unlooked at"; spend the rest on the residue.

**A2 (lane A, memory) — directed:**
- P7-001 extension: `xs.at(i)` / index / nested region containers; a second ASan build; confirm whether **any** other `bel_*` read consults the region (W2-R10). Reproduce the `BEL_REGION_DEBUG` miss independently.
- P7-003/004/005: probe the runtime belt for a **miss**, not just the check — alias a `RegionValue` through a channel so a read-after-free reports *dead* on GC-owned bytes (the surface-map "double free / use-after-free" cell).
- W2-R9 (clone completeness) and W2-R10 (registry/gym-crossing, release read paths) are yours — they are the two memory-surface cells wave 1 did not open.

**B2 (lane B, transport) — directed:**
- P7-007: reproduce with a **different** route shape and a named-argument/compound cap to map the exact skip boundary; confirm the literal-cap control still fails closed.
- W2-R1/R2/R3/R4: the four wave-1 undecideds, in that order (member count → Location CRLF → reason log → Reply parity). Each is one measurement, one DECIDED output.
- Re-check preflight-before-body on the **new** 413/415 early returns (the pass-6 oracle fix is calibrated on 400s; the new arc adds early returns).

**D1 (lane D, cross-cutting/trust) — directed (dark lane):**
- W2-R11 is the whole brief: attested tier, deployment-tier override/downgrade, signed grants, key-provenance ladder, `E_DEPLOYMENT`, and the TTL/clock fork inherited from pass-6 (`P6-022`/`P6-023`, R4 design-note-first). The "trust-root resolver" family (pass-6 §2.1) is re-asked here at the **deployment tier** and **key provenance** — the prep's explicit re-ask.
- Calibrate against pass-6 Lane D: the `at_most`-shaped login budget (`P6-024`, now fixed `ea8664d`) and the governed-flag conjunction must still hold before hunting new tier bypasses.

**Promotion rule for the next consolidation:** a wave-1 CONFIRMED **High** is promoted only when a second independent lineage reproduces it; a wave-1 **UNDECIDED** is promoted only with a measurement or an end-to-end transcript. **`beam-free` remains the same model id as pass-6 C2** — do not count it as an independent lineage against any earlier `beam-free` slot.

---

## 7. Crack map — what wave 1 covered, what is still dark

- **A (memory):** yielded the register's **top row** (P7-001, ASan dual-tier UAF) plus a second High (P7-002, check-level) and the whole Medium flow family (P7-003/004/005) — the highest-yield lane. Defenses strong where tested (record sink, comprehension, rebind); the misses cluster exactly where the surface map predicted: **element reads, channel sends, and flow joins/aliases**.
- **B (transport):** one clean **High** (P7-007) proven over the socket, and **five** undecideds that are all one measurement away from a verdict — the transport arc is *shallow but wide*; wave 1 spent its budget on the one crack and left the rest scoped. The pass-6 calibration probes held (uniform pre-auth, token cap, 413/415, nosniff).
- **C (iteration):** one **High** on **code certainty only** (P7-012) and one Medium doc/claim (P7-013); the evidence debt is the story — the CLI `for` parse friction blocked every runtime transcript, so C is the lane most in need of a harness. Aggregates are code-consistent but unreproduced (P7-014).
- **D (cross-cutting/trust):** **dark — no wave-1 slot.** Tier/grants/key-provenance/TTL entirely unsampled. Wave 2's D1 and wave 3's D2 are the only coverage.

---

## Bottom line (wave 1)

- **14 graded rows from 3 findings files: 8 CONFIRMED (4 High, 4 Medium), 1 PARTIAL Low, 5 UNDECIDED.**
- **Top crack: P7-001** — region element read is an untagged read and an **ASan-proven dual-tier UAF** (release **and** `BEL_REGION_DEBUG`), reachable by a checker-clean program.
- **Then:** P7-007 (symbolic-cap escape, served 200 over cap) · P7-002 (channel send launders ownership; runtime safe today) · P7-012 (interp/C trip parity break; **transcript owed**) · the Medium flow family · P7-013.
- **Calibration: PASS** with one unexecuted sub-probe (interp-vs-compiled bound-exceeded transcript; blocked by C1's CLI `for` friction → W2-R7). Every pass-6 planted probe that was run held.
- **The structural caveat:** wave 1 is **single-lineage per lane**. Every High needs a wave-2 second attacker before it is pass-6-grade corroborated.
- **Nothing in the `belay` repo was touched.** This file stages under `Projects/.redteam/pass7/`; the lead copies it into `belay/.redteam/pass7/` when the source tree is free (§8, `.redteam/` never staged with code).

*Provenance: consolidation only; no `belay` source touched. Written as `agent:implementation-specialist` (lead consolidation).*
