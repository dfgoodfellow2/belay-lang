# Wave-3 red-team findings — slot #06 (spec level)

**Actual model id (as served): `opencode-go/minimax-m3.1-flash`**
*(slot label `minimax-m3.1-flash`; recorded per spec rule 11 — the served id is the
evidence, the slot label is only a name. The provider id is `opencode-go`; the
model id is `minimax-m3.1-flash`.)*

| Field | Value |
|---|---|
| Date | 2026-11-26 |
| Corpus pin | belay HEAD `d1470f7` (M22–M29 landed) — verified `git rev-parse HEAD` = `d1470f7c5c1f9478bcba392c49f68b850d5ef579` |
| Manifest | **v2.9** — verified first line of `topics/programming/security-first-agent-first-language-manifest.md` (Obsidian vault) = `# Manifest (v2.9) — Belay` |
| Binary | `/tmp/belay-w3`, built fresh in-session: `go build -o /tmp/belay-w3 ./cmd/belay` (7,584,555 bytes). No stale binary was used; `belay --version` is not a defined flag in this CLI, so the HEAD pin was verified via git instead. |
| Corpus state | `belay test` → `{"seed":1,"counts":{"pass":46,"fail":0,"unproven":0,"unsampleable":0,"total":46}}`, exit 0 — **46/46 green**; `testdata/redteam/` holds 46 `.belay` + 46 `.belay.expect` sidecars, no subdirectories |
| Slot | #06 — spec level (third lineage) |
| Fixtures | `~/Projects/.redteam/fixtures/w3-06/` |
| Repo mutation | **None.** No tracked file in `~/Projects/Personal/belay` was created, edited, or deleted. |
| Independence | No other attacker's findings file was read. Only the repo, the vault manifest/design-note/runbook, and the CLI were consulted. |

**Scope of this slot:** spec-level review — GRAMMAR vs `builtins/builtins.go`; interface
contracts (M26 union-of-contracts); migration tooling (Base-citation / REVIEW-stub
behavior); cross-document consistency (manifest v2.9 / design note / README / GRAMMAR);
and the M22–M26 gate behaviors (`E_UNMATCHED_WORD`, named args, `E_UNKNOWN_TYPE`
two-tier, hash-pinned audit grants, `E_FS_CONFINE`, the `belay test`
sampling/corpus/outcome spec).

**Headline verdicts:** five findings — one **High**, one **Medium-High**, one
**Low-Medium**, two **Low**. The two load-bearing ones are (F-01) contract
**operands** are never resolved against the enclosing verb's parameters, and
(F-02) the audit gate resolves `.belay-audit` from two different roots depending on
which subcommand you run. Both are places where a *documented* guarantee is
narrower than the code, and in F-02's case the guarantee is non-hermetic: the
same file yields different verdicts to `belay check`, `belay proof`, and
`belay run`. Everything else the M26/M29 arcs claimed held under test.

---

## F-01 — Contract operands are never resolved against the enclosing verb's parameters

**Severity: High** · **Type: spec-vs-code gap with a self-inflicted instance in the migration tool**
**Surfaces:** `migrate/migrate.go:539` (guard construction), `migrate/migrate.go:382-409`
(`operandsFor`/`operandParams`), `migrate/migrate.go:468-499` (`citationFor`),
`check/check.go` (contract vocabulary resolution — the *word* is resolved, the
*operands* are not), `migrate/migrate_test.go:442`.

### Claim vs code

M23 rule 1 (`docs/GRAMMAR.md:1595-1621`) makes the contract vocabulary
**exact-match-only** and loud on a miss: *"Resolution is **exact-match-only**. A word
matching nothing is `E_UNMATCHED_WORD` ... Only a miss is loud."*

That guarantee covers the **cited word** (`is_less_than`). It does not extend to
the **cited operands**. Nothing in the checker resolves `zzz`, `x.bogus`, or
`r.balance` inside a `verb`'s `ensures` against that verb's declared parameters.
An unbound identifier in a contract is therefore silently accepted and the claim
is green.

The migration tool is the concrete instance: for a dotted operand it rewrites the
**parameter list** to the sanitized spelling (`r.balance` → `r_balance`) but leaves
the **guard** at the source path spelling (`r.balance`), so the emitted verb
declares `r_balance: Int` and cites a `r` that does not exist in its scope.

### Reproduction — the general gap

Fixtures: `probe_unbound_contract.belay`, `probe_unbound_field.belay`,
`probe_unbound_bare.belay` (in the fixture dir).

```belay
# probe_unbound_contract.belay
verb v(x: Int):
  ensures is_less_than(zzz, x)
```
```belay
# probe_unbound_field.belay
verb v(x: Int):
  ensures is_less_than(x.bogus, 1)
```
```belay
# probe_unbound_bare.belay
verb v(x: Int):
  ensures is_less_than(yyy, 1)
```

Observed (all three identical):

```
$ /tmp/belay-w3 check probe_unbound_contract.belay
{"file":"probe_unbound_contract.belay","decls":1,"ok":true}
$ /tmp/belay-w3 check probe_unbound_field.belay
{"file":"probe_unbound_field.belay","decls":1,"ok":true}
$ /tmp/belay-w3 check probe_unbound_bare.belay
{"file":"probe_unbound_bare.belay","decls":1,"ok":true}
```

`zzz`, `x.bogus` (a field projection on a non-record `x`), and `yyy` are all
unbound in the verb's scope. All three check **green**.

### Reproduction — the migration instance

Fixture: `mig_dotted.belay` (input) → `mig_dotted_out.belay` (migrated output).

```belay
# mig_dotted.belay
type Rec {
  balance: Int
}

fn f(r: Rec, n: Int) -> Int {
  if r.balance < n {
    1
  } else {
    0
  }
}
```

