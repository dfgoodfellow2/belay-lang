#!/usr/bin/env bash
# scripts/refilter.sh — the public-flip history filter (the re-filter recipe).
#
# The standing ruling (owner, 2026-12-18): at flip time, RE-RUN THE PROVEN
# RECIPE on the final tree — the filtered clone (belay-public-prep) stays the
# proof-of-recipe, never the source of truth. Per the recorded amendment
# (vault launch/versioning-public-launch.md, 2026-12-19) this recipe is an
# executable artifact checked into the repo at landing, not prose in a design
# note — the re-run is only as reproducible as its recording (pass13 F2).
#
# PROVENANCE — RECOVERED (structured), OWNER-CONFIRMED 2026-12-19 (see below):
#   * Recovered from the RATIFIED rulings in the vault
#     projects/belay/launch/versioning-public-launch.md:
#       - Option B (git filter-repo) ratified 2026-12-07; the .redteam AUDIT
#         CORPUS STAYS PUBLIC (corrected scope) — only personal paths, the
#         vault path, owner characterization, raw session transcripts, and
#         the desk-drawer process files leave history.
#       - FILTER RECIPE AMENDMENT 2026-12-08: --replace-text AND
#         --replace-message gain: contact@belay-lang.dev ==> contact@belay-lang.dev
#         ("the personal email leaves the entire public history, not just the
#         current tree").
#       - IDENTITY SCRUB ruling 2026-12-19: an --email-callback/mailmap step
#         maps contact@belay-lang.dev → contact@belay-lang.dev across
#         %an/%ae/%cn/%ce (author/committer identity), swept post-filter.
#       - IDENTITY ruling 2026-12-19 (owner + the delegated name choice):
#         every commit identity maps to "The Belay Authors
#         <contact@belay-lang.dev>" — human and agent alike; agent@belay.local
#         → contact@belay-lang.dev too. One uniform public identity (see
#         .mailmap, the checked-in record of the same mapping).
#       - Four rulings 2026-12-18: re-run on the final tree at flip time;
#         commit-map preservation so the authority record's hash citations
#         stay resolvable; push the FILTERED history fresh (GitHub never
#         holds pre-filter objects).
#     The Dec-7 execution's own artifacts (belay-public-prep/.git/filter-repo/
#     commit-map, 307 lines; ref-map: main→main; suboptimal-issues) prove the
#     mechanism: 306→306 commits preserved, main rewritten in place.
#   * NOT recoverable: the exact Dec-7 command line was never recorded
#     (.git/filter-repo/already_ran holds only the --force notice). The
#     invocation below is the reconstruction from the rulings above.
#   * MECHANISM-VERIFIED (2026-12-19 smoke run on a throwaway clone of this
#     repo, WORK=/tmp/opencode/belay-refilter-smoke, nothing pushed): the
#     filter ran clean — 364→364 commits preserved, identity fields/messages/
#     blob pickaxe/removal sweeps all zero, EXCEPT the tree sweep's expected
#     OWNER-CALL on sitegen's github.com/dfgoodfellow2/belay-lang (since
#     RULED public by nature, 2026-12-19 — see the sitegen exemption below).
#   * OWNER-CONFIRMED 2026-12-19 (the lists reviewed via refilter-review.md —
#     vault projects/belay/launch/refilter-review.md; the rulings above):
#       (1) the --path removal list is CONFIRMED to match the ratified
#           desk-drawer list;
#       (2) the replace-text expressions are CONFIRMED — personal paths and
#           the vault are handled by SUBSTITUTION (/home/.../Obsidian →
#           ~/vault-redacted, /home/.../ → ~/), not deletion;
#       (3) the author NAME is RULED: every commit identity maps to
#           "The Belay Authors" (human and agent alike) — the delegated name
#           choice; agent@belay.local → contact@belay-lang.dev too.

set -euo pipefail

# ── Guard: owner confirmation ──────────────────────────────────────────────
# CONFIRMED 2026-12-19 (owner; vault projects/belay/launch/refilter-review.md):
# the removal list, the substitution expressions, and the author-name mapping
# are all ratified, so the default is now confirmed (RECIPE_OWNER_CONFIRMED=1).
# The check below only trips if the operator explicitly overrides the flag to
# a non-1 value — the recipe rewrites irreversible history, so an explicit
# opt-out remains the one hard stop.
if [[ "${RECIPE_OWNER_CONFIRMED:-1}" != "1" ]]; then
  echo "REFUSING to run: RECIPE_OWNER_CONFIRMED is not 1." >&2
  echo "The recipe was owner-confirmed 2026-12-19 (vault" >&2
  echo "projects/belay/launch/refilter-review.md). Unset the override, or set" >&2
  echo "RECIPE_OWNER_CONFIRMED=1 explicitly, to proceed." >&2
  exit 2
