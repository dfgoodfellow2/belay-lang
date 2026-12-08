# C-1 — identity and foreign limits: compiling the sealed mint without a constructor

> **STATUS: DRAFT — NOT APPROVED.** Design note only, written 2026-12-02. No repository change, no vault write, no dotfile touch; nothing under `Personal/belay` was modified and no code was generated. This note is the gate the IT-5 chain names: **no C identity emission, no `bel_rt` principal table, no foreign-spawn port in C-1** until the lead and user ratify §13. It rules the shape; it does not build it.

**Status:** DRAFT — NOT APPROVED (design note, 2026-12-02).
**Repo of record:** `~/Projects/Personal/belay` — cited from read-only recon only.
**Deliverable owner:** implementation-specialist. **Decision owner:** the lead + user.
**Authority read:** `.redteam/it5-runloop-design.md` §13 and §18(d) (the C-tier chain: **C-1 identity/foreign limits → C-2 precise GC → C-3 compiled serve**; "the compiled tier must compile the runloop shape or the service story stays interpreter-tier"); `check/identity.go`, `check/typename.go` (`checkPrincipalType`, `checkPrincipalRole`), `check/runloop.go`; `interp/identity.go`, `interp/identity_core.go`, `interp/gym.go`, `interp/foreign.go`, `interp/value.go` (`PrincipalValue`), `interp/arena.go` (the monotonic-id exhaustion precedent); `backend/emit.go`, `backend/channels.go`, `backend/runtime/belay_rt.h`, `backend/runtime/runtime.c`; `testdata/identity/auth_core.belay`; `.belay-audit`; `.redteam/identity-arc-design.md`; `.redteam/memory-arc-design.md`; `.redteam/pass7/pass7-a-consolidated.md` (P7-013, P7-015) and `pass7-b4-design-lane.md` (P7-B4a); the 2026-12-02 user walkthrough (the six-spine).

---

## 0. The frame in one page

The C backend refuses identity-bound programs today. `backend/emit.go` refuses a `Principal` entry parameter ("the C backend cannot bind a Principal", `emit.go:181–187`) and refuses every `foreign` declaration ("foreigns run via the sandboxed harness; C backend v1 supports pure Belay only", `emit.go:150–156`). Every runloop is identity-bound by construction (one mint per event), so **every runloop is `E_BUILD` today**. That is a fact, not a bug, and IT-5 §13 ruled it honest.

C-1 is the first link of the chain that makes it stop being honest. Its job is narrow and stated: **compile the sealed mint, the Principal operations, and subprocess foreigns, so the C tier can mint and validate identity without inventing a constructor.** It does not compile the runloop shape (C-3), it does not add a collector (C-2), and it does not put an in-process foreign ABI in the TCB (a later tier).

**Five positions this note takes, and one that is the user's:**

1. **The TCB changes, and the note says so out loud.** Compiling identity moves the trusted base from "the emitted code is pure data, memory-safe by construction" to **`belay_rt` + the compiler**. The claim that replaces the old one is **"a small audited runtime behind four nets."** That is the explicit user decision (§13, fork α); this note argues option (a) and refuses (b) and (c).
2. **A Principal in C is an opaque handle into a runtime-held table.** Minting appends and returns the index; use is a runtime function; no constructor exists at the checker, the emitter, or the runtime's public surface. `E_IDENTITY_FORGE` holds **by representation**, not by a check that can drift.
3. **Foreigns stay subprocess-first.** The safety default (out-of-process, harness-enforced bounds, `Tainted` in) survives compilation unchanged; the interpreter's harness contract is **identical** across tiers. In-process C-symbol foreigns stay audited-trusted-only, a later tier.
4. **The minimal un-refusal is mint + Principal ops + subprocess foreigns.** Channels, tasks, routes-as-entry, `fs_root` worlds, and runloops stay refused; each is mapped to its chain position by name (§6).
5. **Parity extends, and no GC lands.** The differential corpus gains identity programs (byte-identical output, mint receipts included); `malloc`-never-free stays, fuel-bounded, and C-2 is the next link (§8, §10).

**What is not decided here:** the collector (C-2), compiled serve and the runloop emission (C-3), in-process foreign ABI, sessions/cookies (C-3/attested), `fs_root` confinement for the compiled program's own I/O, and any change to the memory-arc's "no manual per-object free" rule for application code.

---

## 1. The mandate, quoted, and the exit criterion

### 1.1 The chain row for C-1 (IT-5 §13.1, verbatim)

> **C-1 — identity/foreign limits** | The compiled sealed mint; the identity core in C; foreign trust/bounds in compiled code; the `E_BUILD` list shrinks to genuine gaps; the clone/retention audit extends to anything a loop stores (the P7-021 lesson: a new pointer-bearing value must be added to the retention clone before a site can store it) | A runloop cannot run compiled without per-event mint; compiling a loop that cannot mint would either miscompile identity or silently drop it | **A compiled route + loop mints a Principal, checks `live(p)` at the event's recorded clock, and refuses a forged/expired one; the differential fixture matches the interpreter**

The exit criterion is the whole note in one sentence. C-1 is done when a compiled program can **mint**, **check role/liveness at the recorded authority step**, **refuse a forged or expired principal**, and the interpreter and C produce the same bytes for the same input. The runloop itself is C-3; C-1 needs only enough shape to exercise the mint.

### 1.2 The requirement statement (IT-5 §13.2)

> **The compiled tier must compile the runloop shape or the service story stays interpreter-tier.** A C backend that refuses loops is honest; a C backend that accepts a loop and cannot mint, cannot drain, or leaks per event is a miscompile.

C-1 removes the "cannot mint" clause. It does not touch "cannot drain" (C-3) or "leaks per event" (C-2). A C tier after C-1 is still not a service tier; it is an identity-capable *program* tier.

---

## 2. Ruling 0 — the TCB shift is real, named, and managed (the explicit user decision)

**RULING.** Compiling identity changes the trusted computing base. The old claim — *"the compiled program is memory-safe by construction"* — was true because emitted C was a pure, pointer-free data fragment over a `malloc`-never-free runtime and the interesting authority lived in the interpreter. The moment `belay_rt` holds a principal table and spawns foreign processes, the claim is no longer free. **The new claim is: "a small audited runtime behind four nets."** It is adopted explicitly, not inherited.

### 2.1 The claim, before and after

