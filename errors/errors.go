// Package errors defines Belay's structured, machine-readable diagnostics.
//
// Every rejection is local, cheap, and points at a next move: the error code
// is stable, the position is exact, and the hints carry the candidates an
// agent needs to repair the program without a human. Errors marshal to JSON
// so a driver can consume them directly.
package errors

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Code is a stable diagnostic identifier. Agents key documentation and
// retry policy off these strings, so they never change once shipped.
type Code string

const (
	// EParse reports a syntax error: the token stream does not match the
	// grammar. It always carries a line and column.
	EParse Code = "E_PARSE"

	// EUnmatchedWord reports a contract word that does not resolve to a
	// core verb, project composite, or pack verb. Hints carry did-you-mean
	// candidates and the two legal next moves.
	EUnmatchedWord Code = "E_UNMATCHED_WORD"

	// ECollision reports two route declarations that derive the same
	// function name without an explicit `as` override.
	ECollision Code = "E_COLLISION"

	// EType reports a known-vs-known type mismatch inside a body: the
	// expression's inferred type and the expected type are both concrete
	// and different.
	EType Code = "E_TYPE"

	// EHole reports a typed hole (`...`) in a body. A hole is not an
	// ordinary error: it states what the compiler expects, so an agent can
	// fill it. `belay check` still treats it as incomplete (exit 2) and
	// keeps the distinct code so tooling can tell holes from mistakes.
	EHole Code = "E_HOLE"

	// ECounterexample reports a claim the solver refuted. The message names
	// the violated claim; the hints carry the concrete input values from the
	// solver model, so an agent can reproduce and fix the failure without
	// proof-thrash.
	ECounterexample Code = "E_COUNTEREXAMPLE"

	// EUnknown reports a claim the M3 proof gate could not decide. Unknown is
	// deliberately not a proof: untranslatable constructs, opaque verbs with a
	// satisfiable model, and solver timeouts all land here. The proof command
	// exits 3 for unknown claims, distinct from exit 2 for violations.
	EUnknown Code = "E_UNKNOWN"

	// EFuel reports that the interpreter exhausted its evaluation step
	// budget. Totality argues that evaluation terminates in principle; the
	// fuel counter is the runtime backstop that keeps a pathological program
	// (or an interpreter bug) from hanging a run. `belay run` exits 4.
	EFuel Code = "E_FUEL"

	// ERuntime reports a dynamic failure in the gym: an unknown capability
	// method, a type error in a capability argument, a missing scratch file,
	// a call-depth overflow, or a similar execution-time fault. `belay run`
	// exits 4, distinct from the parse/check exit 2.
	ERuntime Code = "E_RUNTIME"

	// EForeign reports a foreign call attempted inside the gym. The demo
	// capability profile has no foreigns: they run under the M5 sandboxed
	// harness. The diagnostic points at that next move. `belay run` exits 4.
	EForeign Code = "E_FOREIGN"

	// ENoMain reports that a run had no entry point: no `fn main` and not
	// exactly one function in the file. `belay run` exits 4.
	ENoMain Code = "E_NO_MAIN"

	// ENoCap reports a call-site capability requirement the caller cannot
	// satisfy: the callee needs a capability argument and the caller passed
	// nothing compatible. It is a declaration-time check in M4, reported at
	// the call.
	ENoCap Code = "E_NO_CAP"

	// EGetSafety reports a GET route whose capability parameter is
	// write-class under the M4 heuristic: a GET may only take capabilities
	// whose type name or arguments carry a read-only marker (`Read`, `read`,
	// or a standalone `ro`).
	EGetSafety Code = "E_GET_SAFETY"

	// ETaint reports a Tainted value flowing into a position that does not
	// accept taint: a Validated position, a plain type, or a capability
	// method argument with no taint-accepting signature. The flow is a
	// compile-time type error; there is no runtime check and no runtime
	// cost. The repair is the design: a trusted foreign whose declared
	// return type is the validated shape — the declaration is the trust
	// boundary, the foreign binary does the sanitizing out-of-process. No
	// in-language sanitize verb exists, and the bare `Validated(t)`
	// constructor is refused at run (flagged, not usable).
	ETaint Code = "E_TAINT"

	// EDispatch reports a `dispatch` that cannot resolve or cover its
	// partition law: the law is missing, is not a partition (a disjunction of
	// Bool verbs), or the case set does not match the partition's verb set.
	EDispatch Code = "E_DISPATCH"

	// E_RUNLOOP_UNMATCHED reports an inbox enum variant with no arm. The
	// derived dispatch is a structural law (the route-law shape): an unmatched
	// event is a check-time error, never a runtime default branch.
	ERunloopUnmatched Code = "E_RUNLOOP_UNMATCHED"

	// E_RUNLOOP_DUP reports two arms for one inbox variant. One handler per
	// event is the dispatch contract; a duplicate would make the derived table
	// a choice the program did not write.
	ERunloopDup Code = "E_RUNLOOP_DUP"

	// E_RUNLOOP_WILDCARD reports an `else`/`_` arm. A wildcard hides a newly
	// added event from exhaustiveness, so every variant must be named.
	ERunloopWildcard Code = "E_RUNLOOP_WILDCARD"

	// E_RUNLOOP_HANDLER reports an arm whose handler is missing, is not a
	// declared fn, is arity/type-mismatched, or requests a capability the
	// loop's `with` clause does not grant.
	ERunloopHandler Code = "E_RUNLOOP_HANDLER"

	// E_RUNLOOP_CAPABILITY_UNDECLARED reports a handler or init that references
	// authority with no matching `with` grant (EG-1). The clause is optional for
	// a pure loop; a referenced capability makes the grant required, and a
	// missing one is this error rather than authority silently supplied.
	ERunloopCapabilityUndeclared Code = "E_RUNLOOP_CAPABILITY_UNDECLARED"

	// E_RUNLOOP_STATE_TYPE reports a state type that is not a declared
	// record/enum, or an arm/init result that is not `Result<S,E>` (init:
	// `S`). The state is one typed value threaded through the loop.
	ERunloopStateType Code = "E_RUNLOOP_STATE_TYPE"

	// E_RUNLOOP_STATE_AUTHORITY reports authority stored in the state type:
	// a Principal, capability, region value, or foreign/opaque handle, found
	// transitively. Replay re-mints identity per event; state is durable data.
	ERunloopStateAuthority Code = "E_RUNLOOP_STATE_AUTHORITY"

	// E_RUNLOOP_INBOX reports a non-enum inbox or a non-positive capacity.
	// The inbox alphabet is a closed enum and its bound is a positive literal.
	ERunloopInbox Code = "E_RUNLOOP_INBOX"

	// E_RUNLOOP_DRAIN reports a missing or non-positive `drain at_most(D)`.
	// Shutdown drains admitted events; the bound is required.
	ERunloopDrain Code = "E_RUNLOOP_DRAIN"

	// E_RUNLOOP_RUNTIME reports a runloop met by a runtime door (`run`,
	// `build`, `serve`) before the interpreter runtime lands (IT5-2). The
	// declaration is check-complete — every IT5-1c row is enforced — but it
	// has no execution semantics yet, so the doors refuse rather than pretend.
	// `check` remains the only green door in this batch.
	ERunloopRuntime Code = "E_RUNLOOP_RUNTIME"

	// E_RUNLOOP_INVARIANT reports a transition whose new state fails the
	// loop's declared invariant. The checker decomposes the preservation
	// induction per arm; where the prover cannot decide an arm, the runtime
	// is the belt: every `ok` fold is evaluated against the invariant, and a
	// false result stops the run rather than continuing from a state the loop
	// promised it preserves. The diagnostic names the loop, the arm, and the
	// event.
	ERunloopInvariant Code = "E_RUNLOOP_INVARIANT"

	// E_RUNLOOP_UNPINNED reports a runloop with no `pin` clause. The pin is
	// the committed replay record; without one the trace is invocation-scoped
	// and an agent can silently skip it. The refusal mirrors E_LOOP_UNBOUNDED:
	// the silent state is made visible and refused at the same check door.
	ERunloopUnpinned Code = "E_RUNLOOP_UNPINNED"

	// E_PIN_MALFORMED reports a pin record that is missing, unreadable, or
	// does not satisfy the committed record format (index/constructor/state
	// digest lines, terminal final digest). It is a check-row refusal, never a
	// replay: `check` verifies presence, format, and arm coverage only.
	EPinMalformed Code = "E_PIN_MALFORMED"

	// E_PIN_ARM_UNCOVERED reports a record that does not exercise every
	// declared dispatch arm at least once. Distinct constructors in the record
	// versus arms declared is statically decidable, and it kills the empty or
	// one-event record an agent could commit to claim pinnedness.
	EPinArmUncovered Code = "E_PIN_ARM_UNCOVERED"

	// E_REPLAY_DIVERGENCE reports a run whose replay no longer matches the
	// committed pin record. The diagnostic names the FIRST differing event
	// (index, constructor, and the state-digest delta), so a divergent pin is
	// reviewed rather than blindly regenerated.
	EReplayDivergence Code = "E_REPLAY_DIVERGENCE"

	// E_PIN_ENSURES reports a replay whose final state violates the law named
	// by the runloop's `ensures` clause. Regeneration can fail with it too:
	// without this row `belay pin --update` would be mechanically always green,
	// and the review convention would be pure trust.
	EPinEnsures Code = "E_PIN_ENSURES"

	// EDrainExceeded reports a shutdown drain that admitted more event
	// arrivals than the loop's declared `drain at_most(D)` bound. The bound is
	// a fail-closed ceiling, not a clamp: the run stops rather than silently
	// dropping admitted events.
	EDrainExceeded Code = "E_DRAIN_EXCEEDED"

	// EClaim reports a field claim that the checker can prove false at a
	// construction site. The context (branch assumptions, inlined lets, and
	// previously proven field invariants) proves the negation of the claim;
	// the construction can never satisfy its type. It is distinct from
	// E_TYPE so agents can tell a contract violation from a shape error. A
	// claim that is merely unprovable is not an error: it records a required
	// runtime check (M14a INFO item; M14b inserts the check).
	EClaim Code = "E_CLAIM"

	// EBuild reports a failure in the C backend: an unsupported construct
	// (a foreign declaration in C v1), a non-capability entry parameter, or
	// a compiler invocation that failed. The compiler's stderr is attached
	// as a hint. `belay build` exits 2 for E_BUILD; a missing C compiler is
	// an environment failure (exit 1), reported separately.
	EBuild Code = "E_BUILD"

	// EResult reports a malformed Result signature (M16): a Result return
	// without two type arguments, or an error argument that does not name a
	// declared error enum. The error type is part of the reviewed signature;
	// an agent cannot invent an undocumented failure mode identifier.
	EResult Code = "E_RESULT"

	// EInterface reports a malformed capability interface declaration or an
	// implementation that does not satisfy one: an unknown extended interface,
	// an inheritance cycle, a conflicting method in a composed set, an unknown
	// capability interface, or an impl whose method set or signature does not
	// match the interface. Interfaces are the authority vocabulary (M18a), so
	// their defects are their own code rather than E_TYPE.
	EInterface Code = "E_INTERFACE"

	// EWorld reports a capability-world defect (M18b): a capability a signature
	// needs is not provided by the target world, a world declaration names an
	// undeclared capability or interface, a world widens a capability's declared
	// authority, or a selected world is unknown or has no runtime. Worlds are
	// the deployment profile, so their defects are their own code.
	EWorld Code = "E_WORLD"

	// EPrivate reports a cross-module reference to an item a module does not
	// expose (M19), or an unqualified cross-module reference between two
	// explicit modules. Visibility is a reviewed declaration, so the repair is
	// an expose-list append (free) or a qualified name, never an implicit grant.
	EPrivate Code = "E_PRIVATE"

	// EUnknownType reports a type name in a signature that resolves to no
	// declared type, Base type, collection head, type parameter, interface,
	// or capability. An unknown type used to stay silently opaque; it is now a
	// declaration-time error with did-you-mean candidates, so a typo cannot
	// hide as an unconstrained type (M24).
	EUnknownType Code = "E_UNKNOWN_TYPE"

	// ENamedArg reports a named argument whose label matches no declared
	// parameter name on the cited verb. Contract arguments are positional by
	// default; a label is a claim about the callee's parameter names, so a
	// miss is loud instead of silently accepted (M24).
	ENamedArg Code = "E_NAMED_ARG"

	// EDeadlock reports that every task is blocked: the deterministic
	// scheduler has no runnable task and the blocked operations can never be
	// satisfied. A deterministic model must not hang, so this is a runtime
	// failure of the whole run rather than a per-task crash value — the
	// blocking task did nothing wrong, the program's concurrency shape did
	// (M28a).
	EDeadlock Code = "E_DEADLOCK"

	// EFSConfine reports a real-filesystem operation whose path resolves
	// outside every root the target world declared (M28b). The declared roots
	// are the capability's structural boundary: an absolute path, a `..`
	// traversal, or a symlink that lands outside them is not a missing file,
	// it is an authority denial. The code is distinct from E_RUNTIME because
	// the program did not break a law; it asked for authority the world does
	// not grant, and a driver may want to surface that differently.
	//
	// The read/write asymmetry is deliberate (rule 10's value-vs-diagnostic
	// split): fs.read/fs.exists/fs.list are lookups, so a confined miss is an
	// ordinary Result.err(LookupError.missing) / false / empty list; fs.write
	// and fs.delete return no Result, so a denial is this diagnostic instead of
	// silently changing their signatures.
	EFSConfine Code = "E_FS_CONFINE"

	// EPolicy reports a dangerous-operation flag passed without a matching
	// grant in the human-owned `.belay-policy` file (M39, S2). The flag is a
	// selection among pre-authorized grants, never the grant itself: no
	// amount of source or command-line spelling can confer the authority. The
	// repair is always the human's, so the hints say so and name the line to
	// add. `check`, `proof`, and `run` exit 2.
	EPolicy Code = "E_POLICY"

	// ENoIdentity reports a declaration that uses identity-bound authority
	// (a capability/interface whose closure carries `binds_identity`) without
	// declaring a `Principal` parameter (M36a, rule R3). The misconfiguration
	// — serving per-user data with no identity — is unrepresentable rather
	// than merely discouraged: the repair is one parameter (or an explicit
	// `public` mark on a route that serves no per-user data).
	ENoIdentity Code = "E_NO_IDENTITY"

	// EIdentityForge reports an attempt to construct a sealed identity value
	// (`Principal<...>(...)`, and later `DbScope`/`Session`) or to return one
	// from a foreign seam. Identity is minted only by the audited Identity
	// capability; no app-code path constructs it (M36a).
	EIdentityForge Code = "E_IDENTITY_FORGE"

	// EScope reports an unscoped row verb, a scope widening/escape, or a role
	// with no declared scope (M36b, rule R5/R6). M36a ships the stable code
	// and message surface only; the rule lands with scoped authority.
	EScope Code = "E_SCOPE"

	// ESession reports a session typestate violation: a state-changing route
	// with a read principal, a GET with a write principal, a public route
	// carrying a session or identity-bound capability, or a write on a read
	// scope (M36b). M36a ships the stable code and message surface only.
	ESession Code = "E_SESSION"

	// EVerdictDrift reports that the kernel spec passed to `belay proof
	// --verdict` changed since its content hash was last recorded (M43/S2).
	// The spec is a trust input: the proof was reviewed against specific bytes,
	// so a changed spec invalidates that review. The gate refuses loudly and
	// requires an explicit re-review, which re-records the new hash. `proof`
	// exits 2, with the other gate refusals.
	EVerdictDrift Code = "E_VERDICT_DRIFT"

	// EKey reports a missing, weak, or refused signing-key source (TR-2). The
	// attestation primitive fails closed: a key shorter than 32 bytes, an
	// empty/short supervisor fd, a key path inside agent-writable territory, or
	// BELAY_KEY used outside the declared local tier refuses every claim. The
	// key itself never appears in the message or hints.
	EKey Code = "E_KEY"

	// ECanon reports a claim that does not re-encode canonically (TR-2): a
	// value carrying a line break or NUL, an unknown/duplicate/out-of-order
	// field, a wrong domain label, or a malformed MAC encoding. The canonical
	// encoder is the only legal producer; hand-built payloads are refused
	// rather than accepted with a lenient parse.
	ECanon Code = "E_CANON"

	// EDeployment reports that the declared deployment tier requires
	// attestation but the deployment cannot supply the element that would make
	// the claim true (TR-5): no signing key in an attested tier, or an
	// unauthenticated claim where a verified one is required. It is distinct
	// from E_POLICY (a policy-file/grant defect) and E_KEY (a configured key
	// source that is missing, weak, or refused): E_DEPLOYMENT names the tier,
	// the missing element, and the next move (provision the key, or declare
	// `deployment: local` if that is the truth). An unknown declared tier is
	// also an E_DEPLOYMENT declaration defect.
	EDeployment Code = "E_DEPLOYMENT"

	// ELoopEscape reports an early exit (`break`, `continue`, `return`, or
	// `goto`) inside a loop body (IT-1). A loop visits every element exactly
	// once, in order; early exit is the property-destroying surface. The
	// repair is a filtered comprehension or a recursive fn, never a loop
	// with an escape.
	ELoopEscape Code = "E_LOOP_ESCAPE"

	// EIterNotCollection reports a `for x in e` whose source is not a
	// `List`, `Map`, or scoped rowset (IT-1). Only finite, typed sources are
	// iterable; a numeric loop is the counted form and belongs in its own
	// header.
	EIterNotCollection Code = "E_ITER_NOT_COLLECTION"

	// ELoopUnbounded reports a counted loop (`for i in 0..n`) with no
	// `at_most(N)` (IT-2). The declared cap IS the loop's fuel, so a counted
	// loop without one is the omission this arc exists to catch: it is a hard
	// check error, not an advisory. The hints name the collection loop and
	// recursion as the two bounded alternatives.
	ELoopUnbounded Code = "E_LOOP_UNBOUNDED"

	// EAggField reports an aggregate field atom that is not in the declared
	// row schema (IT-3 phase 2, the Q5 deferral resolved). Without a `rows`
	// schema the field is dynamic and a bad field is a runtime stop; with one,
	// the field reference is checked before the program runs. The diagnostic
	// names the verb and the field, and lists the declared fields.
	EAggField Code = "E_AGG_FIELD"

	// EAggType reports an aggregate field that exists in the declared row
	// schema but has the wrong type: a `sum`/`avg`/`min`/`max` value field
	// must be `Int`, and a `*_by` group field must be `Atom` or `String` (the
	// v1 key shapes). It is distinct from E_AGG_FIELD so an agent can tell a
	// typo from a type error.
	EAggType Code = "E_AGG_TYPE"

	// ERowReserved reports a `rows` schema (or one of its fields) whose name
	// is one of the auto-injected tenancy columns: `id`, `owner`, `org`,
	// `created_at` (storage-generalization ruling 2/§3.3). Every declared
	// table gets those four columns structurally — present before the app
	// names a single field — so a business field with a reserved name
	// collides with an injected column, and a schema named one (the table
	// name is the schema's name lowercased, `rows Id` → `id`) would collide
	// with the column the same way. The diagnostic always names the reserved
	// set; the repair is a rename, never a declaration-level opt-out (ruling
	// 3: tenancy is structural, not per-schema declarable).
	ERowReserved Code = "E_ROW_RESERVED"

	// ERowKey reports a natural-key declaration defect (record-surface arc
	// I1, design-record-surface §4.1): a second `key` field in one rows
	// schema, a `key` marker on a Secret field (a secret key is a
	// contradiction — the key is the record's PUBLIC identity), or a `key`
	// marker outside a rows schema, where it has no meaning. The metadata
	// carries `KeyFields` composite-ready from day one, so a later composite
	// key is a validation relaxation, never a plumbing change.
	ERowKey Code = "E_ROW_KEY"

	// EHasGuard reports an unguarded read of a nullable row field
	// (record-surface arc I4, design-record-surface §3.5 — the taint
	// discipline applied to absence): a member access `row.field` whose
	// field some declared rows schema marks `?` (nullable) carries the
	// obligation `has(field)`, and the checker proves it from the branch
	// assumption stack — exactly one enclosing `when row.has(.field)` guard
	// (the citation form) discharges it. An unguarded access refuses here,
	// never a runtime missing-key error: absence is NOT a value, so there is
	// no three-valued comparison to write and no tri-state to leak. The
	// diagnostic names the receiver, the field, and the guard spelling; the
	// repair is the guard.
	EHasGuard Code = "E_HAS_GUARD"

	// EEngineUndeclared reports a mapped db foreign whose declaration carries
	// no `engine:` clause (storage-generalization ruling 6): SQLite is a pack
	// like Postgres, so there is NO privileged default engine the kernel
	// guesses for an undeclared declaration. The diagnostic names the foreign
	// and the closed engine set, and the repair is the one line the Postgres
	// pack's spelling already uses — `engine: go.sqlite` (or `go.postgres`)
	// on the declaration. It fires at the run/serve doors, before any child
	// spawns; an unmapped db-shaped declaration stays inert (the sandbox tier
	// answers it), and a CRUD op with no declared `rows` schema refuses
	// declare-first at the verb, never this code.
	EEngineUndeclared Code = "E_ENGINE_UNDECLARED"

	// ERegionEscape reports a region-owned value flowing into a position that
	// outlives its region (M-arc②): a return, a GC record field, a call
	// argument, a channel send, a spawn argument, a DB write, an audit record,
	// or any untyped/opaque destination. The one-directional DbScope escape
	// rule is the pattern; there is no borrow checker.
	ERegionEscape Code = "E_REGION_ESCAPE"

	// ERegionQuota reports a region quota or allocation the sealed posture
	// refuses (M-arc②, CWE-770 narrowed for region memory): a non-positive
	// quota, a quota above the 64 MiB ceiling, a negative allocation, an
	// allocation above the 1 MiB max-alloc, or an allocation that cannot fit
	// in the region's remaining bound. Constant cases fire at check time;
	// symbolic cases are refused by the registry at run time.
	ERegionQuota Code = "E_REGION_QUOTA"

	// ERegionContainer reports a region-owned value placed inside a container
	// (M-arc②, phase a): a List/Map/chan/task element has no place on the
	// element type to carry the region, so the shallow escape check cannot see
	// it. Phase (b) lifts this with region-typed containers.
	ERegionContainer Code = "E_REGION_CONTAINER"

	// ERegionDead reports use after `free_region()` (M-arc②): a read of a
	// region-owned value, an allocation, or a second free in the region's own
	// body (check time), or any such use the checker could not see (the
	// registry's runtime belt). A dangling read is a lifetime bug, so it is
	// loud, never silently aliased.
	ERegionDead Code = "E_REGION_DEAD"

	// ERegionForge reports an attempt to name or construct a sealed `Arena`
	// handle outside `arena.new` (M-arc②). The handle is the region's
	// identity: an unforgeable witness, like `Principal` and `Session`.
	ERegionForge Code = "E_REGION_FORGE"

	// EPackManifest reports a malformed `pack/v1` manifest: a missing or
	// invalid field, a non-canonical encoding, an unknown content kind, or a
	// bad name/version/hash shape. A pack manifest is the identity record the
	// consumer pins, so its defects are their own code and always name the
	// field and the offending value (PK-1, pack-ecosystem-redesign §3.1).
	EPackManifest Code = "E_PACK_MANIFEST"

	// EPackTrustFile reports a `.belay-policy` or `.belay-audit` anywhere in a
	// pack tree (PK-1, R2). A pack that carries a trust file is a hostile
	// artifact: it is trying to bring its own authority. The consumer's pin
	// resolves from the consumer's own config, and nothing in the pack tree is
	// trusted. A signature is provenance; the pin is authority.
	EPackTrustFile Code = "E_PACK_TRUSTFILE"

	// EPackUnsigned reports a pack manifest with no author signature (PK-1,
	// R2). The manifest's canonical `pack/v1` bytes are the signature input;
	// the verifier itself lands with PK-5 (install and consent). An unsigned
	// manifest is refused rather than silently admitted: a signature is
	// provenance, and the consumer's pin remains the authority.
	EPackUnsigned Code = "E_PACK_UNSIGNED"

	// EPackUnpinned reports a pack in the consumer's closure — the root or a
	// transitive dependency — for which the consumer's pin file has no line
	// (PK-2, R5). An absent pin is a refusal, not a warning: every node in the
	// closure is pinned whole, and the diagnostic names both the dependency
	// and the parent that required it. A parent pack cannot smuggle a
	// transitive dep past the consumer's pin file.
	EPackUnpinned Code = "E_PACK_UNPINNED"

	// EPackHashMismatch reports a pack whose recomputed content hash differs
	// from the consumer's pin (PK-2, R2/R5). The pin is authority: the
	// diagnostic names the pack and both hashes, so a changed byte (or a
	// changed file name or selected world) is visible before the pack is
	// admitted to the construct.
	EPackHashMismatch Code = "E_PACK_HASH_MISMATCH"

	// EPackDuplicate reports one pack name appearing at two different content
	// hashes anywhere in the closure (PK-2, R5): two pin lines that disagree,
	// two parents that require different versions, or a requirement that
	// disagrees with the consumer's pin. One name resolves to one content
	// hash; versions are labels, never resolution keys (R3).
	EPackDuplicate Code = "E_PACK_DUPLICATE"

	// EPackNotation reports a malformed `use pack` statement (PK-3): a missing
	// alias, a name that is not exactly two segments, or a duplicate alias.
	// A pack use is `use pack <owner/ident> as <alias>`; the diagnostic names
	// the offending form and the canonical spelling so the repair is one edit.
	// It is distinct from E_PARSE because the shape is recognizable: the
	// statement is a pack use that needs its notation corrected.
	EPackNotation Code = "E_PACK_NOTATION"

	// EPackModuleUse reports an ordinary `use <module>` binding that names a
	// module carried by an admitted pack (P8-S2-1). A pack is cited through
	// its alias — `use pack <owner/ident> as <alias>` then `<alias>.<item>` —
	// and never through the module import door. Admitting the module into
	// `f.Imports` would let a consumer reach pack items without the alias, so
	// the binding is refused instead of silently populated.
	EPackModuleUse Code = "E_PACK_MODULE_USE"

	// EPackLawScope reports a law carried by a pack that cites vocabulary the
	// merged construct union does not declare (PK-3). A law is a universally
	// quantified claim over verbs and declarations; a pack may cite the union
	// (consumer declarations and every admitted pack), but it may not invent
	// names the consumer never declared. Owned by the construct layer: it is a
	// fact about whether the merged program exists, not a checker judgment.
	EPackLawScope Code = "E_PACK_LAW_SCOPE"

	// EWorldDeclaredInPack reports a pack-admitted file declaring a `world`
	// (PK-3). Worlds are consumer-owned capability profiles: the consumer's
	// deployment choices stay outside the pack. A pack that ships a world is
	// refused rather than merged, strengthening D-P-4.
	EWorldDeclaredInPack Code = "E_WORLD_DECLARED_IN_PACK"

	// ESecretLeak reports a Secret value flowing outside a declared sink
	// (SE-1). A Secret is an opaque, restricted string: it may cross only the
	// sinks the world declares (credential parameters of Identity verify/bind,
	// trusted-foreign Secret<String> parameters). Rendering, logging, embedding
	// it in an error, or egressing it over an ordinary seam is refused at
	// construct time so the leak never reaches a build.
	ESecretLeak Code = "E_SECRET_LEAK"

	// ESecretMissing reports a world-declared secret with no provisioned value
	// (SE-1). The declaration is a claim about the deployment: at check time
	// every declared name must have a value the human provisioned, so a run
	// never discovers mid-flight that a credential was never set.
	ESecretMissing Code = "E_SECRET_MISSING"

	// ESecretUndeclared reports a secret name cited outside the world's
	// declared secret list (SE-1). Secrets are enumerated by the world decl;
	// an unlisted name is refused with a did-you-mean over the declared set
	// rather than silently provisioned.
	ESecretUndeclared Code = "E_SECRET_UNDECLARED"

	// EHeaderInjection reports an Hx header payload carrying CR/LF or another
	// control byte (htmx-door chain, increment 1). A control byte in a header
	// value can split or forge an HTTP header, so the closed Hx header channel
	// refuses it at check — the header-injection rule, mirroring the 201
	// Location validation's spirit (validLocation in cmd/belay/serve.go) but
	// enforced before the value ever reaches a build. The runtime mapping
	// re-validates as defense in depth (increment 2).
	EHeaderInjection Code = "E_HEADER_INJECTION"
)

