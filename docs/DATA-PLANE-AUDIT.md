# Auditing the data plane (`go.sqlite` / `belay-db`)

> **Trusted-consumer local tier is the default; an attested tier is available.**
> The data foreign is a **trusted consumer** in the declared `local` tier: it
> trusts the scope its caller (the interpreter) hands it. The language's scope
> guarantee stops at the stdio pipe. This document states that boundary plainly,
> records the `--admin` decision (trust-arc Q16), and gives the deployment the
> checklist that makes "scoped reads" true for an untrusted local process.
> **TR-3 lands the attested tier alongside local**: with `--deployment ci|shared`
> the interpreter sends a MAC'd `scope/v3` claim (wire v3), the foreign verifies
> it with a supervisor-provisioned key and stamps liveness with its own clock,
> and a v1/unkeyed claim is refused. `local` stays keyless and exactly as before.
> **The storage-generalization arc bumped the claim generation in lockstep with
> the wire (the atomic rename, §8.4/§11.3):** the claim's `org` field (org
> tenancy beside `owner`), the `Org` Kind spelling, and the MAC-bound `table`
> selector all changed the canonical bytes, so the claim domain is `scope/v3` —
> a claim minted under an earlier generation (`scope/v1`, `scope/v2`) cannot
> verify, and an old-spelling Kind fails claim construction; both are loud
> refusals, never a reinterpretation.
> **TR-4 signs the grant**: `BELAY_GRANTS` carries a `grant/v1` MAC verified by
> the checker; an unsigned token is local-only, and a forged/expired/wrong-key
> token is absent.
> **TR-5 declares the tier in the world**: `deployment: local | ci | shared` is
> the operator-owned primary source (flags/env are loud overrides), the
> "attestation required but no key/claim" case is `E_DEPLOYMENT`, and every data
> door prints the tier in force. The deployment matrix is §"Deployment matrix
> and tier source" below.

Belay's checker proves what a type system can prove: `DbScope` cannot be
widened, a miss is anti-oracle, and the sealed mint is harness-only. It cannot
prove that a second process on the same host will not read the database file or
speak the stdio protocol. Those are deployment facts, not language facts, and
this document is the audit surface the deployment reads.

## What is in the trust boundary

| Path | Role |
|---|---|
| `cmd/belay-db/main.go` | The `go.sqlite` foreign: the ONLY importer of `modernc.org/sqlite`; scoped pushdown, raw-op admin gate, frame discipline, codec, merge |
| `interp/dbcore.go` | The interpreter-side store/client: scope→wire, one JSON request per line, belt re-filter, `BELAY_DB_ADMIN=1` opt-in |
| `interp/dbpath.go` | `ResolveDBPath`: symlink-aware confinement beneath a declared `fs_root` (`E_FS_CONFINE`) |
| `interp/rowstore.go` | The `RowStore` seam and its scope semantics (admin/owner/org, write bit, expiry, anti-oracle) |
| `interp/scratchdb.go` | The deterministic reference implementation; same scope semantics, no file. The C ScratchDB twin (`backend/runtime/runtime.c`) stays the partial, interpreter-only demo convenience it already is — the compiled tier speaks no dbproto (no tenancy columns, no scoped ops); the boundary is the compiled tier's honest limit, named and left open (storage-generalization §5: zero C db-protocol work) |
| `interp/selfconfine_linux.go` | Serve's self-applied Landlock ruleset (declared roots + db file) |
| `testdata` / `cmd/belay/*_db_test.go` | Served-path and confinement fixtures |

The foreign **returns rows, never identity or authority**. The scope is a plain
`{kind, owner, org, write, expires_at, now}` record; the foreign builds a
parameterized `WHERE` from it and never sees a `Principal` or a `DbScope`. SQL
text is never built from program data: every value crosses as a bind parameter.

## The typed foreign seam (TF-1..TF-3)

- **What crosses FFI:** declared parameters (with their declared taint), and a
  result that is either a scalar or an opaque Row shaped by a `-> body Schema`
  declaration. Identity, scopes, and capabilities never cross; a structured
  result's fields are validated against the schema at unmarshal, and missing,
  extra, or mistyped fields are refused path-named (`E_FOREIGN`) before any
  consumer sees them.
- **What the taint/contract analysis sees:** the declaration's
  `requires`/`ensures`, the result schema's field types and per-field taint
  (`Tainted<String>` columns stay tainted into a clean sink; a trusted foreign's
  clean fields flow clean), and the mapping code that turns the Row into a
  record. The mapping is in-language and reviewable; no wire-to-record
  constructor exists.
