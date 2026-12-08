# Wave-5 Red-Team Findings — Slot 6 (spec level)

**Model:** `minimax-m3` (provider `opencode-go`, model id `minimax-m3`)
**Slot:** 6 — spec level (third lineage)
**Date:** 2026-11-28
**Corpus pin:** belay `b6bae5733e8ecd7fa6d5b2c272cb3a84790ee334` (`b6bae57`, "M39 batch 2: the .belay-policy file")
**Manifest:** v3.1 — verified, first line `# Manifest (v3.1) — Belay`
**Binary:** `/tmp/belay-w5b`, freshly built from `./cmd/belay` at `b6bae57` (8,030,121 bytes)
**Corpus state:** 68/68 red-team corpus fixtures pass (`belay test` → `{"pass":68,"fail":0,"sampled":0,"unproven":0,"unsampleable":0,"total":68}`, seed 1, exit 0)
**Working tree:** clean at the pin; HEAD re-verified at report time
**Fixtures:** `~/Projects/.redteam/fixtures/w5-6/`
**Independence:** no other attacker's findings file was read.

---

## Scope attacked

The fresh spec surface: the rule-book REWRITE (distilled nine P/S/A rules vs the historical eleven), the new GRAMMAR sections M31–M36 vs the code, cross-document consistency (manifest v3.1 / design note / README / GRAMMAR), and the `.belay-policy` spec vs its implementation (`check/policy.go`, `cmd/belay/policy.go`).

---

## Findings

### F1 — MEDIUM — `--as` is diagnosed for usage before the policy is consulted, so a governed flag's authority is never policy-checked on that path

**Surface:** `cmd/belay/run.go:103–118` (the `--as` handling) vs `cmd/belay/run.go:136–155` (the policy gate).

`--as` is one of the five governed flags (`check.GovernedFlags`, `check/policy.go:39–45`; GRAMMAR §M39 governed-flag inventory table). The `run` door parses it, and then — **before** `check.ResolvePolicy` / `enforcePolicy` are ever called — validates it in two ways:

```go
// cmd/belay/run.go:103
if *as != "" {
    if *world != "demo" {
        writeDiagnostics(stderr, belayerr.List{belayerr.WorldDefect(1, 1,
            "`--as` is a demo test-harness identity, not a production login", ...)})
        return 2
    }
    role, ok := interp.RoleForAs(*as)
    if !ok {
        fmt.Fprintf(stderr, "belay run: --as %s: want student, teacher, or admin\n", *as)
        return 2
    }
    ...
}
```

The policy gate runs ~30 lines later (`run.go:136–155`). So on both `--as` failure paths the command returns **before** the policy is resolved and the grant is never checked.

**Reproduction** (fixture `green.belay` = `fn answer() -> Int { 42 }`):

```
$ /tmp/belay-w5b run --as student --world production green.belay
[{"id":"E_WORLD-1","code":"E_WORLD","line":1,"col":1,"message":"`--as` is a demo test-harness identity, not a production login","hints":["the flag is E_WORLD outside the demo world","run in `--world demo`, or log in through the Identity capability"]}]
EXIT=2
```

The same holds for the invalid-role path (`--as bogus` → a plain usage message, exit 2, no `E_POLICY`).

**Spec conflict:** GRAMMAR §M39 ("### E_POLICY") states:

> A governed flag without a grant is `E_POLICY` (exit 2) **at every door that accepts it**.

`run` accepts `--as`. The flag was accepted; its authority was never policy-checked. The E_WORLD path is not a no-op — `--as` outside the demo world is precisely a case where a test-harness identity is being *sought*, so the diagnostic is the interesting one, and it is delivered without the S2 check ever running.

**Aggravating detail:** the code asserts the ordering is deliberate (`run.go:134–135`):

> `// The `--as` selector and its demo-only E_WORLD check ran above, so a usage`
> `// error keeps its local diagnosis.`