// NoRepoHint is the shared refusal explanation for a trust-root lookup with no
// repository boundary (M40 batch 2). Both human-owned roots — `.belay-policy`
// and `.belay-audit` — refuse outright when the source has no repository root:
// walking to the filesystem root would search agent-writable territory for a
// grant, which is exactly the authority the resolver must not accept. The
// wording is stable because every governed door emits it.
const NoRepoHint = "no repository root — no human-owned grant boundary"

// Err is one structured diagnostic.
type Err struct {
	// ID is a stable short identifier for this diagnostic instance: the code
	// plus a per-code ordinal in emission order (`E_TAINT-1`, `E_TYPE-2`).
	// JSON encoding fills it when the caller did not assign one, so a log line
	// can group by kind and join to its diagnostic without parsing prose (M33).
	ID    string   `json:"id,omitempty"`
	Code  Code     `json:"code"`
	Line  int      `json:"line"`
	Col   int      `json:"col"`
	Msg   string   `json:"message"`
	Hints []string `json:"hints,omitempty"`

	// clientFault marks a diagnostic caused by caller-supplied input (a route
	// binder rejection) rather than an execution failure. It is deliberately
	// unexported: transport adapters use IsClientFault to answer 400 instead
	// of 500, while the diagnostic's stable code and JSON shape stay
	// unchanged for every existing consumer.
	clientFault bool
	// jsonBody marks a fault in the decoded JSON request body (T-1). The
	// transport answers 400 `BadRequest.json` for it, so a schema/shape failure
	// is distinguishable from a bad route parameter without parsing prose.
	jsonBody bool
}

// MarkClientFault records that this diagnostic is a client-input fault (an
// undeclared route parameter, an unparsable typed value, or a form-binding
// failure). A transport adapter maps it to a 4xx, never a 5xx.
func (e *Err) MarkClientFault() *Err {
	if e != nil {
		e.clientFault = true
	}
	return e
}

// IsClientFault reports whether the diagnostic is caller-input fault rather
// than an execution failure. It is false for a nil diagnostic.
func (e *Err) IsClientFault() bool {
	return e != nil && e.clientFault
}

// MarkJSONBodyFault records that a client fault came from the decoded JSON
// request body (T-1). It also marks the client fault, so a transport that only
// knows the coarse class still answers 4xx; the socket adapter uses the extra
// bit to answer the documented `BadRequest.json`.
func (e *Err) MarkJSONBodyFault() *Err {
	if e != nil {
		e.clientFault = true
		e.jsonBody = true
	}
	return e
}

// IsJSONBodyFault reports whether the fault belongs to the JSON body binder.
func (e *Err) IsJSONBodyFault() bool {
	return e != nil && e.jsonBody
}

