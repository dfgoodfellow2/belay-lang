# Belay skills: build a backend

Belay is a security-first, agent-first language for backends. The unit of
review is the **signature**: parameter types name the authority a body holds,
and the contract block names what the body promises. Every `belay` block in this
file is a complete program; `cmd/belay/skills_test.go` checks that every snippet
is check-green, runs the entry programs, and pins each named error, so the card
cannot drift from the compiler. "Compiles" here means **check-green**: the
checker accepts the program. The verifier never invokes the C compiler; the
compiled tier is proven separately by the C-arc parity net, which compares the
emitted binary's behaviour to the interpreter's. Either way, this verifies the
snippets, not the language's safety properties.

**Start with [`docs/TOUR.md`](TOUR.md)** — a working, pinned program that
exercises the language end to end (the reading log); this card is the field
guide, the tour is the human on-ramp.

**Scaffold one:** `belay new <name>` emits the golden path as a checked, pinned,
runnable skeleton — roles, scopes, a scoped CRUD resource, a minimal pinned
runloop, and a sample trace. The generator checks its own output and exits
nonzero if it is not green; the auth slice lives in the auth pack
(`packs/belay/auth/`).

**The surface today (season two).** Alongside the arcs below: `Decimal<scale>`
fixed-point and `Interval` enclosures (the numeric tier — scaled quantities and
guaranteed bounds; JSON numbers capture exactly at their declared scale);
`Set<T>` (the set idiom over the map machinery — one backing, two names); the
**sorted-key Map** semantic (canonical rendering: same content → same bytes);
the **collection family** (`contains`, `concat`, `sort`, `merge`, `union` —
family-complete verb sets, so no collection type is the one you stumble on);
`rows_since(t)` on the scoped view (a scoped 90-day lookback); and enum-typed
event payloads (the wire carries the variant name, not an Int tag).

## 1. The shape of a program

A backend has five kinds of declaration: `fn` (a checked body), `route` (an HTTP
entry point), `law` (a claim quantified over values), `runloop` (a closed handler
loop over a durable inbox), and contract lines (`requires` / `ensures`) that cite
verbs. Declare roles and data scopes first. Read a signature top to bottom: the
parameters are the authority the body may use, the contract is what it must
prove, and the body is the only unchecked part. If the signature is right, the
body has nowhere to hide.

```belay
role Student
scope Student(id: Int) for Student

type Account {
  owner: String
  balance: Int where balance >= 0
}

law add_commutes:
  for a: Int
  for b: Int
  a + b == b + a

fn open(owner: String, deposit: Int) -> Account
  requires is_at_least(deposit, 0)
{
  Account(owner: owner, balance: deposit)
}

route GET /students/count (p: Principal<Student>, db: DbRead) -> Int
{
  db.count_for(p)
}
```

`requires is_at_least(deposit, 0)` gives the construction site the fact it
needs to discharge `balance >= 0`; the field guard is proved, not deferred to
the runtime. `law add_commutes` is decided at `check` by the z3-free prover
(bounded case analysis over closed comparisons — advisory verdicts, always
available); `belay proof` decides the full verification-condition set with z3,
the gate whose exit 3 means undecided (and which is skipped without z3).

`runloop` is the service shape: a closed inbox enum, one durable state record
threaded through every handler, a pure `boot`, and a total arm set — one arm per
variant. A handler leads with a per-event `Principal` that the runtime mints;
the loop itself has no identity. The fence below omits the module line because
the verifier prepends `module <basename> exposing ()`. Each `OrderMsg` variant
carries exactly one `Int` payload, so one `step` handler serves every arm; a
multi-payload variant would demand a wider handler.

```belay
role Clerk

enum OrderMsg {
  Placed(id: Int)
  Paid(id: Int)
  Shipped(id: Int)
  Cancelled(id: Int)
}

enum OrderError {
  Duplicate
  Unknown
  AlreadyPaid
  NotOpen
}

type Desk {
  open: Int
  shipped: Int
  seq: Int
}

fn boot() -> Desk
{
  Desk(open: 0, shipped: 0, seq: 0)
}

fn step(p: Principal<Clerk>, d: Desk, id: Int) -> Result<Desk, OrderError>
{
  Result.ok(d)
}

runloop orders
  on inbox(OrderMsg)
  capacity 16
  drain at_most(64)
  state Desk
  init boot()
  pin "orders.pin"
{
  when OrderMsg.Placed(id) -> step(desk, id)
  when OrderMsg.Paid(id) -> step(desk, id)
  when OrderMsg.Shipped(id) -> step(desk, id)
  when OrderMsg.Cancelled(id) -> step(desk, id)
}
```

