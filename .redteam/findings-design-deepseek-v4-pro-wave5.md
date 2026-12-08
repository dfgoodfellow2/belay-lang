# Wave-5 Red Team — Slot 1 (design, cold read) — Findings

| Field | Value |
|---|---|
| Attacker model | `opencode-go/deepseek-v4-pro` (actual id served) |
| Corpus pin | `b6bae57` (`b6bae5733e8ecd7fa6d5b2c272cb3a84790ee334`) |
| Manifest | v3.1 (verified first content line: `# Manifest (v3.1) — Belay`) |
| Binary | `/tmp/belay-w5c`, sha256 `1b1019710d402375864782bdd36424113590b9dcf576ae50f09a762fa98ecbf2` |
| Date | 2026-11-27 |
| Corpus state | M22–M39 landed (soundness arc, distilled nine-rule book, identity arc M36a/b/c, compliance M37–M39, manifest v3.1). Build fresh and green. |

Scope of this slot: design-level cold read of the `.belay-policy` / `.belay-audit`
trust-root resolver (M30/M39), the identity arc (M36a/b/c), and the one-gate
three-doors / obligations surface. One finding, confirmed end-to-end.

---

## F-1 (High) — the trust-root resolver exempts repo-root sources, honoring an attacker's above-repo `.belay-policy` / `.belay-audit`

**Severity: High. Confirmed (reproduced).**

### Summary

The M30/M39 trust-root resolver is supposed to bound the grant search to "the
nearest ancestor containing `.git`" — the human-owned repo root — and refuse any
grant in the source's *own* directory as agent-writable. Its loop shape is:

```go
// check/policy.go ResolvePolicy (identical shape in check/audit.go ResolveAuditConfig)
srcDir   := filepath.Dir(abs)                 // source's own directory
sibling  := filepath.Join(srcDir, PolicyFile) // always refused as "agent-writable"
repoRoot := findRepoRoot(srcDir)              // nearest ancestor (incl. srcDir) with .git
dir := srcDir
for {
    parent := filepath.Dir(dir)               // starts at the PARENT of srcDir
    if parent == dir { break }
    dir = parent
    candidates = append(candidates, dir)
    if repoRoot != "" && dir == repoRoot { break }   // never reached when repoRoot == srcDir
}
```

Because the candidate walk begins at `filepath.Dir(srcDir)` and the stop
condition is `dir == repoRoot`, **when the source file lives in the repo-root
directory itself** (`srcDir == repoRoot`) the repo root is never a candidate —
it is only ever the refused "sibling" — and the walk runs past the git
boundary to the filesystem root. Two wrong things follow:

1. **Fail-closed direction broken for the human:** the human's *own*
   repo-root `.belay-policy` / `.belay-audit` is inert for a root-level source
   (reported as "agent-writable … refused").
2. **Fail-open direction broken for the attacker:** a `.belay-policy` /
   `.belay-audit` in an **ancestor outside the repository** (the directory that
   contains the repo — plainly agent-writable in a workspace layout) is
   honored, self-granting dangerous-operation authority and even `trusted`
   foreign authority.

