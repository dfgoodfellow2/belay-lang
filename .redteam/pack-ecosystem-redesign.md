# The pack ecosystem, redesigned — one pack kind, content-addressed, under the construct

> **STATUS: DRAFT — REDESIGN, PENDING RATIFICATION.** Design note only, written 2026-12-01. No repository change; no code has been generated from this note. Nothing under `Personal/belay`, the vault, or dotfiles was modified during this pass — read-only recon at `4ee406b`, writes only under `.redteam/`. This note **replaces** `pack-ecosystem-design.md`, which is retired as dormant and is not resumed (see §1). It closes the design question the old note left open: a pack is one thing, not two.
>
> This note is the anti-drift record. Per the user's ratification of MF (D-MF-10, "the pack design is redone against MF's reality"), this note — not the old one — is the public shape of packs. The shape changes again only by another ratified note that names this one.

**Status:** DRAFT — REDESIGN, PENDING RATIFICATION (design note, 2026-12-01).
**Repo:** `~/Projects/Personal/belay` @ `4ee406b` ("the `*_by` aggregate family"), read-only recon; this pass wrote only under `.redteam/`.
**Supersedes:** `.redteam/pack-ecosystem-design.md` (retired; its R1 and its `fn`/`type`-exclusion are the artifact of the pre-MF no-runtime premise and are now reversed — see §1).
**Depends on:** `.redteam/mf-arc-design.md` (the construct: three layers, one resolution, the explicit source list, the construct `Digest()`).
**Deliverable owner:** implementation-specialist. **Decision owner:** the lead + user.
**Scope:** record the redesigned pack ecosystem — one content-addressed pack kind, the trust unit, the admission seam, the namespace and import surface, route and law-scope rulings, the C-tier limit, the auth pack as first consumer, and the build order. **Not in scope:** implementing anything, fetching or installing, touching the repo, or scheduling past the ruling.

---

## 0. The frame — a pack is content the construct admits, not a mechanism the toolchain chooses between

The old note asked a question that no longer has two answers. It framed packs as a fork: a **published verbs registry** (checker-governed, compile-time) versus a **source-level code library** (the "libraries of laws, not only libraries of code" aspiration), and ruled that v1 was the registry half because "the multi-file runtime does not exist." That ruling was correct for its premise. The premise is gone. MF lands the multi-file runtime: the construct resolves N sources once, and every engine — check, run, build, serve — consumes the one resolved program (`mf-arc-design.md:16–30`).

With MF in place there is no reason for a pack to be a registry-only artifact. A pack can carry `fn`/`type` source because the runtime can now resolve it. So the fork collapses. **A pack is one content-addressed shape: a set of modules plus a signed manifest that declares what they carry — verbs, fns, types, laws, foreign declarations — resolved by the consumer's construct under one identical trust-and-pin machinery.** The verbs/source split was a workaround for a missing runtime, not a design truth.

One sentence: **a pack is a refused-or-admitted content set; the construct is what admits it; the pin is why it may.**

The refusals stop being "what kind of pack is this?" and become "what content type is this?" That is the whole redesign: refusals by content type, never by pack kind.

---

## 1. The ratified ruling — one pack kind, verbatim

The user ratified on 2026-12-01, and this note does not relitigate it. Quoted in full:

> **ONE pack kind, not two.** The verb-registry vs source-pack split was an artifact of the pre-MF no-runtime premise. Post-MF a pack is a single content-addressed shape: a module set + a signed manifest declaring what it carries (verbs, fns, types, laws, foreign declarations), resolved by the consumer's construct under one identical trust/pin machinery. Refusals are by CONTENT TYPE, never by pack kind: no trust files in the pack tree (E_PACK_TRUSTFILE), no world declarations (the consumer's world stays consumer-owned), no capability widening, no binaries. Verbs are unique to this language and MUST be packable. OPEN QUESTION the note must rule: are ROUTES a carryable content type? (test: is it a declaration the construct already resolves, or does it smuggle authority — a world, a capability grant, an executable? recommend a ruling.)

### 1.1 What the ruling retires

The old note's **R1** (pack v1 = registry only; no `fn`/`type`/`enum`/`route`/`world`) and its §3.1 "why not `fn`/`type` in v1" argument are **retired**. Their three supporting claims are each answered by MF:

