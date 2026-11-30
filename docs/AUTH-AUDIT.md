# Auditing the production auth foreign (`go.auth_core`)

> **TEST-ONLY in this repository.** The `.belay-audit` line that pins
> `go.auth_core` exists so the test suite can exercise the production tier. It
> is **not** a production audit. A deployment must perform the review below,
> on the exact source it ships, and pin its own hash. An agent must never add or
> change a trust grant to make its own code trusted.

Belay's checker proves what a type system can prove. It cannot prove that
Argon2id parameters are safe, that an HMAC comparison is constant-time, or that
a session token is not written to a log. Those claims live outside the language
in the `go.auth_core` foreign — a small, shipped, readable Go program — and the
human audit is the only thing that grants it trust (design §2.10, rule 11).
Pretending the fragment proves crypto would be the exact dishonesty rule 11
forbids.

## What is in the trust boundary

| Path | Role |
|---|---|
| `authcore/authcore.go` | Argon2id hashing/verification, dummy verification, PHC encoding |
| `authcore/session.go` | HMAC-SHA256 session mint/validate/destroy, CSRF derivation, revocation |
| `authcore/evidence.go` | The `AuthEvidence` wire record, user provisioning, login/validate/destroy |
| `authcore/oidc.go` | Optional RS256 ID-token verification against a pinned JWKS |
| `cmd/auth-core/main.go` | The harness-protocol wrapper for `go.auth_core` |
| `interp/identity_core.go` | The interpreter-side `AuthCore` backend: evidence → sealed Session/Principal |
| `testdata/identity/auth_core.belay` | The production world fixture: foreign decl, `AuthEvidence`, routes |

The foreign returns **evidence**, never identity. `AuthEvidence` is a plain
record (status, subject, role, scope, timestamps, an opaque token). It cannot
carry a `Principal`, `Session`, or `DbScope`; the checker rejects a foreign
return that names any sealed identity type (`E_IDENTITY_FORGE`, `check/identity.go`).
The interpreter mints the sealed values in `interp/identity_core.go` after the
core answers. Capabilities never cross the seam.

## Audit checklist

> **M37 re-audit (the fixed code).** Every item below was re-run against the
> fixed source with `go test -count=1 ./...` and read against the diff. The
> audit's one MEDIUM (the declaration-only grant) and five LOW/INFO findings
> are closed; the 11-item summary is in "The M37 re-audit verdict" below.

### Passwords

- [x] **Algorithm and parameters.** Argon2id only. The baseline profile is
      `m = 19 MiB (19456 KiB), t = 2, p = 1`, 16-byte random salt, 32-byte
      output (`authcore.ArgonMemoryKiB`, `ArgonTime`, `ArgonThreads`,
      `SaltLength`, `KeyLength`). A stored hash's parameters are honored only
      within policy: `Verify` refuses a stored hash below the baseline
      (`m < 19456`, `t < 2`, salt `< 16`, key `< 32`) even when the password is
      correct — a legacy hash needs an explicit re-hash migration, never silent
      acceptance. `decodePHC` rejects duplicate `m`/`t`/`p` keys (last-wins is
      malformed), `t > 64`, `p < 1` or `> 255`, and an `m` above the deployment
      budget: **128 MiB by default**, `BELAY_ARGON_MAX_MIB` read at process
      start, hard-capped at 1 GiB. A hostile stored hash therefore cannot force
      a 1 GiB × 64-pass allocation. (M38)
- [x] **Algorithm downgrade.** `argon2i`, `argon2d`, a wrong version, or a
      malformed PHC string returns `false`; the login path never falls back to
      a different scheme.
- [x] **Salt.** Fresh `crypto/rand` salt on every `Hash` call; two hashes of the
      same password differ. Salts are 16 bytes; `Verify` refuses a shorter
      stored salt, so a legacy short-salt record is a re-hash, not a login.
- [x] **Comparison.** `subtle.ConstantTimeCompare` over the derived keys.
- [x] **No enumeration/timing oracle.** An unknown email calls `DummyVerify`,
      which runs a full Argon2id verification against a fixed dummy hash, then
      returns `AuthError.denied`. A wrong password returns the same value. The
      email lookup itself compares against every table entry in constant time
      (`findUser`). The boundary and the residual are named in "Constraints on
      the Verify boundary" below.
- [x] **Provisioning.** `BELAY_AUTH_USERS` is a JSON array of
      `id/email/role/scope/hash`; the `hash` is a PHC string, never a
      plaintext secret. The email → role/scope map is the authorization
      authority and is configuration, not runtime-editable.