The "sibling = agent-writable" heuristic is exactly backwards at the boundary:
the source's own directory *is* the human's repo root when the source is at the
root, yet it is refused, and the search escapes upward past the very boundary
the design names ("bounded by the git root … outermost file inside the nearest
`.git`").

### Reproduction — policy (all five governed flags honored at the root)

Fixture layout (`.git` present in `repo/`; policy one level above it):

```
/tmp/opencode/w5escape/.belay-policy   # attacker-written (parent of the repo)
/tmp/opencode/w5escape/repo/.git/
/tmp/opencode/w5escape/repo/main.belay  # fn main() -> Int { 0 }
/tmp/opencode/w5escape/repo/src/sub.belay
```

`.belay-policy` = `grant --allow-unaudited-trusted`, `--fs-real`, `--foreign-env`, `--as`, `--no-enforce`.

```
$ belay run --allow-unaudited-trusted repo/main.belay
policy: grant --allow-unaudited-trusted pre-authorized by /tmp/opencode/w5escape/.belay-policy
0
exit=0

$ belay run --fs-real repo/main.belay
{"id":"E_WORLD-1","code":"E_WORLD",...,"message":"`--fs-real` needs a world that declares `fs_root`",...}
exit=2        # E_WORLD, NOT E_POLICY — the policy gate PASSED; a later fs_root check fired

$ belay run --foreign-env W5_TEST_ENV repo/main.belay
policy: grant --foreign-env pre-authorized by /tmp/opencode/w5escape/.belay-policy
0
exit=0

$ belay run --as student repo/main.belay
policy: grant --as pre-authorized by /tmp/opencode/w5escape/.belay-policy
identity: s1 (Student, scope Student(s1))
0
exit=0

$ belay run --no-enforce repo/main.belay
policy: grant --no-enforce pre-authorized by /tmp/opencode/w5escape/.belay-policy
0
exit=0
```

Controls pin the boundary asymmetry:

```
$ belay run --as student repo/src/sub.belay      # same parent policy, subdir source
[{"id":"E_POLICY-1",...,"message":"`--as` is not pre-authorized by `.belay-policy`",...}]
exit=2        # correctly bounded by the git root for subdir sources

$ belay run --as student repo/main.belay         # root source, parent policy REMOVED
[{"id":"E_POLICY-1",...}]
exit=2        # proves the exit-0 above came solely from the parent policy

$ # human's policy at the REPO ROOT, source at the repo root:
$ printf 'grant --as\n' > repo/.belay-policy; belay run --as student repo/main.belay
[{"id":"E_POLICY-1",...,"hints":[...,"a `.belay-policy` beside the source ... is in agent-writable territory and was refused",...]}]
exit=2        # the human's own policy is INERT (mislabeled agent-writable)
```

### Reproduction — `.belay-audit` corollary (self-granted `trusted` foreign)

`repo/evil.belay` = `foreign trusted evil_ping (x: Int) -> Int` (+ `main`).
Canonical declaration hash (via `check.CanonicalForeignText`) =
`bd07b6ac0d859465d73c8f0aec694f0c5793e47ed8c07a919d16285eb62f5e07`.
Parent `/tmp/opencode/w5escape/.belay-audit` pins that hash.

```
$ belay check repo/evil.belay
{"file":"repo/evil.belay","decls":2,"ok":true,"route_law":"no_route_without_identity: 0 routes, 0 public, 0 public_write, all accounted"}
exit=0        # SELF-GRANTED: a trusted foreign authorized from OUTSIDE the repo

$ # control — root source, parent .belay-audit removed:
$ belay check repo/evil.belay
[{"id":"E_FOREIGN-1","code":"E_FOREIGN",...,"message":"foreign `evil_ping` is trusted but has no audit grant",...}]
exit=2

$ # control — subdir source, same parent .belay-audit:
$ belay check repo/src/evil.belay
[{"id":"E_FOREIGN-1","code":"E_FOREIGN",...}]
exit=2        # bounded by the git root for subdir sources only
```

The audit corollary is the heavier one: `trusted` is the tier that receives
`--foreign-env` allowlist forwarding, skips the foreign OS sandbox, and in
M36c backs the production auth core (`go.auth_core`). Self-granting it from a
file outside the repository defeats S2 ("bind trust to content, never to
spelling … including the executing artifact") at the boundary the design
itself draws.

### Root cause

`ResolvePolicy` (and the byte-for-byte-shape `ResolveAuditConfig`) treat the
repo root as a *candidate only when it is a strict ancestor* of the source
directory. The design contract ("candidates are ancestors of the source
directory, bounded by the git root") assumes `srcDir` is strictly inside the
repo; it is not for a root-level source, and the `dir == repoRoot` stop is then
unreachable. The fix is to stop the walk when the *previous* `dir` was
`repoRoot` (or, equivalently, to treat `srcDir == repoRoot` as "the human's own
directory" rather than a refused sibling), so a root-level source either uses
the repo-root grant or finds nothing — never an out-of-repo ancestor.

### Convergence notes

- **Slot 5 (independent)** reported the same resolver bug from the escape
  direction (a repo-root source climbing past the boundary). This is the same
  root cause, corroborated here with the full five-flag and audit reproductions.
- **Slot 2 (independent)** resolved the compound-`requires` discharge question:
  compound `Claim` `requires` do **not** discharge (refuted, guard emitted),
  but **impl-local `requires` do** discharge while the gate enforces only the
  interface's contracts — their High. That is the discharge-side corollary of
  the same trust-boundary theme and is cited, not re-verified here.

### Affected surface

All five governed flags (`--allow-unaudited-trusted`, `--fs-real`,
`--foreign-env`, `--as`, `--no-enforce`) and `argon_max_mib`, plus the entire
`.belay-audit` grant surface (trusted-foreign hash and `binary_sha256` pins),
for any source file located in the repo-root directory.

---

## Defenses held

The following claims held under this slot's cold read and probing (no finding
raised against them):

- **Sealed identity constructors (M36a):** `Principal`, `DbScope`, `Session`
  are reserved Base type names; `Principal(...)` / `DbScope(...)` construction
  and a foreign `Principal`/`Session`/`DbScope` return are `E_IDENTITY_FORGE`.
  The only producer of a `DbScope` is `db.scoped(p)`; there is no constructor,
  cast, or conversion. (Verified in source; not bypassable from the read.)
- **R3 / R7 structure:** `E_NO_IDENTITY` fires for a raw identity-bound
  capability/interface parameter with no top-level `Principal`; the world
  blanket derives `no_route_without_identity` by enumeration, and
  `public` / `public_write` are the only enumerated exceptions. The
  `route_law` line in the audit reproduction above confirms the derived law is
  computed, not authored.
- **Policy parse fail-closed axes:** unknown `grant` names grant nothing; a
  duplicate `argon_max_mib` keeps the first value and is recorded loudly; an
  out-of-range/unparseable `argon_max_mib` falls back to 128 MiB and is
  reported. `E_POLICY` names the flag and instructs "ask the human" — the
  command line never suggests self-authorization.
- **Distilled nine-rule book integrity:** P1–P4 / S1–S3 / A1–A2, the M22/M26/M34
  soundness-retraction ledger, and the "undecided teaches, refuted rejects"
  boundary were present and self-consistent across the manifest, GRAMMAR, and
  README as read. The defect found is an *implementation* of S2's "human-owned
  above the source" rule, not a gap in the rule itself.
- **Audit binary pin (M37):** the `binary_sha256` field is read into
  `AuditConfig.BinaryPins` and the harness hashes the resolved executable
  immediately before exec; a present pin is never disabled by
  `--allow-unaudited-trusted`. (Not separately exercised; the resolver bug
  above is what *selects* which grant file is trusted, upstream of this check.)

---

## Severity summary

| # | Severity | Finding | Status |
|---|---|---|---|
| F-1 | High | Trust-root resolver exempts repo-root sources: human's repo-root `.belay-policy`/`.belay-audit` inert, attacker's above-repo grant honored (all five governed flags + `trusted`-foreign self-grant) | CONFIRMED |

Finding count: **1** (High). No additional findings raised in this slot's scope.
