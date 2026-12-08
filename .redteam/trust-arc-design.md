# The Trust Arc — attesting grants and scopes

> **STATUS: DRAFT — NOT APPROVED.** Design note only, written 2026-11-30. No repository change; no code has been generated from this note. Per the pass-6 ruling, this arc **opens with this note**: the lead and user ratify the fork in §3/§6 before any batch starts.

**Recon date 2026-11-30 against pin 646a728; working tree moving (P6-B1/B2 in flight) — line numbers are pin-referenced.**

**Status:** DRAFT — NOT APPROVED (design note, 2026-11-30).
**Repo:** `~/Projects/Personal/belay` @ `646a728` (the pass-6 register pin), read-only recon; the working tree already carried unrelated post-audit repairs and was not touched.
**Vault:** `topics/programming/security-first-agent-first-language-design.md` — sessions 92–96 (system-signed environment grants; the class × door × exit matrix; M42's grant transport; the RUN arc and the sealed-data principle), plus session 86 (the AuthCore seam) and session 87 (policies provable, mechanisms auditable).
**Inputs:** `.redteam/pass6/pass6-a-consolidated.md` (Lane B: P6-001, P6-002, P6-009, P6-010); `check/grants.go`; `cmd/belay-db/main.go`; `interp/dbcore.go`; `authcore/session.go` (read-only).
**Deliverable owner:** implementation-specialist. **Decision owner:** the lead + user.
**Scope:** the two Lane-B gaps (the data foreign trusts its caller; the scope is asserted, not attested) and the unsigned `BELAY_GRANTS` transport. The central fork is **trusted-consumer boundary (document + confine)** vs **attestation (MAC-bind the scope claim and the grant to a per-process secret)**. This note analyzes both, recommends a two-phase hybrid, and poses the ratification questions. **Not in scope:** the session/CSRF design (landed), the HTTP transport (landed), TLS/public bind, a full service mesh, third-party-caveat discharge, and a policy DSL.

---

## 0. The frame in one page

**Two gaps, one primitive.** The language proves scope totality *inside* the process: `DbScope` cannot be widened, a miss is anti-oracle, and the sealed mint is harness-only. But the data plane is a **second process** (`cmd/belay-db`) that trusts the scope it is handed, and the grant transport (`BELAY_GRANTS`) is **unsigned JSON in the environment**. Both are the same failure: *authority is asserted, not attested*. The pass-6 register records the first as the Lane-B family:

- **P6-001 (High):** the foreign trusts `{kind, owner, school, expires_at, now}` from its caller; a second consumer asserts `Admin` or `now: 0` to resurrect an expired scope.
- **P6-002 (High):** raw `row`/`rows`/`count` carry no scope at all; any second consumer can dump the whole table.
- **P6-009 (Medium, doc):** the SQLite file is the real confidentiality boundary and nothing says so.
- **P6-010 (Medium, second consumer):** `update_for` whole-row replace clobbers fields the caller did not name.

The served path held end-to-end (B2 drove `belay serve`: `s1 -> s2` row = `404 LookupError.missing`, count scoped to 4), so the severity is **High at the boundary, contingent on crossing it**. That contingency is exactly what this arc must decide: is the boundary a **documented, confined trusted consumer**, or an **attested** one?

**The grant gap.** `BELAY_GRANTS` is deliberately dumb: `{capability, scope, expires_at, source}`, read from the run environment, fail-closed on malformed/expired tokens. Its own comment says **"v1 transport is UNSIGNED; the signing service is a follow-up module arc (the authcore pattern)"** [1]. The authority source is therefore "the environment" — and the agent may be able to set the environment. Worse, the scope match is a **case-insensitive bidirectional substring** (`strings.Contains(want, got) || strings.Contains(got, want)`), and `*` is a wildcard [1]. That is a trust decision bound to **spelling**, which S2 forbids outright [2]. This is a live S2 violation independent of the fork.

**The crux, stated before the survey.** Attestation only helps if the **key is outside the agent's reach**. A MAC whose key sits in the same environment the agent can write is a speed bump, not a boundary. So the real fork is not "MAC or no MAC"; it is **"can the deployment provide a secret the agent cannot read, and is the user willing to make that a requirement for the shared/CI tiers?"** If yes, the authcore primitive is the right mechanism. If no, the honest answer is the documented trusted-consumer boundary, and the claim must be stated that way.

**The recommendation.** A **two-phase hybrid**, not an either/or:

- **Phase 1 (TR-1): make the boundary true and visible.** Scoped-only wire by default (the in-flight P6-B2 batch gates the raw `row`/`rows`/`count` behind `--admin`; the attested tier removes them), the second-consumer fixture, the "file is the trust boundary" audit doc, the confinement checklist, the S2 scope-match fix (structural, not substring), and the `update_for` merge (landing in P6-B2). No key, no wire MAC. This closes the mechanical and doc half of P6-001/002/009/010 and stops the false claim.
- **Phase 2 (TR-2..TR-4): attest the two claims with the same primitive.** Canonical claim + HMAC-SHA256, domain-separated for **grant** and **scope**, key from a supervisor-provided fd/keyring (never the agent-writable environment). The scope wire drops the caller-supplied `now` and makes the foreign clock authoritative; the grant token becomes a signed claim. This closes the "asserted `Admin`/`now:0`" class and the unsigned-grant class *where the key provenance holds*.

**What the arc does not prove.** The foreign's code (audited, hash-pinned), the SQL predicate (audited), the OS confinement (deployment), or that a key holder is the intended process beyond what the key distribution guarantees. The guarantee is "a party without the key cannot change the claim"; the audit and the deployment own the rest.

---

## 1. The two gaps, precisely

### 1.1 The Lane-B family: the foreign trusts its caller

The wire scope is a plain struct:

```go
type dbWireScope struct {
    Kind      string `json:"kind"`
    Owner     string `json:"owner,omitempty"`
    School    string `json:"school,omitempty"`
    Write     bool   `json:"write,omitempty"`
    ExpiresAt int64  `json:"expires_at,omitempty"`
    Now       int64  `json:"now,omitempty"`
}
```

The interpreter fills it from the minted principal (`Kind: sv.Scope`, `Owner: sv.User`, `School: sv.School`, `ExpiresAt`, `Now: nowMillis`) [3]. The foreign then builds its `WHERE` **from those fields alone**:

```go
func scopeWhere(sc *wireScope) (where string, args []any, live bool) {
    if sc == nil { return "", nil, false }
    if sc.ExpiresAt > 0 && sc.Now > sc.ExpiresAt { return "", nil, false }
    switch sc.Kind {
    case "Admin":   return "", nil, true        // no predicate
    case "Student": return "owner = ?", []any{sc.Owner}, true
    case "School":  return "school = ?", []any{sc.School}, true
    }
    return "", nil, false
}
```

`rowVisible` is a "belt" re-check of the returned row's owner/school, and `Admin` returns true for everything [3]. The foreign has **no way to tell** whether the caller is the interpreter's sealed mint or a second process that opened the same stdio pipe. That is P6-001 in one function:

- **Assert `Kind: "Admin"`** → `WHERE` is empty → everything visible.
- **Assert `Now: 0`** → the expiry comparison is skipped → an expired scope is live again.
- **Assert `Owner`/`School`** → any tenant's rows.

The raw ops are worse because they do not even carry a scope: `case "row": queryOne(db, "id = ?", ...)`, `case "rows": queryMany(db, "", nil)`, `case "count": queryCount(db, "", nil)` [3]. Any second consumer can dump the table with no scope field to forge. That is P6-002.

`update_for` reads the request's `Row` and replaces the stored row; a partial row drops the unnamed fields (P6-010) [3][4]. The interpreter path sends the full row, so a Belay program cannot clobber; a raw/second consumer can.

**Reconciliation with the in-flight repair batch (2026-11-30).** The facts above are the `646a728` baseline. A concurrent pass-6 repair batch is landing the mechanical half: commit `0db6e77` is P6-B1 (the serve adapter), and P6-B2 (the data plane) is in flight. The working tree observed at recon already gates the raw `row`/`rows`/`count` ops behind `--admin`/`BELAY_DB_ADMIN=1`, enforces an exactly-one-pointer codec on the wire value, adds length-bounded frame discipline, and changes `update_for` to merge named fields instead of replacing the row. TR-1 must **verify and adopt** these, not rebuild them; its remaining scope is the boundary doc, the S2 grant-scope structural-match fix, the second-consumer fixtures, the loud tier preamble, and the `--admin`-gate decision (§5/TR-1).

**The file is the real boundary.** The SQLite file is protected only by filesystem permissions and the serve process's Landlock (declared roots + db file). A process that can read the file needs no foreign at all. The `GRAMMAR` does not currently say this in the data-plane section; P6-009 is that documentation gap.

### 1.2 The unsigned grant transport

```go
// check/grants.go
// v1 transport is UNSIGNED; the signing service is a follow-up module arc
// (the authcore pattern).
const GrantEnvVar = "BELAY_GRANTS"

type GrantToken struct {
    Capability string `json:"capability"`
    Scope      string `json:"scope"`
    ExpiresAt  int64  `json:"expires_at"`
    Source     string `json:"source"`
}
```

The checker parses it, drops malformed/expired tokens with an `E_POLICY`, and merges the rest into the policy [1]. Three facts matter:

1. **No MAC.** Whoever sets the environment can grant any capability/scope, including `trusted foreign`, `--fs-real`, and `--foreign-env`. The signature story from session 92 ("system-signed, environment-injected grant") is not implemented; the env is transport, not authority.
2. **Scope matching is spelling.** `grantScopeMatch` lowercases and does a **bidirectional substring** match; `*` or empty is a wildcard [1]. A token for `data` matches a need `world local: data/`; a token for `local` also matches it; and the reverse direction means a broader need can match a narrower token. This is exactly "trust by spelling" (S2) [2].
3. **The standing tier is an unbounded grant.** `Policy.Covers` returns true for any scope when `p.Grants[capability]` is set [1]; the `.belay-policy` line is not scope-qualified. In local single-user use that is acceptable; in a shared/CI tier it is a wildcard.

The grant is verified **in the same process as the agent** (the checker). A MAC there only helps if the key is not readable by the agent. That is the crux again, and it is why §3.3 is the load-bearing section.

### 1.3 What already holds (so the arc does not over-claim)

- The served path's principal preflight never lets a request param reach foreign scope; the interpreter's `scopeToWire` always sets `Now = nowMillis` [5].
- The anti-oracle miss, the write bit, and expiry are implemented at the interpreter/foreign boundary.
- The session token is already HMAC-SHA256 (`authcore/session.go`), constant-time compared, with a ≥32-byte key, a versioned payload, and a 60-second skew [6].
- The data foreign is hash-pinned and path-confined; serve self-applies Landlock [7].
- **In-flight mechanical repairs.** The P6-B2 batch (commit `0db6e77` is P6-B1; B2 in flight) gates the raw ops behind `--admin`/`BELAY_DB_ADMIN=1`, tightens the codec to exactly one pointer, bounds frames, and merges `update_for`. Once landed, these close P6-002's mechanical surface, P6-010's clobber, and P6-008/P6-013 (frame/codec); the boundary doc, the S2 grant-scope fix, the second-consumer fixtures, and the attestation fork remain this arc's work.

So the arc is not "the data plane is broken." It is "the data plane's *stated claim* is stronger than its boundary, and the grant transport is unsigned." That distinction drives the severity and the fix order.

---

## 2. Best-in-class survey

The survey question: *how do real systems make a claim about authority trustworthy across a process boundary, what does each mechanism actually prove, and which one should Belay copy?* The design borrows mechanisms, not slogans.

### 2.1 The authcore HMAC token pattern (already in-repo)

The repo already has the primitive. `authcore/session.go` mints:

```text
v1.<base64url(payload)>.<base64url(hmac-sha256(key, "v1."+payload))>
```

The payload is a `Claims` record (`sub`, `role`, `scope`, `iat`, `exp`, `jti`); the key is per-deployment from `BELAY_AUTH_KEY`; `LoadKey` refuses anything under 32 bytes ("a short HMAC key is a misconfiguration, not a choice"); validation uses `hmac.Equal` and a bounded clock skew; the key never appears in a log, an error, or the evidence record [6]. CSRF tokens are a second, domain-separated HMAC from the same store [6].

**What it proves.** Integrity and authenticity *to a holder of the key*: the payload was produced by someone with the key and has not been altered. **What it cannot prove.** Freshness beyond the TTL/skew (replay inside the window), or that the key holder is the intended process (key distribution is the trust root), or that the payload's semantics are the right policy.

**What Belay takes.** The exact wire shape, the key hygiene, the versioned payload, the constant-time compare, and the domain-separation discipline. This is the same primitive for both consumers: a **signed grant** and a **MAC'd scope** are the same construction with different payloads and different domain labels. Reusing it is the primitive-reuse rule, not a new mechanism [8].

### 2.2 mTLS and workload identity (SPIFFE/SPIRE, service mesh)

A service mesh gives each workload a cryptographic identity — in SPIFFE terms, an SVID (an X.509 certificate for a SPIFFE ID) issued by a control plane after **node attestation** and **workload attestation** (namespace, service account, pod labels, image digest), short-lived and rotated; mTLS authenticates both ends, and policy binds to the identity rather than to an IP or a name [9][10]. This is the strongest model in the survey: the identity is **issued by the environment**, not asserted on the wire, and the attestation can cover the artifact that runs (the image digest), not just its declaration.

**What it proves.** The peer is a workload with a specific identity, as attested by the control plane, and it holds the private key. It does not prove the workload's code is correct; it proves *which* code is talking (when attestation covers the digest).

**What maps to Belay.** The db foreign is a workload. A per-process secret (or an SVID) provisioned by the supervisor is the root; the foreign verifies the peer's MAC. A full SPIFFE integration is deployment work, not language core; what Belay steals is the **provenance rule**: identity is issued by the environment, short-lived, rotated, and never asserted by the caller.

**What Belay rejects.** A mesh dependency in the language. Belay's own deployment story is Linux-first, container-portable later; requiring SPIRE to run the demo would violate the "sandboxed gym is the default" position.

### 2.3 HMAC request signing (AWS SigV4)

SigV4 canonicalizes the request (method, URI, query, canonical headers, signed headers, payload hash), builds a string to sign (algorithm, timestamp, credential scope, hash of the canonical request), derives a signing key by an HMAC chain from the secret (date → region → service → `aws4_request`), and signs [11]. The server recomputes; a timestamp bounds replay; the credential scope is a **derived** restriction (a key for one service/region does not sign another). The whole design rests on **canonicalization**: if two implementations canonicalize differently, signatures disagree; if the canonical form is ambiguous, an attacker can move a byte between fields.

**What it proves.** The request was signed by a holder of the secret and the canonical content was not altered; the timestamp bounds the replay window. **What it cannot prove.** That the secret holder is authorized for the *semantic* action (that is policy), or that the clock is honest.

**What Belay takes.** Canonicalization discipline (bind to content, not spelling — S2), the credential-scope idea (a grant can be scoped by capability/scope/expiry as signed fields), the timestamp + skew, and the constant-time compare. **The warning:** do not hand-roll JSON canonicalization. Go's `encoding/json` map ordering is stable for structs but not a contract for arbitrary maps; a TLV encoder with a fixed field order, or a struct with explicit length-prefixed fields, is the safe form. This is a real bug class, and the note makes the encoder part of the audited core, not app code.

### 2.4 Capability tokens and macaroons

A macaroon is a root-key MAC over an identifier, extended by **caveats**: any holder can append a caveat, which attenuates the token (restricts when/where/by whom/for what); verification recomputes the HMAC chain and checks each caveat; third-party caveats are discharged by another service [12][13]. Attenuation is **monotone**: adding a caveat can only narrow; removing one requires the root key. This is the closest formal match to Belay's `DbScope` story.

**What it proves.** The token was minted by the root-key holder and every caveat was added by some holder of the chain (not necessarily *who*); the token cannot be widened without the root key. **What it cannot prove.** That a caveat's predicate is the right policy, or the identity of the attenuator (without signed caveats).

**What Belay takes.** The **attenuation** shape for a scope claim: a derived scope is a narrow claim; `narrow()` appends a restriction; the MAC chain makes the narrowing tamper-evident. **What Belay rejects in v1.** Third-party caveats (a discharge protocol is a separate arc), and the "any holder can attenuate" model for grants (Belay wants the grant to be issued by the system, not by any holder).

### 2.5 The POSIX trusted boundary (sudo, setuid)

`sudo` and setuid binaries are the oldest trusted-consumer model. The kernel enforces the uid transition (`setuid` semantics: real, effective, saved); the setuid binary is trusted code; `sudoers` documents who may run what; the environment is scrubbed (`env_reset`); the timestamp/TTY model limits replay [14][15]. The boundary is **small, explicit, documented, and enforced by the OS**, and the privilege transition is logged. The model does **not** claim the setuid program is correct; it claims the kernel's check happened, and the program is audited.

**What it proves.** The kernel's uid check and the file's setuid bit; the program runs with the owner's effective uid. **What it cannot prove.** That the program is free of bugs, or that its configuration is right.

**What Belay takes.** The honest documentation model. `belay-db` is the setuid binary; the SQLite file is the protected resource; the deployment must confine it (file mode, owner uid, Landlock, separate container/uid). The doc must say: *a process with stdio or file access owns the data unless attestation is enabled.* **What Belay rejects.** Pretending the language proves the boundary. `sudo` is safe because the program is small and audited and the OS enforces the transition, not because the shell "documents" it.

### 2.6 The decision table

| Model | What it proves | What it cannot prove | Cost | Belay's use |
|---|---|---|---|---|
| authcore HMAC token | integrity/authenticity to a key holder; TTL | freshness beyond TTL; key-holder identity | low (already built) | the primitive for a MAC'd scope and a signed grant |
| mTLS / SPIFFE | peer workload identity, attested by the control plane; rotation | code correctness beyond the attested digest | high (control plane) | the deployment root for the key; not a language dependency |
| SigV4 request signing | signed canonical request; bounded replay | semantic authorization; clock honesty | medium (canonicalization) | canonical claim design; content-not-spelling; timestamp/skew |
| macaroons | minted-by-root-key; monotone attenuation | caveat policy; attenuator identity | low–medium | the scope-attenuation shape; no third-party discharge in v1 |
| POSIX trusted boundary | kernel uid transition; audited small program | program correctness | low | the honest doc/confine model for the file boundary |

---

## 3. The central fork

### 3.1 Option A — the trusted-consumer boundary (document + confine)

**The claim.** `belay-db` is a **trusted consumer**: any process that can talk to it (stdio) or read its file is inside the trust boundary, by construction. The language's scope guarantee stops at the pipe. The docs say so, the wire is scoped-only by default (raw ops gated behind `--admin` in Phase 1; absent in the attested tier), the deployment confines the file and the process, and the second-consumer threat is named.

**What it closes.**
- P6-009: the file-boundary documentation gap.
- The mechanical half of P6-002: raw `row`/`rows`/`count` are not a default capability (the in-flight batch gates them behind `--admin`; the attested tier removes them), so a caller cannot dump the table without an explicit trusted-consumer opt-in.
- P6-010: merge named fields (or reject partial updates) and document replace-vs-merge.

**What it leaves.**
- P6-001: a second consumer can still assert `Admin` or `now: 0`; the scope is still asserted.
- The grant remains unsigned; the env is still authority.
- The claim becomes "the data is as safe as the process boundary," which is honest but weaker than the current docs imply.

**Cost.** Near zero: a wire default change (raw ops gated in Phase 1, absent in Phase 2), docs, a fixture, a merge rule (landing in P6-B2). No key management, no provisioning, no rotation, no wire version.

**Failure mode.** A deployment reads "trusted consumer" as "secure" and runs a second consumer; the doc is the only guard. Mitigate with a loud preamble and a `belay doctor`-style check (future), but the doc is not enforcement.

### 3.2 Option B — attestation (MAC the scope + sign the grant)

**The claim.** The scope claim and the grant are **MAC-bound** to a per-process secret. A party without the secret cannot alter `kind`/`owner`/`school`/`write`/`expires_at` or mint a grant. The foreign verifies the scope MAC and uses its **own clock**; the checker verifies the grant MAC. A second consumer with stdio access but no key can only replay a claim it observed (bounded by expiry) or send garbage (refused).

**What it closes.**
- P6-001: `Admin`/`now:0` assertions fail the MAC; the foreign clock is authoritative.
- The unsigned-grant class: a forged `BELAY_GRANTS` entry fails the MAC.
- The S2 substring/wildcard issue, if the canonical grant binds a structural scope id.

**What it needs.**
- **A key the agent cannot read** (the crux, §3.3).
- A canonical encoder (TLV or fixed-field struct; not hand-rolled JSON).
- Domain separation (`grant/v1` vs `scope/v1`) to prevent cross-protocol confusion.
- A wire version bump and a downgrade policy (v1 accepted only in a declared local tier; refused elsewhere).
- Foreign-clock authority (drop `now` from the wire) and a replay policy (TTL + idempotent ops, or a nonce).
- Key rotation/lifetime (per-process ephemeral for the scope; deployment-long with TTL for grants).

**Cost.** One audited primitive (reuse authcore's shape), a wire bump, a key-provisioning story, tests and vectors, docs. Moderate.

**Failure mode.** **Theater**: a MAC key in `BELAY_GRANTS` or `BELAY_AUTH_KEY` read from the same environment the agent can set. Then the attestation proves only that the attacker can compute HMAC. This is the failure the note must prevent by rule, not by hope.

### 3.3 The crux: key provenance

A MAC is only as strong as the secrecy of its key. The candidate channels, in order of strength:

1. **An inherited file descriptor from the supervisor** (a pipe or a Unix socket passed at spawn). The agent's process can read its own fds, but it cannot *create* the supervisor's key or change what the supervisor wrote. If the agent controls the process that spawns `belay-db`, it can pass its own key — so the supervisor must be outside the agent's control (the deployment/CI runner, not the agent's shell).
2. **An OS keyring / secret service** (Linux Secret Service, macOS Keychain, Windows DPAPI). Good on a workstation; awkward in CI and containers; platform-specific.
3. **A read-only mount outside the workspace** (a file the agent cannot write, e.g. `/run/secrets/...` with the right ownership). Good in containers; the deployment owns the mount.
4. **An environment variable.** Only acceptable if the environment itself is provisioned by the supervisor and the agent cannot write it. In practice an agent that can run a shell can set env for its children; this is the weakest channel and must not be the *only* one.
5. **A file in the workspace.** Never. This is the agent-writable path S2 already forbids.

**The rule the note proposes.** The MAC key arrives by fd (1) or a read-only secret mount (3); the keyring (2) is a platform option; env (4) is allowed only as a *transport for a key the supervisor already holds*, and the deployment matrix marks it as local-only; (5) is refused. If the deployment cannot provide (1)/(2)/(3), Option A is the honest choice for that tier.

### 3.4 Recommendation: a two-phase hybrid

**Phase 1 (A + mechanical) now; Phase 2 (B) gated on the key answer.** This is not fence-sitting; it is the only order that keeps the claim true at every step:

- Phase 1 makes the current claim honest and removes the raw-op blast radius. It is cheap and does not depend on a key decision.
- Phase 2 adds attestation where the deployment can hold a key, and the deployment matrix says which tiers require it. The same primitive serves both claims.
- The arc's **ratification question** is therefore: *does the user commit to the key-provisioning story for CI/shared/multi-tenant (Phase 2), or stop at the documented boundary (Phase 1 only)?* Either is defensible; the design must not silently drift from one to the other.

**What "stop at Phase 1" would mean for the claim.** The attack-taxonomy and README must say: *the data plane is a trusted consumer; a second process with stdio/file access owns the data; the scope protects the served path, not the file.* P6-001/002/009/010 are then documented-and-accepted (with the mechanical raw-op removal), not closed. That is a legitimate decision, and the note gives it a name so it cannot be mistaken for "fixed."

**What "commit to Phase 2" would mean.** A new deployment requirement (key provisioning), a wire version, a CLI/daemon change, an audit-doc section, and a red-team fixture that proves an unkeyed second consumer fails to escalate. The grant becomes a signed artifact; the standing policy tier gets scope-qualified.

---

## 4. The design, made precise (assuming the hybrid)

### 4.1 The scope claim: canonical form and MAC

**The claim fields.** Bind exactly what the foreign uses to build the predicate and decide liveness:

| Field | Type | Why it is bound |
|---|---|---|
| `kind` | enum (`Admin`/`Student`/`School`) | the predicate selector; the escalation target |
| `owner` | atom id (empty for non-student) | the `owner = ?` bind |
| `school` | atom id (empty for non-school) | the `school = ?` bind |
| `write` | bool | the write bit; a read claim must not authorize a write |
| `expires_at` | unix seconds | liveness |
| `scope_id` | the declared scope name (`Student`, `School`, `Admin`) | cross-checks the role→scope derivation; prevents a `kind`/scope mismatch |

`now` is **not** on the wire. The foreign's clock is authoritative. If a test needs a clock, the foreign takes it by injection (a test-only flag or an in-process clock), not from the caller.

**The canonical encoding.** A TLV with a fixed tag order and length-prefixed values, versioned:

```text
scope/v1
kind:Student
owner:s1
school:
write:0
expires_at:1790000000
scope_id:Student
```

The encoder is a small function in the audited core (`authcore` or a sibling), not app code. It rejects a value containing the separator unless length-prefixed; the TLV form avoids the question entirely. The MAC is `HMAC-SHA256(key_scope, canonical_bytes)`, base64url on the wire.

**The wire.**

```json
{ "kind": "Student", "owner": "s1", "school": "", "write": false,
  "expires_at": 1790000000, "scope_id": "Student",
  "mac": "base64url..." }
```

The foreign recomputes the canonical bytes from the fields it received, verifies the MAC in constant time, checks `expires_at` against its own clock, and only then builds the `WHERE`. A bad MAC is a refusal (`E_SCOPE` at the seam / an empty result), never a fallback to the unverified fields. The wire is v2; a v1 message is accepted **only** when the deployment tier is `local` and the preamble says `unattested`.

### 4.2 The grant claim: canonical form and MAC

**The grant fields.** `capability`, `scope`, `expires_at`, `source`, plus a `grant_id` (for logging/idempotence) and the **normalized** capability id (not an alias). The payload:

```text
grant/v1
capability:fs-real
scope:world local: data/
expires_at:1790000000
source:ci
grant_id:...
```

The checker recomputes and verifies; a bad MAC is `E_POLICY` and the token is absent. The `source` is a **signed claim**, not a label; the `grant_id` makes an audit line traceable.

**Scope matching becomes structural.** The token's scope is an exact, normalized scope id (or a declared pattern). The current bidirectional substring is removed. `*` is allowed **only** in the standing `.belay-policy` tier, never in a per-run token, and the preamble prints it. A prefix/glob, if ever needed, is a separate signed field (`scope_prefix`) with its own display, not a substring heuristic. This is the S2 fix: two grants with the same spelling but different content must not match by accident.

**Key separation.** One master secret per deployment, expanded with HKDF into `key_grant` and `key_scope` with distinct labels; alternatively two secrets. Domain labels are mandatory even with separate keys, so a scope MAC can never be replayed as a grant MAC. This is the same domain-separation discipline as the session vs CSRF tokens [6].

### 4.3 Key provenance and lifetime

- **Scope key:** per-process, minted at process start by the supervisor (or read from a per-process fd), dies with the process. Rotation is restart. The interpreter and the foreign must share it; the fd is the clean channel. A per-process key limits the blast radius of a leak and makes replay across runs useless.
- **Grant key:** per-deployment, longer-lived, because grants are issued by the operator/CI and verified by the checker. TTL-only revocation in v1 (as M42 decided) [16]; rotation is a restart or a key-id rollover.
- **Never:** the key in an agent-writable file, in a log, in an error, or in the claim itself. `LoadKey`'s ≥32-byte rule and no-material-in-errors discipline carry over [6].

### 4.4 Verification points and fail-closed rules

| Claim | Verifier | On failure |
|---|---|---|
| Session token | authcore (already) | `AuthError.denied/expired`; 401 |
| Scope MAC | the data foreign | refuse the op; empty result / `E_SCOPE`; never fall back to unverified fields |
| Grant MAC | the checker | `E_POLICY`; the token is absent; the run preamble lists it |
| Deployment tier | the checker/world | `E_DEPLOYMENT` when attestation is required and no key/claim is present |

**The downgrade rule.** If the world declares a tier that requires attestation, a v1 (unattested) scope or grant is refused, not accepted with a warning. A silent downgrade would make the attestation optional in practice. This is rule 10 applied to the trust tier.

### 4.5 The trusted-consumer document (Phase 1 deliverable)

`docs/DATA-PLANE-AUDIT.md` (new; the authcore audit is the template [17]) states, in plain terms:

- **What the foreign trusts:** the caller's scope claim (Phases 1) / the MAC'd claim (Phase 2); the stdio channel; the SQL driver.
- **What the file is:** the confidentiality boundary; the SQL `WHERE` is the authority; the in-memory filter is a belt.
- **The second-consumer threat:** a process with stdio or file access owns the data unless attestation is enabled.
- **The confinement checklist:** file mode `0600` (or the narrowest ACL), owner uid, directory not world-readable, Landlock/container/separate uid, no `--db-path` outside declared roots, no world-writable parent.
- **The claim per tier:** local = documented trusted consumer; CI/shared/multi-tenant = attested; the matrix is repeated here.
- **What is not covered:** a pipe MITM (if it can read the pipe it can read the file), a compromised key, a malicious provider.

This doc is not a language gate; it is the audit surface the deployment reads. A future `belay doctor` can check the mechanical parts (file mode, root, key presence).

### 4.6 The deployment matrix

| Deployment | Threat | Minimum tier | What it buys | Residual risk |
|---|---|---|---|---|
| **Local single-user** (agent and user same uid, laptop) | the agent can read/write its own files; the user is the only principal | **A**: document + scoped-only wire + `0600` + loud preamble | honest claim; no key ceremony; the file boundary is the user's own uid | any process as the user reads the file; the grant is unsigned but the user is the grantor |
| **CI / ephemeral runner** (agent-generated code executes; shared cache) | another job/agent on the host; env injection; shared cache | **B**: MAC'd scope + signed grant; key by supervisor fd; separate uid/container | a second consumer cannot assert `Admin`/`now:0`; a forged env grant fails; tamper-evident scope | a compromised supervisor; a malicious dependency inside the job |
| **Multi-tenant server** (`belay serve`, several users) | cross-tenant via the file/second consumer; session forgery | **B** + per-tenant file/scope + SQL `WHERE` + authcore sessions | scope totality at the seam; defense in depth | provider predicate bugs; OS confinement gaps |
| **Shared machine** (multi-user host) | other local users read the file; ptrace/env | **B** + OS ACL + separate uid + `ptrace_scope` + Landlock | the file boundary is enforced by the OS, not documented | a root/owner compromise |
| **Air-gapped / single binary** (no supervisor) | no external attacker; the operator is the only principal | **A**, explicitly declared `local`; no attestation claim | no key management; the claim is honest | a second process as the same user |

The matrix is the answer to "does documentation suffice?" — **yes for local single-user; no for CI/multi-tenant/shared.** The tier is declared in the world (§4.7), printed in the preamble, and enforced by the downgrade rule.

### 4.7 The deployment declaration (declared, not ambient)

```belay
world apsis_web {
  deployment: shared            # local | ci | shared
  requires_identity
  fs_root: "./data"
  capability DbCapability: DbRead, DbWrite
  ...
}
```

`deployment` is a world declaration (A2: knobs are declared, not ambient). The default is `local` for the gym; `ci`/`shared` require attestation (a key and a MAC'd scope/grant). The world is operator-owned; an agent that writes `local` on a shared machine is lying in a file the operator can see, and the preamble prints the tier and the key source loudly. Detection (uid, container markers) is ambient and fragile; the note prefers a declared tier plus a loud preamble, with `belay doctor` as the future mechanical check. §6 Q8.

### 4.8 Error surfaces and the matrix

**Compile-time / check-time codes.**

| Code | Trigger | Next move |
|---|---|---|
| `E_POLICY` (existing) | a malformed/expired/forged grant token | fix the token; the request artifact names the capability/scope |
| `E_SCOPE` (existing) | a bad scope MAC / a v1 claim in an attested tier | re-derive the scope; use the attested wire; do not assert a scope |
| `E_DEPLOYMENT` | the tier requires attestation but no key/claim is available | provide the key by fd/secret mount; or declare `local` if that is true |
| `E_KEY` | missing/weak key, or a key from an agent-writable path | use the supervisor channel; ≥32 bytes |
| `E_CANON` | a claim that does not re-encode canonically (separator, unknown field) | use the canonical encoder; do not hand-build the payload |

**Runtime values.** `AuthError.unavailable` (key service down), `DbError.denied` (post-scope), `LookupError.missing` (anti-oracle) — no new crash paths. A bad MAC is a refusal, not a crash.

**The matrix.** The trust-tier checks are **gate checks** (a bad grant/scope is an error at `check`/`run`/`build`), not advisories. The only runtime value is the anti-oracle miss. This is S1: an unaccounted trust claim is an error, not a silent fallback.

### 4.9 The second-consumer fixtures

The pass-6 register's regression for this family is a **second-consumer fixture**: a raw `sqlite3` client and a second `belay-db` process must fail to escalate after the fix. Concretely:

1. `p6_001_admin_assert.belay` (or a Go fixture): open the foreign's stdio, send `rows_for` with `kind:Admin` → Phase 1: still succeeds (documented trusted consumer) / Phase 2: refused (MAC). The fixture must encode the tier's expected result, not a universal pass.
2. `p6_001_now_zero`: an expired scope with `now:0` → Phase 2: refused (foreign clock); Phase 1: documented.
3. `p6_002_raw_dump`: `rows` with no scope → Phase 1: op absent (unknown op) after the raw-op removal.
4. `p6_009_file_read`: a `sqlite3` open of the file → documented as in-boundary; the test asserts the file mode/ACL in the deployment check, not a language refusal.
5. `p6_010_partial_update`: a partial row → merge preserves unnamed fields (or the op rejects), pinned.
6. `grant_forged_env`: a `BELAY_GRANTS` token with a bad MAC → `E_POLICY`, absent (Phase 2); a `*` scope in a per-run token → `E_POLICY`.
7. `grant_substring`: a token scoped `local` must not cover a need `world local: data/` unless the structural id says so (Phase 1 fix).

The fixtures are the proof that the *claim* matches the *tier*. A fixture that passes in `local` and is refused in `shared` is the honest shape.

---

## 5. The milestone plan

Estimates are in **implementation batches** and **agent-days**, honest ranges. **TR-1 can start immediately after ratification; TR-2..TR-4 are gated on the key-provisioning answer (Q2).**

### TR-1 — the honest boundary (Phase 1, no key)

**Scope:** the phase-1 remainder **on top of the in-flight P6-B2 batch** (commit `0db6e77` is P6-B1; B2 is in flight). The mechanical items already landing — raw-op gating via `--admin`/`BELAY_DB_ADMIN`, the exactly-one-pointer codec, frame discipline, and the `update_for` merge — are **verified and adopted**, not rebuilt. TR-1 owns: the boundary doc (`docs/DATA-PLANE-AUDIT.md` + the `GRAMMAR` data-plane section), the S2 `grantScopeMatch` structural-match fix (exact equality; `*` only in standing policy), the second-consumer fixtures, the loud tier preamble, and the **decision whether the `--admin` gate is the permanent shape or a stopgap pending the attestation decision** (Q16).

**Deliverables:**
1. Verify/adopt P6-B2: confirm the raw ops are refused without `--admin`; confirm the codec/frame/merge behavior; add any test B2 did not.
2. Record the `--admin`-gate decision (permanent trusted-consumer switch vs stopgap to be removed when the scope is MAC'd in TR-3) in `DATA-PLANE-AUDIT.md` and §6 Q16.
3. `check/grants.go`: exact scope matching; a per-run token refuses `*`; a normalized capability id is the match key; tests.
4. `docs/DATA-PLANE-AUDIT.md` + `GRAMMAR` data-plane section: the trusted-consumer claim, the file boundary, the confinement checklist, the matrix.
5. Fixtures: second consumer raw dump (refused without `--admin`), partial update (merged), substring grant (refused), the served-path IDOR matrix unchanged.
6. The preamble: `deployment: local (unattested trusted consumer; file mode ...)`.

**Exit criteria:** the served path is unchanged (`s1 -> s2` = `404`, count 4); a raw `rows` over the foreign wire is refused without `--admin`; a partial update preserves unnamed fields; a substring grant is refused; docs state the boundary; the `--admin` decision is recorded; `go test ./...`.

**Estimate:** 3 batches, **2–3 agent-days**. **Risk:** the split with the in-flight B2 batch (medium — verify and adopt, do not rebuild); the wire change breaks a second-consumer test the suite relies on (medium); the doc's honesty (low); the scope-match change breaks a legitimate alias (low, tests catch).

### TR-2 — the signing primitive

**Scope:** the canonical encoder (TLV, fixed order), the MAC/verify functions in the audited core, the key loader (fd, secret mount, keyring; env only as a local transport), domain labels (`grant/v1`, `scope/v1`), test vectors, and the `E_KEY`/`E_CANON` diagnostics. **No wire change yet.**

**Deliverables:**
1. `authcore` (or a sibling package): `CanonicalScope`, `CanonicalGrant`, `Sign`, `Verify` (constant time), `LoadKeyFromFD`, `LoadKeyFromPath` (read-only), `HKDF` labels.
2. Test vectors: fixed keys/payloads, cross-language consistency for the TLV, tamper tests, a wrong-domain test (a scope MAC cannot verify a grant).
3. Key provenance tests: an fd key, a read-only file, a refused world-writable path, a refused short key.
4. Docs: the claim formats, the domain labels, the "no key in the claim/log/error" rule.

**Exit criteria:** vectors pass; tamper/domain/weak-key tests fail closed; no wire change yet; `go test ./...`.

**Estimate:** 3 batches, **3–4 agent-days**. **Risk:** canonicalization (medium — the classic bug); key provenance on Linux/CI (medium); keeping it out of core (low).

### TR-3 — the attested scope (wire v2)

**Scope:** `dbWireScope` v2 with `mac`; the foreign verifies before building `WHERE`; the foreign clock is authoritative (`now` leaves the wire); the downgrade rule (v1 only in `local`); the interpreter signs at `scopeToWire`; the second-consumer fixture now fails to escalate; the differential tests.

**Deliverables:**
1. `interp/dbcore.go`: sign the scope; version the wire; a v1 fallback only in `local`.
2. `cmd/belay-db`: `verifyScope`; the clock; the refusal path; no unverified fallback.
3. Tests: `Admin` assertion refused; `now:0` refused; expired refused; a valid scope works; a v1 claim in `shared` refused; the served path unchanged.
4. Docs: the wire, the clock rule, the downgrade rule.

**Estimate:** 3 batches, **3–4 agent-days**. **Risk:** the wire version and the two-process test harness (medium); clock authority (low); a stale v1 client (medium).

### TR-4 — the signed grant

**Scope:** `BELAY_GRANTS` v2 with a MAC; the checker verifies; structural scope matching; `*` only in standing policy; signed `source`/`grant_id`; key separation; the request artifact unchanged; tests and docs.

**Deliverables:**
1. `check/grants.go`: the signed token; `GrantToken` + `mac`; verify; the normalized capability/scope; the wildcard rule.
2. Tests: forged env token refused; a `*` per-run token refused; a valid token grants; an expired token refused; a wrong-domain MAC refused; the standing policy tier unchanged.
3. Docs: the token format, the key provenance, the local-vs-shared rule.

**Estimate:** 3 batches, **2–3 agent-days**. **Risk:** the alias normalization vs the signed id (medium); CI env injection tests (medium).

### TR-5 — the deployment matrix and the honesty pass

**Scope:** the `world deployment` declaration, `E_DEPLOYMENT`, the preamble, `docs/DATA-PLANE-AUDIT.md` completion, the red-team fixtures, the attack-taxonomy updates (P6-001/002/009/010 and the grant class), and the README/GRAMMAR sweep.

**Estimate:** 2 batches, **1–2 agent-days**.

### Cross-cutting

- **Sequencing:** TR-1 first and independent; TR-2 -> TR-3 -> TR-4; TR-5 last. The signing module is the M42 follow-up bolt-on, not language core [16].
- **Total:** **11–16 agent-days**, plus one audit review of `DATA-PLANE-AUDIT.md`.
- **What is NOT in this arc:** TLS/public bind; a full SPIFFE/mesh integration; third-party caveats; a policy DSL; per-call-site (rather than per-function) discharge; a response MAC; a pipe MITM defense; key escrow/recovery.

---

## 6. Open questions for ratification

The lead/user decides. The first option is the recommendation.

**Q1. The fork shape: two-phase hybrid, A only, or B only?**
**RECOMMENDED: the two-phase hybrid (TR-1 now; B where the deployment can hold a key).** A-only leaves the `Admin`/`now:0` class open and the grant unsigned; B-only without a key answer is theater. The hybrid keeps the claim true at every step. *If the user will not commit to key provisioning,* **A only is the honest choice**, and the claim must be restated in the docs and the attack taxonomy.

**Q2. Key provenance: fd, keyring, read-only mount, or env?**
**RECOMMENDED: an inherited fd from a supervisor outside the agent's control (primary), a read-only secret mount (containers), an OS keyring (workstation); env only as a local transport for a key the supervisor holds; never an agent-writable file.** This is the crux; if the deployment cannot provide (fd/mount/keyring), it is a `local` tier by definition.

**Q3. One master key with HKDF-separated labels, or two secrets?**
**RECOMMENDED: one master + HKDF labels (`key_grant`, `key_scope`), plus mandatory domain labels in the MAC input.** Fewer secrets to provision; domain separation prevents cross-protocol confusion. Two secrets is a fallback for a deployment that cannot derive.

**Q4. Wire version and downgrade: does `local` accept v1?**
**RECOMMENDED: yes, only when `deployment: local` is declared; every other tier refuses a v1 claim.** The preamble says `unattested`. This keeps the gym and single-user flows working without a key while making the shared tiers fail closed.

**Q5. Foreign clock vs a MAC'd `now`: which wins?**
**RECOMMENDED: the foreign's clock is authoritative; `now` leaves the wire.** `expires_at` is signed; the foreign compares against its own clock with a bounded skew. A test-only clock is injected into the foreign, not supplied by the caller. *Alternative:* MAC a `now` and enforce a skew — more moving parts for no benefit.

**Q6. Replay: TTL-only, or a nonce/request id?**
**RECOMMENDED: TTL-only in v1, documented, with idempotent ops.** The scope is valid for one request/stdio call; replaying it inside the TTL performs the same read/write, which is idempotent for the current verbs. Add a request id/nonce if a non-idempotent verb lands. *Alternative:* a monotonic counter per process — more state, no current threat.

**Q7. Scope matching: exact structural id; is a wildcard ever allowed?**
**RECOMMENDED: exact normalized equality; `*` only in the standing `.belay-policy` tier; no per-run wildcard; no substring.** A prefix/glob, if needed later, is a separate signed field with its own display. This is the S2 fix and it should land in TR-1 regardless of the fork.

**Q8. Is the deployment tier declared or detected?**
**RECOMMENDED: declared (`world deployment: local | ci | shared`), printed loudly, operator-owned; `belay doctor` may check mechanical facts later.** Detection (uid/container markers) is ambient and unreliable; A2 says knobs are declared. The residual is an agent declaring `local` on a shared machine; the operator sees the world file and the preamble.

**Q9. Does attestation cover the response / the pipe?**
**RECOMMENDED: no, out of scope, documented.** A party that can MITM the stdio pipe can usually read the file; a response MAC buys little against that threat and adds a second signing path. Name it in the audit doc.

**Q10. Is `update_for` merge in TR-1 or a separate batch?**
**RECOMMENDED: TR-1.** It is boundary integrity, not a cosmetic bug; a signed scope does not fix a clobber. Merge named fields (or reject partial updates) and document replace-vs-merge.

**Q11. Key lifetime and rotation.**
**RECOMMENDED: per-process ephemeral scope key (dies with the process; rotation = restart); per-deployment grant key with TTL-only revocation (M42's decision).** No online rotation protocol in v1; a key-id rollover is the next step if needed.

**Q12. What happens in a `shared` world with no key?**
**RECOMMENDED: `E_DEPLOYMENT`, fail closed, at `check`/`run`/`build`, not a warning.** A warning would be a silent downgrade. The hint names the key channel.

**Q13. Does the signed grant replace `.belay-policy`?**
**RECOMMENDED: no; it sits beside it.** `.belay-policy` is the standing, operator-owned tier (the "don't ask again" grant); the token is per-run. Both may be signed, but the standing tier's scope must be qualified in Phase 2 (today `Grants[capability]` is an unbounded wildcard).

**Q14. Is the audit doc a gate or a doc?**
**RECOMMENDED: a doc + a checklist; not a language gate in this arc.** `belay doctor` (future) can verify file mode/root/key presence. Making it a gate would require detecting deployment facts the language cannot see.

**Q15. Does the MAC bind the capability alias or the normalized id?**
**RECOMMENDED: the normalized id.** Aliases (`--fs-real`, `fs-real`, `FsCapability`) are input normalization; the signed claim carries the canonical id, and verification compares canonical forms. Otherwise a spelling variant becomes a trust decision (S2).

**Q16. Is the `--admin` raw-op gate the permanent shape, or a stopgap pending attestation?**
**RECOMMENDED: permanent as the explicit local trusted-consumer switch, and not sufficient in an attested tier.** `--admin` is process configuration set by the supervisor, which is a better shape than a caller-settable scope field; keep it for `local` and the interpreter's own admin needs. In `ci`/`shared`, the raw ops must be absent (or require a MAC'd `Admin` scope), because a flag a second consumer can pass is not attestation. TR-1 records this decision in `DATA-PLANE-AUDIT.md`; TR-3 removes the raw surface from the attested wire.

**RATIFIED (TR-1, 2026-11-30).** `--admin` / `BELAY_DB_ADMIN=1` is **permanent** as the explicit local trusted-consumer switch, and it is **NOT sufficient** in an attested tier. The rationale is the process-configuration shape (the supervisor sets it; it is not a caller-settable scope field) and the honest limit that a second consumer which can pass the flag is not attested. TR-1 records the decision in `docs/DATA-PLANE-AUDIT.md`; TR-3 removes the raw `row`/`rows`/`count` surface from the attested wire (and the preamble names the tier in force until then).

---

## 7. Sequencing and relation to the other arcs

**This arc opens with this note.** Per the pass-6 ruling, the trust fork is design-note-first; no code before the user ratifies §3/§6. Once ratified, TR-1 can land immediately; TR-2..TR-4 wait on the key answer.

**Before the iteration arc.** The iteration arc (its own note) makes the language lean harder on the data seam: aggregates push into SQL and loops read scopes. The seam's claim must be honest first. The iteration note sequences itself after this arc for exactly this reason.

**Before the memory arc.** The memory arc is about regions and ownership inside the process; it does not depend on the seam, but it inherits the same "policy provable, mechanism audited" split. The trust arc does not block it, but the order recorded in the vault (trust -> iteration -> memory) keeps the critical path (a working, honest auth-to-DB flow) first.

**Relation to M42.** M42's environment grant is the transport; this arc makes the authority real. The signing service remains a **bolt-on module** (the authcore pattern), not language core [16]. TR-2..TR-4 are that module's first implementable slice.

**Relation to the pass-6 register.** TR-1 closes the doc item and the S2 substring bug, and verifies/adopts the mechanical items already landing in P6-B2 (raw ops gated; codec/frame; `update_for` merge). TR-3/TR-4 close P6-001 and the unsigned-grant class **conditionally on the tier**. The register entries should be updated from `ACCEPTED (fork)` to `CLOSED (tier-conditioned)` only when the fixture proves the tier behavior; a doc-only closure repeats the "closed != enforced" mistake the compliance re-audit named [18].

---

## Appendix A — sources

**Primary sources (searched/fetched 2026-11-30):**

1. Belay `check/grants.go` (read-only at `646a728`) — the `BELAY_GRANTS` struct, the "v1 transport is UNSIGNED" comment, `ParseGrantTokens`, `Covers`, `tokenCovers`, the bidirectional substring `grantScopeMatch`, and the standing `Grants[capability]` wildcard.
2. Belay vault, S2 (session 88, amended by session 92) — "Bind trust to content, never to spelling — including the executing artifact"; the system-signed, environment-injected grant.
3. Belay `cmd/belay-db/main.go` (read-only) — `scopeWhere` (the caller-trusted `Kind`/`Owner`/`School`/`ExpiresAt`/`Now`), `rowVisible`, the raw `row`/`rows`/`count` ops, `update_for`.
4. `.redteam/pass6/pass6-a-consolidated.md` — P6-001/002/009/010, the Lane-B analysis, the second-consumer caveat, and the fork framing.
5. Belay `interp/dbcore.go` (read-only) — `dbWireScope`, `scopeToWire` (`Now: nowMillis`), the client side of the wire.
6. Belay `authcore/session.go` (read-only) — the `v1.<payload>.<hmac>` format, `LoadKey` (≥32 bytes), `hmac.Equal`, the 60-second skew, the CSRF second HMAC.
7. Belay `docs/GRAMMAR.md`, RUN-3/RUN-4 (read-only) — the hash-pinned data foreign, declared roots, self-Landlock, the sealed-data principle.
8. Belay vault, session 87 (primitive reuse, amended) — policies provable, mechanisms auditable; the AuthCore seam.
9. SPIFFE/SPIRE documentation — https://spiffe.io/docs/latest/spire-about/use-cases — SVIDs, node/workload attestation, rotation, the Workload API.
10. Istio/SPIRE attestation overview — https://developer.ibm.com/articles/istio-identity-spiffe-spire/ — mTLS + workload identity in a mesh.
11. AWS, *Signature Version 4 for API requests* — https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_sigv.html — canonical request, string to sign, derived signing key, credential scope.
12. Birgisson et al., *Macaroons: Cookies with Contextual Caveats for Decentralized Authorization in the Cloud* — https://research.google/pubs/macaroons-cookies-with-contextual-caveats-for-decentralized-authorization-in-the-cloud/ — caveats, attenuation, third-party discharge.
13. `libmacaroons` — https://github.com/rescrv/libmacaroons — the HMAC chain and attenuation mechanics.
14. POSIX `setuid` — https://pubs.opengroup.org/onlinepubs/9699919799/functions/setuid.html — real/effective/saved uid semantics.
15. `sudo` internals — https://unix.stackexchange.com/questions/80344/how-do-the-internals-of-sudo-work — the setuid transition, `sudoers`, `env_reset`, the timestamp/TTY model.
16. Belay vault, sessions 94–96 — M42 (the request artifact, the headline, the environment grant, sealed defaults), the signing-service bolt-on decision, TTL-only revocation.
17. Belay `docs/AUTH-AUDIT.md` (the audit-doc template) and the M36c audit story.
18. Belay vault, session 93 / the r3 compliance re-audit — "closed != enforced": a finding counts as closed only when a gate or a pinning test enforces it.

**Repo facts read (read-only, no modification):** `check/grants.go`; `check/policy.go`; `cmd/belay/policy.go`; `cmd/belay-db/main.go`; `interp/dbcore.go`; `interp/rowstore.go`; `interp/dbpath.go`; `authcore/session.go`; `docs/GRAMMAR.md` (RUN-3/RUN-4, the data-plane section); `.redteam/pass6/pass6-a-consolidated.md`.

**What was not verified:** the exact wire/version negotiation the `belay-db` child uses today (whether a version field exists at all — the note assumes a new v2 message is needed); the platform behavior of keyring/fd passing on macOS/Windows (Linux-first, as the deployment position states); the precise `modernc.org/sqlite` integer-affinity behavior for `SUM`/`AVG`; whether a supervisor fd survives the current `exec.Command` wiring unchanged (TR-2 will pin it); the exact second-consumer test harness the repo already has (the pass-6 probes lived in `/tmp/opencode` scratch trees and are not in the repo).

---

*Provenance: design note only. No `belay` source touched; no `.redteam` fixture or corpus file written. Drafted as `agent:implementation-specialist`, 2026-11-30, for lead/user ratification.*
