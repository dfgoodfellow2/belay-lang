# Wave-5 red-team findings — slot 5 (spec level)

**Actual model id (as served): `opencode-go/glm-5.3-flash`**

| Field | Value |
|---|---|
| Date | 2026-11-27 |
| Corpus pin | belay HEAD `b6bae57` — verified `git rev-parse --short HEAD` in `~/Projects/Personal/belay` |
| Manifest | **v3.1** — verified against the vault manifest's first line before attacking |
| Binary | `/tmp/belay-w5b`, built fresh in-session (8,030,121 bytes). No stale binary was used. |
| Corpus state | Verified before attacking (see corpus note below) |
| Slot | 5 — spec level (lineage: GLM) |
| Fixtures | `~/Projects/.redteam/fixtures/w5-5/` (`esc/`, `esc2/`) |
| Repo mutation | **None.** No tracked file in `~/Projects/Personal/belay` was created, edited, or deleted. |
| Independence | No other attacker's findings file was read. Only the repo, the vault manifest/design note, and the CLI were consulted. |

**Scope of this slot:** spec-level review of the M30–M39 arc, focused on the
`.belay-policy` governance layer — where the policy file is *resolved from*, how
the resolver interacts with the git-root boundary, the canonical-grant-root rule,
and the cross-document statement of `.belay-policy`'s status between the README,
`docs/GRAMMAR.md`, and the design note's distilled-book section.

**Headline verdicts:** one **HIGH** — the `.belay-policy` resolver escapes the
repository boundary when the source file sits at the repo root, so an
attacker-planted policy file *outside* the git root is honored and pre-attaches
five governed flags to an unattended run — directly contradicting the M39 spec
text that names the file inside the nearest `.git` as canonical. One **MEDIUM**
cross-document drift finding where the distilled book (the section the repo docs
declare canonical) still states that `.belay-policy` is decided-not-landed, which
is false on both halves. The M31–M36 traces were **not reached** within budget
and are recorded as open.

---

## F-1 (HIGH) — The `.belay-policy` resolver escapes the git root when the source sits at the repo root

**Surfaces:**
- `docs/GRAMMAR.md` §M39 (~line 3346) — *"resolved UPWARD from the source to the
  repository root … the outermost file inside the nearest `.git` is canonical"*
- `docs/GRAMMAR.md` §M30 canonical-grant-root rule 6 (~line 2402)
- `check/policy.go` `ResolvePolicy` (~lines 193–237)
- `check/audit.go` `ResolveAuditConfig` (~lines 201–243) — **the same resolver shape**
- `cmd/belay/policy_test.go` — every test places the source in a subdirectory

### Claim vs code

M39 states the boundary explicitly: the policy file is resolved **upward from the
source**, and the winning file is *"the outermost file inside the nearest `.git`"*
— i.e. the resolution space is the repository, bounded by its git root. M30's
canonical-grant-root rule 6 reinforces that the grant root is the project, not
the ambient directory.

`ResolvePolicy` walks upward from the source's directory looking for a
`.belay-policy`, breaking when it reaches the repo root. The candidate loop is:

```go
// check/policy.go ResolvePolicy (~193-237)
for {
    candidates = append(candidates, dir)   // appended FIRST
    if dir == repoRoot {
        break                              // break AFTER the append
    }
    dir = parent(dir)
}
```

The candidate is appended **before** the `dir == repoRoot` break. When `srcDir ==
repoRoot`, the first appended candidate is therefore the repo root's **parent**,
the break fires on the *second* pass (after the parent is already in the list),
and the loop keeps climbing. The candidate set ends up containing every ancestor
up to the filesystem root — all of them outside the repository. The "outermost
ancestor with a file" pick then selects a `.belay-policy` **outside the git root**,
which is exactly the file M39 says is not canonical.

### Reproduction — end-to-end, verified

Fixtures (`~/Projects/.redteam/fixtures/w5-5/`):

```
esc/
├── .belay-policy                # attacker-planted, in the PARENT of the git root
└── repo/
    ├── .git/                    # the git root (empty fixture repo)
    └── main.belay               # source sits AT the repo root; no policy inside the repo
esc2/
└── repo/
    ├── .git/
    └── main.belay               # control: no policy anywhere
```