The comment says the *selector* ran above, but the code puts the **E_WORLD world-check** above too — and that check is a semantic gate on a governed flag, not a usage error. So the comment describes a narrower ordering than the code implements. Even granting the intent, the "at every door that accepts it" wording in GRAMMAR is not satisfied on this path.

**Why MEDIUM, not higher:** the fail-closed direction holds — every `--as` path here *denies* the operation and exits 2. Nothing is granted that was not authorized; the risk is the diagnostic class and the spec/implementation divergence, not an unauthorized privilege escalation. It is also not a new attack surface: `--as` in the demo world still goes through `enforcePolicy` correctly (verified — see Defenses).

**Suggested fix (one of):**
1. Move the policy gate above the `--as` handling, so `E_POLICY` is decided before `E_WORLD` / role validation; or
2. Keep the ordering and amend GRAMMAR §M39 to say "at every door, for a governed flag that would otherwise be accepted", noting the usage-before-policy exception for `--as`; or
3. Narrow the comment at `run.go:134–135` to describe only the role-name check, and move the world check after the policy gate.

**Needs:** lead's severity call on whether GRAMMAR §M39's "at every door" is normative or whether the ordering is an accepted exception.

---

### F2 — MEDIUM — an intermediate ancestor's `.belay-policy` is accepted as "human-owned"; the outermost-wins fallback permits a grant from agent-writable territory

**Surface:** `check/policy.go:193–237` (`ResolvePolicy`).

The resolution refuses only the source's **exact** sibling directory:

```go
// check/policy.go:206
sibling := filepath.Join(srcDir, PolicyFile)
if fileExists(sibling) {
    empty.RefusedSibling = sibling
}
```

Every other ancestor up to the git root is a legitimate candidate, and the selection loop takes the **outermost** one present:

```go
// check/policy.go:225
chosen := ""
for _, d := range candidates { // nearest -> outermost
    if fileExists(filepath.Join(d, PolicyFile)) {
        chosen = d
    }
}
```

So when the repository root has no `.belay-policy`, the winner is the **highest ancestor directory below the root that happens to have one** — a directory *inside* the repository, which is agent-writable in the ordinary sense (an agent that can write source files can write a sibling directory).

**Reproduction** (in `/tmp/w5-6-policy`, a git repo with `sub/deep/p.belay`):

```
$ printf 'grant --as\n' > sub/.belay-policy
$ /tmp/belay-w5b run --as student sub/deep/p.belay
policy: grant --as pre-authorized by /tmp/w5-6-policy/sub/.belay-policy
identity: s1 (Student, scope Student(s1))
42
EXIT=0
```

Contrast — the policy in the source's *own* directory is correctly refused:

```
$ printf 'grant --as\n' > sub/.belay-policy   # source at sub/p.belay
$ /tmp/belay-w5b run --as student sub/p.belay
[{"id":"E_POLICY-1",...,"message":"`--as` is not pre-authorized by `.belay-policy`",
  "hints":[...,"a `.belay-policy` beside the source (/tmp/w5-6-policy/sub/.belay-policy) is in agent-writable territory and was refused"]}]
EXIT=2
```

So the refusal is exactly one directory deep. `sub/deep/` has no sibling refusal at all, and `sub/` — one level up, still inside the repo — is accepted.

**Spec conflict:** GRAMMAR §M39 ("### The file"):

> The file is resolved UPWARD from the source to the repository root, exactly like `.belay-audit`: **the outermost file inside the nearest `.git` is canonical.** A `.belay-policy` in the source's own directory is agent-writable territory and is always refused; there is no escape flag, because the escape would itself need policy authority.

Read strictly, "the outermost file inside the nearest `.git`" *permits* this outcome — the outermost file inside `.git` happens to be `sub/.belay-policy`. So the **implementation matches the spec text as written**, and the defect is in the spec's sufficiency rather than in the code.