| | Before C-1 | After C-1 |
|---|---|---|
| What must be trusted | the emitted C + the language's absence of pointers/aliasing | `belay_rt` + the compiler (emitter + checker) |
| The safety claim | "memory-safe by construction" | "small audited runtime + four nets" |
| Where identity lives | the Go interpreter (`PrincipalValue`, `principalForRole`) | `belay_rt`'s principal table; the interpreter keeps the reference implementation |
| The failure mode the claim must cover | none new (pure data) | a runtime bug in the table, the mint, or the spawn protocol |
| The honesty obligation | — | the TCB is **named in the docs**, **audited on a schedule**, and **covered by the differential net** |

### 2.2 The four nets, defined (so the phrase has content)

The new claim is only meaningful if "four nets" is a list, not a slogan. This note defines them:

| Net | What it catches | Where it lives |
|---|---|---|
| **1. The static checker** | programs that would forge, launder, or mis-scope identity — `E_IDENTITY_FORGE`, `E_NO_IDENTITY`, `E_TYPE` on a bare `Principal`, the sealed-constructor refusal, the foreign-return refusal | `check/identity.go`, `check/typename.go`, unchanged by C-1 |
| **2. Runtime guards** | handle validity, `live(p)` at the authority step, fuel exhaustion, field-claim guards, region bounds, foreign timeout/bounds | `belay_rt` (new surface) + existing guards |
| **3. The differential net** | the C runtime and the interpreter disagreeing on any observable byte | `backend/differential_test.go`, extended to identity (§8) |
| **4. Sanitizers and audit** | memory errors in `belay_rt` (ASan/UBSan on every build and test), and the human review of the runtime's new surface | CI + `docs/` audit artifact |

Net 1 is the language's existing story and is the reason net 2 can be small. Net 3 is the reason net 4 can be honest: a runtime bug that changes behavior is caught before it is trusted.

### 2.3 The fork table

| | Option | What it buys | What it costs | Verdict |
|---|---|---|---|---|
| **(a)** | **Name the shift and manage it**: audit `belay_rt`, ASan always, the differential net covers the runtime, small-by-discipline — the SQLite amalgamation model | a service-capable compiled tier in a bounded amount of work; the TCB is explicit and reviewed; no new toolchain | the audit is a standing obligation; `belay_rt` must stay small enough to audit (a design constraint, not a hope) | **Recommended** |
| **(b)** | **Don't compile identity**: keep `E_BUILD`; the service story stays interpreter-tier | zero new TCB; zero audit burden | the compiled tier can never serve a runloop, a route with a principal, or a `db`-scoped program; the whole C-tier chain is dead on arrival | **Refused — this is the "dead" branch** |
| **(c)** | **Rewrite `belay_rt` in Rust** | memory safety for the runtime by construction; a modern toolchain | months of work; a second toolchain and build system; FFI at the C boundary re-introduces an unsafe seam; no real gain over (a)'s audits for a runtime this small | **Refused — cost without a matching risk reduction** |

**Why (a) is the SQLite model and not an excuse.** SQLite is the existence proof that a C library can be a trusted base when it is (i) small, (ii) exhaustively tested by a differential oracle, (iii) fuzzed and sanitizer-clean, and (iv) audited. C-1's runtime is far smaller than SQLite: a table, a mint, a live-check, a spawn protocol. The discipline is what makes the claim true, and the note makes the discipline a deliverable (§8.4), not a vibe.

**The refusal stated once:** option (b) is refused because it makes the C tier permanently unable to run the language's own flagship flow. Option (c) is refused because rewriting the runtime does not remove the need to audit the *compiler's* mint emission and the *foreign protocol* — the two places where the interesting bugs are — and it adds a toolchain the project does not need. The TCB is a budget, not a religion; (a) spends it where the risk is.

---

## 3. Ruling 1 — a Principal is an unforgeable runtime handle (the seL4 capability trick)

**RULING.** In compiled C, a `Principal<R>` is an **opaque integer handle into a runtime-held table**. Minting appends a row and returns the index. Every operation on a principal is a runtime function. **No constructor exists at the checker, the emitter, or `belay_rt`'s emitted surface.** `E_IDENTITY_FORGE` therefore holds *by representation*: generated C has no expression that produces a `bel_principal`.

### 3.1 Why a handle, not a struct, not a struct+MAC

| Representation | Forgery surface | Verdict |
|---|---|---|
| **Plain struct by value** (`{role, user, school, write, exp}`) | a program that can write bytes can write a principal; C has no way to keep app code from building the struct if the emitter ever lets a literal through; the checker refusal becomes the *only* guard | **Refused — forgery by bytes** |
| **Struct + MAC** (fields plus a signature over them) | the key must live somewhere; a leaked key forges every principal; the verification is a second crypto surface in the TCB; "where is the key" becomes an ambient-authority question | **Refused — key-leak weakness, larger TCB** |
| **Handle into a runtime table** | a program can hold an integer, but it cannot make the table contain a row it did not earn; a guessed index either names a real row (which the program had no way to obtain as a `Principal` value) or is rejected; the only writer is the runtime | **Adopted** |

This is the seL4 capability trick: a capability is an index into a kernel-owned CNode; user code cannot forge one because it cannot write the table, and the kernel validates the index on every invocation. Belay's `bel_principal` is the same shape at user level.

### 3.2 The exact C shape

```c
/* belay_rt.h — the identity surface. `bel_principal` is opaque: an index into
 * the gym's table. 0 is "no principal" (Guest). Indices start at 1 and are
 * monotonic within a process; they are never reused. */
typedef struct { uint32_t idx; } bel_principal;

typedef struct {
    const char *role;       /* interned role name, e.g. "Student" */
    const char *user;       /* subject id from the seed table or evidence */
    const char *school;     /* "" when the role has no school */
    uint8_t     write;      /* the CSRF write bit */
    int64_t     expires_at; /* harness-clock millis; 0 = no expiry */
} bel_principal_row;

/* Added to struct bel_gym: */
bel_principal_row *principals;
uint32_t           nprincipals;
uint32_t           capprincipals;
uint32_t           principal_next;      /* monotonic; starts at 1 */
int                principal_exhausted; /* latched, fail-closed */

/* THE ONLY WRITER. Called by the entry binder and the identity capability;
 * never emitted from application code (the emitter has no symbol for it). */
bel_principal bel_rt_principal_mint(bel_gym *g, const char *role, const char *user,
                                    const char *school, int write, int64_t expires_at);

/* Readers emitted from app code. Each validates the index (bounds + row alive)
 * and fails closed with E_IDENTITY_INVALID on a bypassed handle. */
int         bel_rt_principal_live(bel_gym *g, bel_principal p, int64_t now, int line, int col);
int         bel_rt_principal_has_role(bel_gym *g, bel_principal p, const char *role, int line, int col);
const char *bel_rt_principal_role_name(bel_gym *g, bel_principal p, int line, int col);
int         bel_rt_principal_write(bel_gym *g, bel_principal p, int line, int col);
const char *bel_rt_principal_user(bel_gym *g, bel_principal p, int line, int col);
const char *bel_rt_principal_school(bel_gym *g, bel_principal p, int line, int col);
```

