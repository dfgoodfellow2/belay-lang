# C1 Audit — trusted computing base, identity, scheduler, runloop & foreign surfaces

**Status:** FINAL (C1-4), extended through C3-5. Supersedes the C1-3c draft and
the C2-4 addendum. Line references were refreshed against the final C-1 arc tree
(`runtime.c` 4155 lines, `scheduler.c` then 810, `runloop.go` 487); the C-3
extension updates the TCB table and adds the landed vendored TCB (§10) and the
serve surfaces (§14). The document carries the CS-1 scheduler surface (§8), the
CS-2 runloop surface (§9), graded residual risk (§11), the §4 erratum (§12), the
audit statement (§13), and the C-3 serve audit (§14).
**Author:** implementation-specialist (agent), under decision α.
**Scope:** belay_rt's C-1 identity surface, the CS-1 scheduler, the CS-2 runloop
lowering, and the foreign harness surface, plus the compiler path that emits and
links them.

> Decision α: **the audit is a deliverable, not a by-product.** This file is that
> deliverable. Every claim below is anchored to `file:line` or to a command whose
> result is stated. The audit tests the TCB *as compiled*, not the language as
> intended.

---

## 1. The trusted computing base (TCB)

The TCB claim for C-1 is deliberately narrow. A program may misbehave; the
runtime must still hold these invariants, because application code cannot name
or construct the underlying objects.

| Component | Files | Why it is in the TCB |
|---|---|---|
| Runtime core | `backend/runtime/belay_rt.h`, `backend/runtime/runtime.c` | Owns the identity table, the monotonic handle allocator, the readers, the latch, and the value/arena primitives the readers return. |
| Scheduler core (CS-1) | `backend/runtime/scheduler.c` (810 lines) | Owns the task table, spawn attribution, bounded settle, fuel bracketing, and the inbox. Application code names tasks only by index. See §8. |
| Runloop layer (CS-2) | `backend/runloop.go` (checker + emitter), `backend/runtime/scheduler.c` loop layer (`fold_result` → `bel_rt_loop_run`) | The loop's totality and payload binding are compiler decisions; the runtime executes an already-checked plan. See §9. |
| Foreign harness | `backend/runtime/foreign.c` | Owns request framing, the pin-before-exec check, caps, timeout/kill, scratch teardown, and the Landlock self-reexec shim. |
| Compiler seam | `backend/cc.go` (`Build`, `-std=c11 -O2`; TU list `main.c`, `runtime.c`, `foreign.c`, `scheduler.c`, `serve.c`, `session.c`, `vendor/monocypher.c`, `vendor/picohttpparser.c`, `-I vendor`) | Decides what exact C is compiled and linked. A sanitizer-only build that differed here would audit a different artifact. |
| Emitter (identity/foreign/loop lowering) | `backend/emit.go`, `backend/foreign.go`, `backend/runloop.go` | Decides which runtime symbols a program can reach. Application code has no mint constructor; the emitter's symbol set is the language-level proof. |
| **Memory lifetime (C-2)** | `backend/rc.go` (analyzer, freshness fixpoint, reuse adjacency), `backend/emit.go` (dup/drop/reuse sites), `backend/runtime/runtime.c` (four primitives, `bel_agg_alloc` stash, pool dispatch) | The lifetime **decisions** are compiler decisions; the runtime keeps only local count operations and the region-tag dispatch. No collector, root scanner, write barrier, heap policy, or global free list enters `belay_rt`. See §7. |
| **Serve perimeter (C-3)** | `backend/runtime/serve.c` (2,185 lines) | Owns the loopback socket loop, the bounded picohttpparser call, request framing limits, the route dispatch, the response renderer, and the replay driver. See §14. |
| **Session store (C-3)** | `backend/runtime/session.c` (379 lines) | Owns the opaque bearer token (OS entropy), the BLAKE2b-256 digest at rest, constant-time lookup, bounded oldest-born eviction, rotate/revoke, and delete-on-expiry (D-SESS). See §14. |
| **Live loop host (C-3)** | `backend/runtime/scheduler.c` loop-host layer (`bel_rt_loop_host_*`), `cmd/belay/serve.go` stream reader (`readLoopStream`, `loopStreamReader`) | Feeds the live inbox, pumps the loop, and tails the durable JSONL stream; the loop lowering itself is §9. See §14. |
| **Self-confinement (C-3)** | `backend/runtime/foreign.c` `bel_rt_self_confine` | Applies the Landlock ruleset to the process itself after bind and before the first accept. See §14. |
| **Route emission (C-3)** | `backend/route_emit.go` (539 lines), `backend/emit.go` | Derives the C route table from `Program.Routes` and emits each checked body, so routes-as-entry is the checker's own inventory. See §14. |
| **Vendored TCB (C-3)** | `backend/runtime/vendor/{monocypher,picohttpparser}.{c,h}`, `backend/vendor_test.go` | Two pinned third-party components; audit by reference with the delta named. See §10 and §14. |

**Claim (per decision α):** the C-1 security properties — earned identity,
monotonic unreused handles, fail-closed readers, pin-before-exec, bounded
foreign execution, bounded task settlement, and a total loop lowering — hold *by
representation* in the TCB above, not by a check the application is trusted to
run. This audit tests the TCB as compiled.

**Non-goals:** the Go interpreter is the differential oracle, not the TCB for
compiled artifacts. Region memory is audited separately (`docs/MEMORY-AUDIT.md`).
The vendored C-3 dependencies are **in scope by reference** (§10): we audit the
pin, the upstream basis, the named Cure53 delta, and every call site, not the
upstream implementation from scratch.

---

## 2. Identity surface (C-1)

### 2.1 Representation

| Concern | Location | Note |
|---|---|---|
| Opaque handle (index only; `0` = Guest) | `backend/runtime/belay_rt.h:166` (`idx`) | No constructor in the language; no forgeable struct/secret to leak. |
| Row shape (`role`, `user`, `school`, `write`, `expires_at`) | `backend/runtime/belay_rt.h:168-176` (role at 170, expires_at at 174) | Strings are owned by the runtime, not the program. |
| Gym-owned table + monotonic cursor + latch flag | `backend/runtime/belay_rt.h:191-197` (`nprincipals` 193, `principal_next` 195, `principal_exhausted` 196) | The cursor is append-only; the latch is a boolean, not a counter. |
| Constant seed table (not seed-derived) | `backend/runtime/runtime.c:966` | Same five rows/order as the interpreter. `--seed` never changes it. |

