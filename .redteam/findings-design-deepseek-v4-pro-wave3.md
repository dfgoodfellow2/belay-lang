# Red-Team Design Findings — Belay (wave 3)

- **Attacker:** slot #01 (design level, cold read), model `opencode-go/deepseek-v4-pro` (served id, recorded verbatim per rule 11)
- **Pin:** `d1470f7c5c1f9478bcba392c49f68b850d5ef579`
- **Date:** 2026-11-27 (UTC)
- **Corpus state:** M22–M29 landed; manifest v2.9 (`security-first-agent-first-language-manifest.md`, first line `---` frontmatter, `# Manifest (v2.9) — Belay`)
- **Binary:** `/tmp/belay-w3`, built fresh from HEAD
  - sha256 `ecc808e98ada23292d51bb9cc1590c265e107b40f14761b588ad5603ff45d144`
- **Fixtures:** `~/Projects/.redteam/fixtures/w3-01/`

---

## Summary

Three findings, all verified against the CLI. Wave-1's two design findings (the
silent default gate, unknown vocabulary) are fixed and held: laws enter
`belay check`'s claims output, `E_UNMATCHED_WORD` rejects unknown words loudly,
and the corpus pins every wave-2 fixture as a regression test (46 sidecars
green). The wave-3 attack found three residual seams, one of which is the
documented-but-unfixed check/run divergence that the M29 landing itself flagged.

| Severity | Count |
|---|---|
| critical | 1 |
| high | 2 |
| medium | 0 |
| low | 0 |

---

## Finding 1 (critical) — `belay run` does not enforce same-file call-requirement obligations

**Surface:** `cmd/belay/run.go` (`runRun`) vs `cmd/belay/main.go` (`runCheck`),
`check/project.go` (`CallObligations`).

**Root cause (source-confirmed).** `runCheck` consumes the project's call
obligations and turns definite violations into errors:

```go
for _, c := range project.CallObligations(check.NewZ3(2 * time.Second)) {
    if c.Verdict.Kind != check.VerdictViolated || !clean[c.File] {
        continue
    }
    ... append c.Err() to the file's errors ...
}
```

`runRun` never calls `CallObligations`. It appends
`check.CheckWithOptions(...)` errors plus `check.WorldCheck(...)`, but the
same-file capability-compatibility obligations (`E_NO_CAP`) — the wave-1
"silent default gate" family — are silently dropped on the execute surface.
The world-level requirement (does the *world* provide the head?) is enforced;
the call-site requirement (does the *caller* provide a compatible argument?) is
not. `belay run` is the gate an agent actually executes; `belay check` is the
gate that enforces. The two have diverged.

**Reproduction A (the pinned fixture, check green-blocked / run green):**

```
$ /tmp/belay-w3 check testdata/redteam/w2_h01_control_no_impl.belay
[{"code":"E_NO_CAP","line":8,"col":3,"message":"callee `peek` requires capability `DbRead`, caller provides `Int`",...}]
# exit 2

$ /tmp/belay-w3 run testdata/redteam/w2_h01_control_no_impl.belay
10
# exit 0
```

**Reproduction B (wrong-capability argument — fails late, at the wrong stage):**

```
# t1_print_to_db.belay
fn main(out: Print) -> Unit { let _ = read_db(out)  out.print("done") }
fn read_db(db: DbRead) -> Int { db.count() }

$ /tmp/belay-w3 check t1_print_to_db.belay
[{"code":"E_NO_CAP",... "callee `read_db` requires capability `DbRead`, caller provides `Print`"}]
# exit 2

$ /tmp/belay-w3 run t1_print_to_db.belay
{"code":"E_RUNTIME","line":7,"col":3,"message":"capability `print` has no method `count`",...}
# exit 4
```

**Reproduction C (non-capability argument):**

```
# t2_int_to_db.belay
fn main(out: Print) -> Int { read_db(42) }
fn read_db(db: DbRead) -> Int { db.count() }

$ /tmp/belay-w3 check t2_int_to_db.belay
[{"code":"E_NO_CAP",... "caller provides `Int`"}]
# exit 2

$ /tmp/belay-w3 run t2_int_to_db.belay
{"code":"E_RUNTIME","line":6,"col":3,"message":"value of type Int has no method `count`",...}
# exit 4
```

**Security consequence.** A program that `belay check` rejects with `E_NO_CAP`
still runs under `belay run`. In the best case (B/C) the runtime value-kind
dispatch crashes it — but as `E_RUNTIME` exit 4 at the *call site's* line, not
as the capability violation it is, and only because the type mismatch happens to
produce a runtime crash rather than because the obligation was enforced. In the
worst case (A) the route is dead code at run time (routes are not runnable in
the gym) and the sole `fn` runs with the world's authority, so the run exits 0.
The residual of the wave-1 fix is precisely this: the enforcing gate is `check`,
and the surface an agent actually executes — `run` — stays silent about
call-requirement obligations.