- **`mint` is the only function that appends.** It is linked into the binary but is not part of the language's callable vocabulary: no Belay identifier resolves to it, so no emitted call site exists. The entry binder and the `identity` capability in `belay_rt` call it; application functions receive a `bel_principal` only as a parameter or a call result.
- **`live` reads the harness clock** (`now` is the recorded authority step), not a wall clock. `expires_at == 0` means "no expiry" (the gym's `principalForRole` shape). A nonzero `expires_at` is compared with `now > expires_at`, exactly `interp/gym.go`'s `nowMillis` comparison.
- **Role check is a belt over the type.** The checker already prevents a `Principal<Teacher>` where a `Principal<Student>` is required. `has_role` is the runtime net for a bypassed checker or a union narrowing; it is cheap and it is one of the four nets.
- **`E_IDENTITY_INVALID`** is the runtime diagnostic for a handle that does not name a live row. It is a *bypassed checker or corrupted state* diagnostic, not a user-level auth error — the same distinction `interp/identity.go:104–106` makes (`AuthError` is a value; a corrupted session handle is a runtime fault).

### 3.3 No constructor at any layer

| Layer | The constructor would be | Why it does not exist |
|---|---|---|
| **Checker** | `Principal<R>(...)` | `sealedIdentityCtor` (`check/identity.go:41–51`) refuses it with `E_IDENTITY_FORGE`; `Principal` is a known head with checked args (`check/typename.go:250–279`) |
| **Emitter** | a C expression building a `bel_principal` | there is no AST node for a principal literal; the emitter's only `Principal` handling is a parameter type and a call result, both passed through |
| **Runtime (emitted surface)** | `bel_rt_principal_mint` reachable from app code | the symbol is not in the language's name table; the emitter never emits a call to it from a function body; only the runtime's own entry binder and identity capability call it |
| **Foreign seam** | a foreign returning `Principal` | refused at check (`E_IDENTITY_FORGE`, identity does not cross the seam); the runtime's foreign decoder returns a `bel_val` tagged `Tainted`, never a `bel_principal` |

Four layers, zero constructors. `E_IDENTITY_FORGE` is not a rule that must be remembered; it is a consequence of there being nothing to call.

### 3.4 Handle lifecycle

- **Per process, in memory.** One table per `bel_gym`; one gym per process. A restart forgets every handle, exactly the D-SESS rule the interpreter's session store already follows (`interp/identity.go:229–232`: "A restart forgets every session").
- **Monotonic, no reuse within a run.** `principal_next` increments; a freed/expired row is marked dead, not recycled. This is the same rule `interp/arena.go:50–60` already uses for region ids, and for the same reason: a stale handle must be *rejected*, not silently rebound to a new authority. (Index reuse is a C-3 design question — §13, fork β.)
- **Bounded by fuel.** Every mint charges fuel, exactly as interpreter allocation does. A program cannot mint unboundedly: the fuel budget is the bound, and exhaustion is `E_FUEL` (fail closed), not an unbounded table.
- **Exhaustion is latched and fail-closed.** With a `uint32_t` index starting at 1, the space is 2³²−1 handles. On the increment that would wrap, `bel_rt_principal_mint` sets `principal_exhausted` and returns the zero handle; the caller reports `E_IDENTITY_EXHAUSTED` (exit 4). No wraparound, ever. Fuel makes this unreachable in a normal run; the latch is the belt for a runtime bug.
- **On process exit** the OS reclaims the table. In C-3 the table **is** the session store (per-process, in-memory, forgotten on restart), so C-1's lifecycle is the C-3 session lifecycle with the transport adapter deferred.

### 3.5 Determinism, and what "the gym's seeded determinism maps to it" means

- The seed table is a **constant**, not seed-derived: the compiled runtime carries the same five `SeedUser` rows in the same declaration order as `interp/identity.go:32–40`. `--seed` changes the scratch DB and the random stream, never the user table.
- `principalForRole(role, write)` picks the **first** seeded user with that role; the C entry binder does the identical linear scan. Two runs, same role, same handle contents.
- Session ids are a per-run monotonic counter in the interpreter; in C the handle index is the same counter. A diff of two runs' mint receipts is empty.
- **No wall clock in C-1.** The authority step is the recorded logical step (`demoEpoch + reqSteps·1000 ms`), and it is an *input*, recorded with the event. `clock.now`/`time.now` and any host clock stay out of the identity path. Sessions and cookies are C-3/attested and are not part of C-1.

---

## 4. Ruling 2 — foreigns stay subprocess-first; the contract is identical across tiers

**RULING.** C-1 ports the **out-of-process harness**, not an in-process ABI. A compiled Belay program calls a foreign by spawning the pinned executable, writing one line-delimited JSON request to its stdin, reading one JSON response from a capped stdout, enforcing the declaration's bounds and timeout, and decoding the result as a **`Tainted`** value. The interpreter's contract (`interp/foreign.go`) is the specification; C-1 implements it byte-for-byte.

### 4.1 Why subprocess-first is the ruling, not a fallback

The safety story for foreigns is: *the foreign's code never runs in the program's address space; the harness owns the process, the environment, the filesystem view, and the clock.* Compiling the program must not weaken that. An in-process C-symbol foreign would put the foreign's bug into `belay_rt`'s address space and its trust into the TCB — exactly the coupling the current design avoids. Subprocess-first means C-1's TCB grows by a *spawn protocol*, not by every foreign's code.

**The honest latency note.** A fork/exec plus a JSON round-trip is on the order of milliseconds per call. That is fine for the Apsis-class workload (one LLM/auth call per turn, one DB write per event). It is not fine for a hot loop calling a foreign per iteration; that case is the **audited in-process tier's** future, named and deferred (`interp/foreign.go:64–67` already says "generic in-process trusted foreigns … are future work"). C-1 does not pretend the subprocess is fast; it says the safety is worth the milliseconds for this workload.

### 4.2 The contract, ported clause by clause

| Clause | Interpreter (`interp/foreign.go`) | C-1 (`belay_rt`) |
|---|---|---|
| **One request per invocation** | `foreignRequest{op, fn, args}` + `\n` on stdin | same struct, same JSON, same newline |
| **One response** | `foreignResponse{ok, result, error}` from stdout | same decode, same `UseNumber` equivalent (a decimal scanner that preserves `int64`) |
| **Argument marshalling** | positional by declared parameter name; JSON scalars/arrays/objects; a capability cannot cross (`E_FOREIGN`) | same; a `bel_cap`/`bel_principal` at the seam is `E_FOREIGN` |
| **Result decoding** | `unmarshalForeignValue`; an object becomes a `Row` | same; the value is tagged `Tainted` at the boundary |
| **Timeout** | `DefaultForeignTimeout = 5s`, `--foreign-timeout` override; kill on expiry | `bel_gym.foreign_timeout_ms` (declaration/default); `SIGKILL` on expiry; `E_FOREIGN` |
| **Output caps** | stdout 1 MiB, stderr 64 KiB | same constants; a capped read that fails closed |
| **Scratch cwd** | fresh `os.MkdirTemp`, `HOME`/`TMPDIR` inside it, minimal env | fresh mkdtemp, same minimal env, `chdir` in the child |
| **Binary pin** | resolve, then SHA-256 the resolved path before exec (`ExpectedBinaryHash`) | same: hash the resolved path immediately before `execve`; mismatch is `E_FOREIGN` |
| **Sandboxed tier** | `unshare -r -n` + Landlock shim (`ForeignSandboxArg`) | same wrapper; the C binary gains the hidden shim mode (or a tiny `belay-rt-sandbox` helper) |
| **Trusted tier** | same protocol, no namespace wrapper, env allowlist | same; the trusted env allowlist is a harness table, names recorded, values never |
| **Degradation** | no `unshare`/Landlock → run out-of-process, record the loud line | same: never claim hermeticity it does not have |

### 4.3 `Tainted` in

The checker already makes `Tainted<T>` the only thing a foreign argument/return may be where identity or authority is involved. C-1 adds the runtime half: **a value returned by a foreign carries a taint bit and cannot be consumed by the mint.** The mint lives inside the `identity` capability, which is the audited sink: it receives `Tainted<String>` credentials, calls the foreign, and is the only code allowed to turn a verified `AuthEvidence` row into a `bel_principal`. App code can hold a tainted value, print it, or pass it to another tainted sink; it cannot mint from it.

This is the same taint discipline `identity-arc-design.md` §2.10 states ("the foreign returns evidence, not identity"), now enforced at the compiled runtime boundary rather than only at check.

### 4.4 Refused alternatives

- **In-process C-symbol foreigns in C-1** — refused: puts foreign code in the TCB, and the safety default (out-of-process) is the thing that must survive compilation. Deferred to an audited tier.
- **A shared library / `dlopen` foreign** — same refusal: the program's address space is the TCB; `dlopen` is `E_BUILD`.
- **A persistent foreign process (one spawn, many calls)** — refused for C-1: it changes the "stateless by construction" contract (`foreign.go:36–37`) and introduces a lifecycle the accounting does not record. A future design may add it with explicit session semantics.

---

## 5. Ruling 3 — what un-refuses, and the `E_BUILD` list after C-1

**RULING.** C-1 removes exactly three refusals: the `Principal` entry parameter, the `foreign` declaration, and (as a consequence) the identity capability's compiled path. Everything else the C backend refuses today stays refused, and the note names each with the chain position that will close it.

### 5.1 The un-refused set (the compiled RUN-5 demo)

```
mint (entry binder / identity capability)
  + Principal ops (live, role, write, scoped-user)
  + subprocess foreigns (sandboxed and trusted)
```

This is the **compiled RUN-5 identity demo**: a program with a `Principal<Student>` entry, a `live(p)` check, and one foreign call — the flagship law's worked example in machine code (§9).

### 5.2 The refusal set after C-1, mapped

| Still refused in C-1 | Today's site | Why it stays | Chain position |
|---|---|---|---|
| **Channels** (`chan`, `Chan*`) | `emit.go:114–121`, `channels.go` | the deterministic FIFO/rendezvous substrate has no C counterpart; emitting a stub would break parity | **Not on the C-tier chain** — a future concurrency design; interpreter-tier until then |
| **Tasks** (`task`, `TaskStatus`, `Spawn*`) | `emit.go:127–134`, `channels.go` | the seeded pick/pump/join has no C counterpart | **Not on the C-tier chain** — future concurrency design |
| **Routes as entry** | `emit.go:18–21` (emits functions, not route entry points) | the accept loop, request binder, and transport are serve-tier | **C-3** (compiled serve) |
| **`fs_root` worlds** | `emit.go:139–147` | the *program's own* fs calls are unconfined in C; the foreign child's Landlock ruleset does not confine the parent. Porting the foreign shim does not close this | **C-1.5 / C-3** — a compiled-program fs-confinement batch (shares the Landlock work, but is a distinct claim) |
| **Runloops** | `check/runloop.go` exists; no C emission | identity is only the first prerequisite; drain, state thread, stream reader, and the derived table are C-3 | **C-3** |
| **`serve` / `--listen`** | serve is interpreter-only | long-running memory (C-2) and the accept loop (C-3) | **C-3**, after C-2 |

**The sharp distinction the note insists on:** confining a *foreign child* with Landlock (a C-1 deliverable) is not confining the *compiled program's* fs. The former is a subprocess bound; the latter is the program's own authority. C-1 does the former and keeps refusing `fs_root`; saying otherwise would silently widen authority, which is the exact failure `emit.go:139–147` was written to prevent.

### 5.3 The diagnostic evolution

| Code | Before C-1 | After C-1 |
|---|---|---|
| `E_BUILD` "cannot bind a Principal" | every `Principal` entry | **gone** — the entry binder mints |
| `E_BUILD` "foreign declarations are not supported" | every `foreign` | **gone** — the subprocess harness is ported |
| `E_BUILD` "channels are interpreter-only" | any channel use | unchanged |
| `E_BUILD` "tasks are interpreter-only" | any task use | unchanged |
| `E_BUILD` "real-fs worlds are interpreter-only" | any `fs_root` | unchanged |
| `E_IDENTITY_INVALID` (new, runtime) | — | a bypassed/corrupted handle at a Principal op |
| `E_IDENTITY_EXHAUSTED` (new, runtime) | — | the 2³²−1 handle latch |
| `E_IDENTITY_FORGE` | check-time | unchanged, and now *also* true by representation |

---

## 6. Ruling 4 — parity extends: identity programs join the differential corpus

**RULING.** The differential corpus gains identity fixtures. For each, `belay run` and the compiled binary must produce **byte-identical stdout**, including mint receipts. The gym's determinism carries; no wall clock enters C-1.

### 6.1 The parity fixtures

| Fixture | Exercises | Assertion |
|---|---|---|
| `identity_entry.belay` | `fn main(p: Principal<Student>, db: DbCapability) -> Int`; prints role, user, `live(p)` | byte-identical, mint receipt included |
| `identity_expired.belay` | a principal minted with `exp = step + N`, then `live(p)` after `N` authority steps | identical `AuthError.expired` value and receipt |
| `identity_bind_core.belay` | the trusted `go.auth_core` fixture: `identity.bind(evidence)` → foreign → evidence → mint | identical row, identical principal, identical bytes (requires the pinned binary) |
| `foreign_ping_c.belay` | the sandboxed `foreign ping() -> Bool` | identical value and identical harness preamble line |
| `identity_forge_negative.belay` | `Principal<Student>(...)` | `check` refuses with `E_IDENTITY_FORGE` in both tiers; no C is emitted |

### 6.2 The mint receipt, defined

C-1 introduces a receipt so "the mint is observable" is testable. It is a canonical line, emitted at mint in **both** tiers:

```
mint: h=3 role=Student user=s1 school= write=0 exp=0
```

- Fields: handle index, role, user, school, write bit, expiry. No secret, no token, no wall time. It is evidence, not a bearer credential — the same rule IT-5 §11.1 states for the loop's per-event receipt.
- **Gated**: emitted in the gym/run tier when identity is exercised; a non-identity program emits nothing, so existing goldens do not churn. Interp gains the line in the same batch, and the identity fixtures are extended to expect it.
- **Canonical**: fixed field order, empty string rendered as empty (not `""`), integers decimal, no padding. Both renderers share the shape; a diff is a parity break.

### 6.3 ASan and the new surface

- The runtime's new surface — the principal table, the mint, the handle readers, the spawn protocol — runs under **ASan + UBSan** in CI, on every identity and foreign fixture.
- **Leak reporting is scoped.** `belay_rt` is intentionally `malloc`-never-free in C-1 (ruling 5), so LeakSanitizer will report the table and the mint's strings. The ASan policy is therefore: **no invalid access, no use-after-free, no out-of-bounds, no uninitialised read**; leaks are asserted against a small, reviewed budget, and the `detect_leaks=0` switch is documented with the reason. A leak that grows *per event* is a finding (it is the C-2 trigger); a leak that is the table's steady-state is expected.
- The subprocess is not instrumented by the parent's ASan; the harness's caps and timeout are its guards. A fuzzed foreign protocol (malformed JSON, huge output, no output, non-zero exit) is part of the ASan suite.

---

## 7. Ruling 5 — no GC in C-1; `malloc`-never-free stays, fuel-bounded

**RULING.** C-1 does not add a collector. The runtime stays `malloc`-never-free, and the bound stays fuel: a compiled program is a short-lived process whose total allocation is bounded by its fuel budget and its declared bounds. C-2 is where memory management changes, and its trigger — a long-running compiled server — is C-3's shape, not C-1's.

### 7.1 Why this is coherent, not a dodge

The existing C runtime's claim (`runtime.c:14–16`, `belay_rt.h:11`) is "a compiled Belay program is a short-lived process with a fuel bound." C-1 does not break that: it adds a table whose size is bounded by the number of mints, and mints are bounded by fuel. A program that mints a million principals has spent a million fuel steps and is, by construction, a program that asked to do a million things. The bound is honest for `run`; it stops being honest for `serve`, which is exactly why C-2 precedes C-3.

### 7.2 What C-1 must *not* do to the C-2 design

- Do not add a per-object free in the principal table. It would be a second memory discipline (regions are the first) and would prejudge C-2.
- Do not hide the leak in a destructor or an `atexit` sweep that looks like a collector. The table is per-process; the OS reclaims it; that is the stated model.
- Do keep the value representation **precise** (the tagged `bel_val` union already is), so C-2's tracing collector — if chosen — has an easy input.

---

## 8. Mechanics

### 8.1 The handle table, concretely

```c
bel_principal bel_rt_principal_mint(bel_gym *g, const char *role, const char *user,
                                    const char *school, int write, int64_t expires_at) {
    if (g->principal_exhausted || g->principal_next == UINT32_MAX) {
        g->principal_exhausted = 1;
        return (bel_principal){0};               /* caller raises E_IDENTITY_EXHAUSTED */
    }
    if (g->nprincipals == g->capprincipals) {
        uint32_t cap = g->capprincipals ? g->capprincipals * 2 : 8;
        /* bel_xrealloc is new; bel_xmalloc/bel_xcalloc exist today. */
        g->principals = bel_xrealloc(g->principals, cap * sizeof *g->principals);
        g->capprincipals = cap;
    }
    uint32_t idx = g->principal_next++;
    g->principals[g->nprincipals] = (bel_principal_row){
        .role = bel_xstrdup(role), .user = bel_xstrdup(user),
        .school = bel_xstrdup(school), .write = (uint8_t)(write != 0),
        .expires_at = expires_at,
    };
    g->nprincipals++;
    return (bel_principal){idx};
}
```

- The row array and `principal_next` are the whole state. `idx == 0` is Guest and is never minted.
- Readers index `p.idx - 1` after checking `1 <= p.idx <= nprincipals`; a dead row is one whose `role == NULL` (expiry marks it dead on observation, mirroring `ResolveSessionAuth`'s delete-on-expiry).
- The string copies are the one place C-1 allocates per mint; they are part of the reviewed leak budget (§6.3).

**The entry binder** mirrors `Gym.PrincipalFor` (`gym.go:233–236`): resolve the declared role, find the first seeded user, mint with `write` from the annotation's second argument and `expires_at = 0`.

**The identity capability** mirrors `callAuthCore` + `principalFromEvidence` (`interp/identity_core.go`): call the foreign, read the `AuthEvidence` row, and on `status == "ok"` mint with the evidence's role/subject/expiry. The evidence's `scope` → school uses the same `schoolFromScope` rule.

### 8.2 The subprocess harness, concretely

```c
/* One call. `decl` is the compiled foreign declaration (name, params, bounds,
 * trust, binary_sha256). Returns a bel_val tagged Tainted, or raises E_FOREIGN. */
bel_val bel_rt_foreign_call(bel_gym *g, const bel_foreign_decl *decl,
                            bel_val *args, int nargs, int line, int col);
```

Sequence, identical to `Harness.Call`:

1. Resolve the binary; if a `binary_sha256` pin exists, hash the **resolved path** and compare, `E_FOREIGN` on mismatch.
2. `mkdtemp` a scratch dir; `chdir` the child into it.
3. Marshal args positionally by the declared parameter names to one JSON line; a capability/principal at the seam is `E_FOREIGN`.
4. Build argv: `[unshare -r -n] [<self> --belay-foreign-sandbox <scratch>] <binary>` for the sandboxed tier (the `unshare` and shim segments are present only when the enforcement plan says so); the trusted tier is `<binary>` with the explicit env allowlist.
5. `execve` with the minimal environment; write the request; read capped stdout/stderr; enforce the timeout with `SIGKILL`.
6. Decode one JSON object; `!ok` is `E_FOREIGN`; decode the result and **set the taint bit**.
7. Record the harness preamble lines exactly as `Harness.Records` does (tier, net, fs, timeout, bounds, accepted risks, binary pin, warnings).

**Bounds are declaration data compiled into the binary** (timeout, net, fs, stdout cap). The sandboxed tier's net/fs isolation is *enforced* via `unshare`/Landlock; the trusted tier's is *declared* and recorded. Degradation is loud, as in the interpreter.

### 8.3 The ASan run of the new surface

A dedicated `make asan-identity` target compiles `belay_rt` + the identity/foreign fixtures with `-fsanitize=address,undefined`, runs the interpreter and the C binary, diffs stdout, and asserts the sanitizer log is clean except the reviewed leak budget. This is net 4 of the four nets (§2.2) made executable.

### 8.4 The audit artifact

C-1 ships a short `docs/IDENTITY-RUNTIME-AUDIT.md` (a future build deliverable, named here): the table, the mint, the readers, the spawn protocol, the four nets, and the explicit list of what the TCB now includes. The note's claim "small audited runtime" is only true if the audit exists; naming it as a deliverable is the discipline.

---

## 9. Worked example — the Apsis login shape, compiled

### 9.1 The source

```belay
role Student
scope Student(id: Int) for Student

type AuthEvidence {
  status: String
  subject: String
  role: String
  scope_value: String
  expires_at: Int
  token: String
}

foreign trusted go.auth_core
  bounds fs.ro(.auth_keys), net.to(.oidc_jwks)
  (op: String, id: Tainted<String>, secret: Tainted<String>) -> AuthEvidence
  accepted_risk: argon2_tuning, clock_skew, jwks_cache_age, session_store_latency

fn main(p: Principal<Student>, identity: IdentityCapability, out: PrintCapability) -> Int
  requires live(p)
{
  # role check is a runtime belt over the type; the checker already typed p
  out.print("role: " ++ role_of(p))
  # the audited subprocess call: evidence in, evidence out (never a Principal)
  let ev = identity.bind("student@demo.belay")
  when ev {
    when ok(e)  { out.print("bound: " ++ subject_of(e)) }
    when err(x) { out.print("bind failed") }
  }
  0
}
```

*(The exact Belay spelling of `role_of`/`subject_of` is illustrative; the shape is the point. The real fixture uses the existing `--as`/bind forms.)*

### 9.2 What compiles to what

| Belay | Compiled C |
|---|---|
| `p: Principal<Student>` entry param | the binder calls `bel_rt_principal_mint(g, "Student", seed_user_for_role("Student"), "", 0, 0)`; the function receives `bel_principal p` |
| `requires live(p)` | `if (!bel_rt_principal_live(g, p, g->steps, line, col))` fails the same `requires` guard the interpreter enforces (the failed-contract door); on a route the transport maps it to the documented `AuthError.expired` value |
| `role_of(p)` | `bel_rt_principal_role_name(g, p)` (a reader; role is already typed) |
| `identity.bind("student@demo.belay")` | `bel_dispatch(g, identity_cap, "bind", args, ...)` → the runtime capability calls `bel_rt_foreign_call` for `go.auth_core`, reads the evidence, and on `status=="ok"` mints a second principal in the table |
| `when ok(e) { subject_of(e) }` | a row field read over the decoded evidence; the value is `Tainted` until the runtime capability consumes it |
| `out.print(...)` | the existing `bel_dispatch` print family |

### 9.3 The bytes

```
mint: h=1 role=Student user=s1 school= write=0 exp=0
role: Student
mint: h=2 role=Student user=s1 school=Student(s1) write=0 exp=1767225600000
bound: s1
```

Same bytes from `belay run` and the compiled binary. `h=2`'s `exp` comes from the evidence row and is compared against the recorded authority step, never a wall clock. The **session/cookie adapter that would resolve a real login is C-3**; C-1 proves the mint, the role check, and the foreign call, which is the exit criterion.

### 9.4 The flagship law, in machine code

The law is "identity enters at a parameter and is checked, never constructed." In the compiled program there is no expression that builds a principal; the only construction is `bel_rt_principal_mint`, called by the binder and the audited capability; the only use is a reader that validates the handle. A corrupt index is `E_IDENTITY_INVALID`; a forged source is a checker refusal; a tainted foreign result cannot reach the mint. The law is not enforced by a comment; it is enforced by the absence of a constructor.

---

## 10. C-2 preview — precise GC, and the prior question

*(Carried forward in substance from the 2026-12-02 direction; this is a preview, not the C-2 design note.)*

### 10.1 The genuine fork

C-2 is a fork between **precise tracing GC in `belay_rt`** and **Perceus-style reference counting in the codegen**. The second is the lean:

- **Perceus** (Reinking, Xie, de Moura, Leijen, *PLDI 2021*) is precise RC with **last-use drops** and **deterministic value reuse**; it compiles to plain C with **no runtime GC**, has lower measured memory than a tracing GC on the Koka benchmarks, and has **no pauses**.
- It **shrinks the TCB**: memory management moves into the compiler (a thing already audited) instead of adding a collector to the runtime (a new thing to audit).
- It is **determinism-native**: drops happen at statically known points, so replay stays byte-identical — exactly the property C-1's differential net and IT-5's replay equation require.
- It **matches the fold-shaped loop state**: the runloop's threaded state is rebuilt and dropped at known transitions; reference counts follow the data, not a heap scan.

**The memory-arc tension, resolved.** `memory-arc-design.md` refuses **manual per-object free** in the *application surface* because it needs a liveness proof the language cannot give. Perceus is not that: the application never writes `free`; the compiler inserts the drops from a static analysis. The refusal was of a user operation; Perceus is a compiler transformation. The note records the distinction so a later reader does not think C-2 contradicts the memory arc.

### 10.2 The RC↔arena interaction ruling (C-2 prerequisite)

Before the fork can be ruled, the two-pool boundary must be pinned. C-2's RC does not replace the arena; it must coexist with it, and the exact coexistence rule is written here from verified recon.

**The interpreter's actual shape (documented fact).** Arenas are **not** a separate raw-byte allocator. `interp/arena.go` implements a registry (region id / quota / used / alive) plus `ArenaValue{ID, *Gym}`; `alloc(sz)` returns a **non-indexable** `RegionBufValue{ID, Size}` — a *size witness*, not a writable buffer; `copy(v)` returns `RegionValue{ID, Inner: cloneValue(v)}` — a **deep clone on the copy boundary** (`interp/value.go:64`). Region values *are* Go values in the GC graph, wrapped with a region id; `unwrapRegion` checks liveness. Separation is therefore **by copy-on-boundary**: `check/region.go` refuses escape/container/return/store sites (`E_REGION_ESCAPE`, `E_REGION_CONTAINER`, `E_REGION_DEAD`). The memory-arc doc states the arena is "a contract and a diagnostic surface, not a speedup" in the interpreter. `PrincipalValue` is trivially copyable (no pointers), so it crosses cleanly.

**The compiled tier's two-pool mechanics (documented fact).** `bel_val` carries `bel_arena *region` (`NULL` = GC tier / `malloc`-never-free; non-`NULL` = region-owned); constructors take an explicit arena; `bel_arena_copy` → `bel_copy_value` deep-copies into the arena; `bel_arena_free` resets the bump block with **no per-object free**.

**Three two-pool violations found by reading (C-2 prerequisites — RC cannot be sound until these are fixed):**

1. **`bel_record_with` (`runtime.c:599`)** copies headers with **shared payload pointers** and inherits `rec.region` — it can smuggle other-tier or other-arena payloads under a single region tag.
2. **`bel_map_set` (`runtime.c:2675`) and `bel_list_push` (`runtime.c:2483`)** allocate with `bel_xcalloc` **regardless of `out.region != NULL`** — producing region-tagged values whose arrays live on the GC heap (a leak after wholesale region free, and RC mis-accounting under C-2).
3. **`bel_val_new_a`** copies the whole header including `region`, so a slot in arena A can hold a value tagged arena B.

**The ruling.** RC keys on the **`region` tag**:

- **non-`NULL` ⇒ region-owned**: never retained, never decremented; freed wholesale as a unit.
- **`NULL` ⇒ RC-managed**: retained/dropped by the Perceus discipline.
- **All derived allocations dispatch on the tag**, so a region-owned aggregate never produces a GC-heap child.
- **Every store into a region-owned aggregate is a deep copy**, mirroring the interpreter's `copy(v)` boundary.

The red-team angle this closes is named: *"smuggle a live reference into an arena to dodge RC accounting."* A value that crosses into a region must be cloned; a region tag that does not match the destination arena is a fault, not a silent retag.

**The interpreter/compiled parallel.** The interpreter achieves separation by **copy-on-boundary + checker refusals**; the compiled tier achieves the same contract by the **region-tag dispatch rule + deep-copy stores**. Same contract, two mechanisms. The differential corpus must therefore pin the boundary explicitly: the same program's region behavior (allocation accounting visible in receipts, wholesale-free ordering, refusal codes) must be **byte-identical across tiers**. A divergence here is a C-2 parity break even when stdout looks equal.

### 10.3 Prerequisite B-0 — cycle constructibility is a pending probe, not an assumption

The claim "cycles are unconstructible" is **PENDING a dedicated empirical red-team probe** (launched; the verdict lands in this note or its appendix). It must **not** be assumed. The evidence below is **preliminary exploratory recon, NON-authoritative** and labeled as such:

- `type Node { next: Result<Node, Int> }` **type-checks** — the type system admits the shape.
- `next: leaf` self-reference *at construction* → `E_UNMATCHED_WORD` (no forward reference).
- `{ r | f = r }` and chained updates produce **acyclic DAGs** (verified byte-identical on interpreter and C).
- `chan<chan<Int>>` self-send is a **handle cycle** (int ids), not a heap-value cycle.
- Scoped DB `Update` is copy-on-boundary.
- Pack items are source decls.
- Loop state was unprobeable in v1 at recon time (the runtime landed *after* recon).

**B-0 VERDICT (2026-12-02, empirical): record-level reference cycles are NOT-CONSTRUCTIBLE (the full probe: .redteam/cycle-constructibility-probe.md). The value graph is a well-founded acyclic DAG — functional updates, non-recursive let, no mutation surface, operands-before-parent construction. Perceus-style RC is safe AS-IS; no E_CYCLE needed; no style incentive. The one root-lifetime caveat: channel/task store contents stay ROOTS under RC (the cross-store identity loop is rooted by Gym.chans, not leaked). Named gaps: cross-module import cycles, spawn-boundary identity loops, the C backend's construction-order confirmation. HEAD was `9865de8` at probe time.**

**The probe matrix B-0 must cover:** field updates and aliasing; self-reference at construction; capability mutation; loop-state self-storage (**now probeable — the runtime landed**); cross-module pack cycles; lists-of-records; `Result`/`Tainted` payloads; JSON round-trips.

### 10.4 The cycle concern, and the philosophy-native answer

RC's known weakness is cycles: a knot of references never reaches zero. Belay's answer is not "assume there are none" and not "add a cycle collector" (which is a tracing GC by another name). It is:

- **First, answer the prior question:** *are cycles constructible in Belay at all?* Record updates are functional (a new record, not an in-place mutation), and there is no mutable cell in the surface. If a value cannot be made to contain itself, cycles are **not constructible**, and RC is complete without a cycle collector. This is the first analysis C-2 must do, and it may dissolve the concern.
- **If cycles are constructible**, refuse them at the boundary: **`E_CYCLE AT THE STORE BOUNDARY`** — a deterministic reachability walk on the *small long-lived heap* (the state, the tables) checks for a knot when a value is stored into a durable/persistent position, and refuses with a repair hint ("break the reference; store an id, not the value"). The walk is deterministic, bounded by the small heap, and does not scan the whole live set.
- **Big/arena data bypasses.** Regions are wholesale-freed, never traced; a region value never participates in RC. The two-pool rule from the memory arc holds: a value is either region-owned (freed as a unit) or RC-owned (dropped at last use).

The philosophy is explicit: **Belay pushes security and teaching-through-checks, not style.** A cycle is not a style violation to be linted; it is either unconstructible (prove it), or it is a knot whose retention is a *correctness* hazard, refused at the one boundary where the retention is durable.

### 10.5 Lobster's middle path, noted

Lobster (the game-language compiler) takes a middle path: RC for the common case while **skipping ~95% of provable count adjustments** via static analysis, avoiding the worst of RC's overhead. C-2 should read it as prior art for "RC that does not pay for every count." It is not a ruling; it is a data point that Perceus-flavored RC can be made cheap in practice.

### 10.6 The C-2 trigger, restated

C-2's trigger is C-3's shape: a **long-running compiled server** invalidates the "short-lived process, fuel-bounded" leak model. C-2 lands **before** C-3, not after, because a compiled serve loop that leaks per event is a miscompile (IT-5 §13.1). C-1 deliberately leaves the leak in place so C-2 is a clean, motivated change.

---

## 11. Honest refusals — what still refuses after C-1, and why

| Refusal | Status after C-1 | The reason, stated | Where it closes |
|---|---|---|---|
| **Channels** | refused | no deterministic C substrate; a stub breaks parity | future concurrency design (not the C-tier chain) |
| **Tasks / spawn** | refused | the seeded scheduler has no C counterpart | future concurrency design |
| **Routes as entry** | refused | the accept loop and request binder are serve-tier | C-3 |
| **Runloops** | refused | identity is prerequisite one; drain/state/stream are C-3 | C-3 |
| **`fs_root` worlds** | refused | the compiled program's own fs is unconfined; a foreign child's Landlock does not confine the parent | C-1.5 / C-3 |
| **`serve` / `--listen`** | refused | long-running memory (C-2) + accept loop (C-3) | C-3 |
| **In-process C-symbol foreigns** | refused | foreign code in the TCB; the subprocess default must survive | audited tier, later |
| **Persistent foreign processes** | refused | changes the stateless contract and adds an unaccounted lifecycle | a future design |
| **Cycles (RC)** | not yet relevant | no RC until C-2; E_CYCLE is C-2's boundary | C-2 |
| **Sessions / cookies** | out of C-1 | transport + attested tier; C-1 proves the mint, not the cookie | C-3 / attested |

Each refusal names the next move. None is a silent drop.

---

## 12. What this note does not decide

| Residue | Why deferred | Where it goes |
|---|---|---|
| **The collector algorithm** | C-2's design session (Perceus vs tracing; cycles; reuse) | C-2 |
| **Runloop emission** | depends on C-1 (identity) and C-2 (memory) | C-3 |
| **Session/cookie transport** | attested-tier transport, not the mint | C-3 / attested |
| **`fs_root` compiled-program confinement** | shares Landlock work but is a distinct claim | C-1.5 / C-3 |
| **Handle-index reuse under churn** | C-1 is monotonic by rule; reuse is a C-3 session-store question | C-3 (fork β) |
| **In-process foreign ABI** | audited-tier future | a later design |
| **Persistent foreign sessions** | lifecycle/accounting design | a future design |

---

## 13. Decisions requested

Each row has a recommendation so a "yes" is a word.

| | Decision | Recommendation | If refused |
|---|---|---|---|
| **(α)** | **The TCB shift:** the compiled tier's trusted base becomes `belay_rt` + the compiler; the claim changes from "memory-safe by construction" to **"small audited runtime + four nets"**; manage it by auditing `belay_rt`, running ASan always, covering the runtime with the differential net, and keeping it small by discipline (the SQLite amalgamation model). | **Adopt (a), name the shift, and make the audit a deliverable.** It is the only option that makes the compiled tier service-capable without a second toolchain, and it spends the trust budget where the risk actually is. | **(b) don't compile identity** keeps every runloop on the interpreter forever — the C-tier chain is dead; **(c) rewrite in Rust** costs months, adds a toolchain, and still requires auditing the compiler's mint emission and the foreign protocol. |
| **(β1)** | **Handle-index width and exhaustion:** `uint32_t` index starting at 1, monotonic, no reuse within a run; a checked latch (`E_IDENTITY_EXHAUSTED`) instead of wraparound; fuel bounds the practical mint count. | **Adopt 32-bit + monotonic + latched exhaustion.** It matches the region-id precedent (`interp/arena.go:50–60`) and is unreachable under normal fuel. | A 64-bit index is a trivial widening if C-3's session store wants it; the *reuse* question is the real fork and stays in C-3. |
| **(β2)** | **The foreign subprocess protocol shape:** keep the interpreter's one-request-per-invocation line-delimited JSON exactly, including the 1 MiB/64 KiB caps, the 5 s default timeout, the scratch cwd, the minimal env, and the binary-pin-before-exec rule. | **Adopt verbatim.** The point of C-1 is that the harness contract is *identical* across tiers; changing the protocol would create a second contract to audit. | A protocol change re-opens the differential net for foreigns and adds a second spec; refused unless a concrete need appears. |
| **(γ)** | **Confirm the six-spine otherwise:** (2) Principal = unforgeable handles; (3) foreigns subprocess-first; (4) the minimal un-refusal (mint + Principal ops + subprocess foreigns; channels/tasks/routes-as-entry stay refused); (5) parity extends (identity fixtures, mint receipts, no wall clock); (6) no GC in C-1. | **Confirm as stated.** These are the five derivable decisions; (1) is (α). | Each has its refusal rationale in the body (§3, §4, §5, §6, §7); a refusal should name which alternative the user prefers so the note can be re-ruled rather than silently diverged. |

**Two smaller confirmations, recorded so they do not resurface:** (i) the **mint receipt is a new, gated line in both tiers** — a non-identity program's output does not change; (ii) **`fs_root` stays refused** even though the foreign-child Landlock shim is ported — confining a child is not confining the program.

---

*End of note. DRAFT — NOT APPROVED. No repository change; no code generated. Ratification of §13 unblocks the C-1 build order: the `bel_principal` table + mint + readers → the entry binder → the `identity` capability's evidence path → the subprocess harness port → the parity fixtures → the ASan target → the audit artifact. C-2 and C-3 remain separate design sessions.*