fi

SRC_REPO="${1:?usage: $0 <path-to-source-repo>}"
WORK="${WORK:-/tmp/opencode/belay-refilter}"

command -v git-filter-repo >/dev/null 2>&1 || {
  echo "git-filter-repo is required (pip install git-filter-repo)" >&2; exit 2; }

# ── 0. Work on a FRESH CLONE. Never the original. Never force-push pre-filter
#      objects to any remote GitHub holds — the filtered history is pushed
#      fresh to the public repo (push is an explicit owner step at the end). ──
rm -rf "$WORK"
git clone --no-local "$SRC_REPO" "$WORK/clone"
# ── 0a. The fresh clone carries the public identity BY CONSTRUCTION ──
# The 2026-12-19 identity ruling: every commit identity is "The Belay Authors
# <contact@belay-lang.dev>". The EXECUTED TRAP (the first flip): post-filter
# commits made inside the filtered clone — the commit-map archival step —
# picked up the MACHINE's default git identity, and the public tip 7ccdede
# carried Dfg2 <contact@belay-lang.dev> until the re-projection. The filter's
# callbacks only rewrite EXISTING history; they cannot govern commits the
# operator makes afterwards. Setting user.name/user.email on the clone itself
# means ANY post-filter commit carries the public identity, not the machine's.
git -C "$WORK/clone" config user.name "The Belay Authors"
git -C "$WORK/clone" config user.email "contact@belay-lang.dev"
cd "$WORK/clone"

COMMITS_BEFORE="$(git rev-list --all --count)"
git log --all --format='%an%n%ae%n%cn%n%ce' | sort -u > "$WORK/identities-before.txt"

# ── 1. The replace-text rules (blob contents) and replace-message rules
#      (commit messages — content removal alone does not touch messages).
#      The gmail line is the RECORDED 2026-12-08 amendment, verbatim. The
#      path lines are the consolidation scrub conventions [OWNER-CONFIRM (2)]. ──
cat > "$WORK/replace-rules.txt" <<'RULES'
***REMOVED***
contact@belay-lang.dev==>contact@belay-lang.dev
***REMOVED***
~/vault-redacted==>~/vault-redacted
~/==>~/
RULES
# The repo's own GitHub URL (github.com/dfgoodfellow2/belay-lang, sitegen)
# is RULED public by nature (2026-12-19) — no replace rule, the tree sweep
# exempts it (see step 5). AMENDED 2026-12-21 (owner ruled): the raw-content
# URL form raw.githubusercontent.com/dfgoodfellow2/belay-lang joins the
# exemption (the install page's curl command is the case). Personal
# paths/vault are substitution, not deletion.
cp "$WORK/replace-rules.txt" "$WORK/replace-message-rules.txt"

# ── 2. The identity scrub (the 2026-12-19 rulings): every commit identity
#      maps to "The Belay Authors <contact@belay-lang.dev>" — human and agent
#      alike. The email callback covers author+committer emails (the private
#      gmail and the agent-local email); the name callback covers the author/
#      committer names (Dfg2/dfgoodfellow2 and the agent identity). ──
EMAIL_CALLBACK='return b"contact@belay-lang.dev" if email in (b"contact@belay-lang.dev", b"agent@belay.local") else email'
NAME_CALLBACK='return b"The Belay Authors" if name in (b"Dfg2", b"dfgoodfellow2", b"agent:implementation-specialist") else name'

# ── 3. The path removals: the desk-drawer process files with no teaching
#      value, per the ratified corrected scope [OWNER-CONFIRM (1)]. These are
#      the paths the ratified list names, as they exist in history. The
#      .redteam audit corpus STAYS (the moat; the corrected scope) — its
#      content is handled by the replace rules, not by removal. ──
REMOVALS=(
  --invert-paths
  --path README.draft.md
  --path .redteam/lead-architect-brief-2026-11-28.md
  --path .redteam/agent-review-handoff.md
  --path .redteam/learning-katas.draft.md
  --path .redteam/FREE-MODEL-ANALYSIS-INDEX.md
)

# ── 4. The filter itself. --sensitive-data-removal stops on signs of leftover
#      sensitive data (fail loud beats silent best-effort). ──
git filter-repo \
  --replace-text "$WORK/replace-rules.txt" \
  --replace-message "$WORK/replace-message-rules.txt" \
  --email-callback "$EMAIL_CALLBACK" \
  --name-callback "$NAME_CALLBACK" \
  --sensitive-data-removal \
  "${REMOVALS[@]}"

