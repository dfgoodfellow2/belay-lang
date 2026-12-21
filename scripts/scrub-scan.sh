#!/usr/bin/env bash
# scripts/scrub-scan.sh — the scrub-gate scanner.
#
# Shared by both gates: .github/workflows/scrub-gate.yml (every push/PR, the
# gate pass12 finding #7 asked for — verify BEFORE anything mirrors) and
# .github/workflows/identity-audit.yml (the post-flip audit reuses this scan
# on the checked-out tree).
#
# WHAT IT SCANS — the public surface. The whole REPO goes public at the flip
# (not just the wiki mirror), so the surface is every tracked file under
# .redteam/ and docs/ plus README.md — deliberately WIDER than wiki.yml's
# *.md-only glob, which misses non-markdown hits (the p12 goprobe probe's
# hardcoded home path is the worked example). scripts/, .mailmap and the
# workflows themselves are OUT of surface BY DESIGN: they are the artifacts
# that must carry the private strings in order to define the scan. Do not
# widen the surface to the whole repo without moving the pattern definitions
# out of band.
#
# WHAT IT FAILS ON:
# (a) Uncleared SCRUB flag markers — the flag legend in the consolidation
#     map defines the tokens: `SCRUB` = personal absolute path present; scrub
#     before any public exposure. `PRIVATE-PATH` = vault-bound, never
#     published. `JUDGMENT-NEEDED` = unresolved conflict. In the map they
#     appear as the verdict column token (e.g. `→ **SCRUB**`); a file
#     carrying any of those tokens, or an inline `<!-- SCRUB: ... -->`
#     marker, is flagged material and fails. A file with a recorded CLEAN
#     disposition (`**SCRUB-CLEARED**` / `<!-- SCRUB-CLEARED: ... -->`)
#     passes — the count is printed for visibility.
#     NOTE: bare prose mentions of the word "SCRUB" (e.g. findings text
#     discussing this very gate) are NOT markers — the token forms are what
#     the disposition map uses, and the pass12 corpus-scan finding ("no
#     marker exists in the corpus today, so nothing distinguishes a scrubbed
#     file from an unscrubbed one mechanically") is why the token forms are
#     pinned here instead of a bare grep.
# (b) The private identity strings — the private gmail, the username, and
#     the /home absolute path. These are the strings the re-filter recipe
#     (scripts/refilter.sh) maps away; re-committing them is the accident
#     class the launch todo's grep-guard item named.
#     P2 (the username) has ONE ruled exemption (owner, 2026-12-19): the
#     repo's own public GitHub URL github.com/dfgoodfellow2/belay-lang —
#     public by nature (the owner's coordinates ruling), the same exemption
#     scripts/refilter.sh applies in its tree sweep. AMENDED 2026-12-21
#     (owner ruled): the raw-content URL form joins the exemption —
#     raw.githubusercontent.com/dfgoodfellow2/belay-lang is the same public
#     coordinates in the URL form that serves the repo's files (the install
#     page's curl command in sitegen/templates/install.html is the case), and
#     the tree sweep FAILED on it because the lookbehind only covered the
#     github.com form. The exemption covers the ruled public coordinates in
#     BOTH URL forms and nothing else: a bare dfgoodfellow2 anywhere else
#     (including the gmail or a non-belay-lang path) still fails — no blanket
#     username amnesty.
# (c) It fails loudly naming file + line + pattern id — WITHOUT echoing the
#     matched text, because post-flip CI logs are public and re-printing the
#     private string into a log would be the leak all over again.
#
# EXPECTED STATE AT LANDING (2026-12-19): RED. The current tree carries real
# hits (a pass13 findings doc quoting the private email, docs/HISTORY.md
# vault paths, a hardcoded home path in a probe, and the owner-flagged
# symlink-note exception) — see .redteam/findings-scrub-gate-2026-12-19.md
# for the file:line list. The red is the gate doing its job: those hits are
# the owner's to scrub or ratify before the flip. It turns green when the
# tree is scrub-clean, and stays green against every future re-commit.

