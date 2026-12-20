# Pack format + htmx pack — design note (2026-12-19)

> **STATUS: DESIGN NOTE — INVESTIGATION COMPLETE, DECISIONS PROPOSED.** Read-only recon at
> `bd7f507` ("capability: the scratch grant scoped to its own subtree…"), written 2026-12-19.
> No product code, no interp/check/rowstore change. This pass wrote only this file. It rides the
> consolidation; it is not committed.
>
> **Depends on:** `.redteam/pack-ecosystem-redesign.md` (the ratified one-pack design), the pack
> implementation in `pack/` (PK-1..PK-4 shipped), the RUN-3 RowStore seam (`interp/rowstore.go`,
> `interp/dbcore.go`, `cmd/belay-db`), and the trusted-foreign audit grant (`check/audit.go`,
> M26/M30/M37).
>
> **Scope:** the pack format as it exists + the minimal extensions the htmx pack and the two
> engine packs (SQLite, Postgres) need; the htmx API sketch; the SQLite pack-ization plan; the
> Postgres checked-foreign plan; sequencing; open questions. **Not in scope:** implementing
> anything, touching interp/check/rowstore (the db-insert lane owns those), or scheduling past
> this note.

---

## 0. What the pack system actually is today (the honest existing-state summary)

The pack system is **real and shipped**, not a paper design. It is the content-addressed
`pack/v1` manifest from `pack-ecosystem-redesign.md`, implemented in `pack/` and driven by
`belay packs install|lock|verify` (`cmd/belay/packs.go`). The full loop — install bytes, lock
the pin, check the consumer — is green (`TestPacksInstallLockThenCheckGreen`). What exists:

**The trust unit (§3.1 of the redesign, implemented verbatim in `pack/pack.go`).** A pack's
identity is `(name, content_hash)`. `content_hash` is `sha256:<64 hex>` over the canonical set
of `(relative file name, exact bytes)` for every admitted file, **sorted by name**, plus the
pack's selected **world**, under the domain `belay.pack.content.v1\x00`. The framing mirrors
`construct.Digest` (8-byte big-endian length-prefixed name and bytes). The `pack.manifest` file
itself is excluded from the hash (it declares the hash, so it cannot be an input).

**The manifest is a canonical TLV blob** (`pack/manifest.go`): header `pack/v1\n`, then six
fields in fixed order — `name`, `version`, `content_hash`, `world`, `contents`, `requires` —
each `tag:decimal-length:value\n`. It re-uses authcore's TR-2 framing discipline (fixed order,
canonical re-encode check, no line breaks/NUL in values). The author signs these canonical bytes
(`SignatureVerifier` seam; PK-5 supplies the verifier; PK-1 only defines the signed bytes).

**The manifest fields, exactly:**

| Field | Meaning |
|---|---|
| `name` | two-segment pack path `owner/ident` (lowercase identifiers), e.g. `acme/auth` |
| `version` | `vSEMVER` label `v<major>.<minor>.<patch>` — a label, **never** a resolution key |
| `content_hash` | `sha256:<64 hex>` over sorted `(name, bytes)` + selected world — the pin names this |
| `world` | the selected world name (empty = none); participates in `content_hash`; a pack may *select* a world it declares, never declare/widen one (D-P-4) |
| `contents` | sorted `kind:name:sha256:<hex>` entries, `;`-separated — the human-readable companion, not the identity |
| `requires` | sorted `name:sha256:<hex>[:vSEMVER]` entries — direct deps by `(name, content_hash)` only |

**Admitted content kinds** (`pack/pack.go` `Kind*`): `fn`, `type`, `enum`, `verb`, `law`,
`route`, `foreign`. Refusals are by content type, never by pack kind: a `.belay-policy` /
`.belay-audit` anywhere in the tree is `E_PACK_TRUSTFILE`; symlinks and non-regular files are
refused (a pack is an exact-bytes file set); a symlinked root is refused. `E_PACK_BINARY` and
`E_WORLD_DECLARED_IN_PACK` are in the refusal catalogue (no binaries, no world declarations, no
capability widening).

