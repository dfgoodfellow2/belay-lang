# The Belay work log

The project's milestone record: M1 through AUTH-1 (the first pack-with-foreign). The working record after that point continues in `.redteam/AUDITS.md` (the findings digest, updated per pass); this file is the history through AUTH-1 and is not backfilled beyond it. The front door is [README.md](../README.md).

# Belay

**Belay** (be-lay, the language, `belay-lang`) is a security-first,
agent-first programming language. The name is the climbing call that grants
permission because someone holds the rope: the language is that rope.
Constraints that hold, so agents climb harder.

**Start here:** [`docs/SKILLS.md`](SKILLS.md) — the agent's golden path to
a Belay backend, end to end; every snippet compiles, runs, and pins its named
errors.

**Or start with [`docs/TOUR.md`](TOUR.md)** — a working, pinned program
(the reading log) that exercises the language feature by feature: identity, a
sealed event set with an enum payload, sorted maps and sets, exact `Decimal`
arithmetic, the pinned runloop, proven and honestly-unproven claims, runtime
field guards, the collection family, and an identity-checked route with an
exact-capture body schema. The tour is the human on-ramp; `docs/GRAMMAR.md` is
the truth.

**Scaffold one:** `belay new <name>` emits the golden path — a checked, pinned,
runnable skeleton (a scoped CRUD resource, a pinned runloop, and a sample trace)
with the project manifest and its toolchain pin recorded at birth. The generator
checks its own output: if the skeleton is not check-green, the command exits
nonzero. The auth slice (login, revocation, remember-device) lives in the auth
pack `packs/belay/auth/`.

**Pairing with a frontend:** see [`docs/FRONTEND.md`](FRONTEND.md) — the
contract is the pair.

**Schema evolution is the deployment's:** [`docs/MIGRATIONS.md`](MIGRATIONS.md)
— ordered migrations + a manifest, backfills, re-run safety. The kernel reads
data; the deployment evolves schemas; a schema change is data, not code, so the
foreign's audit hash does not move.

This repository is the compiler. It implements the surface grammar and the
arcs recorded in `docs/GRAMMAR.md` through M44 and the RUN-1–RUN-4 run door:
the hand-rolled lexer and recursive-descent parser, the canonical
formatter, structured JSON diagnostics, a bidirectional body checker with
capability parameters and typed holes, a **proof gate** that compiles contracts
and central laws into verification conditions, sends SMT-LIB2 to the `z3` CLI
as a subprocess, and reports either a proof or a concrete counterexample, a
**tree-walking interpreter** (`belay run`) that executes bodies against the
**gym** — the demo capability profile with a virtual filesystem, a seeded
ScratchDb, a logical clock, seeded randomness, print, an audit log, typed
channels, a deterministic task scheduler, and (M28b) a **real-filesystem tier
confined to a world's declared `fs_root`s** — a
**claim runner** (`belay test`, M29) that evaluates laws against deterministic
concrete samples, replays the red-team corpus against pinned expectations, and
emits one structured verdict per test, a
**sandboxed foreign harness** that runs foreign binaries out of process with
OS-enforced bounds (`unshare -r -n` network namespaces, a Landlock filesystem
sandbox confined to the scratch directory, a per-call timeout), a **C backend** (`belay build`) that lowers the
same checked bodies to C, compiles them with the system C
compiler, and is **differential-tested to produce byte-identical output to the
interpreter** for the same seed, and the **cross-file contract checking** of
M4: N files load as one project with a shared symbol table, calls resolve
across files, callee capability parameters must be satisfied at the call site,
callee `requires` claims become caller obligations, and GET routes may not take
write-class capabilities, and the **taint tracking** of M8: `Tainted<T>` values
cannot flow into a `Validated<T>` or plain position without an explicit
sanitizing call, so injection and XSS become compile-time type errors with
**zero runtime cost**. Foreign results are `Tainted` by default; the audited
trusted tier returns clean values. M9a replaces `if`/`else` with one branch
idiom, **`when`**: a condition is a citation (a Bool verb or a Bool symbol),
and each branch assumes its condition — the **provability boost**. M9b adds
**dispatch over law-proven partitions** and the **`belay migrate`** rewrite
tool; `match` over sums is subsumed (a partition law's verbs are type
predicates), so the language has exactly one branch idiom. M10 adds **string
operations**: `++` concatenation at the additive tier (`+` stays Int-only),
type-directed methods on built-in values (`String.len/prefix/suffix/contains/
quote`, `Int.to_str`), UTF-8 **byte** semantics, and the **len-concat proof
rewrite** that makes length arithmetic over concatenations provable while the
string values themselves stay opaque to SMT. M11 writes the **SMT-LIB2 emitter
in Belay**: the text-assembly half of the proof gate is now a Belay program
(`testdata/selfhost/emitter.belay`), **differential-tested byte-identical** to
the Go renderer across every VC shape in the corpus, accepted unchanged by the
`z3` runner with the same verdicts and counterexamples, and carrying length
laws the M3 gate proves. M12 widens **law claims to carry terms**: a claim
operand uses the body term grammar (`+ - *`, unary `-`, `len(term)`, and `++`),
so the flagship central law `len_concat` states
`len(a ++ b) == len(a) + len(b)` and is **proven by construction** through the
same structural len-concat rewrite, with no function binding and no SMT search.
Nonlinear `var * var` terms stay honestly UNKNOWN on the fast path, and a law
that matches no function is PROVEN when every claim is fully translatable,
VACUOUS otherwise. M13 adds the **bitblast-retry tier**: `belay proof` retries
an UNKNOWN nonlinear or division claim over `(_ BitVec 64)`, where wrapping
arithmetic is a finite circuit. The two ring identities `a * b == b * a` and
`(a + b) * (a - b) == a * a - b * b` are **PROVEN** by bitblasting, while an
order claim such as `a*b == b*a implies a - 1 < a` is honestly **VIOLATED** at
`a = INT64_MIN` (order is not preserved by wraparound). M13 also pins `/` and
`%` to **Go truncation** everywhere (interpreter `/` `%`, C99 truncating
division, BV64 `bvsdiv`/`bvsrem`), unblocks the `divisible_by` Base condition
(`x % n == 0`), and documents the `INT64_MIN / -1` wrap: Go wraps to
`INT64_MIN` (remainder 0), and the C backend matches it. The knob is explicit:
`belay check` never bitblasts (fast build gate); `belay proof` does by default
(`--bitblast=false` disables).

