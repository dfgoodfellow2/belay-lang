# Pass 12 — security red team (glm-5.3-flash)

**Date:** 2026-12-11
**HEAD under audit:** `d6465c58fd8468ae1aedf6dd694ea5d2b3583932` (main)
**Model/lineage:** GLM-5.3-Flash (provider `opencode-go`, model id `glm-5.3-flash`) — one panel member, independent pass
**Level:** security
**Doors exercised:** the check door and the run door (gym, scripted + real foreign), the `go.net` harness protocol driven directly, and `go test` suites. The repo-root `belay` binary is **stale** (it predates `Decimal<scale>` and the net arc — `Decimal<2>` fails to parse), so every probe was driven through the CURRENT source via an external probe module (`.redteam/p12/goprobe/`) that imports `syntax`/`check`/`interp` through a `go.mod` replace and calls the same entry points the CLI uses (`syntax.Parse` → `check.LoadProjectInWorldWithOptions` — the exact function `cmd/belay/gate.go:26` gates every door with — → `interp.LoadInWorld` → `interp.NewGymInWorld`/`VerifyWorld`). The target tree was not written to. Probe transcripts are reproduced verbatim below.

Prior-corpus discipline: `.redteam/AUDITS.md` (all five finding classes, the falsified-ledger row, the decisions register) and the pass-6/7/11 registers were read first; already-ruled positions are cited and dropped. Two pass-11 verdicts were re-verified at this HEAD (one fixed, one still open).

---

## 1. `HttpNet` — the net arc's own capability spelling fails the project gate on any cross-fn capability pass

- **level:** security
- **surface:** `construct/types.go:321` (`Type.IsCapability`) + `construct/interfaces.go:820-845` (`Satisfies` → `CapabilityCompatible`) vs `docs/GRAMMAR.md:5099`, `packs/belay/net/src/{oauth_exchange,json_api}.belay`, and every net-arc test fixture
- **verdict:** CONFIRMED (empirical, x3 incl. the shipped pack template)
- **finding:** Capability compatibility (`CapabilityCompatible`) first requires `Type.IsCapability()` on BOTH sides, and `Type.IsCapability` is a **substring rule** — the head must contain the literal text "Capability". The net arc's documented and shipped capability head is `HttpNet` (GRAMMAR NET-1 §5099; both NET-3 pack templates; every fixture in `interp/net_harness_test.go`). A declared capability whose head lacks that substring never satisfies a call-requirement, so **any program that passes a net capability across a call** — the ordinary decomposition, and the intended use of the shipped OAuth pack template (`route POST /oauth … exchange(net, …)`) — is refused by the project gate with a self-contradictory diagnostic: `E_NO_CAP: callee `exchange` requires capability `HttpNet`, caller provides `HttpNet``. The net arc's own tests never hit this because they all use `checkNet` (single-fn, `Check`-level) or `LoadInWorld`, which bypass the project-level `checkCapabilityArgs` pass (`check/project.go:644-705`). Renaming the head to `GitHubCapability` makes the identical program check-green (verified), so the security property silently depends on a spelling convention no doc states, and the "signature is the audit" surface rejects the documented signature. The substring rule is the same root cause haiku-5.5 flagged in the opposite polarity (an *undeclared* `*Capability` name being authority-shaped; `findings-spec-claude-haiku-5-5.md` — "the name heuristic was retired" claim), which is still unbanked; this is its false-negative twin and is unreported in any register.
- **reproduction:**
  Minimal (verbatim):
  ```
  capability HttpNet: Net hosts ["api.github.com"] max_response_bytes 64 connect_timeout_ms 100 total_timeout_ms 200
  world w { capability HttpNet: Net  capability PrintCapability: Print }
  fn go(net: HttpNet, out: PrintCapability, path: String) -> Int { let c = net.host("api.github.com"); let r = c.get(path); let _ = out.print(r); 0 }
  fn main(net: HttpNet, out: PrintCapability) -> Int { let _ = go(net, out, "/x"); 0 }
  ```
  check (project gate): `E_NO_CAP: callee `go` requires capability `HttpNet`, caller provides `HttpNet`` — required and provided are the same string and it is still refused. Rename the head to `GitHubCapability` (3 edits): **0 diagnostics, check-green.**
  Pack composition (the shipped `oauth_exchange.belay` body copied verbatim plus the calling route):
  ```
  E_SESSION: `public_write` route `/oauth` declares no rate policy (E_SESSION)
  E_NO_CAP: callee `exchange` requires capability `HttpNet`, caller provides `HttpNet`
  ```
  (the E_SESSION is the expected rate-policy gate; the E_NO_CAP is the finding).