| Old claim | Status under MF |
|---|---|
| "There is no multi-file runtime." | **False.** The construct is the multi-file runtime (`mf-arc §0, §3.2`). |
| "The C backend refuses identity, so a code library that mints identity hits a wall." | **Still true, and still a C-tier limit — not a pack-kind limit.** The limit applies to a pack's content the same way it applies to first-party content (§7). It does not forbid the pack from carrying the code; it forbids compiling that code for the C backend. |
| "The honest unit is the registry; it needs no ABI, no linking, no resolution." | **Superseded.** A source pack needs no ABI and no linking either: the construct resolves its modules into the consumer's one dictionary exactly as it resolves a first-party module. Admission is resolution, not linkage. |

The old note's D-P-3 ("pack v1 = registry plus pinned foreigns, not a code library") is **superseded by the ruling**. D-P-1, D-P-2, D-P-4 through D-P-7 survive unchanged and are restated compactly below.

The old note's **R7** survives but is sharpened: the pack *identity* is still the path `acme/auth`; the *citation* is still two segments `alias.verb`; `use` still stays the module qualifier. What changes is that a pack now also has a module set, so the import surface needs one statement that binds an alias to the whole pack (§3.3).

---

## 2. Carry-forward — settled, MF-neutral, restated compactly

These rulings were settled before MF and are neutral to it. They are not reopened; they are the floor the redesign builds on.

| ID | Ruling (compact) |
|---|---|
| **R2 — trust root** | The trust root is a signed manifest **plus** the consumer's explicit hash pin, resolved from the consumer's own config. A pack tree containing `.belay-policy` or `.belay-audit` is refused (`E_PACK_TRUSTFILE`). **A signature is provenance; the pin is authority.** |
| **R3 — versioning** | Content hash is primary; versions are labels, not resolution keys; no version ranges; `check` never fetches. |
| **R4 — provenance** | Author signs → curator blesses → consumer pins; no transitive authority. |
| **R5 — transitive** | The consumer's pin file lists every transitive hash; **the lockfile is the audit file**; an absent pin is a refusal naming the dep **and** the parent that required it. |
| **R6 — pack laws** | Pack laws are re-proven in the consumer's construct context; no shipped `PROVEN` bit; the consumer's checker is the only thing that can make a pack law true for the consumer. |
| **R7 — notation** | Pack identity is a two-segment path `acme/auth`; citation is `alias.verb`; the alias is explicit (no implicit last-segment alias); `use` remains the module qualifier and is not reused for packs. |
| **R8 — two channels** | Packs are construct-governed source; foreigns are runtime-quarantined other-language code. A foreign cannot return `Principal` (`E_IDENTITY_FORGE`). Both are hash-pinned; the channels are never used to smuggle each other. |
| **D-P-4** | Worlds stay consumer-owned; a pack never declares or widens one. |
| **D-P-6** | Every pack diagnostic names `pack@version`. |

What the redesign adds to the floor is **how** a single pack kind realizes R2–R8 and D-P-4/D-P-6 without a kind distinction, and where the construct (not the checker) now owns the resolution-side diagnostics (§3.4).

---

## 3. The redesign decisions

### 3.1 The trust unit — `content_hash` over the sorted (file name, exact bytes) set, plus the selected world

The pack's identity is a `content_hash` computed the way the construct's `Digest()` computes (`mf-arc §3.10`: a canonical hash over the resolved artifact, order-independent). But the pack hash must be computable **without** the consumer's construct, because the consumer is the one deciding whether to admit it. So the unit is defined over the pack's own inputs, not over a resolved program:

**`content_hash` = SHA-256 over the canonical set of `(relative file name, exact bytes)` for every admitted file, sorted by name, plus the pack's selected world name.**

Three properties, each with a rationale:

1. **Exact bytes, not re-canonicalized declarations.** The old note's manifest hashed a normalized *declaration listing*. That is the right idea for a manifest's human-readable `contents`, but it is the wrong identity: it would let two byte-different packs hash the same, and it would require the consumer to parse the pack to verify it. The new unit is the Nix/Zig lesson taken literally — **hash the normalized tree** (sorted name + exact bytes), so compression, mtimes, and file order cannot change the identity (`pack-ecosystem-design.md §2`).
2. **Sorted by name.** Order-independence is the determinism rule applied to transport. A pack assembled from a directory listing in any order is the same pack.
3. **Selected world is in the hash.** A pack may select a world it declares (worlds it may not — D-P-4); the selection is part of the admitted content, so it must be pinned. Omitting it would let a pin admit one world selection and verify another.

**The manifest's `contents` field is the human-readable companion, not the identity.** It lists every declared item — kind, qualified name, item hash — sorted by kind then name, so the install prompt and the update diff have something to show (`§8`). The `content_hash` is over the file set; the `contents` listing is over the declarations. The first is what the pin checks; the second is what the human reads. They agree because both are derived from the same bytes.

