# The Scaffolder (SC arc) — design note (2026-12-05)

Status: DRAFT — five forks ratified in session (F-S1 built-in verb, F-S2 the compiling auth slice
WITH the compiled-catch-up obligation, F-S3 the manifest rides the scaffold, F-S4/S5 pinned fixtures
+ one default skeleton); note pending ratification.
Demand: twice-demanded — the Diet_Tracker record's #6 ("belay new myapp --with auth,scoped-crud
emitting the golden path (roles, scopes, login route, one CRUD resource, pin file, .belay-policy)")
and the gap-analysis onboarding item ("humans copy a running skeleton, not a document"). The
adoption multiplier: it converts "can the author build it" into "can the second developer start in
an hour."
Field precedent: every toolchain ships the scaffolder WITH the toolchain (`rails new`, `cargo new`,
`go mod init`) — the generator is toolchain surface, not library surface.

## The ratified forks

- **F-S1 — built-in `belay new`**: templates embedded in the repo (as pinned fixtures), zero setup.
  Richer templates become packs later. WHY: the first-run experience must not require pack trust
  ceremony before the first file exists.
- **F-S2 — the compiling auth slice, WITH an obligation**: v1 generates the auth slice that
  COMPILES — roles, scopes, badge-checked routes, per-event Principal minting. The session/login
  flow is interp-only until auth pack v1, and the template carries an honest README note. **The
  user's addition (ratified): this entails CATCHING THE COMPILED TIER UP to the interpreted
  version** — auth pack v1 (`identity.login` compile + `Session<T>`) is the scheduled follow-up
  arc that completes the scaffold's auth story before public. The obligation is recorded here and
  sequenced: SC arc → auth pack v1 → the scaffold's auth is complete.
- **F-S3 — the project manifest rides the scaffold**: `belay new` emits the manifest with the
  TOOLCHAIN PIN, closing the launch list's toolchain-pinning item at birth. Consumers get their
  upgrade anchor from day one (the go.mod pattern). Manifest name: an in-arc decision — the lean is
  `belay.toml` (the TOML convention: Cargo.toml/go.mod shape), with `.belay-policy` (the diet
  report's name) as the alternative if the file grows authority config beyond the pin.
- **F-S4 — the templates are pinned fixtures**: the generated output joins the corpus (generate →
  compare → drift fails CI). The scaffold can never silently rot.
- **F-S5 — one default skeleton**: v1 ships ONE complete golden path (roles + scopes + one CRUD
  resource + a minimal Timer runloop with its pin + the manifest) — a single blessed path teaches
  better than flags on day one. `--with` reserved for later template packs.

## The design

- **The verb**: `belay new <name>` — creates `name/` with the skeleton, runs `belay check` on the
  result, and PRINTS the next steps (the check-green proof + the tour pointer). Exit nonzero if the
  generated skeleton is not check-green (the generator verifies its own output — the same
  self-verification the templates' pinned fixture enforces).
- **The skeleton** (the golden path from SKILLS.md §5, as a working app):
  - module header (name = project name), roles (User/Admin as the neutral defaults), scopes
  - one CRUD resource: the entity record, the scoped store verbs (created_at per the R2 precedent),
    the badge-checked routes (list/get/create via the body schema with `Tainted<String>` + typed
    fields)
  - a minimal Timer runloop: invariant + `ensures <law>` + `pin "<name>.pin"` + capacity/drain —
    the trace-pin discipline baked in from birth
  - one law decided at check + the honest unproven row if any claim stays undecidable
  - the manifest with the toolchain pin
  - the README pointing at the TOUR and the audit story
- **The auth slice boundary**: the README note names it exactly — "the session/login flow lands
  with the auth pack; the data plane is identity-complete now."
- **The agent-first property**: the skeleton is the SKILLS.md golden path AS CODE — an agent that
  has read the card can extend the skeleton without learning anything new; a human gets a running,
  checked, pinned app.

## Increments (proposed)

- **SC-1** — the verb + the embedded templates + the manifest + the pinned-output fixture (the
  generator's self-check + the corpus drift pin) + the skeleton's check-green proof.
- **SC-2** — the docs: SKILLS.md/README/TOUR pointers; the template's README note (the auth
  boundary); the manifest's format doc.
- **The auth pack v1** (the follow-up arc, the F-S2 obligation) — `identity.login` compile +
  `Session<T>` + the template's auth completion.

Gate discipline per increment: the full house gate.

## Named futures

`--with` template packs; richer templates (the spine-heavy shape); the manifest growing authority
config; the auth pack v1 as the scheduled follow-up arc (not a distant future — the F-S2
obligation).