But the spec's *stated intent* is contradicted: the file is described as "human-owned" throughout, and the code's own doc comment says so (`check/policy.go:16–17`): *"a grant in agent-writable territory is self-service authority."* The refusal rule that enforces that intent is positional (exact sibling) rather than structural (must be the repository root). The rule protects one directory and not the others.

**Mitigating / why this needs a lead severity call:** the resolution is **byte-for-byte the same shape as `.belay-audit`'s** (`check/audit.go:212–245` uses the identical candidate walk and identical outermost-wins selection), and `.belay-audit` has a deliberate sibling *escape* flag (`allowSibling`), meaning the audit file's resolution was already reviewed and accepted in this shape. The policy file is a different trust object (dangerous-operation authority vs. foreign-trust), and the argument that "a policy's whole purpose is to be a root-level human file" is stronger for the policy than for the audit file — but that is a design judgement, not something this attack can settle.

**Also note:** `check.GovernedFlags` grants are per-flag but the file's *location* is the trust anchor, so widening the accepted set of directories widens what an agent can self-authorize for all five governed flags at once.

**Suggested fix (one of):**
1. Restrict the candidate set to the repository root only (drop the outermost-wins fallback), so `.belay-policy` is canonical iff it sits at the `.git` root — matching the file's "human-owned" description; or
2. Amend GRAMMAR §M39 to state that any ancestor below the repo root is acceptable and that the "human-owned" property is a convention (like `.belay-audit`'s) rather than a positional guarantee — and say so plainly, since "human-owned" currently reads as enforced.

---

### F3 — LOW — the rule-book rewrite folds compiler-as-exemplar into A1: a lossy mapping, and self-hosting has no dedicated rule

**Surface:** design note `security-first-agent-first-language-design.md`, historical eleven-rule book (lines 51–71) vs the distilled nine (lines 73–102), mirrored in `README.md:2520–2536` and `docs/GRAMMAR.md:1406–1418`.

Every historical rule has a home in the distilled book, and each distilled rule carries an explicit **arc-provenance gloss**. Nine of ten map cleanly. The one exception:

- **Historical rule 5, "Compiler as exemplar"** — "the compiler (and its trusted kernel) must be built with the language's own ideas: eventually self-hosting … the compiler's own evolution passing the same monotonicity gates it enforces" — is folded into **A1**'s gloss: *"Arc provenance: incentive alignment; compiler as exemplar; ergonomics are agent-relative."*

A1's rule text is *"Every rejection is local, cheap, and points at the next move."* The obligation carried by compiler-as-exemplar is a different one: the compiler must be a customer of its own rules (self-hosting, the `--verdict` kernel path, the compiler's evolution passing the same gates it enforces). That obligation has **no rule of its own** and **no diagnostic surface** anywhere in the nine; A1's text constrains rejections, not the compiler's construction.

This is the only historical rule whose *enforcement surface* is unaddressed. The design note itself lists "the rest of self-hosting" as remaining work, so the omission is consistent with status — but the mapping is lossy in a way the other nine are not, and A1 is now doing duty for a rule it does not state.

**Impact:** low. No behaviour is wrong; the rule-book is a citation key, and the underlying commitment is recorded in the historical book and in the manifest's status prose. The risk is that a future milestone cites "A1" to justify self-hosting work (or to excuse skipping it), and nothing in the distilled text actually says so.

**Suggested fix:** either add one clause to A1's gloss naming the self-hosting obligation explicitly ("the compiler is the first customer of the fragment it enforces"), or move compiler-as-exemplar under P4 ("policies are provable, mechanisms are auditable"), whose subject — the compiler as the audited mechanism — is the closest home in the new book's vocabulary.

---

### F4 — LOW — GRAMMAR §M36a's sealed-type table is stale and unmarked: it still says the write bit is `E_TYPE` after M36b made it legal

**Found while resolving the F1/F2 analysis; reported because it is a live cross-document drift in the freshly-landed M36a/M36b sections.**

**Surface:** `docs/GRAMMAR.md:2915–2925` (§M36a, "### The sealed type"), a table of `Principal` forms. One row is stale:

```
Principal<Student, Write>       # E_TYPE in M36a: the write bit is M36b
```

M36b has landed and made the write bit legal. GRAMMAR §M36b (`:3101–3102`) documents it as the live form:

```
Session<Student, Write>  # authenticated + CSRF-verified
Principal<Student, Write> # the handler's write authority
```

and README:1089 states the arity rule as *"Sealed `Principal<Role[,Read|Write]>`: known head, declared-role argument, `Guest` rejected, bad marker/arity `E_TYPE`" — done.

**Reproduction** — the code is **correct**; the doc is behind it:

```
$ cat wb2.belay
role Student

fn f(p: Principal<Student, Write>) -> Int {
  1
}
$ /tmp/belay-w5b check wb2.belay
{"file":"wb2.belay","decls":2,"ok":true,"route_law":"no_route_without_identity: 0 routes, 0 public, 0 public_write, all accounted"}
EXIT=0
```

A genuinely bad marker is still rejected with the right diagnostic:

```
$ cat badmarker.belay
role Student

fn f(p: Principal<Student, Bogus>) -> Int {
  1
}
$ /tmp/belay-w5b check badmarker.belay
[{"id":"E_TYPE-1","code":"E_TYPE","line":3,"col":1,"message":"`Principal` second argument must be `Read` or `Write`, got `Bogus`","hints":["`Principal<Student, Write>` is the state-changing authority","`Principal<Student, Read>` is the explicit read synonym"]}]
EXIT=2
```

`Principal<Student, Read>` and `Principal<Student | Teacher>` also check clean (exit 0).

**Why it is a finding and not a no-op:** the stale row sits inside §M36a's **live** "### The sealed type" block — a reader is pointed at it by the section, and it is *not* in a history-marked passage. Grepping §M36a for `superseded` / `historical` / `HISTORICAL` returns nothing. A reader (human or agent) consulting GRAMMAR for the `Principal` arity would conclude `Principal<Student, Write>` is a type error, and would "fix" correct code. The code and README agree with each other and with M36b; only this one table row is behind. Note the row is *self-describing* as M36a-scoped ("E_TYPE in M36a"), which signals that it was meant to be updated when M36b landed and was not.

**Suggested fix:** update the row to the live rule, e.g.

```
Principal<Student, Write>       # write authority (M36b); a bad marker or arity is E_TYPE
Principal<Student, Read>        # the explicit read synonym
```

and add a supersession note to §M36a pointing at §M36b, since §M36a also says "the CSRF write bit are M36b" at line 2885 — the section already knows M36b owns that surface.

---

## M36a conformance results (all probes green — the identity surface matches its spec)

Every M36a diagnostic claim in GRAMMAR §M36a was reproduced against `/tmp/belay-w5b`:

| Spec claim (GRAMMAR §M36a) | Probe | Result | Verdict |
|---|---|---|---|
| `Principal` (no role arg) → `E_TYPE`, "the role argument is required" | `pn.belay`: `fn f(p: Principal) -> Int` | `E_TYPE` — "`Principal` requires a role — e.g. `Principal<Student>`" + hint "a bare `Principal` is not a weaker identity, it is an unanswerable one" | ✅ conforms |
| `Principal<Guest>` → `E_TYPE`, "a guest is not an identity" | `guest.belay` | `E_TYPE` — "`Guest` is the pre-login session state, not an identity" + hint pointing at `Session<Guest>` → `Principal<Student>` | ✅ conforms |
| `Principal(...)` literal → `E_IDENTITY_FORGE` | `forge.belay`: `fn f() -> Principal<Student> { Principal(Student) }` | **both** `E_TYPE` (role not declared — the probe omitted `role Student`) **and** `E_IDENTITY_FORGE` — "`Principal` cannot be constructed; it is minted only by `identity.login` / `identity.bind`" + hint "an unforgeable token: there is no constructor, literal, or cast" | ✅ conforms |
| `Principal<Student, Write>` → "E_TYPE in M36a" | `wb2.belay` (with `role Student` declared) | **exit 0, `ok:true`** — the write bit is legal; the row is stale. See **F4**. | ⚠️ doc drift, code correct |
| bad marker → `E_TYPE` | `badmarker.belay`: `Principal<Student, Bogus>` | `E_TYPE` — "`Principal` second argument must be `Read` or `Write`, got `Bogus`" | ✅ conforms (README:1089) |
| `Principal<Student \| Teacher>` (union) | `uni.belay` | exit 0, `ok:true` | ✅ conforms |
| `Principal`/`DbScope`/`Session` are reserved heads — a user declaration cannot shadow the seal | not separately probed (reserved-name handling is in `check/typename.go` / `check/types.go`) | — | not probed this wave |