**The manifest shape** (D-P-1, unchanged in fields, re-scoped in meaning):

| Field | Meaning |
|---|---|
| `name` | The pack path, e.g. `acme/auth` (D-P-5: path, not flat id). |
| `version` | The `vSEMVER` label. A label, not the identity. |
| `content_hash` | SHA-256 over the sorted `(name, bytes)` set plus selected world. The pin names this. |
| `contents` | Sorted listing of every declared item: kind, qualified name, item hash. Human-facing; used for diffs. |
| `requires` | Direct pack deps by `(name, content_hash)`. Empty for a leaf. Drives R5. |

**`requires` names by `(name, hash)`, never by version.** R3 says versions are labels; a requirement that resolved by version would make a label a resolution key. `requires` carries the child's content hash, so the closure (R5) is a set of exact pins, not a version solve.

The canonical encoding reuses the TR-2 machinery: a new domain header `pack/v1`, then `tag:decimal-length:value` fields in fixed order, exactly as `authcore/claim.go` encodes `grant/v1` (`pack-ecosystem-design.md §3.2`). The domain label is new; the encoder, the length discipline, and the constant-time verify are not.

### 3.2 The admission seam — expanding a pack is adding its files to the construct source set

This is the decision that the ruling makes possible and the old note could not make. **Admitting a pack is source expansion, not runtime loading.**

The seam, precisely:

1. The consumer's source list (the explicit sorted `<source>...` of `mf-arc §3.7`) is the base set.
2. For each pinned pack the consumer imports, the resolver adds the pack's module files to that base set, **sorted into the same canonical order** the construct already applies.
3. The construct resolves the union exactly as it resolves a first-party multi-file project: one module table, one dictionary, exposure checks, collision refusal, provenance.
4. No engine sees a "pack" at runtime. There is no pack loader, no `import` at runtime, no dynamic resolution. After admission, pack modules and first-party modules are indistinguishable to every consumer — which is the point.

**Explicit source lists; no runtime loader; no import-at-runtime.** MF's rule (`mf-arc §3.12`) is "a runtime module system" is explicitly out. Packs inherit that rule: admission happens before the construct exists, by expanding the file set; the construct is then built once over the union. A pack that wanted to load another pack at runtime is a pack that wants a runtime loader, and that is refused by construction (there is no such seam).

**MF excludes one thing from expansion: nothing.** The pack files are ordinary `.belay` sources; the construct does not treat them specially. The only pack-specific step is *before* construction: verifying the pin (§3.1, R2) and refusing a `.belay-policy`/`.belay-audit` anywhere in the pack tree (`E_PACK_TRUSTFILE`). Once the pin verifies and the tree is clean, the files are sources, full stop.

Why this is the honest seam and not a convenience:

- **It reuses the one resolution.** A pack module's qualified reference resolves through the same construct that resolves a first-party reference. There is no second resolver to disagree with the first (`mf-arc §3.1`: "a name is resolved exactly once").
- **It inherits every MF guarantee.** Determinism, collision refusal, exposure enforcement, provenance, the one dictionary — a pack gets all of them for free because it *is* a source set. The old note's "a pack needs no ABI and no linking" is now literally true: it needs no runtime machinery at all, only file expansion.
- **It keeps the differential.** The checker proves over the union; the interpreter and C backend execute the union. Pack content is judged twice, executed independently, exactly like first-party content. That is stronger than the old registry model, where a pack's verbs expanded into claims but never executed.

### 3.3 Namespace, collision, and the import surface

**One dictionary, as MF mandates.** Pack modules resolve into the consumer's single top-level name table (`mf-arc §3.2`, M19 rule 8). There is no pack namespace layer. A pack's `fn balance_of` and a consumer's `fn balance_of` are the same name in the same dictionary, and that is `E_COLLISION`.

**`E_COLLISION` names both provenances.** When a pack item collides with a consumer item or another pack's item, the diagnostic names both: `pack item acme/auth.balance_of (line L, col C) collides with project item balance_of (line L', col C')`. The repair is a rename or a narrower expose list — never a silent last-wins. This extends the construct's existing collision refusal (`mf-arc §3.2`) to pack provenance.

**The import surface — the statement shape.** This is the surface the old note explicitly left open ("the exact import keyword is a surface decision for the arc"). The ruling requires a decision here. The recommendation:

```belay
use pack acme/auth as auth
```

