# Infrastructure finding: the scrub-gate, the identity-audit, and the recovered recipe

Landing note for the two gates and the re-filter recipe artifact
(`scripts/refilter.sh`), written by the implementation lane 2026-12-19. The
work is the enforcement half of two prior findings — pass12 #7 (the wiki sync
publishes first and verifies never) and pass13 F2 (the flip recipe did not
scrub the personal email from history's identity fields).

## F1 — the SCRUB flag mechanism

The SCRUB flags are **verdict-column tokens in the consolidation/disposition
map**, whose flag legend defines them:

- `SCRUB` = personal absolute path present; scrub before any public exposure.
- `PRIVATE-PATH` = personal path present but file is vault-bound, never published.
- `JUDGMENT-NEEDED` = unresolved conflict.
- `HAZARD` = planted secret / symlink outside fixture root / fake `/etc/passwd`.

In the map they read like `c1-identity-design.md → REPO → … → bold-SCRUB` —
the verdict token is the word SCRUB (or PRIVATE-PATH / JUDGMENT-NEEDED)
wrapped in bold markdown markers. A mirrored file carrying any of those
tokens (or an inline HTML-comment SCRUB marker) is flagged material and fails
the gate; a recorded clean disposition (the same tokens with a `-CLEARED`
suffix) passes. Bare prose mentions of the word "SCRUB" (findings text
discussing this very gate) are NOT markers — pinning the token forms is what
makes the gate mechanical instead of a false-positive-prone bare grep.

**Important:** the disposition map is NOT at commit `1a07a88` in the repo.
`git ls-tree 1a07a88` contains no map file; the checklist the wiki.yml caveat
(c) points at ("the scrub list in the consolidation/disposition map
(1a07a88)") lives outside the repo, in the retired staging tree
`~/Projects/.redteam-retired/belay-public-prep-staging-2026-12-19/consolidation-map.md`
(and its exceptions file). The scrub-gate does not depend on the map being in
the repo — it pins the legend's token forms and the identity patterns directly
in `scripts/scrub-scan.sh` — but the checklist itself is not a committed
artifact. Owner call: check the map in, or accept the scanner's inline
definition as the canonical list.

## F2 — the re-filter recipe: provenance

The recipe was NOT checked in before this lane (no `scripts/` existed),
despite the 2026-12-19 amendment recording that it must be ("the recipe is
checked into the repo as an executable artifact (scripts/) at landing"). It
was recovered structurally and is now `scripts/refilter.sh`.

- **RECOVERED (structured):** from the RATIFIED rulings in the vault
  `launch/versioning-public-launch.md` — Option B (git filter-repo)
  2026-12-07 with the corrected scope (the `.redteam` audit corpus stays
  public; only personal paths, the vault path, owner characterization, raw
  transcripts, and the desk-drawer process files leave history); the
  2026-12-08 FILTER RECIPE AMENDMENT (`<private-gmail> ==>
  contact@belay-lang.dev` in `--replace-text` AND `--replace-message`); the
  2026-12-19 IDENTITY SCRUB ruling (`--email-callback`/mailmap across
  `%an/%ae/%cn/%ce`, swept post-filter); the 2026-12-18 four rulings
  (re-run on the final tree at flip time; commit-map preservation; push the
  filtered history fresh). The Dec-7 execution's own artifacts
  (`belay-public-prep/.git/filter-repo/commit-map`, 307 lines) prove the
  mechanism. The exact Dec-7 command line was never recorded anywhere —
  the script is the reconstruction.
- **MECHANISM-VERIFIED:** a smoke run on a throwaway clone of this repo
  (`WORK=/tmp/opencode/belay-refilter-smoke`, nothing pushed) ran clean —
  364→364 commits preserved, identity fields / commit messages / blob
  pickaxe / removed-path sweeps all zero, except one expected owner-call
  (below).
- **OWNER-CONFIRM PENDING** (the script refuses to run without
  `RECIPE_OWNER_CONFIRMED=1`): (1) the literal `--path` removal list
  (reconstructed from the ruling + history paths); (2) the path-substitution
  expressions (the Dec-19 consolidation conventions `/home/.../Obsidian →
  ~/vault-redacted`, `/home/.../ → ~/`); (3) the author NAME mapping (the
  ruling maps the EMAIL only — `Dfg2` stays `Dfg2`; whether commit author
  names become "The Belay Authors" per the LICENSE ruling is unruled).

## F3 — the 8-hit landing-red list (the pre-flip scrub work list)

`scripts/scrub-scan.sh` is RED on the current tree; these are the hits the
flip blocks on (file:line, pattern ids; P1 = the private gmail, P2 = the
username, P3 = the home path):

1. `.redteam/findings-philosophy-pass13.md:135` — P1,P2 (quotes the private identity)
2. `.redteam/findings-philosophy-pass13.md:145` — P1,P2 (quotes it again)
3. `.redteam/findings-philosophy-pass13.md:378` — P1,P2 (the F2 corrective sketch quotes it)
4. `.redteam/findings-security-pass13-lawfixpoint.md:21` — P2,P3 (z3 bin path in a probe transcript)
5. `.redteam/p12/goprobe/net_test.go:92` — P2,P3 (hardcoded `/home/.../cmd/belay-net` build path)
6. `.redteam/fixtures/waves/w3-03/fs/data/link_out.symlink-note.txt:1` — P2,P3 (the owner-flagged deliberate exception: symlink target is metadata)
7. `docs/HISTORY.md:3753` — P2,P3 (vault path in the milestone log)
8. `docs/HISTORY.md:3755` — P2,P3 (vault path in the milestone log)

Hits 1–3 are the pass13 findings document quoting the identity *in prose
about scrubbing it* — publishing that prose re-attaches the exact identity
the filter removes. Hit 6 is the one the consolidation-exceptions file
already flagged for the owner ("Deliberate exception … Scrubbing it would
violate the required note text"). Hits 7–8 are the Lane-2 HISTORY.md move
that landed with vault paths intact, contradicting the "scrub + hazard
applied" claim at `1a07a88`. The gate fails on all eight until they are
scrubbed or owner-ratified; the flip requires this gate green.

## F4 — OWNER CALL: the repo's own URL carries the private username

`sitegen/` hardcodes `github.com/<private-username>/belay-lang` in several places
(`sitegen/content.go`, `sitegen/markdown.go`, `sitegen/pages.go`,
`sitegen/templates/install.html`). The public repo coordinates are UNRULED,
so the recipe leaves a commented replace-rule placeholder and the refilter
tree sweep blocks green naming the hits. Owner call: rule the public repo
URL, fill the placeholder, and the sweep clears. This is outside the
scrub-gate surface (Go source, not the mirror), but it IS in the public tree
at flip.

## F5 — the recipe artifacts must carry the private strings (post-flip reach)

`scripts/refilter.sh`, `scripts/scrub-scan.sh`, and `.mailmap` contain the
private strings by design — the recipe can only define the mapping it scrubs
by spelling the source string out, and the scanner can only find it by
pinning the pattern. They are OUT of the scrub-gate surface for that reason.
But the flip-time re-filter's content replace is blanket: it will reach the
recipe/scan artifacts and rewrite their literals. Owner call, before the
flip: either (a) accept that — the recipe is then provenance of how the flip
was done, not a re-runnable tool, and the identity-audit stays green because
the literals are gone; or (b) exclude `scripts/` and `.mailmap` from the
content replace, in which case the identity-audit's pickaxe/message sweeps
must also exclude them or they are permanently red in the public repo. Either
is coherent; the audit is expected to flag them unless the owner picks (a).

## `.mailmap` — display-only caveat

`.mailmap` is committed as the readable record of the identity mapping
(`<private-gmail>` → `contact@belay-lang.dev`). It changes git
DISPLAY only — raw `%ae/%ce` fields are untouched until the filter rewrites
history. The identity-audit deliberately reads the RAW fields, so it cannot
be fooled by the mailmap.
