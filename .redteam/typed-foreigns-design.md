# Typed Foreigns with Taint Flow (TF arc) — design note (2026-12-04)

Status: RATIFIED 2026-12-04 — all four forks ruled (F1 three-tier verification with the audit-verified status, F2 structured taint, F3 Row-honest first, F4 reference foreigns + the governance gate); TF-1..TF-3 in flight; the TF-4 Decimal JSON capture DEPENDS on NT-1 (the numeric pair) and rides its completion.
Demand: triple-source — the Diet_Tracker record's #2 ("recommended first": typed foreigns with taint
flow across the seam — the unlock that turns "rewrite in Belay" into "adopt Belay where it proves"),
the agent-review-handoff.md top priority (2026-11-28), and the serialization recon's prerequisite
findings (the RecordValue crossing, the Row-vs-record parity hazard, the taint boundary).
The strategic sentence: "adopt Belay where it proves things, keep your Go where it computes" — the
unlock that makes every later feature incremental behind an adopted slice.

## F1 — the contract crosses the seam, verified three ways, named honestly

A foreign declares its contract in Belay (`requires`/`ensures` on the `foreign` declaration) so
call-site analysis sees the promise. The implementation is Go and CANNOT be proven — the checker
has no body to walk. The fraud this enables (declaring `ensures result > 0` on a foreign that
returns garbage, so every call site "knows" something false) is the fake-proof class. The language's
answer everywhere else is prove-it-or-mark-it-unproven; for cross-seam claims the honest substitutes
are THREE verification tiers for one assertion:

1. **The audit gate** — the `.belay-audit` grant is a human's signature that the implementation was
   READ and claims what it declares (trusted-by-fiat made real; the governance rule — who may sign a
   foreign they did not write — is the launch checklist's audit-governance item).
2. **Test-door conformance fixtures** — the foreign's behavior pinned by corpus fixtures (input X →
   output Y, deterministic): a later foreign version that changes behavior fails CI. The pin
   discipline applied to FFI; machine-checked, not proof.
3. **Shape conformance at the boundary** — the unmarshal step verifies the returned structure against
   the declared schema and refuses fail-closed (fields present, types right).

The honesty vocabulary: **a foreign's ensures is never `ClaimProven` — it records a NEW claim
status, `audit-verified`** (audit-read + conformance-pinned). The user's phrasing is the status's
meaning: "we did what we can, and this is the honest truth of the situation." It surfaces at check
and through the pass-9 proof-door seam like every other claim.

## F2 — structured taint (per-field, not wholesale)

Today an untrusted foreign returns `Tainted` wholesale. The ratified shape: **per-field taint inside
structured returns** — the `FieldDecl` machinery already carries declared taint
(`syntax/ast.go:184-189`), so this is "one feature away," exactly as the attendance record said of
the body binder. The Gemini-parse case: `body ParsedClaim { name: Tainted<String>, kcal: Int,
portion: Decimal<2> }` — the meal name stays tainted text, the numbers arrive validated.

**The Decimal tie-in (ratified with the numeric pair):** the JSON parser keeps numbers as raw text
(fractions refused, never truncated). With `Decimal<scale>` in the schema, a JSON number is EXACTLY
capturable — the raw text converts to the scaled Int when the fractional digits fit the declared
scale, refused otherwise. Structured taint + the Decimal pair together make **JSON decode exact and
typed end to end** — strings → `Tainted<String>`, ints → `Int`, "floats" → `Decimal<scale>`, lists
and nested bodies per the existing machinery — without a float parser ever entering the seam.

**COMPLETE (TF-4b):** NT-1 landed, and the Decimal JSON capture now ships in the body-schema binder
for BOTH surfaces (route bodies and `-> body Schema` foreign results): a Decimal field converts the
raw JSON number exactly at its declared scale, refusing a fraction that does not fit. The earlier
"Decimal fields out of scope until NT-1" note is closed.

## F3 — the crossing: Row-honest first (the RT-3 pattern)

Two options existed for how a typed result crosses the wire:

| | Row-honest (the RT-3 pattern) | RecordValue coercion |
|---|---|---|
| Wire machinery | zero — records never cross | unmarshal gains a Record case keyed by the declared type |
| Fabrication story | intact — a Row is opaque and db-owned (anti-oracle) | the wire becomes a record constructor — a malformed payload "builds" a record |
| Review | the typed mapping is visible Belay code | the mapping hides in the runtime |
| Parity | no hazard | the known hazard: Row sorts keys, Record uses declaration Order — a rendered "record" diverges byte-wise from a constructed one |
| Ergonomics | two-step, boilerplate per record type | one-step, arrives typed |

**Ratified: Row-honest first** (`report_stage.belay` is the worked precedent — the Row maps into the
typed record by checked field access), with the coercion held as a later ergonomic ONLY if the
boilerplate proves heavy in practice. With structured taint, the in-language mapping is also where
per-field taint is assigned naturally: the Tainted columns flow into Tainted fields in checked code.

## F4 — reference foreigns and governance

The language repo ships audited reference foreigns (`go.json`, `go.sqlite` precedents) carrying the
declared contracts, the conformance fixtures, and the audit grant. Third-party foreigns are where the
governance rule bites: the launch checklist's audit-governance item (who signs a foreign they did not
write) is the gate. The wire codec is versioned API per the versioning policy (D-V1 item 4) — the
typed seam carries an explicit wire version from day one.

## Increments (proposed)

- **TF-1** — the seam types: foreign declarations gain `requires`/`ensures` with the `audit-verified`
  claim status; the audit gate verifies the declared contract at grant time; the proof-door seam
  surfaces `audit-verified` rows.
- **TF-2** — structured taint: per-field taint in foreign result schemas (FieldDecl machinery);
  the taint flow rules across the seam (untrusted fields stay Tainted into the mapped record).
- **TF-3** — conformance fixtures: the corpus gains foreign-conformance entries (input → output
  pinned; behavior drift fails CI); the shape-conformance belt at unmarshal.
- **TF-4** — the Row-honest generalization: the RT-3 pattern documented as THE pattern (the card
  gains the mapping idiom); the Decimal JSON capture beside it (the exact-number tie-in).
- **TF-5** — docs: GRAMMAR's foreign section, DATA-PLANE-AUDIT.md's seam row, the card's adoption idiom
  ("adopt where it proves").

Gate discipline per increment: the full house gate.

## Named futures

The RecordValue coercion (the ergonomic, only on proven boilerplate pain); a runtime belt for
evaluable foreign ensures (only where cheap); the pack distribution of reference foreigns (the pack
manifest's versioning story).