- **`use` stays the module qualifier** (R7) — it is not repurposed for pack imports in any way that would make a pack look like a module. The pack import is a **distinct statement** that happens to start with `use pack`, binding the alias `auth` to the pack path `acme/auth` at the given pin.
- **The alias is explicit and mandatory** (`as auth`). No implicit last-segment alias, because implicit aliases collide (`auth` the pack vs `auth` the module) and because explicit naming is the provenance story (R7).
- **The pitch is `pack`, not `import`.** `import` is not a keyword in the current grammar; introducing `import` would suggest a runtime import, which §3.2 forbids. `use pack` reads as "use this pack under this qualifier" and is honest: it is a compile-time alias binding over an admitted file set.
- **Citation is `auth.lawful_student_data_access`** — two segments, alias then verb (R7). The `use pack` statement is what makes `auth` resolvable as a qualifier.

**Multi-pack aliasing** is just repeated lines, each explicit:

```belay
use pack acme/auth as auth
use pack acme/http as http
```

**What import does and does not do.** It binds a qualifier and triggers admission (the pin check and file expansion). It does **not** auto-attach laws or contracts (the old deferral, `design.md:838`, holds), and it does **not** grant capabilities or select a world (D-P-4). Import is visibility and admission; authority stays with the pin and the consumer's own world.

**The keyword decision is genuinely open** (§5.b): `use pack X as Y` is the recommendation, but the exact spelling — `use pack` vs a bare `pack` statement vs `import pack` — is a surface call the user should make, because it is the one syntax a pack user types every time. The semantics (explicit alias, two-segment citation, compile-time binding) are not open.

### 3.4 `E_PACK_LAW_SCOPE` ownership moves to the construct layer

The old note put `E_PACK_LAW_SCOPE` in the checker: a pack law citing an unresolved symbol was a check-time diagnostic. MF changes where resolution diagnostics live. `mf-arc §3.2, §4` splits diagnostics precisely:

- **Construct diagnostics** (the program does not *resolve*): `E_PARSE`, `E_COLLISION`, `E_UNMATCHED_WORD` (unknown module/qualifier), `E_PRIVATE` (visibility).
- **Check diagnostics** (judgments about what the program *means*): types, claims, effects, taint, worlds, GET-safety, and every verdict.

A pack law citing a symbol that does not exist **in the consumer's union program** is a *resolution* failure, not a judgment: the symbol either resolves in the one dictionary or it does not, and that is decided by the construct. So **`E_PACK_LAW_SCOPE` moves to the construct layer.** It joins `E_UNMATCHED_WORD` in the "does not resolve" family, and it names `pack@version`, the law, and the unresolved symbol (D-P-6).

The construct/check split for packs, stated once so the implementation does not re-litigate it:

| Diagnostic | Layer | Why |
|---|---|---|
| `E_PACK_TRUSTFILE` | pre-construct (admission) | A trust file in the pack tree is refused before expansion. |
| `E_PACK_UNPINNED` / `E_PACK_HASH_MISMATCH` / `E_PACK_DUPLICATE` | pre-construct (resolver) | Pin verification happens before the construct exists. |
| `E_PACK_MANIFEST` | pre-construct (resolver) | A malformed manifest is refused at pin resolution. |
| `E_PACK_NOTATION` | construct (parse) | A three-segment citation is a parse/resolution fact. |
| `E_COLLISION` (pack ↔ project) | construct | Collision is resolution. |
| `E_PACK_LAW_SCOPE` | construct | Symbol resolution in the law body is resolution. |
| Pack-law verdicts (`E_COUNTEREXAMPLE`, `proven`/`unknown`) | check | A judgment the checker alone can justify. |

**Why the move matters.** The old split assumed a compiler that re-resolved pack laws separately from ordinary declarations. With one construct over the union, a pack law's symbols resolve in the same pass as everything else; putting the diagnostic in the checker would mean the checker re-resolving, which MF forbids (`mf-arc §3.3`: "the checker must not re-resolve"). Moving `E_PACK_LAW_SCOPE` to the construct is not bookkeeping — it is what keeps the "resolve once" invariant true for pack content.

### 3.5 Routes — are they a carryable content type?

The ruling names routes as the open question and supplies the test: **is a route a declaration the construct already resolves, or does it smuggle authority — a world, a capability grant, an executable?**

**The test, applied.**

- **Does the construct already resolve a route?** Yes. MF's construct carries `Routes []*Route` sorted by `(method, path)` and resolves a route declared in any file into the project's route table (`mf-arc §3.2, §3.4`; `mf-arc §3.11` pin "cross-file route"). A route is a declaration with provenance, resolved by the same pass as everything else.
- **Does a route smuggle a world?** No. A route binds *to* a world; it does not declare or widen one. A route in a pack still runs under the consumer's selected world (D-P-4). The route cannot select a world; the consumer does.
- **Does it smuggle a capability grant?** No. A route handler that calls a capability-requiring foreign still needs the consumer's capability grant and the foreign's own `trusted` pin (R8). A route declaration grants no capability; it only says "dispatch this method+path to this handler in my module."
- **Does it smuggle an executable?** No. A route is a *dispatch entry*, not a binary. The handler is Belay source the construct resolved; if it calls a foreign, that is a foreign with its own pin (§3.7). A route is no more an executable than a `fn` is.