**The pin and the lockfile are the same file** (`pack/pin.go`, `pack/lock.go`). The consumer's
`.belay-audit` carries `pack <owner/ident> sha256:<hex>` lines (the canonical spelling; the
`hash` spelling parses too). `belay packs lock` (PK-4) is the **only** write path and the
explicit human-approved event; `check` never fetches and never auto-re-pins. A changed byte is
`E_PACK_HASH_MISMATCH`, never a silent re-pin. Two pins for one name at different hashes is
`E_PACK_DUPLICATE` (fail closed). The closure walk (`pack/resolve.go`) pins every transitive
node; an absent pin is `E_PACK_UNPINNED` naming the dependency **and** the parent.

**Admission is source expansion, not runtime loading** (§3.2). `use pack <owner/ident> as
<alias>` (syntax `UsePackDecl`, PK-3) binds the alias; citation is `alias.item`. Admission
expands the pack's `.belay` files into the construct's source set — after the pin verifies and
the tree is clean, pack files are ordinary sources. There is no pack loader, no runtime import.

**Three shipped packs exist** (`packs/`): `belay/auth` (login template, empty `contents`),
`belay/net` (json_api, oauth_exchange), and `acme/auth` (the fixture auth pack — the only one
with a populated manifest, including `foreign:go.google_oauth` in its `contents`).

**The one gap between the redesign and the shipped code:** the `packs/acme/auth` manifest
populates `contents` by hand; nothing in the CLI currently *computes* the `contents` listing or
the `foreign` item hash from the source (the content_hash over the file set is the verified
identity; `contents` is authored). That matters for §2: the `foreign:<name>:<hash>` entry's
hash is, by construction, the same `ForeignHash` (sha256 of the canonical declaration text) the
`trusted` audit line pins — but today nothing enforces that the manifest's authored `contents`
hash equals the resolved declaration's `ForeignHash`. See §2.2.

---

## 1. The pack format — as it exists, and what the two packs do NOT need

**Short version: the two packs this note designs need essentially no new manifest fields.**
`foreign` is already an admitted content kind, and `route` is already an admitted content kind
(ruled YES in redesign §3.5). Everything the htmx pack and the engine packs carry — routes, fns,
types, verbs, and checked-foreign declarations — is already expressible in `pack/v1`. The
"extensions" are **discipline on the declaration and the response, not schema changes**:

1. **The htmx pack** carries `route` + `fn` + `type` content (render helpers) — already admitted.
   Its extension is on the **response side** (a content-type door for `text/html` fragments and
   `HX-*` response headers), not the manifest. See §3.
2. **The SQLite and Postgres packs** carry a `foreign` declaration (already admitted) whose trust
   is the consumer's `trusted` audit line — the "checked foreign". See §2.
3. **No new artifact kind.** Per redesign §3.6 Q2.4 ("two pins, two lines, one pack"), a
   pack-with-foreign is not a distinct diagnostic family or consent surface. The engine packs
   are ordinary packs whose `contents` happens to include a `foreign` entry.

The one thing worth recording as a possible *optional* manifest refinement (flagged, not
required) is a way to let the install prompt say "this pack declares a checked foreign; you must
pin its binary" — see §7 Q3.

---

## 2. The checked-foreign declaration and its audit-grant story

This is the load-bearing piece for the Postgres engine pack and for the SQLite pack-ization. It
is **not new machinery** — it is the existing trusted-foreign audit grant (`check/audit.go`)
applied to a pack-owned foreign, per redesign R8 / Q2.4 ("two pins, two lines, one pack") and
§3.8 (the auth pack is the first pack-with-foreign).

### 2.1 The declaration travels in the pack; the executable does not

A pack's module declares the foreign exactly as a first-party source does, and that declaration
is a Belay source the construct resolves:

```belay
module pg exposing ()

foreign trusted go.postgres
  (op: String) -> Row
```

`foreign trusted` is the declared trusted tier (`syntax.ForeignDecl.Trusted`); the default is
sandboxed. The declaration carries `Bounds` (net/fs bounds), `Params`, `Return`, `AcceptedRisk`,
`Contracts`, and optionally a `ResultBody` schema. The pack's manifest `contents` lists it as
`foreign:go.postgres:<ForeignHash>`, where `ForeignHash` is `sha256(CanonicalForeignText(decl))`
(`check/audit.go` `ForeignHash`). The **executable is never in the pack** — no binaries
(`E_PACK_BINARY`); the binary is a deployment artifact produced by the owner's out-of-repo
pack-sharing build (§5), and the consumer pins it by `binary_sha256`.

