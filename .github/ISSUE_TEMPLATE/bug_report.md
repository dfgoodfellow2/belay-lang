---
name: Bug report
about: A verdict, exit code, or diagnostic that is wrong, silent when it should speak, or loud when it should not be
labels: bug
---

Reproducibility is the bar: a bug report is a fixture, not a feeling. Fill
every field; a report without a snippet and an exit code cannot be triaged.

**Belay build**

How you are running belay and, if known, the git revision or install method
(`go run ./cmd/belay ...`, an installed binary, etc.). There is no
`--version` flag yet — name the build honestly. For generated projects,
paste the `toolchain` line from the project's `belay.toml`.

**Source snippet**

The minimal `.belay` file that shows the bug. Delete everything that does
not change the behavior; the smaller the fixture, the faster the fix.

**Expected vs actual verdict**

What you expected — PROVEN / VIOLATED / UNKNOWN for `belay proof`, a check
verdict, a run result, an error code — and what you actually got. If the bug
is a diagnostic, paste the exact structured output.

**Exit code**

The exact exit code:

- `0` — clean or, for `proof`, all claims decided proven
- `2` — program error (a typed hole, a violated claim, a check refusal)
- `3` — the proof gate could not decide a claim (unknown is never reported as proven)
- `4` — a runtime stop (E_FUEL, a runtime E_HOLE, E_FOREIGN, E_NO_MAIN, E_RUNTIME)

**Environment**

OS and architecture, `z3` availability for proof/verdict issues, and anything
else that makes the reproduction honest.

**Privacy**

Strip secrets from the snippet. The store is the human's; never paste
`belay secrets` output — agents and reports never include secret values.
