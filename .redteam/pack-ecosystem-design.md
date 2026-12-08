# The pack-ecosystem thread — verbs and pins now, code libraries recorded

> **STATUS: DRAFT — NOT APPROVED.** Design note only, written 2026-12-01. No repository change; no code has been generated from this note. Nothing under `Personal/belay` was modified during recon — read-only at `4ee406b`. This note closes the pack-ecosystem discovery thread by recording the ratified positions and the recommended resolutions; it does not schedule work.

**Status:** DRAFT — NOT APPROVED (design note, 2026-12-01).
**Repo:** `~/Projects/Personal/belay` @ `4ee406b` ("the `*_by` aggregate family"), read-only recon; this pass wrote nothing under the repo.
**Vault:** `topics/programming/security-first-agent-first-language-design.md` — the eight registry rules at **606**, the ecosystem angle at **810**, the consent-prompt sketch at **1626**, the M42 bolt-on ruling at **1653**, and the three-segment notation at **163**.
**Inputs (read-only):** `design.md:606` (rule 7), `:810` (libraries of laws), `:838` (default packs deferred), `:1626` (the install prompt), `:1653` (the signing module); `docs/GRAMMAR.md` (`NAME` at 92; M19 at 1134; the runtime boundary at 1204; `.belay-audit` at 1661; trust-binds-content at 1938; the canonical grant root at 2423–2456); `check/audit.go` (`AuditFile` 38; `ResolveAuditConfig` 214; `CanonicalForeignText` 311; `ForeignHash` 347); `syntax/registry.go` (`CheckRegistry` 14); `syntax/parse.go` (`parseRegistry` 269; `ValidRegistryVersion` 299); `authcore/claim.go` (domain labels 58; `Sign` 248; `VerifyClaim` 259); `docs/DATA-PLANE-AUDIT.md`; `docs/AUTH-AUDIT.md` (the hash procedure at 190); `.redteam/trust-arc-design.md` (TR-2 at 421).
**Deliverable owner:** implementation-specialist. **Decision owner:** the lead + user.
**Scope:** record the pack-ecosystem decision — the v1 shape, the trust root, versioning, provenance, transitive pinning, pack-law provenance, notation, the foreign seam, the install consent surface, the trigger, and the dormant milestones. **Not in scope:** implementing packs, fetching or installing anything, changing the resolver, or scheduling an arc.

---

## 0. The frame — a pack is a vocabulary the consumer admits, not a directory the toolchain trusts

The pack question is not "how do we distribute code?" It is "what can a checker honestly verify about source it did not author, and who is allowed to say yes to it?" The discovery found that the design had been answering a different question in two places at once: a pack as a **published VERBS registry** (compile-time, checker-governed) and a pack as a **source-level code library** (the "libraries of laws, not only libraries of code" aspiration). Those are two mechanisms, and the repo already has both, separately.

The note resolves the crux in one sentence: **pack v1 is a published VERBS registry — verbs, composites, laws, and separately pinned foreign declarations — not a library of `fn`/`type` code.** The multi-file runtime does not exist, so the code-library half is a named future gated on that arc; the registry half is landed and honest today.

The trust root follows from the same discipline: **the pack's authority is the consumer's explicit hash pin in the consumer's own trust file, never a file inside the pack directory.** A pack may speak with a signed manifest; only the consumer's pin is enforced by the checker. A directory is transport. A `.git` ancestor is a path convention. Neither is a trust root for code that arrives from a second party.

The arc stays dormant until the trigger in §5: a second party wants to ship a registry or a foreign. Until then this is a design note, not a schedule.

---

## 1. The pulled record — what the discovery found

The discovery's load-bearing findings are recorded here in its own terms. Where a finding quotes the design or the grammar, the quote is verbatim and the citation is exact.

### 1.1 Two mechanisms exist in-repo, and they are not the same artifact

| Mechanism | Surface | State | What it governs |
|---|---|---|---|
| **Registry / verb** | `registry NAME vX` + `verb` declarations; `CheckRegistry` | **landed** (M3) | The project's composite vocabulary: append-only, whole-registry semver, DAG-only, use-before-define, definition-time validation |
| **Module / use / expose** | `module NAME exposing (...)` + `use NAME as qualifier` | **checker-only** (M19) | Source-level visibility and provenance; one file is one namespace; true cross-file runtime resolution is out of scope |

The registry is the artifact the design calls a pack ("a pack is a VERBS.belay with a public name"). The module is the artifact a source-level code library would need. The design's two sentences pull in opposite directions:

> "Publishing a pack = publishing a registry. No separate mechanism — a pack is a VERBS.belay with a public name. Packs and project composites are the same artifact at different scope." — `design.md:606`

> "The implication is libraries of laws, not only libraries of code." — `design.md:810`

Both are true, but they name different things. A registry is a library of **laws and vocabulary**; it is not a library of `fn`/`type` implementations. The repo makes the split concrete:

> "The interpreter and C backend run one file, so they resolve a self-qualified call or construction against that file's own declarations; true cross-file runtime resolution is out of scope (there is no multi-file runtime). The checker's project table owns cross-module visibility." — `docs/GRAMMAR.md:1203–1205`

### 1.2 The trust gap: repo-root trust is incompatible with packs

The existing `.belay-audit` resolver is built on a repository boundary. It walks upward from the source to the nearest `.git`, refuses a source with no repository root (`NoRepo`), refuses a `.belay-audit` in the source's own directory (agent-writable sibling), and takes the **nearest** grant inside the boundary (`check/audit.go:214–267`; `GRAMMAR:2423–2456`). That works for a project's own source. It breaks for packs in four distinct ways:

