# belay/auth — the auth pack (v0.1.0)

The **template half** of auth pack v1. The kernel half (`Session<T>`, the session
store, `identity.login`/`verify`/`principal`/`verify_csrf`/`logout`, the AP-3
freshness window + lineage/holder revocation) landed in AP-1..AP-3. This pack is
the A-S4 pack side: the login template, the revocation flows, the remember-device
exchange, and the transport-config documentation. **No kernel change ships
here** — these are worked, check-green examples the scaffold consumes.

## The F-S2 obligation is closed

The scaffolder's F-S2 fork obligated the toolchain to *catch the compiled tier
up* before the scaffold's auth could be called complete. That obligation closed
in AP-2: `identity.login` **compiles** — the former named limitation is gone. A
route that does verify-then-login mints a real session and the compiled serve
sets the cookie from the request-scoped side channel. The auth story is now
**kernel + pack complete**: the apps this pack scaffolds run auth on both the
interpreter and the compiled tier.

## What the pack ships

| File | What it is |
|---|---|
| `src/login.belay` | the login route (`verify` → dispatch → `login(p)`), a guest-accepting public route whose returned `Session` drives the serve `Set-Cookie`; plus a freshness-gated route (`requires fresh(p, 900000)`) |
| `src/revocation.belay` | the credential-change flow (`identity.revoke_all(p)` — a password reset logs every device out) and the logout-everywhere flow (`identity.revoke_lineage(s)` — the rotated family dies together) |
| `src/device.belay` | the remember-device exchange (`identity.bind(email, device_credential)` → `login(p)`): a separate **device secret** (distinct from the login password) that exchanges for a session. Knowing the email alone is not enough; the device-enrollment/provisioning flow is the app's domain |

## The cookie: transport config at the honest-dialect seam (A-S4)

The kernel **issues** the token; the transport **carries** it. The cookie flags
are serve-tier configuration, not app code:

- **HttpOnly** — the cookie is unreadable from script (`document.cookie`), so an
  XSS cannot exfiltrate the session token. The compiled adapter always sets it.
- **Secure** — send only over TLS. In production the serve tier is behind TLS
  (a reverse proxy or a TLS terminator); set `Secure` at that deployment seam.
- **SameSite** — `Lax` (the compiled default) stops cross-site POST/CSRF
  navigation from carrying the cookie; `Strict` for higher-value flows. Pair it
  with the CSRF write bit (`verify_csrf`) for state-changing routes.

The app never sees the token: `identity.login` mints it into the server-side
store and records it in a request-scoped slot the transport reads after the body
returns (last-mint-wins). The returned `Session` value is tokenless — the
anti-oracle rule holds. A real deployment configures the flags at the serve
tier; the kernel is unchanged.

## The rigid-R boundary (why revocation flows are `fn`s)

The `Identity` lifecycle verbs are generic in `R`. A **route-bound** concrete
Principal (`p: Principal<Student>`) does **not** unify with a method's
`Principal<R>` at a call site; `R` flows only from another interface verb
(`identity.verify` returns `Principal<R>`). So the revocation flows are reusable
`fn`s that chain `verify → … → verb`; the app wires them to its own
badge-checked route. This is a **checker boundary, not a kernel change** — a
future checker improvement (or a structural surface like `db.row_for`) will let a
route call the verbs directly on its Principal.

## Layout and the scaffold (SC-1)

```
packs/belay/auth/
  pack.manifest        # pack/v1: name belay/auth, version v0.1.0, content_hash
  README.md            # this file
  src/
    login.belay
    revocation.belay
    device.belay
```

The `pack.manifest` is canonical `pack/v1`; its identity is `(name,
content_hash)`, and `content_hash` covers the exact file bytes below the root
(the manifest itself is excluded). `belay packs verify`/`lock` treat it like any
other pack.

**SC-1** (the scaffolder) embeds these templates as pinned fixtures: `belay new
<name> --with auth` copies the slice, `belay check`s it, and the generated output
joins the corpus (drift fails CI). `--with` template packs are the named future;
this pack is the template source they will consume.

## Sources

- OWASP Session Management Cheat Sheet — token properties, dual TTLs, the
  revocation and lineage requirements, cookie transport.
- Better-Auth `fresh_age` — the freshness window; credential-change revocation.
- Django `cycle_key()` — rotation at login (session-fixation defense).