### 2.2 The mint and the bind

| Operation | Location | Invariant |
|---|---|---|
| `bel_rt_principal_mint` (THE ONLY WRITER) | `backend/runtime/runtime.c:1064-1088` | Ticks fuel; latches before wrap; doubles the table via `principal_append`; `strdup`s role/user/school; prints the canonical receipt; returns the monotonic index. |
| `principal_append` (table growth) | `backend/runtime/runtime.c:1034-1062` | Reallocs the row array and updates `nprincipals`/`capprincipals`; no index is ever reused. |
| 2^32-1 latch | inside `bel_rt_principal_mint` (`backend/runtime/runtime.c:1064-1088`) | On the increment that would wrap, set `principal_exhausted` and return the zero handle. No wraparound ever. |
| `bel_rt_principal_bind` (compiled entry binder) | `backend/runtime/runtime.c:1090-1124` | Scans the constant seed table for the *first* user of the role; mints with `expires_at = 0`; dies `E_IDENTITY_EXHAUSTED` if latched. |
| `bel_rt_principal_mint_event` (event-form mint) | `backend/runtime/runtime.c:1143-1166` | The event-carrying mint entry; it follows the same `principal_append` → latch → row-write discipline as the plain mint. |
| `bel_rt_principal_exhausted` | `backend/runtime/runtime.c:1208` | Read-only latch observation. |

### 2.3 The readers (the only identity operations app code can emit)

| Reader | Location | Gate |
|---|---|---|
| `bel_rt_principal_live` | `backend/runtime/runtime.c:1168` | `row_of` first; expiry compare is `now > expires_at`; observation kills the row. Never a wall clock. |
| `bel_rt_principal_has_role` | `backend/runtime/runtime.c:1182` | `row_of` first; belt over the type. |
| `bel_rt_principal_role_name` | `backend/runtime/runtime.c:1190` | `row_of` first. |
| `bel_rt_principal_write` | `backend/runtime/runtime.c:1195` | `row_of` first. |
| `bel_rt_principal_user` | `backend/runtime/runtime.c:1199` | `row_of` first. |
| `bel_rt_principal_school` | `backend/runtime/runtime.c:1203` | `row_of` first. |
| Shared gate: `bel_principal_row_of` | `backend/runtime/runtime.c:983` (body through 983+) | Rejects `idx == 0` (Guest), `idx > nprincipals` (guessed), and a dead row (`role == NULL`) with `E_IDENTITY_INVALID` + hints. |
| `bel_principal_kill` | `backend/runtime/runtime.c:979` | Dead = `role = NULL`; the index is retired, never reused. |
| `bel_rt_principal_receipt` | `backend/runtime/runtime.c:1230` | Public wrapper validates first; mint uses the unvalidated formatter on the row it just wrote. Receipt is evidence, not a bearer credential. |

### 2.4 Why this is the whole identity claim

- **Earned, not assumed:** the only writer is the runtime; the only handle is an
  index; `row_of` fails closed on every guessed/zero/dead index.
- **No arithmetic forgery:** the cursor is monotonic and the wrap latches.
- **No ambient authority:** readers take the gym explicitly; the value path
  (`BEL_PRINCIPAL`) carries only the index plus a render-only role string.
- **Deterministic evidence:** the receipt has no seed, clock, token, or secret.

---

## 3. Foreign surface (C-1)

### 3.1 Framing and the pin

| Concern | Location | Note |
|---|---|---|
| Request JSON builder | `backend/runtime/foreign.c:636` | Sorted keys, HTML-escaped, invalid UTF-8 replaced; byte-parity with Go's `encoding/json`. |
| SHA-256 (hex + file) | `backend/runtime/foreign.c:312`, `:321` | FIPS-pinned by `TestForeignSHA256Vectors`. |
| Pin-before-exec | `backend/runtime/foreign.c:1905-1924` | Hash resolved binary; mismatch dies *before* fork/exec. `got` freed on both branches. |
| Response decoder | `backend/runtime/foreign.c:1483` | Objects→Row, arrays→List, singleton ints; fractional numbers refused. |

### 3.2 Caps, spawn, timeout, teardown

| Concern | Location | Note |
|---|---|---|
| Caps | `backend/runtime/foreign.c:68-72` | 5 s default timeout; 1 MiB stdout; 64 KiB stderr; sandbox exit 125/126. |
| Bounded capture | `backend/runtime/foreign.c:1764-1793` | `capbuf` allocates `limit+1`, writes the NUL at the bound; overflow is marked `dropped`, never truncated silently. |
| Scratch env | `backend/runtime/foreign.c:1834-1856` | Minimal env; trusted decls add declared names only; values default to `""`. |
| Spawn/exec | `backend/runtime/foreign.c:1869-2037` | `fork`; child `chdir(scratch)`, moves fds, `execve`; parent closes its ends and frees request/env. |
| Timeout/kill | `backend/runtime/foreign.c:2054-2142` | `poll` on deadline; on timeout `SIGKILL`, then `waitpid`; reports deterministic `E_FOREIGN` timeout. |
| Teardown | `backend/runtime/foreign.c:2178-2186` | Frees `outb.data`/`errb.data`, removes scratch tree, returns decoded value; error paths use `foreign_die` (removes tree, then dies — no double-free window). |
| Preamble (evidence line) | `backend/runtime/foreign.c:1249-1285` | Declares tier/net/fs/timeout; `trusted` probes nothing. |

### 3.3 The sandbox shim

| Concern | Location | Note |
|---|---|---|
| Hidden dispatch *before* `bel_gym_init` | `backend/foreign_runtime_test.go:150-154` (harness mirror); emitter contract noted at `foreign_runtime_test.go:27-30` | A shim that initialized the gym first would run program startup under the ruleset instead of being a pure exec wrapper. |
| Shim entry | `backend/runtime/foreign.c:1711-1731` | Requires `<scratch> <binary>`; applies Landlock; `execv(target)`; fail-closed 125/126. |
| Landlock policy | `backend/runtime/foreign.c:1507-1707` | Versioned uapi; grants scratch + declared roots + runtime exec; `no_new_privs`; fail-closed on unsupported kernels. |

### 3.4 Foreign harness modes used as the audit driver

