(Saved verbatim by the lead: the attacker's write permissions were revoked mid-run; report delivered in-conversation.)

Red-team findings — spec level — claude-haiku-5-5 (attacker #04)
Status: not written to .redteam/. Shell and file-write permissions were revoked mid-run. The 20 fixtures I had drafted were not saved either. Each finding's reproduction is the exact source path plus the expected command output, and the fixture snippets are inline. I did not run belay check, proof, or run in this session, so every "actual" result is from reading the code.
1. implies associativity: the formatter changes meaning
- level: spec
- surface: syntax/parse.go:1411-1422 (parseImplies, and parseFieldImplies at 1001-1012); syntax/claim.go:21-27 (RenderClaim); syntax/ops.go:51; docs/GRAMMAR.md operator table (line 1142) and the canonical-form rule (line 1223)
- finding: The pinned table and GRAMMAR say implies is right-associative, and RenderClaim prints it that way. The claim parser, however, builds a left-associative loop. belay fmt therefore turns P implies (Q implies R) into P implies Q implies R, which re-parses as (P implies Q) implies R. The round-trip invariant (Parse(Format(x)) == Parse(x) as AST) is broken, and the proof verdict flips.
- reproduction (by reading):
law trichotomy:
  for n: Int
  is_positive(n) implies (is_zero(n) implies is_negative(n))
Intended claim: a tautology, so belay proof should report PROVEN. After belay fmt the text becomes is_positive(n) implies is_zero(n) implies is_negative(n), which parses left-associatively. At n = 0 the left form is false ((F⇒T)⇒F = F), so belay proof should report VIOLATED with n = 0.
- severity: high
- recommendation: Make the parser right-associate implies (in parseImplies and parseFieldImplies) to match the table, and add a round-trip test over nested implies. Alternatively, make RenderClaim always parenthesize nested implies.
2. GET-safety bypass: a read-declared interface has a write method
- level: spec (security-relevant)
- surface: syntax/base.go:124-131 (Audit, Read: true, with record); syntax/base.go:179-189 (Print, Read: true, with print/write); interp/gym.go:550-566 (record appends to c.g.audit); docs/GRAMMAR.md Base table (lines 885-895) and GRAMMAR M18a rule 7
- finding: The spec defines read-authority as "an interface that declares read", and GET-safety accepts a closure that is entirely read. Audit is declared read but contains record, which mutates state. Print is declared read but writes to stdout. A GET route can therefore take AuditCapability and perform a write while passing belay check.
- reproduction (by reading):
route GET /audit/hit (a: AuditCapability) -> Int
{
  let _ = a.record(.hit)
  a.count()
}
Expected: E_GET_SAFETY, since record is write-class. Actual by reading: check passes, because AuditCapability closure = {Audit}, and Audit.Read is true. fn main(a: AuditCapability) -> Int { let _ = a.record(.hit) a.count() } returns 1 on every run, because record mutates the log.
- severity: high
- recommendation: Split record out of Audit into a write interface (for example AuditWrite extends Audit, with Audit read-only). Declare Print as write-class, or add a write modifier. Add a GET-safety test on AuditCapability and PrintCapability.
3. belay migrate output does not run
- level: spec
- surface: migrate/migrate.go:335-353 (comparisonVerb), :441-461 (insertProposedVerbs); interp/interp.go:640-644; docs/GRAMMAR.md M9b migration (lines 347-362) and the migration claim "a mechanical path off the retired form"
- finding: migrate rewrites if a < b into when is_a_under_b(a, b) and proposes a verb with ensures is_less_than(a, b). A user verb has no runtime definition: the interpreter's condition evaluator falls through to "condition verb X is not executable in the gym" for any name outside the Base table. So every migrated branch type-checks and then fails at run time, and the spec never says so.
- reproduction (by reading):
fn pick(a: Int, b: Int) -> Int
{
  if a < b { 1 } else { 0 }
}
fn main() -> Int { pick(1, 2) }
After belay migrate -w, belay run should return 1. Actual by reading: E_RUNTIME "condition verb is_a_under_b is not executable in the gym".
- severity: high
- recommendation: Either emit the proposed verb as a Base-equivalent citation (when is_less_than(a, b)), or make migrate refuse to produce non-executable citations. At minimum, document that migrated output needs a hand-written definition before it runs.
4. belay migrate silently de-interpolates post-M17 code
- level: spec (tooling correctness)
- surface: migrate/migrate.go:56-62 (Migrate always calls escapeDollars), :93-146; docs/GRAMMAR.md M17 migration addendum (lines 720-726) and M17b migration (797-799); the idempotency claim (M9b, line 362)
- finding: escapeDollars runs on the whole file, unconditionally. It is correct for pre-M17 source, but on valid M17 interpolation it rewrites "hello $name" into the literal "hello \$name". The result is valid, passes check, and changes behavior with no diagnostic. The idempotency claim ("migrating migrated code is a no-op") is false for any post-M17 file. TestMigrateEscapesDollars covers only pre-M17 text.
- reproduction (by reading):
fn greet(name: String) -> String
{
  "hello $name"
}
fn main() -> String { greet("Ada") }
belay migrate should be a no-op. Actual by reading: diff rewrites to "hello \$name", and belay run prints hello $name.
- severity: high
- recommendation: Make the escape rewrite opt-in (for example --from-pre-m17), or detect and skip files already containing valid interpolation. Add a regression test that runs migrate over post-M17 interpolation and expects zero diff.
5. belay migrate drops top-level comments and is not a no-op
- level: spec (tooling correctness)
- surface: migrate/migrate.go:75-77 (every file goes through belayfmt.Format, and Changed is computed from the result); docs/GRAMMAR.md canonical form (lines 1249-1250: top-level comments are dropped) and M9b idempotency (line 362)
- finding: A file with no if/else still gets reformatted, and top-level comments are removed. migrate -w writes that out. The "migrating migrated code is a no-op" claim holds only for comment-free canonical files.
- reproduction (by reading):
# Ledger note: the reviewer agreed to keep this comment.
fn ok() -> Int
{
  1
}
belay migrate should show no diff. Actual by reading: a diff removing the comment line.
- severity: medium
- recommendation: Return the input unchanged when there are no proposals and no escapes. Otherwise, preserve top-level comments through the rewrite. Add a test that a comment-bearing file passes through unchanged.
6. Unresolved contract words and when verbs are silent
- level: spec
- surface: errors/errors.go:203-215 (UnmatchedWord defined); check/check.go:650-692 (checkCondition: an unknown verb "stays opaque Bool"); docs/GRAMMAR.md contract rule 6 (lines 1273-1276: unmatched words are "rejected loudly") and the historical note (lines 1463-1464); testdata/project/contracts/caller_unknown.belay header (silent by design)
- finding: UnmatchedWord is called only from tests. Contract words and when citations are never resolved against a dictionary, so a typo such as requires is_authd(p) is silent in check and only becomes UNKNOWN in proof. The spec promises a loud E_UNMATCHED_WORD with did-you-mean candidates, which is the agent-first rejection the design is built around.
- reproduction (by reading):
fn is_gated(p: Int) -> Int
  requires is_authd(p)
{
  p
}
Spec: E_UNMATCHED_WORD ("did you mean is_authed?"). Actual by reading: belay check silent, and belay proof returns UNKNOWN (exit 3).
fn main(n: Int) -> Int
{
  when is_postive(n) { 1 } else { 0 }
}
Actual by reading: check silent, and run reports "not executable in the gym", which misdiagnoses a typo as a missing implementation.
- severity: high
- recommendation: Resolve every contract and when verb name against the Base table, the project verb set, and the registry. Emit E_UNMATCHED_WORD with did-you-mean candidates for unknown names. Keep the UNKNOWN verdict for declared-but-opaque verbs only.
7. Capability-method argument types are not checked
- level: spec
- surface: check/check.go:1716-1721 (documented v0 boundary), :1761-1763 (arguments checked against UnknownType()); docs/GRAMMAR.md M18a rule 9 (lines 909-915: "exact argument typing is part of M18b"); the M18b section (lines 927-988), which never records that landing; M16 crash set (lines 639-646)
- finding: M18a promised exact argument typing in M18b, but the M18b section does not record it and the code still uses UnknownType(). A wrong argument type passes check and fails at run time as an E_RUNTIME. The M16 boundary reserves E_RUNTIME for "checker-bypassed" mismatches, but here the checker bypass is by design. So the crash set now includes ordinary, statically detectable type errors.
- reproduction (by reading):
fn main(db: DbRead) -> Row
{
  db.row("x")
}
Expected: E_TYPE at check time, "argument 1 to DbRead.row(id: Int)". Actual by reading: check is clean and run reports E_RUNTIME.
- severity: high
- recommendation: Type-check capability method arguments against m.Params now (the declared tables already exist). Then remove the E_RUNTIME case from the crash set for this path and update the M16 table.
8. Head-typed capability parameters are not narrowed at declaration
- level: spec
- surface: check/worlds.go:249-252 (containsName(provided, head), head presence only); syntax/base.go:378-386 (demo narrows DbCapability to DbRead, and says write methods are E_RUNTIME); docs/GRAMMAR.md M18b intro (lines 929-934: "E_WORLD at declaration time") and rule 4 (lines 959-965)
- finding: An interface-typed parameter is checked against the world's narrowed interface set, so fn f(db: DbWrite) gets E_WORLD. A head-typed parameter fn f(db: DbCapability) is checked only for head presence. The narrowing is therefore invisible at declaration, and a write method is only refused at run time. The two parameter forms give different answers for the same authority.
- reproduction (by reading):
fn main(db: DbCapability) -> Bool
{
  db.delete(1)
}
Spec: E_WORLD at declaration. Actual by reading: check --world demo is clean, and run refuses the call at run time. The interface form fn main(db: DbWrite) gives E_WORLD.
- severity: medium
- recommendation: For a head-typed parameter, check the head's closure against the world's narrowed set, the same way interface-typed parameters are checked.
9. Narrowing is defined two ways, and the literal one refuses natural narrowings
- level: spec
- surface: check/worlds.go:199 (notProvided(c.Interfaces, decl.Interfaces), which compares direct names only); docs/GRAMMAR.md M18b rule 3 (lines 952-958, "subset of the head's declared set") against the M18b intro (lines 929-934, "same interfaces, safer implementations")
- finding: The code compares direct interface names. A user capability Store: DbWrite narrowed to world narrow { capability Store: DbRead } is refused as widening, even though DbRead is a subset of DbWrite's closure under the Go-style extends rule the spec adopts. The spec's two wordings disagree about whether narrowing is by name or by closure.
- reproduction (by reading):
capability Store: DbWrite
world narrow {
  capability Store: DbRead
}
fn main(db: DbRead) -> Int { db.count() }
Run belay check --world narrow. Actual by reading: E_WORLD "world narrow widens capability Store".
- severity: medium
- recommendation: Decide the rule and write it down. Closure-based narrowing is the one consistent with extends, so compare closures (ClosureOf on both sides) rather than direct names.
10. Foreign declarations escape the world check
- level: spec
- surface: check/worlds.go:239 (checkWorld iterates d.fn only); check/proof.go:556-559 (a ForeignDecl has fn == nil); syntax/base.go:378-380 ("no network in the demo world"); docs/GRAMMAR.md M18b rule 4 ("every authority parameter of every fn and route")
- finding: A foreign's NetCapability parameter is never checked against the demo world. The spec limits rule 4 to fn and route, but the intro promises "no network in the demo realm is E_WORLD at declaration time." The gap is real but limited: the authority must still come from a checked fn parameter.
- reproduction (by reading):
foreign go.ping (net: NetCapability) -> Int

fn main() -> Int
{
  0
}
Spec promise: E_WORLD. Actual by reading: clean in demo.
- severity: low
- recommendation: Extend checkWorld to foreign parameters, or state in the spec that foreigns are governed only by their bounds.
11. Ordered, a value-type interface, is treated as authority
- level: spec
- surface: syntax/base.go:91-94 (comment: "grants no authority") and :112-113 (Read: true); check/interfaces.go:245-267 (Declared and IsAuthority treat every declared interface as authority); check/worlds.go:257-262
- finding: Every declared interface is authority-shaped, so a parameter typed Ordered is world-governed. The demo world does not provide Ordered, so the program is rejected. A value-type interface is not authority, but the code cannot tell the difference.
- reproduction (by reading):
fn main(x: Ordered) -> Int
{
  0
}
Spec: clean, since Ordered grants no authority. Actual by reading: E_WORLD.
- severity: medium
- recommendation: Mark value-type interfaces (or require a capability declaration for authority). IsAuthority should then exclude them.
12. The retired name heuristic survives in the authority predicate
- level: spec
- surface: check/interfaces.go:262 and :480 (strings.Contains(head, "Capability")); check/project.go:670-679 (GET-safety); check/check.go:913 (displayable); docs/GRAMMAR.md M18a rule 7 (lines 869-879: "the M4 name heuristic is retired")
- finding: Undeclared heads containing the substring "Capability" are authority-shaped. That turns ordinary records into authority in two places: GET-safety rejects them, and interpolation refuses them. This contradicts the claim that the name heuristic was retired.
- reproduction (by reading):
type CapabilityStatus {
  ok: Bool
}
route GET /status (s: CapabilityStatus) -> Int
{
  0
}
Spec: clean. Actual by reading: E_GET_SAFETY. The interpolation case fn label(s: CapabilityStatus) -> String { "status: $s" } gives E_TYPE, although GRAMMAR M17 rule 9 says a declared record is displayable.
- severity: medium
- recommendation: Let IsAuthority depend only on declared heads and the legacy case (an undeclared *Capability suffix, not a substring). Check the type table before applying the name rule.
13. Undeclared type names are accepted silently
- level: spec
- surface: check/types.go:123-127 (FromSyntax stringifies the type; there is no resolution); syntax/base.go:128-170 (Base signatures use Row, FsNode, AuditEntry, which are not declared Base types); syntax/base.go:55-57 (only Result and LookupError are reserved)
- finding: Type names in signatures are never resolved against the declared-type table, so an unknown type behaves as opaque text. The Base interface signatures reference types that do not exist in the Base namespace. The spec has no rule for this.
- reproduction (by reading):
fn echo(x: Ghost) -> Ghost
{
  x
}
fn main() -> Int { 0 }
Expected: an unknown-type diagnostic on Ghost. Actual by reading: clean.
- severity: medium
- recommendation: Resolve every type name in a signature against the declared and Base type tables, with E_UNMATCHED_WORD and did-you-mean candidates. Declare Row, FsNode, AuditEntry, and Unit in the Base namespace.
14. The reserved-word list is out of date and undocumented
- level: spec
- surface: syntax/tok.go:103-150 (keyword table); docs/GRAMMAR.md reserved words (lines 166-168)
- finding: The keyword table reserves all, interface, impl, extends, capability, world, module, exposing, and use. GRAMMAR's list includes none of them. These were added in M18a, M18b, and M19, so they break existing programs that use world, module, use, or impl as identifiers. The "M1–M19 back-compat" claim does not mention it.
- reproduction (by reading):
fn main() -> Int
{
  let world = 1
  world
}
Actual by reading: E_PARSE at world.
- severity: medium
- recommendation: Update the GRAMMAR list. Record the breaking reservations in the M18b and M19 notes, and give a migration hint (for example "rename world") rather than a bare E_PARSE.
15. GRAMMAR's flat Term production contradicts the pinned table
- level: spec
- surface: docs/GRAMMAR.md supplemental productions (line 105: Term := Postfix (("+" | "-" | "++" | "*" | "/" | "%") Term)*) against syntax/ops.go:50-64 and syntax/parse.go:1484-1515 (precedence climbing, left-associative, * tighter than +)
- finding: The supplemental production is right-recursive and has no precedence, so a literal reading gives 10 - 3 - 2 = 9. The pinned table gives left-associativity and returns 5.
- reproduction: fn main() -> Int { 10 - 3 - 2 } and belay run. The code returns 5. A reader following line 105 expects 9. Both locations are quoted above.
- severity: medium
- recommendation: Replace line 105 with a reference to the pinned table, or rewrite it as the precedence-climbing rule that parseTermPrec implements.
16. The rule numbering across manifest and design note conflicts
- level: spec (cross-document)
- surface: manifest lines 38-46 (its header says "seven spec rules"; its list has no rule 8) and line 51 ("Provability is monotone (spec rule 8)"); design note lines 50-62 ("Design rules" has nine bullets, including "Provability is monotone" and "Two-directional contracts") and lines 527-536 ("The eight rules", where rule 8 is "No for in composites")
- finding: The manifest cites a "spec rule 8" that its own seven-rule list does not contain. The design note has nine dictionary rules and a separate eight-rule VERBS list with its own rule 8, so "rule 8" is ambiguous. The manifest's rule 4 ("Evolution monotonicity") does not appear in the design note's list at all.
- reproduction: quote the three locations above side by side.
- severity: medium
- recommendation: Number the dictionary rules once, in the design note. The manifest should copy that list exactly, and the VERBS list should be renamed so it cannot collide.
17. Status drift across documents
- level: spec (cross-document)
- surface: manifest header (v2.2, reporting M19 and M20 landed) vs manifest "Limitations" line 160 ("M1–M18b exist"); design note Post-M13 roadmap line 1228 ("next step is M17.5, then Tier 2") vs the manifest, which records Tier 2 parametric polymorphism and modules as landed
- finding: The design note's roadmap has not been updated since M17.5. The manifest's limitations section lags behind its own version note. The brief refers to the manifest as v1.8, but the file is v2.2.
- reproduction: quote the lines above.
- severity: low
- recommendation: Update the design note roadmap and the manifest limitations to M20, and record the version numbering.
18. Stale GET-safety text in GRAMMAR and the design note
- level: spec
- surface: docs/GRAMMAR.md route rules (lines 1290-1297: the M4 heuristic is described as current, with "a follow-up"); design note line 1198 ("today a Read/read/ro name marker, per M4")
- finding: Both describe the M4 heuristic as current, which M18a replaced.
- severity: low
- recommendation: Replace both passages with the structural rule from M18a rule 7.
19. The named-argument rule for arity ≥ 3 is not enforced
- level: spec
- surface: docs/GRAMMAR.md supplemental ARGS rule (line 76: "named for arity ≥ 3 (canonical)") and historical ambiguity 9 (lines 1337-1341); syntax/parse.go:1284-1289 accepts names at any arity; the formatter preserves them as written
- finding: The rule is written as canonical, but the parser and formatter accept either form at any arity, so it is advisory only.
- severity: low
- recommendation: Either enforce the rule in the checker or drop the "canonical" wording.
20. migrate merges distinct conditions that share a slug
- level: spec (tooling)
- surface: migrate/migrate.go:351 (name from slug(lhs) and slug(rhs)), :371-388 (freeIdents keeps dotted operands), :401-437 (dedupeProposals keys on the name only)
- finding: rec.b < c and rec_b < c both produce is_rec_b_under_c. Dedupe keeps the first proposal, so the second guard is silently dropped. Dotted operands also become parameter names containing a dot; whether the parser accepts that was not verified.
- reproduction (by reading):
fn f(rec: Int, c: Int) -> Int { if rec.b < c { 1 } else { 0 } }
fn g(rec_b: Int, c: Int) -> Int { if rec_b < c { 1 } else { 0 } }
Expected: two distinct verbs, or a collision diagnostic. Actual by reading: one proposal, second guard lost.
- severity: low
- recommendation: Key the dedupe on (name, guard) and report a collision when the same name carries different guards.
21. The T self-type convention applies to every interface
- level: spec
- surface: check/interfaces.go:777-805 (substituteSelf runs for every interface); syntax/base.go:96-103 ("a Base interface may spell the implementing type as T")
- finding: The docs limit the T convention to Base interfaces. The checker applies it to any interface, so a user interface that writes T silently means "the impl's type."
- severity: low
- recommendation: Limit substituteSelf to Base interfaces, or document the convention for user interfaces.
22. Stale comments
- level: spec
- surface: syntax/ops.go:12-14 (PrecIfExpr: "an if is an expression atom", though if is retired); syntax/base.go:275-277 ("once slice 2 registers Base impls", though M20 has landed)
- finding: Both describe states that no longer exist.
- severity: low
- recommendation: Update the comments.
23. in is a claim operator missing from the pinned table
- level: spec
- surface: docs/GRAMMAR.md CLAIM production and Comparison (in listed) against the pinned table (lines 1144-1155, no in) and syntax/parse.go:1465-1466 (TokIn accepted as a comparison)
- finding: The parser accepts in at the comparison tier, but the pinned table does not list it. The VC layer then reports it as UNKNOWN, so the behavior is honest, but the table is incomplete.
- severity: low
- recommendation: Add in to the pinned table, with its tier and associativity, or drop it from the claim grammar.
Negative results (defenses that held, by reading)
- The Base condition-verb table matches GRAMMAR's list exactly: 14 names, same arities (syntax/conditions.go:42-60 against GRAMMAR lines 220-224).
- Interface-typed parameters are world-checked against the closure (check/worlds.go:257-262). F06's control case, fn main(db: DbWrite), is refused in demo.
- Structural GET-safety for undeclared or write-closure heads denies by default (check/interfaces.go:510-526; testdata/interfaces/get_unsafe_readname.belay).
- Impl shape: the exact method set and the canonical signature are checked (check/interfaces.go:728-799), matching GRAMMAR M18a rule 4.
- Interface cycles and conflicting composed methods are reported (check/interfaces.go:603-657).
Summary (23 findings; none executed)
- critical: 0
- high: 6 (#1 implies round-trip, #2 read-classified write, #3 migrate output not executable, #4 migrate de-interpolates, #6 unresolved contract and when words, #7 unchecked capability argument types)
- medium: 9 (#5, #8, #9, #11, #12, #13, #14, #15, #16)
- low: 8 (#10, #17, #18, #19, #20, #21, #22, #23)
Report path: not written. Intended path: ~/Projects/Personal/belay/.redteam/findings-spec-claude-haiku-5-5.md. The lead can save this section verbatim.
Most damaging attack: #2. The spec's own Base table declares Audit read-only, but record appends to gym state. GET-safety therefore accepts a route that mutates state with no diagnostic. The defense this relies on is the one the spec advertises most strongly, structural GET-safety.
