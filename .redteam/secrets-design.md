# The Secrets Arc (SECRETS) — design note (2026-12-08)

Status: DRAFT — **demand ratified (user, 2026-12-07/08)**: the non-programmer maker needs secrets
handled safely **with the agent never touching the values**. **Built before the public opening**
(pre-launch, in the Dec 18–19 batch). Note pending ratification — it joins the repo's curated
corpus and goes public with the flip.
AMENDED (owner, 2026-12-08/18): encryption at rest moved from named-future to v1-fundamental; the plaintext-at-rest honest limit is retired as a design flaw. Best-in-class from the start — the correct design, not the working one.

Demand: the user's framing — **agents write code; humans own secrets**; a non-programmer needs a
safe path, not a checklist that says "don't paste your API key into the chat." The `.env` failure
mode is now industry-documented (Infisical, 2026): ".env files are no longer enough — [secrets]
being ingested (and sometimes committed) by LLMs; supply-chain attacks are on the rise." The
failure is not that `.env` exists; it is that the agent's reach extends to the values — it can
read them, print them, embed them in code or errors, and commit them.

## Research ground (swept 2026-12-08)

- **1Password's agent guidance** — "the agent only ever works with placeholders": `op://`
  references travel in the agent's code; `op run` injects the real value at runtime, outside the
  agent's view.
- **Devolutions CLI** — "the agent never needs the value: it works with `devo://` references,
  which open nothing on their own."
- **agent-vault (GitHub)** — "references a secret by name, never sees the value: the vault
  injects the real credential outside the agent" — plus host allowlists, output scrubbing, and an
  audit log.
- **The 2026 tooling landscape** — Doppler / Infisical own developer experience; SOPS owns
  encrypted-in-git. All valuable; none is a *language-level* guarantee for a non-programmer whose
  agent writes the code.

**Field consensus, four points: reference-not-value; injection outside the agent; scrubbed
output; audited use.** Belay's job is not to invent a fifth point — it is to make the four points
hold BY CONSTRUCTION, in the type system, rather than by tooling discipline.

## The architecture (the db pattern applied to secrets)

