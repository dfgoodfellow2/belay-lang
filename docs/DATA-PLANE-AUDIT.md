# Auditing the data plane (`go.sqlite` / `belay-db`)

> **Trusted-consumer local tier in this repository.** The data foreign is a
> **trusted consumer**: it trusts the scope its caller (the interpreter) hands
> it. The language's scope guarantee stops at the stdio pipe. This document
> states that boundary plainly, records the `--admin` decision (trust-arc Q16),
> and gives the deployment the checklist that makes "scoped reads" true for an
> untrusted local process. Attestation (a MAC-bound scope claim and a signed
> grant) is **not on the wire**; it is trust-arc TR-3, the ratified hybrid's
> phase 2. TR-2 landed the audited primitive behind it (`authcore/claim.go`,
> `authcore/signkey.go`: canonical TLV claims, HMAC-SHA256 with `grant/v1` /
> `scope/v1` domain separation, and a fail-closed key-provenance ladder) with
> no wire consumer; TR-3/TR-4 attach it.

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
| `interp/rowstore.go` | The `RowStore` seam and its scope semantics (admin/owner/school, write bit, expiry, anti-oracle) |
| `interp/scratchdb.go` | The deterministic reference implementation; same scope semantics, no file |
| `interp/selfconfine_linux.go` | Serve's self-applied Landlock ruleset (declared roots + db file) |
| `testdata` / `cmd/belay/*_db_test.go` | Served-path and confinement fixtures |

The foreign **returns rows, never identity or authority**. The scope is a plain
`{kind, owner, school, write, expires_at, now}` record; the foreign builds a
parameterized `WHERE` from it and never sees a `Principal` or a `DbScope`. SQL
text is never built from program data: every value crosses as a bind parameter.

## What the foreign trusts (its caller)

The foreign trusts **its caller** for the scope claim. In the served/local path
the caller is the interpreter, which fills the claim from the minted principal
(`interp/dbcore.go`), so a request parameter can never reach the claim. But the
foreign has **no way to tell** the interpreter's sealed mint from a second
process that opened the same stdio pipe:

- a second consumer may assert `kind: Admin` (empty `WHERE`) or `now: 0` (skips
  the expiry comparison);
- it may assert any `owner`/`school`;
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

`belay serve` prints the data tier in its unconditional startup banner, and
`belay run` prints it whenever a data foreign is mapped:

```text
  data tier: trusted-consumer local (attestation not present — trust-arc TR-3)
```

The operator therefore always sees which boundary is in force. The line is not
conditional on a governed flag: running the process is the consent act. A future
attested tier changes this line (and TR-3's downgrade rule refuses a v1/unkeyed
claim outside `local`); until then there is exactly one honest tier, and the
line names it.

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

## What this audit does not cover

- The foreign's code correctness beyond the audited source and its hash pin.
- The SQL predicate beyond the audited parameterized forms.
- OS confinement correctness (Landlock ABI behavior, container policy): the
  deployment owns it; the banner reports the effective tier.
- A pipe MITM (if it can read the pipe it can read the file), a compromised
  supervisor, a malicious provider, or a caller that supplies its own key
  (TR-2/TR-3's key-provenance crux).

## The attestation fork (TR-3 pointer)

The ratified hybrid is **phase 1 = document-and-confine** (this pass) and
**phase 2 = attestation** (trust-arc TR-2/TR-3): a canonical scope claim,
HMAC-SHA256 with domain separation, a key from a supervisor-provided fd or a
read-only secret mount, a foreign-authoritative clock (`now` leaves the wire),
and a signed grant. In the attested tier the raw `row`/`rows`/`count` surface is
removed, and a v1/unkeyed claim is refused outside a declared `local` tier. The
claim's wording stays the same on purpose: **the file is the boundary AND the
foreign trusts its caller** — attestation narrows the second half, it does not
make the file boundary disappear.
