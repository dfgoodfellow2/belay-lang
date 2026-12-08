# The Numeric Tier (NT arc) — design note (2026-12-04)

Status: DRAFT — structural forks ratified in session (D-N1 type-level scale, D-N2 the dimensioned-
quantities recon rides in the arc, D-N3 the hardware-IEEE Float tier is a NAMED FUTURE with its
determinism contract pre-written); and the CHOSEN PAIR ratified
(2026-12-04): `Decimal<scale>` + Decimal-endpoint intervals — BOTH rungs will be built; note RATIFIED 2026-12-04; NT arc queued behind Tier 1.
Demand: the Diet_Tracker record's #1 ("the single biggest wall — fitness, finance, and science — half
the viable backend domains — are non-integer domains"), the attendance hypothetical's FRICTION-2, and
the earlier money-safety analysis (the wrapping ring, silent-wrap on overflow for money). Two consumer
reports, one demand shape: scaled quantities, not raw floats.
Research ground (swept 2026-12-04): Q-formats in DO-178C avionics (fixed-point as certified practice);
IBM/decimal practice; **IEEE 1788-2015** (interval arithmetic is an IEEE STANDARD with reference
implementations; its fundamental theorem is law-shaped: "Thou Shalt Not Lie — the interval contains the
exact value(s)"); **CGAL's filtered exact predicates** (fast tier + exact backstop, escalating when the
filter is inconclusive — the fail-closed-escalation principle); **exact real arithmetic** (iRRAM, the
ERC paradigm — a Real is a certified claim at requested precision); **uom** (Rust: dimensioned
quantities as pure types, zero runtime cost); the determinism threats for hardware floats (FMA
contraction — `-ffp-contract=off` is the field's established guard; libm transcendental divergence —
MPFR/CRlibm correctly-rounded implementations are the answer).
Rejected: software IEEE binary float (Berkeley SoftFloat — worst of both worlds); posits (no mainstream
hardware, research-watch); residue number systems (no ordering — laws break).

## The ladder (philosophy-ordered; each rung more exact, less convenient)

| Rung | What it is | Precedent | Belay status |
|---|---|---|---|
| `Decimal<scale>` | Int + type-level scale | Q-formats, decimal practice | **THE ARC** (ratified D-N1) |
| Dimensioned quantities | newtype records + conversion laws | uom — pure types, zero cost | **rides in the arc** (D-N2, recon) |
| Interval tier | `[lo, hi]`, guaranteed containment | IEEE 1788-2015, Gappa, Arb+Lean | **THE FALLBACK RUNG — ratified in the pair** (2026-12-04) |
| Filtered exact | fast tier + exact backstop | CGAL | the ladder's combination PRINCIPLE |
| Exact real (ERC) | certified precision on demand | iRRAM, RealLib | the exactness ceiling, far future |
| Hardware IEEE + contract | banned `==`, proven `near()`, pinned emission | the field's practice | **named future with contract pre-written** (D-N3) |

**The ladder is a decision record, not a build list.** The arc implements exactly ONE numeric type —
`Decimal<scale>`, the one idiom for scaled quantities. The other rungs are research entries
documenting why they are NOT built (rejected, or named-future with a narrow trigger); the one-idiom
rule governs the user surface and the built kernel, and due diligence over alternatives is what
justifies having exactly one. The only genuine second-idiom risk is the Float named future —
trigger-narrow, ranked last, contract pre-written so it lands honest or not at all.

**The fallback reading — and the rule that governs it.** The ladder can also be read as a FALLBACK
list: the convenient tier's undecided computation escalates to the more exact rung. That is the
ladder's eventual SHAPE — CGAL's filtered-exact principle is exactly such a chain — but only under
one rule: **escalation is explicit and declared, never ambient.** If rung A's expression could
silently mean rung B's arithmetic depending on whether a fast path was conclusive, the same
expression means different things on different days — the ambient semantic-lie class the language
kills everywhere else. When escalation exists, the program states it (a law at the interval tier, an
explicit exact re-check), the checker sees it, the pin records it. Fail closed, applied to the ladder
itself: uncertainty escalates visibly, never ambiently. Today, with one rung built, there is no
fallback — an undecidable computation gets an honest `unproven`.

