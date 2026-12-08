# Composite Keys (R3d) — design note (2026-12-05)

Status: DRAFT — the demand is ratified (the attendance cells case: keyed by student × course ×
day); the OPTION fork is presented for ruling. Context: R3a/b/c (the contains verb, Set<T> over
Map, map comprehensions) are ratified in one arc; R3d is the composite-key piece, deliberately
its own design because it is a type-system decision, not an ergonomics one.
Ground: `.redteam/typed-keys-design-note.md` (Option D — the sorted association list end-state,
`Map<K: Ordered, V>`, deferred behind a measured consumer trigger; "verbs cheap, types expensive");
the Map recon (2026-12-05): Map is an INSERTION-ORDERED association list at both tiers, deterministic
by construction, linear-scan lookup with scalar-only keys.

## The corrected cost (the simplification)

An earlier framing priced record keys as needing an ORDER on records. That is wrong for the current
backing: the association list's lookup is a **linear scan with EQUALITY**, and record equality
already exists (structural, `equalValues`). **Record keys need only equality** — cheap. Ordering
belongs to Option 3 (the sorted/binary-search end-state), not to record keys.

## The sequencing analysis (user challenge, 2026-12-05: "if 3 is the end-state, why not go directly to 3?")

The answer is a collision the note had not made explicit: **Option 3 conflicts with the iteration
pillar.** Map's stated design pillar is "The slice IS the order — deterministic iteration"
(`interp/value.go:203-213`), realized today as INSERTION order and pinned by tests
(`TestCollectionLoopMapInsertionOrder`; the RenderJSON `{"b":2,"a":1}` pin). Option 3 (sorted
insertion + binary search) maintains the slice in KEY order — iteration becomes key-sorted, not
insertion-ordered. That is a SEMANTIC change to existing Map behavior: under the versioning promise
(D-V1, source compat within a major), silently changing a program's map-iteration order is a
breaking change.

So "go directly to Option 3" costs one of two bad shapes: (a) break the iteration pillar for
existing maps — a D-V1 violation — or (b) split the idiom (a sorted-map KIND alongside
insertion-ordered maps) — two map idioms, which the one-idiom rule forbids.

The honest accounting of Option 2's work under Option 3: the checker's record-key admission carries
over 100% (Option 3 needs the same admission plus the ordered constraint); the record-equality arm
is SUBSUMED, not removed (binary search's three-way compare contains it as the `==` arm); the
fixtures carry over as Option 3's benchmark; only the linear-scan LOOP SHAPE is replaced — the
smallest piece. Most of Option 2's work is needed for Option 3.

And the decisive sequencing fact: **Option 2 creates the consumer whose measured cost fires
Option 3's own recorded trigger** (a MEASURED O(n) scan cost on a named consumer — the
typed-keys note's condition). The trigger cannot fire without the consumer existing. Option 2 is
therefore not a detour from Option 3 — it is Option 3's prerequisite and its evidence. When the
trigger fires, Option 3 lands as a VERSIONED change (announced, migration-noted, under the
promise's major-version rules) — not a silent upgrade.

## The options

1. **Nested maps** — `Map<Int, Map<Int, Map<Int, Cell>>>`: free TODAY, zero language. The honest
   cost is the agent experience: three levels of nesting is exactly the ugliness that pushes agents
   back to List-scans (the FRICTION-2 failure mode). Documented as the interim pattern, not the answer.
2. **Record keys (the LEAN)** — `Map<CellKey, Cell>` where `CellKey` is a flat record of scalar
   fields: requires (a) the checker admitting record-typed keys (flat records of Int/String/Bool/
   Decimal fields — one level, no nested records as keys), (b) `mapKeyIndex` comparing record keys
   structurally (equality exists), (c) the C mirror in `bel_key_eq`. No ordering, no new type, no
   grammar. Records are immutable values — stable keys by construction. This COMPLETES the
   keyed-state idiom: the attendance case becomes expressible as written.
3. **The full typed-keys end-state** — `Map<K: Ordered, V>` with sorted insertion + binary-search
   lookup: the biggest, and its recorded trigger (a MEASURED O(n) scan cost on a named consumer) has
   not fired. Record-key equality (option 2) is the natural precursor — the ordering machinery
   option 3 needs would be added then, not now.

WHY option 2 is the lean: it extends the EXISTING key domain rather than adding a type (one idiom:
Map stays Map, keys just get richer); it is equality-only (cheap, both tiers); it makes the named
consumer's case expressible; and it does not pre-empt option 3 — the sorted end-state can still
land later with its measured trigger, inheriting record ordering when it does.

## The design questions for ruling

- (a) Which records may be keys: flat records of scalar fields (Int/String/Bool/Decimal), one level
  — nested records as keys are refused (key depth is a determinism/clarity boundary). Ratify?
- (b) Backing stays insertion-ordered with linear scan + structural equality — no sorted iteration,
  no binary search in this arc. Ratify? (Option 3 stays the named future with its measured trigger.)
- (c) The prover surface: map CONTENTS are already opaque (comprehensions → opaque list constants;
  non-length map claims UNKNOWN) — record keys change nothing there. The field-claim route
  (constructed keys, constant endpoints — the interval precedent) is where record-key claims prove.
  Confirm.

**RATIFIED (user, 2026-12-05):** (a) flat records of scalar fields
(Int/String/Bool/Decimal) as keys, one level, nested records refused; (b) the backing is the
SORTED-KEY order (the Map semantic ratified 2026-12-05 — sorted-key iteration is now THE semantic)
with linear scan + structural equality; binary search stays Option 3's named future with its
measured trigger; (c) the prover surface unchanged — record-key claims prove via the
constructed-field route. RK-1 implements (a)+(b)+(c). Note: the sorted semantic pulls the
structural-lexicographic record compare in (an ordered key is required to insert into a sorted
slice) — it composes the per-field comparisons that already exist.

## Increments (proposed, if option 2 is ratified)

- **RK-1** — the checker admits record-typed keys; `mapKeyIndex` compares record keys structurally;
  the C `bel_key_eq` record case; the map literal/construction paths type-check record keys.
- **RK-2** — tests/fixtures: the attendance-cells shape (`Map<CellKey, Cell>` — replace-or-append on
  the composite key), the key-equality edge (same fields, different construction order — equal),
  the one-level refusal (a record containing a record as a key refused), parity differential, corpus
  count.
- **RK-3** — docs: GRAMMAR's Map section gains the record-key case + the option-3 named-future note.

Gate discipline per increment: the full house gate.

## Named futures

Option 3 (the sorted end-state: `Map<K: Ordered, V>`, binary search, sorted iteration — trigger: a
measured O(n) scan cost on the record-key consumer); two-variable linear relations in the prover
(the interval-endpoint law companion); solving ops for computed empty intervals.