M14a adds **user-defined types**: `type` struct declarations with field-level
claims (`balance: Int where balance >= 0`) and `taint` fields, `enum` sum
declarations with optional payloads, and memberwise construction
(`Account(owner: o, balance: n)`, `SessionState.authed(p)`). The centerpiece is
**construction checking**: every field claim is decided at the construction
site from the current context — branch assumptions from `when`, inlined `let`
terms, and field invariants that propagate through field access. A provable
claim is statically verified with **no runtime check**; an unprovable claim
records a **required runtime check** (an INFO `field_checks` item in
`belay check`; M14b inserts the guard in the interpreter and C backend); a claim
the context proves false is `E_CLAIM`. `dispatch` over an enum-typed subject
takes exhaustiveness from the declaration (no partition law required), and a
payload case binds its payload in the case body (`when authed(p) { ... }`).
`taint` fields are M8 sources: reading one yields `Tainted<T>` and flowing it
into a validated sink is `E_TAINT`. M14b adds the **runtime half**: struct
construction and field reads, immutable record update
(`{ acct | balance = acct.balance + deposit }`, re-checking only changed
fields' claims), enum construction and dispatch with payload binding, and
derived **structural equality** (records: same type and all fields equal;
enums: same type, case, and payload). The interpreter and C backend produce
byte-identical output for the same program and seed (differential-tested).

The field-check split is the parity subtlety: a claim the checker **proved**
emits **no runtime guard**; a claim recorded as an INFO `field_checks` item
emits the same `E_RUNTIME "field claim violated: <claim>"` guard in **both**
runtimes. So a construction inside `when is_positive(x)` runs clean with no
field-check path, while the same construction on an unconstrained value is
guarded at run time. `taint` remains static-only: runtime values are untagged
and the taint wrapper costs nothing at run time. An enum-typed dispatch must
name the enum as its label (`dispatch s on SessionState`); exhaustiveness is the
declaration, and a fallthrough is `E_RUNTIME "dispatch fell through — enum
violated?"`.

M15 adds **collections as values**: `List<T>` and `Map<K, V>` are first-class
types, written with the bracket family while braces stay blocks-only.
`[1, 2, 3]` is a list and `["apsis": 1]` is a map (a colon per pair is the
shape disambiguator; `[:]` is the empty map, `[]` the empty list). Collection
literals have **no self-inferred type**: the definition must supply one
(`let m: Map<String, Int> = ["apsis": 1]`), and a bare literal is `E_TYPE` with
the hint "collection literal requires a type — annotate the binding". Values in
literals are full expressions, so M7 operators compose inside them. The method
table grows parametrically: lists have `len/push/get/first/sum/count`, maps
have `get/set/len/keys/values`; `push` and `set` are **immutable** (they return
a new collection, like records), and bounds/lookup follow the division
precedent — rejected statically when a literal index against a known length
proves it wrong, otherwise an `E_RUNTIME` ("index out of bounds" / "key not
found"). **Maps are insertion-ordered** (parallel key/value arrays, not a hash),
so iteration and rendering are deterministic — the design's determinism pillar.
**Comprehensions** `[expr for x in xs where cond]` are the transformation syntax
that avoids higher-order functions: the `where` filter is a Bool **expression**
(M7 operators allowed; `<`/`<=` are the comparison surface — `>`/`>=` remain
absent), which is **data filtering, not control flow**, unlike a `when` branch
whose condition is a citation. A comprehension is the one collection expression
with a self-inferred type (`List<body type>`), because its source supplies the
element type. **Taint composes element-wise**: `List<Tainted<X>>` may not flow
into `List<X>`, a tainted element read is `Tainted<X>`, and the rule is
static-only — runtime collections carry no tags. The proof side gains the
**len-append rewrite**: `(xs.push(x)).len()` translates to
`(+ (len xs) 1)` by construction, the list mirror of len-concat, so
`testdata/proof_len_append.belay` is **PROVEN** with no axiom; a list/map
literal has its exact entry count, and non-length collection claims stay
honestly opaque/UNKNOWN.

M16 adds **`Result` and the error philosophy**. `Result<T, E>` is a **Base
enum**, available to every program without a declaration:
`enum Result<T, E> { ok(value: T), err(reason: E) }`. The error side is part of
the reviewed signature — `fn load(id: S) -> Result<Report, AuthError>` requires
`AuthError` to be a **declared enum** (`E_RESULT` otherwise), so an agent cannot
invent an undocumented failure mode. Generic enum checking is
**expected-type-directed with no inference**, exactly like a collection literal:
the binding, parameter, or return type supplies the arguments, and a bare
`Result.ok(x)` with no expected `Result<...>` is `E_TYPE` with the annotate
hint. Base type names (`Result`, `LookupError`) are **reserved**; a user
declaration that reuses one is `E_COLLISION`. The **crash/Result boundary** is
the philosophy, spec'd per operation: **law violations crash** — dispatch fell
through, a field claim broke, division by zero (the VC already assumes a
non-zero divisor), a checker-bypassed operator mismatch — because those mean a
law was broken or the checker was bypassed and are alarms, not values;
**expected, data-dependent failures are values** — so `xs.get(i)` out of
bounds, `m.get(k)` missing, and `xs.first()` on an empty list now return
`Result.err(LookupError.out_of_bounds | missing_key | empty)` in **both**
runtimes, where they previously crashed. `LookupError` is a Base error enum;
user errors are declared enums, and a nullary case is a value
(`AuthError.denied`). The one handling idiom is **dispatch**, in both
positions: statement dispatch
(`dispatch r on Result { when ok(v) { ... } when err(e) { ... } }` binds the
payload at its substituted type) and, since **M31**, the value form
`let label = dispatch kind on partition { ... }` / a trailing dispatch that is
the body's value. The **`?` operator** remains deferred (pending gym data);
with value-position dispatch a Result is either handled at a boundary or
propagated outward as a value, with no sentinel return.

M17 makes the strings section **ergonomic and provable**. **Interpolation**
(`"Hi $name, n=${n + 1}"`) parses into segments — not desugared, so canonical
form keeps the authored shape — and **evaluates as the `++` chain it denotes**:
a literal run contributes its exact byte length, a String part its own, and the
parts fold exactly as `++` does. The consequence is the headline: **lengths of
interpolated strings are proven by construction**, so
`let out = "$a$b"` satisfies `len(out) == a.len() + b.len()` and `"Hi $a!"`
satisfies `len(out) == a.len() + 4` — **PROVEN** by the same len-concat lemma,
with no axiom and no SMT string theory (the string values stay opaque). The one
honest limit: a **non-String** part renders at run time, and a rendered width is
unrelated to the value (`len(7)` is not `len("7")`), so such a part becomes an
opaque string with an uninterpreted length and a claim comparing it to the `Int`
is **UNKNOWN**, never falsely proven. Interpolation is typed as a concat chain:
a part must be displayable (Int, String, Bool, Atom, a declared record or enum;
`Validated<T>` passes through) and interpolation is a **taint sink** — a
`Tainted<T>` part is `E_TAINT`, because splicing untrusted data into a string is
exactly the injection path taint exists to close. **Multi-line literals**
(`"""` with Swift-style indentation stripping, no escapes or interpolation
inside in v1) serve structured text. The **method surface** extends the M10
type-directed table: `split(sep) -> List<String>`, `List<String>.join(sep) ->
String`, `trim()`, `replace(from, to)`, `starts_with(p)`, `ends_with(p)`, and
`upper()`/`lower()` (**ASCII-only**; UTF-8 case mapping is locale-dependent and
deferred). All of it is byte-level and **differential-pinned byte-identical**
against the C runtime, including UTF-8 bytes and `\$`. A literal dollar is
`\$`, and `belay migrate` escapes pre-interpolation literals mechanically.
**M17.5** is the readability demonstration, and it has **landed**: the
self-hosted SMT emitter was rewritten with interpolation and multi-line
literals, and its intermediate rows became a real `List<SmtRow>` (the M15.5
list upgrade the M11 note predicted). The wrappers now read as the SMT grammar
they emit — `"(assert $text)\n"` instead of a `++` recipe — the frame is a
`"""` block at its natural shape, and assembly is
`[line_of(r) for r in rs].join("")`, so the old per-row recursion and its
~250-row ceiling are gone. Output is **byte-identical** to the pre-rewrite
emitter and to `vc.SMT()`; the length laws prove (8 in the module, plus the 3
quantified laws), including a new multi-hole interpolation law the readable
form made natural to state.

M18a adds **capability interfaces**, the authority vocabulary the capability
model has been reaching for. An `interface` declares a method set whose
signatures carry the same contracts `fn` declarations do, and an explicit
`impl Interface for Type` says which concrete type supplies that authority —
satisfaction is never inferred, so merely having a method of the right name
does not grant power. An implementation must provide exactly the interface's
method set with canonical signatures, and **the interface's contracts become
the impl's obligations**: `belay proof` decides them, which is assume-guarantee
reasoning at the type level. A `capability Name: A, B` declaration binds a
head to its interface set, and that set is both the capability's authority and
its typed method surface: `db.row(1)` is a `Result<Row, LookupError>` because
`DbRead.row` declares it, so the M2-era opaque `Unknown` result is **retired for
declared heads** (M26 closes the undeclared `Capability`-suffixed seam: an unknown head
is `E_UNKNOWN_TYPE`, not an unchecked name-dispatched authority).
`E_NO_CAP` now names the **missing interface**, not an opaque head.
Read authority is declared too: an interface opts in with `read`, and
**GET-safety is structural** — every interface in a GET parameter's closure
must be declared `read`, deny by default. The M4 name heuristic (`Read`/`read`/
a standalone `ro` in the spelling) is **retired**: a head named
`FalseReadCapability` that declares `DbWrite` is `E_GET_SAFETY`, while a
`DbRead`-typed parameter passes because of the declaration, not the name. The
declared surface is deliberately v0: capability-method **arity** is checked but
argument **types** are not yet, because `Print.print` is value-polymorphic and
the language has no value-position `any` type; M18b closes that with declared
runtime tables and worlds.

M18a's design is a synthesis of five prior models. From **Dafny** it takes
contracts attached to interface methods, so an implementation inherits the
specification it must meet. From **Go** it takes small interfaces composed by
need (`DbWrite extends DbRead`, `FsWrite extends FsRead`) rather than deep
hierarchies. From **WASI worlds** it takes the preview of a capability as a
named set of imports: a `capability` head is the world and its interface set
is the import surface. From **Erlang behaviours** it takes explicit
registration: an `impl` is a `-behaviour` declaration, and the checker verifies
the callback set and signatures. From **Pony** it takes authority-on-the-type:
capabilities are ordinary types, and what a value may do is visible in its type
rather than in ambient runtime permission.

M18b adds **worlds**: named capability profiles, the WASI idea made concrete.
A `world NAME { capability Head: Iface, ... }` declaration says which
capabilities exist in a deployment and what authority each one provides there.
The **same interface declarations** are shared by every world, and a world may
only **narrow** a capability's declared interface set, never widen it — so
"same world, less permissions" becomes literal: the same interfaces, safer
implementations. `demo` is the Base world and the default: the gym's profile,
where `DbCapability` provides only `DbRead` (read-only **as declared** — the
scoped write verbs landed later, 2026-12-19, and ride the db head
structurally, so the write authority is the principal's write bit, not the
world's set; see GRAMMAR § RUN-3), the
virtual filesystem provides both halves, and `NetCapability` **does not exist**.
A production world such as `apsis` is declared by the project and selected with
`--world apsis`: a world that declares `fs_root` directories has a runtime
(and `belay serve` can serve it), while a rootless project world stays
check-time only. A capability or interface a signature needs but the
target world does not provide is `E_WORLD` at the parameter, so "no network in
the demo realm" is a declaration-time fact rather than a runtime surprise.

Worlds govern **declared** authority. M26 closes the undeclared `Capability`-suffixed
legacy boundary: an unknown head is `E_UNKNOWN_TYPE` at declaration and is not
name-dispatched, because there is no declaration for a world to profile or for
the gym to bind. Dispatch itself moves to the declared tables: a capability's
gym family comes from the interfaces it
declares (`DbRead` -> the db family), so an interface-typed parameter
(`fn main(db: DbRead)`) binds and runs, and the interpreter, the C backend, and
the checker read the same tables. `Gym.VerifyWorld` machine-checks the demo
world's conformance claim: every method the declared interfaces require must
exist in the family that backs the capability, so the ScratchDb's read surface
is checked, not asserted.

M19 adds **modules and visibility**. A file may begin with
`module NAME exposing (item, ...)`, which names the file's namespace and the
items other modules may cite; `use NAME` (or `use NAME as ALIAS`) imports a
module, and a cross-module reference carries its provenance in the name:
`users.balance_of(...)`. Visibility has two states — **exposed** and
**private** — and the rule is monotone: appending a name to the expose list is
free, while narrowing it is a reviewed diff (the review sees the expose-list
change; the compiler does not gate it). Exposure is enforced **cross-module
only**: inside its own module every declaration is file-visible, so a module
may even self-qualify a private call. A file without a header is an **implicit
legacy module** named by its basename that exposes everything — the M1–M19
back-compat boundary, exactly like the undeclared-capability relaxation.
Qualification is Go-style and requires an import; foreigns, routes, laws,
verbs, and worlds are not module items (routes are entry points, foreigns are
project-scoped seams, the rest are project-level vocabulary). Modules add
**visibility and provenance, not a second declaration dictionary**: the project
keeps one shared name table, so a duplicate item name across modules is still
`E_COLLISION`. Unqualified cross-module type references also remain allowed in
M19 (the type-reference limitation; qualified type and enum construction is
supported).

M20 adds **parametric verbs and functions**. A `fn` or `verb` may declare
inline type parameters with bounds: `fn sort<T: Ordered>(xs: List<T>) ->
List<T>`. Bounds are **the interface system**, not a second constraint
language: a type parameter is an abstract-but-bounded type, and a call site
must supply a concrete type with an explicit `impl` of every bound
(`Satisfies` from M18a). The body is checked **once** with the parameter
abstract — the Dafny model, where one check covers every instantiation — and
its contracts are proven once **for every T that satisfies the bound**, using
the interface's own contracts as quantified assumptions. `Ordered` is the first
Base **value-type** interface: it pins what `<` means (`<` on an `Ordered T` is
the implementor's `less`) and states the three strict-order laws that every
implementor proves at its impl sites (`!less(a,a)`, transitivity, and
asymmetry). Base ships `impl Ordered for Int` (int64 order) and
`impl Ordered for String` (byte order), and `<`/`<=` are defined over both.
The **C backend monomorphizes**: each used type combination becomes its own C
function (`fn_sort__Int`, `fn_sort__String`), call sites are rewritten to the
concrete name, and an unused combination emits nothing — the C model, with no
runtime tables. The interpreter erases the type at run time (values are tagged)
and the checker's generic proof covers the behavior.

M22 is the **soundness arc**: the red-team panel's five root-caused criticals
are fixed, and every attacker fixture is a regression test. The fixes are
structural, not cosmetic. **Taint propagates through access**: a field or method
read on a `Tainted<T>` is itself tainted (`Tainted<FieldType>` /
`Tainted<Unknown>`), capability arguments are flow-checked against their
declared interface parameter types, and interpolating a record with a `taint`
field is `E_TAINT` — `input.trim()` and `fs.write(tainted)` then `fs.read` can
no longer launder. **The fast Int proof path is conditional on no overflow**: every
`+ - *` that can wrap adds a range guard, and a claim is PROVEN only when the
guard is entailed by the assumptions (`successor(n) ensures result > n` is now
honestly UNKNOWN, while the bitblast tier remains the complete-for-wrapping
backstop); the field-claim interval prover likewise refuses overflow-possible
terms and records a runtime `FieldCheck`. **`foreign trusted` requires a
system-signed audit grant** recorded in `.belay-audit` (the file is transport,
not authority); source alone cannot confer trust, and
`--allow-unaudited-trusted` is the documented escape (the flag only selects a
grant pre-authorized in `.belay-policy`, itself transport for a system-signed,
environment-injected grant — S2, M41 alignment).
**`len` on a map literal with duplicate keys is honest** (uninterpreted, never
the entry count). And **`belay check` runs the z3-free decidable fragment**:
a conservative interval prover decides linear contract claims (proven / violated
/ unproven as structured, non-fatal items), so a provably false contract is no
longer silently green — `check` teaches, `proof` enforces. `fs.read` and
`db.row` return `Result<_, LookupError>` instead of crashing, narrowing the
remaining `E_RUNTIME` set to the law-breakage set (div-by-zero, field-claim
violation, dispatch fallthrough).

M23 is the **tooling arc**: the two language promises agents rely on are now
enforced. **Unmatched contract words are errors.** Every citation in a
`requires`/`ensures` line and every `when`/dispatch-partition word resolves
against one candidate set — the Base condition verbs, the core opaque
vocabulary (`syntax.CoreContractVerbs`: `live`, `precedes`,
`provenance_chain`, `scoped_to`, `redacts`, `within_local_transport`, `pins`),
the `smt.*` pack, declared interfaces and their methods, and in-scope
composites and partition verbs. A word matching nothing is `E_UNMATCHED_WORD`
with did-you-mean candidates (for example `ensures is_positve(n)` suggests
`is_positive`), instead of silently becoming an opaque predicate and degrading
the proof gate to an unexplained UNKNOWN. Declared-but-opaque verbs keep the
opaque-Bool seam; only a miss is an error. **`belay migrate` handles modern
files.** Proposed verbs are inserted after leading comments and the M19
`module`/`use` header, dotted operands are split into legal slugged parameters
(`r.balance` -> `r_balance`) while call sites keep the path, top-level comments
survive (a no-op file is returned byte-for-byte), a `$` is escaped only when it
cannot start interpolation, and slug collisions with different guards get
distinct names. The generic proposal's ensures line is a non-self-citing
REVIEW stub (`ensures is_equal(0, 0)` plus `# REVIEW:`), because the contract
DAG forbids self-citation — migrating a legacy fixture now round-trips through
`belay check`.

M24 is the **cleanup batch**: every spec-review item that survived M22/M23 is
fixed, or verified and recorded. The claim parser now **right-associates
`implies`** like the pinned table and the body parser, so `belay fmt` no longer
flips the grouping and the proof verdict of a right-nested claim. **`Ordered`
is a value-type interface**, not authority: an `Ordered`-typed parameter is not
world-governed, records no capability effect, and is not GET-authority, while
ordinary interfaces remain authority-shaped. **Worlds narrow by closure**, so
`capability Store: DbWrite` may be provided as `Store: DbRead` (the reverse is
`E_WORLD`). **Signature type names resolve** with a documented two-tier rule:
an unapplied unknown head is `E_UNKNOWN_TYPE` with did-you-mean candidates, an
applied unknown head is a legal opaque type scheme (`Principal<Student>`), and
a known head resolves its arguments (`List<Ghost>` errors); `Row`, `FsNode`,
`AuditEntry`, and `Unit` join the reserved Base types. Type-parameter **bounds**
are resolved at the declaration site, so an uncalled generic cannot carry a
meaningless bound. **Named arguments are enforced** against declared parameter
names (`E_NAMED_ARG`) for Base condition verbs, composites, and interface
methods, with opaque core verbs and `smt.*` exempt. The implicit **`T`
self-type convention is Base-only**. Finally, the SMT emitter's **length laws
are central laws proven by construction**: eight `ensures` on the emitter
functions plus two quantified laws, all PROVEN with no UNKNOWN — the M12 + M15
+ M17 arcs composing.

M25 closes the last recorded M9a limitation: **Base condition verbs are
value-position Bool expressions.** `let ok = is_positive(n)` used to check as
an unknown call and fail at run time; the same Base table now types it `Bool`
in the checker and evaluates it with the citation semantics in both the
interpreter and the C backend. Arity and argument sorts are `E_TYPE`, and
labels follow the M24 named-argument rule positionally (the label at argument
`i` must be the verb's declared name at `i`, exactly as citations do). The
conversion is deliberately **Base-only**: a project verb has no runtime
definition, so it stays citation-only. The other half of the milestone is a
verification rather than a new mechanism: **capability methods already work in
value position** — a let-bound `Result`, a call argument, an interpolated
part, and a returned capability call all keep the interface's declared return
type and still record their effect — so M25 pins that behavior across check,
run, and C instead of changing it. Branch extraction was
**dispatch-statement** at M25; **M31 adds the value form** (dispatch is an
atom, and a returned/let-bound dispatch yields the taken branch's value), while
the statement form keeps discarding branch values. The one precision gap the
recon found is closed too: a field read on a
known enum (`db.row(2).name`) is now a check-time `E_TYPE` with a dispatch
hint, instead of a green check followed by a run-time surprise.

M26 is the **wave-2 fix arc**: the red-team pass-2 corpus (six independent
lineages — security, spec, design — around 94 static findings, all verified
before fixing) closed the authority, proof, taint, and trust seams that survived
M22–M25. It lands in four batches:

- **Interfaces and authority.** An impl's obligation is the **union of every
  contract** declared by any interface in the composed closure that declares the
  method (child-first, compound M20 laws included), not the alphabetically first
  declaration — renaming an interface can no longer change which promise binds.
  `ProveImplLaws` resolves against the **project** authority table, so a user
  interface's compound law is discharged or counterexampled, never silently
  dropped. A base primitive (`Int`/`String`/`Bool`) can no longer implement a
  non-value authority interface (`impl DbRead for Int` is `E_INTERFACE` at the
  declaration), composed signature conflicts are `E_INTERFACE`, and
  user-interface method labels are checked (`E_NAMED_ARG`, with an explicit
  ambiguity diagnostic instead of a silent skip).
- **The proof gate and check.** Program-scoped `law`s join the z3-free advisory
  prover, so `belay check` never reports a false law as silently green. Unary
  negation carries the int64 range guard (`requires n < 0; ensures -n > 0` is
  UNKNOWN, never falsely PROVEN at `INT64_MIN`). `belay proof` exits `3` for a
  vacuous law unless `--allow-vacuous`. A dispatch subject's type must equal the
  law's quantifier type (`E_DISPATCH`), and a partition verb must accept it.
- **Taint, capability, and crash.** Undeclared `Capability`-suffixed heads are
  `E_UNKNOWN_TYPE` and the gym binds only declared heads; `Print` reuses the
  deep `taintCarrier` check, so records with taint fields and enums carrying
  `Tainted` payloads are `E_TAINT`; an unannotated route may not launder taint
  across its boundary; record update re-checks sibling-dependent invariants in
  the checker, interpreter, and C backend; `NotExpr` field claims are enforced
  at run time with a **fail-closed** error for any unsupported recorded
  obligation; fn/route/foreign calls are arity-checked at check time; and a
  `when` citing a declared-but-unexecutable composite is a check-time `E_TYPE`.
- **Trust and docs.** `.belay-audit` grants now pin the audited declaration's
  **content hash** (SHA-256 of its canonical text), not just its name, so
  auditing one declaration does not trust another; `--allow-unaudited-trusted`
  remains the explicit escape. The **foreign** sandbox is now OS-confined
  (M32): a Landlock ruleset grants only the scratch directory read/write and the
  runtime read/execute, so an absolute host path is denied by the kernel and the
  old `fs=scratch` line is replaced by `fs=landlock (scratch-only)` (or the
  loud cwd-only fallback when the kernel lacks Landlock). The gym's capability
  fs tier is a separate boundary: M28b/M32 make it declared-root-confined and
  openat2-resolved, with hard links and special nodes failing closed. A
  ten-item doc-drift sweep reconciles GRAMMAR,
  `builtins`, and README with the code.

## M27 typed channels

M27 is the first slice of the **concurrency substrate** (Tier 3): a typed
channel and the capability verbs that operate on it. It is deliberately the
substrate, not OTP — type, verbs, runtime behavior, error values, and a proven
law, with real concurrency deferred to M28.

- **The type.** `chan<T>` is an applied Base type constructor, following the
  `Result<T, E>` / `List<T>` pattern. Because `chan` is a *known* Base head,
  `chan<Ghost>` resolves its argument and is `E_UNKNOWN_TYPE` (S1);
  an unknown applied scheme (`Principal<Student>`) stays opaque as before. A
  bare `chan` is the element-unresolved form a `new` call returns.
- **The verbs.** Four Base capability interfaces ship in the Base position and
  bind to the `chan` runtime family: `ChanMake.new(capacity: Int) -> chan`,
  `ChanSend.send(ch, value) -> Result<Unit, ChanError>`,
  `ChanRecv.recv(ch) -> Result<T, ChanError>`, and
  `ChanClose.close(ch) -> Result<Unit, ChanError>`. `ChanCapability` names the
  composed set, and the `demo` world provides it.
- **Structural typing (the v1 exception).** `InterfaceDecl` has no type
  parameters, so a truly generic `send(ch: chan<T>, value: T)` cannot be
  declared. The checker types the four channel verbs from the *receiver's*
  `chan<Element>` text instead. This gives the exact element type at every
  callsite — which is what makes the taint sink precise — without adding
  general inference. `new` is the one expected-type-directed rule: the
  annotation (or parameter/return type) supplies the element.
- **Errors are values.** `ChanError` is a Base enum with `closed`, `full`, and
  `empty`. `send` reports `full` when the buffer is at capacity and `closed`
  after close; `recv` drains buffered values first, then reports `closed` (this
  is the no-lost-messages guarantee) or `empty` on a live empty channel.
  `close` is **idempotent** (`Result.ok(Unit)`), because a cleanup retry is not
  a data-loss event. `new(capacity)` with `capacity < 0` is `E_RUNTIME`;
  `capacity == 0` became the unbuffered rendezvous in M28a.
- **Taint through channels.** `send` checks the value against the channel's
  element by the M26 flow rule: a `Tainted<String>` into a `chan<String>` is
  `E_TAINT` at the capability sink. `chan<Tainted<String>>` is an honest type:
  a tainted value is accepted and `recv` returns the tainted wrapper, so the
  sanitizer rules still apply.
- **The law.** `testdata/chan_roundtrip.belay` states
  `chan_roundtrip(x, cap, channels) requires cap >= 1 ensures result == x` and
  is **PROVEN** by the gate. The channel operations are real (create, send,
  recv), but the M27 proof fragment has no channel theory: the proof covers the
  helper's value contract, while FIFO ordering and the `full`/`empty`/`closed`
  outcomes are runtime-tested. The fixture says so; it is not dressed up as a
  delivery proof.

**Three deliberate v1 constraints.** (1) **Spawn landed in M28a**: a buffered
channel remains a sequential FIFO whose `full`/`empty` outcomes are values,
while the rendezvous (`capacity 0`) suspends and resumes tasks (see the M28a
section). (2) **C is boundary-rejected**: `belay build` returns `E_BUILD`
"channels are interpreter-only at M27" rather than emitting C with different
semantics. (3) **An explicit annotation is required**: `new` returns an
element-unresolved `chan`, and a send/recv on it fails closed with the annotate
repair, so the element type (and therefore taint) is never inferred away.

## M28a deterministic concurrency: the seeded scheduler

M28a turns the M27 channel substrate into a **concurrency model**. The gym is
still a single-threaded Go program: concurrency is simulated, and simulated
concurrency is what makes it testable. The same program and the same seed
always produce the same execution, byte for byte.

- **Tasks are named, not closures.** v1 has no fn values, so the honest shape is
  `spawn("worker", args...)`: the first argument is a **string literal** naming
  a same-file `fn`, and the remaining arguments are bound positionally to that
  function's declared parameters. The checker resolves the literal's *content*
  to the declaration and type-checks every argument against it (S2:
  content, not spelling, earns the dispatch) — which is how a task can receive
  a `ChanCapability` or a `chan<Int>`, and therefore how it gets a channel
  without global state. A computed name, an unknown name, a route, a generic
  task, or a cross-file task is `E_TYPE` at check time; there is no dynamic
  spawn.
- **The scheduler: run to completion, except at a rendezvous.** A started task
  runs until it returns, fails, or blocks on an **unbuffered** channel
  operation. It is never preempted at an arbitrary step. When it blocks, its Go
  call stack stays alive and it **pumps** ready tasks until its rendezvous can
  complete; suspension is that nesting, not a saved continuation.
- **The determinism rule.** `spawn` appends the task to a FIFO ready queue and
  does not preempt. With one ready task the scheduler takes it; with several it
  draws an index from a scheduler stream seeded from the run seed (a *separate*
  PCG stream from `random`, so scheduling and program randomness never perturb
  each other). Pick order is the only seeded choice, so the same program+seed
  reproduces exactly and different seeds may interleave differently.
- **Unbuffered rendezvous.** `channels.new(0)` is legal now: `send` hands the
  value to a parked receiver, or parks and pumps; `recv` takes a parked
  sender's value, or parks and pumps. Waiters are FIFO per channel and
  direction; a blocked task resumes **after** the pump that satisfied it
  unwinds; `close` wakes every waiter with `ChanError.closed`, so a close is
  never a silent drop. Buffered channels keep M27's value-shaped outcomes:
  `full` and `empty` are results, not suspensions.
- **A crash is a value; a hidden crash is not.** `poll(t) -> TaskStatus` is both
  the lifecycle read and the deterministic **join**: it runs ready tasks until
  the target settles. `TaskStatus` is `running`, `ok`, or
  `crashed(reason: String)`. A task failure is never interpreter death. But a
  crash nobody polled would be a silently lost failure, so the end of a run
  fails closed with `E_RUNTIME` naming the task and its reason. A run with
  nothing runnable and everything blocked is `E_DEADLOCK`, not a hang.
- **Fuel is shared.** Ticks are charged across tasks against one budget; fuel
  exhaustion is a run failure, not a task crash value.
- **After `main` returns, the run drains.** Every spawned task runs to
  completion before the run reports the main task's value.

**Proof status (honest).** `chan_roundtrip` remains PROVEN as a value contract.
A channel-aware VC is **deferred**: the proof fragment translates claim
expressions, not executed body effects, and has no sequence theory, so
"recv(send(x)) == x" cannot be derived there today. The delivery axioms are
declared, not encoded: **a send appends to the channel's abstract sequence, a
recv pops its head, and a delivered value is never lost**. They are pinned by
the interpreter tests; encoding them in SMT is deferred with the
real-concurrency work.

**Real vs deferred.** What is real: the types, the verbs, the scheduler, the
rendezvous, the status values, and the proofs that exist. What is deferred: real
threads; **M28b** lands the real-fs tier (declared-root confinement and the
`--fs-real` grant). `belay build` refuses task programs with `E_BUILD` ("tasks
are interpreter-only at M28a"), exactly as it refuses channels.

## M28b real-fs worlds: declared-root confinement

M28b adds the first **real-filesystem tier** without changing the default. The
gym's virtual scratch filesystem is still what every existing program gets, byte
for byte. A world can now declare filesystem **roots**, and a run can be granted
real host I/O that is structurally confined to them.

- **The declaration.** A world body accepts `fs_root: "path"` entries beside its
  `capability` entries:

  ```belay
  world local {
    fs_root: "./data"
    capability FsCapability: FsRead, FsWrite
  }
  ```

  Roots are **content-checked at load** (S2): resolved relative to the
  source file, symlink-resolved, and required to be an existing directory. A bad
  root is `E_WORLD` in both tiers. The first root is the **primary** root.
- **The two tiers.** `belay run --world local prog.belay` runs the world in the
  sandbox: roots are checked, but all fs I/O stays virtual. Adding `--fs-real`
  is the **human grant**: the same fs verbs hit the host, confined to the
  declared roots. `--fs-real` without a root-declaring world is `E_WORLD`; a
  project world with no roots is still check-time only (`apsis` keeps its
  refusal). The same program produces the same values in both tiers.
- **Structural confinement.** Relative paths resolve against the primary root
  and may not climb out with `..`. An absolute path already inside a declared
  root is used as a host path. Any other absolute path is the sandbox's virtual
  `/...` form and is rebased into the primary root, so `/notes/r.txt` becomes
  `<root>/notes/r.txt` and `/etc/passwd` becomes `<root>/etc/passwd` — it can
  never name the host's `/etc/passwd`. Symlinks are resolved and must land
  inside a root; writes resolve the deepest existing ancestor before creating
  parents, then re-check.
- **The wave-2 hole, closed for the gym.** The absolute-path escape that the
  wave-2 audit found is gone from the capability fs tier: an absolute path is
  either inside a declared root or is interpreted inside one. M32 layers
  `openat2` + `RESOLVE_IN_ROOT` beneath these checks and fails closed on
  multiply-linked files and special nodes, so the boundary is inode-aware, not
  just lexical. This is a **different boundary** from the foreign harness,
  which since M32 is OS-confined to its own scratch dir by Landlock; the docs
  state both precisely rather than generalizing one into the other.
- **Failure model.** Reads are lookups: a confined or missing path is
  `Result.err(LookupError.missing)`, `exists` is `false`, `list` is empty.
  Writes and deletes have no `Result` return, so a denied path is a new
  `E_FS_CONFINE` diagnostic (a missing in-root delete stays `E_RUNTIME`).
- **Interpreter-only.** `belay build` refuses an `fs_root` world with `E_BUILD`
  ("real-fs worlds are interpreter-only at M28b"): the C runtime's fs is not
  root-confined, so emitting it would widen the program's authority.

What remains after M28b: real threads and the OS-backed production boundary
and wave-3 hardening.

## M29 `belay test`: laws as tests, the corpus runner

M29 closes the CI story. The project already had two gates — `belay check`
(fast, z3-free) and `belay proof` (sound, solver-backed) — but no single command
that executes the claims and the security corpus and reports one machine
readable result. `belay test` is that command.

- **Three test kinds, one outcome shape.** Every record is
  `{name, kind, verdict, reason}` with `kind` in `law | claim | corpus` and
  `verdict` in `pass | fail | unproven | unsampleable` (M30 adds `sampled`).
  The summary is one JSON
  document on stdout: `{seed, tests: [...], counts: {pass, fail, sampled,
  unproven, unsampleable, total}}`. Exit 0 means no `fail`; exit 1 means at
  least one.
  `unproven` and `unsampleable` are explicit outcomes, not failures: they say
  what the gate cannot decide rather than hiding it (S1).
- **Laws are executed against concrete inputs.** For each central law,
  `belay test` binds the quantifier variables to a small deterministic domain
  (`-2..2` plus the int64 boundaries `MinInt64`, `MinInt64+1`,
  `MaxInt64-1`, `MaxInt64`) and evaluates the claim with the interpreter's own
  evaluator — the same `+ - *`/comparison/`and or implies not` fragment the
  runtime field guards use. A sample that falsifies the claim is a genuine
  counterexample and fails the test. Boundary values are deliberate: `a - 1 <
  a` fails at `MinInt64` under wrapping, which a small-numbers sampler misses.
  Multiple quantifiers use the full Cartesian product when it fits the
  256-sample budget; beyond that, a boundary sweep per variable plus a
  seed-derived deterministic fill stays bounded and reproducible.
- **The limitation is stated, not papered over.** Sampling can refute a
  universal law (sound) but a passing sample is **evidence, not a proof**. At
  M29 a passing sample was recorded `pass`; M30 renames that verdict to
  `sampled` so it never counts as a decided success. A
  law outside the honest fragment — a non-Int quantifier (`Route<StudentData>`,
  `AuditEvent`, `String`) or a claim that calls a predicate (`divisible_by`,
  `requires_identity_binding`) — is recorded `unsampleable` with the reason.
  `belay proof` remains the enforcing gate.
- **Contract claims reuse `check`'s semantics.** `ensures` and law claims from
  the z3-free prover become tests: `proven` → `pass`, `violated` → `fail`,
  `unproven` → `unproven` (non-fatal). This is the same advisory boundary
  `belay check` already documents: the fast gate teaches, the proof gate
  enforces.
- **The corpus is content-anchored.** Each fixture in `testdata/redteam/` has a
  sidecar `name.belay.expect` with `{"tool": "check|proof|run", "expect":
  "ok|E_CODE"}` (S2: the expectation is explicit content, not a naming
  convention). The runner executes the chosen gate in-process, extracts the
  first diagnostic code, and compares it. A missing or orphaned sidecar is a
  failure, not a skip. For `run` entries the fixture is executed twice at the
  pinned seed and any divergence is a determinism failure — which is how the
  concurrency control fixture pins M28a's scheduler.
- **`--seed`** defaults to the fixed value `1` so CI is reproducible;
  `--seed N` explores a different sample slice and scheduler interleaving. The
  seed is printed in the summary, so a failing run can be replayed exactly.
- **A generation-pass finding: `check` and `run` disagree.** Generating the
  corpus surfaced `w2_h01_control_no_impl.belay`, which `belay check` rejects
  with `E_NO_CAP` (the route passes an `Int` where `DbRead` is required) while
  `belay run` exits 0. `run` performs the body check but does not consume the
  same-file call-requirement obligations that `check` does. The corpus pins the
  check behavior (`E_NO_CAP`); the divergence is recorded here honestly and is
  a candidate for a later hardening pass, not silently blessed.

**Real vs deferred.** Real: the runner, the sampler domain and evaluator reuse,
the three test kinds, the sidecar corpus and its generation pass, the
determinism check, and structured verdicts with nonzero exit. Deferred:
sampling *as proof* (never — `belay proof` is the proof gate), non-Int sampled
domains (strings/records/routes), and property-based input generation beyond
the bounded deterministic domain.

What remains after M29: wave-3 hardening (six subagent runs).

## M30 the wave-3 fix arc: one gate, three doors

The wave-3 red team ran six independent lineages (26 findings: 2 critical, 6
high). M30 closes every one. The through-line was **agreement**: `belay check`,
`belay run`, and `belay test` must accept and reject the same programs, and the
audit trust root must be a property of the project, not of the caller's working
directory.

- **One gate, three doors.** `cmd/belay/gate.go` defines a single
  `gateProject`: the project loader (declaration collisions, GET-safety,
  duplicate impls, reserved/duplicate worlds, cross-file call requirements) plus
  the z3-free contract audit and the solver-backed call obligations, with only
  DEFINITE violations folded into errors. `belay check`, `belay run`, and
  `belay test` all consume it; `run` gates **before** `LoadInWorld`, so a
  check-rejected program exits 2 and never executes; `test` gates before
  sampling. The obligation surface also learned two new edges:
  interface-method contracts (`belay check`'s dispatch now audits
  `InterfaceDecl`) and impl-method contracts (the M26 union, audited with the
  impl body in scope). Spawn is a call edge: `spawn("task", args...)` records
  the callee's `requires` as an obligation at the spawn site (`Call.ArgOffset`
  skips the task-name literal), closing the alternate-call boundary bypass.
  Contract **operands** (not just cited words) resolve against the enclosing
  declaration's parameters and body locals; an unbound head is
  `E_UNMATCHED_WORD` with did-you-mean, and `belay migrate` now emits guards in
  the sanitized parameter spelling (`is_less_than(r_balance, n)`).
- **The doors agreement table.** The wave-3 family lives in
  `testdata/redteam/` as `w3_*` fixtures with sidecars, and
  `TestWave3FourDoorsAgree` pins that each rejects at every door (M30's three,
  plus the `build` door added by M40/F4):

  | Family | First code | check | run | test | build |
  |---|---|---|---|---|---|
  | call/route capability (`w3_no_cap_*`) | `E_NO_CAP` | 2 | 2 | 1 | 2 |
  | spawn precondition (`w3_spawn_requires`) | `E_COUNTEREXAMPLE` | 2 | 2 | 1 | 2 |
  | duplicate declaration (`w3_dup_*`) | `E_COLLISION` | 2 | 2 | 1 | 2 |
  | call requirement (`w3_call_requires`) | `E_COUNTEREXAMPLE` | 2 | 2 | 1 | 2 |
  | GET write route (`w3_get_safety`) | `E_GET_SAFETY` | 2 | 2 | 1 | 2 |
  | reserved world (`w3_world_reserved*`) | `E_COLLISION` | 2 | 2 | 1 | 2 |
  | absent capability (`w3_net_world`) | `E_WORLD` | 2 | 2 | 1 | 2 |
  | interface/impl obligation (`w3_iface_violated`, `w3_impl_violated`) | `E_COUNTEREXAMPLE` | 2 | 2 | 1 | 2 |
  | stale migrated guard (`w3_mig_dotted_stale`) | `E_UNMATCHED_WORD` | 2 | 2 | 1 | 2 |

  The build column is exit 2 with **no binary emitted**: the gate rejects
  before lowering, so no compiler is needed and a rejected program cannot leave
  a stale output behind.

  The positive controls (`w3_impl_provable`, correctly migrated `w3_mig_dotted`)
  prove the gate does not over-reject.
- **A canonical, repository-bounded grant root.** `check/audit.go`'s
  `ResolveAuditConfig` walks UP from the source file, bounded by the repository
  root (the nearest `.git`), and uses the **nearest** `.belay-audit` inside
  that boundary; the source's own directory is a candidate only when it is the
  repository root. A grant file **above** the repository root is outside the
  trust boundary and grants nothing, and a source with no `.git` ancestor is
  refused outright (`NoRepo` + the shared no-root hint) rather than walking
  into agent-writable territory. A grant file in the source's **own**
  directory is agent-writable territory
  and is refused unless `--allow-unaudited-trusted` is passed. `check`, `proof`,
  `run`, `test`, and `build` share the resolver, so the same bytes get the same
  verdict from any working directory (the old CWD-vs-source divergence is
  gone). A name granted on more than one line grants nothing and is an explicit
  `E_FOREIGN` ambiguity: the canonical grant line must be unique (S1). The
  `ForeignHashMismatch` hint labels the current declaration and the pinned hash
  correctly; `proof` accepts `--allow-unaudited-trusted`; `build` accepts any
  trust tier and lets the C backend's foreign refusal (`E_BUILD`) be the single
  honest diagnostic, because the C backend takes no foreigns.
- **The sampled verdict.** `belay test` no longer reports a sampled-only law as
  `pass`. `interp.LawSampled` maps to the new verdict `sampled`, which is
  non-fatal but visibly distinct from a decided success; `counts` has a
  separate `sampled` field, so an all-pass CI bar cannot be satisfied by
  sampling. `w3_law_range_gap` and `w3_law_square_nonneg` are `sampled` at
  `test` and `E_COUNTEREXAMPLE` at `proof`.
- **The M22 refinement: undecided teaches, refuted rejects.** The z3-free
  contract prover still records every obligation, but the boundary moved: an
  `unproven` claim stays advisory (non-fatal), while a DECIDED `violated` claim
  is a refutation and an `E_COUNTEREXAMPLE` error in `check`, `run`, and
  `test`. The impl audit binds `result` to the body's value when cheaply
  decidable (a literal or simple expression), so `impl Guard for Counter { fn
  count() -> Int { 5 } }` against `ensures is_at_least(result, 10)` is rejected
  at `check`, not only by `proof`. A claim-free named file now records
  `unsampleable` (never a synthetic `pass`), and the corpus walk is recursive so
  a nested fixture is executed, not silently skipped.
- **Named-argument precedence.** A user interface method declaration now takes
  precedence over a same-named Base condition verb, so a label is checked
  against the user's parameter names (M26 rule 3) rather than silently passing
  against the Base verb's.

**Real vs deferred.** Real: the shared gate and all three doors, the canonical
grant root and sibling refusal, duplicate-grant ambiguity, the body-aware impl
audit and the refuted-is-fatal boundary, spawn call obligations, contract
operand resolution, the `sampled` verdict, recursive corpus discovery, and the
documentation sweep. The wave-3 residuals this section recorded — OS-level
filesystem sandboxing for the foreign harness (it was cwd-only) and hard-link/
FIFO real-fs exposure — are **CLOSED by M32**: Landlock confines foreigns to
the scratch dir, and openat2 + `st_nlink > 1`/special-node checks fail the real
fs closed.

## M31 the ergonomic slice: the compiler teaches at the moment of need

M31 acts on the session-74 retrospective, the first evidence base for the
agent-first ergonomics principle (A1): an interview with the agent that wrote
most of the codebase. Two arcs, both user-decided.

- **Batch 1 — dispatch as an expression (the statement/value seam closed).**
  `dispatch` is now a body atom: `let label = dispatch kind on partition { ... }`
  and a top-level trailing dispatch both yield the taken branch's value. The
  exhaustiveness check is identical in both positions (value position does not
  skip it — that is pinned by a regression), and value mode agrees the branch
  types with the ordinary branch join (`E_TYPE` naming both disagreeing
  branches). The statement form is unchanged, including a trailing dispatch in
  a nested branch, which keeps statement semantics so every pre-M31 program
  means what it meant. An effect-only dispatch is a legal Unit value, so
  handlers no longer need sentinel returns. The interpreter charges the value
  form two ticks (expression node + dispatch) and the statement form one; the C
  backend matches, and a tick-parity test pins it. The **M16-deferred
  limitation is retired**; `?` remains deferred, as the retrospective asked
  (expression dispatch first, so the failure path is never hidden).
  One grammar decision keeps the form small: a dispatch inside a single-line
  `${...}` hole is `E_PARSE` with "bind it first: `let x = dispatch ...`",
  because its canonical form is a multi-line block.
- **Batch 2 — the teaching bundle.**
  - **Body-aware proving at check.** The z3-free prover now binds `result` to
    the declared body's value for `fn`/`route` (impl methods already did), and
    a reflexive comparison over the SAME linear term is decided even under
    int64 wrapping (both sides are the same deterministic computation). The
    retrospective's trivial identity `ensures smt.eq(result, n)` with body `n`
    is therefore **PROVEN at `belay check`**, not an alarming "unproven";
    genuinely unbounded relations stay honestly unproven.
  - **Proving-context hint.** A construction-site field claim that records a
    runtime guard now carries a `hint` in the INFO `field_checks` JSON:
    "this claim is a runtime guard; it is provable inside a `when` branch that
    establishes it (and by the caller's `requires`)".
  - **Opaque-vocabulary wording.** `E_UNKNOWN` for an intentionally-opaque
    verb citation says "this claim is opaque by design; `belay proof` will not
    decide it" and never suggests rewriting the claim (`VC.OpaqueCitation`
    distinguishes a cited seam from an untranslatable claim).
  - **Citation-only `when` hint.** `when a < b` teaches the reviewed repair:
    "name the predicate so it can be reviewed: `let a_first = a < b`".
  - **Bool literals.** `true`/`false` are reserved body atoms with real Bool
    values, so `fn f() -> Bool { true }` checks green and interpolation renders
    `true`.
  - **Unit bodies + the honesty check.** A body whose final statement is an
    effect (`print`/`send`/a trailing `when` with no else) ends implicitly in
    Unit, so no sentinel return is needed. The checker now requires the
    declared return type to accept Unit: the previously check-green/run-red
    hole (`fn f() -> Int {}`) is `E_TYPE "got Unit, want Int"`. One existing
    route fixture was corrected to declare `-> Unit` rather than weakening the
    check.

**Real vs deferred.** Real: value-position dispatch (both forms, both
runtimes), the branch-type agreement, tick parity, the body-aware check
decision, all four teaching diagnostics, Bool literals, and Unit bodies with
the honesty check. Deferred: `?` (still pending gym data), a single-line
dispatch rendering for interpolation holes (the restriction is the reviewed
path), and the retrospective's broader onboarding items (proof literacy,
C-backend fragment breadth), which are not language-surface fixes.

## M32 OS-level confinement: the foreign sandbox and the real-fs inode boundary

M32 closes the two residual findings the M30 wave-3 audit named honestly rather
than papering over: the sandboxed foreign tier had no filesystem boundary beyond
`cwd`, and the real-fs tier could not see hard links or special nodes. Both are
now enforced by the kernel, with the fallbacks stated in the audit preamble.

- **Foreigns: Landlock, applied by a re-exec shim.** The sandboxed tier already
  removed the network with `unshare -r -n`; it now also confines the filesystem.
  A ruleset (Linux 5.13+) grants write only beneath the call's fresh scratch
  directory, read/execute the foreign binary, and read/execute the system
  runtime (loader, `/usr`, `/lib*`, public TLS trust, `/dev/null|urandom`).
  `/etc` as a tree is deliberately **not** granted, so `cat /etc/hostname` and
  any absolute secret under `/tmp` fail with EACCES inside the foreign. The
  audit line is `fs=landlock (scratch-only)`; the old `fs=scratch` is gone.
- **Why a shim, not parent self-restriction.** Landlock restrictions are
  irreversible and thread-scoped. The interpreter is long-lived: confining the
  parent would forfeit its own host I/O for the rest of the run, including the
  next foreign call's scratch setup. So the harness re-execs the interpreter
  binary with a hidden argument (`__belay-fs-sandbox`); that fresh process
  applies the ruleset to itself and `exec`s the foreign, and the restriction
  inherits across the final exec (including across the `unshare` wrapper, which
  runs first). The parent is untouched; the child is confined. This is the one
  deliberate deviation from "the parent restricts itself", and it is what makes
  the guarantee precise: the sandbox covers the shim and the foreign, nothing
  else.
- **Honest fallback.** On a kernel without Landlock (pre-5.13, disabled, or an
  architecture whose syscall numbers are not pinned), the foreign still runs
  out of process with a scratch cwd, and the preamble says so loudly:
  `harness: fs confinement: cwd-only (landlock unavailable)`. The harness never
  claims `fs=landlock` when it could not apply it.
- **Real fs: openat2 + RESOLVE_IN_ROOT.** Every real-fs open now resolves
  relative to the declared root as a directory fd (`openat2`, Linux 5.6+):
  `..` is clamped at the root, absolute symlinks are reinterpreted inside it,
  symlink loops cannot leave, and magic links are refused. This sits
  *underneath* the M28b user-space `confineRealPath` checks, which remain first
  for diagnostics; openat2 is the layer that closes resolution races.
- **Hard links: `st_nlink > 1` fails closed.** openat2 confines *paths*, not
  inodes. An in-root name hard-linked to an out-of-root inode is
  indistinguishable by path resolution, so after every open `fstat` rejects any
  multiply-linked regular file with `E_FS_CONFINE`. This also rejects a
  legitimately in-root hard link — the documented conservatism, because the
  runtime cannot prove where the other names are. The write path opens without
  `O_TRUNC` and truncates only after verification, so a denied write leaves the
  outside content untouched.
- **FIFOs, sockets, devices fail closed.** A FIFO read would block the
  single-threaded interpreter forever, outside the fuel budget (the w3-02 F3
  finding). M32 classifies the node with `O_PATH` before any I/O and returns
  `E_FS_CONFINE` naming the node type; writes get the same pre-check, and the
  open is `O_NONBLOCK` so a resolution race cannot wedge the call.
- **Degraded mode.** On a kernel without openat2, the user-space checks remain
  and the special-node/hard-link post-checks still run; only race-proof
  resolution is lost. The README states that rather than implying parity.

**Real vs deferred.** Real (and pinned by tests): the Landlock shim and its
preamble tiers, the hostile-foreign absolute-path denial with scratch I/O still
working, openat2 resolution, hard-link read/write denial with the outside file
unchanged, and the non-blocking FIFO denial. Deferred: a per-endpoint net
grant (M5a's coarsening still stands) and a virtual-tree view of the scratch
directory for foreigns that want portable absolute paths (the scratch is empty
and cwd-relative by design).

## M33 the work list: obligations, caller-context proofs, and measured diagnostics

M33 turns surfaces the compiler already produces into the agent loop's explicit
output contract. Nothing here adds analysis machinery: the artifacts are stable
projections of the claims, guards, and diagnostics the checker already records.

### Batch 1 — the obligations list (the agent's work list)

`belay check` has always reported advisory `claims` and `field_checks` inline.
M33 makes that work list a first-class named artifact:

```sh
belay check --obligations app.belay   # writes ./obligations.json
```

The file contains every claim the fast gate did **not** decide, one object per
obligation, with a deterministic order (contract/law claims in declaration
order, then construction guards in body order):

```json
{
  "obligations": [
    {
      "surface": "app.belay:14",
      "kind": "contract",
      "claim": "ensures is_positive(y)",
      "reason": "not decided by the interval prover (unbounded or overflow-possible term)",
      "what_would_decide_it": "bound the input via `requires`, or run `belay proof`"
    },
    {
      "surface": "app.belay:22",
      "kind": "field-claim-guard",
      "claim": "balance >= 0",
      "reason": "not decided locally at the construction site; a runtime guard enforces it",
      "what_would_decide_it": "establish it from the caller's `requires` or the `when` branch that proves it (the runtime guard is the fallback)"
    }
  ]
}
```

- **`kind`** is `contract`, `law`, or `field-claim-guard`. Proven claims never
  appear (no action needed), and a decided **violation** never appears: it is a
  diagnostic with exit 2, not a work item — the gate already failed.
- **`surface`** is `file:line`, the unit an agent opens and edits.
- **`what_would_decide_it`** names the shortest honest next move. It never
  suggests weakening the claim.
- **The exit code is unchanged.** The list is a work list, not a verdict: a
  clean file with obligations still exits 0, and a failing check still exits 2.
  A clean file with no claims writes the stable `{"obligations": []}` shape.

This is the four-command loop's output contract: `check` is the fast gate,
`obligations.json` is what remains, and each object names the command or the
proof context that closes it.

### Batch 2 — caller-context claim propagation (the Dafny well-formedness model)

A field claim used to be decided only from `when`/`dispatch` branches, inlined
`let`s, and field invariants. M33 adds the caller's proof context: the enclosing
declaration's `requires` clauses are in scope at every construction site. A
precondition is a caller-guaranteed fact, so the callee may assume it — the
same rule Dafny uses for well-formedness.

```belay
type Account {
  owner: String
  balance: Int where balance >= 0
}

fn open_account(owner: String, deposit: Int) -> Account
  requires smt.ge(deposit, 0)
{
  Account(owner: owner, balance: deposit)   # balance >= 0 PROVEN, no guard
}
```

- **Both-direction, with an enforcement precondition (M34).** The rule adds
  assumptions; it can turn unproven into proven (the discharge) and can also
  turn an unprovable claim into a provably false one (`E_CLAIM`). It never
  weakens an already-proven claim. Because the callee drops a guard, M34
  requires every call site to establish the precondition; an undecided call is
  rejected (see M34 below).
- **The guard stays the honest fallback.** A `requires` that does not imply the
  claim changes nothing: `requires is_positive(deposit)` does not prove
  `balance >= 10`, so the runtime guard (and its M31 hint) remains.
- **Impl methods** assume the union of the interface method's `requires` and
  the impl's own (M26 rule 1).
- **Pinned:** `testdata/types/open_account.belay` now proves at check with no
  `field_checks`; `testdata/types/runtime_check.belay` still records its guard
  and hint; `testdata/types/branch_proven.belay` keeps the branch-established
  construction proven; the C backend emits `bel_rt_field_check` only where an
  obligation is recorded.

### Batch 3 — stable diagnostic IDs and the telemetry contract

Every diagnostic now carries a stable short ID in the JSON it was already
emitting: the code plus a per-code ordinal in surface order.

```json
{"id":"E_TAINT-1","code":"E_TAINT","line":12,"col":9,"message":"..."}
{"id":"E_NO_CAP-1","code":"E_NO_CAP","line":31,"col":5,"message":"..."}
```

The ID is assigned deterministically for a given program and gate, so the same
source produces the same IDs across runs. It adds no new prose: logs group by
kind (`E_TAINT-*`) and join a line to its diagnostic without parsing the
message.

`belay check --diag-log FILE` is the minimal compiler-side support for
measuring which diagnostics teach. When named, it appends one JSONL record per
check diagnostic:

```json
{"id":"E_TYPE-1","code":"E_TYPE","surface":"app.belay:7"}
```

- **Off by default.** No command writes the log unless `--diag-log` names a
  file; there is no default path and no background emission.
- **Append-only, local-only.** Nothing is transmitted. The file lives wherever
  the caller points it.
- **The compiler's part ends at the ID.** The agent loop logs the rest —
  `{diagnostic id, next action, recovered-without-re-asking}` — on its own
  machine, under its own choice. That is what makes "which diagnostics teach?"
  a measured property instead of an assertion.

**The telemetry contract.** Telemetry is local by default and shared only by
opt-in. The language learns only from data a person or agent deliberately
chooses to contribute. Automatic upload is not a setting to be defaulted on
later: it would turn the measurement into exactly the surveillance this
language exists to prevent. A diagnostic that must phone home to improve is a
diagnostic that has already broken the promise.

**Real vs deferred.** Real and pinned: the obligations artifact and its stable
empty shape, caller-context discharge for `fn`/`route`/`impl`, stable IDs on
every diagnostic JSON, and the opt-in append-only JSONL log. Deferred: an
obligations view for `belay proof`'s solver-only unknowns (the fast gate's list
is deliberately the check surface), content-addressed diagnostic IDs across
different streams, and any built-in telemetry upload — the last is not deferred
work but a design exclusion.

## M34 enforcing the discharge rule at every call site

M33's caller-context discharge assumes a `requires` clause because every caller
establishes it. M34 restores that half of the Dafny model, which was missing:

- **Dotted calls carry obligations.** Interface/capability method calls
  (`src.fetch(-5)`) were skipped by the call-obligation pass. They now resolve
  the declared method's `requires` through the authority table and bind the
  actual arguments, exactly like a bare call. Methods with no precondition
  (Print, Random, the channel verbs) generate nothing, so no caller is
  over-rejected.
- **An undecided precondition is rejected when a guard depends on it.** A
  function whose field claim was proven *only* by `requires` is marked
  `RequiresDischarge`. Its call sites must prove the requirement: a definite
  violation is `E_COUNTEREXAMPLE`, and an **undecided** obligation is now
  `E_UNKNOWN` with M34 hints (exit 2 at both `check` and `run`). This is the
  deliberate deviation from "check surfaces only definite violations": running
  with the guard omitted and the invariant violated is the wave-5 critical
  (`balance: -2` through a green pipeline). The invariant is either proven or
  enforced, never assumed.
- **check and run agree on discharged constructions.** The interpreter's field
  obligation set is always materialized; an empty, non-nil set means "the
  checker proved every claim, insert no guard", and `nil` is reserved for direct
  interpreter use with no summary. Before M34 an empty checker result collapsed
  to `nil`, so `run` guarded every discharged claim (the S2 divergence).
- **Conservative scope.** `RequiresDischarge` is per function, not per call
  site: one dropped guard makes every undecided call to that function an error.
  Per-call-site discharge (keep the guard only for the unproven sites) is the
  next increment.
- **Pinned:** `testdata/m34/iface_requires_lead.belay` rejects at the dotted
  call; `iface_requires_ok.belay` stays green with no guard;
  `discharge_undecided.belay` rejects at check and run; `open_account.belay`
  keeps its M33 discharge. The wave-5 S1 F2 concrete-receiver divergence
  (check opaque / run `E_RUNTIME`) is fail-closed and remains recorded as open.

## The pitch

> **The north star.** "Belay makes the security-critical things hard to skip and
> the right way easy to learn — so an agent can build more, with fewer wrong
> turns, and what ships is hard to mistake for something else." The human
> creates the idea; the agent builds it. (Design note, session 92 — canonized
> session 93.)
>
> **The MECHANISM line.** "Belay reads like a specification that happens to
> execute. The signature is the review surface, and the body is the thing the
> machine checks against it." — the tagline, and the mechanism by which the star
> is delivered; it is not the star. (Design note, session 76 — labelled M41.)

Agents now write most of the world's new code, and the results are read by
almost no one. Belay is built for that world: designed so AI systems can write
code confidently and humans can trust it without reading it.

The core idea is that **code is measured by claims, not read line by line.**
Functions carry contracts — named, machine-verified claims about what they do
and what they may touch. A law file states what must always be true of the
whole system. When an agent edits code, the language demands a proof that the
laws still hold, or a concrete counterexample showing exactly which input
breaks them. Humans review the claims; the machine verifies the bodies.

What makes it agent-first: every rejection is local, cheap, and points at a
next move. Structured errors say what is wrong and what was probably meant.
Typed holes let an agent sketch while the compiler states what is expected.
Counterexamples replace proof-thrash. Canonical formatting means every diff
applies cleanly. Feedback is designed to arrive in hundreds of milliseconds.

What makes it security-first: memory safety without a borrow checker.
Capabilities live in the type signatures, so a function's effects are its
security audit. Taint tracking makes injection a type error. Auth is a typed
value, not a runtime check. Laws are backed by an SMT kernel, with the trusted
base kept small and machine-checked.

**Where Belay wins (and where it does not).** The honest comparison is Go, not
Rails: the same deployment story (one compiled binary, no runtime), but the
authority a backend actually relies on becomes checked structure instead of
review convention. Belay is for the class of systems that are
security-critical, authority-heavy, small-schema API backends with a thin
integration surface — where compiler-checked authority is the deciding factor.
Go remains the right default everywhere else. Speed alone never beats an
ecosystem; speed plus proof can, in that class.

## License

Apache-2.0. See `LICENSE` and `NOTICE`.

## Status: M36b (scoped identity + the world blanket)

| Piece | State |
|---|---|
| `role` declarations; `scope ... for ROLE` mapping; role+scope may share a name, duplicates are `E_COLLISION` | done |
| Sealed `Principal<Role[,Read|Write]>`: known head, declared-role argument, `Guest` rejected, bad marker/arity `E_TYPE` | done |
| `Principal`, `DbScope`, `Session` are reserved Base type names (a user declaration cannot shadow the seal) | done |
| `binds_identity` on interfaces/capabilities; transitive through `extends` and capability composition | done |
| Base `DbRead`/`DbWrite` marked; `E_NO_IDENTITY` (R3) for fn/route/impl/foreign/`main` without a Principal | done |
| `E_IDENTITY_FORGE` on `Principal(...)` / `DbScope(...)` construction and on a foreign `Principal` return | done |
| `Identity` Base interface + `IdentityCapability`; `E_WORLD` when identity-required routes lack an identity source | done |
| Sealed `DbScope<S[,Write]>`; `db.scoped(p)` is the only producer; no constructor, widening, or escape | done (M36b) |
| Scoped verbs `rows/row/count/update/delete`, one-shot `rows_for/row_for/count_for/update_for/delete_for`, `narrow` | done (M36b) |
| R5 `E_SCOPE`: an unscoped row verb with a Principal is rejected; the IDOR question is unaskable | done (M36b) |
| R6 no-widening: no subtyping, no upward `S`, no scope return/field/channel/spawn escape (record fields, nested `List<...>`, and enum payloads closed in M40 b4) | done (M36b; b4) |
| Deterministic owner/school rows and the IDOR matrix (s1/s2/t1/t2/admin); anti-oracle `LookupError.missing` | done (M36b) |
| R7 world blanket: every route needs a Principal or an explicit `public`/`public_write`; derived law in the summary | done (M36b) |
| CSRF-by-type: `Session<Guest|R[,Write]>`, `Principal<R,Write>`, `E_SESSION` for read-principal writes / write-principal GETs | done (M36b) |
| `verify_csrf` synchronizer-token transition; write scopes only from a write principal | done (M36b) |
| `live(p)` runtime obligations (`kind: runtime`, time-dependent) and session expiry at the identity boundary | done (M36b) |
| `scoped_to(p, resource)` discharged by a scope-derived read; otherwise an obligation (partial, documented) | done (M36b) |
| `requires_role` deprecated (subsumed by `Principal<Role>`); `expires` folded into `live`/`Session` | done (M36b) |
| `at_most` is a known citation and a `public_write` requirement; no SMT encoding (opaque policy) | done (M36b) |
| Gym `SeededIdentity`: fixed users, constant-time login, `principal`/current, idempotent `logout`, CSRF token | done |
| `--as student|teacher|admin`: seeded Principal, loud banner, audit `delegated_by: .test_harness`, `E_WORLD` outside demo | done |
| Server-side session store with deterministic monotonic ids; `AuthError` failures are values | done |
| C backend refuses a `Principal` entry parameter with `E_BUILD` (identity is interpreter-only; an honest coverage loss until M36c) | done |

The gym's fixed users (test credentials, not secrets):

| id | email | secret | role | scope |
|---|---|---|---|---|
| `s1` | `student@demo.belay` | `demo-student` | `Student` | `Student(s1)` |
| `s2` | `other@demo.belay` | `demo-other` | `Student` | `Student(s2)` |
| `t1` | `teacher@demo.belay` | `demo-teacher` | `Teacher` | `School(sch1)` |
| `t2` | `teacher2@demo.belay` | `demo-teacher2` | `Teacher` | `School(sch2)` |
| `a1` | `admin@demo.belay` | `demo-admin` | `Admin` | `All` |

`identity.verify` compares every table entry in constant time, so an unknown
user and a wrong secret both return `Result.err(AuthError.denied)` (no oracle);
the verified `Principal` is then handed to `identity.login(p)`, which mints the
session. The kernel never sees a password: credential verification is the route
body's work (the seeded `verify` is the demo's stand-in for an app's db+hash).
`logout` is idempotent and always returns `Result.ok(Unit)`. `belay run --as
student` prints `identity: s1 (Student, scope Student(s1))`, records the
delegation in the audit log, and is `E_WORLD` outside the demo world.

The gym's `verify_csrf` is explicitly the **test tier**: it accepts the literal
token `demo-csrf-<subject>` (for example `demo-csrf-s1`) and rejects anything
else with `AuthError.csrf`; success returns the session with the write bit. The
production `go.auth_core` tier derives its synchronizer token from the session
`jti` under a separate HMAC domain and never accepts the demo spelling. The
production route is selected first (`interp/identity.go`), so a production run
cannot consult the placeholder; a program still must not depend on
`demo-csrf-*` outside the gym.

The M36b scope is request-derived and non-escaping. `let s = db.scoped(p)`
produces the only row view; `s.row(id)` is a key **within** the scope, and an
out-of-scope id is the same `LookupError.missing` as a missing row (no
existence oracle). The seeded ownership map is fixed: `s1` owns rows 1-4
(`sch1`), `s2` owns 5-8 (`sch1`) and 9-10 (`sch2`); `t1` sees `sch1`, `t2`
sees `sch2`, and the admin scope sees all ten. The blanket means no route is
unaccounted: `belay check` reports
`no_route_without_identity: N routes, M public, K public_write, all accounted`.

The M36a batch-2 deviation is now history: the Principal binder uses the seeded
users and `--as`, with the annotation as the fallback. The C backend cannot bind
identity and refuses it; identity-bound db fixtures remain interpreter-only
until the production core (M36c).

## Status: RUN-1 (routes execute, no sockets — deterministic)

The Dissent's "no runnable route" gap is closed. A checked `RouteDecl` is now
addressable at run time through `belay run --route 'METHOD /path'
[--param name=value]...`; no socket or listener is created, and outbound net
stays `E_RUNTIME` NONE.

| Piece | State |
|---|---|
| Shared route derivation: `syntax.RouteEntries` feeds both `check.RouteLaw` and the interpreter dispatch table (D-DISPATCH) | done |
| Route bodies preserved as positioned `*Func` bodies and executed through the same binder/task path as `fn main` | done |
| Request binding: `Tainted<String>` → string; `Int`/`Bool` parse-or-fail naming route+param; capability/Session by declaration | done |
| Clean request `String` refused at check time with `E_TAINT` naming route+param (HTTP input is hostile) | done |
| `Principal<Role>` minted only by the harness (`--as`/annotation); request data aimed at it is refused (IDOR invariant) | done |
| Dispatch accounting preamble: `routes: N checked and dispatchable [...]`; undeclared method/path is a loud refusal listing routes | done |
| D-RESP non-socket mapping: ok→200 value, `AuthError.denied`/`expired`→401, `AuthError.csrf`→403, `LookupError.missing`→404, else coarse 500; `interp.MapRouteResponse` | done |
| Deterministic output: same program + route/params/seed is byte-identical | done |
| Socket listener / real HTTP transport (reuses `MapRouteResponse`) | done (RUN-2) |

## Status: RUN-2 (the HTTP listener — deployment transport)

`belay serve --listen 127.0.0.1:PORT [--param name=value]... [file]` serves the
declared routes over HTTP. The listener is **deployment configuration, never a
program capability** (D-NET): the language has no socket, outbound net stays
`E_RUNTIME` NONE, and the program only answers requests its route law already
enumerates.

| Piece | State |
|---|---|
| `--listen` in the sealed governed-flag inventory; without `grant --listen` the command is `E_POLICY` and no socket opens | done |
| Loopback-only v1 (`127.0.0.1`, `::1`, `localhost`, `:0`); a non-loopback bind is refused loudly | done |
| Method/path → `Program.Routes` (`:name` segments); the DECLARED pattern reaches the RUN-1 binder `RunRouteAuth` | done |
| Request params: path, query, bounded form body, and `--param` defaults; the same taint/type rules as `run --route` | done |
| `interp.MapRouteResponse` reused unchanged: 200 / 401 (`denied`, `expired`) / 403 (`csrf`) / 404 / coarse 500; exact method match, transport misses are 404 | done |
| Harness-only cookie mint: 32-byte opaque token → per-process session store; the raw integer session id is never the cookie | done |
| `Principal<Role>` minted from the live cookie session before the body runs; no `--as`/annotation fallback over HTTP | done |
| Sessions are per-process and in memory (D-SESS): restart = re-login; stateless cookies rejected as irrevocable before TTL | done |
| M42 headline printed UNCONDITIONALLY with the listen address, D-NET, and D-SESS lines — running the server IS the consent | done |
| Integration-tested over real loopback sockets; `belay run --route` stays the deterministic surface | done |
| Real data behind the same db verbs (RUN-3, `go.sqlite`) | done; wired into `serve` in RUN-4 |

## Status: RUN-3 (real data — the RowStore seam + belay-db)

The db verbs are the dialect-neutral protocol; `go.sqlite` is the authcore
pattern for data. Programs never see SQL: mapping the trusted, hash-pinned
foreign selects SQLite behind the unchanged `db.*` calls. The foreign is a
persistent child (spawned once per run, newline-framed JSON over stdio), the
scope is pushed into a parameterized `WHERE owner = ?` / `school = ?`, and the
interpreter keeps the same owner/school filter as a belt. Un-mapped runs stay
on `ScratchDB` byte-for-byte.

| Piece | State |
|---|---|
| `interp.RowStore` seam: `row/rows/count/*_for/update_for/delete_for` with scope+write+expiry semantics; `ScratchDB` implements it unchanged | done |
| `cmd/belay-db`: persistent JSON/stdio protocol, SQLite schema `students(id, owner, school, fields)`, seeded demo rows, typed value codec `{i,s,a,b}` | done |
| Scope pushdown: parameterized `WHERE owner = ?` / `school = ?`; trace hook exposes the generated SQL to tests only | done |
| Anti-oracle over real SQL: out-of-scope read is `LookupError.missing`; write denial is `DbError.denied` | done |
| Typed errors over the wire: miss → missing, denial → denied; expired scope reads/writes nothing | done |
| Persistent child spawned once per run; startup `health` handshake; crash is a loud `E_FOREIGN` | done |
| `.belay-audit` trusted-foreign hash + `binary_sha256` pin (the authcore machinery) | done |
| Database path resolved through `ResolveFSRoots`; escape is `E_FS_CONFINE`; Landlock grants the db root read/write in the foreign child | done |
| `modernc.org/sqlite` quarantined to `cmd/belay-db`; interpreter core stays stdlib + `golang.org/x/crypto` | done |
| CLI E2E (demo world, `--as`): seeded read 200, out-of-scope 404, scoped count 4, real `.sqlite` file | done |
| Interpreter-level production-world tests: scope, anti-oracle, TTL, write persistence over real SQL | done |
| Production-world scoped routes over real data via `belay serve` | done (RUN-4) |

## Status: RUN-4 (confinement + consent — serve reads real data under self-Landlock)

RUN-4 closes the RUN-3 limitation: `belay serve` resolves, spawns, and serves
the same audited `go.sqlite` child `belay run` does, and it confines **itself**
with the kernel after the socket opens. The listener's headline — real data,
loopback transport, declared roots — is now backed by enforcement the adapter
cannot bypass.

| Piece | State |
|---|---|
| Db grant is a conjunction: declared `go.sqlite` + `.belay-audit` hash pin + db path beneath a declared `fs_root`; each missing element is a loud `E_` refusal | done |
| `serve` picks up `--world`, `--foreign`, `--db-path`, `--allow-unaudited-trusted`, `--foreign-env`, `--foreign-timeout`, `--no-enforce`; same `ResolveDBPath` + `SetDBForeign` + `gym.Close` as `run` | done |
| After bind, the server applies a Landlock ruleset to its own process: declared roots + db file read/write, system runtime read/execute | done |
| Landlock ABI ≥ 4 (kernel 6.7+) additionally pins bindable TCP ports to the granted port | done |
| Older kernel → loud `paths only` note; non-Linux → loopback-only + `path-checked but not kernel-enforced` note; a capable kernel refusing the ruleset fails closed | done |
| Startup banner names the db file and root, the listen address, and the confinement tier (ABI, roots, port pin) | done |
| Over-the-wire tests: login → cookie → real-SQL scoped 200 → out-of-scope 404 (anti-oracle) → un-mapped ScratchDB regression | done |
| Re-exec probe: post-confinement writes outside the roots fail; on ABI ≥ 4 an ungranted TCP port cannot bind | done |
| `--db-path` escape on serve is `E_FS_CONFINE`; missing audit is `E_FOREIGN`; no root is `E_WORLD` | done |

## Status: M36c (the production auth foreign)

The production identity tier is the `fs` pattern applied to auth: the **same**
`Identity` interface the demo's `SeededIdentity` implements, backed by the
audited `go.auth_core` foreign. The app source is unchanged; the world and the
`.belay-audit` grant select the implementation.

| Piece | State |
|---|---|
| `authcore` package: Argon2id (m=19 MiB, t=2, p=1), PHC encoding, constant-time verify, dummy verify | done (M36c) |
| HMAC-SHA256 session tokens: mint/validate/destroy, per-session CSRF derivation, expiry, bounded skew | done (M36c) |
| File-backed revocation (`BELAY_AUTH_STATE_DIR`); stateless-token limitation recorded as an accepted risk | done (M36c) |
| `AuthEvidence` wire record; the foreign returns evidence, never a Principal/Session/DbScope | done (M36c) |
| `cmd/auth-core`: the `go.auth_core` protocol wrapper (`login/validate/destroy/bind/verify_csrf/oidc`) | done (M36c) |
| Interpreter `AuthCore` backend: evidence → sealed `Session`/`Principal`; auth failures are values | done (M36c) |
| Trusted-tier env allowlist: `--foreign-env NAME`, names only in the preamble, never for sandboxed foreigns | done (M36c) |
| Forge check extended: a foreign returning `Session`/`DbScope`/`Principal` is `E_IDENTITY_FORGE` | done (M36c) |
| `.belay-audit` hash pin + tamper/demotion test (the repo grant is **TEST-ONLY**) | done (M36c) |
| C backend refuses the auth fixture with `E_BUILD` (interpreter + foreign harness only) | done (M36c) |
| Audit guide `docs/AUTH-AUDIT.md`: parameters, key handling, lifecycle, hash procedure, human sign-off | done (M36c) |

The foreign source ships in-repo so it **can** be audited: `authcore/` and
`cmd/auth-core/`. The checker proves the seam's shape (identity does not cross;
a forgotten Principal is `E_NO_IDENTITY`); it cannot prove Argon2id or HMAC
correctness, and this milestone does not pretend otherwise. `docs/AUTH-AUDIT.md`
is the human review surface, and the repository's own audit line is explicitly
TEST-ONLY.

The production world is one declaration and one audit line away:

```belay
world apsis_web {
  fs_root: "./data"
  capability DbCapability: DbRead, DbWrite
  capability DbReadCapability: DbRead
  capability IdentityCapability: Identity
}
```

Run it with
`--world apsis_web --foreign go.auth_core=./auth-core --foreign-env BELAY_AUTH_KEY --foreign-env BELAY_AUTH_USERS --foreign-env BELAY_AUTH_STATE_DIR`.

### Honest limits of the production tier

- Revocation needs `BELAY_AUTH_STATE_DIR`; without it a destroyed token stays
  valid until expiry (accepted risk, documented).
- The harness runs one process per foreign call, so the core is stateless by
  construction; a shared session store is future work.
- OIDC is RS256 + pinned JWKS with the core claim checks; the authorization-code
  + PKCE flow, redirect URI, `state`, and JWKS rotation are the deployment's
  responsibility.
- bcrypt legacy migration is a noted follow-up, not implemented in this slice.
- The C backend has no auth core and refuses the program with `E_BUILD`.

## Status: M37 (the audit remediation)

The trust boundary's one MEDIUM finding is closed: the audit grant can now bind
the **executable**, not just the declaration text. Five LOW/INFO findings are
fixed or documented. The app surface did not change; the grant, the harness, and
the evidence did.

| Piece | State |
|---|---|
| `.belay-audit` optional `binary_sha256` field; parser + `AuditConfig.BinaryPins` | done (M37 Fix A) |
| Harness hashes the **resolved** foreign binary before exec; mismatch is `E_FOREIGN` | done (M37 Fix A) |
| Loud `binary not pinned (declaration-only grant)` preamble line; pinned line names the hash | done (M37 Fix A) |
| `run` threads the resolved binary pins into `interp.Harness.ExpectedBinaryHash` | done (M37 Fix A) |
| Tests: dynamic hash of the per-run `cmd/auth-core`; substitution refused; absent pin warned | done (M37 Fix A) |
| Scope wire alias: `scope` preferred, `scope_value` fallback; fixture field populated | done (M37 Fix B) |
| `destroy` on an expired token returns `expired` + `revoked:false` (nothing written) | done (M37 Fix C) |
| Direct `fn verify` seam returns only non-secret fields; token never rendered | done (M37 Fix D) |
| OIDC: empty/unknown `kid` denied; exact JWKS key match required | done (M37 Fix F) |
| Trusted-tier env scoping documented as shared-allowlist (not per-foreign) | done (M37 Fix E) |
| Re-audit: 11-item checklist + A–F all PASS; MEDIUM closed | done (M37) |

The repository's `.belay-audit` line stays **declaration-only** on purpose: the
test suite builds `cmd/auth-core` per run, so a checked-in binary hash would be
stale. The M37 tests compute the hash dynamically (`interp/m37_test.go`); a
deployment pins the artifact it actually ships. `docs/AUTH-AUDIT.md` records the
procedure and the re-audit verdict. The human sign-off on this fixed code is
still open.

## Status: M39 (the policy file, human grants are files not flags)

M39 lands the rule-compliance audit's fixes and the `.belay-policy` file the
S2 design rule decided. Four violations are closed: P3 (the retraction ledger
did not exist), S1/A2 (`BELAY_ARGON_MAX_MIB` was ambient and silently
discarded), and S2 (`--fs-real` left no trace in the run output).

| Piece | State |
|---|---|
| `--fs-real` recorded in the run preamble (`fs: real host I/O confined to declared roots [...]`) | done (M39) |
| `authcore.ResolveArgonMaxKiB` fallback is loud: invalid/below-floor/above-cap names the value and the budget in force | done (M39) |
| `BELAY_ARGON_MAX_MIB` declared next to the CLI/runtime knobs (A2) | done (M39) |
| P3 soundness-retraction ledger (M22/M26/M34) in GRAMMAR + README, referenced from the rule text | done (M39) |
| `check/policy.go`: `.belay-policy` parse, `grant <flag>`, `argon_max_mib N`, upward resolution (sibling refused, nearest inside the repository wins, no-repository sources refused) | done (M39; bounded M40 b2) |
| `E_POLICY`: a governed flag without a policy grant is exit 2 with the human-repair hint | done (M39) |
| Six governed grants enforced at `check`, `proof`, `run`, and `serve`; loud preamble names each grant and its authorizing file | done (M39/RUN-2) |
| Argon ceiling is policy authority: `argon_max_mib N` forwarded to the trusted foreign; `--foreign-env BELAY_ARGON_MAX_MIB` without the grant is E_POLICY | done (M39) |
| Repo-root `.belay-policy` (TEST-ONLY; the six grants exist for the fixture suite) | done (M39) |
| `authcore.Evidence.reason` + `cmd/auth-core` stderr explains `unavailable` configuration failures | done (M39) |
| Demo CSRF token scheme (`demo-csrf-<subject>`) documented where `verify_csrf` is described | done (M39) |
| `belay proof` records a claim-free file explicitly (`proof: nothing considered ...`) | done (M39) |

Tests pin the policy edges: a governed flag without a policy is `E_POLICY` at
every door; the same flag with an ancestor policy (grant transport) is green and the
preamble names the grant; a sibling policy is refused as agent-writable; the
nearest policy inside the repository wins (a file above the repository root is
ignored, and a source with no `.git` ancestor is refused); an invalid
`argon_max_mib` falls back loudly; and the policy ceiling gates
`BELAY_ARGON_MAX_MIB`.

The repository's `.belay-policy` is **TEST-ONLY**, like `.belay-audit`: the
fixture suite exercises the governed flags, so the grants exist to keep those
tests green. A deployment writes only the grants its own review authorized, in
a file above its source. The policy is a human artifact; an agent must not
create or edit one.

## Status: M40 (the trust root is bounded by the repository)

M40 closes the compliance audit's trust-root findings in four landed batches.
Batch 1 restored **S1** at the doors: the `DbScope`/`spawn` escape is a
contextual scope check (construction, channel element types, and spawn
arguments, with a runtime refusal as defence in depth), and `belay build` runs
the shared gate before lowering, so a rejected program exits 2 and leaves no
binary. Batch 2 restores **S2** for the grant files: both resolvers are bounded
by the repository. Batch 3 closes the discharge hole at dotted call sites: the
obligation is the union of the interface's `requires` and every implementor's,
and the discharge marker is the OR across implementors, so declaration order
cannot change a verdict. Batch 4 closes the remaining declared-position escape
(a `DbScope` stored in a record field, nested in `List<...>`, or carried as an
enum payload), makes `public_write` clean-input recursive, and enforces the
scope's declared key type on scoped row verbs.

| Piece | State |
|---|---|
| `ResolveAuditConfig` walks nearest-first, bounded by the nearest `.git`; the nearest `.belay-audit` inside the boundary is canonical | done (M40 b2) |
| `ResolvePolicy` has the same shape; a source at the repository root reads the root file and never walks above it | done (M40 b2) |
| A grant file **above** the repository root grants nothing (outside the trust root) | done (M40 b2) |
| A source with no `.git` ancestor is refused outright: `NoRepo` + `belayerr.NoRepoHint` on `E_POLICY` and `E_FOREIGN` | done (M40 b2) |
| Four fixture trees (`testdata/w40_{1,3,5,6}`) with sidecars; `check/w40_fixtures_test.go` and `cmd/belay/w40_gate_test.go` pin the resolver and the door | done (M40 b2) |
| `spawn`/`DbScope` contextual scope escape and the `build`-door bypass closed | done (M40 b1) |
| A dotted call's obligation unions the authority head's interface `requires` with EVERY explicit implementor's `requires`, so a stronger impl precondition constrains every call | done (M40 b3) |
| `RequiresDischargeFor` ORs every matching implementor summary instead of returning the first, so one guard-dropping impl is never masked by a sibling | done (M40 b3) |
| Four red-team fixtures (`testdata/redteam/w40_impl_{stronger_requires,only_requires,multiple_impl_discharge,multiple_impl_discharge_reordered}.belay`) pin the union and the order independence at the CLI | done (M40 b3) |
| A corpus sidecar's optional `world` field selects the gate's capability world, so a fixture that declares its own world can pin its verdict without editing its bytes | done (M40 b3) |
| A `DbScope` in a record field, nested in a type argument (`List<DbScope<Student>>`), or as an enum payload is `E_SCOPE` at the declaration: a declared type is storage, and a scope dies with its request | done (M40 b4) |
| `public_write` clean-input is recursive: a clean `List<String>`, `Map<String, ...>`, or a declared record with an untainted `String` field is `E_SESSION`, while `Tainted`/`Validated`/`taint` stops the walk | done (M40 b4) |
| A scoped row verb (`row`/`update`/`delete` and the `_for` forms) checks its key against the scope's declared key type when the role/scope map resolves one; an under-specified map falls back without inventing `E_SCOPE` | done (M40 b4) |
| Three red-team fixtures pin batch 4: `w40_scope_in_record` (`E_SCOPE`), `w40_scope_in_record_ok` (the derivation-inside-use positive control), and `w40_public_write_composite` (`E_SESSION`); `check/m40_scope_decl_test.go` pins the nested, enum, key-type, and clean-nested-record edges | done (M40 b4) |

The fixtures exercise the boundary from both sides. `w40_1` puts an
attacker-controlled policy and audit grant above `parent/repo`: all six
governed flags are `E_POLICY` and the trusted foreign is `E_FOREIGN` with no
no-root hint (the repository exists, the grant is merely outside it); the same
tree's `human/repo` grants all six loudly. `w40_3` has no `.git` at all, so the
agent-writable ancestor policy is refused with the shared no-root hint.
`w40_5` pins that the repository-root file governs (`--as` runs; the outer four
grants and outer audit grant are inert). `w40_6` pins nearest-wins: a source
under `repo/sub/deep` resolves `repo/sub/.belay-policy`, so the top-level
`--fs-real` and the outside-the-repository `--no-enforce` are both `E_POLICY`.

**The discharge is enforced at every call site (batch 3).** A dotted call
resolves through the authority head, so `check` cannot know which implementor
the receiver will be at runtime. The caller therefore owes the **union** of the
head's interface `requires` and every explicit implementor's `requires`; an impl
that promises more than its interface still constrains every call.
`w40_impl_stronger_requires` (impl asks `smt.ge(n, 10)` where the interface asks
`smt.ge(n, 0)`) and `w40_impl_only_requires` (contractless interface, guarded
impl) are `E_COUNTEREXAMPLE`.

The whole-program marker is likewise an **OR**: if ANY implementor dropped a
field guard by assuming its `requires`, every call site must establish the
union. `w40_multiple_impl_discharge` and its reordered twin differ only in impl
declaration order and both are `E_UNKNOWN`, so the verdict no longer depends on
the order the program happens to be written.

This is **deliberately conservative**: a call that can only reach a weaker
implementor is still held to the strongest implementor's precondition.
Over-rejecting a true-but-unproven argument is the safe direction; silently
reaching a body whose runtime guard was omitted is not. The scope is honest
about the limit: `RequiresDischarge` is **per function, not per call site**, so
one guard-dropping body makes every undecided call to that function an error.
Per-call-site discharge (keep the guard only for the unproven sites) remains the
next increment. A corpus sidecar can select the world the gate checks against
(`{"tool": "check", "expect": "E_UNKNOWN", "world": "local"}`); without the
field the default is `demo`, and a fixture that declares its own project world
is then rejected as `E_WORLD`.

**The declared positions close (batch 4).** M36b forbade a scope escape into a
record field, but the checker only enforced the return, channel, and spawn
positions; a `DbScope` named in a `type` field, nested inside a type argument
(`List<DbScope<Student>>`), or carried as an enum payload was still accepted,
and a declared type is storage exactly like a return slot. Batch 4 walks every
declared field and enum payload (following named records, with a recursion
guard), so each of those declarations is now `E_SCOPE` with the
derivation-inside-use repair. `w40_scope_in_record` pins the reject;
`w40_scope_in_record_ok` pins the compliant shape (a record of ordinary data
whose handler derives and immediately uses its own `db.scoped(p)`), and a clean
nested record is a positive control so the walk does not over-reject data.

The same batch makes two smaller scope claims real:

- **`public_write` clean-input is recursive.** A route that accepts a clean
  `List<String>`, a `Map<String, ...>`, or a declared record with an untainted
  `String` field is as untrusted as one that accepts a bare `String`, and is
  `E_SESSION`; a `Tainted`/`Validated` wrapper or a `taint` field marks the
  value and stops the walk. `w40_public_write_composite` pins the reject.
- **The row key is the scope's key.** `row`, `update`, `delete`, and their
  `_for` forms check the key argument against the key type the scope declares
  (`scope Student(id: Int)`), so `s.row("x")` is `E_SCOPE` naming both types.
  When a union role or an unmapped role leaves no single declared key, the
  check falls back to well-formedness rather than inventing a rejection.

**What remains, honestly.** The four-family status is: the `DbScope` family is
closed (batch 1, plus the declared positions in batch 4), the build door is
closed (batch 1), the discharge union/OR is closed (batch 3), and the trust
root is bounded by the repository. That last boundary has a documented
**`.git`-path-convention limit**: the resolver requires a `.git` entry and
never walks past it, but the marker is a location convention, not a signature —
nothing proves that the `.git` marker or the grant file is human-authored, so
an agent with write access to the repository can still forge both (the audit's
F2 static variant). The accurate claim is "bounded by the repository", not
"unforgeable". The discharge check is also still **per function, not per call
site**, as the batch-3 paragraph says; and `--allow-vacuous`, the ambient TTL,
and `Validated<T>` are separate audit families, not part of this four.

## Status: M42 batch 1 (the request artifact)

M42 makes a missing governed capability a structured request rather than a dead
end. `belay check --obligations` now includes `kind: "grant"` items carrying
`request_id`, `capability`, `scope`, and a plain-language `reason` derived from
the program's own declarations (route/function name, fs verbs and literal
paths, world roots, trusted foreign names). The agent can request authority;
only a human can grant it.

| Piece | State |
|---|---|
| `WorldInfo` retains `fs_root`s so a request can name the declared boundary | done (M42 b1) |
| `check/obligations.go`: `ObligationGrant`, grant fields, `GrantRequests(project, policy)` | done (M42 b1) |
| `--fs-real` request from an fs-root world + fs use, with a route/function/path reason | done (M42 b1) |
| `fs_root` request when a literal path escapes every declared root (the `E_FS_CONFINE` need) | done (M42 b1) |
| `trusted foreign` request from a trusted declaration with a missing/stale `.belay-audit` hash | done (M42 b1) |
| Governed-head need: an unsatisfied `FsCapability` call requirement joins the fs request | done (M42 b1) |
| `E_POLICY` aborts with `--obligations` write the flag request; the hint points at `obligations.json` | done (M42 b1) |
| `request_id` = deterministic hash of (capability, scope, reason), excluding paths/lines | done (M42 b1) |
| The consent model: local run = the human running the command is the consent; online chat = the claim headline is the permission prompt | b1 states it; headline in b2 |

Tests pin the fs-root request, the trusted-foreign request, the all-grants
empty list, request-id stability across runs and renamed files, and the
`E_POLICY` request artifact. Batch 2 is the headline, batch 3 the environment
grant, and batch 4 the sealed defaults and landing.

## Status: M42 batch 2 (the claim headline)

Batch 2 adds the **claim headline**: a deterministic, machine-derived compact
summary of what the checked program will do. It is the consent surface a human
reads before a run, and the thing an online-chat deployment renders as its
permission prompt. It closes T8's compact-handoff gap.

| Piece | State |
|---|---|
| `check/headline.go`: `HeadlineForProject(project, policy, realFS)` projects routes, world/tier, capabilities, requests, grants, laws, and obligation counts | done (M42 b2) |
| Route line from the derived route law: total, public, public_write, and the law text | done (M42 b2) |
| World/tier line: sandboxed gym, real-filesystem world, or check-time only | done (M42 b2) |
| Capabilities rendered in plain language (`filesystem access (FsCapability)`) plus batch-1 requests and satisfied grants | done (M42 b2) |
| `belay check --headline` prints the plain form; `--headline-json` prints the same struct as JSON | done (M42 b2) |
| A governed `belay run` emits the headline in its preamble before the grant and fs lines | done (M42 b2) |
| Byte-identical output for the same program: sorted capabilities, fixed obligation class order, derivation-ordered requests | done (M42 b2) |

Tests pin the route/public_write/fs lines, the sandboxed tier, the law class,
JSON shape, run-preamble inclusion, and identical output across runs. Batch 3
is the environment grant, and batch 4 is the sealed defaults and landing.

## Status: M42 batch 3 (the environment grant)

Batch 3 adds the per-run grant tier. The standing `.belay-policy` is the
don't-ask-again tier; `BELAY_GRANTS` in the run environment carries
`{capability, scope, expires_at, source}` tokens whose authority ends with the
invocation. The checker resolves both tiers and never reads a grant from an
agent-writable path.

| Piece | State |
|---|---|
| `check/grants.go`: `BELAY_GRANTS` signed v2 tokens, `ParseGrantTokens`, `ParseGrantTokensWithConfig`, `Policy.Covers`, capability aliases, structural scope matching, grant/v1 MAC verification | done (M42 b3; signed TR-4) |
| Two tiers: standing file covers any run; a token is per-run and must match scope | done (M42 b3) |
| TTL enforcement at resolution: expired/malformed token is absent with a specific `E_POLICY`; run exits 2 | done (M42 b3) |
| `--fs-real` and audited-foreign needs resolve against both tiers; a per-run `trusted foreign` token satisfies the audit gate for the run | done (M42 b3) |
| Unused per-run token is reported loudly; standing grants are the reusable tier and are not called unused | done (M42 b3) |
| T7: `session_ttl_seconds N` in `.belay-policy` is the auth TTL authority; ambient `BELAY_AUTH_TTL_SECONDS` is loud-but-inert | done (M42 b3) |
| Run preamble records per-run tokens (`from <source>, per-run, expires <epoch>`) and the policy TTL | done (M42 b3) |
| v1 transport was unsigned; TR-4 signs it with the audited TR-2 `grant/v1` primitive (plain tokens are local-only) | done (TR-4; was M42 b3 follow-up) |

Tests pin the env-grant run, expired refusal, two-tier split (standing fs +
token foreign), the loud unused token, and the T7 deprecation/policy forwarding.
Batch 4 is the sealed defaults and landing.

## Status: M42 batch 4 (sealed defaults) — M42 complete

Batch 4 seals the built-in defaults. A default is a maintainer decision fixed at
build time, with no runtime constructor (like `Principal`): a flag, policy line,
environment variable, or program can request an exception inside the ceilings,
but cannot rewrite the default posture. `check/defaults.go` is the single
register and `check/defaults_test.go` pins every value and the flag order.

| Piece | State |
|---|---|
| `check/defaults.go`: sealed `DefaultArgonMaxMiB` 128, `ArgonMinMiB` 19, `ArgonMaxMiB` 1024, `DefaultSessionTTLSeconds` 900, `SessionTTLMaxSeconds` 86400, and the `GovernedFlags` vocabulary | done (M42 b4) |
| Consolidates the previously inline policy ceilings without changing any value (behavior-identical) | done (M42 b4) |
| Structural pinning: exact values, flag order, and a cross-check against authcore's runtime constants | done (M42 b4) |
| Loud provenance: an in-force default is recorded in the auth-core run preamble (`policy: sealed default …`), and a policy override replaces it with the grant line | done (M42 b4) |
| Invalid values name the sealed default they fall back to; a run without the auth core emits no default line (sandbox output unchanged) | done (M42 b4) |
| Signing service is a bolt-on add-on arc, not core; v1 env transport stays unsigned | declared (M42 b4) |

**M42 is complete.** The consent pipeline is request artifact → claim headline →
environment grant → sealed defaults. The agent can request authority; the four
surfaces record what a human approved, what a run was given, and what remains
maintainer-fixed.

## Status: M43 (verdict content-bind + structural ledger pinning)

M43 makes `--verdict` a content-bound trust input and pins the P3
soundness-retraction ledger structurally instead of by prose.

| Piece | State |
|---|---|
| `proof --verdict` hashes the kernel spec (SHA-256) and records `{path, hash}` in a `.belay-sha256` sidecar plus the proof preamble | done (M43) |
| The same content proceeds and re-records; changed content is `E_VERDICT_DRIFT` (exit 2) and must be re-reviewed | done (M43) |
| Omitting `--verdict` leaves proof output and behavior unchanged; the flag help no longer says "reserved" | done (M43) |
| `cmd/belay/m43_ledger_test.go` parses the P3 ledger (id, retracted, replacement) and pins the exact id set `{M22, M26, M34}` | done (M43) |
| The ledger is append-only: removing an entry needs a deliberate test edit, which is a P3 event and ships with its own ledger entry | done (M43) |
| The ledger is load-bearing; the corpus considers it on every `belay test` | done (M43) |

## Status: M44 (telemetry — the tool that checks everything sends nothing)

M44 closes T10 (measured feedback) under the ratified **zero-egress** posture
(D-T1). The claim is the design statement: the tool that checks everything sends
nothing. There is no upload path in v1 — not enabled, not opt-in-coded.

| Piece | State |
|---|---|
| Local JSONL store at `$XDG_STATE_HOME/belay/telemetry.jsonl` (default `~/.local/state/belay/`), overridable with `BELAY_TELEMETRY_PATH`; one random `run_id` per invocation, never a persistent identity | done (M44) |
| Classes are counters and outcome classes only: gate verdicts (`check`/`proof`/`test`/`build` × exit class, coarse 10 ms durations), run outcomes (`E_FUEL` promoted to `fuel`), serve response/budget/cap classes | done (M44) |
| Never recorded: paths, file content, queries, credentials, tokens, agent prose, program text, diagnostic messages — the event struct has no field for them | done (M44) |
| Sealed 5 MiB cap with an oldest-complete-line sweep (`MaxBytes` structurally pinned); the store is a bounded suffix, not an archive | done (M44) |
| `BELAY_TELEMETRY=off` is the declared off knob (A2): documented, loud at startup when set, no file written | done (M44) |
| `telemetry` package imports nothing from `net`; `telemetry/egress_test.go` parses its real imports (tests included) and fails on `net`, `net/*`, `golang.org/x/net` | done (M44) |
| `belay telemetry [--json]`: counts by class × outcome, last-run line, budget/cap events — the agent reads its own measured feedback locally | done (M44) |
| Upload may become a named future arc via the audited authcore / quarantined belay-db pattern; it does not exist today and nothing in the binary dials out | declared (M44) |

## Status: TR-1 (the trust arc opens — document-and-confine)

TR-1 is the ratified hybrid's phase 1: make the data plane's trust boundary
honest and visible, with no key and no wire MAC. Phase 2 (attestation) is
TR-2/TR-3 and is not present yet.

| Piece | State |
|---|---|
| The claim, said plainly: **the file is the boundary AND the foreign trusts its caller**; file-readable = full data access | done (TR-1, `docs/DATA-PLANE-AUDIT.md`) |
| P6-B2 mechanics verified and adopted: `--admin`/`BELAY_DB_ADMIN=1` raw-op gate (both paths tested), exactly-one-pointer codec, 1 MiB frame cap with supervision, `update_for` merges | done (TR-1) |
| `--admin` is the permanent local trusted-consumer switch; NOT sufficient in an attested tier (Q16) | done (TR-1) |
| Scope matching is structural (S2): normalized exact equality; per-run `*`/empty refused at parse with `E_POLICY`; `*` only in the standing `.belay-policy` tier | done (TR-1) |
| Loud tier line in serve/run: `data tier: trusted-consumer local (unattested v1; keyless) — the file is the boundary` | done (TR-1; attested line added TR-3) |
| Second-consumer fixture refuses the unkeyed raw surface; confinement fixture reaches `E_FS_CONFINE` | done (TR-1) |
| Scope attestation (MAC + foreign-authoritative clock) and the signed grant | primitive landed (TR-2); wire attach TR-3 |

## Status: TR-2 (the signing primitive)

TR-2 builds the audited-crypto primitive the attested tier will use. It is
**not attached to the wire**: `belay-db` still takes the v1 scope and the
checker still reads unsigned `BELAY_GRANTS`. Nothing in the product claims
attestation yet; TR-3/TR-4 attach it.

| Piece | State |
|---|---|
| Canonical TLV claim encoder in the audited `authcore` package: fixed field order, length-prefixed values, one line per field; `E_CANON` on a value the encoder would not reproduce | done (TR-2) |
| `GrantClaim` binds capability, scope, expires_at, source, grant_id; `ScopeClaim` binds kind, owner, school, write, expires_at, scope_id, and the structural `clock:foreign` flag (`now` is not encodable) | done (TR-2) |
| HMAC-SHA256 sign/verify over `domain + "\n" + canonical`, base64url wire, constant-time compare; ≥32-byte key floor with `E_KEY` | done (TR-2) |
| Domain separation `grant/v1` / `scope/v1`: a grant MAC cannot verify as a scope MAC (pinned cross-domain test) | done (TR-2) |
| Provenance ladder, fail-closed: supervisor fd (fd 3 / `--key-fd`) → read-only secret mount → keyring → `BELAY_KEY` **local tier only** with a loud warning; a configured rung that fails does not fall through | done (TR-2) |
| A mount path inside the workspace/repository (or group/other-writable) is refused; the key is never logged, serialized, or placed in an error | done (TR-2) |
| RFC-style fixed-key vectors, tamper, cross-domain refusal, weak-key refusal, source precedence/refusal, canonical determinism | done (TR-2) |
| Wire v2 scope (foreign-authoritative clock, raw ops absent) and signed grant enforcement | scope done (TR-3); signed grant done (TR-4) |

## Status: TR-3 (the attested scope, wire v2)

TR-3 attaches the primitive to the data foreign alongside the local tier. The
tier is **declared** (`--deployment local|ci|shared` / `BELAY_DEPLOYMENT`), not
detected. Local is unchanged (keyless v1); ci/shared verify a MAC'd v2 scope.

| Piece | State |
|---|---|
| Wire v2: `version: 2`, claim fields, `scope_id`, `mac`; **no `now`** on the attested wire | done (TR-3) |
| Foreign verifies the MAC before building `WHERE` (constant time); a bad MAC is a refusal, never a fallback | done (TR-3) |
| Foreign clock is authoritative for `expires_at`; test-only `--clock-ms` at process start, never per request | done (TR-3) |
| Downgrade rule: v1/unkeyed claim accepted only in a declared `local` tier; refused elsewhere with `E_SCOPE` | done (TR-3) |
| Raw `row`/`rows`/`count` absent from the attested wire even with `--admin` (Q16) | done (TR-3) |
| Key plumbing: TR-2 ladder in the interpreter; key forwarded to the foreign over fd 3; effective SOURCE in the tier line; no key = `E_DEPLOYMENT` fail-closed (a configured-but-refused source is `E_KEY`) | done (TR-3; code split TR-5) |
| Unsigned `BELAY_GRANTS` refused in an attested tier (`E_DEPLOYMENT`) | done (TR-3; signed wire TR-4; code TR-5) |
| Second-consumer proofs: asserted `Admin`/wrong-key, v2 with caller `now`, v1 in shared refused; valid v2 reads scoped rows; local keyless v1 works; attested no-key fails closed | done (TR-3, `cmd/belay-db`, `interp`, `cmd/belay`) |

## Status: TR-4 (the signed grant)

TR-4 signs the per-run grant transport with the TR-2 primitive. `BELAY_GRANTS`
v2 carries a `grant/v1` MAC over `{capability, scope, expires_at, source,
grant_id}` under the same deployment master key the scope claim uses (the
domain label separates the two). The checker verifies before the token grants;
the downgrade rule is symmetric (plain tokens are local-only), and the signed
`source`/`grant_id` are recorded in the preamble.

| Piece | State |
|---|---|
| `BELAY_GRANTS` v2: `grant_id` + `mac`; canonical `GrantClaim`; same master key, `grant/v1` domain separation | done (TR-4) |
| `ParseGrantTokensWithConfig` verifies the MAC via `authcore.VerifyGrantMAC`; forged, wrong-key, cross-domain, or expired tokens are **absent** with a loud `E_POLICY`; a signed token with no verifier key is `E_DEPLOYMENT` | done (TR-4; code split TR-5) |
| Expired signed tokens are absent (`E_POLICY`); TTL is still the only revocation | done (TR-4) |
| Symmetric downgrade: a plain (unkeyed) token is accepted only in the declared `local` tier; `ci`/`shared` refuse it with `E_DEPLOYMENT`; an attested tier with no key is `E_DEPLOYMENT` | done (TR-4; code TR-5) |
| Signed tokens are verified in an attested tier and in local when the operator configured a key; the local scope wire stays v1 | done (TR-4) |
| Structural scope matching carries over: signed scope is normalized exact equality, no substring, no per-run `*` | done (TR-1/TR-4) |
| Preamble records `grant_id` and `signed by <key-source>` (never key material) | done (TR-4) |
| Standing `.belay-policy` tier unchanged: the operator's wildcard, still the "don't ask again" grant | done (TR-4) |
| Tests: valid signed (attested + local-with-key), forged/expired/wrong-key/cross-domain absent, plain local-only, ci/shared refusal, preamble provenance | done (TR-4, `check/grants_signed_test.go`, `cmd/belay/datatier_test.go`) |

The agent can request authority, never grant it — and now cannot forge it
either. The command/checker wiring resolves the declared tier and key before
policy resolution, so no plain token survives into `ci`/`shared`.

## Status: TR-5 (the deployment matrix — the trust arc's honesty pass)

TR-5 closes the trust arc by making the **deployment tier a declared part of the
world** and printing it everywhere it matters. The tier is no longer ambient
environment state: `world apsis { deployment: local | ci | shared }` is the
operator-owned declaration and the primary source; `--deployment` /
`BELAY_DEPLOYMENT` (and `BELAY_DB_TIER` for the foreign) are **overrides** that
print a loud `WARNING … overrides world … declared deployment` when they
contradict it. An undeclared world is the local gym default.

| Piece | State |
|---|---|
| `deployment: local \| ci \| shared` in the world declaration; validated at check; unknown tier is `E_DEPLOYMENT` (never a silent local default) | done (TR-5) |
| Tier source precedence: world declaration primary; flag/env override loud; the tier line names `world <name>: declared <tier>` (and the override, when present) | done (TR-5) |
| `E_DEPLOYMENT`: "attestation required but no key/claim" — names the tier, the missing element, and the next move (provision the key, or declare `deployment: local`). `E_POLICY` stays for policy-file/token-shape matters; `E_KEY` for a configured-but-refused source | done (TR-5) |
| Preamble completion: `run`/`serve` print the tier line when a data foreign or grants are in play (serve always); `check`/`proof` print it when attested or `BELAY_GRANTS` is present; `test` inherits the same resolution; `build` is explicitly not a data door (the C backend takes no foreigns) | done (TR-5) |
| Attested closure set pinned: forged grant absent, asserted `Admin`/`now:0`/wrong-tenant scope refused, plain token in `shared` refused, shared-with-no-key `E_DEPLOYMENT` | done (TR-5; `cmd/belay/tr5_test.go`, `check/grants_signed_test.go`, `interp/dbcore_test.go`, `cmd/belay-db/main_test.go`) |
| Claim stated plainly: **local = document-and-confine; attested tiers = verified claims.** Residual: one master key + mandatory domain labels (`grant/v1`, `scope/v1`); independent derived subkeys are the documented fallback; the SQLite file remains the confidentiality boundary | done (TR-5, `docs/DATA-PLANE-AUDIT.md`, `docs/GRAMMAR.md`) |
| `belay doctor` — local check of file modes, root confinement, and per-tier key presence, printed as a plain-language readiness report | **named future item** (the trust arc's mechanical companion; not implemented) |

## Status: IT-2 (the counted loop's bound — at_most is the contract)

IT-1 landed the two loop shapes (`for x in xs` and `for i in 0..n at_most(N)`);
IT-2 lands the counted form's bound semantics. The declared cap caps the trip
count: it is a hard check error to omit it, a derived contract claim in the
function summary, a pre-entry affordability check of the header budget, and a
fail-closed runtime guard in both the interpreter and the C backend. Body work
still charges the global fuel (a mid-loop `E_FUEL` is possible after effects).

| Piece | State |
|---|---|
| `E_LOOP_UNBOUNDED`: a counted loop with no `at_most(N)` is a hard check error (A1 hints: add the bound, use a collection loop, or recurse with `decreases`) | done (IT-2) |
| The header bound emits `ensures at_most(N, hi - lo)` on the function summary — one word, two positions, the same inequality as the policy `at_most` | done (IT-2) |
| Proof door reports the derived claim PROVEN when the interval prover decides it, UNKNOWN otherwise (no synthetic passes; Q2 advisory/guard split) | done (IT-2) |
| Runtime affordability-checks `N` ticks at entry (`E_FUEL` before any body step); header ticks and body work then charge global `--fuel` (mid-loop `E_FUEL` possible) | done (IT-2) |
| Runtime fails closed on `trips > N` with `LoopError.bound_exceeded` (`E_RUNTIME`, exit 4), naming actual and declared counts — never truncation | done (IT-2) |
| C parity: `bel_rt_loop_trips` emits the same pre-check and guard; a counted loop never truncates in compiled code | done (IT-2) |
| Tests: unbounded + hint, bound-exceeded exit-4 parity (interp + C), reservation with a body print that must not run, PROVEN/UNKNOWN claims, determinism | done (IT-2) |

## Status: IT-3 (the aggregate verbs — the scope proves the set, the empty set is honest)

IT-3 grows the scoped verb family beside `count`: `sum`/`avg`/`min`/`max` on a
`DbScope` and the `_for` one-shots on the raw capability, plus the same
reductions on `List<Int>`. The receiver names the set, the verb names the
aggregate, and a new aggregation is a named verb — never a user-facing `fold`.

| Piece | State |
|---|---|
| `s.sum(.field)`, `s.avg(.field)`, `s.min(.field)`, `s.max(.field)` on `DbScope`; the row set is exactly `rows()`'s set (the scope does the proving) | done (IT-3) |
| `db.sum_for(p, .field)` / `avg_for` / `min_for` / `max_for` one-shots; a `Principal` is mandatory (R3), like `count_for` | done (IT-3) |
| Raw `db.sum(...)` with a Principal is `E_SCOPE`; without one it is `E_NO_IDENTITY` — there is no unscoped aggregate | done (IT-3) |
| Empty-set honesty (Q4): `sum=0`, `count=0`, `avg/min/max = Result.err(LookupError.empty)` — no null, no sentinel | done (IT-3) |
| `avg` is truncating integer division pinned to Go (Q6), documented; no decimal type in this arc | done (IT-3) |
| Atom field selector (`s.sum(.amount)`); without a `rows` schema a non-`Int`/missing field is a fail-closed runtime `E_RUNTIME`; with one it is a compile-time `E_AGG_FIELD`/`E_AGG_TYPE` | done (IT-3, Q5 resolved) |
| Fused grouped family `count_by(g)` / `sum_by(g, f)` / `avg_by(g, f)` / `min_by(g, f)` / `max_by(g, f)` on `DbScope`, plus the `_by_for` one-shots; returns `Map<String, Int>` with keys sorted lexicographically; empty set is an empty map; `avg_by` truncates per group | done (IT-3) |
| Optional `rows Entry { ... }` schema: every aggregate field atom (value and group) validated at check time; one schema per program; no schema keeps the runtime fail-closed guard | done (IT-3) |
| Scope pushdown + in-memory belt in the SQLite foreign; the field name is never interpolated into SQL (JSON column folded in Go); pushdown-vs-scratch differential pinned | done (IT-3) |
| `List<Int>` reductions `sum`/`avg`/`min`/`max` with the same empty-set Result semantics; C parity in the collections fixture | done (IT-3) |
| Out-of-scope rows never enter the set (anti-oracle carries over); tests for owner-correct sums, empty scopes, bad fields, truncation, determinism | done (IT-3) |
| Scoped aggregates on the C backend | named limit (not an IT-4 gap): the C backend's aggregate surface is the `List` reductions; scoped aggregates arrive with backend identity support, which the C backend refuses today (`E_BUILD`) |

## Status: IT-4 (the iteration arc's honesty pass — the bounded forms are the tested truth)

IT-4 closes the arc by pinning the new surface in the red-team corpus and
truthting the docs to the code. The seven `it2_`/`it3_` fixtures join the
existing `w2_`/`w3_` waves (corpus now 114/114).

| Piece | State |
|---|---|
| `it2_unbounded_counted_loop` → `E_LOOP_UNBOUNDED`; `it2_loop_break_escape` → `E_LOOP_ESCAPE`; `it2_loop_non_collection` → `E_ITER_NOT_COLLECTION` | done (IT-4, `check` pins) |
| `it2_loop_bound_exceeded` → `E_RUNTIME`/`LoopError.bound_exceeded` (exit 4) | done (IT-4, `run` pin) |
| `it3_cross_scope_aggregate` → the aggregate equals the manual `rows()` fold and the owner scope is narrower than admin | done (IT-4, `run` pin) |
| `it3_aggregate_bad_field` → fail-closed `E_RUNTIME`, never a skipped row; `it3_aggregate_empty_set` → `sum=0`, `count=0`, `avg=err(empty)` | done (IT-4, `run` pins) |
| Attack-taxonomy iteration class: unbounded iteration, silent truncation, early-exit property destruction, aggregate oracle/empty-set, field-name injection — closed by the bounded forms + the no-SQL-from-field-names fold | done (IT-4, taxonomy §10) |
| C backend: aggregate surface is the `List` reductions; scoped aggregates wait on backend identity support (named limit, not a silent miscompile) | documented (IT-4) |
| IT-5 run loop: the `runloop` form, its check-time rows, the two-mode runtime, `LoopHandle.send`, and the doors | landed (IT5-1 through IT5-4; see below) |
| SQL `GROUP BY`, joins, cross-scope reports, and the aggregate lemma pack | named later phases (not in IT-4; the fused `*_by` family and `E_AGG_FIELD` are landed) |

The arc's landed surface is IT-1 (collection loop), IT-2 (the `at_most` bound),
IT-3 (the aggregate family), IT-4 (fixtures, taxonomy, docs), and IT-5 (the run
loop); SQL `GROUP BY`, joins, cross-scope reports, and the lemma pack are the
named deferred extensions (the fused `*_by` family and `E_AGG_FIELD` land in
IT-3).

## Status: IT-5 (the runloop — the loop runs end to end)

IT-5 is the service shape: a Belay service is a **closed handler loop over a
durable input stream** — typed state proven by contracts, pinned identity, and
pulled metrics. The loop runs end to end today: `check`, `run --events`,
`serve --loop-events`, and `build` are green. `build` lowers the loop to C and
replays one baked trace; the C-3 arc (below) carries the compiled serve tier.

| Piece | State |
|---|---|
| IT5-1 — the form and its checker rows | landed: `runloop NAME` is a contextual declaration with fixed header clauses (`on inbox`, `capacity`, `drain at_most`, `state`, `init`, optional `invariant`, `with` grants) and a closed arm set; eight check-time codes (`E_RUNLOOP_INBOX`/`_DRAIN`/`_STATE_TYPE`/`_STATE_AUTHORITY`/`_HANDLER`/`_UNMATCHED`/`_DUP`/`_WILDCARD`), with dispatch totality decided at check time |
| IT5-2 — the gym fold and the run door | landed: `RunLoop` folds a static event sequence (`state(n) = fold(init, handle, events[0..n])`); `belay run --events <jsonl>` executes it, `Shutdown` is injected at the end when absent, the trace replays byte-identically, per-handler fuel resets around each event (option B), and each handled event mints a fresh `Principal` |
| IT5-3 — the live loop, `LoopHandle`, and serve | landed: `ServeLoop` consumes a harness-fed inbox with the same transition, fuel reset, and mint; `LoopHandle<M>.send` is enqueue-only authority returning `Result<Unit, EnqueueError>`; the checker pins the handle's message type to the loop's inbox and the `with` grant; `belay serve --loop-events <file>` hosts the loop |
| IT5-4 — the honesty pass | landed: three corpus pins (`it5_order_loop` and `it5_cadence_loop` check-green; `it5_loop_rows` `E_RUNLOOP_UNMATCHED`), the count sweep to 114/114, and the GRAMMAR IT-5 section stating the form, rows, runtime, drain, stream contract, handle, and door truth |
| Reference workload: testdata/apsis_spine.belay (the Apsis mastery spine dogfood fixture; check-green — 4 field_checks, 1 honest unproven invariant). | the IT-5 dogfood reference (SP-1..SP-5) |

The bounded drain is part of the contract: after `Shutdown`, queued events are
dispatched FIFO up to `drain at_most(D)`, and one beyond is `E_DRAIN_EXCEEDED`
(exit 4), never a silent truncation. The stream is input, not a scheduler: the
deployment owns the bytes, durability, and process, while the language owns the
shape. The general shape is the point — the loop is not education- or
HTTP-specific; the order desk and the review cadence are two instances of the
same closed handler loop.

## Status: T-1 (JSON body binding — the declared request shape, taint-total)

T-1 opens the transport arc by closing the request seam: a route can declare a
nominal `body` schema, and a JSON request binds it into a typed value whose
string leaves are `Tainted<String>`. There is no ad-hoc decode, no untyped blob,
and no second binder: the socket adapter parses JSON text and enforces the hard
caps, then hands a neutral tree to the same schema binder `belay run` uses.

| Piece | State |
|---|---|
| Nominal `body NAME { ... }` declaration (contextual keyword; named references + `List<...>` only; no inline sugar in v1) | done (T-1) |
| Total taint rule: a clean `String` leaf is `E_TAINT` at check, with a binder backstop; non-representable leaves/recursion are `E_TYPE` | done (T-1) |
| Route attachment `route POST /x (p) body NewClaim -> T`; one body kind per route; a param literally named `body` is refused | done (T-1) |
| Shared binder: decode in `serve.go`, bind in `interp`; `belay run --json-body '<json>'` uses literally the same code | done (T-1) |
| Fail-closed caps: 1 MiB (`413`), depth ≤ 8 and array ≤ 1024 (`400 BadRequest.json`); absent/`application/json` only (`415` otherwise) | done (T-1) |
| Missing/null field, unknown key, fractional number, malformed JSON, wrong shape — all client faults, never a 500 | done (T-1) |
| Corpus pins: valid body (`check`), clean-String body leaf (`E_TAINT`), and `run --route`/`--json-body` success plus unknown-key and fractional faults | done (T-1, corpus now 114/114) |
| Response surface (201/204/409/422, `Location`, `nosniff`, `Reply<T,E>`) | done (T-2) |

The JSON parser is stdlib and bounded, not proven: the seam is the boundary,
not the parser's internals. `Accept` negotiation, compression, multipart, and a
decimal type stay named future work.

## Status: T-2 (the response surface — a closed vocabulary, not a status integer)

T-2 closes the response seam with a closed Base enum instead of an arbitrary
status/header map. A route may declare `-> Result<T, E>` (200-only success) or
`-> Reply<T, E>`; the declared return type decides the mapping, and both forms
share one `MapRouteResponse`.

```belay
route POST /accounts
  (p: Principal<Admin, Write>)
  body NewAccount
  -> Reply<Account, Conflict>
{
  ...
  Reply.created(value: account, location: "/accounts/" ++ id.to_str())
}
```

| Piece | State |
|---|---|
| `Reply<T,E>` Base enum: `ok(value)`, `created(value, location)`, `no_content`, `conflict(reason)`, `unprocessable(reason)`, `err(reason)`; multi-payload cases checked (two on `created`, one elsewhere, none on `no_content`) | done (T-2) |
| D-RESP extension: `ok`→200, `created`→201+`Location`, `no_content`→204, `conflict`→409, `unprocessable`→422, `err`→the legacy map; `DbError.conflict`/`.stale`→409; everything unmapped stays the opaque 500 | done (T-2) |
| Anti-oracle at the network: a 409/422 body is the coarse `{"status":N,"error":"..."}` envelope; the reason is logged to the operator, never sent | done (T-2) |
| Headers derived, not chosen: `application/json` for a declared-body route or any `Reply`, `text/plain` for a form route's 200, no body and no `Content-Type` on 204 | done (T-2) |
| `X-Content-Type-Options: nosniff` on **every** response, including 404/400/415/500 | done (T-2) |
| `201 Location` validated at the sink: rooted relative path, not protocol-relative, no CR/LF or control byte — invalid is a logged 500, never sanitized | done (T-2) |
| Non-socket mirror: `belay run --route` prints the body for 200/201, nothing for 204, and the coarse envelope for failures | done (T-2) |
| Corpus pins: `t2_reply_valid` (`check`), `t2_reply_arity` (`E_TYPE`), and `t2_reply_ok`/`created`/`no_content`/`conflict`/`unprocessable`/`500` (`run`) | done (T-2, corpus now 114/114) |

`Reply` is the framework line: if a future route needs a new status or header,
the answer is a new case with its own review, not a general escape hatch.

## Status: T-3 (pagination, negotiation, and the honesty pass)

T-3 closes the transport arc. The read surface's bound is pinned as a tested
fact, the negotiation rule v1 actually implements is written down, and the docs
match the code: the status vocabulary is stated once (in GRAMMAR's T-3 section),
the corpus gains the transport fixtures, and the attack taxonomy gains the
transport class.

| Piece | State |
|---|---|
| Pagination is offset/limit with `requires at_most(100, limit)`; the route declares its own `Page` envelope (no framework `edges`/`nodes`/`cursor` vocabulary); the cap is inclusive | done (T-3) |
| Over-cap is a client fault, never a clamp: the runtime re-reads `requires at_most(<literal>, <Int param>)` at the request seam; over the socket it is `400 BadRequest.parameter`, under `belay run` it is `E_RUNTIME` (exit 4) | done (T-3) |
| The runtime guard's boundary is explicit: only a literal integer cap and a bound `Int` subject are enforced; a symbolic cap, non-`Int` subject, named-argument form, or compound claim is left to the checker/prover and documented as skipped | done (T-3) |
| Negotiation v1: JSON-in/JSON-out **iff** a body is declared; a form route keeps `text/plain`; `Accept` is ignored (named future); `415` is request-side only; one rendering path per route kind | done (T-3) |
| Status vocabulary stated once: `200/201/204/400/401/403/404/409/413/415/422/500`, each selected only by a declared `Result`/`Reply` case (the table is in GRAMMAR T-3) | done (T-3) |
| Corpus pins: `t3_pagination_at_most` (`check`), `t3_pagination_within_cap` (`run`, limit=100), `t3_pagination_over_cap` (`run`, limit=101 → `E_RUNTIME`); socket 400/nosniff/415 assertions live in the Go serve tests | done (T-3, corpus now 114/114) |
| Attack-taxonomy transport class: body-shape oracle, header injection via `Location`, over-clamp pagination, negotiation ambiguity — each closed or documented | done (T-3) |
| Cursor/keyset pagination, `Accept`/`406`, `application/problem+json`, optional fields, a decimal type | named future (not T-3) |
| The `TimeCapability` rider | landed as T-4 (below) |

The arc is complete: T-1 (JSON body binding), T-2 (the closed response
surface), T-3 (pagination, negotiation, honesty). The named futures above are
separate designs, not silent omissions.

## Status: T-4 (the time capability — read-only, tiered sourcing)

The ratified `TimeCapability` rider lands as its own family: a declared
`TimeCapability` parameter with one verb, `now() -> Int` (epoch millis). The
program reads time; it never sets, skews, or chooses the source. The harness
selects the source at construction.

| Piece | State |
|---|---|
| `Time` Base interface + `TimeCapability` head, provided by the demo world; `time.now() -> Int` in the dispatch, signature, and `belay verbs` tables | done (T-4) |
| Tiered sourcing: gym = the replayable logical clock (one observation per call, byte-identical reruns); serve = the harness-injected wall clock; attested = the deployment authority, the same host clock TR-3 anchors scope liveness to | done (T-4) |
| Read-only by type: no `set`/`skew`/`advance` verb and no ambient env source; the source is a harness-only construction property (D-T-b) | done (T-4) |
| Authority time stays out (D-T-c): session expiry, CSRF windows, and the login attempt budget stay harness/foreign-owned and cannot be influenced through `time.now` | stated (T-4) |
| Clock reconciliation: `clock` is the gym-internal deterministic alias; `time` is the deployment-facing family; one shared source per tier, so they do not fork | documented (GRAMMAR T-4) |
| Tests: gym logical replay (`interp/time_test.go`), serve live/monotonic wall time and the wall tier (`cmd/belay/serve_test.go`), attested anchor, the BUILTINS completeness pin | done (T-4) |

### Status: the time follow-on (durations as sugar, the formatting verb)

The follow-on round closes T-4's two open questions without moving the authority
boundary. Duration literals (`s`/`m`/`h`/`d`/`w`) are pure lexer sugar over
`Int`: the suffix absorbs to canonical milliseconds, so durations compose with
ordinary arithmetic and compare as `Int`s. Calendar units (`mo`/`q`/`y`) are
refused with the lexer's suffix-set diagnostic, never approximated — calendar
spans are app-owned `Int` configuration (the D-T-c boundary). `Int.to_time_str`
renders epoch millis as fixed-shape UTC, total and saturating at the year
0001/9999 bounds; reverse-parsing is deferred.

| Piece | State |
|---|---|
| `s`/`m`/`h`/`d`/`w` lex to canonical millis (ordinary `TokInt`); modules compose with `Int` arithmetic | done (pass A, `6cde176`) |
| Honest refusals for `mo`/`q`/`y` and any other unit, with whitespace adjacency and multiply-time overflow | done (pass A, `6cde176`) |
| `Int.to_time_str`: pure, total, UTC-only, fixed shape, byte-identical across engines | done (pass B, `6ff9c4e`) |
| `belay check` surfaces the lexer's unit diagnostic (not the parser's generic error); fixtures + sidecars; GRAMMAR/README state the arc | done (pass C, this commit) |

The arc is three batches: `6cde176` (durations), `6ff9c4e` (the formatting
verb), and this batch-3 commit (diagnostic handoff, the refusal fixtures, the
grammar/README reconciliation). Exact durations compose; the formatting verb is
byte-identical across engines.

## Status: M-arc② (the ArenaCapability — confined regions beside the GC)

The memory arc's second milestone lands the opt-in second pool. The GC remains
the default and is untouched; a program that never declares `ArenaCapability`
allocates exactly as before. An `Arena` is a sealed handle minted by
`arena.new(quota)`; its verbs are `alloc(sz)` (the opaque primitive) and
`copy(v)` (the typed front door), and memory dies wholesale with
`free_region()` — O(1), deterministic, no refund, and no per-object free ever.

| Piece | State |
|---|---|
| `ArenaCapability` / `ArenaFactory` / sealed `Arena`, `RegionBuf` heads; demo-world entry; `arena` family in dispatch, signatures, and `belay verbs` (no `free` row) | done (M-arc②) |
| The two-pool rule: the GC never traces region memory, regions never hold GC values unless copied, and crossing is a copy at a named boundary (allocation site decides ownership) | documented (GRAMMAR M-arc②; MEMORY-AUDIT) |
| Sealed quota (1 MiB default, 64 MiB ceiling, 1 MiB max-alloc) in `check/defaults.go`, pinned by a test; allocation charged as fuel, `free_region` a fixed tick, no refund | done (M-arc②) |
| Flow-tracked escape checks (no new type syntax): `E_REGION_ESCAPE` for return/field/argument/send/spawn/DB/audit, `E_REGION_CONTAINER` for a GC `List`/`Map` element or a cross-region container, branch joins fail closed | done (M-arc②; container relaxation M-arc④) |
| Loud `E_REGION_DEAD`: same-body use-after-free and double free at check; the registry belt (`region_id`, monotonic and never reused) makes a runtime dead read, allocation, or free loud too | done (M-arc②) |
| Copy survival: a value copied out with an ordinary constructor before `free_region` is a fresh GC value (M1's invariant proven at the arena level) | done (M-arc②) |
| Tests: check positives/negatives, `testdata/arena/` fixtures with sidecars, runtime quota/double-free/alloc-after-free/dead-read/copy-survival/determinism | done (M-arc②) |
| C bump allocation and explicit region threading | landed (M-arc③) |
| Region-typed containers (`R<@a, T>`); deep region tags; cross-region copies; thread transfer; a process-wide heap quota | named future (④), not this milestone |

The interpreter arena is a contract and a diagnostic surface, not a speedup;
the host GC still owns the heap. The C backend's longevity win landed in
milestone ③.

## Status: M-arc③ (the C backend's region — bump allocation, explicit threading)

The memory arc's third milestone makes the arena survive compilation. The two
tiers keep one contract — **bounds, not promises** — with the tools each
runtime has: the interpreter uses tagged values plus a registry, the C backend
uses a real bump allocator with the region threaded explicitly.

| Piece | State |
|---|---|
| `bel_arena` (`id`, `cap`, `used`, `base`, `alive`) and `bel_arena_alloc`: a real bump allocator whose spatial bound (`sz <= cap - used`) is checked in **every** build, over-bound is a structured `E_REGION_QUOTA` exit 4, never a truncating allocation | done (M-arc③) |
| `bel_arena_new` validates the quota and prints the interpreter's `region: arena_new …` preamble; `bel_arena_free` is the wholesale reset; `bel_arena_copy` deep-copies every owned byte into the arena (the GC-interop boundary) | done (M-arc③) |
| Every value constructor takes the owning `bel_arena *` first (`NULL` = GC tier) and stamps it in the value header; the emitter threads the handle's pointer (`<a>.region`) — no ambient current arena, no global | done (M-arc③) |
| Liveness is `BEL_REGION_DEBUG`-only; release (`-O2`, no debug flag) still fails closed because a freed arena has `cap = used = 0`. The checker's proof is an optimization; the allocator re-checks the bound | done (M-arc③) |
| Differential parity: `arena_copy`, `arena_alloc`, `arena_preamble` fixtures run interpreted and compiled with byte-identical output, preamble included | done (M-arc③) |
| Sanitizer: all three compiled fixtures pass ASan+UBSan with no findings (leak detection off — the GC tier is knowingly malloc-never-free) | done (M-arc③) |
| Region-typed containers (`a.list`/`a.map`, same-region monomorphic) | landed (M-arc④) |
| Deep region tags, cross-region copies, thread transfer, a process-wide heap quota | named research / later |

## Status: M-arc④ (region-typed containers — phase b, same-region monomorphic)

The memory arc's fourth milestone lands the container half of the design's
§3.9. The container carries its region **monomorphically**: `a.list(...)` /
`a.map(...)` build a container whose every owned byte lives in `a`, so the
escape rule stays shallow (the container cannot escape, so neither can its
elements) and `free_region` frees the whole container in one step.

| Piece | State |
|---|---|
| `a.list(v)` / `a.map(v)` (0/1 argument; `List<T>`/`Map<K,V>` from the expected type): deep copy into the region, quota and fuel charged like `a.copy` | done (M-arc④) |
| Monomorphic membership: GC values are copied in, same-region values enter, cross-region is `E_REGION_CONTAINER` naming both regions; a GC container with a region element is still refused | done (M-arc④) |
| Flow tag on `a.list`/`a.map` and on `for` binders over a region container, so an element cannot escape; return/field/argument/send/spawn/DB/audit sinks unchanged | done (M-arc④) |
| Wholesale death: a read of the container after `free_region` is `E_REGION_DEAD` at check time and through the registry at run time | done (M-arc④) |
| C parity: `bel_arena_copy` deep-copies `BEL_LIST`/`BEL_MAP` into the bump block; iteration is the ordinary collection loop; `arena_containers.belay` is byte-identical interpreted vs compiled | done (M-arc④) |
| Tests/fixtures: `testdata/arena/region_container*` (build/iterate/free, cross-region, dead, escape) plus checker/interp unit tests and determinism | done (M-arc④) |
| `R<@a,T>` type spelling, deep region tags, cross-region copies, thread transfer | phase (c) research / later |

### The memory arc's final state

| Milestone | State |
|---|---|
| ① copy-on-boundary retention audit | landed |
| ② interp `ArenaCapability` (quota, registry, escape/dead diagnostics) | landed |
| ③ C bump allocation + explicit region threading (bounds in release) | landed |
| ④ (b) region-typed containers (this milestone) | landed |
| ④ (c) deep region tags | **named research, not scheduled** |
| cross-region copies, thread transfer, process-wide heap quota | named future |

## Status: C-2 (the TCB shrink — memory management moves into the compiler)

C-2 gives the compiled tier deterministic lifetime management without adding a
collector, a root scanner, a write barrier, a heap layout, or a tuning parameter
to `belay_rt`. The lifetime **decisions** are compiler decisions; the runtime
keeps four local primitives and the region-tag dispatch. The written argument —
the theorem, the four obligations, the counted/unproven boundary, the reuse
ruling, and the TCB-shrink claim — is [`docs/RC-SOUNDNESS.md`](RC-SOUNDNESS.md).

**C2-1 — the analyzer and the emission.** `backend/rc.go` proves per-body
linearity over aggregates the body constructs, consuming whole-program
freshness summaries (`ResultFresh`) for call results. `backend/emit.go` places
`bel_rc_dup` at sharing sites and `bel_rc_drop` after the last use. Anything it
cannot prove — parameters, aliases, escaping uses, condition-named bindings,
scalars, region values — is COUNT: the count word is untouched and no drop is
emitted, so the mechanism never leaks and never guesses linear. `uint32_t rc` is
reserved on every shareable payload header from the start, so the counted and
linear paths share one layout.

**C2-2 — the two-pool fix.** The region tag is the dispatch key. Every
aggregate store goes through `bel_pool_store` / `bel_store_update` /
`bel_val_new_a`: crossing the boundary is a deep copy, never an alias and never
a retag. A region aggregate may not hold an RC child and an RC aggregate may not
alias a region child, so reclamation is armed: `bel_rc_drop` at zero frees the
counted payload block. The three C-1 §10.2 violations (`bel_record_with`,
`bel_map_set` / `bel_list_push`, `bel_val_new_a`) are closed; `TestTwoPool*` and
the ASan `rc` modes drive both directions.

**C2-3 — site-directed reuse.** A drop is a reuse site when the next top-level
statement constructs a fresh same-kind aggregate (`rcAdjacency`); the emitter's
stage order is the proof. `bel_rc_reuse` stashes a uniquely owned block in a
one-slot-per-class stash drained by the next same-kind `bel_agg_alloc`; a shared
block falls back to the decrement (the correctness guard), and a region block is
never reused. No free list, no size classes: the profile stays a function of the
code.

**Measured at N = 1,000,000 transitions** (`TestC2FoldBenchmark`):

| Arm | Peak RSS | Aggregate allocs | Payload mallocs | Reuse hits |
|---|---|---|---|---|
| compiled default (`BEL_RC_FREE`, reuse armed) | **12,856 KB** | 1,000,001 | **2** | **999,999** |
| compiled no-free (`-DBEL_RC_NO_FREE`) | 501,784 KB | 1,000,001 | 1,000,001 | 0 |
| interpreter baseline (the tracing-GC reference) | 14,116 KB | — | — | — |

The default arm is flat — 12,856 KB at N = 100,000 and at N = 1,000,000, a delta
of 0 KB — while the no-free arm grows past 500 MB: reclamation is real, and it
is invisible. `TestRCNoFreeByteIdentity` pins that the free and no-free builds
are byte-identical, and the differential corpus is 114/114 interpreted vs
compiled. The interpreter figure is labeled honestly: `belay run` on a bounded
recursive fold capped by the call-depth guard (K = 200), not an RC measurement.

**The TCB-shrink statement.** Memory management moved out of the runtime and
into the compiler. The runtime's memory surface is now `bel_rc_dup`,
`bel_rc_drop`, `bel_rc_reuse` (local count operations on one block — no
traversal of the live set, no root scan, no policy), `bel_agg_alloc` with its
one-slot-per-class stash (bounded state, no free list), and
`bel_pool_store` / `bel_store_update` (the two-pool dispatch C-1 §10.2 already
ratified). Lifetime decisions are all analyzer proofs plus those primitives —
not a collector whose behavior depends on timing, heap pressure, and a tuning
parameter. The C-1 audit artifact's §7 records the claim against the audit's TCB
table; the artifact is outside the repository and is never staged.

What C-2 deliberately does not do is named, not omitted: deep payload
reclamation outside a reuse site, ownership beyond freshness (a
consumed/borrowed summary pair), region memory beyond wholesale free, and
channels/tasks in the compiled tier. The compiled scheduler that followed
(C-3) owns the runloop accumulator root: `build` now lowers a runloop to C and
replays a baked trace, and `serve` hosts it against the live stream.

## Status: C-3 (a Belay web backend compiled to C)

**A checked Belay web backend compiles to one C binary: proofs, Perceus-RC
stability, sealed identity, pure-C serve, Landlock-confined.** C-3 is the arc
that makes the compiled tier a server, not just a batch process. A program that
declares routes compiles to a listener; a program that declares a runloop
compiles to a loop; a program that declares both gets one combined main that
serves routes and hosts the live loop. The language does not change: the
listener is deployment transport, the program never receives a socket, and
outbound net stays NONE. Every route and loop body was checked before it
lowered, and the compiled tier consumes the same checked artifacts
(`Program.Routes`, the runloop spec) the interpreter dispatches over.

**C3-1 — the vendored TCB.** Two third-party components, taken verbatim and
pinned by SHA-256: Monocypher 4.0.3 (BLAKE2b, ChaCha20/Poly1305, constant-time
compare, wipe) and picohttpparser at commit `dd573d8`. The manifest and the
audit claim are [`docs/VENDORED.md`](VENDORED.md); the claim is by
reference, and the Cure53 report's 3.1.1→4.0.3 delta is named rather than
inherited silently. No crypto or HTTP parser is written in-tree.

**C3-2 — the serve perimeter.** `backend/runtime/serve.c` adds the loopback
socket loop, the bounded allocation-free picohttpparser call, request limits
(header count, header bytes, body, total), the canonical response renderer, and
the replay driver. Framing ambiguity fails closed as malformed rather than
picking an interpretation; the accept loop is serialized and loopback-only.

**C3-3 — sessions, dispatch, route emission.** `backend/runtime/session.c` is
the opaque session store (D-SESS): OS entropy into a bearer token, only a
BLAKE2b-256 digest kept at rest, constant-time lookup, bounded oldest-born
eviction, rotation, revoke, and delete-on-expiry. `bel_rt_serve_route_dispatch`
matches method+path, binds path parameters, and runs the session preflight;
`backend/route_emit.go` derives the C route table from `Program.Routes` and
emits each checked body. **Routes-as-entry lands here:** the compiled serve
answers the same route inventory the checker audited, with no second table to
drift.

**C3-4 — the live loop, confinement, combined main.** `bel_rt_loop_host_*`
feeds the live inbox and pumps the loop; the serve tick advances it between
requests. The compiled server confines **itself** with Landlock, and the
startup order is pinned **bind, confine, accept**: the listener exists before
the ruleset is applied (so the ruleset needs no bind rule), and no request is
accepted before confinement. A runloop+routes program gets one combined main:
`--serve` hosts the live loop and answers routes, otherwise the baked trace
replays.

**C3-5 — parity and audit.** `TestServeParity` drives the compiled serve and
the interpreter's `belay serve` through real loopback sockets and compares
canonicalized wire bytes. For the three sequences both tiers answer — public
`/health`, `/me` with a valid token, `/me` with a bogus token — the status
line, sorted headers, and body are byte-identical (with `Date`/`Connection`
dropped because they are transport bookkeeping, not the program's contract).
The C-3 serve surfaces join the C-1 audit; the audit artifact is outside the
repository and is never staged.

**The named limitation is closed (AP-2):** `identity.login` **compiles**. A
compiled login route mints a session (the `login(p)` contract — verify then
login; the kernel does not know passwords) and the serve adapter sets the
cookie from a request-scoped side channel, so the token never enters the value
model. `principal`/`logout`/`verify_csrf` resolve the presented session through a
per-request token the transport holds; a `Session` value stays tokenless. The
opaque session store is shared by both tiers. The compiled serve is also the
ScratchDB demo tier:
a live loop with a mapped database is refused with `E_RUNLOOP_RUNTIME` (a
second db client would contend with the loop's own Gym), and real-data C
bindings remain future work. The only other `E_RUNLOOP_RUNTIME` case is `serve`
refusing a declared loop with no `--loop-events` stream — a loop with no
producer would never receive an event.

The C-2 memory model is unchanged underneath the serve tier: the request path
allocates through the same arena/RC discipline, and the listener is a
short-lived, fuel-bounded process. C-3 adds surface, not a new runtime policy.

## Status: MF (the multi-file arc — one construct, three consumers)

MF turns the file into a source and the **project** into the program. The arc
is one construction and three consumers: the CONSTRUCT resolves N sources once
(the module table, exposure, qualified calls, provenance, one dictionary), the
checker judges that resolved program, and `run`/`build`/`serve` execute or emit
it. The invariant is structural — the runtime sees what the checker sees
because they consume one artifact, not because two code paths promise to agree.

**MF-1 (the construct, the legacy removal).** `construct.Program` is the
neutral resolved program. The checker consumes it; no engine re-resolves. The
implicit legacy module (a headerless file exposing everything) is deleted: a
missing header is `E_PARSE`, and an unqualified cross-file reference is always
`E_PRIVATE`. There is no runtime exception left to mirror. `go test ./construct`
pins determinism, the duplicate-module collision, the private boundary, and the
missing-header repair.

**MF-2 (the doors consume).** `check`, `run`, `build`, `serve`, and `test` take
one explicit sorted source list (`belay check a.belay b.belay`,
`belay run src/`). A directory expands to its immediately contained `*.belay`
files; a single file is a project of one. `belay test` gains project mode while
keeping single-file records. Cross-file spawn checks (the run pin is MF-3), and
the exposure diagnostics centralize in resolution.

**MF-3 (the engines).** The interpreter builds its tables from the project, the
C backend lowers the project to one translation unit, and monomorphization is
project-wide: two files instantiating `same<T>` at `Int` emit one
`fn_same__Int`. Qualified generic calls instantiate like the bare form. The
runtime tables are project-wide for functions, types, routes, foreigns, worlds,
interfaces, and capabilities. `Digest()` pins the sorted source set + world, and
multi-file differential fixtures run byte-identical at seeds 1 and 42.

| Piece | State |
|---|---|
| `backend.EmitProgram` lowers the project construct to one C translation unit in deterministic load order | done (MF-3) |
| Project-wide monomorphization: the door concatenates every file's instantiation records (preserving call sites), and the backend dedupes emitted copies by `(Function, TypeArgs)` — one `fn_same__Int` for every caller | done (MF-3) |
| Qualified generic calls instantiate: `lib.same(x)` infers and records its concrete combination like the bare form | done (MF-3) |
| Multi-file differential fixtures (`backend/testdata/differential/multifile/{mf_types,mf_records,mf_strings,mf_aggregates,mf_arena,mf_routes,mf_mono}`), interpreter vs native byte-identical at seeds 1 and 42 | done (MF-3) |
| Cross-file spawn determinism pin: two tasks declared in two modules resolve from the project `Fns`/`Order` tables and repeat byte-identically at one seed; C still refuses tasks | done (MF-3) |
| Cross-file serve E2E: `domain.belay` declares the role/scope/foreign/capability/world and `app.belay` the routes; world `local` + mapped `go.sqlite` serve the scoped read over HTTP | done (MF-3) |
| `(*construct.Program).Digest()`: SHA-256 over the sorted `(name, bytes)` set + world; stable under reordering, different on a changed file | done (MF-3) |
| Permutation pin: the construct sorts the merged consumer + admitted-pack set canonically before any pass — diagnostics, `Digest()`, and emitted C are byte-identical under every authorship order (construct + backend tests, three orders) | done (MF-3) |

**MF-4 (the honesty pass).** The corpus now covers the project format: a
`testdata/redteam/<name>/` directory with `src/` (or an explicit `sources`
manifest) is one fixture, and its root per-door sidecars (`check.expect`,
`run.expect`) pin one verdict each. Six `mf_*` fixtures join the corpus — the
cross-file qualified call (`check`), the cross-file spawn (`run`, prints
`cross`), the cross-file route (`check`, serve-shaped), the qualified private
escape (`E_PRIVATE`), the duplicate module (`E_COLLISION`, two same-named files
named by `sources`), and the missing header (`E_PARSE`). The grammar's M19
section states the final runtime rule, the door contract, and this fixture
format; README and GRAMMAR match the shipped behavior. The corpus is
**114/114**.

### The arc's final state

| Batch | Landed | State |
|---|---|---|
| **MF-1** | the CONSTRUCT + the legacy implicit module removed | landed |
| **MF-2** | the doors consume the construct (explicit sorted source lists, project-mode `test`, cross-file spawn check) | landed |
| **MF-3** | C parity multi-file (one TU, project-wide monomorphization, the qualified-generic fix, `Digest()`) | landed |
| **MF-4** | the corpus covers the project format; the docs truth the arc | landed |

Deferred and named: the **type-reference narrowing** (rule 9 — unqualified
cross-module type references in signatures stay allowed), **nested directory
recursion** for door expansion, the **typed-keys note**, and the **pack redesign
against MF's reality** (packs are still not loaded; MF makes code libraries
designable). Incremental checking and separate compilation remain named
futures; the construct digest is their hook.

## Status: the verb reference (machine-derived, cannot rot)

The primitives and built-in verbs used to be scattered across GRAMMAR prose,
the gym dispatch tables, and the checker's Base registry. `belay verbs` makes
the reference machine-derived: it reads the same tables the compiler dispatches
from, so a verb cannot appear in one place and be missing from another.

| Piece | State |
|---|---|
| `belay verbs [--json]`: every built-in verb and primitive with name, signature, source (capability family, `base-condition`, or `primitive`), and any declared `ensures` | done |
| Deterministic ordering: primitives, then Base condition verbs, then capability families alphabetically, then name | done |
| `belay verbs --markdown` generates `docs/BUILTINS.md`; the checked-in file is pinned to that output by a test | done |
| Completeness pin: a test parses the interpreter's `call*` dispatch switches and fails if a dispatched verb is absent from the reference | done |
| Governed flags are referenced from `check/defaults.go`, not duplicated in the generated reference | done |

## Status: M34

| Piece | State |
|---|---|
| Lexer, parser for all six declaration forms | done |
| Parsed bodies: `let` bindings, `when` branches, implicit-return expression | done |
| `when` one-idiom branches: else-when chains, Bool-symbol conditions, Base condition verbs | done (M9a) |
| Branch assumptions in VCs (condition in the then body, negation in the else body) | done (M9a) |
| `dispatch` over a law-declared partition; set-equality exhaustiveness (`E_DISPATCH`) | done (M9b) |
| `belay migrate`: legacy if/else -> when, deterministic proposed condition verbs, `-w` | done (M9b) |
| `++` String concatenation at the additive tier; `+` stays Int-only (M10) | done |
| Type-directed builtin methods: `String.len/prefix/suffix/contains/quote`, `Int.to_str` | done (M10) |
| UTF-8 byte semantics: `len` is byte length; `quote` escapes non-ASCII bytes | done (M10) |
| len-concat rewrite (`len(a ++ b)` = `len(a) + len(b)`); strings opaque in proofs | done (M10) |
| SMT-LIB2 emitter written in Belay: `when` dispatch, `List<SmtRow>` rows (M11/M15.5) | done |
| Emitter rewritten with interpolation + multi-line frame; assembly is `List.join` (M17.5) | done |
| Differential harness: Belay emitter bytes == `vc.SMT()` for every VC shape | done (M11, re-checked M17.5) |
| z3 accepts Belay-emitted text unchanged; verdicts and counterexamples match | done (M11, re-checked M17.5) |
| Emitter length laws (wrappers, interpolation, prefix/suffix, frame, sum) proven by the gate | done (8 + 3 at M17.5) |
| Law claim operands carry the body term grammar: arithmetic, `len(term)`, `++` (M12) | done |
| `len_concat` central law: `len(a ++ b) == len(a) + len(b)` proven by construction (M12) | done |
| Translation-level laws: no matching function + fully translatable terms -> PROVEN (M12) | done |
| Nonlinear law terms (`var * var`) stay UNKNOWN on the fast path with a recorded skip (M12) | done |
| Bitblast-retry tier: UNKNOWN nonlinear/div claims re-encoded over BV64 (M13) | done |
| Ring identities `a*b == b*a` and `(a+b)*(a-b) == a*a - b*b` PROVEN by bitblast (M13) | done |
| `belay proof` bitblasts by default; `belay check` never does; `--bitblast=false` disables (M13) | done |
| `/` and `%` in bodies and law terms, pinned to Go truncation across interp/C/BV64 (M13) | done |
| `divisible_by(x, n)` Base condition (`x % n == 0`), bitblast-PROVEN (M13) | done |
| INT64_MIN / -1 wrap parity: Go wraps to INT64_MIN (r=0); C matches (M13) | done |
| `type` struct declarations: fields, `where` field claims, `taint` markers (M14a) | done |
| `enum` sum declarations with optional typed payloads (M14a) | done |
| Memberwise construction `Name(field: value, ...)`; enum case construction `Name.case(v)` (M14a) | done |
| Construction checking: branch-proven claims statically verified, no runtime check (M14a headline) | done |
| Unprovable field claims record INFO `field_checks` (runtime check is M14b) | done |
| Claim contradicted by context -> `E_CLAIM`; malformed construction -> `E_TYPE` (M14a) | done |
| Field invariants propagate through field access; `taint` field reads are `Tainted<T>` (M14a) | done |
| Enum dispatch: exhaustiveness from the declaration, payload binding, `E_DISPATCH` (M14a) | done |
| Project-wide type declarations; duplicate type names -> `E_COLLISION` (M14a) | done |
| Runtime record values: construction, field reads, canonical rendering (M14b) | done |
| Runtime field-claim guards inserted only for INFO-recorded claims; parity interp/C (M14b) | done |
| Record update `{ recv | field = value }`; changed-field claims re-checked (M14b) | done |
| Enum construction, enum dispatch with payload binding at run time (M14b) | done |
| Derived structural equality for records and enums (M14b) | done |
| Differential fixtures pin records/enums/update/guards byte-identical interp vs C (M14b) | done |
| `List<T>` / `Map<K, V>` as first-class types; bracket literals `[...]`, `[:]` (M15) | done |
| Collection literals require an expected type; bare literal -> `E_TYPE` annotate hint (M15) | done |
| Parametric methods: List len/push/get/first/sum/count; Map get/set/len/keys/values (M15) | done |
| Static bounds on literal index/known length; otherwise `E_RUNTIME` index/key checks (M15) | done |
| Insertion-ordered maps (parallel key/value arrays); deterministic iteration/rendering (M15) | done |
| Comprehensions `[expr for x in xs where cond]`: Bool filter expression, `List<U>` result (M15) | done |
| Element-wise taint composition through List/Map wrappers (M15) | done |
| len-append rewrite `xs.push(x).len() == xs.len() + 1` proven by construction (M15) | done |
| Differential collections fixture byte-identical interp vs C; immutable push/set (M15) | done |
| Base `Result<T, E>` enum + `LookupError` error enum, available without declaration (M16) | done |
| Parameterized enum checking expected-type-directed; bare `Result.ok` -> `E_TYPE` annotate hint (M16) | done |
| Typed error enums in signatures; undeclared/non-enum error type -> `E_RESULT` (M16) | done |
| Base type names reserved; user `Result`/`LookupError` declaration -> `E_COLLISION` (M16) | done |
| Lookup misses (`get` OOB, missing key, `first` empty) return `Result.err` values, not crashes (M16) | done |
| Law violations stay `E_RUNTIME`: div-by-zero, field claim, dispatch fallthrough (M16) | done |
| Nullary enum case values (`AuthError.denied`); user-raised `Result.err` (M16) | done |
| Dispatch over `Result` binds payloads at their substituted types (M16) | done |
| Differential Result fixture byte-identical interp vs C (M16) | done |
| Interpolation `$name`/`${expr}`: segments kept, authored canonical shape (M17) | done |
| Interpolation evaluates as its `++` chain; display rule shared by interp and C (M17) | done |
| Interpolation displayability checked; `Tainted<T>` part is `E_TAINT` (sink) (M17) | done |
| Interpolation length claim PROVEN by construction (len-concat); non-String part UNKNOWN (M17) | done |
| Multi-line `"""` literals with Swift-style indentation stripping (M17) | done |
| Methods: String split/trim/replace/starts_with/ends_with/upper/lower; List<String>.join (M17) | done |
| ASCII-only case mapping documented; split/replace edge rules pinned (M17) | done |
| Differential M17 fixture byte-identical interp vs C (interp, multi-line, methods, UTF-8, `\$`) (M17) | done |
| `belay migrate` escapes `$` in ordinary literals (string-aware, idempotent) (M17) | done |
| Self-hosted emitter readable via interpolation + `"""` + `List<SmtRow>`/`join`; no recursion ceiling (M17.5) | done |
| Differential + z3 + law gates re-run on the rewritten emitter; byte-identical (M17.5) | done |
| `interface NAME [read] [extends A, B]`: declared method sets with contracts (M18a) | done |
| `impl Iface for T`: explicit satisfaction, exact method set, canonical signatures (M18a) | done |
| Interface contracts are impl obligations; `belay proof` decides them (M18a) | done |
| `capability NAME: A, B`: a head bound to its authority set (M18a) | done |
| Precise capability typing: declared method returns are known; Unknown retired for declared heads (M18a) | done |
| `E_NO_CAP` precision: names the missing interface, not an opaque head (M18a) | done |
| Structural GET-safety: declared read closures, deny by default, name heuristic retired (M18a) | done |
| Base interface/capability tables; interfaces, capabilities, types, enums share reserved names (M18a) | done |
| Print value-position v0 boundary: capability-method arity checked, argument types not yet (M18b) | documented |
| `world NAME { capability ... }`: named capability profiles (M18b) | done |
| Base world `demo` = the gym profile; `DbCapability` provides read-only `DbRead`, no network (M18b) | done |
| Worlds narrow, never widen: a world entry is a subset of the capability's declared set (M18b) | done |
| `--world NAME` on `check`; the default is `demo`; a declared-root project world runs, a rootless world is check-time only (M18b/M28b) | done |
| `E_WORLD`: a declared capability/interface the target world does not provide (M18b) | done |
| Dispatch via declared tables: interface-typed params bind and run; C backend matches (M18b) | done |
| `Gym.VerifyWorld`: the runtime must implement every method a world's interfaces require (M18b) | done |
| Undeclared `Capability`-suffixed heads are `E_UNKNOWN_TYPE`; no legacy opaque boundary remains (M26) | done |
| `module NAME exposing (item, ...)`: explicit module header, name = file basename (M19) | done |
| `use NAME` / `use NAME as ALIAS`: namespace imports; qualified access `module.item` (M19) | done |
| Expose lists: fn/type/enum only; routes, foreigns, laws, verbs, worlds are project-scoped (M19) | done |
| Two-state visibility: exposed vs file-private; cross-module enforcement, E_PRIVATE + hint (M19) | done |
| Monotone exposure: append is free; narrowing is a reviewed expose-list diff (not compile-gated) (M19) | documented |
| Implicit legacy modules (no header) expose everything; pre-M19 cross-file calls stay valid (M19) | documented |
| One dictionary: duplicate item names across modules remain E_COLLISION (M19) | documented |
| Qualified cross-module calls type and prove via `Call.Target`; self-qualified calls run in interp and C (M19) | done |
| `fn f<T: Bound>(...)` / `verb v<T: Bound>(...)`: inline type parameters with interface bounds (M20) | done |
| Type parameters are an explicit abstract-but-bounded type kind; unknown still unifies freely (M20) | done |
| Generic bodies checked ONCE with T abstract (the Dafny model); `<` admitted for an Ordered T (M20) | done |
| Bound satisfaction at call sites via declared impls; `E_TYPE` "`Foo` does not satisfy `Ordered`" (M20) | done |
| Generic contracts PROVEN once for all T satisfying the bound, with the bound's laws as quantified assumptions (M20) | done |
| `Ordered`: the first Base value-type interface, with irreflexivity, transitivity, and asymmetry laws (M20) | done |
| Base `impl Ordered for Int` (int64 order) and `impl Ordered for String` (byte order) (M20) | done |
| Per-impl Ordered laws: Int 3/3 PROVEN; String byte-order laws honestly UNKNOWN (M20) | done |
| `<`/`<=` over String (byte-lexicographic), identical in interp and C (M20) | done |
| C monomorphization: one function per USED type combination, calls rewritten, unused emits nothing (M20) | done |
| Compound contract claims (`ensures !less(b, a)`) via the claim grammar (M20) | done |
| Interpreter erases type parameters (tagged values); the checker's generic proof covers runtime (M20) | documented |
| Generic cross-module calls and expected-type-directed generic inference are future work (M20) | documented |
| Taint propagates through field access on `Tainted<R>` (`Tainted<FieldType>`) and opaque method receivers (`Tainted<Unknown>`) (M22) | done |
| Capability-method arguments are flow-checked against declared param types (`Print` stays value-polymorphic but rejects taint) (M22) | done |
| Interpolating a record/enum that carries a `taint` field (or nested `Tainted<...>`) is `E_TAINT` (M22) | done |
| Fast Int-path arithmetic carries no-overflow range guards; a claim is PROVEN only if the guard is entailed (M22) | done |
| Bitblast BV64 tier remains the complete-for-wrapping backstop; overflow does not promote UNKNOWN to VIOLATED (M22) | done |
| Field-claim interval prover refuses overflow-possible terms and records a runtime `FieldCheck` (M22) | done |
| `foreign trusted` requires a system-signed `.belay-audit` grant (file is transport); `--allow-unaudited-trusted` is the escape (M22) | done |
| Map-literal `len` is exact only for distinct static keys; duplicate/opaque keys leave it uninterpreted (M22) | done |
| `belay check` runs a z3-free contract prover: proven/violated/unproven as structured non-fatal items (M22) | done |
| `fs.read` / `db.row` return `Result<_, LookupError>`; the `E_RUNTIME` set is the law-breakage set (M22) | done |
| Every red-team bypass fixture is a regression test in `testdata/redteam/` (M22) | done |
| Contract and `when` citations resolve against one vocabulary; a typo is `E_UNMATCHED_WORD` with did-you-mean candidates (M23) | done |
| Core opaque vocabulary recorded (`syntax.CoreContractVerbs`); declared-but-opaque verbs stay opaque Bool (M23) | done |
| Dispatch partition case words resolve too, with the partition's verbs in the candidate set (M23) | done |
| `belay migrate` inserts after `module`/`use`, splits dotted operands, preserves comments, conditional `$` escape (M23) | done |
| Migrate placeholders are non-self-citing REVIEW stubs; migrate -> check round-trips green (M23) | done |
| Base condition verbs in value position: `let ok = is_positive(n)` types Bool and runs (M25) | done |
| Capability methods in value position keep declared returns and record effects (M25) | done |
| Field read on a known enum is check-time `E_TYPE` with a dispatch hint (M25) | done |
| Interface impl obligations are the union of every composed contract; user-interface laws discharged from the project table (M26) | done |
| `impl <authority> for Int/String/Bool` is `E_INTERFACE`; composed signature conflicts diagnosed (M26) | done |
| Program-scoped `law`s enter the z3-free `check` prover (never silently green) (M26) | done |
| Unary negation carries the int64 range guard; vacuous proof exits 3 unless `--allow-vacuous` (M26) | done |
| Undeclared `Capability`-suffixed heads are `E_UNKNOWN_TYPE`; gym binds declared heads only (M26) | done |
| Deep Print taint, route return taint, sibling update claims, fail-closed `NotExpr` guards, static arity, opaque `when` rejection (M26) | done |
| `.belay-audit` grants pin the foreign declaration's SHA-256, not just its name (M26) | done |
| `chan<T>` is an applied Base type head; `chan<Ghost>` is `E_UNKNOWN_TYPE` (M27) | done |
| Base channel vocabulary: `ChanMake`/`ChanSend`/`ChanRecv`/`ChanClose` + `ChanCapability` in the demo world (M27) | done |
| Channel verbs typed structurally from `chan<E>`; `send` flow-checks the element and `recv` returns `Result<E, ChanError>` (M27) | done |
| `ChanError` closed/full/empty are values; drain-before-closed and idempotent close (M27) | done |
| Channel creation takes its element from the annotation; a bare `chan` fails closed at send/recv (M27) | done |
| Taint through channels: `Tainted<String>` -> `chan<String>` is `E_TAINT`; `chan<Tainted<String>>` is honest (M27) | done |
| `chan_roundtrip` contract PROVEN (value contract; delivery runtime-tested) (M27) | done |
| Channels are interpreter-only: `belay build` refuses with `E_BUILD` (M27) | done |
| `spawn("name", args...)` spawns a same-file fn; args typed positionally, taint-preserving (M28a) | done |
| `poll(t) -> TaskStatus` (running/ok/crashed(reason)); a task crash is a value (M28a) | done |
| Deterministic scheduler: FIFO ready queue, seed-derived pick, same program+seed identical (M28a) | done |
| Unbuffered rendezvous (`new(0)`): send/recv suspend; FIFO waiters; close wakes with `closed` (M28a) | done |
| Deadlock is `E_DEADLOCK`; an unpolled crash fails the run closed; fuel is shared across tasks (M28a) | done |
| Task programs are interpreter-only: `belay build` refuses with `E_BUILD` (M28a) | done |
| Channel-aware VC (delivery axioms) deferred; the value contract stays PROVEN (M28a) | done (deferred) |
| `world` bodies accept `fs_root: "path"`; roots content-checked at load (`E_WORLD`) (M28b) | done |
| `belay run --fs-real` is the human grant; root-declaring worlds also run sandboxed (M28b) | done |
| Structural confinement: relative/absolute/`..`/symlink paths stay inside declared roots (M28b) | done |
| Confined read misses are `Result` values; write/delete denials are `E_FS_CONFINE` (M28b) | done |
| Sandbox and real tiers produce the same value shapes for the same program (M28b) | done |
| Real-fs worlds are interpreter-only: `belay build` refuses with `E_BUILD` (M28b) | done |
| `belay test`: laws evaluated over a bounded deterministic Int domain (`-2..2` + int64 boundaries), seeded (M29) | done |
| Law sampler reuses the runtime evaluator; a false sample is a counterexample, a pass is evidence not proof (M29) | done |
| Non-Int or call-shaped laws are `unsampleable` with a reason, never silently skipped (M29) | done |
| Contract claims as tests: violated fails, unproven is non-fatal (matching `check`) (M29) | done |
| Red-team corpus sidecars `{tool, expect}`; missing and orphaned sidecars both fail (M29) | done |
| Corpus `run` entries execute twice per seed; divergence is a determinism failure (M29) | done |
| `belay test` emits `{seed, tests, counts}`, exits 1 on any fail; `--seed` default 1 (M29) | done |
| Generation pass verified all 89 corpus sidecars; the `check`/`run` divergence is closed by M30 | done |
| One shared obligation gate (`gateProject`) consumed by check/run/test; `run` gates before execution (M30) | done |
| Interface- and impl-method contracts audited; the impl audit binds `result` to the body when decidable (M30) | done |
| Spawn records the callee's `requires` as a call obligation; contract operands resolve to params/locals (M30) | done |
| Canonical `.belay-audit` resolves upward to the repo root; a sibling grant is refused without the flag (M30) | done |
| Duplicate grant name -> `E_FOREIGN` ambiguity; hash-mismatch labels fixed; `proof` accepts the escape flag (M30) | done |
| Sampled-only law verdict is `sampled` with its own count, never `pass`; a claim-free file is `unsampleable` (M30) | done |
| Recursive corpus discovery (nested fixtures/sidecars explicit); named-arg user precedence over Base verbs (M30) | done |
| M22 refined: an undecided claim teaches, a decided-violated claim is a fatal `E_COUNTEREXAMPLE` (M30) | done |
| Dispatch in value position: `let x = dispatch ...` and a top-level trailing dispatch yield the taken branch's value; statement form unchanged (M31) | done |
| Value-mode dispatch agrees every branch type (`E_TYPE` naming both), and exhaustiveness is checked identically in both positions (M31) | done |
| Dispatch-expression tick parity: interp and C charge 2 (value) / 1 (statement); a `${...}` hole rejects dispatch with "bind it first" (M31) | done |
| Body-aware check proving: fn/route `result` binds to the body, reflexive linear terms decide under wrapping; unbounded claims stay unproven (M31) | done |
| INFO `field_checks` carry the proving-context hint (`when` branch + caller `requires`) (M31) | done |
| `E_UNKNOWN` for an opaque verb citation says "opaque by design", never a rewrite suggestion (M31) | done |
| Operator `when` conditions teach "name the predicate: `let a_first = a < b`" (M31) | done |
| `true`/`false` are reserved Bool body atoms; they check, run, compile, and interpolate (M31) | done |
| Unit bodies: a trailing effect (call / `when` without else) implies Unit; a non-Unit declared return is `E_TYPE "got Unit"` (M31) | done |
| Sandboxed foreigns run under a Landlock ruleset (scratch rw only; runtime rx; `/etc` not granted); preamble says `fs=landlock (scratch-only)` (M32) | done |
| The Landlock ruleset is applied by a re-exec shim, never the parent (irreversible, thread-scoped; the interpreter stays unrestricted) (M32) | done |
| No-Landlock kernels keep cwd-only with the loud `fs confinement: cwd-only (landlock unavailable)` preamble line (M32) | done |
| Real-fs opens use openat2 + RESOLVE_IN_ROOT beneath the M28b checks; `..`/symlink/magic-link races cannot escape (M32) | done |
| Hard-linked files (`st_nlink > 1`) are `E_FS_CONFINE` for read and write; writes verify before truncation (M32) | done |
| FIFOs, sockets, and device nodes are `E_FS_CONFINE` before I/O; a FIFO cannot block a run outside fuel (M32) | done |
| w3-01 hostile-foreign and w3-02 hard-link/FIFO fixtures are rejected; scratch read/write still works (M32) | done |
| `belay check --obligations` writes `obligations.json`: every unproven claim as `{surface, kind, claim, reason, what_would_decide_it}` (M33) | done |
| The work list omits proven claims and decided violations (a violation is an exit-2 diagnostic); the exit code is unchanged (M33) | done |
| Construction field claims discharge from the caller's `requires` (impl union) before any runtime guard is recorded — the Dafny well-formedness model (M33) | done |
| Discharge verdicts move in both directions; non-implying `requires` keep the guard, and a precondition that refutes a claim is `E_CLAIM` (M33, amended M34) | done |
| Dotted capability/interface calls carry their declared `requires` as call obligations; contractless methods generate none (M34) | done |
| A `RequiresDischarge` callee requires every call site to PROVE its precondition; an undecided obligation is `E_UNKNOWN` at check and run (M34) | done |
| Field-claim obligations are always materialized: empty non-nil `= no guards`, `nil = no summary`; check and run agree (M34) | done |
| Every diagnostic JSON carries a stable `id`: code + per-code ordinal in surface order (`E_TAINT-1`) (M33) | done |
| `belay check --diag-log FILE` appends `{id, code, surface}` JSONL; off by default, local-only, append-only (M33) | done |
| Telemetry contract: local-only default, opt-in sharing, never automatic — the compiler ships only stable IDs (M33) | documented |
| Canonical formatter with round-trip guarantee | done |
| Structured errors (`E_PARSE`, `E_UNMATCHED_WORD`, `E_COLLISION`, `E_TYPE`, `E_CLAIM`, `E_INTERFACE`, `E_PRIVATE`, `E_TAINT`, `E_RESULT`, `E_DISPATCH`, `E_HOLE`, `E_NO_CAP`, `E_GET_SAFETY`, `E_FUEL`, `E_RUNTIME`, `E_FOREIGN`, `E_NO_MAIN`, `E_BUILD`, `E_DEADLOCK`, `E_FS_CONFINE`, `E_COUNTEREXAMPLE`, `E_UNKNOWN`) | done |
| CLI driver: `fmt` (`-w`), `parse`, `check`, `proof`, `run`, `test`, `build`, `migrate` (`-w`) | done |
| Route-name collision detection (`E_COLLISION`) | done |
| Bidirectional body checking: env, literals, `let`, symbols, calls | done |
| Capability parameters and effect recording (opaque results) | done |
| Typed holes (`...`) with expected types and in-scope candidates | done |
| Tree-walking interpreter over the checked body surface (`belay run`) | done |
| Gym profile: virtual fs, seeded ScratchDb, logical clock, seeded random, print, audit | done |
| No net in the gym (`E_RUNTIME`); foreign calls without a mapping (`E_FOREIGN`) | done |
| Out-of-process foreign harness: line-delimited JSON on stdio, one call per process | done |
| Enforced bounds: `unshare -r -n` net namespace, scratch cwd, per-call timeout, minimal env | done |
| Sandboxed vs trusted tier selected from the `foreign` declaration | done |
| Trusted tier: declared (audit-facing) bounds, still out of process | done |
| Enforcement verification: `try_net` fails inside the namespace (headline test) | done |
| Harness preamble records tier, bounds, accepted risks, and degradation warnings | done |
| `--foreign NAME=path`, `--no-enforce`, `--foreign-timeout` on `belay run` | done |
| Fuel-bounded evaluation (`E_FUEL`) and a call-depth guard | done |
| Seeded reproducibility: the same `--seed` gives identical output | done |
| VC generation over integer claims, opaque terms, and call sites | done |
| z3 subprocess kernel: SMT-LIB2 out, verdict/model in | done |
| Three-verdict honesty rule: PROVEN / VIOLATED / UNKNOWN | done |
| Counterexample emission (`E_COUNTEREXAMPLE`) with model values | done |
| Central laws bound over matching functions; vacuous laws reported | done |
| VERBS registry: `vSEMVER`, duplicates, append-only use-before-define | done |
| Multi-file project loading, shared symbol table, cross-file `E_COLLISION` | done |
| Cross-file call resolution: fn, foreign (bounds/risks), external | done |
| Capability requirements at call sites (`E_NO_CAP`; precise missing-interface hint, M18a) | done |
| Cross-file `requires` obligations composed as caller VCs | done |
| GET-safety enforcement (`E_GET_SAFETY`, structural read-interface classification) | done (M18a) |
| Taint tracking: `Tainted<T>` flow rule, `Tainted`/`Validated` wrappers (`E_TAINT`) | done |
| Foreign results `Tainted` by default; trusted-tier results clean | done |
| Taint through `let` bindings and `when`/`dispatch` branch joins; no runtime cost | done |
| Routes as runnable entry points (no socket; RUN-1 `--route`) | done |
| Real-data bindings (RUN-3: `RowStore` + audited `go.sqlite`; the C backend v1 has none) | done |
| C backend: one C function per `fn`, `bel_val` tagged-union runtime | done |
| C runtime: splitmix64 ScratchDb, Go-compatible PCG, fs/db/clock/random/print/audit | done |
| Differential testing: `belay run` vs compiled binary, byte-identical | done |
| C compiler probe (`cc`, `gcc`, `clang`); missing compiler degrades cleanly | done |
| C v1 limits: no foreigns, no net, routes not runnable entries | documented |
| Kernel-first self-hosting | partial (M11: emitter in Belay; inference and parser in Go) |

### Self-hosting boundary (M11, readable as of M17.5)

The proof gate's **text assembly** is written in Belay. `check.VC.SMT()` is
defined as `SMTPrefix` + every `(kind, text)` row + `SMTSuffix`, and
`testdata/selfhost/emitter.belay` produces exactly those bytes from the same
rows. As of the M17.5 rewrite the module reads like the SMT grammar it emits:
a `SmtRow` record carries `kind` and `text`, `row_line` dispatches on the kind
with `when`, each wrapper is one interpolated literal
(`"(assert $text)\n"`), the frame's fixed text is a multi-line `"""` block,
and `emit_rows` is `[line_of(r) for r in rs].join("")`. The pre-M17 form needed
generated row accessors and hand-written concatenation; the rewrite is the
**readability demonstration** of the self-hosting path.

The differential harness (`check/selfhost_test.go`) runs the Belay module in the
same interpreter/gym path as `belay run --seed N`, compares byte-for-byte with
the Go renderer for every VC in the corpus at seeds 1 and 42, feeds the
emitted text to the unchanged z3 runner, and requires identical verdicts and
counterexamples. An 83-row condition exercises assembly beyond the fixture
sizes. Assembly is a comprehension join now, so there is **no recursion-depth
ceiling** any more: the old ~250-row limit is gone.

What stays in Go — and what the milestone deliberately does not claim:

- **Term-level rendering.** Turning typed terms, sorts, sanitized symbols, and
  declaration text into SMT-LIB2 is still `check/vc.go`. The intermediate input
  is the row list (`VC.SMTRows()`), which is the seam: Go renders rows, Belay
  assembles text.
- **The row list is a first-class Belay value (M15.5 landed inside M17.5).** The
  M11 harness originally encoded rows as generated constant-returning accessors
  (`row_count`, `row_kind`, `row_text`) because Belay had no list literals. M15
  made lists values; M17.5 replaced the accessors with a real
  `List<SmtRow>` spliced into the module's `rows()` function. The splice now
  escapes `$` in generated literals so interpolation cannot re-read row text.
- **Type inference and the parser** remain Go. Both need data structures the
  body fragment does not have; M15 supplies lists and maps, so a Belay-written
  parser/inference kernel becomes buildable, but neither is implemented.

**Resolved in M12: the law form states length sums.** A quantified law claim's
term operands now share the body grammar, so `len(out) == len(a) + len(b)` is
expressible as a `law`. The translator's structural len-concat rewrite makes
`len(a ++ b)` equal `len(a) + len(b)` by construction: the flagship
`law len_concat` is PROVEN with no string theory and no function binding
(`testdata/proof_law_len_concat.belay`). The M17.5 rewrite states the emitter's
length laws directly on its interpolated literals: 8 PROVEN in `emitter.belay`
(the three wrappers, a two-hole `tagged_line` interpolation law, the frame's
total length, its 16-byte prefix, its 24-byte suffix, and the assembly-sum
identity) plus the 3 PROVEN claims in `emitter_laws.belay`.

M1 made input parseable and errors machine-readable. M2 makes bodies mean
something: it checks the boring, simply-typed core locally, records the
capability effects a signature grants and a body uses, and turns `...` into a
question the compiler answers instead of a hole it guesses. M3 makes claims
executable: contracts and laws become verification conditions, z3 decides them,
and a failure comes back as a concrete input, not proof-thrash. M3.5 makes code
executable: `belay run` interprets the same checked bodies against the gym,
where every effect is a capability the signature grants, every run is
reproducible from its seed, and a step budget makes non-termination visible
instead of hanging. M4 makes the seams hold: N files are one project, calls
resolve across files, callee capability requirements are checked at the call
site, callee `requires` claims become caller obligations decided by the same
proof gate, and GET routes are barred from write-class capabilities. M5a makes
the seam's bounds enforced rather than declared for the sandboxed tier: a
foreign binary runs out of process behind a harness that removes the network
with a user+network namespace, confines relative filesystem access to a fresh
scratch directory, kills calls that exceed their timeout, and records the
whole enforcement plan in the run's output. The trusted tier keeps the
out-of-process protocol but drops the wrapper: its bounds are an audit
artifact, and the README says so plainly. M5b adds a second execution target:
`belay build` lowers the same checked bodies to C, compiles them with the
system C compiler, and bundles a small runtime that reproduces the gym in C —
including the splitmix64 ScratchDb and the `math/rand/v2` PCG stream. The
headline promise is differential, not aspirational: for the same file and seed,
`belay run` and the compiled binary print byte-identical output, and the test
suite checks that across fixtures and seeds. M8 adds the flagship security
property: taint tracking. `Tainted<T>` is a wrapper property of ordinary types,
not a runtime tag. A tainted value may flow into another `Tainted<T>`, an
`Unknown` position, or a parameter explicitly typed to accept taint; it may
**not** flow into `Validated<T>`, a plain type, or a non-taint-accepting
capability argument. That is `E_TAINT`, reported with the flow path from the
tainted source (a parameter declaration, a `let`, or a foreign call) to the
sink. Decontamination is always explicit: a call whose declared result is
`Validated<T>`/clean, or a trusted-tier foreign. Nothing about this touches the
interpreter or the C backend — taint is static, so it costs zero at runtime.

### What works today

- `syntax` lexes and parses: `fn`, `route`, `foreign`, `verb`, `law`, `scope`,
  plus the `registry` file pragma.
- Function and route bodies are parsed as `let` bindings followed by one
  implicit-return expression. `...` is a typed hole.
- Branch conditions are **citation only** (M9a): `when is_negative(n) { ... }`
  or `when ok { ... }` for a Bool-typed symbol. `else when` chains nest in the
  else position. A comparison or arithmetic expression in a condition is
  `E_PARSE` with a migration hint; `if`/`else` are retired with the same hint
  (`belay migrate` automates the rewrite). A Base condition verb is also an
  ordinary **Bool expression** outside a condition (M25): `let ok =
  is_positive(n)`. Project verbs remain citation-only.
- Contracts use symbol citations only (`requires` / `ensures`), never an
  expression sub-language.
- Law claims support `== != < <= in and or implies`, plus `->` as a synonym
  for `implies`.
- The formatter is canonical: two-space indent, requires before ensures,
  alphabetical sections, one claim per line, a single trailing newline.
- Round-trip is tested on every fixture:
  `parse -> format -> parse` yields an equal AST, and `format` is a fixed
  point.
- Errors marshal to JSON with a stable code, exact line/column, and actionable
  hints (including did-you-mean candidates).
- `belay fmt` formats files or stdin canonically and rewrites files in place
  with `-w`; `belay parse` prints a one-line JSON summary per file; `belay
  check` parses, reports route-name collisions (`E_COLLISION`), and checks
  every body.
- **Multi-file projects (MF).** Every door takes an explicit sorted source
  list: `belay check|run|build|serve|test [flags] <source>...`, where a source
  is a `.belay` file or a directory that expands to its immediately contained
  `*.belay` files. Files declare `module NAME exposing (...)`; a headerless file
  is `E_PARSE`. One construct resolves the project once (one dictionary, one
  exposure table, provenance), and `check`, `run`, `build`, `serve`, and `test`
  all consume it, so a cross-file qualified call, a cross-file construction, a
  cross-file route, and a cross-file spawn resolve and execute the same way a
  same-file one does. Duplicate module names are `E_COLLISION`; a qualified
  private reference is `E_PRIVATE`; the C backend emits one translation unit
  with project-wide monomorphization. The corpus runs a project directory as
  one fixture (`testdata/redteam/mf_*`), pinned at **114/114**.
- Body checking is bidirectional and local: parameters and earlier `let`
  bindings form a lexical environment; literals, symbols, field selections,
  and calls infer against the declared return type and `let` annotations.
  Unknown symbols are `E_UNMATCHED_WORD` with candidates from the environment;
  known-vs-known mismatches are `E_TYPE` with both positions.
- Capability authority is **declared** (M18a). An `interface` declares a
  method set with contracts, an explicit `impl Interface for T` supplies it,
  and `capability Name: A, B` binds a head to its interface set. A parameter
  typed with a capability or a declared interface grants exactly the declared
  closure: every call is recorded as an
  effect, and its result is the interface method's declared return type, so
  `Unknown` is retired for declared heads. M26 rejects an undeclared
  `Capability`-suffixed head at declaration (`E_UNKNOWN_TYPE`): the historical
  `*` prefix was never part of the grammar, so there is no live legacy surface. Capability-method **arity** is checked;
  argument **types** are the M18b boundary (the `Print` value-position gap).
- Interfaces are checked structurally. `interface NAME [read] [extends A, B]`
  composes acyclic method sets; an unknown extends target, an inheritance
  cycle, or a composed method declared twice with different signatures is
  `E_INTERFACE`. `impl Iface for T` requires a declared concrete type, exactly
  the interface's method set, and canonically equal signatures; a duplicate
  `(interface, type)` pair across files is `E_COLLISION`. Each impl body is
  checked exactly like an `fn` body, and its interface contracts become proof
  obligations.
- Typed holes (`...`) report `E_HOLE` with the expected type from context
  (return position, `let` annotation, or call argument) and the in-scope
  symbols whose types fit. With M18a precise typing, a declared capability
  result is a candidate only when its declared type fits; the retired opaque
  `row: Unknown` candidate is therefore excluded honestly. Holes are never
  filled automatically.
- Taint is a wrapper property of types: `Tainted<T>` and `Validated<T>` use the
  existing type-application syntax, and no built-in registry is needed — any
  type named `Tainted<...>` carries the property. `E_TAINT` names the source
  position and the sink position, so the flow path is explicit:
  `belay check testdata/taint/injection.belay` reports a `Tainted<String>` user
  input reaching a `Validated<Sql>` sink at 9:13, sourced at 7:1. The
  sanitized variant checks clean. Foreign results are `Tainted` by default; a
  trusted-tier foreign returns a clean value because the human audit bought
  that. There is no implicit conversion: the explicit `validate(...)` (or any
  call whose declared result says `Validated<T>`) is the design, and taint is
  purely compile-time, so the interpreter and C backend are unchanged.
- The M9a **provability boost**: a `when` condition becomes an assumption in
  the branch body's VC, and its negation becomes the else body's assumption.
  `testdata`'s `TestWhenBranchAssumptionProves` proves `ensures smt.le(0,
  result)` for both `when is_negative(n) { -n } else { n }` and the
  Bool-symbol form — 4 claims, 0 violated, 0 unknown under z3. Base condition
  verbs (`is_positive`, `is_negative`, `is_zero`, `is_less_than`, ...,
  `in_range` [half-open `[lo, hi)`], `expired` [`now > t`], `is_empty`,
  `nonempty`) encode as real SMT relations, not opaque predicates. The same
  verbs execute as citations and as **value-position Bool expressions** (M25):
  `let ok = is_positive(n)` types `Bool`, records any effects in its
  arguments, and runs identically in the interpreter and C backend.
- **Dispatch over law-proven partitions (M9b).** A partition is one law with
  one quantifier and one `or` chain of single-argument Bool verb calls:
  `law account: for u: Account; is_active(u) or is_locked(u) or is_closed(u)`.
  `dispatch u on account { when is_active(u) { ... } ... }` must cite exactly
  that verb set — set equality, with missing/extra/duplicate verbs reported as
  `E_DISPATCH` naming them. A missing law is `E_DISPATCH` ("declare the
  partition law first"). The law does double duty: it is the totality claim
  (proved by the normal proof gate) and the dispatch declaration. The
  interpreter runs the first true case; no true case is `E_RUNTIME`
  ("dispatch fell through — partition violated?"), and the C backend lowers the
  chain identically (differential-tested).
- **`belay migrate` (M9b).** Works on raw text because the parser rejects
  if/else by design. A Bool-symbol condition becomes `when ok`; a comparison
  `a < b` becomes `when is_a_under_b(a, b)` with a proposed `verb` declaration
  (`ensures is_less_than(a, b)`) emitted in the file. Naming rule:
  `is_<lhs>_<under|at_most|equal|not_equal|over>_<rhs>`. Dotted operands become
  legal slugged parameters (`r.balance` -> `r_balance`) while the call site
  keeps the path. Arithmetic/other conditions get a generic
  `is_condition_<params>` proposal whose ensures line is a non-self-citing
  REVIEW stub (`ensures is_equal(0, 0)` plus a `# REVIEW:` comment), because
  the contract DAG forbids self-citation. The proposed block is inserted after
  leading comments and any `module`/`use` header. Default mode prints a unified
  diff; `-w` rewrites in place. Migration is idempotent (a comment-bearing
  no-op is returned byte-for-byte), and the migrated fixtures are generated by
  the tool itself.
- **`belay verbs` (machine-derived reference).** One command lists every
  built-in verb and primitive with its signature, source, and any declared
  `ensures`: capability verbs from the gym dispatch tables, Base condition
  verbs from the one table the checker and proof gate read, and type-directed
  primitives from `builtins.Methods`. Ordering is deterministic, `--json` is
  the agent surface, and `--markdown` regenerates `docs/BUILTINS.md`. A
  completeness test parses the interpreter's dispatch switches, so a new verb
  cannot be added without appearing in the reference.
- **`belay packs install` / `lock` / `verify` (PK-5, PK-4).** The human flow
  is **install → lock → use**, and the trust events are deliberately separate.
  `belay packs install <owner/ident> --from <local-dir>` copies a pack tree
  into `<root>/packs/<owner>/<ident>/`, refuses a tree carrying
  `.belay-policy`/`.belay-audit` (`E_PACK_TRUSTFILE`) before writing, reloads
  the copied bytes, recomputes the content hash, and prints it as the consent
  line: `packs install: acme/auth content_hash sha256:<hex> — pin it with:
  belay packs lock`. Install writes **no** pin, so the installed tree is inert
  until locked: `check` still refuses it with `E_PACK_UNPINNED`. `--force`
  replaces an existing install and is the update event; the following lock
  records the new hash. The v1 source is a local directory (remote fetch and the
  curated index are deferred with Q1), and every install is unblessed, so the
  command says so loudly: the pin is the trust root. The consumer's
  `.belay-audit` is both the audit file and the lockfile. `belay packs lock`
  resolves the project's `use pack` closure from the vendored
  `<root>/packs/<owner>/<ident>/` trees and writes every node's content hash as
  a canonical `pack <owner/ident> sha256:<hex>` line, preserving every non-pack
  line byte for byte and removing stale pins: locking is the explicit
  human-approved event, and it prints the added/updated/removed lines plus the
  unchanged count. `belay packs verify` re-resolves strictly against those pins
  and prints `packs verify: … ok`; a missing pin is `E_PACK_UNPINNED` naming the
  dependency and its parent, and a changed byte is `E_PACK_HASH_MISMATCH` naming
  both hashes. No command fetches during check, and none auto-updates a pin
  (R3).
- **String operations (M10).** `++` concatenates Strings at the additive
  tier and is left-associative, like `+`; `+` stays Int-only and rejects a
  String operand with the hint to use `++`. Built-in values expose
  **type-directed methods** resolved by the receiver's inferred type:
  `s.len() -> Int`, `s.prefix(n) -> String`, `s.suffix(n) -> String`,
  `s.contains(sub) -> Bool`, `s.quote() -> String`, and `n.to_str() -> String`.
  Arity and argument-type errors are `E_TYPE` naming the signature; an
  `Unknown` receiver keeps the M2 opaque rule. Strings are **UTF-8 byte
  sequences**: `len` is byte length, `prefix`/`suffix` count bytes and clamp
  (`n <= 0` is empty, `n >= len` is the whole string), and `quote` escapes
  non-ASCII bytes as `\xNN`, byte-identically with the C runtime. In proofs
  the string value is opaque; `len` is an uninterpreted function and the
  **len-concat rewrite** turns `len(a ++ b)` into `len(a) + len(b)`, so length
  claims over concatenations are decided by linear arithmetic:
  `belay proof testdata/proof_len_concat.belay` reports PROVEN. `to_str`
  exists so a Belay-written SMT-LIB2 emitter can render integers.
- Taint-aware boundary rules: a tainted branch taints a `when`/`dispatch`
  result (taint never disappears through a branch join); `==`/`!=` may compare a
  tainted value with its clean payload (comparison is not a sink); and
  capability parameters stay owned by `E_NO_CAP` rather than double-reporting
  under `E_TAINT`.
- `belay run` parses, checks, and then interprets one file. It runs `fn main`,
  or the sole function when there is no `main`; capability-typed parameters are
  bound from the gym, and non-capability entry parameters are refused
  (`E_RUNTIME`) rather than invented. Printed effects go to the run's stdout;
  the final value is rendered on its own line.
- The gym is the demo capability profile from the design note: an in-memory
  filesystem scoped under a virtual root (`fs`), a seeded deterministic
  ScratchDb (`db`), an append-only audit log (`audit`), a logical clock
  (`clock`), seeded randomness (`random`), and a print sink (`print`). `net`
  has no grant; any call reports "no network in the gym". A foreign with no
  binary mapping is `E_FOREIGN`; a mapped foreign runs out of process through
  the M5a harness (see below).
- Runs are reproducible: the same `--seed` produces identical ScratchDb rows,
  random values, and clock readings, so two runs of the same program are
  byte-identical. `belay run --seed 42 FILE` twice compares equal.
- Totality is a language guarantee, and the interpreter still enforces a hard
  fuel budget (default 100k steps, `--fuel N`). Exhaustion is `E_FUEL`, never a
  hang. A separate call-depth guard keeps a raised fuel value from exhausting
  the host stack.
- Runtime failures are structured JSON on stderr and exit 4: `E_FUEL`, a
  runtime `E_HOLE`, `E_FOREIGN`, `E_NO_MAIN`, and `E_RUNTIME` (unknown
  capability method with a did-you-mean list, bad capability argument, missing
  scratch file, empty or unprovided capability). Parse and check failures stay
  exit 2.
- `belay proof` generates a verification condition per `ensures` line, per
  same-file call whose callee has `requires`, and per central law claim. The
  function's `requires` and typed `let` bindings become assumptions; the claim
  is the goal, negated for the solver.
- z3 is run as a subprocess on a temporary SMT-LIB2 file (`z3 -smt2
  -T:<seconds>`). There are no bindings: the kernel is a translator plus a
  verdict/model parser. `--timeout` defaults to 5 seconds.
- A `sat` model becomes `E_COUNTEREXAMPLE` with the failing input values, the
  violated claim text, its line and column, and a repair hint. `unsat` means
  PROVEN. Anything else is UNKNOWN.
- **Unknown is never silently proven.** A claim outside the integer fragment,
  a satisfiable model over opaque verbs, a solver timeout, or a missing z3 all
  produce `E_UNKNOWN`; `belay proof` exits 3, distinct from exit 2 for a real
  violation.
- Central laws bind over every function whose parameter types match the
  quantifiers (exact match, same head, or a union alternative). A law with no
  matching function is VACUOUS when its terms cannot stand alone; if every
  claim translates fully (no opaque term, nothing unencodable), it is a
  **translation-level law** and is decided directly — `len_concat` is PROVEN
  this way by the len-concat rewrite. A law claim's term operands carry the
  body grammar (`+ - *`, unary `-`, `len(term)`, `++`); `++` is useful in
  `len` positions, where the rewrite is structural, and any other String use
  stays opaque. Nonlinear `var * var` and `/`/`%` terms are refused with a
  recorded skip and the claim is UNKNOWN on the fast path; with `belay proof`'s
  bitblast-retry tier they are re-encoded over BV64 and decided. Wrapping
  arithmetic is a ring, so ring identities prove, but **order does not survive
  wraparound**: `a*b == b*a implies a - 1 < a` is VIOLATED at `a = INT64_MIN`.
  Division is Go truncation everywhere; the `divisor != 0` side condition is an
  explicit BV assumption, and a symbolic divisor is an `E_RUNTIME` at run time.
- The VERBS registry validates `registry NAME vSEMVER`, rejects duplicate verb
  names (`E_COLLISION`), and enforces append-only ordering: a verb may cite
  only verbs defined earlier, and self-reference is `E_PARSE`.
- Call requirements consume the per-function summary: at `guarded(n)` the
  caller must establish `guarded`'s `requires` with the actual arguments.
  `belay check` surfaces definite violations; `belay proof` also reports
  obligations it cannot decide.
- **Multi-file projects.** `belay check FILE...` and `belay proof FILE...` load
  every named file as one project. Functions, routes, foreigns, verbs, and
  scopes share a single top-level namespace; a duplicate name in two files is
  `E_COLLISION` with both file and line positions. The VERBS registry and the
  foreign table are project-wide.
- **Cross-file resolution.** Each recorded call resolves against the project
  table: another `fn`/route yields its summary (capability parameters and
  `requires` contracts), a declared foreign yields its bounds and accepted
  risks, and anything else is recorded as external, never rejected. A call to a
  project foreign (`net.to(...)`) is accepted by body checking instead of
  becoming an unknown-symbol error.
- **Capability requirements at call sites.** A callee capability parameter must
  receive a compatible capability argument. Compatibility is a match on the
  capability head and its type arguments; a bare `DbCapability` accepts any
  `DbCapability<...>`. Missing, unknown, or incompatible arguments are
  `E_NO_CAP` at the call, with a did-you-mean over the caller's in-scope
  capabilities. Satisfied requirements are recorded in the caller's summary.
- **Cross-file obligations.** A callee's `requires` lines become caller
  obligations with the actual arguments substituted, exactly as for same-file
  calls. `belay check` surfaces a definite violation at the call site
  (`E_COUNTEREXAMPLE`, exit 2); obligations the solver cannot decide (opaque
  verbs, capability-method claims, compound arguments) are UNKNOWN and reported
  by `belay proof` (exit 3), never silently treated as proven.
- **GET-safety is structural (M18a).** A `GET` route may only take
  read-authority parameters. The classification is declared: an interface opts
  in with `read`, and a parameter is safe only when **every interface in its
  closure** — an interface's transitive `extends` set, or the union of a
  capability head's declared interfaces — is declared `read`. The closure rule
  is deny-by-default: an undeclared `Capability`-suffixed head is
  `E_UNKNOWN_TYPE` at declaration, so it can never be proven read-authority and
  never reaches a route. The M4 name heuristic is
  retired; a head named `FalseReadCapability` that declares `DbWrite` is
  `E_GET_SAFETY`, while a `DbRead`-typed parameter passes because of the
  declaration. Violations are reported at declaration time, before any body
  check, and the diagnostic names the interfaces that make the parameter
  write-class.
- The interpreted `smt.` pack (`smt.eq`, `smt.ne`, `smt.lt`, `smt.le`,
  `smt.gt`, `smt.ge`) is the M3 escape hatch for integer relations in
  contracts. Every other verb is encoded as an uninterpreted predicate: an
  `unsat` result still proves the claim for all interpretations, but a `sat`
  model is not a counterexample, so the verdict is UNKNOWN.
- **Bounded iteration (IT-1/IT-2).** `for x in xs { ... }` walks a `List<T>`
  exactly once in list order, and `for k, v in m { ... }` walks a `Map<K, V>` in
  insertion order. The body is effect-only and there is no
  `break`/`continue`/`return`/`goto`, so the trip count is exactly `len(xs)`
  (or `len(m)`) and every element is visited once; an early exit is
  `E_LOOP_ESCAPE`, a non-collection source is `E_ITER_NOT_COLLECTION`. The
  counted form is `for i in lo..hi at_most(N) { ... }`: the header bound is
  mandatory (`E_LOOP_UNBOUNDED`), emits the derived `ensures at_most(N,
  hi - lo)` claim, affordability-checks the declared header budget before the
  first body step, and fails closed with `LoopError.bound_exceeded`
  (`E_RUNTIME`, exit 4) if the real trip count exceeds it — it never truncates.
  Body work still charges global fuel. The C backend emits the same pre-check
  and guard.
- **Aggregate verbs (IT-3).** `count`/`sum`/`avg`/`min`/`max` are a closed verb
  family over a `DbScope<S>` and the `_for(p, field)` one-shots; the scope's set
  is exactly `rows()`'s set (no widening path, no unscoped aggregate). The same
  reductions exist on `List<Int>`. Empty-set semantics are decided:
  `sum=0`, `count=0`, `avg/min/max = Result.err(LookupError.empty)`; `avg`
  truncates toward zero, pinned to Go. Field selection is an atom
  (`s.sum(.amount)`); a bad field is a fail-closed `E_RUNTIME`, never a skipped
  row, and the field name is never interpolated into SQL.
- **C backend (`belay build`).** The backend lowers each Belay `fn` to one C
  function over a tagged-union `bel_val` runtime, with sequential temporaries
  so evaluation order matches the interpreter. Capability parameters become
  runtime handles; capability methods dispatch through the same declared world
  tables as the interpreter (M18b), with the name-based mapping only as the
  undeclared-head fallback; same-file calls become direct C calls; `Type.method(...)` namespace calls
  become C functions by convention (and keep the interpreter's "not available
  in the gym" behavior). It probes `cc`, `gcc`, then `clang`; a missing
  compiler is an environment failure (exit 1), never a fabricated program
  error. Compiler stderr is attached to `E_BUILD`.
- **Differential testing is the headline.** For the same file and seed,
  `belay run --seed N FILE` and `./FILE` print byte-identical output. The test
  suite checks this across the gym fixtures and several seeds, and separately
  checks that the Go ScratchDb and the compiled binary generate identical rows
  and that the Go `math/rand/v2` PCG stream and the C runtime's stream agree
  element for element.
- **C runtime.** `backend/runtime/` ships with the compiler (embedded with
  `go:embed`): the virtual fs, splitmix64 ScratchDb, logical clock,
  Go-compatible PCG, print, and audit log. Net reports "no network" exactly as
  the gym does. Allocation is malloc-and-never-free: a compiled program is a
  short-lived process bounded by fuel.

### `belay run` and the gym

`belay run [--seed N] [--fuel N] [--foreign NAME=path]... [--no-enforce]
[--foreign-timeout 5s] [file]` is the first command that executes code. It
parses and checks first: a parse error, a declaration error, a body check
error, or a hole stops the run at exit 2, exactly as `belay check`. Only a
checked program is interpreted. Proof obligations are *not* re-run: the M3
gate is a separate step, and running a program should not depend on `z3`.

**Declared deployment knob (M39/A2).** `BELAY_ARGON_MAX_MIB` caps the Argon2
memory the auth core may allocate for a stored hash (default 128 MiB, floor
19 MiB, hard cap 1024 MiB). It is read once by the auth-core process, not by
the `belay` driver; an invalid value falls back to 128 MiB and the fallback is
loud on stderr, naming the rejected value and the budget in force. The
`.belay-policy` file is the human authority for an override (M39b);
`BELAY_ARGON_MAX_MIB` is only the transport to the trusted foreign.

The gym is the demo capability profile (session 21, "same world, less
permissions"). It is selected by capability type head:

| Capability | Gym grant |
|---|---|
| `FsCapability` | an in-memory scratch tree, read/write/list/exists/delete, scoped under `/` |
| `DbCapability` | `ScratchDb`: 10 deterministic rows with generic v0 fields (`id`, `name`, `tag`, `value`); the demo world provides only `DbRead` |
| `ClockCapability` | a logical clock: fixed 2026-01-01T00:00:00Z epoch, +1s per observation |
| `RandomCapability` | a seeded PCG stream (`next`, `int(max)`) |
| `PrintCapability` | `print` (newline) and `write` (no newline) to the run's stdout |
| `AuditCapability` | an append-only demo audit log (`record`, `count`, `entries`) |
| `NetCapability` | NONE: not provided by the demo world (`E_WORLD` at check/run); a direct interpreter use reports `no network in the gym` |
| anything else | not provided: the first call names the gap |
| foreign | out of process through the harness when `--foreign NAME=path` maps it; otherwise `E_FOREIGN` |

Dispatch reads the **declared tables** (M18b). A capability head resolves to a
gym family through the interfaces its world provides: `DbRead` is the db
family, `FsRead`/`FsWrite` the fs family, and so on. An interface-typed
parameter binds to the demonstrated capability that provides it, so
`fn main(db: DbRead)` runs against the ScratchDb. M26 removed the name-based
fallback: only declared heads bind, and a
Base-declared head keeps its shipped family. `Gym.VerifyWorld` checks at startup that every declared method of
the demo world's provided capabilities exists in the backing family, and the
world's narrowed method set is enforced at the call (`db.delete` is refused
because the demo world provides only `DbRead`).

**Reproducibility.** `--seed` (default 1) drives the ScratchDb rows and the
random stream. The clock is logical, not wall-clock: it starts at a fixed
instant and advances one second per observation, so identical programs observe
identical timestamps. Two runs with the same seed are byte-identical; the
promotion re-check can then show only the capability change, not data noise.

**Fuel.** The interpreter counts every evaluation step against a budget
(default 100,000, `--fuel N`). Totality argues that evaluation terminates in
principle; the budget is the runtime backstop that keeps an interpreter bug or
a pathological composite from hanging a run. Exceeding it is `E_FUEL`. A
separate call-depth limit (256) bounds recursion even when fuel is raised.

**What bodies can express today.** The interpreter evaluates the full checked
body surface through M17: `let` bindings (effects bind to `_`), symbols, string,
integer, atom, and Bool literals, field selection, calls, parentheses, and typed
holes; the pinned operators `+ - * / % ++ == != < <=` and `and or implies` with
unary `-`; `when`/`dispatch` branches; list and map literals, comprehensions,
record construction and update, enum construction; string interpolation and
multi-line literals; and the type-directed builtin methods (String/Int, and the
parametric List/Map methods). There are still no expression statements — a body
is `let` bindings plus one final expression (or a trailing branch) — no bracketed
indexing syntax (`xs.get(i)` is the lookup), no user-defined operators, and no
loop syntax. A real program today is therefore a pipeline of capability calls,
field reads, same-file function calls, builtin-method calls, and recursion
guarded by `when` (the M11 emitter is the first real customer). Operators do not
change the claim language: claims keep their own tier, and body arithmetic only
enters proofs as terms via let-inlining (the monotone-provability rule, P3).

### `belay build` and the C backend (M5b)

`belay build [--seed N] [file] -o out` runs the same parse-and-check pipeline
as `belay run`, then lowers the checked bodies to one C translation unit,
compiles it with `cc`, `gcc`, or `clang`, and links the embedded C runtime.
The seed is baked in, so the binary needs no flags: `./out` prints exactly what
`belay run --seed N file` prints, including ScratchDb rows, the logical clock,
the random stream, print order, audit order, and the final rendered value.

The lowering is direct because it mirrors the checked form one operation at a
time. Each Belay `fn` becomes `fn_<name>(bel_gym *g, ...)`; each `let` and
subexpression is materialized into a fresh C local so evaluation order is
explicit and matches the interpreter (receiver first, then arguments left to
right); fuel ticks are emitted in the same places. Operators lower to runtime
helpers with pinned semantics (`bel_add`, `bel_div`/`bel_rem` for Go-truncating
`/`/`%`, `bel_concat` for `++`, `bel_builtin_call` for methods); branches lower
to nested `if`/`else` chains that preserve first-true evaluation; collections,
records, enums, and guards live in `backend/collections.go` and
`backend/records.go`. Values are a tagged union (`bel_val`): int, string,
atom, bool, unit, row, fs node, audit entry, list, map, enum, record, and
capability. Capabilities are handles dispatched by the same type-head mapping
as the gym.

The runtime is the part that makes differential testing real rather than
decorative. `runtime.c` reimplements the gym in C: splitmix64 with the same
constants and shift as `interp/scratchdb.go`; the logical 2026-01-01 epoch with
+1s per observation; and Go's `math/rand/v2` PCG (128-bit LCG advance, DXSM
output, and the same `uint64n` reduction) so `next()` and `int(max)` agree
element for element. The test suite compares the two implementations directly.

**C v1 limits, stated plainly:** foreigns are rejected (`E_BUILD`, pointing at
the sandboxed harness); channels are rejected too (`E_BUILD` "channels are
interpreter-only at M27") because there is no C channel runtime; `NetCapability`
compiles but any call reports "no network", exactly as the gym; the C backend
emits routes as entry points (the C3-3b route emission: the compiled `serve`
answers the checker's route table over loopback HTTP); allocation is
malloc-and-never-free for a short-lived, fuel-bounded process;
and string rendering is byte-level and shared with the interpreter (M10 retired
the old ASCII-only `strconv.Quote` limit). Real-data C runs and a virtual-tree
mapping into the sandbox are future work.

### The sandboxed foreign harness (M5a)

A foreign binary is a separate executable speaking one line-delimited JSON
request per process invocation on stdio:

```
stdin:  {"op":"call","fn":"<name>","args":{"<param>":<json>}}
stdout: {"ok":true,"result":<json>}   or   {"ok":false,"error":"..."}
```

One request per process keeps the protocol stateless: there is no session to
escape, no long-lived channel to poison, and a hung call is a process to kill.
`--foreign NAME=path` (repeatable) maps a declared foreign to its binary. A
declared foreign that is never called needs no mapping; a call to an unmapped
foreign is `E_FOREIGN` with the mapping it wanted. A mapping for an undeclared
name is rejected before the run (exit 2) as a typo.

**Tier selection comes from the declaration, not the command line.**
`foreign NAME` is sandboxed (the safe default); `foreign trusted NAME` is
trusted. Both run out of process through the same harness.

| Tier | Bounds | What runs |
|---|---|---|
| sandboxed (default) | **enforced** | `unshare -r -n BINARY` when the bounds exclude net, a fresh scratch cwd, a per-call timeout, minimal env |
| trusted | **declared** (audit-facing) | the same protocol and scratch cwd, but no namespace wrapper |

**Net enforcement.** For a sandboxed foreign with no `net.*` bound, the
harness spawns `unshare -r -n` — an unprivileged user and network namespace —
so the process starts with no network interfaces and no route. This is the
milestone's headline property: the harness actually blocks what the bounds say
is blocked, and the tests prove it by running a foreign that attempts an HTTP
request and asserting it fails. Availability is probed by actually running
`unshare -r -n true`, because a binary on `PATH` is not enough (user
namespaces can be disabled by sysctl or a container profile). The answer is
cached per process.

**Filesystem scoping.** Every call runs with `cwd` set to a fresh, empty
temporary directory, which is removed afterward. Relative paths therefore see
an empty world, not the project. This is the honest M5a mechanism and its
honest limit: `cwd` confines relative access, not absolute paths. A virtual
tree mapped into the sandbox is future work, so the harness does not claim
more than the OS provides here.

**Timeout and resources.** Each call has a budget (default 5s,
`--foreign-timeout`). Exceeding it kills the process and reports `E_FOREIGN`.
Stdout and stderr are capped (1 MiB / 64 KiB) so a hostile foreign cannot grow
host memory before the kill. Stdout is the protocol; stderr is diagnostic text.

**Environment.** The child receives only `PATH` (so a foreign can exec
helpers), `HOME` and `TMPDIR` pointing into its scratch directory, `LANG=C`,
and `TZ=UTC`. Nothing else is inherited: no real `HOME`, no API keys, no
secrets from the parent environment.

**Trusted-tier honesty.** The trusted tier is still out of process and still
scratch-confined in `cwd`, but it has the host's network and its bounds are not
OS-enforced. Its `bounds` and `accepted_risk` lines are a review artifact that
rests on the human audit; the harness records them but does not enforce them.
Generic in-process trusted foreigns (linking arbitrary Go into the interpreter)
are future work. No proof crosses the seam in either tier: the seam remains
bounded and audited, not verified.

**Degraded modes are recorded, never silent.** If `unshare` is unavailable, or
the run passes `--no-enforce`, a sandboxed foreign still runs out of process
with a scratch cwd, but network isolation is absent and the run prints a
`harness: warning` line. A declaration that *does* include a `net.*` bound is
coarsened to full network in M5a — the endpoint argument (`.gemini_api`) is not
enforced yet — and the run says so in the same place.

**The harness preamble.** Whenever at least one foreign is mapped, `belay run`
writes the enforcement plan to stdout before any body effect, so the
enforcement story is visible in the run's output:

```
harness: foreign ping tier=sandboxed net=isolated fs=scratch timeout=5s
harness: bound ping: net.to(.gemini_api)
harness: accepted_risk ping: egress
harness: warning ping: declared net bounds coarsen to full network in M5a; ...
```

A program's final value remains the last line of stdout. A run without
`--foreign` is byte-identical to M4.

**Marshaling limits.** Arguments and results cross as JSON: `Int`, `String`,
`Bool`, `Atom` (as a string), `Unit` (null), lists (arrays), and records
(objects) are supported. A JSON object arrives as a `Row`, so field selection
keeps working; a JSON array arrives as a `List`. Numbers must be integral
because the only numeric type is `Int`. Capability handles never cross: a
capability is a power, not data, and passing one is `E_FOREIGN`. A foreign's
result is `Unknown` to the checker — the seam is where the checker stops — and
becomes a generic runtime value of the shape above.

`try_net` inside the sandbox is the test fixture this milestone ships:
`cmd/foreign-demo` implements `ping`, `try_net`, and `read_file(path)`. Build
it with `go build ./cmd/foreign-demo` and map it with
`--foreign try_net=./foreign-demo`.

`belay run` exit codes:

| Outcome | Diagnostic | Exit |
|---|---|---|
| The program ran; effects on stdout, final value as the last line | none | 0 |
| Parse, declaration, body, or hole error (incomplete program) | `E_PARSE`, `E_COLLISION`, `E_TYPE`, `E_UNMATCHED_WORD`, `E_HOLE`, ... | 2 |
| The program stopped at run time | `E_FUEL`, `E_HOLE`, `E_FOREIGN`, `E_NO_MAIN`, `E_RUNTIME` | 4 |

I/O failures exit 1. Exit 4 is deliberately distinct from exit 2: a stopped
program is not necessarily a wrong program, and a driver can retry with more
fuel without treating the source as ill-typed.

### `belay check` and `belay proof` exit codes

Diagnostics are structured JSON on stderr. For `check`, exit 0 means every file
checked clean; exit 1 is an I/O failure; exit 2 is a program error (including a
definite same-file or cross-file call-requirement violation, `E_NO_CAP`,
`E_GET_SAFETY`, or `E_TAINT`). `E_HOLE` is a program error with a distinct code: exit 2 means
the program is *incomplete* (a hole awaits an expression), which tooling can
distinguish from a wrong program (`E_TYPE`, `E_UNMATCHED_WORD`, `E_COLLISION`,
`E_PARSE`).

For `proof`, the three verdicts map to three exit codes:

| Outcome | Diagnostic | Exit |
|---|---|---|
| Every claim PROVEN (vacuous laws are reported, not errors) | none | 0 |
| A claim VIOLATED with a counterexample | `E_COUNTEREXAMPLE` | 2 |
| A claim UNKNOWN (outside the fragment, opaque, timeout, no z3) | `E_UNKNOWN` | 3 |

A violation outranks an unknown when a file contains both. `E_UNKNOWN` is a
deliberate third state: the gate refuses to call an undecided claim proven.
`belay proof` prints a `cross-file obligations:` section when a project has
call obligations whose callee lives in another file, with each resolved call
site and its verdict. It also decides **impl obligations** (M18a): each
`impl` method is checked against the interface method's contracts merged with
the impl's own written contracts (deduplicated, interface claims first), with
`requires` assumed and `ensures` claimed exactly as for an `fn`. A proof
report therefore names obligations such as
`impl Counter for ScratchCounter.count`, and a broken implementation is a
counterexample at the impl method's position.

### What does not exist yet

Dispatch coverage is set-equality on verb names; the z3 cover check (the case
conditions implying the partition claim) is a future refinement. `belay
migrate` does not invent definitions for non-comparison conditions: generic
proposals carry a non-self-citing REVIEW stub (`ensures is_equal(0, 0)` plus a
`# REVIEW:` comment) for human review, never a self-citation. No guard
coverage, and taint stops at the shapes the checker can see. Body
checking is still deliberately small in the places that matter for taint:
capability method results are opaque, and there is no standard library to give
capability method arguments declared shapes, so a tainted argument into a
capability *method* is not checked in M8 (function and route calls are). The
interpreter inherits that fragment, so demo programs compose capability calls
but cannot compute over their results. `belay check` reports holes as
incomplete rather than filling them. The proof gate is honest about its
fragment: integer claims and the `smt.` pack are decided; opaque verbs and
collection membership are UNKNOWN. Composite definition satisfiability, lemma
generalization, and the Lean-formalizable `--verdict` kernel are reserved for
later milestones. The gym has no net; real-data bindings are RUN-3 (`go.sqlite`
behind the `RowStore` seam, with generic ScratchDB rows when the foreign is
unmapped); capability dispatch reads the declared world tables with a
name-based fallback for undeclared heads; `demo` always has a runtime, a
declared-root project world has one too, and a rootless project world is
check-time only. Routes are runnable entry points, and `belay serve` exposes
them over loopback HTTP (RUN-2) without changing the language: the listener is
deployment transport, the program never receives a socket, and outbound net
stays NONE. RUN-4 wires the audited data foreign into the listener and confines
the server with Landlock after bind. The deterministic
surface remains `belay run --route 'METHOD /path' [--param name=value]...`
(RUN-1); the socket mode is integration-tested.
**Channels (M27) are the substrate, not
concurrency**: there is no `spawn` or closure/task substrate yet, so a channel
is a sequential buffered FIFO, and an unbuffered rendezvous is `E_RUNTIME`
until a scheduler lands in M28. The proof fragment has no channel theory, so
the round-trip law proves the helper's value contract while FIFO ordering and
the `full`/`empty`/`closed` outcomes are runtime-tested. The C backend targets
the same fragment and
the same limits: no foreigns, no net, no channels, and no real-data bindings in
v1 (routes are compiled as entry points — the C3-3b route emission serves them
over loopback HTTP). The foreign harness is out of process and
enforces net absence and `cwd` scoping, but it does not yet map a virtual file
tree into the sandbox (absolute paths are not confined), does not enforce
per-endpoint net grants, and has no in-process trusted tier. Capability
read/write classification for GET-safety is no longer a name/token heuristic:
M18a retired it structurally, so a GET route is judged by the declared read
status of every interface in the parameter's closure, deny by default.
Collections (M15) ship lists and maps;
**sets are deferred**. Bounds are provable statically only for a literal index
against a list of statically known length (the division precedent); a symbolic
index is a runtime `E_RUNTIME` check, and no interval prover is wired into the
body VC path for it. A comprehension's filter uses the body operator surface,
so `>`/`>=` remain absent (`1 < x`, not `x > 1`). Collection equality is defined
for lists element-wise and for maps by key association; map keys are restricted
to scalar keys at runtime.

## Status: AUTH-1 (the auth pack v1 — the first pack-with-foreign)

The first real pack ships through the PK machinery: `packs/acme/auth/` is five
source files plus a regenerated `pack.manifest` (`content_hash
sha256:b034515a…`). It is the first pack to carry a **foreign declaration**, so
it exercises the whole seam at once: admission by pin, the consumer's own proof,
and a foreign the consumer must grant.

The pack is not the source of the identity floor. M36b's built-in **blanket**
already requires every route to bind a Principal or declare
`public`/`public_write`, and `check` derives that law by enumeration over the
project, pack or no pack. What the pack adds is the **typed seam and its
vocabulary**: `student_report` accepts only `Principal<Student> |
Principal<Teacher>`, the pack speaks `Route<StudentData>` and its own verbs, and
the consumer's checker **re-proves** the pack's contracts and flagship law
instead of trusting the install. The pack cannot mint a Principal, widen a
scope, or make its foreign trusted; those stay the consumer's and the runtime's
business.

- **`vocabulary.belay`** — `role Student` and `role Teacher`, and the pack's
  own verbs: `binds_identity`, `lawful_student_data_access`,
  `route_binds_identity`, and `student_data_gated`. A pack defines the words its
  contracts and laws speak (P-3); the consumer's checker re-proves them.
- **`laws.belay`** — the flagship law `no_unauth_student_data`, quantified over
  `Route<StudentData>`. The **provability note** is honest: the z3-free claimant
  decides integer/equality shapes only, and a **verb citation is opaque** to it,
  so a law whose claim cites `route_binds_identity(r)` is reported UNPROVEN. The
  law therefore states the decidable **binding** core, not the whole policy: the
  route a handler serves is the same route whose identity was bound — reflexive
  equality `r == r`, with no substitution or rewrite between binding and access.
  The substantive binding clause lives in `route_binds_identity`'s contract,
  re-proved in the consumer alongside the law. This is a **binding** claim, not
  a per-record **scoping** claim: `scoped_to(p, id)` stays a runtime obligation
  (the named future seam), and this law does not pretend the claimant discharges
  it. `TestAuthPackFlagshipLawProvenInConsumer` pins the core PROVEN in the
  consumer's context (admission proves nothing).
- **`student_data.belay`** — `student_report(p: Principal<Student> |
  Principal<Teacher>, id: Int) -> Int`, requiring
  `lawful_student_data_access(p, id)`. The pack never mints a `Principal`: the
  harness mints at the sealed seam, and a foreign cannot return one
  (`E_IDENTITY_FORGE`). A route serving student data without a Principal cannot
  call it. The blanket guarantees a route *has* an identity; this typed
  signature is what ties that identity to *this* read (per-record scoping is the
  obligation seam noted below, not something the signature proves).
- **`oauth.belay`** — the OAuth flow as ordinary Belay fns: `redirect_target`,
  `exchange_code`, `verify_token`, `bind_claims`. Crypto, HTTP, JWKS fetch, and
  key material are the foreign's territory; the fns sequence the steps and
  thread `Tainted<String>` to the seam. `bind_claims` returns evidence-shaped
  text, never a `Principal`.
- **`google_oauth.belay`** — the **declaration-only** `foreign trusted
  go.google_oauth` (bounds `net.to(.google_jwks)`, `Tainted<String>` in and out,
  accepted risks `jwks_cache_age` and `token_replay`). The pack ships the
  declaration, never the executable: the consumer's `.belay-audit` pins the
  declaration's canonical hash, and the resolved **binary** `sha256` is a
  deployment-time pin (M37). The repository's own grant stays declaration-only
  on purpose, because the test suite builds `cmd/auth-core` per run.

**The verb rename, recorded.** The draft named the gated-read verb
`no_unauth_student_data`, which collides with the flagship **law** of the same
name in the merged project-wide namespace (`E_COLLISION`). The law keeps the
flagship name; the verb is `student_data_gated`, with the wording unchanged (the
read is reachable only through a bound identity).

**The flow.** The human path is install → lock → use, with the trust events
separated, exactly as the pack commands document:

```sh
belay packs install acme/auth --from <local-dir>   # prints content_hash; writes no pin
belay packs lock                                    # the reviewed pin: pack acme/auth sha256:…
# then, in the consumer: use pack acme/auth as auth
```

Install is inert until `lock`; the consumer's `.belay-audit` is the lockfile.
Admission then proves only the pinned bytes. **Verbs are not alias-citable**:
a pack `fn` is cited through the alias (`auth.student_report`), but a pack
**verb** is cited bare (`lawful_student_data_access(p, id)`), because verbs
merge into the project-wide vocabulary once the pack is admitted.

`check/auth_pack_test.go` pins the three outcomes against the real tree: the
green consumer (alias fn + bare verb, foreign granted), the unbound route
refused by **both** `E_NO_IDENTITY` and `E_TYPE`, and the flagship law PROVEN by
the consumer's claimant. The pack is never trusted by installation.

## Quickstart

```sh
go test ./...                                    # lexer, parser, bodies, checker, formatter, errors, interpreter, CLI
go vet ./...

go run ./cmd/belay fmt -w testdata/*.belay       # rewrite files canonically in place
go run ./cmd/belay parse testdata/report.belay    # {"file":...,"decls":3,"ok":true}
go run ./cmd/belay check testdata/report.belay    # parse + declaration + body checks
go run ./cmd/belay check testdata/holes.belay     # E_HOLE diagnostics, exit 2
go run ./cmd/belay proof testdata/proof_ok.belay  # PROVEN + VACUOUS, exit 0
go run ./cmd/belay proof testdata/proof_violation.belay  # E_COUNTEREXAMPLE, exit 2
go run ./cmd/belay proof testdata/proof_unknown.belay    # E_UNKNOWN, exit 3
go run ./cmd/belay proof --timeout 5s --verdict kernel.lean testdata/proof_calls_ok.belay
go run ./cmd/belay check testdata/project/contracts/callee.belay testdata/project/contracts/caller_ok.belay
go run ./cmd/belay proof testdata/project/contracts/callee.belay testdata/project/contracts/caller_ok.belay
go run ./cmd/belay check testdata/project/caps/callee.belay testdata/project/caps/caller_miss.belay  # E_NO_CAP
go run ./cmd/belay check testdata/project/get/unsafe.belay  # E_GET_SAFETY
go run ./cmd/belay check testdata/taint/injection.belay     # E_TAINT (flagship)
go run ./cmd/belay check testdata/taint/sanitized.belay     # clean: explicit sanitize
go run ./cmd/belay check --obligations testdata/types/open_account.belay  # writes obligations.json (M33)
go run ./cmd/belay check testdata/project/collide/a.belay testdata/project/collide/b.belay  # cross-file E_COLLISION
go run ./cmd/belay run testdata/run_demo.belay           # gym effects + final value, exit 0
go run ./cmd/belay run backend/testdata/differential/strings.belay  # M10 strings: concat, byte len, quote
go run ./cmd/belay proof testdata/proof_len_concat.belay # len-concat rewrite: PROVEN
go run ./cmd/belay proof testdata/proof_len_append.belay # len-append push rewrite: PROVEN
go run ./cmd/belay run backend/testdata/differential/collections.belay # lists/maps/comprehensions
go run ./cmd/belay proof testdata/proof_law_len_concat.belay # M12 central law: PROVEN by construction
go run ./cmd/belay run --seed 42 testdata/run_demo.belay # reproducible; run twice, compare
go run ./cmd/belay test testdata/proof_violation.belay # law fails: sampled n = -2
go run ./cmd/belay test testdata/proof_ok.belay        # sampled pass + honest unsampleable
go run ./cmd/belay test                               # the red-team corpus: 114 pinned verdicts
go run ./cmd/belay test --seed 7 --corpus testdata/redteam testdata/laws.belay
go run ./cmd/belay run --fuel 1000 testdata/run_demo.belay # small step budget
go run ./cmd/belay build --seed 42 testdata/run_demo.belay -o /tmp/run_demo
/tmp/run_demo                                    # byte-identical to `run --seed 42`
go build -o /tmp/foreign-demo ./cmd/foreign-demo          # build the fixture foreign
go run ./cmd/belay run --foreign ping=/tmp/foreign-demo ./testdata/foreign_ping.belay
go run ./cmd/belay run --foreign try_net=/tmp/foreign-demo ./testdata/foreign_net.belay  # E_FOREIGN: net is absent
go run ./cmd/belay run --no-enforce --foreign try_net=/tmp/foreign-demo ./testdata/foreign_net.belay  # degraded
```

`belay proof` requires the `z3` CLI on `PATH`. A missing binary is itself an
honest UNKNOWN (exit 3), never a silent pass.

`fmt` reads stdin when no files are named. Diagnostics are written as
structured JSON to stderr: exit 1 is an I/O failure, exit 2 is a parse error,
a route-name collision, an unknown symbol, a type mismatch, a body parse
failure, or a typed hole. Because canonical formatting is comment-dropping
outside bodies, `fmt -w` on a commented fixture rewrites it to its canonical
(comment-free) form; comments inside bodies survive.

Dependencies are deliberately split by trust surface. The interpreter core is
**stdlib + `golang.org/x/crypto`** (Argon2id in the audited auth core). The
`belay-db` foreign is the one place that imports **`modernc.org/sqlite`**, and
that dependency is quarantined there: the interpreter, checker, formatter, and
C backend never link a database driver. Module path:
`github.com/belay-lang/belay`.

## Layout

```
belay/
  go.mod
  README.md
  docs/GRAMMAR.md            # EBNF + canonical form + resolved ambiguities
  docs/SKILLS.md             # the agent's golden path: build a Belay backend
                             #   end to end; every fenced program is checked
  docs/BUILTINS.md           # GENERATED by `belay verbs --markdown`: the
                             #   machine-derived primitives + built-in verbs;
                             #   edit the tables/command, never this file
  .belay-policy              # M39 system-signed grant transport
                             #   (dangerous-operation grants);
                             #   TEST-ONLY here (the fixture suite exercises them)
  cmd/belay/main.go          # CLI driver: fmt, parse, check, proof, run, test, build, migrate
                             #   M32: dispatches the hidden foreign Landlock shim
  cmd/belay/shim_test.go     # M32: TestMain dispatch for the re-exec shim under go test;
                             #   M44: isolates BELAY_TELEMETRY_PATH in a temp dir
  cmd/belay/telemetry.go     # M44 `telemetry`: local summary (text + --json) and the
                             #   measuredGate timing wrapper; zero egress (D-T1)
  cmd/belay/m44_telemetry_test.go # M44: gate/run/serve classes, sweep bound, off
                             #   switch, summary shapes, serve flush
  telemetry/telemetry.go     # M44 local JSONL store: event classes + outcomes only,
                             #   sealed 5 MiB oldest-dropped sweep, declared off knob;
                             #   imports nothing from net
  telemetry/telemetry_test.go # M44: event lands, sealed cap, off switch, path, sweep
  telemetry/egress_test.go   # M44/D-T1: parses package imports; fails on net or x/net
  cmd/belay/test.go          # M29 `test`: law sampling, contract claims, corpus runner,
                             #   structured verdicts, seeded determinism, exit 1 on failure;
                             #   M30 `sampled` verdict + recursive corpus discovery
  cmd/belay/gate.go          # M30 shared obligation gate: project loader + contract audit
                             #   + call obligations; one surface for check/run/test
  cmd/belay/policy.go        # M39 .belay-policy enforcement (E_POLICY) and the loud
                             #   grant/authorization preamble for governed flags;
                             #   M42: E_POLICY aborts write a citable grant request
  cmd/belay/run.go           # `run`: check, then interpret in the gym; RUN-1
                             #   `--route 'METHOD /path'` + repeatable `--param`
  cmd/belay/run_route_test.go # RUN-1: seeded login, taint rule, IDOR refusal,
                             #   dispatch accounting, D-RESP, determinism
  cmd/belay/serve.go         # RUN-2 `serve`: loopback-only deployment transport,
                             #   governed --listen, net/http adapter, opaque-cookie
                             #   harness mint, unconditional headline; RUN-4 db
                             #   wiring + self-Landlock after bind
  cmd/belay/serve_test.go    # RUN-2: real-socket integration (cookie jar, 401/404,
                             #   restart-forgets, opaque-token pin, banner)
  cmd/belay/serve_db_test.go # RUN-4: real-SQL over the wire, banner data/confinement
                             #   lines, ScratchDB regression, db-grant refusals
  testdata/identity/serve_db.belay  # RUN-4: login + go.sqlite + scoped db routes
  cmd/belay/run_db_test.go   # RUN-3: CLI demo-world SQLite E2E, anti-oracle 404,
                             #   scoped count, un-mapped ScratchDB regression,
                             #   path escape (E_FS_CONFINE), crash (E_FOREIGN)
  cmd/belay-db/main.go       # RUN-3 `go.sqlite`: persistent JSON/stdio data foreign,
                             #   SQLite schema + seeded rows, scope pushdown,
                             #   typed row codec; the ONLY modernc/sqlite importer
  cmd/belay-db/main_test.go  # RUN-3: spawn the real binary, assert WHERE owner = ?
                             #   pushdown and the persistent multi-request protocol
  cmd/belay/build.go         # `build`: check, lower to C, compile a binary
  cmd/belay/migrate.go       # `migrate`: legacy if/else -> when, diff or -w
  cmd/belay/verbs.go         # `verbs`: the machine-derived reference; --json for
                             #   agents, --markdown generates docs/BUILTINS.md
  cmd/belay/verbs_test.go    # determinism, JSON shape, docs pin, and the
                             #   dispatch-completeness parse of interp `call*` switches
  backend/emit.go            # Belay body fragment -> one C translation unit;
                             #   M20 monomorphization: one C fn per used type
                             #   combination, call sites rewritten, unused omitted;
                             #   M27 refuses channel programs (E_BUILD)
  backend/channels.go        # M27/M28a substrate boundary: declaration walk over the
                             #   `chan` and `task` heads and their capability heads;
                             #   M28b: refuses fs_root worlds (the C fs is unconfined)
  backend/channels_test.go   # M27/M28a/M28b: E_BUILD for channel, task, or real-fs worlds
  backend/records.go         # M14b C lowering: records, update, enums, guards
  backend/collections.go     # M15 C lowering: list/map literals, comprehensions
  backend/cc.go              # compiler probe (cc/gcc/clang), E_BUILD on failure
  backend/runtime_embed.go   # go:embed of the C runtime
  backend/runtime/belay_rt.h # bel_val tagged union, bel_gym, generated-code API
  backend/runtime/runtime.c  # gym in C: fs, splitmix64 db, clock, PCG, print, audit,
                             #   bel_buf/bel_render_buf canonical renderer, bel_interp (M17)
  backend/testdata/          # differential fixtures and golden C emission
  cmd/foreign-demo/main.go   # fixture foreign binary: ping, try_net, read_file
  authcore/                  # M36c production auth core (the audited trust boundary):
                             #   Argon2id PHC hash/verify, HMAC sessions + CSRF,
                             #   AuthEvidence, optional RS256/JWKS OIDC; M37 honest
                             #   destroy/scope alias/kid rules
  cmd/auth-core/main.go      # M36c `go.auth_core` foreign binary (harness protocol)
  interp/identity_core.go    # M36c AuthCore backend: evidence -> Session/Principal;
                             #   M37 scope alias fallback
  interp/m37_test.go         # M37: dynamic binary pin, substitution refusal, seam
                             #   token non-exposure, scope alias
  docs/AUTH-AUDIT.md         # M36c human audit guide; M37 binary pin + re-audit verdict
  builtins/builtins.go       # shared table of type-directed methods on builtins
  syntax/tok.go              # token kinds and keywords
  syntax/lex.go              # hand-rolled lexer with line/column tracking
  syntax/ast.go              # AST; body expressions; law claim term nodes (M12);
                             #   type params, NotExpr, Contract.Claim for interface laws (M20)
  syntax/ops.go              # pinned operator precedence table (M7.1/M10/M13)
  syntax/base.go             # M16 Base enums: Result<T, E>, LookupError; M28a
                             #   TaskStatus + `task`; M18a Base
                             #   interfaces (read/write halves) and capability heads;
                             #   M20 `Ordered` value-type interface + its three laws,
                             #   Base impls for Int/String; M27 `chan<T>` head,
                             #   ChanError, ChanMake/Send/Recv/Close + ChanCapability;
                             #   one reserved namespace
  syntax/chan_test.go        # M27: chan<T> parse/canonical form, bare chan, the
                             #   Base channel surface
  syntax/parse.go            # table-free recursive descent + route-name checks;
                             #   RUN-1 RouteEntries is the shared route identity;
                             #   law claim terms share the body operator table (M12);
                             #   module headers, use imports, expose lists (M19);
                             #   inline `<T: Bound>` type params and `!` compound
                             #   contract claims (M20)
  syntax/module_test.go      # M19: header parse/canonical form, filename match,
                             #   duplicate expose/import qualifiers
  syntax/generics_test.go    # M20: generic fn/verb parse+canonical, comma rule,
                             #   Ordered laws, Base impls, `!` in laws/field claims
  syntax/body.go             # body parser, canonical body rendering, block sites;
                             #   M31: dispatch atoms, Bool literals, Unit bodies
  syntax/conditions.go       # Base condition-verb table (is_positive, in_range, ...)
                             #   and the M23 core opaque contract vocabulary
  syntax/registry.go         # VERBS append-only and duplicate-name checks
  syntax/claim.go             # canonical claim rendering (field claims reuse it)
  check/check.go             # bidirectional body checker; M20 generic type-param
                             #   environment, structural inference + bound checks
                             #   at generic call sites, Instantiation recording;
                             #   M27 structural channel verbs (send/recv/new/close);
                             #   M28a structural spawn/poll (literal task name
                             #   resolved to a same-file fn, positional args)
  check/types.go             # semantic types, Unknown sentinel, unification;
                             #   M20 explicit Param kind (abstract-but-bounded
                             #   unification, structural type-var matching);
                             #   M27 ChanElem/ChanType; M28a TaskType/IsTask
  check/spawn_test.go        # M28a: spawn/poll typing, literal-name resolution,
                             #   positional arity/args, taint, generic/cross-file refusals
  check/chan_test.go         # M27: chan head rules, structural verbs, element
                             #   mismatch, taint both directions, bare-channel
                             #   fail-closed, the PROVEN round-trip contract
  check/generics_test.go     # M20: check-once bodies, bound E_TYPE, inference +
                             #   instantiations, generic-proof-once, impl laws
  check/baseimpl_test.go     # M20: Base primitive impls, self-type substitution,
                             #   satisfaction registration
  check/taint.go             # Tainted/Validated flow rule, call/foreign signatures
  check/env.go               # lexical scopes, symbols, candidates
  check/summary.go           # effects/calls summary (the proof-gate seam)
  check/decltypes.go         # user-defined type table: struct fields/claims, enum cases
  check/fieldclaim.go        # M14a field-claim prover: intervals over linear terms
  check/contractclaim.go     # M22 z3-free contract-claim prover: proven/violated/
                             #   unproven advisory items surfaced by `belay check`;
                             #   M30 body-aware `result`, operand resolution, and
                             #   refuted-is-fatal E_COUNTEREXAMPLE
  check/vocabulary.go        # M23 citation vocabulary: Base verbs + core opaque
                             #   words + smt.* + interfaces/methods + composites,
                             #   exact-match resolution and did-you-mean candidates
  check/typename.go          # M24 signature type-name resolution (E_UNKNOWN_TYPE,
                             #   two-tier: unapplied unknown heads error, applied
                             #   heads are opaque schemes; Base type declarations);
                             #   M26: an undeclared `Capability`-suffixed head is an error
  check/namedarg.go          # M24 named-argument enforcement (E_NAMED_ARG) against
                             #   Base/composite/interface parameter names; M30 user
                             #   declaration takes precedence over a Base condition verb

  check/audit.go             # M22 .belay-audit parser + audited-foreigns gate;
                             #   M26 content-hash pinning (ForeignHash); M30 canonical
                             #   upward root resolver, sibling refusal, duplicate
                             #   ambiguity; M37 optional binary_sha256 pin
  check/policy.go            # M39 .belay-policy: governed-flag inventory, upward
                             #   resolver (sibling refused), argon_max_mib validation
  check/defaults.go          # M42 b4: the sealed-default register — Argon floor/
                             #   cap/default, session TTL default/cap, and the
                             #   governed-flag vocabulary; maintainer-sealed, with
                             #   no runtime constructor (pinned in defaults_test.go)
  check/valuecall.go         # M25 value-position Base condition verbs: Bool typing,
                             #   fixed arity, argument sorts, positional labels
  check/construct.go         # construction checking, field access typing, path
                             #   assumptions; M25 enum field reads are E_TYPE
  check/obligations.go       # M33: the obligations work list derived from
                             #   unproven claims + construction guards
                             #   (`belay check --obligations`); M42: grant
                             #   requests (request_id/capability/scope/reason)
                             #   derived from fs roots, fs use, and trusted
                             #   foreigns — the agent can request, never grant
  check/headline.go          # M42: the claim headline — a deterministic,
                             #   machine-derived consent surface (routes,
                             #   world/tier, capabilities, requests, grants,
                             #   laws/obligations) for `check --headline` and
                             #   the governed run preamble
  check/grants.go            # M42 b3: BELAY_GRANTS per-run tokens
                             #   (capability/scope/expires_at/source);
                             #   two-tier coverage, TTL fail-closed, unused
                             #   reporting; never an agent-writable path
  check/project.go           # multi-file project loading, cross-file resolution,
                             #   capability requirements, structural GET-safety (M18a),
                             #   module table/expose validation/qualified calls (M19),
                             #   impl collisions/obligations, project proof
  check/modules_test.go      # M19: qualified access, E_PRIVATE, aliasing, implicit
                             #   legacy, module collisions, exposure growth
  check/worlds.go            # M18b world table: profiles, narrowing, E_WORLD checks
  check/interfaces.go        # M18a authority table: interface/impl/capability declarations,
                             #   closures, precise method typing, E_NO_CAP precision,
                             #   structural read classification, impl shape checks
  check/vc.go                # verification conditions and SMT-LIB2 translation;
                             #   law terms: arithmetic, len, ++ rewrite (M12);
                             #   compound-claim VCs + Ordered quantified axioms
                             #   for abstract-T proofs (M20);
                             #   SMTRows()/SMTPrefix/SMTSuffix are the M11 seam
  check/z3.go                # Solver interface, z3 subprocess, model parser;
                             #   CheckSMT() feeds an alternative renderer's text
  check/selfhost_test.go     # M11 differential harness: Belay emitter bytes == vc.SMT()
                             #   (M17.5: splices a List<SmtRow> rows() body)
  check/proof.go             # proof orchestration, laws, call obligations;
                             #   M20 ProveImplLaws (interface laws with the impl
                             #   body inlined as the predicate); M26
                             #   ProveImplLawsWithAuth resolves the project table
  check/dispatch.go          # partition-law extraction and dispatch coverage (E_DISPATCH);
                             #   M26 subject/quantifier type equality; M31 value-mode
                             #   branch-type agreement (checkDispatchValue)
  check/redteam_wave2_test.go # M26 wave-2 regressions: undeclared heads, deep
                             #   print taint, route taint, arity, opaque `when`
  interp/interp.go           # tree-walking evaluator, fuel, call depth, when/dispatch;
                             #   M28a RunEntry runs the main task then drains + audits;
                             #   RUN-1 runEntryFunc is shared by fn main and routes
  interp/records.go          # M14b runtime: construction, update, enums, guards
  interp/collections.go      # M15 runtime: List/Map values, methods, comprehensions
  interp/outcome.go          # M16 Result values: resultOK/resultErr (Base enums);
                             #   M27 resultErrChan (ChanError values)
  interp/types.go            # runtime type table and field-check obligations
  interp/strmethods.go       # String/Int builtin methods: byte len, prefix/suffix, quote
  interp/value.go            # runtime values, canonical rendering, shared Quote;
                             #   M27 ChanValue, M28a TaskValue (identity handles)
  interp/sched.go            # M28a deterministic scheduler: task table, seeded pick,
                             #   pump-based suspension, spawn/poll join, drain,
                             #   deadlock + unobserved-crash fail-closed
  interp/sched_test.go       # M28a: determinism, run-to-completion, crash-as-value,
                             #   both rendezvous orders, close-wakes, deadlock, fuel
  interp/chan_test.go        # M27: FIFO ordering, full/empty/closed, idempotent
                             #   close, deterministic round-trip, forged-handle guard;
                             #   M28a capacity-0 rendezvous boundary
  interp/env.go              # lexical runtime environments
  interp/program.go          # positioned body loading and entry selection; RUN-1
                             #   Route table (method/path → checked body)
  interp/route.go            # RUN-1: RunRoute, D-ROUTE request binding, the
                             #   harness-only Principal refusal, MapRouteResponse
                             #   (D-RESP; reused by RUN-2's socket)
  interp/gym.go              # gym: fs, db, clock, random, print, audit, net stub;
                             #   M27 channel store + verbs; M28a rendezvous waiters,
                             #   task table, scheduler stream, Spawn capability;
                             #   M28b fs tier switch (real vs virtual) + root fields
  interp/verbs.go            # `belay verbs` data: BuiltinVerbs() derives capability,
                             #   condition, and primitive rows from the dispatch and
                             #   Base tables; deterministic order; contract lookup
  interp/rowstore.go         # RUN-3 RowStore seam: the eight db verbs with scope,
                             #   write-bit, expiry, and anti-oracle semantics
  interp/dbcore.go           # RUN-3 persistent go.sqlite client + sqliteStore;
                             #   spawn once, framed protocol, crash-loud failure
  interp/dbpath.go           # RUN-3 db path resolution through fs roots;
                             #   escape is E_FS_CONFINE (demo absolute test surface)
  interp/fsreal.go           # M28b real-fs tier: ResolveFSRoots content check,
                             #   structural path confinement (absolute/relative/`..`/
                             #   symlink), real read/write/exists/list/delete,
                             #   E_FS_CONFINE vs lookup-value split; M32 openat2
                             #   RESOLVE_IN_ROOT, hard-link/special-node denial
  interp/osconfine_linux.go  # M32 OS confinement: raw Landlock ruleset (scratch rw,
                             #   runtime rx, /etc not granted), openat2 wrapper,
                             #   confined opens/removes; per-node grant masks
  interp/osconfine_other.go  # M32 non-Linux fallback: user-space checks, no Landlock
                             #   or openat2, honest degraded tier
  interp/sandbox_exec.go     # M32 foreign Landlock shim: hidden argv dispatch,
                             #   self-restrict + exec; the parent never confines itself
  interp/selfconfine.go      # RUN-4 server self-confinement: options/status and the
                             #   loud degradation contract (paths-only / platform / ABI)
  interp/selfconfine_linux.go # RUN-4 Landlock applied to the CURRENT process: declared
                             #   roots + db file rw, runtime rx, ABI>=4 TCP bind-port pin;
                             #   a capable kernel that refuses it fails closed
  interp/selfconfine_other.go # RUN-4 non-Linux fallback: loopback-only path checks,
                             #   db path path-checked but not kernel-enforced
  interp/selfconfine_linux_test.go # RUN-4: ABI 0/3/4 note pins + re-exec write/port probe
  interp/selfconfine_probe_test.go # RUN-4: hidden-argv probe child (raw TCP binds)
  interp/m32_test.go         # M32: openat2/openConfined/removeConfined, preamble tiers,
                             #   hostile-foreign absolute-read denial + scratch rw
  interp/shim_test.go        # M32/RUN-4: TestMain dispatch for the re-exec shim and the
                             #   self-confinement probe
  interp/real_fs_test.go     # M28b/M32: confinement table, symlink escape, parity,
                             #   root content-check, sandbox-default pin, hard-link
                             #   read/write denial, non-blocking FIFO denial
  interp/lawsample.go        # M29 concrete law sampler: bounded Int domain, boundary sweep,
                             #   seeded fill, honest unsampleable verdicts; M30 `sampled`
                             #   is evidence, never a `pass`
  interp/foreign.go          # out-of-process foreign harness: protocol, unshare,
                             #   scratch cwd, timeout, value marshaling; M32 Landlock
                             #   tier selection + loud cwd-only fallback preamble;
                             #   M37 binary_sha256 pin of the resolved executable
  interp/scratchdb.go        # deterministic seeded ScratchDb rows
  migrate/migrate.go         # raw-text if/else rewrite, proposed verbs, diff;
                             #   M23 modern file shapes, dotted operands,
                             #   conditional $ escape, REVIEW placeholders
  fmt/fmt.go                 # canonical formatter
  errors/errors.go           # structured errors, JSON, did-you-mean; M33 stable
                             #   diagnostic IDs (code + per-code ordinal)
  testdata/report.belay      # worked example 1: Apsis student report
  testdata/run_demo.belay    # the first `belay run` fixture (the gym end to end)
  testdata/chan_roundtrip.belay # M27 channel contract: PROVEN value law
                             #   (delivery is runtime-tested, not proof-modeled)
  testdata/redteam/          # M22 soundness regressions: every attacker bypass,
                             #   plus M29/M30 `.belay.expect` sidecars `{tool, expect}`
                             #   (114 fixtures; recursive corpus discovery)
  testdata/foreign_ping.belay # mapped foreign: protocol round-trip
  testdata/foreign_net.belay  # sandboxed try_net: the network is absent
  testdata/verbs.belay       # registry acme/auth v0.4.1 + three composites
  testdata/laws.belay        # flagship + audit laws
  testdata/laws.expected.belay
  testdata/collision.belay   # two routes deriving student_report (E_COLLISION)
  testdata/types/            # M14a: field claims, taint fields, enum dispatch fixtures
  testdata/types/open_account.belay # M31: construction guard hint in field_checks
  testdata/unit_body.belay   # M31: effect-ending Unit body (no sentinel return)
  testdata/opaque_claim.belay # M31: opaque citation, E_UNKNOWN "opaque by design"
  testdata/holes.belay       # two typed holes: call argument and return (E_HOLE)
  testdata/type_mismatch.belay # String returned where Int is declared (E_TYPE)
  testdata/proof_ok.belay    # one PROVEN law + one VACUOUS law
  testdata/proof_violation.belay # 0 <= n refuted with n = -1
  testdata/proof_unknown.belay   # opaque law, E_UNKNOWN (exit 3)
  testdata/proof_calls.belay     # unproven call requirement (exit 2)
  testdata/proof_calls_ok.belay  # discharged call requirement (exit 0)
  testdata/registry_use_before.belay # append-only use-before-define
  testdata/invalid/registry_bad_version.belay # non-vSEMVER version
  testdata/project/contracts/        # cross-file callee/caller obligations; M19
                                     #   explicit modules + qualified calls (the idiom)
  testdata/project/caps/             # capability pass/miss at a call site
  testdata/project/get/              # GET-safety safe/unsafe routes
  testdata/interfaces/               # M18a: interface/impl/contract fixtures (store,
                                     #   precise, no_cap, get_safe, false-read name,
                                     #   violated impl contract)
  testdata/worlds/                   # M18b: production profile (net), widening,
                                     #   unknown interface, reserved demo, DbRead entry
  testdata/project/collide/          # cross-file top-level name collision
  testdata/project/foreign/          # foreign call resolution (bounds/risks)
  testdata/project/external.belay    # an external call is recorded, not an error
  testdata/taint/injection.belay     # flagship: Tainted -> Validated sink is E_TAINT
  testdata/taint/sanitized.belay     # explicit sanitize clears the flow
  testdata/m7/ifelse.belay           # M9a when-form: else-when chain + statement guard
  testdata/m7/holes.belay            # holes compose with operators and Bool conditions
  testdata/m7/arithmetic.belay       # M7.2 operator typing and canonical form
  testdata/m7/continuations.belay    # newline continuation rules (M7.1)
  testdata/m7/precedence.belay       # pinned precedence and minimal parentheses (M7.1)
  testdata/migrate/legacy_ifelse.belay   # legacy input for `belay migrate`
  testdata/migrate/expected_ifelse.belay # tool-generated expected when-form
  testdata/proof_len_concat.belay         # len-concat over literals: PROVEN (M10)
  testdata/proof_len_concat_params.belay  # len-concat over params: PROVEN (M10)
  testdata/proof_len_append.belay         # len-append push rewrite: PROVEN (M15)
  testdata/proof_interp_len.belay          # interpolation len-concat: PROVEN (M17)
  testdata/proof_interp_len_literal.belay  # interpolation + literal runs: PROVEN (M17)
  testdata/proof_interp_len_opaque.belay   # non-String part: UNKNOWN, honestly (M17)
  testdata/proof_law_len_concat.belay     # len_concat central law: PROVEN by
                                          #   construction, no function binding (M12)
  testdata/proof_operators.belay          # operator law VCs, two claims (M7.2)
  testdata/proof_bitblast_ring.belay      # ring identities PROVEN by bitblast (M13)
  testdata/proof_bitblast_wrap.belay      # order claim VIOLATED at INT64_MIN (M13)
  testdata/proof_divisible_by.belay       # divisible_by: UNKNOWN fast, PROVEN (M13)
  testdata/selfhost/emitter.belay         # SMT-LIB2 emitter written in Belay (M11, M17.5 rewrite)
                                          #   List<SmtRow>, interpolation, """ frame; 8 length laws
  testdata/selfhost/emitter_laws.belay    # quantified emitter length laws: PROVEN (M11)
  backend/testdata/differential/strings.belay # interp vs C byte parity with UTF-8
  backend/testdata/differential/divmod.belay # M13 `/`/`%` Go-truncation parity
  backend/testdata/differential/arithmetic_branches.belay # M7.2 operators + `when` parity
  backend/testdata/differential/branches_statements.belay # statement-form branch parity
  backend/testdata/differential/dispatch_partition.belay # partition dispatch parity (M9b)
  backend/testdata/differential/dispatch_expr.belay # M31 value-position dispatch parity
  backend/testdata/differential/full_gym.belay # every gym capability, one run
  backend/testdata/differential/functions_and_lists.belay # calls + collections compose
  backend/testdata/differential/unit_and_audit.belay # Unit values and the audit log
  backend/testdata/differential/records.belay # M14b records/enums/update/equality parity
  backend/testdata/differential/records_runtime_check.belay # guard insertion parity
  backend/testdata/differential/collections.belay # M15 lists/maps/comprehensions parity
  backend/testdata/differential/result.belay # M16 Result/LookupError/typed-error parity
  backend/testdata/differential/strings_m17.belay # M17 interp/multi-line/methods parity
  backend/testdata/differential/render_shapes.belay # canonical-render parity, every shape
  backend/testdata/golden/interp.belay     # golden C for the interpolation lowering (M17)
  backend/testdata/golden/strings.c       # golden C: bel_concat + builtin dispatch
```

## Example

From `testdata/report.belay`, canonical form:

```belay
scope School(id: SchoolId)
scope Student(id: S)

fn student_report(p: Principal<Student> | Principal<Teacher>, student_db: DbCapability<School("apsis")>, id: S) -> Report<Private>
  requires lawful_student_data_access(p, id)
  requires live(p)
  ensures safe_report_render(result, student_db, id)
{
  let row = student_db.row(id)                    # Private<T> flows — guarded
  Report.render(row.mastery)
}
```

The contract block replaces a middleware stack. Each line is a symbol
citation, not an expression: the same dictionary powers contracts and central
laws.

## Design record

The internal design record lives in the Obsidian vault. The manifest is the
public-facing distillation; the design note is the full session-by-session
record, including the worked examples that `testdata/` encodes.

- Manifest:
  `~/vault-redacted/Brain/topics/programming/security-first-agent-first-language-manifest.md`
- Design note:
  `~/vault-redacted/Brain/topics/programming/security-first-agent-first-language-design.md`
- Grammar (this repo): [`docs/GRAMMAR.md`](GRAMMAR.md)

### Design rules (the distilled book)

Design rules are cited by pillar+letter as of session 88 (2026-11-27), when the
eleven-rule book was distilled to **nine rules under three pillars**. The
canonical text lives in the design note (section `## Design rules (the distilled
book)`); this is the citation key:

- **PROVABLE** — **P1** the signature is the review surface; **P2** undecided
  teaches, refuted rejects; **P3** provability only grows (a named soundness
  retraction is the one permitted regression; the maintained ledger is
  `docs/GRAMMAR.md` § [Soundness retractions](#soundness-retractions-p3));
  **P4** policies are provable, mechanisms are auditable.
- **SAFE** — **S1** fail closed; **S2** bind trust to content, never to spelling
  (including the executing artifact): a system-signed, environment-injected
  grant, never an agent-passable flag; the agent can request but never grant,
  the hash covers the binary, and the grant file is transport, not authority;
  **S3** scoping is total.
- **AGENT-FIRST** — **A1** every rejection is local, cheap, and points at the
  next move; **A2** knobs are declared, not ambient.

**`.belay-policy` — LANDED (M39, S2).** Dangerous-operation flags
(`--allow-unaudited-trusted`, `--fs-real`, `--foreign-env`, `--as`,
`--no-enforce`, `--listen`) only *select* among grants pre-authorized in `.belay-policy`,
which is transport for a system-signed, environment-injected grant. A policy in
the source's own directory is agent-writable and is refused; a governed flag
without its grant is `E_POLICY`. See
[Status: M39](#status-m39-the-policy-file-human-grants-are-files-not-flags).

#### Soundness retractions (P3)

P3 permits one regression: a named soundness retraction, where a formerly green
claim becomes honestly weaker because the green was unsound. The maintained,
append-only ledger is in
[`docs/GRAMMAR.md` § Soundness retractions](GRAMMAR.md#soundness-retractions-p3).
Three retractions are recorded there:

- **M22 — overflow claims are conditional.** Int `+ - *` claims were PROVEN
  over unbounded integers; the runtime wraps at 64 bits. A claim is now PROVEN
  only when the no-overflow guard is entailed, else UNKNOWN (pinned by
  `TestOverflowGuardConditional`, `TestUnaryNegOverflowConditional`).
- **M26 — a vacuous law is not a proof.** A law with no matching function
  subject exited 0; it now records `VACUOUS` and exits 3 unless
  `--allow-vacuous` (pinned by `TestRunProofVacuousExitsNonzero`,
  `TestProveLawBindingAndVacuous`).
- **M34 — an undecided discharge requirement is an error.** A caller of a
  callee that omitted a runtime guard by assuming `requires` stayed green when
  the obligation was undecided; the gate doors now exit 2, while `proof` exits
  3 for the unknown/vacuous case — see the class × door × exit matrix (pinned
  by `TestM34UndecidedDischargeCallerRejected`,
  `TestM34RequiresDischargeIsRecorded`).

The compiler follows its own rules: kernel-adjacent code is human-reviewed
from commit one, and a `--verdict` path is reserved from the start. The flag
and its plumbing exist in M3 (the path is read and recorded); the
Lean-formalizable kernel behind it is not built yet.

## Honest limits of this milestone

- The formatter drops comments outside bodies, because the AST does not retain
  them.
- Body checking is local and small: expressions are symbols, literals, atoms,
  fields, calls, holes, `when`/`dispatch`, collection literals and
  comprehensions, record construction/update, enum construction, interpolation,
  and the pinned operators (`+ - * / % ++ == != < <=` and `and or implies`,
  with unary `-`); there is no bracketed indexing syntax (`xs.get(i)` is the
  lookup), no user-defined operator, and no loop syntax. Capability method
  results and field shapes are opaque `Unknown` until stdlib and foreign
  signatures exist. Builtin methods are the parametric table in
  `builtins/builtins.go`: `String.len/prefix/suffix/contains/quote/split/trim/
  replace/starts_with/ends_with/upper/lower`, `Int.to_str`, `List.len/count/
  push/get/first/sum/join`, and `Map.get/set/len/keys/values`.
- The interpreter runs exactly that fragment. There is no bracketed indexing or
  loop syntax, and no expression statements: effects bind with `let _ = ...` and
  the body ends in one expression. Expressiveness is pipelines of capability
  calls, field reads, same-file calls, builtin-method calls, and recursion
  guarded by `when` (the M11 emitter is the first real customer); the fuel
  counter and the call-depth guard are what make runaway recursion terminate
  honestly.
- Runtime dispatch is dynamic while the checker is opaque. A call that checks
  clean can still fail at run time: an unknown capability method, a namespace
  call such as `Report.render`, or a field that a v0 row does not have. The
  interpreter's errors are the M2 opacity becoming visible, not a checker bug.
- Capability-to-gym mapping reads the declared world tables (M18b): a head's
  family comes from the interfaces it provides; an undeclared head is
  `E_UNKNOWN_TYPE`, so no name-based fallback is reachable. A capability the `demo` world does not provide is
  `E_WORLD` at check/run; a capability outside the profile is bound as a stub
  whose first call names the gap.
- ScratchDb rows are generic v0 columns (`id`, `name`, `tag`, `value`), not
  schema-derived. Session 35's name corpus, in-range ids, and field-shaped
  generators are a later refinement; the rows are deterministic and seeded
  today, which is what reproducibility needs.
- The gym clock is logical, not wall-clock: a fixed 2026-01-01T00:00:00Z epoch
  with +1s per observation. The design note permits real time when it can be
  seeded-stable; a logical clock was chosen so same-seed runs are exactly
  reproducible. Programs that need real timestamps are outside the gym.
- Net is NONE in the gym, not in the type system. Binding a `NetCapability`
  parameter succeeds; the first call errors with "no network in the gym".
  Compile-time absence arrives with the real capability declarations. A foreign
  without a binary mapping is `E_FOREIGN`; a mapped foreign runs out of process
  under the M5a harness. The harness's own limits are stated in its section:
  `cwd` scoping rather than a virtual tree, whole-network coarsening for
  declared `net.*` bounds, and a trusted tier whose bounds rest on the audit.
  Generic in-process trusted foreigns are future work.
- `belay run` `fn` entry parameters must be capabilities; there is no seedable
  source for `Int` or `String` `fn` entry parameters yet. Routes ARE runnable
  without a socket (RUN-1: `--route 'METHOD /path' --param name=value`), and
  route parameters do bind request strings, typed `Int`/`Bool`, capabilities,
  sessions, and harness-sealed Principals. The network listener is RUN-2
  (loopback-only), and RUN-4 serves real data under self-Landlock.
- Real data is RUN-3 (`go.sqlite`), and RUN-4 wires that audited foreign into
  `belay serve`: the listener resolves `--db-path` through the world's declared
  roots, spawns the persistent child, and answers production scoped routes over
  real SQL. After the socket opens it applies Landlock to itself (roots + db
  file read/write; ABI ≥ 4 pins the granted TCP bind port), so the kernel — not
  the adapter — enforces the claim. Two honest limits remain: the port pin is
  TCP-bind scoped (a process that negotiates MPTCP uses a different protocol
  path, so the filesystem ruleset is the primary backstop), and a kernel
  without Landlock or a non-Linux host degrades loudly to user-space path
  checks. `belay run --route` on a production world still has no Principal
  source (`--as` is demo-only), so that combination is honestly refused rather
  than faked.
- Rows are **db-owned opaque values**: `Row` has no free constructor, so a
  program cannot fabricate one (the same sealed-data principle as
  `Principal`). The verbs mutate existing rows (`update_for`/`delete_for`);
  the insert verb was a named future extension until it landed (2026-12-19) as
  `db.insert_for`: the one permitted construction is the `rows`-schema
  memberwise form, checker-validated, and the store stamps the identity
  columns from the scope, so rows stay db-owned. Joins and aggregates are
  **not** in
  the verb set — they are named, audited foreigns or future verb extensions.
- The C backend has the same entry restriction and the same fragment. Foreigns
  are rejected at build time (`E_BUILD`), channels are rejected too
  (`E_BUILD` "channels are interpreter-only at M27"), `NetCapability` compiles
  but its first call reports "no network", routes are emitted as entry points
  (the compiled serve answers them), allocated values are never freed (the process is short-lived and
  fuel-bounded), and string rendering is ASCII-faithful `strconv.Quote`
  (non-ASCII bytes are escaped bytewise). Real-data C runs and the virtual
  tree mapping are future work. A missing C compiler makes `belay build` exit
  1, not 2.
- Channels (M27) are sequential and buffered. There is no `spawn`, closure,
  scheduler, or goroutine substrate yet, so send and recv never interleave and
  an unbuffered rendezvous is `E_RUNTIME`. Ordering, capacity, and the
  `full`/`empty`/`closed` outcomes are deterministic and runtime-tested, but
  the proof fragment does not model delivery contents; the round-trip law
  proves the helper's value contract only. Real concurrency and supervision
  are M28.
- Cross-file capability requirements are enforced at the call site, with three
  deliberate conservatisms. First, an arity mismatch is not a separate error:
  a missing capability argument is `E_NO_CAP`, while other argument mismatches
  are left to the proof gate and body checking. Second, an argument whose type
  is `Unknown` (a capability-method result, a compound expression, or a
  receiver-based value) never satisfies a requirement: `E_NO_CAP` is the
  honest answer until stdlib signatures give those expressions shapes. Third,
  a callee `requires` claim that mentions a capability method is an opaque
  predicate in the VC; an `unsat` result can still PROVE it, but a satisfiable
  model is UNKNOWN, surfaced by `belay proof` (exit 3), never by `belay check`
  as a violation. GET-safety classification is structural as of M18a: an
  interface is read-authority only when it declares `read`, and a GET
  parameter is safe only when every interface in its closure is read. The M4
  name/token heuristic (`Read`, `read`, a standalone `ro`) is retired; an
  undeclared head is denied by default.
- Taint tracking is static and conservative in five stated ways. First, taint
  is a wrapper property that composes **element-wise** through collections
  (M15): `List<Tainted<X>>` may not flow into `List<X>`, and a tainted element
  read is `Tainted<X>`; maps behave the same for keys and values. The wrapper is
  unwrapped one level at a scalar, and a container's own type does not become
  tainted — the elements do. Second, a union with any `Tainted`
  alternative is treated as tainted, because the runtime value may be the
  tainted alternative. Third, an `Unknown` value unifies freely, so a
  capability-method result never produces a spurious `E_TAINT`; capability
  method arguments have no declared shapes in M8, so taint into a capability
  *method* is not checked (function and route calls are). Fourth, a tainted
  branch taints a `when`/`dispatch` result: taint never disappears through a branch
  join. Fifth, an untrusted foreign's result is `Tainted` even when its
  declaration says `Validated<T>` — "everything crossing in is Tainted by
  default" is the seam's honesty rule, and only the human-audited trusted tier
  returns clean. None of this costs anything at runtime: the interpreter and
  the C backend are unchanged, and the taint property exists only in the
  checker.
- The proof fragment is conservative on purpose: linear integer arithmetic over
  the body term grammar (`+ - * / %`, unary `-`, `len(term)`, `++` in length
  positions), integer comparisons, the `smt.` relation pack, and Boolean
  combinations are decided on the fast path; nonlinear `var * var` and `/`/`%`
  are UNKNOWN there and decided by the opt-in BV64 bitblast-retry tier on
  `belay proof`. Opaque predicates
  can prove (an `unsat` result is valid for every interpretation) but a
  satisfiable model over them is reported UNKNOWN, never as a counterexample.
- Law binding is a heuristic: a law applies to functions whose parameter types
  match its quantifiers. A law with no matching function is VACUOUS unless its
  terms are fully translatable, in which case it is a translation-level law and
  is decided directly (M12).
- The self-hosted emitter (M11, readable as of M17.5) assembles **text only**.
  Terms, sorts, and sanitized symbol names are rendered in Go. The intermediate
  row list is a first-class `List<SmtRow>` spliced into the module's `rows()`
  function: the M15.5 list upgrade landed inside M17.5, replacing the M11
  `row_count`/`row_kind`/`row_text` accessors. Assembly is
  `[line_of(r) for r in rs].join("")`, so there is no recursion-depth ceiling;
  an arbitrarily long condition is bounded only by fuel and memory. Type
  inference and the parser remain Go. The quantified law form carries terms as
  of M12, so `len(out) == len(a) + len(b)` is stated as a `law` (see
  `len_concat`); the emitter's own length laws are stated as `ensures`
  postconditions on its interpolated literals (8 PROVEN, including the
  `tagged_line` two-hole interpolation law).
- A body that uses syntax outside the current grammar (for example `match`, or
  `>`/`>=` as body infix operators) stays opaque for formatting and is reported
  by `belay check` as `E_PARSE` with absolute positions, rather than rejected at
  `belay parse` time. This preserves formatting round-trips for un-migrated
  source. Retired `if`/`else` is the one deliberate exception: the parser
  rejects it with the M9a migration hint so `belay migrate` can rewrite it.
- A foreign declaration is single-signature; the design's multi-row auth
  foreigns arrive with the M5 harness.
- The canonical "named arguments at arity >= 3" rule cannot be enforced until
  verb signatures are resolvable; M1/M2 preserve the author's argument form.
- `docs/GRAMMAR.md` records every production the one-page spec left implicit
  and every ambiguity resolved on first contact with the worked examples.

## Related prior art

Bend 2 (laws and proofs, but no capability model), Swift (stable ABI and
runtime safety), Go (canonicalism, boring tooling, fast builds), Rust (type
system discipline), Dafny (auto-verifiable fragments), Unison
(content-addressed code). The design note has the full comparison.
