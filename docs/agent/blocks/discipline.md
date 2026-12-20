# Discipline

The house rules for how work lands in this repository — the executed history's own conventions, distilled.

This block is the **how-we-work** block. It does not describe the language or a subsystem; it describes the delivery discipline every lane is expected to follow so that a killed lane, a spent budget, or a mid-flight interruption costs at most one increment of work. The source of truth for these rules is the vault's `agent-findings.md` (the Operational Findings and Spec Preferences sections, `~/vault-redacted/Brain/personal/systems/agent-findings.md`); this block is a distilled, repo-local copy so a lane does not need vault access to know the rules.

## Load-bearing facts

- **Incremental-write.** A lane that is expected to run long writes its deliverable file *early* and appends incrementally. Step limits and laptop events kill lanes silently; the artifact must survive the death. The first tool actions after reading the brief are writing the primary deliverable.
- **Explicit `git add`, never `git commit -a`.** `commit -a` silently drops moved-in/untracked files (a moved-note commit can lose the archive copy). Stage exactly the files the increment owns, then commit. Nothing lands by accident.
- **Resumable-chain pattern.** Large multi-layer tasks are structured as one session of small increments: **land → commit → report → STOP** after each, resumed by sessionID so context accumulates. A mid-flight death then costs at most one increment.
- **Step budget.** Default 100 steps — enough for one single-scope fix. Raise it (300 worked) for large arcs, and *still* structure as a chain. The historical 30-step ceiling silently killed lanes; even 150 bound the heaviest arcs.
- **STOP after each increment.** Land, commit, report, and stop. Do not chain two increments in one session when the second is not yet needed. The report is the resumption point.
- **Parallel-file etiquette.** Avoid concurrent *commits* (fossil or git) to the same repo; parallel *file-level* work is safe. Vault backups are serialized by the lead — exactly one backup commit after all vault-writing lanes report, never concurrently.
- **Commit style.** Conventional commits with a lowercase scope prefix — `design:`, `redteam:`, `docs:`, `cli:`, `db:`, `pack:`, `htmx:`, `scripts:`, `ci:` — a concise subject, and a body that states what landed and why. A commit claims only what its diff carries.
- **Provenance.** Vault writes set `OBSIDIAN_AUTHOR=agent:<name>` (here `agent:implementation-specialist`); author is set at creation, `edited-by` accumulates. Subagent shells reject env-prefixed commands, so the `--author` flag or the inline `— agent:<name>` suffix carries attribution instead — and the edited-by chain is the authoritative record.

## House patterns

- **Verify-don't-redo.** A follow-up lane verifies a prior lane's landed state first (`git status`, file existence, byte checks) and skips completed work. Two independent confirmations outrank one agent's say-so.
- **Three-homes record-keeping.** Findings and the public corpus go to the repo's committed `.redteam/`; working process and private notes go to the vault `projects/belay/`; retired artifacts go to `~/Projects/.redteam-retired/` (nothing is deleted). Trust files (`.belay-policy`, `.belay-audit`) are never written by any lane.
- **Binary-vs-HEAD probe.** A stale `belay` on `PATH` produces false findings. Verify the binary against HEAD (or the reference spine) before trusting a verdict; the repo-built `go run ./cmd/belay` is truth.
- **Read the digest before appending a finding.** Check `obsidian findings` for an existing entry before recording a new one — verbatim re-records are the failure mode of skipping the digest.
- **A completion with no text report is a failure.** Verify landed state on disk; an empty report means the parent must re-verify ground truth before re-delegating.

**Maintained by:** the lane that lands work in this area updates this block in the same commit (the REFERENCES-drift-pin rule).
