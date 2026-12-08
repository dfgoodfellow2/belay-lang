# Auth Pack v1 — the session lifecycle (AP arc) — design note (2026-12-05)

Status: RATIFIED 2026-12-05 — all four forks ruled (A-S1 the runtime store, A-S2 the 90% core + the
freshness window, A-S3 Principal-complete handlers, A-S4 the kernel/pack split); AP-1 in flight.
THE F-S2 OBLIGATION RIDES HERE: the scaffold's auth slice is complete only when the
compiled tier catches up — this arc closes the named limitation (`identity.login` is not compiled).
Demand: the Diet_Tracker record's #9 ("Remember-device cookies, TTL rotation, 2FA challenge state —
identity today stops at identity.login. One proven Session<T> lifecycle covers 90% of the auth flows
people actually ship") and the scaffold's `--with auth` completion.
Research ground (swept 2026-12-05): OWASP Session Management Cheat Sheet (revocation, rotation
lineage, token properties, dual TTLs, cookie transport at the seam); Better-Auth (the freshness
window, credential-change revocation, impersonation as an admin plugin); Lucia (the opaque-token
doctrine — and its DOCUMENTED WEAKNESS validating rotation: "tokens are never rotated and can be
infinitely extended"); Django `cycle_key()` (the session-fixation defense: mint a new key carrying
the data, delete the old — a decade of precedent).

## The ratified forks

- **A-S1 — the runtime store**: sessions live in-process on the foreign/server — the single-binary
  story, revocation natural, `bel_rt_session_mint` the proven seam. Sessions-as-events documented
  as the durable spine evolution (the multi-instance/durability upgrade path); the db-foreign table
  rejected (cross-foreign session resolution pulls the db into the identity hot path).
- **A-S2 — the 90% core + the freshness window**: idle TTL + absolute TTL + revoke (single +
  lineage) + rotation at login + **the freshness window** (privileged operations require a recently
  authenticated session; stale sessions re-auth to refresh — Better-Auth's `fresh_age` operationalized
  as a property check: the record carries the timestamps, the check is one comparison).
  Remember-device = a SEPARATE CREDENTIAL that exchanges for a session (the OWASP refinement — not an
  extended main session). 2FA challenge state = named future (the runloop-shaped state machine).
  Device-binding attestation = named future.
- **A-S3 — Principal-complete handlers**: the runtime resolves token → session → `Principal<Role>`.
  Handlers NEVER see sessions or tokens (the anti-oracle rule held; identity-complete at the
  boundary). Revoke/rotate are identity-capability verbs, badge-checked like everything else.
- **A-S4 — kernel/pack split**: kernel = the store, `Session<T>`, the dispatch case (the named
  limitation CLOSES), the lifecycle verbs. Pack = the login route template, the credential-change
  revocation flows, the cookie/transport config patterns, the scaffold's `--with auth` completion.

## The OWASP/Better-Auth mapping (each property, its mechanism, its source)

| Property | Mechanism | Source |
|---|---|---|
| Opaque, non-displayable tokens | the anti-oracle rule; ≥128 bits from the random capability (seeded in the gym — deterministic tests; real entropy in prod) | OWASP token properties; the Principal precedent |
| Store-backed revocation | the runtime store: revoke deletes the record — immediate | Lucia doctrine; the store-backed consensus |
| Rotation lineage | the session record carries a LINEAGE id; revoke-by-lineage kills rotated descendants | OWASP verbatim: "all session IDs belonging to the same logical session must be revoked together" |
| Rotation at login | Django `cycle_key()` precedent: mint new, carry data, delete old — the session-fixation defense | Django; OWASP |
| Idle TTL + absolute TTL | dual clocks in the store record; the gym's logical clock makes expiry deterministic | OWASP dual expiration |
| The freshness window | privileged ops require recent auth; the claim is one timestamp comparison; the re-auth is the repair | Better-Auth `fresh_age` |
| Credential-change revocation | password/credential flows in the pack template revoke ALL the user's sessions | Better-Auth; OWASP |
| Cookie transport (HttpOnly/Secure/SameSite) | SERVE-TIER CONFIG at the honest-dialect seam — the kernel issues the token, the transport carries it | OWASP; the diet's SameSite note |

THE JWT/STATELESS RESOLUTION: stateless tokens cannot be revoked ("you can't un-sign a JWT") —
revocation is non-negotiable in the security-first story, so store-backed opaque wins by construction.
Documented as the deliberate rejection.

## The design

- **The session record**: lineage id, session id, holder Principal, created/idle/absolute
  timestamps, device/profile tag (the remember-device credential carries its own TTL profile).
- **The lifecycle verbs** (identity-capability, badge-checked): revoke (single), revoke-lineage,
  revoke-all-for-holder, refresh (idle-TTL reset on activity), and the freshness check as a route
  claim (`requires fresh(p, window)`-shaped — the arc-internal grammar decision).
- **The dispatch case**: `bel_dispatch` gains the identity/session case — the route presents the
  token (cookie/header at the serve seam), the runtime resolves it to the session, the route
  receives the Principal. The named limitation CLOSES: the login route compiles.
- **The deterministic gym**: tokens seeded via the random capability (deterministic in tests);
  expiry/freshness as logical-clock comparisons (deterministic per trace); wall clock only in the
  prod foreign (the R2 created_at precedent, stated twice).
- **The pack**: the login route template (credentials → mint → rotate → set-cookie at the serve
  config), the credential-change revocation flow, the remember-device exchange flow, the scaffold's
  `--with auth` gaining the complete front door.

## Increments (proposed)

- **AP-1** — the kernel store: the session record, the mint/resolve/revoke primitives, the dual-TTL
  enforcement, both tiers.
- **AP-2** — the dispatch case: `identity.login` compiles (the named limitation closes); the
  Principal-complete resolution; the badge-checked lifecycle verbs.
- **AP-3** — the freshness window + rotation-lineage enforcement; the deterministic-gym tests
  (expiry by logical clock, rotation kills lineage, fresh/stale privilege distinction).
  (DONE 2026-12-05: the `requires fresh(p, window)` claim enforced at the route preflight in both
  tiers; `revoke_lineage` + `revoke_all` store primitives + badge-checked verbs; `AuthError.stale`;
  the auth-core JWT tier returns `unavailable` for lineage/holder revocation; the compiled record's
  millis clock unified via `bel_now_millis`. ASan in-increment.)
- **AP-4** — the pack: the login template, the credential-change flow, the scaffold completion
  (the F-S2 obligation CLOSED); the transport-config documentation.

Gate discipline per increment: the full house gate (gofmt/vet/tests/corpus/ASan — and per the
pass-10 process lesson: new C surface ⇒ its ASan harness in the SAME increment).

## Named futures

2FA challenge state (the runloop-shaped state machine); device-binding attestation; impersonation
(the admin plugin, audited); sessions-as-events (the durable spine evolution); the remember-device
exchange flow refinements.

## Named rejections

Stateless JWT-style tokens (the revocation problem); implicit insertion-order history inside the
store (the Map semantic's doctrine applies: history as data); displayable tokens (anti-oracle).