- **What stays human-audited:** the implementation behind the seam. A trusted,
  audited foreign's `ensures` records `audit-verified` — never `ClaimProven` —
  because the checker has no body to walk. The `.belay-audit` hash pins the
  declaration (contract lines included), and conformance fixtures pin the
  behavior; a binary or declaration change invalidates the pin and forces
  re-audit.

## What the foreign trusts (its caller)

The foreign trusts **its caller** for the scope claim. In the served/local path
the caller is the interpreter, which fills the claim from the minted principal
(`interp/dbcore.go`), so a request parameter can never reach the claim. But the
foreign has **no way to tell** the interpreter's sealed mint from a second
process that opened the same stdio pipe:

- a second consumer may assert `kind: Admin` (empty `WHERE`) or `now: 0` (skips
  the expiry comparison);
- it may assert any `owner`/`org`;
- the raw `row`/`rows`/`count` verbs carry no scope at all.

That is the honest boundary: **scope enforcement governs callers that speak the
protocol; it does not govern a process that opens the file directly, and it does
not attest the caller.** P6-001 (asserted scope) and P6-002 (raw ops) are the
register names for this. Phase 1 (this pass) makes the boundary visible and
removes the raw blast radius by default; TR-3 closes the asserted-scope class
with a MAC and a foreign-authoritative clock in the attested tier.

## The file is the real boundary: file-readable = full data access

**Anyone who can read the SQLite file has the full table, independent of the
language's scope verbs.** The `WHERE` clause is the authority *behind the pipe*;
the in-memory re-filter is a belt. A process with filesystem access needs no
foreign at all.

The honest statement is conjunctive:

> The file is the boundary AND the foreign trusts its caller.

Neither half alone is true. Documenting only the scope verbs overclaims; claiming
the language proves the data is safe overclaims worse. Deployment confinement
(file mode/owner, Landlock, separate uid/container) is what keeps the file
boundary real; TR-3's attestation is what eventually narrows the caller trust.

## The tier preamble contract (loud, always)

