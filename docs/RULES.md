# Belay design rules

**Status: GENERATED-ADJACENT.** This is the public distillation of Belay's design rules; the authority record lives outside the repository by design. It is not the authority: when this file and the record disagree, the record wins and the drift is a finding.

**How to cite a rule.** Cite by pillar and letter — P1–P4, S1–S3, A1–A2 — never by a retired number. The codebase, tests, and docs use this form. A rule belongs to the pillar whose failure it prevents.

## The pillar key

The nine rules are what the language hangs on. Everything else is a decision that serves them.

### PROVABLE — the language earns trust by what it can show

#### P1 — The signature is the review surface.

Every guarantee, boundary, and authority is a claim written where a reviewer reads it: contracts and laws on the signature, capabilities in the parameter types, scopes and lifetimes in the types. If a property is not stated there, a reviewer cannot be asked to trust it. Review claims, not bodies; the machine proves the body respects them.

#### P2 — Undecided teaches, refuted rejects.

An undecided obligation — a `requires`, a call obligation, a field guard, an unproven `ensures` or law — is reported honestly and never counted as proven; a refuted claim blocks every surface. Undecided is teaching, refuted is a wall; a verdict never claims more than its evidence. The class × door × exit matrix is the definition of "reported honestly": undecided is neither exit-0-and-forgotten nor universally fatal.

#### P3 — Provability only grows.

A claim provable yesterday stays provable today; the one permitted regression is a mandatory, named soundness retraction — a verdict found unsound is retracted by name, recorded, and never silently lost. Strengthen freely, weaken only under a recorded gate; retractions are corrections, not drift.

#### P4 — Policies are provable, mechanisms are auditable.

What a program may do — the policy — stays in the language, where the machine can prove it; how it is done — the mechanism — lives outside, in an audited, content-pinned module. Prove the permission, audit the implementation.

### SAFE — the language fails toward denial

#### S1 — Fail closed.

Nothing is silently skipped, dropped, or exit-zero: every recorded obligation is either enforced by the class × door × exit matrix or is an error exactly where that matrix says error, and no route, claim, or resource goes unaccounted. An unaccounted obligation is a bug; an accounted one has a named exit. S1 claims accounting, not uniform fatality — each obligation class names the door that decides it and the exit that says so.

#### S2 — Bind trust to content, never to spelling — including the executing artifact.

Trust decisions reference hashes, declared order, or structure, never names; the binding that grants trust is a system-signed, environment-injected grant, never an agent-passable flag, and it binds the artifact that actually executes, not merely its declaration. Content earns trust; the system signs the grant; the agent can request but never grant; the hash covers the binary. The human-owned `.belay-policy` and `.belay-audit` files are transport, never the authority.

#### S3 — Scoping is total.

No unscoped elevation: authority is bounded, and its bounds and lifetime are structural — derived from the type, not promised in a comment. A scope cannot be widened, escaped, or forgotten; the type carries the bound.

### AGENT-FIRST — the loop stays alive

#### A1 — Every rejection is local, cheap, and points at the next move.

The compiler teaches at the moment of need: structured diagnostics, did-you-mean candidates, typed holes stating the expected type, counterexamples tracing the failing flow. A rejection that does not name the next move is a rejection the agent cannot use.

#### A2 — Knobs are declared, not ambient.

Anything tunable ships as a named setting with a sane default; nothing is a magic constant, and nothing is read from the ambient environment behind the program's back. A knob that weakens a gate is a grant (S2), not tuning. Tune explicitly, never by drift or by ambient state.

**The shared matrix.** P2 and S1 both delegate the per-door definition of "accounted" to the class × door × exit matrix. The matrix is normative in [docs/GRAMMAR.md](docs/GRAMMAR.md); no cell is silent.

## Governance: the monotonicity family

One shape recurs: growth is free, weakening is gated, and every gate is recorded. An agent may add or strengthen a law freely; weakening requires the recorded retraction process (P3). The retraction is named, recorded, and pinned by a test — never silently lost.

Agents request authority, never grant it. `.belay-policy` and `.belay-audit` are human-owned and live above agent-writable source; a dangerous flag only selects among grants already authorized there and cannot itself confer one. Authority is system-signed and environment-injected; the files are transport.

The dictionary grows freely; it shrinks or changes semantics only under the gate. A new decidable verb is always safe because it only adds expressiveness within the fragment; removal or a semantic change requires human sign-off plus a migration. Project composites follow the same rule: their definitions are frozen and versioned, and an edit is a semantics change.

The checker grows by graduation, not by plugin. Packs extend the dictionary — verbs, laws, fns, types, and foreign declarations as Belay source, resolved and re-proven by the consumer's checker. The kernel extends the analyzer. A genuinely new kind of check surfaces as demand through a pack, then enters the kernel dictionary through the gated monotonicity process. A pack may not carry checker code: that would be a silent self-grant of trust, would break reproducibility, and would enlarge the trusted base to every installed pack.

Compatibility is the D-V1 promise. Within a major version, source compatibility holds; diagnostic codes and hint texts are API; the committed replay-record format and the foreign wire codec are versioned; fuel counts are measurements, not API. See [docs/GRAMMAR.md](docs/GRAMMAR.md).

The family has the same shape wherever trust grows:

- **Laws** — add or strengthen freely; weaken only by recorded retraction (P3).
- **Dictionary** — grow freely; shrink or change semantics only under the gate.
- **Project composites** — new definitions are free; definition changes are gated.
- **Authority** — request freely; grant only from authority already held (S2, S3).
- **Lemma tiers** — candidate → settled is free; settled → candidate is gated.
- **Foreign trust** — promotion to trusted requires audit and a content pin; any content change demotes until re-audit.
- **Checker surface** — vocabulary arrives through packs; analyzer changes graduate through the kernel.

## Banked spec rules

These are settled positions outside the nine-rule pillar key. They bind roadmap and implementation choices.

- **Checked surface over foreign verbs.** Widen only by adding checked surface — typed routes, scoped queries, taint-consuming escape verbs, typed-token identity bridges — never by raw foreign verbs, which erode the signature-review model. A gap that forces agents into unchecked code outranks one that merely blocks a feature.
- **Ecosystem-convention defaults.** Where a semantic choice has a cross-language standard, agent-first decides by default: agents carry the standard's expectations, and deviation requires a named, consumer-driven reason, not a preference.
- **ASan gate in the same increment.** Every new C surface lands with its ASan harness in the same commit; there is no deferral.
- **History as data.** Sorted-key iteration is the canonical map order; programs record history as data (a list alongside, or a `created_at` pattern), and an insertion-order view is a named future gated on a consumer.

## Where each rule is cited

`belay refs` indexes where each rule is cited in code; the reference list is [docs/REFERENCES.md](docs/REFERENCES.md). Use it to find the test or implementation that enforces a rule, not to replace the rule text.