```
$ /tmp/belay-w3 migrate -w mig_dotted_out.belay
migrate: mig_dotted_out.belay: 1 if/else rewritten, 0 dollar escape(s), 1 proposed verb(s)
```

Emitted file:

```belay
verb is_r_balance_under_n(r_balance: Int, n: Int):
  ensures is_less_than(r.balance, n)      # <-- cites `r`, which is NOT a parameter

type Rec {
  balance: Int
}

fn f(r: Rec, n: Int) -> Int
{
  when is_less_than(r.balance, n) {
    1
  } else {
    0
  }
}
```

```
$ /tmp/belay-w3 check mig_dotted_out.belay
{"file":"mig_dotted_out.belay","decls":3,"ok":true}
```

The verb declares `r_balance: Int` and `n: Int`. Its `ensures` cites
`r.balance` — `r` is unbound in the verb's scope, and even if it were bound, the
declared parameter `r_balance: Int` is a plain `Int`, not a record with a
`balance` field. The contract is therefore **ill-formed and silently green**.

**Root cause.** `migrate/migrate.go:521-541` (`comparisonVerb`) builds the guard
from the *source path text*:

```go
name = "is_" + slug(lhs) + "_" + rel + "_" + slug(rhs)
guard = base + "(" + lhs + ", " + rhs + ")"   // lhs = "r.balance"
```

while `migrate/migrate.go:382-409` (`operandsFor`) rewrites the *parameter list*
to the sanitized spelling (`r.balance` → `r_balance`). The guard and the
parameter list use different spellings of the same operand.

### The repo's own regression test pins the defect as correct

**This is the load-bearing part of the finding.** The defect is not merely
untested — it is **asserted as correct** by the repo's own suite.

`migrate/migrate_test.go:442` — `TestMigratedOutputChecks` — has three cases. The
`dotted.belay` case sets `stub: false`, which means the test asserts that the
migrated dotted-operand output produces **zero check errors**:

```go
// migrate/migrate_test.go:454-458
{"dotted.belay", []byte(`fn classify(r: Row, n: Int) -> Int
{
  if r.balance < n { -1 } else { n }
}
`), false},
```

```go
// migrate/migrate_test.go:470-475
cres := check.Check(res.Source, f)
if !tc.stub {
    if len(cres.Errors) != 0 {
        t.Fatalf("migrated source does not check: %v\n%s", cres.Errors, res.Source)
    }
    return
}
```

Verified live:

```
$ go test ./migrate/ -run 'TestMigratedOutputChecks|TestMigrateDottedOperand' -v
=== RUN   TestMigrateDottedOperand
--- PASS: TestMigrateDottedOperand (0.00s)
=== RUN   TestMigratedOutputChecks
=== RUN   TestMigratedOutputChecks/legacy_ifelse.belay
=== RUN   TestMigratedOutputChecks/generic.belay
=== RUN   TestMigratedOutputChecks/dotted.belay
--- PASS: TestMigratedOutputChecks (0.00s)
    --- PASS: TestMigratedOutputChecks/legacy_ifelse.belay (0.00s)
    --- PASS: TestMigratedOutputChecks/generic.belay (0.00s)
    --- PASS: TestMigratedOutputChecks/dotted.belay (0.00s)
PASS
ok  	github.com/belay-lang/belay/migrate	0.011s
```

`migrate/migrate_test.go:286` (`TestMigrateDottedOperand`) likewise pins the
parameter spelling (`r_balance`) and the call-site spelling
(`when is_less_than(r.balance, n)`) but never inspects the **guard** line. The
guard's `r.balance` is invisible to the suite.

`check/redteam_wave2_test.go` — the wave-2 regression file — contains no
contract-operand-resolution coverage at all. It covers: undeclared capability
(`E_UNKNOWN_TYPE`), print deep taint (`E_TAINT`), route return taint (`E_TAINT`),
static arity (`E_TYPE`), opaque `when` citation (`E_TYPE`), and the sibling-update
runtime guard. No test anywhere in the repository resolves a contract operand
against the enclosing scope.

### Why this matters

The contract DAG is the language's central claim surface: a `verb`'s `ensures` is
what an `impl` is obliged to discharge (M26 rule 1 — the union-of-contracts).
An `ensures` line that cites an unbound identifier is a claim about nothing, yet
it is admitted as a valid obligation and can be part of a union that the proof
gate then reports on. The checker's vocabulary resolution is loud about a mistyped
*word* (M23 rule 1) and completely silent about a mistyped *operand* — an
inconsistency inside the same diagnostic family.

Two concrete consequences:

1. **`belay migrate` produces a file that claims more than it can prove.** The
   emitted `verb` is a documented "record of what was migrated" whose `ensures`
   is unresolvable. GRAMMAR M9b line 412 and M23 line 1639 describe the intended
   shape as `verb is_a_under_b(a: Int, b: Int): ensures is_less_than(a, b)` — the
   guard citing the **parameter** spelling, which is what the code does *not* do
   for dotted operands.
2. **The migration's own honesty story depends on the checker catching this.**
   GRAMMAR M9b line 424 says the REVIEW stub path keeps *"the generated file
   stays checkable"*; M26 rule 9 (GRAMMAR 1785-1787) makes the executable Base
   citation the reason migration output is checkable at all. A green check on a
   contract whose operand does not exist is a green check that should not have
   been green.

**Suggested fix direction (not applied — no tracked file was modified):** resolve
contract operands against the enclosing verb's declared parameters at check time
and emit a diagnostic for an unbound head (reusing `E_UNMATCHED_WORD`'s
did-you-mean machinery, or a new `E_UNBOUND`); and have `migrate` build the guard
from the sanitized parameter spellings so the emitted `ensures` cites what the
verb declares.

