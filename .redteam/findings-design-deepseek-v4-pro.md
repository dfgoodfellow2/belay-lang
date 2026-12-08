# Red-team findings — design level (cold read)

- **attacker:** red-team #01
- **model:** DeepSeek V4 Pro
- **level:** design (cold read, stranger test)
- **date:** 2026-11-26
- **corpus state:** M18b/M19/M20 landed (HEAD `82d30f7`); manifest v2.2 on disk
- **stance:** staff engineer deciding whether to adopt Belay for a security-critical backend
- **method:** read the red-team spec; read the manifest and the design-note core sections (thesis, Design rules, Post-M13 roadmap Tier 1–2, session 44–60 decision blocks, the seam, the fragment boundary) with no conversation context; verified every executable attack against the belay CLI at HEAD.

All reproductions were run against the actual compiler. Fixtures are in `.redteam/fixtures/d0*.belay` (workspace `.redteam/`). Exit codes: 0 success, 2 program error, 3 undecidable claim, 4 runtime failure (per `cmd/belay/main.go`).

---

## 1. The default gate verifies no claims: a provably false contract checks green

- **level:** design
- **surface:** manifest pitch (line 32: "the language demands a proof that the laws still hold — or a concrete counterexample"); manifest subcommand list (line 92: "check (contracts, bodies, laws)"); `cmd/belay/main.go` `runCheck` (lines 326–333: only *call-site* obligations are proved, with a 2-second z3 timeout, and only VIOLATED verdicts surface); design note thesis (line 26: "verify claims, not code").
- **finding:** The pitch's central mechanism is a *demand*: when an agent edits code, the language demands proof or a counterexample. In the implemented loop, the gate agents actually run — `belay check`, "the fast build gate" — verifies **no** `ensures` claims and no laws. It type-checks bodies, checks declarations, and proves *call-site `requires` obligations only* (violated-only, 2s timeout; everything else "stays silent here and is reported by `belay proof`", per the code's own comment). A function whose body is `-1` with `ensures is_positive(result)` — a decidable claim, provably false — returns `ok:true`. The demand exists only in the separate, opt-in `belay proof` command, which nothing in the documented agent loop (generate → compile/check → read errors) runs. The design's foundational asymmetry — "the compiler is the only reviewer that is always awake" — is awake but not looking at claims.
- **reproduction:** `.redteam/fixtures/d02_check_false_claim.belay` — `belay check` → `{"file":"...","decls":1,"ok":true}` (green); `belay proof` → `E_COUNTEREXAMPLE "claim violated: ensures is_positive(result)"`, exit 2. A false central law is equally invisible to check.
- **severity:** critical
- **recommendation:** Make `belay check` verify the decidable claim fragment it already has the machinery for (the M14 field-claim prover proves linear single-variable claims z3-free; the call-obligation path already runs z3 with a short timeout). Minimally: have check emit a structured, nonzero-severity record for every *unproven* contract obligation so the loop is never silent. Then the pitch sentence becomes true of the default command.

## 2. Unknown security vocabulary is accepted silently in every citation position