`belay serve` prints the data tier in its unconditional startup banner; `belay
run` prints it whenever a data foreign or grants are in play; `check`/`proof`
print it when the tier is attested or `BELAY_GRANTS` is set. The tier is the
world's declared `deployment:` (TR-5), not ambient environment state.
`--deployment` / `BELAY_DEPLOYMENT` (and the foreign's `BELAY_DB_TIER`) are
overrides that print a loud mismatch warning when they contradict the world.

```text
  data tier: trusted-consumer local (world local: declared local; unattested v1; keyless) — the file is the boundary
  data tier: attested (world apsis: declared shared; key: supervisor-fd; tier shared; scope/v3 MAC verified, foreign clock authoritative)
```

The operator therefore always sees which boundary is in force, where the tier
came from, and in an attested tier the effective key SOURCE (never material).
The line is not conditional on a governed flag: running the process is the
consent act.
**The downgrade rule:** a v1/unkeyed claim is accepted only in a declared
`local` tier; in `ci`/`shared` it is refused with `E_SCOPE`, not accepted with a
warning. An attested tier with no key is `E_DEPLOYMENT` at startup (attestation
required, no element), and the foreign refuses to start rather than run
unverified. A *configured* key source that is weak or refused is `E_KEY`.

## Deployment matrix and tier source (TR-5)

| Deployment | Tier | What it buys | Residual |
|---|---|---|---|
| Local single-user (gym, laptop; agent and user same uid) | `local` — declared in the world or the default | honest document-and-confine claim; no key ceremony; the file boundary is the user's own uid | any process as the user reads the file; the grant is plain but the user is the grantor |
| CI / ephemeral runner | `ci` — attested | a second consumer cannot assert `Admin`/`now:0`; a forged env grant fails; tamper-evident scope/grant | a compromised supervisor; a malicious dependency inside the job |
| Multi-tenant server / shared host | `shared` — attested | scope totality at the seam plus OS confinement (separate uid, ACL, `ptrace_scope`, Landlock) | provider predicate bugs; OS confinement gaps; a root/owner compromise |

**Tier-source precedence.** The world declaration is primary. An explicit
`--deployment` (flag) wins over `BELAY_DEPLOYMENT` (env), and either wins over
the world **only with a printed warning**: the world is operator-owned, so a
contradiction is deliberate, never silent. An undeclared world is the local gym
default. An unknown declared tier is `E_DEPLOYMENT` at check.

**Door matrix.**

| Door | Tier line | Notes |
|---|---|---|
| `check` | when attested or `BELAY_GRANTS` set | accepts `--deployment`/`--key-fd`/`--key-mount` |
| `proof` | when attested or `BELAY_GRANTS` set | world-independent; the first declared deployment world supplies the tier |
| `run` | when a data foreign or grants are in play (always when attested) | the data child gets `BELAY_DB_TIER` from the same choice |
| `serve` | always, in the startup banner | the listener is the deployment act |
| `test` | inherited from the doors it invokes | one tier across corpus check/proof/run |
| `build` | **not a data door** | the C backend accepts no foreigns, so there is no scope/grant claim to attest |

## `E_DEPLOYMENT` (TR-5)

The specific "attestation required but no key/claim" refusal is its own code. It
names the tier, the missing element, and the next move (provision the key by
supervisor fd or read-only mount, or declare `deployment: local` if that is the
truth).

| Trigger | Code |
|---|---|
| attested world with no configured key source | `E_DEPLOYMENT` |
| signed `BELAY_GRANTS` token with no verifier key | `E_DEPLOYMENT` |
| plain (unkeyed) `BELAY_GRANTS` token in `ci`/`shared` | `E_DEPLOYMENT` |
| unknown `deployment:` value in a world | `E_DEPLOYMENT` |
| configured key source that is weak/refused/agent-writable | `E_KEY` |
| malformed, forged, or expired token; policy-file matter | `E_POLICY` |
| bad/garbled scope claim at the foreign | `E_SCOPE` |

## The attested tier (TR-3, wire v3)

Declaring `ci` or `shared` switches the scoped wire to v3:

- The interpreter signs a `scope/v3` claim (`kind`, `owner`, `org`, `table`,
  `write`, `expires_at`, `scope_id`) with the TR-2 key and sends it with
  `version: 3` and a `mac`. **No `now` is on the wire.**
- **Org tenancy rides the claim (the storage-generalization rename).** The
  claim carries `org` beside `owner` — the tenancy columns are
  `id`/`owner`/`org`/`created_at` on every table, and an `Org`-kind claim
  filters `org = ?` while an `Owner` claim filters `owner = ?`; the MAC covers
  the org exactly as it covers the owner, so a cross-tenant `org` cannot be
  asserted by a pipe consumer any more than an `owner` can.
- **The table selector is MAC-bound (risk register (b), made structural).** A
  v3 claim is minted for ONE declared table and the selector is INSIDE the MAC
  input: the child rebuilds the verified claim with exactly the request's
  `Table` before building any predicate. Replaying the same token against
  another table — declared or not — fails verification before any SQL; a token
  minted for an undeclared name verifies fine but the declared-name allowlist
  refuses it before any SQL. The declare op's metadata rides the same MAC'd op
  stream. Pinned by `cmd/belay-db/main_test.go`'s `TestSelectorMACBinding`.
- The foreign recomputes the canonical bytes, verifies the MAC in constant time,
  and only then builds the `WHERE`. A bad MAC is a refusal; there is no fallback
  to unverified fields.
- **The foreign's clock is authoritative**: `expires_at` is compared against the
  foreign's own clock (a test-only `--clock-ms` pins it at process start; a
  caller can never supply it per request).
- A v3 claim carrying a caller `now` is refused, so `now:0` resurrection is
  structurally absent. A v1 claim is refused outside `local` (`E_SCOPE`).
- Raw `row`/`rows`/`count` are **absent** from the attested wire even with
  `--admin`: the admin switch is a local trusted-consumer configuration, not
  attestation (Q16).
- The key arrives from the TR-2 ladder (supervisor fd / read-only mount /
  keyring; `BELAY_KEY` is local-only). The interpreter forwards it to the child
  over fd 3. A missing key is `E_DEPLOYMENT` (attestation required, no element),
  fail-closed at both ends; a configured-but-refused source is `E_KEY`.
The second-consumer proofs live in `cmd/belay-db/main_test.go`
(`TestAttestedScopeVerification`, `TestAttestedNoKeyFailsClosed`,
`TestLocalKeylessV1`) and `interp/dbcore_test.go`
(`TestSQLiteAttestedScope`): an asserted `Admin`/wrong-key claim, a claim with a
caller clock, and a v1 claim in `shared` are all refused; the valid v3 claim
reads exactly the scoped rows.

## The signed grant (TR-4)