| Layer | Mechanism |
|---|---|
| The capability (KERNEL) | The world declares `secrets [...]` — **names only**, declared-no-zero-default (the net arc's `hosts [...]` pattern). The door boundary resolves name → `Secret<T>` at effect seams. The agent's code only ever sees the typed handle. |
| The type | `Secret<T>` — constructible ONLY at the door. The anti-oracle: rendering, logging, egress, error-embedding = `E_SECRET_LEAK`. Usable only at **declared secret sinks** (db credential fields, authcore key loading, audited-foreign secret sinks). The DbScope pattern inverted: DbScope guards reading *data*; `Secret` guards the *value escaping*. |
| The store (HUMAN-OWNED) | `.belay-secrets` living ABOVE the source (the `.belay-policy`/`.belay-audit` trust-file pattern): human-authored, agent-unreadable, harness-read. `belay secrets set/get/list` — interactive prompt, never shell history, never agent-invoked. |
| The providers (PACKS) | v1 ships the human-owned file store in-toolchain. Later packs: 1Password `op://`, HashiCorp Vault, Doppler — **the reference-URI scheme is the pack surface.** |

The shape is the net arc's shape one arc over: `hosts [...]` → `secrets [...]`; the per-host
scope → the per-name capability; the audited `go.net` foreign enforcing policy at the boundary →
the door resolving names to typed handles. Belay already speaks capabilities; a secret value is
the thing a capability is FOR.

## The security design (the field's consensus, mapped)

- **Reference-not-value (kernel, in the type system)**: the world declaration carries names
  only. The agent's code writes `let key = secrets.stripe_api_key` and receives a `Secret<String>`
  — an opaque handle with no read path. There is no operation in the language that turns a
  `Secret<T>` into a `T` outside a declared sink. 1Password's "the agent only ever works with
  placeholders" becomes a type guarantee, not an instruction.
- **Injection outside the agent (store + door)**: values live in `.belay-secrets`, above the
  source root, human-authored. The door boundary (serve startup, run setup) resolves name →
  `Secret<T>`; the agent's code is never the transport for the value — the harness is, exactly as
  `authcore/signkey.go` already does for signing keys.
- **Scrubbed output (the anti-oracle)**: `Secret<T>` refuses render, log, string interpolation,
  egress, and error-embedding with `E_SECRET_LEAK`. A leaked-into-an-error secret is the classic
  accident (`fmt.Errorf("auth failed: %s", key)`); here it is a check refusal, not a code-review
  catch.
- **Audited use (the audit story)**: the run record logs which SINK used which secret NAME —
  never the value. The event-log family applies. A law can state secret-use obligations
  (e.g. "the payment route used the payment secret"), and the trace can show it held.
- **Request, never grant — applied to credentials**: the agent DECLARES what secrets the program
  needs (the world declaration is agent-writable); the human provisions the values. The failure
  paths carry the division of labor:
  - `E_SECRET_MISSING` at run — the declaration names a secret the store does not hold; the
    next-move hint is **"ask the human to run `belay secrets set <name>`."**
  - `E_SECRET_UNDECLARED` at check — code touches a name outside the world declaration; the
    agent must declare it, and the human must provision it.
- **Declared-no-zero-default**: there is no ambient way to "just read an env var" as a secret.
  An undeclared source is a refusal — the Go DefaultClient lesson (no safe default to fall
  into) applied to credentials.

## The deterministic test story

The gym's secret resolution is SCRIPTED: tests inject fake secret values **by construction** —
tests never touch real secrets. The anti-oracle is exercised adversarially: fixtures attempt
render, log, egress, and each error path against a `Secret<T>` and the CI pins the refusal
(the TF-3 discipline applied to the secret type). The pass shape mirrors the net arc's scripted
transport: same fixture discipline, one arc over.

## The C backend story

`serve` reads the store at startup and holds the resolved values only in the loader's memory;
secrets never appear in the binary or the build graph. This is the existing `authcore` ladder
(supervisor fd → read-only mount → keyring → local env) already implemented for signing keys —
the secrets arc generalizes the loader's contract to declared secret sinks. **Precedent in-tree**:
`authcore/signkey.go` already does the pattern for signing keys — redacted provenance, bytes
live only in the loader, fail-closed rungs, no fall-through to weaker rungs.

## The TCB decision (stated, not hidden)

The v1 store is AEAD-sealed, read by the harness; the type system guards the value's
*escape*, and the disk holds only ciphertext. The TCB addition is nil: Monocypher's AEAD and the
Argon2id KDF are already vendored and audited — not silent assumptions. OS-keychain integration
is a named future; the provider packs (1Password, Vault, Doppler) move rotation to battle-tested
vaults — the reference-URI scheme is the seam.

## Increments (proposed — sized pre-launch)

- **SE-1** — the kernel: `secrets [...]` world declaration, `Secret<T>`, door resolution, the
  three E-codes (`E_SECRET_LEAK` / `E_SECRET_MISSING` / `E_SECRET_UNDECLARED`), taint-sink
  wiring (db credential fields, authcore key loading, audited-foreign secret sinks).
- **SE-2** — the store + CLI: the `.belay-secrets` trust-file shape, `belay secrets
  set/get/list` (interactive prompt, never shell history, never agent-invoked), the
  harness-only read path — hardened: `belay secrets init` (passphrase setup), the AEAD
  seal/unseal path, the unlock prompt at serve, the TPM-sealed option as the deployment
  configuration — SE-2 grows accordingly. Size note: SE-2 is the hardened store — the largest
  increment of the arc.
- **SE-3** — gym fakes + tests: scripted fake secret values by construction; the anti-oracle
  adversarial fixtures (render / log / egress / each error path).
- **SE-4** — docs: the GRAMMAR section, the README honest-limits line, the wiki page.

## Honest limits (stated up front)

- **Encryption at rest is v1 — fundamental, not configurable.** The owner caught the flaw (2026-12-08): a plaintext store readable by the same-user agent defeats the entire reference-not-value design. The hardened store:
  - **AEAD sealing:** every value in `.belay-secrets` is sealed with ChaCha20-Poly1305 from **Monocypher — already vendored and audited in the TCB** (adopt-don't-write honored; no new crypto).
  - **The key never touches disk:** derived with **Argon2id** (already in the audited core for passwords) from a **master passphrase** the human sets once at `belay secrets init` — interactive, never shell history, never agent-visible. The derived key lives in process memory only.
  - **The agent's read path, closed by three independent layers:** (1) the file is ciphertext — no key on disk to find; (2) lane permissions deny reading the trust file (the policy layer); (3) the serve process holds plaintext in memory, and Linux yama `ptrace_scope=1` (distro default) restricts ptrace to descendants — the coding-agent lane is not a descendant of the serve process. Defense in depth: even a runtime-obtained value cannot be logged/rendered/egressed by agent-written code (`Secret<T>` anti-oracle — the last layer, not the only one).
  - **Deployment (headless server) — the honest trade-off, three documented options in strength order:** (a) **TPM-sealed master key** (the systemd-creds pattern: the key derives from the TPM2 chip, never stored on the host — disk theft and cross-machine exfiltration are defeated; the residual, stated: any sufficiently privileged process on that machine can request the unseal); (b) **OS keychain** unlocked at boot (weaker vs same-user processes — stated); (c) **interactive first-start prompt** (strongest at-rest; requires a human at boot). The deployment threat model is stated honestly: at-rest protection targets the DEVELOPMENT-TIME agent and disk theft; a root-equivalent attacker on the serving host is a stronger threat no at-rest scheme fully addresses (the runtime must hold the values to function).
  - **The field grounding (swept 2026-12-18):** systemd-creds (TPM-bound, key not stored on host); the 2026 agent-era vaults (Argon2id passphrase KDF + AEAD as "a fundamental design constraint, not a configuration option"; passphrase-only, no OS dependency, no recovery backdoor).
- **`belay secrets get` is a human-only convenience and a power**: anything that can invoke the
  CLI with the user's session can read a value. The CLI is documented human-invoked; the
  harness read path is the only toolchain consumer.
- **OS keychain integration is a named future (the v1 passphrase-derived key covers at-rest); TPM-sealed deployment is the hardened option documented above.** The provider packs
  (1Password `op://`, HashiCorp Vault, Doppler) are named futures; the reference-URI scheme is
  their pre-declared surface.
- **Names are agent-writable**: the agent can declare `secrets [...]` entries to anything; the
  human still must provision the value, and the audit still logs the use. The declaration
  splits agent knowledge from human authority — it does not pretend the agent cannot name a
  secret.