// Error implements the error interface.
func (e *Err) Error() string {
	if e == nil {
		return "<nil>"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d:%d: %s: %s", e.Line, e.Col, e.Code, e.Msg)
	for _, h := range e.Hints {
		b.WriteString("\n  hint: ")
		b.WriteString(h)
	}
	return b.String()
}

// List is an ordered collection of diagnostics; it also implements error and
// marshals as a JSON array.
type List []*Err

// Error implements the error interface.
func (l List) Error() string {
	parts := make([]string, 0, len(l))
	for _, e := range l {
		parts = append(parts, e.Error())
	}
	return strings.Join(parts, "\n")
}

// AssignIDs gives every diagnostic a stable short ID: the code plus a per-code
// ordinal in emission (surface) order — `E_TAINT-1`, `E_TYPE-1`, `E_TAINT-2`.
// The ordinal counts per code, so logs group by kind; the ordering is
// deterministic for a given program and gate, so the same source produces the
// same IDs across runs. A nil entry is skipped.
func AssignIDs(l List) {
	next := make(map[Code]int, len(l))
	for _, e := range l {
		if e == nil {
			continue
		}
		next[e.Code]++
		e.ID = e.Code.String() + "-" + strconv.Itoa(next[e.Code])
	}
}

// String returns the code as a plain string.
func (c Code) String() string { return string(c) }

// MarshalJSON fills the diagnostic's ID (a standalone encode is one instance,
// so its ordinal is 1) and disables HTML escaping, matching List.MarshalJSON so
// a type such as `Report<Private>` appears literally.
func (e Err) MarshalJSON() ([]byte, error) {
	type plain Err
	if e.ID == "" {
		e.ID = e.Code.String() + "-1"
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(plain(e)); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// MarshalJSON is the default array encoding. It assigns per-code ordinals to
// every entry (so IDs are present even when the emitter did not call
// AssignIDs), disables HTML escaping so a type such as `Report<Private>`
// appears literally in the JSON, and keeps agent-facing diagnostics stable.
func (l List) MarshalJSON() ([]byte, error) {
	type plain []*Err
	with := make(plain, len(l))
	next := make(map[Code]int, len(l))
	for i, e := range l {
		if e == nil {
			continue
		}
		cp := *e
		next[e.Code]++
		cp.ID = e.Code.String() + "-" + strconv.Itoa(next[e.Code])
		with[i] = &cp
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(with); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Parse builds an E_PARSE diagnostic.
func Parse(line, col int, msg string, hints ...string) *Err {
	return newErr(EParse, line, col, msg, hints)
}

// UnmatchedWord builds an E_UNMATCHED_WORD diagnostic. It ranks the supplied
// symbol table with DidYouMean, appends each candidate as a hint, and states
// the two legal ways to make a new word legal.
func UnmatchedWord(line, col int, word string, symbols []string) *Err {
	hints := make([]string, 0, len(symbols)+2)
	for _, cand := range DidYouMean(word, symbols) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	hints = append(hints,
		"define a composite in VERBS.belay (free and ungated)",
		"or propose an atomic verb (gated on a proof method)",
	)
	return newErr(EUnmatchedWord, line, col, "unmatched contract word: "+word, hints)
}

// Collision builds an E_COLLISION diagnostic for a duplicate route-derived
// function name. routes optionally names the paths that collided.
func Collision(line, col int, name string, routes ...string) *Err {
	hints := []string{"give one route an explicit `as name` override"}
	if len(routes) > 0 {
		hints = append(hints, "colliding routes: "+strings.Join(routes, ", "))
	}
	return newErr(ECollision, line, col, "route name collision: "+name, hints)
}

// CollisionBetween builds an E_COLLISION diagnostic for a duplicate
// route-derived function name. line/col locate the later declaration and
// firstLine/firstCol locate the declaration it collides with, so an agent can
// jump to either site. routes optionally describes the colliding declarations.
func CollisionBetween(line, col int, name string, firstLine, firstCol int, routes ...string) *Err {
	hints := []string{
		"give one route an explicit `as name` override",
		fmt.Sprintf("first declared at %d:%d", firstLine, firstCol),
	}
	if len(routes) > 0 {
		hints = append(hints, "colliding routes: "+strings.Join(routes, ", "))
	}
	return newErr(ECollision, line, col, "route name collision: "+name, hints)
}

// UnmatchedSymbol builds an E_UNMATCHED_WORD diagnostic for a body symbol that
// does not resolve to a parameter, local, or capability. Unlike UnmatchedWord
// it offers body-shaped next moves: introduce a binding or a parameter.
func UnmatchedSymbol(line, col int, word string, candidates []string) *Err {
	hints := make([]string, 0, len(candidates)+2)
	for _, cand := range DidYouMean(word, candidates) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	hints = append(hints,
		"add it as a parameter, or bind it with `let` before use",
		"body symbols resolve to parameters and earlier `let` bindings only",
	)
	return newErr(EUnmatchedWord, line, col, "unknown symbol: "+word, hints)
}

// MethodForm builds an E_TYPE diagnostic for a bare call whose name is a
// built-in method (F3). Built-in methods carry a receiver — `s.len()`,
// `xs.count()` — so the bare spelling is not a free function: the free
// Functions table holds only `min`/`max`. Letting the bare form fall through
// to the external-call seam passed check and deferred the refusal to the
// gym's E_RUNTIME, so the two green doors of the same tool disagreed on one
// program. recvs lists the receiver types that carry the method, in table
// order, so the hint names the intended surface.
func MethodForm(line, col int, name string, recvs []string) *Err {
	return newErr(EType, line, col,
		"`"+name+"` is a built-in method, not a free function", []string{
			"`" + name + "` is a method — call it on the value: `v." + name + "()`" +
				" (receivers carrying `." + name + "`: " + joinComma(recvs) + ")",
			"the free built-in functions are `min` and `max`; every other built-in lives on its receiver",
		})
}

// EnumFieldAccess builds an E_TYPE diagnostic for a field read on an enum
// value (M25 precision). An enum has cases, not fields; a payload binds
// through dispatch, so the repair is a dispatch, not a different field name.
func EnumFieldAccess(line, col int, typ, field string, cases []string) *Err {
	hints := []string{
		"`" + typ + "` is an enum: dispatch it to bind its payload",
	}
	if len(cases) > 0 {
		hints = append(hints, "declared cases: "+joinComma(cases))
	}
	hints = append(hints,
		"a capability call returns a value: bind it with `let`, then dispatch",
		"enum payloads are values inside their case, not fields on the enum")
	return newErr(EType, line, col, "`"+typ+"` is an enum and has no field `"+field+"`", hints)
}

// TypeMismatch builds an E_TYPE diagnostic. got is the inferred type and want
// the expected type; wantLine/wantCol locate the declaration that supplied the
// expectation (a `let` annotation or the return type). Both positions are in
// the hints so an agent can compare the two sites directly.
func TypeMismatch(line, col int, got, want string, wantLine, wantCol int) *Err {
	hints := []string{
		fmt.Sprintf("got `%s` at %d:%d", got, line, col),
		fmt.Sprintf("want `%s` at %d:%d", want, wantLine, wantCol),
		fmt.Sprintf("change the expression to produce `%s`", want),
		fmt.Sprintf("or widen the declared type to include `%s`", got),
	}
	return newErr(EType, line, col, "type mismatch: got "+got+", want "+want, hints)
}

// UnexecutableCondition builds an E_TYPE diagnostic for a `when`/dispatch
// citation of a declared project composite verb. A composite has a proof
// meaning but no runtime definition, so a condition that cites one can only
// crash at run time (M26, Haiku #3/#4).
func UnexecutableCondition(line, col int, verb string) *Err {
	return newErr(EType, line, col,
		"condition verb `"+verb+"` has no runtime definition",
		[]string{
			"`" + verb + "` is a project composite (`verb ...`): the proof gate can use it, but the gym cannot execute it",
			"state the property as a `law`, or use a Base condition verb (is_positive, is_less_than, ...)",
			"or express the test as ordinary control flow",
		})
}

// BoundUnsatisfied builds an E_TYPE diagnostic for a generic call whose inferred
// concrete type does not satisfy one of the type parameter's bounds (M20). The
// message is the plain contract sentence: "`Foo` does not satisfy `Ordered`".
func BoundUnsatisfied(line, col int, typ, bound string) *Err {
	return newErr(EType, line, col,
		"`"+typ+"` does not satisfy `"+bound+"`", []string{
			"a generic call must supply a concrete type that satisfies every bound of its type parameter",
			"satisfaction is declared, never inferred: add `impl " + bound + " for " + typ + " { ... }`",
			"`Int` and `String` already satisfy `Ordered` in Base",
		})
}

// CannotInferTypeArg builds an E_TYPE diagnostic for a generic call whose type
// argument is not determined by any actual argument and carries a bound (M20).
func CannotInferTypeArg(line, col int, name, callee string) *Err {
	return newErr(EType, line, col,
		"cannot infer type argument `"+name+"` for `"+callee+"`", []string{
			"v1 generic calls are inferred from argument TYPES; there is no expected-type-directed generic inference yet",
			"use the parameter in a value parameter so the argument determines it",
		})
}

// Hole builds an E_HOLE diagnostic for a typed hole. expected is the type the
// surrounding context demands ("Unknown" when the context is open, such as a
// call argument), where names the position kind, and candidates are in-scope
// symbols whose types fit, pre-rendered as "name: Type".
func Hole(line, col int, expected, where string, candidates []string) *Err {
	msg := "typed hole: expected `" + expected + "`"
	if expected == "" || expected == "Unknown" {
		msg = "typed hole: expected type is open"
	}
	hints := make([]string, 0, len(candidates)+3)
	if where != "" {
		hints = append(hints, "hole is in "+where)
	}
	if len(candidates) > 0 {
		hints = append(hints, "in-scope candidates: "+strings.Join(candidates, ", "))
	} else if expected != "" && expected != "Unknown" {
		hints = append(hints, "no in-scope symbol has type `"+expected+"`")
	}
	hints = append(hints,
		"replace `...` with an expression of the expected type",
		"holes are never filled automatically",
	)
	return newErr(EHole, line, col, msg, hints)
}

// Counterexample builds an E_COUNTEREXAMPLE diagnostic. claim is the violated
// contract or law text; values are rendered "name = value" pairs from the
// solver model, in display order. The hints point at the violated claim and at
// the two legal repairs: change the body, or state a precondition that excludes
// the counterexample.
func Counterexample(line, col int, claim string, values []string) *Err {
	hints := []string{"violated claim: " + claim}
	if len(values) > 0 {
		hints = append(hints, "counterexample: "+strings.Join(values, ", "))
	} else {
		hints = append(hints, "counterexample: the solver found a satisfying input")
	}
	hints = append(hints,
		"did you mean to weaken `"+claim+"` with a precondition that excludes this input?",
		"or change the body so the claim holds for every input",
	)
	return newErr(ECounterexample, line, col, "claim violated: "+claim, hints)
}

// Unknown builds an E_UNKNOWN diagnostic. claim is the claim the proof gate
// could not decide and reason states why (an untranslatable construct, an
// opaque verb whose model is not a counterexample, or a solver timeout).
// Unknown is never rendered as proven; exit 3 keeps it distinct from a
// violation.
func Unknown(line, col int, claim, reason string) *Err {
	hints := []string{}
	if reason != "" {
		hints = append(hints, reason)
	}
	hints = append(hints,
		"the M3 fragment is conservative: untranslatable claims are never reported as proven",
		"reduce the claim to integer comparisons or keep it as a documented obligation",
	)
	return newErr(EUnknown, line, col, "cannot decide claim: "+claim, hints)
}

// UnknownOpaque builds an E_UNKNOWN for a claim whose undecidability comes from
// intentionally-opaque vocabulary: a cited verb that is a declared modelling
// seam with no definition the prover can read (M31, session 74). Unlike Unknown,
// the hint never suggests rewriting the claim — opacity is the design, not a
// defect to repair.
func UnknownOpaque(line, col int, claim, reason string) *Err {
	hints := []string{}
	if reason != "" {
		hints = append(hints, reason)
	}
	hints = append(hints,
		"this claim is opaque by design; `belay proof` will not decide it",
		"the cited verb is a modelling seam, not a defect: an uninterpreted predicate is the honest encoding",
	)
	return newErr(EUnknown, line, col, "cannot decide claim: "+claim, hints)
}

// Fuel builds an E_FUEL diagnostic for an exhausted interpreter step budget.
// limit is the configured maximum; the hint names the flag that raises it.
func Fuel(line, col, limit int) *Err {
	return newErr(EFuel, line, col,
		"evaluation step budget exhausted after "+itoa(limit)+" steps", []string{
			"raise --fuel (currently " + itoa(limit) + " steps)",
			"or remove unbounded recursion: bodies have no loops, so recursion is the only way to run forever",
		})
}

// Runtime builds an E_RUNTIME diagnostic for a dynamic gym failure at line:col.
// msg names the failure and hints carry the next moves.
func Runtime(line, col int, msg string, hints ...string) *Err {
	return newErr(ERuntime, line, col, msg, hints)
}

// LoopEscape builds an E_LOOP_ESCAPE diagnostic for an early exit inside a loop
// body (IT-1). The loop shape has no `break`/`continue`/`return`/`goto`: it
// visits every element exactly once, in order, so an escape would break the
// bound's meaning. The hints name the two legitimate ways to stop early.
func LoopEscape(line, col int, keyword string) *Err {
	return newErr(ELoopEscape, line, col,
		"`"+keyword+"` is not part of the loop shape; every element is visited exactly once", []string{
			"remove the early exit: a loop is effect-only and always runs to its bound",
			"filter the collection first: `[x for x in xs where cond]`",
			"or use a recursive fn when the shape genuinely needs to stop early",
		})
}

// IterNotCollection builds an E_ITER_NOT_COLLECTION diagnostic for a `for`
// loop whose source is not a finite, typed collection (IT-1). A counted loop
// has its own header, so the hint points there.
func IterNotCollection(line, col int, got string) *Err {
	hints := []string{
		"a collection loop iterates a `List<T>`, a `Map<K, V>`, or a scoped rowset",
	}
	if got != "" {
		hints = append(hints, "the source has type `"+got+"`")
	}
	hints = append(hints,
		"iterate a collection, whose length is the bound",
		"or use the counted form `for i in 0..n at_most(N)` for a numeric loop")
	return newErr(EIterNotCollection, line, col,
		"`for x in e` iterates a collection, but `e` is not one", hints)
}

// LoopUnbounded builds an E_LOOP_UNBOUNDED diagnostic for a counted loop with
// no `at_most(N)` (IT-2). The bound is the loop's fuel: without it the loop's
// maximum cost is ambient, which is exactly the omission the loop shapes exist
// to remove. The hints follow A1: name the exact next move (add the bound), and
// the two bounded alternatives (a collection loop, or recursion with
// `decreases`).
func LoopUnbounded(line, col int) *Err {
	return newErr(ELoopUnbounded, line, col,
		"a counted loop must declare `at_most(N)`; the bound is the loop's fuel", []string{
			"add the bound: `for i in 0..n at_most(100) { ... }`",
			"or iterate a collection, whose length is the bound: `for x in xs { ... }`",
			"or use recursion with `requires decreases(xs)` when the shape genuinely needs it",
		})
}

// BoundExceeded builds the runtime fail-closed diagnostic for a counted loop
// whose actual trip count exceeds its declared `at_most(N)` (IT-2). The bound is
// a safety bound, not a truncation point: the run stops with
// `LoopError.bound_exceeded` (E_RUNTIME, exit 4) instead of silently doing less
// work than the program named. actual is the clamped trip count (never
// negative); declared is the `at_most` argument.
func BoundExceeded(line, col int, actual, declared int64) *Err {
	return newErr(ERuntime, line, col,
		"LoopError.bound_exceeded: loop would run "+itoa64(actual)+
			" trips, exceeding at_most("+itoa64(declared)+")", []string{
			"the declared bound is a safety bound; exceeding it fails closed, it never truncates",
			"raise `at_most(N)` to cover the real trip count",
			"or make the range a collection loop, whose length is the bound",
		})
}

// LoopFuelReserve builds the pre-entry E_FUEL diagnostic for a counted loop
// (IT-2). The interpreter reserves the declared N ticks before the first body
// step, so a loop that cannot afford its declared bound fails before it starts
// (never halfway, with a partial effect). need is N; remaining is the fuel left
// at loop entry; limit is the configured budget.
func LoopFuelReserve(line, col int, need, remaining, limit int64) *Err {
	return newErr(EFuel, line, col,
		"counted loop reserves "+itoa64(need)+" ticks but only "+itoa64(remaining)+
			" remain in the fuel budget", []string{
			"raise --fuel (currently " + itoa64(limit) + " steps) so the declared bound can be met",
			"or lower the loop's `at_most(N)` bound to its true trip count",
			"the reservation fails the loop before any body step runs, never halfway",
		})
}

// itoa64 renders an int64 without importing strconv into the diagnostic
// constructors' call sites.
func itoa64(n int64) string { return fmt.Sprintf("%d", n) }

// Deadlock builds an E_DEADLOCK diagnostic for a run whose every task is
// blocked. msg names the innermost blocked operation; hints list the next
// moves. A deadlock is a run-level failure, never a task crash value: the
// scheduler has no runnable task and no future event can unblock one.
func Deadlock(line, col int, msg string, hints ...string) *Err {
	return newErr(EDeadlock, line, col, msg, hints)
}

// Confined builds an E_FS_CONFINE diagnostic for a real-fs write or delete
// whose path resolves outside every declared root (M28b). Read-side lookups
// report a confined miss as a value instead; see EFSConfine.
func Confined(line, col int, method, path string, roots []string, hints ...string) *Err {
	h := []string{
		"real-fs I/O is confined to the world's declared fs_root directories",
		"a path is resolved inside a root: relative paths use the primary root, and an absolute path is used as-is only when it is already inside a root",
		"`..` traversal and symlinks that leave a root are denied",
	}
	if len(roots) > 0 {
		h = append(h, "declared roots: "+strings.Join(roots, ", "))
	}
	h = append(h, hints...)
	return newErr(EFSConfine, line, col,
		"fs."+method+" is confined: "+strconv.Quote(path)+" is outside the declared fs roots", h)
}

// DBConfined builds an E_FS_CONFINE diagnostic for a configured database path
// that resolves outside every declared fs_root (RUN-3). The data foreign is
// trusted, but its file is confined to a declared root: path resolution happens
// in the interpreter before the child is spawned.
func DBConfined(line, col int, path string, roots []string, hints ...string) *Err {
	h := []string{
		"the data foreign's file must live beneath a declared fs_root",
		"relative paths resolve against the primary root; an absolute path is used as-is only when it is already inside a root",
		"`..` traversal and symlinks that leave a root are denied",
	}
	if len(roots) > 0 {
		h = append(h, "declared roots: "+strings.Join(roots, ", "))
	}
	h = append(h, hints...)
	return newErr(EFSConfine, line, col,
		"db path is confined: "+strconv.Quote(path)+" is outside the declared fs roots", h)
}

// ConfinedBy builds an E_FS_CONFINE diagnostic for a real-fs operation denied
// by the M32 OS confinement layer rather than by lexical path mapping: a FIFO,
// socket, device node, cross-device file, or multiply-linked file that cannot be
// proven to live inside a declared root. reason is the program-facing clause
// ("a FIFO cannot be confined", ...).
func ConfinedBy(line, col int, method, path, reason string, roots []string) *Err {
	h := []string{
		"real-fs I/O is structurally confined to the world's declared fs_root directories (openat2 + RESOLVE_IN_ROOT)",
		"after open, fstat rejects nodes that cannot be confined: FIFOs, sockets, devices, and multiply-linked files (hard link escapes)",
		"these nodes can block indefinitely outside fuel or share an inode with a name outside the root; fail closed rather than open them",
	}
	if len(roots) > 0 {
		h = append(h, "declared roots: "+strings.Join(roots, ", "))
	}
	return newErr(EFSConfine, line, col,
		"fs."+method+" is confined: "+reason+": "+strconv.Quote(path), h)
}

// Dispatch builds an E_DISPATCH diagnostic for a dispatch whose partition law
// is missing/invalid or whose case set does not cover the partition.
func Dispatch(line, col int, msg string, hints ...string) *Err {
	return newErr(EDispatch, line, col, msg, hints)
}

// RunloopUnmatched builds an E_RUNLOOP_UNMATCHED diagnostic for an inbox
// variant with no arm. declared carries the enum's variant names so the repair
// is a copy away.
func RunloopUnmatched(line, col int, inbox, variant string, declared []string) *Err {
	return newErr(ERunloopUnmatched, line, col,
		"runloop inbox `"+inbox+"` has no arm for variant `"+variant+"`", []string{
			"the dispatch is total: exactly one arm per inbox variant",
			"add `when " + inbox + "." + variant + "(...) -> <handler>(...)`",
			"declared variants: " + strings.Join(declared, ", "),
		})
}

// RunloopDup builds an E_RUNLOOP_DUP diagnostic for two arms naming one inbox
// variant.
func RunloopDup(line, col int, inbox, variant string) *Err {
	return newErr(ERunloopDup, line, col,
		"runloop inbox `"+inbox+"` has more than one arm for variant `"+variant+"`", []string{
			"one handler per event: delete all but one arm",
			"the derived dispatch table maps each variant to exactly one handler",
		})
}

// RunloopWildcard builds an E_RUNLOOP_WILDCARD diagnostic for an `else`/`_`
// arm. A wildcard hides a newly added event, so it is refused.
func RunloopWildcard(line, col int, inbox, arm string) *Err {
	return newErr(ERunloopWildcard, line, col,
		"runloop arm `"+arm+"` is a wildcard over inbox `"+inbox+"`", []string{
			"name every inbox variant; a wildcard hides a new event",
			"the arm set must equal the enum's variant set",
		})
}

// RunloopHandler builds an E_RUNLOOP_HANDLER diagnostic for an arm's handler:
// missing, not a declared fn, arity/type-mismatched, or a capability request
// outside the loop's `with` clause. what names the handler or arm; msg states
// the specific defect.
func RunloopHandler(line, col int, what, msg string, hints ...string) *Err {
	hs := []string{
		"a handler is an ordinary named fn: `(state: S, payload...) -> Result<S, E>`",
		"an identity-bearing handler puts an optional `p: Principal<...>` first",
		"capability parameters must be covered by the loop's `with` clause",
	}
	hs = append(hs, hints...)
	return newErr(ERunloopHandler, line, col,
		"invalid runloop handler `"+what+"`: "+msg, hs)
}

// RunloopCapabilityUndeclared builds an EG-1 refusal: a handler (or init)
// references authority that no `with` grant names. The `with` clause is
// optional for a pure loop, but a reference makes the grant required; the
// diagnostic names the loop, the arm/handler, and the capability so the repair
// is a copy away.
func RunloopCapabilityUndeclared(line, col int, loop, arm, handler, capability string) *Err {
	what := "runloop `" + loop + "`"
	if arm != "" {
		what += " arm `" + arm + "`"
	}
	if handler != "" {
		what += " -> `" + handler + "`"
	}
	return newErr(ERunloopCapabilityUndeclared, line, col,
		what+" references capability `"+capability+"` but declares no such grant", []string{
			"add a matching grant to the runloop header: `with <name>: " + capability + "`",
			"a grant is required exactly when a handler or init references it; a pure loop declares no `with`",
			"authority is named where used and absent where unused (least-authority)",
		})
}

// RunloopStateType builds an E_RUNLOOP_STATE_TYPE diagnostic for a state type
// that is not a declared record/enum, or a transition/init result that is not
// the declared state.
func RunloopStateType(line, col int, state, msg string) *Err {
	return newErr(ERunloopStateType, line, col,
		"invalid runloop state `"+state+"`: "+msg, []string{
			"the state is one declared record or enum over durable values",
			"every handler returns `Result<S, E>`; `init` returns `S`",
			"`ok(s')` is the transition; `err` leaves the state unchanged",
		})
}

// RunloopStateAuthority builds an E_RUNLOOP_STATE_AUTHORITY diagnostic for
// authority stored in the state type. path names the path into the type (e.g.
// `OrderBook.owner`), not just the offending head.
func RunloopStateAuthority(line, col int, state, path string) *Err {
	return newErr(ERunloopStateAuthority, line, col,
		"runloop state `"+state+"` stores authority at `"+path+"`", []string{
			"state is durable data: records, enums, Int, String, Bool, List, Map",
			"authority (Principal, capabilities, regions, foreign handles) is per event, never stored",
			"mint identity from the event and thread it through the handler call",
		})
}

// RunloopInvariant builds an E_RUNLOOP_INVARIANT diagnostic for a transition
// whose new state fails the loop's declared invariant. arm names the arm that
// produced the state (its handler fn), event the inbox variant that arrived.
// The run stops: the fold never continues past a state the loop promised to
// preserve.
func RunloopInvariant(line, col int, loop, arm, event string) *Err {
	return newErr(ERunloopInvariant, line, col,
		"runloop `"+loop+"` invariant violated after arm `"+arm+"` handled event `"+event+"`", []string{
			"the invariant is evaluated on the state after every `ok` transition",
			"the run stops here: the fold never continues from a state the loop promised it preserves",
			"fix the handler's reconstruction, or strengthen the arm's guard so that state cannot be built",
			"the checker's per-arm preservation row names the same obligation at check time",
		})
}

// RunloopInbox builds an E_RUNLOOP_INBOX diagnostic for a non-enum inbox or a
// non-positive capacity literal.
func RunloopInbox(line, col int, msg string, hints ...string) *Err {
	return newErr(ERunloopInbox, line, col, "invalid runloop inbox: "+msg, hints)
}

// RunloopUnpinned builds the E_RUNLOOP_UNPINNED refusal. The hints carry the
// two next moves: add the clause, then generate the record with the tool. The
// record is never hand-written, so the generator is named explicitly.
func RunloopUnpinned(line, col int, loop string) *Err {
	return newErr(ERunloopUnpinned, line, col,
		"runloop `"+loop+"` declares no `pin` record", []string{
			"add `pin \"<file>\"` to the runloop header, next to the source",
			"the record is generated by `belay pin --update --events <trace>`",
			"a runloop without a committed replay record is refused at check, like an unbounded loop",
		})
}

// PinMalformed builds an E_PIN_MALFORMED diagnostic for a pin record that is
// missing, unreadable, or fails the committed format. msg names the specific
// defect; the caller supplies hints so a missing file and a malformed one stay
// distinguishable (missing: generate it with `belay pin --update`; malformed:
// the record is corrupt or hand-edited).
func PinMalformed(line, col int, loop, path, msg string, hints ...string) *Err {
	hs := []string{
		"a pin record is line-oriented: one event line per event, then a final state digest",
		"the record is generated, never hand-written: `belay pin --update`",
	}
	hs = append(hs, hints...)
	return newErr(EPinMalformed, line, col,
		"runloop `"+loop+"` pin record `"+path+"` is malformed: "+msg, hs)
}

// PinMissing builds the E_PIN_MALFORMED diagnostic for a declared pin whose
// sidecar does not exist. It shares the format code (the door is refusing the
// pin) but the message says missing, not malformed, and the hint names the
// generator: a checkin that forgot the record is repaired differently from a
// corrupt one.
func PinMissing(line, col int, loop, path string) *Err {
	return newErr(EPinMalformed, line, col,
		"runloop `"+loop+"` pin record `"+path+"` does not exist", []string{
			"generate it with `belay pin --update --events <trace>` beside the source",
			"a pin is a committed sidecar: check it in with the source",
			"the record is generated, never hand-written",
		})
}

// PinArmUncovered builds an E_PIN_ARM_UNCOVERED diagnostic naming every arm the
// record never exercises. The repair is a trace that dispatches each arm at
// least once, then regeneration; silently accepting a one-event record would
// let an agent claim pinnedness with a trivial trace.
func PinArmUncovered(line, col int, loop, path string, arms []string) *Err {
	return newErr(EPinArmUncovered, line, col,
		"runloop `"+loop+"` pin record `"+path+"` does not cover every dispatch arm", []string{
			"uncovered arms: " + strings.Join(arms, ", "),
			"the record must exercise every declared arm at least once",
			"add events for the uncovered arms, then run `belay pin --update`",
		})
}

// ReplayDivergence builds an E_REPLAY_DIVERGENCE diagnostic for the first event
// whose replayed trace or state digest differs from the committed record.
// index is zero-based, variant names the event/arm at that index, and want/got
// carry the exact delta (a digest pair, a trace-field pair, or the missing/extra
// event). The hints make review cheap and keep regeneration a deliberate act.
func ReplayDivergence(line, col int, loop, path string, index int, variant, want, got string) *Err {
	return newErr(EReplayDivergence, line, col,
		"runloop `"+loop+"` replay diverges from pin record `"+path+"` at event "+strconv.Itoa(index)+" (`"+variant+"`)", []string{
			"first differing event: index " + strconv.Itoa(index) + ", arm `" + variant + "`",
			"record: " + want,
			"replay: " + got,
			"review the handler edit; a divergent pin is regenerated deliberately with `belay pin --update`, never by `run`",
		})
}

// PinEnsures builds an E_PIN_ENSURES diagnostic for a replay whose final state
// violates the law named by `ensures`. reason names the false claim (or why the
// law is outside the concrete evaluator), and state is the final rendered state
// so the delta is visible without re-running.
func PinEnsures(line, col int, loop, law, reason, state string) *Err {
	hs := []string{
		"the ensures law is evaluated concretely over the final replayed state",
		"final state: " + state,
	}
	if reason != "" {
		hs = append(hs, reason)
	}
	hs = append(hs,
		"edit the handler or the law deliberately; `belay pin --update` can fail with this diagnostic",
		"the ensures is what constrains a legitimate regeneration")
	return newErr(EPinEnsures, line, col,
		"runloop `"+loop+"` ensures `"+law+"` failed over the final replayed state", hs)
}

// RunloopDrain builds an E_RUNLOOP_DRAIN diagnostic for a missing or
// non-positive drain bound.
func RunloopDrain(line, col int, msg string, hints ...string) *Err {
	return newErr(ERunloopDrain, line, col, "invalid runloop drain: "+msg, hints)
}

// RunloopRuntime builds an E_RUNLOOP_RUNTIME diagnostic for a runtime door
// (`run`, `build`, `serve`) that meets a runloop declaration before the
// interpreter runtime lands (IT5-2). The program may be fully check-green: the
// refusal is about execution semantics, not a defect in the declaration, so
// the hints name `check` as the door that does evaluate the runloop rows and
// the batch that lifts the refusal.
func RunloopRuntime(line, col int, name string) *Err {
	return newErr(ERunloopRuntime, line, col,
		"runloop `"+name+"`: the interpreter runtime for runloops is not landed yet (IT5-2)", []string{
			"`belay check` is the only green door today: it validates every runloop row (IT5-1c)",
			"`run`, `build`, and `serve` refuse a runloop rather than execute a declaration with no runtime",
			"the runtime batch (IT5-2) lifts this refusal; use `belay check` until then",
		})
}

// DrainExceeded builds the E_DRAIN_EXCEEDED diagnostic for a runloop whose
// bounded shutdown drain admitted more events than `at_most(bound)` allows.
func DrainExceeded(line, col int, name string, drained, bound int) *Err {
	return newErr(EDrainExceeded, line, col,
		"runloop `"+name+"`: the bounded drain exceeded `at_most("+strconv.Itoa(bound)+")` ("+strconv.Itoa(drained)+" drained)", []string{
			"the drain bound is the declared `drain at_most(D)` ceiling on events admitted after Shutdown",
			"every admitted event is handled deterministically; the bound is never a silent drop",
			"raise the loop's `drain at_most(...)` bound if the arrival rate is genuinely higher",
		})
}

// ClaimViolated builds an E_CLAIM diagnostic for a construction whose field
// invariant the checker can prove false. typ is the struct type, field the
// field name, and claim the invariant's canonical text. The construction can
// never produce a value of the declared type, so it is rejected statically.
func ClaimViolated(line, col int, typ, field, claim string) *Err {
	return newErr(EClaim, line, col,
		"field claim violated: `"+typ+"."+field+"` requires `"+claim+"`", []string{
			"the current context proves the claim is false at this construction",
			"branch assumptions (`when`), inlined `let` terms, and proven field invariants are the context",
			"change the field value, or move the construction under a branch that establishes the claim",
		})
}

// IntervalBounds builds the check-time refusal for `interval(lo, hi)` when the
// lower endpoint is greater than the upper: v1 intervals are never empty by
// construction. A programming error (lo > hi) is distinct from a computed
// empty interval, which cannot arise until solving ops exist.
func IntervalBounds(line, col int, lo, hi string) *Err {
	return newErr(EClaim, line, col,
		"interval lower bound "+lo+" exceeds upper bound "+hi, []string{
			"an interval is `interval(lo, hi)` with lo <= hi; v1 intervals are never empty by construction",
			"a computed empty interval (no solution) needs solving ops, which v1 does not have",
			"swap the endpoints, or compute the bound with `wide_div(a, b)`",
		})
}

// IntervalZeroDivisor builds the refusal for dividing by an interval that
// straddles zero: v1 has no honest enclosure shape for it (the empty-interval
// proof waits for computation/solving ops).
func IntervalZeroDivisor(line, col int) *Err {
	return newErr(EType, line, col,
		"interval division by a divisor containing zero is refused", []string{
			"a divisor interval [lo, hi] with lo <= 0 <= hi has no v1 enclosure",
			"narrow the divisor so it does not straddle zero, or divide pointwise with Decimal",
			"zero-crossing division and the empty-interval proof are named follow-ups",
		})
}

// Construction builds an E_TYPE diagnostic for a malformed memberwise
// construction: a missing field, an unknown field, a duplicate field, or a
// positional argument where named fields are required.
func Construction(line, col int, typ, msg string, hints ...string) *Err {
	hs := append([]string{}, hints...)
	hs = append(hs, "memberwise construction names every field: `"+typ+"(field: value, ...)`")
	hs = append(hs, "the struct declaration is the authority for field names and types")
	return newErr(EType, line, col, "invalid construction of `"+typ+"`: "+msg, hs)
}

// Build builds an E_BUILD diagnostic for a C-backend failure. It is a program
// error (exit 2) for unsupported constructs and for a failing compiler
// invocation; the compiler's stderr, when present, is attached as a hint.
func Build(line, col int, msg string, hints ...string) *Err {
	return newErr(EBuild, line, col, msg, hints)
}

// ResultSignature builds an E_RESULT diagnostic for a malformed Result return
// signature (M16). name is the function or route, msg the specific defect.
func ResultSignature(line, col int, name, msg string, hints ...string) *Err {
	return newErr(EResult, line, col, "invalid Result signature on `"+name+"`: "+msg, hints)
}

// ReservedType builds an E_COLLISION diagnostic for a user declaration that
// reuses a Base type name (M16). Base names (Result, LookupError) ship with
// the language and may not be redefined.
func ReservedType(line, col int, name, kind string) *Err {
	return newErr(ECollision, line, col,
		"`"+name+"` is a reserved Base type name", []string{
			"Base types (`Result`, `LookupError`) are available to every program without a declaration",
			"rename the " + kind + " `" + name + "`",
			"declare a distinct error enum, e.g. `enum AuthError { ... }`",
		})
}

// Foreign builds an E_FOREIGN diagnostic for a foreign call attempted in the
// gym. name is the foreign's declared name as written.
func Foreign(line, col int, name string) *Err {
	return newErr(EForeign, line, col, "foreign `"+name+"` is not available in the gym", []string{
		"map the foreign to a binary with `--foreign " + name + "=path`",
		"foreigns run out of process under the harness; without a mapping the gym has nothing to run",
		"remove the foreign call, or provide its binary",
	})
}

// ForeignNoBinary builds an E_FOREIGN diagnostic for a foreign call whose
// declaration has no binary mapping. The run never called it, so it never
// needed one; the call site is where the gap becomes real.
func ForeignNoBinary(line, col int, name string) *Err {
	return newErr(EForeign, line, col,
		"no binary provided for foreign `"+name+"`", []string{
			"pass `--foreign " + name + "=path` to `belay run`",
			"the binary speaks one line-delimited JSON request on stdio per invocation",
			"a foreign that is declared but never called needs no binary",
		})
}

// PolicyUnauthorized builds an E_POLICY diagnostic for a governed flag used
// without a matching `grant <flag>` line in the human-owned `.belay-policy`
// (M39, S2). flag is the exact governed spelling (`--fs-real`); grant is the
// policy line to add (`--fs-real`, or `argon_max_mib`). root is the directory
// of the canonical policy when one was resolved; sibling is a refused
// agent-writable policy beside the source when one was present. noRepo says the
// source has no repository boundary at all, so no human-owned policy could be
// resolved (M40 batch 2). governed is the caller's closed governed-flag
// inventory (check.GovernedFlags); the hint derives its enumeration from that
// slice, so a new governed flag cannot leave the hint stale. The errors package
// cannot import check (check imports errors), so the inventory is passed in.
//
// The repair belongs to the human: the hints never suggest self-authorization.
func PolicyUnauthorized(line, col int, flag, root, sibling string, noRepo bool, governed []string) *Err {
	line_ := "grant " + flag
	if !strings.HasPrefix(flag, "--") {
		line_ = flag + " <N>"
	}
	hints := []string{
		"the grant is not pre-authorized; ask the human to add it to .belay-policy",
		"add `" + line_ + "` to the project's .belay-policy (human-owned, above the source)",
		"this capability was requested; ask the human to allow it — see obligations.json",
		"a flag only selects among the grants a human pre-authorized; it never creates authority",
		"governed flags: " + joinComma(governed) + ", and argon_max_mib <N>",
	}
	if noRepo {
		hints = append(hints, NoRepoHint)
	}
	if root != "" {
		hints = append(hints, "resolved policy: "+root+"/.belay-policy")
	}
	if sibling != "" {
		hints = append(hints, "a `.belay-policy` beside the source ("+sibling+") is in agent-writable territory and was refused")
	}
	return newErr(EPolicy, line, col,
		"`"+flag+"` is not pre-authorized by `.belay-policy`", hints)
}

// VerdictDrift builds an E_VERDICT_DRIFT diagnostic (M43/S2). The kernel spec
// at path changed after its content hash was recorded beside it. The old proof
// was reviewed against the recorded bytes, so the new bytes are unreviewed:
// the gate refuses and names both hashes. The repair is human re-review, which
// re-records the hash; nothing here is agent-authorizable.
func VerdictDrift(line, col int, path, recorded, current string) *Err {
	return newErr(EVerdictDrift, line, col,
		"kernel spec "+path+" changed since it was last recorded",
		[]string{
			"recorded sha256: " + recorded,
			"current sha256:  " + current,
			"the kernel spec is a trust input; its content changed since the proof was reviewed",
			"re-review the proof against the new spec; a re-review re-records the hash",
		})
}

// GrantMalformed builds an E_POLICY diagnostic for an unusable BELAY_GRANTS
// payload (M42 b3). A malformed grant is absent; fail closed.
func GrantMalformed(msg string) *Err {
	return newErr(EPolicy, 1, 1, "BELAY_GRANTS: "+msg, []string{
		"the environment grant is a JSON array of {capability, scope, expires_at, source, grant_id, mac}",
		"a signed token carries the authcore grant/v1 MAC; a plain token is accepted only in the declared local tier",
		"expires_at is unix seconds and must be in the future; a grant must say until",
		"a grant that cannot be validated grants nothing",
	})
}

// GrantUnsigned builds an E_DEPLOYMENT diagnostic for an unauthenticated
// BELAY_GRANTS token in a tier that requires attestation (TR-4/TR-5). This is
// the grant-side half of the TR-3 downgrade rule: a plain environment token is
// authority by assertion, so ci/shared refuse it rather than silently
// downgrading to the local trusted-consumer behavior. The token is absent.
// The code is E_DEPLOYMENT (attestation required, no verified claim), not
// E_POLICY: E_POLICY remains for policy-file and token-shape matters.
func GrantUnsigned(tier, capability, scope string) *Err {
	who := capability
	if scope != "" {
		who += " (" + scope + ")"
	}
	return Deployment(1, 1, tier, "signed grant/v1 claim",
		"BELAY_GRANTS token is unsigned; the declared "+tier+" tier requires a signed grant/v1 MAC: "+who,
		"an unkeyed grant is accepted only in the declared local tier (the TR-3 downgrade rule, symmetric for grants)",
		"sign a GrantClaim{capability, scope, expires_at, source, grant_id} with the deployment key and carry its mac",
		"in ci/shared the key must come from a supervisor fd or read-only secret mount, never the environment")
}

// GrantForged builds an E_POLICY diagnostic for a signed BELAY_GRANTS token
// whose MAC does not verify (TR-4). The token is absent and the checker never
// falls back to the unauthenticated fields: the agent can request authority but
// cannot forge it. reason is the verifier's failure (a mismatch, a malformed
// encoding, or a missing key); it never contains key material.
func GrantForged(capability, scope, source, reason string) *Err {
	who := capability
	if scope != "" {
		who += " (" + scope + ")"
	}
	if source != "" {
		who += " from " + source
	}
	return newErr(EPolicy, 1, 1,
		"BELAY_GRANTS token MAC does not verify: "+who,
		[]string{
			"a signed grant is absent when its grant/v1 MAC does not verify (forged, truncated, or signed by a different key)",
			"the checker never falls back to the unauthenticated fields",
			"ask the issuer to re-sign the canonical claim with the deployment grant key",
			"reason: " + reason,
		})
}

// GrantExpired builds an E_POLICY diagnostic for a BELAY_GRANTS token whose
// TTL has elapsed (M42 b3). The grant is absent; TTL is the only revocation in
// v1, so the message names the expiry and the provenance.
func GrantExpired(capability, scope string, expiresAt int64, source string) *Err {
	who := capability
	if scope != "" {
		who += " (" + scope + ")"
	}
	if source != "" {
		who += " from " + source
	}
	return newErr(EPolicy, 1, 1,
		"BELAY_GRANTS token expired: "+who+" expired at "+strconv.FormatInt(expiresAt, 10), []string{
			"the expired token grants nothing; ask for a fresh per-run grant",
			"standing grants live in the human-owned .belay-policy (the don't-ask-again tier)",
			"TTL is the only revocation in v1: an expired token cannot be revived",
		})
}

// Deployment builds an E_DEPLOYMENT diagnostic for a declared tier that
// requires attestation but whose deployment cannot supply the element that
// would make the claim true (TR-5). It is the specific, honest refusal for
// "attestation required but no key/claim": distinct from E_POLICY (a
// policy-file/grant defect) and E_KEY (a configured key source that failed).
// The hints are A1 next moves and always name the tier, the missing element,
// and the two legitimate repairs: provision the key, or declare local.
func Deployment(line, col int, tier, element, msg string, hints ...string) *Err {
	tier = strings.TrimSpace(tier)
	if tier == "" {
		tier = "attested"
	}
	element = strings.TrimSpace(element)
	if element == "" {
		element = "attestation claim"
	}
	hs := []string{
		"declared tier: " + tier + " — ci/shared tiers require a verified claim",
		"missing: " + element,
		"next move: provision the key by supervisor fd (fd 3 / --key-fd) or a read-only secret mount, never the environment",
		"or declare `deployment: local` in the world if this is a single-user trusted-consumer deployment",
	}
	hs = append(hs, hints...)
	return newErr(EDeployment, line, col, msg, hs)
}

// DeploymentUnknown builds an E_DEPLOYMENT diagnostic for an unknown declared
// tier (TR-5). The world is the operator-owned deployment profile, so a tier
// typo is a declaration defect, not a silent default to local.
func DeploymentUnknown(line, col int, value string) *Err {
	return newErr(EDeployment, line, col,
		"unknown deployment tier "+strconv.Quote(value)+" in the world declaration",
		[]string{
			"declared tiers are local, ci, shared",
			"local = document-and-confine (keyless trusted consumer)",
			"ci/shared = verified claims (a key from the provenance ladder)",
			"a tier typo is refused rather than defaulted to local",
		})
}

// Key builds an E_KEY diagnostic for a missing, weak, or refused signing-key
// source (TR-2). The message is supplied by the loader and never contains key
// material. The hints state the fail-closed rule and the provenance ladder in
// A1 form: each is a next move, not prose. source, when non-empty, names the
// refused rung (supervisor fd, secret mount, keyring, env).
func Key(line, col int, source, msg string, hints ...string) *Err {
	hs := append([]string{
		"a signing key must be at least 32 bytes; a shorter key is a misconfiguration, not a choice",
		"prefer a supervisor fd (fd 3, or the fd named by --key-fd) or a read-only secret mount",
		"BELAY_KEY is a local-tier transport only; ci/shared tiers must not use it",
		"never place the key in a path the agent can write (the repository or workspace is refused)",
	}, hints...)
	if source != "" {
		hs = append(hs, "refused key source: "+source)
	}
	return newErr(EKey, line, col, msg, hs)
}

// Canon builds an E_CANON diagnostic for a claim encoding the canonical encoder
// would not produce (TR-2). The repair is always to re-encode through
// GrantClaim.Canonical / ScopeClaim.Canonical, never to hand-build the payload.
func Canon(line, col int, msg string, hints ...string) *Err {
	hs := append([]string{
		"use the canonical encoder (GrantClaim/ScopeClaim Canonical); do not hand-build the TLV",
		"fixed field order, length-prefixed values; a line break or NUL is not a claim value",
		"the domain label is grant/v1 or scope/v3 and is part of the MAC input",
	}, hints...)
	return newErr(ECanon, line, col, msg, hs)
}

// PackManifest builds an E_PACK_MANIFEST diagnostic (PK-1). field names the
// malformed manifest field and value is the offending spelling, so a repair is
// possible without re-reading the whole manifest. msg states the shape the
// field must have. Hints state the canonical manifest order and, when present,
// the exact value the parser refused.
func PackManifest(line, col int, field, value, msg string, hints ...string) *Err {
	hs := []string{
		"a pack/v1 manifest is `pack/v1` then name, version, content_hash, world, contents, requires",
	}
	if field != "" {
		hs = append(hs, "field: `"+field+"`")
	}
	if value != "" {
		hs = append(hs, "offending value: "+strconv.Quote(value))
	}
	hs = append(hs, hints...)
	if field != "" {
		msg = "pack/v1 manifest field `" + field + "`: " + msg
	}
	return newErr(EPackManifest, line, col, msg, hs)
}

// PackNameMismatch builds an E_PACK_MANIFEST diagnostic for a located pack
// tree whose manifest `name` differs from the name the consumer requested
// (P8-S1-1). requested is the `use pack` name, the requirement name, or the
// store key; actual is the manifest's own `name`; location names the tree that
// was read (a directory, or a display path). The same manifest/name family is
// used because the defect IS the manifest's name field: the tree at that
// location does not hold the pack that was asked for. Naming both values makes
// the repair one edit, and the refusal happens before a pin can be moved.
func PackNameMismatch(line, col int, requested, actual, location string) *Err {
	hints := []string{
		"a pack's store directory, `use pack` name, requirement, and manifest `name` are the same two-segment path",
		"the located tree must hold the pack that was requested; a manifest cannot rename it",
	}
	if location != "" {
		hints = append(hints, "located at: "+location)
	}
	return PackManifest(line, col, "name", actual,
		"the tree at this location names `"+actual+"`, but `"+requested+"` was requested",
		hints...)
}

// PackRootSymlink builds an E_PACK_MANIFEST diagnostic for a pack root that is
// itself a symlink (P8-S1-2). A pack is an exact-bytes file set, not a set of
// links: filepath.WalkDir does not descend a symlinked root, so admitting one
// would silently hash an empty file set. The `path` field keeps the refusal in
// the existing manifest/trust-path family rather than inventing a new code.
func PackRootSymlink(line, col int, root string) *Err {
	return PackManifest(line, col, "path", root,
		"the pack root is a symlink; a pack is a file set, not a set of links",
		"open the real pack directory and install/read that path",
		"a symlinked root would admit an empty file set, so it is refused rather than hashed")
}

// PackSourceNameCollision builds an E_COLLISION diagnostic for a pack source
// whose admission display name (`<owner/ident>/<file>`) equals a consumer
// source's name (P8-S1-3). display is the shared name; pack is the pack ref
// (`name@version`), packFile is the pack-relative file, and consumerFile is the
// consumer source that already owns the name. The construct would otherwise
// report a module collision naming the same file twice; this refusal names both
// provenances instead.
func PackSourceNameCollision(line, col int, display, pack, packFile, consumerFile string) *Err {
	return newErr(ECollision, line, col,
		"source name collision: `"+display+"`", []string{
			"pack source: " + pack + " (file " + packFile + ")",
			"consumer source: " + consumerFile,
			"a pack source's display name is `<owner/ident>/<file>`; a consumer file with that name would shadow it",
			"rename the consumer file, or install the pack under a different owner/ident",
		})
}

// PackTrustFile builds an E_PACK_TRUSTFILE diagnostic for a `.belay-policy` or
// `.belay-audit` found anywhere in a pack tree (PK-1, R2). path is the
// offending file relative to the pack root; name/version identify the pack for
// D-P-6 (`pack@version`). The refusal is structural: a pack may not carry its
// own authority, and the consumer's pin never resolves from the pack tree.
func PackTrustFile(line, col int, path, name, version string) *Err {
	hints := []string{
		"a pack that carries `.belay-policy` or `.belay-audit` is a hostile artifact: a trust file in the pack tree is an attempt to bring its own authority",
		"the consumer's pin resolves from the consumer's own config, never from the pack tree",
		"nothing inside a pack tree is trusted; remove the trust file from the pack",
		"a signature is provenance; the pin is authority",
	}
	if name != "" {
		who := name
		if version != "" {
			who += " " + version
		}
		hints = append(hints, "pack: "+who)
	}
	return newErr(EPackTrustFile, line, col,
		"pack tree contains the trust file "+strconv.Quote(path), hints)
}

// PackUnsigned builds an E_PACK_UNSIGNED diagnostic for a pack manifest with
// no author signature (PK-1, R2). name/version identify the pack for D-P-6;
// detail, when non-empty, names the seam or the missing element. Signature
// verification itself is PK-5; PK-1 defines the canonical bytes the signature
// covers and refuses an unsigned manifest honestly.
func PackUnsigned(line, col int, name, version, detail string) *Err {
	who := name
	if version != "" {
		who += " " + version
	}
	if who == "" {
		who = "the pack"
	}
	hints := []string{
		"an author signs the canonical pack/v1 bytes; a signature is provenance, not authority",
		"the consumer's pin remains the authority; it resolves from the consumer's own config",
		"signature verification lands with PK-5 (install and consent)",
	}
	if detail != "" {
		hints = append(hints, detail)
	}
	return newErr(EPackUnsigned, line, col, "manifest for "+who+" is not signed", hints)
}

// packRef renders a pack's D-P-6 reference: `name@version`, or just the name
// when no version label is available. The label is for humans; the hash is the
// identity (R3).
func packRef(name, version string) string {
	if version == "" {
		return name
	}
	return name + "@" + version
}

// PackUnpinned builds an E_PACK_UNPINNED diagnostic (PK-2, R5). name/version
// identify the dependency with no pin; parent names the pack that required it,
// or "the project" for a direct consumer requirement. An absent pin is a
// refusal, not a warning: the consumer's pin file lists every transitive hash,
// and a parent pack cannot smuggle a dependency past it.
func PackUnpinned(line, col int, name, version, parent string) *Err {
	who := packRef(name, version)
	if parent == "" {
		parent = "the project"
	}
	hints := []string{
		"add `pack " + name + " <sha256>` to `.belay-audit` in the project root (human-owned, above the source)",
		"the pin is the consumer's explicit content-hash choice: every node in the closure is pinned whole",
		"an absent pin is a refusal, not a warning; a parent pack cannot smuggle a transitive dep",
		"required by: " + parent,
	}
	return newErr(EPackUnpinned, line, col,
		"pack "+who+" has no consumer pin (required by "+parent+")", hints)
}

// PackHashMismatch builds an E_PACK_HASH_MISMATCH diagnostic (PK-2, R2/R5).
// expected is the consumer's pinned hash; got is the hash recomputed over the
// pack's admitted bytes and selected world. The diagnostic names both so a
// changed byte, file name, or world is visible before admission.
func PackHashMismatch(line, col int, name, version, expected, got string) *Err {
	return newErr(EPackHashMismatch, line, col,
		"pack "+packRef(name, version)+" content hash mismatch", []string{
			"pinned:   " + expected,
			"computed: " + got,
			"the pin is authority: a signature is provenance, the consumer's hash is the trust root",
			"re-vendor the exact pinned bytes, or update the pin if the new bytes are the truth",
			"the content hash covers the sorted `(file name, exact bytes)` set plus the selected world",
		})
}

// PackDuplicate builds an E_PACK_DUPLICATE diagnostic (PK-2, R5): one pack name
// appears at two different content hashes anywhere in the closure. first and
// second are the two hashes; hints, when present, name the parents or pin lines
// that disagreed. Versions are labels, so a differing version is not a second
// resolution key — it is exactly the duplicate this refusal rejects.
func PackDuplicate(line, col int, name, first, second string, hints ...string) *Err {
	hs := []string{
		"first hash:  " + first,
		"second hash: " + second,
		"one name resolves to one content hash across the whole closure (R5)",
		"choose one version, pin it once, and update the parent requirement",
	}
	hs = append(hs, hints...)
	return newErr(EPackDuplicate, line, col,
		"pack `"+name+"` appears at two content hashes in the closure", hs)
}

// PackPinMalformed builds an E_PACK_MANIFEST diagnostic for a malformed `pack`
// line in the consumer's `.belay-audit` (PK-2). The pin file is the consumer's
// config, not a pack manifest, but the pack layer owns the line's grammar, so
// its parse refusal stays in the pack family rather than inventing a code. The
// offending line and the canonical spelling are both named.
func PackPinMalformed(line int, value, msg string) *Err {
	hints := []string{
		"a pack pin line is `pack <owner/ident> sha256:<64 lowercase hex>`",
		"the name is exactly two segments (`acme/auth`); the hash is the pack's content hash",
		"pins live in the consumer's `.belay-audit`, never inside a pack tree",
	}
	if value != "" {
		hints = append(hints, "offending line: "+strconv.Quote(value))
	}
	return newErr(EPackManifest, line, 1, "malformed pack pin: "+msg, hints)
}

// PackNotation builds an E_PACK_NOTATION diagnostic for a malformed `use pack`
// statement (PK-3). offending is the authored form (for example
// `use pack acme/auth` or `use pack acme/auth as auth`); the message and hints
// name the canonical spelling `use pack <owner/ident> as <alias>`. An alias is
// mandatory: a pack is a namespace whose items are cited through it, and the
// pack's two-segment name is never a qualifier.
func PackNotation(line, col int, offending string) *Err {
	hints := []string{
		"a pack use is `use pack <owner/ident> as <alias>`",
		"the pack name is exactly two segments: `owner/ident`, e.g. `acme/auth`",
		"the alias is the qualifier: cite exposed items as `<alias>.<item>`",
		"an alias is mandatory; the owner/ident path is never itself a qualifier",
	}
	if offending != "" {
		hints = append(hints, "offending form: "+strconv.Quote(offending))
	}
	return newErr(EPackNotation, line, col, "malformed pack use: "+offending, hints)
}

// packUseName returns the two-segment pack name from a `name@version` ref.
// Version-less refs pass through unchanged, so the repair spelling stays exact.
func packUseName(ref string) string {
	if i := strings.Index(ref, "@"); i > 0 {
		return ref[:i]
	}
	return ref
}

// PackModuleImported builds an E_PACK_MODULE_USE diagnostic for an ordinary
// `use <module>` binding whose module is carried by an admitted pack (P8-S2-1).
// A pack module is not an ordinary import: the alias is the only door. The
// message and hints name the module, the pack ref `name@version`, and the
// canonical repair `use pack <owner/ident> as <alias>`.
func PackModuleImported(line, col int, module, pack string) *Err {
	name := packUseName(pack)
	repair := "use pack " + name + " as " + module
	return newErr(EPackModuleUse, line, col,
		"module `"+module+"` is carried by pack "+pack+"; ordinary `use` cannot import it", []string{
			"pack module: " + pack + " (module " + module + ")",
			"the alias is the only door: write `" + repair + "`, then cite `" + module + ".<item>`",
			"a pack's modules never enter the shared module import table",
			"`use " + module + "` names a module import, not a pack citation",
		})
}

// PackModuleQualified builds an E_PACK_MODULE_USE diagnostic for a qualifier
// that resolves to a pack-carried module without being a `use pack ... as`
// alias in this file (P8-S2-1). qualified is the citation as written (for
// example `util.balance_of`); module is the pack module behind it; pack is the
// `name@version` provenance. The refusal never resolves the target: the alias
// door is the only way to cite a pack item.
func PackModuleQualified(line, col int, qualified, module, pack string) *Err {
	name := packUseName(pack)
	repair := "use pack " + name + " as " + module
	return newErr(EPackModuleUse, line, col,
		"`"+qualified+"` names module `"+module+"`, carried by pack "+pack+"; cite it through the pack alias", []string{
			"pack module: " + pack + " (module " + module + ")",
			"the alias is the only door: write `" + repair + "`, then cite `" + module + ".<item>`",
			"a qualifier that names a pack module is refused, even when the module is in the shared dictionary",
			"consumer modules and genuine pack aliases are unaffected",
		})
}

// UnknownPackItem builds an E_UNMATCHED_WORD diagnostic for `<alias>.<item>`
// where the alias names an admitted pack but no module in that pack declares
// the item (PK-3). The diagnostic names the alias, the pack's two-segment name,
// and the candidates the pack exposes, so the citation repair is one edit. A
// pack's two-segment name is never the qualifier: the alias is the only door.
func UnknownPackItem(line, col int, alias, pack, item string, candidates []string) *Err {
	hints := make([]string, 0, len(candidates)+3)
	for _, cand := range DidYouMean(item, candidates) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	if len(candidates) > 0 {
		hints = append(hints, "items exposed by pack `"+pack+"`: "+strings.Join(candidates, ", "))
	}
	hints = append(hints,
		"cite a pack item as `<alias>.<item>`; `"+alias+"` is this pack's alias",
		"a pack's items are reachable only through the alias, never by the owner/ident path")
	return newErr(EUnmatchedWord, line, col,
		"unknown name `"+item+"` in pack `"+pack+"` (alias `"+alias+"`)", hints)
}

// PackPrivate builds an E_PRIVATE diagnostic for a qualified reference to a
// pack item the pack's own module does not expose (PK-3). qualified is the
// reference as written (`auth.mint`); pack is the D-P-6 provenance ref
// `name@version`. The repair is still an expose-list append inside the pack,
// which is why the diagnostic carries the pack provenance: the consumer cannot
// change it, only the pack author can.
func PackPrivate(line, col int, qualified, module, item, pack string) *Err {
	e := Private(line, col, qualified, module, item)
	if pack != "" {
		e.Hints = append([]string{
			"pack item: " + pack + " (module " + module + ")",
			"exposure is the pack author's decision: the pack's `module " + module + " exposing (...)` governs it",
		}, e.Hints...)
	}
	return e
}

// PackUnqualified builds an E_PRIVATE diagnostic for a bare reference to an
// item a pack declares (PK-3). Unqualified references to pack items do not
// resolve: the alias is the only door. alias is the pack's qualifier, so the
// repair names the exact citation `<alias>.<name>`. pack is `name@version`.
func PackUnqualified(line, col int, name, module, pack, alias string) *Err {
	cite := name
	if alias != "" {
		cite = alias + "." + name
	}
	hints := []string{
		"pack item: " + pack + " (module " + module + ")",
		"cite it as `" + cite + "`: a pack's alias is the only door to its items",
		"unqualified pack items do not resolve, even when the name is otherwise in the shared dictionary",
		"add `use pack <owner/ident> as " + alias + "` if the alias is not yet in scope",
	}
	if alias == "" {
		hints[1] = "cite it as `<alias>." + name + "` through the pack's `use pack ... as <alias>` statement"
	}
	return newErr(EPrivate, line, col,
		"`"+name+"` is declared in pack "+pack+" (module `"+module+"`)", hints)
}

// PackCollision builds an E_COLLISION diagnostic naming BOTH provenances when
// one side of a top-level name collision is pack-carried (PK-3). There is one
// dictionary: a consumer declaration and a pack declaration share the same
// top-level namespace, so the diagnostic names the consumer file and the pack
// ref `name@version` (with its module), not just two file paths.
func PackCollision(line, col int, name, kind, file, firstFile string, firstLine, firstCol int, pack, module, firstPack, firstModule string) *Err {
	later := file
	if pack != "" {
		later = pack + " (module " + module + ", " + file + ")"
	} else {
		later = "consumer file " + file
	}
	first := firstFile
	if firstPack != "" {
		first = firstPack + " (module " + firstModule + ", " + firstFile + ")"
	} else {
		first = "consumer file " + firstFile
	}
	return newErr(ECollision, line, col,
		"name collision: "+kind+" `"+name+"`", []string{
			"one side: " + later,
			fmt.Sprintf("other side: %s, first declared as %s `%s` at %s:%d:%d", first, kind, name, firstFile, firstLine, firstCol),
			"one dictionary: consumer and pack declarations share one top-level namespace",
			"rename one declaration, or give a route an explicit `as name` override",
		})
}

// PackAliasCollision builds an E_COLLISION diagnostic for a `use pack ... as`
// alias that shadows an explicitly declared consumer module (PK-3). The alias
// lives in the same qualifier namespace as an imported module, so it names the
// pack and the consumer module's site. A pin hash, when known, is included as
// the pack's content identity (versions are labels; the hash is the identity).
func PackAliasCollision(line, col int, alias, pack, pin, file, moduleFile string, moduleLine, moduleCol int) *Err {
	prov := pack
	if pin != "" {
		prov = pack + " (pin " + pin + ")"
	}
	return newErr(ECollision, line, col,
		"name collision: use pack alias `"+alias+"`", []string{
			"pack: " + prov,
			fmt.Sprintf("the consumer module named `%s` is declared at %s:%d:%d", alias, moduleFile, moduleLine, moduleCol),
			"a pack alias is how the pack's items are cited (`" + alias + ".item`), so it shares the qualifier namespace with imported modules",
			"rename the alias, or rename the consumer module",
		})
}

// PackLawScope builds an E_PACK_LAW_SCOPE diagnostic for a law carried by a
// pack whose claim cites a bare callee absent from the merged construct union
// (PK-3). law and callee name the claim's subject and the unresolvable verb;
// pack is `name@version`. A law may quantify over the merged union (consumer
// declarations and every admitted pack) but it may not invent vocabulary.
func PackLawScope(line, col int, law, callee, pack string) *Err {
	hints := []string{
		"pack law: " + law + " (" + pack + ")",
		"a pack law may cite verbs and declarations in the merged union; it may not invent vocabulary",
		"declare `" + callee + "` in the consumer or in an admitted pack, or remove the claim",
		"a member call is not a claim a pack law may make: laws quantify over verbs and declarations, not receiver methods",
	}
	return newErr(EPackLawScope, line, col,
		"pack law `"+law+"` cites `"+callee+"`, which the merged program does not declare", hints)
}

// PackLawTypeScope builds an E_PACK_LAW_SCOPE diagnostic for a quantifier in a
// law carried by a pack whose type names nothing in the merged construct union
// (PK-3). law names the claim, typ is the unapplied head, pack is
// `name@version`. The rule is two-tier, like signature resolution: an
// UNAPPLIED unknown head is refused, because `Ghost` quantifies over nothing
// the program can honour; an APPLIED head stays opaque, so an illustrative
// scheme such as `Route<StudentData>` remains valid.
func PackLawTypeScope(line, col int, law, typ, pack string) *Err {
	return newErr(EPackLawScope, line, col,
		"pack law `"+law+"` quantifies over `"+typ+"`, which the merged program does not declare", []string{
			"pack law: " + law + " (" + pack + ")",
			"declare type `" + typ + "` in the consumer or in an admitted pack, or quantify over a declared type",
			"an unapplied head must name a declared type; an applied head is an opaque type scheme",
			"builtin heads (`Int`, `String`, `Bool`, `List`, `Map`) are always in scope",
		})
}

// PackLawMemberCall builds an E_PACK_LAW_SCOPE diagnostic for a pack law whose
// claim is a dotted member call (`receiver.method(...)`) (PK-3). A law is a
// universally quantified claim over verbs and declarations in the merged
// union; a receiver method is not part of that vocabulary, so the claim is
// refused instead of silently skipped. law and callee name the claim and the
// dotted callee as written; pack is `name@version`.
func PackLawMemberCall(line, col int, law, callee, pack string) *Err {
	return newErr(EPackLawScope, line, col,
		"pack law `"+law+"` cites `"+callee+"`, a member call the law scope cannot resolve", []string{
			"pack law: " + law + " (" + pack + ")",
			"a pack law quantifies over verbs and declarations; a receiver method is not in that vocabulary",
			"state the claim over a declared verb, or remove the member call",
			"the receiver's interface contracts are where method behavior is promised",
		})
}

// PackLawCounterexample builds an E_COUNTEREXAMPLE diagnostic for a law a pack
// ships that the CONSUMER's checker refutes (D-P-6). Installation proves
// nothing beyond the hash: a pack is admitted because its bytes match the pin,
// not because its laws hold. The consumer's own prover discharges the claim, so
// a false pack law is a counterexample in the consumer's context, and the
// diagnostic names both the law and the pack ref `name@version` that carried
// it. law names the declaration; claim is the rendered claim the prover
// refuted.
func PackLawCounterexample(line, col int, law, claim, pack string) *Err {
	hints := []string{
		"pack law: " + law + " (" + pack + ")",
		"the z3-free prover refuted this claim over every admitted input",
		"installation proves nothing beyond the hash: the consumer's checker discharges the pack's claims",
		"weaken the law with a premise that excludes this input, or fix the pack and re-pin it",
	}
	return newErr(ECounterexample, line, col,
		"pack law `"+law+"` from "+pack+" violated: "+claim, hints)
}

// WorldDeclaredInPack builds an E_WORLD_DECLARED_IN_PACK diagnostic for a
// `world` declaration inside a pack-admitted file (PK-3). Worlds are
// consumer-owned capability profiles (D-P-4): a pack describes behavior, the
// consumer chooses the deployment. pack is `name@version`.
func WorldDeclaredInPack(line, col int, world, pack string) *Err {
	return newErr(EWorldDeclaredInPack, line, col,
		"pack "+pack+" declares world `"+world+"`", []string{
			"worlds are consumer-owned capability profiles: the consumer chooses the deployment",
			"a pack may declare capabilities and behaviors, never a world",
			"remove the `world` declaration from the pack, and let the consumer declare it",
		})
}

// ForeignUnaudited builds an E_FOREIGN diagnostic for a `foreign trusted`
// declaration with no entry in the human-owned audited-foreigns file. Trust is
// a privilege an agent cannot grant itself: it must be listed in `.belay-audit`
// (project root) by a human reviewer. hint, when non-empty, is the resolver's
// refusal explanation (a refused sibling grant, or a source with no repository
// boundary at all) and is appended verbatim (M40 batch 2).
func ForeignUnaudited(line, col int, name, hint string) *Err {
	hints := []string{
		"add `trusted " + name + " hash <sha256>` to `.belay-audit` in the project root (human-owned, above the source)",
		"the hash pins the audited declaration: re-audit and update it when the declaration changes",
		"or declare the foreign without `trusted`; its result is Tainted by default",
		"a deliberate escape for a trusted-but-unaudited seam is --allow-unaudited-trusted",
	}
	if hint != "" {
		hints = append(hints, hint)
	}
	return newErr(EForeign, line, col,
		"foreign `"+name+"` is trusted but has no audit grant", hints)
}

// ForeignHashMismatch builds an E_FOREIGN diagnostic for an audit grant whose
// pinned content hash no longer matches the foreign declaration. Auditing
// binary A must not trust binary B (M26 hash-pinning). want is the current
// declaration's canonical hash; got is the pinned grant hash.
func ForeignHashMismatch(line, col int, name, want, got string) *Err {
	return newErr(EForeign, line, col,
		"audit grant for `"+name+"` does not match the foreign declaration", []string{
			"declaration:  " + want,
			"pinned hash:  " + got,
			"a grant binds the audited declaration, not just its name",
			"re-audit the declaration and update `trusted " + name + " hash <sha256>` in `.belay-audit`",
			"or use --allow-unaudited-trusted to accept it with eyes open",
		})
}

// ForeignBinaryMismatch builds an E_FOREIGN diagnostic for a grant that pins
// the executable's SHA-256 (`binary_sha256`) and a resolved binary whose hash
// differs (M37). The declaration hash proves the text a human reviewed; this
// pin proves the executable that will actually run. A mismatch is refused
// before exec.
func ForeignBinaryMismatch(line, col int, name, path, want, got string) *Err {
	why := "the executable does not match the pinned binary"
	if got == "" {
		why = "the executable could not be read to compute its hash"
	}
	return newErr(EForeign, line, col,
		"binary for trusted foreign `"+name+"` does not match its audit pin", []string{
			"resolved:  " + path,
			"pinned:    " + want,
			"computed:  " + got,
			why,
			"rebuild the audited source, re-audit it, and update `binary_sha256` in `.belay-audit`",
			"a declaration hash proves the text; `binary_sha256` proves the code that runs",
		})
}

// ForeignAmbiguous builds an E_FOREIGN diagnostic for a grant file that grants
// the same foreign name on more than one line (M30). The last line must not win:
// a hidden appended grant is exactly the override the human-owned file must not
// permit, so the name grants nothing until the human leaves one line.
func ForeignAmbiguous(line, col int, name, path string) *Err {
	return newErr(EForeign, line, col,
		"audit grant for `"+name+"` is declared more than once", []string{
			"the human line must be unique: remove the duplicate from " + path,
			"a later line never silently overrides an earlier one (rule 10)",
			"a duplicated name grants nothing until exactly one line remains",
		})
}

// ForeignFailure builds an E_FOREIGN diagnostic for a harness-level failure:
// a protocol violation, a non-zero exit, a timeout kill, or an argument that
// cannot cross the seam. msg names the failure; hints carry the next moves.
func ForeignFailure(line, col int, name, msg string, hints ...string) *Err {
	return newErr(EForeign, line, col, "foreign `"+name+"` failed: "+msg, hints)
}

// NoMain builds an E_NO_MAIN diagnostic. fns lists the functions that were
// available, so an agent can see why the entry point was ambiguous.
func NoMain(line, col int, fns []string) *Err {
	hints := []string{
		"name the entry point `main`",
		"or leave exactly one `fn` in the file",
	}
	if len(fns) > 0 {
		hints = append(hints, "functions in this file: "+joinComma(fns))
	}
	return newErr(ENoMain, line, col, "no entry point: no `fn main` and not exactly one function", hints)
}

// NoMainRoute builds an E_NO_MAIN diagnostic for a program that declares routes
// but no `fn main`. Routes are addressable only through `--route`, so the
// refusal teaches the invocation instead of pretending the file is empty.
func NoMainRoute(line, col int, routes []string) *Err {
	hints := []string{
		"this program declares routes, not `fn main`",
		"run a declared route with `belay run --route 'METHOD /path'`",
	}
	if len(routes) > 0 {
		hints = append(hints, "declared routes: "+joinComma(routes))
	}
	return newErr(ENoMain, line, col,
		"no entry point: routes are addressable with `--route`, and no `fn main` was declared", hints)
}

// NameCollision builds an E_COLLISION diagnostic for a duplicate top-level
// name in a multi-file project. kind names the declaration form ("fn",
// "route", "foreign", "verb", or "scope"). The later declaration is at
// line/col in file; the first declaration is at firstLine/firstCol in
// firstFile. Both positions are hints so an agent can jump to either.
func NameCollision(line, col int, name, kind, firstKind, file, firstFile string, firstLine, firstCol int) *Err {
	hints := []string{
		fmt.Sprintf("first declared as %s `%s` at %s:%d:%d", firstKind, name, firstFile, firstLine, firstCol),
		"rename one declaration, or give a route an explicit `as name` override",
	}
	if file != "" && file != firstFile {
		hints = append(hints, "the declarations are in different files; a project shares one top-level namespace")
	}
	return newErr(ECollision, line, col, "name collision: "+kind+" `"+name+"`", hints)
}

// NoCapability builds an E_NO_CAP diagnostic for a call whose callee requires a
// capability argument the caller did not provide compatibly. provided is the
// actual argument type, or "" when no argument was supplied; an unknown actual
// type is rendered as "Unknown". candidates are the caller's in-scope
// capability names, ranked by DidYouMean.
func NoCapability(line, col int, callee, required, provided string, candidates []string) *Err {
	var got string
	switch provided {
	case "":
		got = "nothing"
	case "Unknown":
		got = "an unknown value"
	default:
		got = "`" + provided + "`"
	}
	hints := make([]string, 0, len(candidates)+3)
	for _, cand := range DidYouMean(required, candidates) {
		hints = append(hints, "did you mean capability `"+cand+"`?")
	}
	if len(candidates) > 0 {
		hints = append(hints, "capabilities in scope: "+strings.Join(candidates, ", "))
	}
	hints = append(hints,
		"pass a compatible capability argument at the call site",
		"capability compatibility is declared: a required interface is satisfied when the provided authority's interface set includes it")
	return newErr(ENoCap, line, col,
		"callee `"+callee+"` requires capability `"+required+"`, caller provides "+got, hints)
}

// TaintedFlow builds an E_TAINT diagnostic for a Tainted value reaching a
// position that does not accept taint. got is the tainted type, want the
// expected type, and sourceLine/sourceCol locate where the taint entered the
// body (a Tainted parameter's declaration, a `let` binding, or a foreign call).
// The sink is line/col, so the hints form an explicit flow path from source to
// sink. The repair is the design's explicit conversion, never an implicit one:
// there is no in-language sanitize verb, so the conversion is a trusted
// foreign whose declared return type is the validated shape.
func TaintedFlow(line, col int, got, want string, sourceLine, sourceCol int) *Err {
	hints := []string{
		fmt.Sprintf("tainted source at %d:%d (type `%s`)", sourceLine, sourceCol, got),
		fmt.Sprintf("sink expects `%s` at %d:%d", want, line, col),
		"no in-language sanitize verb exists: the taint boundary is a trusted foreign whose declared return type is the validated shape",
		"declare `foreign trusted ext.sanitize (raw: Tainted<String>) -> Validated<T>`; the declared return type is what makes the result trusted",
		"grant it in `.belay-audit` at the project root (`trusted ext.sanitize hash <sha256>`), wire it with `--foreign ext.sanitize=<binary>` at both check and run",
		"the foreign binary sanitizes out-of-process over line-delimited JSON on stdin/stdout; `cmd/foreign-demo` is the shipped fixture",
		"the bare `Validated(t)` constructor is refused at run (flagged, not usable): the trusted foreign's declared return type is the only door",
		"taint is static and costs nothing at runtime; the conversion is declared, never inferred",
	}
	return newErr(ETaint, line, col,
		"tainted value flows into validated position: got `"+got+"`, want `"+want+"`", hints)
}

// RouteParamTaint builds an E_TAINT diagnostic for a request-bound route
// parameter declared as a clean `String`. HTTP input is hostile by definition:
// it must enter as `Tainted<String>`, or a route body can launder it into a
// trusted position. Typed parameters (`Int`, `Bool`) parse from the request and
// need no taint mark.
func RouteParamTaint(line, col int, route, param string) *Err {
	hints := []string{
		"request data is hostile by definition: declare it `Tainted<String>`",
		"`" + param + ": Tainted<String>` keeps the taint until a trusted foreign sanitizes it: its declared return type is the trust boundary (no in-language validate verb exists; the bare `Validated(t)` constructor is refused at run)",
		"typed request parameters (`Int`, `Bool`) parse from the request and need no taint mark",
	}
	return newErr(ETaint, line, col,
		"route `"+route+"` parameter `"+param+"` is a clean `String`", hints)
}

// BodyFieldTaint builds an E_TAINT diagnostic for a clean `String` leaf in a
// nominal `body` schema (T-1). The taint rule is total for request shapes: a
// JSON string is hostile by definition, so the field must be declared
// `Tainted<String>`. This is D-ROUTE's parameter rule extended to the nested
// field, with the same repair.
func BodyFieldTaint(line, col int, body, field string) *Err {
	hints := []string{
		"JSON request strings are hostile by definition: declare the field `Tainted<String>`",
		"`" + field + ": Tainted<String>` keeps the taint until a trusted foreign sanitizes it: its declared return type is the trust boundary (no in-language validate verb exists; the bare `Validated(t)` constructor is refused at run)",
		"typed fields (`Int`, `Bool`) parse from the request and need no taint mark",
	}
	return newErr(ETaint, line, col,
		"body `"+body+"` field `"+field+"` is a clean `String`", hints)
}

// BodyFieldType builds an E_TYPE diagnostic for a body field whose type is not
// JSON-representable (a capability, a Principal, an applied type other than
// `Tainted<String>` or `List<...>`, or a non-body nested record). reason states
// the specific shape violation so the repair is obvious.
func BodyFieldType(line, col int, body, field, typ, reason string) *Err {
	hints := []string{
		"a body field is `Tainted<String>`, `Int`, `Bool`, `List<...>` of those, or a named body schema",
		"nest through a nominal `body` declaration, never an anonymous object",
		reason,
	}
	return newErr(EType, line, col,
		"body `"+body+"` field `"+field+"` has type `"+typ+"`, which is not JSON-representable: "+reason, hints)
}

// GetSafety builds an E_GET_SAFETY diagnostic for a GET route that declares an
// authority parameter whose interface closure is not read-authority (M18a:
// structural, deny by default). writes names the interfaces that make the
// parameter write-class, or the unresolved head when the authority is not
// declared.
func GetSafety(line, col int, route, param, typ string, writes []string) *Err {
	hints := []string{
		"GET routes may only take read-authority capabilities: every interface in the parameter's closure must be declared `read`",
		"declare the capability with a read-only interface set, e.g. `capability DbReadCapability: DbRead`",
		"or use a non-GET method for a route that performs a write",
	}
	if len(writes) > 0 {
		hints = append([]string{"write-class interfaces reachable from `" + typ + "`: " + strings.Join(writes, ", ")}, hints...)
	}
	return newErr(EGetSafety, line, col,
		"GET route `"+route+"` takes write-class capability `"+param+": "+typ+"`", hints)
}

// UnknownInterface builds an E_INTERFACE diagnostic for a named interface that
// is not declared. context says where the name was used ("extends", "capability
// set", "impl"). known lists the declared interface names for did-you-mean.
func UnknownInterface(line, col int, name, context string, known []string) *Err {
	hints := make([]string, 0, len(known)+2)
	for _, cand := range DidYouMean(name, known) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	if len(known) > 0 {
		hints = append(hints, "declared interfaces: "+strings.Join(known, ", "))
	}
	hints = append(hints,
		"declare it as `interface "+name+" { fn ... }`",
		"or use a Base interface (DbRead, DbWrite, FsRead, FsWrite, Net, Clock, Random, Print, Audit)")
	return newErr(EInterface, line, col,
		"unknown interface `"+name+"` in "+context, hints)
}

// UnknownTypeName builds an E_UNKNOWN_TYPE diagnostic for a type name used in
// a signature. It ranks the known type names with DidYouMean, so a misspelling
// names the intended type, and states the two legal repairs.
func UnknownTypeName(line, col int, name string, known []string) *Err {
	hints := make([]string, 0, len(known)+2)
	for _, cand := range DidYouMean(name, known) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	hints = append(hints,
		"declare it first: `type "+name+" { ... }` or `enum "+name+" { ... }`",
		"or use a Base type (`Int`, `String`, `Bool`, `Atom`, `Unit`, `List`, `Map`, `Result`, `LookupError`, `Row`, `FsNode`, `AuditEntry`)",
	)
	return newErr(EUnknownType, line, col, "unknown type: "+name, hints)
}

// NamedArg builds an E_NAMED_ARG diagnostic for a named argument whose label
// is not a declared parameter of the cited verb. It ranks the declared names
// with DidYouMean and states the two legal repairs.
func NamedArg(line, col int, name, callee string, params []string) *Err {
	hints := make([]string, 0, len(params)+2)
	for _, cand := range DidYouMean(name, params) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	if len(params) > 0 {
		hints = append(hints, "`"+callee+"` declares: "+joinComma(params))
	}
	hints = append(hints,
		"named arguments must match a declared parameter name",
		"or drop the label: contract arguments are positional by default",
	)
	return newErr(ENamedArg, line, col, "named argument `"+name+"` is not a parameter of `"+callee+"`", hints)
}

// NamedArgAmbiguous builds an E_NAMED_ARG diagnostic for a named argument whose
// cited method is declared by several interfaces with different parameter names
// (M26). Before M26 the lookup declined silently, so an unrelated interface
// disabled named-argument checking project-wide (S11).
func NamedArgAmbiguous(line, col int, callee string) *Err {
	hints := []string{
		"several interfaces declare `" + callee + "` with different parameter names",
		"named arguments cannot be resolved against an ambiguous method set",
		"drop the labels (contract arguments are positional by default), or give the interfaces one spelling",
	}
	return newErr(ENamedArg, line, col,
		"named argument to `"+callee+"` is ambiguous: the method has conflicting parameter names", hints)
}

// InterfaceCycle builds an E_INTERFACE diagnostic for an `extends` cycle.
func InterfaceCycle(line, col int, name string, path []string) *Err {
	hints := []string{
		"an interface may extend only interfaces that do not (transitively) extend it",
		"composition is acyclic: remove the back edge",
	}
	if len(path) > 0 {
		hints = append(hints, "cycle: "+strings.Join(path, " -> "))
	}
	return newErr(EInterface, line, col,
		"interface `"+name+"` participates in an extends cycle", hints)
}

// ImplMismatch builds an E_INTERFACE diagnostic for an `impl` that does not
// satisfy its interface. msg names the defect; hints carry the exact repair.
func ImplMismatch(line, col int, iface, typ, msg string, hints ...string) *Err {
	hs := append([]string{}, hints...)
	hs = append(hs, "satisfaction is explicit: the impl must implement exactly the interface's methods with matching signatures")
	return newErr(EInterface, line, col,
		"`impl "+iface+" for "+typ+"`: "+msg, hs)
}

// InterfaceDefect builds an E_INTERFACE diagnostic for a malformed interface or
// capability declaration (a composed method set that is ambiguous, for
// example).
func InterfaceDefect(line, col int, msg string, hints ...string) *Err {
	return newErr(EInterface, line, col, msg, hints)
}

// WorldMissingCapability builds an E_WORLD diagnostic for a capability or
// interface a signature needs but the target world does not provide. needed is
// the authority the parameter asks for (a capability head or an interface);
// provided lists the world's capability heads for the repair hint.
func WorldMissingCapability(line, col int, world, where, needed string, provided []string) *Err {
	hints := []string{
		"the target world decides which authority exists: a signature can only use what the world provides",
		"declare it in the world (`world " + world + " { capability " + needed + ": ... }`)",
		"or take a capability the world does provide",
	}
	if len(provided) > 0 {
		hints = append(hints, "capabilities in world `"+world+"`: "+joinComma(provided))
	}
	return newErr(EWorld, line, col,
		"`"+needed+"` is not provided by world `"+world+"` (required by "+where+")", hints)
}

// WorldDefect builds an E_WORLD diagnostic for a malformed world declaration or
// an unusable world selection. msg names the defect; hints carry the repair.
func WorldDefect(line, col int, msg string, hints ...string) *Err {
	return newErr(EWorld, line, col, msg, hints)
}

// IdentityType builds an E_TYPE diagnostic for a malformed sealed identity type
// (`Principal` with no role, an undeclared role, or `Guest` used as a
// Principal). The type is a declaration-time claim, so a malformed one is a
// type error with the exact spelling to write instead.
func IdentityType(line, col int, msg string, hints ...string) *Err {
	return newErr(EType, line, col, msg, hints)
}

// NoIdentity builds an E_NO_IDENTITY diagnostic for a declaration that uses an
// identity-bound capability/interface without a Principal parameter (M36a R3).
// where names the declaration ("route `/student/:id/report`"), param/typ name
// the offending parameter, and boundBy names the interface that carries
// `binds_identity`. Additional hints carry the role suggestions and the public
// escape.
func NoIdentity(line, col int, where, param, typ, boundBy string, hints ...string) *Err {
	msg := "`" + param + ": " + typ + "` is identity-bound (`" + boundBy + "`), but " + where + " declares no Principal"
	return newErr(ENoIdentity, line, col, msg, hints)
}

// NoIdentityAggregate builds E_NO_IDENTITY for a raw aggregate on an
// identity-bound db capability with no Principal to scope it (IT-3). An
// aggregate reads rows, so R3 applies exactly as it does to count_for: the
// repair is a scoped receiver or the `_for` one-shot.
func NoIdentityAggregate(line, col int, capability, method string, hints ...string) *Err {
	return newErr(ENoIdentity, line, col,
		"`"+capability+"."+method+"` is an aggregate, but the declaration has no Principal to scope it (R3)",
		hints)
}

// AggField builds E_AGG_FIELD for an aggregate field atom that is not in the
// declared row schema (IT-3 phase 2). verb names the spelling (`sum_by`) and
// field is the atom's bare field name. declared lists the schema's fields for a
// did-you-mean repair.
func AggField(line, col int, verb, field string, declared []string, hints ...string) *Err {
	hs := make([]string, 0, len(hints)+2)
	if len(declared) > 0 {
		hs = append(hs, "declared fields: "+strings.Join(declared, ", "))
	}
	hs = append(hs, "name a field the `rows` schema declares, or add it to the schema")
	hs = append(hs, hints...)
	return newErr(EAggField, line, col,
		"`"+verb+"` names field `."+field+"`, which the declared `rows` schema does not declare", hs)
}

// AggType builds E_AGG_TYPE for an aggregate field whose declared schema type
// cannot serve the verb: a numeric aggregate needs `Int`, a grouped key needs
// `Atom` or `String`.
func AggType(line, col int, verb, field, got, want string, hints ...string) *Err {
	hs := []string{
		"`" + verb + "` requires `" + want + "` for `." + field + "`; the declared type is `" + got + "`",
		"select a field of the right type, or change the schema",
	}
	hs = append(hs, hints...)
	return newErr(EAggType, line, col,
		"`"+verb+"` cannot use field `."+field+"` of declared type `"+got+"`", hs)
}

// RowReserved builds E_ROW_RESERVED for a rows-schema name or field that is
// one of the auto-injected tenancy columns. what names the refused position
// (`field` or `schema`), name is the offending spelling, and schema is the
// declaration it appears in. The hints always state the reserved set so an
// agent can repair without reading this source.
func RowReserved(line, col int, what, name, schema string, hints ...string) *Err {
	hs := []string{
		"the reserved tenancy set is: id, owner, org, created_at",
		"every table automatically carries those columns (tenancy is structural, never declared)",
		"rename the " + what + " `" + name + "` in `rows " + schema + "`",
	}
	hs = append(hs, hints...)
	return newErr(ERowReserved, line, col,
		"`"+schema+"` declares "+what+" `"+name+"`, which is a reserved tenancy column", hs)
}

// RowKey builds E_ROW_KEY for a natural-key declaration defect
// (record-surface arc I1, design-record-surface §4.1). `kind` names the
// declaration form the marker landed on (`rows`, `type`, or `body`) so the
// message never mislabels the schema. The problem text states the specific
// defect the checker proved; the hints always state the key field's contract
// so an agent can repair without reading this source: exactly one key field
// per rows schema, a plain non-nullable scalar (never a Secret field — the
// key is the record's public identity), and the marker only on a rows
// schema, where the table's natural key means anything.
func RowKey(line, col int, kind, schema, field, problem string, hints ...string) *Err {
	hs := []string{
		"the key field's contract: exactly one `key` field per rows schema, a plain non-nullable scalar (never `Secret<String>` — the key is the record's public identity)",
		"the `key` marker is a rows-schema surface; it has no meaning on a `type` or `body` field",
	}
	hs = append(hs, hints...)
	return newErr(ERowKey, line, col,
		"`"+kind+" "+schema+"` declares the key field `"+field+"`: "+problem, hs)
}

// HasGuard builds E_HAS_GUARD for an unguarded read of a nullable row field
// (record-surface arc I4, design-record-surface §3.5). The message names the
// receiver and the field; the hints state the obligation and the exact guard
// spelling, so an agent repairs without reading the checker.
func HasGuard(line, col int, recv, field string, hints ...string) *Err {
	hs := []string{
		"the field is nullable (`?` on the `rows` schema): absent is NOT a value, so the read needs a proven presence guard",
		"guard it: `when " + recv + ".has(." + field + ") { ... " + recv + "." + field + " ... }` — the checker proves the guard for the branch body",
		"the taint discipline applied to absence: an unguarded nullable read refuses at check, never a runtime missing-key error",
	}
	hs = append(hs, hints...)
	return newErr(EHasGuard, line, col,
		"`"+recv+"."+field+"` reads a nullable row field without a proven has guard", hs)
}

// NullableMarker builds E_TYPE for a `?` marker on a field where the marker
// has no meaning (record-surface arc I4, §3.2): the nullable field is a
// rows-schema record surface — the record literal may omit the field and the
// wire omits the key — and a `type` or `body` field has no record-omission
// semantics, so the marker there is refused, never silently ignored.
func NullableMarker(line, col int, kind, name, field string, hints ...string) *Err {
	hs := []string{
		"the `?` marker is a rows-schema surface: a nullable field is optional in the record literal (`" + field + "` may be omitted), and its absence is the key's omission on the wire",
		"a `" + kind + "` field is always present in every value — drop the marker, or move the shape to `rows " + name + "` if this is a table",
	}
	hs = append(hs, hints...)
	return newErr(EType, line, col,
		"`"+kind+" "+name+"` declares the field `"+field+"` with a `?` marker, which has no meaning on a `"+kind+"` field", hs)
}

// HasGuardValue builds E_TYPE for the has-guard citation used as a value
// (record-surface arc I4, §3.5): `row.has(.field)` is a when-condition guard
// predicate — the checker proves it from the branch assumption stack and the
// branch body discharges its nullable reads against it. It is never a Bool
// value a comparison could consume: absence is not a value, so a presence
// fact flowing into a value comparison is exactly the tri-state trap the
// record surface structurally refuses.
func HasGuardValue(line, col int, recv, field string, hints ...string) *Err {
	hs := []string{
		"`" + recv + ".has(." + field + ")` is a checker-proven citation, never evaluated into a comparison — presence is proven by the guard, not queried",
		"cite it as the when-condition: `when " + recv + ".has(." + field + ") { ... " + recv + "." + field + " ... }`",
	}
	hs = append(hs, hints...)
	return newErr(EType, line, col,
		"`"+recv+".has(."+field+")` is a when-condition guard citation, not a value", hs)
}

// RowNameReserved builds E_ROW_RESERVED for a rows schema whose NAME would
// shadow a reserved call head (storage-generalization §11.10): the db
// receiver (`db`), a built-in verb, or a declared fn/foreign/type. A schema's
// name is a namespace for the `Name.scoped(p)` mint and the `Name(...)`
// record constructor, and those dispatches precede the ordinary call
// resolution — so a colliding head is refused, never silently shadowed.
func RowNameReserved(line, col int, name, schema, collides string, hints ...string) *Err {
	hs := []string{
		"`rows " + schema + "` makes `" + name + "` a namespace for the table mint `" + schema + ".scoped(p)` and the record constructor `" + schema + "(...)`",
		"that spelling already names " + collides,
		"rename the schema",
	}
	hs = append(hs, hints...)
	return newErr(ERowReserved, line, col,
		"`rows "+schema+"` declares a schema named `"+name+"`, which is a reserved name", hs)
}

// KeyedVerbNeedsKey builds E_TYPE for a keyed verb (`upsert_for`,
// `row_for_key`, `delete_for_key`) whose table declares no `key` field
// (record-surface arc I2, design-record-surface §4.3 + the owner's flag
// ruling 2): the keyed verbs conflict on the table's natural key, so a
// keyless table refuses them AT CHECK — never a silent plain insert. The
// diagnostic names the verb, the table, and the missing marker, so an agent
// repairs by marking the key, not by switching verbs.
func KeyedVerbNeedsKey(line, col int, verb, schema string, hints ...string) *Err {
	hs := []string{
		"mark the natural key: `rows " + schema + " { path: String key, ... }` — exactly one `key` field per rows schema",
		"`upsert_for` needs a key to conflict on; `row_for_key`/`delete_for_key` need one to select by",
		"the keyed verbs refuse a keyless table at check; there is no silent plain-insert fallback",
	}
	hs = append(hs, hints...)
	return newErr(EType, line, col,
		"`"+verb+"` addresses `"+schema+"`, which declares no `key` field", hs)
}

// EngineUndeclared builds E_ENGINE_UNDECLARED for a mapped db foreign whose
// declaration carries no `engine:` clause (storage-generalization ruling 6).
// foreign is the declaration's name; the hints always state the closed engine
// set so an agent can repair without reading this source. There is no default
// engine to fall back to — the refusal is the repair's other half.
func EngineUndeclared(line, col int, foreign string, hints ...string) *Err {
	hs := []string{
		"the closed engine set is: go.sqlite, go.postgres",
		"declare the engine on the foreign: `engine: go.sqlite` (the Postgres pack's spelling)",
		"SQLite is a pack like Postgres: the kernel never guesses a default engine",
	}
	hs = append(hs, hints...)
	return newErr(EEngineUndeclared, line, col,
		"the foreign `"+foreign+"` is mapped but declares no `engine:` clause", hs)
}

// NoIdentityRoute builds the M36b world-blanket E_NO_IDENTITY diagnostic: a
// route with no Principal must be marked `public` (read-only anonymous) or
// `public_write` (a named anonymous write). It is the route-table form of the
// forgotten-login hole: nothing is unaccounted by default.
func NoIdentityRoute(line, col int, route string, hints ...string) *Err {
	hs := append([]string{
		"add `p: Principal<Role>` if the route serves per-user data",
		"or mark it `public` if it is read-only anonymous (health, login, static)",
		"or mark it `public_write` with its write authority if it is signup/reset",
		"the blanket is proved by enumeration: every route is accounted",
	}, hints...)
	return newErr(ENoIdentity, line, col,
		"route `"+route+"` declares no Principal and is not `public`/`public_write`", hs)
}

// IdentityForge builds an E_IDENTITY_FORGE diagnostic. msg states the forged
// path; hints name the single legal door (`identity.login` / `identity.bind` /
// `db.scoped`) and why the type is sealed.
func IdentityForge(line, col int, msg string, hints ...string) *Err {
	return newErr(EIdentityForge, line, col, msg, hints)
}

// Scope builds an E_SCOPE diagnostic. M36a reserves the code and message
// surface; the R5/R6 rules that emit it land with scoped authority (M36b).
func Scope(line, col int, msg string, hints ...string) *Err {
	return newErr(EScope, line, col, msg, hints)
}

// RegionEscape builds an E_REGION_ESCAPE diagnostic (M-arc②). Every call site
// passes the one next move that fits: copy out with an ordinary constructor,
// keep the value body-local, or free it before returning.
func RegionEscape(line, col int, msg string, hints ...string) *Err {
	return newErr(ERegionEscape, line, col, msg, hints)
}

// RegionQuota builds an E_REGION_QUOTA diagnostic (M-arc②). quota, requested,
// and remaining are in bytes; a negative quota is rendered verbatim.
func RegionQuota(line, col int, msg string, hints ...string) *Err {
	return newErr(ERegionQuota, line, col, msg, hints)
}

// RegionContainer builds an E_REGION_CONTAINER diagnostic (M-arc② phase a).
func RegionContainer(line, col int, msg string, hints ...string) *Err {
	return newErr(ERegionContainer, line, col, msg, hints)
}

// RegionDead builds an E_REGION_DEAD diagnostic (M-arc②). A dead read is a
// lifetime bug: the message names the region and both sites where known.
func RegionDead(line, col int, msg string, hints ...string) *Err {
	return newErr(ERegionDead, line, col, msg, hints)
}

// RegionForge builds an E_REGION_FORGE diagnostic (M-arc②). `Arena` has no
// constructor; the only door is `arena.new(quota)`.
func RegionForge(line, col int, msg string, hints ...string) *Err {
	return newErr(ERegionForge, line, col, msg, hints)
}

// SessionErr builds an E_SESSION diagnostic. M36a reserves the code and
// message surface; the session typestate that emits it lands in M36b.
func SessionErr(line, col int, msg string, hints ...string) *Err {
	return newErr(ESession, line, col, msg, hints)
}

// Private builds an E_PRIVATE diagnostic for a qualified reference to an item
// its module does not expose (M19). qualified is the reference as written
// (`users.balance_of`); module and item are its two parts. The repair is an
// expose-list append, which is a free visibility growth.
func Private(line, col int, qualified, module, item string) *Err {
	return newErr(EPrivate, line, col,
		qualified+" is not exposed by module "+module, []string{
			"expose it in the module header",
			"e.g. `module " + module + " exposing (..., " + item + ")`",
			"exposure growth is free: append the name to the expose list",
		})
}

// UnqualifiedCrossModule builds an E_PRIVATE diagnostic for an unqualified
// reference between two explicit modules (M19). Within its own module every
// item is visible; across explicit modules the name must carry its provenance.
func UnqualifiedCrossModule(line, col int, name, module string) *Err {
	return newErr(EPrivate, line, col,
		"`"+name+"` is declared in module `"+module+"`", []string{
			"explicit modules use qualified access: `" + module + "." + name + "`",
			"add `use " + module + "` (or `use " + module + " as alias`) above the declarations",
			"private items are file-visible: calling from module " + module + " needs no qualification",
		})
}

// UnimportedModule builds an E_UNMATCHED_WORD diagnostic for a qualified
// reference whose qualifier names a project module that this file did not
// import (M19). Qualification is the provenance, and `use` is how a module
// enters scope.
func UnimportedModule(line, col int, name string) *Err {
	return newErr(EUnmatchedWord, line, col,
		"module `"+name+"` is not imported", []string{
			"add `use " + name + "` above the declarations",
			"or `use " + name + " as alias` and qualify through the alias",
			"a qualified name reaches another module only through an import",
		})
}

// ModuleCollision builds an E_COLLISION diagnostic for two files that declare
// the same module name (M19). The file is the namespace, so one module name
// identifies one file.
func ModuleCollision(line, col int, name, file, firstFile string, firstLine, firstCol int) *Err {
	return newErr(ECollision, line, col,
		"module collision: `"+name+"`", []string{
			fmt.Sprintf("first declared in %s at %d:%d", firstFile, firstLine, firstCol),
			"the file is the namespace: one module name identifies one file",
			"rename one file (and its module header), or check only one of them",
		})
}

// UnknownModule builds an E_UNMATCHED_WORD diagnostic for a `use` of a module
// the project does not load (M19). candidates are the project's module names.
func UnknownModule(line, col int, name string, candidates []string) *Err {
	hints := make([]string, 0, len(candidates)+3)
	for _, cand := range DidYouMean(name, candidates) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	if len(candidates) > 0 {
		hints = append(hints, "modules in this project: "+strings.Join(candidates, ", "))
	}
	hints = append(hints,
		"declare `module "+name+" exposing (...)` in a file named "+name+".belay",
		"or check the import spelling; `use` imports a module, not a file path")
	return newErr(EUnmatchedWord, line, col, "unknown module: "+name, hints)
}

// UnknownModuleItem builds an E_UNMATCHED_WORD diagnostic for `module.item`
// where the module exists but declares no item of that name (M19).
func UnknownModuleItem(line, col int, module, item string, candidates []string) *Err {
	hints := make([]string, 0, len(candidates)+2)
	for _, cand := range DidYouMean(item, candidates) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	if len(candidates) > 0 {
		hints = append(hints, "items in module `"+module+"`: "+strings.Join(candidates, ", "))
	}
	hints = append(hints,
		"the module header's expose list is the authority for cross-module names",
		"check the name, or declare it in the module")
	return newErr(EUnmatchedWord, line, col,
		"unknown name `"+item+"` in module `"+module+"`", hints)
}

// UnknownExpose builds an E_UNMATCHED_WORD diagnostic for an expose-list entry
// that names no declaration in the module (M19).
func UnknownExpose(line, col int, module, item string, candidates []string) *Err {
	hints := make([]string, 0, len(candidates)+2)
	for _, cand := range DidYouMean(item, candidates) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	if len(candidates) > 0 {
		hints = append(hints, "exposable declarations in this module: "+strings.Join(candidates, ", "))
	}
	hints = append(hints,
		"only fn, type, and enum declarations are module-exposed",
		"routes are entry points, foreigns are project-scoped seams, and laws, verbs, and worlds are project-level")
	return newErr(EUnmatchedWord, line, col,
		"module `"+module+"` exposes `"+item+"`, but the file declares no such item", hints)
}

// NonExposableExpose builds an E_UNMATCHED_WORD diagnostic for an expose-list
// entry that names a declaration form modules do not expose (M19).
func NonExposableExpose(line, col int, module, item, kind string) *Err {
	why := "only fn, type, and enum declarations are module-exposed"
	switch kind {
	case "route":
		why = "routes are HTTP entry points, not module items: call an exposed fn instead"
	case "foreign":
		why = "foreigns are project-scoped seams, not module items: cite the seam by its declared name"
	case "law":
		why = "laws are project-scoped claims, not module items"
	case "verb":
		why = "verbs are registry-level declarations, not module items"
	case "world":
		why = "worlds are project-level capability profiles, not module items"
	case "capability", "interface":
		why = "capability vocabulary is project-wide (M18), not module-scoped"
	}
	return newErr(EUnmatchedWord, line, col,
		"module `"+module+"` cannot expose "+kind+" `"+item+"`", []string{
			why,
			"remove `" + item + "` from the expose list",
		})
}

func ReservedName(line, col int, name, kind string) *Err {
	return newErr(ECollision, line, col,
		"`"+name+"` is a reserved Base name", []string{
			"Base types, interfaces, capabilities, and worlds ship with the language and may not be redefined",
			"rename the " + kind + " `" + name + "`",
			"declare a distinct " + kind + ", e.g. `" + kind + " My" + name + " { ... }`",
		})
}

// RuntimeHole builds the runtime face of E_HOLE: a `...` reached during
// evaluation. Holes are compile-time incompleteness (`belay check` exit 2);
// running one is a runtime error (`belay run` exit 4) saying it was never
// filled.
func RuntimeHole(line, col int, where string) *Err {
	hints := []string{
		"replace `...` with an expression",
		"holes are never filled automatically",
	}
	if where != "" {
		hints = append(hints, "hole is in "+where)
	}
	return newErr(EHole, line, col, "incomplete: this hole was never filled", hints)
}

// SecretLeak builds an E_SECRET_LEAK diagnostic for a Secret value flowing
// into a position that is not a declared sink (SE-1). The hint list states
// both the allowed sinks and the forbidden operations, so the repair is one
// edit: route the Secret through a sink or drop the flow.
func SecretLeak(line, col int, what, sink string) *Err {
	hints := []string{
		"Secret values may flow only into declared sinks: the credential parameters of Identity.verify and Identity.bind, and trusted-foreign Secret<String> parameters",
		"secrets cannot be rendered, logged, embedded in errors, or egressed",
	}
	if sink != "" {
		hints = append(hints, "`"+what+"` reaches `"+sink+"`, which is not a declared sink")
	}
	return newErr(ESecretLeak, line, col,
		"a Secret value flowed outside a declared sink: "+what, hints)
}

// SecretMissing builds an E_SECRET_MISSING diagnostic for a declared secret
// with no provisioned value (SE-1). The repair is a human action: only the
// human can provision a credential, so the hint names the command.
func SecretMissing(name string) *Err {
	return newErr(ESecretMissing, 1, 1,
		"declared secret `"+name+"` has no provisioned value", []string{
			"ask the human to run `belay secrets set " + name + "`",
			"or remove `" + name + "` from the world's secrets list if it is not needed",
		})
}

// SecretUndeclared builds an E_SECRET_UNDECLARED diagnostic for a secret name
// cited outside the world's declared secret list (SE-1). The hint is a
// did-you-mean over the declared names, so a typo is repaired in one edit.
func SecretUndeclared(line, col int, name string, candidates []string) *Err {
	hints := make([]string, 0, len(candidates)+2)
	for _, cand := range DidYouMean(name, candidates) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	if len(candidates) > 0 {
		hints = append(hints, "declared secrets: "+strings.Join(candidates, ", "))
	}
	hints = append(hints,
		"declare the secret in the world's `secrets` list before citing it")
	return newErr(ESecretUndeclared, line, col,
		"secret `"+name+"` is not declared in the world", hints)
}

// HxHeaderInjection builds an E_HEADER_INJECTION diagnostic for an Hx header
// payload carrying CR/LF or another control byte. The header channel is a
// declared set of fixed keys, never an arbitrary header setter, so a control
// byte is a server-bug class refused at check rather than a runtime surprise.
func HxHeaderInjection(line, col int, field string, bad byte) *Err {
	return newErr(EHeaderInjection, line, col,
		"header payload `"+field+"` carries a control byte", []string{
			"the Hx header payloads (`trigger`, `redirect`, `push_url`, `retarget`) must not contain CR/LF or control bytes",
			"a control byte in a header value can split or forge an HTTP header",
			"offending byte: " + byteLabel(bad),
		})
}

// byteLabel renders one byte for a header-injection diagnostic: the named
// controls (CR/LF) are spelled out, the rest are hex.
func byteLabel(b byte) string {
	switch b {
	case '\r':
		return "CR (\\r)"
	case '\n':
		return "LF (\\n)"
	case '\t':
		return "TAB (\\t)"
	case 0x7f:
		return "DEL (0x7f)"
	}
	if b < 0x20 {
		return fmt.Sprintf("control byte 0x%02x", b)
	}
	return fmt.Sprintf("0x%02x", b)
}

func itoa(n int) string { return fmt.Sprintf("%d", n) }

func joinComma(items []string) string { return strings.Join(items, ", ") }

// VerbCollision builds an E_COLLISION diagnostic for a duplicate verb name in
// an append-only registry file. line/col locate the later definition and
// firstLine/firstCol the definition it collides with.
func VerbCollision(line, col int, name string, firstLine, firstCol int) *Err {
	return newErr(ECollision, line, col, "verb name collision: "+name, []string{
		fmt.Sprintf("first declared at %d:%d", firstLine, firstCol),
		"registry definitions are append-only; a changed definition needs a new registry version",
	})
}

func newErr(code Code, line, col int, msg string, hints []string) *Err {
	if line < 1 {
		line = 1
	}
	if col < 1 {
		col = 1
	}
	if len(hints) == 0 {
		hints = nil
	}
	return &Err{Code: code, Line: line, Col: col, Msg: msg, Hints: hints}
}

// DidYouMean returns up to three ranked candidates from symbols whose edit
// distance to word is small. Prefix and case-folded matches are favored; the
// ordering is deterministic so error output is reproducible.
func DidYouMean(word string, symbols []string) []string {
	if word == "" || len(symbols) == 0 {
		return nil
	}
	type cand struct {
		name string
		dist int
	}
	lower := strings.ToLower(word)
	best := make([]cand, 0, len(symbols))
	for _, sym := range symbols {
		if sym == "" || sym == word {
			continue
		}
		d := Levenshtein(lower, strings.ToLower(sym))
		if d > 2 && !strings.HasPrefix(strings.ToLower(sym), lower) {
			continue
		}
		best = append(best, cand{name: sym, dist: d})
	}
	sort.Slice(best, func(i, j int) bool {
		if best[i].dist != best[j].dist {
			return best[i].dist < best[j].dist
		}
		return best[i].name < best[j].name
	})
	if len(best) > 3 {
		best = best[:3]
	}
	out := make([]string, len(best))
	for i, c := range best {
		out[i] = c.name
	}
	return out
}

// Levenshtein computes the byte-wise edit distance between a and b.
func Levenshtein(a, b string) int {
	if a == b {
		return 0
	}
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := 0; j <= len(b); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			m := prev[j-1] + cost
			if v := prev[j] + 1; v < m {
				m = v
			}
			if v := cur[j-1] + 1; v < m {
				m = v
			}
			cur[j] = m
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