| Failure | Why repo-root trust breaks | Consequence |
|---|---|---|
| **Vendored pack sibling** | A vendored pack's source sits in `vendor/...`, not at the consumer's repo root. A `.belay-audit` beside it is refused as an agent-writable sibling. | The pack cannot carry its own authority; if it tries, it is refused. |
| **Global cache** | A shared cache such as `~/.cache/belay/packs/...` has no `.git` ancestor. | The resolver returns `NoRepo`; no grant can be read. |
| **Intermediate ancestor** | A vendored tree re-creates the nearest-wins hazard: an outer `.belay-policy` above the pack source is honored because it is the nearest candidate. | A hostile ancestor can speak for the pack. |
| **`.git` boundary is a convention** | The boundary is found by looking for a `.git` entry. An agent with repository write can forge `.git` (or a nested boundary) and move the trust root. | The boundary is a path convention, not an authority source. |

The discovery's named answer is the trust arc's signing module:

> "The signed-token module is a named follow-up, and the pack-ecosystem arc's natural first module." — `design.md:1653`

The conclusion is structural, not a patch: **pack trust must be signed manifests plus the consumer's explicit pin, resolved from the consumer's declared configuration — never from pack-directory files.** The four failures above are sidestepped, not repaired: the pack directory is never a trust root, so its siblings, ancestors, and `.git` boundaries do not matter.

### 1.3 The hash-pin pattern already exists in the repo

The foreign seam already has the exact shape a pack pin needs:

- `CanonicalForeignText` reduces a declaration to stable text — tier, name, parameter types, return type, bounds, accepted risks — without positions or formatting (`check/audit.go:311–345`).
- `ForeignHash` is the SHA-256 of that text (`:347–352`).
- `.belay-audit` binds the name **and** the hash: an entry without a hash grants nothing, a mismatched hash denies, and a duplicated name grants nothing (`:38–153`; `GRAMMAR:1938`).
- The optional `binary_sha256` pins the resolved executable, closing the substitution gap between declaration and binary (`docs/AUTH-AUDIT.md:190–260`).

The pack design reuses the pattern rather than inventing a second integrity story: **content hash first, name and version as labels, mismatch denies.** What changes is the unit of canonicalization: a pack is a set of declarations, so its hash covers a canonical **contents listing**, not one declaration's text.

### 1.4 The questions the record leaves

The discovery's Q-set, as pulled:

- **Q1 — the crux.** Is a pack a registry or a code library? The two mechanisms exist separately; the design conflates them.
- **Q3 — the trust gap.** Can repo-root trust be extended to packs? No: the four failures in §1.2.
- **Q4 — transitive pinning.** If a pack depends on a pack, who pins the transitive dep, and what happens when it is absent?
- **Q5 — pack-law provenance.** A pack's laws were proved (or not) in the author's context. What does that prove in the consumer's context?
- **Q6 — the C backend.** The backend runs one file and refuses identity-bound programs. What can a pack do there?
- **Q8 — the foreign seam.** Foreigns are other-language code; packs are Belay source. Are they one channel or two?

### 1.5 The notation drift

The repo's grammar says:

```ebnf
NAME := ident | pack.ident
```

— `docs/GRAMMAR.md:92`. A pack-qualified verb is **two segments**: an import qualifier and a verb name. The design writes `pack.ident.ident` — three segments (`design.md:163`; examples such as `packs.privacy.no_egress`). The repo wins: the citation is `alias.verb`; the pack's identity is the registry path `acme/auth`, and the alias is one segment. §3.7 corrects the drift.

---

## 2. Survey — five ecosystems and the trust-root lesson