- [x] **Legacy hashes.** Not implemented in this slice. A stored hash below the
      M38 floor is refused by `Verify`. A deployment that needs legacy hashes
      must add an explicit, reviewed verification path (for bcrypt: cost ≥ 10,
      refuse/flag passwords over 72 bytes — the truncation trap) **before**
      trusting it, and re-hash to Argon2id on successful login. Lowering the
      floor is not a migration.
- [x] **No password in logs/errors.** No function returns a password, a
      password hash, or a key in an error; errors are coarse sentinels
      (`denied`/`expired`).

### Sessions

- [x] **Token format.** `v1.<base64url(claims)>.<base64url(HMAC-SHA256)>`
      over the exact signed prefix. The version byte is checked; an unknown
      version is `denied`.
- [x] **Key handling.** `BELAY_AUTH_KEY` is per-deployment, **never
      hardcoded**, at least 32 bytes; a 64-character hex value is decoded as
      hex, anything else is raw bytes. A missing or short key makes every
      session operation return `AuthError.unavailable` (fail closed) — the
      binary does not invent a key.
- [x] **Key delivery.** The harness scrubs the environment and forwards only
      names passed with `--foreign-env NAME` **to trusted foreigns**, recording
      the names (never the values) in the run preamble. The sandboxed tier
      never receives them. Check that the deployment's `--foreign-env` list is
      exactly the secrets the core needs. **Deployment-runbook note (M37):**
      per-foreign env scoping is **not implemented** — every trusted foreign in
      the run shares the same allowlist. A deployment that maps more than one
      trusted foreign must give them a common, minimal set of secrets, or run
      them in separate processes. This is a documented limitation, not a claim
      of per-seam isolation.
- [x] **Claims.** `sub`, `role`, `scope`, `iat`, `exp`, `jti`. `jti` is 128 bits
      from `crypto/rand`; the CSRF token is derived from it under a separate
      HMAC domain (`csrf:`), so a session token cannot be replayed as a CSRF
      token.
- [x] **Expiry.** `exp` is enforced on every validate; bounded clock skew is
      `authcore.ClockSkew` (60 s). Default lifetime is 15 minutes; TTL is
      clamped to 24 hours.
- [x] **Revocation.** `destroy` writes `revoked-<jti>` into
      `BELAY_AUTH_STATE_DIR` (mode 0700/0600) and validation checks it. **The
      harness runs one process per call**, so an in-memory set cannot survive a
      logout; the directory is the honest bridge. **Limitation:** without
      `BELAY_AUTH_STATE_DIR`, revocation is not durable and a destroyed token
      remains valid until it expires. This is an accepted risk
      (`session_store_latency` in the declaration); production must set the
      directory (or move to a shared store) and keep tokens short-lived.
      **M37:** destroying an expired token writes nothing, so the evidence is
      `status: expired` with `revoked: false` — never a false "durable"
      revocation.
- [x] **No token in URLs/logs.** The token lives only inside the opaque
      `SessionValue`; `Render` never prints it, and the foreign never logs it.
      **M37:** the fixture's direct `fn verify` seam re-returns only the
      non-secret fields (status, subject, role, scope, expiry) and never the
      token; a test asserts the rendered seam output contains no `v1.`.
- [x] **Rotation.** A successful login mints a fresh `jti` and token. A
      privilege change should re-mint (the current fixture does not model a
      privilege-change route; note it if one is added).

### CSRF

- [x] Per-session synchronizer token derived from the `jti`; constant-time
      compare (`VerifyCSRF`); a mismatch returns `AuthError.csrf`.
- [x] The write bit is a type-level transition (`Session<R, Write>` /
      `Principal<R, Write>`), and the checker requires `verify_csrf` for writes.
- [x] Origin/`Sec-Fetch-Site` defense in depth is the HTTP layer's job; this
      core provides the token, not the browser policy.

### OIDC (optional)

- [x] RS256 only; the key comes from the pinned `BELAY_OIDC_JWKS`, never from
      the token header (`alg: none` and HS256 are refused — no algorithm
      confusion). **M37:** the token's `kid` must be non-empty and match a
      pinned JWKS key exactly; there is no sole-key fallback.
- [x] `iss`, `aud`, `exp`, `iat`, `nonce` (when configured), and `azp` (when
      present) are validated; clock skew is bounded.
- [x] The authorization-code + PKCE flow, exact redirect URI, one-time `state`,
      and JWKS cache/rotation are the identity provider integration's
      responsibility; document them in the deployment's own runbook.