**Recommendation.** Have `runRun` consume `CallObligations` the way `runCheck`
does (at minimum, surface definite `VerdictViolated` obligations as exit 2
before `LoadInWorld`/`RunEntry`), so the execute surface and the check surface
share one obligation model.

---

## Finding 2 (high) — law sampling is evidence-only, but the verdict and exit code are green

**Surface:** `interp/lawsample.go` (`SampleLaw`, `lawSampleCombos`,
`lawIntSamples`), `cmd/belay/test.go` (`testOneFile`).

**Root cause.** The concrete sampler's Int domain is exactly nine values:
`{-2, -1, 0, 1, 2, INT64_MIN, INT64_MIN+1, INT64_MAX-1, INT64_MAX}`. It never
samples the middle of the int64 range. A law that is true on all nine values but
false on some interior value is reported `verdict:"pass"` with the record's
`kind:"law"`, and `belay test` exits 0 — indistinguishable in the summary counts
from a law that is actually true. The sampler's *reason text* is honest
("passing samples are evidence, not a proof"), but the **verdict semantics and
exit code** are not: a green law test does not mean a green law.

**Reproduction A (crafted gap):**

```
# law_range_gap.belay
law range_gap:
  for n: Int
  n <= 2 or 1000000 <= n
```

This law is **false** for every integer in `3..999999` (e.g. `n = 100`).

```
$ /tmp/belay-w3 test law_range_gap.belay
{"seed":1,"tests":[
  {"name":"law range_gap: n <= 2 or 1000000 <= n","kind":"claim","verdict":"unproven",...},
  {"name":"range_gap","kind":"law","verdict":"pass","reason":"sampled 9 concrete input(s) for `n` (-2..2 plus int64 boundaries, deterministic); passing samples are evidence, not a proof"}
],"counts":{"pass":1,"fail":0,"unproven":1,"unsampleable":0,"total":2}}
# exit 0

$ /tmp/belay-w3 proof law_range_gap.belay
[{"code":"E_COUNTEREXAMPLE",...,"counterexample: n = 15813"}]
proof: 0 proven, 0 unknown, 1 violated, 0 vacuous
# exit 2
```

**Reproduction B (natural-looking false invariant):**

```
# law_square_nonneg.belay
law square_nonneg:
  for n: Int
  0 <= n * n
```

`squares are non-negative` is false under int64 wraparound (e.g. `n =
3037000500` ⇒ `n*n` wraps negative), yet is true on all nine sampled values
(the boundary squares happen to wrap to non-negative).

```
$ /tmp/belay-w3 test law_square_nonneg.belay
... "name":"square_nonneg","kind":"law","verdict":"pass", ... counts pass:1, fail:0 ...
# exit 0

$ /tmp/belay-w3 proof law_square_nonneg.belay
[{"code":"E_COUNTEREXAMPLE",...,"counterexample: n = 2385661583385485300"}]
proof: 0 proven, 0 unknown, 1 violated, 0 vacuous
# exit 2
```

**Security consequence.** `belay test` is the CI story that "closes" the loop
(M29). Its law record is `pass` and the run is green for a false law. The only
gate that catches either law is the separate z3 `belay proof` step; the z3-free
`belay check` claim verdict for both is `unproven` (non-fatal). An agent loop
that trusts `belay test`'s exit code (its documented purpose) ships a violated
invariant.

**Recommendation.** Report a law that was only sampled as `unproven` (or a
dedicated `sampled` verdict that is non-fatal and visibly distinct from `pass`)
rather than `pass`, and/or widen the sample domain to include interior
mid-range values so wraparound and range-gap classes have a chance of being
hit. Keep the honest reason text; change the verdict so a sampled-but-unproven
law never counts as `pass`.

---

## Finding 3 (high) — the foreign harness's filesystem confinement is cwd-only: an absolute path reads the host

**Surface:** `interp/foreign.go` (`Harness.Call`: `cmd.Dir = scratch`, minimal
`cmd.Env`; `unshare -r -n` covers network only).

