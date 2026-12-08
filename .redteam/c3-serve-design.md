# C-3: The Compiled Serve Tier — Design Note (DRAFT)

Status: **DRAFT** — for decisions. Read-only recon; no code written by this note.
Scope: how Belay's `serve` harness becomes a pure-C binary. This is a *design* document, not
the audit. c1-audit.md's TCB table is extended at the end, by reference.

Context assumed and not re-derived here: the C-3 research (Monocypher is a Cure53-audited
single `.c`/`.h`; TLS rides the reverse proxy; Nim/ORC validation showed Belay's RC needs no
cycle collector; the runloop-in-C port is the compiled scheduler arc). The compiled scheduler
arc is **complete**: CS-1 built the substrate, CS-2 lowered the loop, and the compiled runloop
replays recorded traces byte-identically. So the ONE remaining thing C-3 adds is *the serve
perimeter* — sockets, HTTP, routes, sessions, time — around a runloop that already works in C.

The direction is fixed by the user: **pure C for the long term** — "the speed of C with our RC
from Perceus", and "a preference for adoption". Every ruling below is read against that
sentence. Where a ruling refuses something, the refusal names the need it declines to pay for.

---

## 0. The seed's correction, stated once, up front

The recon corrected a shorthand that was creeping into the C-3 discussion: "the compiled
serve uses HMAC-signed cookies." **It does not, and it must not.** The interpreter's cookie is
an **opaque random token** held in a *server-side map*, with rotation and a hard cap; stateless
signed cookies were explicitly rejected as **D-SESS**. A signed cookie encodes its own validity
in the token, which means the server cannot revoke it without a list — and once you have the
list you have the map, so the signature bought nothing but a second source of truth.

**Ruling:** the compiled serve transports the **same opaque random token** and keeps the
**server-side revocation table**. Monocypher's HMAC is used for *token-generation entropy*
(its CSPRNG) and for *transport integrity needs*, **not** to make the cookie stateless. D-SESS
is preserved in C. The shorthand "HMAC-signed cookie" is hereby **reconciled**: where it
appears in earlier notes it means "Monocypher supplies the CSPRNG and integrity primitives,"
never "the cookie carries its own signature." Ruling 2 below is the operative text.

---

## 1. The serve shape: pure C

**Ruling.** The compiled serve tier is **pure C**: `picohttpparser` (vendored, pinned) for HTTP
message parsing, raw sockets for the listener/connection loop, the **compiled scheduler** (CS-1/
CS-2, already done) for the runloop, and **Monocypher** (vendored, pinned) for the CSPRNG and
integrity primitives. There is no Go in the request path.

**Why.** The user's direction is pure C "for the long term", and the two things they named —
*the speed of C* and *adoption* — both argue the same way. A pure-C binary is one artifact: it
links, it ships, it is audited as a unit. The TCB does not straddle a runtime boundary, and the
"what is actually running" question has one answer.

**The TCB is named now and does not grow silently:** `belay_rt` (four TUs, already in c1-audit)
+ `picohttpparser` + `Monocypher`. Both new members are **vendor-and-pin**: we take a fixed
upstream revision, record the hash, and audit *by reference* to the existing public audits
(Monocypher: Cure53; picohttpparser: its small, single-file surface and the pin). We do not
re-audit them from scratch; we audit *our use* of them and *the pin*. c1-audit §10 already
carries both rows as **PLANNED — not vendored, not audited in this document**; C3-1 is the step
that converts those two rows from PLANNED to pinned, and ruling 10 below is the bookkeeping.

**The documented alternative, with its honest trigger.** The Go/C hybrid — Go keeps the serve
harness, C keeps the runloop, the two talk over the existing boundary — is a legitimate shape
and is *not* forbidden. Its trigger is explicit: **if the pure-C perimeter's own audit cost
(the sockets + HTTP parsing + session plumbing, as distinct from the runloop) turns out to
exceed the adoption benefit of a single binary, we fall back to the hybrid and say so.** We do
not fall back because a week is hard; we fall back if the *audited surface* of the perimeter
proves heavier than the thing it replaces. Stating the trigger now is what keeps "pure C" a
decision rather than a slogan.

