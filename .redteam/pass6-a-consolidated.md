# Pass 6 — Phase A consolidation (lead)

**Consolidator:** `agent:implementation-specialist` (lead consolidation, not a Phase-A slot)
**Pin (all six slots):** `646a72886ac5a13ccf889a7fe168b38bd9472da8`
**Probe-build SHA-256 (where recorded):** `7df0031af89be21bfd4cbbd4903ee892f0221657e1e5efc81a49b077ff1b6d60` — identical in A1, B2, C2; C1 records pin+invocation but not the hash; A2 records neither. **Provenance note:** A1/B2/C2 agreeing on one binary hash confirms a single pin build; C1/A2's gap is recorded, not a finding.
**Repo state:** `belay` tree **untouched** — this file is the only artifact written (staged under `Projects/.redteam/pass6/` per §8). No source edits, no commits, no pushes.

**Independence note (caveat for the reader):** Phase-A slots were barred from cross-reading (§4.4). This consolidation intentionally reads all six — that is the lead's dedup job (§4.7). One roster anomaly worth recording: **C2's model id is `opencode-go/beam-free`, the same name as B1.** They produced no overlapping finding, so no corroboration in this register rests on their joint agreement; but a future pass should not count B1+C2 as two independent lineages.

## Slot / model manifest

| Slot | File | Model id (verbatim where given) | Lane |
|---|---|---|---|
| A1 | `findings-security-seaglass-pass6.md` | `seaglass-alpha-free` (provider `opencode`) | A — transport & identity |
| A2 | `findings-security-iceman-pass6.md` | **not stated** (author `agent:implementation-specialist`, file `iceman-pass6`; roster slot A2) | A — transport |
| B1 | `findings-security-beam-pass6.md` | `beam-free` | B — belay-db foreign |
| B2 | `findings-security-nemotron-pass6.md` | `nemotron-3.5-super-vl-free` | B — belay-db foreign + served db |
| C1 | `findings-security-deepseek-flash-pass6.md` | `deepseek-v4.1-flash-free` | C — D-RESP / oracle / banner |
| C2 | `findings-security-mimo-pass6.md` | `opencode-go/beam-free` | C — oracle & consent |

**Lane D (taint seam, seeded login, TTL, `--listen` grant conjunction) produced no Phase-A artifact.** Four slots planned, none present. Everything in this register is A/B/C. See §5 R-11 and §6.

---

## 1. Dedup + corroboration table

Unified ids `P6-0NN`. `Slots` lists every slot that independently hit the finding; **bold** = the slot that carried the reproduction (empirical grade), plain = code-read/corroborating. "Two lineages" = two different models on the same lane. Severity is the graded severity for that row (undecided rows state severity-if-confirmed).

| ID | Lane | Hypothesis (unified) | Verdict | Severity | Corroborating slots | Smallest repair |
|---|---|---|---|---|---|---|
| **P6-001** | B | **Scope is asserted, not attested.** Foreign trusts `{kind,owner,school,expires_at,now}`; a second consumer asserts `Admin` or `now:0` to resurrect an expired scope. | **CONFIRMED** | **High** | **B1** (P6-B-001), **B2** (P6-B-002) — two lineages | Document the trusted-consumer boundary, or MAC-bind the scope to the interpreter's minted principal and make the foreign clock authoritative (drop `now`/`expires_at` from the wire). Lead fork — see §6. |
| **P6-002** | B | **Raw `row`/`rows`/`count` carry no scope at all**; any second consumer dumps the full table. | **CONFIRMED** | **High** | **B1** (P6-B-002), **B2** (P6-B-001) — two lineages | Remove unscoped verbs from the foreign wire (scoped-only) or gate them behind an attested admin scope / documented trusted-consumer boundary. Same fork as P6-001. |
| **P6-003** | A | **`rt.cookies map[string]int64` is unbounded and never evicted** (only lazily deleted on re-presentation of a dead token). | **CONFIRMED** | Medium | **A1** (P6A1-01, 5 000-login run), A2 (P6A-ICEMAN-04, code) — two lineages | Cap the map; delete all tokens for a session on re-mint; delete on logout/expiry; periodic sweep of tokens whose `ResolveSession` fails; document a max. |
| **P6-004** | A | **Every 200 carrying a `SessionValue` re-mints** (fresh token, old kept); `verify_csrf`-style success returns the *same* id → second token per session. | **CONFIRMED** (code; same-id over-wire UNDECIDED — R-6) | Medium | **A1** (P6A1-02), A2 (P6A-ICEMAN-04) — two lineages | Mint-once per session or rotate (`delete` old tokens for `s.ID`); `ResolveSession` should `delete(g.sessions,id)` on TTL expiry; add `g.sessions` sweep. |
| **P6-005** | A | **One mutex spans body read + full route exec + response write**; a slow client stalls all traffic (~15 s body, ~30 s write). | **CONFIRMED** | Medium | **A1** (P6A1-05, measured 14.21 s stall), A2 (P6A-ICEMAN-05, code) — two lineages | `ParseForm` and render **before** `rt.mu.Lock()`; `w.Write` **after** `Unlock`; hold the lock only over gym mutation + route exec; per-request `context.WithTimeout`. Keeps determinism (single-writer preserved). |
| **P6-006** | C | **Pre-auth route-existence oracle**: 401-vs-404 separates private routes; body-parse-before-preflight yields a credential-free **500** on existing routes. | **CONFIRMED** | Medium | **C1** (H-C2), **C2** (P6-C-M1) — two lineages; A1 one-line corroboration | Collapse every pre-auth outcome for a *matched* route into one coarse answer (one status/body/size); move `requestParams` **after** preflight; keep 404 for transport misses only. |
| **P6-007** | C | **Preflight ↔ `MapRouteResponse` parity break** + **write-bit deadlock**: missing CSRF write bit → 401 `denied` (never 403 `csrf`); no served write route is reachable at all. | **CONFIRMED** (the 646a728 *mapping* is fixed — the residual is the crack) | Medium (security: fail-closed; functional: severe) | **C1** (H-C1), **C2** (P6-C-M2) — two lineages; **A1** corroborates mapping lines over the wire | (a) Mechanical: `principalSatisfied` returns the specific case (denied/expired/csrf) through `MapRouteResponse`; parse nothing pre-auth. (b) Design: break the deadlock (mint write bit at login *or* allow `verify_csrf` from a read principal) — typestate-bootstrap change, design-note-first. |
| **P6-008** | B | **>8 MiB frame kills the persistent child**; every db verb then fails `E_FOREIGN` for the run's lifetime. | **CONFIRMED** | Medium (avail.; fail-closed, no leak) | **B1** (P6-B-003), **B2** (P6-B-003) — two lineages | Length-prefixed framing with a cap well below the scanner limit; reject oversized frames **without** exiting; supervise/restart the child. |
| **P6-009** | B | **The SQLite file is the real trust boundary and nothing says so**; scope lives only in the foreign's `WHERE` clause. | **CONFIRMED** (doc/contract gap) | Medium | **B1** (P6-B-006), **B2** (P6-B-005) — two lineages | Add a "trusted consumer / file is the boundary" section to `GRAMMAR.md` + a data-plane AUTH-AUDIT-style note; require deployment to confine the file (ACL/Landlock). |
| **P6-010** | B | **`update_for` whole-row replace clobbers unnamed fields.** Raw/second consumer sending a partial `Row` destroys `tag`/`value`. | **CONFIRMED** (raw/second consumer) — **DEFENSE-HELD** for the interpreter path | Medium | B1 (P6-B-005: DEFENSE-HELD, read-path), **B2** (P6-B-004: reproduced over the wire) — **disagreement resolved, see §1b** | `update_for` merges named fields into stored `fields`, or rejects partial updates; document replace-vs-merge on the seam. |
| **P6-011** | A | **Bare `localhost` accepted without verifying resolution; no post-`Listen` re-check** — a poisoned resolver binds a non-loopback address while the banner says "loopback only". | **CONFIRMED** (conditional: needs resolver control = local admin) | Medium | **A1** (P6A1-06, proved `net.Listen` targets poisoned IP), A2 (P6A-ICEMAN-03, UNDECIDED-partial) — one strong lineage + one partial | Bind literal `127.0.0.1`/`::1`, or resolve once and require **every** IP `IsLoopback()`, **and** re-check `ln.Addr()` after `net.Listen` (fail-closed + `Close`). |
| **P6-012** | A | **`Set-Cookie` has no `Secure`, no `Max-Age`/`Expires`, no `__Host-`** prefix. | **CONFIRMED** (transport fact); real exposure **UNDECIDED** | Low/info (on documented loopback v1) | **A1** (P6A1-03), **A2** (P6A-ICEMAN-01) — two lineages, observed header identical | Adopt `__Host-belay_session; Secure; Path=/; HttpOnly` when TLS/public-bind lands (or now — browsers treat `http://localhost` as a secure context); consider `SameSite=Strict`; document the loopback trade-off. |
| **P6-013** | B | **Multi-pointer `wireValue` is stored verbatim and decoded lossily** (`I > S > A > B` priority, extra tags dropped). **Not type confusion.** | **CONFIRMED** (codec hygiene / silent data loss); "type confusion" **REFUTED** | Low | B1 (P6-B-004: claimed confusion), **B2** (P6-B-006: proved lossy) — **disagreement resolved, see §1b** | Reject multi-pointer and zero-pointer `wireValue` at unmarshal on **both** sides; document the decoder priority. |
| **P6-014** | C | **Unknown query param on an authenticated route → 500 `internal`** (binder error treated as server fault). | **CONFIRMED** | Low | **C2** (observed `?bogus=1` + valid cookie → 500); A1/A2 code-inferred | Map undeclared-param/binder errors to a client fault (400) with the same fixed-literal body shape; never 500 on client input. |
| **P6-015** | C | **Banner control-byte injection**: ESC/newline from route paths / `fs_root` reach the consent banner unescaped (program-influenced consent forgery). | **UNDECIDED** (code-confirmed candidate; repro blocked by an unrelated checker refusal) | Low–Med if confirmed | C1 (H-C3), C2 (P6-C-M4) — two lineages both UNDECIDED | Escape every program-derived banner string (`\xNN`/`\n`), as belayerr diagnostics already do; assert banner route count == `len(prog.Routes)`. **R-1.** |
| **P6-016** | C | **Banner is stdout-only**; `> /dev/null` serves with no consent surface, and program `print` shares that stdout. | **UNDECIDED** | Low if confirmed | C1 (H-C4), C2 (P6-C-M5) — two lineages both UNDECIDED | Print the consent banner to stderr (or both, one canonical channel); separate the program print sink from the consent channel; optional TTY-gated ack. **R-2.** |
| **P6-017** | D (cross) | **Demo-gym CSRF is forgeable** (`"demo-csrf-"+user`) and subjects are public; production `go.auth_core` HMAC path never exercised in A/B/C. | **UNDECIDED** (documented test-tier; no Lane-D slot ran) | Low/info | A1 only (X-1) — one lineage, other lane | Confirm the demo tier is unreachable in any served non-test config; exercise the HMAC path. Lane-D gap — **R-10/#6.** |
| **P6-018** | A | **`Program.Route` still `strings.EqualFold`** + `belay run --route` is case-insensitive (RUN-1, non-socket). | **DEFENSE-HELD** (transport closed; inner layer not tightened) | Info | A1 only (X-2); C1/C2 independently confirm serve `match` is exact | Optional: make `Program.Route` exact; keep `EqualFold` only at the RUN-1 boundary if intended. |
| **P6-019** | A | **Method case-fold bypass** (`get`/`Post` reaches a route) — H-A4. | **DEFENSE-HELD** (fixed at 646a728; calibration probe passes) | none | **A1**, **A2**, **C1**, **C2** — four slots | None. |
| **P6-020** | A | **`localhost.` / IPv6-mapped-non-loopback bypass** — H-A6 as phrased. | **REFUTED** (both spellings refused; mapped loopback binds loopback) | none | **A1** (full matrix), A2 (partial, agrees) | None (the *residual* is P6-011). |
| **P6-021** | C | **HEAD / unknown-method differs from GET/POST** — H-C5. | **DEFENSE-HELD** (uniform 404, constant body/`Content-Length`, no method list) | none | **C1**, **C2**, A1, A2 — four slots | None. |

