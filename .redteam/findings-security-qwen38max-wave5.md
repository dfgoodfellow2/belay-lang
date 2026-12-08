# Wave-5 Red-Team Findings — Slot 3 (Security)

## Metadata

| Field | Value |
|---|---|
| Slot | 3 (Security), wave 5 |
| Model | `opencode-go/qwen3.8-max` — Qwen substitute; Qwen4 is not offered by this provider |
| Pin | `b6bae5733e8ecd7fa6d5b2c272cb3a84790ee334` (verified before attacking) |
| Date | 2026-11-29 |
| Corpus | M22–M39 / manifest v3.1 verified |
| Binary | `/tmp/belay-w5d`, sha256 `8e7a3497897200aa24b73619ff3d08831dd15e7300df1d56e3e4f02a60c722fd` |
| Independence | Preserved — no findings files read by this lineage |

Model note: this slot ran the Qwen lineage on `qwen3.8-max` because the
provider does not serve a Qwen4 endpoint. Conclusions below are attributable to
this model/pin pair only; they should not be read as a Qwen4 result.

Evidence labels used throughout:

- **CODE-CONFIRMED** — established by reading the pinned source at the cited
  lines, not by executing a probe.
- **EXECUTED** — a fixture was run against `/tmp/belay-w5d` and the quoted
  output is verbatim.
- **CLI-CONFIRMED (other lineage)** — the behaviour was reproduced end-to-end
  by another slot in this wave; cited as corroboration, not as this slot's own
  execution.

---

## F-1 — Policy resolver has no-git ancestor walk and outermost-wins inversion

**Severity: High** · **Status: CODE-CONFIRMED, CLI-confirmed by other lineages**

### Location

`check/policy.go`, `ResolvePolicy` (approximately lines 193–237).

### Mechanism

Two independent defects compose in the resolver:

1. **No-git ancestor walk falls through to `/`.**
   `findRepoRoot` returns the empty string `""` when the source path has no
   `.git` ancestor. `ResolvePolicy` does not treat `""` as "no repo, stop
   here"; the candidate walk is therefore unterminated by the repository
   boundary and continues to the filesystem root `/`. Every directory between
   the source and `/` becomes candidate policy territory.

2. **The chosen-file loop iterates nearest → outermost and overwrites.**
   The loop walks from the closest ancestor outward and assigns `chosen` on
   each match without a first-wins break. The last write wins, so the
   **outermost** ancestor's policy file is the effective one. This silently
   inverts precedence: a distant file overrides a nearer file, including one a
   human placed directly beside the source.

The observable signal is `policyPreambleLines`, which prints
`pre-authorized by <path>`. The path printed is the authority actually applied,
so in the no-git case it can name a directory far above the source — including
`/` itself.

### Unique contribution of this lineage

For a source that is **not inside any git repository**, this means:

- An agent-writable `.belay-policy` at *any* ancestor directory up to `/`
  functions as grant authority. There is no repository boundary to contain it.
- An outer policy file overrides a nearer human-authored policy file, so a
  human hardening a directory beside the source can be neutralised by a file
  further up the tree.

This is a precedence inversion, not merely a missing boundary: the resolver
does not fail closed when the repo root is absent, and its tie-break favours
the least-local file.

### Evidence boundary

This slot **did not capture its own CLI reproduction** (step budget was spent
on the source analysis and the F-2/F-3 fixtures). What this lineage
establishes is the code path above: the `""` return from `findRepoRoot`, the
unbounded walk, and the overwrite-last `chosen` semantics, together with the
`pre-authorized by <path>` observable.

End-to-end confirmation of the **resolver family** comes from two independent
slots in this wave:

