# The Ergonomics Arc — design note (2026-12-04)

Status: RATIFIED in session — three items, sequenced behind the trace-pin arc (TP-1..TP-3).
Authority: `.redteam/apsis-dogfood-experience-report.md` lines 270–289 (the Agent's voice, 2026-12-03) and
the lead-architect's note on it; spec preference "Explicit is the default" (2026-12-04).
Scope rule: kit and compiler only; no new authority surface; every increment passes the full gate.

## EG-1 — `with` becomes optional for pure loops (the philosophy upgrade)

**The rule.** The runloop's `with` grant list is optional. A grant is REQUIRED exactly when some handler
body (or `init`) references it; a handler that references an undeclared capability is refused
(`E_RUNLOOP_CAPABILITY_UNDECLARED`, naming the capability and the arm). A pure loop — the common case —
declares nothing.

**WHY this is philosophy, not friction.** Belay's identity model is that authority is a type and needs are
legible. The form's current rule forces every loop to carry a grant its handlers cannot use — the spine
fixture's own comment admits it. An unused capability grant is authority NOISE: the reader can no longer
tell which loops actually holdDbCapability. Least-authority means authority is named where used and ABSENT
where unused. The Agent's voice called it "the opposite of the least-authority story the language otherwise
tells"; the upgrade makes the story consistent.

**Details.**
- The grant-coverage check becomes conditional on the grant being declared at all (no grants → nothing to
  cover; a referenced capability is then the undeclared error).
- The self-enqueue shape is unchanged: a handler that sends into its own loop via a granted
  `LoopHandle` names it, so the grant stays required exactly when used.
- The spine fixture drops `with record: DbCapability` and the header comment that documents the forced
  declaration; the two source copies stay byte-identical.
- Acceptance: a pure loop with no `with` checks green; a handler referencing an undeclared capability is
  refused naming arm + capability; the migrated spine fixture is green.

## EG-2 — multi-line constructors, enum payloads, and event declarations

**The rule.** Inside the balanced brackets of the three list positions — enum variant payload lists,
record-constructor argument lists, and `when`-arm event declarations — a newline is whitespace. Nothing
else changes: no multi-line statements, no change to the citation rules, no change to statement
termination.

**WHY.** The Agent's voice: 200-character `MasteryRow(...)` calls, "several parse-fix cycles for no
semantic reason", and the split-constructor failure mode is a bare `expected an expression` that does not
name the rule. The single-line discipline is a parser accident, not a readability decision — the fixture
is shaped by the parser instead of by the reader.

**Details.**
- The widening is exactly the three positions; widening statement-level layout is NOT in this arc (the
  newline-as-boundary discipline is load-bearing elsewhere).
- While the widening lands, the parse error for a premature line break ANYWHERE ELSE must name the rule
  (the P3 refusal in the report's inventory was non-actionable).
- Acceptance: the spine fixture's `MasteryRow(...)` constructions may span lines; a format round-trip
  normalizes them; the three positions' multi-line forms parse identically to their one-line forms
  (differential test: both spellings produce identical ASTs).

## EG-3 — scalar and List min/max (the collection API's first proven builtins)

**The rule.** Two families over `Ordered`, comparison is the pinned `<`:
- Scalar: `min(a, b)`, `max(a, b)` — total, pure, allocation-free.
- List: `xs.min()`, `xs.max()` on `List<T: Ordered>` → `Result<T, E>` — the empty list is a named error
  (the recv-on-closed precedent: fail-closed, no sentinel, no panic).

**Provenance of claims (the at_most summary pattern).** The scalar builtins carry summary claims the
checker records and the z3-free prover decides by bounded case analysis:
`min(a,b) <= a and min(a,b) <= b`; totality `min(a,b) == a or min(a,b) == b`; associativity
`min(min(a,b),c) == min(a,min(b,c))`. If the prover discharges them, these are the corpus's first PROVEN
builtins; if any claim stays undecided, it lands as an honest `unproven` row with its reason — the honesty
mechanism either way.
Honest limit: List-level claims over symbolic lists (`xs.min() <= x` for all x) are the general induction
problem — unproven obligations, same class as laws over threaded state. Recorded as such, not hidden.

**Rejected: a clamp builtin** (user ruling, 2026-12-04: "explicit is usually the default"). Clamp hides a
decision (lo > hi tie-break, inclusive bounds) and would be the only builtin whose arguments need a
contract with each other; `max(lo, min(x, hi))` is the visible expression. The card teaches the
composition as the idiom.

**Details.**
- Naming-collision check across testdata and docs before registration (the core-verb-collision fixture
  class exists for exactly this); report any collision and its resolution.
- `docs/BUILTINS.md` rows for both families; the spine fixture's `clamp_mastery` is rewritten to the
  composition and its hand-rolled version noted in the card as the "before" example.
- Fuel: the scalar pair is branchless (no loop, no fuel); the List pair is a kernel fold (same class as
  existing collection builtins). No new fuel surface.
- Acceptance: summary claims recorded at check; parity interp↔C pinned by the differential suite; the
  empty-list refusal names the error; the corpus grows by the family's fixtures.

## Sequencing and gates

Order: EG-1 → EG-3 → EG-2. WHY: EG-1 lives in `checkRunloop` — TP-1's region — so it starts only after
TP-1 lands; EG-3 is independent of the parser; EG-2 touches the shared parser and gets the widest blast
radius, so it goes last with the other two already landed. Full gate per increment (gofmt / vet /
`go test -count=1 ./...` / corpus / ASan, `TMPDIR=GOTMPDIR=~/Projects/.gotmp`).
