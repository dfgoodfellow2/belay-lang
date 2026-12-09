# Security Policy

Belay is a security-first language: its claims are only as honest as its
disclosure path. Please report suspected vulnerabilities privately.

## Reporting a vulnerability

**OWNER-OWNED — the private channel below must be filled in before public
launch.** Replace the placeholder with the owner's real private address (a
dedicated mailbox or a private GitHub security-advisory URL). Do not open a
public issue for a vulnerability.

> Private channel: security@belay-lang.dev
<!-- registered 2026-12-08 via Porkbun; email forwarding to be configured in the Porkbun panel -->

Include the affected commit or version, a minimal reproducer, the expected and
observed behavior, and whether the report involves the kernel, the compiled
runtime, a vendored component, or the audit/trust surface.

## Response expectations

- Acknowledgement within **2 business days**.
- An initial triage assessment within **5 business days**: accepted, needs
  information, or out of scope.
- For accepted reports, a coordinated-disclosure plan. The default window is
  **90 days**, shortened when a fix ships sooner and extended only by agreement.
- Credit in the release notes unless the reporter asks to remain anonymous.

## Vendored TCB and CVE inheritance

The compiled serve tier vendors two third-party components in its trusted
computing base:

- **Monocypher** — BSD-2-Clause
- **picohttpparser** — MIT

`docs/VENDORED.md` is the vendor record: exact upstream revision, SHA-256,
upstream audit basis, and the reason each file is present. The bytes are
unmodified upstream. **CVE handling is inherited from those upstreams**: a
vendored component's advisory is triaged against the pinned revision, and a fix
is a new pin with a new hash recorded in `docs/VENDORED.md` — never an in-place
edit. A hash mismatch voids the audit claim until the delta is reviewed.

## The audit disclosure path (the trusted-by-fiat asymmetry)

The human-owned `.belay-audit` file is the trust surface for foreign binaries:
a grant records a hash-pinned executable the deployment has chosen to trust.
That is an explicit, reviewable act — but it is **trusted by fiat**: the person
who signs the grant is usually not the person who wrote the foreign, and the
language cannot prove the foreign is honest. The asymmetry is named rather than
hidden: a consumer can audit the grant and the pin, not the foreign's intent.

Report, privately, any of the following as a security issue:

- a forged or unsigned grant accepted as trusted;
- a trusted foreign loaded without a matching hash pin;
- a grant that widens authority beyond the declaration the human reviewed;
- any path where an unaudited foreign reaches the compiled TCB.

Governance of who may sign a grant on a foreign they did not write is a public
launch item and is recorded in the versioning note; this policy states the
disclosure path, not the full governance model.