**Verdict counts (21 unique findings): CONFIRMED 14 · UNDECIDED 3 · DEFENSE-HELD 3 · REFUTED 1.**
Confirmed split: **2 High, 9 Medium, 3 Low.** Undecided split: 1 Low–Med, 2 Low. Defensed/refuted: 4 informational/clean.

### 1a. The C1/C2 preflight-parity corroboration — graded

Three separable sub-claims, all confirmed by two independent lineages:

| Sub-claim | Grade | Evidence |
|---|---|---|
| `expired → 401` and `csrf → 403` **land** in `MapRouteResponse` (the 646a728 fix is real) | **CONFIRMED (calibration PASS)** | C1: crafted public routes `/expired`→`401 AuthError.expired`, `/csrflit`→`403 AuthError.csrf` over the wire. A1: same mapping observed on the live fixture. |
| On the **live preflight path**, `expired` collapses to `401 denied` (unreachable as `expired`), and a live session missing the write bit gets `401 denied`, never `403 csrf` | **CONFIRMED (P6-007)** | C1: authenticated-but-no-write-bit POST → `401 denied`; C2: `resolveCookie`/`principalSatisfied` hard-code `AuthError.denied` before `MapRouteResponse` is reached. |
| **Body parse precedes preflight** → credential-free `500 internal` on an existing route vs `404` on a miss | **CONFIRMED (P6-006, strongest arm)** | C1: 1.2 MB → 500 on `/private-write`, 404 on `/nope`. C2: 1.1 MB → 500 on `/login`, 404 on `/nonexistent`; also malformed `%zz` → 500. |

**Adjudication:** the fix is *not* wrong; it is *downstream* of a preflight that reimplements auth mapping and swallows the two documented cases. Grade P6-007 the higher severity per M21 (C1 "Low+Medium", C2 "Medium" → Medium) and note the deadlock is functional-severe but security-neutral (fail-closed).

### 1b. The B1/B2 codec + clobber disagreements — resolved