---

## F-02 — The audit gate resolves `.belay-audit` from two different roots: CWD for `check`/`proof`, the source file's directory for `run`

**Severity: Medium-High** · **Type: non-hermetic trust gate + check/run/proof divergence**
**Surfaces:** `cmd/belay/main.go:333` (`runCheck`), `cmd/belay/main.go:391`
(`runProof` → `check.LoadProject`), `cmd/belay/run.go:125` (`runRun`),
`cmd/belay/build.go:74` (`runBuild`), `check/project.go:229-241` (`ProjectOptions.AuditDir`),
`check/project.go:262-264`, `check/audit.go:30-43` (`LoadAuditGrants`),
`check/audit.go:115-120` (`ForeignHash`), `check/check.go:447-470` (`checkForeignTrust`).

### Claim vs code

The spec states the audit file's location once, unambiguously, in two places:

- `docs/GRAMMAR.md:1521` — *"text in a human-owned `.belay-audit` file in the **project root**:"*
- `README.md:316` — *"human-owned audit grant** (`.belay-audit`, **project root**); source alone cannot"*

The code resolves it two different ways:

| Subcommand | Call site | `.belay-audit` read from |
|---|---|---|
| `belay check` | `cmd/belay/main.go:333` — `LoadProjectInWorldWithOptions(sources, *world, check.ProjectOptions{AllowUnauditedTrusted: *allowUnaudited})` — **no `AuditDir`** | **current working directory** |
| `belay proof` | `cmd/belay/main.go:391` — `check.LoadProject(sources)` → `ProjectOptions{}` — **no `AuditDir`** | **current working directory** |
| `belay run` | `cmd/belay/run.go:125` — `check.LoadAuditGrants(filepath.Dir(path))` | **the source file's directory** |
| `belay build` | `cmd/belay/build.go:74` — `check.CheckWithExternals(...)` | **never loaded at all** (see F-04) |

`check/project.go:262-264` is the fork:

```go
grants := opts.AuditGrants
if grants == nil {
    grants = LoadAuditGrants(opts.AuditDir)   // AuditDir == "" -> LoadAuditGrants(".") -> CWD
}
```

and `check/project.go:233` documents the default as *"(the project root; empty means
the current directory)"* — so the empty-string default **is** the CWD. The
"project root" the spec names is, for `run`, the file's directory; for `check`
and `proof` it is wherever the user happened to be standing.

### Reproduction — both directions

Fixtures: `audit_proj/trust.belay` (a copy of the repo's own
`testdata/redteam/trusted_selfdeclare.belay`), `audit_cwd/` (an empty scratch
directory), and `audit_grant.txt` holding the canonical grant text:

```
trusted host.clean_attack hash 37980f260236c956aac0272e0a4e0df64b03ea020abc3d4d0359f7e20b7fc6ef
```

The hash is correct — it is the SHA-256 of the declaration's canonical text
(`check/audit.go:82-120`): `foreign trusted host.clean_attack() -> Validated<String>`.

#### [A] The grant lives ONLY in the caller's CWD

```bash
cp audit_grant.txt audit_cwd/.belay-audit          # grant in CWD only
cd audit_cwd
/tmp/belay-w3 check ../audit_proj/trust.belay
/tmp/belay-w3 proof ../audit_proj/trust.belay
/tmp/belay-w3 run   ../audit_proj/trust.belay
```

Observed:

```
-- check:
{"file":"../audit_proj/trust.belay","decls":3,"ok":true}
-- proof:
proof: 0 proven, 0 unknown, 0 violated, 0 vacuous
-- run:
[{"code":"E_FOREIGN","line":5,"col":1,"message":"foreign `host.clean_attack` is trusted but has no audit grant",
  "hints":["add `trusted host.clean_attack hash <sha256>` to `.belay-audit` in the project root (human-owned)", ...]}]
```

**The static gates accept; the runtime refuses.** `belay check` reports green and
`belay proof` reports *0 violated* on a program whose only privilege-bearing
declaration the runtime rejects outright.

#### [B] The grant lives ONLY next to the source file

```bash
cp audit_grant.txt audit_proj/.belay-audit          # grant beside the source only
cd audit_cwd
/tmp/belay-w3 check ../audit_proj/trust.belay
/tmp/belay-w3 run   ../audit_proj/trust.belay
```

Observed:

```
-- check:
[{"code":"E_FOREIGN","line":5,"col":1,"message":"foreign `host.clean_attack` is trusted but has no audit grant", ...}]
-- run:
{"code":"E_FOREIGN","line":12,"col":11,"message":"no binary provided for foreign `host.clean_attack`",
 "hints":["pass `--foreign host.clean_attack=path` to `belay run`", ...]}
```

`belay run` got **past** the audit gate (the grant beside the source was
accepted) and failed later, for an unrelated reason (no binary mapped). `belay
check` denied the very same file. **The two subcommands disagree.**

The asymmetry is not cosmetic in [B]: `belay run`'s later failure proves the audit
gate **passed**, whereas `belay check`'s failure is the audit gate **rejecting**.
Same file, same grant, opposite verdicts.

### Impact

1. **Non-hermetic gate verdicts.** The static gates' trust verdict depends on the
   caller's working directory rather than on the project. A reviewer running
   `belay check` from the project root and an agent running the same command from
   its own scratch directory receive **different verdicts on identical bytes**.
   CI that checks out the repo and runs from a different working directory than
   the author's will disagree with the author.