### 2.2 The consumer's `trusted` line is the authority

The pack pin (`pack <owner/ident> sha256:<hex>`) grants the pack **no** trust over the foreign.
The foreign's own trust is a separate, human-owned `.belay-audit` line (R8, Q2.4):

```
trusted go.postgres hash <ForeignHash-of-declaration> [binary_sha256 <sha256-of-executable>]
```

- `hash` **is required** (M26). It is the sha256 of the foreign declaration's canonical text
  (`ForeignHash`). A grant whose hash does not match the current declaration is denied: auditing
  binary A no longer trusts binary B. `--allow-unaudited-trusted` is the explicit escape.
- `binary_sha256` **is optional** (M37) and pins the *resolved executable*, not just the
  declaration. The harness hashes the binary it is about to exec and refuses a mismatch
  (`E_FOREIGN` / `ForeignBinaryMismatch`). A grant without it still runs, but the preamble says
  loudly "binary not pinned (declaration-only grant)".
- A name granted on more than one line grants nothing (M30, duplicate fails closed).

For the engine packs this means **three pins, three lines, one pack** (a refinement of Q2.4's
"two pins, two lines" once the executable is pinned): the pack's `content_hash` pin, the foreign's
`hash` (declaration), and the foreign's `binary_sha256` (executable).

### 2.3 The red-team-verified mechanism this rides on

The trusted-foreign audit grant is **verified, not aspirational**. The wave-3 sweep's "Defenses
Held (verified)" list (`findings-security-deepseek-v41-flash-wave3.md`, §"Defenses Held")
documents the four properties the Postgres grant inherits:

1. **Hash mismatch is denied** — a grant pinning `ext.fetch() -> String` against a declaration
   changed to `-> Int` yields `E_FOREIGN`, exit 2.
2. **No hash, no grant** — `trusted ext.fetch` with no `hash` field grants nothing → `E_FOREIGN`.
3. **Parameter rename invalidates (fail closed)** — adding a parameter changes the canonical
   text and produces a hash mismatch.
4. **Reformatting does not invalidate** — the same declaration with different spacing/comments
   still matches (the intended canonicalization).

The same note's F6 (swapped hash labels in `ForeignHashMismatch`'s hints) is a *diagnostic*
defect, not a trust defect: the enforcement is correct (mismatch is denied), the hint wording is
wrong. It does not change the audit story; it is a one-line label fix, not an argument against
reusing the mechanism. (Both are cited here so the Postgres plan inherits the *verified*
properties and names the one known cosmetic wart.)

### 2.4 The one honest gap to close in the engine lane

Nothing today enforces that a pack manifest's authored `contents` `foreign:<name>:<hash>` entry
equals the resolved declaration's `ForeignHash`. The `content_hash` (over the file set) is
verified; the `contents` listing is not re-derived. For a checked foreign this is the difference
between "the human read a hash" and "the hash the human read is the hash of the declaration in
this pack." The engine lane should compute `ForeignHash` for every `foreign` declaration in an
admitted pack and refuse a mismatch against the manifest's `contents` entry (or derive the entry
rather than trusting the author's spelling). This is a small `check`-layer admission check, and it
is **the** place the checked-foreign declaration becomes *checked*. It is flagged for the engine
lane, not this pass (check is mid-flight).

---

## 3. The htmx pack — API sketch

