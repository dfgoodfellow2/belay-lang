# The Trace-Pin Arc — design note (2026-12-04)

Status: RATIFIED 2026-12-04 — all decisions ratified in session with the user: (D1) check refuses an unpinned runloop, (D2) ensures <law> rides in the arc (concrete evaluation; symbolic final-state proof is the named future), (D3) the distinct belay pin --update verb. TP-1..TP-3 complete (ea11b870, 9b3dffde, 93e8676e); arc complete 2026-12-04.
Authority record: `~/Obsidian/Brain/topics/programming/security-first-agent-first-language-design.md`, session 109+.
Sequenced after: the spine-hardening batch (a36d4f0 → d053bf4) and the runloop-laws arc (39579d9 → 59892e1), both landed.

## The rule

A `runloop` form with no declared pin is a **check-refused state** (`E_RUNLOOP_UNPINNED`) — the same shape
`at_most(N)` applied to unbounded iteration (`E_LOOP_UNBOUNDED`): the state is made visible and refused at
the same door. The pin declares a **committed replay record**; the doors verify it. The trace stops being
invocation-scoped (something handed to `run --events`) and becomes owned: committed, named, checked, and
noticed when a handler edit silently changes the replay.

WHY: the runloop already runs from a finite trace, but that trace exists only at invocation. The dogfood
fixed this with a corpus `run.expect` sidecar — process, not language. A pin that is process is a pin the
next agent can skip; a pin the language demands is a pin that exists.

## Syntax

```
runloop apsis_spine
  on inbox(SpineMsg)
  capacity 4096
  drain at_most(8192)
  state MasteryState
  init init_state()
  invariant spine_consistent
  ensures ladder_ascending
  pin "apsis_spine.trace"
{ ... }
```

Two new clauses on the runloop header, both optional in form but `pin` is mandatory in effect (its absence
is the refusal):

- `pin "<file>"` — the committed replay record, a sidecar next to the source.
- `ensures <law>` — names a **declared `law`**; evaluated over the final replayed state.

## The record

One sidecar per pinned loop: one line per event (constructor + payload fields), a state digest per event,
and the final state digest. Byte-exact and deterministic; the format is pinned by a fixture. Payloads are
carried in full — the multi-payload enum truncation defect was fixed in fmt (`CaseParams()`, e0f8209), so
the record may carry what the trace carries.

## The four checks, four different frauds

| # | Check | Door | Error | Fraud it kills |
|---|---|---|---|---|
| 1 | **Arm coverage** — the record exercises every dispatch arm ≥ 1; decidable statically (distinct event constructors in the record vs arms declared) | check | `E_PIN_ARM_UNCOVERED` | the empty/trivial trace — an agent committing a one-event record to claim pinnedness |
| 2 | **Invariant per event** — the declared invariant evaluates after every replayed transition (existing machinery: runloop-laws arc) | run + build replay | `E_RUNLOOP_INVARIANT` | the bad mid-state the trace happens to pass through |
| 3 | **Digest compare** — the replayed trace is compared against the record; the FIRST differing event is named (index, arm, state delta) | run | `E_REPLAY_DIVERGENCE` | silent drift — a handler edit that changes the replay without anyone noticing |
| 4 | **Ensures over the final state** — the named law evaluates over the final replayed state; concrete evaluation, not symbolic | run + build replay | `E_PIN_ENSURES` | the unquestioned regeneration — the record regenerated to match whatever the new code does |

WHY law-only (no inline expression): the Goodhart. An agent can write `ensures true`; it cannot silently
weaken a committed law — editing `law ladder_ascending:` is a visible review event in the fixture itself.

WHY concrete evaluation (not symbolic): the replay is concrete, so evaluating the law over the final state
is exact and rides the existing invariant evaluator (`bel_loop_N_invariant` machinery in the compiled tier).
Symbolic proof of a symbolic replay's final state is real verifier work with low marginal value here — it is
a named future.

WHY the final-state digest is not enough: the digest pins THIS trace's endpoint bytes. The ensures pins a
property that survives regeneration — it is what constrains what a legitimate regeneration may produce.
Without it, `belay pin --update` is mechanically always green and the review convention is pure trust.

## Door matrix (ratified)