# ── 5. The post-filter verification sweep (the pass13 F2 corrective sketch:
#      re-verify with a sweep of author/committer fields AND %B across all
#      history — expect ZERO hits). Every check fails loud. ──
COMMITS_AFTER="$(git rev-list --all --count)"
echo "commits: before=$COMMITS_BEFORE after=$COMMITS_AFTER"
[[ "$COMMITS_BEFORE" == "$COMMITS_AFTER" ]] || {
  echo "FAIL: the commit count changed — the filter dropped history." >&2; exit 1; }

git log --all --format='%an%n%ae%n%cn%n%ce' | sort -u > "$WORK/identities-after.txt"
if grep -qE 'dfgoodfellow2@gmail\.com|dfgoodfellow2|Dfg2|agent@belay\.local' "$WORK/identities-after.txt"; then
  echo "FAIL: a private identity survives in %an/%ae/%cn/%ce (above)." >&2
  grep -nE 'dfgoodfellow2@gmail\.com|dfgoodfellow2|Dfg2|agent@belay\.local' "$WORK/identities-after.txt" >&2
  exit 1
fi
echo "identity fields: clean ($(wc -l < "$WORK/identities-after.txt") distinct identities — The Belay Authors only)"

if git log --all --format=%B | grep -q 'contact@belay-lang.dev'; then
  echo "FAIL: the private gmail survives in commit messages." >&2; exit 1; fi
echo "commit messages: clean"

if [[ -n "$(git log --all -S'contact@belay-lang.dev' --format=%H)" ]]; then
  echo "FAIL: the private gmail survives in blob contents (pickaxe hits above)." >&2; exit 1; fi
echo "blob contents (pickaxe): clean"

if [[ -n "$(git log --all --diff-filter=A --name-only --format= | grep -E 'lead-architect-brief|agent-review-handoff|learning-katas|FREE-MODEL-ANALYSIS-INDEX|README\.draft\.md' || true)" ]]; then
  echo "FAIL: a desk-drawer path survived the removal list (above)." >&2; exit 1; fi
echo "removed-path sweep: clean"

# The tree sweep. One class is RULED public (2026-12-19): the repo's OWN
# GitHub URL github.com/dfgoodfellow2/belay-lang (sitegen) — public by nature
# (the owner's coordinates ruling), the same exception as scrub-scan.sh's P2.
# AMENDED 2026-12-21 (owner ruled): the raw-content URL form
# raw.githubusercontent.com/dfgoodfellow2/belay-lang joins the exemption —
# the install page's curl command (sitegen/templates/install.html:19) served
# the public repo's files and the tree sweep FAILED on it. Both forms are
# exempt; a bare dfgoodfellow2 outside them still fails loud.
# The scan-definition artifacts (scripts/, .mailmap, .github/workflows/) carry
# the private strings by design to define the sweep, so they are OUT of the
# sweep — same as scrub-scan.sh's surface rule. Anything else still fails loud.
SURVIVING_USERNAME="$(git grep -n 'dfgoodfellow2' HEAD -- ':!scripts' ':!.mailmap' ':!.github/workflows' \
  | grep -v -e 'github\.com/dfgoodfellow2/belay-lang' \
            -e 'raw\.githubusercontent\.com/dfgoodfellow2/belay-lang' || true)"
if [[ -n "$SURVIVING_USERNAME" ]]; then
  echo "FAIL: the private username survives in the filtered tree (above; outside" >&2
  echo "      the scan-exempt recipe artifacts and the exempt public repo URL)." >&2
  printf '%s\n' "$SURVIVING_USERNAME" >&2
  exit 1
fi
echo "tree sweep: clean (the public repo URL github.com/dfgoodfellow2/belay-lang and its raw.githubusercontent.com form are the ruled exemptions)"

echo "sweep: run 'go build ./... && go test -count=1 ./...' in $WORK/clone before the flip — the filtered tree must stay green."

# ── 6. Preserve the commit-map (old-SHA → new-SHA) so the authority record's
#      hash citations stay resolvable — archived per the 2026-12-07 ruling
#      (the Dec-7 map lives in the vault: launch/commit-map-2026-12-07). ──
MAP="$(date -u +%Y-%m-%d)"
cp .git/filter-repo/commit-map "$WORK/clone-commit-map-$MAP"
echo "commit-map archived at $WORK/clone-commit-map-$MAP — copy into the vault and .redteam/public-launch/."

# ── 7. The push is an explicit OWNER step, on the filtered clone only. ──
cat <<EOF

NEXT (owner, manual — this script does not push):
  cd $WORK/clone
  git remote add public git@github.com:<public-org>/belay-lang.git
  git push public --all          # FRESH history; never force-push pre-filter objects
  then re-run scripts/scrub-scan.sh inside the clone — it must be green.
EOF
