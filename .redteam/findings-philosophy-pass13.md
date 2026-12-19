# Philosophy-drift audit — pass 13 (2026-12-19)

author: agent:implementation-specialist
method: doctrine first, then practice. Doctrine read in full before any practice was judged.
scope: the week's rapid build, Dec 7–19 (29 commits, 43b1d26 → da69553): the law-conformance
arc, the SECRETS arc, the policy swap, the editorial landing, the adoption layer, the
installer/editorial/CI arcs, the old-record pin.
audited against: README front door (190 lines), site/index.html § The thesis is falsifiable,
vault launch/versioning-public-launch.md (the ratified falsification statement + the four
rulings), vault topics/programming/security-first-agent-first-language-design.md (session 120
mission reconciliation + the maker framing), docs/RULES.md (the public distillation), and the
adopted three-decision rule (CONTRIBUTING.md).

---

## Findings

### Area 1 — Human-governed

The record-keeping shape: every owner-owned item the week touched traces to a recorded ruling. L3 was ratified pre-build with six design decisions plus a same-day fixpoint amendment (`vault:launch/todo-dec18.md` L46–L62; `vault:launch/versioning-public-launch.md` L229); SECRETS was ratified 2026-12-08, built 2026-12-18, with the owner catching the plaintext-at-rest design flaw mid-arc (`todo-dec18.md` L24); the policy swap's authority is pre-flight item 4 (`versioning-public-launch.md` L135–138); the three-decision rule itself was adopted by ruling (`todo-dec18.md` L118). Rulings were recorded BEFORE or alongside the work — decision-why provenance holds at the vault layer. Two provenance breaks found.

**F1 [material — human-governed × anything-silent]: The verdict-diff gate is claimed as enforcement on the site and the front door, but does not exist.**
- Doctrine: `site/index.html:122` — "Enforced by the verdict-diff gate over the pinned corpus"; `README.md:154` — "'No silent security regressions' is enforced by a verdict-diff gate, not by convention"; the falsification statement's own failure mode "a guarantee breaks silently" (`site/index.html:125`); the project's own tracker: `todo-dec18.md:68` — the gate is OPEN, "without it the retraction ledger is a convention (…the Sakura-mirror lesson: green text must not lie silently)."
- Practice: `.github/workflows/` contains `ci.yml`, `release.yml`, `site.yml`, `wiki.yml` — no `verdict-diff.yml`; no in-repo verdict-diff mechanism exists (repo-wide grep: only README, the emitted AGENTS.md, and docs). The pinned corpus DOES assert every verdict (146/146, re-verified empirically this audit) and `ci.yml` runs it, so a verdict change fails a test — but the named mechanism (base→head diff, fail-on-weakening-unless-ledgered) is unbuilt while two public-facing surfaces claim it in present tense. The site ships at the flip.
- Assessment: **material.** The falsification statement is the doctrine's enforcement core; claiming an unbuilt enforcement mechanism on it is exactly the "green text lies" class the tracker names.
- Corrective: land `verdict-diff.yml` before the flip (the design is already written in `todo-dec18.md:86`: fetch-depth 0, prove the corpus at base and HEAD, diff, fail on any weakening that lacks a named retraction ledger entry), or reword both surfaces to the truth today ("the pinned corpus asserts every verdict; a change fails the gate") and move the diff-gate to `[planned]`. Prefer building it — it is the north star made mechanical, and the week proved the team can land a gated arc in a day.

**F2 [material — human-governed × decision-provenance]: The owner's ruling #2 (E_PIN_ENSURES exit divergence) is ticked as "recorded in .redteam/AUDITS.md" — AUDITS.md carries no such record.**
- Doctrine: the three-decision rule + decision-why provenance (`versioning-public-launch.md` L231); the dissent lane's audit target "do the documents match the vault? — in either direction" (`security-first-agent-first-language-design.md:2102`).
- Practice: `todo-dec18.md:122` — "[x] RULED 2026-12-18: documented as intentional… recorded in .redteam/AUDITS.md as an intentional, documented divergence with the reasoning." Grepped `.redteam/AUDITS.md` for E_PIN_ENSURES / intentional divergence / gate-classification: zero rows (the Door-divergences table holds the older build-gate rows only). The other three Dec-18 rulings are recorded in the vault; this one's recording act is claimed but absent — the divergence remains undocumented anywhere an auditor reads.
- Assessment: **material** (small in substance, large in class: a governance record claimed in the decision ledger but missing in the artifact is the provenance failure the doctrine exists to prevent, and it was marked done).
- Corrective: add the AUDITS.md Door-divergences row now — same error class, exit 2 at the pin-regeneration door vs exit 4 at the run door, owner ruling 2026-12-18, reasoning: different doors may classify differently — or amend the todo tick to reflect what actually happened.