| Door | Behavior |
|---|---|
| `check` | Refuses an unpinned runloop (`E_RUNLOOP_UNPINNED`). Verifies the record exists and parses (`E_PIN_MALFORMED`), arm coverage (`E_PIN_ARM_UNCOVERED`), and that the `ensures` law resolves. Does NOT replay — replay is the run door's work. |
| `run` | Replays the stream and compares against the record (`E_REPLAY_DIVERGENCE`, first differing event named); evaluates the ensures over the final state (`E_PIN_ENSURES`). **Never rewrites the record.** |
| `build` | A pinned loop bakes the committed record by default — no `--events` needed. Unpinned build is unchanged (still needs the stream). The compiled tier also evaluates the invariant and ensures during its replay. |
| `serve` | **Never loads a pin.** The live stream is unchanged; production pays nothing for the pin. |

WHY check refuses (not just run): it mirrors the `at_most` shape exactly — unbounded loops are refused at
check (`E_LOOP_UNBOUNDED`, fixture `it2_unbounded_counted_loop`), and an unpinned loop is the same species
of silent state. Migration is small: the three runloop fixtures gain pin clauses and records.

WHY build default-bakes the record: CS-2-ii already proved the compiled replay is byte-identical to the
interpreter's. The committed record is therefore a valid bake input — the adoption win costs nothing new.

WHY serve never loads a pin: the trace-bloat pitfall. Pins are gym artifacts — determinism claims for CI and
review — not production machinery. The serve tier's contract is unchanged.

## Regeneration (ratified: distinct verb)

`belay pin --update` (re)writes the record for a declared pin: it replays, regenerates the record, and
evaluates the ensures — regeneration can FAIL with `E_PIN_ENSURES`. `run` never rewrites. WHY: the
transcript shows regeneration intent explicitly; the separation between "verify" and "re-assert" stays
visible; the card's review convention (the human approves the regenerated record) lands on a mechanically
backed approval instead of trust.

## The five seeded pitfalls, walked

1. **Purity** — pinned loops fold over the trace alone. Already structural: v1 handlers are pure over
   (state, event), and the spine's `Timer(now)` is the canonical pattern — time is trace-carried. The card
   states the rule; no new enforcement needed.
2. **Which door enforces** — check refuses (ratified D1). The seeded lean (test door + check note) was
   superseded: the `at_most` shape already exists at check and the state is the same species.
3. **Vacuous-ensures Goodhart** — closed three ways: arm coverage is synthesized/static (the agent cannot
   hand-wave it), the ensures must name a declared law (no inline `true`), and the invariant obligations
   remain synthesized per-arm from the runloop-laws arc.
4. **Trace bloat** — serve never loads pins; pins are gym artifacts.
5. **Entrenchment** — the pin asserts, the human approves, the ensures verifies (distinct verb; run never
   rewrites).

## Implementation increments (proposed)

- **TP-1** — grammar + parse + check rows: the `pin` and `ensures` clauses, `E_RUNLOOP_UNPINNED`,
  `E_PIN_MALFORMED`, `E_PIN_ARM_UNCOVERED`; the `belay pin --update` generator verb (it needs no run-door
  comparison to generate); migration of the three runloop fixtures (pin clauses + generated records).
  Ordering note: the verb lands in TP-1 so the fixtures' records are generated by the tool, not by hand.
- **TP-2** — the run door: replay compare (`E_REPLAY_DIVERGENCE`, first differing event named) and the
  ensures evaluation (`E_PIN_ENSURES`); run never rewrites; fixtures for both errors.
- **TP-3** — the build door: default-bake the committed record for pinned loops; the compiled tier's
  ensures call beside `bel_loop_N_invariant`; parity fixture.
- **TP-4** — the card: the spine pattern's pin step becomes language ("pin" in SKILLS.md and GRAMMAR.md —
  the skill-file content vs compiler feature line is decided per failure, per standing practice), plus the
  record-format fixture.

## Named futures

- Symbolic final-state proof (the expensive flavor of ensures).
- R1 enum payloads in traces (already named) interacts: the record carries full payloads once R1 lands.
- Cross-tier pin parity receipts (interpreter vs compiled digests in the audit artifact) — pass 9 territory.

## Gate discipline

Full gate per increment: gofmt / vet / `go test -count=1 ./...` / corpus / ASan with
`TMPDIR=GOTMPDIR=~/Projects/.gotmp`.