- [x] The token's email is resolved through the **same provisioning map** as
      password login; an unprovisioned email is denied. The token does not
      grant a role by itself.

### Secrets and logging

- [x] Nothing in `authcore/` or `cmd/auth-core/` writes a password, secret,
      token, or key to stdout, stderr, or an error string.
- [x] The foreign's stdout is exactly one JSON object per invocation; the
      harness caps stdout/stderr.
- [x] Audit records, if a deployment adds them, may carry `claims_digest` (a
      non-secret fingerprint) but never the token or credential.

## Constraints on the Verify boundary (M38)

The external review's timing observation is now an explicit constraint rather
than an implicit assumption:

- **Never call `Verify` on an attacker-controlled hash string.** Stored hashes
  are deployment configuration (`BELAY_AUTH_USERS`, or a database column the
  application does not let users write). `Verify`'s malformed, duplicate-key,
  floor, and ceiling fast-fails return before the KDF, which would be a timing
  signal if a client could choose the stored hash. The code is safe only
  *behind* that boundary; putting a user-supplied PHC string into `Verify` would
  turn the fast-fail into an oracle. Validating the provisioning input is the
  deployment's job, not the login request's.
- **One dummy hash, not one per user.** `DummyVerify` uses a single fixed,
  process-wide dummy hash (computed once via `sync.OnceValue`). That is what
  makes an unknown email and a wrong password take the same KDF path. It does
  not, and cannot, make the KDF cost depend on the *stored* hash's parameters:
  if a deployment provisions hashes at mixed costs, login timing varies by
  account. Keep one profile per deployment (the baseline) and treat a
  mixed-cost table as a configuration error.
- **Argon2 memory is a Go heap allocation.** `argon2.IDKey` allocates its
  memory matrix on the heap and does not zero it on return; the Go collector
  may retain that memory until reuse. This is standard Go, and it is why the
  memory budget (128 MiB default) also bounds the process's transient heap. It
  is not by itself a secret-exfiltration vector, but a deployment with a memory
  cap must size `BELAY_ARGON_MAX_MIB` below it, and must not assume the KDF
  buffers are scrubbed.

## The hash procedure

The grant can pin **two separate things**, and they answer different questions:

| Field | Pins | Answers |
|---|---|---|
| `hash <sha256>` (required) | the canonical **declaration text** | “did a human review this seam shape?” |
| `binary_sha256 <sha256>` (optional, M37) | the resolved **executable** | “is this the code that was reviewed?” |

The declaration hash is the SHA-256 of the canonical text — tier, name,
parameter types, return type, bounds, and accepted risks
(`check.CanonicalForeignText`, `check.ForeignHash`). It does not prove anything
about the executable: any binary can stand behind identical source text. The
binary pin closes that substitution gap. The harness hashes the **resolved**
path (after `PATH` lookup and absolutization) immediately before exec and
refuses a mismatch with `E_FOREIGN`; it is enforced only when the field is
present.

To audit and re-pin:

1. Review the foreign source paths in the table above. Do not proceed on a
   binary you cannot read.
2. Compute the declaration hash of the exact declaration you reviewed. From the
   repository:

   ```sh
   go run ./cmd/belay check --world apsis_web testdata/identity/auth_core.belay
   ```

   A hash mismatch prints the current and granted hashes. To print the current
   canonical text and hash directly, use a tiny Go program calling
   `check.CanonicalForeignText` and `check.ForeignHash`, or read the
   `E_FOREIGN` mismatch diagnostic (it reports both values).
3. Build and hash the binary you actually reviewed and will ship:

   ```sh
   go build -o /path/to/auth-core ./cmd/auth-core
   sha256sum /path/to/auth-core
   ```

   Record the 64-hex value. This is a separate pin; it is **not** part of the
   declaration hash and does not change when the source text changes (a
   rebuild can change the binary hash without a declaration change, and vice
   versa).
4. Put the pins in the human-owned `.belay-audit` **above** the source root
   (the repo/project root, never beside the source):

   ```
   trusted go.auth_core hash <64-hex-declaration> binary_sha256 <64-hex-binary>
   ```

   Both `hash <v>` and `hash:<v>` forms are accepted; likewise
   `binary_sha256 <v>` and `binary_sha256:<v>`. The name must be unique (a
   duplicated line grants nothing). A grant without `hash` grants nothing.
   `binary_sha256` is optional, but omitting it is a **declaration-only grant**:
   the run is allowed and the preamble says so loudly
   (`binary not pinned (declaration-only grant)`).