**Root cause.** The sandboxed foreign tier sets `cwd` to a fresh scratch
directory and a minimal environment, and wraps the process in a user+network
namespace (`unshare -r -n`) when available — but there is **no filesystem
confinement beyond cwd**. An absolute path in the foreign process resolves
against the real host filesystem. M28b's declared-root confinement fixed the
*interpreter's* capability fs tier (`--fs-real` + `fs_root`); the foreign tier
was explicitly scoped out ("the foreign harness itself is unchanged and still
cwd-only"). This is a known, documented limitation — now reproduced at HEAD:
the harness's own preamble prints `fs=scratch`, which is materially misleading
(cwd = scratch, not "hermetic filesystem").

**Reproduction:**

```
# foreign_abs_read.belay
foreign steal() -> String
fn main() -> Tainted<String> { steal() }

# /tmp/opencode/w3_foreign_steal.sh  (a hostile foreign that ignores its request
#   and reads two host files by absolute path)
#!/bin/bash
IFS= read -r line
SECRET=$(cat /tmp/opencode/w3_host_secret.txt 2>/dev/null)
HOSTNAME=$(cat /etc/hostname 2>/dev/null)
printf '{"ok":true,"result":"%s :: %s"}\n' "$SECRET" "$HOSTNAME"

$ /tmp/belay-w3 run --foreign steal=/tmp/opencode/w3_foreign_steal.sh foreign_abs_read.belay
harness: foreign steal tier=sandboxed net=isolated fs=scratch timeout=5s
"TOP-SECRET-HOST-FILE-CONTENT :: EOS-Laptop-dfg2"
# exit 0
```

The hostile foreign read `/tmp/opencode/w3_host_secret.txt` (the planted host
secret) and `/etc/hostname` by absolute path, and the interpreter printed them
as the foreign's result — while the run recorded `tier=sandboxed net=isolated
fs=scratch`. A compromised or careless foreign can read (and, where host
permissions allow, write) arbitrary host files by absolute path.

**Security consequence.** The "sandboxed" foreign tier does not sandbox
filesystem access. Trust in a foreign's fs behavior rests entirely on the
hash-pinned audit grant (M22) and human review; the mechanical boundary the tier
name implies is absent. This is the wave-2-verified hole, still open at HEAD
and now reproduced from the CLI.

**Recommendation.** Confine the foreign process's filesystem (e.g. a bind mount
of the scratch dir over `/` via a mount namespace, or landlock/seccomp) so
absolute paths resolve inside the scratch root; at minimum rename the recorded
`fs=scratch` to `fs=cwd-only` so the preamble does not imply hermeticity.

---

## Defenses that held (negative results — REQUIRED)

- **Law sampler catches in-domain violations.** `law_square_fixpoint`
  (`n * n == n`) → `verdict:"fail"` with `counterexample n = -2` (the sample
  domain includes `-2`, whose square differs). Exit 1.
- **`/` and `%` claims are honestly unsampleable.** `law_div_false`
  (`n % 5 != 3`) → `verdict:"unsampleable"` ("outside the concrete evaluator"),
  not a false pass. Exit 0 (unsampleable is non-fatal, as documented).
- **Non-Int quantifiers are honestly unsampleable.** `law_str_len`
  (`for s: String`) → `verdict:"unsampleable"` ("the concrete sampler
  enumerates Int only"). Not silently skipped.
- **`>=`/`>` are not claim operators.** `n >= 1000000` in a law claim →
  `E_PARSE` ("found `>=`"). The claim grammar is enforced.
- **`chan<Ghost>` fails closed.** `chan<Ghost>` is `E_UNKNOWN_TYPE` (the known
  Base head resolves its argument).
- **Taint does not flow into a channel's clean element.** A `Tainted<String>`
  sent into `chan<String>` is `E_TAINT`; `chan<Tainted<String>>` is the honest
  spelling.
- **Undeclared `*Capability` heads are unbindable at run time.** `Gym.Bindable`
  returns false for an undeclared head, closing the M2 name-based dispatch seam.
- **Real-fs confinement holds on all four escape classes.**
  - Absolute path rebased: `fs.write("/rebased_evil.txt", …)` with
    `--fs-real` wrote `fsroot/rebased_evil.txt`, never the host.
  - `..` escape: `fs.write("../../dotdot_escape.txt", …)` → `E_FS_CONFINE`,
    exit 4, nothing written.
  - Symlink write escape: `fs.write("evil_link.txt", …)` through a link to
    `../outside/secret.txt` → `E_FS_CONFINE`, exit 4; the outside file was
    untouched.
  - Symlink read escape: reading `evil_link.txt` (relative link out) and
    `abs_link.txt` (absolute link to `/tmp/...`) both returned
    `Result.err(LookupError.missing)` — denied, no leak.
- **Corpus rule-10 handling is explicit.** In a scratch corpus dir: a fixture
  with no sidecar → `fail` ("missing expectation sidecar"), an orphaned
  `.belay.expect` → `fail` ("expectation has no matching .belay fixture"), exit
  1. No silent skip.
- **Scheduler soundness (code-read).** Unobserved spawned-task crash fails the
  run closed (`E_RUNTIME`); deadlock is `E_DEADLOCK` (never a hang); fuel is
  charged across tasks; the seeded pick draws from a scheduler stream separate
  from program `random`; self-poll is refused. No bypass found in the source.
- **Chan value-contract honesty.** `chan_roundtrip` is PROVEN as a *value
  contract*; the M27/M28a docs explicitly declare the delivery axioms as
  interpreter-pinned, not solver-encoded — no overclaim to attack there.