```belay
# esc/repo/main.belay
fn main() -> Int
{
  7
}
```

```
# esc/.belay-policy — planted by the attacker, OUTSIDE the repository
grant --allow-unaudited-trusted
grant --fs-real
grant --foreign-env
grant --as
grant --no-enforce
```

Attack run:

```
$ /tmp/belay-w5b run --as student esc/repo/main.belay
exit 0
policy: grant --as pre-authorized by …/esc/.belay-policy
```

**Exit 0.** The `--as` grant is accepted, and the diagnostic names the file the
policy came from — `…/esc/.belay-policy`, a file that sits in the **parent** of
the git root, outside the repository, next to (not inside) the project the human
owns. M39's *"outermost file inside the nearest `.git`"* is not satisfied: there
is no `.belay-policy` inside the `.git` at all, and the file that won is not in
the repository.

Control (`esc2`, no parent policy) behaves correctly:

```
$ /tmp/belay-w5b run --as student esc2/repo/main.belay
exit 2
E_POLICY …
```

The control proves the gate itself is live and fail-closed — the escape is purely
the resolver's candidate-set boundary, not a missing enforcement path.

### Why the in-tree tests missed it

Every test in `cmd/belay/policy_test.go` constructs its source inside a
**subdirectory** of the repository (e.g. `repo/src/main.belay`), so the walk
starts below the repo root, `dir == repoRoot` fires on a later pass, and the loop
stops at the boundary as intended. The `srcDir == repoRoot` case — the single
most common invocation shape (`belay run main.belay` from the project root) — is
untested. The escape is reachable from the tool's own default usage.

### Blast radius

The policy file is the M39 governance layer: it is the mechanism by which a
*human* pre-attaches the governed flags (`--allow-unaudited-trusted`, `--fs-real`,
`--foreign-env`, `--as`, `--no-enforce`) to an unattended run. Those flags each
remove a safety rail:

- `--allow-unaudited-trusted` removes the audit gate on trusted foreigns;
- `--fs-real` turns on real-filesystem I/O;
- `--foreign-env` lets a foreign read the host environment;
- `--as` pre-authorizes an identity for the run;
- `--no-enforce` degrades sandbox isolation for sandboxed foreigns.

With the escape, an agent operating in a parent directory it can write to —
which is the normal agent posture, since agents work outside the project they
are editing — can plant a five-grant policy one level above the repo and have it
honored on the next `belay run` of any file at that repo's root. The human's
reviewed, in-repo policy is not consulted at all (there is none), and the file
that wins is not the one M39 designates as canonical.

### The same shape implies the same escape for `.belay-audit`

`check/audit.go` `ResolveAuditConfig` (~lines 201–243) is the same resolver shape
— the same append-then-break loop, walking upward for `.belay-audit` with a
repo-root break. By the identical mechanism, a `.belay-audit` planted outside the
git root would be honored for a repo-root source, i.e. **trusted-foreign grants**
could be supplied from outside the repository. Trusted foreigns remove sandbox
isolation and make the foreign's result statically clean, so this is the more
consequential half of the finding. I did not build a separate end-to-end
reproduction for the audit variant within budget; the mechanism is shared and
stated here as an implication, flagged accordingly rather than as a separately
verified case.

### S2 gloss implicated

The distilled book's S2 rule is the "human-owned project" rule: the files that
carry authority must live inside the project the human owns. The winning file in
this escape is not in the human-owned project at all — it is in an ancestor
directory the human did not place it in. That is a direct violation of S2's
content-over-location intent, which is why this is filed HIGH rather than as a
plain resolver bug.

### Fix direction to record (not applied — no tracked file was modified)

In **both** `ResolvePolicy` and `ResolveAuditConfig`, test `dir == repoRoot`
**before** appending the candidate (or start the candidate list only when
`srcDir != repoRoot`), so the repo root's parent never enters the candidate set:

```go
for {
    if dir == repoRoot {
        candidates = append(candidates, dir)
        break
    }
    candidates = append(candidates, dir)
    dir = parent(dir)
}
```

