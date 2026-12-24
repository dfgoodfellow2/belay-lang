<!-- generated — run `go run ./cmd/belay diagnostics` to regenerate. Do not edit by hand. -->

# Diagnostics

This file is generated from the errors registry (`errors/errors.go`): the
`Code` const block supplies every stable E-code and its description, and
each constructor contributes the message template and the hints it builds.
Because it is generated, it cannot rot: a code added without an exit-class
row fails the generator, so a shipped diagnostic is always documented here.
It is never hand-edited: change the registry and run
`go run ./cmd/belay diagnostics`.

The exit classes are the driver's contract (`cmd/belay/main.go`): 0 is
success, 1 is an I/O failure or a failing `belay test` record, 2 is a
program error or refusal, 3 is a claim the proof gate cannot decide
(unknown is never reported as proven), and 4 is a program that stopped at
run time (a stopped program is not a wrong program). Door-dependent codes
carry the split in their row.

- Diagnostic codes: **79**
- Constructors: **147**

## Index

| Code | Exit class | Emitters |
| --- | --- | --- |
| `E_AGG_FIELD` | 2 | `AggField` |
| `E_AGG_TYPE` | 2 | `AggType` |
| `E_BUILD` | 2 (a missing C compiler is an environment failure (1), not E_BUILD) | `Build` |
| `E_CANON` | 2 | `Canon` |
| `E_CLAIM` | 2 | `ClaimViolated`, `IntervalBounds` |
| `E_COLLISION` | 2 | `Collision`, `CollisionBetween`, `ModuleCollision`, `NameCollision`, `PackAliasCollision`, `PackCollision`, `PackSourceNameCollision`, `ReservedName`, `ReservedType`, `VerbCollision` |
| `E_COUNTEREXAMPLE` | 2 | `Counterexample`, `PackLawCounterexample` |
| `E_DEADLOCK` | 4 | `Deadlock` |
| `E_DEPLOYMENT` | 2 | `Deployment`, `DeploymentUnknown`, `GrantUnsigned` |
| `E_DISPATCH` | 2 | `Dispatch` |
| `E_DRAIN_EXCEEDED` | 4 | `DrainExceeded` |
| `E_ENGINE_UNDECLARED` | 4 (the run/serve doors refuse before any child spawns, so the refusal is the run's first output) | `EngineUndeclared` |
| `E_FOREIGN` | 2 (a declaration/audit-grant refusal is 2; a foreign call attempted in the gym is 4) | `Foreign`, `ForeignAmbiguous`, `ForeignBinaryMismatch`, `ForeignFailure`, `ForeignHashMismatch`, `ForeignNoBinary`, `ForeignUnaudited` |
| `E_FS_CONFINE` | 4 | `Confined`, `ConfinedBy`, `DBConfined` |
| `E_FUEL` | 4 | `Fuel`, `LoopFuelReserve` |
| `E_GET_SAFETY` | 2 | `GetSafety` |
| `E_HAS_GUARD` | 2 | `HasGuard` |
| `E_HEADER_INJECTION` | 2 | `HxHeaderInjection` |
| `E_HOLE` | 2 (`check` refuses an incomplete program with 2; a hole hit at run time stops the run with 4) | `Hole`, `RuntimeHole` |
| `E_IDENTITY_FORGE` | 2 | `IdentityForge` |
| `E_INTERFACE` | 2 | `ImplMismatch`, `InterfaceCycle`, `InterfaceDefect`, `UnknownInterface` |
| `E_ITER_NOT_COLLECTION` | 2 | `IterNotCollection` |
| `E_KEY` | 2 | `Key` |
| `E_LOOP_ESCAPE` | 2 | `LoopEscape` |
| `E_LOOP_UNBOUNDED` | 2 | `LoopUnbounded` |
| `E_NAMED_ARG` | 2 | `NamedArg`, `NamedArgAmbiguous` |
| `E_NO_CAP` | 2 | `NoCapability` |
| `E_NO_IDENTITY` | 2 | `NoIdentity`, `NoIdentityAggregate`, `NoIdentityRoute` |
| `E_NO_MAIN` | 4 | `NoMain`, `NoMainRoute` |
| `E_PACK_DUPLICATE` | 2 | `PackDuplicate` |
| `E_PACK_HASH_MISMATCH` | 2 | `PackHashMismatch` |
| `E_PACK_LAW_SCOPE` | 2 | `PackLawMemberCall`, `PackLawScope`, `PackLawTypeScope` |
| `E_PACK_MANIFEST` | 2 | `PackManifest`, `PackNameMismatch`, `PackPinMalformed`, `PackRootSymlink` |
| `E_PACK_MODULE_USE` | 2 | `PackModuleImported`, `PackModuleQualified` |
| `E_PACK_NOTATION` | 2 | `PackNotation` |
| `E_PACK_TRUSTFILE` | 2 | `PackTrustFile` |
| `E_PACK_UNPINNED` | 2 | `PackUnpinned` |
| `E_PACK_UNSIGNED` | 2 | `PackUnsigned` |
| `E_PARSE` | 2 | `Parse` |
| `E_PIN_ARM_UNCOVERED` | 2 | `PinArmUncovered` |
| `E_PIN_ENSURES` | 4 | `PinEnsures` |
| `E_PIN_MALFORMED` | 2 | `PinMalformed`, `PinMissing` |
| `E_POLICY` | 2 (`check`, `proof`, and `run` all refuse with 2: a request is not a grant) | `GrantExpired`, `GrantForged`, `GrantMalformed`, `PolicyUnauthorized` |
| `E_PRIVATE` | 2 | `PackPrivate`, `PackUnqualified`, `Private`, `UnqualifiedCrossModule` |
| `E_REGION_CONTAINER` | 2 | `RegionContainer` |
| `E_REGION_DEAD` | 2 (check-time uses are 2; a use the checker could not see stops the run with 4) | `RegionDead` |
| `E_REGION_ESCAPE` | 2 | `RegionEscape` |
| `E_REGION_FORGE` | 2 | `RegionForge` |
| `E_REGION_QUOTA` | 2 (constant cases fire at check time (2); the runtime belt refuses symbolic cases with 4) | `RegionQuota` |
| `E_REPLAY_DIVERGENCE` | 2 | `ReplayDivergence` |
| `E_RESULT` | 2 | `ResultSignature` |
| `E_ROW_KEY` | 2 | `RowKey` |
| `E_ROW_RESERVED` | 2 | `RowNameReserved`, `RowReserved` |
| `E_RUNLOOP_CAPABILITY_UNDECLARED` | 2 | `RunloopCapabilityUndeclared` |
| `E_RUNLOOP_DRAIN` | 2 | `RunloopDrain` |
| `E_RUNLOOP_DUP` | 2 | `RunloopDup` |
| `E_RUNLOOP_HANDLER` | 2 | `RunloopHandler` |
| `E_RUNLOOP_INBOX` | 2 | `RunloopInbox` |
| `E_RUNLOOP_INVARIANT` | 4 | `RunloopInvariant` |
| `E_RUNLOOP_RUNTIME` | 2 (the run/serve doors refuse a runloop declaration rather than execute it) | `RunloopRuntime` |
| `E_RUNLOOP_STATE_AUTHORITY` | 2 | `RunloopStateAuthority` |
| `E_RUNLOOP_STATE_TYPE` | 2 | `RunloopStateType` |
| `E_RUNLOOP_UNMATCHED` | 2 | `RunloopUnmatched` |
| `E_RUNLOOP_UNPINNED` | 2 | `RunloopUnpinned` |
| `E_RUNLOOP_WILDCARD` | 2 | `RunloopWildcard` |
| `E_RUNTIME` | 2 (a door's own refusal (an unmapped trace shape, a second runloop) is 2; a fault while the program executes is 4) | `BoundExceeded`, `Runtime` |
| `E_SCOPE` | 2 | `Scope` |
| `E_SECRET_LEAK` | 2 | `SecretLeak` |
| `E_SECRET_MISSING` | 4 (the run door refuses before any body executes, so the refusal is the run's first output) | `SecretMissing` |
| `E_SECRET_UNDECLARED` | 2 (the checker refuses with 2; the runtime repeats the rule rather than trusting the front door (4)) | `SecretUndeclared` |
| `E_SESSION` | 2 | `SessionErr` |
| `E_TAINT` | 2 | `BodyFieldTaint`, `RouteParamTaint`, `TaintedFlow` |
| `E_TYPE` | 2 | `BodyFieldType`, `BoundUnsatisfied`, `CannotInferTypeArg`, `Construction`, `EnumFieldAccess`, `HasGuardValue`, `IdentityType`, `IntervalZeroDivisor`, `KeyedVerbNeedsKey`, `MethodForm`, `NullableMarker`, `TypeMismatch`, `UnexecutableCondition` |
| `E_UNKNOWN` | 3 | `Unknown`, `UnknownOpaque` |
| `E_UNKNOWN_TYPE` | 2 | `UnknownTypeName` |
| `E_UNMATCHED_WORD` | 2 | `NonExposableExpose`, `UnimportedModule`, `UnknownExpose`, `UnknownModule`, `UnknownModuleItem`, `UnknownPackItem`, `UnmatchedSymbol`, `UnmatchedWord` |
| `E_VERDICT_DRIFT` | 2 | `VerdictDrift` |
| `E_WORLD` | 2 | `WorldDefect`, `WorldMissingCapability` |
| `E_WORLD_DECLARED_IN_PACK` | 2 | `WorldDeclaredInPack` |

## Codes

### `E_AGG_FIELD`

EAggField reports an aggregate field atom that is not in the declared
row schema (IT-3 phase 2, the Q5 deferral resolved). Without a `rows`
schema the field is dynamic and a bad field is a runtime stop; with one,
the field reference is checked before the program runs. The diagnostic
names the verb and the field, and lists the declared fields.

Exit class: 2

Emitters:

#### `AggField`

Message: `{verb}` names field `.{field}`, which the declared `rows` schema does not declare

Hints:

- declared fields: {strings.Join(declared, ", ")}
- name a field the `rows` schema declares, or add it to the schema
- (caller-supplied hints)

### `E_AGG_TYPE`

EAggType reports an aggregate field that exists in the declared row
schema but has the wrong type: a `sum`/`avg`/`min`/`max` value field
must be `Int`, and a `*_by` group field must be `Atom` or `String` (the
v1 key shapes). It is distinct from E_AGG_FIELD so an agent can tell a
typo from a type error.

Exit class: 2

Emitters:

#### `AggType`

Message: `{verb}` cannot use field `.{field}` of declared type `{got}`

Hints:

- `{verb}` requires `{want}` for `.{field}`; the declared type is `{got}`
- select a field of the right type, or change the schema
- (caller-supplied hints)

### `E_BUILD`

EBuild reports a failure in the C backend: an unsupported construct
(a foreign declaration in C v1), a non-capability entry parameter, or
a compiler invocation that failed. The compiler's stderr is attached
as a hint. `belay build` exits 2 for E_BUILD; a missing C compiler is
an environment failure (exit 1), reported separately.

Exit class: 2 (a missing C compiler is an environment failure (1), not E_BUILD)

Emitters:

#### `Build`

Message: {msg}

Hints:

- (caller-supplied hints)

### `E_CANON`

ECanon reports a claim that does not re-encode canonically (TR-2): a
value carrying a line break or NUL, an unknown/duplicate/out-of-order
field, a wrong domain label, or a malformed MAC encoding. The canonical
encoder is the only legal producer; hand-built payloads are refused
rather than accepted with a lenient parse.

Exit class: 2

Emitters:

#### `Canon`

Message: {msg}

Hints:

- use the canonical encoder (GrantClaim/ScopeClaim Canonical); do not hand-build the TLV
- fixed field order, length-prefixed values; a line break or NUL is not a claim value
- the domain label is grant/v1 or scope/v3 and is part of the MAC input
- (caller-supplied hints)

### `E_CLAIM`

EClaim reports a field claim that the checker can prove false at a
construction site. The context (branch assumptions, inlined lets, and
previously proven field invariants) proves the negation of the claim;
the construction can never satisfy its type. It is distinct from
E_TYPE so agents can tell a contract violation from a shape error. A
claim that is merely unprovable is not an error: it records a required
runtime check (M14a INFO item; M14b inserts the check).

Exit class: 2

Emitters:

#### `ClaimViolated`

Message: field claim violated: `{typ}.{field}` requires `{claim}`

Hints:

- the current context proves the claim is false at this construction
- branch assumptions (`when`), inlined `let` terms, and proven field invariants are the context
- change the field value, or move the construction under a branch that establishes the claim

#### `IntervalBounds`

Message: interval lower bound {lo} exceeds upper bound {hi}

Hints:

- an interval is `interval(lo, hi)` with lo <= hi; v1 intervals are never empty by construction
- a computed empty interval (no solution) needs solving ops, which v1 does not have
- swap the endpoints, or compute the bound with `wide_div(a, b)`

### `E_COLLISION`

ECollision reports two route declarations that derive the same
function name without an explicit `as` override.

Exit class: 2

Emitters:

#### `Collision`

Message: route name collision: {name}

Hints:

- give one route an explicit `as name` override
- colliding routes: {strings.Join(routes, ", ")}

#### `CollisionBetween`

Message: route name collision: {name}

Hints:

- give one route an explicit `as name` override
- {fmt.Sprintf("first declared at %d:%d", firstLine, firstCol)}
- colliding routes: {strings.Join(routes, ", ")}

#### `ModuleCollision`

Message: module collision: `{name}`

Hints:

- {fmt.Sprintf("first declared in %s at %d:%d", firstFile, firstLine, firstCol)}
- the file is the namespace: one module name identifies one file
- rename one file (and its module header), or check only one of them

#### `NameCollision`

Message: name collision: {kind} `{name}`

Hints:

- {fmt.Sprintf("first declared as %s `%s` at %s:%d:%d", firstKind, name, firstFile, firstLine, firstCol)}
- rename one declaration, or give a route an explicit `as name` override
- the declarations are in different files; a project shares one top-level namespace

#### `PackAliasCollision`

Message: name collision: use pack alias `{alias}`

Hints:

- pack: {prov}
- {fmt.Sprintf("the consumer module named `%s` is declared at %s:%d:%d", alias, moduleFile, moduleLine, moduleCol)}
- a pack alias is how the pack's items are cited (`{alias}.item`), so it shares the qualifier namespace with imported modules
- rename the alias, or rename the consumer module

#### `PackCollision`

Message: name collision: {kind} `{name}`

Hints:

- one side: {later}
- {fmt.Sprintf("other side: %s, first declared as %s `%s` at %s:%d:%d", first, kind, name, firstFile, firstLine, firstCol)}
- one dictionary: consumer and pack declarations share one top-level namespace
- rename one declaration, or give a route an explicit `as name` override

#### `PackSourceNameCollision`

Message: source name collision: `{display}`

Hints:

- pack source: {pack} (file {packFile})
- consumer source: {consumerFile}
- a pack source's display name is `<owner/ident>/<file>`; a consumer file with that name would shadow it
- rename the consumer file, or install the pack under a different owner/ident

#### `ReservedName`

Message: `{name}` is a reserved Base name

Hints:

- Base types, interfaces, capabilities, and worlds ship with the language and may not be redefined
- rename the {kind} `{name}`
- declare a distinct {kind}, e.g. `{kind} My{name} { ... }`

#### `ReservedType`

Message: `{name}` is a reserved Base type name

Hints:

- Base types (`Result`, `LookupError`) are available to every program without a declaration
- rename the {kind} `{name}`
- declare a distinct error enum, e.g. `enum AuthError { ... }`

#### `VerbCollision`

Message: verb name collision: {name}

Hints:

- {fmt.Sprintf("first declared at %d:%d", firstLine, firstCol)}
- registry definitions are append-only; a changed definition needs a new registry version

### `E_COUNTEREXAMPLE`

ECounterexample reports a claim the solver refuted. The message names
the violated claim; the hints carry the concrete input values from the
solver model, so an agent can reproduce and fix the failure without
proof-thrash.

Exit class: 2

Emitters:

#### `Counterexample`

Message: claim violated: {claim}

Hints:

- violated claim: {claim}
- counterexample: {strings.Join(values, ", ")}
- counterexample: the solver found a satisfying input
- did you mean to weaken `{claim}` with a precondition that excludes this input?
- or change the body so the claim holds for every input

#### `PackLawCounterexample`

Message: pack law `{law}` from {pack} violated: {claim}

Hints:

- pack law: {law} ({pack})
- the z3-free prover refuted this claim over every admitted input
- installation proves nothing beyond the hash: the consumer's checker discharges the pack's claims
- weaken the law with a premise that excludes this input, or fix the pack and re-pin it

### `E_DEADLOCK`

EDeadlock reports that every task is blocked: the deterministic
scheduler has no runnable task and the blocked operations can never be
satisfied. A deterministic model must not hang, so this is a runtime
failure of the whole run rather than a per-task crash value — the
blocking task did nothing wrong, the program's concurrency shape did
(M28a).

Exit class: 4

Emitters:

#### `Deadlock`

Message: {msg}

Hints:

- (caller-supplied hints)

### `E_DEPLOYMENT`

EDeployment reports that the declared deployment tier requires
attestation but the deployment cannot supply the element that would make
the claim true (TR-5): no signing key in an attested tier, or an
unauthenticated claim where a verified one is required. It is distinct
from E_POLICY (a policy-file/grant defect) and E_KEY (a configured key
source that is missing, weak, or refused): E_DEPLOYMENT names the tier,
the missing element, and the next move (provision the key, or declare
`deployment: local` if that is the truth). An unknown declared tier is
also an E_DEPLOYMENT declaration defect.

Exit class: 2

Emitters:

#### `Deployment`

Message: {msg}

Hints:

- declared tier: {tier} — ci/shared tiers require a verified claim
- missing: {element}
- next move: provision the key by supervisor fd (fd 3 / --key-fd) or a read-only secret mount, never the environment
- or declare `deployment: local` in the world if this is a single-user trusted-consumer deployment
- (caller-supplied hints)

#### `DeploymentUnknown`

Message: unknown deployment tier {strconv.Quote(value)} in the world declaration

Hints:

- declared tiers are local, ci, shared
- local = document-and-confine (keyless trusted consumer)
- ci/shared = verified claims (a key from the provenance ladder)
- a tier typo is refused rather than defaulted to local

#### `GrantUnsigned`

Delegates to `Deployment`: the message and hints are built there, specialized
by this constructor's arguments.

### `E_DISPATCH`

EDispatch reports a `dispatch` that cannot resolve or cover its
partition law: the law is missing, is not a partition (a disjunction of
Bool verbs), or the case set does not match the partition's verb set.

Exit class: 2

Emitters:

#### `Dispatch`

Message: {msg}

Hints:

- (caller-supplied hints)

### `E_DRAIN_EXCEEDED`

EDrainExceeded reports a shutdown drain that admitted more event
arrivals than the loop's declared `drain at_most(D)` bound. The bound is
a fail-closed ceiling, not a clamp: the run stops rather than silently
dropping admitted events.

Exit class: 4

Emitters:

#### `DrainExceeded`

Message: runloop `{name}`: the bounded drain exceeded `at_most({strconv.Itoa(bound)})` ({strconv.Itoa(drained)} drained)

Hints:

- the drain bound is the declared `drain at_most(D)` ceiling on events admitted after Shutdown
- every admitted event is handled deterministically; the bound is never a silent drop
- raise the loop's `drain at_most(...)` bound if the arrival rate is genuinely higher

### `E_ENGINE_UNDECLARED`

EEngineUndeclared reports a mapped db foreign whose declaration carries
no `engine:` clause (storage-generalization ruling 6): SQLite is a pack
like Postgres, so there is NO privileged default engine the kernel
guesses for an undeclared declaration. The diagnostic names the foreign
and the closed engine set, and the repair is the one line the Postgres
pack's spelling already uses — `engine: go.sqlite` (or `go.postgres`)
on the declaration. It fires at the run/serve doors, before any child
spawns; an unmapped db-shaped declaration stays inert (the sandbox tier
answers it), and a CRUD op with no declared `rows` schema refuses
declare-first at the verb, never this code.

Exit class: 4 (the run/serve doors refuse before any child spawns, so the refusal is the run's first output)

Emitters:

#### `EngineUndeclared`

Message: the foreign `{foreign}` is mapped but declares no `engine:` clause

Hints:

- the closed engine set is: go.sqlite, go.postgres
- declare the engine on the foreign: `engine: go.sqlite` (the Postgres pack's spelling)
- SQLite is a pack like Postgres: the kernel never guesses a default engine
- (caller-supplied hints)

### `E_FOREIGN`

EForeign reports a foreign call attempted inside the gym. The demo
capability profile has no foreigns: they run under the M5 sandboxed
harness. The diagnostic points at that next move. `belay run` exits 4.

Exit class: 2 (a declaration/audit-grant refusal is 2; a foreign call attempted in the gym is 4)

Emitters:

#### `Foreign`

Message: foreign `{name}` is not available in the gym

Hints:

- map the foreign to a binary with `--foreign {name}=path`
- foreigns run out of process under the harness; without a mapping the gym has nothing to run
- remove the foreign call, or provide its binary

#### `ForeignAmbiguous`

Message: audit grant for `{name}` is declared more than once

Hints:

- the human line must be unique: remove the duplicate from {path}
- a later line never silently overrides an earlier one (rule 10)
- a duplicated name grants nothing until exactly one line remains

#### `ForeignBinaryMismatch`

Message: binary for trusted foreign `{name}` does not match its audit pin

Hints:

- resolved:  {path}
- pinned:    {want}
- computed:  {got}
- {why}
- rebuild the audited source, re-audit it, and update `binary_sha256` in `.belay-audit`
- a declaration hash proves the text; `binary_sha256` proves the code that runs

#### `ForeignFailure`

Message: foreign `{name}` failed: {msg}

Hints:

- (caller-supplied hints)

#### `ForeignHashMismatch`

Message: audit grant for `{name}` does not match the foreign declaration

Hints:

- declaration:  {want}
- pinned hash:  {got}
- a grant binds the audited declaration, not just its name
- re-audit the declaration and update `trusted {name} hash <sha256>` in `.belay-audit`
- or use --allow-unaudited-trusted to accept it with eyes open

#### `ForeignNoBinary`

Message: no binary provided for foreign `{name}`

Hints:

- pass `--foreign {name}=path` to `belay run`
- the binary speaks one line-delimited JSON request on stdio per invocation
- a foreign that is declared but never called needs no binary

#### `ForeignUnaudited`

Message: foreign `{name}` is trusted but has no audit grant

Hints:

- add `trusted {name} hash <sha256>` to `.belay-audit` in the project root (human-owned, above the source)
- the hash pins the audited declaration: re-audit and update it when the declaration changes
- or declare the foreign without `trusted`; its result is Tainted by default
- a deliberate escape for a trusted-but-unaudited seam is --allow-unaudited-trusted
- {hint}

### `E_FS_CONFINE`

EFSConfine reports a real-filesystem operation whose path resolves
outside every root the target world declared (M28b). The declared roots
are the capability's structural boundary: an absolute path, a `..`
traversal, or a symlink that lands outside them is not a missing file,
it is an authority denial. The code is distinct from E_RUNTIME because
the program did not break a law; it asked for authority the world does
not grant, and a driver may want to surface that differently.

The read/write asymmetry is deliberate (rule 10's value-vs-diagnostic
split): fs.read/fs.exists/fs.list are lookups, so a confined miss is an
ordinary Result.err(LookupError.missing) / false / empty list; fs.write
and fs.delete return no Result, so a denial is this diagnostic instead of
silently changing their signatures.

Exit class: 4

Emitters:

#### `Confined`

Message: fs.{method} is confined: {strconv.Quote(path)} is outside the declared fs roots

Hints:

- real-fs I/O is confined to the world's declared fs_root directories
- a path is resolved inside a root: relative paths use the primary root, and an absolute path is used as-is only when it is already inside a root
- `..` traversal and symlinks that leave a root are denied
- declared roots: {strings.Join(roots, ", ")}
- (caller-supplied hints)

#### `ConfinedBy`

Message: fs.{method} is confined: {reason}: {strconv.Quote(path)}

Hints:

- real-fs I/O is structurally confined to the world's declared fs_root directories (openat2 + RESOLVE_IN_ROOT)
- after open, fstat rejects nodes that cannot be confined: FIFOs, sockets, devices, and multiply-linked files (hard link escapes)
- these nodes can block indefinitely outside fuel or share an inode with a name outside the root; fail closed rather than open them
- declared roots: {strings.Join(roots, ", ")}

#### `DBConfined`

Message: db path is confined: {strconv.Quote(path)} is outside the declared fs roots

Hints:

- the data foreign's file must live beneath a declared fs_root
- relative paths resolve against the primary root; an absolute path is used as-is only when it is already inside a root
- `..` traversal and symlinks that leave a root are denied
- declared roots: {strings.Join(roots, ", ")}
- (caller-supplied hints)

### `E_FUEL`

EFuel reports that the interpreter exhausted its evaluation step
budget. Totality argues that evaluation terminates in principle; the
fuel counter is the runtime backstop that keeps a pathological program
(or an interpreter bug) from hanging a run. `belay run` exits 4.

Exit class: 4

Emitters:

#### `Fuel`

Message: evaluation step budget exhausted after {itoa(limit)} steps

Hints:

- raise --fuel (currently {itoa(limit)} steps)
- or remove unbounded recursion: bodies have no loops, so recursion is the only way to run forever

#### `LoopFuelReserve`

Message: counted loop reserves {itoa64(need)} ticks but only {itoa64(remaining)} remain in the fuel budget

Hints:

- raise --fuel (currently {itoa64(limit)} steps) so the declared bound can be met
- or lower the loop's `at_most(N)` bound to its true trip count
- the reservation fails the loop before any body step runs, never halfway

### `E_GET_SAFETY`

EGetSafety reports a GET route whose capability parameter is
write-class under the M4 heuristic: a GET may only take capabilities
whose type name or arguments carry a read-only marker (`Read`, `read`,
or a standalone `ro`).

Exit class: 2

Emitters:

#### `GetSafety`

Message: GET route `{route}` takes write-class capability `{param}: {typ}`

Hints:

- write-class interfaces reachable from `{typ}`: {strings.Join(writes, ", ")}
- (caller-supplied hints)

### `E_HAS_GUARD`

EHasGuard reports an unguarded read of a nullable row field
(record-surface arc I4, design-record-surface §3.5 — the taint
discipline applied to absence): a member access `row.field` whose
field some declared rows schema marks `?` (nullable) carries the
obligation `has(field)`, and the checker proves it from the branch
assumption stack — exactly one enclosing `when row.has(.field)` guard
(the citation form) discharges it. An unguarded access refuses here,
never a runtime missing-key error: absence is NOT a value, so there is
no three-valued comparison to write and no tri-state to leak. The
diagnostic names the receiver, the field, and the guard spelling; the
repair is the guard.

Exit class: 2

Emitters:

#### `HasGuard`

Message: `{recv}.{field}` reads a nullable row field without a proven has guard

Hints:

- the field is nullable (`?` on the `rows` schema): absent is NOT a value, so the read needs a proven presence guard
- guard it: `when {recv}.has(.{field}) { ... {recv}.{field} ... }` — the checker proves the guard for the branch body
- the taint discipline applied to absence: an unguarded nullable read refuses at check, never a runtime missing-key error
- (caller-supplied hints)

### `E_HEADER_INJECTION`

EHeaderInjection reports an Hx header payload carrying CR/LF or another
control byte (htmx-door chain, increment 1). A control byte in a header
value can split or forge an HTTP header, so the closed Hx header channel
refuses it at check — the header-injection rule, mirroring the 201
Location validation's spirit (validLocation in cmd/belay/serve.go) but
enforced before the value ever reaches a build. The runtime mapping
re-validates as defense in depth (increment 2).

Exit class: 2

Emitters:

#### `HxHeaderInjection`

Message: header payload `{field}` carries a control byte

Hints:

- the Hx header payloads (`trigger`, `redirect`, `push_url`, `retarget`) must not contain CR/LF or control bytes
- a control byte in a header value can split or forge an HTTP header
- offending byte: {byteLabel(bad)}

### `E_HOLE`

EHole reports a typed hole (`...`) in a body. A hole is not an
ordinary error: it states what the compiler expects, so an agent can
fill it. `belay check` still treats it as incomplete (exit 2) and
keeps the distinct code so tooling can tell holes from mistakes.

Exit class: 2 (`check` refuses an incomplete program with 2; a hole hit at run time stops the run with 4)

Emitters:

#### `Hole`

Message: {msg}

Hints:

- hole is in {where}
- in-scope candidates: {strings.Join(candidates, ", ")}
- no in-scope symbol has type `{expected}`
- replace `...` with an expression of the expected type
- holes are never filled automatically

#### `RuntimeHole`

Message: incomplete: this hole was never filled

Hints:

- replace `...` with an expression
- holes are never filled automatically
- hole is in {where}

### `E_IDENTITY_FORGE`

EIdentityForge reports an attempt to construct a sealed identity value
(`Principal<...>(...)`, and later `DbScope`/`Session`) or to return one
from a foreign seam. Identity is minted only by the audited Identity
capability; no app-code path constructs it (M36a).

Exit class: 2

Emitters:

#### `IdentityForge`

Message: {msg}

Hints:

- (caller-supplied hints)

### `E_INTERFACE`

EInterface reports a malformed capability interface declaration or an
implementation that does not satisfy one: an unknown extended interface,
an inheritance cycle, a conflicting method in a composed set, an unknown
capability interface, or an impl whose method set or signature does not
match the interface. Interfaces are the authority vocabulary (M18a), so
their defects are their own code rather than E_TYPE.

Exit class: 2

Emitters:

#### `ImplMismatch`

Message: `impl {iface} for {typ}`: {msg}

Hints:

- (caller-supplied hints)
- satisfaction is explicit: the impl must implement exactly the interface's methods with matching signatures

#### `InterfaceCycle`

Message: interface `{name}` participates in an extends cycle

Hints:

- an interface may extend only interfaces that do not (transitively) extend it
- composition is acyclic: remove the back edge
- cycle: {strings.Join(path, " -> ")}

#### `InterfaceDefect`

Message: {msg}

Hints:

- (caller-supplied hints)

#### `UnknownInterface`

Message: unknown interface `{name}` in {context}

Hints:

- did you mean `{cand}`?
- declared interfaces: {strings.Join(known, ", ")}
- declare it as `interface {name} { fn ... }`
- or use a Base interface (DbRead, DbWrite, FsRead, FsWrite, Net, Clock, Random, Print, Audit)

### `E_ITER_NOT_COLLECTION`

EIterNotCollection reports a `for x in e` whose source is not a
`List`, `Map`, or scoped rowset (IT-1). Only finite, typed sources are
iterable; a numeric loop is the counted form and belongs in its own
header.

Exit class: 2

Emitters:

#### `IterNotCollection`

Message: `for x in e` iterates a collection, but `e` is not one

Hints:

- a collection loop iterates a `List<T>`, a `Map<K, V>`, or a scoped rowset
- the source has type `{got}`
- iterate a collection, whose length is the bound
- or use the counted form `for i in 0..n at_most(N)` for a numeric loop

### `E_KEY`

EKey reports a missing, weak, or refused signing-key source (TR-2). The
attestation primitive fails closed: a key shorter than 32 bytes, an
empty/short supervisor fd, a key path inside agent-writable territory, or
BELAY_KEY used outside the declared local tier refuses every claim. The
key itself never appears in the message or hints.

Exit class: 2

Emitters:

#### `Key`

Message: {msg}

Hints:

- a signing key must be at least 32 bytes; a shorter key is a misconfiguration, not a choice
- prefer a supervisor fd (fd 3, or the fd named by --key-fd) or a read-only secret mount
- BELAY_KEY is a local-tier transport only; ci/shared tiers must not use it
- never place the key in a path the agent can write (the repository or workspace is refused)
- (caller-supplied hints)
- refused key source: {source}

### `E_LOOP_ESCAPE`

ELoopEscape reports an early exit (`break`, `continue`, `return`, or
`goto`) inside a loop body (IT-1). A loop visits every element exactly
once, in order; early exit is the property-destroying surface. The
repair is a filtered comprehension or a recursive fn, never a loop
with an escape.

Exit class: 2

Emitters:

#### `LoopEscape`

Message: `{keyword}` is not part of the loop shape; every element is visited exactly once

Hints:

- remove the early exit: a loop is effect-only and always runs to its bound
- filter the collection first: `[x for x in xs where cond]`
- or use a recursive fn when the shape genuinely needs to stop early

### `E_LOOP_UNBOUNDED`

ELoopUnbounded reports a counted loop (`for i in 0..n`) with no
`at_most(N)` (IT-2). The declared cap IS the loop's fuel, so a counted
loop without one is the omission this arc exists to catch: it is a hard
check error, not an advisory. The hints name the collection loop and
recursion as the two bounded alternatives.

Exit class: 2

Emitters:

#### `LoopUnbounded`

Message: a counted loop must declare `at_most(N)`; the bound is the loop's fuel

Hints:

- add the bound: `for i in 0..n at_most(100) { ... }`
- or iterate a collection, whose length is the bound: `for x in xs { ... }`
- or use recursion with `requires decreases(xs)` when the shape genuinely needs it

### `E_NAMED_ARG`

ENamedArg reports a named argument whose label matches no declared
parameter name on the cited verb. Contract arguments are positional by
default; a label is a claim about the callee's parameter names, so a
miss is loud instead of silently accepted (M24).

Exit class: 2

Emitters:

#### `NamedArg`

Message: named argument `{name}` is not a parameter of `{callee}`

Hints:

- did you mean `{cand}`?
- `{callee}` declares: {joinComma(params)}
- named arguments must match a declared parameter name
- or drop the label: contract arguments are positional by default

#### `NamedArgAmbiguous`

Message: named argument to `{callee}` is ambiguous: the method has conflicting parameter names

Hints:

- several interfaces declare `{callee}` with different parameter names
- named arguments cannot be resolved against an ambiguous method set
- drop the labels (contract arguments are positional by default), or give the interfaces one spelling

### `E_NO_CAP`

ENoCap reports a call-site capability requirement the caller cannot
satisfy: the callee needs a capability argument and the caller passed
nothing compatible. It is a declaration-time check in M4, reported at
the call.

Exit class: 2

Emitters:

#### `NoCapability`

Message: callee `{callee}` requires capability `{required}`, caller provides {got}

Hints:

- did you mean capability `{cand}`?
- capabilities in scope: {strings.Join(candidates, ", ")}
- pass a compatible capability argument at the call site
- capability compatibility is declared: a required interface is satisfied when the provided authority's interface set includes it

### `E_NO_IDENTITY`

ENoIdentity reports a declaration that uses identity-bound authority
(a capability/interface whose closure carries `binds_identity`) without
declaring a `Principal` parameter (M36a, rule R3). The misconfiguration
— serving per-user data with no identity — is unrepresentable rather
than merely discouraged: the repair is one parameter (or an explicit
`public` mark on a route that serves no per-user data).

Exit class: 2

Emitters:

#### `NoIdentity`

Message: {msg}

Hints:

- (caller-supplied hints)

#### `NoIdentityAggregate`

Message: `{capability}.{method}` is an aggregate, but the declaration has no Principal to scope it (R3)

Hints:

- (caller-supplied hints)

#### `NoIdentityRoute`

Message: route `{route}` declares no Principal and is not `public`/`public_write`

Hints:

- add `p: Principal<Role>` if the route serves per-user data
- or mark it `public` if it is read-only anonymous (health, login, static)
- or mark it `public_write` with its write authority if it is signup/reset
- the blanket is proved by enumeration: every route is accounted
- (caller-supplied hints)

### `E_NO_MAIN`

ENoMain reports that a run had no entry point: no `fn main` and not
exactly one function in the file. `belay run` exits 4.

Exit class: 4

Emitters:

#### `NoMain`

Message: no entry point: no `fn main` and not exactly one function

Hints:

- name the entry point `main`
- or leave exactly one `fn` in the file
- functions in this file: {joinComma(fns)}

#### `NoMainRoute`

Message: no entry point: routes are addressable with `--route`, and no `fn main` was declared

Hints:

- this program declares routes, not `fn main`
- run a declared route with `belay run --route 'METHOD /path'`
- declared routes: {joinComma(routes)}

### `E_PACK_DUPLICATE`

EPackDuplicate reports one pack name appearing at two different content
hashes anywhere in the closure (PK-2, R5): two pin lines that disagree,
two parents that require different versions, or a requirement that
disagrees with the consumer's pin. One name resolves to one content
hash; versions are labels, never resolution keys (R3).

Exit class: 2

Emitters:

#### `PackDuplicate`

Message: pack `{name}` appears at two content hashes in the closure

Hints:

- first hash:  {first}
- second hash: {second}
- one name resolves to one content hash across the whole closure (R5)
- choose one version, pin it once, and update the parent requirement
- (caller-supplied hints)

### `E_PACK_HASH_MISMATCH`

EPackHashMismatch reports a pack whose recomputed content hash differs
from the consumer's pin (PK-2, R2/R5). The pin is authority: the
diagnostic names the pack and both hashes, so a changed byte (or a
changed file name or selected world) is visible before the pack is
admitted to the construct.

Exit class: 2

Emitters:

#### `PackHashMismatch`

Message: pack {packRef(name, version)} content hash mismatch

Hints:

- pinned:   {expected}
- computed: {got}
- the pin is authority: a signature is provenance, the consumer's hash is the trust root
- re-vendor the exact pinned bytes, or update the pin if the new bytes are the truth
- the content hash covers the sorted `(file name, exact bytes)` set plus the selected world

### `E_PACK_LAW_SCOPE`

EPackLawScope reports a law carried by a pack that cites vocabulary the
merged construct union does not declare (PK-3). A law is a universally
quantified claim over verbs and declarations; a pack may cite the union
(consumer declarations and every admitted pack), but it may not invent
names the consumer never declared. Owned by the construct layer: it is a
fact about whether the merged program exists, not a checker judgment.

Exit class: 2

Emitters:

#### `PackLawMemberCall`

Message: pack law `{law}` cites `{callee}`, a member call the law scope cannot resolve

Hints:

- pack law: {law} ({pack})
- a pack law quantifies over verbs and declarations; a receiver method is not in that vocabulary
- state the claim over a declared verb, or remove the member call
- the receiver's interface contracts are where method behavior is promised

#### `PackLawScope`

Message: pack law `{law}` cites `{callee}`, which the merged program does not declare

Hints:

- pack law: {law} ({pack})
- a pack law may cite verbs and declarations in the merged union; it may not invent vocabulary
- declare `{callee}` in the consumer or in an admitted pack, or remove the claim
- a member call is not a claim a pack law may make: laws quantify over verbs and declarations, not receiver methods

#### `PackLawTypeScope`

Message: pack law `{law}` quantifies over `{typ}`, which the merged program does not declare

Hints:

- pack law: {law} ({pack})
- declare type `{typ}` in the consumer or in an admitted pack, or quantify over a declared type
- an unapplied head must name a declared type; an applied head is an opaque type scheme
- builtin heads (`Int`, `String`, `Bool`, `List`, `Map`) are always in scope

### `E_PACK_MANIFEST`

EPackManifest reports a malformed `pack/v1` manifest: a missing or
invalid field, a non-canonical encoding, an unknown content kind, or a
bad name/version/hash shape. A pack manifest is the identity record the
consumer pins, so its defects are their own code and always name the
field and the offending value (PK-1, pack-ecosystem-redesign §3.1).

Exit class: 2

Emitters:

#### `PackManifest`

Message: {msg}

Hints:

- a pack/v1 manifest is `pack/v1` then name, version, content_hash, world, contents, requires
- field: `{field}`
- offending value: {strconv.Quote(value)}
- (caller-supplied hints)

#### `PackNameMismatch`

Delegates to `PackManifest`: the message and hints are built there, specialized
by this constructor's arguments.

#### `PackPinMalformed`

Message: malformed pack pin: {msg}

Hints:

- a pack pin line is `pack <owner/ident> sha256:<64 lowercase hex>`
- the name is exactly two segments (`acme/auth`); the hash is the pack's content hash
- pins live in the consumer's `.belay-audit`, never inside a pack tree
- offending line: {strconv.Quote(value)}

#### `PackRootSymlink`

Delegates to `PackManifest`: the message and hints are built there, specialized
by this constructor's arguments.

### `E_PACK_MODULE_USE`

EPackModuleUse reports an ordinary `use <module>` binding that names a
module carried by an admitted pack (P8-S2-1). A pack is cited through
its alias — `use pack <owner/ident> as <alias>` then `<alias>.<item>` —
and never through the module import door. Admitting the module into
`f.Imports` would let a consumer reach pack items without the alias, so
the binding is refused instead of silently populated.

Exit class: 2

Emitters:

#### `PackModuleImported`

Message: module `{module}` is carried by pack {pack}; ordinary `use` cannot import it

Hints:

- pack module: {pack} (module {module})
- the alias is the only door: write `{repair}`, then cite `{module}.<item>`
- a pack's modules never enter the shared module import table
- `use {module}` names a module import, not a pack citation

#### `PackModuleQualified`

Message: `{qualified}` names module `{module}`, carried by pack {pack}; cite it through the pack alias

Hints:

- pack module: {pack} (module {module})
- the alias is the only door: write `{repair}`, then cite `{module}.<item>`
- a qualifier that names a pack module is refused, even when the module is in the shared dictionary
- consumer modules and genuine pack aliases are unaffected

### `E_PACK_NOTATION`

EPackNotation reports a malformed `use pack` statement (PK-3): a missing
alias, a name that is not exactly two segments, or a duplicate alias.
A pack use is `use pack <owner/ident> as <alias>`; the diagnostic names
the offending form and the canonical spelling so the repair is one edit.
It is distinct from E_PARSE because the shape is recognizable: the
statement is a pack use that needs its notation corrected.

Exit class: 2

Emitters:

#### `PackNotation`

Message: malformed pack use: {offending}

Hints:

- a pack use is `use pack <owner/ident> as <alias>`
- the pack name is exactly two segments: `owner/ident`, e.g. `acme/auth`
- the alias is the qualifier: cite exposed items as `<alias>.<item>`
- an alias is mandatory; the owner/ident path is never itself a qualifier
- offending form: {strconv.Quote(offending)}

### `E_PACK_TRUSTFILE`

EPackTrustFile reports a `.belay-policy` or `.belay-audit` anywhere in a
pack tree (PK-1, R2). A pack that carries a trust file is a hostile
artifact: it is trying to bring its own authority. The consumer's pin
resolves from the consumer's own config, and nothing in the pack tree is
trusted. A signature is provenance; the pin is authority.

Exit class: 2

Emitters:

#### `PackTrustFile`

Message: pack tree contains the trust file {strconv.Quote(path)}

Hints:

- a pack that carries `.belay-policy` or `.belay-audit` is a hostile artifact: a trust file in the pack tree is an attempt to bring its own authority
- the consumer's pin resolves from the consumer's own config, never from the pack tree
- nothing inside a pack tree is trusted; remove the trust file from the pack
- a signature is provenance; the pin is authority
- pack: {who}

### `E_PACK_UNPINNED`

EPackUnpinned reports a pack in the consumer's closure — the root or a
transitive dependency — for which the consumer's pin file has no line
(PK-2, R5). An absent pin is a refusal, not a warning: every node in the
closure is pinned whole, and the diagnostic names both the dependency
and the parent that required it. A parent pack cannot smuggle a
transitive dep past the consumer's pin file.

Exit class: 2

Emitters:

#### `PackUnpinned`

Message: pack {who} has no consumer pin (required by {parent})

Hints:

- add `pack {name} <sha256>` to `.belay-audit` in the project root (human-owned, above the source)
- the pin is the consumer's explicit content-hash choice: every node in the closure is pinned whole
- an absent pin is a refusal, not a warning; a parent pack cannot smuggle a transitive dep
- required by: {parent}

### `E_PACK_UNSIGNED`

EPackUnsigned reports a pack manifest with no author signature (PK-1,
R2). The manifest's canonical `pack/v1` bytes are the signature input;
the verifier itself lands with PK-5 (install and consent). An unsigned
manifest is refused rather than silently admitted: a signature is
provenance, and the consumer's pin remains the authority.

Exit class: 2

Emitters:

#### `PackUnsigned`

Message: manifest for {who} is not signed

Hints:

- an author signs the canonical pack/v1 bytes; a signature is provenance, not authority
- the consumer's pin remains the authority; it resolves from the consumer's own config
- signature verification lands with PK-5 (install and consent)
- {detail}

### `E_PARSE`

EParse reports a syntax error: the token stream does not match the
grammar. It always carries a line and column.

Exit class: 2

Emitters:

#### `Parse`

Message: {msg}

Hints:

- (caller-supplied hints)

### `E_PIN_ARM_UNCOVERED`

E_PIN_ARM_UNCOVERED reports a record that does not exercise every
declared dispatch arm at least once. Distinct constructors in the record
versus arms declared is statically decidable, and it kills the empty or
one-event record an agent could commit to claim pinnedness.

Exit class: 2

Emitters:

#### `PinArmUncovered`

Message: runloop `{loop}` pin record `{path}` does not cover every dispatch arm

Hints:

- uncovered arms: {strings.Join(arms, ", ")}
- the record must exercise every declared arm at least once
- add events for the uncovered arms, then run `belay pin --update`

### `E_PIN_ENSURES`

E_PIN_ENSURES reports a replay whose final state violates the law named
by the runloop's `ensures` clause. Regeneration can fail with it too:
without this row `belay pin --update` would be mechanically always green,
and the review convention would be pure trust.

Exit class: 4

Emitters:

#### `PinEnsures`

Message: runloop `{loop}` ensures `{law}` failed over the final replayed state

Hints:

- the ensures law is evaluated concretely over the final replayed state
- final state: {state}
- {reason}
- edit the handler or the law deliberately; `belay pin --update` can fail with this diagnostic
- the ensures is what constrains a legitimate regeneration

### `E_PIN_MALFORMED`

E_PIN_MALFORMED reports a pin record that is missing, unreadable, or
does not satisfy the committed record format (index/constructor/state
digest lines, terminal final digest). It is a check-row refusal, never a
replay: `check` verifies presence, format, and arm coverage only.

Exit class: 2

Emitters:

#### `PinMalformed`

Message: runloop `{loop}` pin record `{path}` is malformed: {msg}

Hints:

- a pin record is line-oriented: one event line per event, then a final state digest
- the record is generated, never hand-written: `belay pin --update`
- (caller-supplied hints)

#### `PinMissing`

Message: runloop `{loop}` pin record `{path}` does not exist

Hints:

- generate it with `belay pin --update --events <trace>` beside the source
- a pin is a committed sidecar: check it in with the source
- the record is generated, never hand-written

### `E_POLICY`

EPolicy reports a dangerous-operation flag passed without a matching
grant in the human-owned `.belay-policy` file (M39, S2). The flag is a
selection among pre-authorized grants, never the grant itself: no
amount of source or command-line spelling can confer the authority. The
repair is always the human's, so the hints say so and name the line to
add. `check`, `proof`, and `run` exit 2.

Exit class: 2 (`check`, `proof`, and `run` all refuse with 2: a request is not a grant)

Emitters:

#### `GrantExpired`

Message: BELAY_GRANTS token expired: {who} expired at {strconv.FormatInt(expiresAt, 10)}

Hints:

- the expired token grants nothing; ask for a fresh per-run grant
- standing grants live in the human-owned .belay-policy (the don't-ask-again tier)
- TTL is the only revocation in v1: an expired token cannot be revived

#### `GrantForged`

Message: BELAY_GRANTS token MAC does not verify: {who}

Hints:

- a signed grant is absent when its grant/v1 MAC does not verify (forged, truncated, or signed by a different key)
- the checker never falls back to the unauthenticated fields
- ask the issuer to re-sign the canonical claim with the deployment grant key
- reason: {reason}

#### `GrantMalformed`

Message: BELAY_GRANTS: {msg}

Hints:

- the environment grant is a JSON array of {capability, scope, expires_at, source, grant_id, mac}
- a signed token carries the authcore grant/v1 MAC; a plain token is accepted only in the declared local tier
- expires_at is unix seconds and must be in the future; a grant must say until
- a grant that cannot be validated grants nothing

#### `PolicyUnauthorized`

Message: `{flag}` is not pre-authorized by `.belay-policy`

Hints:

- the grant is not pre-authorized; ask the human to add it to .belay-policy
- add `{line_}` to the project's .belay-policy (human-owned, above the source)
- this capability was requested; ask the human to allow it — see obligations.json
- a flag only selects among the grants a human pre-authorized; it never creates authority
- governed flags: {joinComma(governed)}, and argon_max_mib <N>
- no repository root — no human-owned grant boundary
- resolved policy: {root}/.belay-policy
- a `.belay-policy` beside the source ({sibling}) is in agent-writable territory and was refused

### `E_PRIVATE`

EPrivate reports a cross-module reference to an item a module does not
expose (M19), or an unqualified cross-module reference between two
explicit modules. Visibility is a reviewed declaration, so the repair is
an expose-list append (free) or a qualified name, never an implicit grant.

Exit class: 2

Emitters:

#### `PackPrivate`

Delegates to `Private`: the message and hints are built there, specialized
by this constructor's arguments.

#### `PackUnqualified`

Message: `{name}` is declared in pack {pack} (module `{module}`)

Hints:

- pack item: {pack} (module {module})
- cite it as `{cite}`: a pack's alias is the only door to its items
- unqualified pack items do not resolve, even when the name is otherwise in the shared dictionary
- add `use pack <owner/ident> as {alias}` if the alias is not yet in scope

#### `Private`

Message: {qualified} is not exposed by module {module}

Hints:

- expose it in the module header
- e.g. `module {module} exposing (..., {item})`
- exposure growth is free: append the name to the expose list

#### `UnqualifiedCrossModule`

Message: `{name}` is declared in module `{module}`

Hints:

- explicit modules use qualified access: `{module}.{name}`
- add `use {module}` (or `use {module} as alias`) above the declarations
- private items are file-visible: calling from module {module} needs no qualification

### `E_REGION_CONTAINER`

ERegionContainer reports a region-owned value placed inside a container
(M-arc②, phase a): a List/Map/chan/task element has no place on the
element type to carry the region, so the shallow escape check cannot see
it. Phase (b) lifts this with region-typed containers.

Exit class: 2

Emitters:

#### `RegionContainer`

Message: {msg}

Hints:

- (caller-supplied hints)

### `E_REGION_DEAD`

ERegionDead reports use after `free_region()` (M-arc②): a read of a
region-owned value, an allocation, or a second free in the region's own
body (check time), or any such use the checker could not see (the
registry's runtime belt). A dangling read is a lifetime bug, so it is
loud, never silently aliased.

Exit class: 2 (check-time uses are 2; a use the checker could not see stops the run with 4)

Emitters:

#### `RegionDead`

Message: {msg}

Hints:

- (caller-supplied hints)

### `E_REGION_ESCAPE`

ERegionEscape reports a region-owned value flowing into a position that
outlives its region (M-arc②): a return, a GC record field, a call
argument, a channel send, a spawn argument, a DB write, an audit record,
or any untyped/opaque destination. The one-directional DbScope escape
rule is the pattern; there is no borrow checker.

Exit class: 2

Emitters:

#### `RegionEscape`

Message: {msg}

Hints:

- (caller-supplied hints)

### `E_REGION_FORGE`

ERegionForge reports an attempt to name or construct a sealed `Arena`
handle outside `arena.new` (M-arc②). The handle is the region's
identity: an unforgeable witness, like `Principal` and `Session`.

Exit class: 2

Emitters:

#### `RegionForge`

Message: {msg}

Hints:

- (caller-supplied hints)

### `E_REGION_QUOTA`

ERegionQuota reports a region quota or allocation the sealed posture
refuses (M-arc②, CWE-770 narrowed for region memory): a non-positive
quota, a quota above the 64 MiB ceiling, a negative allocation, an
allocation above the 1 MiB max-alloc, or an allocation that cannot fit
in the region's remaining bound. Constant cases fire at check time;
symbolic cases are refused by the registry at run time.

Exit class: 2 (constant cases fire at check time (2); the runtime belt refuses symbolic cases with 4)

Emitters:

#### `RegionQuota`

Message: {msg}

Hints:

- (caller-supplied hints)

### `E_REPLAY_DIVERGENCE`

E_REPLAY_DIVERGENCE reports a run whose replay no longer matches the
committed pin record. The diagnostic names the FIRST differing event
(index, constructor, and the state-digest delta), so a divergent pin is
reviewed rather than blindly regenerated.

Exit class: 2

Emitters:

#### `ReplayDivergence`

Message: runloop `{loop}` replay diverges from pin record `{path}` at event {strconv.Itoa(index)} (`{variant}`)

Hints:

- first differing event: index {strconv.Itoa(index)}, arm `{variant}`
- record: {want}
- replay: {got}
- review the handler edit; a divergent pin is regenerated deliberately with `belay pin --update`, never by `run`

### `E_RESULT`

EResult reports a malformed Result signature (M16): a Result return
without two type arguments, or an error argument that does not name a
declared error enum. The error type is part of the reviewed signature;
an agent cannot invent an undocumented failure mode identifier.

Exit class: 2

Emitters:

#### `ResultSignature`

Message: invalid Result signature on `{name}`: {msg}

Hints:

- (caller-supplied hints)

### `E_ROW_KEY`

ERowKey reports a natural-key declaration defect (record-surface arc
I1, design-record-surface §4.1): a second `key` field in one rows
schema, a `key` marker on a Secret field (a secret key is a
contradiction — the key is the record's PUBLIC identity), or a `key`
marker outside a rows schema, where it has no meaning. The metadata
carries `KeyFields` composite-ready from day one, so a later composite
key is a validation relaxation, never a plumbing change.

Exit class: 2

Emitters:

#### `RowKey`

Message: `{kind} {schema}` declares the key field `{field}`: {problem}

Hints:

- the key field's contract: exactly one `key` field per rows schema, a plain non-nullable scalar (never `Secret<String>` — the key is the record's public identity)
- the `key` marker is a rows-schema surface; it has no meaning on a `type` or `body` field
- (caller-supplied hints)

### `E_ROW_RESERVED`

ERowReserved reports a `rows` schema (or one of its fields) whose name
is one of the auto-injected tenancy columns: `id`, `owner`, `org`,
`created_at` (storage-generalization ruling 2/§3.3). Every declared
table gets those four columns structurally — present before the app
names a single field — so a business field with a reserved name
collides with an injected column, and a schema named one (the table
name is the schema's name lowercased, `rows Id` → `id`) would collide
with the column the same way. The diagnostic always names the reserved
set; the repair is a rename, never a declaration-level opt-out (ruling
3: tenancy is structural, not per-schema declarable).

Exit class: 2

Emitters:

#### `RowNameReserved`

Message: `rows {schema}` declares a schema named `{name}`, which is a reserved name

Hints:

- `rows {schema}` makes `{name}` a namespace for the table mint `{schema}.scoped(p)` and the record constructor `{schema}(...)`
- that spelling already names {collides}
- rename the schema
- (caller-supplied hints)

#### `RowReserved`

Message: `{schema}` declares {what} `{name}`, which is a reserved tenancy column

Hints:

- the reserved tenancy set is: id, owner, org, created_at
- every table automatically carries those columns (tenancy is structural, never declared)
- rename the {what} `{name}` in `rows {schema}`
- (caller-supplied hints)

### `E_RUNLOOP_CAPABILITY_UNDECLARED`

E_RUNLOOP_CAPABILITY_UNDECLARED reports a handler or init that references
authority with no matching `with` grant (EG-1). The clause is optional for
a pure loop; a referenced capability makes the grant required, and a
missing one is this error rather than authority silently supplied.

Exit class: 2

Emitters:

#### `RunloopCapabilityUndeclared`

Message: {what} references capability `{capability}` but declares no such grant

Hints:

- add a matching grant to the runloop header: `with <name>: {capability}`
- a grant is required exactly when a handler or init references it; a pure loop declares no `with`
- authority is named where used and absent where unused (least-authority)

### `E_RUNLOOP_DRAIN`

E_RUNLOOP_DRAIN reports a missing or non-positive `drain at_most(D)`.
Shutdown drains admitted events; the bound is required.

Exit class: 2

Emitters:

#### `RunloopDrain`

Message: invalid runloop drain: {msg}

Hints:

- (caller-supplied hints)

### `E_RUNLOOP_DUP`

E_RUNLOOP_DUP reports two arms for one inbox variant. One handler per
event is the dispatch contract; a duplicate would make the derived table
a choice the program did not write.

Exit class: 2

Emitters:

#### `RunloopDup`

Message: runloop inbox `{inbox}` has more than one arm for variant `{variant}`

Hints:

- one handler per event: delete all but one arm
- the derived dispatch table maps each variant to exactly one handler

### `E_RUNLOOP_HANDLER`

E_RUNLOOP_HANDLER reports an arm whose handler is missing, is not a
declared fn, is arity/type-mismatched, or requests a capability the
loop's `with` clause does not grant.

Exit class: 2

Emitters:

#### `RunloopHandler`

Message: invalid runloop handler `{what}`: {msg}

Hints:

- a handler is an ordinary named fn: `(state: S, payload...) -> Result<S, E>`
- an identity-bearing handler puts an optional `p: Principal<...>` first
- capability parameters must be covered by the loop's `with` clause
- (caller-supplied hints)

### `E_RUNLOOP_INBOX`

E_RUNLOOP_INBOX reports a non-enum inbox or a non-positive capacity.
The inbox alphabet is a closed enum and its bound is a positive literal.

Exit class: 2

Emitters:

#### `RunloopInbox`

Message: invalid runloop inbox: {msg}

Hints:

- (caller-supplied hints)

### `E_RUNLOOP_INVARIANT`

E_RUNLOOP_INVARIANT reports a transition whose new state fails the
loop's declared invariant. The checker decomposes the preservation
induction per arm; where the prover cannot decide an arm, the runtime
is the belt: every `ok` fold is evaluated against the invariant, and a
false result stops the run rather than continuing from a state the loop
promised it preserves. The diagnostic names the loop, the arm, and the
event.

Exit class: 4

Emitters:

#### `RunloopInvariant`

Message: runloop `{loop}` invariant violated after arm `{arm}` handled event `{event}`

Hints:

- the invariant is evaluated on the state after every `ok` transition
- the run stops here: the fold never continues from a state the loop promised it preserves
- fix the handler's reconstruction, or strengthen the arm's guard so that state cannot be built
- the checker's per-arm preservation row names the same obligation at check time

### `E_RUNLOOP_RUNTIME`

E_RUNLOOP_RUNTIME reports a runloop met by a runtime door (`run`,
`build`, `serve`) before the interpreter runtime lands (IT5-2). The
declaration is check-complete — every IT5-1c row is enforced — but it
has no execution semantics yet, so the doors refuse rather than pretend.
`check` remains the only green door in this batch.

Exit class: 2 (the run/serve doors refuse a runloop declaration rather than execute it)

Emitters:

#### `RunloopRuntime`

Message: runloop `{name}`: the interpreter runtime for runloops is not landed yet (IT5-2)

Hints:

- `belay check` is the only green door today: it validates every runloop row (IT5-1c)
- `run`, `build`, and `serve` refuse a runloop rather than execute a declaration with no runtime
- the runtime batch (IT5-2) lifts this refusal; use `belay check` until then

### `E_RUNLOOP_STATE_AUTHORITY`

E_RUNLOOP_STATE_AUTHORITY reports authority stored in the state type:
a Principal, capability, region value, or foreign/opaque handle, found
transitively. Replay re-mints identity per event; state is durable data.

Exit class: 2

Emitters:

#### `RunloopStateAuthority`

Message: runloop state `{state}` stores authority at `{path}`

Hints:

- state is durable data: records, enums, Int, String, Bool, List, Map
- authority (Principal, capabilities, regions, foreign handles) is per event, never stored
- mint identity from the event and thread it through the handler call

### `E_RUNLOOP_STATE_TYPE`

E_RUNLOOP_STATE_TYPE reports a state type that is not a declared
record/enum, or an arm/init result that is not `Result<S,E>` (init:
`S`). The state is one typed value threaded through the loop.

Exit class: 2

Emitters:

#### `RunloopStateType`

Message: invalid runloop state `{state}`: {msg}

Hints:

- the state is one declared record or enum over durable values
- every handler returns `Result<S, E>`; `init` returns `S`
- `ok(s')` is the transition; `err` leaves the state unchanged

### `E_RUNLOOP_UNMATCHED`

E_RUNLOOP_UNMATCHED reports an inbox enum variant with no arm. The
derived dispatch is a structural law (the route-law shape): an unmatched
event is a check-time error, never a runtime default branch.

Exit class: 2

Emitters:

#### `RunloopUnmatched`

Message: runloop inbox `{inbox}` has no arm for variant `{variant}`

Hints:

- the dispatch is total: exactly one arm per inbox variant
- add `when {inbox}.{variant}(...) -> <handler>(...)`
- declared variants: {strings.Join(declared, ", ")}

### `E_RUNLOOP_UNPINNED`

E_RUNLOOP_UNPINNED reports a runloop with no `pin` clause. The pin is
the committed replay record; without one the trace is invocation-scoped
and an agent can silently skip it. The refusal mirrors E_LOOP_UNBOUNDED:
the silent state is made visible and refused at the same check door.

Exit class: 2

Emitters:

#### `RunloopUnpinned`

Message: runloop `{loop}` declares no `pin` record

Hints:

- add `pin "<file>"` to the runloop header, next to the source
- the record is generated by `belay pin --update --events <trace>`
- a runloop without a committed replay record is refused at check, like an unbounded loop

### `E_RUNLOOP_WILDCARD`

E_RUNLOOP_WILDCARD reports an `else`/`_` arm. A wildcard hides a newly
added event from exhaustiveness, so every variant must be named.

Exit class: 2

Emitters:

#### `RunloopWildcard`

Message: runloop arm `{arm}` is a wildcard over inbox `{inbox}`

Hints:

- name every inbox variant; a wildcard hides a new event
- the arm set must equal the enum's variant set

### `E_RUNTIME`

ERuntime reports a dynamic failure in the gym: an unknown capability
method, a type error in a capability argument, a missing scratch file,
a call-depth overflow, or a similar execution-time fault. `belay run`
exits 4, distinct from the parse/check exit 2.

Exit class: 2 (a door's own refusal (an unmapped trace shape, a second runloop) is 2; a fault while the program executes is 4)

Emitters:

#### `BoundExceeded`

Message: LoopError.bound_exceeded: loop would run {itoa64(actual)} trips, exceeding at_most({itoa64(declared)})

Hints:

- the declared bound is a safety bound; exceeding it fails closed, it never truncates
- raise `at_most(N)` to cover the real trip count
- or make the range a collection loop, whose length is the bound

#### `Runtime`

Message: {msg}

Hints:

- (caller-supplied hints)

### `E_SCOPE`

EScope reports an unscoped row verb, a scope widening/escape, or a role
with no declared scope (M36b, rule R5/R6). M36a ships the stable code
and message surface only; the rule lands with scoped authority.

Exit class: 2

Emitters:

#### `Scope`

Message: {msg}

Hints:

- (caller-supplied hints)

### `E_SECRET_LEAK`

ESecretLeak reports a Secret value flowing outside a declared sink
(SE-1). A Secret is an opaque, restricted string: it may cross only the
sinks the world declares (credential parameters of Identity verify/bind,
trusted-foreign Secret<String> parameters). Rendering, logging, embedding
it in an error, or egressing it over an ordinary seam is refused at
construct time so the leak never reaches a build.

Exit class: 2

Emitters:

#### `SecretLeak`

Message: a Secret value flowed outside a declared sink: {what}

Hints:

- Secret values may flow only into declared sinks: the credential parameters of Identity.verify and Identity.bind, and trusted-foreign Secret<String> parameters
- secrets cannot be rendered, logged, embedded in errors, or egressed
- `{what}` reaches `{sink}`, which is not a declared sink

### `E_SECRET_MISSING`

ESecretMissing reports a world-declared secret with no provisioned value
(SE-1). The declaration is a claim about the deployment: at check time
every declared name must have a value the human provisioned, so a run
never discovers mid-flight that a credential was never set.

Exit class: 4 (the run door refuses before any body executes, so the refusal is the run's first output)

Emitters:

#### `SecretMissing`

Message: declared secret `{name}` has no provisioned value

Hints:

- ask the human to run `belay secrets set {name}`
- or remove `{name}` from the world's secrets list if it is not needed

### `E_SECRET_UNDECLARED`

ESecretUndeclared reports a secret name cited outside the world's
declared secret list (SE-1). Secrets are enumerated by the world decl;
an unlisted name is refused with a did-you-mean over the declared set
rather than silently provisioned.

Exit class: 2 (the checker refuses with 2; the runtime repeats the rule rather than trusting the front door (4))

Emitters:

#### `SecretUndeclared`

Message: secret `{name}` is not declared in the world

Hints:

- did you mean `{cand}`?
- declared secrets: {strings.Join(candidates, ", ")}
- declare the secret in the world's `secrets` list before citing it

### `E_SESSION`

ESession reports a session typestate violation: a state-changing route
with a read principal, a GET with a write principal, a public route
carrying a session or identity-bound capability, or a write on a read
scope (M36b). M36a ships the stable code and message surface only.

Exit class: 2

Emitters:

#### `SessionErr`

Message: {msg}

Hints:

- (caller-supplied hints)

### `E_TAINT`

ETaint reports a Tainted value flowing into a position that does not
accept taint: a Validated position, a plain type, or a capability
method argument with no taint-accepting signature. The flow is a
compile-time type error; there is no runtime check and no runtime
cost. The repair is the design: a trusted foreign whose declared
return type is the validated shape — the declaration is the trust
boundary, the foreign binary does the sanitizing out-of-process. No
in-language sanitize verb exists, and the bare `Validated(t)`
constructor is refused at run (flagged, not usable).

Exit class: 2

Emitters:

#### `BodyFieldTaint`

Message: body `{body}` field `{field}` is a clean `String`

Hints:

- JSON request strings are hostile by definition: declare the field `Tainted<String>`
- `{field}: Tainted<String>` keeps the taint until a trusted foreign sanitizes it: its declared return type is the trust boundary (no in-language validate verb exists; the bare `Validated(t)` constructor is refused at run)
- typed fields (`Int`, `Bool`) parse from the request and need no taint mark

#### `RouteParamTaint`

Message: route `{route}` parameter `{param}` is a clean `String`

Hints:

- request data is hostile by definition: declare it `Tainted<String>`
- `{param}: Tainted<String>` keeps the taint until a trusted foreign sanitizes it: its declared return type is the trust boundary (no in-language validate verb exists; the bare `Validated(t)` constructor is refused at run)
- typed request parameters (`Int`, `Bool`) parse from the request and need no taint mark

#### `TaintedFlow`

Message: tainted value flows into validated position: got `{got}`, want `{want}`

Hints:

- {fmt.Sprintf("tainted source at %d:%d (type `%s`)", sourceLine, sourceCol, got)}
- {fmt.Sprintf("sink expects `%s` at %d:%d", want, line, col)}
- no in-language sanitize verb exists: the taint boundary is a trusted foreign whose declared return type is the validated shape
- declare `foreign trusted ext.sanitize (raw: Tainted<String>) -> Validated<T>`; the declared return type is what makes the result trusted
- grant it in `.belay-audit` at the project root (`trusted ext.sanitize hash <sha256>`), wire it with `--foreign ext.sanitize=<binary>` at both check and run
- the foreign binary sanitizes out-of-process over line-delimited JSON on stdin/stdout; `cmd/foreign-demo` is the shipped fixture
- the bare `Validated(t)` constructor is refused at run (flagged, not usable): the trusted foreign's declared return type is the only door
- taint is static and costs nothing at runtime; the conversion is declared, never inferred

### `E_TYPE`

EType reports a known-vs-known type mismatch inside a body: the
expression's inferred type and the expected type are both concrete
and different.

Exit class: 2

Emitters:

#### `BodyFieldType`

Message: body `{body}` field `{field}` has type `{typ}`, which is not JSON-representable: {reason}

Hints:

- a body field is `Tainted<String>`, `Int`, `Bool`, `List<...>` of those, or a named body schema
- nest through a nominal `body` declaration, never an anonymous object
- {reason}

#### `BoundUnsatisfied`

Message: `{typ}` does not satisfy `{bound}`

Hints:

- a generic call must supply a concrete type that satisfies every bound of its type parameter
- satisfaction is declared, never inferred: add `impl {bound} for {typ} { ... }`
- `Int` and `String` already satisfy `Ordered` in Base

#### `CannotInferTypeArg`

Message: cannot infer type argument `{name}` for `{callee}`

Hints:

- v1 generic calls are inferred from argument TYPES; there is no expected-type-directed generic inference yet
- use the parameter in a value parameter so the argument determines it

#### `Construction`

Message: invalid construction of `{typ}`: {msg}

Hints:

- (caller-supplied hints)
- memberwise construction names every field: `{typ}(field: value, ...)`
- the struct declaration is the authority for field names and types

#### `EnumFieldAccess`

Message: `{typ}` is an enum and has no field `{field}`

Hints:

- `{typ}` is an enum: dispatch it to bind its payload
- declared cases: {joinComma(cases)}
- a capability call returns a value: bind it with `let`, then dispatch
- enum payloads are values inside their case, not fields on the enum

#### `HasGuardValue`

Message: `{recv}.has(.{field})` is a when-condition guard citation, not a value

Hints:

- `{recv}.has(.{field})` is a checker-proven citation, never evaluated into a comparison — presence is proven by the guard, not queried
- cite it as the when-condition: `when {recv}.has(.{field}) { ... {recv}.{field} ... }`
- (caller-supplied hints)

#### `IdentityType`

Message: {msg}

Hints:

- (caller-supplied hints)

#### `IntervalZeroDivisor`

Message: interval division by a divisor containing zero is refused

Hints:

- a divisor interval [lo, hi] with lo <= 0 <= hi has no v1 enclosure
- narrow the divisor so it does not straddle zero, or divide pointwise with Decimal
- zero-crossing division and the empty-interval proof are named follow-ups

#### `KeyedVerbNeedsKey`

Message: `{verb}` addresses `{schema}`, which declares no `key` field

Hints:

- mark the natural key: `rows {schema} { path: String key, ... }` — exactly one `key` field per rows schema
- `upsert_for` needs a key to conflict on; `row_for_key`/`delete_for_key` need one to select by
- the keyed verbs refuse a keyless table at check; there is no silent plain-insert fallback
- (caller-supplied hints)

#### `MethodForm`

Message: `{name}` is a built-in method, not a free function

Hints:

- `{name}` is a method — call it on the value: `v.{name}()` (receivers carrying `.{name}`: {joinComma(recvs)})
- the free built-in functions are `min` and `max`; every other built-in lives on its receiver

#### `NullableMarker`

Message: `{kind} {name}` declares the field `{field}` with a `?` marker, which has no meaning on a `{kind}` field

Hints:

- the `?` marker is a rows-schema surface: a nullable field is optional in the record literal (`{field}` may be omitted), and its absence is the key's omission on the wire
- a `{kind}` field is always present in every value — drop the marker, or move the shape to `rows {name}` if this is a table
- (caller-supplied hints)

#### `TypeMismatch`

Message: type mismatch: got {got}, want {want}

Hints:

- {fmt.Sprintf("got `%s` at %d:%d", got, line, col)}
- {fmt.Sprintf("want `%s` at %d:%d", want, wantLine, wantCol)}
- {fmt.Sprintf("change the expression to produce `%s`", want)}
- {fmt.Sprintf("or widen the declared type to include `%s`", got)}

#### `UnexecutableCondition`

Message: condition verb `{verb}` has no runtime definition

Hints:

- `{verb}` is a project composite (`verb ...`): the proof gate can use it, but the gym cannot execute it
- state the property as a `law`, or use a Base condition verb (is_positive, is_less_than, ...)
- or express the test as ordinary control flow

### `E_UNKNOWN`

EUnknown reports a claim the M3 proof gate could not decide. Unknown is
deliberately not a proof: untranslatable constructs, opaque verbs with a
satisfiable model, and solver timeouts all land here. The proof command
exits 3 for unknown claims, distinct from exit 2 for violations.

Exit class: 3

Emitters:

#### `Unknown`

Message: cannot decide claim: {claim}

Hints:

- {reason}
- the M3 fragment is conservative: untranslatable claims are never reported as proven
- reduce the claim to integer comparisons or keep it as a documented obligation

#### `UnknownOpaque`

Message: cannot decide claim: {claim}

Hints:

- {reason}
- this claim is opaque by design; `belay proof` will not decide it
- the cited verb is a modelling seam, not a defect: an uninterpreted predicate is the honest encoding

### `E_UNKNOWN_TYPE`

EUnknownType reports a type name in a signature that resolves to no
declared type, Base type, collection head, type parameter, interface,
or capability. An unknown type used to stay silently opaque; it is now a
declaration-time error with did-you-mean candidates, so a typo cannot
hide as an unconstrained type (M24).

Exit class: 2

Emitters:

#### `UnknownTypeName`

Message: unknown type: {name}

Hints:

- did you mean `{cand}`?
- declare it first: `type {name} { ... }` or `enum {name} { ... }`
- or use a Base type (`Int`, `String`, `Bool`, `Atom`, `Unit`, `List`, `Map`, `Result`, `LookupError`, `Row`, `FsNode`, `AuditEntry`)

### `E_UNMATCHED_WORD`

EUnmatchedWord reports a contract word that does not resolve to a
core verb, project composite, or pack verb. Hints carry did-you-mean
candidates and the two legal next moves.

Exit class: 2

Emitters:

#### `NonExposableExpose`

Message: module `{module}` cannot expose {kind} `{item}`

Hints:

- {why}
- remove `{item}` from the expose list

#### `UnimportedModule`

Message: module `{name}` is not imported

Hints:

- add `use {name}` above the declarations
- or `use {name} as alias` and qualify through the alias
- a qualified name reaches another module only through an import

#### `UnknownExpose`

Message: module `{module}` exposes `{item}`, but the file declares no such item

Hints:

- did you mean `{cand}`?
- exposable declarations in this module: {strings.Join(candidates, ", ")}
- only fn, type, and enum declarations are module-exposed
- routes are entry points, foreigns are project-scoped seams, and laws, verbs, and worlds are project-level

#### `UnknownModule`

Message: unknown module: {name}

Hints:

- did you mean `{cand}`?
- modules in this project: {strings.Join(candidates, ", ")}
- declare `module {name} exposing (...)` in a file named {name}.belay
- or check the import spelling; `use` imports a module, not a file path

#### `UnknownModuleItem`

Message: unknown name `{item}` in module `{module}`

Hints:

- did you mean `{cand}`?
- items in module `{module}`: {strings.Join(candidates, ", ")}
- the module header's expose list is the authority for cross-module names
- check the name, or declare it in the module

#### `UnknownPackItem`

Message: unknown name `{item}` in pack `{pack}` (alias `{alias}`)

Hints:

- did you mean `{cand}`?
- items exposed by pack `{pack}`: {strings.Join(candidates, ", ")}
- cite a pack item as `<alias>.<item>`; `{alias}` is this pack's alias
- a pack's items are reachable only through the alias, never by the owner/ident path

#### `UnmatchedSymbol`

Message: unknown symbol: {word}

Hints:

- did you mean `{cand}`?
- add it as a parameter, or bind it with `let` before use
- body symbols resolve to parameters and earlier `let` bindings only

#### `UnmatchedWord`

Message: unmatched contract word: {word}

Hints:

- did you mean `{cand}`?
- define a composite in VERBS.belay (free and ungated)
- or propose an atomic verb (gated on a proof method)

### `E_VERDICT_DRIFT`

EVerdictDrift reports that the kernel spec passed to `belay proof
--verdict` changed since its content hash was last recorded (M43/S2).
The spec is a trust input: the proof was reviewed against specific bytes,
so a changed spec invalidates that review. The gate refuses loudly and
requires an explicit re-review, which re-records the new hash. `proof`
exits 2, with the other gate refusals.

Exit class: 2

Emitters:

#### `VerdictDrift`

Message: kernel spec {path} changed since it was last recorded

Hints:

- recorded sha256: {recorded}
- current sha256:  {current}
- the kernel spec is a trust input; its content changed since the proof was reviewed
- re-review the proof against the new spec; a re-review re-records the hash

### `E_WORLD`

EWorld reports a capability-world defect (M18b): a capability a signature
needs is not provided by the target world, a world declaration names an
undeclared capability or interface, a world widens a capability's declared
authority, or a selected world is unknown or has no runtime. Worlds are
the deployment profile, so their defects are their own code.

Exit class: 2

Emitters:

#### `WorldDefect`

Message: {msg}

Hints:

- (caller-supplied hints)

#### `WorldMissingCapability`

Message: `{needed}` is not provided by world `{world}` (required by {where})

Hints:

- the target world decides which authority exists: a signature can only use what the world provides
- declare it in the world (`world {world} { capability {needed}: ... }`)
- or take a capability the world does provide
- capabilities in world `{world}`: {joinComma(provided)}

### `E_WORLD_DECLARED_IN_PACK`

EWorldDeclaredInPack reports a pack-admitted file declaring a `world`
(PK-3). Worlds are consumer-owned capability profiles: the consumer's
deployment choices stay outside the pack. A pack that ships a world is
refused rather than merged, strengthening D-P-4.

Exit class: 2

Emitters:

#### `WorldDeclaredInPack`

Message: pack {pack} declares world `{world}`

Hints:

- worlds are consumer-owned capability profiles: the consumer chooses the deployment
- a pack may declare capabilities and behaviors, never a world
- remove the `world` declaration from the pack, and let the consumer declare it

