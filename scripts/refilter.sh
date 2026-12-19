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
# PROVENANCE — RECOVERED (structured), OWNER-CONFIRM REQUIRED before execution:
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
#     OWNER-CALL: sitegen hardcodes github.com/dfgoodfellow2/belay-lang (the
#     private username in the repo's own URLs; public coordinates unruled).
#   * OWNER-CONFIRM REQUIRED (flagged, do not execute until confirmed):
#       (1) the literal --path removal list below is reconstructed from the
#           vault's category ruling + the paths found in history; the owner
#           should confirm it matches the ratified desk-drawer list;
#       (2) the replace-text expressions beyond the recorded gmail line are
#           the Dec-19 consolidation scrub conventions (vault
#           .redteam-retired staging, consolidation-exceptions.md: the
#           /home/Obsidian → ~/vault-redacted and /home/ → ~/ substitutions);
#       (3) the author NAME: the recorded ruling maps the EMAIL only, so
#           Dfg2 stays Dfg2 below; whether commit author names become
#           "The Belay Authors" (the LICENSE ruling) is UNRULED — owner call.
#           (agent@belay.local, one commit's agent-local identity, is likewise
#           unmapped — owner call whether it needs mapping.)

set -euo pipefail

# ── Guard: owner confirmation must be explicit ──────────────────────────────
if [[ "${RECIPE_OWNER_CONFIRMED:-0}" != "1" ]]; then
  echo "REFUSING to run: RECIPE_OWNER_CONFIRMED=1 is required." >&2
  echo "The three OWNER-CONFIRM items in this file's header are pending." >&2
  echo "This is the guard, not a bug: the recipe rewrites the irreversible" >&2
  echo "choice (history) and its removal lists are not yet owner-ratified." >&2
  exit 2
fi

SRC_REPO="${1:?usage: RECIPE_OWNER_CONFIRMED=1 $0 <path-to-source-repo>}"
WORK="${WORK:-/tmp/opencode/belay-refilter}"

command -v git-filter-repo >/dev/null 2>&1 || {
  echo "git-filter-repo is required (pip install git-filter-repo)" >&2; exit 2; }

# ── 0. Work on a FRESH CLONE. Never the original. Never force-push pre-filter
#      objects to any remote GitHub holds — the filtered history is pushed
#      fresh to the public repo (push is an explicit owner step at the end). ──
rm -rf "$WORK"
git clone --no-local "$SRC_REPO" "$WORK/clone"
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
# The repo's own GitHub URL carries the private username (sitegen hardcodes
# it) — the PUBLIC repo coordinates are UNRULED (owner call). Uncomment and
# fill once ruled; until then the tree sweep blocks green naming the hits.
# github.com/dfgoodfellow2/belay-lang==><PUBLIC-REPO-URL>
cp "$WORK/replace-rules.txt" "$WORK/replace-message-rules.txt"

# ── 2. The identity scrub (the 2026-12-19 ruling): the private gmail leaves
#      %an/%ae/%cn/%ce. The email callback covers author+committer emails;
#      the name callback is a belt-and-braces sweep in case the gmail was
#      ever committed as a NAME. Names themselves (Dfg2) are unchanged —
#      mapping them is the unruled owner call [OWNER-CONFIRM (3)]. ──
EMAIL_CALLBACK='return b"contact@belay-lang.dev" if email == b"contact@belay-lang.dev" else email'
NAME_CALLBACK='return b"contact@belay-lang.dev" if b"contact@belay-lang.dev" in name else name'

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
if grep -q 'contact@belay-lang.dev' "$WORK/identities-after.txt"; then
  echo "FAIL: the private gmail survives in %an/%ae/%cn/%ce (above)." >&2; exit 1; fi
echo "identity fields: clean ($(wc -l < "$WORK/identities-after.txt") distinct identities remain)"

if git log --all --format=%B | grep -q 'contact@belay-lang.dev'; then
  echo "FAIL: the private gmail survives in commit messages." >&2; exit 1; fi
echo "commit messages: clean"

if [[ -n "$(git log --all -S'contact@belay-lang.dev' --format=%H)" ]]; then
  echo "FAIL: the private gmail survives in blob contents (pickaxe hits above)." >&2; exit 1; fi
echo "blob contents (pickaxe): clean"

if [[ -n "$(git log --all --diff-filter=A --name-only --format= | grep -E 'lead-architect-brief|agent-review-handoff|learning-katas|FREE-MODEL-ANALYSIS-INDEX|README\.draft\.md' || true)" ]]; then
  echo "FAIL: a desk-drawer path survived the removal list (above)." >&2; exit 1; fi
echo "removed-path sweep: clean"

# The tree sweep knows one legitimate-shape-but-unruled class: the repo's OWN
# GitHub URL carries the private username in sitegen (the public repo
# coordinates are an owner call, unruled as of 2026-12-19). It blocks green
# like everything else, but names its own fix.
if git grep -n 'github.com/dfgoodfellow2/belay-lang' HEAD -- ':!scripts' ':!.mailmap' >/dev/null 2>&1; then
  echo "OWNER-CALL (blocks green): the repo's own GitHub URL carries the private" >&2
  echo "  username — sitegen hardcodes github.com/dfgoodfellow2/belay-lang:" >&2
  git grep -n 'github.com/dfgoodfellow2/belay-lang' HEAD -- ':!scripts' ':!.mailmap' >&2
  echo "  Fix: once the owner rules the public repo coordinates, add a replace" >&2
  echo "  rule 'github.com/dfgoodfellow2/belay-lang==><PUBLIC-REPO-URL>' to the" >&2
  echo "  rules file in step 1 (placeholder already there, commented out)." >&2
  SWEEP_OWNER_CALL=1
fi
if git grep -n 'dfgoodfellow2' HEAD -- ':!scripts' ':!.mailmap' >/dev/null 2>&1; then
  echo "FAIL: the private username survives in the filtered tree (above; outside" >&2
  echo "      the scan-exempt recipe artifacts)." >&2; exit 1; fi
echo "tree sweep: clean"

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