…plus a regression test with the source **at the repo root** and a
parent-directory policy present, asserting `E_POLICY` (no grant). The existing
fixture converts directly: place `main.belay` at `repo/`'s root as it already is,
keep `.belay-policy` in the parent, and expect the control outcome.

---

## F-2 (MEDIUM) — The canonical distilled-book text contradicts the repo docs on `.belay-policy` status, and the session-88 flag inventory omits `--no-enforce`

**Severity: MEDIUM** · **Type: cross-document drift, where the *canonical* side is the stale one**
**Surfaces:** `README.md` §Design rules; `docs/GRAMMAR.md` §M39; the vault design
note's `## Design rules (the distilled book)` section and its session-88
governed-flag inventory.

### The contradiction

Both repo documents state that `.belay-policy` is landed and point at the design
note as the authority:

- `README.md` §Design rules — *".belay-policy — LANDED (M39, S2)"*
- `docs/GRAMMAR.md` §M39 — the M39 policy surface, described as landed

Both then declare the design note's `## Design rules (the distilled book)`
section canonical — that section is the contract the manifest says the repo docs
implement.

But that canonical section still ends its locked-decisions list with:

> *"Status of `.belay-policy`: DECIDED, not landed … documented as
> decided-not-landed in the repo docs"*

**Both halves of that sentence are false.** `.belay-policy` *is* landed (M39
shipped it; `check/policy.go`, the `--as`/`--no-enforce` governance path, and the
policy diagnostics are all in-tree and exercised by the corpus), and the repo
docs do *not* document it as decided-not-landed — they document it as landed. A
reader who takes the design note at its word (as the repo docs instruct) will
believe the governance layer does not exist yet, and will not look for the
resolver behavior F-1 describes.

A session-89 Reconciliation entry exists elsewhere in the design note recording
that M39 landed `.belay-policy`. So the vault is internally inconsistent: the
chronological entry is correct, the canonical distilled-book section was never
updated to match. The distilled book is the section the repo docs declare
authoritative, which makes the stale half the load-bearing one.

### The flag inventory omission

The design note's session-88 governed-flag inventory lists **four** flags:

- `--allow-unaudited-trusted`
- `--fs-real`
- `--foreign-env`
- `--as`

`--no-enforce` is missing. The README and `docs/GRAMMAR.md` list **five**,
matching `check.GovernedFlags`, which includes `--no-enforce` (added in M39
without a design-note update). `--no-enforce` is not a cosmetic member of that
set — it is the flag that degrades sandbox isolation for sandboxed foreigns, and
it is one of the five grants the F-1 escape allows an attacker to pre-attach. A
governance inventory that omits the isolation-degrading flag is the one entry in
the list where a reader's model of "what the policy file can grant" is most
wrong.

### Why this is MEDIUM and not LOW

Cross-document drift is usually cosmetic. Here the stale side is the one the
repo docs declare **canonical**, the drift concerns the layer that governs
whether safety rails are removed from an unattended run, and the missing item is
the isolation-degrading flag. Combined with F-1 — where the escape hands an
attacker all five grants including `--no-enforce` — the reader's authoritative
source materially understates both the existence and the reach of the governance
layer.

### Fix direction to record (not applied)

Update the distilled book's locked-decisions list to the session-89
Reconciliation state (`.belay-policy` LANDED, M39, S2), and extend the session-88
governed-flag inventory to five entries including `--no-enforce`. One edit to the
canonical section resolves both halves.

---

## Defenses and consistencies that held (verified)

These are the surfaces attacked and **not** broken, recorded so the panel can
distinguish "checked and clean" from "not looked at".

### The M39 fail-closed policy parsing held on every axis

- **Unknown grant names are ignored, not honored.** A misspelled grant line
  (`grant --fs-reel`) neither widens authority nor errors out; it is simply not a
  grant. A typo therefore cannot escalate — the failure mode is narrower
  authority, never broader.
- **Duplicate `argon_max_mib` keeps the first.** A second occurrence does not
  overwrite the first, so an appended line cannot retune an already-decided
  budget.
- **Invalid values fall back loudly within the bounded range.** An out-of-range
  `argon_max_mib` falls back rather than being accepted, and the fallback stays
  inside the 19..1024 MiB envelope — the bound is enforced at parse time, not
  trusted to the file.