`backend/foreign_runtime_test.go:31` (`foreignHarnessC`) — `request`,
`request-empty`, `preamble`, `parse`, `call`, `ping`, `__belay-fs-sandbox`.
The C harness exists because the ordinary emitter lowers a called foreign to
`bel_rt_foreign_pending` at this increment; the harness calls the exported
protocol entry points exactly as the emitter eventually will.

---

## 4. ASan run (the audit evidence)

**Command**

```
BELAY_ASAN=1 go test ./backend -run 'TestASan' -count=1
```

**Target:** `backend/asan_test.go` (gated by `BELAY_ASAN=1`; skips with a clear
message otherwise). It mirrors `backend/cc.go`'s TU list (`harness.c`,
`runtime.c`, `foreign.c`, and — since CS-1 — `scheduler.c`) and adds
`-std=c11 -g -O1 -fno-omit-frame-pointer -fsanitize=address,undefined`
(`asan_test.go:65-104`).

**Leak policy (C-1 §6.3).** `ASAN_OPTIONS=detect_leaks=0`. The GC tier is
deliberately malloc-never-free: row strings and the C backend's per-request
allocations are intentionally never freed. LeakSanitizer would report the
design as a defect. The sanitizer's job here is the never-intentional class:
out-of-bounds, use-after-free, double-free, and undefined behavior. This matches
`docs/MEMORY-AUDIT.md:245-261`, which records the same policy for the region
audit.

**What was exercised**

| Test | Modes | Surface |
|---|---|---|
| `TestASanIdentitySurface` (`asan_test.go:147`) | `receipts`, `monotonic` (1000 mints), `latch` (2^32-1 edge), `readers` (role/write/user/school, bind order, expiry) | Table growth/realloc, strdup'd strings, handle bounds, row kill, receipt formatting. |
| `TestASanForeignSurface` (`asan_test.go:175`) | `pin` (wrong then correct digest), `timeout` (200 ms kill), `ping` (live `cmd/foreign-demo`), `strings` (`request`, `parse` incl. duplicate keys and a protocol violation) | Pin hash/refusal, fork/pipe/poll/kill/wait, request/response string handling, error-path diagnostics. |
| `TestASanRCSurface` (§7) | allocator, both pool crossings, semantic reuse (stash → construct) | Count word, payload header, region-tag dispatch, reuse metadata release. |
| `TestASanSchedulerSurface` (§8) | 12 modes | Task table, spawn/settle, fuel brackets, inbox ring and the blocking pop. |

Each mode must exit with its expected code **and** produce no stderr containing
`AddressSanitizer`, `LeakSanitizer`, `UndefinedBehaviorSanitizer`, or
`runtime error:` (`asan_test.go:128-145`).

**Result:** GREEN at the audited revision, including **12/12**
`TestASanSchedulerSurface` modes and the RC arm. No ASan, UBSan, or LSan findings
on any exercised mode. No runtime fix was required by the C-1 identity/foreign
audit; the later CS-1/CS-2 work's one behavioral change (the fuel-parity tick
correction) is recorded in §9.3.

**Sanitizer-armed proof (anti-vacuous-pass):** compiling a deliberate
heap-use-after-free with the *identical* flags produced the expected
`ERROR: AddressSanitizer: heap-use-after-free` and `SUMMARY:` lines. The probe
was re-confirmed on this host at C1-4. The target therefore would have failed had
the surface been buggy; the green run is meaningful.

---

## 5. Differential net coverage of the new surface

The sanitizer checks memory honesty; the differential net checks that the audit
subject is the artifact the language promises across tiers.

| Test | Fixture / driver | What it pins |
|---|---|---|
| `TestIdentityReceiptParity` (`backend/differential_test.go:194`) | `identity_entry.belay` | Interpreter and compiled C emit the same mint receipt and `<principal Role>`. |
| `TestDifferentialForeign` (`backend/differential_test.go:331`) | `identity_foreign.belay` | Preamble + mint receipt + rendered Principal + rendered `Tainted<Bool>` are byte-identical at seeds 1 and 42. |
| `TestDifferential` (`differential_test.go:361`) | `identity_entry.belay` in `differentialFixtures:45` | The identity fixture is in the headline byte-for-byte matrix. |
| Harness suites | `identity_runtime_test.go`, `foreign_runtime_test.go` | Receipts determinism, monotonic/latch, zero/OOB/dead refusals, copy/render, SHA vectors, request parity, response shapes, pin refusal, timeout, live ping, preamble, sandbox shim. |
| Replay parity | scheduler/runloop replay (§8.4, §9.2) | Compiled replay bytes equal the interpreted trace; the loop door lowers byte-identically. |

**Coverage statement:** the identity/foreign semantics are pinned twice — once
as *behaviour* (harness + differential parity) and once as *memory safety* (this
ASan target). Neither alone is the audit; together they are the evidence.

**Matrix size at the audited revision:** **18 differential fixtures × 2 seeds**
plus **7 projects × 2 seeds**, all byte-identical; the corpus gate reports
**114/114**; the runloop build door reports **7/7**. No C-1 surface is reached by
neither net: identity and foreign by harness + differential, RC by §7, the
scheduler by §8, the loop by §9. The C-3 vendored dependencies (§10) are out of
scope by design, not by omission.

---

## 6. Disposition of the C1-4 open items

The draft's seven open items, closed:

1. **TCB closure.** Closed by the representation itself: emitted application code
   reaches only the identity readers (§2.3), the foreign protocol entries (§3.4),
   and the scheduler/loop seams (§8, §9). No mint constructor, no table writer,
   and no settle primitive is nameable from the source language.
2. **Pin the revision.** Closed by shape: the audited tree is `runtime.c` 4155
   lines, `scheduler.c` 810, `runloop.go` 487; every line reference above is
   against it and the re-run list in §13 reproduces the evidence.
3. **Leak policy.** Closed in §4 with the final wording plus the
   `docs/MEMORY-AUDIT.md:245-261` cross-reference.
4. **Error-path completeness.** The sanitized run keeps pin-refusal, timeout, and
   protocol violation. The sandbox 126 path and the cap-overflow (`dropped`) path
   remain covered by the ordinary harness suites: both are control-flow exits
   with allocated buffers already exercised by the ASan `strings`/`timeout`
   modes, so a duplicate sanitized arm would add runtime, not coverage. Recorded
   here as the decision.