- **severity:** Medium (availability/honesty break of the net arc at the check door, on the documented spelling, with a self-contradictory diagnostic; the workaround forces unreviewed renames of the audited declaration text, which changes the declaration hash and demotes the audit grant)
- **recommendation:** Make `CapabilityCompatible` consult the declared-capability table (`AuthorityTable.IsCapability(name)`) instead of the `Type.IsCapability` substring — i.e., a head declared by a `capability` line is a capability, period; keep the substring only for undeclared heads' legacy M2 boundary. Add one project-level regression: a net capability passed across a call with the `HttpNet` spelling must be check-green.

## 2. P11-NET-6 re-verified at HEAD: the `Response` record is still untyped — the hostile-body echo hole is open

- **level:** security
- **surface:** `check/net.go:81-104` (NetHost methods return `Result<Response, NetError>`) + `check/construct.go:538-540` (`fieldAccessType` fall-through to `UnknownType()`); GRAMMAR §5117 declares `Response { status: Int, body: Tainted<String> }`
- **verdict:** CONFIRMED (re-verification of pass-11 P11-NET-6 at `d6465c5` — the F5 fix batch has **not** landed)
- **finding:** `Response` remains a reserved Base name with no checker field table, so `resp.body` and `resp.status` are opaque `Unknown`s admitted by every sink. All three pass-11 legs reproduce at HEAD, now isolated from the E_NO_CAP noise (finding 1) by spelling the head `GitHubCapability`: (a) a route-return-style helper returning `resp.body` as a clean `String` is check-green — a hostile foreign body flows into a validated position with no `E_TAINT`, contradicting GRAMMAR's "the body is `Tainted` until validated"; (b) `let s: String = resp.status` is check-green while `status` is an Int at run time; (c) end-to-end on the scripted transport, the program printed the hostile body and exited 0.
- **reproduction:** probe `response_test.go` (`TestP12AResponseUntyped2`): check diags = **0**; scripted run with `SetNetResponses{"api.github.com\x00/": {Status:200, Body:"PWNED-BY-FOREIGN-BODY"}}` → stdout `PWNED-BY-FOREIGN-BODY`, exit clean, no E_TAINT. Control (unchanged from pass 11, still true): a `Tainted<String>` parameter returned as `String` is refused `E_TAINT` — so the hole is the missing Response field table, not the taint engine.
- **severity:** Medium (unchanged from pass 11: an echo hole — attacker-controlled bytes reach clean `String` sinks, including route returns and interpolation — not a new egress path)
- **recommendation:** unchanged — give the checker a Base field table `Response { status: Int, body: Tainted<String> }`; the `body_json` binder already proves the typed-decode half.

## 3. The net foreign is a second-consumer public-egress proxy, and the net arc never names the trusted-caller boundary