**The projection step (report tier).** A report is not the loop's state and not a
second source of truth. The deployment owns a projector that re-folds the same
committed log with its own implementation of the transitions; the projector is
an *opinion* over the log, and the pin record is the truth it must agree with.
The acceptance check is projection == fold: the report's rows must be derivable
from the loop state, and the report's freshness marker (log position + final
digest) must equal the pin record's final digest. A divergence is discarded and
regenerated, never patched; a snapshot is a cache, the events are truth.

**The report stage (RT-3).** The projection is read through an ordinary scoped
route: `requires live(p)`, an explicit `p.role()` check (a receipt is not a
boundary), and `DbRead`/`db.row_for(p, id)` over the generated sqlite. The
opaque `Row` is mapped to a typed report record by column name — that mapping is
deployment plumbing at the honest-dialect seam, not a language feature. The
whole chain is the acceptance: log -> fold -> projection -> typed read -> report;
the read is byte-for-byte the fold's values, with no kernel change.

**The mapping idiom (typed foreigns).** A foreign's typed result crosses the
seam as an opaque `Row`, and the program maps it into a typed record by checked
field access, in-language: `let r = go.json(s)` then `Report(name: r.name,
kcal: r.kcal)`. The mapping is visible Belay code a reviewer reads, and the Row
is opaque — it cannot be fabricated (anti-oracle). Per-field taint assigns
naturally in the mapping: a `Tainted<String>` column lands in a `Tainted<String>`
field and a clean sink refuses it until validated; `Int` columns flow clean.
The record-construction alternative (the wire building a record directly) is
held back: it turns the wire into a constructor (a malformed payload could
"build" a record) and carries the Row/Record render-parity hazard (Row sorts
keys, a constructed record uses declaration order). The worked precedents are
`testdata/redteam/report_stage` (the Row -> typed report mapping) and the TF-2
`-> body Schema` foreign shape.

## 2. Identity: login -> principal -> scoped queries

Every route is identity-required by default. A route with no `Principal` must be
`public` (read-only anonymous: health, login) or `public_write` (a named
anonymous write: non-GET, `at_most` required, tainted string inputs). `DbRead`
and `DbWrite` carry `binds_identity`, so a declaration that takes one must also
take a `Principal<Role>`; a `DbScope` is the exception because only
`db.scoped(p)` produces it.

`Principal<R>` is sealed. It has no constructor, literal, cast, or foreign
return: `identity.login` and `identity.bind` mint it, and `db.scoped(p)` derives
the data view. Request strings are `Tainted<String>` by declaration. The serve
adapter mints a `Principal` only from the live cookie session, so request data
can never become an identity.

`identity.bind(email, device_secret)` resolves a remember-device credential to a
`Principal`: the second argument is a long-lived **device secret**, distinct from
the login password, compared constant-time alongside the email. Knowing the email
alone is not a credential — the pass-11 bind-for-email bypass is closed — and the
device-enrollment flow that mints and delivers the secret is the app's domain.
(The gym seeds one device secret per user.)

The login route is the one public write template:

```belay
role Student
scope Student(id: Int) for Student

route POST /login public
  (session: Session<Guest>, email: Tainted<String>, secret: Tainted<String>,
   identity: IdentityCapability) -> Result<Session<R>, AuthError>
{
  let checked = identity.verify(email, secret)
  dispatch checked on Result {
    when ok(p) { identity.login(p) }
    when err(e) { Result.err(e) }
  }
}

route GET /student/count
  (p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}
```

Run the login without a socket:

```console
belay run login.belay --route 'POST /login' \
  --param email=student@demo.belay --param secret=demo-student
```