**Ruling: routes ARE a carryable content type.** A pack may declare routes. The rationale is the test's verdict: a route is a declaration the construct already resolves into a table every engine already consumes, and it carries none of the three authorities the test screens for — no world, no capability grant, no executable. It is structurally a `fn`-shaped declaration with a dispatch key.

**But the ruling carries a named caveat about what a route *implies*.** A pack that declares routes is a pack whose code is *served* — the consumer must run a server, select a world, and the route's handler must execute. That is legitimate and belongs in a pack (a web backend's routes are exactly the thing worth sharing). It is **not** a reason to refuse routes as content; it is a reason for the install prompt to say so plainly: "this pack adds N routes; your server will dispatch them under your selected world." Routes as content also inherit the **C-tier limit** (§7): a route is an entry, and the C backend does not serve routes, so a pack whose *only* purpose is routes is interpreter/serve-only. That is a named limit, not a refusal.

**What routes do NOT carry:** a route may not name a world (D-P-4 — it dispatches under the consumer's selected world), may not carry a capability grant, and may not be a foreign's path. Those refusals are already structural, because the construct's route admission checks the handler resolves and the world is the consumer's.

The disposition: **routes are admitted like any other declaration; the smuggled-authority test passes; the caveat is an install-prompt fact and a C-tier limit, not a pack-kind refusal.**

### 3.6 Q1 / Q2 status

**Q1 — the curated index's governance and key model — still blocks PK-7 only.** It is a governance question, not an architecture question: who operates the index, how a blessing is signed and revoked, how curator keys rotate, and whether a blessing is required or a loud warning. The recommendation stands, unchanged: **optional-but-visible** — the consumer may pin an unblessed hash, but the install prompt says so plainly. For the key model, the TR-2 HMAC path is right for a deployment-held key; cross-party author signatures need a public-key form (**Ed25519** over the same canonical `pack/v1` bytes) when an index exists. Q1 does not block any functional milestone; it blocks the index and docs milestone (PK-7) only. The v1 pack system works with no index at all — the pin is the authority, and the index is discovery.

**Q2 — the pack/foreign boundary — four rulings CONFIRMED here**, because the auth pack is the first pack-with-foreign (§8) and the boundary must be decided before it is built:

1. **No binaries.** A pack may not ship an executable or tool artifact. A binary is a foreign/deployment artifact; the pack pin never covers it. (`E_PACK_BINARY` if a manifest declares one.)
2. **No foreign codegen.** A foreign may not return Belay source or generate a pack. That is a code-generation channel that escapes the construct's admission story; refused by construction (the construct admits sources from the resolver, not from a foreign's return value).
3. **Pack laws may quantify over declared foreign contracts only.** A pack law is an ordinary law over a foreign's *declared* contract (its signature, its bounds, its accepted risks). It cannot make the foreign's *implementation* trusted — the foreign keeps its own pin (R8). This is R6 applied to foreigns: the law is re-proven against the contract, and the contract's trust is the consumer's separate foreign pin.
4. **No pack-with-foreigns artifact kind.** "Two pins, two lines, one pack." A pack with foreigns is not a distinct artifact, diagnostic family, or consent surface. It is one pack whose `contents` happens to include foreign declarations, plus the foreign `trusted` lines the consumer already pins. The diagnostics stay in their channels (`E_PACK_*` for the pack, `E_FOREIGN` for the foreign), but the *artifact* is one.

Confirmed because the auth pack (§8) forces them, and deciding them now avoids a boundary negotiation mid-build.

### 3.7 C-tier honesty — a named limit, not a fix

The construct makes pack content executable in the interpreter and (where the semantics allow) in the C backend. The honest statement of what is emittable:

| Pack content | Interpreter | C backend |
|---|---|---|
| `fn` bodies (pure, no identity/foreign/channel/task) | Yes | **Yes** — emittable |
| `type` / `enum` declarations | Yes | **Yes** — emittable |
| `verb` / `law` declarations | Yes (expanded, re-proven) | Yes (re-proven; a law is not emitted, it is checked) |
| Anything touching **identity** (`Principal`) | Yes | **No** — `E_BUILD` |
| Anything touching **foreigns** | Yes | **No** — `E_BUILD` (C refuses all foreigns) |
| Anything touching **channels** | Yes | **No** — `E_BUILD` |
| Anything touching **tasks** (spawn) | Yes | **No** — `E_BUILD` |
| Routes as entry / served dispatch | Yes (serve) | **No** — `E_BUILD` |

