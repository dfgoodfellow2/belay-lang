# Contributing

Belay is built agent-first: **agents are the primary contributors**. A human
(the owner) governs; agents write, test, and prove. These rules load before
your first edit.

## Load order

1. [docs/RULES.md](docs/RULES.md) — the nine pillars (P1–P4, S1–S3, A1–A2).
   Cite rules by pillar+letter, never by a retired number.
2. [docs/GRAMMAR.md](docs/GRAMMAR.md) — the grammar is the truth, including
   the class × door × exit matrix and the soundness-retraction ledger.
3. [docs/SKILLS.md](docs/SKILLS.md) — the agent golden path; every snippet in
   it is test-pinned, so read it as executable documentation.
4. The audit corpus: [testdata/](testdata/) (the red-team corpus and pinned
   fixtures) and [.redteam/](.redteam/) (the findings archive). If you claim a
   behavior, cite the fixture that pins it.

## The three-decision rule

The owner personally approves exactly three classes of change; everything else
is gate-decided or agent-decided with evidence:

1. **Grants** — `.belay-policy` and `.belay-audit` changes.
2. **Retractions** — a soundness-retraction ledger entry in docs/GRAMMAR.md.
3. **Milestones** — declaring a milestone landed (the README status line).

A gate flag outside these three defaults to **no**. Agents request authority,
never grant it.

## The two-layer flag gate

Dangerous flags are selects, not grants. Layer 1 is the human-owned
`.belay-policy` / `.belay-audit` file, which holds the pre-authorized grants.
Layer 2 is the flag, which only selects among grants already authorized there.
A flag can never confer authority the files did not grant, and agents must
never create or edit those files. This is S2: trust binds to content the
system signed, never to spelling or to an agent-passable argument.

## House rules

- **Never edit a generated block.** `docs/BUILTINS.md`, `docs/REFERENCES.md`,
  and the wiki are generated. Change the source and re-generate
  (`belay verbs --markdown`, `belay refs`).
- **Diagnostic codes and hint texts are API.** Agents key retry policy on
  both; renaming a code or rewording a hint is a compatibility event.
- **A verdict change is deliberate or it is a bug.** A PROVEN claim that
  stops being proven requires a named soundness retraction in the ledger plus
  a pinned test. "No silent security regressions" is enforced, not promised.
- **Undecided teaches.** UNKNOWN is an honest verdict, never a failure to
  hide and never counted as proven (P2).

## Every PR runs the corpus

Before claiming anything landed:

```sh
go vet ./...
go test ./... -timeout 30m        # the C-compile tests are the slow tail
go run ./cmd/belay test           # the pinned red-team corpus: 154 fixtures
```

All three must pass. If a fixture's expected verdict changes, that change is
the headline of the PR — it names the retraction or the fix that justifies it.
A count change (154 today) is likewise deliberate: fixtures are added with
their sidecars, never skipped.

## Reporting a bug

Use the issue templates. The bug template asks for what makes a reproduction
agent-friendly: the belay build, a minimal source snippet, the expected vs
actual verdict, and the exact exit code (2 program error · 3 undecided · 4
runtime). Security issues go to the private channel in
[SECURITY.md](SECURITY.md), never to the public tracker.