The serve adapter is not one implementation. There are two serve tiers: the
**interpreted** `belay serve`, and the **pure-C compiled** serve that
`belay build` emits. The compiled tier hosts its own sockets, a vendored
picohttpparser, Monocypher for the session MAC, and Landlock self-confinement:
it applies the ruleset after `bind` and before `accept`, so no request is served
unconfined. Its wire behaviour is byte-identical to the interpreter's, pinned by
the serve parity net. `identity.login` **compiles** (AP-2): a login route mints a
session and the serve adapter sets the cookie from the request-scoped side
channel, so the token never enters the value model. The compiled tier carries
the same `login(p)` contract (verify-then-login) and dual-TTL record as the
interpreter.

The **auth template pack** at `packs/belay/auth` collects these as worked,
check-green examples (login, the revocation flows, the remember-device exchange,
the cookie transport config); the scaffolder (SC-1) embeds them. The lifecycle
verbs (`revoke_lineage`, `revoke_all`) and the `requires fresh(p, window)` gate
are demonstrated there.

## The net capability (outbound HTTP)

`net` is kernel surface, like `db`. A capability declares its host allow-list and
transport bounds — `capability HttpNet: Net hosts ["api.example.com"]
max_response_bytes 1048576 connect_timeout_ms 2000 total_timeout_ms 8000` — the
SSRF story as a type: a host outside the list is refused at check, and a Tainted
host is `E_TAINT` (a user-provided URL can never choose the target). `net.host(h)`
mints a sealed client; `c.get(path)` / `c.post(path, body)` return
`Result<Response, NetError>` with a Tainted body (2xx is `ok`, else `err`). The
transport is the audited `go.net` foreign (the `go.sqlite` pattern): resolve-once,
private/metadata range checks, connect-to-resolved (the DNS-rebinding defense),
TLS against the original hostname; redirects are returned, not followed; the body
is capped mid-read and the connect/total deadlines enforced — no zero defaults.
The scripted gym transport (`Gym.SetNetResponses`) makes net flows testable
without the internet (the OAuth exchange and the meal-parse JSON template ship in
`packs/belay/net`). See GRAMMAR's "NET-1 the net capability".

## 3. Data: scoped verbs and aggregates

`db.scoped(p)` is the only row view. On a `DbScope<S>`: `rows()`, `row(id)`,
`count()`, `sum(.field)`, `avg(.field)`, `min(.field)`, `max(.field)`. A write
principal (`Principal<Role, Write>`, CSRF-verified) adds `update(id, row)` and
`delete(id)`. The raw one-shots are `rows_for(p)`, `row_for(p, id)`,
`count_for(p)`, and the `_for` aggregate forms; there is no unscoped query and
no unscoped aggregate.

A miss is `LookupError.missing` for both "does not exist" and "not yours" — the
anti-oracle rule. Rows are db-owned opaque values: there is no `Row(...)`
constructor, so a program can read, update, or delete a row but cannot fabricate
one. Empty sets are decided, not inherited: `sum` and `count` are `0`,
`avg`/`min`/`max` are `err(LookupError.empty)`.

**Where the rows come from.** The `demo` world answers through the sandboxed
gym, whose declared tables carry a deterministic fixture so a snippet runs
without a store. A production store is a declared `foreign trusted` with an
`engine:` clause (`go.sqlite`, `go.postgres`) mapped at the run door, and its
declared tables start **empty** — declare is create-empty, never a demo load.
The only seeding is app source: `belay new --seed` appends a demo seed route
whose inserts are ordinary Belay writes through the real identity path, and any
other row is one your own route inserted. A fresh store therefore answers `0`
to `count()` until the app has written; that is the honest empty, not a bug.

```belay
role Student
scope Student(id: Int) for Student

fn stats(p: Principal<Student>, db: DbRead) -> Int {
  let s = db.scoped(p)
  let total = s.sum(.value)
  let mean = s.avg(.value)
  let n = s.count()
  dispatch mean on Result {
    when ok(avg) {
      avg
    }
    when err(e) {
      0
    }
  }
}
```

The receiver names the set; the verb names the aggregate. Never count rows in a
loop when an aggregate answers the value.