**State it as a named limit.** A source pack is *not* promised to be C-emittable. A pack's `fn`/`type` code is emittable **iff** it stays in the pure fragment; the moment it touches identity, foreigns, channels, tasks, or routes-as-entry, the C backend refuses with `E_BUILD`, exactly as it refuses first-party code that does the same (`mf-arc §3.9`: "channels are interpreter-only, tasks are interpreter-only, and the C backend refuses every foreign"). This is not a pack bug and not a fix deferred to a later pack milestone; it is the C backend's semantics applied uniformly, and the pack inherits it. The install prompt may say "this pack is interpreter-only under `build`" when its content crosses the line, so the consumer is not surprised.

### 3.8 The auth pack v1 — the first consumer

The auth pack is the proof that the redesign works end-to-end, and it is the first pack-with-foreign, which is why Q2's four rulings are confirmed now (§3.6).

**What `acme/auth` v1 carries:**

- **Verbs:** `lawful_student_data_access`, `no_unauth_student_data`, `binds_identity`. These are the vocabulary the consumer cites as `auth.lawful_student_data_access` after `use pack acme/auth as auth`.
- **Laws, re-proven in the consumer's context (R6):** the flagship `no_route_without_identity` is enforced **through the pack** — the pack declares the law, the consumer's construct resolves it over the union, and the consumer's checker proves or honestly returns UNKNOWN. The pack never ships a `PROVEN` bit; the consumer's checker is the only thing that can make the law true for the consumer.
- **Foreign declaration `go.google_oauth`:** net bound (it fetches JWKS), **Tainted in** (its input is untrusted), with its own trusted line and its own `binary_sha256` (R8, Q2.4: two pins, two lines, one pack). The declaration travels in the pack; the executable does not; the consumer pins the declaration hash and optionally the binary.
- **OAuth flow orchestration as Belay `fn`s:** redirect → exchange → verify → bind → cookie. This is the code the old note could not carry — it is `fn` source, admissible now because the construct resolves it. The orchestration is Belay; it sequences the steps and threads the data.

**What stays foreign / harness-owned:** crypto, HTTP transport, key handling, JWKS fetching, and the identity map. These are the parts that must escape the checker to do their job (net access, key material, cryptographic primitives), and they are foreigns with their own pins. The pack calls them; it does not implement them.

**The Principal boundary is the irreducible seam.** Identity *minting* — the act that turns a verified token into a `Principal` — is **declared, never pack-shipped**. A foreign cannot return a `Principal` (`E_IDENTITY_FORGE`, R8), and the pack cannot ship the minting as source either, because minting a `Principal` is a sealed operation the harness owns. The pack orchestrates up to the boundary (verify the token, bind the claims) and the harness mints at the sealed seam. This is the one place where "the pack carries the flow" stops and "the harness owns the identity" begins, and it is the reason the auth pack is the honest first consumer: it exercises every part of the redesign — verbs, laws, fns, a foreign, the Principal boundary — in one artifact.

**RULING: RATIFIED (user, 2026-12-07) — CONFIRMED, over the declared contract only.**

**NEW open ruling needed (recommended: confirm): may a pack define the vocabulary its own foreigns' contracts are written against?** The auth pack's foreigns' contracts are written in terms the pack itself defines (e.g. the `binds_identity` verb constrains what `go.google_oauth` may do). The question is whether a pack may declare the vocabulary against which its own foreign declarations are typed.

**Recommendation: yes, over the declared contract only.** The nearest precedent is R6 and Q2.3: a pack law may quantify over a foreign's *declared contract*, never its implementation. The same line applies: the pack may define the *vocabulary* (the verbs and law symbols) its foreign contracts are written in, because that vocabulary is Belay source the construct resolves and the checker re-proves — but it may not thereby make the foreign trusted. The contract's truth is still the consumer's foreign pin; the vocabulary is just the language the contract is stated in. This is consistent with "verbs are unique to the language and MUST be packable" (the ruling): the pack's verbs are exactly the vocabulary, and the foreign contract referencing them is a law over a declared contract, which Q2.3 already permits.

This is listed in §5.c as a confirmation, not a re-litigation.

### 3.9 Build order

The order is the old order with the admission milestone upgraded from "registry admission" to "source admission," and the arc shape the user named bolted on the end.