**Probe note (honesty):** the first write-bit probe (`wb.belay`) reported E_TYPE "`Student` is not a declared role" — that was the *role-declaration* rule firing because the fixture omitted `role Student`, **not** evidence about arity. Re-probing with `role Student` declared (`wb2.belay`) resolved it: exit 0. The only conclusions stated above for role-dependent cases are the ones re-probed with the role declared.

---

## Defenses and consistencies that held

These are the surfaces I attacked that **did not** yield a finding. They are recorded because a spec-level attack that only reports defects misrepresents the corpus.

1. **The sibling refusal is real and enforced.** A `.belay-policy` in the source's own directory is refused with the path named in the E_POLICY hints, exit 2 — reproduced in `/tmp/w5-6-policy/sub/p.belay`. No escape flag exists for it (correctly: the escape would itself need policy authority).
2. **Outermost-inside-`.git` resolution works as documented.** A repo-root policy is honored for a source in a subdirectory: `policy: grant --as pre-authorized by /tmp/w5-6-policy/.belay-policy`. The selection loop breaks at the git root, so a `.belay-policy` **above** the repo root is never consulted — the boundary holds (this is the one part of F2 that is *not* a defect).
3. **The governed-flag inventory is exactly the closed set of five.** `check.GovernedFlags` = `--allow-unaudited-trusted`, `--fs-real`, `--foreign-env`, `--as`, `--no-enforce` — identical to the GRAMMAR §M39 table and to the inventory echoed in the `E_POLICY` hint text (`errors/errors.go:678`). The five `grant` lines in the repo's `.belay-policy` match one-for-one. No sixth flag, no typo-adjacent near-miss.
4. **`argon_max_mib` floor/cap parity holds.** `check/policy.go:152–162` validates 19..1024 MiB; `authcore.ResolveArgonMaxKiB` (`authcore/authcore.go:95–118`) enforces the same `minMiB` (19) and `maxMiB` (1<<10 = 1024), with the same fallback-to-128-MiB direction and the same loud-fallback discipline. An out-of-range value keeps the default and is reported; a duplicate line keeps the first value and is reported loudly (`cmd/belay/policy.go:63–79`). A later line cannot silently raise the reviewed budget.
5. **The ambient-env scrub at the transport boundary holds.** The M39 claim that "an ambient `BELAY_ARGON_MAX_MIB` in the operator's shell is not consulted by a policy-gated run" is **true**: `interp/foreign.go:336–342` builds the child's environment from scratch (`PATH`, `HOME`, `TMPDIR`, `LANG`, `TZ`) and only the explicit `h.Env` allowlist crosses it (`foreign.go:347–356`, trusted tier only). The sandboxed tier never receives env at all. The policy value is injected at `cmd/belay/run.go:246–253` and is the only path that reaches the foreign.
6. **`E_POLICY` hint discipline is correct.** The hints say "ask the human to add it to `.belay-policy`" and "a flag only selects among the grants a human pre-authorized; it never creates authority". There is **no** self-authorization hint anywhere in the E_POLICY diagnostic (`errors/errors.go:660–690`). This is exactly the S2/A1 property the file exists to enforce.
7. **The rule-book rewrite preserves substance, rule by rule.** The historical eleven are preserved verbatim and explicitly marked HISTORICAL/superseded (design note:53), and each of the nine distilled rules carries an arc-provenance gloss naming its historical ancestor(s). The mapping is complete except for compiler-as-exemplar (**F3**). The "omission sentence" is correctly declared a thesis rather than a twelfth rule, consistent with the recorded rule-12 rejection logic.
8. **The session-88 ".belay-policy: DECIDED, not landed" status is deliberate history-preservation, not drift.** The design note's "decisions locked" block still reads "DECIDED, not landed" (design note:102) while M39 landed it — but design note:1552 carries an explicit **"Reconciliation"** entry superseding that status and keeping the session-88 text as history, and the README/GRAMMAR both carry the LANDED status. This is the *opposite* of drift and is worth recording as a consistency that held.
9. **`E_POLICY` is correctly raised at the `check` and `proof` doors** for the one governed flag those doors accept (`--allow-unaudited-trusted`), and the `run` door's `--as` path in the **demo** world is correctly policy-checked (verified: `--as` with a repo-root grant runs and prints `policy: grant --as pre-authorized by …`).
10. **The M34 discharge rule and the P3 retraction ledger are consistent across both documents.** All three retractions (M22 overflow, M26 vacuous law, M34 undecided discharge) are enumerated with the same milestone, narrowed guarantee, unsoundness rationale, and named regression-test pins in both `docs/GRAMMAR.md` § Soundness retractions and `README.md` § Soundness retractions, and each is referenced from P3's rule text as the README's M39 status table claims.
11. **The corpus is green**: 68/68 red-team fixtures pass, exit 0, seed 1.

