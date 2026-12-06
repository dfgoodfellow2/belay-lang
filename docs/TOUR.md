# The Belay tour — a working, pinned reading log

Start here. This tour walks one small program —
[`testdata/redteam/showcase/src/showcase.belay`](../testdata/redteam/showcase/src/showcase.belay) —
that is a **working, pinned corpus fixture**, not a doc. It is `belay check`-green,
replays deterministically against a committed `.pin` record, and is exercised on every
`belay test --corpus`. Read it with this tour open; `docs/GRAMMAR.md` is the truth.

The domain is a **reading log**: finished books arrive as events, the log folds them into
a durable record, and two routes read identity and a request body. Every construct below
carries a one-line WHY in the source.

**This program is what `belay new <name>` emits, expanded.** The scaffold generates the
same spine skeleton — a pinned runloop, a scoped CRUD resource, and badge-checked
routes — as a checked, pinned, runnable starting point; this tour is a richer worked
example of the same shape.

## 1. Identity is a role, never a caller-claimed string

`role Student` / `role Teacher` declare the identity surface. A route receives a
`Principal<Role>`; there is no constructor, literal, or cast. A write route takes
`Principal<Student, Write>` — the write bit is minted only from a CSRF-verified session.
*WHY:* authority is a proof handed to you, not a field you assert.
→ GRAMMAR "M36 identity", "DbScope<S>: the only row view".

## 2. A sealed event set with an enum payload (R1)

`enum Rating { Poor Ok Great }` is a sealed code set; `LogMsg.Finished(..., rating: Rating, ...)`
uses it as an **event payload**. The wire carries the variant NAME (`"rating":"Great"`) — a
diffable, honest string — and the handler receives the enum VALUE it dispatches on.
*WHY:* a closed set stays closed on the wire; no Int tag to mistranslate.
→ GRAMMAR "IT-5 the runloop", "Event payloads and enum binding (R1)".

## 3. Durable data: records, a sorted Map, a Set

`type ReadingLog` is the loop's state. `progress: Map<Int, Int>` is **sorted by key** — build
it in reverse, iterate sorted (canonical rendering: same content, same bytes). `genres: Set<Int>`
is a view over the same association-list machinery (one backing, two names).
*WHY:* state is data; iteration is content-shaped; a Set is not a second container.
→ GRAMMAR "M15 collections", "Deterministic iteration (sorted keys)", "Sets (R3b)".

## 4. Exact numbers: Decimal<scale>

`sum_rating: Decimal<2>` and `count: Decimal<2>` accumulate exactly; `average_rating` divides
at scale 2 with half-up rounding. `body.target: Decimal<2>` shows the exact JSON capture — a
JSON number converts to the scaled Int when its fraction fits the declared scale, refused
otherwise.
*WHY:* money and scores are exact, not float-approximate; the wire decode is exact and typed.
→ GRAMMAR "NT-1: `Decimal<scale>`", "JSON capture (TF-4b)".

## 5. The closed loop: invariant, ensures, pin

`runloop reading` is a total handler set over the inbox; `capacity`/`drain at_most` are declared
(no ambient limits); `invariant log_consistent` is the induction every `ok` preserves;
`ensures pages_reflexive` is a law evaluated over the final state; `pin "showcase.pin"` is the
committed replay record. The record carries the `{"v":1}` header and a state digest per event.
*WHY:* the input log is truth and state is its fold; a loop without a pin is refused.
→ GRAMMAR "IT-5 the runloop", "The pinned replay record (TP-1)".

## 6. Claims: proven where cheap, honest where not

`law pages_reflexive` (`log.total_pages <= log.total_pages`) is decided **proven** by the
z3-free prover at check — no solver. The field claim `total_pages >= 0` makes
`law pages_nonnegative` provable too. The `init`/`ensures` rows that the fragment cannot decide
are recorded **unproven** with a reason — never faked.
*WHY:* check teaches, proof enforces; an honest unknown beats a fake green.
→ GRAMMAR "M22 the soundness arc", "NT-1 … the prover passthrough".

## 7. Bounds as runtime guards

`total_pages: Int where total_pages >= 0` is a **field claim**. On `boot()` (constant) it is
proven; on `record` (a symbolic sum) it becomes a runtime guard, reported in `field_checks`.
*WHY:* the checker proves what it can and guards the rest at the boundary.
→ GRAMMAR "M14 field claims", "M22 … field-check pattern".

## 8. The collection family

`List.concat` + `List.sort` (stable), `Map.merge` (right-wins), `Set.union` — the family-complete
verb set. `route GET /shelf` exercises them in one place.
*WHY:* no collection type is the one an agent stumbles on; verbs land in complete sets.
→ GRAMMAR "The collection family (the family arc)".

## 9. A route with identity, a body schema, and the badge check

`route POST /books (p: Principal<Student, Write>) body NewBook` reads `p.role()` and refuses an
unexpected role — the badge-check pattern. The body schema mixes `Tainted<String>` (HTTP text is
untrusted), `Int`, and `Decimal<2>` (exact capture). A receipt is not a boundary; the role is.
*WHY:* request text enters tainted; identity is checked, not trusted; numbers are exact.
→ GRAMMAR "D-ROUTE", "T-1 body schemas", "TF-4b".

## 10. The pin discipline

The committed `src/showcase.pin` is the replay record: the `{"v":1}` header, one line per event
with its state digest, and the final digest. `belay run --events showcase.trace.jsonl` replays it;
a behavior change diverges loudly and is regenerated deliberately with `belay pin --update`.
*WHY:* a deterministic service is one whose behavior is committed, not hoped.
→ GRAMMAR "The pinned replay record (TP-1)".

## Where next

- **Schema evolution:** [`docs/MIGRATIONS.md`](MIGRATIONS.md) — the deployment
  owns it: ordered migrations, backfills, re-run safety; the kernel reads, it
  does not evolve.
- **The card:** [`docs/SKILLS.md`](SKILLS.md). **The truth:**
  [`docs/GRAMMAR.md`](GRAMMAR.md).

Building a frontend? [`docs/FRONTEND.md`](FRONTEND.md) — decimals cross the seam as strings.