Every working package ecosystem separates three things: **identity** (a content hash), **transport** (a registry, proxy, URL, or cache), and **authority** (the consumer's trusted keys or pins). The failures cluster where a system lets transport or a name stand in for authority.

| Ecosystem | What the trust root is | What it teaches Belay |
|---|---|---|
| **Go modules** | `go.mod` selects versions; `go.sum` records content hashes; the checksum database (`sum.golang.org`) is an append-only, cryptographically verifiable log; `GOPROXY` is only transport; builds do not execute fetched code. | Hash plus a transparency log plus a local pin is the strongest shape. Separate transport from trust. No post-install execution. |
| **Nix** | Store paths are content-addressed; NAR normalization makes the tree hash canonical; binary caches are signed, and the consumer trusts specific cache keys; there is no central registry. | Hash the normalized tree, not the archive. Signatures delegate trust to a cache; the local trusted-key set is the authority. |
| **Cargo** | `crates.io` is the name authority; `Cargo.lock` records checksums; the index records versions; package signing is not the default. | A lockfile pins bytes but not the name-to-hash binding. Registry governance (account takeover, typosquatting, dependency confusion) is the weak link. |
| **Deno** | URL imports plus `deno.lock` integrity hashes; no central registry; runtime permission prompts. | Explicit integrity and a consent surface work; a URL is not a stable identity, a content hash is. |
| **Zig** | `build.zig.zon` names a URL and a mandatory content hash; no central registry; the hash covers the extracted tree filtered by the package's declared paths. | The hash is the identity; the URL is "just one of many possible mirrors." The author decides which files are in the content set. |

**The trust-root lesson.** A name-to-hash binding is a governance act, not a cryptographic one. Content addressing guarantees that the bytes you got are the bytes that were named; it does not decide who was allowed to name them. Go's checksum database is a transparency log over that binding; Nix's signed caches delegate it to a key the consumer chooses; Cargo's registry owns it through accounts; Deno and Zig push it to an explicit local artifact. In every case, **the consumer's local state — `go.sum`, the trusted cache keys, the lockfile, the integrity entry — is what the tool enforces.** The registry is a convenience and a discovery surface; it is not the trust root.

That is exactly the lesson Belay needs. The repo-root `.git` boundary is a transport convention that works while all source is first-party. A pack is second-party source, so the boundary cannot be the authority. The authority must be the consumer's pin, expressed in the consumer's own trust file, with the pack's location treated as one of many mirrors.

*(Survey facts are drawn from the ecosystems' documented mechanisms; the content-addressing survey by Andrew Nesbitt and the Go supply-chain write-up were used for the cross-ecosystem framing.)*

---

## 3. The design

### 3.0 The eight resolutions at a glance

| | Resolution | One line |
|---|---|---|
| **R1** | **The crux** | Pack v1 = a published VERBS registry (verbs, laws, composites) + separately pinned foreigns. Not `fn`/`type` code libraries. |
| **R2** | **The trust root** | Signed manifest + the consumer's explicit hash pin, resolved from the consumer's config; never a trust file inside the pack. |
| **R3** | **Versioning** | Content hash is primary; versions are labels for hashes; updates are explicit human-approved events. |
| **R4** | **Provenance** | Author signs, curator audits and blesses, consumer pins. The checker enforces only the pin. |
| **R5** | **Transitive** | The consumer's pin file lists every transitive pack hash; the lockfile is the audit file; an absent pin is a refusal naming the dep. |
| **R6** | **Pack-law provenance** | Pack laws are re-proven in the consumer's context; installation proves nothing beyond the hash. |
| **R7** | **Notation** | `pack.ident`, two segments (repo wins); the design's three-segment drift is corrected. |
| **R8** | **Foreigns vs packs** | Two channels: packs are checker-governed compile-time source; foreigns are runtime-quarantined other-language code. Both hash-pinned, both honest. |

The ratified positions map onto the resolutions as follows:

| Position | Ruling | Where it lands |
|---|---|---|
| **D-P-1** | The manifest shape: name, version label, content hash first-class, contents listing | §3.2 |
| **D-P-2** | Hash-primary: the content hash is the identity; the version is a label | §3.3 |
| **D-P-3** | The pack-v1 scope ruling: a registry plus pinned foreigns, not a `fn`/`type` code library (restated as R1) | §3.1 |
| **D-P-4** | Worlds stay consumer-owned; a pack never declares or widens one | §3.9 |
| **D-P-5** | Path-based namespace: the pack's identity is its registry path, not a flat id | §3.2, §3.7 |
| **D-P-6** | Pack diagnostics name the pack and version | §3.10 |
| **D-P-7** | The C backend and its named limits | §3.1, §7 |

The governing sentence for the whole section: **a pack speaks with a signed manifest; the consumer answers with a pin; the checker enforces the answer.**

### 3.1 R1 — the crux: pack v1 is a published registry plus pinned foreigns

A v1 pack is **one registry file** — `registry acme/auth v0.4.1` followed by `verb`, `law`, and optionally `foreign` declarations — plus a `pack.manifest`. It is the same artifact as a project's `VERBS.belay`, with a public name and a published manifest. A pack is **not** a module tree, not a directory of `fn`/`type` implementations, and not a second runtime.

What a pack can carry in v1:

- **Composites (`verb`)** — the guarantee bundles the design calls "libraries of laws." They are admitted in the consumer's registry after the usual definition-time checks: every constituent admitted, satisfiability checked, no core-name collision, DAG only.
- **Laws (`law`)** — program-scoped claims that the consumer re-proves in its own context (§3.6).
- **Foreign declarations** — the seam to other-language code. The declaration travels with the pack; the executable does not. A `foreign trusted` declaration still needs the consumer's per-foreign `.belay-audit` grant; a sandboxed foreign keeps the existing Landlock tier. The pack pin covers the declaration, never the executable.
- **Nothing else.** No `fn`, no `type`, no `enum`, no `route`, no `world`, no capability widening, no trust file.

Why not `fn`/`type` in v1:

1. **There is no multi-file runtime.** The interpreter and C backend run one file; the checker's project table is the only cross-module mechanism (`GRAMMAR:1203–1205`).
2. **The C backend refuses identity.** A `Principal`-bound program is interpreter-only; the backend refuses rather than compile a program whose identity silently does not exist (`backend/emit.go:152–160`; `GRAMMAR:2982–3057`). A code library that mints or consumes identity would hit the same wall.
3. **The honest unit is the registry.** A registry needs no ABI, no linking, and no runtime resolution: its verbs expand into claims the checker already handles. That is why "publishing a pack = publishing a registry" is the right v1, and why "libraries of code" is a separate, later arc.

**The two mechanisms stay separate.** A project's `module`/`use` surface organizes first-party source; a pack is a registry of vocabulary. A pack does not import modules, and a module does not become a pack. Both are honest about their scope.

### 3.2 R2 — the trust root: a signed manifest and the consumer's pin, never the pack directory

**The rule.** The consumer's `.belay-audit` — resolved by the existing `ResolveAuditConfig` from the consumer's source, above the source, bounded by the consumer's repository root — is the only file the checker reads for pack trust. The pack's own directory is never a trust root. If a pack directory (or any directory in its tree) contains `.belay-policy` or `.belay-audit`, the pack is **refused** as a hostile artifact: a pack that carries a trust file is trying to bring its own authority.

This is the discovery's four failures, answered structurally:

| Discovery failure | Why it cannot reach the pack |
|---|---|
| Vendored sibling refusal | The pin lives in the consumer's root, not beside the pack. There is no pack-side trust file to refuse. |
| Global cache `NoRepo` | The pin is resolved from the consumer's source, not from the cache. The cache is transport. |
| Intermediate-ancestor hazard | The consumer's root is the only boundary; a `.belay-policy` above the pack source is never consulted. |
| Forgeable `.git` boundary | The pin is a consent event, not a path convention. Moving `.git` does not move the authority. |

**The manifest shape (D-P-1).** The manifest is a canonical, append-only record with four first-class fields and one graph field:

| Field | Meaning |
|---|---|
| `name` | The pack's registry path, e.g. `acme/auth` (D-P-5: path-based, not a flat id). |
| `version` | The `vSEMVER` label, e.g. `v0.4.1`. A label, not the identity. |
| `content_hash` | SHA-256 over the canonical contents listing. First-class; the pin names this. |
| `contents` | A deterministic listing of every declared item: kind, qualified name, and the SHA-256 of its canonical text. |
| `requires` | Direct pack dependencies, each by name and content hash. Empty for a leaf. Needed for R5. |

The canonical encoding reuses the TR-2 machinery: a domain header `pack/v1`, then `tag:decimal-length:value` fields in fixed order, exactly as `authcore/claim.go` does for `grant/v1` and `scope/v1` (`authcore/claim.go:13–38, 56–61`). The domain label is new; the encoder, the length discipline, and the constant-time verify discipline are not.

```text
pack/v1
name:9:acme/auth
version:6:v0.4.1
content_hash:71:sha256:3f0c…            # 71 = len("sha256:") + 64
contents:…:foreign:go.auth_core:<64-hex>;law:no_egress:<64-hex>;verb:lawful_teacher_route:<64-hex>
requires:…:acme/http@v0.2.0:sha256:<64-hex>
```

The `contents` value is one line, sorted by kind then qualified name, with `;` between entries. Each entry's hash is computed the way `ForeignHash` already computes a foreign's hash (`check/audit.go:311–352`); verbs and laws get the analogous canonical text. The `content_hash` is the SHA-256 of that listing. This is the Nix/Go/Zig lesson applied: hash the normalized content set, not the archive, so compression, mtimes, and file order cannot change the identity.

**What the signature does and does not do.** The manifest is signed over its canonical bytes with the `pack/v1` domain label (TR-2's encoder and domain separation; a public-key form for cross-party publishing, with the HMAC path remaining the deployment-keyed tier). The signature answers: **who published these bytes, and did anyone substitute them before the consumer saw them?** It does **not** answer: **may the consumer use them?** Only the pin answers that.

This is the same division as the foreign seam: a `.belay-audit` hash binds the audited declaration, but the human audit is what grants trust; the file is transport, not authority (`docs/AUTH-AUDIT.md:190–260`; `GRAMMAR:1661–1665`). For packs, the manifest signature is the author's/curator's speech; the consumer's pin is the consumer's answer. The checker enforces the answer.

**The trust flow:**

```text
author source
  └─ canonicalize every declaration → contents listing → content_hash
       └─ sign pack/v1 (author key) → pack.manifest

curator
  └─ audit source at name@version@content_hash
       └─ bless the triple in the curated index (curator signature)

consumer (human, through the install prompt)
  └─ inspect manifest + provenance + contents diff
       └─ approve → `pack acme/auth v0.4.1 hash sha256:…` in .belay-audit

check
  └─ read consumer pin → resolve pack path (any mirror) → recompute content_hash
       └─ match: admit declarations; mismatch: E_PACK_HASH_MISMATCH
       └─ never read .belay-policy / .belay-audit inside the pack tree
```

### 3.3 R3 — versioning: the hash is the identity, the version is a label

The repo already has the right self-identification: `registry acme/auth v0.4.1`, validated as `vSEMVER` and versioned as a whole (`syntax/parse.go:269–316`; `syntax/registry.go:14–86`). The pack design makes the content hash primary and the version a label for it:

- A pack's identity is `(name, content_hash)`. Two packs with the same version label and different bytes are different artifacts; the pin catches the substitution.
- The version label is for humans, diagnostics, and diffs. It is not a resolution key. There are no version ranges in v1.
- `registry NAME vX` in the pack source must match the manifest's `name` and `version`. A mismatch is `E_PACK_MANIFEST` naming both.
- A label is immutable by convention: a publisher must not reuse `v0.4.1` for different bytes. The checker enforces the pin, not the convention; a curated index or transparency log is where label reuse would be detected (§6).
- An update is an explicit event: a new hash, a new pin, a diff shown to the human, the old pin removed. `check` never fetches and never auto-updates.

**The consumer pin format.** One new line kind in `.belay-audit`, alongside the existing `trusted` lines:

```text
# .belay-audit — transport for the consumer's consent; not authority by itself
pack acme/auth v0.4.1 hash sha256:3f0c…
pack acme/http v0.2.0 hash sha256:9a71…
trusted go.auth_core hash <declaration-hash> binary_sha256 <binary-hash>
```

The parser rules mirror the existing grant file:

- A `pack` line requires `name`, `version`, `hash <sha256>`; a line without a hash grants nothing.
- A duplicated pack name grants nothing (the same fail-closed rule as `trusted`; `check/audit.go:139–151`).
- The pack pin and the foreign pin are independent. A pack pin does not authorize a foreign declaration; a `trusted` line does not authorize a pack.
- A pin for a pack that is not imported is inert (and may be reported as a stale pin, never as an error that blocks an unrelated build).
- The existing `trusted` parser ignores unknown line kinds; the pack parser is a sibling, so adding `pack` lines does not weaken the foreign gate.

### 3.4 R4 — provenance: author signs, curator blesses, consumer pins

Three parties, three different questions, no transitive authority:

| Party | Act | Question it answers | What it does **not** do |
|---|---|---|---|
| **Author** | Signs the `pack/v1` manifest. | "I published these bytes under this name and version." | It does not grant the consumer permission; a signature is not a pin. |
| **Curator** | Audits the source and blesses the `(name, version, content_hash)` triple in the curated index. | "A reviewer looked at this exact hash and accepted it." | It does not install the pack or override the consumer; a blessing without a pin is inert. |
| **Consumer** | Adds the `pack … hash …` line to `.belay-audit` after an explicit approval. | "I accept these exact bytes." | It does not prove the pack's laws; those are re-proven at check (§3.6). |

The **curated index** is the audited-defaults extension: a signed, append-only list of blessed triples, optionally sealed into the toolchain the way `Principal` is sealed (`check/defaults.go:7–19`). It is a discovery and provenance surface. It is not a runtime dependency, and a consumer may pin a hash the index does not list (with a loud "unblessed" warning). The index cannot authorize; only the consumer's pin can.

The **checker enforces only the consumer's pin.** It does not require the author's key, the curator's key, or a network fetch. This keeps the checker hermetic and keeps key distribution out of the check path. Signature verification belongs to the install/audit path, where a human is deciding whether to pin.

### 3.5 R5 — transitive pinning: the lockfile is the audit file

A pack's `requires` field names its direct pack dependencies by `name@version` and content hash. The consumer's `.belay-audit` must contain a pin line for **every pack in the transitive closure**, not just the root the source mentions. The pin file is the lockfile; the lockfile is the audit file.

The resolver's rules:

1. Build the closure from the root packs named by the consumer's project (the packs the source imports) using each manifest's `requires`.
2. For every node, find a `pack NAME VERSION hash` line in the consumer's canonical `.belay-audit`.
3. If a node is absent: **refuse**, naming the missing `dep@version` and the parent that required it (`E_PACK_UNPINNED`). Do not resolve it from a registry, a cache, or a parent pack's own file.
4. If a node's pin hash does not match the manifest's `content_hash`: **refuse**, naming both (`E_PACK_HASH_MISMATCH`).
5. If two nodes claim the same pack name at different versions: **refuse** (`E_PACK_DUPLICATE`). v1 has one version per pack name; content-addressed multi-version namespaces are a later design, not a v1 convenience.
6. A cycle is already unrepresentable: packs are DAG-only, like the registry (`design.md:602`, rule 3).

The consumer's pin file is the whole answer. A parent pack cannot smuggle a transitive dep by naming it in its own manifest without the consumer pinning it. A transitive dep cannot inherit the parent's trust. An absent line is a refusal, not a warning.

### 3.6 R6 — pack laws are re-proven in the consumer's context

A pack law is a claim with a program-scoped quantifier. The author's proof context is not the consumer's program: the author proved something about the author's declarations, or about a hypothetical instantiation, not about the consumer's routes, data, or capabilities.

Therefore:

- **Installation proves nothing beyond the hash.** A matching `content_hash` says the bytes are the bytes the consumer pinned. It says nothing about whether a law holds in the consumer's program.
- **The check door runs pack laws like any law.** `belay check` includes them in the consumer's law set, proves or samples them with the consumer's program in scope, and records `proven | violated | unproven` honestly. A pack cannot ship a "PROVEN" bit; a proof artifact in the pack is not evidence.
- **`belay proof` returns UNKNOWN where the consumer's context cannot decide.** A pack law that was PROVEN for the author is still UNKNOWN for the consumer unless the consumer's checker discharges it. "Trust cannot extend past what is proven" applies verbatim.
- **A pack law's symbols must resolve in the consumer's project.** Pack verbs, core verbs, and consumer declarations are in scope; an unresolved symbol is `E_PACK_LAW_SCOPE` naming the law and the symbol, not a silent skip.
- **A violated pack law is a refutation, not a compatibility warning.** The same `E_COUNTEREXAMPLE` rule that governs a project law governs a pack law (`GRAMMAR:2448–2454`).

The design's "libraries of laws" aspiration is satisfied here: a pack ships claims, and the consumer's checker is the only thing that can make them true for the consumer.

### 3.7 R7 — notation: `pack.ident`, two segments

The repo's grammar is the authority:

```ebnf
NAME := ident | pack.ident
```

— `docs/GRAMMAR.md:92`. Correct the design's three-segment form (`pack.ident.ident`, `design.md:163`; `packs.privacy.no_egress`) to the two-segment form:

- The **pack identity** is the registry path `acme/auth` — a slash-separated path, as the `registry` header already accepts (`syntax/parse.go:269–316`; `GRAMMAR:183`). It is not a dotted name and not a filesystem path.
- The **citation** is `alias.verb`, where `alias` is the consumer's import alias for that pack. Example: `import acme/auth as auth` (the exact import keyword is a surface decision for the arc) makes `auth.lawful_teacher_route` the citation. The design's `packs.privacy.no_egress` becomes `privacy.no_egress` with `import … as privacy`.
- The alias is explicit; there is no implicit last-segment alias. Explicit naming is the provenance story, and it avoids collisions between a pack named `auth` and a module named `auth`.
- `use` remains the module qualifier. Packs do not reuse `use`; the two mechanisms stay separate.

This is a notation correction, not a new capability. It makes every pack citation two segments and every pack identity a path.

### 3.8 R8 — foreigns and packs are two channels with two trust stories

| | **Pack** | **Foreign** |
|---|---|---|
| **What it is** | Belay source: verbs, laws, composites, foreign declarations | Other-language code behind a declaration |
| **When it runs** | Check/proof time for claims; no pack runtime | Run time, out of process |
| **Who governs it** | The checker: admission, satisfiability, re-proof | The audit plus the sandbox (Landlock) or the trusted tier |
| **Trust root** | Consumer pin of the pack `content_hash` | Consumer pin of the declaration hash + optional binary hash |
| **Power** | Low: it cannot escape the checker | High: it escapes the checker |
| **Failure mode** | A wrong or unsafe claim is caught or honestly UNKNOWN | Wrong code can do anything the sandbox allows |
| **Cost** | Cheap to admit; re-proven per consumer | Expensive to audit; re-audit on every change |
| **Composition** | A pack may declare a foreign; both pins are then required | A foreign is not a pack; it has no verbs or laws |

The seam is explicit: **a pack is safer because the checker governs it; a foreign is more powerful because it escapes the checker, and it pays for that power in audit.** They are not interchangeable, and one must never be used to smuggle the other:

- A pack pin does not authorize a trusted foreign. The `trusted` line in `.belay-audit` is still required, with its own declaration hash and optional binary hash.
- A pack cannot ship an executable into trust. A foreign's executable is a deployment artifact; the consumer pins it separately.
- A pack's foreign declaration is still subject to the identity rule: a foreign cannot return a `Principal` or any sealed identity type (`E_IDENTITY_FORGE`; `docs/AUTH-AUDIT.md:26–40`).
- Diagnostics stay in their channels: a missing pack pin is `E_PACK_*`; a missing or mismatched foreign grant is `E_FOREIGN`.

### 3.9 What a pack cannot do

| Cannot | Why |
|---|---|
| Carry a `.belay-policy` or `.belay-audit` | A trust file inside a pack is an attempt to bring authority; the pack is refused. |
| Grant a capability, widen a world, or declare a world | Worlds and capabilities are consumer-owned (D-P-4); a pack is vocabulary, not authority. |
| Auto-attach laws or contracts | Default contract packs remain deferred; imports make composites available, never auto-attached (`design.md:838`). |
| Ship `fn`/`type`/`enum` code in v1 | The multi-file runtime does not exist; the C backend refuses identity-bound programs. |
| Make its laws PROVEN by shipping a proof | Laws are re-proven in the consumer's context; an author's proof is not evidence. |
| Pin itself or its own foreign | Only the consumer pins; a pack that pins itself has no authority to do so. |
| Use version ranges or floating resolution | The pin is an exact hash; labels are not resolution keys. |
| Shadow a core verb, a project declaration, or another pack's alias | Collisions are errors; the one shared name table still applies (`GRAMMAR:1191–1194`). |
| Run code at install time | Install is fetch + hash + consent; no post-install hook, no pack execution. |
| Be trusted because it is signed | A signature is provenance; the pin is authority. |

### 3.10 Diagnostics — every pack diagnostic names pack and version

D-P-6: a pack diagnostic must be actionable without opening the pack. Every message names `pack@version` (and the item where relevant).

| Code | When | Names |
|---|---|---|
| `E_PACK_UNPINNED` | A pack (root or transitive) has no pin line | `dep@version`, and the parent that required it |
| `E_PACK_HASH_MISMATCH` | Recomputed `content_hash` ≠ pin | `pack@version`, expected hash, got hash |
| `E_PACK_TRUSTFILE` | A `.belay-policy`/`.belay-audit` exists in the pack tree | `pack@version`, offending path |
| `E_PACK_MANIFEST` | Malformed manifest, missing field, or `registry` header mismatch | `pack@version`, field |
| `E_PACK_DUPLICATE` | Two pins for one name, or two versions of one pack | pack name, both versions |
| `E_PACK_LAW_SCOPE` | A pack law cites a symbol that does not resolve in the consumer's project | `pack@version`, law, symbol |
| `E_PACK_NOTATION` | A three-segment citation or a non-path pack name | the offending spelling, the repair |

The repair lines follow the house rule: name the exact next move ("add `pack acme/auth v0.4.1 hash …` to `.belay-audit`", "ask the human to run `belay pack add acme/auth`", "change `packs.privacy.no_egress` to `privacy.no_egress`").

---

## 4. The agent-first story — install is the consent surface

The design already sketches the human interface:

> "The human's interface is a plain-language permission prompt ('this app wants its data/ folder — Allow/Deny?', 'install audited pack acme/auth?'), generated from the agent's REQUEST ARTIFACT." — `design.md:1626`

Pack installation is that prompt, made concrete. The agent can **request** a pack; it can never **grant** one. The install command is the request/consent boundary, not a package-manager convenience that silently mutates trust.

**The three-step flow:**

1. **Request.** The agent adds the pack citation (or runs `belay pack add acme/auth@v0.4.1`) because the program needs the vocabulary. The request artifact says what the program does and why the pack is needed.
2. **Show.** The tool resolves the manifest from a configured mirror, verifies the author signature, looks up the curator blessing (or reports "unblessed"), recomputes the `content_hash`, and shows the human a plain-language summary:
   - pack, version, and content hash;
   - author and curator provenance;
   - what it adds (N verbs, M laws, K foreign declarations, each foreign's audit status);
   - what it cannot do (the §3.9 list, in one line);
   - for an update, a contents diff (`v0.4.1 → v0.5.0: +2 verbs, -1 law`);
   - the explicit statement: **"no code will run at install."**
3. **Approve.** The human says yes. The approval is a system-signed consent event (the TR-4 grant shape) or an interactive TTY approval; the tool then writes the `pack … hash …` line into the consumer's `.belay-audit`. The file is transport; the consent is the authority. A bare line an agent writes is not consent.

**What the agent sees on failure.** `belay check` never fetches. An unpinned import is a diagnostic with the exact repair: "pack `acme/auth` is imported but not pinned; run `belay pack add acme/auth@v0.4.1` (asks the human) or add `pack acme/auth v0.4.1 hash …` above the source." The agent can inspect the manifest and the contents before asking; it cannot approve on the human's behalf.

**Why this fits the north star.** The agent can build more with fewer wrong turns: a vocabulary is one request away and the diagnostic teaches the next move. The human gets one plain-language decision, not a policy document. The system holds the authority: the pin is consent, the signature is provenance, and neither the agent nor the pack can manufacture either.

**Updates are consent events too.** There is no auto-update, no "latest," and no background resolution. A new version is a new hash, a new prompt, and a new pin; the old pin is removed in the same reviewed diff. This is the same monotonicity discipline as a grant change: the change is explicit, diffable, and human-approved.

---

## 5. Milestones — dormant until the trigger

**The trigger condition.** The arc fires only when **a second party wants to ship a registry or a foreign**, and a named consumer wants to admit it. This mirrors the typed-keys trigger: a named consumer, a concrete artifact, and a measured need that the existing mechanisms cannot serve. Until all three hold, this note is the deliverable, and no code is scheduled.

The trigger is satisfied only by evidence of all three:

1. **A named second party.** Someone other than the lead wants to publish a pack (or a foreign) for someone else to use.
2. **A named consumer.** A real Belay project wants to admit that pack, not a hypothetical.
3. **Distribution is the actual need.** A project composite, a copied file, or a local foreign mapping cannot serve it; the missing piece is publication and admission, not vocabulary.

What would **not** fire it: "packs would be nice"; a first-party project that can keep its registry in-tree; a hypothetical ecosystem; a code library that needs the multi-file runtime anyway. Those leave the note dormant.

If the trigger fires, the arc is roughly seven pieces. Estimates are in implementation batches and agent-days, honest ranges; they are not a schedule.

| Milestone | Scope | Depends on | Estimate |
|---|---|---|---|
| **PK-1 — manifest** | `pack/v1` canonical encoder, contents listing, `content_hash`, manifest parser; no network | TR-2 encoder/domain machinery | 2–3 batches, 2–3 days |
| **PK-2 — pin and resolver** | `pack` line in `.belay-audit`; consumer-root resolution; pack-tree trust-file refusal; `E_PACK_*` diagnostics | PK-1 | 2–3 batches, 2–3 days |
| **PK-3 — admission and notation** | Pack import alias, two-segment citation, registry admission in the consumer's project table, collision and satisfiability checks | PK-1 | 3 batches, 3–4 days |
| **PK-4 — transitive closure** | `requires` graph, closure walk, missing-dep and duplicate refusals, update diffs | PK-2, PK-3 | 2 batches, 2 days |
| **PK-5 — install and consent** | `belay pack add`, manifest fetch, signature/curator checks, request artifact, consent token, pin write | PK-2, PK-4, TR-4 shape | 3 batches, 3–4 days |
| **PK-6 — pack laws** | Re-prove/sample pack laws at check/proof; `E_PACK_LAW_SCOPE`; pack@version diagnostics | PK-3 | 2–3 batches, 2–3 days |
| **PK-7 — curated index and docs** | Index format/governance (per §6), docs, red-team fixtures, README/GRAMMAR sweep | Q1 ratified | 2–3 batches, 2–3 days |

**Red-team fixtures, at each milestone:** a hostile `.belay-audit` inside a pack; a hash mismatch; a missing transitive pin; a duplicate pin; a three-segment citation; a pack law that is PROVEN for the author but UNKNOWN for the consumer; a substituted manifest with a stale version label; a forged author signature; a pack that tries to shadow a core verb; a pack that declares a trusted foreign without its own `trusted` line; a path traversal in the pack name.

**What is explicitly not in the arc:** a public registry service, a package-search UI, dependency resolution over version ranges, a `fn`/`type` code-library runtime, automatic updates, a package signing key infrastructure beyond the manifest/consent needs, and any execution of pack code at install.

---

## 6. Open questions (minimal)

Most of the pack question is settled by the ratified positions and the existing mechanisms. Two questions remain genuinely open, and both are governance or boundary questions, not cruft in the design.

- **Q1 — the curated index's governance and key model.** Who operates the curated index, how is a blessing signed and revoked, how are curator keys rotated, and is a blessing required or only a loud warning at install? The note's recommendation is **optional-but-visible**: the consumer may pin an unblessed hash, but the install prompt says so plainly. The key model needs one decision: the TR-2 HMAC path is right for a deployment-held key, but cross-party author signatures need a public-key form (Ed25519 over the same canonical bytes). Whether the first index is a sealed audited-defaults list, a deployment-run service, or both is the user's call. Until Q1 is answered, PK-7 stays unstarted.

- **Q2 — the pack/foreign boundary cases.** The main line is settled: a pack may declare a foreign, and the foreign keeps its own audit pin. The boundary cases need a ruling:
  - May a pack ship a **binary or tool** (not a foreign declaration, but an executable artifact)? The recommendation is no: a binary is a foreign/deployment artifact, and the pack pin never covers it.
  - May a **foreign return Belay source** or generate a pack? The recommendation is no: that is a code-generation channel, not a pack, and it escapes the checker's admission story.
  - May a **pack law quantify over foreign behavior**? The recommendation is yes only as an ordinary law over the foreign's declared contract, with the foreign's own trust unchanged; the law cannot make the foreign's implementation trusted.
  - Is a pack with foreigns a distinct artifact kind ("pack + seam") in diagnostics and consent? The recommendation is no new kind: two pins, two lines, one pack.

  These are boundary rulings, not architecture; they can be answered when the first pack with a foreign is proposed.

---

## 7. Sequencing

**Dormant until the trigger.** No code, no parser change, no resolver change, and no docs claim ahead of the trigger. The note is the record; the trigger is the gate.

When the trigger fires, the order is:

1. **Ratify §3 and §6.** The user confirms the v1 shape, the trust root, the pin format, and the two open rulings.
2. **PK-1 → PK-2.** Manifest and pin/resolver first. A pack that cannot be pinned and checked is not a pack.
3. **PK-3.** Admission and notation. The two-segment citation and the consumer's registry admission land before any install convenience.
4. **PK-4.** Transitive closure. The lockfile is the audit file before the install command writes it.
5. **PK-5.** Install and consent last among the functional pieces; it depends on a trustworthy manifest, pin, and closure.
6. **PK-6** can run in parallel with PK-4/PK-5 once PK-3 lands; pack-law re-proof is independent of install.
7. **PK-7** waits on Q1.

**Dependencies and non-dependencies:**

- **TR-2** supplies the canonical encoder, the domain-label discipline, and the verify discipline. The pack arc adds the `pack/v1` domain and, for cross-party publishing, a public-key signature form.
- **The multi-file runtime is not a dependency of v1.** A pack is one registry file; its verbs and laws are checker-time. The C backend needs no pack runtime.
- **The C backend's identity refusal is a named limit, not a blocker.** Pack v1 adds no runtime behavior except through a foreign, and a foreign already follows the identity rule.
- **The memory and transport arcs are not dependencies.** A pack is vocabulary; it does not allocate regions or speak the data-plane wire.
- **`fn`/`type` packs are the named future** and wait on the multi-file runtime plus the C backend's identity story. They are not a v1 stretch goal; they are a separate arc.

**Anti-drift rule.** The pack's public shape — v1 is a registry plus pinned foreigns, the pin is the trust root, the citation is two segments — changes only by another ratified design note. It must not drift into a code library because a later feature finds it convenient, and it must not drift into directory trust because a vendored tree finds it convenient. Both drifts are exactly what the discovery found.

---

## Appendix A — source map

| Claim in this note | Source |
|---|---|
| A pack is a published registry; packs and project composites are the same artifact at different scope | `design.md:606` (rule 7) |
| "Libraries of laws, not only libraries of code" | `design.md:810` |
| No implicit auto-attachment of contract packs | `design.md:838` |
| The install/consent prompt sketch | `design.md:1626` |
| The signing module is the pack arc's natural first module | `design.md:1653` |
| `NAME := ident \| pack.ident` (two segments) | `docs/GRAMMAR.md:92` |
| The design's three-segment notation | `design.md:163` |
| Registry header and `vSEMVER` validation | `syntax/parse.go:269–316` |
| `CheckRegistry`: append-only, use-before-define | `syntax/registry.go:14–86` |
| M19 module/use/expose is checker-only | `docs/GRAMMAR.md:1134–1205` |
| "There is no multi-file runtime" | `docs/GRAMMAR.md:1203–1205` |
| `.belay-audit` is transport, not authority | `docs/GRAMMAR.md:1661–1665` |
| Trust binds content; hash mismatch denies | `docs/GRAMMAR.md:1938–1951` |
| The canonical grant root and resolver | `docs/GRAMMAR.md:2423–2456`; `check/audit.go:196–267` |
| `AuditFile`, hash-pinned grants, duplicate-name fail-closed | `check/audit.go:14–153` |
| `CanonicalForeignText` / `ForeignHash` | `check/audit.go:311–352` |
| The declaration-vs-binary pin distinction | `docs/AUTH-AUDIT.md:190–260` |
| TR-2 canonical TLV, domain labels, HMAC, constant-time verify | `authcore/claim.go:13–38, 56–61, 248–285`; `.redteam/trust-arc-design.md:421–444` |
| The data-plane trust boundary and the file boundary | `docs/DATA-PLANE-AUDIT.md` |
| C backend refuses identity-bound programs | `backend/emit.go:152–160`; `docs/GRAMMAR.md:2982–3057` |
| The foreign seam's identity rule | `docs/AUTH-AUDIT.md:26–40` |
| Survey: content addressing, name-to-hash governance, Go sumdb, Nix, Cargo, Deno, Zig | Andrew Nesbitt, "Content addressing in package managers" (2026-07-07); Go blog, "How Go Mitigates Supply Chain Attacks" |