WHY a ladder and not a single tier: the diet report's options (a)/(b) were a false fork — the research
says the answer is rungs, each with its honesty tier, and CGAL's filtered-exact principle is how they
compose: a fast tier's inconclusive decision ESCALATES to the exact tier rather than guessing. Fail
closed, applied to arithmetic.

## The arc: `Decimal<scale>`, type-level scale (D-N1)

**The type.** `Decimal<2>` is a distinct record-backed type — an Int with a compile-time declared
scale. Mixing scales is a TYPE error, not a runtime check. The wire encoding stays Int (the scaled
value: `Decimal<2>(25.00)` wires as `2500`) — which means event payloads stay wire-bindable WITHOUT
opening R1's grammar (the FRICTION-1 gap is unaffected; Decimal rides the existing Int wire shape).
Literals: `1.25` parses to the smallest scale that fits (or requires annotation — arc-internal
decision, recorded when decided).

**The arithmetic.** Addition/subtraction: same-scale only (mixing is E_TYPE — the uom lesson: no
implicit conversion, conversions are NAMED laws). Multiplication composes scales: `Decimal<2> ×
Decimal<2> → Decimal<4>` — the scale system tracks it, and EVERY scale-crossing operation carries a
DECLARED ROUNDING function (the honest core: rounding is where proofs get hard, so it is explicit —
each op's summary claim states its rounding, e.g. `ensures round_half_up(res) <= x`). Division:
declared rounding mandatory. WHY declared rounding: a proof over `Decimal` is a proof over Ints plus
a stated rounding function; unstated rounding is the silent-lie class the language kills everywhere
else. **The rounding policy is declared ONCE — program-level or type-level, never per-op.** WHY:
per-op rounding modes would fragment the one idiom into N idioms at every multiplication; a single
declared policy (the with-grant lesson: declared once, visible, reviewable) keeps the surface at one
way to write arithmetic, and the ops inherit it.

**The prover surface.** Comparisons and the closed-claim machinery see through the scale (a
`Decimal<2>` comparison is an Int comparison on scaled values) — so the existing z3-free prover and
law machinery decide Decimal laws WITHOUT a new solver. The money-safety question (silent wrap) gets
its answer here: overflow behavior is DECLARED per the existing ring semantics and the field-check
pattern applies (bounds as field checks), with refusing arithmetic staying the named future it was.

**The dimensioned-quantities recon (D-N2, rides in the arc).** `Decimal<3>` kg IS a dimensioned
quantity. The recon confirms what uom's design suggests: `type MassKg { milli: Int }`-style newtype
records + no implicit mixing (the type system already refuses) + `law lbs_to_kg_roundtrips`
(provable arithmetic) may need ZERO language — the deliverable is the worked example + card teaching,
or a small ergonomic seam if the recon finds friction. The diet tracker's killer bug class (kg/lb
round-trips) is the acceptance: the round-trip law PROVES.

## The chosen pair (ratified 2026-12-04: BOTH rungs will be built)

The numeric architecture is TWO types, one job each — small, and single-idiom (a value is a
`Decimal<scale>`; an honest enclosure is an `Interval`):

- **The fast rung: `Decimal<scale>`** — the everyday tier, Int-backed, decidable proofs.
- **The fallback rung: Decimal-endpoint intervals** — two Ints and an outward-rounding rule. `√10`
  at scale 3 is `[3141, 3142]`; directed rounding over Ints is EXACT (floor/ceil are exact on
  Ints), so the tier carries no hardware floats, no libm, no FMA hazard, no transcendental
  divergence — floats-with-Ints all the way down, determinism by construction.

