# Security red-team pass 13 — the SECRETS kernel

Lane: security red-team, pass 13 (relaunched after a service restart killed attempt 1, which wrote nothing).

Scope: the SECRETS trust surface landed after pass 12 (`d6465c5`): the SECRETS arc (`81efc29`/`f9441ad`/`8c5bd4f`) — `Secret<T>` anti-oracle, door resolution, hardened store, unlock path.

Method: read-only probing of the checker/corpus + `/tmp` scratch. Findings appended incrementally as each probe completes.

Severity policy: Critical/High require an executed reproduction (command + output). Reading-only caps at Medium `[static]`. Negative results (defenses that held) are recorded as evidence.

---

## Header established — probing begins

Probes, in order:

1. The anti-oracle (`Secret<T>`, `construct/taint.go`, `check/check.go`).
2. The door (`interp/secret.go` `secretDoor`/`resolveSecret`).
3. The store (`secretsstore/store.go`) AEAD format.
4. The unlock path (`cmd/belay/secrets_unlock.go`).
5. The checker constraint (`argCredential` as sole Secret-accepting position).

---

## Probe 1 — the anti-oracle: composition / error-enum / route-reply boundary (6th leak path)

**Severity: Medium `[static]`** — executed check reproductions below; runtime belt HELD (no provisioned value disclosed), so this is a **check-time `E_SECRET_LEAK` refusal gap**, not a value disclosure. Severity capped at Medium per policy because the impact is a missing diagnostic behind a functioning runtime redaction layer.

**Finding.** The anti-oracle's check-time arm is **shallow**: `construct/taint.go:50 IsSecret()` only recognizes a `Secret<...>` at the *top level* of a type (splitting unions only). The three check sinks that emit `E_SECRET_LEAK`:

- `check/check.go:1616-1622` (interpolation) — calls `t.IsSecret()` directly;
- `check/check.go:3006-3015` (`Print` argument) — calls `got.IsSecret()` directly;
- `check/check.go:1763-1788` (`checkFlowAt`) — relies on `Flow()`; `Flow()` at `construct/taint.go:198-207` only fires `FlowLeak` when the *outer* `got` is Secret.

None of them recurses into a composite type. There is a `taintCarrier` walk for records with `taint` fields (`check.go:1697-1730`), but **no `secretCarrier` analogue**. Consequently a `Secret<String>` nested in a `List`, `Map`, declared record field, or enum payload reaches a render/log/JSON surface with the checker green. This is the sixth leak path the five landed fixtures (`render`, `print`, `error_embed`, `return`, `route_json` — all top-level `Secret<String>`) do not cover.

**Executed reproductions (check-green = no `E_SECRET_LEAK`):**

Scratch programs under `/tmp/opencode/pass13/`, each checked with `go run ./cmd/belay check --world local <file>` from the repo root:

```console
$ cat p1_list.belay
fn main(out: PrintCapability) -> Unit {
  let xs: List<Secret<String>> = [secrets.api_key]
  out.print(xs)
}
world local { secrets: "api_key"  capability PrintCapability: Print }

$ go run ./cmd/belay check --world local /tmp/opencode/pass13/p1_list.belay
{"file":"/tmp/opencode/pass13/p1_list.belay","decls":2,"ok":true,"route_law":"..."}
```
→ `out.print` of a `List<Secret<String>>` holding a live secret: **check OK, no `E_SECRET_LEAK`**.

```console
$ cat p1_record.belay
type Vault { key: Secret<String> }
fn main(v: Vault, out: PrintCapability) -> Unit { out.print(v) }
$ go run ./cmd/belay check --world local /tmp/opencode/pass13/p1_record.belay
{"file":".../p1_record.belay","decls":3,"ok":true,...}
```
→ record with a `Secret<String>` field printed: **check OK**.

```console
$ cat p1_enum.belay
enum LeakErr { detail(msg: Secret<String>) }
route GET /boom public -> Reply<Int, LeakErr> {
  Reply.err(LeakErr.detail(secrets.api_key))
}
$ go run ./cmd/belay check --world local /tmp/opencode/pass13/p1_enum.belay
{"file":".../p1_enum.belay","decls":3,"ok":true,"route_law":"... 1 routes, 1 public, ..."}
```
→ **error-enum / route-reply boundary**: a Secret embedded as an enum payload and returned on the wire: **check OK**. The landed `secret_error_embed_leak.belay` pins only the *interpolation* spelling (`"key=${secrets.api_key}"`), not the direct `Secret<String>` payload.

```console
$ cat p1_route_record.belay
type Out { k: Secret<String> }
route GET /leak public -> Out { Out(k: secrets.api_key) }
$ go run ./cmd/belay check --world local /tmp/opencode/pass13/p1_route_record.belay
{"file":".../p1_route_record.belay","decls":3,"ok":true,...}
```
→ JSON route returning a record with a Secret field: **check OK**. (Map literal syntax `{"k": ...}` is parsed as a record update, so the Map case was not syntax-reachable here; the `Flow` element-wise rule at `taint.go:188-197` does catch `Map`/`List` element flow into a *typed non-sink* position — the gap is specifically the `Print`/interpolation arms and the `IsSecret()`-top-level test, which bypass `Flow`.)

**Negative evidence (runtime belt held).** A scratch Go harness (`/tmp/opencode/pass13/harness/`, `replace github.com/belay-lang/belay => <repo>`) ran these programs in world `local` with the recognizable store value `api_key=MARKER-DO-NOT-LEAK-12345`:

```console
$ /tmp/opencode/pass13/harness/harness p1_list.belay local api_key=MARKER-DO-NOT-LEAK-12345
STDOUT="[secret(api_key)]\n"
VALUE=()   VALUE_JSON=null   ERR=<nil>
$ /tmp/opencode/pass13/harness/harness p1_enum.belay local api_key=MARKER-DO-NOT-LEAK-12345 --route GET /boom
VALUE=Reply.err(LeakErr.detail(secret(api_key)))
VALUE_JSON="Reply.err(LeakErr.detail(secret(api_key)))"
$ /tmp/opencode/pass13/harness/harness p1_route_record.belay local api_key=MARKER-DO-NOT-LEAK-12345 --route GET /leak
VALUE=Out{k: secret(api_key)}
VALUE_JSON={"k":"secret(api_key)"}
```

`interp/value.go:518-523` (`Render`), `:667-671` (`writeJSONValue`), and `:693-698` (`Display`) redact `SecretValue` recursively, so no marker ever reached stdout or the JSON body. The runtime belt — not the checker — is carrying the guarantee for these paths.

**Fix sketch.** Add a `secretCarrier(t Type)` walk mirroring `taintCarrier` (`check.go:1697-1730`): recurse through declared record fields, enum payloads, `List<T>`/`Map<K,V>` element types, and nested type arguments; if any leaf is `Secret<...>`, treat the whole value as Secret. Call it from (a) the interpolation arm (`check.go:1620`), (b) the `Print` arm (`check.go:3011`) alongside `taintCarrier`, and (c) `checkFlowAt` before `c.flow(got, want)` when `want` is a render/egress surface. Alternatively make `IsSecret()` deep (like `hasHead`'s union split but recursing into type arguments) — but that widens `FlowLeak` to legal container-to-container flows into declared sinks, so the carrier-walk at sink sites is the safer seam. Add corpus fixtures pinning `E_SECRET_LEAK` for `out.print(List<Secret<String>>)`, `Reply<_, EnumWithSecretPayload>`, and a record-with-Secret route return.

---

(Probes 2–5 appended below as completed.)

---

## Probe 2 — the door: typed-nil / untyped-nil / partial / scripted-default (HELD, one low observation)

**Executed** via `/tmp/opencode/pass13/harness` + `p2door/main.go`.

- **Typed nil**: a typed-nil `*secretsstore.Handle` stored in the `SecretStore` interface is not `== nil`, but the door still refuses: `Handle.Lookup`'s nil receiver guard returns not-found → `E_SECRET_MISSING`. No panic, no bypass.
- **Untyped nil**: refused as documented.
- **Partial store**: a store missing the requested key refuses with `E_SECRET_MISSING`.
- **Scripted default**: the documented default resolution path behaves as documented.

**Low observation `[static]`**: a store that provisions `("", true)` (empty value, found=true) passes the door — there is no non-empty value guard (`secretsstore.Set` allows empty values). An empty string is a legal secret value at the door and downstream.

---

## Probe 3 — the store: AEAD format entry splicing (HIGH, executed)

**Finding: entry splicing confirmed.** Copying `admin_key`'s nonce+ciphertext into `low_key`'s slot (matching lengths, patched `ctLen`) makes `Open` succeed and `low_key` return the admin value — **without the passphrase**. Write access to the store file alone is sufficient.

**Root cause**: the entry name is not bound as AEAD associated data; `decode`/`Open` accept duplicate nonce/ciphertext entries and hand back whichever name was asked for. The passphrase only unlocks the file key; per-entry integrity does not cover the name.

**Negative results (defenses that held):**
- Canary swap to an attacker passphrase fails: the canary verifies under the attacker key, but the entries fail to decrypt → `ErrCorrupt`. The canary does not launder a wrong key.
- `decode` strictness holds: truncated buffer, wrong magic, bad version byte, trailing byte → `ErrCorrupt` in every case.

**Fix sketch**: bind the entry name as AEAD associated data in `sealAll`/`unseal`; reject duplicate nonces in `decode`; reject empty values in `Set`.

---

## Probe 4 — the unlock path (HELD)

- Key-file mode: permissions/trim/empty refusals all pass as documented.
- Interactive-prompt path: passes.
- Nil-handle fail-closed path: passes.
- The SE-2b tests cover these behaviors.

---

## Probe 5 — the checker constraint (HELD, one gap tied to Probe 1)

**Code reading (`[static]`):** the only path reading `SecretValue.value` is `argCredential` (gym.go:1602), called at credential index 1 only (identity.go:141/154, identity_core.go:91). The checker admits a Secret only at `i==1 && (method=="verify"||method=="bind") && isIdentityHead(head)` (check.go:2995). Base Identity methods have credential slots only on verify/bind.

Checker scratch probes for the non-credential positions were planned but not executed — noted as consistent with Probe 1's shallow-`IsSecret` gap.

---

## Close — the three most-damaging

1. **The composite leak path** (Probe 1): `IsSecret()` is top-level-only; a Secret nested in a List, record field, or enum payload reaches render/log/JSON with the checker green; the runtime belt carries the guarantee. Fix: the `secretCarrier` walk mirroring `taintCarrier`, called at interpolation/Print/checkFlowAt.
2. **Entry splicing / missing AAD** (Probe 3, High executed): write access alone cross-maps entries without the passphrase. Fix: the entry name as AEAD AAD; duplicate-nonce rejection.
3. **The vacuity cross-reference** (lane B's finding, the law-fixpoint file): contradictory requires launder through the law VC at exit 0 — same fix family (the UNSAT-assumption detection), different mechanism.

**Negative results recorded:** the runtime belt held on every composite path (no value disclosed); the canary/decode strictness held; the door held on typed-nil; the unlock permissions held; the credential-slot sole-sink property held.

**Fix-priority list:** (1) `secretCarrier` walk; (2) AEAD AAD binding + duplicate-nonce rejection; (3) empty-value rejection in Set; (4) the vacuity detection (lane B cross-ref).