**Observed, no finding:** no new milestone was declared by agents this week. The front door's `M44 / RUN-4` status is a landed, owner-ratified state (M44 telemetry `ae2a10c`, session 98, vault:1716; RUN-4 `4c6a683`, vault:1691); no milestone declaration occurred without the owner.

### Area 2 — Anything silent?

**F3 [material — anything-silent]: The secrets arc shipped nearly undocumented: no front-door row, no GRAMMAR section, no TOUR stop.**
- Doctrine: `README.md:17` — "The table is the current surface" with "one honest limit" per `[today]` row; `README.md:181` — GRAMMAR is the canonical source ("the truth"); the honest-limits pattern throughout the front door; SE-4 (docs) was part of the ratified arc (`todo-dec18.md:24` — "SE-4's remaining docs… ride the editorial landing").
- Practice: SE-1/2a/2b landed (`81efc29`, `f9441ad`, `8c5bd4f`); the corpus carries the five leak pins (all passing — verified below); `docs/DEPLOY.md:49-96` covers the unlock story honestly (mount guidance, systemd-creds, "bake the secrets into an image and you have made the image your threat model"). But: the README "What works today" table has **no secrets row** (grep: `secrets` appears only at the status line :11, the deploy row :38, and the layout list :160); `docs/GRAMMAR.md` — "the truth" — has **no** `Secret<T>` / `E_SECRET_*` / secrets-world section (one incidental MAC-context hit only); `docs/TOUR.md` has no secrets stop. The editorial landing (`e928122`, `a0c0dbf`) did not include SE-4's deferred docs.
- Assessment: **material.** The secrets surface is agent-facing security machinery; an agent reading the canonical docs cannot learn it exists, what its three codes mean, or what its limits are (key-file unlock ceremony, no rotation story). The docs claim less than the surface delivers — an under-claim, but the doctrine's bar is "exactly what they deliver."
- Corrective: one front-door row with its honest limit (e.g. "Secrets | [today] | AEAD-sealed store, human-only CLI, unlock at serve/run; the key-file unlock is a deployment ceremony — no rotation or audit-log story yet"); a GRAMMAR section (the world declaration, `Secret<T>` as taint sink, the three codes, the human-only CLI rule); a TOUR stop. Then SE-4 can be ticked for real.

**F4 [material — anything-silent × monotonicity-of-truth]: The README's law-conformance row contradicts GRAMMAR's landed fixpoint — the front door's flagship-arc row is stale the day it was written.**
- Doctrine: `README.md:181` GRAMMAR is canonical; the front door states exactly what is enforced; ruling #4 required the stage-1 scope "documented in docs (GRAMMAR note + the Compatibility/limits surface)" (`todo-dec18.md:62`), and the same-day fixpoint amendment ratified "proofs compose through the call chain regardless of declaration order; cycles stay honestly UNKNOWN."
- Practice: `README.md:22` — "Stage-1 scope is direct callees only: a callee's proven ensures is assumed at its call site, one level; transitive closure is future work." vs `docs/GRAMMAR.md:624-635` — "a bounded fixpoint over the declaration graph propagates each function's proven guarantees to its callers… forward references included, in any declaration order. The honest gaps are exactly two: a **cycle**… and a **contract-less intermediary**." `8cc05ca` updated GRAMMAR (and explicitly refuted the "grand-callee" wording) but did not touch `README.md`.
- Assessment: **material.** The front door and the canonical source disagree on the conformance scope — the flagship arc of the launch ("the language is based on the proof," owner 2026-12-18). The README under-claims (conservative direction), but a doc pair that says "one level, transitive is future work" and "composes through the chain" simultaneously is a silent contradiction on the launch page.
- Corrective: rewrite `README.md:22`'s honest limit to the fixpoint truth: "proofs compose through the call chain (a bounded fixpoint over the declaration graph); a call-graph cycle or a contract-less intermediary leaves its callers honestly UNKNOWN."

**F5 [minor — anything-silent × bookkeeping]: The policy swap landed; its checklist item is unticked; and the six-grant dev policy ships in the tracked tree.**
- Doctrine: pre-flight item 4 (`versioning-public-launch.md` L135–138) — public readers must not be handed the fully-granted policy.
- Practice: `e928122` landed the shipped policy correctly — `.belay-policy` now carries **zero grants** with a header explaining the three-decision rule and pointing at `.belay-policy.dev` (verified). `.belay-policy.dev` is loudly labeled ("DEVELOPMENT POLICY — grants all six governed flags… NOT shipped for public use") but is tracked at the repo root and goes public at the flip; `todo-dec18.md:37` ("Policy swap") is still `[ ]` though the work landed.
- Assessment: minor — the conservative direction shipped and the label is honest; the residue is bookkeeping plus one placement question.
- Corrective: tick the item; at flip, consider relocating `.belay-policy.dev` under `testdata/` or the fixtures tree so the repo root that public readers copy first carries only the zero-grant default.