The per-run grant transport (`BELAY_GRANTS`) now carries a signed `grant/v1`
claim. The checker reconstructs `{capability, scope, expires_at, source,
grant_id}`, verifies the MAC with the same deployment master key the scope uses
(the mandatory `grant/v1` domain label keeps the two claims apart), and only
then lets the token grant. The signed `source` and `grant_id` are printed in the
run preamble (`… grant_id g-0001, signed by supervisor-fd`), never key material.

| Grant path | Behavior | Verifier |
|---|---|---|
| Signed `grant/v1` MAC (attested tier) | verified before it grants; forged, wrong-key, cross-domain, or missing-`grant_id` token is **absent** with `E_POLICY` | `check.ParseGrantTokensWithConfig` |
| Signed `grant/v1` MAC (local with a configured key) | verified; the scope wire stays v1/unattested | `check.ParseGrantTokensWithConfig` |
| Plain v1 token, no MAC | **local tier only**; `ci`/`shared` refuse it with `E_DEPLOYMENT` (the symmetric downgrade rule) | `check.ParseGrantTokensWithConfig` |
| Standing `.belay-policy` grant | unchanged: the operator's wildcard (the "don't ask again" tier), not scope-qualified | `check.Policy.Covers` |

A signed token's scope still goes through the TR-1 structural matcher
(normalized exact equality, no substring, no per-run `*`): signing does not
revive the spelling heuristic. One master key plus the domain label is the v1
choice; independent derived subkeys are the fallback for a deployment that
cannot share the master. **The agent can request authority, never grant it, and
now cannot forge it either.**

## The `--admin` decision (Q16, ratified)

**`--admin` (equivalently `BELAY_DB_ADMIN=1`) is the permanent local
trusted-consumer switch, and it is NOT sufficient in an attested tier.**

- It is **process configuration set by the supervisor**, not a caller-settable
  scope field. That is a better shape: a second consumer cannot turn it on from
  the wire, and the interpreter owns the child's environment (it passes
  `BELAY_DB_ADMIN=1`, because the Landlock shim drops argv).
- It makes the unscoped `row`/`rows`/`count` surface **explicit**, not secret.
  Without it, those ops are a loud protocol error; the scoped `*_for` verbs stay
  available.
- It is **not attestation**. A second consumer that can start the binary with
  the flag (or set the variable) gets the raw surface. In `ci`/`shared` tiers
  the raw ops must be **absent**; TR-3 removes them from the attested wire
  rather than trusting a flag.

Full Q16 answer: see `.redteam/trust-arc-design.md` §6 Q16.

## P6-B2 mechanics verified and adopted

TR-1 verifies the mechanical batch rather than rebuilding it:

| Mechanism | Behavior | Pinned by |
|---|---|---|
| Raw-op gate | `row`/`rows`/`count` refused without `--admin`/`BELAY_DB_ADMIN=1`; scoped verbs unaffected | `TestRawOpsRequireAdmin`, `TestRawOpsAdminEnvOptIn` |
| Exact-one-pointer codec | a multi-pointer or zero-pointer tagged value is a protocol error at unmarshal, never a lossy decode | `TestWireValueCodecRejectsMultiAndZeroPointer`, `TestDBWireValueExactOnePointer` |
| Frame discipline | one accepted frame ≤ 1 MiB; an oversized frame is answered and the child keeps serving | `TestOversizedFrameKeepsChildAlive` |
| `update_for` merge | named fields overlay the stored row; unnamed fields are preserved (never whole-row replace) | `TestUpdateForMergesPartialRow` |
| Path confinement | a `--db-path` outside every declared root is `E_FS_CONFINE` before spawn | `TestResolveDBPath`, `cmd/belay/run_db_test.go`, `cmd/belay/serve_db_test.go`, `cmd/belay/serve_project_db_test.go` |

## Second-consumer threat and its fixtures

A second consumer with stdio access but **without** the admin opt-in is refused
the raw surface (`TestRawOpsRequireAdmin`, `TestRawOpsAdminEnvOptIn`). A second
consumer with **file** access is inside the boundary by construction: that is
the documented trusted-consumer claim, and the confinement checklist below is
the only guard. The fixtures encode this tier's expected result — refusal for
the unkeyed raw surface, not a universal claim that the data is safe.

## Deployment confinement checklist

- [ ] Database file mode `0600` (or the narrowest ACL), owned by the uid that
      runs `belay-db`/`belay serve`; never group/world-readable.
- [ ] Containing directory not world-readable or world-writable (no
      `/tmp`-style shared parent for real data).
- [ ] `--db-path` resolves beneath a declared `fs_root` in a project world; the
      demo world's absolute-path affordance is a test surface, not a deployment
      default.
