#!/usr/bin/env bash
# scripts/project-public.sh — the full projection loop as one command.
#
# The loop the owner executed manually on 2026-12-07/19, automated end to end:
#   pre-flight → backup → refilter → gates in the clone → scrub-scan →
#   commit-map archival (+ the automated vault copy) →
#   (optional, EXPLICIT) push → (optional, EXPLICIT) tag.
#
# THE THREE-REPO TOPOLOGY (2026-12-21): three repos, two roles. The
# unfiltered history is sanctioned in exactly two places — the private
# working repo (this checkout) and the PRIVATE mirror repo (`origin` in
# the working repo's remote naming) — and nowhere else. The third repo is
# the public projection (belay-lang, `public` in the working repo's remote
# naming), which receives only FILTERED objects. The private mirror closes
# the single-copy risk: if this machine loses the working repo, the full
# unfiltered history (private identities included) survives on GitHub,
# PRIVATE by repo setting.
#
# THE MIRROR'S COORDINATES ARE NOT IN THIS FILE (2026-12-21): the private
# mirror's URL lives in the owner's local git config (belay.privateRemote)
# or the PRIVATE_REMOTE env — the committed script carries no private-repo
# information, so no projection can publish it. Without the config, phase 0
# prints a one-line note and continues (the backup is fail-soft by the
# recorded decision).
#
# THE PRE-FLIGHT (phase 0-pre, BEFORE the backup): the projection ships
# COMMITS, not working-tree edits — and MAIN's tip, not a branch's. Two
# fail-closed checks. (1) The dirty-tree check: uncommitted changes in the
# source repo REFUSE the run (exit 2) — the executed trap this closes is the
# 2026-12-21 manual refs-regen that sat uncommitted while a projection ran
# and silently didn't ship. --allow-dirty is the deliberate case: the dirty
# paths print and the run continues. (2) The branch check (2026-12-24): local
# branches carrying commits not in main REFUSE the run (exit 2) — the
# projection ships MAIN's tip and only main's tip, so an unmerged branch's
# work silently does not ship (the 2026-12-24 lesson: the record-surface arc
# sat unmerged on a design branch and missed the release). The refusal names
# every unmerged branch and its ahead count with the ff-merge command.
# --allow-unmerged is the deliberate case: the unmerged branches print and
# the run continues (e.g. a superseded design branch whose work landed
# another way). The HEAD check is a WARNING, not a refusal: the projection
# ships whatever HEAD is, so a detached HEAD or a branch other than `main`
# (the projection's default expectation) is named loudly and the run
# continues — the branch choice is the owner's.
#
# THE STANDING INVARIANT, restated for the topology: the PUBLIC repo never
# holds pre-filter objects. Every phase works on the freshly filtered clone
# that scripts/refilter.sh produces; the source repo is only ever read (via a
# --no-local clone inside refilter) — except by the backup phase, which pushes
# the SOURCE's own branch to the PRIVATE mirror URL explicitly. The push
# happens ONLY when the owner passes --push — the owner's flag is the only
# path to the public push, and the force-push lands the FILTERED history
# fresh.
#
# Fail-closed: every phase aborts the run on failure, naming the phase. There
# is no partial projection — either the loop reaches the ready state or it
# stops with the failing phase printed. ONE deliberate exception: phase 0
# (the backup) is FAIL-SOFT — a failed backup WARNS LOUDLY and the projection
# continues. The decision, recorded 2026-12-21: the backup is the safety net,
# but the projection's purpose is the public push, and a failed backup must
# not block it — it must be LOUD instead (the boxed warning prints, and the
# mirror's staleness is visible in the output). Every other phase stays
# fail-closed.
#
# CONTRACT:
#   Usage: scripts/project-public.sh <path-to-source-repo> [--push] [--tag vX.Y.Z] [--skip-tests] [--allow-dirty] [--allow-unmerged]
#
#   Phase 0-pre the pre-flight — BEFORE the backup. The dirty-tree check:
#                            uncommitted changes in the source repo REFUSE
#                            the run (exit 2) — the projection ships COMMITS,
#                            not working-tree edits. --allow-dirty prints the
#                            dirty paths and continues (the deliberate case).
#                            The branch check: local branches carrying
#                            commits not in main REFUSE the run (exit 2) —
#                            the projection ships MAIN's tip and only main's
#                            tip; every unmerged branch and its ahead count
#                            is named. --allow-unmerged prints the unmerged
#                            branches and continues (the deliberate case).
#                            The HEAD check: detached HEAD or a branch other
#                            than main → loud WARNING (the branch/HEAD
#                            named), the run continues.
#   Phase 0  the backup    — the SOURCE repo's main pushed (plain, non-force)
#                            to the PRIVATE mirror (PRIVATE_REMOTE env / git
#                            config belay.privateRemote) BEFORE anything
#                            else, so the private mirror always holds the
#                            newest unfiltered history even if the
#                            projection aborts. If neither is configured,
#                            a one-line note prints and the run continues.
#                            FAIL-SOFT: failure warns loudly and the run
#                            continues (the recorded decision — see above).
#   Phase 1  the filter     — scripts/refilter.sh "$SRC" (the clone, the
#                            filter, all sweeps, the clone identity). Fail → abort.
#   Phase 2  the gates      — go build ./... && go test -count=1 -timeout 30m ./...
#                            in the clone (the backend needs the timeout).
#                            --skip-tests skips the TEST phase for smoke
#                            purposes ONLY — a loud warning prints; the build
#                            never skips. Fail → abort.
#   Phase 3  the scrub      — scripts/scrub-scan.sh inside the clone must be
#                            green (EXIT=0). Fail → abort.
#   Phase 4  the commit-map — archive the filter's commit-map into
#                            .redteam/public-launch/ in the clone, commit it,
#                            then copy it into the vault:
#                            $BELAY_VAULT/projects/belay/launch/commit-map-<date>.txt
#                            (the date from the map's own filename). The
#                            vault copy is FAIL-SOFT: absent/unwritable vault
#                            → loud warning and the run continues (the repo
#                            copy already exists in the clone). The clone's
#                            identity (set by refilter) is verified
#                            to be "The Belay Authors" first; abort if not.
#   Phase 5  the push       — EXPLICIT ONLY. Without --push: the exact owner
#                            commands are printed and the script exits 0 —
#                            "the projection is ready — the push is yours."
#                            With --push: force-push to the public remote
#                            (PUBLIC_REMOTE env, default the ruled coordinates).
#   Phase 6  the tag        — only with --tag vX.Y.Z: annotated tag + forced
#                            tag push (the projection replaces it). Without
#                            the flag: skipped entirely.
#
# Env:
#   WORK           scratch root for refilter's clone
#                  (default /tmp/opencode/belay-refilter — refilter's default)
#   PUBLIC_REMOTE  the push coordinates with --push
#                  (default git@github.com:dfgoodfellow2/belay-lang.git)
#   PRIVATE_REMOTE the backup target — the private mirror's URL. Resolution
#                  order: this env var, then the owner's local git config
#                  (belay.privateRemote). NO default URL is committed — if
#                  neither is set, phase 0 prints a one-line note and the
#                  projection continues (the backup is fail-soft).
#   BELAY_VAULT    the vault root for the phase-4 commit-map archival
#                  (default ~/Obsidian/Brain). Absent/unwritable → the vault
#                  copy is skipped with a loud warning (fail-soft).

