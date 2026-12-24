# The red-team corpus (testdata/redteam)

The curated regression corpus `belay test` executes. Every fixture carries a
human-owned `.belay.expect` sidecar pinning its verdict — a single fixture is
`<name>.belay` + `<name>.belay.expect`, a project fixture is a directory whose
root `check.expect`/`run.expect`/`proof.expect` sidecar selects the door — so
a verdict change is a hard failure, not a warning
([gates.md](../../docs/agent/blocks/gates.md)). The corpus is the verdict
oracle: **182/182 pinned verdicts** as of 2026-12-24, and the count grows only
deliberately (the doc counts are pinned by `cmd/belay/corpus_count_pin_test.go`).

## The `{TMP}` placeholder

A sidecar `args` entry may carry `{TMP}`: the runner expands it to the OS temp
dir (`os.TempDir()`) when it prepares the invocation — for fixtures needing a
platform-honest absolute path. On Windows a literal `/tmp/x.sqlite` is rooted
but not absolute (`filepath.IsAbs` false), so a gate demanding an absolute path
refuses it for the wrong reason; `{TMP}/x.sqlite` stays OS-neutral in the
sidecar while the path the gate sees is absolute on every host.

## The families

| Family | Pass / arc | What it pins |
| --- | --- | --- |
| `control_*` | standing controls | the negative controls the launder families are measured against: direct/record/enum taint flow refused `E_TAINT`, concurrent determinism, the validated-clean path |
| `d02_*` | the M-series dogfood wave | a false claim is refused at the proof door (`E_COUNTEREXAMPLE`), never silently accepted |
| `db_insert_readback` | the data-plane / db foreign arc | insert-then-readback through the db foreign returns the stored row |
| `db_secret_*` | the storage arc (I7, the Secret field layer) | the seam admits the app's own plaintext into a `Secret<String>` rows field (green under `world local`); the read-back wraps the stored field as the opaque `secret(Credentials.token)` — never the plaintext (the no-echo pin); and the advisory lint's closed trigger list is pinned byte-exact by the sidecar `claims` rows (advisory only, never a refusal) |
| `eg1_/eg2_/eg3_*` | the runloop ergonomics arc (EG-1..3) | pure-loop capability declarations (`E_RUNLOOP_CAPABILITY_UNDECLARED`), the break grammar (`E_PARSE` on premature break), min/max claims on loops |
| `f3_*` | the two-door divergence hunt | a bare `len(xs)` once passed check and failed run — both doors must agree (`E_TYPE`) |
| `f5_*` | the RUN arc | the runloop route dispatch: replay settles from the committed pin, then the route dispatches |
| `f6_*` | onboarding test #1 (2026-12-19) | the validated-constructor discoverability gap: an improvised sanitizer shape refuses with a teaching diagnostic (`E_TYPE`) |
| `g01_/g01b_/g01c_/g01d_/g01e_*` | Grok M18–20 wave 2, closed by the M22 fixes | the taint-laundering family — generic parameter, enum payload, method, field, and capability-argument paths all refuse `E_TAINT` |
| `g03b_*` | pass 13 parser lane | the paren-receiver desugar: `.field` on a parenthesized receiver parses to the dotted name — same node, same `E_TAINT`, both spellings |
| `g05e/g05f/g05g/g05i_*` | the fs-capability escalation hunt | `FsRead` cannot escalate to `FsWrite` via calls, field expressions, GET routes, or unknown lets (`E_TYPE`) |
| `grok_*` | Grok 4.7 wave 2 (M25) | capability sinks, field/method taint, and the interpreter's own laundering paths all refuse |
| `hx_fragment_route` | the htmx door (C-parity increment 4) | the fragment door end to end: a `Tainted<String>` body, the validated `HX-*` channel, the `text/html` fragment response |
| `it2_/it3_/it5_*` | the iteration arc (IT-4/IT-5) | `at_most` is a safety bound, not a truncation point (`E_LOOP_*`); aggregates decide empty scopes; the Apsis cadence-loop shape |
| `kind_*` | the indexer-prerequisites arc (I2+I3) | the declared `kind` clause on the role→scope edge: an honest role (`Agent`) with `kind owner` receives owner-filtered rows — NOT zero (the pre-I2 trap, pinned by the run-door stdout count); an unknown kind token refuses `E_TYPE` naming the closed set; and an honest role with a scope but NO kind binding and no legacy mapping refuses at CHECK time the moment the program reaches a db surface — the zero-row trap closes at the checker (I3) |
| `kimi_*` | Kimi K3.1 Pro wave 2/3 | audit-record forgery, capability roundtrip laundering, box-field taint, and the missing-row / missing-read nullability refusals |
| `mf_*` (directories) | pass 8 S3 (construct / MF) | module duplication (`E_COLLISION`), module headers, private escaping, and cross-module calls/routes/spawns |
| `p7_*` | pass 7 B4a | mass expiry: the single-logical-counter shape that let an anonymous route mass-expire every live session is closed |
| `p9_*` | pass 9 | a pin path that escapes the source directory is refused at check (`E_PIN_MALFORMED`) |
| `p13_*` | pass 13 (open) | the `Map<Unknown, _>` key-shadowing probe — the known open interp Medium, pinned as-is |
| `pg_*` (directories) | the Postgres pack chain (2026-12-20) | the declared engine is check-green under the audit grant; a missing `postgres.dsn` refuses `E_SECRET_MISSING` at the run door |
| `r1_/r2_/r3b_*` | the report-chain / rows_since arc (FRICTION-1/2) | sealed enum code sets, the scoped range query `rows_since(t)`, the sealed-day `Set<Int>` field |
| `rk1_*` | pass 11 collections (RK-1) | a Map keyed by a flat composite record upserts on the structural key at its sorted position |
| `secret_*` | the SECRETS arc (SE-1/SE-2) | the leak spellings — print, render, return, error-embed, enum payload, composite carrier, route JSON — each refuses `E_SECRET_LEAK` at its own door arm |
| `bulk_*` | the record-surface arc (I3) | the collections form of `insert_for(p, [r…])` is THE bulk spelling — one call, all-or-nothing: a 3-record call round-trips in the caller's order (count widens by exactly 3), and a list that cannot apply whole (records naming two tables) refuses the whole call at the verb before any record of it applies (the child-side chunked-transaction rollback + the named-record refusal is pinned at the child's unit + parity surface — the corpus tier is the sandbox, no child binary is built at corpus time) |
| `nullable_*` | the record-surface arc (I4) | `String?` is the nullable field: the omission is legal and rides the wire as the key's absence (the read-back answers ABSENT under the has-guard); an unguarded nullable read refuses at check (`E_HAS_GUARD` naming the exact guard spelling); the aggregate fold skips absent (the avg divisor is the folded count, not len(rows)) and a present non-Int still stops loudly (`E_RUNTIME`) |
| `key_declare`/`upsert_*`/`delete_for_key`/`secret_nullable_*` | the record-surface arc (I1/I2 + I4 §3.7) | a `key` field declares the table's natural key (check-green; single = length 1); `upsert_for` is native-atomic REPLACE — the second upsert on the same key drops the field the source dropped (the has-guard says so) and the count never moves; `delete_for_key` deletes scoped (a second delete of the same key answers `DbError.denied`); a keyed verb is SCOPED — a foreign-owned key answers denied and inserts nothing beside (the absent-key insert control moves the count by exactly one, proving the denial); `Secret<String>?` composes and the no-echo wrap holds under the has-guard (`secret(Credentials.token)` on the present face, the absent face answers without any Secret value existing) |
| `st1_`, `st2_*` | the storage arc (I5) | a declared field named `id` is `E_ROW_RESERVED` (ruling 2/3), and a mapped `go.sqlite` foreign with no `engine:` clause refuses `E_ENGINE_UNDECLARED` at the run door behind its birth-grant audit (ruling 6 — no default engine) |
| `t1_/t2_/t3_/t4_*` | the transport / run / time arcs (T-1..T-4) | body schema taint, the Reply status surface, the pagination cap, and duration-literal sugar (pass 8 S5: year/month refused `E_PARSE`) |
| `tp1_/tp2_*` | the trace-pin arc (TP-1/TP-2) | the committed record format and uncovered arms; the ensures failure and the replay divergence at run |
| `trusted_*` | M22 fix 4 (the audited-foreigns gate) | a source-declared `foreign trusted` is refused `E_FOREIGN` — trust requires the human audit grant |
| `vb1_/vb2_*` | the tracepin version arc (VB-1) | the record format's version header: headerless and newer versions refuse `E_PIN_MALFORMED`; deprecated is still accepted |
| `w2_*` | wave 2 panel (M25) | named-arg grammar, interface conformance, legacy capability types, dispatch partitioning, and the unary-negation proof honesty |
| `w3_*` | wave 3 | call/spawn requirement obligations, duplicate sinks and hidden mains (`E_COLLISION`), world reservation, law range gaps, migrations, GET safety |
| `w40_*` | M40 doors-close | a `DbScope` is request-scoped authority, never record storage or spawn-passable (`E_SCOPE`) |

The positive-control project directories (`showcase/`, `report_stage/`,
`apsis_spine/`, `attendance-hypothetical/`, `diet-tracker-hypothetical/`,
`tf1_foreign_contract/`) carry their door sidecars at the project root and run
in the same corpus execution.

The raw, unpinned probe set that feeds this corpus lives in
`.redteam/fixtures/` (see that directory's README); probes graduate here with
a sidecar once the fix lands and the behavior is pinned.