| Milestone | Scope | Depends on |
|---|---|---|
| **PK-1 — manifest** | `pack/v1` canonical encoder, `(name, bytes)` content hash + selected world, `contents` listing, `requires` by (name, hash), parser; no network | TR-2 encoder |
| **PK-2 — pin and resolver** | `pack` line in `.belay-audit`; consumer-root resolution; pack-tree trust-file refusal; pin/closure verification | PK-1 |
| **PK-3 — admission and notation** | Source expansion into the construct source set; `use pack … as …`; two-segment citation; one-dictionary collision with pack provenance; `E_PACK_LAW_SCOPE` moves to construct | PK-1 |
| **PK-4 — closure** | `requires` graph walk; missing-dep and duplicate refusals; update diffs; **lockfile = audit file** | PK-2, PK-3 |
| **PK-5 — install and consent** | `belay pack add`; manifest fetch; signature/curator checks; request artifact; consent token; pin write; **install last** | PK-2, PK-4, TR-4 |
| **PK-6 — pack laws** | Re-prove/sample pack laws in the consumer's construct; verdicts stay check-layer; `pack@version` diagnostics | PK-3 (parallel after PK-3) |
| **PK-7 — curated index and docs** | Index format/governance per Q1; docs; red-team fixtures; GRAMMAR sweep | **Q1 ratified** |

**The two governing lines from the old note survive verbatim:** "a pack that cannot be pinned and checked is not a pack" (why PK-1 → PK-2 first) and "the lockfile is the audit file before the install command writes it" (why PK-4 before PK-5). Install is last because a consent surface is only honest after the thing it consents to can be verified.

