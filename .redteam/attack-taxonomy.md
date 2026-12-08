---
title: Belay vs. The Common Attacks — 2025 Scorecard
author: agent:implementation-specialist
created: 2026-11-27
session: 82
milestone: M35
status: final
pinned_head: bb27ff8
---

# Belay vs. The Common Attacks — 2025 Scorecard

**Purpose.** Take the CWE Top 25 2025 — the prevalence-ranked list of what actually gets exploited — and mark every row against Belay's *checked subset*: what the language makes unrepresentable, what it rejects with a pinned fixture, what it only structures, and what it has not touched. This is an honest accounting, not a marketing table. A row is only `PREVENTED+PINNED` if a fixture in the red-team corpus demonstrates the rejection today.

**Pinned artifact.** Belay at `bb27ff8` (M34 — "the discharge rule is enforced at every call site"), corpus 68/68 green, `go test ./...` green. Verdicts describe the checker as it exists at that commit. The C backend is a runnable *fragment*; where a row depends on C-backend bounds or the future arena arc, that is stated rather than assumed.

---

## 1. Data sources (with years)

| Source | Year | Figure used | What it establishes |
|---|---|---|---|
| [CWE Top 25 Most Dangerous Software Weaknesses](https://cwe.mitre.org/top25/archive/2025/2025_cwe_top25.html), MITRE | 2025 | **39,080 CVEs analyzed**; ranks and KEV counts per row | The row set, ranks, and prevalence weighting for this scorecard |
| Microsoft, Matt Miller, BlueHat IL — "Trends, challenges, and strategic shifts in the software vulnerability mitigation landscape" | 2019 | **~70% of Microsoft CVEs are memory-safety issues** | The memory-corruption block is the single largest exploit class in a mature vendor's history |
| Google/Android memory-safety reporting | 2019–2024 | Android memory-safety share of vulnerabilities fell **76% → 24%** | The class is removable by construction (Rust/new code), not merely patchable |
| Google Project Zero, 0-day in-the-wild analysis | Oct 2024 | **~75% of observed zero-days are memory-safety** | Even against the most sophisticated attackers, memory corruption remains the dominant entry point |
| [OWASP Top 10](https://owasp.org/www-project-top-ten/) | 2021 | A01 Broken Access Control, A03 Injection, A07 Identification and Authentication Failures, A10 SSRF | Cross-checks the web-facing ranks; supplies the "untrusted user" cluster that the CWE list also surfaces (352, 862, 863, 639, 306, 918) |

**Why these sources together.** The CWE list says *what* is exploited in volume; Microsoft and Project Zero say *which root cause* dominates (memory); Android says that root cause is eliminable by design; OWASP says the web-facing cluster is identity and authorization. A language claim can be checked against all four without cherry-picking.

---

## 2. Verdict vocabulary

| Verdict | Meaning |
|---|---|
| **PREVENTED+PINNED** | The class cannot be written in the checked subset, and a pinned fixture in `testdata/redteam/` or `.redteam/fixtures/` demonstrates the rejection. |
| **PREVENTED-BY-DESIGN** | The class has no expressible primitive. No rejection fixture can be written because there is no program that expresses the attack; the closure is the absence of the primitive. |
| **PARTIAL** | The structural half is enforced (capabilities, principals, taint, scopes); the semantic half is vocabulary the checker accepts but does not interpret, or is app-level policy. |
| **OPEN** | No mechanism today. Named as a roadmap item. |
| **NOT-APPLICABLE** | Belay cannot express the unsafe operation at all. This is the strongest verdict and the one that carries the most weight for memory safety. |

A row may be *closed for the language* while its foreign seam remains audited-not-proved. That distinction is written into the row rather than hidden in the verdict.

---

## 3. The 25-row scorecard

| # | CWE | Verdict | Guarantee / wave that closes it | Gap if not fully closed |
|---|---|---|---|---|
| 1 | **CWE-79** Improper Neutralization of Input During Web Page Generation (XSS) | **PREVENTED+PINNED** | Taint types: `Tainted<String>` cannot reach a render/print sink without an explicit sanitizer whose *declared result type* is clean. Operators are sinks too (`++` on `Tainted` is `E_TAINT`), so concatenation cannot launder. Pinned: `testdata/redteam/w2_kimi_route_taint.belay` (tainted route return rejected), `grok47_taint_concat.belay` (`.redteam/fixtures/`). | — |
| 2 | **CWE-89** SQL Injection | **PREVENTED+PINNED** | The only crossing from `Tainted` to `Validated<Sql>` is a declared sanitizer; the flow-checker enforces it at the capability sink (M26). Pinned: `testdata/taint/injection.belay` (`E_TAINT`), `testdata/taint/sanitized.belay` (explicit sanitize is clean), `testdata/redteam/g01_generic_taint_launder.belay` (generic laundering rejected), `.redteam/fixtures/d04_taint_concat.belay`. | — |
| 3 | **CWE-352** Cross-Site Request Forgery (CSRF) | **OPEN** | Nothing today. The route form types path/query/body parameters and GET-safety classifies read vs write authority, but there is no origin, referer, SameSite, or anti-CSRF-token notion in the route tier. | Needs an origin policy or a token precondition in the route tier (roadmap item). State-changing routes are distinguishable; cross-site provenance is not. |
| 4 | **CWE-862** Missing Authorization | **PARTIAL** | `Private<T>` cannot be read without a principal in scope (the Apsis no-auth hole is unrepresentable); GET-safety rejects write authority on GET. Pinned: `testdata/redteam/w3_get_safety.belay` (`E_GET_SAFETY`). | No law requires an authorization predicate per route. A route may accept a `Principal` and never consult it; missing auth is unrepresentable for *data* routes, not for effect-only routes. |
| 5 | **CWE-787** Out-of-bounds Write | **NOT-APPLICABLE** | No raw pointers or offset arithmetic in the surface; GC owns the default, regions own opt-in manual memory, and region-bounds enforcement is a named requirement of the session-80 memory arc. | — |
| 6 | **CWE-22** Path Traversal | **PREVENTED+PINNED** | Capability-scoped roots plus `path.Clean`, rebasing of absolute paths into the declared root, and symlink resolution that denies an out-of-root target (GRAMMAR §Structural confinement). Pinned: `grok47_gym_traversal.belay` (traversal clamps inside the virtual root; `/etc/evil` never names the host), `testdata/redteam/w3_world_reserved_fs.belay` (world-grant enforcement). | — |
| 7 | **CWE-416** Use After Free | **NOT-APPLICABLE** | Single ownership (no shared mutable state) plus GC; there is no manual `free` in the safe surface. The arena arc adds region-typed values that cannot outlive their region. | — |
| 8 | **CWE-125** Out-of-bounds Read | **NOT-APPLICABLE** | No indexable raw buffer; length is a checked property of values, not a memory read. | — |
| 9 | **CWE-78** OS Command Injection | **PREVENTED-BY-DESIGN** | There is no shell or subprocess primitive in the language. Effects are declared capability heads checked against the world at run time; foreigns are Landlock-sandboxed, and `os/exec` is a Layer-1 scanner red flag / Layer-2 audit item. | The foreign seam still owns the class internally; `bounds` are declared and human-audited, not proved. |
| 10 | **CWE-94** Code Injection | **NOT-APPLICABLE** | No `eval`, no macros, no reflection, no runtime code generation. Contract words are citations resolved against the registry, not an expression sub-language (M23 `E_UNMATCHED_WORD`), so data cannot become code at the language level. | — |
| 11 | **CWE-120** Classic Buffer Overflow | **NOT-APPLICABLE** | No unchecked copy primitive; there is no `memcpy`-shaped surface to overflow. | — |
| 12 | **CWE-434** Unrestricted Upload of File with Dangerous Type | **PREVENTED-BY-DESIGN** | No upload primitive and no type-driven file dispatch: bytes cross only through `FsCapability`, stay `Tainted`, and a write/read round-trip cannot clean them. There is no code-loading primitive, so a "dangerous type" has nothing to execute. Pinned as the round-trip defense: `testdata/redteam/kimi_cap_roundtrip.belay` (`E_TAINT`), `.redteam/fixtures/grok47_taint_fs_roundtrip.belay`. | — (content-type *policy* remains an app decision, but the class's exploit path is absent.) |
| 13 | **CWE-476** NULL Pointer Dereference | **NOT-APPLICABLE** | No null. Absence is `Option`/`Result`; fallible lookups (`fs.read`, `db.row`) return `Result<_, LookupError>` rather than crashing. | — |
| 14 | **CWE-121** Stack-based Buffer Overflow | **NOT-APPLICABLE** | No stack buffers in the surface. | — |
| 15 | **CWE-502** Deserialization of Untrusted Data | **PREVENTED-BY-DESIGN** | No type-driven deserialization, no reflection: everything crossing in is `Tainted` by default, and only a declared sanitizer produces a clean type. Gadget chains require a runtime that materializes types from data; Belay has none. | The foreign seam can deserialize inside Go; that is a human-signed `accepted_risk` at the seam, not a language guarantee. |
| 16 | **CWE-122** Heap-based Buffer Overflow | **NOT-APPLICABLE** | No heap buffers in the surface. | — |
| 17 | **CWE-863** Incorrect Authorization | **PARTIAL** | Named scopes, `Principal<T>`, and `scoped_to` make the intended policy *expressible* and decidable over named scopes (the Apsis teacher-sees-school / student-sees-self predicate is the canonical example). | `scoped_to` is an opaque core verb admitted by the registry (`README.md:334`); the checker accepts the word and never compares the policy to the query. A wrong-but-well-typed policy passes. |
| 18 | **CWE-20** Improper Input Validation | **PARTIAL** | Everything crossing in starts `Tainted`; validation is an explicit, typed sanitizer at the boundary. Pinned: `testdata/taint/injection.belay` (rejected), `testdata/taint/sanitized.belay` (accepted through a declared sanitizer). | **Sanitizer correctness by declaration.** The checker enforces that the *type* changes only through a declared sanitizer; it never inspects the sanitizer's body. A `sanitize` that returns its input declared `Validated<Sql>` passes. See §5. |
| 19 | **CWE-284** Improper Access Control | **PARTIAL** | Capabilities bound ambient authority; `Route` + `Principal` structure the access path; undeclared authority heads are rejected (world check). Pinned: `testdata/redteam/trusted_selfdeclare.belay` (trust cannot be self-declared), `w3_no_cap_int.belay`. | No central law ties each effect to a principal. `no_route_without_identity` is design-only; passing a capability is still passing authority. |
| 20 | **CWE-200** Exposure of Sensitive Information to an Unauthorized Actor | **PARTIAL** | `Private<T>` flow coverage requires a guard for every Private flow; print and capability sinks are taint sinks. Pinned: `testdata/redteam/w2_kimi_print_record.belay` and `testdata/redteam/grok_cap_print_taint.belay` (printing a tainted record or string is `E_TAINT` in both). | `never_logs` exists only as vocabulary. Log/audit sinks outside the modeled print/capability surface are not covered; the guard vocabulary (`redacts`) is not interpreted per sink. |
| 21 | **CWE-306** Missing Authentication for Critical Function | **OPEN** | The *example corpus* makes the Apsis no-auth mode unrepresentable (a `Route<StudentData>` with `Private` output and no principal is a compile-time error), and GET-safety is enforced. | No checker rule or central law yet. `no_route_without_identity` / `binds_identity` are design vocabulary, not an implemented obligation. The no-auth hole is a documented example, not a pinned gate. |
| 22 | **CWE-918** Server-Side Request Forgery (SSRF) | **PARTIAL** | `NetCapability` scopes destinations; outbound network is a declared effect; foreigns are sandboxed with Landlock, so an unlisted destination is an OS-level denial. Pinned: `testdata/redteam/w3_net_world.belay`, `grok47_seam_net.belay`. | `sends_only(.allowlist)` is design vocabulary. The destination policy is app-declared; there is no checked allowlist or URL canonicalization the way there is for filesystem roots. |
| 23 | **CWE-77** Command Injection (generic) | **PARTIAL** | No command/exec primitive; effects are typed capability heads, and the world check refuses an unimplemented head. Pinned: `testdata/redteam/trusted_selfdeclare.belay`, `kimi_cap_roundtrip.belay`. | Foreign code can build and execute command strings internally; the seam is audited, not proved. The language closes the in-language path, not the wrapped-binary path. |
| 24 | **CWE-639** Authorization Bypass Through User-Controlled Key (IDOR) | **OPEN** | The route form binds `:id` to a typed parameter and `scoped_to(p, id)` is the intended shape; `Private<T>` requires a principal. | No *verified* ownership predicate and no principal-scoped query. A route can accept `id: S` and fetch `db.row(id)` without proving `id` belongs to `p`; `scoped_to` is not interpreted. Roadmap: principal-scoped queries. |
| 25 | **CWE-770** Allocation of Resources Without Limits or Throttling | **PARTIAL** | Compute is fuel-accounted; allocation becomes a budgeted effect in the session-80 memory-model arc; `rate_ok`/`at_most` express request-rate limits. | **No memory quota.** There is no per-principal/per-route ceiling on allocation; `alloc` accounting is design-only as of this scorecard. An agent can allocate until the host dies. |

---

## 4. Summary

| Verdict | Count | Rows |
|---|---|---|
| **PREVENTED+PINNED** | **3** | 79, 89, 22 |
| **PREVENTED-BY-DESIGN** | **3** | 78, 434, 502 |
| **PARTIAL** | **8** | 862, 863, 20, 284, 200, 918, 77, 770 |
| **OPEN** | **3** | 352, 306, 639 |
| **NOT-APPLICABLE** | **8** | 787, 416, 125, 120, 94, 121, 476, 122 |
| **Total** | **25** | — |

Row arithmetic: `3 + 3 + 8 + 3 + 8 = 25`.

Of the eight NOT-APPLICABLE rows, **seven are the memory-corruption family** (787, 416, 125, 120, 121, 122, 476) and the eighth is code injection (94), which shares the same root — data becoming machine instructions. That block is the single most important line in the table: it is the class that drives ~70% of Microsoft CVEs and ~75% of observed zero-days, and it is **not a Belay bug that the class is open — it is a Belay property that the class cannot be written**. The C backend is a fragment and will need its own bounds story (session 80), but the *language* cannot express the operation.

---

## 5. Headline verdict

> **"Belay closes the classes that come from untrusted data and raw memory, and has not yet closed the classes that come from untrusted users"**

This is the whole scorecard in one sentence. The three pinned, three design-closed, and eight inapplicable rows are all on the *data* axis: taint, capabilities, memory ownership, absence of eval/reflection. The three OPEN rows and most of the partial rows are on the *user* axis: who is calling, on whose behalf, from where, and with what ownership predicate.

### The vocabulary-without-semantics observation

The untrusted-user cluster is not missing vocabulary. It is missing **semantics**.

- **`Principal`** is legal as an opaque type scheme (`GRAMMAR.md:152`: `Principal<Student>` is an unknown applied scheme, so it type-checks and stays opaque). The type exists; the identity-binding rule does not.
- **`scoped_to`** is admitted as a core opaque contract verb (`README.md:334`, `GRAMMAR.md:1629`). It parses, it cites, it even composes into registry composites — and the checker never interprets the scope predicate against a query.
- **`never_logs`** appears in the design note's `safe_llm_call` composite and nowhere in the implementation docs. It is a word without a sink model.
- **`no_route_without_identity`** and **`binds_identity`** are session-fsm / design-corpus vocabulary. There is no rule in the checker named after them.

This is exactly the failure mode the language was designed to avoid: a claim that parses but is not proved. A contract line citing `scoped_to` is not a proof of scoping; it is a comment with a type. The vocabulary is good — it is the right vocabulary — but vocabulary without semantics is the design's own anti-pattern. The next arc is to give these words bodies.

---

## 6. The open set as named roadmap items

| Roadmap item | Rows | What "closed" would mean |
|---|---|---|
| **Authentication — `binds_identity` / `no_route_without_identity`** | 306 (also 862) | A route that reads or writes non-public data without an identity-binding step is a *declaration-time* error, proved by the session fsm on the router core — the Apsis no-auth hole becomes a type error, not a documented warning. |
| **CSRF — token/origin policy in the route tier** | 352 | The route form gains an origin/token precondition (or the route tier refuses state-changing methods without one); cross-site provenance becomes part of the route's typed contract, not middleware. |
| **IDOR — verified ownership predicate / principal-scoped queries** | 639 (also 863) | `db.row(id)` requires a principal-scoped query, and `scoped_to(p, id)` becomes a decidable predicate over named scopes that the checker compares to the query — a wrong ownership predicate fails to prove. |

These three are the *only* OPEN rows. Everything else is either closed, inapplicable, or partially closed with a named semantic gap.

---

## 7. The partial set's sharpest edges

The eight PARTIAL rows share three structural weaknesses. These are the edges to attack next; each is a place where the table says "structure yes, semantics no".

1. **Sanitizer correctness by declaration** (row 20/89-adjacent, pinned by `testdata/taint/sanitized.belay`). The checker enforces that `Tainted` becomes clean only through a declared sanitizer. It does not inspect the sanitizer. In the pinned fixture, `sanitize(raw)` is literally `Sql.parse(raw)` declared `Validated<Sql>` — the type system trusts the declaration. Taint stops *laundering*; it cannot distinguish a correct parser from a lying one. The fix is a proof obligation on sanitizer bodies (or a vetted sanitizer pack whose implementations are audited), not a new type.

2. **`Unknown` free-unification** (row 434, 918, and the seam generally). An `Unknown` — an opaque scheme, an unknown head, or a call the checker treats as opaque — unifies with any expected type. That is how a concrete-receiver method call can be `check`-green and `run`-red (`w5-S1/01b_lead_concrete_receiver.belay`: `check ok:true`, `run E_RUNTIME`), and it is the general shape of "a hole in the type is a hole in the guarantee". The partial rows that depend on a parsed/opaque value inherit this. Closing it means making "I don't know" a first-class *failure* at security-relevant sinks, not a permissive unifier.

3. **No memory quota** (row 25/770). Compute is fuel-accounted; memory is not. The arena arc (session 80) adds spatial safety and a budgeted-allocator *design*, but as of this scorecard there is no per-principal or per-route allocation ceiling. Resource exhaustion is the one availability class where "the language cannot express the attack" is false: the agent can express an unbounded allocation perfectly well.

Two smaller edges belong to the same family and should not be lost: `never_logs` has no sink model (row 200), and `sends_only(.allowlist)` has no checked allowlist or URL canonicalization analogous to filesystem roots (row 918).

---

## 8. Meta-verdict

The design philosophy — **verify claims, not code**; trust nothing crossing the seam; make authority explicit in the signature — is aimed at *untrusted data*, and on that axis it works. Taint, capabilities, Private-flow coverage, and the absence of raw memory/eval/reflection close the classes that dominate CVE volume.

The gap is the **untrusted-user** cluster: authentication, CSRF, authorization, IDOR. Belay currently has the *words* for this cluster (`Principal`, `scoped_to`, `binds_identity`, `no_route_without_identity`, `never_logs`) but not the *rules*. That is why the headline verdict is what it is, and why the next major arc should be identity and authorization semantics — not more memory work, which is already the strongest part of the table.

Named candidates for that arc:

- `binds_identity` as an enforced router-core law (authn).
- Route-tier origin/token policy (CSRF).
- Principal-scoped queries with a decidable ownership predicate (IDOR/authz).
- A sink model for `never_logs` (exfiltration/logging).

Until those land, the honest one-line claim is the headline above — and the scorecard should be re-run at each milestone so the counts move for real reasons, not for vocabulary reasons.

---

## 9. The trust-arc class: attestation vs assertion (TR-1..TR-5, 2026-11-30)

The CWE rows above classify *what* an attacker does. This section classifies a
different axis the trust arc named: **is authority asserted by the caller, or
attested by a key the caller does not hold?** The pass-6 register recorded the
data-plane instances as P6-001/002/009/010 and the grant transport as its own
class. Their closure is **tier-conditioned**, not universal, and this scorecard
says so rather than folding them into a green row.

| Class | Assertion (the crack) | Local tier (`deployment: local`) | Attested tier (`ci`/`shared`) | Pinned by |
|---|---|---|---|---|
| **P6-001** asserted scope | a second consumer sends `kind: Admin`, `now: 0`, or a foreign `owner`/`school` | documented trusted consumer; the file is the boundary | refused: v2 scope carries a `scope/v1` MAC, `now` is absent, the foreign clock is authoritative | `interp/dbcore_test.go TestSQLiteAttestedScope`; `cmd/belay-db/main_test.go TestAttestedScopeVerification` |
| **P6-002** raw dump | `row`/`rows`/`count` carry no scope | refused unless `--admin`/`BELAY_DB_ADMIN=1` (explicit local switch) | **absent** from the attested wire even with `--admin` (Q16) | `TestRawOpsRequireAdmin`; attested raw-op refusal in `TestAttestedScopeVerification` |
| **P6-009** file boundary (doc) | the SQLite file is the real confidentiality boundary | stated plainly; confinement checklist is the guard | same; attestation narrows caller trust, it does not move the file | `docs/DATA-PLANE-AUDIT.md` |
| **P6-010** whole-row clobber | `update_for` replaces unnamed fields | merges named fields; unnamed preserved | same | `TestUpdateForMergesPartialRow` |
| **grant class** unsigned env grant | `BELAY_GRANTS` is authority by environment assertion; substring scope match | plain token accepted (the local user is the grantor); structural exact scope match | signed `grant/v1` MAC required; plain/forged/wrong-key/cross-domain tokens are absent | `check/grants_signed_test.go`; `cmd/belay/tr5_test.go TestTR5PlainGrantInSharedIsDeployment` |
| **tier declaration** ambient tier | an env/flag alone could declare the boundary, and a typo silently meant local | world `deployment: local` declared; flags are loud overrides | world `deployment: ci|shared` declared; no key is `E_DEPLOYMENT`, never a local fallback | `check/worlds_test.go TestWorldDeploymentTier`; `cmd/belay/tr5_test.go` |

**Error taxonomy at the seam (TR-5).** The specific "attestation required but no
key/claim" refusal is its own code, `E_DEPLOYMENT`: it names the tier, the
missing element, and the next move (provision the key, or declare
`deployment: local` if that is the truth). `E_POLICY` remains for policy-file and
token-shape defects (malformed, forged, expired); `E_KEY` remains for a
*configured* key source that is weak, refused, or agent-writable; `E_SCOPE`
remains for a bad/garbled scope claim at the foreign.

**What this closes, conditionally.** In an attested tier, the asserted-scope
class (P6-001), the raw dump (P6-002), and the unsigned-grant class cannot be
exercised by a party without the key. That is a real boundary only while the key
provenance holds: a supervisor fd or a read-only secret mount, never the
environment the agent can write. The local tier does **not** claim this; it
claims the honest trusted-consumer boundary.

**The residual, stated plainly.**

- **One master key plus domain labels** (`grant/v1`, `scope/v1`) is the v1
  choice. Independent derived subkeys are the documented fallback for a
  deployment that cannot share one secret; the domain label is mandatory either
  way, so a scope MAC can never be replayed as a grant MAC.
- **The file is still the boundary.** A process that can read the SQLite file
  needs no claim at all. OS confinement (mode/owner, Landlock, separate
  uid/container) is the deployment's job; `belay doctor` (named future) is the
  mechanical checker for file mode, root confinement, and per-tier key presence.
- **Not covered:** a pipe MITM (if it can read the pipe it can usually read the
  file), a compromised supervisor, a malicious dependency inside the job, and
  semantic authorization (a well-typed but wrong predicate). The arc proves
  "a party without the key cannot change the claim"; it does not prove the
  claim is the right policy.

**One-line claim of the arc.** Local = document-and-confine; attested tiers =
verified claims. The same audited HMAC primitive serves both, and the deployment
matrix — not the language — decides which tier a program is actually running in.

---

## 10. The iteration-arc class: omission, bounds, and the aggregate oracle (IT-1..IT-4, 2026-11-30)

The CWE rows classify what an attacker does to a program. The iteration arc
names a different failure: **the facts a hand-written loop or query omits** —
how many times, in what order, carrying what, stopping why, and over whose rows.
The class is availability/omission, not a CWE number: the attacker is not
supplying malformed input, but the program is silently doing less, more, or the
wrong set of work. Belay closes it by making the shape carry the fact, not a
comment.

| Subclass | The omission (the crack) | Closure (the bounded form) | Pinned by |
|---|---|---|---|
| **Unbounded iteration** | a numeric loop with no cap has ambient cost; termination is an external hope | `for i in lo..hi at_most(N)` is mandatory; a missing bound is `E_LOOP_UNBOUNDED`, and the cap is the loop's fuel | `testdata/redteam/it2_unbounded_counted_loop.belay` (`E_LOOP_UNBOUNDED`) |
| **Silent truncation** | a loop quietly stops at N and reports success, losing named work | the declared bound is a guard, not a truncation point: `LoopError.bound_exceeded` (`E_RUNTIME`, exit 4) before the first body effect; the C backend emits the same reservation/guard | `testdata/redteam/it2_loop_bound_exceeded.belay` |
| **Early-exit property destruction** | `break`/`continue`/`return`/`goto` makes "every element exactly once" false and hides the missing tail | the loop is effect-only and has no early exit (`E_LOOP_ESCAPE`); a filtered comprehension or a recursive fn with `decreases` is the alternative | `testdata/redteam/it2_loop_break_escape.belay` |
| **Aggregate oracle / empty-set confusion** | an aggregate over a widened set, or an empty set encoded as `0`/`null`, answers "does a row outside my scope exist?" and confuses "none" with "zero" | the scope's set is exactly `rows()`'s set (no unscoped or widening aggregate); `sum`/`count` empty are `0`, `avg`/`min`/`max` empty are `err(LookupError.empty)`; a cross-scope row never enters the set | `testdata/redteam/it3_cross_scope_aggregate.belay`, `it3_aggregate_empty_set.belay` |
| **Field-name injection** | a field selector concatenated into SQL turns an identifier into a query | the field is an `Atom`, the provider folds typed values in Go, and the name is never interpolated into SQL; a bad/non-`Int` field is a fail-closed `E_RUNTIME`, never a skipped row | `testdata/redteam/it3_aggregate_bad_field.belay` |

**What the class proves, and what it does not.** Proven by construction: the
collection loop visits every element once in the declared order; the counted
loop fails closed rather than truncating; the aggregate is total over the scoped
set with exact empty cases; the field name cannot become SQL. Not proven: the
numeric value over a symbolic collection (`sum(xs)` is opaque to SMT unless
literal; the algebra is the named lemma pack), and the provider's predicate (a
well-typed aggregate around a wrong `WHERE` is still the provider's audited
responsibility, exactly as with `rows()`).

**Named, not silently dropped.** `group_by` is the next aggregate shape; the
compile-time `E_AGG_FIELD` check arrives with the optional `rows` schema; the
lemma pack is a future P3-monotone extension; and the run loop (IT-5) is
design-only with Option B ratified — no `runloop` token or parse surface until
its determinism-and-accounting note lands. Scoped aggregates on the C backend
wait on backend identity support (the C backend refuses identity-bound programs
today), a named limit rather than a silent miscompile.

---

## 11. The transport class: the request/response surface (T-1..T-3, 2026-11-30)

The CWE rows classify what an attacker does; the trust arc classifies *asserted
vs attested* authority; the iteration arc classifies *omission and bounds*. The
transport arc names a fourth axis: **what the HTTP seam itself leaks or accepts
when it binds a body and chooses a status.** These are not new CWE rows; they are
the transport's own confusion surfaces. T-1 (JSON body binding), T-2 (the closed
response surface), and T-3 (pagination, negotiation, honesty) close or document
each one.

| Subclass | The crack | Closure | Pinned by |
|---|---|---|---|
| **Body-shape oracle** | distinguishing "unknown key", "missing field", "wrong type", and "malformed JSON" in the response would let a client enumerate the declared schema or map an internal type | every shape failure is the same coarse `400 {"status":400,"error":"BadRequest.json"}` envelope; the precise diagnostic stays in the operator log; a clean `String` leaf is a check-time `E_TAINT` before any request exists | `testdata/redteam/t1_body_run_unknown_key.belay`, `t1_body_run_fractional.belay`; `cmd/belay/serve_json_test.go` |
| **Header injection via `Location`** | a create route's `Location` built from request data could carry CR/LF or a protocol-relative URL into a response header | `created(value, location)` takes a *clean* `String` (interpolation is a taint sink), and the adapter re-validates defense-in-depth: rooted relative path, not `//`, no CR/LF/control byte; a bad value is a logged 500, never a sanitized header | `cmd/belay/serve_reply_test.go TestServeReplyInvalidLocationRefused`; `check` `E_TAINT` on interpolation |
| **Over-clamp pagination** | a server that silently clamps an over-cap `limit` hides the client bug and makes the page size unpredictable; a server that ignores the bound makes the page unbounded | the page size is the declared `requires at_most(N, limit)`; T-3 re-reads the literal-cap/Int-subject shape at the request seam and refuses an over-cap value (400 `BadRequest.parameter` over the socket, `E_RUNTIME` exit 4 under `run`) — checked, never clamped | `testdata/redteam/t3_pagination_over_cap.belay`, `t3_pagination_within_cap.belay`; `cmd/belay/serve_reply_test.go TestServeAtMostOverCapIs400` |
| **Negotiation ambiguity** | a route that reads both form and JSON, a server that guesses a body's type, or an `Accept` matrix creates two sources for one field and a representation-confusion path | one body kind per route; a declared-body route accepts only `application/json` (or absent) and answers `415` otherwise; `Accept` is ignored in v1 and named future; `415` is request-side only; Content-Type is derived from the route kind, not the value | `testdata/redteam/t3_pagination_at_most.belay` (the declared-body shape checks); `cmd/belay/serve_json_test.go TestServeJSONBodyWrongContentTypeIs415` |

**What the class proves.** The body-shape oracle is uniform outward (coarse
envelope, detail logged); `Location` cannot be split by request data; the page
bound is a tested refusal, not a clamp; and there is exactly one reading and one
rendering path per route. The decode also stays *after* the identity preflight
(pass-6), so an unauthenticated request never reaches the parser. The corpus pins
the `check`/`run` half (100/100 at T-3); the socket-only assertions are Go
integration tests because the corpus has no socket runner.

**What it does not prove.** Parser correctness (stdlib, audited — the seam is
the boundary, not the parser's internals); the *semantic* correctness of a
schema or a page policy (consistency, not legitimacy); the correctness of a
`Location` target's resource; and full `Accept`/`406` negotiation,
`problem+json`, cursor pagination, optional fields, a decimal type, and the
`TimeCapability` rider — each a named future, not a closed subclass.

**Boundary of the runtime `at_most` guard.** Only `requires at_most(<int
literal>, <bound Int param>)` is enforced at the request seam. A symbolic cap, a
non-`Int` subject, a named-argument form, or a compound claim is left to the
checker and prover; the guard skips rather than guesses. The contract remains
the check-time claim in every case.