set -euo pipefail

# ── the failing phase is always named ────────────────────────────────────────
PHASE="argument parsing"
trap '[[ -n "${PHASE:-}" ]] && {
  echo "ABORT: phase [${PHASE}] failed — nothing was pushed (the projection is fail-closed)." >&2;
}' ERR

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SRC=""
DO_PUSH=0
TAG=""
SKIP_TESTS=0
ALLOW_DIRTY=0
ALLOW_UNMERGED=0

usage() {
  echo "Usage: scripts/project-public.sh <path-to-source-repo> [--push] [--tag vX.Y.Z] [--skip-tests] [--allow-dirty] [--allow-unmerged]" >&2
  exit 2
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --push)       DO_PUSH=1 ;;
    --tag)        [[ $# -ge 2 ]] || usage; TAG="$2"; shift ;;
    --skip-tests) SKIP_TESTS=1 ;;
    --allow-dirty) ALLOW_DIRTY=1 ;;
    --allow-unmerged) ALLOW_UNMERGED=1 ;;
    -h|--help)    usage ;;
    -*)           echo "unknown flag: $1" >&2; usage ;;
    *)            [[ -z "$SRC" ]] || usage; SRC="$1" ;;
  esac
  shift
done

[[ -n "$SRC" ]] || usage
[[ -d "$SRC/.git" ]] || { echo "not a git repository: $SRC" >&2; exit 2; }
SRC="$(cd "$SRC" && pwd)"