### Area 3 — Useful constraints

**F6 [minor — useful-constraints]: The four-quadrant kata was pinned as a Go test, not as the ratified corpus fixtures.**
- Doctrine: ruling #6 (`versioning-public-launch.md` L229; `todo-dec18.md:57`) — "kata4's four-quadrant kata becomes pinned corpus fixtures AT L3-landing with strengthened expectations (silent pass → UNKNOWN advisory / error)."
- Practice: `36afcd4` pins the quadrants in `check/law_conformance_test.go` (183 lines added, passing); no `.belay`/`.expect` fixtures were added to `testdata/redteam/` for conformance (the week's corpus additions were the five secret leak fixtures in `81efc29`). The pin exists and the expectations are strengthened — but in the developer-facing test suite, not the agent-facing verdict corpus that `belay test` and the future verdict-diff gate walk.
- Assessment: minor (the constraint earns its place and is enforced; the artifact class differs from the ratified one — and the class matters because the corpus is the net the thesis rests on).
- Corrective: lift the quadrants into corpus fixtures so `belay test` walks them; this also feeds F1's gate when it lands.

**Confirmed earning their place (no finding):** the five `Secret<T>` leak pins are corpus-level fixtures covering render, print, return, route-JSON, and error-embed sinks, all passing (`secret_*_leak.belay`, verified in the `belay test` run: five `E_SECRET_LEAK (exit 2)` rows); the call-result rule's stage-1 scope carries honest-gap fixtures (`548210c`, `4adba5b` — composition proves, over-claims stay UNKNOWN, stripped guarantees regress); the vocabulary-only advisory (`e3832ed`, L2) mechanizes the original "useful constraints" spec rule so a decorative law now says so about itself.

### Area 4 — Agent-first

The week's work served the agent loop directly: `AGENTS.md`/`CLAUDE.md` emission in `belay new` (`2cb6bc6`; `cmd/belay/new.go:215-262`) teaches the claims-on-signatures rule, the pin discipline, the verdict-diff discipline, and — notably — "Agents never invoke secrets commands," extending the human-only CLI boundary into the scaffolded agent's own contract; `docs/DIAGNOSTICS.md` is generated and drift-pinned (`d340923`), closing API-surface-audit coherence finding #2's neighborhood; the onboarding fixes commit (`a0c0dbf`) is the fresh-agent test's findings turned into repairs the same day. No human-only friction was added; the one agent-facing gap is F3 (the secrets surface is undocumented for exactly the audience that keys behavior on docs).

### Area 5 — Monotonicity

Aligned. `errors/errors.go` grew +64 lines this week — three new codes (`E_SECRET_LEAK/MISSING/UNDECLARED`), no code retired, no hint text reworded (diff shows no removed Hint lines). The vocabulary grew freely; the retraction ledger is untouched and structurally pinned (id set `{M22, M26, M34}`, `docs/GRAMMAR.md:1729`, README:84 links resolve); laws strengthened freely (conformance is a new obligation, never a removed one — `36afcd4`'s caveat even records where the mechanism downgrades itself honestly to UNKNOWN). The week's one monotonicity-adjacent defect is F4 (a doc under-claim, which is the safe direction but still a contradiction) and F6 (the pin's artifact class).

### Area 6 — Maker framing

Aligned. The week's build is the owner's niche, almost item for item: laws (the owner's ruling "the language is based on the proof and doing what the non-programmer is expecting"), secrets (the non-programmer secrets story, ratified 2026-12-08), the installer for the owner's machines (`a20303d` — `install.sh`, nfpm, Docker, `docs/DEPLOY.md`, with the homelab-runner problem named in `ci.yml`'s caveats), the editors for the owner's own editing. The adoption quick layer (`2cb6bc6`, `3246de0`) is scoreboard work, which the doctrine permits ("adoption numbers are the strategy's scoreboard, never the thesis") — but see F7.

**F7 [minor — maker-framing × sequencing]: Scoreboard work pulled ahead of the thesis's enforcement.**
- Doctrine: the launch-fit criteria rank the three properties over adoption; `todo-dec18.md:23` — the owner's revision: L3 + SECRETS are pre-launch, "P1 items… slide to post-flip if the two arcs need the room"; `todo-dec18.md:68` — the verdict-diff gate is "P3, highest priority… the north star made mechanical."
- Practice: the adoption quick layer, the editors arc, and the installer arc (all Stage-2/post-flip items in `todo-dec18.md:132-138`) landed Dec 18 pre-flip — permitted under the three-decision rule as agent-decided with evidence, and the arcs were green — while the P3 gate did not land and the site still claims it (F1).
- Assessment: minor. The content of the work is on-niche; the inversion is in ordering: distribution polish before the thesis's own enforcement. The correction lives in F1; this finding is the pattern to not repeat at stage 2.

### Places where the practice EXCEEDED the doctrine

- **E1 — the onboarding measurement ran before launch, not after.** The falsifiable thesis promises a monthly fresh-agent onboarding test; the week ran it (findings in `a0c0dbf`, fixed same day) before the flip date. The measurement discipline the doctrine only scheduled, the practice did early.
- **E2 — the anti-oracle extended to the agent loop itself.** `new.go:233-236` bakes "Agents never invoke secrets commands — not to read, not to list, not to 'just check'" into every scaffolded project's AGENTS.md. The human-only boundary became an agent-authored rule, which is the doctrine's own shape (agents governed by artifacts, not by hope).
- **E3 — the five leak pins are corpus fixtures, not just tests.** `81efc29` put the Secret<T> anti-oracle's five pins where the verdicts live (`belay test` walks them; each named sink class gets its own `E_SECRET_LEAK` row).
- **E4 — CI config written in the house honesty style.** `.github/workflows/ci.yml` opens "Honest caveats — state, not aspiration," names the private-repo minutes cost, the deliberate 30m timeout, the z3 fallback, and the known flake "ticketed, not a CI bug" with its re-run guidance. The honest-limits pattern applied to infrastructure prose.
- **E5 — the north-star mandate landed ahead of its checklist slot.** Old-record reads (`da69553`): version-1 records replay, future versions refuse loudly naming the toolchain, pinned by a test and stated in Compatibility (`README.md:118`) — the "silent replay break on upgrade is the forbidden class" item was still `[ ]` in the todo when it landed.
- **E6 — the diagnostics reference is generated, drift-pinned, Pattern C.** `d340923` makes the E-code surface compiler-derived (the unique Belay win named in the wiki plan), retiring the wiki's placeholder page.
- **E7 — GRAMMAR §624 is a model honest-gaps statement.** "The honest gaps are exactly two" — a bounded, countable honesty claim over the composition rule, matching the ratified fixpoint amendment exactly.
- **E8 — decision-why provenance lives in the commit messages.** `36afcd4`'s message records the arithmetic-guard UNKNOWN caveat with its reasoning; `8cc05ca`'s records the refutation of the GRAMMAR note it replaces. The vault's decision ledger and the repo's commit record corroborate each other.

## Verdict

**Aligned with local drift.** 7 findings: 4 material, 3 minor. The drift is concentrated entirely in the landing week's *claims layer* — four places where the prose (site, README, AUDITS.md, the conformance row) points at artifacts that do not exist or do not say that — while the *mechanism layer* kept the doctrine: the laws land honestly, the secrets land honestly, the corpus asserts 146/146 (re-verified), the errors only grew, the owner ruled before or alongside every owner-owned item, and eight practices exceeded the doctrine outright. Nothing here is a silent security regression; the risk is that the launch page itself currently over-claims the enforcement machinery that would catch one. All four material findings are correctable in one day's batch, before the flip.

**The one correction for the owner:** the verdict-diff gate (F1). Land it before the flip or reword the site and README today — the falsification statement's second promise ("a guarantee breaks silently" fails the project) must not be introduced by a sentence asserting an enforcement mechanism that isn't built. It is the only finding whose fix touches the public falsification statement itself.

## Headline

**The mechanism kept the doctrine; the landing prose outran it** — four material findings, all in the claims layer (the verdict-diff gate asserted but unbuilt; the secrets arc undocumented in its own canonical docs; a governance record claimed as recorded but absent; a conformance row contradicting the landed fixpoint), against eight practices that exceeded the doctrine and a mechanism layer that drifted nowhere. 146/146 re-verified empirically during this audit.
### F1 — MATERIAL — The north-star enforcement claim is one gate ahead of the mechanism

- **Doctrine cite:** README line 154: "'No silent security regressions' is enforced by a
  verdict-diff gate, not by convention." site/index.html line 122: the safe-and-provable
  property is "Enforced by the verdict-diff gate over the pinned corpus." The falsifiable
  thesis names the verdict-diff gate as one of the three standing measurements.
- **Practice observed:** `.github/workflows/ci.yml:84-88` runs the pinned corpus — every
  verdict pinned, so *accidental* weakening is red. But the base→head verdict-diff job — the
  thing that catches a weakening *bundled with a regenerated pin* — does not exist. The
  project's own ledger says so: `todo-dec18.md` (vault, launch/) lists the verdict-diff gate
  as OPEN and calls it "highest priority… without it the retraction ledger is a convention."
  A PR that regenerates a `testdata/redteam/*.expect` file in the same commit passes CI today;
  the only guard on that path is the CONTRIBUTING house rule ("a verdict change is deliberate
  or it is a bug") — which is exactly the convention the README sentence forswears.
- **Drift assessment:** material. It touches the north star and one of the three measured
  thesis properties, in the two documents a public reader reads first, one day before the flip.
- **Corrective sketch:** either land the verdict-diff CI job (diff proof/test verdicts
  base→head over the corpus; fail on any weakening unless the diff carries a named
  soundness-retraction ledger entry plus its pinned test — the todo already specifies it) or,
  before the flip, reword README:154 and site:122 to the honest current state: "enforced by
  the pinned corpus in CI; the regeneration-diff gate is named follow-up." Do not flip with
  the sentence claiming a gate the tree does not contain.

### F2 — MATERIAL — The flip recipe as recorded does not scrub the personal email from the history's identity fields

- **Doctrine cite:** the owner's own recorded intent, vault
  `launch/versioning-public-launch.md:227` (FILTER RECIPE AMENDMENT, 2026-12-08): "the
  personal email leaves the entire public history, not just the current tree." Pre-flight item
  1 is the master blocker precisely because history is "the one irreversible choice."
- **Practice observed:** the recorded recipe amendment adds the gmail scrub to
  `--replace-text` (blob contents) and `--replace-message` (commit messages). Neither touches
  author/committer identity. Empirically: all 334 commits in this repo are authored
  `Dfg2 <contact@belay-lang.dev>` (scrubbed: personal email), and the proof-of-recipe filtered clone
  (`belay-public-prep`, HEAD 1d99718) carries the same author email on all 305 commits — plus
  one surviving commit-message occurrence of the gmail (commit aa3eab12, "license: Apache-2.0
  + NOTICE", message line 7). The Lane-1 verification ("content sweep 0 hits") swept blobs,
  not identity fields or messages.
- **Drift assessment:** material — privacy, the irreversible choice, and the flip is
  imminent (Dec 20 is the earliest target). Caveat recorded in fairness: the clone predates
  the 2026-12-08 amendment, so a re-run *would* fix the message occurrence — but nothing in
  the recorded recipe fixes the author/committer email on any commit.
- **Corrective sketch:** add an `--email-callback` (or a mailmap) step to the recipe so
  the private gmail (scrubbed: personal email) → `contact@belay-lang.dev` in `%an/%ae/%cn/%ce`; re-verify with a
  post-filter sweep of author/committer fields AND `%B` across all history (expect zero
  hits); and record the recipe as an executable artifact checked into the vault or
  `.redteam/public-launch/`, not as prose in a design note — the re-run is only as
  reproducible as its recording.

### F3 — MATERIAL — The secrets language surface is undocumented in the two canonical docs (SE-4 partially landed)

- **Doctrine cite:** P1 ("if a property is not stated [on the review surface], a reviewer
  cannot be asked to trust it"); the honest-limits pattern (every `[today]` row carries "One
  honest limit"; README line 41: "The table is the current surface"); RULES.md front matter
  ("the grammar is the truth" per CONTRIBUTING load order item 2); and the design note's own
  SE-4 scope: "docs: the GRAMMAR section, the README honest-limits line, the wiki page"
  (`.redteam/secrets-design.md` Increments).
- **Practice observed:** the secrets arc landed and is enforced — `secrets [...]` world
  declaration, `Secret<T>` anti-oracle, `E_SECRET_LEAK/MISSING/UNDECLARED`
  (`errors/errors.go:491-503`), five leak fixtures all green in the corpus. But:
  `docs/GRAMMAR.md` contains **no secrets section** (grep for `Secret<` / `secrets [`: zero
  hits; the only "secret" hit is the authcore MAC line 4681); the front-door "What works
  today" table (README lines 17–39) has **no secrets row** — the surface named in the status
  line ("the secrets arc (SE-1–2b) landed", line 11) and in the Deploy row (line 38) is
  absent from the table that claims to *be* the current surface. Only `docs/DIAGNOSTICS.md`
  (the three codes) and `docs/DEPLOY.md` (the unlock/systemd-creds story) carry it.
- **Drift assessment:** material. A language surface (a type, a world-declaration form, three
  diagnostic codes) exists in the checker but not in the canonical grammar or the front-door
  table. An agent reading GRAMMAR — the declared load-order truth — cannot learn
  `Secret<T>` exists; the honest-limits pattern, maintained everywhere else this week, has a
  hole exactly at the newest arc.
- **Corrective sketch:** land the SE-4 remainder: a `docs/GRAMMAR.md` § secrets section (the
  world-declaration grammar, `Secret<T>` anti-oracle semantics, the three codes and their
  next-moves, the human-only CLI boundary, and the honest limits already written in the
  design note's "Honest limits" block, which are excellent and should be lifted nearly
  verbatim), plus one README surface-table row: `Secrets | [today] | values never enter the
  value world; the store is the human's; at-rest protection targets the development-time
  agent and disk theft — a root-equivalent attacker on the serving host is out of scope of
  any at-rest scheme.`

### F4 — MINOR — Ruling 2's documentation deliverable is not visible where agents read exit codes

- **Doctrine cite:** the four rulings (owner, 2026-12-18, vault
  `versioning-public-launch.md:231`): ruling 2 records the E_PIN_ENSURES exit-2-at-pin vs
  exit-4-at-run divergence as INTENTIONAL — "different doors, different classifications" — a
  ruling whose point is that the divergence must be *documented*, not just excused. A1: a
  diagnostic an agent cannot interpret is a rejection the agent cannot use.
- **Practice observed:** `docs/DIAGNOSTICS.md:64` and :1288 list E_PIN_ENSURES with a single
  "Exit class: 4"; `docs/GRAMMAR.md:6210-6211` states exit 4 at run and the build door's
  fail-closed class; neither GRAMMAR, DIAGNOSTICS, nor SKILLS' exit table (SKILLS.md:574)
  states that `belay pin --update` failing the same check exits 2. The ruling lives in the
  vault; its repo-side sentence does not.
- **Drift assessment:** minor — the ruling itself is properly recorded with provenance; only
  its repo deliverable is incomplete.
- **Corrective sketch:** one sentence in the DIAGNOSTICS E_PIN_ENSURES row ("exit 2 when
  `pin --update` fails the same evaluation — check-class door; exit 4 at run — runtime door;
  intentional, different doors") and a matching cell in the SKILLS exit table.

### F5 — MINOR — The whole-binary zero-egress claim precedes the still-open telemetry audit

- **Doctrine cite:** the honest-claims discipline: a public claim should rest on its named
  evidence; the launch todo's telemetry audit ("what telemetry/ collects; confirm and
  publicly state the zero-egress local-store claim") is OPEN in `todo-dec18.md`.
- **Practice observed:** README line 100 claims the whole-binary property: "nothing in the
  binary dials out." The evidence in tree is package-scoped:
  `telemetry/egress_test.go:12-38` (`TestNoNetworkImports`) pins that the telemetry package
  imports nothing from `net` — strong for the package, but the README sentence is about the
  binary. No whole-binary audit artifact exists yet.
- **Drift assessment:** minor — the claim is almost certainly true and package-pinned, but
  the audit that would let it be said *on the audit's authority* has not run.
- **Corrective sketch:** run the telemetry audit (enumerate the binary's outbound paths:
  the foreign harness, the net foreign's out-of-process boundary, serve's listener —
  listener ≠ dialer, say so), record it in `.redteam/AUDITS.md`, and keep the README
  sentence — it will then rest on the named evidence.

### F6 — MINOR — Vault freshness: two todo boxes are open while the repo already landed their discipline

- **Doctrine cite:** the dissent lane's audit target (session 120): "do the documents match
  the vault? — in either direction." The vault is the authority; a stale vault is drift too.
- **Practice observed:** `todo-dec18.md` shows the telemetry audit and the supported-systems
  audit as open, but the repo landed the supported-systems *discipline* in a20303d:
  `docs/DEPLOY.md:8-12` makes the release smoke job the supported-systems evidence, with
  "built, untested" labels for anything unsmoked, and `release.yml` blocks the release
  fail-closed on a smoke failure. The repo is ahead of its own checklist.
- **Drift assessment:** minor, benign direction — but the open boxes will misdirect the next
  fresh agent into re-doing landed work.
- **Corrective sketch:** tick the supported-systems box pointing at `DEPLOY.md:8-12` +
  `release.yml` as the landed evidence; leave the telemetry audit open (F5) with the same
  pointer discipline once it runs.

---

## Governance audit (question 1) — PASS

- **Every material change was human-governed.** The week's owner-class events are all on
  record with dates and provenance: the L3 pre-launch ruling with all six design decisions
  ratified (`versioning-public-launch.md:229`, owner 2026-12-18, recorded the same day the
  L1→L3 chain landed: e3832ed → 548210c → 4adba5b → 36afcd4 → 8cc05ca); the fixpoint
  amendment (owner, 2026-12-18, recorded in the same todo entry — the GRAMMAR "grand-callee"
  wording was REFUTED and replaced, `docs/GRAMMAR.md:612-636`); the SECRETS hardening ruling
  (`.redteam/secrets-design.md:7,119`: "the owner caught the flaw (2026-12-08)", encryption
  at rest moved to v1-fundamental, recorded before SE-2a landed); the four rulings
  (`versioning-public-launch.md:231`, owner 2026-12-18); the launch-fit criteria ratified
  (owner, 2026-12-18) and shipped public same day (d5aae8c).
- **Grants:** the policy swap (e928122) executed under the pre-flight item 4 ruling
  (ratified 2026-12-07) — decision-why precedes the work. No grant landed anywhere this week
  (see G1: the shipped policy carries zero grants).
- **Retractions:** zero. `git diff 43b1d26..HEAD` on the GRAMMAR soundness-retraction
  section is empty; no claim got weaker (see G10).
- **Milestones:** no new milestone number was declared this week; the front-door status line
  (M44 / RUN-4) landed as part of the owner-directed editorial batch, whose shape was
  ratified in the pre-flight plan. Ruling 1 (the three-decision standing rule) was adopted
  by the owner and is now published in CONTRIBUTING.md — the doctrine is now load-bearing in
  the repo, not just the vault.

## Silence audit (question 2) — PASS with one hole (F3)

The honest-limits pattern held nearly everywhere it was exercised this week: install.sh's
four-state "honest caveats" header (loud pre-flip failure, Windows named follow-up, SHA256
gate); editors/README.md's per-surface status table (GitHub "recognized, full highlighting
needs the upstream linguist PR — a named follow-up"; Neovim/Helix/Zed "blocked on
tree-sitter-belay"); DEPLOY.md's loopback contract stated first ("because it decides
everything else") with the socat-sidecar trade documented, not hidden; the release workflow's
"built, untested" label; ci.yml's four numbered caveats; the conformance stage-1 scope
("direct callees only… transitive closure is future work") stated in the README row and the
GRAMMAR note; the Compatibility old-record bullet corrected by da69553 to name the reader,
not the writer. The one hole is F3 — the newest arc's surface row.

## Useful-constraints audit (question 3) — PASS

The week's constraints earn their places, and the project built the *measuring instrument*
for the rule itself: the vocabulary-only advisory (e3832ed, `check/contractclaim.go:344`) is
the mechanized useful-constraints rule — a law that binds functions but entails nothing
about any of them announces itself at check time, with the kata-4 quadrant pinned as corpus
fixtures (36afcd4). The conformance obligation has its corpus evidence (the four quadrants +
the fixpoint tests, `check/proof_fixpoint_test.go`, `check/law_conformance_test.go`). The
secrets anti-oracle has its five leak pins, verified green in my own corpus run: render,
print, error-embed, return, route-JSON. No dead-weight constraint was added; the L2 advisory
is the standing detector for the class. L7/L8 (law/contract stats — measuring decorative
count and binding coverage) remain the named next step and are correctly sequenced, not
silently dropped.

## Agent-first audit (question 4) — PASS

The week served the loop: docs/DIAGNOSTICS.md is generated and drift-pinned (Pattern C,
d340923) — every E-code with trigger, exit, and next-move, so the repair table is an
artifact, not folklore; the scaffold emits AGENTS.md/CLAUDE.md teaching the doctrine
(claims-on-signatures, the pin, secrets-are-the-human's, the verdict-diff discipline,
authority) with the golden fixture pinning template drift in CI (2cb6bc6); the VS Code
extension consumes the stable structured diagnostic surface with check-on-save (3246de0);
the issue templates ask for the repro fields an agent needs (build, snippet, expected vs
actual verdict, exit code); the fresh-agent onboarding test RAN and its findings were fixed
the same day (a0c0dbf) — measurement 1 of the ratified thesis, executed. The one
human-only surface added — the secrets CLI — is deliberate authority architecture, not
friction: the design note documents that the CLI is "a human-only convenience and a power,"
the boundary is taught to agents by the scaffold itself, and the enforcement layering is
stated (ciphertext + lane permissions + the anti-oracle). No new human-only friction that
agents pay for.

## Monotonicity audit (question 5) — PASS (see G10)

Three diagnostic codes added, zero removed or renamed; zero existing corpus expect files
modified; zero retraction-ledger changes; the law-conformance work only *strengthened*
(checking went from silent-pass quadrants to advisory/error); the old-record guarantee
strengthened (v1 replay pinned, future-version refusal now names the toolchain); the
milestone-label fix made the vocabulary self-consistent (M5b → M44 everywhere together).

## Maker-framing audit (question 6) — PASS

The week served the niche, not general-purpose ambition: the secrets story exists because
"the non-programmer maker needs secrets" (demand ratified from the owner's own need, design
note line 3); the law-conformance arc exists because "the language is based on the proof and
doing what the non-programmer is expecting" (owner's words, recorded verbatim as the ruling);
the installer/deploy arc serves the owner's own machines (the ci.yml caveat names the
self-hosted homelab runner as the known fix); the adoption layer (CI, community set,
editors) is explicitly the strategy scoreboard — the ratified launch-fit criteria state
adoption "is the scoreboard, never the thesis," and the thesis statement shipped unchanged.
The candidate-consumer discipline (no arc without a real project's demand) shows no signs of
erosion; adoption-gaps items remain named follow-ups, not opened arcs.

---

## Where the practice EXCEEDED the doctrine (drift in the good direction)

- **G1 — The shipped policy grants nothing.** The pre-flight asked for a "minimal
  demo-world policy"; the landing is stricter: `.belay-policy` ships with ZERO governed
  grants and says why ("grants are added by the human — the three-decision rule"), with the
  six-grant variant renamed and loudly labeled `.belay-policy.dev`. Governance made
  structural, not just documented. (e928122)
- **G2 — The secrets honest limits are written as threats, not marketing.** The design note
  states, up front: the CLI is "a human-only convenience and a power: anything that can
  invoke the CLI with the user's session can read a value"; the TPM option's residual ("any
  sufficiently privileged process on that machine can request the unseal"); and "a
  root-equivalent attacker on the serving host is a stronger threat no at-rest scheme fully
  addresses." The anti-oracle is called "the last layer, not the only one."
- **G3 — The owner's hands-on bug became permanent machine-checked regressions.** The owner
  reproduced the kata-4 silent pass personally; ruling 6 pinned the four quadrants as corpus
  fixtures AT L3-landing with strengthened expectations, and that is exactly what landed —
  the red-team doctrine (every attack is a regression test) applied to the owner's own
  finding.
- **G4 — The useful-constraints rule is now mechanized.** The spec rule ("a verb nobody
  uses is dead weight") became a check-time advisory with a pinned test — the doctrine
  moved from prose to compiler behavior.
- **G5 — Infrastructure config carries the honesty discipline.** ci.yml's header is
  literally titled "Honest caveats — state, not aspiration," including the known flake
  ticketed with a documented re-run response — the honesty thread extended to CI YAML.
- **G6 — The doctrine now propagates through the product.** Every `belay new` project
  ships AGENTS.md teaching P3, the pin discipline, the secrets boundary, and the authority
  rule — the philosophy outlives this repo by riding the scaffold.
- **G7 — The old-record pin is tamper-evident by construction.** da69553 pins v1 replay with
  hand-crafted literal record bytes "so a generator change cannot redefine what the
  already-shipped format means" — pin rigor beyond the mandate's letter.
- **G8 — The standing measurement ran.** The monthly fresh-agent onboarding test (thesis
  measurement 1) executed and produced same-day fixes; the falsifiable thesis is being
  measured, not just stated.
- **G9 — Self-consistency swept proactively.** The M5b→M44 milestone-label drift was found
  and fixed across usage text, toolchain stamp, golden fixture, and GRAMMAR manifest
  together, with REFERENCES regenerated.
- **G10 — Monotonicity held exactly.** Corpus re-run by this audit: 146/146 pass. Zero
  existing verdict pins changed, zero retractions, zero removed codes, five additive leak
  fixtures. The vocabulary grew freely and shrank not at all.

---

## Verdict: ALIGNED — with three material corrections, all pre-flip closeable

The doctrine is being lived, not performed: governance rulings were recorded with dates and
owner attribution before or alongside every owner-class change; monotonicity held exactly
under a week of the fastest building yet; the honest-limits pattern survived contact with
seven new surfaces; and the thesis's first standing measurement ran. The drift found is
concentrated in two shapes: **claims one gate ahead of mechanisms** (F1, F5) and **the newest
arc's documentation trailing its enforcement** (F3, F4) — plus one recipe gap in the
irreversible choice (F2). None is a silent security regression; all six are correctable
before the Dec 20 flip.

**The one correction to put in front of the owner:** fix the flip recipe's email scrub
(F2) — add the `--email-callback`/mailmap step so the private gmail (scrubbed: personal email) leaves the
author/committer identity of all 334 commits, re-verify with a post-filter sweep over
`%an/%ae/%cn/%ce` and every commit message, and check the recipe itself in as an executable
artifact. It is the only finding touching an irreversible choice, it contradicts the
owner's own recorded intent ("the personal email leaves the entire public history"), and
the window to fix it closes at the flip. Second place, by a step: reword or land the
verdict-diff gate claim (F1) so the north star's enforcement sentence matches the tree.