5. **The §4 erratum.** Applied in §12 with before/after wording.
6. **Independent review.** The red-team pass that produced the CS-1/CS-2 findings
   is the independent review; any dissent is filed under `.redteam/dissent/`.
   This document records the mainline position and the graded residuals (§11).
7. **Residual risk grade.** Closed in §11: one MEDIUM (foreign TOCTOU) and two
   INFO items, each with its reasoning boundary stated.

---

## 7. C-2 — memory management moves out of the runtime (the TCB shrink)

**Status:** added by C2-4. Scope: the compiled tier's memory lifetime, C2-1
(analyzer + emission), C2-2 (two-pool fix), C2-3 (site-directed reuse and the
fold benchmark). The RC sanitizer arm `TestASanRCSurface` is part of the
`TestASan` invocation re-run at C1-4 and recorded in §4.

### 7.1 The move, stated once

**Memory management moved OUT of the runtime and INTO the compiler.** The
compiler now proves, per body and across the whole program, which blocks are
linear and which are shared; it emits `dup` / `drop` / `reuse` at the resulting
sites. The runtime no longer owns a lifetime policy at all: it owns four local
primitives that operate on one block, the aggregate-allocation seam that hands a
just-reused block back to the next same-kind construction, and the tag dispatch
that keeps the two pools apart.

| Decision | Owner | Location |
|---|---|---|
| Which bindings are owned and droppable | **compiler** (analyzer) | `backend/rc.go` |
| Where a `dup` / `drop` / `reuse` lands | **compiler** (emitter) | `backend/emit.go` |
| Whether the next construction can consume a just-dropped block | **compiler** (AST adjacency) | `backend/rc.go` (`rcAdjacency`) |
| Increment / decrement / stash / hand-back mechanics | runtime, local only | `backend/runtime/runtime.c` (`bel_rc_dup`, `bel_rc_drop`, `bel_rc_reuse`, `bel_agg_alloc`) |
| Which pool owns a value at a store | runtime, tag dispatch only | `backend/runtime/runtime.c` (`bel_pool_store`, `bel_store_update`) |

### 7.2 The runtime's remaining memory surface

`belay_rt`'s memory surface shrinks to **`bel_agg_alloc`'s stash** and the
**region-tag dispatch** (the two-pool rule). Concretely:

| Surface | Size / shape | What is deliberately absent |
|---|---|---|
| `bel_rc_dup`, `bel_rc_drop`, `bel_rc_reuse` | three exported functions; each resolves one primary block and touches its count word | no traversal of the live set, no root scan, no write barrier |
| `bel_agg_alloc` + the stash | one allocation seam; one slot per payload class (`FIELDS`, `ITEMS`, `KEYS`, `VALUES`) | no global free list, no size classes, no history-dependent policy |
| `bel_pool_store` / `bel_store_update` | two store seams dispatching on `v.region` | no retag, no third pool state, no ambient current arena |
| `bel_rc_hdr` | one reserved `uint32_t rc` word plus magic/kind/bytes in the payload header | the count is on the **block**, never in the by-value `bel_val` descriptor |

Nothing in this surface makes a decision that depends on wall-clock time, heap
pressure, or a tuning parameter. A tracing collector would have added a
collector, a root scanner, a write barrier, and a heap layout to the same file;
C-2 adds an analyzer where the checker's nets already are. That is the shrink.

### 7.3 The claim and its evidence

**Claim:** the audited lifetime story for the compiled tier is the analyzer
proof (`docs/RC-SOUNDNESS.md`) plus four local primitives and two dispatch
functions — not a collector. The claim is about the size and locality of the TCB,
not about having no residual assumptions (see §7.4).

| Evidence | What it pins |
|---|---|
| `TestC2FoldBenchmark` (N = 10^6) | default arm peak **12,856 KB** at both N = 10^5 and N = 10^6 (delta 0), **2** aggregate payload mallocs, **999,999** reuse hits, 1,000,000 stashes. No-free arm: **501,784 KB**, 1,000,001 mallocs, 0 hits. This is the flat-vs-grows proof. |
| `TestRCNoFreeByteIdentity` | default and `-DBEL_RC_NO_FREE` builds are byte-identical: reclamation is a memory mechanism, not program behavior. |
| Differential corpus | 114/114 byte-identical interpreted vs compiled; the region receipts and the fold fixture are in the matrix. |
| `TestASanRCSurface` | ASan + UBSan clean over the allocator, both pool crossings, and the semantic reuse path (stash → construct). The armed-free build is the audited build. |
| `BEL_RC_DEBUG` ledger | `E_RC_LEDGER` dies on a magic mismatch, a dup of a zero-count block, or a drop below zero — a compiler-bug belt, not a program probe. |
| `go vet ./...` / `gofmt -l .` | clean at C2-4. |

The interpreter baseline (14,116 KB) is reported in the benchmark's log as a
**different runtime** — tree-walking, Go heap, every frame live, capped by the
call-depth guard (K = 200). It is the executable tracing reference, not an RC
measurement, and the audit does not grade it as one.

### 7.4 Residual risk, graded honestly

- **Headerless payloads outside reuse.** A plain drop frees the counted payload
  array; strings, names, and child nodes are freed only by a reuse site's
  metadata release. Bounded and stated, not silently leaked in the fold shape.
- **Borrowed parameters.** C-2 does not prove a consuming parameter; the callee
  never drops, the caller drops at its own last use. Sound and conservative.
- **Channels/tasks are interpreter-only** in the compiled tier today. The roots
  rule is stated for them (`.redteam/c2-memory-design.md` §5); C-3 owns the
  compiled container.
- **Single-threaded.** Counts are non-atomic by design; the concurrency arc owns
  any future shared count (see §11, INFO).
- **The analyzer's soundness is reasoned over a narrow schema.** The narrow
  schema is what makes it auditable: five aggregate constructors, consuming
  reads only, and an escape flag that converts anything unproven to COUNT.

---

## 8. The scheduler surface (CS-1)

**Status:** added at C1-4. Source: `backend/runtime/scheduler.c` (810 lines).
The scheduler is compiled into the same TU set as the identity/foreign runtime
and is reached by emitted code only through the CS-1 spawn/settle entries.

### 8.1 Representation