- **level:** design
- **surface:** GRAMMAR.md "One dictionary, three roles" rule 6 (lines 1273–1276: "Unmatched words are rejected loudly... `E_UNMATCHED_WORD`... did-you-mean candidates"); design note Example 1 (line 392: "Typos die here with did-you-mean candidates"); `cmd/belay/main.go` line 271 (the check error surface — contract citations are not in it); `check/` (grep shows no `E_UNMATCHED_WORD` path for contract words; the code path exists only for `use`/module names, dispatch subjects, and lowercase call heads).
- **finding:** A contract citing a verb that does not exist anywhere — `requires nosuchverb(x)`, `ensures othernosuchverb(result)` — checks `ok:true`. Same for `when nosuchcond(x)` conditions (the M9a citation-only rule rejects *expressions* — `when x < 2` is E_PARSE — but accepts *unknown citations*), for unknown bare calls in bodies, and for unknown type names (`fn f(s: Sring) -> Int { 1 }` is green; typo'd types behave as opaque type atoms). In a security-first language, a misspelled security verb or type silently removes the intended check — the exact failure mode the agent-first pitch exists to eliminate. `belay proof` degrades these honestly to `E_UNKNOWN`, but the default gate says nothing, and the docs twice promise a rejection mechanism that does not exist.
- **reproduction:** `.redteam/fixtures/d01_flagship_example_slice.belay` (all verbs/types undefined → `ok:true`), `.redteam/fixtures/d05_unknown_condition.belay` (→ `ok:true`), `.redteam/fixtures/d06_unknown_requires.belay` (check → `ok:true`; proof → `E_UNKNOWN`, exit 3). GRAMMAR rule 6 quoted above is the promise the code does not keep.
- **severity:** critical
- **recommendation:** Resolve every contract citation and `when` condition against the symbol table (core verbs + declared verbs/composites) in `belay check` and emit `E_UNMATCHED_WORD` with did-you-mean candidates, exactly as GRAMMAR rule 6 already specifies; require unknown type names in signatures to be declared (or spelled as an explicit opaque form), never silently accepted.

## 3. The flagship worked example checks green on a compiler that implements none of its eleven mechanisms

- **level:** design
- **surface:** design note Example 1 (lines 330–400, "eleven mechanisms... shorter than its current Go equivalent"); manifest "The worked examples" (lines 83–84); GRAMMAR declaration surface (no `fsm`, no `binds_identity`, no guard-coverage pass, no `audit precedes`).
- **finding:** The only full-stack example the documents offer exercises eleven mechanisms; six of them (fsm session, binds_identity, guard coverage, audit precedes, lifetime monotonicity, provenance_chain) have no grammar production and no checker pass through M20. Because of findings 1 and 2, the example's function — with every security verb and type undefined — passes `belay check` as green, so a stranger who types in the docs' own flagship sees success and concludes the security machinery exists. It does not: the same shape crashes at run (`E_RUNTIME "type namespace `Report` is not available in the gym"`), and `fsm` is a parse error. The claim "the function is SHORTER than its current Go equivalent" compares against an implementation that does not exist.
- **reproduction:** `.redteam/fixtures/d01_flagship_example_slice.belay` → check `ok:true`; run of the runnable subset (DbCapability + `Report.render`) → `E_RUNTIME`, exit 4. `.redteam/fixtures/d07_fsm.belay` → `E_PARSE at 1:1 "expected a declaration"` (hint list contains no `fsm`).
- **severity:** high
- **recommendation:** Label every worked-example mechanism with its landed status, or replace Example 1 with one flagship written in the actual M20 language; gate the example's claims ("shorter than Go") on the mechanisms it exercises being runnable end to end.

## 4. The normative rule set exists in three mutually inconsistent versions

- **level:** design
- **surface:** design note "Design rules (dictionary spec)" (lines 50–62, **nine** rules, with Provability-is-monotone as rule 8 and Ergonomics-are-agent-relative as rule 9); manifest "The seven spec rules" (lines 40–46, **seven** rules); the red-team tasking ("the nine spec rules").
- **finding:** The manifest's list drops Two-directional contracts, Provability-is-monotone, and Ergonomics-are-agent-relative, and adds a rule — Evolution monotonicity ("the dictionary and laws grow freely; shrinking requires human sign-off") — that exists in neither the design note's nine nor the registry's separate "eight rules". The manifest then cites "Provability is monotone (spec rule 8)" (line 51) — a reference into a list that document does not contain. Two documents both declare themselves the authority for the language and disagree on its constitution; a stranger cannot tell which rules govern, and a rule-number citation is unauditable.
- **reproduction:** the three lists side by side (design note lines 54–62; manifest lines 40–46; manifest line 51's "spec rule 8" citation with no rule 8 in sight).
- **severity:** medium
- **recommendation:** Adopt the design note's nine as canonical (the manifest's own text cites rule 8 from that list), renumber once, and either delete "Evolution monotonicity" from the manifest list or map it explicitly to a design-note rule.

## 5. The decided-state version named by the tasking does not exist in the record

- **level:** design
- **surface:** red-team tasking ("manifest v1.8 — the decided state"); manifest file (line 18: "Manifest (v2.2)"); embedded version notes (v1.6 at M16/session 52, v2.0 at M18b, v2.2 at M20).
- **finding:** Version provenance is how the project tracks its decided state, and the three sources disagree: the tasking says v1.8, the file says v2.2, and the on-disk bump chain jumps v1.6 → v2.0 → v2.2. No v1.8 exists anywhere in the record. A cold reader cannot anchor "the decided state" to a document.
- **reproduction:** three quoted locations; no v1.8 note exists in either document.
- **severity:** low
- **recommendation:** Reconcile (tasking to v2.2, or add the missing v1.7/v1.8 notes) and keep the version-note chain contiguous in the manifest header.

## 6. The design note's own roadmap contradicts its own landing records

- **level:** design
- **surface:** design note Post-M13 roadmap Tier 2 (line 1205: "Parametric polymorphism... The checker is monomorphic by construction; constraint-based inference over the fragment may be tractable") and "Sequencing rationale" (line 1228: "the next step is M17.5 (the emitter rewrite demonstration), then Tier 2") vs session-60 landing block (lines 1158–1159: "The skill reversed the historical claim 'the checker is monomorphic by construction': the checker is now generic in the Dafny sense") and the manifest's roadmap (Tier 2 lists polymorphism and modules as landed).
- **finding:** The document that declares itself "the authority for the language" (design note line 20) still tells a stranger that the checker is monomorphic and that M17.5 is the next step — five milestones (M17.5, M18a, M18b, M19, M20) behind its own session records, which sit ~30 lines above the stale sections in the same file. A stranger who reads the authority first plans against a checker that no longer exists.
- **reproduction:** the three quoted locations (all in `security-first-agent-first-language-design.md`).
- **severity:** medium
- **recommendation:** Give the design note's summary sections (roadmap, sequencing) the same landing-bump discipline as its session blocks — the same document proves the discipline is available.

## 7. Pillar 5's mechanism claims outrun everything the spec'd components deliver

- **level:** design
- **surface:** design note Design pillars, item 5 (line 37: "Swift-style stable ABI and shared libraries make incremental compiles take about 100 ms. `run` is hermetic and capability-sandboxed by default: an agent cannot touch the real filesystem or network without grants"); manifest Limitations (line 163: "cwd scoping is not a virtual file tree (absolute paths are not confined)"); manifest M5a (line 72) and M20 (line 119: "one C function per used type combination").
- **finding:** Two overclaims in one pillar. (a) The ~100 ms incremental-compile claim is credited to a stable ABI and shared libraries — nothing in the spec provides either; the C backend *monomorphizes* (the opposite of shared-library polymorphism), the proof tier spawns z3 and admits bitblast is slow, and no incremental-compilation mechanism exists anywhere. (b) "An agent cannot touch the real filesystem or network without grants" is contradicted by the project's own limitations: a sandboxed foreign is confined only by scratch cwd + net namespace + unprivileged user, and absolute paths are explicitly not confined — a sandboxed foreign can read/write any absolute path the user can. The seam's own honesty line ("bounded, not verified", design note line 238) is the accurate statement; the pillar overclaims it, and adoption decisions (data exfiltration posture) rest on the stronger claim.
- **reproduction:** design note line 37 vs manifest line 163, quoted; M20 monomorphization (manifest line 119, session-60 block) as the mechanism that replaces the pillar's shared-library premise.
- **severity:** high
- **recommendation:** Rewrite pillar 5 to the real mechanism (Go toolchain + structured errors, measured; harness = net-namespace + scratch cwd + timeout) and state the absolute-path hole in the pillar, not only in the limitations.

## 8. The pitch's proof-or-counterexample is four verdicts in reality, and a vacuous law exits 0

- **level:** design
- **surface:** manifest pitch (line 32); manifest M3 proof gate (line 68: three verdicts named, a fourth — VACUOUS — unmentioned in the pitch); `cmd/belay/main.go` `runProof` (lines 431–433: vacuous laws print "VACUOUS" to *stdout* and never set a nonzero exit; line 368: "0 (all proven or vacuous)").
- **finding:** The pitch promises a binary: proof or concrete counterexample. The mechanism delivers four verdicts — PROVEN, VIOLATED, UNKNOWN (the common case for anything outside the Int fragment: every String-content claim, every unknown-verb citation, every non-length collection claim), and VACUOUS (a law whose quantifier type matches no function parameter — including one made vacuous by a typo'd type). Worse for a CI gate: a vacuous law makes `belay proof` **exit 0**, so a law that applies to nothing passes an exit-code gate silently. The pitch never mentions the third and fourth states, and the exit-code contract (0/2/3) treats "proved nothing" as success.
- **reproduction:** `law all_positive: for x: Int; is_positive(x)` with no Int-parameter function → stdout `VACUOUS law all_positive: no function parameter matches Int`, `proof: 0 proven, 0 unknown, 0 violated, 1 vacuous`, exit 0. `testdata/proof_unknown.belay` → `E_UNKNOWN` (opaque `live(p)` claim), exit 3.
- **severity:** medium
- **recommendation:** State all four verdicts in the pitch; make VACUOUS a nonzero exit code (or require an explicit `--allow-vacuous`), so a law matching nothing cannot pass a CI gate.

## 9. Modules type-check but cannot run: no multi-file runtime

- **level:** design
- **surface:** GRAMMAR M19 §10 "Runtime boundary" (lines 1058–1062: "The interpreter and C backend run one file... true cross-file runtime resolution is out of scope (there is no multi-file runtime)"); design note session 59 (line 1148); `belay run` usage (single `[file]`).
- **finding:** The M19 story is check-only. A two-module project checks clean when both files are listed, but the runtime resolves only self-qualified calls within one file: `belay run` on the checked caller fails `E_UNMATCHED_WORD "unknown symbol: callee"` even with `callee.belay` in the same directory. Additionally `belay check` cannot load a directory (`read ...: is a directory`) — projects must be enumerated externally, and no build tool does so. Any real backend is multi-file; at M20 the language cannot execute a program organized into modules, and this boundary is documented only in the GRAMMAR's fine print, not in the manifest's M19 milestone text (which says "qualified cross-module calls type and prove; self-qualified calls run in interp/C" — accurate but invisible to a pitch reader).
- **reproduction:** `belay check testdata/project/caps/caller_ok.belay testdata/project/caps/callee.belay` → both files `ok:true`; `belay run testdata/project/caps/caller_ok.belay` → `E_UNMATCHED_WORD "unknown symbol: callee"`, exit 2.
- **severity:** high
- **recommendation:** Land a project-level runtime (link the files `check` already resolves) and directory loading for check/run; until then state the no-multi-file-runtime boundary in the manifest's M19 section and the pitch.

## 10. Data-dependent field-claim violations are unrecoverable crashes

- **level:** design
- **surface:** manifest M14 (line 60: unprovable → runtime guard) and M16 (line 62: "law violations crash... a field claim broke... alarms, not values"); design note session 49–50 (construction checking); verified `E_RUNTIME`, exit 4.
- **finding:** The crash/Result boundary puts construction on the crash side, with no value path: a field claim the checker cannot prove becomes a runtime guard, and a violated guard is `E_RUNTIME` — unrecoverable, because the only handling idiom is dispatch over `Result` and there is no try/except. A backend that constructs domain records from unvalidated input can only crash: `Account(balance: n)` with data-dependent `n < 0` terminates the program. The design's answer ("validate first in a `when` branch") works only when a decidable verb exists for the claim and the agent knows to write it; nothing in the type system forces validation before construction, and the failure cannot be contained when it happens. Contrast the M16 conversion sweep, which moved lookup misses to `Result` values for exactly this reason.
- **reproduction:** `.redteam/fixtures/d03_field_claim_crash.belay` → `belay check` ok (INFO field_check recorded), `belay run` → `E_RUNTIME "field claim violated: balance >= 0"`, exit 4.
- **severity:** medium
- **recommendation:** Add a construct-with-fallback form (e.g., checked construction returning `Result<T, E>`), mirroring the get/first conversion sweep, so data-dependent construction has a value path and the crash tier is reserved for checker-bypass alarms.

## 11. Taint through `++` (admitted): no string can be built from user input

- **level:** design
- **surface:** manifest "Open (honest)" (line 151); manifest M10 (line 56, decision 4 deferred).
- **finding:** Concatenating tainted strings is a compile error (`E_TAINT`), so composing user input into queries, logs, or messages requires a validating verb that produces a *clean* `String` first — which launders the taint signal the conservative rule exists to preserve. Honestly documented as an open item; recorded because it is the first-week friction every handler that builds strings from input will hit, and the current workaround is the laundering path.
- **reproduction:** `.redteam/fixtures/d04_taint_concat.belay` → `E_TAINT` at 8:3 (sink expects `String`), exit 2.
- **severity:** low
- **recommendation:** Implement taint propagation through `++` (`Tainted<String> ++ Tainted<String> -> Tainted<String>`) as the recorded open item, so composition keeps the signal.

## 12. The two documents describe different seams

- **level:** design
- **surface:** manifest M5a bullet (line 72: "Capabilities never cross the seam; JSON scalars, lists, and objects do") vs design note "Two trust tiers" (lines 242–243: in-process foreigns "hold the process's powers, so the declaration is a review artifact, not an enforcement") and "The seam" (line 238: "bounded, not verified").
- **finding:** The manifest's one-liner describes only the sandboxed tier's wire protocol while appearing to describe the seam. The trusted tier is in-process: there is no wire protocol and no grant boundary, and the foreign effectively receives the process's full authority — which is a capability crossing the seam in the worst direction (implicit and unbounded), by the design note's own admission. A staff engineer reading both cannot tell whether the trusted tier is contained; the design note says it is not, the manifest implies it is.
- **reproduction:** the two quotes side by side (manifest line 72; design note lines 242–243).
- **severity:** medium
- **recommendation:** Scope the manifest bullet to the sandboxed tier ("the sandboxed wire protocol carries scalars/lists/objects; the trusted in-process tier holds the process's powers and is audit-facing, not enforced").

## 13. Stranger test: the authority documents cannot teach the language

- **level:** design
- **surface:** manifest ("The internal record... remains the authority for the language", line 22; design note line 20 repeats it); the absence of any implemented-grammar section in either document (the real spec is `docs/GRAMMAR.md`, which neither authority document links).
- **finding:** A cold reader reconstructing the language from the manifest and the design-note core alone cannot: the core sections never define what the implemented language accepts; the worked examples are written in a vocabulary (`fsm`, `binds_identity`, `guard coverage`, `audit precedes`, `Principal<Student>`, `scope`) that is partly unbuilt and partly undocumented; and the two documents disagree on the current state (findings 4–6). The only true spec is GRAMMAR.md + code — and the checker's permissiveness (findings 1–2) means even the examples' green check result misleads. What I could not learn from the docs alone: what the language actually is. I had to read `docs/GRAMMAR.md` and run the compiler.
- **reproduction:** the reading path: manifest pitch → worked examples → design note core sections → attempted reconstruction → required `docs/GRAMMAR.md` and the CLI to learn the real language; findings 1–6 are the concrete failures along that path.
- **severity:** medium
- **recommendation:** Link GRAMMAR.md from both authority documents as the normative grammar, and add a one-page "the language at M20" section (declaration surface, verdict model, the check/proof split) so a stranger can learn the real language from the authority documents.

---

## Summary

**Severity counts:** critical 2 · high 3 · medium 6 · low 2 — 13 findings total.

**Most damaging attack:** #1 + #2 together — the language's entire differentiation ("code is measured by claims, not read line by line"; "the compiler is the only reviewer that is always awake") is not wired into the default loop: `belay check` proves no `ensures`/law claims (a decidable, provably false contract is green) and accepts unknown security vocabulary in every citation position with no diagnostic. An agent — or a human — can ship a backend whose every security claim is a typo, and the compiler that exists to catch exactly that says `ok:true`. Until check verifies claims (or at minimum reports unproven obligations) and rejects unknown contract words, the pitch's core promise is not true of the tool the pitch's own loop runs.

**Defenses that held (negative results):** the M9a citation-only rule is enforced for expressions (`when x < 2` → E_PARSE with a migrate hint); the proof gate's honesty rule held (opaque claims are UNKNOWN, never false-PROVEN; unknown verbs degrade to E_UNKNOWN, exit 3, not PROVEN); `E_WORLD` blocks running non-demo worlds; taint sinks (`Tainted<String>` into `String`) are compile errors with a source→sink path; violated claims yield counterexamples with exit code 2; field-claim runtime guards fire identically in the interpreter path; `go test ./...` is green at HEAD (451 top-level tests per the record).