- **level:** security
- **surface:** `cmd/belay-net/main.go:107-194` (the request args carry no allow-list) vs `.redteam/net-capability-design.md` (layer table: "the foreign ENFORCES it"; TCB §"the audit covers the transport's policy enforcement") and `docs/GRAMMAR.md` NET-1/NET-2; contrast `docs/DATA-PLANE-AUDIT.md` "the foreign trusts its caller" for `go.sqlite`
- **verdict:** CONFIRMED (empirical)
- **finding:** The host allow-list lives only in the checker. The harness protocol args are `{op, host, path, method, body, max_response_bytes, connect_timeout_ms, total_timeout_ms}` — no allow-list, no scope claim, no MAC. Any process that can spawn `belay-net` and speak one JSON line is an **unrestricted public-Internet HTTP client** (the foreign's own range check is the only policy): in this pass the probe itself acted as that second consumer and drove the production foreign directly to a real 200 from `example.com` with no program and no allow-list anywhere. The db arc named and graded exactly this class (P6-001/002, "scope enforcement governs callers that speak the protocol", plus the TR-3 attested tier that removed raw ops from the attested wire); the net arc's design note and GRAMMAR section have **no equivalent boundary statement** — the note's table implies the foreign enforces the policy, which is structurally impossible for the allow-list. Residual blast radius is bounded (public egress only; RFC1918/loopback/IMDS refused), but the audit story ("the human audit grants the transport") is what a second consumer inherits for free.
- **reproduction:** `net_test.go` `TestP12FNetForeign` — the probe (outside any program) ran `belay-net` with `{"op":".request","host":"example.com",...}` and received `{"ok":true,"result":{"status":200,"body":"<!doctype html>…Example Domain…"}}`. No refusal is possible: the allow-list is not an input the foreign accepts.
- **severity:** Medium (an unnamed TCB boundary, not a language break: the db precedent shows the shape the net docs must adopt)
- **recommendation:** Mirror the DATA-PLANE-AUDIT statement for net ("the allow-list is a language guarantee; the foreign trusts its caller — anyone with stdio access is a public client, range-checked only"), and name the net analog of TR-3 (a MAC'd scope claim carrying the allow-list, verified by the foreign) as the declared future. Optionally pass the declared allow-list in each request now and have the foreign refuse hosts outside it — one field, defense-in-depth at the true boundary.

## 4. The SECRETS design leaves the fs-capability read path open: "agent-unreadable" is asserted, never mechanized

- **level:** security (design, DRAFT note — `.redteam/secrets-design.md`)
- **surface:** secrets-design.md §"The architecture" (store row: "`.belay-secrets` living ABOVE the source … human-authored, agent-unreadable, harness-read") and §"Honest limits" vs `interp/fsreal.go:111-134` and `docs/GRAMMAR.md:72` (`WorldDecl` accepts `fs_root: STRING` with no confinement)
- **verdict:** CONFIRMED (design gap; mechanism chain code-anchored, end-to-end leg [static] — the arc is unbuilt)
- **finding:** The design's central invariant — the agent never touches secret values — rests on the store being "agent-unreadable". But the store is a **file above the source root**, and the language's file authority is exactly as agent-writable as the secrets declaration the note itself flags ("names are agent-writable: the world declaration is agent-writable"). `ResolveFSRoots` accepts **absolute** `fs_root` paths (only "exists and is a directory" is checked — `fsreal.go:129-134`; GRAMMAR even documents `fs_root: "../fixtures"`), so an agent-written world can declare a root covering the human's home directory; a program with an `FsCap` then reads `.belay-secrets` with `fs.read` and receives `Tainted<String>` — not a `Secret<T>` — so the entire `E_SECRET_LEAK` anti-oracle (which guards the *type*, not the *file*) never engages. The note has **zero interaction rows** with `fs_root`/`FsCap`/Landlock (grep: no match), and the db arc's own hard-won honesty ("file-readable = full data access") implies the conclusion: the plaintext store is one declared root away from the agent's code. The `--fs-real` + Landlock story confines serve to *declared* roots — a declared malicious root is admitted by construction.
- **reproduction:** document path + chain: `secrets-design.md` store row → `fsreal.go:111` (`filepath.IsAbs(candidate)` accepted) → `GRAMMAR.md:72` world grammar → no design row closes it. Empirical anchor that the mechanism is live: `belay run` today accepts a world declaring `fs_root: "<home>"` (content-check = directory exists) and `fs.read` inside it. The end-to-end `.belay-secrets` read is [static] — the store does not exist yet; the gap is in the note as written, before SE-1/SE-2 build it.
- **severity:** Medium for a DRAFT note pre-launch (this is exactly the arc's headline claim: "agents write code; humans own secrets")
- **recommendation:** One new design row before SE-1: worlds that declare `secrets [...]` must either refuse `fs_root`/`FsCap` entirely, or the door must deny-list the resolved `.belay-secrets` path in every fs surface (`ResolveFSRoots` refusal + the Landlock ruleset's omission list + the foreign's `fs` methods), stated as "the store is unreachable from any declared root" with a test.

## 5. Foreign path-content residuals: an attacker-chosen `Host` header reaches the allow-listed origin; spaces go on the request line

- **level:** security
- **surface:** `cmd/belay-net/main.go:169` (`url := "https://" + host + path`; no path validation)
- **verdict:** CONFIRMED (empirical; graded Low — egress unchanged)
- **finding:** `c.get(path)`'s path is a clean `String` with no content rule at the checker (`check/net.go:87`, plain String) and no validation at the foreign. Legs driven against the production foreign: **defense held** — CRLF/control characters are refused (`net/url: invalid control character in URL`, so no header injection); `://`-confusion and `dotdot` paths stay pinned to the allow-listed host (dial IP and SNI/TLS are resolved once and pinned — no rebinding); **residuals confirmed** — a path of `@evil.example/` or `https://evil.example/` parses as URL userinfo/host: the connection still dials and TLS-verifies the allow-listed origin, but Go sets the request's `Host:` header to the attacker string, so the allow-listed origin receives a request with an attacker-chosen Host header (observed: Cloudflare 403 delivered to the example.com IP for `Host: evil.example`) — a virtual-host/cache-key confusion primitive against the allowed origin; a space in the path is emitted verbatim in the request target (`GET /a b HTTP/1.1` accepted by the origin as a 404) — a malformed-request-line edge that fails open rather than by policy.
- **reproduction:** `TestP12FNetForeign` rows verbatim in the transcript: `userinfo @ in path` → `{"status":403,"body":"…403 Forbidden…cloudflare…","resolved":["2606:4700:10::ac42:93f3",…]}`; `space in path` → `{"status":404,…}`; `CRLF in path` → `{"reason":"bad request: parse … net/url: invalid control character in URL","refused":true}`.
- **severity:** Low (the SSRF core holds: resolve-once, dial-to-resolved, SNI-pinned; the residual is origin-side request confusion, reachable only via program-authored or validated-clean paths)
- **recommendation:** validate the path at the foreign before composing the URL: require it to start with `/`, refuse `@`, whitespace, and any `scheme:` prefix (a two-line guard + the three golden refusals).

## 6. `belay secrets set/get`: "never agent-invoked" is a prose property with no mechanism

- **level:** security (design, DRAFT note)
- **surface:** secrets-design.md §"The architecture" (store row: "interactive prompt, never shell history, never agent-invoked") and §"Honest limits" (the `get` power is admitted; the `set` power is not)
- **verdict:** CONFIRMED (design gap, [static] — SE-2 unbuilt)
- **finding:** The honest-limits section concedes that anything invoking the CLI with the user's session can **read** a value. It does not concede the **write** side: an agent that can invoke the CLI can also *provision* — run `belay secrets set stripe_api_key` with a piped value in a non-TTY session and become the secret's owner; the human never sees a prompt or a value, the audit then shows a legitimate-looking human-provisioned name, and "humans own secrets" degrades to a convention the agent can silently satisfy. Nothing in the note requires a TTY, a confirmation step, or provenance recording in the store. The 1Password/Vault research rows the note cites all treat the *store write* as the trusted operation; the note only engineered the read path.
- **reproduction:** design-note path (§Store row + §Honest limits); no mechanism named anywhere that binds `set` to a human.
- **severity:** Low-Med for a DRAFT note (cheap to close now, expensive after SE-2 ships and the behavior is load-bearing)
- **recommendation:** add one design row: `set` requires an interactive TTY and refuses piped input, and the store records per-name provenance (`set-by: interactive` timestamp) that the run preamble prints; name the residual (an agent with the user's terminal session is inside any such boundary, as with `get`).

## 7. The public-flip wiki sync has no automated SCRUB gate — the mirror publishes first and verifies never

- **level:** security
- **surface:** `.github/workflows/wiki.yml` (caveat (c): "Any file carrying SCRUB flags must be verified clean BEFORE this workflow ever runs in public: the scrub list … is the checklist") — the workflow itself has no such step
- **verdict:** CONFIRMED (mechanism; corpus scan clean today)
- **finding:** The workflow mirrors **every** `.redteam/**/*.md` verbatim to the public wiki on every push to `main` that touches `.redteam/**` (`find .redteam -type f -name '*.md'` → `AUDITS/…`, plus `rsync --delete`). The SCRUB verification the caveats require exists only as prose in a comment and as a checklist "in the consolidation/disposition map (1a07a88)" — no step reads it, greps for markers, or fails the sync. The publish is therefore ordered *before* the verification by construction: one commit that carries flagged material (or is malicious) is public the moment CI runs, and the cleanup is a wiki-history problem, not a repo one. A scan of the current corpus found **no** personal paths, credentials, or key material (the single hit is a deliberate symlink-target note in a `.txt` fixture, which the `*.md`-only find does not mirror); the finding is the missing gate, not a live leak. Rider (cosmetic): `docs/_Sidebar.md` links STATUS and HISTORY pages that no `docs/*.md` provides and the workflow never generates — dead links at flip.
- **reproduction:** the workflow source above; `grep -r SCRUB .redteam` → no marker exists in the corpus today, so nothing distinguishes a scrubbed file from an unscrubbed one mechanically; the sidebar's STATUS/HISTORY rows vs the `docs/` listing.
- **severity:** Medium (one-commit blast radius on a public surface at flip)
- **recommendation:** add a step before assembly: `grep -rl 'SCRUB' .redteam && exit 1` (plus the named scrub-list entries as a literal checklist file the step consumes), and fail the sync rather than warn; generate `STATUS.md`/`HISTORY.md` stubs or drop the sidebar rows.

## 8. Pass-11 fix verification at `d6465c5` (defense-held rows)

- **level:** security
- **surface:** `cmd/belay-net/main.go` (F1/F2), `interp/gym.go:678-684` (F4), `check/scope.go:1247-1330` (F3)
- **verdict:** DEFENSE-HELD (fixes landed and were re-driven empirically)
- **finding/reproduction:** (a) **P11-NET-1 closed**: `max_response_bytes 9223372036854775807` → `{"refused":true,"reason":"max_response_bytes out of range"}` (the `> 1<<40` ceiling); the `1<<40` ceiling itself serves a real 200 body. (b) **P11-NET-2 closed**: `100.64.0.1` → "refused …: CGNAT 100.64.0.0/10"; `0.1.2.3` → "refused …: 0.0.0.0/8"; the multicast label is fixed (`IsMulticast` before the link-local label). (c) **P11-NET-5 closed at the runtime tier**: `capabilityMethods` has `case "net": return []string{"host"}`; `VerifyWorld` returns ok and the interp → declared `go.net` surface → production foreign → real TLS fetch of `example.com` ran end-to-end green (`Result.ok(Response{status: 200, …})`). (d) **P11-NET-3 landed**: `checkScopeEscape` now refuses `-> NetHost` returns ("F-I: the same R6-rule-5 refusal for the sealed NetHost scoped client", `check/scope.go:1247-1256`); the `chan<Sealed>` structural hole's status at HEAD was not re-probed this pass (pass-11 F3's chan half) — carried, not challenged.

## 9. Numeric tier probes — the scale-homogeneity assumption verified, the Interval boundary held

- **level:** security
- **surface:** the Map key invariant (`bel_key_eq`'s scale check vs the scale-blind `bel_key_cmp`, pass-11's "scale-homogeneous per map" premise) and `interval(lo, hi)` (GRAMMAR NT-2)
- **verdict:** DEFENSE-HELD (x5, empirical both tiers' checker+gym)
- **finding:** Pass 11's cmp/eq-coincidence argument leaned on an asserted premise — maps are scale-homogeneous. Verified adversarially at HEAD: an annotated mixed-scale literal `[2.50: 1, 2.500: 2]` on `Map<Decimal<2>, Int>` is refused `E_TYPE: got Decimal<3>, want Decimal<2>` (twice, one per key); the unannotated form is refused (`collection literal requires a type`); and **no scale coercion exists in either direction** (`let a: Decimal<3> = 2.50` refused; `let a: Decimal<2> = 2.5000` refused) — so the checker can never produce a mixed-scale map and the scale-blind compare can never see a `compare==0 ∧ ¬equal` pair. `interval(2.00, 5.00)` constructs `[2.00, 5.00]`; the swapped literal `interval(5.00, 2.00)` is refused at check with `E_CLAIM: interval lower bound 5.00 exceeds upper bound 2.00`, matching GRAMMAR NT-2 exactly. (Note: a capitalized unknown call `Interval(5, 2)` is check-green and dies at run with `E_RUNTIME: unknown function: Interval` — GRAMMAR rule 7 documents bare/unresolved-capitalized calls as opaque "not rejected", so this is ratified behavior, not a finding; recorded because the lowercase twin `notARealVerb(5)` behaves identically and both are run-late failures worth one honesty line in the docs.)

---

## Summary

| verdict | count |
|---|---|
| CONFIRMED (new) | 4 — finding 1 (Med), finding 3 (Med), finding 5 (Low), finding 7 (Med) |
| CONFIRMED (re-verification of prior work) | 2 — finding 2 (Med, P11-NET-6 still open), finding 4 (Med, design) — plus finding 6 (Low-Med, design) |
| DEFENSE-HELD / fix-verified | 2 rows (findings 8, 9) covering 8 pinned behaviors |

**Verdict for a security-focused maintainer before public release:** the transport and numeric cores are in good shape — every pass-11 fix I re-drove landed and held, the SSRF spine (resolve-once, dial-to-resolved, CRLF refusal, mid-read cap, widened range checks) is real, and the numeric tier's scale discipline survived a dedicated bypass attempt with zero holes. The proposition's weak points are elsewhere: (1) the net arc's own spelling is rejected by the project gate (`HttpNet`, finding 1) — the audit surface currently refuses the documented signature and quietly rewards a rename; (2) the hostile-body taint contract is still unimplemented at the type layer (finding 2) while the GRAMMAR section states it as fact; (3) two boundary statements the repo teaches as strengths (the db arc's "the foreign trusts its caller", the secrets arc's "agent-unreadable store") have net/secrets twins that are asserted but not mechanized (findings 3, 4, 6); (4) the public flip's one safety gate exists only as a comment (finding 7). None of these is a laundering path to unauthorized egress; all four are honesty gaps that the language's own doctrine treats as first-class. I would not block the flip on 3/5/6, but findings 1, 2, 4, and 7 are the pre-release fix list.

**Method note:** the repo-root `belay` binary is stale (predates Decimal and the net arc); every empirical result above was produced by driving the current source through the CLI's own entry points via the probe module at `.redteam/p12/goprobe/` (external to the target at pass time; `go.mod` replace; no target file created, edited, or deleted). The stale binary itself is worth a maintainer action: refresh it before the public flip so `belay` on PATH does not predate the season-two surface.

---

**Corpus provenance:** the pass itself wrote the original register outside the tree (read-only against the target; the write-guard inside `belay/.redteam/` confirmed nothing in the target was modified). The register and its probe module + fixtures were committed into `.redteam/` on 2026-12-11 with only mechanical edits: the absolute probe path rendered repo-relative, this `Date` header, and this provenance note. Findings, reproductions, and transcripts are verbatim. At pass time the probe lived outside the tree; it is committed at `.redteam/p12/` (the `*.md`-only wiki mirror does not publish the Go sources). The `go.mod` replace is now relative (`../../..`) so the module works for any clone location.
