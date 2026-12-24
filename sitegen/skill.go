package main

import (
	"fmt"
	"strings"
)

// skillMd emits the agent skill card: the SKILL.md-style install for coding
// agents, served at public/skill.md (site-root /skill.md), the same
// raw-markdown-at-a-stable-URL agent surface as llms.txt.
//
// The distillation discipline mirrors the landing page's: the prose is a
// compact paraphrase of the checked docs (docs/SKILLS.md, docs/RULES.md via
// the agent-index blocks), and every fenced ```belay snippet is inserted from
// the skill gate's verified result — the same sources the in-module compiler
// just accepted (or refused with the pinned code). The card cannot drift from
// the verified truth, because it does not carry its own snippets at all.
//
// Progressive disclosure: the card ends with pointers to the full docs (the
// Tour, the golden path, the docs mirror, the pack shelf); it deliberately
// does not duplicate SKILLS.md.
func skillMd(gate skillGateResult) ([]byte, error) {
	pick := func(name string) (string, error) {
		src, ok := gate.Sources[name]
		if !ok || src == "" {
			return "", fmt.Errorf("skillMd: skill gate has no verified source for %q", name)
		}
		return src, nil
	}
	names := []string{
		"skill_shape", "skill_identity",
		"broken_no_identity", "repaired_no_identity", "broken_taint",
	}
	subs := make([]string, 0, 2*len(names))
	for _, name := range names {
		src, err := pick(name)
		if err != nil {
			return nil, err
		}
		subs = append(subs, "@"+name+"@\n", src)
	}
	out := strings.NewReplacer(subs...).Replace(skillCardText)
	return []byte(out), nil
}