| Concern | Location | Note |
|---|---|---|
| Task record | `backend/runtime/scheduler.c:56-66` | One task: identity, parent link, state, value and fuel fields. |
| Scheduler state | `backend/runtime/scheduler.c:68-77` | The task table, its bounds, and the settle state. TU-private. |
| Spawn | `backend/runtime/scheduler.c:139-174` (`spawn_owned`) | Allocates a task row and transfers ownership; the returned id is an index. |
| Loop binding | `backend/runtime/scheduler.c:185` (`with_loop`) | Attaches a checked loop plan to the scheduler run. |
| Run | `backend/runtime/scheduler.c:214-255` (`run_task`) | Executes one task and attributes the transitive work to it. |
| Step | `backend/runtime/scheduler.c:257` | Single-step entry used by the run loop. |
| Children | `backend/runtime/scheduler.c:313` (`children_of`) | Enumerates children by index; no pointer escapes. |
| Settle | `backend/runtime/scheduler.c:349-379` (`settle`) | Bounded quiescence; on exhaustion dies `E_DEADLOCK`. |
| Fuel | `backend/runtime/scheduler.c:385` (`fuel_begin`), `:396` (`fuel_end`) | Brackets the charged work for one task. |
| Inbox | `backend/runtime/scheduler.c:411-546` | The ring plus `push`, `pop`, `pop_ready`, `close`, and `pop_blocking`. |

### 8.2 What the surface can get wrong

- **id aliasing:** a stale index addressing a slot that has since been reused.
- **out-of-bounds indexing:** a forged or arithmetic id walking past the table.
- **unbounded settle:** a wait that never quiesces, hanging the program.

These are the three bug *meanings* the audit is written against, because they
are the realistic ways a task runtime fails.

### 8.3 Why each is contained

- **ids are indices, never pointers.** No task address is ever placed in a
  `bel_val`, a receipt, or any application-reachable value.
- **the table is translation-unit private.** There is no exported mutable global
  and no header-declared task struct; application code cannot name the rows.
- **settle is bounded.** The `settle` loop (`scheduler.c:349-379`) has a finite
  budget and fails closed with `E_DEADLOCK` rather than spinning.
- **ready selection is FIFO.** No PRNG, no wall clock, no hash-iteration order;
  the same program yields the same schedule and the same trace bytes.

### 8.4 Evidence

| Evidence | Result |
|---|---|
| Differential replay | Byte-identical interpreted vs compiled, including the scheduler trace. |
| `TestASanSchedulerSurface` | **12/12 modes** clean under ASan + UBSan (task table, spawn/settle, fuel, inbox). |
| Corpus gate | **114/114** byte-identical. |
| Harness suites | Spawn, settle, fuel bracket, inbox push/pop/pop_ready/close/pop_blocking. |

---

## 9. The runloop surface (CS-2)

**Status:** added at C1-4. Two halves: the checker/emitter in
`backend/runloop.go` (487 lines) and the loop layer of
`backend/runtime/scheduler.c` (`fold_result` → `bel_rt_loop_run`).

### 9.1 The split

| Concern | Location | Role |
|---|---|---|
| Loop derivation | `backend/runloop.go:65` (`deriveRunloop`) | Derives the loop plan from the checked AST. |
| Lowering | `backend/runloop.go:177` (`emitRunloopLowering`) | Lowers the plan into the arm dispatch. |
| Main entry | `backend/runloop.go:270` (`emitLoopMain`) | Emits the loop main and its entry conditions. |
| Payload binder | `backend/runloop.go:381` | Binds each loop payload to its lowered slot. |
| Fold result | `backend/runtime/scheduler.c:556-588` (`fold_result`) | Accumulates one iteration's result into the loop value. |
| Dispatch | `backend/runtime/scheduler.c:611-669` (`loop_dispatch`) | Selects and enters the arm for one iteration. |
| Loop run | `backend/runtime/scheduler.c:671-810` (`bel_rt_loop_run`) | Drives dispatch to quiescence; the runtime side of the contract. |

### 9.2 Why the surface is trusted

- **Checker totality.** Every loop form is either lowered by `runloop.go` or
  rejected at check time; there is no form that reaches codegen without a plan.
- **Fail-closed default arm.** A plan whose arm does not match dies `E_RUNTIME`
  at the default arm of the dispatch (`scheduler.c:611-669`) — it does not fall
  through into an arbitrary arm.
- **Replay parity.** `TestRunloopBuildDoorLowers` reports **7/7** with full
  byte-identity between the interpreted trace and the built-door compiled trace.

### 9.3 The fuel-parity fix (recorded)

An open concern from CS-2-i was whether the loop layer added a hidden +1 tick
(call entry + loop entry) and so broke fuel parity with the interpreter.

**Resolved at CS-2-ii.** The runner charges **no call-entry tick**
(`scheduler.c:602-610`, `:636-638`); the handler's own `bel_enter` is the single
tick for the call. Verified directly: arms without `bel_enter` report **fuel 0**.
The loop layer therefore adds no tick of its own, and the parity evidence in
§9.2 is the parity of the same accounting, not a coincidence.

---

## 10. The vendored TCB (C-3, landed and pinned)

Two third-party components are **vendored verbatim and pinned by SHA-256** in
`backend/runtime/vendor/`, embedded by `backend/runtime_embed.go`, and staged by
`backend/cc.go` into the TU list. The manifest is `docs/VENDORED.md`; the pins
are re-checked mechanically by `backend/vendor_test.go` (`TestVendoredPins`
hashes the embedded bytes; `TestVendoredSmoke` compiles both and runs a
BLAKE2b-512 vector, a ChaCha20 keystream vector, a constant-time compare, and a
minimal `GET` through `phr_parse_request`).

| Component | Revision | SHA-256 | Audit basis |
|---|---|---|---|
| Monocypher (`monocypher.c`) | **4.0.3** | `57eb914fc88136119bd41655cccb8c250048bf54d470540625186f8ab16f64be` | Cure53, *Audit-Report Monocypher Crypto Library* (June 2020), **by reference with the delta named below** |
| Monocypher (`monocypher.h`) | 4.0.3 | `c494da712122da7ff679fdcf318a5317e84972b6c950fe9d896212947797facd` | same |
| picohttpparser (`picohttpparser.c`) | commit `dd573d8fa9264c646a400e96ce9f07dea6f156e4` | `8aacb701e60a3a5c600f51845d9554463773eafed88f9c4f47472ed5dac6a942` | pin + small single-file surface (no external audit to cite) |
| picohttpparser (`picohttpparser.h`) | commit `dd573d8…` | `1fc9074dd12418b2b91e55ef3a8279bccf8d3577b790dea6f2f908ab2a157f1c` | same |

