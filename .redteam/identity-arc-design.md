# The Identity Arc — compile-time identity and authorization for Belay

**Status:** M36a and M36b LANDED (2026-11-27; M36b in commits `ac5c311` and `773a44d` plus the docs commit); **M36c remains design + plan**. See §4 M36a/M36b for the landed notes and the recorded deviations (`main` binder in batch 2; `logout` added to `Identity`; the M36b structural `_for` verbs, expiry at the identity boundary, partial `scoped_to`, and opaque `at_most`).
**Repo:** `~/Projects/Personal/belay` @ `bb27ff8`.
**Vault:** `topics/programming/security-first-agent-first-language-design.md` (session 82 scorecard; sessions 5–9 auth vocabulary).
**Deliverable owner:** implementation-specialist. **Decision owner:** the lead + user.
**Scope:** the untrusted-USER cluster named by the session-82 scorecard — CWE-306 (authn), CWE-352 (CSRF), CWE-639 (IDOR). The untrusted-DATA and memory clusters are already strong; this arc must not weaken them.

---

## 0. The frame in one page

The user-decided frame (this session) is **compile-time structural enforcement**:

1. **A route/handler that uses an identity-bound capability must declare a `Principal` parameter.** The misconfiguration — "a route that serves user data without an identity" — cannot be written. It is not a runtime middleware check that can be forgotten, reordered, skipped, or bypassed by a new controller.
2. **Scoped DB verbs close IDOR at the type level.** The only row access available to a handler is a scope derived from its `Principal` (`db.scoped(p)` / `db.rows_for(p)`). There is no unscoped row verb in the checked surface, and no way to widen a scope.
3. **The gym implements deterministic users.** The demo tier has seeded users, seeded rows, a seeded login, and fixed CSRF tokens. The whole flow runs before any real credential exists, and the same source runs in production with only the world declaration and the audit changed.
4. **Real credential verification is the production tier behind the audit gate** — the exact `fs` pattern: the gym's virtual FS and the real-fs tier share one interface, and the real tier is a declared-root/audited implementation. Password hashing, OIDC validation, and session crypto live in a small, hash-pinned, human-audited core. The app code is unchanged.
5. **The audience includes non-programmers vibe-coding backend apps.** The safe path must be the easy path: the default route shape is the secure one, the compiler's error names the one missing parameter, and the dangerous form does not exist to be copied from a forum.

**The headline claim, stated honestly:** the type system makes the *question* "give me another tenant's row" unaskable, and makes "serve this route without an identity" unwritable. It does **not** prove the audited core's crypto is correct, nor that the DB provider's filter is correct. Those are audit boundaries, named and small. The guarantee is only as strong as the audit; the design's job is to make the audit surface tiny and mandatory.

**Relationship to the existing design.** The vault already contains the vocabulary: `Principal` (opaque type scheme), `binds_identity`, `scoped_to`, `no_route_without_identity`, `live`, `delegates`, `requires_role`, `expires`. The session-82 finding is exact: these are **vocabulary without semantics** — they parse and are never interpreted. This arc gives each one a semantics or retires it (see §2.12).

---

## 1. Best-in-class survey

The survey question: *how do real systems put identity into the language or framework, and what does each model buy?* The design borrows mechanisms, not slogans.

### 1.1 Object-capability identity (Pony, E, Miller)

Mark Miller's object-capability (OCap) model treats an object reference as the capability: a capability is "an unforgeable token that (a) designates an object and (b) gives the program the authority to perform a specific set of actions on that object" [1]. Unforgeability comes from the language: no pointer arithmetic, type safety, memory safety, no global variables, no ambient authority. You can only get a reference by constructing the object or being passed it. Pony makes this a type-system property: `Main` receives an `Env` whose `root` is an `AmbientAuth` token; derived authorities (`TCPConnectAuth`) are required as a parameter and are **unused at runtime** — the compiler check is the whole guarantee [2]. Pony's `iso` reference capability can also make a token **single-use** because the callee must consume it [3].

**What Belay takes:** the unforgeable-token discipline, the "authority is a parameter, not a global", and the "constructor is the only source" rule. `Principal` is the identity token; `IdentityCapability` is the only source; `DbScope` is a derived authority. **What it rejects:** Pony's reference capabilities solve aliasing/concurrency, not authentication; Belay already has no shared mutable state, so the relevant half is the OCap *authority* half. Belay also cannot rely on "no globals" alone — the gym and the world are ambient by design — so the checker must be explicit about which capabilities are identity-bound.

**Why it matters for the vibe-coder:** in Pony, a function that needs network authority *cannot be called* without the token. The same shape gives Belay its error: a route that needs row authority cannot be declared without a `Principal`. The compiler, not a middleware stack, is the gate.

### 1.2 Typestate authentication (Rust's lightweight typestate)

Rust's typestate pattern encodes protocol state in the type: zero-sized marker types (`Unauthenticated`, `Authenticated`), a generic `Client<State>`, and transition methods that **consume `self`** and return a new type. Using the old state after a transition is a compile error; `PhantomData` makes the state zero-cost [6]. Builders use the same trick to make `build()` uncallable until required fields exist. The pattern is now common enough that libraries expose `Proof<C>`-style zero-sized tokens that can only be obtained by verifying a capability, so "the check was forgotten" is a build failure rather than a review note [7].

**What Belay takes:** the *transition* idea, not the borrow-checker machinery. `Session<Guest> --login--> Session<R>` and `Session<R> --verify_csrf--> Session<R, Write>` are typestate transitions; the old state is unusable after the transition because the value is consumed by the method. `Principal<R>` is the proof value; `Principal<R, Write>` is the stronger proof. **What it rejects:** Rust encodes state with generics and `PhantomData` because it has no other way; Belay has declared types, enums, and a checker that already tracks capabilities. The Belay version is lighter: a sealed type with a role argument, plus a marker argument for the write bit. No borrow checker, no lifetime annotations.

**Honest difference:** Rust's typestate is *library-level* — a library author can choose to forget it, and another library can bypass it. Belay's version is in the *language*: the route form and the capability rule are checked by the compiler, so an app cannot opt out by using a different library.

### 1.3 Capability URLs and the bearer-token model

A capability URL grants access to anyone who possesses the URL; the W3C TAG's "Good Practices for Capability URLs" documents the pattern and its leak surfaces — browser history, `Referer`, logs, chat, email forwarding, screenshots — and recommends high entropy, short expiry, revocation, and not putting them in places that leak [5]. Session cookies are the same model with a different transport: the bearer token is a capability, and possession is authority. OWASP's session guidance is the operational form of this: high-entropy IDs, rotation, timeouts, invalidation, cookie attributes [8].

**What Belay takes:** the *capability* semantics for the session token (unforgeable, high entropy, expiring, revocable), and the *one-time link* use for password reset (a capability URL is acceptable where a URL is the delivery mechanism). **What it rejects:** using capability URLs as the primary session mechanism. URLs leak in ways headers do not; the session belongs in an `HttpOnly`, `Secure`, `SameSite` cookie (or a bearer header), not in a path. The type system can model the token (`Session<R>`), not the browser's handling of it; the audited core owns the transport.

### 1.4 Framework middleware — the runtime model, and why the compile-time version differs

Django's `AuthenticationMiddleware` attaches a `request.user` to every request (a lazy object backed by the session); `login_required` is a decorator that redirects unauthenticated requests [15]. Rails uses `before_action :require_authentication` (the Rails 8 generator's default) or Devise's `authenticate_user!` (opt-in per controller); `skip_before_action` removes it [16]. These are **runtime checks on an ambient request object**. They are good engineering, and Rails 8's "everything requires auth by default" is a real improvement over opt-in Devise. But the structural properties are weak:

- **Forgettability.** A new controller/route that does not include the filter is served. The framework's default may be safe, but the check is a line a generator can omit.
- **Ordering.** Middleware order is configuration; a CORS or auth middleware placed after a permissive handler can change the outcome.
- **Ambient authority.** `request.user` exists on every request; the unauthenticated state is a valid object (`AnonymousUser`), so code can proceed and merely *look* unauthorized. The type does not distinguish "user" from "anonymous user".
- **Review surface.** The auth policy is spread across settings, decorators, controller concerns, and route files. The handler signature says nothing about who may call it.

The compile-time version differs on each axis: identity is a **parameter** (so it cannot be omitted), it is a **type** (so anonymous is not a value of the same type), it is **in the signature** (so the review surface is the handler), and it is **checked once at declaration** (so ordering and configuration cannot change it). The cost is one extra parameter; the benefit is that the misconfiguration is unrepresentable rather than merely discouraged.

**Belay takes:** the operational lessons (deny by default, rotate on login, cookie attributes, CSRF tokens) from the frameworks and OWASP. **Belay rejects:** the ambient `request.user` model as the *enforcement* mechanism. The gym still has a request-shaped harness, but the handler's `Principal` param is the proof, not a lookup.

### 1.5 Session management best practice (OWASP)

The OWASP Session Management Cheat Sheet's load-bearing rules [8]:

- **Session ID properties:** high entropy (≥64 bits; 128-bit length is the common floor), generated by a CSPRNG, not predictable, not in URLs, not descriptive names, stored server-side and invalidated on logout.
- **Rotation:** a new session ID on login and on privilege change; this is the session-fixation defense [8][9].
- **Timeouts:** idle timeout and absolute timeout; both are mandatory for an authenticated session; the values are policy (OWASP gives examples, not a single number).
- **Cookie attributes:** `HttpOnly`, `Secure`, `SameSite` (`Strict` or `Lax`; `None` only with `Secure` and a reason), `Path`, `Domain` scoped narrowly; no wildcard domain cookies.
- **Invalidation:** logout, password change, privilege change, and idle/absolute expiry all invalidate server-side; a stateless JWT needs short lifetimes plus revocation.
- **Binding:** the session should bind to the user agent/context where feasible; at minimum, rotate and expire.

Belay's contribution is not a better cookie. It is the **type-level consequence**: `Session<Guest>` is not `Session<R>`; `Session<R>` is not `Session<R, Write>`; a handler that needs write authority cannot receive the read state. The audited core owns entropy, rotation, and storage.

### 1.6 Password and OAuth handling (the production tier)

**Passwords.** OWASP's Password Storage Cheat Sheet recommends Argon2id with a minimum of 19 MiB memory, 2 iterations, 1 degree of parallelism; scrypt with N=2^17, r=8, p=1 as the fallback; bcrypt with cost ≥10 and a 72-byte password limit for legacy; PBKDF2-HMAC-SHA-256 at 600,000 iterations for FIPS; a unique per-password salt is mandatory; a pepper is optional defense in depth [10]. The Authentication Cheat Sheet adds: constant-time comparison, a dummy hash on unknown users to equalize timing, no account-existence oracle, rate limiting, and no password in logs [18].

**OAuth/OIDC.** RFC 9700 (OAuth 2.0 Security BCP, Jan 2025) recommends PKCE for every authorization-code flow, exact redirect-URI matching, no implicit or password grants, and sender-constrained tokens where possible [13]. OpenID Connect Core requires ID-token validation of the issuer, audience, expiry/issued-at, nonce (when sent), authorized party (`azp`) for multi-audience tokens, and the signature via the provider's JWKS, with a bounded JWKS cache and rotation [14]. State and nonce are one-time values; replay is a failure.

**What Belay takes:** the audited core *is* this checklist, hash-pinned and diff-audited. The language contributes the shape: `Tainted<Password>` can only reach the `IdentityCapability` (a taint sink), `AuthError` enumerates failures as values, `Principal` is minted only after the core verifies, and `Session` is unforgeable. **What it rejects:** writing crypto in Belay in M36. The core is a foreign (or a future Belay module) that is adopted and audited, per the vault's "adopt, don't write" decision (session 6). The language's job is to make the unsafe call impossible, not to reimplement Argon2.

### 1.7 What this survey implies for Belay — the decision table