set -uo pipefail

mapfile -t SURFACE < <(
  {
    find .redteam -type f -print
    find docs -type f -print
    printf '%s\n' README.md
  } 2>/dev/null
)

python3 - "${SURFACE[@]}" <<'PY'
import re
import sys
from pathlib import Path

# (pattern id, compiled regex, description). P* = private identity strings;
# M* = uncleared disposition markers (the consolidation-map flag legend).
PATTERNS = [
    ("P1", re.compile(r"dfgoodfellow2@gmail\.com"),
     "the private gmail identity"),
    # P2: the two lookbehinds exempt ONLY the ruled public coordinates in
    # their two URL forms — github.com/dfgoodfellow2/... and
    # raw.githubusercontent.com/dfgoodfellow2/... (2026-12-21 ruling: the
    # raw-content form joins the exemption; the install page's curl command
    # is the case). A bare dfgoodfellow2 elsewhere still matches.
    ("P2", re.compile(r"(?<!github\.com/)(?<!raw\.githubusercontent\.com/)dfgoodfellow2"),
     "the private username (exempt: the public repo URL github.com/dfgoodfellow2/belay-lang"
     " and its raw.githubusercontent.com form — both ruled public; the bare username elsewhere still fails)"),
    ("P3", re.compile(r"/home/dfgoodfellow2"),
     "the private home path"),
    ("M1", re.compile(r"\*\*SCRUB\*\*"),
     "uncleared SCRUB disposition marker"),
    ("M2", re.compile(r"\*\*PRIVATE-PATH\*\*"),
     "uncleared PRIVATE-PATH disposition marker (vault-bound, never published)"),
    ("M3", re.compile(r"\*\*JUDGMENT-NEEDED\*\*"),
     "uncleared JUDGMENT-NEEDED disposition marker"),
    ("M4", re.compile(r"<!--\s*SCRUB:"),
     "inline uncleared SCRUB marker"),
]
CLEAN = [
    (re.compile(r"\*\*SCRUB-CLEARED\*\*"), "recorded clean scrub disposition"),
    (re.compile(r"<!--\s*SCRUB-CLEARED:"), "recorded clean inline scrub disposition"),
]

def redact(line: str) -> str:
    """Sanitize an excerpt so the private string never reaches a CI log."""
    out = line.strip()
    for _, rx, _ in PATTERNS:
        out = rx.sub("\u27ea" + "pattern" + "\u27eb", out)
    if len(out) > 160:
        out = out[:157] + "..."
    return out

fail = 0
clean_records = 0
hits = 0
files = [Path(a) for a in sys.argv[1:]]
for path in files:
    try:
        text = path.read_text(encoding="utf-8", errors="replace")
    except OSError as exc:
        print(f"FAIL {path}: unreadable ({exc})")
        fail = 1
        hits += 1
        continue
    for rx, _label in CLEAN:
        clean_records += len(rx.findall(text))
    for lineno, line in enumerate(text.splitlines(), start=1):
        pids = [pid for pid, rx, _ in PATTERNS if rx.search(line)]
        if not pids:
            continue
        hits += 1
        fail = 1
        print(f"FAIL {path}:{lineno}: {','.join(pids)} — "
              f"{next(d for p, _, d in PATTERNS if p == pids[0])}")
        print(f"     {path}:{lineno}: {redact(line)}")

if clean_records:
    print(f"clean dispositions recorded on the surface: {clean_records}")

if fail:
    print()
    print(f"SCRUB-GATE: RED — {hits} flagged line(s) on the public surface.")
    print("Every FAIL above names file + line. Scrub the hit, or, if the line")
    print("is genuinely clean, record the owner-ratified disposition in the")
    print("consolidation map and replace the marker with **SCRUB-CLEARED** … .")
else:
    print("SCRUB-GATE: green — no uncleared markers, no private identity")
    print("strings on the public surface (.redteam/**, docs/**, README.md).")
sys.exit(fail)
PY
rc=$?
exit "$rc"
