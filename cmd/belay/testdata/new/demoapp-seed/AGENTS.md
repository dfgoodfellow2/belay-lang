# AGENTS.md — demoapp

Rules for agents working in this repository. They are this project's
discipline, not the compiler's; the compiler's rules live in the
references at the bottom.

## Claims live on signatures

- Contracts and laws sit on the signature, where a reviewer reads them.
  If a guarantee is not stated there, it does not exist.
- Strengthen freely: add a law, add a `requires`, prove an `ensures`.
- Weakening is gated: a claim that stops being proven needs a named
  soundness retraction and a pinned test. Never bury it.
- UNKNOWN is an honest verdict. Never count undecided as proven, and
  never weaken a claim to silence a diagnostic.

## The pin is committed, not edited

`belay run` compares against the `.pin` beside the source and never
rewrites it; `belay pin --update` is the only writer and it can fail
(`E_PIN_ENSURES`). Regenerate with review; never hand-edit the record.

## Secrets are the human's

The human runs `belay secrets` (init/set/list/get/generate). **Agents
never invoke secrets commands** — not to read, not to list, not to
"just check". In source, secrets are `Secret<T>` values and taint sinks;
a secret value never appears in code, tests, pins, events, or logs.

## The verdict-diff discipline

Before claiming anything landed: `belay check`, `belay run`, and — when
the claim is symbolic — `belay proof`. If a verdict changes (PROVEN →
UNKNOWN or VIOLATED, a new check refusal, a pin divergence), name the
change in the summary and justify it. A quiet verdict change is the bug
class this rule exists to prevent.

## Authority

`belay.toml` is the project manifest. `.belay-policy` (at the project
root) and `.belay-audit` files are human-owned: agents request authority,
never grant it, and a dangerous flag only selects among grants the files
already authorize. The one exception is birth: `belay new` ships a single
`.belay-audit` grant for the engine declaration the scaffold itself
emitted, hashed from the emitted source — a drifted grant fails the
scaffolder's own check. Do not edit `.belay-policy` or `.belay-audit`;
ask the human for the grant you need.

## References (the compiler repository)

- Design rules: https://github.com/belay-lang/belay/blob/main/docs/RULES.md
- Grammar (the truth): https://github.com/belay-lang/belay/blob/main/docs/GRAMMAR.md
- The agent golden path: https://github.com/belay-lang/belay/blob/main/docs/SKILLS.md
- The worked tour: https://github.com/belay-lang/belay/blob/main/docs/TOUR.md