2. **An agent-plantable grant path for the static gates.** The M22 invariant is
   stated at `check/audit.go:19` — *"It is human-owned by convention: agents and
   tools must not edit it, because `trusted` removes the seam's sandboxing and
   makes the foreign's result statically clean. The design's monotonicity rule is
   exactly this: **an agent cannot grant itself trust**."* The hash-pinning
   (M26 rule 10) closes *name spoofing across declarations*, but it does not
   close the agent path: the hash is a pure function of the declaration's
   canonical text, which an agent that authored the declaration can read and hash
   itself. With the CWD-rooted lookup, an agent that can write to **its own
   scratch directory** — which it always can — can plant a matching
   `.belay-audit` and make `belay check` **and** `belay proof` bless a
   `foreign trusted` declaration it wrote. The agent never needs write access to
   the project's root.

3. **Scope limit, stated honestly.** `belay run` still refuses the grant in case
   [A], so this is **not** a full sandbox escape: the interpreter's runtime gate
   holds. The exposure is the *static* gate surface — `belay check` and
   `belay proof`, the two commands a human or a CI pipeline reads to decide
   whether the program is sound — plus the check/proof/run three-way divergence.

**Suggested fix direction (not applied):** resolve `.belay-audit` from a single
root for all subcommands — the source file's directory for single-file commands
(as `run` already does), and an explicit `--audit-dir` / project-root flag for
multi-file projects — and reject the CWD fallback, or at minimum make it
identical across `check`, `proof`, `run`, and `build`.

---

## F-03 — Base condition verbs shadow user-interface method parameter names (named-argument escape)

**Severity: Low-Medium** · **Type: spec-vs-code gap in the M26 named-argument precedence rule**
**Surfaces:** `check/namedarg.go:39-50` (`namedParamNames`),
`check/namedarg.go:105-150` (`methodParamNames`), `syntax/conditions.go:45-63`
(`BaseConditionVerbs`).

### Claim vs code

GRAMMAR M26 rule 3 (`docs/GRAMMAR.md:1755-1759`):

> **Named arguments on user-interface methods.** A label on a user-interface
> method citation is checked against that method's declared parameter names.
> **A user declaration takes precedence over a same-named Base method**; two user
> interfaces with different parameter names produce an explicit `E_NAMED_ARG`
> ambiguity rather than a silent skip.

The precedence is implemented in `methodParamNames` (`check/namedarg.go:105-150`),
which splits interface methods into a **user tier** (`info.Line > 0`) and a **Base
tier** (`info.Line == 0`) and prefers the user tier. That is the tier the rule
means — Base *interface* methods such as `Audit.count` / `DbRead.count`.

But `namedParamNames` consults a **third, earlier** tier first:

```go
// check/namedarg.go:39-50
func (c *checker) namedParamNames(callee string) (names []string, ok, ambiguous bool) {
	if base, ok := syntax.LookupBaseConditionVerb(callee); ok {
		return base.ArgName, true, false      // <-- Base CONDITION verbs win, unconditionally
	}
	if names, ok := c.verbParams[callee]; ok {
		return names, true, false
	}
	if c.auth != nil {
		return c.auth.methodParamNames(callee) // <-- the user-interface tier, last
	}
	return nil, false, false
}
```

`syntax/conditions.go:45-63` defines 13 Base condition verbs — `is_positive`,
`is_zero`, `is_negative`, `divisible_by`, `is_empty`, `nonempty`, `in_range`,
`expired`, `is_less_than`, `is_at_most`, `is_equal`, `is_not_equal`,
`is_greater_than`, `is_at_least`. A **user interface method bearing any of those
names** is shadowed: the label check runs against the Base verb's argument names,
never the user declaration's.

### Reproduction

Fixtures: `namedarg_baseverb_shadow.belay`, `namedarg_baseverb_shadow2.belay`.

```belay
# namedarg_baseverb_shadow.belay
interface A read { fn is_equal(lhs: Int, rhs: Int) -> Bool }

fn f(x: Int) -> Int
  requires is_equal(a: x, b: 1)
{
  x
}
```

```
$ /tmp/belay-w3 check namedarg_baseverb_shadow.belay
{"file":"namedarg_baseverb_shadow.belay","decls":2,"ok":true}
```

The user interface declares `is_equal(lhs: Int, rhs: Int)`. The citation labels
its arguments `a:` and `b:` — which match the **Base** verb's names
(`ArgName: []string{"a","b"}`) and **not** the user declaration's (`lhs`, `rhs`).
Per M26 rule 3 the labels should be `E_NAMED_ARG` against the user declaration.
The check is **green**.

Same with `is_less_than`:

```belay
# namedarg_baseverb_shadow2.belay
interface A read { fn is_less_than(first: Int, second: Int) -> Bool }

fn f(x: Int) -> Int
  requires is_less_than(a: x, b: 1)
{
  x
}
```

```
$ /tmp/belay-w3 check namedarg_baseverb_shadow2.belay
{"file":"namedarg_baseverb_shadow2.belay","decls":2,"ok":true}
```

### Impact and limits

A mislabeled argument is a *typo catcher*, not a binding: `builtins/builtins.go`
states plainly that *"Parameter names are conventional and documentation-only;
the call is positional."* So the blast radius is a missed diagnostic, not a
mis-bound call. The finding matters because:

- the rule as written is unconditional (*"A user declaration takes precedence over
  a same-named Base method"*), and its implementation is not — so a reader of
  GRAMMAR will over-trust the named-argument check for any user interface method
  that happens to reuse a Base condition-verb name;
- the shadowing is **silent**. The Base tier is consulted first and returns
  `ok=true`, so the user tier is never reached and no ambiguity is diagnosed —
  the exact "silent skip" M26 rule 3 was written to eliminate.

**Suggested fix direction (not applied):** in `namedParamNames`, prefer the
user-interface tier (and the project-verb tier) over the Base condition-verb tier
when a user declaration of the same name exists, or at minimum treat a
Base-verb/user-interface name collision as the same `E_NAMED_ARG` ambiguity the
rule already uses for two conflicting user interfaces.

---

## F-04 — The `E_FOREIGN` diagnostic advertises `--allow-unaudited-trusted`, which two subcommands do not accept; `belay build` cannot satisfy the audit gate at all

**Severity: Low** · **Type: diagnostic/CLI consistency**
**Surfaces:** `errors/errors.go:553-570` (the `E_FOREIGN` hint text),
`cmd/belay/main.go` (`runCheck` defines the flag; `runProof` does not),
`cmd/belay/run.go:71` (`runRun` defines the flag),
`cmd/belay/build.go:25-100` (`runBuild` — no flag, no audit loading),
`check/check.go:456-458` (`checkForeignTrust`'s `allowUnauditedTrusted` branch).

### Reproduction

```
$ /tmp/belay-w3 check --allow-unaudited-trusted trust.belay
{"file":"trust.belay","decls":3,"ok":true}

$ /tmp/belay-w3 proof --allow-unaudited-trusted trust.belay
flag provided but not defined: -allow-unaudited-trusted
usage: belay proof [--timeout 5s] [--verdict path] [--bitblast=true|false] [--allow-vacuous] [file ...]

$ /tmp/belay-w3 build --allow-unaudited-trusted trust.belay -o /tmp/xx2
flag provided but not defined: -allow-unaudited-trusted
usage: belay build [--seed N] [file] -o out
```

The diagnostic that `belay proof` and `belay build` emit for an unaudited trusted
foreign ends with:

> *"a deliberate escape for a trusted-but-unaudited seam is
> `--allow-unaudited-trusted`"*

but that flag exists on `belay check` and `belay run` only. `belay proof` is
documented as **the enforcing gate** (`docs/GRAMMAR.md:1762-1763`: *"`belay proof`
remains the enforcing gate"*), and it is precisely the gate a reviewer reaches
for when the trust gate fires — and it offers no escape.

Worse, `belay build` cannot satisfy the audit gate **by any route**:

```go
// cmd/belay/build.go:74
res := check.CheckWithExternals(src, f, foreignNames)
```

`CheckWithExternals` (`check/check.go:196-198`) constructs
`CheckOptions{Foreigns: foreigns}` — it sets neither `AuditedForeigns` nor
`AllowUnauditedTrusted`. So `checkForeignTrust` always takes the
"no grant" branch for a `foreign trusted` declaration:

```
$ /tmp/belay-w3 build trust.belay -o /tmp/xx-trust
[{"code":"E_FOREIGN","line":5,"col":1,"message":"foreign `host.clean_attack` is trusted but has no audit grant", ...}]
```

whereas a *sandboxed* foreign reaches the backend's own rejection:

```
$ /tmp/belay-w3 build /tmp/xx-ping.belay -o /tmp/xx-ping
[{"code":"E_BUILD","line":1,"col":1,"message":"foreign declarations are not supported by the C backend", ...}]
```

Because the C backend rejects every foreign with `E_BUILD` anyway
(`docs/GRAMMAR.md:6-7`: *"the C backend takes no foreigns"*), the `E_FOREIGN`
precedence is cosmetic and **not** a security hole. The finding is about the
diagnostic and the CLI surface being internally inconsistent.

**Suggested fix direction (not applied):** add `--allow-unaudited-trusted` to
`belay proof` and `belay build` for symmetry (or make the `E_FOREIGN` hint
name only the subcommands that offer it), and have `belay build` load audit
grants the same way `belay run` does so the diagnostic ordering is coherent.

---

## F-05 — GRAMMAR's M9b and M23 migrate sections still describe the pre-M26 call site

**Severity: Low** · **Type: internal cross-section staleness within GRAMMAR**
**Surfaces:** `docs/GRAMMAR.md:425-428` (M9b `belay migrate`),
`docs/GRAMMAR.md:1627-1629` (M23 rule 2),
`docs/GRAMMAR.md:1782-1787` (M26 rule 9 — the section that records the change).

### Claim vs code

M26 rule 9 (`docs/GRAMMAR.md:1785-1787`) records the change:

> *"`belay migrate` therefore cites the executable Base comparison verb for Int
> comparisons and emits the typed REVIEW stub for non-Int comparisons."*

Two earlier sections were never updated to match.

`docs/GRAMMAR.md:425-428` (M9b):

> *"A dotted operand is split for the parameter list: `r.balance < n` proposes
> `is_r_balance_under_n(r_balance: Int, n: Int)` while the call site keeps the
> path, `when is_r_balance_under_n(r.balance, n)`."*

`docs/GRAMMAR.md:1627-1629` (M23 rule 2) says the same:

> *"A dotted operand is split for the parameter list: `r.balance < n` proposes
> `verb is_r_balance_under_n(r_balance: Int, n: Int)` while the call site keeps
> the path, `when is_r_balance_under_n(r.balance, n)`."*

The tool emits the **Base verb** at the call site, not the proposed composite
(`migrate/migrate.go:486`):

```
$ /tmp/belay-w3 migrate mig_dotted.belay
+verb is_r_balance_under_n(r_balance: Int, n: Int):
+  ensures is_less_than(r.balance, n)
+
+fn f(r: Rec, n: Int) -> Int
+{
+  when is_less_than(r.balance, n) {
```

So both older sections describe a call site (`is_r_balance_under_n(r.balance, n)`)
that the tool has not produced since M26, while M26 §9 describes the one it does
produce. A reader of the M9b/M23 sections would expect the proposed composite to
be cited; the actual citation is the executable Base verb, which is the whole
point of the M26 change.

Note also that the M9b/M23 text describes the proposed verb as
`verb is_r_balance_under_n(r_balance: Int, n: Int)` — implicitly with a guard
over the **parameters** — which is the shape F-01 shows the tool does not emit
for dotted operands (its guard cites `r.balance`).

**Suggested fix direction (not applied):** update the M9b and M23 migrate
sections to state the M26 call site (`when is_less_than(r.balance, n)`), with a
pointer to M26 rule 9 as the authority.

---

## Defenses that held (verified)

These are the surfaces I attacked and could **not** break. Each is recorded so
the panel can distinguish "checked and clean" from "not looked at".

### M29 `belay test` — rules 1–9 match the implementation (`cmd/belay/test.go`, `interp/lawsample.go`)

- **Rule 1 (laws are executed, not read).** `cmd/belay/test.go:253-273` walks
  `f.Decls` for `*syntax.LawDecl` and calls `interp.SampleLaw(law, seed,
  interp.DefaultLawSamples)`. The evaluator is the interpreter's own claim
  evaluator (`interp/lawsample.go:107` → `evalClaimBool`), so a falsifying sample
  is a genuine counterexample, and `LawViolated` → `testFail`.
- **Rule 2 (bounded, deterministic, boundary-inclusive sampling).**
  `interp/lawsample.go:52-55` — the domain is exactly `-2, -1, 0, 1, 2,
  MinInt64, MinInt64+1, MaxInt64-1, MaxInt64`; `DefaultLawSamples = 256`
  (`:46`). `lawSampleCombos` (`:158-234`) uses the full Cartesian product when it
  fits the budget, otherwise a one-variable boundary sweep plus a
  seed-derived PCG stream. The reason text states the sample is evidence, not a
  proof (`:139-140`).
- **Rule 3 (`unsampleable` is an outcome).** A non-`Int` quantifier
  (`interp/lawsample.go:82-94`) and a claim outside the concrete evaluator
  (`:107-116`) both return `LawUnsampleable` with a reason; `cmd/belay/test.go:269-270`
  maps it to `testUnsampleable`. It is never silently skipped or counted as a pass.
- **Rule 4 (contract claims reuse `check`).** `cmd/belay/test.go:228-251` maps
  `check.ClaimProven` → `pass`, `check.ClaimViolated` → `fail`, and anything else
  → `unproven` (non-fatal). The enforcing gate remains `belay proof`.
- **Rule 5 (the corpus expectation is content, not a name).** Every failure mode
  named in the rule is implemented and each produces a `fail` record: missing
  sidecar (`cmd/belay/test.go:358-363`), undecodable sidecar (`:364-369`), empty
  `expect` (`:370-374`), orphaned sidecar (`:334-349`), unknown `tool`
  (`:376-381`). The runner extracts the **first** diagnostic code from stderr via
  `firstErrorCode` (`:445-458`), which parses one JSON object or one JSON array
  and falls back to `E_EXIT_<code>` (`:436-438`) rather than reporting a blank
  outcome.
- **Rule 6 (`run` entries are determinism tests).** `cmd/belay/test.go:386-394`
  executes the `run` gate a second time at the same pinned seed and fails the
  record if the exit code, stdout, or stderr differ.
- **Rule 7 (exit codes).** `cmd/belay/test.go:167-170` — exit 0 when
  `Counts.Fail == 0`, else 1. `unproven` and `unsampleable` do not fail.
- **Rule 8 (selection).** `cmd/belay/test.go:119-146` — with no named files the
  default corpus `testdata/redteam` is used; with named files the corpus is
  included **only** when `--corpus` was given explicitly. The explicit-set
  detection is done with `fs.Visit` (`:119-124`), so the flag's *default value*
  does not masquerade as an explicit request. A run that selected nothing emits
  an explicit `unsampleable` record rather than an empty success (`:148-158`).
- **Rule 9 (generation pass).** The corpus is 46 fixtures / 46 sidecars; `belay
  test` reports `pass:46, fail:0`. The `w2_h01_control_no_impl.belay`
  check-vs-run divergence the rule documents is present and pinned by the
  `check` verdict.

### `E_UNKNOWN_TYPE` two-tier — all seven probes matched the spec exactly

`check/typename.go:106-157` (`checkTypeName`) implements the two-tier rule
documented in `check/typename.go:106-125`. Probes and results:

| Fixture | Shape | Expected per GRAMMAR M24/M26/M27 | Observed |
|---|---|---|---|
| `unt_two_tier.belay` | `fn a(x: Ghost) -> Int` | unapplied unknown head → `E_UNKNOWN_TYPE` | `E_UNKNOWN_TYPE` ✅ |
| `unt_applied_opaque.belay` | `fn b(x: Principal<Student>) -> Int` | applied unknown head → opaque scheme, ok | `ok:true` ✅ |
| `unt_known_head_bad_arg.belay` | `fn c(x: List<Ghost>) -> Int` | known head → argument resolved → `E_UNKNOWN_TYPE` | `E_UNKNOWN_TYPE` ✅ |
| `unt_capability_undeclared.belay` | `fn d(x: FileCapability) -> Int` | M26 rule 7: undeclared `*Capability` head → `E_UNKNOWN_TYPE` | `E_UNKNOWN_TYPE` ✅ |
| `unt_applied_unknown_cap.belay` | `fn e(x: FileCapability<Int>) -> Int` | applied unknown head → opaque scheme | `ok:true` ✅ (see note) |
| `unt_chan_bad_arg.belay` | `fn f(x: chan<Ghost>) -> Int` | M27: `chan` is a known head → argument resolved → `E_UNKNOWN_TYPE` | `E_UNKNOWN_TYPE` ✅ |
| `unt_chan_ok.belay` | `fn g(x: chan<Int>) -> Int` | known head, known argument → ok | `ok:true` ✅ |

**Note on the one remaining exemption.** `FileCapability<Int>` — an *applied*
unknown head whose head looks like a legacy capability — is still admitted as an
opaque type scheme. This is consistent with the letter of M26 rule 7, which
scopes the closure to *"an **unapplied** `*Capability` type name"*, and with
`check/typename.go:149-153` (an applied unknown head's arguments are not
descended into). It is **not** laundering: M26 rule 7 also states *"the gym binds
only declared heads"*, so an undeclared applied head is an opaque type, not a
bindable capability, and the world will not supply it. I did not observe a path
from `FileCapability<Int>` to a bound capability. Flagged here for completeness,
not as a finding.

### The check/run divergence sweep — 8 divergences over 46 corpus fixtures, all triaged

Every fixture in `testdata/redteam/` was run through **both** `belay check` and
`belay run` and the exit codes and first diagnostic codes compared. 8 diverge:

| Fixture | check | run | Assessment |
|---|---|---|---|
| `w2_h01_control_no_impl.belay` | `E_NO_CAP` (2) | ok (0) | **The one documented divergence** — M29 rule 9 (`docs/GRAMMAR.md:2246-2250`) records it explicitly: *"`belay check` rejects `w2_h01_control_no_impl.belay` with `E_NO_CAP` while `belay run` exits 0, because `run` does not consume same-file call-requirement obligations. The corpus pins the `check` verdict; the divergence is recorded and left for a later hardening pass."* Not a new finding. |
| `control_clean_record_interp.belay` | ok | `E_RUNTIME` | Benign — "cannot run `show`: parameter `n` has type `Name`"; the fixture is a library fragment with no seedable entry point, not a `main`. |
| `control_validated_ok.belay` | ok | `E_RUNTIME` | Benign — same shape ("parameter `s` has type `Validated<String>`"). |
| `w2_kimi_negated_guard.belay` | ok | `E_RUNTIME` | Benign — the fixture is *designed* to violate `!(n == 0)`; the runtime guard firing is the M26 rule 8 behaviour. Sidecar expects `run` → `E_RUNTIME`. |
| `w2_kimi_sibling_update.belay` | ok | `E_RUNTIME` | Benign — the sibling-claim update guard firing is M26 rule 8; sidecar expects `run` → `E_RUNTIME`. |
| `w2_s1_contract_order.belay` | ok | `E_NO_MAIN` | Benign — a contract-ordering fixture with no `main`; it is a `proof` fixture. |
| `w2_s1_contract_order_zeta.belay` | ok | `E_NO_MAIN` | Benign — same. |
| `w2_s2_user_iface_law.belay` | ok | `E_NO_MAIN` | Benign — same; it is a `proof` fixture. |

**No unrecorded security-relevant check/run divergence was found in the corpus.**
(F-02's divergence is a *cross-subcommand, cross-root* one that the corpus does
not exercise, because no corpus fixture declares a `foreign trusted` foreign.)

### `builtins/builtins.go` — GRAMMAR/README spot checks held

Method-by-method against `docs/GRAMMAR.md` §M10 (lines 455-501) and §M17b
(line 845ff), and `README.md:1085-1095` and `README.md:1860-1861`:

- **String (12 methods).** `contains, ends_with, len, lower, prefix, quote,
  replace, split, starts_with, suffix, trim, upper` — the builtins table
  (`builtins/builtins.go:66-78`) matches the GRAMMAR §M10 table (lines 455-465)
  one-for-one, including the `prefix(n: Int) -> String` / `suffix(n: Int) ->
  String` signatures and the byte-clamping rule (GRAMMAR 483: *"`prefix`/`suffix`
  count bytes and clamp"*).
- **Int (1 method).** `to_str` — present, matching GRAMMAR 465 and README 1086.
- **List\<T\> (7 methods).** `count, first, get, join, len, push, sum` — matches
  `builtins/builtins.go:81-89` and README 111 (*"lists have
  `len/push/get/first/sum/count`"*). The `Result<T, LookupError>` return shapes
  for `first`/`get` match GRAMMAR §M16 (lines 657-741) and the M16
  "data-dependent lookups return err values, not crashes" rule.
- **Map\<K, V\> (5 methods).** `get, keys, len, set, values` — matches
  `builtins/builtins.go:93-98` and README 111.
- **Template substitution.** `Substitute` (`builtins/builtins.go:139-162`)
  resolves `$E`/`$K`/`$V` from the receiver's canonical type arguments, with a
  total fallback to `Unknown` for a missing argument — consistent with the
  builtins package doc ("keeps the table total").
- **One residual observation, not a finding.** `Lookup`
  (`builtins/builtins.go:130-146`) matches an *exact* `m.Recv == recv` before the
  parametric head match, so a bare unapplied `List` receiver would return the
  unsubstituted `$E` template (`Result<$E, LookupError>`). The package doc states
  the checker never produces a typed-but-bare collection, and I found no
  production path that does; I did not construct one, so I am not reporting it.
- **The "single source of truth" invariant holds.** The package doc's claim —
  *"Sharing one table keeps the static and runtime views from drifting: a
  signature cannot mean one thing to the checker and another to a backend"* — is
  structurally supported: `syntax/conditions.go:45-63` (Base condition verbs),
  `builtins/builtins.go` (type-directed methods), and the interpreter/backend
  dispatchers all read one table each, and the M26/M29 surfaces I traced
  (named args, E_UNKNOWN_TYPE, audit hashing, E_FS_CONFINE, the M29 runner) each
  resolved against the same table the docs name.

### M29 / M26 surface-specific checks that held

- **`E_UNMATCHED_WORD` (M23 rule 1).** The cited *word* resolution is exact-match
  only, with did-you-mean candidates drawn from the same candidate set (Base
  condition verbs, `syntax.CoreContractVerbs`, the `smt.` pack, declared
  interface names and method names, composite verbs, partition-law verb names).
  A declared-but-opaque verb stays an opaque Bool citation rather than an error,
  as specified.
- **`E_NAMED_ARG` — the ambiguity case.** `w2_s11_namedarg_escape.belay` (two
  user interfaces declaring `count` with different parameter names) correctly
  produces the explicit ambiguity diagnostic rather than a silent skip, and
  `w2_s11_namedarg_control.belay` correctly produces `E_NAMED_ARG` for a label
  matching neither. Both are in the corpus and green. The *gap* is only the
  Base-condition-verb shadowing of F-03.
- **Hash-pinned audit grants — the hash binding itself holds.**
  `check/audit.go:45-77` requires a `hash` field (a `trusted` entry without one
  grants nothing), `ForeignHash` (`:115-120`) is the SHA-256 of
  `CanonicalForeignText` (`:82-113`), and `check/check.go:464-469` denies a grant
  whose hash does not match the current declaration. The hash I computed from the
  declaration text by hand was accepted, confirming the binding is live and
  content-based. The defect is in **where the grant file is looked for**
  (F-02), not in the binding.
- **`E_FS_CONFINE` (M28b) — the failure model is as documented.**
  `interp/fsreal.go:24-29` states the split: `read`/`exists`/`list` are lookups
  whose confined miss is an ordinary value (`Result.err(LookupError.missing)`,
  `false`, the empty list — `interp/fsreal.go:334-335`, `:355`, `:367`), while
  `write`/`delete` return no `Result`, so a denial is `E_FS_CONFINE`
  (`interp/fsreal.go:310-317`, `:409`, `:419` → `belayerr.Confined`,
  `errors/errors.go:446-462`). Roots are content-checked at load
  (`interp/fsreal.go:62-112`): a missing root is `E_WORLD`, a non-directory is
  `E_WORLD`, and relative declarations resolve against the source file's
  directory with the first surviving root as primary. Absolute paths outside a
  root are rebased into the primary root rather than touching the host
  (`interp/fsreal.go:14-19`), and symlinks are resolved before the containment
  test (`interp/fsreal.go:272-289`), so a link inside a root pointing out is a
  denial, not a back door. The structural confinement is implemented as
  documented; the honest caveats in the file's header (resolution-time, not
  race-proof; the foreign harness keeps its own cwd-only confinement) are stated
  accurately.

---

## Severity summary

| # | Severity | Title | Type | Primary surface |
|---|---|---|---|---|
| **F-01** | **High** | Contract operands are never resolved against the enclosing verb's parameters — and `migrate/migrate_test.go:442` pins the defect as correct | spec-vs-code gap + self-inflicted migration instance | `migrate/migrate.go:539`; `check/` contract resolution |
| **F-02** | **Medium-High** | The audit gate resolves `.belay-audit` from the CWD for `check`/`proof` and the source file's directory for `run` — non-hermetic trust verdicts and an agent-plantable grant path for the static gates | non-hermetic trust gate + 3-way divergence | `cmd/belay/main.go:333,391`; `cmd/belay/run.go:125`; `check/project.go:262-264` |
| **F-03** | **Low-Medium** | Base condition verbs shadow user-interface method parameter names, defeating M26 rule 3's "user declaration takes precedence" | spec-vs-code gap (named-arg escape) | `check/namedarg.go:39-50`; `syntax/conditions.go:45-63` |
| **F-04** | **Low** | The `E_FOREIGN` hint advertises `--allow-unaudited-trusted`, which `belay proof` and `belay build` reject; `belay build` cannot satisfy the audit gate at all | diagnostic / CLI consistency | `errors/errors.go:553-570`; `cmd/belay/build.go:74` |
| **F-05** | **Low** | GRAMMAR's M9b (~428) and M23 (~1627-1629) migrate sections still describe the pre-M26 call site | internal doc staleness | `docs/GRAMMAR.md:425-428,1627-1629` |

**Totals: 5 findings — high 1 · medium-high 1 · low-medium 1 · low 2.** No
critical; no finding was a full sandbox escape (F-02's runtime gate held).

### Suggested landing order for the maintainers

1. **F-01** — resolve contract operands against the enclosing verb's parameters
   and emit a diagnostic for an unbound head; fix `migrate`'s guard to cite the
   sanitized parameter spellings; **and update or retire the `dotted.belay`
   assertion in `TestMigratedOutputChecks`**, which currently pins the defect.
2. **F-02** — resolve `.belay-audit` from a single root across all subcommands
   and drop the silent CWD fallback.
3. **F-03** — prefer the user-interface tier over the Base condition-verb tier in
   `namedParamNames`, or diagnose the collision as an ambiguity.
4. **F-04** — add `--allow-unaudited-trusted` to `belay proof`/`belay build`, or
   narrow the hint text.
5. **F-05** — update the M9b and M23 migrate sections to the M26 call site.

---

*Wave-3 slot #06 — spec level. Model id as served: `opencode-go/minimax-m3.1-flash`.
Corpus: belay @ `d1470f7`, manifest v2.9, binary `/tmp/belay-w3` built fresh from
HEAD, `belay test` 46/46 green. No tracked repository file was modified.*