WHY intervals and not exact rationals as the partner: the fallback rung must handle what escapes
Decimal — division with non-terminating expansion (1/3), roots, ratios — and there the candidates
split. Rationals are exact but DEAD-END: √10 has no rational answer, so the escalation returns the
correct-but-useless "no exact rational exists" on exactly the computations that escape Decimal.
Intervals never dead-end: every real value gets an honest enclosure, and an EMPTY interval is
itself a proof (no solution exists). The result is a claim shape the checker already understands —
"the true value is within [lo, hi]" records like a contract claim; the width is the honest cost
statement; containment ("Thou Shalt Not Lie") is the tier's invariant, checkable by construction;
and the one unsound direction — a computed interval NARROWER than the arithmetic justifies — is
exactly what a pinned fixture kills.

WHY the pair keeps the one idiom: two types, two verbs, two jobs — a value is a Decimal; an honest
enclosure is an Interval; mixing is a type error. The escalation is the explicit, declared form
(the run-loop rule): Decimal's division at declared scale either applies the program's single
rounding policy (normal path) or the program DECLARES the interval form for a guaranteed
enclosure — the checker sees it, the pin records it, never ambient.

The adoption consequence: the Diet_Tracker adaptive-TDEE engine — the reason the bounded-slice
verdict kept the engine in Go — is weighted least squares: running sums (Decimal) over divisions
and ratios (intervals). At this pair the engine becomes PROVABLE-BOUNDS in-language. The strongest
reason the slice had to stay small dissolves.

## Named future: the hardware-IEEE Float tier with its contract pre-written (D-N3)

With the pair ratified, the Float tier is even less needed: scaled quantities are Decimal,
provable real computation is Intervals — the contract below is kept pre-written for the day a
consumer needs raw in-language IEEE, which the pair makes unlikely.

No current consumer needs in-language Float — the bounded-slice verdict keeps the TDEE engine in Go.
But the contract is written NOW so the future arc's design is already honest:
1. `==` banned (E_TAINT-class refusal); `near(x, y, eps)` with a PROVEN summary claim.
2. The compiled emitter pins `-ffp-contract=off` (and never fast-math) — FMA contraction is the
   field's #1 determinism threat and the fix is established.
3. Transcendental policy documented (libm diverges per platform; correctly-rounded MPFR/CRlibm-class
   is the answer if transcendentals ever enter).
4. The interval tier (IEEE 1788-2015) is the PROVING story for real computation when it lands:
   values become `[lo, hi]` with guaranteed containment — instead of proving the value, prove the
   bound. Directed rounding mandatory (plain round-to-nearest is unsound for bounds — the field's
   own finding).
5. CGAL's filtered-exact principle recorded as the ladder's combination rule: fast tier + exact
   backstop, escalate when inconclusive.

## Increments (proposed)

- **NT-1** — `Decimal<scale>`: grammar + check + runtime + compiled (the fast rung). Same-scale
  arithmetic, scale-composing multiplication/division with declared rounding, the summary claims,
  the prover passthrough, Int-backed runtime with interpreter↔C differential parity.
- **NT-2** — the fallback rung: `Interval` over Decimal endpoints — outward rounding, the
  containment invariant as a LAW, the empty-interval proof, the explicit escalation form, pinned
  fixtures for the unsound direction (a computed interval narrower than the arithmetic justifies).
  IEEE 1788-2015 is the crib.
- **NT-3** — the dimensioned-quantities recon + the conversion-law worked example (kg↔lb round-trip
  PROVES) + the TDEE-shaped acceptance (sums over intervals) + the card line.
- **NT-4** — docs (BUILTINS/GRAMMAR) + fixtures (round-trip, scale-mixing refusal, rounding claims,
  containment, empty-interval).

Gate discipline per increment: the full house gate.

## Named futures

The filtered-exact escalation principle, exact real arithmetic (ERC) as the ceiling,
refusing/saturating arithmetic for money (already named), the Float tier per the pre-written
contract.