// skillCardText is the card's prose with one placeholder per gated snippet.
// The placeholders sit alone on their lines between the ```belay and ```
// fences, so the emitted fence content is byte-identical to the verified
// source (which carries its own trailing newline).
const skillCardText = `---
name: belay
description: Use when writing, reviewing, or debugging Belay programs and backends — the security-first, agent-first backend language whose review unit is the signature: parameter types name the authority a body holds, contracts and laws are machine-checked, and anything undecided is reported, never assumed. Distills the five declaration kinds (fn/route/law/runloop/contract lines), the check/proof/run/serve/build doors, taint and its discharge, the identity/Principal/DbScope model, the sealed secrets store, the pinned-runloop spine, and the top operational gotchas (test timeouts, the parity harness, the pinned corpus); ends with pointers to the full docs.
---

# Belay: the agent's skill card

Belay is a language for backends that agents write and people approve without
reading line by line. The unit of review is the **signature**: read it top to
bottom — the parameters are the authority the body may use, the contract is
what it must prove, and the body is the only unchecked part. If the signature
is right, the body has nowhere to hide. The thesis in one line: the step nobody
wrote is the bug — a forgotten login check, an unaccounted route, a missing
claim. In Belay those omissions are compile errors or explicitly accounted
entries, never silent defaults.

Install and scaffold: ` + "`go install github.com/belay-lang/belay/cmd/belay@latest`" + `,
then ` + "`belay new <name>`" + ` emits the golden path as a checked, pinned, runnable
skeleton — the generator checks its own output and exits nonzero if it is not
green. "Compiles" below means **check-green**: the checker accepts the program.

## The five declaration kinds

A backend has five kinds of declaration: ` + "`fn`" + ` (a checked body), ` + "`route`" + ` (an HTTP
entry point), ` + "`law`" + ` (a claim quantified over values), ` + "`runloop`" + ` (a closed handler
loop over a durable inbox), and contract lines (` + "`requires`" + ` / ` + "`ensures`" + `) that
cite verbs. Declare roles and data scopes first. A field guard like
` + "`balance >= 0`" + ` is proved at the construction site, not deferred to the runtime;
` + "`belay proof`" + ` (needs z3) decides the full verification-condition set, and its
exit 3 means undecided — never failure.

` + "```belay" + `
@skill_shape@
` + "```" + `

## Identity: Principal, scopes, taint

Every route is identity-required by default. A route with no ` + "`Principal`" + ` must be
` + "`public`" + ` (read-only anonymous: health, login) or ` + "`public_write`" + ` (a named
anonymous write: non-GET, ` + "`at_most`" + ` required, tainted string inputs).
` + "`DbRead`" + ` and ` + "`DbWrite`" + ` carry ` + "`binds_identity`" + `, so a declaration that takes one
must also take a ` + "`Principal<Role>`" + `; a ` + "`DbScope`" + ` is the exception because only
` + "`db.scoped(p)`" + ` produces it.

` + "`Principal<R>`" + ` is sealed: no constructor, literal, cast, or foreign return —
` + "`identity.login`" + ` and ` + "`identity.bind`" + ` mint it, and ` + "`db.scoped(p)`" + ` derives the data
view. Request strings are ` + "`Tainted<String>`" + ` by declaration, and taint discharges
only through an explicit validate/sanitize step (or a declared body schema,
where every string leaf arrives ` + "`Tainted`" + ` by definition): tainted data in a
clean position is ` + "`E_TAINT`" + `, a compile error, never a runtime warning.

` + "```belay" + `
@skill_identity@
` + "```" + `

## Data: scoped verbs only

` + "`db.scoped(p)`" + ` is the only row view. On a ` + "`DbScope<S>`" + `: ` + "`rows()`" + `, ` + "`row(id)`" + `,
` + "`count()`" + `, ` + "`sum(.field)`" + `, ` + "`avg(.field)`" + `, ` + "`min(.field)`" + `, ` + "`max(.field)`" + `; a write principal
(` + "`Principal<Role, Write>`" + `, CSRF-verified) adds ` + "`update(id, row)`" + ` and
` + "`delete(id)`" + `; the raw one-shots are the ` + "`_for`" + ` forms (` + "`rows_for(p)`" + `,
` + "`count_for(p)`" + `, and so on). There is no unscoped query and no unscoped
aggregate. A miss is ` + "`LookupError.missing`" + ` for both "does not exist" and "not
yours" — the anti-oracle rule. Rows are db-owned opaque values: a program can
read, update, or delete a row but cannot fabricate one. Empty sets are
decided, not inherited: ` + "`sum`" + ` and ` + "`count`" + ` are ` + "`0`" + `; ` + "`avg`" + `/` + "`min`" + `/` + "`max`" + ` are
` + "`err(LookupError.empty)`" + `. Never count rows in a loop when an aggregate answers
the value.

## Iteration: bounded, exit-less loops

The collection loop ` + "`for row in s.rows()`" + ` walks the finite collection exactly
once, in order, effect-only. The counted loop is ` + "`for i in 0..n at_most(N)`" + ` —
` + "`at_most(N)`" + ` is **not optional**: the declared cap caps the trip count and a
real trip count above it fails closed. There is no ` + "`break`" + `, ` + "`continue`" + `,
` + "`return`" + `, or ` + "`goto`" + `; filter first with a comprehension, and use aggregates
for values, loops only for effects.

## The spine: a pinned runloop

A service is an event grammar folded through pure state by a closed loop, then
pinned by its trace. The state is a ` + "`type`" + ` of records changed only by
` + "`{ s | field = v }`" + ` — no mutation, no setters. The runloop header names the
inbox enum, the ` + "`capacity`" + ` (backpressure, not a drop), the ` + "`drain at_most(N)`" + `
(cannot silently truncate), the ` + "`state`" + `, the ` + "`init`" + `, and one arm per variant
with no ` + "`else`" + ` — a missing arm is a rejection even when the trace never
carries that variant. A handler leads with ` + "`p: Principal<Role>`" + ` and still reads
the role back (` + "`p.role()`" + `) and refuses a mismatch — a receipt is not a
boundary; the compile-time boundary is one layer up: two routes with different
` + "`Principal<Role>`" + ` types, so the inbox only sees already-authorized events.

The loop header may declare ` + "`pin \"<file>\"`" + `: the committed replay record —
generated by ` + "`belay pin --update`" + `, never hand-written; an unpinned runloop is
a check refusal. Four checks stand between a claimed pin and a real one: arm
coverage (every dispatch arm exercised), the per-event invariant, the digest
compare at the run door (the first differing event is named), and ` + "`ensures`" + `
over the final state. The doors divide the work: ` + "`check`" + ` refuses an
unpinned/malformed/uncovered record, ` + "`run`" + ` replays, compares, and never
rewrites, ` + "`build`" + ` default-bakes the committed record, ` + "`serve`" + ` never loads a
pin. The worked spine — event grammar, record state, guarded handler, closed
loop — is ` + "`docs/SKILLS.md`" + ` § 5 and ` + "`testdata/apsis_spine.belay`" + `.

## The doors

| Command | What it does |
|---|---|
| ` + "`belay check FILE`" + ` | parse, check, and report obligations; exit 2 on a program error |
| ` + "`belay check --headline FILE`" + ` | print the deterministic claim headline (the consent surface) |
| ` + "`belay proof FILE`" + ` | decide verification conditions with z3; exit 3 is an undecided gate |
| ` + "`belay run FILE`" + ` | execute ` + "`main`" + ` (or ` + "`--route 'POST /login' --param k=v`" + `) in the sandboxed gym |
| ` + "`belay run --events FILE FILE`" + ` | replay a finite runloop trace |
| ` + "`belay serve --listen 127.0.0.1:8080 FILE`" + ` | open the deployment listener (governed flag, loopback-only) |
| ` + "`belay build FILE`" + ` | lower to C and emit a binary — routes, runloop, identity, foreigns |
| ` + "`belay test FILE`" + ` | run laws, contract claims, and the red-team corpus |

The headline is byte-identical for the same program, so a diff means the
authority claims changed — not that a renderer reordered them. Grants are
human-owned files bounded by the repository; an agent requests authority
through ` + "`obligations.json`" + ` and never grants it. Exit 2 is a program error,
3 an undecided proof, 4 a stopped runtime. Diagnostics are structured JSON on
stderr with a stable ` + "`code`" + ` and teaching ` + "`hints`" + `.

## Secrets: the sealed store

Credential values live in a single ` + "`0600`" + ` file sealed with XChaCha20-Poly1305
under a passphrase-derived Argon2id key (the sealed secrets store); names are
stored in the clear, only values are sealed. The checker treats ` + "`Secret<T>`" + `
as a second taint lane: it flows only into declared credential sinks —
anything else is ` + "`E_SECRET_LEAK`" + `. The passphrase prompt reads the tty with
echo disabled and never stdin: ` + "`belay secrets`" + ` is the human's surface, agents
never invoke it, and a forgotten passphrase means the values are gone, by
design.

## First mistakes

| Code | Symptom | One-line repair |
|---|---|---|
| ` + "`E_NO_IDENTITY`" + ` | a raw identity-bound capability with no ` + "`Principal`" + ` | add ` + "`p: Principal<Role>`" + `, or mark the route ` + "`public`" + ` |
| ` + "`E_TAINT`" + ` | clean ` + "`String`" + ` from a request, or tainted data in a clean sink | declare request strings ` + "`Tainted<String>`" + `; sanitize explicitly |
| ` + "`E_LOOP_UNBOUNDED`" + ` | a counted loop with no ` + "`at_most(N)`" + ` | add ` + "`at_most(N)`" + `, or iterate a collection whose length is the bound |
| ` + "`E_LOOP_ESCAPE`" + ` | ` + "`break`" + `/` + "`continue`" + `/early ` + "`return`" + ` in a loop | remove the exit, filter first with a comprehension, or use recursion |
| ` + "`E_BUILD`" + ` | the checker accepts but the C backend cannot lower yet | run the interpreter (` + "`belay run`" + `/` + "`belay serve`" + `); the diagnostic names the seam |
| ` + "`E_POLICY`" + ` | a governed flag (` + "`--fs-real`" + `, ` + "`--listen`" + `) without its grant | ask the human to add ` + "`grant <flag>`" + ` to ` + "`.belay-policy`" + ` |

The two failures every agent hits first, with their repairs — the same pair
the checker gate proves at site-build time:

` + "```belay" + `
@broken_no_identity@
` + "```" + `

Repair: add ` + "`p: Principal<Student>`" + ` and use ` + "`db.count_for(p)`" + `, or mark the
route ` + "`public`" + ` when it reads no per-user data.

` + "```belay" + `
@repaired_no_identity@
` + "```" + `

` + "```belay" + `
@broken_taint@
` + "```" + `

Repair: declare ` + "`name: Tainted<String>`" + ` and keep it tainted until an explicit
validate/sanitize step. (A typed request body is the schema route to the same
discharge: every string leaf arrives ` + "`Tainted`" + ` — a JSON string is hostile by
definition — and a schema fault answers ` + "`400 BadRequest.json`" + `.)

## Operational gotchas

- **Test timeouts.** ` + "`go test ./...`" + ` needs ` + "`-timeout 30m`" + `: the C backend's
  tests (ASan harnesses, differential parity, the compile tier) exceed Go's
  default 10m on a cold cache — a timeout there is not a broken tree.
- **The full suite is the suite.** A package subset is not a green run: an
  increment touching ` + "`docs/`" + `, ` + "`sitegen/`" + `, the corpus, or a shared runtime
  surface runs ` + "`go test -count=1 -timeout 30m ./...`" + ` — the skills verifier and
  the drift pins live in ` + "`cmd/belay/`" + `, and a subset run never sees them.
- **The corpus is the verdict oracle.** 182/182 pinned verdicts (the count
  grows; the README, the gates block, and this card must agree — a counting
  test refuses doc drift, this card included). Every fixture carries a human-owned ` + "`.belay.expect`" + ` sidecar, and
  the nightly verdict-diff gate diffs the artifact against the previous day's:
  a security regression cannot land silently overnight.
- **The parity harness.** The compiled serve tier's wire behaviour is pinned
  byte-identical to the interpreter's by a standing harness driving both doors
  through identical requests — never assume the C tier absorbed a difference.
- **Packs are pinned bytes.** ` + "`belay packs install`" + ` prints the content hash it
  recomputed (the consent line), and check admits only pinned bytes. No
  curator blessing exists in v1 — review the bytes and pin the hash yourself.

## Where to go deeper

- The Tour — the language, construct by construct: [tour.html](tour.html) · source: [docs/TOUR.md](docs/TOUR.md)
- The golden path — complete, machine-checked programs: [skills.html](skills.html) · source: [docs/SKILLS.md](docs/SKILLS.md)
- The docs mirror: [docs.html](docs.html) · grammar and arcs: [docs/GRAMMAR.md](docs/GRAMMAR.md) · E-code reference: [docs/DIAGNOSTICS.md](docs/DIAGNOSTICS.md) · deployment: [docs/DEPLOY.md](docs/DEPLOY.md)
- The pack shelf: [packs.html](packs.html) — machine inventory: [packs.json](packs.json)
- The agent router and its blocks: [llms.txt](llms.txt) · [docs/AGENT-INDEX.md](https://github.com/dfgoodfellow2/belay-lang/blob/main/docs/AGENT-INDEX.md)
- Check a route in the browser: [playground.html](playground.html) · install paths: [install.html](install.html)
`