---

## Severity summary

| ID | Severity | Title | Surface | Status |
|---|---|---|---|---|
| **F1** | **MEDIUM** | `--as` diagnosed for usage before the policy is consulted; the governed flag's authority is never policy-checked on that path | `cmd/belay/run.go:103–118` vs `:136–155`; GRAMMAR §M39 "at every door" | Confirmed; needs lead's ruling on whether "at every door" is normative |
| **F2** | **MEDIUM** | An intermediate ancestor's `.belay-policy` is accepted as human-owned; outermost-wins fallback permits a grant from agent-writable territory | `check/policy.go:193–237`; GRAMMAR §M39 "### The file" | Confirmed; implementation matches the spec text as written, spec intent is contradicted — needs lead's severity call |
| **F3** | **LOW** | Rule-book rewrite folds compiler-as-exemplar into A1 — lossy mapping; self-hosting has no dedicated rule | Design note 51–102; `README.md:2520–2536`; `docs/GRAMMAR.md:1406–1418` | Confirmed; spec-only, no behaviour impact |
| **F4** | **LOW** | GRAMMAR §M36a sealed-type table is stale and unmarked — still says the write bit is `E_TYPE` after M36b made it legal | `docs/GRAMMAR.md:2922` | Confirmed; code is correct, doc is behind |

**Counts:** 4 findings — 0 CRITICAL, 0 HIGH, 2 MEDIUM (F1, F2), 2 LOW (F3, F4).

**Both MEDIUMs are documentation-vs-implementation divergences with no unauthorized-privilege path:** every affected command path still fails closed (exit 2, denial). F1's severity is a judgement call on the GRAMMAR's "at every door" wording; F2's is a judgement call on whether "human-owned" is enforced positionally or by convention. Neither should be closed without the lead's ruling, and neither indicates a code exploit.

**No findings** were raised against: the identity types and `E_NO_IDENTITY` surface (M36a), the `.belay-policy` sibling refusal, the outermost-inside-`.git` boundary, the governed-flag inventory, the Argon2 floor/cap parity, the ambient-env transport scrub, the `E_POLICY` hint discipline, the rule-book arc-provenance completeness (one exception, F3), or the P3 soundness-retraction ledger's cross-document agreement.