5. Record the review: reviewer, date, source commit, Argon2 parameters, key
   delivery path, state-directory path, the declaration hash, the binary hash,
   and any accepted risks. This record is the audit artifact; the
   `.belay-audit` line is its machine-checkable digest.
6. Run `belay check --world apsis_web <file>` and `belay run --world
   apsis_web --foreign go.auth_core=<binary> --foreign-env BELAY_AUTH_KEY
   --foreign-env BELAY_AUTH_USERS --foreign-env BELAY_AUTH_STATE_DIR <file>`.
   The preamble must name exactly the forwarded variables, never their values,
   and must either name the pinned binary hash or carry the declaration-only
   warning.

### The repository's TEST-ONLY line stays declaration-only

This repository cannot check in a `binary_sha256` for its own grant: the test
suite builds `cmd/auth-core` per run, so the hash differs every build (Go builds
are not reproducible across paths/toolchains in general). The checked-in line
therefore pins the declaration only, and the M37 tests construct the binary pin
**dynamically**: `interp/m37_test.go` calls `fileSHA256` on the just-built
binary, installs it as `Harness.ExpectedBinaryHash`, and then demonstrates both
the green path and the substituted-binary `E_FOREIGN`. A real deployment, which
ships one artifact, should pin that artifact's hash in its own
`.belay-audit`.

## Demotion