**The pin is the load-bearing fact.** The files are unmodified upstream; a changed
byte fails `TestVendoredPins` and voids the claim until the delta is reviewed. A
needed fix is a new pin with a new hash, never an in-place edit.

**Monocypher — the honest delta.** The Cure53 report audited **Monocypher
3.1.1**. Our pin is **4.0.3**, the successor line: 4.x replaced the signature
API and added streaming AEAD, and the upstream changelog records the intervening
fixes (including the 4.0.3 timing-leak fix in EdDSA/Ed25519). The by-reference
claim is therefore *"the audited design and its findings were inherited and
fixed forward; this exact 4.0.3 revision is what ships, and its hash is the
pin."* It is **not** a claim that Cure53 read 4.0.3 line-by-line, and this
document does not overstate it. Monocypher 4.x ships **no RNG**; entropy comes
from the OS at the call site (`getrandom(2)` with a `/dev/urandom` fallback) and
is used through Monocypher's BLAKE2b / ChaCha20-Poly1305 / `crypto_verify32` /
wipe primitives.

**picohttpparser — the honest claim.** A single-file, allocation-free C HTTP/1.x
parser (h2o / Kazuho Oku), independent of llhttp though in the same small-C-parser
family. There is no third-party audit to cite; the claim is the pin plus the
call-site audit below, not a re-derivation. The parser allocates nothing and
returns slices into the caller's buffer, so every input bound is enforced by us.

**Call-site inventory (grep-able).**

- Monocypher: `backend/runtime/session.c` only — `crypto_blake2b` (32-byte token
  digest at rest), `crypto_verify32` (constant-time lookup), and the wipe helper
  on slot teardown. No signature, AEAD, or RNG call site exists yet; the header is
  included only by that TU.
- picohttpparser: `backend/runtime/serve.c` only — one call, `phr_parse_request`,
  inside `bel_rt_http_parse`. Every bound is enforced around it (≤64 header
  entries, ≤64 KiB header block, ≤1 MiB declared body, ≤ header+body total in
  the receive buffer); framing ambiguity (`Content-Length` with
  `Transfer-Encoding`, or conflicting duplicate `Content-Length`) fails closed as
  malformed. The public `belay_rt.h` never includes the header.

Nothing in §8/§9 depends on either component; the scheduler and runloop surfaces
are self-contained C and Go. The serve surfaces that *do* depend on them are
audited in §14.

---

## 11. Residual risks, graded

| Risk | Grade | Statement |
|---|---|---|
| TOCTOU in foreign staging | **MEDIUM** | The pin path resolves a path, hashes it, and execs it (`foreign.c:1905-1924` → `:1869-2037`). Between the hash and the exec, the path could be replaced. This is **reasoned, not proved**: no test can close a filesystem race deterministically. The blast radius is bounded — the child is confined by the scratch cwd and the Landlock ruleset (§3.3), so a swapped binary still runs under the sandbox. What the pin guarantees is "the resolved artifact was hashed and matched," not "the executed inode is the hashed inode." Downgrading this requires exec-by-fd / `O_PATH` and is deliberately deferred. |
| Concurrency-adjacent surfaces | **INFO** | The compiled tier is single-threaded by construction (C-2 §10); counts and tables assume it. Named future work: threads and the OS-blocking serve wait. Until those land, no shared-state race exists to audit; when they land, they own a new threat model. |
| Bindable-payload-only trace | **INFO** | The loop trace records bindable payloads only. A non-bindable payload is rejected at build with `E_BUILD`, not silently dropped, so the trace cannot omit a value and still compile. The limitation is expressiveness, not soundness. |

---

## 12. The §4 erratum

The identity design note's §4 text described the foreign timeout as a gym-level
declaration named `bel_gym.foreign_timeout_ms`, with a default. That is not the
implemented shape.

**Before (as written at `c1-identity-design.md:190`):** the timeout is a
`bel_gym.foreign_timeout_ms` declaration carrying a default.

**After (verified in the tree):**

- `cmd/belay/build.go:67` defines a project-wide `--foreign-timeout` flag.
- `cmd/belay/build.go:195-200` sets `ForeignConfig.Timeout` **once** for the
  build.
- `backend/foreign.go:145-147` applies that single value to every foreign
  declaration it emits.
- `bel_foreign_decl.timeout_ms` (`backend/runtime/foreign.c:1126`) is
  per-declaration **storage**, populated uniformly from the one project value.

**Corrected statement:** there is no `bel_gym.foreign_timeout_ms` field and no
per-gym default. The timeout is one build-time project setting, copied into each
foreign declaration's slot. The erratum is wording-only for the design note; the
runtime behavior was always the build-wide value, so no compiled artifact
changes. The design note's §4 should read as above at the next edit.

---

## 13. Audit statement

**Claim (decision α).** The TCB is a **small audited runtime plus five nets**.
The runtime is small enough to read in full: identity (§2), foreign (§3), RC
primitives (§7), scheduler (§8), the loop layer (§9), and — with C-3 — the serve
perimeter, session store, live loop host, self-confinement, and route emission
(§14). The vendored components are audited **by reference** (§10): the pin plus
the upstream audit plus our call-site inventory, with the Cure53 3.1.1→4.0.3
delta named rather than inherited silently. The five independent nets that pin
the tier are:

1. **Sanitizer arms** — ASan + UBSan over identity, foreign, RC, and the 12
   scheduler modes.
2. **Differential matrix** — interpreter vs compiled, byte-identical (runloop
   and serve).
3. **Corpus gate** — the 114-case acceptance corpus.
4. **Replay/build-door parity** — scheduler replay, the 7/7 runloop door, and the
   serve replay driver.
5. **Serve wire parity** — `TestServeParity`: the compiled serve and
   `belay serve` answered through real loopback sockets, canonically
   byte-identical across the three sequences both tiers answer (§14).

**Evidence inventory at the audited revision.**

- `TestASan` green: `TestASanSchedulerSurface` **12/12** modes,
  `TestASanRCSurface`, `TestASanIdentitySurface` (4 modes),
  `TestASanForeignSurface` (4 modes). The anti-vacuous UAF probe was
  **re-confirmed on this host**.
- Differential: **18 fixtures × 2 seeds** and **7 projects × 2 seeds**, all
  byte-identical.