The scalar pair `min(a, b)` and `max(a, b)` is generic over Ordered (Int and
String's byte-lexicographic order) — the corpus's first builtins whose summary
claims are PROVEN at check by the two-case total-order split. Clamp is the
composition, not a builtin: `max(lo, min(x, hi))` (explicit is the default; the
named kernel forms are for primitives, and the spine's `clamp_mastery` is the
worked example). The List pair `xs.min()`/`xs.max()` is the same generalized
Ordered result; an empty list is `err(LookupError.empty)`. The scoped field
aggregate `min(.field)`/`max(.field)` remains Int-valued.

**Record-shaped writes: bulk, nullable, keyed (the record-surface arc).**
Three spellings complete the data surface, each the ONE way for its job:

- **Bulk is the collections form of `insert_for`** — not a second verb:
  `db.insert_for(p, [Notes(title: "a"), Notes(title: "b")])` inserts the list
  as ONE call, all-or-nothing (any failing record rolls the whole call back
  and names the record). A one-element list is the same verb, the same
  spelling — never a per-row loop, and the empty list is the legal degenerate
  call that answers an empty list.
- **A nullable field is `?` on the rows schema** — `title: String?`. The
  omission is legal in the record literal and rides the wire as the key's
  absence (there is no null value to compare against). Reading a nullable
  field requires the checker-proven guard: `when row.has(.title) { ... }`
  discharges it inside the branch; an unguarded read refuses at check
  (`E_HAS_GUARD` with the exact spelling). Aggregates skip absent entries —
  the `avg` divisor is the folded count — and a present non-Int still stops
  loudly.
- **A natural key is `key` on one field** — `sku: String key` (single =
  length 1; a second key field is a check refusal). The keyed verbs are
  scoped like every verb: `upsert_for(p, row)` is insert-or-REPLACE by the
  key (native-atomic in the store's single statement — the parent never
  checks-then-acts, and a field the source dropped is dropped);
  `row_for_key(p, key)` reads by it; `delete_for_key(p, key)` deletes by it.
  Another owner's key answers exactly like a missing one, and `upsert_for` on
  a keyless table refuses at check. Row-id mutation (`update_for(id, …)`,
  `delete_for(id)`) and keyed mutation are different jobs — surrogate identity
  vs natural identity — and the family carries both.

**Secret fields.** A `rows` schema may declare a field of exactly
`Secret<String>` (any other Secret shape is `E_TYPE` at the declaration). The
memberwise constructor takes the app's own plaintext for that field — a clean
`String` flows in with no widening — and the store envelopes the field
individually at rest, even under the engine declaration's `plain` opt-out
(`plain` with a key is the fields-only mode: blob sealing off, Secret fields
still sealed). The anti-oracle holds at the seam: a `secrets.NAME` value never
flows into a Secret field (`E_SECRET_LEAK`), and a stored Secret field read
back renders as the opaque `secret(<Schema>.<field>)` on every path — print,
diagnostics, JSON — never the stored value. A sensitive-looking plain `String`
field name (password, username, token, and kin — a closed trigger list) earns a
green, exit-neutral advisory suggesting `Secret<String>`; the advisory never
refuses. The type is the mechanism.

## 4. Iteration: bounded loops, aggregates for values

The collection loop is the default iteration shape: `for row in s.rows()` walks
the finite collection exactly once, in order, and the body is effect-only
(`Unit`). There is no `break`, `continue`, `return`, or `goto`; each visit
charges one fuel tick and the bound is `len(...)` by construction.

The counted loop is for effects over a numeric range:
`for i in 0..n at_most(N)`. `at_most(N)` is **not optional** — the declared cap
caps the trip count. It is evaluated once, the declared header budget is
affordability-checked before the first body step, and a real trip count above
`N` fails closed (`E_RUNTIME`) rather than silently truncating. The body's own
work still charges the global fuel, so size `--fuel` for it. Use an aggregate
when you want a value; use a loop only for its effects.

```belay
role Student
scope Student(id: Int) for Student

fn report(p: Principal<Student>, db: DbRead, out: PrintCapability) -> Int {
  let s = db.scoped(p)
  for row in s.rows() {
    let _ = out.print(row)
  }
  let total = s.sum(.value)
  let mean = s.avg(.value)
  for i in 0..s.count() at_most(100) {
    let _ = out.print(i)
  }
  dispatch mean on Result {
    when ok(avg) {
      total + avg
    }
    when err(e) {
      total
    }
  }
}
```

The counted loop records the derived claim `ensures at_most(100, s.count())`; a
symbolic trip count is an honest proof-gate UNKNOWN and the runtime guard
enforces it.

## 5. The spine pattern: the first project

A service is an event grammar folded through pure state by a closed loop, then
pinned by its trace. That is the **spine**, and it is the first project to build:
get the spine right and every later feature is a new event, a new pure
transition, or a reader over the same state. The worked example is
`testdata/apsis_spine.belay` — the Apsis mastery loop — with its trace at
`testdata/apsis_spine.trace.jsonl`; `testdata/redteam/apsis_spine/` runs the same
bytes behind a `check.expect` and a `run.expect`.

Build it in five moves. Each move removes a class of bug the next one cannot see.

**(a) The event grammar — an enum of what happened.** Every event is a sealed
enum variant with a declared payload. Keep each payload wire-bindable (`Int`,
`String`, `Bool`, `Time`, `Tainted<T>`, `List<T>`); a variant may carry several
fields (the fixture's `Judged` carries six `Int`s), but the shape is fixed at
declaration. WHY: the inbox type is the whole admitted vocabulary, so a new event
is a check-time break in every arm set, never an untyped map that slips through.
A `Timer(now)` is an ordinary variant — due-ness is data compared by a handler,
not a runtime clock or a stored "due" flag. Payload lists and record-constructor
arguments may span lines (a newline inside those balanced lists is whitespace;
`fmt` normalizes to one line), and a premature line break elsewhere names the
single-line rule instead of failing opaquely.

**(b) The state as pure records.** The state is a `type` of records and lists,
changed only by `{ s | field = v }` and comprehensions. There is no setter and no
mutation. WHY: every transition then has the shape `(state, event) -> state`, so
the input log is truth and the state is its fold. Replay, sampling, and the
committed replay record in (e) are only meaningful because of this.

**(c) The runloop form — a closed, bounded, declared loop.** Name the inbox, the
`capacity`, the `drain at_most(N)`, the `state`, the `init`, and the `invariant`;
write one arm per variant and no `else`. WHY: each clause is a check-time row
(`docs/GRAMMAR.md` § "IT-5 the runloop"), so capacity is backpressure rather than
a drop, the drain cannot silently truncate, and a missing arm is a rejection even
when the trace never carries that variant. State is durable data, never retained
authority.

**(d) The badge check — a receipt is not a boundary.** A handler that leads with
`p: Principal<Role>` still reads the granted role back and refuses a mismatch
before touching state:

```text
let role: String = p.role()
```

WHY: the `Principal` proves what the runtime minted, but the handler is the
boundary that decides whether that role may do *this* transition. A receipt is
not a boundary; the reader turns identity into an authorization decision. The
compiled tier emits the same guard from the same `p.role()` reader.

**The compile-time form of the same rule (the split-route pattern).** A
code-value authority rule (e.g. an admin-only action) lands at the loop as the
badge check above — that is defense-in-depth. The compile-time boundary is one
layer up: expose TWO routes with different `Principal<Role>` types
(`POST /records` taking `Principal<Teacher>`, `POST /excused` taking
`Principal<Admin>`), so the runloop inbox only ever sees already-authorized
events. The typed route is the primary boundary; the handler's role readback is
the belt behind it.

**(e) The pin — the language owns the replay expectation.** A runloop header
may declare `pin "<file>"`: the committed replay record (a sidecar next to the
source, generated by `belay pin --update`, never hand-written) — and
`ensures <law>`: a declared law over the final replayed state. Four checks stand
between a claimed pin and a real one: **arm coverage** (every dispatch arm is
exercised at least once — kills the empty/trivial trace), the **per-event
invariant** (evaluated after every `ok` transition — kills the bad mid-state),
the **digest compare** at the run door (the record's per-event state digests are
compared to the replay and the FIRST differing event is named — kills silent
drift), and **ensures** over the final state (kills the unquestioned
regeneration; `belay pin --update` can FAIL with `E_PIN_ENSURES`). The doors
divide the work: `check` refuses an unpinned loop and verifies format/coverage;
`run` replays, compares, evaluates ensures, and **never rewrites** the record;
`build` default-bakes the committed record; `serve` never loads a pin (pins are
gym artifacts, not production machinery). WHY: a pinned loop is a guarded loop;
with a committed trace and its digest, a changed transition, a dropped payload,
or a reordered fold fails CI, so determinism is language-enforced rather than an
anecdote.

The whole spine, compactly — one event grammar, one record state, one guarded
handler, one closed loop:

```belay
role Teacher

enum MasteryMsg {
  Judged(id: Int)
  Timer(now: Int)
}

enum MasteryError {
  Forbidden
}

type Mastery {
  seen: Int
  due_at: Int
}

fn boot() -> Mastery
{
  Mastery(seen: 0, due_at: 0)
}

fn consistent(m: Mastery) -> Bool
{
  is_at_least(m.seen, 0)
}

fn on_judged(p: Principal<Teacher>, m: Mastery, id: Int) -> Result<Mastery, MasteryError>
{
  let role: String = p.role()
  when is_not_equal(role, "Teacher") {
    Result.err(MasteryError.Forbidden)
  } else {
    Result.ok({ m | seen = m.seen + 1, due_at = id + 3d })
  }
}

fn on_timer(m: Mastery, now: Int) -> Result<Mastery, MasteryError>
{
  Result.ok({ m | due_at = now })
}

runloop mastery
  on inbox(MasteryMsg)
  capacity 256
  drain at_most(1024)
  state Mastery
  init boot()
  invariant consistent
  pin "mastery.pin"
{
  when MasteryMsg.Judged(id) -> on_judged(mastery, id)
  when MasteryMsg.Timer(now) -> on_timer(mastery, now)
}
```

Two habits complete the pattern. **Filter, don't early-return:** no `break`,
`continue`, or `return` in a loop — filter first with a comprehension and let
the loop visit each survivor once. WHY: one visit per element is what makes the
bound exactly `len` and the exit total; an early exit hides a state the bound no
longer describes. **Aggregates over loops:** use `sum`/`count`/`avg`/`min`/`max`
for a value and a loop only for effects. WHY: an aggregate is one checked claim
over the set, while a hand-rolled accumulator is unchecked body that re-derives a
verb the language already owns.

## Aside: memory — the value graph and the receipt

Belay's ownership model is Perceus-style reference counting over a
**well-founded acyclic DAG**: construction is the only way to build a value and a
value cannot contain itself, so cycles are unconstructible and no cycle
collector is needed. Big data lives in regions — an arena whose lifetime is the
handler's — so bulk allocation is reclaimed in one step. The receipt from the
1M-transition benchmark: 1,000,000 transitions, **2 mallocs**, **999,999 reuse
hits**, and a peak of **12,856 KB that stays flat**, against **501,784 KB** with
no free. The argument is `docs/RC-SOUNDNESS.md`; the measurements are
`docs/MEMORY-AUDIT.md`.

## 6. Running: check, route, serve, headline

| Command | What it does |
|---|---|
| `belay check FILE` | parse, check, and report obligations; exit 2 on a program error |
| `belay check --headline FILE` | print the deterministic claim headline (the consent surface) |
| `belay proof FILE` | generate verification conditions and decide them with z3; exit 3 is an undecided gate |
| `belay run FILE` | execute `main` in the sandboxed gym |
| `belay run FILE --route 'POST /login' --param name=value` | execute one declared route without a socket |
| `belay run --events FILE FILE` | replay a finite runloop trace in the gym (the runloop trace replay) |
| `belay serve --listen 127.0.0.1:8080 FILE` | open the deployment listener (governed flag; route bodies run concurrently, bounded by `--max-in-flight` — default 64, `0` means explicitly unbounded) |
| `belay serve --loop-events FILE FILE` | host the live loop against an append-only JSONL stream |
| `belay build FILE` | lower the program to C and emit a binary — the C-arc: identity, foreigns, the runloop, and the serve harness |
| `belay test FILE` | run laws, contract claims, and the red-team corpus |

A `build` binary's entry is chosen by what the program declares: routes become
the listener, a runloop becomes the loop, and both become the combined main
(`--serve` hosts the live loop and answers the route table; otherwise the baked
replay). Flags precede the source: `belay build -o out FILE`,
`belay run --events trace FILE`, `belay serve --loop-events stream FILE`.

The **headline** is the consent surface: routes, world/tier, capabilities, needs,
laws, and obligation counts, all projected from the program and its grants. It is
byte-identical for the same program, so a diff means the authority claims
changed — not that a renderer reordered them. Locally the human running the
command is the consent; in an online chat the headline is the permission prompt.

Tiers: `demo` is the sandboxed gym (virtual filesystem, seeded ScratchDB, no
network). A project world with `fs_root` is the real-filesystem tier, confined
to the declared roots. The data tier is `local` by default or attested
(`ci`/`shared`).

```belay run
fn main(out: PrintCapability) -> Int {
  for i in 0..3 at_most(3) {
    let _ = out.print(i)
  }
  0
}
```

`belay run` prints `0`, `1`, `2`, then `0`; the same program is the smallest
example of a bounded counted loop.

## 7. The trust story

Locally, **the file is the boundary**: the language's scope verbs govern callers
that speak the protocol, not a process that opens the SQLite file directly.
`scope` enforcement is real behind the pipe, and deployment confinement (file
mode/owner, Landlock, a separate uid) is what keeps the file boundary real. The
attested tiers (`ci`/`shared`) narrow the caller trust: the interpreter sends a
MAC'd `scope/v1` claim, the foreign verifies it with a supervisor-provisioned key
and stamps liveness with its own clock, and a raw or unkeyed claim is refused.
Grants are human-owned files bounded by the repository; an agent requests
authority through `obligations.json` and never grants it.

## 8. Where truth lives

- `belay verbs` — the canonical, machine-derived list of every built-in verb and
  primitive. `--json` is for agents; `--markdown` regenerates
  `docs/BUILTINS.md`, which is never edited by hand.
- `docs/GRAMMAR.md` — the normative grammar and the arc decisions.
- `docs/AUTH-AUDIT.md` and `docs/DATA-PLANE-AUDIT.md` — the deployment trust
  checklists for identity and the data plane.
- `docs/RC-SOUNDNESS.md` — the ownership soundness argument: why the value graph
  is acyclic and the reference count is exact.
- `docs/MEMORY-AUDIT.md` — the measured receipt (transitions, mallocs, reuse
  hits, peak residency).
- `docs/VENDORED.md` — the vendored C dependencies (picohttpparser, Monocypher)
  and their provenance.
- Diagnostics are structured JSON on stderr with a stable `code` and teaching
  `hints`. Exit 2 is a program error, 3 an undecided proof, 4 a stopped runtime.

## 9. First mistakes

| Code | Symptom | One-line repair |
|---|---|---|
| `E_NO_IDENTITY` | a raw identity-bound capability with no `Principal` | add `p: Principal<Role>`, or mark the route `public` if it serves no per-user data |
| `E_TAINT` | clean `String` from a request, or tainted data in a clean sink | declare request strings `Tainted<String>`; sanitize explicitly before a clean position |
| `E_LOOP_UNBOUNDED` | a counted loop with no `at_most(N)` | add `at_most(N)`, or iterate a collection whose length is the bound |
| `E_LOOP_ESCAPE` | `break`/`continue`/early `return` in a loop | remove the exit, filter first with a comprehension, or use recursion |
| `E_BUILD` | a program the checker accepts but the C backend cannot lower yet | run it on the interpreter (`belay run`/`belay serve`), or remove the uncompiled feature; the diagnostic names the seam |
| `E_POLICY` | a governed flag (`--fs-real`, `--listen`, and the rest) without its grant | ask the human to add `grant <flag>` to the repository's `.belay-policy` |

The first four programs are the exact failures `TestSkillsSnippets` pins; the
fifth is the compiled tier's write path — check-green, and `belay build` now
emits it (the body-binder catch-up, `.redteam/design-body-binder-catchup.md`):

```belay error=E_NO_IDENTITY
role Student

route GET /report
  (db: DbRead, id: Int) -> Int
{
  db.count()
}
```

Repair: add `p: Principal<Student>` and use `db.count_for(p)`, or mark the route
`public` when it reads no per-user data.

```belay error=E_TAINT
route GET /hello public (name: String) -> String
{
  name
}
```

Repair: declare `name: Tainted<String>` and keep it tainted until an explicit
validate/sanitize step.

```belay error=E_LOOP_UNBOUNDED
fn main(n: Int, out: PrintCapability) -> Int {
  for i in 0..n {
    let _ = out.print(i)
  }
  0
}
```

Repair: write `for i in 0..n at_most(100)`, or iterate a list whose length is
the bound.

```belay error=E_LOOP_ESCAPE
fn main(out: PrintCapability) -> Int {
  let xs: List<Int> = [1, 2, 3]
  for x in xs {
    break
  }
  0
}
```

Repair: filter first — `[x for x in xs where is_positive(x)]` — and let the loop
visit every remaining element exactly once.

```belay
body NewClaim {
  name: Tainted<String>
  value: Int
}

route POST /claims public_write (id: Int) body NewClaim -> Int
  requires at_most(10, id)
{
  body.value
}
```

`belay check` admits this route, and `belay build` compiles it — the compiled
tier binds typed JSON request bodies at full error parity with the interpreter:

```console
belay build -o claims-serve body.belay   # exits 0; claims-serve is the pure-C serve binary
```

The declared schema is the binder: every string leaf arrives `Tainted` — a JSON
string is hostile by definition, so the taint discharge is static, carried by
the type graph. On the wire, a wrong or missing `Content-Type` answers
`415 UnsupportedMediaType`, a body over the 1 MiB cap answers
`413 PayloadTooLarge`, and every schema fault — malformed JSON, an unknown
field, a null or mistyped leaf — answers `400 BadRequest.json`, the same fault
wire and operator log the interpreter serves. The parity harness's 13 body
cells pin the two doors byte-identical (see GRAMMAR's body-binder arc).

## 10. Packs

A pack extends the dictionary: verbs, laws, fns, types, and foreign
declarations as Belay source, admitted by source expansion and re-proven by
your checker. A pack may not carry checker code; no binaries; no trust files;
no code runs at install.

**Use.** `belay packs install <owner/ident> --from <local-dir>` copies the
bytes and prints the content hash it recomputed — the consent line;
`belay packs lock` writes the pin into `.belay-audit` (the lockfile IS the
audit file); `use pack <owner/ident> as <alias>` in source; citations are
`alias.verb`; check admits only pinned bytes — installed but unlocked grants
nothing.

**Trust.** The pin is the authority; installation proves nothing beyond the
hash. No curator blessing exists in v1 (the index waits for a second party) —
review the bytes and pin the hash yourself.

**Author.** A pack is a directory with a canonical `pack.manifest` (pack/v1)
plus ordinary `.belay` sources; the content hash covers the exact file bytes;
trust files (`.belay-policy`/`.belay-audit`) anywhere in the tree are refused;
`packs/belay/auth` and `packs/belay/net` are the worked examples.

**Publish.** Host the pack in your own git repository; v1 has no remote fetch
— consumers install from a local clone; propose a listing on the public site's
pack catalog by PR (agents draft, humans approve).

## 11. References

The canonical documents, in the Belay repository:

- `docs/SKILLS.md` — this card's source; the agent golden path, machine-checked
  by `skills_test.go`.
- `docs/BUILTINS.md` — the generated verb and primitive list via
  `belay verbs --markdown`; never hand-edited.
- `docs/RULES.md` — the nine design rules P1–P4/S1–S3/A1–A2 and the governance
  monotonicity family.
- `docs/TOUR.md` — the working, pinned reading log.
- `docs/GRAMMAR.md` — the normative grammar and arc decisions.
- `docs/REFERENCES.md` — where each rule is cited, generated by `belay refs`.

The public site (belay-lang.dev) mirrors these documents at stable URLs and
runs the check tier in-browser in its playground.