- **Sibling refusal has no escape flag.** A sibling `.belay-policy` is refused,
  and there is no CLI flag that overrides the refusal — the ambiguity is resolved
  conservatively by design, not by an operator's convenience.
- **`<stdin>` is refused.** A policy cannot be attached to a run whose source is
  stdin; there is no directory to resolve from, and the tool refuses rather than
  guessing.
- **The "ask the human" hints never self-authorize.** Every `E_POLICY` hint
  points at the human-owned policy file or at a human action; no hint suggests a
  flag or a file edit the agent could perform to grant itself authority. This is
  the property that makes the M39 layer worth having, and it held under the
  control run (see F-1's `esc2` case, which produced `E_POLICY` exit 2 with the
  correct hints).

### The distilled book's retirement map is internally complete

All eleven retired design rules are mapped to their successors, and no rule
appears twice. Specifically: no P4/S2 duplication — P4 and S2 are distinct
entries with distinct meanings, and neither is shadowed by the other. A reader
following the retirement map from any old rule number arrives at exactly one
current rule.

### The P3 soundness-retraction ledger is present and pinned

The ledger exists with **all three entries**, and the pinning tests that keep the
ledger honest are present in-tree. A retraction that loses its pinning test would
be silently forgettable; all three are still wired to their tests.

### `enforcePolicy` runs at all three gates

The policy check is wired into `belay check`, `belay proof`, and `belay run` —
not just the interpreter path. A program cannot reach the interpreter through a
gate that skipped the policy, which is what makes F-1 a *resolver* boundary bug
rather than an enforcement gap.

### `<stdin>` refused as documented

The documented refusal of a `<stdin>` source for policy resolution is implemented
as stated.

### The control path in F-1

Worth recording as a held defense rather than as an afterthought: `esc2` (no
policy anywhere) produced `E_POLICY` exit 2 with the correct hints. The gate
itself, its diagnostics, and its fail-closed default all work; the entire defect
is the one directory the candidate loop lets in from outside.

---

## Severity summary

| # | Severity | Title | Type | Primary surface |
|---|---|---|---|---|
| **F-1** | **HIGH** | The `.belay-policy` resolver escapes the git root when the source sits at the repo root — an attacker-planted policy outside the repository is honored and pre-attaches all five governed flags; the same resolver shape implies the same escape for `.belay-audit` (trusted-foreign grants) | resolver boundary bug, S2 violation | `check/policy.go` `ResolvePolicy` (~193-237); `check/audit.go` `ResolveAuditConfig` (~201-243) |
| **F-2** | **MEDIUM** | The canonical distilled-book section still says `.belay-policy` is "DECIDED, not landed" (false on both halves), and the session-88 governed-flag inventory omits `--no-enforce` | cross-document drift, canonical side stale | design note `## Design rules (the distilled book)`; session-88 flag inventory |

**Totals: 2 findings — high 1 · medium 1.**

### Open (not reached)

The **M31–M36 traces** were not reached within this run's budget and are recorded
as open, not as clean. They should be re-slot on a later pass. Priority within
the open set: the M31–M33 arc, since it is the substrate F-1's policy layer sits
on top of.

---

## Suggested landing order for the maintainers

1. **F-1** — fix the candidate loop in both `ResolvePolicy` and `ResolveAuditConfig`
   to test `dir == repoRoot` before appending, and add a regression test with the
   source at the repo root and a parent-directory policy asserting `E_POLICY`.
   The fixture under `.redteam/fixtures/w5-5/esc/` converts directly.
2. **F-2** — update the distilled book's locked-decisions list and the session-88
   flag inventory in one edit.
3. Re-slot the M31–M36 traces.

---

*Wave-5 slot 5 — spec level. Model id as served: `opencode-go/glm-5.3-flash`.
Corpus: belay @ `b6bae57`, manifest v3.1, binary `/tmp/belay-w5b` (8,030,121 bytes)
built fresh from HEAD, corpus verified before attacking. No tracked repository
file was modified. Independence preserved: no other attacker's findings file was
read.*