if [[ -n "$TAG" && ! "$TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "--tag must be vX.Y.Z (got: $TAG)" >&2; exit 2
fi

# refilter's scratch layout is the contract for phases 2–4: the filtered clone
# lives at "$WORK/clone", the archived commit-map at "$WORK/clone-commit-map-<date>".
WORK="${WORK:-/tmp/opencode/belay-refilter}"
CLONE="$WORK/clone"
PUBLIC_REMOTE="${PUBLIC_REMOTE:-git@github.com:dfgoodfellow2/belay-lang.git}"
# The private mirror's URL resolves from the env or the owner's LOCAL git
# config (belay.privateRemote) — never a committed default, so the public
# surface carries no private-repo information. Empty ⇒ phase 0 continues
# without the backup after a one-line note.
PRIVATE_REMOTE="${PRIVATE_REMOTE:-$(git -C "$SRC" config --get belay.privateRemote || true)}"
EXPECTED_IDENTITY="The Belay Authors"
# The vault root for the phase-4 commit-map archival (overridable; the
# default is the owner's vault on this machine — a copy destination, never a
# published coordinate, and fail-soft if absent).
BELAY_VAULT="${BELAY_VAULT:-$HOME/Obsidian/Brain}"

# ── Phase 0-pre — the pre-flight (the dirty tree, the branches, the HEAD) ────
# Runs FIRST, BEFORE the backup. The projection ships COMMITS, not
# working-tree edits: uncommitted changes in the source repo refuse the run
# (exit 2). The executed trap this closes: the 2026-12-21 manual refs-regen
# sat uncommitted while a projection ran — the change shipped to no repo.
# --allow-dirty is the deliberate case: the dirty paths print, the run
# continues. The branch check (2026-12-24) is fail-closed the same way: the
# projection ships MAIN's tip and only main's tip, so a local branch carrying
# commits not in main refuses the run (exit 2) — its work would silently not
# ship. --allow-unmerged is the deliberate case: the branches print, the run
# continues. The HEAD check is a WARNING, not a refusal: the projection
# ships whatever HEAD is, so a detached HEAD or a branch other than `main`
# (the default expectation) is named loudly and the run continues — the
# branch choice is the owner's.
PHASE="0/pre-flight"
echo "═══ phase 0-pre: the pre-flight (the working tree, the branches, the HEAD) ═══"
DIRTY="$(git -C "$SRC" status --porcelain)"
if [[ -n "$DIRTY" ]]; then
  if [[ "$ALLOW_DIRTY" == "1" ]]; then
    echo "phase 0-pre: --allow-dirty — the working tree has uncommitted changes; proceeding (the deliberate case):"
    printf '%s\n' "$DIRTY" | sed 's/^/    dirty: /'
  else
    echo "REFUSAL (phase 0-pre): the working tree has uncommitted changes — the projection ships COMMITS, not working-tree edits; commit or stash first, or pass --allow-dirty." >&2
    printf '%s\n' "$DIRTY" | sed 's/^/  dirty: /' >&2
    exit 2
  fi
else
  echo "phase 0-pre done: the working tree is clean (the projection ships commits, not working-tree edits)"
fi

SRC_BRANCH="$(git -C "$SRC" symbolic-ref --quiet --short HEAD || true)"
if [[ -z "$SRC_BRANCH" ]]; then
  echo "WARNING (phase 0-pre): $SRC is on a DETACHED HEAD ($(git -C "$SRC" rev-parse --short HEAD)) — the projection ships whatever HEAD is (this commit), not a branch."
elif [[ "$SRC_BRANCH" != "main" ]]; then
  echo "WARNING (phase 0-pre): $SRC is on branch '$SRC_BRANCH', not 'main' (the projection's default expectation) — the projection ships whatever HEAD is (branch '$SRC_BRANCH')."
else
  echo "phase 0-pre done: HEAD is on 'main'"
fi

# The branch check (2026-12-24): the projection ships MAIN's tip and only
# main's tip — a local branch carrying commits not in main silently does not
# ship (the executed trap: the record-surface arc sat unmerged on
# design/tenancy-kind-agnosticism while a projection ran, and the release
# carried everything but it). Fail-closed like the dirty-tree check: REFUSE
# (exit 2), naming every unmerged branch and its ahead count with the
# ff-merge command. --allow-unmerged is the deliberate case: the branches
# print and the run continues (e.g. a superseded design branch whose work
# landed another way).
UNMERGED="$(git -C "$SRC" branch --no-merged main --format='%(refname:short) %(upstream:track)' || true)"
if [[ -n "$UNMERGED" ]]; then
  if [[ "$ALLOW_UNMERGED" == "1" ]]; then
    echo "phase 0-pre: --allow-unmerged — local branches carry commits not in main; proceeding (the deliberate case):"
    while IFS= read -r row; do
      NAME="${row%% *}"; TRACK="${row#* }"
      AHEAD="$(git -C "$SRC" rev-list --count "main..$NAME")"
      printf '    branch: %s has %s unmerged commit(s)%s\n' "$NAME" "$AHEAD" "${TRACK:+ (upstream: $TRACK)}"
    done <<< "$UNMERGED"
  else
    echo "REFUSAL (phase 0-pre): the projection ships MAIN's tip and only main's tip — local branches carry commits not in main, and their work would silently not ship. Merge each one first, or pass --allow-unmerged:" >&2
    while IFS= read -r row; do
      NAME="${row%% *}"; TRACK="${row#* }"
      AHEAD="$(git -C "$SRC" rev-list --count "main..$NAME")"
      printf "  branch '%s' has %s unmerged commits; merge it first (git merge --ff-only %s) or pass --allow-unmerged.%s\n" "$NAME" "$AHEAD" "$NAME" "${TRACK:+ (upstream: $TRACK)}" >&2
    done <<< "$UNMERGED"
    exit 2
  fi
else
  echo "phase 0-pre done: no local branch carries commits outside main (the projection ships main's tip)"
fi

# ── Phase 0 — the backup to the private mirror (FAIL-SOFT) ───────────────────
# Runs FIRST, in the SOURCE repo (not the clone): the unfiltered history must
# reach the private mirror before the projection touches anything, so even an
# aborted run leaves the mirror holding the newest full history. The push is
# plain (non-force) and accumulates. Failure WARNS LOUDLY and continues — the
# recorded 2026-12-21 decision: the backup is the safety net, not the gate;
# it must be loud, not blocking. (The push targets the PRIVATE_REMOTE URL
# explicitly; the source repo's own remote naming is the owner's.)
PHASE="0/the-backup"
echo "═══ phase 0: the backup (the unfiltered history → the private mirror) ═══"
if [[ -z "$PRIVATE_REMOTE" ]]; then
  echo "phase 0 note: no private mirror configured — set \`git config belay.privateRemote <url>\` for the automatic backup; continuing without it."
elif git -C "$SRC" push "$PRIVATE_REMOTE" main; then
  echo "phase 0 done: the private mirror holds the newest unfiltered history ($PRIVATE_REMOTE)"
else
  echo "  ╔══════════════════════════════════════════════════════════════════╗"
  echo "  ║ WARNING: THE BACKUP PUSH FAILED — the projection CONTINUES.      ║"
  echo "  ║ The private mirror may be STALE: it does not hold this run's     ║"
  echo "  ║ unfiltered history. Re-run the backup manually before trusting   ║"
  echo "  ║ the mirror as a copy:                                            ║"
  echo "  ║   git -C $SRC push $PRIVATE_REMOTE main"
  echo "  ╚══════════════════════════════════════════════════════════════════╝"
fi

# ── Phase 1 — the filter ─────────────────────────────────────────────────────
PHASE="1/the-filter"
echo "═══ phase 1: the filter (scripts/refilter.sh) ═══"
bash "$SCRIPT_DIR/refilter.sh" "$SRC"
echo "phase 1 done: the source was filtered into $CLONE (source untouched; GitHub holds no pre-filter objects)"

[[ -d "$CLONE/.git" ]] || { echo "ABORT: refilter did not leave a clone at $CLONE" >&2; exit 1; }

# ── Phase 2 — the gates in the clone ─────────────────────────────────────────
PHASE="2/gates-build"
echo "═══ phase 2: the gates in the clone ═══"
echo "  gate: go build ./... in $CLONE"
git -C "$CLONE" status -sb
(cd "$CLONE" && go build ./...)
echo "phase 2a done: build green"

if [[ "$SKIP_TESTS" == "1" ]]; then
  echo "  ╔══════════════════════════════════════════════════════════════╗"
  echo "  ║ WARNING: --skip-tests — the test gate is SKIPPED.            ║"
  echo "  ║ This is for smoke purposes ONLY. A projection must NOT be    ║"
  echo "  ║ pushed on a skipped test gate — re-run without the flag      ║"
  echo "  ║ (go test -count=1 -timeout 30m ./...) before any push.       ║"
  echo "  ╚══════════════════════════════════════════════════════════════╝"
else
  PHASE="2/gates-tests"
  echo "  gate: go test -count=1 -timeout 30m ./... in $CLONE"
  (cd "$CLONE" && go test -count=1 -timeout 30m ./...)
  echo "phase 2b done: tests green"
fi

# ── Phase 3 — the scrub gate in the clone ────────────────────────────────────
PHASE="3/scrub-scan"
echo "═══ phase 3: the scrub gate (scripts/scrub-scan.sh inside the clone) ═══"
(cd "$CLONE" && bash ./scripts/scrub-scan.sh)
echo "phase 3 done: scrub gate green (EXIT=0)"

# ── Phase 4 — the commit-map archival ────────────────────────────────────────
PHASE="4/commit-map"
echo "═══ phase 4: the commit-map archival ═══"

# The clone identity is set by refilter (the 2026-12-19 identity ruling).
# Verify it BEFORE any commit — a post-filter commit under the machine's
# default identity is the executed trap of the first flip.
CLONE_IDENTITY="$(git -C "$CLONE" config user.name || true)"
if [[ "$CLONE_IDENTITY" != "$EXPECTED_IDENTITY" ]]; then
  echo "ABORT: the clone's git identity is '${CLONE_IDENTITY:-<unset>}', expected '${EXPECTED_IDENTITY}'." >&2
  echo "waiting on refilter's identity fix (the clone must carry 'The Belay Authors" >&2
  echo "<contact@belay-lang.dev>' by construction before any post-filter commit)." >&2
  exit 2
fi
echo "  clone identity verified: ${CLONE_IDENTITY} <$(git -C "$CLONE" config user.email)>"

# The archived map: refilter names it clone-commit-map-<UTC date>. Prefer
# today's; fall back to the newest archived map in the same scratch root.
MAP="$(date -u +%Y-%m-%d)"
MAP_FILE="$WORK/clone-commit-map-$MAP"
if [[ ! -f "$MAP_FILE" ]]; then
  MAP_FILE="$(ls -1t "$WORK"/clone-commit-map-* 2>/dev/null | head -1 || true)"
fi
[[ -n "$MAP_FILE" && -f "$MAP_FILE" ]] || {
  echo "ABORT: no archived commit-map found in $WORK (refilter phase failed to archive?)" >&2; exit 1; }

mkdir -p "$CLONE/.redteam/public-launch"
cp "$MAP_FILE" "$CLONE/.redteam/public-launch/commit-map"
git -C "$CLONE" add .redteam/public-launch/commit-map
git -C "$CLONE" commit -m "launch: archive the projection commit-map (${MAP})

The filter's old-SHA → new-SHA map, archived per the 2026-12-07 ruling so the
authority record's hash citations stay resolvable. Identity: The Belay Authors
(set on the clone by scripts/refilter.sh — never the machine's default)."
echo "phase 4 done: commit-map archived and committed in the clone ($(git -C "$CLONE" rev-parse --short HEAD))"

# The automated vault copy (FAIL-SOFT): the commit-map lands in the owner's
# vault so the launch record survives the scratch-root wipe (the repo copy
# already exists in the clone's history). The vault root is $BELAY_VAULT
# (default ~/Obsidian/Brain); the destination filename carries the date from
# the map's own filename. Absent or unwritable vault → loud warning and the
# run continues — this replaces the manual "copy into the vault" step the
# loop used to end on.
VAULT_DIR="$BELAY_VAULT/projects/belay/launch"
MAP_DATE="$(basename "$MAP_FILE")"
MAP_DATE="${MAP_DATE#clone-commit-map-}"
if [[ ! "$MAP_DATE" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]]; then
  MAP_DATE="$MAP"   # the fallback map didn't carry a parseable date — use today's
fi
VAULT_FILE="$VAULT_DIR/commit-map-$MAP_DATE.txt"
if mkdir -p "$VAULT_DIR" 2>/dev/null && cp "$MAP_FILE" "$VAULT_FILE" 2>/dev/null; then
  echo "phase 4 done: the commit-map is committed in the clone ($(git -C "$CLONE" rev-parse --short HEAD)) AND copied into the vault ($VAULT_FILE) — no manual vault step."
else
  echo "  WARNING: the VAULT COPY FAILED — $VAULT_DIR is absent or unwritable (BELAY_VAULT=$BELAY_VAULT). The repo copy already exists in the clone; continuing (fail-soft). Copy it by hand if the launch record needs it:"
  echo "    cp $MAP_FILE $VAULT_FILE"
fi

CLONE_HEAD="$(git -C "$CLONE" rev-parse HEAD)"

# ── Phase 5 — the push, EXPLICIT ONLY ────────────────────────────────────────
PHASE="5/push"
if [[ "$DO_PUSH" != "1" ]]; then
  echo "═══ phase 5: the push — NOT performed (explicit only) ═══"
  cat <<EOF

The projection is ready — the push is yours.

  cd $CLONE
  git remote add public $PUBLIC_REMOTE
  git push public --force --all
EOF
  if [[ -n "$TAG" ]]; then
    cat <<EOF

  # --tag was given; the tag follows the push:
  git tag -a $TAG -m "the public projection"
  git push public --force "$TAG"
EOF
  fi
  echo "phase 5 done: the owner commands are printed above; nothing left this machine."
  exit 0
fi

echo "═══ phase 5: the push (--push was passed — the owner's explicit act) ═══"
if git -C "$CLONE" remote get-url public >/dev/null 2>&1; then
  git -C "$CLONE" remote set-url public "$PUBLIC_REMOTE"
else
  git -C "$CLONE" remote add public "$PUBLIC_REMOTE"
fi
git -C "$CLONE" push public --force --all
echo "phase 5 done: the FILTERED history was force-pushed to $PUBLIC_REMOTE (GitHub holds no pre-filter objects)"

# ── Phase 6 — the tag ────────────────────────────────────────────────────────
if [[ -n "$TAG" ]]; then
  PHASE="6/tag"
  echo "═══ phase 6: the tag ($TAG) ═══"
  git -C "$CLONE" tag -a "$TAG" -m "the public projection (${CLONE_HEAD})"
  git -C "$CLONE" push public --force "$TAG"
  echo "phase 6 done: $TAG annotated and pushed (force — the projection replaces it)"
else
  echo "═══ phase 6: the tag — skipped (no --tag given) ═══"
fi

PHASE=""
echo
echo "PROJECTION COMPLETE: $CLONE @ $(git -C "$CLONE" rev-parse --short HEAD)"