- Corpus: **114/114**.
- Runloop build door: **7/7** byte-identical (`TestRunloopBuildDoorLowers`).
- Serve parity: **3/3** sequences byte-identical (`TestServeParity`); vendored
  pins **4/4** (`TestVendoredPins`) and smoke green (`TestVendoredSmoke`).

**Re-run list.**

```
BELAY_ASAN=1 go test ./backend -run 'TestASan'
go test ./backend -run 'TestScheduler|TestLoop'
go test ./backend -run TestDifferential
go test ./backend -run 'TestServeParity|TestVendored'
go run ./cmd/belay test
go test ./cmd/belay -run Runloop
```

Plus the UAF probe: compile a deliberate heap-use-after-free with the same
`-fsanitize=address,undefined` flags and confirm `ERROR: AddressSanitizer:
heap-use-after-free` plus a `SUMMARY:` line. A green run without the probe is not
evidence; the probe is the control.

**Boundary.** The audit covers the compiled tier. The Go interpreter is the
oracle, not the TCB. Region memory is `docs/MEMORY-AUDIT.md`. The vendored
**Monocypher 4.0.3 and picohttpparser `dd573d8` are in scope by reference**
(§10): we audit the pin, the upstream basis, the named Cure53 delta, and every
call site — not the upstream implementation from scratch. The one MEDIUM
residual (§11, foreign TOCTOU) is explicitly reasoned, not proved. `identity.login`
is **not compiled**; the session-store primitive beneath it is the proven seam
(§14).

**Disposition.** This closes **C1-1 through C1-4** and, with §10/§14, the **C-3
serve arc (C3-1 … C3-5)**; the C-1 arc and the C-3 arc are COMPLETE.

---

## 14. The C-3 serve surfaces

C-3 makes the compiled tier a server. The design note is `c3-serve-design.md`;
this section audits the landed surfaces the way §2/§3 audit identity/foreign: by
representation, with `file:line` anchors. The claim is narrow and testable —
**a checked Belay web backend compiles to one C binary whose serve behavior is
indistinguishable from the interpreter's at the wire, with the same route
inventory, the same identity preflight, and a self-imposed filesystem
confinement applied before the first request.** What is not claimed is stated at
the end.

### 14.1 serve.c — the perimeter (`backend/runtime/serve.c`, 2,185 lines)

The compiled counterpart of the transport/parse half of `cmd/belay/serve.go`.
Four surfaces, one TU:

- **The parser binding.** `bel_rt_http_parse` (serve.c:147) is the *only* call to
  `phr_parse_request`; `picohttpparser.h` is included only here and never by the
  public `belay_rt.h`. pico allocates nothing and returns slices into the caller's
  buffer, so every bound is enforced *around* the call: ≤`BEL_HTTP_MAX_HEADERS`
  (64) entries into a local `struct phr_header raw[64]` (past it pico returns -1 →
  `BEL_HTTP_PARSE_MALFORMED`), ≤`BEL_HTTP_MAX_HEADER_BYTES` (64 KiB) header block,
  ≤`BEL_HTTP_MAX_BODY` (1 MiB) declared `Content-Length`, and
  ≤`BEL_HTTP_MAX_REQUEST` in the receive buffer (past it the listener answers
  413). `Content-Length` together with `Transfer-Encoding`, or conflicting
  duplicate `Content-Length`, is **malformed, never disambiguated**. Chunked
  bodies are recognized (the flag is exposed) but not decoded; a dispatch may
  refuse `req->chunked`, and nothing pretends a chunked body is absent.
- **The socket loop.** `bel_rt_serve_open` resolves the bind address and accepts
  only a **loopback** sockaddr (checked on the resolved address, not the
  spelling; fail-closed when none exists), then `bind`+`listen`.
  `bel_rt_serve_run` (serve.c:2073) is **single-threaded and serialized**: one
  connection at a time, `poll` on a 200 ms boundary, a graceful stop flag polled
  there so an in-flight request finishes before exit. This mirrors the
  interpreter's one-mutex run and honours the design's refusal of real threads
  (§8) rather than smuggling parallelism into the TCB. The loop host tick runs
  **before** the listener poll, so a busy accept queue cannot starve the stream
  (C3-4b).
- **The response renderer.** `bel_rt_serve_format_response` (serve.c:695) emits a
  canonical HTTP/1.1 byte string: status line, **headers in sorted order**,
  `Content-Length` framing, exactly one trailing newline, **no `Date`**, and no
  clock read. Determinism is load-bearing: the replay driver must reproduce bytes
  across runs and across tiers.
- **The replay driver.** `bel_rt_serve_replay` (serve.c:2131) parses each recorded
  request through the *same* bounded `bel_rt_http_parse`, dispatches it, and
  writes a `u32` big-endian length plus the rendered bytes. Parser failure maps to
  413/400 (`PayloadTooLarge`/`BadRequest`); dispatch failure to 500. This is the
  differential net's serve extension (`c3-serve-design.md` §7) in C.

### 14.2 Route dispatch and emission

`bel_rt_serve_route_dispatch` (serve.c:1561) matches method+path against the
`bel_route_table`, binds path segments in declaration order, and runs the session
preflight. An unknown method/path is a coarse **404 `LookupError.missing`** — no
route inventory and no method list leaks. A route carrying a `Principal`
parameter without a resolved session is **401**; a `Session` parameter binds the
resolved row or a `Guest` when absent; a `Cap` parameter binds only a declared
handle. The login shape (a guest-accepting route whose 200 value is a `Session`)
mints through the session store — the one place a token is born.

The table is not hand-written: `backend/route_emit.go` (539 lines) derives it from
`Program.Routes`, the *interpreter's own dispatch table*, and lowers each checked
body through the ordinary fn emitter. This is D-DISPATCH made structural: the
compiled serve answers exactly the routes the checker audited, in declaration
order, with the same parameter kinds — **there is no second inventory to drift.**
Each handler charges the same call-entry tick, fuel, and depth the interpreter
charges.

### 14.3 The session store (`backend/runtime/session.c`, 379 lines)

The opaque revocation table (D-SESS), ported to C:

- **Digest at rest, never the token.** A token is 32 OS-random bytes rendered as
  64 hex characters; the store keeps only `BLAKE2b-256(token)` (`crypto_blake2b`,
  32-byte digest). A leaked store file exposes no bearer secret.
