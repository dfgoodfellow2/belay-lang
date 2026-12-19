# Pass 13 — design/spec red team (hy4-flash), RELAUNCHED

**Date:** 2026-12-19
**HEAD under audit:** `da6955318520c693c9c38a418178d57535b86636` (main; pass 12 `d6465c5` is an ancestor)
**Model/lineage:** Hy4 Flash (provider `opencode-go`, model id `hy4-flash`) — design/spec lane, independent pass
**Level:** design/spec — what the DOCS claim vs what the TREE does
**Scope:** the front-door README, site thesis, policy files, falsifiable-thesis mechanisms, GRAMMAR spec surface, and the new-adopter design debt. Probes run in the mandated order (1 → 5); every finding appended as it was confirmed.

## Discipline

- A doc claim that the tree **contradicts** is **High**; a stated measurement with **no mechanism** is a finding; pure design debt is **Medium/Low**.
- Evidence is `file:line` from the audited tree, plus verbatim CLI output where the probe was cheap.
- Claims that **HELD** are recorded too (a green cross-check is not silence).
- Prior-corpus discipline: `.redteam/AUDITS.md` and the pass-11/12 registers were consulted; already-ruled positions are cited and not re-litigated.
- The repo-root `belay` binary is prebuilt; probes that need current bytes use `go build ./cmd/belay` into `/tmp/opencode/` as needed. The target tree is not written to except this findings file.

## Ranked findings

_(filled in at close-out; per-finding sections appended below in probe order)_

## Claims that HELD

_(appended during the probes)_

## The three most damaging

_(filled in at close-out)_

---

## Probe 1 — The docs claims vs the tree

### F1 (High) — README's law-conformance honest-limit row is stale: it denies a transitive composition that GRAMMAR documents and the tree implements & pins

- **surface:** `README.md:22` (the `Law conformance [today]` row) vs `docs/GRAMMAR.md:624-634`, `check/proof_fixpoint_test.go:11-16,221-397`, `check/project.go`+`check/proof.go` (landed in `8cc05ca`), `README.md:41` ("Every `[today]` row is exercised by the test suite or the pinned corpus").
- **claim:** README line 22: *"Stage-1 scope is direct callees only: a callee's proven ensures is assumed at its call site, one level; **transitive closure is future work**."*
- **tree:** GRAMMAR line 624-634 ("The call-result rule: proofs compose through the call chain") states the opposite outright: *"a bounded fixpoint over the declaration graph propagates each function's proven guarantees to its callers, so a guarantee earned at the leaf reaches every call above it in the chain — forward references included, in any declaration order."* `check/proof_fixpoint_test.go` pins five scenarios (direct chain, forward-order chain, contract-less intermediary → UNKNOWN, cycle → UNKNOWN+terminates, conformance in both orders). Verified at HEAD: `go test ./check/ -run 'Fixpoint' -count=1 -v` → all five PASS (`TestProofFixpointDirectChain`, `...ForwardChain`, `...NoContractIntermediary`, `...CycleStaysUnknownAndTerminates`, `...ConformanceBothOrders`). Commit `8cc05ca` touched exactly `check/project.go`, `check/proof.go`, `check/proof_fixpoint_test.go`, `docs/GRAMMAR.md` — the README was **not** updated.
- **verdict:** CONFIRMED (verbatim contradiction + passing tests). The front-door honest-limit row under-reports the shipped capability; the spec (GRAMMAR) and the implementation agree with each other and disagree with the README. A fresh agent reading "transitive closure is future work" will not use the compositional proof, will reproduce work, and will misjudge the maturity of the conformance tier.
- **fix:** Rewrite `README.md:22`'s Stage-1 sentence to match GRAMMAR §"The call-result rule": proven guarantees compose through the call chain by a bounded fixpoint (forward refs included), with the *two real* honest gaps — a call-graph cycle and a contract-less intermediary both stay UNKNOWN. Cite `check/proof_fixpoint_test.go` as the pin. Keep the per-binding entailment / two-query / three-verdict parts (those held).

### HELD (probe 1 cross-checks)

- **146/146 corpus** (`README.md:11,25,136`): CONFIRMED — `/tmp/opencode/belay-p13 test` emitted `"counts":{"pass":146,"fail":0,"total":146}`; every row `verdict:"pass"`. The count and the pinned-verdict claim hold exactly.
- **Deploy-guide `[today]` row** (`README.md:38`): HELD — `.github/workflows/release.yml`, `Dockerfile`, `nfpm.yaml` all exist; DEPLOY.md:8-13 describes the smoke job. (The earlier `a0c0dbf` "reconcile the deploy-docs row" landed.)
- **DEPLOY.md flags vs CLI** (`docs/DEPLOY.md:28,62,89,127`): HELD — `belay serve` declares `--listen` (`cmd/belay/serve.go:214`), `--secrets-key-file` (`serve.go:230`, help = `secretsKeyFileHelp`); the DEPLOY.md:92-102 verbatim help block matches `cmd/belay/secrets_unlock.go:37` byte-for-byte. `--tpm2-device` and `ImportCredential` are correctly attributed to systemd-creds, not to a belay flag. `Dockerfile` builds `./cmd/belay` CGO-off on `distroless/static-debian12:nonroot` — matches DEPLOY.md:19-21.
- **Secrets hints vs real CLI verbs** (`README.md:160`, `docs/DEPLOY.md:143-145`, `cmd/belay/main.go:129`): HELD — the help says `secrets init|set|list|get|generate`; `cmd/belay/secrets_cli.go:59-76` dispatches exactly `init/set/list/get/generate` (no more, no fewer). The "agents must never invoke" rule is repeated consistently in `main.go:131-132`, `new.go:237-239`, `secrets_cli.go:42`.
- **`belay new` "stage-and-rename atomic"** (`README.md:29`): HELD — `cmd/belay/new.go:72-121` builds in `os.MkdirTemp(".",".belay-new-")`, runs pin+check inside the staged tree, and only then `os.Rename(root,name)`; `defer os.RemoveAll(stage)`. The pass-11 `P11-SC-1` partial-project defect was fixed in `97e7cc7`.
- **Site status claim** (`site/index.html:93-99`): HELD — the status section deliberately carries no counts/benchmarks; the thesis section is the one that carries falsifiable-measurement claims (developed in probe 3).

---