- [ ] Serve self-applies Landlock (fs read/write only beneath the declared
      roots + the db file; bind-port rule on ABI ≥ 4). Read the startup
      `confinement:` line; a degraded ABI is printed, never hidden.
- [ ] Run the server/foreign under a separate uid or container from the agent
      when the host is shared; keep `ptrace_scope` restrictive.
- [ ] Do not expose the file over NFS/shared storage that other tenants can read.
- [ ] Trust the file, not the pipe: a pipe reader can usually read the file too.
      A response MAC is out of scope (TR-3 question Q9).
- [ ] **Attested tiers (`ci`/`shared`) only:** provision the key off the
      agent-writable path (supervisor fd 3 via `--key-fd`, or a read-only
      `0400` secret mount); never `BELAY_KEY` and never a file in the workspace.
      Declare `--deployment ci|shared`; a missing key is `E_DEPLOYMENT`, a v1
      claim is refused, and the preamble names the effective key source.
- [ ] **Attested tiers only:** do not rely on `--admin`; raw `row`/`rows`/`count`
      are absent from the attested wire. A second consumer that opens the pipe
      without the key cannot forge an `Admin`, a wrong-tenant owner, or `now:0`.
- [ ] **Attested tiers only:** `BELAY_GRANTS` tokens are signed (`grant_id` +
      `mac`); a plain token is local-only. A forged/expired/wrong-key token is
      absent with `E_POLICY`, so the run preamble shows `signed by <source>` and
      the checker never falls back to unauthenticated fields.

## What this audit does not cover

- The foreign's code correctness beyond the audited source and its hash pin.
- The SQL predicate beyond the audited parameterized forms.
- OS confinement correctness (Landlock ABI behavior, container policy): the
  deployment owns it; the banner reports the effective tier.
- A pipe MITM (if it can read the pipe it can read the file), a compromised
  supervisor, a malicious provider, or a caller that supplies its own key
  (TR-2/TR-3's key-provenance crux).

## The attestation status (TR-4 landed)

TR-3 attached the audited primitive to the data wire: a canonical scope claim,
HMAC-SHA256 with `scope/v3` domain separation, a key from a supervisor fd or a
read-only secret mount, a foreign-authoritative clock (`now` leaves the v3
wire), and the downgrade rule (v1 only in a declared `local` tier). In the
attested tier the raw `row`/`rows`/`count` surface is absent.

TR-4 signs the second claim: `BELAY_GRANTS` carries a `grant/v1` MAC under the
same master key, verified by the checker before the token grants. A plain token
is accepted only in `local`; `ci`/`shared` refuse it, and a forged, expired, or
wrong-key token is absent with `E_POLICY`. The claim's wording stays the same on
purpose: **the file is the boundary AND the foreign trusts its caller** —
attestation narrows the second half, it does not make the file boundary
disappear.

## TR-5 status: the deployment matrix and the honesty pass

The trust arc is complete through its declared scope. **Local =
document-and-confine; attested tiers = verified claims.**

- The tier is a **declared world property** (`deployment: local | ci | shared`),
  validated at check; flags/env are loud overrides. Every data door prints the
  tier and its source (see the door matrix above).
- **`E_DEPLOYMENT`** makes "attestation required but no key/claim" a first-class
  refusal with A1 next moves. It is distinct from `E_POLICY` (policy-file/token
  shape), `E_KEY` (a configured source that failed), and `E_SCOPE` (a bad claim
  at the foreign).
- The pass-6 closure set is pinned: forged grant absent, asserted
  `Admin`/`now:0`/wrong-tenant scope refused, plain token in `shared` refused,
  shared-with-no-key `E_DEPLOYMENT`, raw ops absent from the attested wire.
  Tests: `cmd/belay/tr5_test.go`, `check/grants_signed_test.go`,
  `interp/dbcore_test.go`, `cmd/belay-db/main_test.go`.
- **The residual is unchanged and named:** one master key plus mandatory domain
  labels (`grant/v1`, `scope/v3`) in v1, with independent derived subkeys as the
  documented fallback for a deployment that cannot share the master. The SQLite
  file remains the confidentiality boundary; a compromised supervisor, a pipe
  MITM, or a malicious dependency is outside what the claim proves.

**Named future item:** `belay doctor` — a local, plain-language readiness report
that checks file modes (`0600`/owner), root confinement, and key presence per
tier. It is the mechanical companion to this audit doc and is deliberately not
implemented in TR-5.