---

## 2. Sessions and cookies: the opaque token + the revocation table, ported

**Ruling.** The compiled serve ports the interpreter's session mechanism **as it is**: an
**opaque random token** minted from **Monocypher's CSPRNG**, carried to the client, and resolved
against a **server-side revocation table**. Rotation and the hard cap are ported with it. The
session store rides the **handle-table pattern** established in c2 §11 — the same
generation-checked handle discipline the rest of the runtime uses, so a stale or forged handle
fails the generation check rather than resolving to a live session.

**Why.** D-SESS stands: stateless signed cookies were rejected because revocation is a
*requirement*, not a nicety — logout, cap-eviction, and rotation all need the server to be able
to *drop* a token, and a self-validating token cannot be dropped without a list. The list is the
table; keep the table. Monocypher's role is therefore narrow and honest: it is the **entropy
source** for token generation (a CSPRNG, not a signature) plus the integrity primitive for
transport needs. The cookie remains opaque — it means nothing to the client and everything to
the table. This is the §0 correction made operational.

**Why the handle-table shape.** The session store is not a new kind of object; it is a handle
table with a revocation flag. c2 §11 already rules that "the session store rides the same handles
and the same root discipline" and that a session's **state values**, not just its handle, are RC
roots — so expiry drops the row and restart forgets all. Reusing that pattern means one lifetime
discipline across the runtime, the generation check inherited for free, and no second
memory-safety argument to make. The cap is the table's bound; rotation is a mint-and-revoke
against the same table. (The interpreter's concrete shape is the ported model: `cookies:
token -> session-id`, `cookieBorn: token -> mint-seq` for oldest-eviction at the 10 000 cap,
minted from `crypto/rand` — in C, from Monocypher's CSPRNG.)

---

## 3. The attested time tier in C

**Ruling.** The serve tier **reads the real wall clock** — this is the legitimate place for it —
and applies the **monotonic floor**: `SetWallClock` never lets the reported wall time move
backwards past the last observed monotonic instant. The **P7-015 rule is restated unchanged**:
*program-observable ticks never drive authority.* The gym stays deterministic — the compiled
`run` has **no wall clock at all**; time enters only at the serve perimeter.

**Why.** Authority and time have to be separated or replay dies. If a tick a program can observe
could authorize an action, then the same trace replayed at a different tick would authorize
differently, and byte-identical replay — the property CS-2 just proved — would be a lie. So the
rule is structural: the *serve tier* may read the clock because it is the boundary where real
time is unavoidable (timeouts, cookie expiry, logs); the *runloop* may not, because it is the
thing being replayed. The monotonic floor exists because wall clocks step backwards (NTP, VM
migration) and a session or a timeout that un-expires is a bug with a security shape. `AdvanceRequestClock`
(P7-015) is the interpreter's existing expression of this split and is carried forward as the
C tier's model: request time is *advanceable* for tests, *not authoritative* for policy.

---

## 4. What un-refuses

Three things the interpreter does that the compiled tier must also do, each of which was
"refused-until-C-3" and is now un-refused:

- **Routes as entry points.** The interpreter dispatches over a route table; the compiled tier
  ships a **compiled route table** and dispatches over it. `emit.go:25-26`'s note that "the C
  backend does not emit routes as entry points (the interpreter runs them)" is the gap C-3
  closes: routes become real C entry points in the compiled image, not interpreted dispatch
  targets.
  *Why it matters:* a route is the unit the perimeter exposes; if it is not an entry point in
  the binary, the binary is not serving.
- **`fs_root` via Landlock self-confinement.** The compiled serve process **confines itself**
  with Landlock using **foreign.c's reusable machinery** — the same code that already confines
  foreign subprocesses, pointed at the serve process itself at startup. The ported rule set is
  the interpreter's: the declared world roots, the database file, and (ABI ≥ 4) the one bind
  port. `serve.go` already does this at startup ("the server now confines ITSELF"), so the C
  tier inherits a *proven rule composition*, not a new policy.
  *Why self, not just children:* the serve process is the long-lived, network-facing one. Its
  own blast radius is the one that matters; confining only its children would leave the parent
  unconfined exactly where the attack surface is.
- **The runloop serving.** The **compiled scheduler** hosts the loop and the **stream reader**
  (ruling 5) feeds it. This is the CS-1/CS-2 substrate put to work, not re-derived.
  *Why:* the loop already replays traces byte-identically in C; serving is what it was built for.

---

## 5. The C stream reader

**Ruling.** Port the file-backed durable input **as-is**: the `--loop-events` shape — **JSONL**,
**200 ms poll**, **block-on-full on the harness side**, and the **Shutdown marker** — becomes the
C tier's input port.

**Why.** The reader's contract is already the right one and is already tested against the
interpreter. Changing its shape in C would mean two input semantics to keep in sync and a
parity story with a seam in it. "As-is" is the cheap, auditable choice: one JSONL contract, one
poll cadence, the same backpressure behavior, the same Shutdown sentinel. Block-on-full lives on
the *harness* side by design — the reader never silently drops events to keep up, because a
dropped event is a trace that no longer replays.

---

## 6. TLS: via the reverse proxy, refused in-TCB

**Ruling.** TLS terminates at the **reverse proxy**. It is **refused inside the TCB** — the
compiled serve process speaks plaintext HTTP to the proxy over a local/trusted link.

**Why.** The deployment shape already has a proxy, and the proxy is the correct place for
certificate lifecycle, cipher policy, and the operational surface that TLS drags in. BearSSL
exists and is fine, but adopting it would add a TCB member to solve a problem the proxy already
solves — TCB growth with no need behind it. Refusing TLS in-TCB is not refusing TLS; it is
refusing to *own* it in the audited perimeter. If a deployment genuinely cannot front the
service with a proxy, that is a deployment change with its own review, not a quiet TCB growth.

---

## 7. The serve parity story

**Ruling.** Parity is a **recorded request-sequence replay**: the same request trace is driven
through the **Go harness** and through the **compiled serve**, and the responses must be
**byte-identical**. This is the differential net's **serve extension** — the same discipline
that made the compiled runloop match the interpreter, now applied at the perimeter.

**Why.** "It serves" is not a property you can eyeball. A recorded sequence is a reproducible
oracle: same inputs, two implementations, diff the bytes. It catches the perimeter-specific
divergences — header ordering, status-line formatting, cookie attributes, body framing — that a
runloop-only parity check never sees. Extending the existing differential net rather than
building a second one keeps one definition of "matches".

---

## 8. What stays refused

- **Real threads.** The concurrency arc stays **named and deferred**. The compiled scheduler is
  a runloop, not a thread pool; serving does not smuggle in parallelism. *Why:* threads change
  the memory model and the audit; they are their own arc with their own argument, and this note
  does not spend that budget by accident.
- **Postgres / ORM in the kernel.** Restated as refused: storage stays outside the kernel. *Why:*
  a database client in the TCB is a large, networked, stateful surface with no claim to being
  part of the language runtime.
- **The pack system** is noted as **already compiled**: checker-governed source lives in the
  construct, not in the serve tier. *Why:* it is not a C-3 deliverable; recording it prevents
  re-litigating a settled boundary.

---

## 9. The build order

Five steps, each shippable and each auditable on its own:

- **C3-1 — Vendor `Monocypher` + `picohttpparser`**, pinned to fixed revisions with recorded
  hashes; audits **by reference** (Monocypher: Cure53; picohttpparser: pin + small surface).
  *Why first:* the TCB members exist before anything uses them, so the audit baseline is set
  before code depends on it.
- **C3-2 — Sockets + the HTTP parsing harness.** A listener and a parse loop over
  picohttpparser, tested against recorded byte streams. *Why:* the perimeter's lowest layer,
  provable in isolation before routing exists.
- **C3-3 — The route table + the session store + the cookies.** Compiled route entry points,
  the handle-table session store, the opaque-token + revocation mechanics (ruling 2). *Why:*
  routing and identity together, because a route without a principal is not the shape we ship.
- **C3-4 — The loop hosting + the stream reader.** The compiled scheduler hosts; the JSONL
  reader (ruling 5) feeds it; Landlock self-confinement applied at startup. *Why:* the runloop
  meets the perimeter here, with confinement in place before it faces the network.
- **C3-5 — The serve parity + the audit update.** The recorded-sequence differential (ruling 7)
  goes green; c1-audit's table gains the vendored rows (ruling 10). *Why last:* parity is the
  gate, and the audit update records what actually shipped.

---

## 10. The TCB statement update

**Ruling.** c1-audit's TCB table gains **two vendored rows**, by reference:

| Member | Status | Audit story |
|---|---|---|
| `belay_rt` (four TUs) | in-tree | c1-audit's existing inventory, unchanged |
| `picohttpparser` | **vendored, pinned** | audit **by reference**: fixed revision + hash; small single-file surface; we audit our *use* and the pin, not the parser from scratch |
| `Monocypher` | **vendored, pinned** | audit **by reference**: Cure53-audited upstream; we audit our *use* (CSPRNG for token generation, integrity primitives) and the pin |

**Why by reference, per file.** Re-auditing a Cure53-audited crypto library or a small parser
from zero would spend the audit budget re-deriving someone else's result. The honest audit claim
is: *this exact revision, this hash, this upstream audit exists, and here is every line where we
call it.* The pin is the load-bearing fact — an unpinned vendored dependency is an unaudited one.
So the audit story per vendored file is: **pin + upstream audit + a call-site inventory**, and
nothing more, because nothing more is owed.

---

## Worked example: the compiled login flow

A single request, end to end, in the pure-C tier:

1. **The proxy** terminates TLS and forwards a plaintext `POST /login` to the compiled serve
   process over the local link (ruling 6).
2. **picohttpparser** parses the request line, headers, and body. It allocates nothing and
   trusts nothing; the parse is bounded and produces slices into the receive buffer.
3. **The route table** (compiled, ruling 4) dispatches `/login` to its real C entry point.
4. The handler validates credentials, then mints a session: **Monocypher's CSPRNG** produces an
   **opaque random token** (ruling 2). No signature is attached to the cookie.
5. **The session store** — a **handle-table** (c2 §11) — inserts the token with a generation
   stamp; the **revocation table** is the same structure, and rotation/cap are enforced here.
6. **The principal mints** through the handle table: the request now carries a generation-checked
   handle, not a raw identity, so a stale or forged handle fails the check.
7. **The route runs** on the compiled scheduler; if it needs external work, the **foreign
   subprocess** path is used — already confined by **foreign.c's Landlock machinery**, the same
   code now also confining the serve process itself (ruling 4).
8. **The response** is rendered by the interpreter's existing response rules (ported), then
   written plaintext to the proxy; the token travels to the client as an opaque cookie.
9. **Time** (ruling 3): the wall clock was read here — for the cookie's expiry and the log line
   — under the monotonic floor; nothing the runloop observed drove authority (P7-015).

The same sequence, replayed through the Go harness and the compiled serve, must produce
**byte-identical** responses (ruling 7). That is the gate.

---

## Decisions requested

- **(α) Serve shape.** Confirm the compiled serve is **pure C** (picohttpparser + sockets +
  compiled scheduler + Monocypher), with the Go/C hybrid documented as the fallback whose
  trigger is "perimeter audit cost exceeds single-binary adoption benefit".
- **(β) Session-store shape.** Confirm the session store is a **handle-table extension**
  (c2 §11), carrying the revocation flag, cap, and rotation on the shared lifetime discipline.
- **(γ) Token mechanics.** Confirm **opaque token + server-side revocation table** (D-SESS
  preserved), token generation via **Monocypher CSPRNG**, and the "HMAC-signed cookie" shorthand
  **reconciled** to "Monocypher supplies entropy/integrity, not a stateless cookie".
- **(δ) Stream reader.** Confirm the `--loop-events` reader (JSONL, 200 ms poll, block-on-full,
  Shutdown marker) is ported **as-is**.
- **(ε) Anything the analysis surfaces.** Open floor — in particular: whether the parity gate
  (ruling 7) should include a *negative* sequence (rejected/rotated tokens) in the first cut, and
  whether Landlock self-confinement has a startup-ordering constraint worth pinning in C3-4.
