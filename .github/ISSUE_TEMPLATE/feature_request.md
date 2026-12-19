---
name: Feature request
about: A checked surface that should exist — widen by adding checks, not by removing them
labels: enhancement
---

Feature requests in Belay follow the language's own rule: **widen by adding
checked surface, never by raw escape hatches** (docs/RULES.md, banked rules).
A proposal that would let agents do unchecked things is declined by default,
however useful it looks.

**The gap**

What can you not say, check, or run today? Name the surface: a verb, a
capability, a diagnostic, a door behavior, a tooling verb.

**The checked-surface shape**

If the compiler should learn it: what would the signature carry, and what
claim would the checker verify? The best requests read like a `requires`/
`ensures` line and a diagnostic code for the failure case.

**Why checked beats convenient**

Where does the unchecked alternative send people? A gap that forces agents
into unchecked code outranks one that merely blocks a feature.

**Who needs it**

The concrete loop this serves — an agent writing a backend, a human
reviewing claims, a deployment flow. Reference the fixtures or docs that
show the friction.