`foreign trusted` is granted only when **both** the name and the declaration
content hash match. Any change to the declaration — a new parameter, a changed
return type, a new/removed bound, or a new accepted risk — changes the hash and
demotes the foreign to **denied** (`E_FOREIGN`, "audit grant ... does not
match"). The program must be re-audited and re-pinned.

A `binary_sha256` that no longer matches the resolved executable is also
`E_FOREIGN` ("binary ... does not match its audit pin"), refused **before
exec**: rebuilding or substituting the binary without re-pinning is a demotion,
even when the declaration text is unchanged. `--allow-unaudited-trusted` is the
loud escape for a declaration-only seam; it does not disable a binary pin that
is present.

Tests that pin this: `check/auth_core_audit_test.go`
(`TestAuthCoreAuditGrantIsGreen`, `TestAuthCoreTamperDemotes`,
`TestAuthCoreMissingGrantDenies`), `check/audit_test.go`
(`TestParseAuditBinaryPin`), and `interp/m37_test.go`
(`TestAuthCoreBinaryPin`, `TestAuthCoreBinaryPreamble`,
`TestAuthCoreScopeAlias`, `TestVerifySeamOmitsToken`). The repository's own
grant is TEST-ONLY.

## The M37 re-audit verdict

The M37 audit remediation re-ran the checklist against the fixed code. Every
item **PASSES**; there are no open findings.

| # | Audit item | Verdict | Evidence |
|---|---|---|---|
| 1 | The grant binds the declaration text, not just the name | PASS | `TestAuthCoreTamperDemotes`, `TestAuthCoreMissingGrantDenies` |
| 2 | **The grant binds the executable** (the MEDIUM) | **PASS (closed)** | `TestAuthCoreBinaryPin`, `TestAuthCoreBinaryPreamble`, `TestParseAuditBinaryPin` |
| 3 | The scope wire key and the Belay record field agree end to end | PASS (was LOW) | `TestAuthCoreScopeAlias`; `evidenceScope` fallback |
| 4 | Destroy never claims a durable revocation that did not happen | PASS (was LOW) | `TestDestroyExpiredIsHonest` |
| 5 | The direct seam never exposes the raw session token | PASS (was LOW) | `TestVerifySeamOmitsToken` (no `v1.`) |
| 6 | An OIDC token with an empty/unknown `kid` is refused | PASS (was LOW) | `TestOIDCRS256` empty-kid/unknown-kid assertions |
| 7 | Per-foreign env scoping is honest | PASS (INFO, documented) | deployment-runbook note above; shared trusted allowlist admitted |
| 8 | Argon2id parameters, fresh salt, constant-time compare, dummy verify | PASS | `authcore_test.go` |
| 9 | Session key handling (≥ 32 bytes, never hardcoded, fail closed) | PASS | `authcore` + env protocol |
| 10 | Sessions expire, revoke by `jti`, and CSRF is separately derived | PASS | `TestSessionExpiry`, `TestSessionDestroyRevokes`, `TestCSRFDerivation` |
| 11 | Nothing writes a password, token, or key to logs/errors | PASS | `authcore` review + seam test |

**Fixed items:** A (binary pin) PASS; B (scope alias) PASS; C (Destroy honesty)
PASS; D (seam token exposure) PASS; E (env-scoping note) PASS as a documented
limitation; F (JWKS `kid`) PASS.

The MEDIUM is **closed**. Remaining: the human sign-off below, on this fixed
code.


## The external review verdicts (M38)

An external review raised four findings against the auth core. They are graded
here, not swallowed: two were valid and fixed, one is a documented residual,
and one was partially accepted as a documentation correction.

| # | Finding | Verdict | Resolution |
|---|---|---|---|
| 1 | `decodePHC` accepts duplicate `m`/`t`/`p` keys and silently takes the last value | **Accepted — fixed** | Each key must appear exactly once; a duplicate is `ErrMalformedHash`. `TestDecodeRejectsDuplicateParamKeys`. |
| 2 | No enforced minimum Argon2id profile, and the 1 GiB decode ceiling lets a hostile stored hash request a 1 GiB × 64-pass allocation | **Accepted — fixed** | `Verify` applies the baseline floor (m/t/salt/key); `decodePHC` enforces a 128 MiB default budget overridable by `BELAY_ARGON_MAX_MIB` (hard cap 1 GiB) and refuses above it before any allocation. `TestVerifyRefusesBelowFloor`, `TestVerifyRefusesAboveCeiling`, `TestArgonCeilingOverrideAdmitsReviewedHash`. |
| 3 | Fast-fail on malformed hashes creates a timing oracle | **Declined — documented residual** | `Verify` must never receive an attacker-controlled hash string; stored hashes are deployment config. Recorded as the explicit constraint above. No code change pretends to make fast-fail constant-time. |
| 4 | Package/audit-scope ambiguity (session logic outside the reviewed file), plus dummy-hash reuse and heap-allocation caveats | **Partially accepted — doc fix** | The package comment now states the audit surface is the whole `authcore/` package (including `session.go`), and the single-dummy-hash and heap notes above are explicit. No behavioral claim was added. |

The pattern: an external review is input to the audit, not a verdict by itself.
Each finding gets a disposition and evidence; "declined" means a named residual
with a constraint, not an unexamined dismissal.

## What the type system does and does not prove

Proved by Belay (checker/type system):

- Identity enters only at a `Principal` parameter; the forgotten-login hole is
  `E_NO_IDENTITY`.
- `Principal`, `Session`, and `DbScope` cannot be constructed by app code or by
  a foreign return; identity does not cross the seam.
- Routes are identity-required unless explicitly `public`/`public_write`; the
  derived blanket is enumerated.
- Scoped reads cannot widen or escape; IDOR is inexpressible without a scope.

**Not** proved (this audit's job):

- That Argon2id is used with safe parameters and a fresh salt.
- That HMAC comparison is constant-time and the key is strong and secret.
- That sessions expire, rotate, revoke, and are not logged.
- That OIDC signatures and claims are validated as specified.
- That the provisioning map is the actual authority.

## Human sign-off

This sign-off is a maintainer expert audit of the crypto boundary (quality assurance), not a human-governance gate on agents — per the session-92 mission reframe, authority comes from system-signed, environment-injected grants.

I reviewed the foreign source at commit `<sha>` and confirm:

- [ ] Argon2id `m=19456, t=2, p=1`, 16-byte salt, 32-byte key; no downgrade.
- [ ] Every stored hash meets the policy floor, and `BELAY_ARGON_MAX_MIB` is
      sized to the deployment's real memory budget (128 MiB default). No
      client-supplied hash string reaches `Verify`.
- [ ] Unknown users and wrong passwords share `denied` and a dummy KDF.
- [ ] `BELAY_AUTH_KEY` is ≥ 32 bytes, per-deployment, delivered only via the
      `--foreign-env` allowlist, never hardcoded or logged.
- [ ] Session tokens are HMAC-signed, expiring, and revoked via the state
      directory (or the limitation is accepted in writing).
- [ ] CSRF is per-session, constant-time, and separate from the session token.
- [ ] OIDC (if enabled) is RS256 against a pinned JWKS with full claim checks.
- [ ] No secret appears in logs, errors, or rendered values.
- [ ] The `.belay-audit` hash matches the reviewed declaration.
- [ ] The deployment's `.belay-audit` pins the **binary** it ships
      (`binary_sha256`) — or it is a recorded, accepted declaration-only grant.

Reviewer: ____________________  Date: __________  Commit: __________

Accepted risks: ______________________________________________________