**The arc shape (the user's, recorded):**

1. **Land the pack system** (PK-1..PK-4, PK-6 parallel).
2. **Build the auth pack** (§3.8) — the first pack-with-foreign, proving verbs + laws + fns + the Principal boundary.
3. **Prove the import end-to-end in a consumer project** — a real project does `use pack acme/auth as auth`, passes `belay check` with the flagship law proven, and serves a route that is lawfully gated.

PK-5 (install) and PK-7 (index) are the convenience and governance layers that follow; they are not on the proof path.

### 3.10 Anti-drift

**The public shape changes only by another ratified note. This note IS that note.** The shape is:

- one pack kind: a content-addressed module set + signed manifest;
- the trust root is the consumer's pin from consumer config, never a pack-tree file (R2);
- the identity is the `content_hash` over sorted `(name, bytes)` + selected world; versions are labels (R3);
- admission is source expansion into the construct; no runtime loader;
- the citation is two segments `alias.verb` with an explicit `use pack … as …` alias;
- refusals are by content type (no trust files, no world declarations, no capability widening, no binaries), never by pack kind.

It must not drift back into "registry-only" because a registry is simpler, and it must not drift into "directory trust" because a vendored tree is convenient. The first is the old note's premise returning; the second is the discovery's four failures returning. Both are named here so a later convenience finds this note in the way.

**Record:** the old `pack-ecosystem-design.md` is retired as dormant and not resumed; this note is its replacement; its R1 and `fn`/`type` exclusion are reversed; its R2–R8, D-P-4, D-P-6 carry forward unchanged. Any future pack work cites this note, not the old one.

---

## 4. The refusal catalogue (consolidated)

Every refusal, by content type, with the layer that owns it. This is the ruling made operational.

| Refusal | Content type refused | Layer | Names |
|---|---|---|---|
| `E_PACK_TRUSTFILE` | `.belay-policy` / `.belay-audit` in the pack tree | pre-construct | `pack@version`, offending path |
| `E_PACK_BINARY` | An executable/tool artifact | pre-construct (manifest) | `pack@version`, artifact path |
| `E_PACK_UNPINNED` | A pack (root or transitive) with no pin | pre-construct (resolver) | `dep@version`, parent |
| `E_PACK_HASH_MISMATCH` | Recomputed hash ≠ pin | pre-construct (resolver) | `pack@version`, expected, got |
| `E_PACK_MANIFEST` | Malformed manifest / header mismatch | pre-construct (resolver) | `pack@version`, field |
| `E_PACK_DUPLICATE` | Two pins for a name / two versions of one pack | pre-construct (resolver) | name, both versions |
| `E_PACK_NOTATION` | Three-segment citation / non-path name | construct (parse) | offending spelling, repair |
| `E_PACK_LAW_SCOPE` | A pack law citing an unresolved symbol | **construct** (§3.4) | `pack@version`, law, symbol |
| `E_COLLISION` | A pack item colliding in the one dictionary | construct | both provenances |
| `E_WORLD_DECLARED_IN_PACK` | A pack declaring or widening a world | construct | `pack@version`, world |
| `E_IDENTITY_FORGE` | A foreign returning `Principal` | check | foreign, return type |
| `E_BUILD` | Pack content crossing the C-tier line | build | `pack@version`, the construct that forced it |
| `E_FOREIGN` | A pack's foreign missing/mismatched its own `trusted` line | check (foreign channel) | foreign, expected, got |

The repairs follow the house rule: name the exact next move ("add `pack acme/auth v0.4.1 hash sha256:…` to `.belay-audit`", "use `auth.lawful_student_data_access`, not `packs.auth.lawful_student_data_access`", "declare the world in your own project, not the pack").

---

## 5. Decisions requested

Four genuinely open items. The first three are the ones the note deliberately leaves to the user; the fourth is the residual.

**(a) Routes as a carryable content type — recommended ruling: YES, admitted with the named caveat.**
The smuggled-authority test passes: a route is a declaration the construct already resolves into a table every engine consumes, and it carries no world, no capability grant, and no executable. The caveat is that a pack declaring routes is a pack whose code is *served* (install prompt says so) and route-entry content is interpreter/serve-only under `build` (`E_BUILD`, §7). **Confirm or reverse this ruling**; the note proceeds on "yes."

**(b) The import statement syntax.**
Recommended: `use pack acme/auth as auth` — `use` stays the module qualifier, `pack` distinguishes the pack import, the alias is mandatory, citation is `auth.verb`. Alternatives: a bare `pack acme/auth as auth` statement, or `import pack acme/auth as auth`. The semantics (explicit alias, two-segment citation, compile-time binding, no runtime import) are settled; only the spelling is open. **Pick the spelling.**

**(c) The pack-vocabulary ruling (§3.8) — recommended: CONFIRM.**
May a pack define the vocabulary its own foreigns' contracts are written against? Recommendation: **yes, over the declared contract only** — the pack defines the verbs/law symbols (Belay source the construct resolves and the checker re-proves), but it cannot thereby make the foreign trusted; the foreign's trust is still the consumer's separate pin. This is R6/Q2.3 applied to vocabulary, and it is required for the auth pack's foreign contracts to be stated. **RATIFIED 2026-12-07: confirmed** — a pack may define the vocabulary its own foreigns' contracts are written against, over the declared contract only. The pack's verbs/law symbols are Belay source the construct resolves and the checker re-proves; the pack cannot thereby make its foreign trusted (the consumer's foreign pin stays separate). Vocabulary is the language a contract is stated in, not authority.

**(d) The residual — nothing else is undecidable without you, with one flag.**
The only item the note cannot settle alone is a **policy** question inside Q1, not a design one: whether the *first* curated index is a sealed audited-defaults list (shipped in the toolchain, the way `Principal` is sealed) or a deployment-run service, or both. That is a governance and distribution call, not an architecture fork; it blocks PK-7 only, and the v1 pack system works with no index at all (§3.6). Everything else in this note is decided or has a recommended ruling above. If you want PK-7 scheduled at all, that index-shape call is the one thing to make.

---

## Appendix A — source map (this note)

| Claim | Source |
|---|---|
| One pack kind; refusals by content type, never by pack kind | User ratification, 2026-12-01 (§1, quoted verbatim) |
| Construct: three layers, one resolution, explicit source list, `Digest()` | `mf-arc-design.md §0, §3.1, §3.7, §3.10` |
| Resolution diagnostics move with resolution (construct vs check split) | `mf-arc-design.md §3.2, §4` |
| Cross-file route is resolved by the construct | `mf-arc-design.md §3.2, §3.4, §3.11` |
| C backend refuses channels/tasks/foreigns; one TU | `mf-arc-design.md §3.9, §3.12` |
| R2–R8, D-P-4, D-P-6 carried forward | `pack-ecosystem-design.md §3, §1.4` |
| TR-2 canonical TLV, domain labels, HMAC | `pack-ecosystem-design.md §3.2`; `authcore/claim.go` |
| The old R1 and `fn`/`type` exclusion are retired | `pack-ecosystem-design.md §3.1` (superseded by MF) |
| Foreign declaration vs binary pin; identity rule | `pack-ecosystem-design.md §3.8`; `docs/AUTH-AUDIT.md` |
| `.belay-audit` is transport, not authority; duplicate-name fail-closed | `pack-ecosystem-design.md §3.2–3.3`; `check/audit.go` |
| Hash the normalized tree, not the archive (Nix/Zig) | `pack-ecosystem-design.md §2` |
| Install is the consent surface; no code runs at install | `pack-ecosystem-design.md §4` |