Grounded in the verified current state: `MapRouteResponse` (`interp/route.go:738`) has **no
`text/html` door and no `HX-*` header channel** today; `writeRouteResult`
(`cmd/belay/serve.go:1407`) *derives* the content type (a JSON-body route or any `Reply` outcome
is `application/json`; a form route's 200 is `text/plain; charset=utf-8`); a plain non-`Result`/
non-`Reply` route value maps to `200` with `text/plain`. `docs/FRONTEND.md` already names the
**"HTML-fragment pack"** as the named future and specifies the discipline: an `html` escape verb
that **consumes taint**, so `Tainted` data structurally cannot reach the output unescaped.

### 3.1 The pack's content shape

The htmx pack is an ordinary `pack/v1` pack whose `contents` are `route` + `fn` + `type` (render
helpers) — all already admitted content kinds. It declares no capability and no world. Its one
security-bearing surface is the **`html` escape verb**, wired as a checked/source-level construct
so the taint rule holds at construction:

```belay
module htmx exposing ()

# The taint-consuming escape verb (FRONTEND.md's named future).
# Tainted<String> can only become Safe<String> through this verb — a structural
# XSS gate, not a developer discipline.
fn escape(raw: Tainted<String>) -> Safe<String>   # HTML-entity escape (& < > " ')
fn fragment(parts: List<Safe<String>>) -> Safe<String>  # concatenation stays Safe
```

`Safe<String>` is a Base type produced *only* by `escape` (and safe literals the pack exposes).
The `Tainted` → `Validated` → `Safe` discipline from the sanitize path (the anti-oracle rule,
rule 10) applies unchanged: a route can interpolate a user string into a fragment **only** by
escaping it, and the type system refuses the unescaped path.

### 3.2 The response-mapping question — stated as the owner decision it is

Two honest options. Both are sketched; §7 Q1 asks the owner to pick.

**Option A — a new response door (the honest door, recommended).** Add a closed response
vocabulary — a `Reply<T, E>`-style fragment type — whose cases carry the `HX-*` semantics, and
teach `writeRouteResult` one new branch:

```belay
# Base enum, kernel-owned (interp/route.go), closed like Reply:
#   Hx.fragment(html: Safe<String>)            -> 200, text/html; charset=utf-8
#   Hx.fragment(html, target: String)          -> 200 + HX-Retarget: <target>
#   Hx.redirect(location: String)              -> 200 + HX-Redirect: <location>   (validated like 201 Location)
#   Hx.push_url(url: String)                   -> 200 + HX-Push-Url: <url>
#   Hx.trigger(event: String)                  -> 200 + HX-Trigger: <event>       (no body)
#   Hx.refresh()                               -> 200 + HX-Refresh: true          (no body)
```

The pack supplies the *construction* helpers (`htmx.fragment(escaped…)` returning an `Hx` value);
the **kernel** owns the mapping (one new `baseReplyType`-like case in `MapRouteResponse` and one
`writeRouteResult` branch). The header channel is a **declared map of fixed keys**, never an
arbitrary header setter — so a route cannot reach `Set-Cookie`, `Location`, or `Content-Type`
directly, preserving the closed-vocabulary/anti-oracle discipline that the 201 `Location`
validation already encodes.

**Option B — a pack-level helper returning a marked String (no kernel change).** The pack returns
a plain `String` wrapped in a marker the existing `text/plain` path renders, and the route
returns `Result.ok(marked_string)`. Cheaper, but dishonest twice over: (i) the content type is
still `text/plain`, so an HTMX client would have to be configured to treat it as HTML; (ii) there
is **no `HX-*` header channel at all** — `HX-Redirect`/`HX-Trigger` (the whole point of an htmx
round-trip) are inexpressible, so the "fragment pack" would be a fragment *renderer* without the
htmx *protocol*.

**Example route — Option A:**

```belay
module todos exposing ()

use pack belay/htmx as htmx

route GET /todos/:id (p: Principal<Student>, db: DbRead, id: Int) -> Hx
{
  let row = db.row_for(p, id)
  dispatch row on Result {
    when ok(r) {
      htmx.fragment([
        htmx.literal("<li id=\"todo-"),
        htmx.escape(r.title),        # Tainted -> Safe, structurally
        htmx.literal("\">")
      ])
    }
    when err(e) { htmx.trigger("todo:missing") }
  }
}
```

**Example route — Option B (same intent, marked String):**

```belay
route GET /todos/:id (p: Principal<Student>, db: DbRead, id: Int) -> Result<String, LookupError>
{
  // returns "<li>…</li>" as a String; client must treat text/plain as HTML,
  // and no HX-Redirect/HX-Trigger is expressible.
  ...
}
```

### 3.3 The check-time guarantees the pack gets

The taint rule applies to the fragment's interpolated values exactly as it applies to any sink:
a route that interpolates a `Tainted<String>` into an `Hx.fragment` (or `htmx.literal`) without
`htmx.escape` is `E_TAINT` — the same verdict a raw `Tainted` into a clean sink already gets.
The anti-oracle rule holds in HTML too: the fragment body carries data the route *computed*, and
an error arm is a **named trigger** (`Hx.trigger("todo:missing")`), never an interpolated internal
reason — so a 500/denied case cannot leak store or verifier state into the DOM. This is the
`FRONTEND.md` promise ("XSS made structurally impossible rather than developer-disciplined")
realized through the existing taint machinery, not a new rule.

---

## 4. The SQLite pack-ization plan

### 4.1 What moves out of the kernel tree; what stays

**Moves out (into the engine pack's foreign binary):** the storage dialect — the
`cmd/belay-db` child's SQLite-specific surface: the `modernc.org/sqlite` import, the `students`
DDL, the seed logic (the `ScratchDB` row-generation duplication in `cmd/belay-db/main.go`), and
the `INSERT/UPDATE/DELETE` statement bodies. Today these already live **only** in
`cmd/belay-db` (the kernel never imports `modernc.org/sqlite`), so this is an extraction, not a
re-architecting.

**Stays in the kernel:** the `RowStore` interface (`interp/rowstore.go` — the seam), the
`Gym.db` field and the db capability verbs (`gym.go`/`scope.go`), the generic wire protocol
(`dbClient`, `dbRequest`/`dbResponse`, the tagged `i/s/a/b` value codec, the v1/v2 scope MAC
tiers), `startDBClient` (resolve → pin → spawn → confine), `takeStoreError`/`E_FOREIGN`
surfacing, and `ScratchDB` (the deterministic sandbox backend). The `sqliteStore` RowStore
adapter in `interp/dbcore.go` is **already engine-neutral** except its name and the
`" (sqlite foreign, persistent)"` banner string in `DBBackend()`.

### 4.2 The load seam — engine selection becomes pack-declared

Today the engine is hardcoded to the declaration name `go.sqlite` at `cmd/belay/run.go:376` and
`cmd/belay/serve.go:557` (both do `prog.Foreigns["go.sqlite"]` then
`gym.SetDBForeign(prog.Foreigns["go.sqlite"], dbPath, seed)`). ~~Pack-ization de-hardcodes this:
the selection becomes **"which foreign declaration name the program declares and which binary the
operator maps and pins"** — which is *already* the `SetDBForeign(decl, …)` shape. The change is:~~

1. ~~Rename the adapter `sqliteStore` → `dbForeignStore` and drop the hardcoded `go.sqlite` banner
   (derive the name from `decl.Name`).~~ (the banner is already derived via `engineNameFor`; the
   pure adapter rename remains open — owner menu §4.5 of `design-sqlite-postgres-spec.md`)
2. ~~Resolve the engine from `prog.Foreigns` by the pack-declared name instead of the literal
   `go.sqlite`; refuse `E_FOREIGN` when more than one engine declaration is mapped.~~
3. `db sqlite` / `db postgres` therefore do **not** become kernel syntax. The capability stays
   kernel; the *engine* is selected by the `foreign trusted go.sqlite` vs
   `foreign trusted go.postgres` declaration + the operator's `--foreign NAME=path` + the
   `trusted` audit line — exactly the existing trusted-foreign seam, unchanged.

> **UPDATE (2026-12-20) — ALREADY LANDED, NOT ASPIRATIONAL.** The work the struck-through text
> above framed as future is **in the tree at `a9dc8e7`+**; this section described it before it
> landed and is kept (struck through), not deleted. What exists:
>
> - `defaultDBEngine` (`interp/dbcore.go:246`) and `dbEngineDialects` (`interp/dbcore.go:251`) —
>   the engine name is data (default `go.sqlite`, engine → banner label), not a hardcoded
>   literal at the call sites.
> - `Program.DBEngineDecl()` (`interp/dbcore.go:277`) — the engine is resolved from the
>   program's own foreign declarations (the pack-declared name), with the one-engine-per-program
>   resolution enforced there, not by a `prog.Foreigns["go.sqlite"]` literal.
> - `knownDBEngines` + `checkForeignEngine` (`check/check.go:673`/`680`) — the closed engine
>   set; an unknown `engine:` clause is refused at check naming the set, so no engine name can
>   silently fall back to sqlite.
> - The `engine:` clause — real syntax (mirroring `accepted_risk:`), and part of
>   `CanonicalForeignText` (`check/audit.go:374`) and therefore of `ForeignHash`: retargeting a
>   program's engine changes the audited declaration hash, so it is a re-audit event.
> - The manifest-gap closer `verifyManifestForeigns` (`check/admission.go:240`, landed in
>   `ae5bcdb`) — §2.4's gap is **closed**: an authored `contents` `foreign:<hash>` that does not
>   equal the resolved declaration's `ForeignHash`, and a foreign declaration with no `contents`
>   entry, both refuse at admission, in both directions.
>
> The significance for the Postgres lane: it is **purely additive on an already-opened seam** —
> one name added to two maps (`knownDBEngines`, `dbEngineDialects`), one child built, one secret
> wired, one manifest authored, tests written. The seam is not re-architected; the only item
> from the struck-through list still genuinely open is the cosmetic `sqliteStore` →
> `dbForeignStore` adapter rename (behavior-neutral; ruled separately in the owner menu §4.5 of
> `design-sqlite-postgres-spec.md`). The superseding ruling on engine bundling ("the SQLite
> child stays bundled as the default engine; pack-ize only alternative engines") lives in
> `design-sqlite-postgres-spec.md` §0.

### 4.3 The pin/lock story

The SQLite engine pack carries `contents` including `foreign:go.sqlite:<ForeignHash>`; the
consumer's `.belay-audit` carries `pack belay/sqlite sha256:<pack-hash>` **and**
`trusted go.sqlite hash <ForeignHash> binary_sha256 <bin>` — the three-pins/three-lines story of
§2.2. **The §0 gap is this lane's first fix:** nothing currently enforces that the manifest's
authored `contents` `foreign:<hash>` equals the resolved declaration's `ForeignHash`. The
pack-ization lane closes that (derive or verify the entry at admission) *before* it trusts the
pack to name an engine.

### 4.4 The migration path

Current programs keep working: a program that declares `foreign trusted go.sqlite` and is run
with `--foreign go.sqlite=path --db-path …` is byte-identical under the pack (the declaration
name is unchanged; the pack just relocates the binary and its DDL/seed out of the repo tree).
The `go.sqlite` name remains the default engine **when the pack is present**; the kernel no
longer ships the dialect, so a mapping that names `go.sqlite` without the pack installed is
`E_FOREIGN` (no binary) rather than a silent fallback to ScratchDB.

---

## 5. The Postgres checked-foreign pack plan

### 5.1 Reuse the out-of-process harness

The Postgres engine is a second engine pack, not a second RowStore. It reuses the **same
out-of-process harness** the SQLite engine uses — the `belay-db` child protocol shape (persistent,
newline-framed JSON over stdio; `{id, op, scope, row, …}` requests; tagged `i/s/a/b` values;
v1/v2 scope MAC tiers) — implemented as a `belay-db-pg` child (or a flag on the generic child)
that speaks Postgres instead of SQLite. The kernel's `dbForeignStore` (§4.2) is indifferent:
it sends the same dialect-neutral verbs; the foreign owns the dialect. The scope-pushdown +
in-memory belt discipline (`scopeWhere` → SQL, `rowVisible` re-check) transfers unchanged.

### 5.2 The schema story

The pack declares the rows schema binding: the same db-owned rows the `RowStore` surface
describes — identity columns `owner`/`school` stamped by the store (never the request), the
`id` column, the `fields` JSON column, and the store-stamped `created_at` (R2). The Postgres
foreign maps these onto a `students` table with the same shape as `cmd/belay-db`'s DDL; the
wire and the `RowValue` codec are identical, so a `db.row_for` call is dialect-identical on both
engines. The MERGE-update and `rows_since` semantics (§R2) carry over verbatim.

### 5.3 What the audit hash pins — the three-pins story from §2

- `pack belay/postgres sha256:<pack-content-hash>` — the pack's identity (the declaration +
  contract + any schema-binding source).
- `trusted go.postgres hash <ForeignHash>` — the canonical foreign declaration text (parameters,
  return type, bounds, accepted risks, contracts).
- `trusted go.postgres … binary_sha256 <sha256-of-child-binary>` — the `belay-db-pg` executable
  produced by the owner's out-of-repo sharing build. This is the pin that makes the foreign
  **checked** (M37); without it the preamble says "declaration-only grant" loudly.

### 5.4 The honest gaps

Two, stated so the plan does not pretend otherwise:

1. **A live Postgres is required to test.** The engine pack is untestable end-to-end without a
   reachable server; the harness child protocol can be exercised against a test double, but the
   dialect-specific surface (schema init, JSON column, `rows_since`) needs the real thing.
2. **The connection secret rides the secrets store.** The DSN/password is a
   `Secret<String>` per SE-1 — it must never travel as a flag or a SQL fragment. Provisioning is
   the open question in §7 Q3 (env-forwarded vs the secrets store's mounted key path).

---

## 6. Sequencing recommendation

Given the 150-step budget and the flash-tier policy (one lane in flight at a time), the honest
order is:

1. **Insert layer 4 (in flight) — do not disturb.** The `sqliteStore.InsertFor` stub
   (`interp/dbcore.go:548`, `return nil, false`) and its corpus fixture + acceptance program are
   mid-flight; this design must not touch them.
2. **SQLite pack-ization — next.** The `RowStore` seam is hot from the insert lane, so the
   extraction (rename `sqliteStore` → `dbForeignStore`, de-hardcode `go.sqlite`, relocate the
   child) lands cleanly right after, and its first commit closes the §0 manifest-content-hash
   enforcement gap.
3. **The htmx pack — independent, parallelizable.** It does not touch the db arc at all; it can
   run in parallel with (2) if a second slot is available, otherwise immediately after.
4. **The Postgres pack — last.** It depends on (2)'s de-hardcoded seam **and** on a live
   Postgres; sequence it only once the engine seam and the secrets-store provisioning story
   settle.

The manifest-content-hash enforcement fix (that `contents` `foreign:<hash>` equals
`ForeignHash`) is a prerequisite for both engine packs and therefore rides lane (2).

---

## 7. Open questions for the owner

1. **The htmx response-door decision (§3.2).** Does the htmx pack get the new response door —
   a `Reply`-style `Hx` fragment type that `writeRouteResult` maps to `text/html` + a declared
   `HX-*` header channel (Option A, recommended) — or does it ship as a pack-level helper
   returning a marked `String` with no header channel (Option B)? Option A is a small kernel
   surface change (one new Base enum + one `writeRouteResult` branch); Option B is dishonest about
   the content type and cannot express the htmx protocol.
2. **In-repo vs out-of-repo shipping.** Do the htmx and engine packs ship in-repo as a fourth
   shipped pack under `packs/` (like `belay/auth`, `belay/net`), or out-of-repo via the owner's
   pack-sharing build as the distribution surface? This affects whether the `belay/net`-style
   empty-`contents` manifest or the `acme/auth`-style populated manifest is the template.
3. **Postgres connection-secret provisioning.** Is the DSN/password env-forwarded to the
   checked foreign (the existing `--foreign-env NAME` trusted-tier path, names recorded / values
   never recorded), or does it ride the secrets store's mounted-key path as a `Secret<String>`?

### Ratification — owner decisions, 2026-12-19

All three open questions above are **DECIDED by the owner** (2026-12-19):

1. **The htmx response door (§3.2) — Option A, the honest door.** A `Reply`-style `Hx`
   fragment type that `writeRouteResult` maps to `text/html` + a declared `HX-*` header channel.
   The `html` escape verb consumes taint at construction. **Why:** XSS must be structurally
   impossible for the anti-oracle to hold in HTML. Option B is rejected.
2. **In-repo vs out-of-repo shipping — the htmx pack ships in-repo.** It ships alongside
   `belay/auth`, `belay/net`, and `acme/auth`; users get it by default. The sharing build still
   carries third-party packs. **Why:** a user must be able to test server-rendered pages without
   an install step.
3. **Postgres connection-secret provisioning — the connection secret rides the secrets store.**
   The DSN/password is a `Secret<String>` per SE-1, provisioned via `belay secrets set` and
   unlocked at serve. **Why:** credentials outside the sealed store are the class SE-1 exists to
   close; the env-forwarded path is rejected for this secret.

**Recorded in the vault:** `personal/systems/agent-findings.md` (Spec Preferences), 2026-12-19.