| Model | What it proves | What it cannot prove | Belay's use |
|---|---|---|---|
| Pony OCap | authority is an unforgeable reference; no ambient globals | that a token means a *user*; concurrency aliasing (Pony's ref caps) | `Principal` as an unforgeable identity token; `IdentityCapability` as the sole source |
| Rust typestate | protocol state transitions; proof tokens | runtime credential correctness | `Session<Guest|R|R,Write>`; `Principal<R,Write>` as a proof value |
| Capability URLs | possession is authority; leak surfaces | user intent (CSRF), revocation at scale | one-time reset links; session token as a capability, not a URL |
| Django/Rails middleware | a runtime check happened on this request | that every route has it; that the type says so | operational policy (deny default, rotate, cookie flags); rejected as enforcement |
| OWASP session/CSRF | the operational invariants | that the app used them | the audited core's checklist; `E_SESSION`/write bit at the type level |
| Argon2id/OIDC BCP | credential verification, when implemented correctly | implementation correctness | the production foreign, hash-pinned and audited; never written in app code |

---

## 2. The language design, made precise

The design adds **four type constructs**, **one declaration kind**, **one modifier**, **one checker rule family**, and **one world policy**. It removes no existing safety property.

### 2.1 Declarations: roles, scopes, and the sealed types

**Roles are nominal types.** A role is declared once and has no values, fields, or constructors:

```belay
role Student
role Teacher
role Admin
role Guest          # Base: the pre-login session state; not a Principal
```

`Guest` and `System` are **Base** roles: `Guest` is the pre-login session state and is not a `Principal`; `System` is the least-authority production entry (a `Principal`, never bound by `--as`). The three user roles above are illustrative project declarations; a project may declare others.

**Scopes attach a data view to roles.** A scope declaration names a key type and the roles it serves. A role has at most one scope in M36; a scope may serve several roles:

```belay
scope Student(id: Int) for Student
scope School(id: Int) for Teacher
scope Admin(id: Int) for Admin
```

`scope Student(id: Int) for Student` means: "the `Student` role's data view is keyed by an `Int` row id; a `Principal<Student>` can derive a `DbScope<Student>`." `scope School(id: Int) for Teacher` means: "a `Principal<Teacher>` derives a `DbScope<School>`; the scope's key is a student id within the teacher's school." The provider owns the predicate (owner column, school column); the language owns the nominal scope and the role mapping. This division is the audit boundary (see §2.6).

**The admin case is an ordinary scope, not an exemption (Q6, lead override).** `scope Admin(id: Int) for Admin` is a named scope whose provider predicate is "all rows"; a `Principal<Admin>` derives a distinguished `Scope::Admin`-style **scope value** through the same `db.scoped(p)` path as every other role. It is explicit in every signature it is passed to and its predicate is audited like every other. There is **no unscoped elevation surface**: no `Unscoped<...>` capability, no scope-type escape, no ambient admin mode. Scoping is total — the only way to reach rows is a named scope value whose predicate the audit can see (rule 11: the elevation is visible, not implicit).

**The production entry is the dedicated Base `System` role (Q8, lead framing 2026-11-27).** `System` is the least-authority principal a production `main` binds; it is **not** an admin principal and gets no blanket authority. Its data view is whatever narrow `scope ... for System` the project declares (commonly a maintenance or ops scope), and it must still pass through R3/R5 like any other role. The gym's `--as` test-harness binding is gym-only and never binds `System` anywhere; a production `main` obtains `Principal<System>` from the audited core's service credential, not from a flag. This keeps "system entry" from becoming the admin escape that Q6 rejected.

**The namespace rule:** a `role` and a `scope` may share a name (`role Student` + `scope Student`), because they are two declarations of one concept; two roles or two scopes with the same name are `E_COLLISION`. `Guest` is a Base role marker and may not be used as a `Principal` type argument (`E_TYPE: a guest is not an identity`).

**`Principal` is a sealed type constructor.** It is not an "opaque type scheme" any more; it is a known head with checked arguments:

```belay
Principal<R>              # read authority: identity proved
Principal<R, Write>       # write authority: identity + intent (CSRF) proved
Principal<R, Read>        # explicit synonym for Principal<R>
```

- `R` is a declared `role`, or a union of roles (`Principal<Student | Teacher>`); the union is a value that is one of the alternatives, not a set.
- `Principal` with no argument is `E_TYPE: Principal requires a role — e.g. Principal<Student>`.
- `Principal` may not appear in a `foreign` return type or a user `type` field (see §2.2).
- `Principal` is not `Ordered` and has no `==`; identity comparison is the audited `same_identity(a, b) -> Bool` (Q1).

**`DbScope` is a sealed, derived, request-scoped capability:**

```belay
DbScope<S>                # read view over scope S
DbScope<S, Write>         # write view over scope S
```

- `S` is a declared `scope`.
- There is no constructor; the only producer is `db.scoped(p)` (§2.6).
- It is not storable in a user record, returnable from a route, sendable on a channel, or passable across `spawn` (E_SCOPE; Q3).

**`Session` is a sealed, unforgeable value with a typestate:**

```belay
Session<Guest>            # pre-login
Session<R>                # authenticated, read authority
Session<R, Write>         # authenticated + CSRF-verified, write authority
```

- `Session` is produced by the audited core's login; the app never constructs one.
- It may appear in route params/returns and `Identity`/`SessionStore` capability methods only; not in user records or channels (E_SESSION).
- The raw token/cookie never reaches app code; the app sees `Principal`, not `Session`, in ordinary handlers.

**Base marker types.** `Read` and `Write` are sealed Base marker types, usable only as the second argument of `Principal`, `DbScope`, and `Session`; anywhere else they are `E_TYPE`. They have no values.

### 2.2 `Principal`: unforgeable, single-source, non-escaping

`Principal` is unforgeable by construction, not by convention:

1. **No literal or constructor syntax.** `Principal<Student>(...)` is `E_IDENTITY_FORGE`, with the hint "a Principal is minted by `identity.login` / `identity.bind`, never constructed".
2. **Only the `Identity` authority can produce one.** The Base interface is:

   ```belay
   interface Identity {
     fn login(session: Session<Guest>, id: Tainted<String>, secret: Tainted<String>)
       -> Result<Session<R>, AuthError>
     fn bind(evidence: Tainted<String>) -> Result<Principal<R>, AuthError>
     fn principal(session: Session<R>) -> Result<Principal<R>, AuthError>
     fn verify_csrf(session: Session<R>, token: Tainted<String>)
       -> Result<Session<R, Write>, AuthError>
   }
   ```

   `R` is resolved from the *expected type at the call site* (the route's return type or the parameter type), not chosen by the caller. The implementation is the audited core. The app can hold an `IdentityCapability` (the login route does), but it can only *ask*; it cannot mint without valid evidence. Possession of the capability is the authority to verify, which is exactly the login authority.
3. **Foreigns cannot return `Principal`.** A `foreign` declaration naming `Principal` in its return type is `E_IDENTITY_FORGE` ("identity does not cross the seam; return evidence and bind in the audited core"). This preserves the existing "capabilities never cross the seam" rule and keeps the mint inside the language.
4. **No implicit flow from `String`/`Tainted<String>`.** A `Tainted<String>` is not a `Principal`; there is no coercion. `E_TYPE` names the missing `identity.login`/`identity.bind`.
5. **No `==`, no `to_str`, no logging.** A `Principal` is not displayable and is not a legal `Print`/interpolation part. The audited `principal_id(p) -> Atom` is the only projection; the audit log uses it. This blocks the "log the whole principal/token" class and the role-oracle-via-`==` pattern.
6. **Storage boundary.** A `Principal` may be a route/fn parameter, a return of an `Identity` method, and a payload of the internal session state. It may **not** be a field of a user `type`/`enum`, a `List`/`Map` element in user data, a channel payload, or a `spawn` argument in M36. Cross-task or cross-request identity is explicit delegation, which is M37 (Q2). A stored `Principal` outliving its session is the lifetime-monotonicity hazard the vault already named (session 7).

The one thing `Principal` does **not** carry is the authorization *policy*. It answers WHO; the role argument answers the coarse WHAT; the scope answers the fine WHAT. That three-layer split is the vault's identity/authority/type model (session 8), simplified for M36.

### 2.3 `binds_identity`: which capabilities, and transitivity

`binds_identity` is a **modifier on an interface and on a capability declaration**:

```belay
interface DbRead read binds_identity {
  fn count() -> Int
  fn row(id: Int) -> Result<Row, LookupError>
  fn rows() -> List<Row>
}

interface DbWrite binds_identity extends DbRead {
  fn delete(id: Int) -> Bool
}

capability DbCapability: DbRead, DbWrite binds_identity
```

**Semantics (normative):**

- A capability/interface is **identity-bound** iff its declared authority closure contains at least one interface marked `binds_identity`.
- **Transitivity:** `extends` carries the mark; a `capability` whose interface set includes a marked interface is bound; a world that narrows a capability's interface set cannot remove the mark (monotonicity). The modifier on the capability is documentary when the closure already carries it; it is a checked declaration when the capability composes only unmarked interfaces (the capability opts in).
- **A derived scope inherits the binding.** `DbScope<S>` is identity-bound by construction; it is a *carrier*, not a *requirement* (see R4).
- **The mark is about authority, not about naming.** A capability named `SafeRead` that composes `DbWrite` is bound; a capability named `DbRead` that composes only `Print` is not. This is the M18a/M24 "declaration, not spelling" rule extended to identity.

**The Base set (decision):**

| Authority | Bound? | Why |
|---|---|---|
| `DbRead`, `DbWrite`, `DbCapability` | **yes** | rows are tenant data; IDOR lives here |
| `Audit` / `AuditCapability` | no in M36 (opt-in) | audit events want `by`, but system jobs may audit without a user; revisit after the `never_logs` model |
| `FsRead`, `FsWrite`, `FsCapability` | no in Base; a project may declare a tenant-fs capability `binds_identity` | the gym fs is scratch; real tenant fs is a project policy |
| `Print`, `Clock`, `Random` | no | no user data authority |
| `NetSend` | no | egress is a data-flow problem (`redacts`/`never_logs`), not identity by itself |
| `Identity` | **no** (must not be) | the login route needs it before a Principal exists; the core is the source of identity, not a consumer |
| `SessionStore` | no (core-only) | the store is the core's; app code sees `Principal` |

The decision is deliberately narrow: it closes the row/IDOR class immediately, keeps the gym running, and leaves the other capabilities to explicit project policy. Widening the Base set is a one-line change per interface, and the checker's transitivity does the rest.

**What about a bare interface parameter (`db: DbRead`)?** It is bound, because the interface is marked. There is no "structurally compatible but unbound" escape: a project cannot pass a `DbRead` value typed as something else; the authority is the declared interface closure.

### 2.4 `E_NO_IDENTITY`: the checker rule, precisely

Let `RawBound(T)` be true when `T` is a capability/interface type whose closure contains a `binds_identity` interface, and `T` is **not** `DbScope<...>` (a scope is a carrier, R4). Let `HasPrincipal(D)` be true when `D` has a top-level parameter whose type is `Principal<R>` or `Principal<R, Write>`, possibly inside a union. (A `List<Principal>` or a record field is not a handler principal; identity enters at the parameter.)

**R3 (E_NO_IDENTITY).** For every declaration `D` with a body (`fn`, `route`, `impl` method):

> If `D` has a parameter of type `RawBound(T)`, then `D` must have a `HasPrincipal(D)` parameter. Otherwise `E_NO_IDENTITY` at the declaration.

Consequences:

- `fn count_rows(db: DbRead) -> Int` is rejected, even though it "only counts". A cross-tenant count is a leak; the repair is `count_for(p)`.
- `fn helper(s: DbScope<Student>) -> Int` is legal without a Principal: the scope is the proof (R4).
- `fn helper(p: Principal<Student>, db: DbRead) -> Int` is legal; the body is then subject to R5 (no unscoped verbs).
- A `route` is a `fn` plus registration; the rule is identical. The route form does not get a special exemption.
- `main` is a `fn`; it is not exempt. The gym binds its `Principal` from `--as` (or the seeded default), so `fn main(p: Principal<Student>, db: DbRead)` is the honest entry; a production `main` binds `Principal<System>` (least authority, not admin) from the audited core, and `--as` never binds `System` outside `demo`. Existing `fn main(db: DbRead)` fixtures migrate by adding `p` (M36a cost, §4).
- A `foreign` declaration with a `RawBound` parameter is also `E_NO_IDENTITY` with the specific hint "foreigns do not receive identity; return evidence and bind in the audited core". Foreigns are seams, not handlers.

**R4 (scope carrier).** A `DbScope<S>` parameter is **self-identifying**: it does not require a separate `Principal` param, because the only way to obtain it is from a Principal, and the scope's type names the role. This is the ergonomic payoff: helpers take `s: DbScope<Student>`, not `(p, db)`. A declaration with a scope param and a *raw* bound cap but no Principal is still `E_NO_IDENTITY` (the raw cap is not usable without p; R5 would forbid every row verb anyway).

**R5 (no unscoped query).** For a declaration `D` with a raw bound capability `db` and a Principal `p`:

> A call to a row-addressable method on `db` that is not in the scoped allowlist is `E_SCOPE`.

Scoped allowlist: `scoped(p)`, `rows_for(p)`, `row_for(p, id)`, `count_for(p)`, `update_for(p, id, row)`, `delete_for(p, id)`. Forbidden on a raw receiver with identity: `row(id)`, `rows()`, `count()`, `delete(id)`, and any future row verb without a `_for`/`scoped` shape. The error names the replacement and the scope type inferred from `p`:

```text
E_SCOPE  route /student/:id/report
  `db.row(id)` is an unscoped query; `db: DbCapability` is identity-bound.
  hint: `let s = db.scoped(p)` then `s.row(id)` (scope: Student)
  hint: or `db.row_for(p, id)` if the row is not reused
```

**Why R3 + R5 are complete.** The only legal declarations that have `db` also have `p` (R3). In those declarations, the only legal row calls are scoped (R5). A declaration with `p` but no `db` cannot read rows. A declaration with neither cannot read rows. Therefore **`db.row(id)` is uncallable in checked app code** without removing the method from the interface — which keeps the Base surface compatible and the kernel/gym implementation intact. This is the "structural, not subtractive" move: the old verb still exists for the trusted runtime, but the checked app cannot reach it.

### 2.5 `no_route_without_identity`: the world blanket

R3 is per-declaration. The world blanket makes the *default* safe at the route table:

**R7 (world policy).** Every `world` is identity-required by default. A route with no `Principal` param must be marked `public` (read-only) or `public_write` (state-changing, with its write authority named):

```belay
route GET /health public
  () -> String
{ "ok" }

route GET /student/:id/report
  (p: Principal<Student>, db: DbCapability, id: Int) -> Report<Private>
{ ... }
```

- `public` is a contextual modifier after the path: `route METHOD PATH public (params) -> Type`. It means "this route intentionally requires no identity" and is **read-only anonymous**.
- **Anonymous writes are a recognized declaration, never an ambient default (Q7).** A route with no `Principal` that changes state must be declared `public_write`, not `public`:
  ```belay
  route POST /signup public_write
    (email: Tainted<String>, secret: Tainted<String>, identity: IdentityCapability)
    -> Result<Session<Student>, AuthError>
  { identity.create_user(email, secret) }
  ```
  `public_write` names its write authority explicitly — the `IdentityCapability` for signup/reset, or a project capability marked `binds_public_write` (a modifier analogous to `binds_identity`: the capability may be used by an anonymous state-changing route, and its use is audited) — and is enumerated in the route law (`no_route_without_identity: N routes, M public, K public_write, all accounted`). A `public_write` route takes only `Tainted` inputs, must declare `at_most`, and is audited; it may not take a `Session` or a raw identity-bound data capability. A state-changing route marked only `public` is `E_SESSION` ("anonymous writes must be declared `public_write` with their authority"). Login stays `public`: its only state change is the session mint inside the audited core, and it reads no app rows.
- A `public` route may **not** take a `Session` or any `RawBound` capability (`E_NO_IDENTITY` / `E_SESSION`); it is genuinely anonymous. `public` + `Principal` is `E_TYPE` ("a public route cannot require identity; remove one").
- The world entry `identity: required` is the explicit canonical spelling; it is the default, so it is documentary. `identity: none` is allowed only with `--allow-public-world` and an `accepted_risk` line; it is the loud escape for a static site, never the demo.
- A world with identity-required routes but no `IdentityCapability` is `E_WORLD` ("world `xps` has identity-required routes but provides no `IdentityCapability`; add the capability or mark the routes `public`").
- The blanket is checked by route enumeration, not SMT. The checker emits a **derived central law** in the summary: `no_route_without_identity: N routes, M public, K public_write, all accounted` — `PROVEN BY ENUMERATION`. This is the "compiler as exemplar" form: the law is not a user-authored claim that can be forgotten; it is the enumeration itself.

**Migration semantics.** Existing routes without `p` become `E_NO_IDENTITY` (not a warning) under the blanket. The repair is one of: add `p` (if the route serves per-user data), mark `public` (if it is health/login/static), or mark `public_write` with its authority (if it is signup/reset). This is the intended burn-down; rule 10 forbids a silent skip or an exit-0 default. The M36b fixture churn is listed in §4.

**What the blanket does not do.** It does not force a Principal on a `fn` that has no identity-bound capability (R3 already covers the dangerous ones). It does not make a public route safe by itself: a `public_write` route still needs rate limiting (`at_most`), input taint, and audit; CSRF is not relevant without an ambient session, but the route must not read one (E_SESSION).

### 2.6 `scoped_to` and `DbScope`: derivation, surface, and no widening

**The derivation.** `db.scoped(p)` is the only constructor:

```belay
let s  = db.scoped(p)                  # DbScope<Student> for p: Principal<Student>
let s2 = db.scoped(p)                  # DbScope<School>  for p: Principal<Teacher>
let s3 = db.scoped(p)                  # DbScope<Student> | DbScope<School> for a union principal
```

The scope is computed from the role, not from a request parameter. The scope map is the declared `scope ... for ...` table. If a role has no scope, `db.scoped(p)` is `E_SCOPE` ("role `Auditor` has no data scope; declare `scope ... for Auditor` or use a different role"). An admin is not special: `Principal<Admin>` has `scope Admin` and gets the named admin scope value; a role with no scope cannot reach rows at all.

**The surface.** A scope exposes only verbs whose key is the scope key; there is no owner/tenant parameter to tamper with:

| Receiver | Read surface | Write surface (`Write` scope only) |
|---|---|---|
| `DbScope<S>` | `rows() -> List<Row>`; `row(id: S) -> Result<Row, LookupError>`; `count() -> Int` | `update(id: S, row: Row) -> Result<Row, DbError>`; `delete(id: S) -> Result<Unit, DbError>` |

The raw capability's scoped verbs (for one-shot use without binding a scope) are `rows_for(p)`, `row_for(p, id)`, `count_for(p)`; the write halves are `update_for(p, id, row)`, `delete_for(p, id)`. Both surfaces are checked; the scope form is the ergonomic default because it is bound once and reused.

**What the scope can express — and what it cannot.**

- It can express **"the rows this principal may see"**: a student's own row, a teacher's school, an admin's all-rows (the `Admin` scope is still a named scope value, not an unscoped capability). The predicate is the provider's, declared in the audit surface, not invented in app code.
- It can express **"a row key within the scope"**: `s.row(id)` where `id` is the scope's key type. A student scope keyed by the student's own id cannot ask for another id without getting the miss value; a school scope keyed by student id can ask for any student *in that school*.
- It **cannot** express "any row", "another tenant", "all schools", or "the row with this owner id". There is no parameter for an owner/tenant; the owner comes from `p`, never from the request.
- It **cannot** widen: see R6.
- It **cannot** change the scope key or owner columns through an update. The provider pins them; an update that tries to change them returns `DbError.denied` (the type cannot express per-field immutability on a generic `Row` in M36; the provider is the guard, and the field-policy question is open).

**Miss semantics (anti-oracle).** An out-of-scope id returns the **same** value as a missing row (`LookupError.missing`), not `denied`. Returning `denied` would turn the scope into an existence oracle (CWE-639's information leak). The provider must not distinguish "exists but not yours" from "does not exist" on the read path. Writes may return `DbError.denied` only after the read path has already established scope; the write path is not an oracle for other tenants.

**R6 (no widening, by construction).** A `DbScope` cannot be widened by any of these routes:

1. **No constructor.** `DbScope<Student>(...)` is `E_IDENTITY_FORGE`.
2. **No subtyping.** `DbScope<S>` is not assignable to `DbRead`, `DbCapability`, or any raw authority; passing a scope where a raw capability is expected is `E_SCOPE_WIDEN` (a sub-code of `E_SCOPE`). There is no implicit conversion.
3. **No widening method.** No method returns a raw capability or a broader scope. `narrow` may only drop the `Write` bit (`DbScope<S, Write>` -> `DbScope<S>`), never change `S` upward.
4. **No derivation without a principal.** `scoped` requires a `Principal<R>` whose role maps to `S`; a student cannot obtain a `School` scope, and a teacher cannot obtain another school's scope because the school id comes from the teacher's claims, not the request.
5. **No escape.** A scope is request-scoped: not a record field, not a route return, not a channel payload, not a `spawn` argument, not capturable by a stored closure. `E_SCOPE` names the escape and the safe form (pass the row, not the scope).
6. **No ambient re-entry.** A function that receives a `DbScope` may pass it to a callee, but the callee's type is the same scope; it cannot launder it into a raw capability by taking `DbRead`.

**How `scoped_to` gets semantics.** `scoped_to(p, resource)` is no longer opaque. The checker tags a value produced by `s.row(id)` / `db.row_for(p, id)` with the provenance `Scoped(p, S)`. When a contract line `requires scoped_to(p, id)` is checked and the value bound to the resource flows from a scoped read with the same `p`, the claim is **discharged by construction** (recorded as proven-by-scope, not by SMT). If the value comes from an unscoped source (a foreign, a raw read that R5 already forbids, a record field that lost provenance), the claim remains an obligation and `belay proof` reports it UNKNOWN/VIOLATED honestly. The provenance is flow-sensitive within a body (`let` and field reads preserve it); across a call boundary it is the callee's `requires` that carries it (assume-guarantee). This is the key semantic upgrade: the verb now has an elaboration rule, and the "vocabulary without semantics" finding is closed for `scoped_to`.

**What `scoped_to` still cannot do.** It cannot prove the provider's SQL filter is correct. It proves the app used a scoped read and did not launder the value. The provider's predicate is audited; that boundary is stated in §2.10 and in the honest-limits list.

### 2.7 CSRF: the session capability, the write bit, and the token

CSRF is the gap between "the browser sent the cookie" and "the user intended this request." The design closes it at the type level without pretending the type proves intent:

**The typestate.**

```belay
Session<Guest>  --login(id, secret, identity)-->  Session<R>
Session<R>      --verify_csrf(token, session)-->  Session<R, Write>
```

- The login route runs on a `Session<Guest>` (the harness supplies the pre-session cookie). `identity.login` verifies the credential, rotates the session id, and returns `Session<R>`. The login route itself is `public` (no Principal); it may carry a login-CSRF double-submit token as core policy.
- A non-GET handler that declares a Principal must declare the **write bit**: `p: Principal<R, Write>`. The harness mints it only from `Session<R, Write>`, which is only produced by `verify_csrf`. A non-GET route with `Principal<R>` is `E_SESSION` ("a state-changing route needs a write principal; the session must be CSRF-verified").
- A GET handler declares `Principal<R>`. A GET with a write principal is `E_SESSION` (over-authority; GET must be safe, and `E_GET_SAFETY` already forbids write capabilities).
- A write capability (`DbWrite`, any write-authority method) requires a write principal or a write scope. `db.scoped(p)` on a `Principal<R>` returns `DbScope<S>` (read-only); `p: Principal<R, Write>` returns `DbScope<S, Write>`. Calling `s.update` on a read scope is `E_SCOPE`/`E_NO_CAP` ("the scope is read-only; the principal has no write authority"). This is the structural CSRF closure: a state-changing handler cannot obtain write authority without the core's verification.
- A `public`/`public_write` route may not take a `Session` (E_SESSION). Login is `public` (it mints a session inside the audited core and reads no app rows); signup and password reset are `public_write` routes with `Tainted` inputs and an `IdentityCapability.create_user`/reset-shaped audited call, not a session (Q7).

**The token story.** The synchronizer token is per-session, server-side, CSPRNG-generated, single-use or rotating, and compared in constant time by the audited core. It is submitted in a form field or a custom header (never a URL). `verify_csrf` takes `token: Tainted<String>` and returns `Result<Session<R, Write>, AuthError>`; the failure is `AuthError.csrf` (a value). `SameSite=Strict`/`Lax` and Origin/`Sec-Fetch-Site` checks are **defense in depth** in the core, not the primary mechanism (OWASP is explicit that SameSite is not sufficient alone) [9]. The app never sees the token; it sees the write principal.

**Why the write bit is the right shape.** CSRF is about *ambient* credentials. A bearer token in a header is not CSRF-vulnerable; a cookie is. The write bit says "the request proved identity **and** intent, by the proof appropriate to its credential mode." The audited core chooses the proof (synchronizer token for cookies; none for a bearer token); the type ensures app code cannot skip the write path. The type does not prove the token was random; it proves the app used the core's write transition. That is the honest boundary, and it is the same boundary as `Principal`.

**Alternative considered.** A mandatory `session: Session<Verified>` parameter on every non-GET route. It works and needs no second type argument, but it leaks the session into every handler signature and does not compose with bearer auth. The write bit keeps the handler surface `(p, db, ...)` and makes the authority explicit. Decided in Q4: keep the write bit.

### 2.8 Session expiry and `live(p)`

Time is not statically decidable, so expiry is a **runtime-guaranteed** obligation, not a proof — the same honesty the vault recorded in session 7. The design names the exact checks so "forgetting" is impossible:

- `Session` carries `issued_at`, `expires_at`, `last_seen`, `id`, and the bound role.
- **At mint** (`identity.principal(session)` / `identity.login`): absolute expiry (`now > expires_at`) and idle expiry (`now - last_seen > idle_limit`) are checked. Failure is `AuthError.expired` (a value), not a crash.
- **At every identity-bound capability call**: the runtime re-checks `live(p)` against the principal's `expires_at` and the world's clock. On failure, the call fails closed: a `Result`-returning method returns `Result.err(AuthError.expired)`; a `Unit` effect aborts the request at the harness boundary, which returns `AuthError.expired` to the route. The body never continues past an expired principal.
- **The obligation is recorded.** `belay check --obligations` lists every `live(p)` as a runtime-checked obligation (`kind: runtime`, `reason: time-dependent`), so it is not silently skipped (rule 10). If a future static bound exists (e.g. a session policy with a compile-time-known maximum and a fuel-bounded body), the obligation may be promoted to proven; until then it is honestly runtime.
- **Clock source.** The gym's logical clock (deterministic, seeded) for the demo; the world's `ClockCapability` for production. Expiry tests are deterministic in the gym: `--seed` and the clock observation count fix the outcome.
- **Knobs, not constants.** `idle_limit` (default 30 min) and `absolute_limit` (default 12 h) are named settings of the session policy, overridable per world/project; the numbers are policy, not language. Logout invalidates server-side; a password/role change rotates and invalidates.

### 2.9 The gym: deterministic users and the test-credential flow

The demo tier is the safe path's playground. It implements the same `Identity` interface with seeded data:

```belay
world demo {
  requires_identity
  capability DbCapability: DbRead, DbWrite
  capability IdentityCapability: Identity
}
```

**Seeded users (fixed; not seed-derived, so tests are stable):**

| id | email | secret (public test credential) | role | scope |
|---|---|---|---|---|
| `s1` | `student@demo.belay` | `demo-student` | `Student` | `Student(s1)` |
| `s2` | `other@demo.belay` | `demo-other` | `Student` | `Student(s2)` |
| `t1` | `teacher@demo.belay` | `demo-teacher` | `Teacher` | `School(sch1)` |
| `t2` | `teacher2@demo.belay` | `demo-teacher2` | `Teacher` | `School(sch2)` |
| `a1` | `admin@demo.belay` | `demo-admin` | `Admin` | `Admin(all)` |

The credentials are **not secrets** and are documented as test credentials; the gym's verifier is a constant-time compare over the table, not a password hash. The point is the *flow*, not the crypto.

**Seeded rows.** The existing ScratchDb rows gain `owner` and `school` fields (deterministic from the seed): rows 1–4 owned by `s1`, 5–8 by `s2` (school `sch1`), 9–12 by `s2` in `sch2`, plus a few unowned rows for the admin scope. The `--seed` changes names/values but not the user table; the same seed always yields the same ownership map. `belay run` prints the bound identity (`identity: s1 (Student, scope Student)`) so the demo is never ambiguous.

**The flow.**

```belay
route POST /login public
  (session: Session<Guest>, email: Tainted<String>, secret: Tainted<String>,
   identity: IdentityCapability)
  -> Result<Session<Student>, AuthError>
{
  identity.login(session, email, secret)
}

route GET /student/:id/report
  (p: Principal<Student>, db: DbCapability, id: Int) -> Report<Private>
{
  let s = db.scoped(p)
  let r = s.row(id)
  dispatch r on Result {
    when ok(row) { Report.render(row) }
    when err(e)  { Report.empty(e) }
  }
}
```

`--as student|teacher|admin` binds a principal directly for `belay run` (no login round-trip); it is a **test harness** feature, E_WORLD outside `demo`, loudly printed, and recorded in the audit log with `delegated_by: .test_harness`. This is the vault's test-as model: delegation carries provenance and dies with the harness. The gym also prints the fixed CSRF token for a session (`csrf: <hex>`) so a POST test can pass it; production tokens are never printed.

**What the gym proves.** The whole flow — login, principal binding, scope derivation, IDOR miss, teacher scope, CSRF reject, expiry — runs deterministically before any real credential exists. The IDOR fixtures: `s1` reading `s2`'s row returns `LookupError.missing`; `t1` reading `s2` in `sch1` succeeds; `t2` reading `s1` in `sch1` misses; `a1` reads all. These are the red-team CWE-639 pins.

### 2.10 The production tier: credential verification as an audited foreign (the fs pattern)

The `fs` pattern is the template: the gym's virtual fs and the real-fs tier share `FsRead`/`FsWrite`; the real tier is declared-root-confined, openat2-resolved, fail-closed, and audited. Identity does the same:

**Same interface, different world.** `Identity` is the interface; the gym's `SeededIdentity` and the production `AuthCore` are implementations. The app source is unchanged. The world declaration selects the implementation; the audit grants the production tier.

```belay
world apsis_web {
  requires_identity
  fs_root: "./data"
  capability DbCapability: DbRead, DbWrite
  capability IdentityCapability: IdentityCore
  capability SessionCapability: SessionStore
}
```

**The foreign returns evidence, not identity.**

```belay
foreign trusted go.auth_core
  bounds fs.ro(.auth_keys), net.to(.oidc_jwks)
  (op: Atom, payload: Tainted<String>) -> Result<AuthEvidence, AuthError>
  accepted_risk: argon2_tuning, clock_skew, jwks_cache_age, session_store_latency
```

`AuthEvidence` is a plain record (subject id, role claim, issued/expiry, provider, claims digest). The language-side `impl Identity for AuthCore` calls the foreign and mints the `Principal`/`Session` through the sealed constructor. The foreign **cannot** return a `Principal` (E_IDENTITY_FORGE), and capabilities never cross the seam, so the seam's existing invariants hold.

**The audit checklist (M36c deliverable, `docs/AUTH-AUDIT.md`).** The human audit covers the things the type system cannot:

- **Passwords:** Argon2id (m=19 MiB, t=2, p=1) or the 46 MiB/t=1 profile; unique 16-byte salt; 32-byte output; constant-time compare; dummy hash on unknown users (no enumeration/timing oracle); bcrypt legacy cost ≥10 and the 72-byte truncation warning; pepper optional; no password in logs/errors.
- **OIDC/OAuth:** authorization code + PKCE S256; exact redirect URI; one-time `state` and `nonce`; ID-token signature via JWKS with bounded cache/rotation; `iss`, `aud`, `exp`, `iat`, `nonce`, `azp` validation; no implicit/password grants; clock skew bounded.
- **Sessions:** CSPRNG ≥128 bits; rotation on login and privilege change; `HttpOnly`, `Secure`, `SameSite`; idle + absolute timeouts; logout/password-change invalidation; server-side store or short-lived JWT + revocation; no session id in URLs/logs.
- **CSRF:** per-session synchronizer token (stateful) or double-submit (stateless); constant-time compare; Origin/`Sec-Fetch-Site` defense in depth; no GET state changes.
- **Authorization data:** the email→role provisioning map is the authority; changes are audited; the map is not user-editable at runtime.

**The audit gate.** `.belay-audit` hash-pins the foreign declaration (the existing M22/M26 mechanism). The grant binds the exact declaration text (tier, name, params, return, bounds, accepted risks); a change to the auth foreign auto-demotes to sandboxed until re-audited. `--allow-unaudited-trusted` remains the loud escape; the run preamble names it. The audit file is human-owned and above the source root; an agent cannot grant itself trust.

**Honest limits of the production tier.** The foreign runs in-process only after audit; the sandboxed tier cannot do credential verification with clean results (untrusted results are `Tainted`, and a tainted Bool cannot drive a Principal mint). The C backend refuses identity-bound programs (E_BUILD, like `fs_root` worlds) because it has no auth core; the interpreter + foreign harness is the only execution tier. This is a fragment limit, stated, not a silent gap.

### 2.11 Error surfaces, and rule 10

**Compile-time codes (new, stable):**

| Code | Trigger | The next move the message names |
|---|---|---|
| `E_NO_IDENTITY` | A raw identity-bound capability param with no `Principal` param (R3); a `foreign` with a bound param; a route with no Principal and no `public`/`public_write` marker (R7) | Add `p: Principal<Role>`; or mark the route `public` / `public_write`; or declare the missing role/scope; for a foreign: return evidence |
| `E_IDENTITY_FORGE` | `Principal<...>(...)`; `DbScope<...>(...)`; a `foreign` naming `Principal`/`DbScope`/`Session` in its return; a non-Identity source assigned to `Principal` | Use `identity.login`/`identity.bind`/`db.scoped(p)`; identity does not cross the seam |
| `E_SCOPE` | An unscoped row verb on a raw bound cap with a Principal (R5); a scope widening/escape (R6); a role with no scope; a scope key mismatch | Use `scoped(p)` / `rows_for(p)` / `row_for(p,id)`; keep the scope local; declare `scope ... for Role` |
| `E_SESSION` | A non-GET route with `Principal<R>` (no write bit); a GET with `Principal<R, Write>`; a state-changing route marked only `public` (needs `public_write`); a `public`/`public_write` route with a `Session` or a bound cap; a `Session` in a user record/channel; a write on a read scope | Use `Principal<R, Write>` + `verify_csrf`; declare `public_write` with its authority; remove the session from the anonymous route; narrow the scope |
| `E_WORLD` | A world with identity-required routes but no `IdentityCapability`; `--as` outside `demo`; `identity: none` without the escape | Add the capability; use `public`/`public_write`; run in the demo world |
| `E_NO_CAP` (existing) | A caller lacks the authority | Pass the capability |
| `E_GET_SAFETY` (existing) | A GET with write authority | Use a non-GET method or a read capability |

**Runtime values (never crashes, per rule 10):**

```belay
enum AuthError { denied, expired, csrf, locked, missing, unavailable }
enum DbError   { denied, conflict, stale }        # reads use LookupError.missing
```

`identity.login` returns `AuthError.denied` for **both** an unknown user and a wrong password (the core does a dummy hash to equalize timing) [18]. `AuthError.expired` is returned at the harness boundary on a mid-request expiry; `AuthError.csrf` on a token mismatch; `AuthError.locked` after the rate-limit/lockout policy. Read misses use `LookupError.missing` (the existing Base enum) to avoid an existence oracle; write conflicts use `DbError.conflict`/`stale`.

**Rule 10 applied.** Every compile-time obligation is enforced or an error; nothing is skipped. Every runtime failure is a `Result` value; a law violation (a broken field claim, a dispatch fallthrough) still crashes, but an auth failure never does. The `live(p)` check is a recorded runtime obligation, not a skipped one. A world with an unconfigured identity provider is `E_WORLD`, not a silent anonymous fallback — this is the exact Apsis no-auth hole, made loud at declaration.

### 2.12 The vocabulary ledger: every auth word gets a semantics or a retirement

| Word | M36 semantics | Status |
|---|---|---|
| `Principal<R>` | Sealed type; role arg; read/write marker; sole source `Identity` | **implemented by the type system (M36a)** |
| `binds_identity` | Modifier on interface/capability; transitive; Base `DbRead`/`DbWrite` | **checker rule R3 (M36a)** |
| `no_route_without_identity` | World blanket + `public` (read-only) / `public_write` (named anonymous write); proved by enumeration | **LANDED: checker rule R7 + derived route law (M36b)** |
| `scoped_to(p, resource)` | Provenance elaboration: a scoped read discharges it; otherwise an obligation | **LANDED (partial): discharge recorded; provider predicate still audited (M36b)** |
| `live(p)` | Runtime obligation at mint and every identity-bound call; `AuthError.expired` | **LANDED: runtime obligation + session expiry at the identity boundary (M36b)** |
| `requires_role(p, .r)` | Subsumed by `Principal<r>`; a citation that elaborates to the parameter type, or retired | **DEPRECATED in M36b** |
| `expires` | Session policy (idle/absolute), runtime-checked | **FOLDED into `live`/`Session` (M36b)** |
| `delegates(by, as, scope)` | Out of scope: explicit delegation, provenance chain, lifetime monotonicity | **M37 (keep opaque; do not pretend)** |
| `never_logs` | Out of scope: a sink model for Print/NetSend/logging | **M37+ (keep opaque)** |

This table is the direct answer to the session-82 "vocabulary without semantics" finding: four words get real semantics now, two are folded, two are explicitly deferred rather than silently trusted. The two decided surfaces that are not "words" in the old draft are recorded here for completeness: `Admin` is an ordinary named scope value (no ledger entry — it is a scope, not a verb), and `public_write` is a route modifier whose enforcement lands with R7 in M36b (Q6/Q7).

---

## 3. The agent-first story

### 3.1 What the vibe-coder writes

The minimal per-user route gains **one parameter**:

```belay
route GET /student/:id/report
  (p: Principal<Student>, db: DbCapability, id: Int) -> Report<Private>
{
  let s = db.scoped(p)
  let r = s.row(id)
  dispatch r on Result {
    when ok(row) { Report.render(row) }
    when err(e)  { Report.empty(e) }
  }
}
```

There is no auth middleware, no `if user.is_authenticated`, no `WHERE owner = ?`, and no token parsing. The signature says who; the scope says what; the compiler checks both. A state-changing route adds the write bit:

```belay
route POST /student/:id/note
  (p: Principal<Student, Write>, db: DbCapability, id: Int, note: Tainted<String>)
  -> Result<Note, AuthError>
{
  let s = db.scoped(p)
  s.update(id, Note.from(note))
}
```

The login template (generated once, not written per app) is the only place credentials appear:

```belay
route POST /login public
  (session: Session<Guest>, email: Tainted<String>, secret: Tainted<String>,
   identity: IdentityCapability)
  -> Result<Session<Student>, AuthError>
{ identity.login(session, email, secret) }
```

**The vibe-coder's contract, in one paragraph:** *If you touch rows, name the user in the signature. If you change data, add `Write` and let the login template handle the token. If the page is public, say `public`. You never write an auth check, a password hash, a cookie, or a `WHERE` clause; the compiler and the audited core do. The demo users let you click through the app before any real credential exists, and the same source runs in production when the world and the audit are ready.*

### 3.2 What the compiler catches

**Catch 1 — the forgotten Principal (the Apsis hole).**

```belay
route GET /student/:id/report
  (db: DbCapability, id: Int) -> Report<Private>
```

```text
E_NO_IDENTITY  route /student/:id/report
  `db: DbCapability` is identity-bound (`DbRead`), but the route declares no Principal.
  hint: add `p: Principal<Student>` (roles: Student, Teacher)
  hint: or mark the route `public` if it serves no per-user data
  hint: `binds_identity` is declared on `DbRead`; a GET route may take read authority only
```

**Catch 2 — the unscoped query.**

```belay
let row = db.row(id)
```

```text
E_SCOPE  route /student/:id/report
  `db.row(id)` is an unscoped query; `db: DbCapability` is identity-bound.
  hint: `let s = db.scoped(p)` then `s.row(id)`   (scope: Student)
  hint: or `db.row_for(p, id)` for a one-shot read
  hint: the request's `id` is only a key within the scope, never an owner id
```

**Catch 3 — the forged identity.**

```belay
let p = Principal<Student>(id: 7)
```

```text
E_IDENTITY_FORGE  line 12
  a `Principal` cannot be constructed; it is minted only by `identity.login` / `identity.bind`.
  hint: the login route calls `identity.login(session, email, secret)`
  hint: a handler receives `p: Principal<Student>` from the harness; it never mints one
```

**Catch 4 — the missing CSRF check.**

```belay
route POST /student/:id/note
  (p: Principal<Student>, db: DbCapability, id: Int, note: Tainted<String>) -> Result<Note, AuthError>
```

```text
E_SESSION  route /student/:id/note
  a state-changing route declares a read principal `Principal<Student>`.
  hint: use `p: Principal<Student, Write>`; the harness mints it only from a CSRF-verified session
  hint: the login template already calls `identity.verify_csrf(session, token)` for unsafe methods
```

Each error names the exact next move; the agent does not need to know OWASP, only how to add the parameter or the scope. The loop is four errors deep at most: `E_NO_IDENTITY` -> add `p`; `E_SCOPE` -> use `scoped`; `E_SESSION` -> add `Write`; `E_NO_CAP` -> pass the capability. Green means the structural properties hold.

### 3.3 What the compiler does *not* catch (the honest list)

- **The audited core's crypto.** A correct type around a buggy Argon2 call is still a bug. The audit is the guard; the type makes the core small and mandatory.
- **The provider's filter.** A `DbScope` whose provider forgets the `WHERE` clause is a correct type around a broken query. The audit + the IDOR fixtures are the guard.
- **The policy.** "A teacher may see any student in their school" is a policy decision; the type enforces the *shape*, the audit/review enforces the *choice*.
- **The database.** Tenant isolation at the DB (row-level security, separate schemas) is defense in depth; the language is the app-layer guarantee.
- **Rate limiting / lockout.** `at_most` is a claim; the core enforces it. M36 does not add a new limiter.
- **Account recovery, MFA, passkeys.** Core features, not language features; the `Identity` interface leaves room.

### 3.4 Migrating the existing corpus

The rule is a real breaking change; the fixtures are the migration list (M36a/b). Known sites at `bb27ff8`:

- `testdata/project/get/safe.belay` (`route GET /reports (db: DbRead)`) -> add `p: Principal<...>` or the route is `E_NO_IDENTITY`. Since it reads rows, add `p` + a role/scope declaration.
- `testdata/project/get/unsafe.belay` (`DbCapability` on GET) -> `E_NO_IDENTITY` + existing `E_GET_SAFETY`; the fixture should pin both.
- `testdata/interfaces/get_safe.belay`, `get_unsafe_readname.belay` -> same.
- `testdata/worlds/dbread_entry.belay` (`fn main(db: DbRead)`) -> `fn main(p: Principal<Student>, db: DbRead)`; the gym binds `p`.
- `testdata/run_demo.belay` (`main(student_db: DbCapability<School("apsis")>, ...)`) -> add `p: Principal<Teacher>`; the demo uses the teacher seed.
- `testdata/collision.belay` (`Principal<Student>`) -> add `role Student` and `scope Student(id: Int) for Student`; the collision check is unaffected.
- `testdata/redteam/kimi_missing_db_row.belay` (`main(db: DbRead)`) -> add `p`; the missing-row value is unchanged.
- Any `db.row`/`db.rows` call in a declaration that gains a `p` -> `scoped`/`row_for` (R5). The compiler's `E_SCOPE` is the migration tool.

The `belay migrate` tool can grow a mechanical rewrite for the two easy cases (add `p`? no — the role is a semantic choice; `db.row(id)` -> `db.scoped(p).row(id)` only when the function already has `p`). The rest is manual by design: the role IS the review.

---

## 4. The milestone plan

Estimates are in **implementation batches** (the repo's commit rhythm) and **agent-days** (focused work), with the human audit called out separately. The ranges are honest, not promises.

### M36a — the type, the rule, and the deterministic users

**Status: LANDED** (batches 1–3, repo commits `23939f8`, `429af59`, and the
batch-3 commit). The type, R3, the diagnostics, the gym's fixed users, and the
`--as` harness tier are implemented and green. Two deviations are recorded
honestly: (1) R3 applies to `main`, so the minimal Principal binder landed in
batch 2 rather than waiting for the gym users; (2) the design's `Identity`
interface omitted `logout`, so `logout(session) -> Result<Unit, AuthError>` was
added deliberately — it is idempotent and always returns `Result.ok(Unit)`,
because logging out an already-gone session is a cleanup retry, not a failure.
The C backend refuses a `Principal` entry parameter with `E_BUILD` (identity is
interpreter-only until M36c), which removes identity-bound db fixtures from the
differential matrix as a visible coverage loss. CSRF, the session write bit,
`DbScope`/R5/R6, the world blanket, and `live(p)` remain M36b.

**Scope:** `role` declarations; `scope ... for ...`; `Principal<R>` (read only in M36a; the `Write` arg lands in M36b with CSRF); sealed-type resolution (`Principal` is a known head, bare `Principal` is `E_TYPE`); `binds_identity` modifier on interfaces/capabilities; Base `DbRead`/`DbWrite` marked; `E_NO_IDENTITY`; `E_IDENTITY_FORGE`; the `Identity` interface + `login`/`bind`; the gym's seeded users, login, `--as`, and principal binding for `main`; a dedicated `System` role for the production `main` entry (least authority, not admin); `E_WORLD` for a world without identity; fixture migration; docs. The launch brief is Appendix A.

**Deliverables:**
1. Parser/AST/fmt: `role`, `scope ... for`, the `binds_identity` contextual modifier, `Principal` args, `public` (parser only; policy in M36b).
2. Checker: the sealed `Principal` table; role resolution; the `RawBound` closure; R3; `E_IDENTITY_FORGE` for constructor/foreign-return; the `Identity` base interface and its methods.
3. Gym: the user table, `SeededIdentity`, `identity.login`/`bind`, `--as`, the `main` principal binding, the loud identity banner, the audit `delegated_by: .test_harness` event.
4. Fixtures + tests: the Apsis no-auth negative; the login/handler positive; the role-mismatch `AuthError.denied`; the `--as` positive; the migrated existing fixtures; rule-10 "no silent skip" tests (a malformed route can't evade R3).
5. Docs: `GRAMMAR.md` (M36a surface), `README.md` (the identity tier), the vault block.

**Exit criteria:** `belay check` on `testdata/identity/no_auth.belay` is `E_NO_IDENTITY`; `testdata/identity/login_gym.belay` checks green and `belay run --as student` prints the bound principal and executes a handler; all migrated fixtures green; `go test ./...`; no C-backend regression (auth programs are refused honestly, not silently miscompiled).

**Estimate:** 4 batches, **3–4 agent-days**. **Risk:** parser/checker surface (medium); fixture churn (medium, mechanical); the sealed type touches `check/typename.go` and the Base tables (low).

### M36b — scoped authority, the world blanket, and CSRF

**Status: LANDED** (commits `ac5c311` and `773a44d`, 2026-11-27). The scoped
surface, R5/R6, the world blanket R7, the session write bit/`verify_csrf`, the
`live(p)` obligations, and the route law are implemented and green; the gym
IDOR matrix is deterministic. Four deviations are recorded honestly:
(1) the `_for`/`scoped` verbs are **structural** in the checker and runtime, not
declared on the Base `DbRead`/`DbWrite` interfaces, because the interface
grammar has no type parameters and a user `impl` would otherwise be forced to
implement impossible generic methods; (2) mid-request expiry cannot be an
`AuthError.expired` value on a `Result<Row, LookupError>`, so expiry is checked
at the identity boundary and scoped reads fail closed as
`LookupError.missing`; (3) `scoped_to` provenance is partial — it records the
scope-derived discharge and suppresses the matching obligation, but it does not
prove the provider's predicate; (4) `at_most` is a known citation and a
`public_write` requirement but remains an opaque policy claim with no SMT
encoding. The login template remains `public` (the design's documented
exception), recognized structurally by the checker.

**Scope:** `DbScope<S>` (read/write); `scoped`, `rows_for`, `row_for`, `count_for`, `update_for`, `delete_for`; R5 (`E_SCOPE`); R6 (no widening/escape); the `scope` map and role→scope resolution; the `no_route_without_identity` world blanket + `public`/`public_write`; `Session<Guest|R|R,Write>`; `verify_csrf`; `Principal<R, Write>`; `E_SESSION`; `live(p)` obligations; the gym's scoped rows (owner/school), IDOR fixtures, CSRF test; the full Apsis example; the vocabulary ledger (`requires_role` deprecation); docs.

**Deliverables:**
1. Checker: scope intrinsics and their typing; the raw-vs-scope receiver distinction; R5/R6; the world blanket and `public`; the session typestate and the write bit; `E_SESSION`; the `scoped_to` provenance elaboration; the derived central law in the summary.
2. Runtime: the scope derivation in the gym; the scoped row provider (owner/school filters, anti-oracle miss); the CSRF token (deterministic in the gym); expiry via the logical clock; the `live(p)` obligation entries.
3. Fixtures: the IDOR matrix (s1/s2/t1/t2/a1), the teacher/student scope, the CSRF reject, the expiry, the `.row` -> `.scoped` migration, the existing `get/safe` family, the `collision` role/scope.
4. Docs: the full route example, the error gallery, the attack-taxonomy update (306/352/639 -> PREVENTED+PINNED), the vault block.

**Exit criteria:** the Apsis full-stack example checks green; `no_auth`/`unscoped`/`csrf` negatives are the expected codes; the gym IDOR matrix returns the correct values; `--obligations` shows the `live` runtime items; corpus 68/68 plus the new pins; `go test ./...`.

**Estimate:** 6 batches, **5–7 agent-days**. **Risk:** scope typing and the union common-method rule (high); the world blanket migration (medium, many fixtures); the CSRF typestate in the checker (medium); the provenance elaboration (medium).

### M36c — the production auth foreign (the fs pattern)

**Status: LANDED (2026-11-27).** The audited `go.auth_core` foreign, the
`authcore` package, the interpreter `AuthCore` backend, the hash-pin/demotion
gate, the C-backend refusal, the red-team fixtures, and `docs/AUTH-AUDIT.md`
are in the repository. The production implementation is the audited foreign +
interpreter mint (not a Belay `impl Identity` body, which the sealed types make
inexpressible); that deviation is recorded in GRAMMAR M36c and the audit guide.


**Scope:** the `IdentityCore` interface and the trusted `go.auth_core` foreign; `AuthEvidence`; the `impl Identity for AuthCore` mint; Argon2id/bcrypt verification; OIDC/JWT validation (iss/aud/exp/nonce/azp, JWKS cache); the session store; the `.belay-audit` hash pin; the audit checklist `docs/AUTH-AUDIT.md`; the production world fixture; the hash-pin demotion test; the C-backend refusal; the red-team auth fixtures; docs.

**Deliverables:**
1. The foreign protocol and the Belay-side `impl`; the evidence record; the `Identity`/`SessionStore` implementation; the `AuthCore` world.
2. Crypto: Argon2id (adopted library, not hand-written), bcrypt legacy, constant-time compare, dummy hash; OIDC verification with a test JWKS; the session token/CSRF (CSPRNG), rotation, expiry.
3. The audit gate: the `.belay-audit` line, the declaration hash, the demotion test, the `--allow-unaudited-trusted` story, the preamble.
4. Fixtures: a production-world check with a fake foreign (no real secrets), a real Argon2/OIDC test harness (test vectors), the hash-mismatch demotion, the C-backend `E_BUILD`, the red-team algorithm-confusion/expiry/replay negatives.
5. Docs: `docs/AUTH-AUDIT.md`, the README production tier, the vault block.

**Exit criteria:** the production world checks green with the audited foreign; a changed declaration demotes; the test vectors pass; the red-team fixtures pin; `go test ./...`; the audit checklist is complete enough for a human sign-off.

**Estimate:** 5 batches, **4–6 agent-days + one human audit session**. **Risk:** crypto correctness (high — mitigate by adopting, not writing); the foreign protocol and the evidence/type boundary (medium); the audit doc's completeness (medium); OIDC test setup (medium).

### Cross-cutting

- **Sequencing:** M36a -> M36b -> M36c. M36b's scope-map design can be sketched during M36a; M36c needs the landed M22/M26/M32 audit/confinement machinery.
- **Total:** **12–17 agent-days**, roughly 3 calendar weeks at the current cadence, plus the M36c human audit.
- **Test strategy:** every rule gets a positive, a negative, and a "silent skip" negative (a malformed declaration cannot evade the rule); deterministic gym runs twice; the red-team corpus pins content-anchored expectations, cut after the last repo change.
- **What is NOT in M36:** delegation/grant ledger (`delegates`, M37); `never_logs` sink model; real HTTP server; C-backend auth; a policy DSL beyond role→scope; WebAuthn/passkeys/MFA; account recovery; rate limiting beyond the existing `at_most`; multi-tenant DB enforcement (defense in depth, not the language).
- **Success metric:** CWE-306/352/639 flip from OPEN to PREVENTED+PINNED in `.redteam/attack-taxonomy.md`, with fixtures; the Apsis no-auth hole is a compile error; the gym IDOR matrix is deterministic; the production tier is one world declaration and one audit line away.

---

## 5. Decisions (all 14 resolved)

**All 14 questions are decided as of 2026-11-27; this section is closed and the design is decision-complete.** Questions 1–5 and 8–14 accept their recommended options, with two lead refinements applied: Q8's production `main` binds a dedicated `System` role (least authority, not admin, with the Q6 `Unscoped` ban intact), and Q6's rejected `Unscoped` reference is replaced by the named admin scope. Two were resolved differently: **Q6 is a lead override recorded as a spec-level decision — there are no unscoped elevation surfaces, ever; scoping is total.** The admin use case is served by a distinguished named scope value (`scope Admin`), never by a scope-type exemption. **Q7 selects `public_write`** over an implicit public-write default: anonymous writes are a named, visible declaration with their own authority and audit. The remaining work is implementation; the M36a launch brief is Appendix A.

1. **Can a `Principal` be compared (`==`/equatable)?**
   **DECIDED:** No `==`, no `<`, no ordering, no display/log; provide the audited `same_identity(a, b) -> Bool` and `principal_id(p) -> Atom` only. *Rationale:* `==` on authority snapshots invites role oracles and accidental logging; comparison stays a narrow audited operation.

2. **Can a `Principal`/`DbScope`/`Session` be stored in a record, sent on a channel, or passed to `spawn`?**
   **DECIDED:** `Principal` only in the internal session state and as a route/fn param, not user records/channels/spawn in M36; `DbScope` never (request-scoped, non-escaping); `Session` only route params/returns and core methods. Cross-request/cross-task identity is explicit delegation (M37) with a provenance payload. *Rationale:* lifetime monotonicity — a stored principal outlives its session, and a sent scope is a confused deputy.

3. **Session expiry semantics: idle vs absolute, values, clock, and what happens mid-body?**
   **DECIDED:** idle 30 min / absolute 12 h as knobs; the world's clock; checked at mint and every identity-bound call; failure is `AuthError.expired` as a value at the harness boundary (a `Result`-returning call gets `err`, a `Unit` effect aborts the request); the body fails closed and its prior effects are audited. `live(p)` is a runtime obligation, not a proof. *Rationale:* time is not statically decidable; naming every check makes "forgetting" impossible.

4. **The write bit vs a mandatory session parameter.**
   **DECIDED:** `Principal<R, Write>` + `Session<R, Write>` (the write bit), not a mandatory `session: Session<Verified>` param. *Rationale:* one extra token keeps the handler surface `(p, db, ...)`, composes with bearer auth, and the compiler supplies the error.

5. **Which Base capabilities are `binds_identity`?**
   **DECIDED:** `DbRead`/`DbWrite` yes; `Audit` no in M36 (opt-in; revisit with `never_logs`); `Fs*` no in Base (a tenant-fs capability opts in per project); `Print`/`Clock`/`Random`/`NetSend` no. *Rationale:* closes the row/IDOR class immediately; widening the set stays a one-line change per interface.

6. **The admin/migration escape.**
   **DECIDED DIFFERENTLY (lead override, 2026-11-27): no unscoped elevation surface, ever.** The rejected `Unscoped<DbRead>` proposal is **not** adopted. An admin is just a scope with admin rights: `role Admin` has the named scope `scope Admin(id: Int) for Admin`, and `db.scoped(p)` yields a distinguished `Scope::Admin`-style scope **value** whose provider predicate is "all rows". It is explicit in every signature it is passed to and is audited like every other scope. *Rationale:* a type-level escape hatch is an unscoped surface by another name; rule 11 requires the elevation to be visible, so the admin path is a named scope value, and scoping is total.

7. **Public routes that write (signup, password reset).**
   **DECIDED: `public_write`** (over the implicit-blanket alternative). A route with no `Principal` that changes state must be declared `public_write`; it names its write authority (the `IdentityCapability` for signup/reset, or a project capability marked `binds_public_write`), takes only `Tainted` inputs, declares `at_most`, and is audited; it may not take a `Session` or a raw identity-bound data capability. `public` remains read-only anonymous; a state-changing route marked only `public` is `E_SESSION`. *Rationale:* write access is a capability that must be named and enumerated, not an ambient default inferred from a missing modifier.

8. **Does the blanket apply to `main` and to non-route `fn`s?**
   **DECIDED:** yes to both, with no exemption. The gym's `main` binds from `--as` (or the seeded default); a production `main` binds the dedicated `System` role — least authority, not an admin principal, and never via `--as` — with only the narrow scope the project declares (Q6 still forbids any `Unscoped`). *Rationale:* the blanket is real only if there is no textual exemption, and a system entry must not become the admin escape; the §3.4 fixture churn is accepted.

9. **Union principals / multi-role.**
   **DECIDED:** union params (`Principal<Student> | Principal<Teacher>`) are allowed; `db.scoped(p)` returns a union of scopes; a common-method rule permits a uniform call when every alternative declares the same signature; the runtime dispatches on the principal's role tag; one scope per role in M36, multi-role principals are M37 grant-ledger work. *Rationale:* covers role alternation without opening the grant ledger early.

10. **The `binds_identity` name collision (modifier vs constructor).**
    **DECIDED:** `binds_identity` is the **modifier** (the security property); the constructor is `identity.login`/`identity.bind`; the old `binds_identity(evidence)` constructor is retired/aliased. *Rationale:* one name for the property and one for the mint avoids two names for one concept.

11. **`requires_role` and the rest of the auth vocabulary.**
    **DECIDED:** `requires_role` is subsumed by `Principal<Role>` (a citation that elaborates to the parameter type, or a deprecation with a migration); `expires` folds into `live`/session policy; `delegates` and `never_logs` stay opaque and are explicitly deferred to M37. *Rationale:* the ledger must not retain vocabulary the checker never interprets.

12. **Error-code granularity and runtime enums.**
    **DECIDED:** four new stable compile-time codes (`E_NO_IDENTITY`, `E_IDENTITY_FORGE`, `E_SCOPE`, `E_SESSION`) plus the existing `E_WORLD`/`E_GET_SAFETY`/`E_NO_CAP`; runtime `AuthError`/`DbError` enums with `Result` values. M36a ships only `E_NO_IDENTITY` + `E_IDENTITY_FORGE` and reuses `E_WORLD`/`E_TYPE`; `E_SCOPE`/`E_SESSION` land with their M36b emitters (Appendix A). *Rationale:* precise per-code teaching composes with the M33 stable-diagnostic-ID contract.

13. **Should the session token be a capability (`SessionCapability`) or a value (`Session<R>`)?**
    **DECIDED:** `Session<R>` is the unforgeable value; the server-side store is a `SessionCapability` owned by the core; the app never handles the raw cookie/token. *Rationale:* keeps the app surface small and the store auditable.

14. **Does the production tier need a real HTTP server in M36, or is the checker + gym + foreign harness enough?**
    **DECIDED:** the checker + gym + foreign harness is enough for the guarantee; the HTTP server is a separate milestone. *Rationale:* the guarantee is compile-time and exercised by the gym, so `belay serve` can land later without changing the rule.

---

## Appendix A — M36a launch brief (implementation plan, not implementation)

**Status:** launch-ready brief, written 2026-11-27. It implements only M36a from §4; M36b (scopes, world blanket, CSRF, expiry) and M36c (production auth foreign) are out of scope. **Repo:** `bb27ff8`. **Decisions inherited:** all of §5 (Q1–Q14), including Q6 (no unscoped elevation; admin is a named scope) and Q7 (`public_write`), plus the lead's two Appendix-A framings: **(a)** M36a's diagnostics are `E_NO_IDENTITY` and `E_IDENTITY_FORGE` (new), with `E_WORLD`/`E_TYPE` reused for world/typing issues; `E_SCOPE`/`E_SESSION` are M36b-reserved. **(b)** production `main` binds a dedicated `System` role (least authority, not an admin principal); the gym's `--as` test-harness binding stays gym-only.

### A.1 Objective and non-goals

**Objective:** make "a route/handler that uses identity-bound row authority without an identity" a checked error, and make a `Principal` unforgeable. Concretely, M36a lands:

- `role` and `scope ... for` declarations that parse, format, and check.
- `Principal<R>` as a sealed head with checked arguments; only `Identity.login`/`Identity.bind` mint one.
- `binds_identity` as a checked modifier with a transitive authority closure; Base `DbRead`/`DbWrite` are marked.
- R3 (`E_NO_IDENTITY`): any body-bearing declaration with a raw bound capability/interface param and no top-level `Principal` param is rejected.
- `E_IDENTITY_FORGE`: construction, a `foreign` return naming `Principal`, and non-Identity assignment are rejected.
- The gym's deterministic seeded identity table, `SeededIdentity`, `login`/`bind`, `--as`, `main` binding, the loud identity banner, and the `.test_harness` audit event.

**Non-goals (M36b/M36c):** `DbScope`, `scoped`, `rows_for`, R5/R6, `public`/`public_write` *policy* enforcement, `Session<R, Write>`, `verify_csrf`, `live(p)`/expiry, the production auth foreign, and `belay serve`. M36a may **parse** `public`/`public_write` and the second `Principal` argument, but it must not enforce them and must not accept them as if enforced (A.4).

**The honest M36a boundary:** R3 guarantees every handler that *reaches* row authority also has a `Principal` in its signature. It does **not** yet prevent `db.row(id)` inside that handler — R5/`DbScope` is M36b. The IDOR closure is therefore **not complete at M36a**; the fixture set must say so and must not pin `db.row` as an error yet.

### A.2 Surface map (where it lands)

| Area | Files (expected) | Change |
|---|---|---|
| Syntax/AST | `syntax/` (lexer, parser, AST) | `role`, `scope ... for`, `binds_identity` contextual modifier, sealed-head arguments, `public`/`public_write` contextual keywords (parse-only) |
| Format | `fmt/` | round-trip for the new declarations/modifier |
| Base tables | `check/decltypes.go`, `check/typename.go` | `Principal` sealed head, `role`/`scope` namespaces, `Guest` base marker |
| Authority closure | `check/interfaces.go` | `binds_identity` on interfaces/capabilities; transitive closure; world narrowing preserves the mark |
| World check | `check/worlds.go` | `E_WORLD` when an identity-required program's world lacks `IdentityCapability` |
| New rule | `check/identity.go` (new), wired in `check/check.go`/`check/project.go` | `RawBound`, `HasPrincipal`, R3, foreign/main/impl coverage |
| Diagnostics | `errors/errors.go` | `ENoIdentity`, `EIdentityForge` codes + builders; reuse `EWorld`/`EType` |
| Gym | `interp/gym.go`, `interp/identity.go` (new), `interp/program.go` | seeded users, `SeededIdentity`, `login`/`bind`, banner, audit event |
| CLI | `cmd/belay` | `--as student\|teacher\|admin` (demo only) |
| Docs | `docs/GRAMMAR.md`, `README.md` | M36a surface, the read-only boundary, reserved codes |
| Fixtures | `testdata/identity/` (new), migrated `testdata/project/get/*`, `testdata/worlds/*`, `testdata/run_demo.belay`, `testdata/collision.belay`, `testdata/redteam/kimi_missing_db_row.belay` | positives, negatives, silent-skip matrix, migration |

### A.3 Type and declaration spec

**A.3.1 `role`.** A role is a nominal, value-less type: user roles such as `role Student`, `role Teacher`, `role Admin`, plus the Base roles `Guest` (pre-login, not a `Principal`) and `System` (production entry, least authority). No fields, no constructors, no `==`. Duplicate user roles are `E_COLLISION`; Base roles cannot be redeclared (`E_COLLISION`); a role and a scope may share a name. `Guest` may not be a `Principal` argument (`E_TYPE`).

**A.3.2 `scope ... for`.** `scope Name(key: T) for Role, Role` declares the role→data-view mapping and the key type. M36a only parses, formats, and checks the declaration (name collision, key type known, each listed role declared); it does **not** derive a `DbScope` (M36b). `scope Admin(id: Int) for Admin` is an ordinary scope with an all-rows provider predicate, not a type exemption (Q6). A role with no scope is legal until it calls `db.scoped` in M36b; R3's hint names the missing scope.

**A.3.3 `Principal`.** `Principal<R>` is the only accepted read form. `Principal` bare, `Principal<Guest>`, and `Principal<R, Write>` are `E_TYPE` in M36a (`Write` is reserved for M36b; `Read` is accepted as an explicit synonym). `Principal` is reserved against user `type`/`role`/`scope` redeclaration (`E_COLLISION`). A `Principal` may not be a user record field, a `List`/`Map` element used as a handler proof, a channel payload, or a `spawn` argument (storage boundary; report with `E_TYPE`/`E_IDENTITY_FORGE` as the design's clause map dictates). No `==`, no `Print`/interpolation, no display.

**A.3.4 `Identity` interface.** Base:

```belay
interface Identity {
  fn login(session: Session<Guest>, id: Tainted<String>, secret: Tainted<String>)
    -> Result<Session<R>, AuthError>
  fn bind(evidence: Tainted<String>) -> Result<Principal<R>, AuthError>
}
```

M36a introduces `Session<Guest>` and `Session<R>` only as sealed opaque heads sufficient for `login`; the `Write` state, `verify_csrf`, rotation, and expiry are M36b. `Identity` is **not** `binds_identity` (the login route needs it before a Principal exists).

### A.4 `binds_identity`, closure, and R3 (normative algorithm)

1. **Closure.** `closure(C)` for a capability/interface `C` is the least fixed point of `C`'s declared interface set plus every interface's `extends` ancestors.
2. **Mark.** `marked(I)` is true when interface `I` declares `binds_identity`; `Bound(C)` is true when `closure(C)` contains a marked interface. `extends` propagates the mark. A capability whose closure is unmarked may opt in with its own `binds_identity`; a world narrowing a capability's interface set cannot remove the mark.
3. **`RawBound(T)`.** True when `T` is a capability/interface with `Bound(T)`, excluding `DbScope` (M36b).
4. **`HasPrincipal(D)`.** True when `D` has a **top-level parameter** of type `Principal<R>` (or a union containing one). A record field, a `List<Principal<...>>`, or a closure capture is not a handler principal.
5. **R3.** For every `fn`, `route`, and `impl` method with a body: if any parameter is `RawBound(T)`, then `HasPrincipal(D)` must hold; otherwise `E_NO_IDENTITY` at the declaration. A `foreign` with a `RawBound` parameter is also `E_NO_IDENTITY` (hint: return evidence and bind in the core). `main` is a `fn` and is not exempt.
6. **Representative cases.** `fn count_rows(db: DbRead)` → reject; `fn helper(p: Principal<Student>, db: DbRead)` → accept (R5 not yet); `fn helper(p: Principal<Student>)` → accept; a capability named `SafeRead` that composes `DbWrite` → bound (declaration, not spelling); a capability that composes `SafeRead` which `extends DbRead` → bound transitively.

### A.5 Diagnostic framing (lead decision a)

| Code | Status in M36a | Trigger | Message contract |
|---|---|---|---|
| `E_NO_IDENTITY` | **new** | R3; a `foreign` with a bound param | Name the declaration, the bound authority, and the repair: `add p: Principal<Role>` (or declare the missing role/scope; for a foreign: return evidence) |
| `E_IDENTITY_FORGE` | **new** | `Principal<...>(...)`; a `foreign` returning `Principal`; a non-Identity source assigned to `Principal` | Name the only sources (`identity.login`/`identity.bind`); "identity does not cross the seam" |
| `E_WORLD` | **reused** | The program names `Principal`/`Identity` but the target world provides no `IdentityCapability` | Add the capability or select the demo world |
| `E_TYPE` | **reused** | Bare `Principal`, `Principal<Guest>`, `Principal<R, Write>` (reserved), `Principal` in a record/`Print`, a non-top-level principal used as a proof | Name the missing/forbidden form and the M36b reservation where applicable |

`E_SCOPE` and `E_SESSION` are **documented as reserved in `docs/GRAMMAR.md` but not emitted in M36a**; their constants and builders land with M36b. Diagnostic IDs follow M33 (`AssignIDs`): `E_NO_IDENTITY-1`, `E_IDENTITY_FORGE-1`, etc.; no new telemetry surface.

### A.6 Gym: deterministic users and the test-credential flow (lead decision b)

**Seeded users (fixed, not seed-derived):**

| id | email | secret (public test credential) | role | declared scope (M36b) |
|---|---|---|---|---|
| `s1` | `student@demo.belay` | `demo-student` | `Student` | `Student(s1)` |
| `s2` | `other@demo.belay` | `demo-other` | `Student` | `Student(s2)` |
| `t1` | `teacher@demo.belay` | `demo-teacher` | `Teacher` | `School(sch1)` |
| `t2` | `teacher2@demo.belay` | `demo-teacher2` | `Teacher` | `School(sch2)` |
| `a1` | `admin@demo.belay` | `demo-admin` | `Admin` | `Admin(all)` |

- `SeededIdentity` implements `Identity`; verification is a constant-time compare over the table (test credentials, **not** a password hash); unknown user and wrong secret both return `AuthError.denied`.
- `identity.login` returns a `Session<R>` (M36a: an opaque session carrying the principal/role) and the harness exposes the `Principal<R>` to the handler. `identity.bind` mints a `Principal<R>` from the harness's evidence in `demo` only.
- `--as student|teacher|admin` binds a principal directly for `belay run` (no login round-trip). It is demo-only (`E_WORLD` elsewhere, with a hint), printed **before any handler** as a loud banner (`identity: s1 (Student, scope Student)`), and recorded as `delegated_by: .test_harness` in the audit log with the user id and role. `--as` never binds `System`.
- **`main` binding.** The gym fixture is `fn main(p: Principal<Student>, db: DbRead)` and binds `p` from `--as` or the seeded default. The production fixture is `fn main(p: Principal<System>, db: DbRead)`: the Base `System` role is the least-authority entry, **not** an admin principal, and its scope is whatever narrow `scope ... for System` the project declares. In M36a the production binding is a **check-only** fixture (no real credential); the actual `Principal<System>` mint is M36c's audited core. `--as system` is `E_WORLD` ("the system role is production-only").
- Determinism: the identity table and ownership map are fixed; the same seed yields the same rows (M36b) and the same banner; the identity table is seed-independent.

### A.7 Work batches

**Batch 1 — syntax, AST, format.** Add `role`/`scope ... for` declarations, the `binds_identity` contextual modifier, sealed-head argument parsing, and parse-only `public`/`public_write`/`Write`; format round-trip tests. Done when the parser accepts the §A.3 surface and `fmt` is idempotent.

**Batch 2 — sealed types, closure, R3, diagnostics.** Add the `Principal` sealed table, role/scope namespaces, Base `DbRead`/`DbWrite` marks, the closure/transitivity algorithm, `RawBound`/`HasPrincipal`, R3 across `fn`/`route`/`impl`/`foreign`/`main`, `E_NO_IDENTITY`/`E_IDENTITY_FORGE` builders, and `E_WORLD` reuse. Done when the A.9 matrix rejects as specified and the positive fixtures are green.

**Batch 3 — gym and CLI.** Add the seeded table, `SeededIdentity`, `login`/`bind`, `--as`, the `main` binding, the banner, and the `.test_harness` audit event. Done when `belay run --as student` prints the banner and executes a handler, and `--as` outside `demo` is `E_WORLD`.

**Batch 4 — fixtures, migration, docs.** Land `testdata/identity/*`, migrate §3.4 sites, update `docs/GRAMMAR.md`/`README.md` (including the M36a boundary and reserved codes), and run the full suite. Done when A.8 holds.

### A.8 Exit criteria

1. `belay check testdata/identity/no_auth.belay` → exactly `E_NO_IDENTITY`, exit 2, with the `p: Principal<Role>` hint.
2. `forge_construct.belay` and `foreign_returns_principal.belay` → `E_IDENTITY_FORGE`.
3. `bare_principal.belay`, `guest_principal.belay`, and `write_reserved.belay` → `E_TYPE`.
4. `world_without_identity.belay` → `E_WORLD`.
5. `login_gym.belay` checks green; `belay run --as student` prints the loud banner and executes the handler; `--as` outside `demo` is `E_WORLD`.
6. Every fixture in A.9 rejects (or is green) exactly as tabulated; no exit-0 silent skip.
7. The §3.4 migrated fixtures are green; `go test ./...` passes; the corpus is 68/68 plus the new pins.
8. The C backend refuses an identity-bound program with `E_BUILD`, never a silent miscompile.

The **four M36a diagnostics** are `E_NO_IDENTITY`, `E_IDENTITY_FORGE`, `E_WORLD`, and `E_TYPE`; all four must fire in the fixture set. `E_SCOPE`/`E_SESSION` are explicitly not part of the M36a exit gate.

### A.9 Rule-10 silent-skip fixture matrix

| Fixture | Shape | Expected |
|---|---|---|
| `no_auth.belay` | `route GET /r (db: DbCapability, id: Int)` | `E_NO_IDENTITY` |
| `no_auth_interface.belay` | `route (db: DbRead)` | `E_NO_IDENTITY` |
| `no_auth_fn.belay` | `fn f(db: DbWrite)` | `E_NO_IDENTITY` |
| `no_auth_impl.belay` | `impl` method with `DbRead`, no `p` | `E_NO_IDENTITY` |
| `no_auth_foreign.belay` | `foreign` with `DbRead` | `E_NO_IDENTITY` + seam hint |
| `no_auth_main.belay` | `fn main(db: DbRead)` | `E_NO_IDENTITY` |
| `principal_in_record.belay` | route takes `req: Req`, `Req` has a `Principal` field, plus `DbRead` | `E_NO_IDENTITY` (field is not a handler proof) |
| `principal_in_list.belay` | `ps: List<Principal<Student>>` + `DbRead` | `E_NO_IDENTITY` |
| `transitive_mark.belay` | `SafeRead extends DbRead`; cap composes `SafeRead`; no `p` | `E_NO_IDENTITY` |
| `misleading_name.belay` | capability named `SafeRead` composing `DbWrite`; no `p` | `E_NO_IDENTITY` |
| `union_positive.belay` | `Principal<Student> \| Principal<Teacher>` + `DbRead` | green (positive control) |
| `malformed_route.belay` | a route with a recoverable malformed parameter | `E_NO_IDENTITY` or the parse error; **never** exit 0 |
| `forge_construct.belay` | `Principal<Student>(id: 7)` | `E_IDENTITY_FORGE` |
| `foreign_returns_principal.belay` | `foreign ... -> Principal<Student>` | `E_IDENTITY_FORGE` |
| `non_identity_source.belay` | `let p: Principal<Student> = "s1"` | `E_IDENTITY_FORGE`/`E_TYPE` |
| `bare_principal.belay` | `Principal` | `E_TYPE` |
| `guest_principal.belay` | `Principal<Guest>` | `E_TYPE` |
| `write_reserved.belay` | `Principal<Student, Write>` | `E_TYPE` (M36b reserved) |
| `world_without_identity.belay` | names `Principal`/`Identity`, world lacks `IdentityCapability` | `E_WORLD` |
| `scoped_param_m36b.belay` | `DbScope<Student>` param | `E_UNKNOWN_TYPE` (not silently accepted) |

**The rule-10 proof:** `no_auth.belay` is the canonical one — a route that uses a `binds_identity` capability without a top-level `Principal` param **must** reject. The malformed-route and negative-control rows prove the checker cannot be evaded by a parse quirk or a misleading name.

### A.10 Estimate, risks, rollback

- **Estimate:** 4 batches, **3–4 agent-days** (inherited from §4).
- **Risks:** parser/checker surface (medium); fixture churn (medium, mechanical); the sealed head touches `check/typename.go` and Base tables (low); **new** — parse-only `public`/`public_write` must not be mistaken for enforcement (mitigate with a GRAMMAR note and no green fixture that implies R7); **new** — reserved `E_SCOPE`/`E_SESSION` drift (mitigate by documenting them as reserved and adding them only with their M36b emitters); the `System` production fixture depends on M36c's mint (check-only in M36a).
- **Rollback:** the rule is a checker addition, not a runtime heuristic. Do not add a silent opt-out; revert the batch if needed. Rule 10 forbids an exit-0 default.

### A.11 Launch checklist

- [ ] Decision log is this doc's §5; no `Unscoped` surface and no `--as system`.
- [ ] `Principal<R>` sealed; bare/`Guest`/`Write` produce `E_TYPE`; forge produces `E_IDENTITY_FORGE`.
- [ ] `binds_identity` closure is transitive and declaration-based; Base `DbRead`/`DbWrite` marked.
- [ ] R3 covers `fn`/`route`/`impl`/`foreign`/`main`; `main` binds `System` in production (check-only), `--as` in the gym.
- [ ] The A.9 matrix is pinned; `no_auth` rejects.
- [ ] Migrated fixtures green; `go test ./...`; C backend refuses honestly.
- [ ] GRAMMAR/README state the M36a boundary and the reserved codes.

---

## Appendix B — sources, and what was read

**Primary sources (fetched 2026-11-27):**

1. Pony Tutorial, *Object Capabilities*. https://tutorial.ponylang.io/object-capabilities/object-capabilities.html — the unforgeable-token definition; no globals/ambient authority.
2. Pony Tutorial, *Delegating and restricting authority*. https://tutorial.ponylang.io/object-capabilities/derived-authority.html — `AmbientAuth`/`TCPConnectAuth`; the authority parameter is unused at runtime; the compiler check is the guarantee.
3. Pony Patterns, *Single Use Object Capabilities*. https://patterns.ponylang.io/object-capabilities/single-use.html — `iso` token consumption.
4. Object-capability model (overview). https://en.wikipedia.org/wiki/Object-capability_model — Miller's definition and lineage (E, Joe-E).
5. W3C TAG, *Good Practices for Capability URLs*. https://w3ctag.github.io/capability-urls/ — possession-as-authority; leak surfaces; entropy/expiry/revocation.
6. Microsoft Rust Training, *The Newtype and Type-State Patterns*. https://microsoft.github.io/RustTraining/rust-patterns-book/ch03-the-newtype-and-type-state-patterns.html — zero-sized markers, consuming transitions, compile-time state.
7. Typestate authorization proof tokens (illustrative library). https://github.com/onboardiq/mcp_authorization_rust — `Proof<C>` as a zero-sized token; the "check could be forgotten" problem.
8. OWASP, *Session Management Cheat Sheet*. https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html — entropy, rotation, timeouts, invalidation, cookie attributes.
9. OWASP, *Cross-Site Request Forgery Prevention Cheat Sheet*. https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html — synchronizer token, double-submit, SameSite as defense in depth, Origin/Fetch-Metadata, no GET state changes.
10. OWASP, *Password Storage Cheat Sheet*. https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html — Argon2id 19 MiB/t=2/p=1, scrypt, bcrypt cost 10/72-byte limit, PBKDF2, salt/pepper.
11. OWASP Top 10 2021, *A01: Broken Access Control*. https://owasp.org/Top10/A01_2021-Broken_Access_Control/ — deny by default, record ownership, IDOR, session invalidation, logging.
12. OWASP ASVS v5.0, *V7 Session Management*. https://raw.githubusercontent.com/OWASP/ASVS/v5.0.0/5.0/en/0x16-V7-Session-Management.md — the verifiable session requirements.
13. RFC 9700, *Best Current Practice for OAuth 2.0 Security* (Jan 2025). https://www.rfc-editor.org/rfc/rfc9700.html — PKCE, exact redirect URI, no implicit/password grants.
14. OpenID Connect Core 1.0. https://openid.net/specs/openid-connect-core-1_0.html — ID-token validation (iss/aud/exp/nonce/azp), JWKS.
15. Django docs, *Middleware*; `django.contrib.auth.middleware.AuthenticationMiddleware`. https://docs.djangoproject.com/en/6.1/topics/http/middleware/ — `request.user` attached per request; the runtime model.
16. Rails Guides, *Action Controller Advanced Topics*; Rails 8 authentication generator summary. https://guides.rubyonrails.org/action_controller_advanced_topics.html — `before_action`/`authenticate_user!`; the runtime-concern model.
17. CWE-306, CWE-352, CWE-639. https://cwe.mitre.org/data/definitions/306.html (and /352, /639) — missing authentication, CSRF, IDOR.
18. OWASP, *Authentication Cheat Sheet*. https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html — timing/enumeration, lockout, password policy.

**Belay sources read:** `docs/GRAMMAR.md` (route rules, capability interfaces/worlds, foreign/audit gate, Base tables, `Principal` as an opaque scheme at :152, `scoped_to` in the core vocabulary at :1629); `README.md` (M18a/M18b/M22/M26/M28b/M32/M33/M34); `check/project.go` (GET-safety), `check/interfaces.go`, `check/audit.go` (hash-pinned `.belay-audit`), `check/vocabulary.go` (citation resolution), `interp/scratchdb.go`, `interp/gym.go`, `errors/errors.go` (the diagnostic-code pattern); `testdata/project/get/*`, `testdata/collision.belay`, `testdata/worlds/dbread_entry.belay`, `testdata/run_demo.belay`. Vault: the design note's sessions 5–9 (auth verb family), 17–18 (Apsis example), 30 (auth seam), 80 (memory arc), 81 (M34), 82 (scorecard).

**What was not verified:** the exact current OWASP page wording beyond the fetched sections; specific Argon2 library availability in the repo's Go toolchain (M36c will pick an adopted implementation); the current Rails 8 generator's exact controller concern name (the *shape* is what matters here); the Apsis/Kinetistasis source (outside the vault, cited only as motivation, per the design note).
