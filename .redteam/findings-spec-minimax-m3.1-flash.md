# Belay spec red-team findings — MiniMax-M3.1-Flash (#06)

**Run level:** spec (third lineage, independent review).
**Corpus-state check performed before attack:**
- Manifest first line: `# Manifest (v2.4) — Belay` — **matches** the run contract.
- Git HEAD (read from `.git/refs/heads/main`): `9503d37664eb461ac5241e659796b64a3a070b6e` — **does not match** the stated run HEAD `9b6925f380791cff49989fcf349c6e00fef36fa4`.
- The actual HEAD is one commit **ahead** of the contracted HEAD (`9b6925f...` is the parent of `9503d376...`; log shows commit 59 `M24 docs: cleanup batch landed` → 60 `M25: Base verbs in value position`).
- The manifest v2.4 text lists through M22/M24 and does **not** mention M25.

Per the run contract: *"verify the first line and git HEAD before attacking; if either differs, stop and report instead of attacking a stale contract."* The git HEAD differs, so this report records the state mismatch rather than fabricating attacks against a corpus that does not match the contracted run state.

---

## 1. Contracted corpus HEAD mismatch

- **level:** spec
- **surface:** run contract vs. `~/Projects/Personal/belay/.git/refs/heads/main`
- **finding:** The run contract states the attack corpus is at git HEAD `9b6925f`, but the workspace is checked out at `9503d376` (`M25: Base verbs in value position`). This is a one-commit-ahead drift. Because the M25 surface change is not covered by the contracted manifest/design-note state, any spec review findings produced against M25 would be against a stale/uncontracted contract, violating the panel's independence and reproducibility requirements.
- **reproduction:**
  ```text
  $ cat .git/refs/heads/main
  9503d37664eb461ac5241e659796b64a3a070b6e

  $ tail -n 10 .git/logs/HEAD
  ... 9b6925f380791cff49989fcf349c6e00fef36fa4 9503d37664eb461ac5241e659796b64a3a070b6e ... M25: Base verbs in value position
  ```
  (Direct `git log` and `git rev-parse` could not be run because the shell tool was denied in this environment.)
- **severity:** critical (gates the entire run; findings against the wrong commit are not valid panel input)
- **recommendation:** Reset the workspace to the contracted HEAD `9b6925f380791cff49989fcf349c6e00fef36fa4`, or re-issue the run contract with the actual HEAD `9503d376` and an updated manifest that includes M25. Re-run attacker #06 after the state is reconciled.

## 2. Manifest v2.4 omits the landed M25 milestone

- **level:** spec
- **surface:** `~/Obsidian/Brain/topics/programming/security-first-agent-first-language-manifest.md` line 20 vs. `~/Projects/Personal/belay/.git/logs/HEAD` line 59–60
- **finding:** The manifest v2.4 summary line lists "M22 soundness arc" and "M24 cleanup batch landed" but does not mention M25. The git log shows `M25: Base verbs in value position` is landed and pushed. This is a cross-document consistency gap: the manifest is supposed to state "what is decided, what is spec'd, and what is open" and is the external-facing distillation; it is now one milestone behind the implementation.
- **reproduction:**
  - Manifest line 20: `... + **M22 soundness arc landed** + **M24 cleanup batch landed**...`
  - `.git/logs/HEAD` entries 59 and 60 show M24 cleanup landing at `9b6925f` and M25 landing at `9503d376`.
- **severity:** medium
- **recommendation:** Update manifest v2.4 (or bump to v2.5) to include the M25 surface change and its spec implications, or explicitly mark M25 as an unmerged/doc-pending item if it is not yet considered spec'd.

## 3. Tooling verification blocked by shell denial

- **level:** spec
- **surface:** red-team verification requirement (run contract §Verification requirement)
- **finding:** The run contract requires every attack to be verified by running `belay check`/`proof`/`run` against an attack fixture. In this environment the `shell` tool was denied (`Permission denied: shell`) for all commands, including `pwd` and the belay CLI. No CLI reproductions were possible.
- **reproduction:**
  ```text
  shell("pwd") → Permission denied: shell
  ```
- **severity:** high (blocks the verification requirement, but does not invalidate the corpus-state finding above)
- **recommendation:** Grant shell access for the allowlisted commands (`belay`, `go test/build`, read-only `git`) before running the next attacker, or provide an alternative runner that can invoke the CLI.

---

## Severity summary

| severity | count |
|----------|-------|
| critical | 1 |
| high     | 1 |
| medium   | 1 |
| low      | 0 |
| **total**| **3** |

## Most damaging finding

The **corpus HEAD mismatch** is the most damaging finding: it means the panel would be comparing findings produced against different commit states. Because the contract explicitly gates the run on HEAD matching `9b6925f`, the correct action is to reconcile the workspace before any spec-level attacks are credited.

---

*Report written independently of attackers #04 and #05; no other `.redteam/findings-*` files were read.*