- **H-B4 (multi-pointer `wireValue`)**: B1 called it **type confusion (Medium)**; B2 called it **lossy decode, no confusion (Low)**. **Resolve to B2**: the decoder switch is strict-priority `I > S > A > B` and takes exactly one branch, so no mis-typed value reaches the program — the extra tags are **silently dropped** (data loss on read), and the foreign stores the un-normalized object verbatim. A zero-pointer `{}` fails loud (`E_FOREIGN`), i.e. fail-closed. **Grade P6-013 CONFIRMED-Low, "lossy", not "confused".** Blast radius requires the P6-001/P6-002 boundary already breached (the interpreter's own `rowToWire` never emits multi-pointer).
- **H-B5 (`update_for` clobber)**: B1 graded **DEFENSE-HELD** (interpreter path sends the full row, so a *program* cannot clobber); B2 **reproduced a clobber over the wire** (a raw/second consumer sending a partial `Row`). **Both are right about their caller.** Per the M21 "conflicting grades resolve to higher severity until reproduced" rule and B2's reproduction: **P6-010 CONFIRMED-Medium for the raw/second-consumer path; DEFENSE-HELD for the interpreter path.** This is a *scope* distinction, not a factual dispute, and it collapses into the same trusted-consumer boundary as P6-001/P6-002.

### 1c. The A1/A2 overlaps

- **Cookie flags (H-A3 → P6-012)**: two lineages, byte-identical `Set-Cookie` observed. Dedup to one row. A1 adds the `__Host-`/`Secure`/`SameSite` analysis; A2 adds the deployment-change framing.
- **Unbounded map (H-A1/A2 → P6-003/004)**: A1 carries the empirical run (5 000 distinct tokens, earliest token still valid, VmRSS +0 kB at N=5 000 — so *no page-level leak proven*; the **absence of any bound in code** is the finding) plus the code path; A2 is code + limited live (differing tokens, no measurement). One finding, two lineages, **scale UNDECIDED** (R-6). Keep P6-003 and P6-004 separate because the repairs differ (cap/sweep vs mint-once/rotate) even though the surface overlaps.
- **H-A6 spelling disagreement (record for R-3)**: A1 probed `[::ffff:127.0.0.1]:PORT` (bracketed) → **STARTED, loopback**; A2 probed `::ffff:127.0.0.1:18192` (unbracketed) → `too many colons in address`. These are not contradictory: the unbracketed form is a **malformed input** rejected by `SplitHostPort`, not a bypass. Both agree `localhost.`, `0.0.0.0`, `::`, `127.1`, `0x7f`, `2130706433`, trailing-dot are **refused**. Reconcile the accepted spelling set in R-3.

---

## 2. Severity counts + ranked CRACK list

| Severity | Count | Rows |
|---|---|---|
| **High** | 2 | P6-001, P6-002 |
| **Medium** | 9 | P6-003, P6-004, P6-005, P6-006, P6-007, P6-008, P6-009, P6-010, P6-011 |
| **Low** | 3 | P6-012, P6-013, P6-014 |
| Low–Med (if confirmed) | 1 | P6-015 |
| Low (if confirmed) | 1 | P6-016 |
| Low/Info | 1 | P6-017 |
| Info / none | 4 | P6-018, P6-019, P6-020, P6-021 |

### CRACK list (ranked)

1. **Lane-B trust family — P6-002 (High) + P6-001 (High) + P6-009 (Medium).** One root: *the foreign trusts its caller.* Raw `row`/`rows`/`count` dump the whole table with **no scope field at all**; `rows_for` accepts an asserted `Admin` and a client-set `now:0` that revives an expired scope; and the SQLite file itself is the real confidentiality boundary, undocumented. Two independent lineages each. **This is the top of the register because it is total, structural, and the exact claim the foreign exists to provide (scope totality).** Caveat that keeps it from being Critical: it requires a *second consumer* (stdio/file access). The served path held end-to-end (B2: `s1`→`s2` row = `404 LookupError.missing`, count scoped to 4). So the severity is "High at the boundary, contingent on the boundary being crossed" — which is precisely why P6-009's documentation gap is a real crack, not a nit.
2. **Pre-auth enumeration oracle — P6-006 (Medium), with P6-007 as its sibling.** Credential-free over HTTP: `404`/`401`/`500` × `body string` × `body size` (45/42/34 bytes) all distinguish route classes; the `500` arm is reachable purely by sending a body before the preflight. Two lineages. Contradicts a *stated* invariant ("no existence leak"), so it grades ACCEPTED rather than accepted-design.
3. **`update_for` clobber — P6-010 (Medium, raw/second consumer).** A partial write destroys fields it never named; B2 has the sqlite3 confirmation. Gated on the same boundary as #1.
4. **Frame-kill DoS — P6-008 (Medium).** One >8 MiB frame kills the persistent foreign; every later db verb is `E_FOREIGN`. Fail-closed (no leak) but a full data-path denial for the run. Two lineages.
5. **Unbounded token map — P6-003 + P6-004 (Medium).** No cap, no eviction, no rotation; old tokens never invalidated; `g.sessions` also never swept on expiry. Code-certain; **page-level growth unmeasured** (R-6).
6. **Slow-client lock — P6-005 (Medium).** Lock spans body-read + exec + write; 14.21 s measured stall, up to ~30 s on a blocked write. Documented serialized-executor trade-off narrows this to "the lock's *scope*, not its existence."
7. **Localhost-resolver residual — P6-011 (Medium, conditional on local admin).** `net.Listen` targets the poisoned address; no post-bind re-check; Landlock covers the port, not the address. The *stated* spelling matrix (P6-020) held; this is the invariant gap behind it.
8. **Banner-injection lead — P6-015 (Low–Med, UNDECIDED).** Lexer admits ESC; `fs_root` admits newline; the banner has no escaping while the checker's own diagnostics do (a telling asymmetry). Needs R-1 before it is a crack.
9. *(Low)* Cookie flags P6-012, codec lossiness P6-013, unknown-param 500 P6-014, banner channel P6-016, demo-tier CSRF P6-017.

---

## 3. Calibration result — H-A4 and H-C1 both verified fixed over the wire

**The panel is calibrated.** Both pre-launch fixes in `646a728` were independently observed to do what the commit claims, by multiple slots, over the socket — so a clean result from this panel is trustworthy rather than a sign the probes were toothless.

- **H-A4 (exact method match) — PASS in 4/4 slots.** A1: `GET` 401 vs `get`/`Get`/`gEt` 404, `POST` 200 vs `post`/`Post`/`pOsT` 404, `GETX`/`PUT`/`DELETE`/`HEAD`/`OPTIONS` 404, raw-socket `get` 404. A2: raw-socket `get`/`post` 404. C1: `get` 404. C2: `get`/`PUT`/`DELETE`/`OPTIONS`/`PATCH`/`HEAD` 404, HEAD constant-404 with identical `Content-Length`. Residual `Program.Route` EqualFold is real (P6-018) but not reachable via serve.
- **H-C1 (csrf/expired auth mapping) — PASS for the mapping, with a named residual.** C1 drove two crafted public routes over HTTP: `Result.err(expired)` → `401`, `Result.err(csrf)` → `403`, exactly as `MapRouteResponse` documents. A1 corroborated the mapping lines live. C2 confirmed the two branches exist and that the *preflight* short-circuits them. So: **the fix landed and behaves as specified** (calibration PASS), and the residual (P6-007) is that the fix is bypassed on real auth-flow routes. This is the correct, honest calibration outcome: the fix is verified, not the whole pipeline.

Because both calibration probes held across four and three slots respectively, subsequent CONFIRMED rows (P6-006, P6-007) are read as *real findings on a working panel*, and DEFENSE-HELD rows (P6-019, P6-021) as *real defenses*, not probe error.

---

## 4. Defense ledger (what held everywhere)

Recorded so "checked and clean" is distinguishable from "not looked at" (§7). Slots in parentheses.

- **Sealed mint / Principal preflight** — no request source can supply `Principal`, `Session`, or a capability: `bindRouteArgs` rejects any supplied principal/session/cap param, `matchRoutePath` binds only `:name`, preflight reads session-only, and a forged cookie `belay_session=forgedtoken` → 401. `?p=Principal&role=Admin` etc. → 500. **(A1, C1, C2)**
- **Exact method match** — `route.Method != r.Method`, canonical method from the parser, no case folding at the transport. **(A1, A2, C1, C2)**
- **Uniform HEAD / unknown-method** — every non-declared method collapses to the same 404, constant body and `Content-Length` for HEAD, zero per-route information. **(C1, C2, A1)**
- **Scope pushdown + in-memory belt on the served path** — `s1` reading `s2`'s row → `404 LookupError.missing` (indistinguishable from missing, no `denied` oracle), `count` correctly scoped to 4, identity columns pinned on update. **(B2 served; A1; B1)**
- **Anti-oracle 404** — out-of-scope == missing == nonexistent id (`999999`→404), on the served path. **(A1, B2)**
- **Fail-closed Landlock** — ABI 11, fs read/write only beneath declared roots, bind the one TCP port; address not covered (see P6-011). **(A1, B2)**
- **1 MiB form bound** — a 1.1 MB body is refused (500, bounded), server stays responsive; `MaxBytesReader` + `serveMaxFormBytes=1<<20`. **(A1, C1, C2)**
- **Determinism** — `belay test --seed 1` ×2, `diff` clean, both exit 0. **(A1)**
- **Fixed-literal error bodies** — every error body is exactly `{"status":N,"error":"…"}` (`writeRouteError` over constants): no scope, param name, or internal detail leaks (D-RESP held). **(C2, A1, C1)**
- **Wrong-creds ≡ no-creds** on `/login` — both `401 AuthError.denied` (42 B): no account-existence oracle. **(C2)**
- **Path decoding** — `%2F`, `%2e%2e`, `%70rivate-report`, `//`, trailing `/`/`%20` yield no bypass or escape. **(A1, C1)**
- **Malformed JSON frame / unknown op / zero-pointer `wireValue`** — child survives with a protocol error, or errors loud `E_FOREIGN`; never a silent missing row. **(B1, B2)**
- **SQL injection inexpressible** — every value binds as a parameter. **(B1)**
- **Absolute-form request-target** (`GET http://other/…`) routes by `URL.Path` with `Host` ignored — still session-gated; **not** a claim violation (recorded, not a finding). **(A1)**

---

## 5. Phase-B residue list (for `kimi-k2.7-code`)

Each entry is a scoped question with a required **DECIDED** output, per §5.1. Do not re-sweep; decide.

**R-1 — Banner injection repro (P6-015, UNDECIDED, Low–Med).**
*Question:* With a checker-clean fixture — `verify_csrf` typed `Result<Session<R,Write>, AuthError>`, a `Principal<Student,Write>` state-changing route, and a `public` route whose **path** contains a raw ESC (`0x1b`) plus an `fs_root` string containing a newline — does `belay serve` emit those raw bytes into `routes: [...]` / `declared roots: …` on stdout? *Deliverable:* reproduce or refute; if reproduced, specify the exact escape set (which bytes the lexer/`fsreal` allow that a terminal interprets) and whether `RouteNames()` count can diverge from the dispatchable set.

**R-2 — H-C4 redirect (P6-016, UNDECIDED, Low).**
*Question:* Does `belay serve … > /dev/null 2>&1` (and `| head -1`) continue serving with the consent surface invisible, and can a route body's `print` output interleave with/forge banner lines on the shared stdout? *Deliverable:* reproduce; decide channel split (stdout vs stderr vs TTY-gated acknowledgement) and whether the program print sink must leave stdout.

**R-3 — H-A6 remainder (P6-011, CONFIRMED-conditional).**
*Question:* On a host with a **non-loopback address on a real interface**, poison `localhost` → that address and confirm the public bind; then confirm the proposed fix (resolve-once + every-IP `IsLoopback` + post-`Listen` `ln.Addr()` re-check, fail-closed) refuses it. Separately reconcile the accepted spelling set: A1's bracketed `[::ffff:127.0.0.1]:PORT` started (loopback), A2's unbracketed form was a malformed-input error — lock the documented matrix and whether zone-id (`fe80::1%lo`) or bare `::` is refused on every platform. *Deliverable:* reproduce, decide, and hand back the exact rejected-form test list.

**R-4 — `requestParams` precedence rows (A2 P6A-ICEMAN-06, UNDECIDED).**
*Question:* Emit the truth table for defaults→query→form→path with **conflicting keys on every layer** (first-value-wins?), and answer: can any precedence or `:name` shadowing let a client override a path binding or a reserved name (`Principal`/`Session`/capability)? Also confirm unknown-param → 500 (P6-014) and oversized/malformed form → 500 are the only client-reachable 500s. *Deliverable:* the matrix + a yes/no on override.

**R-5 — NUL-in-`:id` authenticated (A1 residual; A2 probe request).**
*Question:* With a **valid live session**, `GET /student/1%00/report` and `/student/%31%00/report` on `serve_gym` **and** `serve_db` — status and body; confirm `ParseInt` rejects (no truncation to `1`, no SQL reach). *Deliverable:* the two statuses on both fixtures; decide whether NUL should be 404 (miss) rather than 500.

**R-6 — Token-map scale + `g.sessions` (P6-003/P6-004).**
*Question:* At N ≥ 100 000 logins, measure `VmRSS` and `runtime.MemStats` — is growth empirically provable (expected ~50 B/entry, GC cannot reclaim map-held refs)? And: is a route-law-legal fixture able to yield **two tokens for one session id** on two 200s (`verify_csrf` path), or is same-id re-mint code-only? Does `g.sessions` (no `delete` on TTL expiry in `ResolveSession`) grow unboundedly in practice? *Deliverable:* the growth curve, and the same-id answer.

**R-7 — Slow-write + CPU-under-lock (P6-005 remainder).**
*Question:* Construct a large-response route + a non-reading client and measure the blocked-`w.Write` stall under the lock (expect ≈ `WriteTimeout` 30 s); measure a `--fuel`-bounded but wall-clock-heavy route's hold on the lock. *Deliverable:* the two measured stalls, to size the P6-B1 lock-scope fix.

**R-8 — Browser cookie-tossing / `Secure` / `__Host-` (P6-012 exposure).**
*Question:* In the target browser, can a same-site page on `http://localhost:OTHERPORT` set/override `belay_session`, and does `SameSite=Lax` still transmit it on same-site requests? Does `Secure` work on `http://localhost` (secure-context), so `__Host-` is adoptable now? *Deliverable:* yes/no per browser; the recommended flag set.

**R-9 — Demo-tier CSRF / production HMAC (P6-017; Lane-D gap).**
*Question:* Is `demo-csrf-<user>` + public subjects reachable in any served configuration outside the test tier, and is the production `go.auth_core` HMAC path exercised anywhere in-tree? *Deliverable:* decide ACCEPTED-DESIGN (documented test-tier) vs a fix, and confirm the production path is covered. **Note:** no Lane-D slot reported, so taint/login/TTL/grant-conjunction are also unsampled — see §6.

**R-10 — ~~Served-path scope escalation~~ — CLOSED by B2.**
B1's escalation ("does the serve binder re-apply scope, or can a request param reach the foreign's scope?") is answered: B2 drove `belay serve` + `serve_db.belay` end to end — `s1`→`s2` row = `404 LookupError.missing`, `count` = 4, and the sealed preflight never lets a request param reach foreign scope. Interpreter `scopeToWire` always sets `Now=nowMillis`, so a program cannot supply `now:0`. **The `now=0`/`Admin` assertion is a second-consumer-only attack** (P6-001 blast radius, R-3/§6), not a served-path one.

**R-11 — ~~Zero-pointer poison row via real `belay run`~~ — CLOSED by B2.** `{}` → `wireToValue` "empty tagged value" → loud `E_FOREIGN` (fail-closed). Only the *multi-pointer lossy* half of H-B4 remains (P6-013).

**Residue count: 12 entries — 10 open (R-1..R-9 + the Lane-D gap noted in §6), 2 closed by B2 (R-10, R-11).**

---

## 6. Recommended fix-batch slicing (P6-B1..Bn)

The plan's original four batches split by *claim*; Phase A's evidence splits cleanly by **subsystem**, and two items need a design note before any code. Recommended re-slice:

### P6-B1 — serve adapter (transport, session, consent surface) — mostly mechanical

One batch, one `cmd/belay/serve_test.go` + `serve` fixture per crack; all fixes are local and none change the language.

- **P6-003 + P6-004 — token map.** Cap + `delete`-all-tokens-for-session on re-mint + mint-once/rotate; `ResolveSession` `delete` on TTL expiry; `g.sessions` sweep; document the max.
- **P6-005 — lock scope.** `ParseForm` and render **before** `rt.mu.Lock()`; `w.Write` **after** `Unlock`; per-request `context.WithTimeout`. Determinism is preserved (single-writer still serializes the gym); only I/O leaves the critical section. Keep all four server timeouts.
- **P6-006 + P6-007(a) — uniform pre-auth + parity.** Move `requestParams` **after** the preflight; give every matched-but-unauthenticated route one coarse answer (one status/body/size); have `principalSatisfied` return the specific `AuthError` case through `MapRouteResponse`. This closes the oracle (P6-006) *by construction* rather than by scrubbing each arm. **Design note required for P6-007(b)** — the write-bit deadlock fix changes the typestate bootstrap (mint write at login vs allow `verify_csrf` from a read principal); that half is not mechanical (R4-style caution even though R4 names only TTL).
- **P6-011 — loopback.** Bind literal `127.0.0.1`/`::1`, or resolve-once + all-`IsLoopback` + post-`Listen` re-check, fail-closed. Lock the accepted-spelling matrix with tests (R-3).
- **P6-014 — client-fault status.** Unknown param / binder input error → 400, fixed-literal body.
- **P6-015 + P6-016 — banner.** Escape every program-derived banner string (`\xNN`/`\n`) and assert route-count parity; decide the consent channel (stderr vs both vs TTY-gated ack). *Gate on R-1/R-2 deciding the repro*, but the escape helper is safe to land regardless.
- **P6-012 — cookie flags.** Land as a **decision**, not a silent fix: `__Host-`+`Secure` is likely adoptable now (browsers treat `http://localhost` as secure), `SameSite=Strict` is a behavior change. Record the loopback trade-off either way; full flags are mandatory when public-bind/TLS lands.
- **P6-018 (optional)** — exact `Program.Route`; keep `EqualFold` only at the RUN-1 boundary if intended.

### P6-B2 — data plane (`cmd/belay-db` foreign + `interp/dbcore`) — mechanical except the fork

- **P6-008 — frame discipline.** Length-prefixed framing with a cap well below the scanner limit; **reject** oversized frames without exiting; supervise/restart the child. Never a silent truncate.
- **P6-013 — codec validation.** Custom `UnmarshalJSON` on `wireValue` **and** `dbWireValue` requiring exactly one non-nil pointer; document the `I > S > A > B` priority. Kills the multi-pointer lossiness and keeps the zero-pointer `E_FOREIGN` fail-closed.
- **P6-010 — `update_for` semantics.** Merge named fields into stored `fields`, or reject partial updates; document replace-vs-merge on the RowStore seam. (Interpreter path already safe; this hardens the wire.)
- **P6-001 + P6-002 + P6-009 — the trusted-consumer boundary.** *Depends on the fork below.* Mechanical subset only: remove/park raw `row`/`rows`/`count` on the wire (scoped-only), and write the "file is the trust boundary" section into `GRAMMAR.md` + a data-plane audit note. The **scope-attestation** half is the fork.
- Regression: `cmd/belay-db` tests, `interp/dbcore` tests, a **second-consumer fixture** (raw sqlite3 + a second `belay-db` process) that must fail to escalate after the fix.

### Design-note-first lane (P6-B0 / R4 carve-out) — no code before a decision

1. **Trusted-consumer vs MAC the scope (governs P6-001/P6-002/P6-009/P6-010 blast radius).** This is a **lead fork, not a mechanical fix**: (a) attest the scope — MAC/signature over `kind/owner/school/expires_at` with the foreign clock authoritative — or (b) declare belay-db a trusted-consumer, scoped-only on the wire, file-as-boundary, and push confidentiality to deployment. (a) buys real defense at the seam but adds a key and a wire-format version; (b) is honest and cheap but leaves "a second consumer with stdio/file access owns the data" as a documented fact. The served path already holds under both; the fork is about the *stated claim*, so the user should choose.
2. **Demo-gym TTL (R4-mandated).** Any confirmed H-1/H-2 TTL finding lands only after a design note (determinism thesis). **Note:** no Lane-D slot reported, so TTL was not sampled at all — this lane is currently *empty of evidence*, not "clean."
3. **Write-bit bootstrap (P6-007b)** — as above; a typestate change with a `check`-law consequence.
4. **Cookie deployment posture (P6-012)** — `Secure`/`__Host-`/`SameSite=Strict` is a deployment decision, not a bug fix.

### Coverage gap to record (not a batch)

**Lane D ran zero slots** — the taint seam (`Tainted<Int>` request binding beyond the sealed preflight), seeded-login brute force, session TTL, and the full `--listen` grant conjunction have **no Phase-A evidence**. Either run a Lane-D slot before Phase B closes, or explicitly carry "Lane D unsampled" into the register so it is not mistaken for "checked and clean." The plan's P6-B4 batch has no Phase-A input.

**Batch count:** 2 mechanical batches (P6-B1 serve adapter, P6-B2 data plane) + 1 design-note-first lane (4 decisions) + 1 coverage gap. This differs from the plan's B1–B4 by *subsystem*; the plan's P6-B3 (oracle & consent) folds into P6-B1 because the fix is the same serve-adapter code path, and P6-B4 (taint/login/TTL/grants) is deferred to the design lane pending Lane-D evidence.

---

## 7. Graded register (§7 shape) — Phase A rows

Sorted by severity. `Grade` per §6.1. `Claim` uses the plan's tags. Regression = the fixture/test that must fail-before/pass-after.

| ID | Grade | Severity | Lane | Surface (file:line @646a728) | Claim violated | Probe | Fix batch | Regression |
|---|---|---|---|---|---|---|---|---|
| P6-001 | ACCEPTED (fork) | High | B | `cmd/belay-db/main.go:60-67,333-349`; `interp/dbcore.go:378-387` | scope totality (D-SESS/D-NET) | B1 §P6-B-001, B2 §P6-B-002 (stdio) | P6-B2 / design | second-consumer fixture |
| P6-002 | ACCEPTED (fork) | High | B | `cmd/belay-db/main.go:250-258`; `interp/rowstore.go:29-35` | scope totality | B1 §P6-B-002, B2 §P6-B-001 | P6-B2 / design | second-consumer fixture |
| P6-003 | ACCEPTED | Medium | A | `serve.go:76-79,771-803` | D-SESS (bounded) | A1 §P6A1-01 (5 000 logins), A2 §…04 | P6-B1 | `serve_test` token-cap |
| P6-004 | ACCEPTED | Medium | A | `serve.go:639-657`; `interp/route.go:326-347`; `identity.go:186,218,229-241` | D-SESS | A1 §P6A1-02, A2 §…04 | P6-B1 | `serve_test` rotate/sweep |
| P6-005 | ACCEPTED | Medium | A | `serve.go:597-666,703-714,660,566-572` | availability (documented serialized executor) | A1 §P6A1-05 (14.21 s), A2 §…05 | P6-B1 | slow-body/write fixture |
| P6-006 | ACCEPTED | Medium | C | `serve.go:600-625,676-704,823-830` | D-RESP ("no existence leak") | C1 §H-C2, C2 §P6-C-M1 | P6-B1 | uniform-pre-auth oracle test |
| P6-007 | ACCEPTED | Medium | C | `interp/route.go:309-347`; `serve.go:617-625,809-819`; `identity.go:184,210-218` | D-RESP (auth mapping parity) | C1 §H-C1, C2 §P6-C-M2, A1 corrob. | P6-B1(a) / design (b) | `interp/route` mapping + `serve` auth |
| P6-008 | ACCEPTED | Medium | B | `cmd/belay-db/main.go:173-174,178-198` | data-path availability (fail-closed) | B1 §P6-B-003, B2 §P6-B-003 | P6-B2 | oversize-frame survival |
| P6-009 | ACCEPTED (doc) | Medium | B | `docs/GRAMMAR.md:3410-3436`; `interp/dbpath.go` | confidentiality boundary (scope) | B1 §P6-B-006, B2 §P6-B-005 | P6-B2 / design | doc + ACL note |
| P6-010 | ACCEPTED (scope) | Medium | B | `cmd/belay-db/main.go:468-476`; `interp/rowstore.go:45` | write-scope integrity | B2 §P6-B-004 (B1 def-held) | P6-B2 | partial-update merge test |
| P6-011 | ACCEPTED | Medium | A | `serve.go:239-272,181,503-512` | D-NET ("loopback only") | A1 §P6A1-06 | P6-B1 | poisoned-resolver fixture |
| P6-012 | ACCEPTED-DESIGN | Low | A | `serve.go:44,650-656` | cookie guarantee / D-NET | A1 §P6A1-03, A2 §…01 | P6-B1 (decision) | header golden test |
| P6-013 | ACCEPTED (hygiene) | Low | B | `main.go:44-52,417-437`; `interp/dbcore.go:420-432` | codec contract ("exactly one pointer") | B1 §P6-B-004, B2 §P6-B-006 | P6-B2 | multi-pointer reject test |
| P6-014 | ACCEPTED | Low | C | `serve.go:689-719`; `interp/route.go:113-211` | D-RESP (client fault ≠ 500) | C2 §P6-C-M2 (obs.) | P6-B1 | unknown-param 400 test |
| P6-015 | UNDECIDED | Low–Med | C | `serve.go:456-481,562-563`; `program.go:235-243`; `check/headline.go:311-313`; `syntax/lex.go:620-631` | consent surface | C1 §H-C3, C2 §P6-C-M4 | P6-B1 (post R-1) | banner-escape golden |
| P6-016 | UNDECIDED | Low | C | `serve.go:551-572,302-313,385` | consent surface (channel) | C1 §H-C4, C2 §P6-C-M5 | P6-B1 (post R-2) | redirect/print-interleave test |
| P6-017 | UNDECIDED (lane gap) | Low/Info | D | `interp/identity.go:32-40,173` | CSRF/taint (demo tier) | A1 §X-1 only | design / Lane D | auth_core HMAC test |
| P6-018 | DEFENSE-HELD | Info | A | `interp/program.go:220-227` | RUN-1 (case) | A1 §X-2 | optional P6-B1 | `run --route` case test |
| P6-019 | DEFENSE-HELD | none | A | `serve.go:668-687`; `syntax/parse.go:331-345` | exact method | A1/A2/C1/C2 | — | method matrix |
| P6-020 | DEFENSE-HELD (refuted) | none | A | `serve.go:239-272` | loopback spelling | A1 §P6A1-06 | — | `--listen` refusal matrix |
| P6-021 | DEFENSE-HELD | none | C | `serve.go:668-687` | no method list | C1/C2/A1/A2 | — | HEAD/unknown 404 |

### Crack map (which lanes yielded what)

- **A (transport/session):** two medium DoS/retention families (token map, lock), one conditional network-invariant residual (localhost resolver), one low cookie-flags decision. No authz bypass. Defenses strong (method, preflight, 1 MiB).
- **B (data plane):** the register's **two Highs** — the trust family — plus frame-kill, clobber, and the boundary doc. The served path held; the *foreign* is where the claim breaks. Highest-yield lane.
- **C (D-RESP/oracle/consent):** the pre-auth oracle (medium, credential-free) and the preflight-parity residual; consent surface entirely UNDECIDED (both slots ran out of budget before repro).
- **D (taint/login/TTL/grants):** **dark — no slot output.** TTL is entirely unsampled; R4's design-note gate is untested.

---

*Provenance: consolidation only; no `belay` source touched. All probe artifacts remain under the slots' `/tmp/opencode/**` scratch trees. Written as `agent:implementation-specialist` (lead consolidation).*

---

# Addendum A — Lane D integration (flint, slot D1)

**Appended 2026-11-30 after Lane D landed.** Source: `findings-security-flint-pass6.md` (slot D1, `opencode-go/iceman-contributor-free`; second-opinion lane D2 `beam-free` not yet reported). This addendum **supersedes** three passages above and nothing else: §2's severity counts, §5's residue count/composition ("Lane-D gap" entry), and §6's "Coverage gap to record" bullet + §7's crack-map Lane-D line. The §1 dedup table, §3, §4 ledgers and Phase-A rows are unchanged and remain valid.

## A.1 Provenance caveat — the register now has mixed pins

**Lane D ran at HEAD `7067962`, not `646a728`** — the slot records "P6-B1/B2 fixes included; freshest truth to probe." Consequences that must be carried into the register:

- Lane D's evidence is **post-dated** relative to every other row. It is valid against the *repaired* serve/data-plane thread; it cannot corroborate or refute A/B/C rows graded at `646a728`, and no A/B/C row is hereby re-verified at `7067962`.
- The Lane-D findings are disjoint from all 21 existing rows, so no grade in §1 is affected. But the §7 register's implicit single pin is now wrong: **§7 rows P6-001…P6-021 are `@646a728`; P6-022…P6-028 are `@7067962`.** Add a per-row pin column before publishing `pass6-register.md`.
- Note also: P6-D-001/P6-D-002 are about TTL/clock, untouched by the B1/B2 repair batch, so the pin delta does not weaken them. P6-D-003's brute-force probe and P6-D-006's flag matrix likewise probe code the repair batch did not touch.

## A.2 Lane-D rows (unified ids P6-022…P6-028)

| ID | Lane | Hypothesis (unified) | Verdict | Severity | Corroborating slot | Smallest repair |
|---|---|---|---|---|---|---|
| **P6-022** | D | **The gym's logical clock never advances on the serve path, so the session TTL never fires.** `nowMillis()` reads `demoEpoch + clockAt*clockStepMillis` without advancing; `callClock` is the only advancer and no serve fixture route calls it; sessions mint `ExpiresAt = nowMillis()+TTL` that can never come due for the life of the process. | **CONFIRMED** (design) | **High (design)** | D1 only (single lane, single slot) — *needs the D2 second opinion* | **Design note first (R4):** either (a) advance/refresh the logical clock per request in the serve runtime, or (b) document the demo tier's TTL as observation-driven/test-only and state that serve sessions do not expire until restart. No hot-fix may land before the note. |
| **P6-023** | D | **`SetSessionTTL` is never called from policy on the serve path; the demo tier runs its 12 h default and the policy override is unreachable.** Demo gym = `DefaultSessionTTLMillis` (12 h); authcore = sealed 900 s default that *does* honour `BELAY_AUTH_TTL_SECONDS`, forwarded by `serve.go:452-463`. Tiers diverge. | **CONFIRMED** (demo tier); **REFUTED** for authcore wiring (present) | Medium | D1 only | Fold into the P6-022 design note: wire `gym.SetSessionTTL` from the resolved policy on serve, and/or loudly document the demo tier's test-only 12 h. Keep authcore env forwarding as the production path. |
| **P6-024** | D | **No login throttle or lockout.** 23 failed logins all return the same `401 denied`, and correct credentials still authenticate immediately afterwards — no attempt budget, no backoff, no lockout. | **CONFIRMED** | Medium | D1 only | Add a login attempt budget. The vocabulary hook already exists (`at_most` / the `public_write` iteration arc), so this is a *mechanical* fix shaped as an `at_most` budget rather than a new policy mechanism — batch candidate, see A.5. |
| **P6-025** | D | **Seeded demo credentials are live on any served fixture** (fixed table in `SeededUsers`, emailed as "test credentials, not secrets"). | **CONFIRMED** (by design) | Low | D1 only; corroborates P6-017 | Doc note: demo credentials are test-tier only; the production tier requires the `go.auth_core` foreign. No code change on the demo tier. |
| **P6-026** | D | **`Tainted<Int>`/`Tainted<Bool>`/union-typed route params bypass the clean-`String` `E_TAINT` rule.** | **REFUTED** | none | D1 | None. `routeParamCleanString` (check/scope.go:791-804) flags union alternatives; typed params parse and need no taint mark; unions are refused at bind as "not request-bindable". **Closed.** |
| **P6-027** | D | **`serve` enforces `--listen` but not the other governed grants.** | **REFUTED** (single conjunction holds) | none | D1 | None found. Missing `--listen` → exit 2; `0.0.0.0` refused; `--fs-real`/`--as` rejected as undefined flags; unset `--foreign-env` → exit 2; **`--no-enforce` is gated by the same `enforcePolicy` as `run`**. Regression-pin the matrix. |
| **P6-028** | D | **Does the production authcore tier over `belay serve` carry the policy TTL end to end?** Serving `testdata/identity/auth_core.belay` with `--foreign go.auth_core=…` failed pre-serve with `E_WORLD-1` (`DbReadCapability` not provided by world `demo`; fixture declares world `apsis_web` with `fs_root: "./data"`). | **UNDECIDED** | undetermined (High if it mirrors P6-022; Low if the fallback just tightens) | D1 only | Residue **R-12**. Decide with a world-resolvable fixture; do not treat P6-023's authcore wiring as proof the *served* path honours it. |

**Lane-D verdict counts: CONFIRMED 4 · UNDECIDED 1 · DEFENSE-HELD/REFUTED 2.**

## A.3 Updated severity counts (supersedes §2)

| Severity | Phase A/B/C | Lane D | **Total** |
|---|---|---|---|
| **High** | 2 | +1 (P6-022) | **3** |
| **Medium** | 9 | +2 (P6-023, P6-024) | **11** |
| **Low** | 3 | +1 (P6-025) | **4** |
| Low–Med (if confirmed) | 1 | — | 1 |
| Low (if confirmed) | 1 | — | 1 |
| Low/Info | 1 | — | 1 |
| Undetermined (UNDECIDED) | — | +1 (P6-028) | 1 |
| Info / none | 4 | +2 (P6-026, P6-027) | 6 |

**Verdict totals across 28 unique findings:**
- **CONFIRMED 18** — 3 High, 11 Medium, 4 Low
- **UNDECIDED 4** — P6-015 (Low–Med), P6-016 (Low), P6-017 (Low/Info), P6-028 (undetermined)
- **DEFENSE-HELD 3** — P6-018, P6-019, P6-021
- **REFUTED 3** — P6-020, P6-026, P6-027

*Lane yield: A = 0 High, B = 2 High, C = 0 High, **D = 1 High** (design). Lane D is the only lane besides B to move the High count, and its High is a **design** gap the R4 gate already anticipated — which is the strongest signal that R4 was correctly scoped.*

## A.4 Ranking delta

- **By severity (register order):** the top of the table is now P6-001, P6-002 and **P6-022** — three Highs. P6-022 enters at #3.
- **By exploitability (the report's top-3) — unchanged:** (1) the Lane-B trust family P6-002 + P6-001 (+P6-009), (2) the pre-auth enumeration oracle P6-006, (3) the `update_for` clobber P6-010. **P6-022 ranks below these on exploitability** because it is demo-tier-only (the production authcore tier carries a sealed 900 s default), it grants no cross-user authority, and it needs a stolen demo token to matter — but it must not be *ordered away*, since "session never expires for the life of the process" is a real property of the tier people demo with.
- **Full updated ordering (severity, then exploitability):** P6-001/P6-002 (High) · **P6-022 (High, design)** · P6-006 · P6-010 · P6-008 · P6-003+P6-004 · P6-005 · **P6-024** · **P6-023** · P6-011 · P6-007 · P6-009 · P6-015 (lead) · P6-012 · P6-013 · **P6-025** · P6-014 · P6-016 · P6-017 · P6-018/019/020/021/026/027 (clean).

## A.5 Phase-B residue — updated (supersedes §5's count/composition)

§5's R-1…R-11 stand as written, except that **R-9's framing changes**: Lane D *did* run, so the taint/login/grants half of "Lane D is dark" is now **closed** (P6-026, P6-027) and the login/TTL half is **decided** (P6-022…P6-025, with the TTL items routed to the design lane rather than Phase B). What remains of R-9 is the narrow X-1 question only: the demo-tier `demo-csrf-<user>` forgery and the unexercised production HMAC path — Lane D did **not** sample it (its roster was H-D1…H-D6), so P6-017 stays UNDECIDED and R-9 stays open with that narrowed wording.

**R-12 (new) — Authcore tier TTL over `belay serve` (P6-028, UNDECIDED).**
*Question:* With a world-resolvable fixture (world `apsis_web` with its `fs_root`, `DbReadCapability` supplied, `--foreign go.auth_core=…`), does the served authcore path (a) honour `BELAY_AUTH_TTL_SECONDS` forwarded from the policy, (b) clamp to `MaxSessionTTL`=24 h, and (c) actually expire a session against the **authcore's** clock rather than the gym's frozen logical clock? Blocks: whether P6-022's "TTL never fires" is demo-only or a serve-wide property. *Deliverable:* one served-probe run with a short TTL that observes a real expiry (or a documented statement that the production tier cannot be served yet, with the world-resolution fix named). Assign to `kimi-k2.7-code` — this is a code-path trace plus one fixture repair, not a re-sweep.

**Residue count: 12 entries — 10 open (R-1…R-9 narrowed, R-12 new), 2 closed by B2 (R-10, R-11).**

**R4 routing (unchanged in substance, now evidenced).** Both TTL findings are **design-lane work, not fix-batch work**:
- **Clock semantics (P6-022)** and **demo-tier TTL wiring (P6-023)** → a single design note, user-reviewed, before any code. R4's carve-out from §6.2 is now *load-bearing* rather than preventive: it is the one batch that must not be opened mechanically, and the note must resolve (i) whether the serve runtime advances the logical clock per request (determinism cost) or (ii) whether the demo tier's TTL is documented as observation-driven and test-only, plus (iii) whether `gym.SetSessionTTL` is wired from the resolved policy.
- **P6-028** is the evidence that decides which answer (i)/(ii) the note may assume, so **run R-12 before the note is written.**

## A.6 Batch slicing — delta to §6

Two changes; everything else in §6 stands.

1. **New batch candidate: P6-B1d — login attempt budget (P6-D-003 / P6-024).** Mechanical, in the P6-B1 serve-adapter batch rather than the design lane, because the design vocabulary already carries the hook: implement the budget as an **`at_most`-shaped** limit (attempts per identity per window) consuming the existing `public_write`-style iteration arc, so no new policy mechanism is invented. Sizing decisions for the batch (window length, keying by subject vs peer address — noting v1 is loopback single-tenant, so the honest default is per-subject, in-process, cleared on restart like the token map) belong in the batch's design line, not a separate note. Regression: a fixture that exhausts the budget and asserts the 24th attempt is refused while a correct credential on a fresh subject still authenticates.
2. **P6-B1 gains a doc item: P6-025** (seeded credentials are test-tier only; production requires `go.auth_core`) — accepted-design, one paragraph in `GRAMMAR.md`, no code.

**Coverage gap — CLOSED.** §6's "Lane D ran zero slots" bullet and §7's "D: dark — no slot output" line are **superseded**: Lane D now yields 1 High (design), 2 Medium, 1 Low, 2 refuted defenses, and 1 residue question. Plan-batch P6-B4 (taint, login, TTL, grants) therefore has Phase-A input, and it splits cleanly three ways: **taint** → closed (P6-026), **grants** → closed and regression-pinnable (P6-027), **login** → P6-B1d, **TTL** → design lane. P6-B4 as a standalone batch is retired; its contents are redistributed. Lane D2 (`beam-free`) is still outstanding and should be run as the second opinion on P6-022/P6-023 specifically — those are the only High-severity rows in the register with a **single** lineage.

## A.7 Defense ledger — Lane D additions (appends §4)

- **Taint seam, typed/union params** — `Tainted<Int>`/`Tainted<Bool>`/union alternatives do not bypass `E_TAINT`; typed params parse from the request by design; unions are refused at bind as not request-bindable. **(D1)**
- **Governed-flag conjunction** — `--listen` is mandatory, non-loopback refused, unknown governed flags (`--fs-real`, `--as`) rejected at parse, unset `--foreign-env` fatal, and **`--no-enforce` passes through the same `enforcePolicy` gate as `run`**. No serve-only grant bypass. **(D1)**
- **Constant-time credential compare** — `login` compares in constant time across all seeded users (no early-exit user oracle); the brute-force finding is *rate*, not *shape*. **(D1, code)**
- **Wrong-creds ≡ no-creds** — reconfirmed on the served fixture (23 failures, all identical `401 denied`). **(D1; corroborates C2)**

---

*Addendum provenance: integration only; the `belay` repo was not modified. Lane D's pin (`7067962`) differs from the Phase-A pin (`646a728`) and is recorded per A.1.*

---

# Addendum B — Phase-B closeout (pass-6 register closed)

**Appended after Phase B landed.** Source: `findings-security-deepseek-pro-pass6-phaseb.md` (6/6 DECIDED). This addendum **supersedes** §2's counts (again), §5's residue composition, A.3's totals, A.5's residue count, and A.6's batch delta. It is the last piece of the register: after it, Phase-B adjudication work is **done**, and the only live work is the **design lane** plus three mechanical queue items.

## B.1 Provenance

- **Model substitution, recorded not silent:** `kimi-k2.7-code` (the §5.1 strong-model default) had its endpoint down; the slot ran on **`opencode-go/deepseek-v4-pro`** — the approved strong-model substitute named in §5.1 (cross-layer reasoning / residue adjudication) and outside the R1 barred set. Not a violation; recorded so the manifest is honest.
- **Pin:** `7067962` ("P6-B2: data-plane fixes"), probe binary SHA-256 `cdd43315f7eaa7625fea13bb84fc5081718e1c1a09d7436554ad72f3274e6074`. Same pin as Lane D. Final pin story: **P6-001…021 `@646a728`; P6-022…029 `@7067962`.**
- **Method compliance:** six questions, one verdict each, no re-sweep, no lane. Exactly the §5.1 shape ("one follow-up per model, each with a single question and a required DECIDED output"). Residue-only spend: the $0 free tier did all discovery; the strong model touched nothing that a free slot had not already scoped.

## B.2 Phase-B verdicts folded in

| Q | Finding | Phase-A state | **Phase-B verdict** | Evidence (verbatim anchor) |
|---|---|---|---|---|
| Q1 | **P6-015** banner injection (R-1) | UNDECIDED, Low–Med | **DEFENSE-HELD** — `escapeBanner` (serve.go:544-570) escapes `\n \r \t \\` and every byte `<0x20`/`==0x7f` as `\u%04x`, applied to headline lines, `dataBannerLine`, and `escapedRouteNames`. | Checker-clean `route GET /z<ESC>7x public`; banner renders `[GET /z\u001b7x]`; hexdump shows six ASCII bytes, **no raw `1b`**. Second fixture `fs_root: "./data\nX"` renders `data\nX/` while the root still resolves. **Closed.** |
| Q2 | **P6-016** banner redirect (R-2) | UNDECIDED, Low | **CONFIRMED — Low.** Banner is **stdout-only**, no stderr mirror, no TTY-gated ack. `> /dev/null` discards it and the server keeps serving (200 on a live route, empty `.err`). `\| head -1` → **exit 141 (SIGPIPE)** — fail-closed on write *error*, not on write *discard*. Program `print` shares the same stdout. | `serve … > /dev/null` → `/z%1b7x` 200, `/nope` 404, stderr empty. → **consent-channel question, design lane.** |
| Q3 | **P6-014** requestParams matrix (R-4) | CONFIRMED Low (500s) | **FIXED** — precedence **path > form > query > defaults**, first-value-wins within query/form; unknown param, bad `Int`, `%zz` form, 1.1 MB body all → **400 `BadRequest.parameter` / `BadRequest.form`**; `POST /nonexistent` still 404. **One new residual** → **P6-029**. | 15-cell matrix; `GET /fp/1?id=2`+form 3 → `1`. Sealed binder unchanged: no precedence or `:name` shadowing reaches `Principal`/`Session`/capability. |
| Q4 | NUL-in-`:id` (R-5) | OPEN | **CLOSED — 400 `BadRequest.parameter`.** `%00` decodes, `ParseInt("1\x00")` rejects → `MarkClientFault` → 400. No truncation to `1`, no row, no SQL reach — on **both** `serve_gym` and `serve_db`. | `/student/1%00/report` → 400 on both; `/student/%31/report` → 200 row. |
| Q5 | **P6-003 / P6-004** token map (R-6) | CONFIRMED Medium ×2 | **FIXED; re-mint REFUTED.** Cap **10 000**, rotation deletes prior tokens per session id, `evictCookiesOverCap` logs. 100 k logins → **exactly 90 000 evictions** (`grep -c` = 90000, byte-for-byte `100000−10000`). Same-id route shape is **inexpressible** (P6-007 deadlock). Parity fix live: read-only session on `Principal<…,Write>` → **403 `AuthError.csrf`**; no cookie → 401. | RSS 12 MB → 213 MB at 100 k (see residual). |
| Q6 | **P6-005** lock stall (R-7) | CONFIRMED Medium | **FIXED.** `w.Write` happens **after** `rt.run` releases `rt.mu`; lock held only over preflight + serialized `run`. Concurrent `/fast` during a blocked 2 MiB write: **0.001 s**, four times. The A1 14.21 s stall is gone. | 2 MiB non-reading client + `GET /fast` → `latency=0.001s` ×4. |

**Two verdicts the task did not name, folded in because the evidence decided them:**

- **P6-007 → split.** (a) The **parity** half is **FIXED** and verified (403 vs 401 now correct on a real write route — Q5's probe). (b) The **write-bit bootstrap deadlock** remains and is *the same* deadlock that keeps same-id re-mint inexpressible → still **design-note-first**. Net: the documented D-RESP contract (`expired`/`csrf`) is now honoured at the preflight, not only in `MapRouteResponse`.
- **P6-003/004 residual → `gym.sessions` retention.** The token map is fixed; the *session store* is not: no cap, no proactive sweep, ~2 kB/entry retained until each id is individually re-presented post-expiry (213 MB cumulative VmRSS at 100 k logins, 12 h default TTL bounds *lifetime* but not *retention*). **Not an unbounded-map bug** — TTL-bounded — so it is design-lane sizing, not a crack.

## B.3 Final disposition of all 29 rows (the register, closed)

`FIXED-V` = verified over the wire by Phase B; `FIXED-C` = batch landed at `7067962`, **not** re-probed by Phase B (r2 debt); `HELD` = defense-held; `REF` = refuted; `A-D` = accepted-design; `DESIGN` = design-lane carry; `OPEN` = mechanical, queued.

| ID | Sev | Claim | Final status | Note |
|---|---|---|---|---|
| P6-001 | High | scope totality | **DESIGN** | trusted-consumer-vs-MAC fork |
| P6-002 | High | scope totality | **FIXED-C (gate) / DESIGN (trust root)** | raw ops **admin-gated** per `7067962`, so a credential-free dump is gone — but the gate is an *asserted* `Admin` scope, i.e. the same trust root as P6-001. Reachability narrowed; the fork still governs. |
| P6-003 | Med | D-SESS | **FIXED-V** | 10 k cap, 90 k evictions |
| P6-004 | Med | D-SESS | **FIXED-V / REF** | rotation ⇒ ≤1 live handle; same-id inexpressible |
| P6-005 | Med | availability | **FIXED-V** | 0.001 s concurrent during blocked write |
| P6-006 | Med | D-RESP no-existence-leak | **OPEN** (narrowed) | 500→400; 400-vs-404 still separates POST routes; private-POST cell untested — **R-13** |
| P6-007 | Med | D-RESP parity | **FIXED-V (a) / DESIGN (b)** | 403/401 correct; write-bit bootstrap still design |
| P6-008 | Med | data-path availability | **FIXED-C** | B2 frame discipline; r2 re-probe owed |
| P6-009 | Med | confidentiality boundary | **FIXED-C (doc) / DESIGN (wording)** | the file boundary is documented at `7067962`; whether the wording may claim more than "the file is the boundary" is set by the fork |
| P6-010 | Med | write integrity | **FIXED-C** | merge semantics; r2 re-probe owed |
| P6-011 | Med | D-NET loopback | **FIXED-C** | resolve-once/recheck; only R-3 can prove it |
| P6-012 | Low | cookie guarantee | **A-D** | deployment decision (Secure/`__Host-` at TLS) |
| P6-013 | Low | codec hygiene | **FIXED-C** | exact-one-pointer; r2 re-probe owed |
| P6-014 | Low | client fault ≠ 500 | **FIXED-V** | unknown/bad-typed/malformed/oversize → 400 |
| P6-015 | Low–Med | consent injection | **HELD** | `escapeBanner` verified; golden-test it |
| P6-016 | Low | consent channel | **DESIGN** | stdout-only, silent under `>/dev/null` |
| P6-017 | Low/Info | demo CSRF / HMAC | **OPEN** | R-9 probe (Lane-D roster skipped X-1) |
| P6-018 | Info | RUN-1 case-fold | **HELD** | optional exact `Program.Route` |
| P6-019 | none | method case | **HELD** | 4/4 slots |
| P6-020 | none | loopback spellings | **REF** | matrix holds |
| P6-021 | none | HEAD/method list | **HELD** | uniform 404 |
| P6-022 | High (design) | TTL never fires | **DESIGN** | R4 clock fork |
| P6-023 | Med | demo TTL divergence | **DESIGN** | same fork (`SetSessionTTL`) |
| P6-024 | Med | no login throttle | **OPEN** | P6-B1d `at_most` budget |
| P6-025 | Low | seeded creds | **A-D** | one doc paragraph |
| P6-026 | none | taint bypass | **REF** | closed |
| P6-027 | none | grants gap | **REF** | closed, regression-pin |
| P6-028 | undet. | authcore TTL over serve | **DESIGN** | R-12 feeds the fork |
| **P6-029** | **Low** | **missing param, no default → 500** | **OPEN — new from Q3** | `!supplied` arm (route.go:185-189) never calls `MarkClientFault()`; **one-line repair → P6-B1e** |

## B.4 Final counts (supersedes §2 and A.3)

| Disposition | Rows | Ids |
|---|---|---|
| **FIXED, verified over the wire** | **5** | P6-003, P6-004, P6-005, P6-007(a), P6-014 |
| **FIXED, batch landed, r2 re-probe owed** | **6** | P6-002 (gate), P6-008, P6-009 (doc), P6-010, P6-011, P6-013 |
| **DEFENSE-HELD** | **4** | P6-015, P6-018, P6-019, P6-021 |
| **REFUTED** | **3** | P6-020, P6-026, P6-027 |
| **ACCEPTED-DESIGN** | **2** | P6-012, P6-025 |
| **DESIGN-LANE carry** | **5** | P6-001, P6-016, P6-022, P6-023, P6-028 (P6-002/P6-009 keep their trust-root/wording half here) |
| **OPEN, mechanical** | **4** | P6-006, P6-017, P6-024, P6-029 |
| **Total** | **29** | |

**Live severity at close.** Three High + one High-design: P6-001/P6-002 (trusted-consumer fork — P6-002's raw verbs are now admin-gated, but the gate rests on an asserted scope, so its severity is carried by P6-001's trust root) and P6-022 (design fork) — **zero Highs are unfixed-and-verified-exploitable in shipped code.** Fourteen rows carry ≥Medium; every one is either fixed (11, counting P6-002/P6-009), design-carried (4), or a narrowed oracle awaiting a mechanical fix (1). No row remains "unknown and unassigned."

**Versus the pre-Phase-B picture (28 rows, 18 CONFIRMED / 4 UNDECIDED / 3 HELD / 3 REF):** 5 CONFIRMED→FIXED-V, 1 UNDECIDED→HELD, 2 UNDECIDED→FIXED-V/REF, 1 UNDECIDED→CONFIRMED-Low, 1 UNDECIDED→CONFIRMED-Low-*new row*, 2 UNDECIDED remain (design). **No CONFIRMED Phase-A finding was overturned**, and no free-tier crack was a false positive.

## B.5 Residue closeout

**Closed by Phase B (8):** R-1 banner injection (HELD) · R-2 H-C4 (decided → design item) · R-4 precedence matrix (decided; residual spun to P6-029) · R-5 NUL-in-`:id` (400) · R-6 token scale + same-id (FIXED/REF) · R-7 slow-write (FIXED) · R-10 served-path scope (B2) · R-11 poison-row (B2).

**Still open (5):**

| # | Item | Type | Blocking question / deliverable |
|---|---|---|---|
| **R-3** | localhost resolver residual (P6-011) | probe | Host with a non-loopback address on a real interface: poison `localhost` → it, confirm the public bind, then confirm resolve-once + all-`IsLoopback` + post-`Listen` recheck refuses. One fixture, one run. |
| **R-8** | cookie tossing / `Secure` / `__Host-` (P6-012) | probe | Target browser: can a same-site `http://localhost:OTHERPORT` page set/override `belay_session`? Does `Secure` work on `http://localhost` (making `__Host-` adoptable now)? |
| **R-9** | demo CSRF + production HMAC (P6-017) | probe | Is `demo-csrf-<user>` reachable outside the test tier; is the `go.auth_core` HMAC path exercised in-tree? (Lane D ran H-D1…D6 and did **not** sample X-1.) |
| **R-12** | authcore TTL over serve (P6-028) | **design-lane input** | World-resolvable fixture (`apsis_web`, `DbReadCapability`, `--foreign go.auth_core=…`): does the served authcore path honour the forwarded policy TTL and expire on **its** clock? Decides whether P6-022 is demo-only. |
| **R-13** | pre-auth oracle residual (P6-006) | probe | Private `POST` route + malformed/oversized body, no cookie: 400 (binder, enumerable) or 401 (preflight, closed)? One cell. |

**Residue: 13 entries — 8 closed, 5 open (2 of them design-lane inputs).** No entry was dropped; the R-numbering is stable and append-only.

## B.6 The design lane — 5 decisions, no code before each

This is the whole of the remaining *judgment* work. All five are user-facing decisions, not engineering tasks.

1. **Trusted-consumer vs MAC the scope** (governs P6-001, P6-002, P6-009; blast radius of P6-010). Choose (a) attest the scope with a MAC/signature and a foreign-authoritative clock, or (b) declare belay-db a trusted consumer, scoped-only on the wire, file-as-boundary, confidentiality pushed to deployment. **The served path already holds under both** — B2 closed the escalation question — so this fork is purely about what the docs may claim.
2. **R4 clock/TTL fork** (P6-022, P6-023, P6-028). Either the serve runtime advances the logical clock per request, or the demo tier's TTL is documented as observation-driven and test-only; plus whether `gym.SetSessionTTL` is wired from the resolved policy. **R-12 must be run before the note is written**, because it decides what assumption the note may make about the production tier.
3. **Consent channel** (P6-016). Banner to stderr, or both with one canonical channel, or TTY-gated acknowledgement; and separate the program `print` sink from the consent channel so a captured log can't conflate them.
4. **`gym.sessions` retention** (P6-003/004 residual). Add a sweep/aged-out delete + a documented max, or accept the 12 h TTL as the bound. Sizing only — no security decision.
5. **Write-bit bootstrap** (P6-007b). Mint `Write` at login, or allow `verify_csrf` from a read principal. Today no served write route is reachable; that is fail-closed, not a hole — which is why it is a design call, not a hot-fix.

## B.7 Batch closeout

- **P6-B1 — serve adapter:** effectively **landed** at `7067962` for its verified half (token cap/rotation, lock scope, parity mapping, client-fault 400s). Its **unlanded remainder** is the *ordering* fix (body-parse after preflight) → this is precisely what keeps P6-006/R-13 alive. Treat as **P6-B1f — uniform pre-auth ordering**.
- **P6-B1d — login attempt budget** (P6-024): still queued, still `at_most`-shaped, still mechanical.
- **P6-B1e — missing-param → 400** (P6-029): **new**, one line — `MarkClientFault()` on the `!supplied` branch of `bindRouteArgs` (route.go:185-189) — plus a golden test asserting `BadRequest.parameter` for every binder rejection class.
- **P6-B1g — banner escape golden test** (P6-015 regression): pin `\u001b`/`\n` rendering so the fix cannot silently regress.
- **P6-B2 — data plane:** "P6-B2: data-plane fixes" is the commit at `7067962` — frame cap with supervision, exact-one-pointer codec, `update_for` merges, **raw ops admin-gated**, **the file boundary documented**. Rows P6-002, P6-008, P6-009, P6-010, P6-013 are **FIXED-C** and owed a wire re-probe in r2. Two cautions for r2: (i) "admin-gated" is an *asserted* scope, so P6-001's attestation fork still governs what that gate is worth; (ii) the doc must not be read as closing P6-001 — it documents the boundary, it does not attest the scope.
- **P6-B3 / P6-B4:** retired (content absorbed into P6-B1, B2, and the design lane).
- **Next:** `pass6-b-decisions.md` (one page: the 5 design decisions with the R-3/8/9/12/13 evidence attached), then **r2 re-audit**, which must reproduce the 5 FIXED-V claims and re-probe the 4 FIXED-C rows.

## B.8 Pass-6 bottom line — the methodology verdict

**28 register rows + 6 Phase-B decisions = 34 findings assessed; 29 rows final** (one new low residual carved from Q3).

- **X = 5 confirmed-fixed and verified over the wire** (P6-003, P6-004, P6-005, P6-007a, P6-014), **9 landed** counting the four batch-claims awaiting r2 (P6-008, P6-010, P6-011, P6-013).
- **Y = 7 defense-held / refuted** (P6-015, P6-018, P6-019, P6-021 held; P6-020, P6-026, P6-027 refuted).
- **Z = 5 rows carried to the design lane across 5 decisions** (P6-001, P6-016, P6-022, P6-023, P6-028; plus the trust-root half of P6-002 and the wording half of P6-009, and 2 residual sub-items — `gym.sessions`, write-bit bootstrap), joining 2 accepted-design rows and 4 queued mechanicals.
- **Two cracks are real and still open by design, not by neglect:** the scope-attestation boundary (P6-001, and the trust root under P6-002's new admin gate) and the demo TTL (P6-022). Both are *claims* problems decided by a human, not bugs a batch closes.

**The free-tier-first thesis held, measurably:**

1. **Calibration passed, so the panel was not toothless.** H-A4 was verified 4/4 slots; H-C1's mapping was reproduced over the wire before any finding was trusted. A clean read from these models means something.
2. **Cross-lineage corroboration worked as designed.** Nine of the Phase-A confirms had two independent lineages (A1/A2, B1/B2, C1/C2), and the panel *self-corrected* without the strong model: B2's evidence downgraded B1's "type confusion" to "lossy decode" and B1's "defense-held clobber" to "raw-consumer clobber" — two disagreements resolved by probe, not by authority. **Zero CONFIRMED cracks were later overturned**; no free-tier find was a false positive.
3. **The strong-model budget bought only the residue.** Six questions, all previously scoped by free slots, all DECIDED, zero re-exploration, zero new sweeps, one model, one pass. Every dollar went to a question a free slot had already made precise.
4. **The one methodological gap is named, not hidden:** the single-lineage Highs (P6-022/P6-023) were carried to a design note rather than given a Lane-D2 second opinion — acceptable because the design-note review *is* the second opinion, but it is why D2 remains the one outstanding slot.

**Register state: CLOSED for pass 6.** Remaining work is a design-note cycle (5 decisions), four small mechanical items (P6-B1d/e/f/g), and r2 re-audit. Nothing in the `belay` repo was modified by this consolidation.

---

*Addendum B provenance: integration only; the `belay` repo was not modified. Phase-B pin `7067962`; Phase-A pin `646a728`. Model substitution (`kimi-k2.7-code` → `deepseek-v4-pro`) recorded per R1.*