- **OS entropy + Monocypher integrity.** Monocypher 4.x ships no RNG; the token
  bytes come from `getrandom(2)` with a `/dev/urandom` completion for a short
  read, and **any** entropy failure fails closed (no token minted). Lookup uses
  `crypto_verify32` — constant time — so a timing side channel cannot walk the
  digest. The design note's "Monocypher CSPRNG" shorthand is operationalized
  exactly this way.
- **Bounded.** `BEL_SESSION_CAP` (10,000) slots. At the cap a **revoked** slot is
  reclaimed before any live row is evicted; only then is the **oldest-born** live
  row evicted, so churn is bounded with no unbounded growth path. Rows carry a
  monotonic `born` sequence, role/user/school strings owned by the store, a write
  flag, and an expiry.
- **Lifecycle.** `resolve` returns `""` for a live row, `"expired"` for a row past
  its TTL (deleting it on observation), and `"denied"` for missing/revoked;
  `rotate` mints a fresh token for the same row and revokes the old; `revoke`
  marks the slot so the next observation deletes it (delete-on-expiry).

The threat boundary is honest: the store is process-local and single-threaded
like the rest of the tier; it is not a distributed session service, and it says
so.

### 14.4 The live loop host and the stream reader

- **The host** (`backend/runtime/scheduler.c`, loop-host layer;
  `bel_rt_loop_host_new/feed/pump_live/shutdown/done/state`). Why a host and not
  repeated `bel_rt_loop_run`: a serve process lives across many events, and the
  interpreter's loop folds **one** state over its whole lifetime. The host owns
  the scheduler, inbox, folded state, and variant strings from new to free, and
  runs init **exactly once** — re-running init per event would reset the fold and
  diverge from `belay run`. A queued event's payloads and variant strings are
  **copied** (the caller owns its array only for the duration of the feed; a
  borrowed pointer would dangle on a later pump). `pump_live` is the
  clause-for-clause tail of `bel_rt_loop_run` (§9), so the hosted fold is the
  same fold.
- **The reader** (`cmd/belay/serve.go`, `loopStreamReader` /
  `readLoopStream`). Tails the append-only durable JSONL stream by byte offset,
  parses each line, and admits it through the same inbox the interpreter uses.
  Serve drives it on each tick; `Shutdown` ends the stream, not the listener, so
  routes stay answerable after the loop completes.

### 14.5 Self-confinement and the pinned startup order

`bel_rt_self_confine` (`foreign.c:2040`) applies the same Landlock ruleset the
foreign shim uses **to the serving process itself**. The startup order is pinned
and load-bearing twice (`bel_rt_serve_run` header, serve.c:2057):

1. **bind before confine** — the listener already exists, so the ruleset needs no
   bind-port rule; `accept`/`recv`/`send` are not file operations Landlock
   restricts, so a socket opened before the ruleset keeps working under it (and
   the tier needs no ABI ≥ 4 network rule);
2. **confine before the first accept** — the ruleset is fixed before a single
   request byte is parsed or dispatched, so no handler races the confinement.

The generated route-serve main wires the middle call and **refuses to enter the
loop** if confinement failed. Loopback-only is this unit's policy; the
confinement is the caller's because only it knows the binary path and writable
scratch root.

### 14.6 Serve parity — the results

`TestServeParity` (`backend/serve_parity_test.go`) is the wire-level claim. It
drives the compiled serve and the interpreter's `belay serve` through **real
loopback sockets** and compares canonicalized bytes. Three sequences, each run
against both tiers:

1. `GET /health` → `200 {"status":"ok"}` (public route);
2. `GET /me` with the tier's own minted token → `200 {"status":"ok"}`
   (`Principal<Student>` preflight proven);
3. `GET /me` with a bogus token → `401 {"status":401,"error":"AuthError.denied"}`.

**Result: 3/3 byte-identical.** The canonical form is deliberate and explicit: the
status line is kept byte-identical; `Date` and `Connection` are dropped (Go adds
`Date`, the C loop adds `Connection: close`, and neither is the program's
contract); the surviving header lines are **sorted** because Go and the C
renderer order them differently; the body is kept byte-identical. Status line +
sorted headers + body must match. Cabinet-level response shapes (201 `Location`
validation, 204 no-body, D-RESP error JSON, `nosniff`) are unit-tested in the C
renderer; parity is the integration net over them.

### 14.7 The named limitation

**`identity.login` is not compiled.** The login *route shape* mints through the
session store (14.2), but the full login ceremony stays interpreter-only. The
proven seam is the **session-store primitive** (`bel_rt_session_mint`): both
tiers mint their own opaque token and then serve their own `Principal` route with
it, which is exactly what sequence 2–3 prove at the wire. Rotated-token parity is
proven **per tier** at each tier's own harness rather than across tiers, and this
document says so rather than implying a cross-tier rotation test that does not
exist. The remaining serve gap is the ScratchDB demo tier: a live loop plus a
mapped database is refused with `E_RUNLOOP_RUNTIME` (a second db client would
contend with the loop's own Gym), and real-data C bindings remain future work.

### 14.8 Residual risks specific to C-3, graded

| Risk | Grade | Statement |
|---|---|---|
| Chunked request bodies undecoded | **LOW** | The parser flags `chunked`; the tier does not decode it. A dispatch that accepts chunked bodies would be reading the raw framing. Nothing in the current route inventory accepts chunked; a decoder, when added, is a new audited surface. |
| Single-process session cap | **LOW** | 10,000 slots, process-local, lost on restart. This is the designed shape (D-SESS), not a defect: there is no persistence claim and no cross-process store. |
| Cure53 delta (3.1.1 → 4.0.3) | **LOW** | The pinned line is the audited design fixed forward, but 4.0.3 is not line-by-line Cure53-reviewed (§10). Call sites are limited to BLAKE2b/verify/wipe; no signature or AEAD path is exercised yet. |
| Live loop with mapped DB refused | **INFO** | Refused with `E_RUNLOOP_RUNTIME`, not silently degraded. The refusal is the boundary, and it is named (14.7). |

**Claim boundary for §14.** The serve surfaces above are audited as compiled:
parser binding and bounds, serialized loopback loop, canonical renderer, replay
driver, route dispatch/emission, digest-only session store, copied-payload loop
host, and pinned Landlock ordering. The vendored crypto/parser implementations
themselves are audited **by reference** (§10), not re-derived. `identity.login`
not compiled and cross-tier rotated-token parity not claimed are limitations of
*coverage*, stated here, not soundness holes in what is covered.
