# Red team

The method — probes become findings, findings graduate to fixtures — the severity policy, AUDITS.md, and the scrub-gate identity rules.

This block is the **adversarial** block: how the corpus attacks the project so the project can prove it holds. The corpus lives in `.redteam/` (findings files, design notes, the fixture tree in `testdata/redteam/`, and `AUDITS.md` as the digest). The methodology is summarized from `.redteam/AUDITS.md` and the pass notes; it is the mechanism behind the "audits are adversarial and public" README claim.

## The method

- **Probes → findings → fixtures graduate.** A pass sweeps surface with cheap, diverse attackers (free-tier first, cracks-first — sweep new surface seeded with prior-wave crack intel *and* the cleared-areas list to spot-check regressions), records findings, then the *reproducible* findings graduate into pinned corpus fixtures with `.belay.expect` sidecars. A finding that cannot reproduce does not become a fixture — it stays a finding, and the falsification is recorded beside it.
- **Findings that turned out wrong stay public.** One reported CRITICAL was falsified by reproduction; the falsification is recorded in the corpus. The audit exists to test the project, including the auditors.
- **Severity policy.** Verdicts are classified, and a CRITICAL is a claim that must survive reproduction to stand. The three-decision standing rule reserves grants, retractions, and milestone declarations to the owner; everything else is gate-decided with evidence.
- **AUDITS.md is the digest.** `.redteam/AUDITS.md` is the 80% lookup: one ledger row per audit artifact (date, HEAD-under-audit, scope, lanes/models, headline verdict count), linking each entry to its source findings file. It is the skeleton; the source of truth is the `.redteam/` corpus itself.

## The scrub-gate identity rules

The public flip added an identity discipline that is now a standing gate (`.github/workflows/scrub-gate.yml` and `identity-audit.yml`, plus `scripts/scrub-scan.sh`):

- **Scrub the identity, keep the content.** Private strings (personal email, home paths) are redacted with visible honest markers (`scrubbed: personal email`); the substance stays. Exclusion is reserved for genuinely private items, which get an honest withheld-note rather than a silent absence.
- **The public-URL exception.** The account name in a public GitHub link (`github.com/dfgoodfellow2/belay-lang`) is public by nature; the identity sweep targets the private email and private paths, not the account name in public links.
- **Every commit identity maps to `The Belay Authors <contact@belay-lang.dev>`.** Human and agent alike — the delegated name choice; the filter (`.mailmap` + `scripts/refilter.sh`) enforces it across `%an/%ae/%cn/%ce`, messages, and blobs.

## House patterns

- **Corpus pins are cut after the last repo change.** A pin that the day's work can advance produces stop reports, not attacks (wave-2 lesson). Pin HEAD-at-launch or after the work lands.
- **Run the panel in waves of 2–3.** Seven parallel red-team sessions crash the host (RAM). Independence survives waves — no cross-feeding.
- **Attackers ≠ builders.** Attacker quality needs are volume and diversity over depth; builder quality needs are the opposite. Free/cheap models sweep surface; strong models confirm the map.
- **Binary-vs-HEAD probe before any red-team run.** A stale binary produces false findings (see discipline).

**Maintained by:** the lane that lands work in this area updates this block in the same commit (the REFERENCES-drift-pin rule).