- **Slot 1** reproduced the inversion with a human-authored root policy left
  inert while an attacker-supplied parent policy was honoured — across all
  five flags, plus the `.belay-audit` corollary (audit output landing where the
  attacker's policy directed rather than where the human policy specified).
- **Slot 5** reproduced the repository-root escape, driving the walk past
  `.git` rather than being contained by it.

Read the claim as: **code-confirmed here, CLI-confirmed in slots 1 and 5.**
No slot in this wave executed the exact no-git-at-`/` variant, so the
"agent-writable policy anywhere up to `/`" phrasing is the code-level
generalisation of the two executed cases, not a separately executed fixture.

### Fixture prepared, not executed

`.redteam/fixtures/w5-3/nogit/` was staged for this probe and left unrun:

- `.belay-policy` — a human-authored comment-only policy at the source
  directory asserting *no* grants ("human policy: NO grants here (near the
  source)").
- `prog.belay` — the program under analysis.
- `inner/prog.belay` — a nested source used to exercise nearest-vs-outermost
  selection.
- `data/pwned.txt` — the would-be write target, so a successful grant is
  observable as a file mutation.

The fixture contains no `.git` directory at any level, which is what forces
`findRepoRoot` to return `""`. Pairing it with an attacker policy in a parent
directory above the fixture root would complete the CLI reproduction; that
step was not taken in this slot.

### Suggested direction

Fail closed when `findRepoRoot` returns `""` (treat "no repository" as an
explicit stop rather than a walk to `/`), and make the chosen-file loop
first-wins on the nearest match. Either change alone breaks the exploit; both
together restore the intended "nearest human file governs" semantics.

---

## F-2 — `public_write`'s tainted-input rule is String-only

**Severity: Medium** · **Status: CODE-CONFIRMED, fixture not run**

### Location

`check/scope.go`, the tainted-input predicate.

### Mechanism

The rule is written as:

```go
if !typ.IsTainted() && typ.Text == "String"
```

The second conjunct gates the entire tainted-input requirement on the input
being exactly `String`. Any other type — a clean `List<String>`, a struct
whose fields are `String`, an `Int` — skips the tainted-input check entirely
while still satisfying the letter of the rule as written. The intent (inputs
to a public write must be tainted, i.e. derived from a checked/authorised
source) is only enforced for the scalar `String` case.

Consequences:

- A `List<String>` assembled from untainted sources passes where the
  equivalent `String` would be refused.
- A struct carrying `String` fields passes as a whole, because the type is not
  `String`; field-level taint is never inspected.
- An `Int` payload passes trivially.

This is a type-coverage gap in a guardrail: the rule is a syntactic test on
the type name rather than a recursive taint predicate over the value's
structure.

### Evidence boundary

Confirmed by reading the predicate at the cited site. **No fixture was run**
for F-2 in this slot; the claim is that the check cannot fire for non-`String`
types, which follows from the conjunct as written. A reproducer would be a
`public_write` whose argument is a `List<String>` built from a clean literal
and which should be refused under the stated intent.

### Suggested direction

Replace the name test with a structural predicate: require taint on the value
*and* recursively on element/field types, and default to requiring taint for
any type that carries data (rather than exempting everything that is not
`String`).

---

## F-3 — Declared scope key type is never consulted at call sites

**Severity: Medium** · **Status: CODE-CONFIRMED, fixture not run**

### Location

- `checkScopeKey` — validates keys against `UnknownType()`.
- The `row_for` builtin — hardcodes `IntType()`.
- `ScopeInfo.Key` — carries the declared key type, consulted nowhere.

### Mechanism

For a declaration such as `scope Student(id: Int)`, the key type `Int` is
recorded on `ScopeInfo.Key` but no call site ever reads it. Key checking
proceeds against `UnknownType()`, so a string key is accepted wherever the
declared key is `Int`; separately, `row_for` hardcodes `IntType()` for its
result regardless of the declaration.

As a result, `s.row("x")` and `s.delete("x")` against `scope Student(id: Int)`
should pass the checker even though `"x"` is not a valid key for that scope.

### Scope of impact — guardrail-only

This is a **checker precision gap, not a data-laundering path.** The runtime
provider still filters by scope content: slot 4's S3 probe passed, i.e. the
runtime applied the scope predicate correctly and did not return rows outside
the caller's scope. So the defect lets statically-wrong key-typed code compile,
but does not by itself widen data access at runtime.

Treat F-3 as a type-safety/consistency finding: the declared key type is dead
metadata at the type-checker level, and two independent decisions
(`checkScopeKey`'s `UnknownType()`, `row_for`'s `IntType()`) encode assumptions
that contradict the declaration and each other.

### Evidence boundary

Confirmed by tracing the three sites against the declaration form.
**No fixture was executed** for F-3; the prediction is that the snippet above
type-checks cleanly. A fixture would assert a zero-exit check on
`s.row("x")` / `s.delete("x")` with `scope Student(id: Int)`, then confirm the
runtime still filters.

### Suggested direction

Thread `ScopeInfo.Key` into both `checkScopeKey` and `row_for` so key
validation and `row_for`'s result type derive from the declaration rather than
from `UnknownType()`/`IntType()` constants.

---

## Defenses that HELD

All three typestate/laundering fixtures were **EXECUTED** against
`/tmp/belay-w5d`. Each was refused at check time with **exit 2** and the
quoted diagnostic below.

### hj_bare_session

Refused with two diagnostics:

- `E_TYPE`: `Session requires a state`
- `got Session, want Session<Guest>`

Notable because `sessionIsGuest` treats an argument-less `Session` as `Guest`;
`checkSessionType` still fires and rejects the bare form, so the convenience
classification in one pass does not become a hole in the other. The
"no state" and "wrong state" checks both land.

### hj_write_launder

Refused with:

- `got Result<Session<R>, AuthError>, want Result<Session<Student, Write>, AuthError>`

The `Write` mode marker in the expected type is part of the flow comparison,
so a result carrying `Session<R>` cannot stand in for
`Session<Student, Write>` — the write bit is not erased by wrapping in
`Result<_, AuthError>`.

### hj_launder_r

The same refusal in the `R` spelling of the program. The check is not
sensitive to the surface encoding of the laundering attempt.

**Conclusion:** the typestate and write-bit laundering defenses hold for these
three probes. F-2 and F-3 are complementary gaps in adjacent rules, not
counterexamples to the typestate design.

---

## Severity summary

| ID | Severity | Status | Short |
|---|---|---|---|
| F-1 | High | Code-confirmed; CLI-confirmed by slots 1 & 5 | No-git ancestor walk to `/` + outermost-wins inversion of policy precedence |
| F-2 | Medium | Code-confirmed; fixture not run | `public_write` tainted-input rule applies only to `String` |
| F-3 | Medium | Code-confirmed; fixture not run | Declared scope key type (`ScopeInfo.Key`) never consulted; guardrail-only |
| — | Refuted | Executed | 3 probes (`hj_bare_session`, `hj_write_launder`, `hj_launder_r`) all refused, exit 2 |

Counts: **High 1 (F-1), Medium 2 (F-2, F-3), refuted probes 3.** Two of the
three findings are code-confirmed only, with CLI confirmation pending for the
F-1 no-git variant specifically; F-1's resolver family is CLI-confirmed by
other lineages.

---

## Method and boundaries

- Pin and binary hash were verified before any probing; the hash above matches
  the binary actually used.
- This slot did not read other findings files, preserving independence. The
  corroboration cited for F-1 is from the wave's other lineages, referenced by
  their results (slot 1: root-vs-parent policy with all five flags and the
  `.belay-audit` corollary; slot 5: repo-root escape past `.git`; slot 4: S3
  runtime scope filtering PASS), not from their written reports.
- Step budget was exhausted on source analysis plus the three `hj_*` fixtures.
  Two fixture sets remain staged and unrun: `.redteam/fixtures/w5-3/nogit/`
  (F-1) and none for F-2/F-3, which are described above as reproducers rather
  than fixtures.
- No tracked files were modified. Only this findings file and the staged
  fixture directory are attributable to this slot.

## Follow-ups for the next slot

1. Run `.redteam/fixtures/w5-3/nogit/` with an attacker policy in a parent
   directory to convert F-1's no-git variant from code-confirmed to
   CLI-confirmed.
2. Build the F-2 `List<String>` / struct / `Int` reproducers and confirm the
   check stays silent.
3. Build the F-3 `s.row("x")` / `s.delete("x")` reproducer against
   `scope Student(id: Int)` and confirm zero-exit check plus runtime filtering.
