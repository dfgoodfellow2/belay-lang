# Pass-13 Broad-Scope Red Team — C Backend + Trust Perimeter

Agent: `agent:implementation-specialist`
Date: 2026-12-19
Lane: pass-13 broad-scope red-team — the C backend + the trust perimeter

Scope: `backend/` — the C emitter, the runtime (`runtime/`, vendored `monocypher.c`), the Landlock confinement, the compiled serve tier; `backend/runtime_embed.go` (embed + hash pins); the differential-testing claims.

Discipline: Critical/High require an executed reproduction (command + output); static findings cap at Medium and are tagged `[static]`. Negative results recorded. Conclude with the three most-damaging.

## Header / method

- Build environment: Docker daemon unavailable; host C toolchain (`cc`/`gcc`) used from `/tmp`.
- Findings appended per probe below.

## Findings

### Probe 1 — The trust perimeter census (vendored hash pins)

**Verdict: NEGATIVE (defenses held). No finding.**

`backend/vendor_test.go::vendoredPins` records 4 SHA-256 pins; `VendoredFiles()`
embeds exactly 4 files; `TestVendoredPins` asserts set equality (`len(files) ==
len(pins)` + bidirectional `seen` check), so an unpinned vendored file or a
stale pin is a hard test failure. I verified all three layers:

1. On-disk bytes hash to the pins (`sha256sum backend/runtime/vendor/*`):
   - `monocypher.c` `57eb914f…64be`, `monocypher.h` `c494da71…facd`,
     `picohttpparser.c` `8aacb701…a942`, `picohttpparser.h` `1fc9074d…157f1c`.
   - All four exactly match both `vendor_test.go` and `docs/VENDORED.md`.
2. `go:embed` embeds those same on-disk bytes verbatim (`runtime_embed.go:44-54`);
   the test hashes the embedded slice, so embed drift is also caught.
3. Authenticity (the pin proves stability, not upstream identity — `vendor_test.go`
   explicitly disclaims re-auditing upstream): I fetched the documented authoritative
   sources and compared hashes:
   - Monocypher **release tarball** 4.0.3 `src/monocypher.{c,h}` →
     `57eb914f…64be` / `c494da71…facd` = pin exactly. (Note: the git *tag* `4.0.3`
     raw file hashes `f1f838cd…123`, i.e. it differs from the tarball — the docs
     correctly name the tarball as the source, so this is not drift.)
   - picohttpparser @ commit `dd573d8fa9264c646a400e96ce9f07dea6f156e4` raw
     `.c/.h` → `8aacb701…a942` / `1fc9074d…157f1c` = pin exactly.

Commands (executed):
```
$ sha256sum backend/runtime/vendor/*
57eb914f...  monocypher.c ; c494da71...  monocypher.h ; 8aacb701...  picohttpparser.c ; 1fc9074d...  picohttpparser.h
$ curl -fsSL .../releases/download/4.0.3/monocypher-4.0.3.tar.gz -o mono403.tar.gz
$ sha256sum mono403/monocypher-4.0.3/src/monocypher.c
57eb914fc88136119bd41655cccb8c250048bf54d470540625186f8ab16f64be
$ curl -fsSL .../picohttpparser/dd573d8.../picohttpparser.c -o up_pico.c
$ sha256sum up_pico.c
8aacb701e60a3a5c600f51845d9554463773eafed88f9c4f47472ed5dac6a942
```

Non-coverage note (not a finding): the runtime translation units (`runtime.c`,
`foreign.c`, `scheduler.c`, `serve.c`, `session.c`, `belay_rt.h`) are embedded but
**not** hash-pinned — they are first-party, git-tracked sources, so the pin threat
model (upstream drift) does not apply. `docs/VENDORED.md` correctly scopes pins to
third-party vendored bytes only. Residual risk honestly documented there: the
Cure53 audit covered Monocypher 3.1.1 while the pin is 4.0.3 (unaudited successor).

### Probe 2 — the Landlock confinement (what the compiled serve actually confines)

**Verdict: FINDING (Medium, executed) — the filesystem boundary holds, but the
compiled ruleset confines no network at all, and its writable root is the entire
cwd.** Two related sub-findings; both are defense-in-depth / documented-contract
gaps, not a break of the primary FS boundary.

**Mechanism.** The compiled serve's generated main calls
`bel_rt_self_confine(".", argv[0])` after `bel_rt_serve_open` and before
`bel_rt_serve_run` (`backend/route_emit.go:330,526`). That function
(`backend/runtime/foreign.c:2040-2060`) delegates to `landlock_confine(scratch,
binary, NULL, 0)` (`:1931-2022`), which handles only filesystem rights —
`landlock_handled()` (`:1837-1852`) sets bits 0–14 (execute/write/read-file,
read-dir, remove/make-*, refer, truncate) and **never** sets a
`handled_access_net` field or adds an `LL_RULE_NET_PORT` rule. The 8-byte
`landlock_create` (`:1854-1864`) is the ABI-1 shape; no 16-byte "fs + net" attr
is ever passed. `serve.c:2136` says explicitly: "This is also why the compiled
tier needs no ABI >= 4 network rule." `no_new_privs` + `landlock_restrict_self`
are applied (`:2007-2019`), so the FS ruleset is real.

**C-P2-1 (Medium) — network is entirely outside the confinement.** On this host
(kernel `7.3.8`, `landlock ABI=11`), a harness linked against the shipped
runtime units reports a *clean* `confine: rc=0 note=` (no degradation) and yet,
after confinement:

```
fs: inside scratch read AFTER rc=0 errno=0
fs: outside scratch read AFTER rc=-1 errno=13      <- EACCES: FS boundary holds
net: connect 127.0.0.1:19999 rc=0 errno=0          <- new egress socket succeeds
net: bind 0.0.0.0:19998 rc=0 errno=0               <- arbitrary non-loopback bind succeeds
```

So "loopback only" is enforced only by `bel_rt_serve_open`'s user-space
`sockaddr_is_loopback` check (`serve.c:1881-1894,1942-1951`), not by the kernel.
Any code path that opens its own socket (an FFI/foreign, or redirected control
flow) is unconstrained. The interpreter's serve *does* pin its bound TCP port on
ABI ≥ 4 (`interp/selfconfine_linux.go:94-128` — `handledNet=BIND_TCP`,
`landlockAddNetPort`), so the compiled tier is the weaker of the two despite
`route_emit.go:323-324` claiming "the same Landlock confinement the
interpreter's serve applies" and `docs/GRAMMAR.md:4436-4437` claiming "The
server is confined by the kernel, not by our code: an adapter bug cannot open a
path or port outside the ruleset". (Connect-based egress is unpinned in *both*
tiers — the interp also only sets `BIND_TCP` — so egress is a shared residual,
while the missing bind-port pin is a C-tier divergence on ABI-4+ hosts.)

**C-P2-2 (Medium) — scratch `"."` grants the whole deployment directory RW.**
Both emitted mains hard-code `"."` as the scratch root. `landlock_confine`
grants it the full `handled` mask (RW + make/remove/truncate + execute).
`docs/DEPLOY.md:79,124,134` mounts `.belay-secrets` with the source root and sets
`WorkingDirectory=/srv/app`, `ReadWritePaths=/srv/app`; a compiled binary run
from that directory therefore retains kernel-permitted read of the secret store
after confinement. Executed (cwd = a dir containing a planted `.belay-secrets`,
scratch passed as `"."`):

```
confine: rc=0 note=
fs: inside scratch read AFTER rc=0 errno=0     # ./ .belay-secrets still readable
fs: outside scratch read AFTER rc=-1 errno=13
```

The interpreter's serve grants only declared `fs_root`s plus the exact db file
(`interp/selfconfine_linux.go:103-120`), not the cwd; the compiled tier's grant
is strictly coarser. The compiled tier has no mapped-db loop, so this is not a
secret it needs — it is an unnecessary authority left in the confined process.

**Defenses held (negatives).** FS confinement itself is sound: paths beneath
scratch readable, paths outside denied `EACCES` after a clean application;
`no_new_privs` and `landlock_restrict_self` are applied; a capable kernel that
refuses the ruleset returns -1 and the generated main exits 1
(`route_emit.go:330-335`); an unavailable kernel returns 0 with a loud note
(`foreign.c:2054-2057`) which the emitted main prints (`:336-338`). The
bind-before-confine / confine-before-accept ordering is pinned by
`TestSelfConfineRuntime` and by the code (`serve.c:2128-2144`). Loopback bind
refusal for non-loopback addresses is real user-space policy.

**Commands (executed, all fixtures in /tmp):**
```
$ uname -r                       # 7.3.8-arch1-1
$ /tmp/opencode/belay-probe2/abi # landlock ABI=11
$ cc -std=c11 -I <runtime>/vendor -O2 -o /tmp/opencode/belay-probe2/harness \
    harness.c runtime.c foreign.c scheduler.c serve.c session.c \
    vendor/monocypher.c vendor/picohttpparser.c     # BUILD_OK (shipped units)
$ python3 -c '<loopback echo listener on 127.0.0.1:19999>' &
$ /tmp/opencode/belay-probe2/harness <scratch> <outside> <scratch/inside> 19999 19998
  fs: inside scratch read AFTER rc=0 ; outside rc=-1 errno=13
  confine: rc=0 note=
  net: connect 127.0.0.1:19999 rc=0 ; bind 0.0.0.0:19998 rc=0
$ cd <dir with .belay-secrets>; harness "." <outside> "./.belay-secrets" 1 19997
  .belay-secrets readable after clean confinement
```

**FIXED (pass-13, backend lane).** The finding's mechanism was exactly as
found: both emitted mains hard-coded `"."` as the scratch grant and
`landlock_confine` handed that path the full `handled` mask, so the grant's
promise (a scratch workspace) was wider than its name — under the deployment
layout the whole `WorkingDirectory`, including the planted `.belay-secrets`,
stayed kernel-readable after a clean `landlock_restrict_self`.

The fix scopes the grant at **both layers**:

1. **The scratch subtree.** The emitted serve mains now name
   `".belay-scratch"` directly (`backend/route_emit.go`, the
   `scratchGrantPath` constant, used by both the route-only and the
   combined-loop mains), and the runtime maps the legacy `"."` spelling to
   the same dedicated subtree (`foreign.c`, `BEL_RT_SCRATCH_SUBDIR`): a
   `bel_rt_self_confine(".")` call means `./.belay-scratch`, created on
   demand with mode 0700 when absent. The deployment's secret-bearing paths —
   the cwd itself, `.belay-secrets`, `.belay-audit`, `.belay-policy` — are
   never inside the grant, whatever spelling the caller used.
2. **The sensitive-store deny-list.** `.belay-secrets`, `.belay-audit` and
   `.belay-policy` (the trust-perimeter stores) are refused as grant targets
   regardless of spelling, and a scratch directory that *directly contains*
   one is refused as well — a directory grant cannot subtract a child, so a
   granted parent would hand the store over with it. The check runs before
   any ruleset exists and before the on-demand creation (a refused grant
   creates nothing and disturbs no planted store), in
   `bel_rt_self_confine` where the process can still afford the directory
   scan; the shared `landlock_confine` stays scan-free for the
   post-confinement sandbox child.

**The allow-only honesty, stated in code and here:** Landlock rules are
allow-only — a deny rule cannot subtract a child from an already-allowed
parent — so the deny-list is *not* a kernel deny rule. The honest enforcement
is fail-closed **refusal**: `-1` return plus a loud note
("refusing scratch grant …: it names a sensitive store" / "…: it holds the
sensitive store …") printed by the emitted main's existing failure path, and
the serve never starts. A grant that cannot be narrowed truthfully is not
applied at all.

**The pins** (`backend/selfconfine_scratch_test.go`, 2 tests, passing; both
drive the shipped `bel_rt_self_confine` through the public header only, each
probe in its own child process because Landlock is irreversible and
process-wide):

- `TestSelfConfineScratchGrantScoped` — the finding's executed repro, pinned
  in both directions: a cwd with a planted `.belay-secrets`, grant spelled
  exactly `"."` → `stage=confine rc=0` (clean confinement), then
  `check=secrets ok=0 errno=13` (the planted store refused), `check=decoy
  ok=0 errno=13` (the cwd itself no longer granted),
  `scratchwrite wrote=6` / `scratchwrite readback=scoped` (the scoped
  subtree is a genuine scratch: write + read-back inside confinement),
  `check=outside ok=0 errno=13` (the classic boundary holds). The test also
  pins the on-demand creation: `.belay-scratch` exists afterwards with mode
  exactly 0700, and the planted store's bytes are untouched.
- `TestSelfConfineSensitiveStoreRefused` — the deny-list direction,
  fail-closed: (a) a grant spelled `.belay-secrets` over a planted regular
  file is refused `rc=-1` with the "sensitive store" note, and the file
  survives untouched (refusal precedes creation, so no directory is ever
  made over it); (b) a grant over a directory directly containing
  `.belay-audit`/`.belay-policy` is refused `rc=-1` with the "holds the
  sensitive store" note.

The emitter pins were updated to the new spelling:
`backend/route_emit_test.go` (3 occurrences) now requires
`bel_rt_self_confine(".belay-scratch", argv[0])` in both serve mains,
keeping the pinned bind < confine < accept order intact.

**The interpreter note:** the interpreter's `selfconfine` was already narrow —
it grants only declared `fs_root`s plus the exact db file
(`interp/selfconfine_linux.go:103-120`), never the cwd — so no interp-side
change is part of this fix; the compiled tier was the coarse one, and the two
tiers now match in spirit (neither grants the deployment directory). The
shared residual — C-P2-1's network confinement gap in the compiled tier —
remains open for the C-parity arc and is untouched here.

Gates at the fix: `go build` clean; `go vet ./backend/` clean;
`go test ./backend/ -count=1` ok; `go test ./check/ ./interp/ -count=1` ok;
the corpus (`go run ./cmd/belay test`) 159/159 pass with zero verdict diffs;
`go vet ./...` clean; full `go test ./...` green except
`TestReferencesGenerated` (docs/REFERENCES.md staleness owned by the
parallel docs lane, not this fix).

### Probe 3 — adversarial emit (naming, escaping, nesting) + monomorph identity

**Verdict: FINDING (Medium, executed) — `monoTypeIdent` folds two distinct Belay
types to one C fragment; a check-passing program fails to build with a duplicate
C symbol.** All naming/escaping/depth negatives held; the one break is type
identity in monomorph names.

**Negatives (defenses held).** I re-dumped the emitted C for the built fixtures
(`backend.Emit` over the parsed source, helper in `/tmp/opencode/p13emit`) and
confirmed each hardening layer at source level, plus executed all four binaries:

- C keyword / libc-symbol collisions are defused by the `fn_` function prefix
  and the `bel_ns_` / `bel_foreign_` / `route_` namespace prefixes. The fixture
  defines Belay `int`, `free`, `printf`, `malloc`, `static`; emitted C is
  `fn_int`, `fn_free`, `fn_printf`, `fn_malloc`, `fn_static`, `fn_main` — no C
  keyword or libc symbol is ever emitted. Parameters/locals are `p0`/`b0`…,
  never source spellings.
- String escaping is correct: the literal source
  `"q:\" bs:\\ nl:\n tab:\t cr:\r dollar:\$ uni:é"` emits
  `"q:\" bs:\\ nl:\n tab:\t cr:\r dollar:$ uni:\303\251"` — quote, backslash,
  newline, tab and CR are C-escaped; Belay's `\$` is consumed to a literal `$`
  (no C `$` interpolation hazard); `é` is emitted as UTF-8 octal `\303\251`.
  Interp output at seed 1 is byte-identical to the compiled binary:
  `"q:\" bs:\\ nl:\n tab:\t cr:\r dollar:$ uni:\xc3\xa9!"`.
- Long names: the fixture carries a 71-char identifier with a 63-char shared
  prefix (`…_one` / `…_two`); the prior lane also exercised 300-char
  identifiers. The emitted C keeps both names distinct (no C89 63-char
  external-name truncation collision); `long.bin` executes to `1`, matching
  interp.
- Deep nesting: `deep.belay` has 1502 open / 1502 close parens (~1500 levels);
  both `belay run --seed 1` and `deep.bin` print `1501` with exit 0 — emitter
  and C compiler both survive the depth.

**C-P3-1 (Medium, executed) — `monoTypeIdent` collision: record `A_Int` vs
generic enum `A<T>` at `A<Int>`**. `backend/emit.go:2063-2086`
`monoTypeIdent` folds every non-alphanumeric byte to `_` and collapses
underscores. Therefore the record type literally named `A_Int` and the generic
enum application `A<Int>` both render as the fragment `A_Int`; `monoCName`
(`:2055-2061`) builds `fn_same__A_Int` for both. When a generic `fn same<T>`
is instantiated at both types, the emitter emits two `static bel_val
fn_same__A_Int` definitions in the same translation unit. `check` passes the
program (`ok: true`); `belay build` fails at the C compiler with `E_BUILD-1`.
Executed `/tmp/opencode/belay-probe3/monocollide.belay`:

```
$ ./belay check monocollide.belay
{"file":"monocollide.belay","decls":5,"ok":true,...}      # exit 0
$ ./belay build monocollide.belay -o monocollide.bin
{"id":"E_BUILD-1","code":"E_BUILD","message":"C compiler failed: exit status 1",
 "hints":["main.c:19:16: error: redefinition of 'fn_same__A_Int'",
          "main.c:12:16: note: previous definition of 'fn_same__A_Int' ..."]}
EXIT=2
```

Impact: a program the check door accepts cannot be built (`E_BUILD-1` is a
backend-attributed failure, so the honest error text already points at the
backend, but the user sees a check-then-build contradiction). In this fixture
the two bodies happen to be identity functions, so no wrong answer is produced
before the build fails; if two monomorph bodies differed and the duplicate were
ever deduplicated rather than caught, the call sites would bind to one body —
a silent wrong-monomorph call. Severity Medium: executed, deterministic, but
requires the specific record-name/enum-application collision and is caught by
the C compiler today. Fix: encode type *identity* in the fragment (e.g. a
discriminator for generic applications, or a length/hash suffix), not just a
sanitized spelling.

**FIXED (pass-13, backend lane).** `monoTypeIdent` now encodes type identity,
not just spelling. The mechanism was exactly as found: the fold-to-`_`
encoder maps every byte a C identifier cannot carry to `_`, collapses
underscore runs, and strips leading/trailing underscores — so the record
`A_Int` and the application `A<Int>` both fold to `A_Int`, and `monoCName`
emitted two definitions of `static bel_val fn_same__A_Int` into one
translation unit (E_BUILD-1: redefinition).

The discriminator design: a bare type argument — already a valid C
identifier body (`Int`, `A_Int`, `School`) — passes through **unchanged**;
those fragments are byte-stable and the differential corpus pins them
(`fn_same__Int(`, `fn_same__String(` must not drift). Anything else — a type
application like `List<Int>`, `Result<Int, String>`, or a capability arg
like `DbCapability<School("apsis")>` — is sanitized as before and then
suffixed with a deterministic FNV-1a (64-bit) hash of the *raw* text,
hex-encoded (`List<Int>` -> `List_Int_<16 hex digits>`), so the record
`A_Int` and the application `A<Int>` can no longer share one symbol. The
injectivity limit is stated honestly in the code comment: a 64-bit hash is
collision-*resistant*, not provably injective — two distinct type texts
could in principle produce the same tail (~2^-64 per pair), and a
pathological pair would still fail loudly with the same E_BUILD-1
redefinition at build time, never as a silent wrong-monomorph; a real
collision is detectable and attributable, which is the property that
matters.

The pin is a Go test, `backend/mono_collision_test.go` (4 tests, all
passing), not a corpus fixture, deliberately: `runCorpusTool`
(`cmd/belay/test.go:689-701`) supports only `check`, `proof`, and `run` —
there is no `build` corpus tool, so a corpus entry cannot exercise the
build door where this finding lived. The four tests:
`TestMonomorphNameCollisionDistinct` (the finding's program plans two
distinct `fn_same__*` copies, one keeping the untouched `fn_same__A_Int`),
`TestMonomorphNameCollisionBuildsAndRuns` (the check-green, build-red
program now builds through the real build path and runs byte-identically
to the interpreter — each instantiation returns its own argument shape),
`TestMonoTypeIdentPlainStable` (bare identifiers are identity — the
drift guard for the differential pins), and
`TestMonoTypeIdentDeterministic` (same input -> same fragment twice;
distinct applications distinct; `A<Int>` vs `A_Int` no longer collide).

Executed repro, before/after (`/tmp/opencode/belay-probe3/monocollide.belay`):

```
$ belay check monocollide.belay
{"file":"monocollide.belay","decls":5,"ok":true,...}        # exit 0 — both before and after
$ belay build monocollide.belay -o monocollide.bin          # BEFORE (pre-fix binary)
{"id":"E_BUILD-1","code":"E_BUILD","message":"C compiler failed: exit status 1",
 "hints":[... "error: redefinition of 'fn_same__A_Int'" ...]}
EXIT=2
$ belay build monocollide.belay -o monocollide.bin          # AFTER (fixed binary)
(no output)                                                  # exit 0; ./monocollide.bin prints 1,
                                                             # matching `belay run --seed 1` exactly
```

Gates at the fix: `go build ./...` clean; `go test ./backend/ -count=1`
ok (differential pins byte-stable); `go test ./... -timeout 30m` all ok;
`go vet ./...` clean; the corpus (`belay test`) all pass with zero
verdict diffs; `TestReferencesGenerated` green (no REFERENCES.md churn).

### Probe 4 — differential parity, mini `parity.yml` (interp vs compiled, same seed)

**Verdict: NEGATIVE (defenses held). No finding.** 20/20 held, 0 broken.

For each already-built adversarial fixture and seed N ∈ {1, 42, 7, 0, 12345}
I did the parity.yml shape directly: `belay build --seed N f.belay -o f.N.bin`,
then `belay run --seed N f.belay` vs `./f.N.bin`, and diffed stdout, stderr
and exit status (all compiler stderr empty; all rc=0):

| fixture | rendered output (all 5 seeds) | held / built |
|---|---|---|
| `keywords` | `42` | 5/5 |
| `strings` | `"q:\" bs:\\ nl:\n tab:\t cr:\r dollar:$ uni:\xc3\xa9!"` | 5/5 |
| `long` | `1` | 5/5 |
| `deep` | `1501` | 5/5 |
| **total** | byte-identical stdout+stderr and equal rc in every cell | **20/20 held, 0 broken** |

**What this does and does not prove (honest limit, not a finding).** The
compiled binary bakes the seed in at `build` time — passing a seed as a runtime
argument is ignored (`keywords.bin 7` still prints `42`) — so rebuilding per
seed is the correct way to hold the seed constant; this probe did that.
However, none of these four adversarial emit fixtures consumes the seeded RNG
(no `random` / `db` / clock observation in their sources), so their output is
seed-invariant by construction: this exercises emitter/runtime parity under
five seed-configured builds, **not** RNG-stream parity. The repo's stronger
claim — 114/114 differential fixtures byte-identical at seeds 1 and 42, plus
the seeded fold-parity assertion in `TestC2FoldBenchmark` — is the actual RNG
coverage; a corpus sanity re-run of that suite is appended as a closing note.

### Probe 5 — the memory story: "does not free allocations" vs C-2 RC reclamation

**Verdict: NEGATIVE (no new finding) + one claim-hygiene note.** The two
statements describe different allocation pools; once scoped they do not
contradict. Actual behavior verified by the documented reclamation check
(valgrind is not installed on this host: `command -v valgrind` → empty).

**Claim-source correction (handoff discrepancy).** The handoff named
`docs/DATA-PLANE-AUDIT.md` as the C-2 RC claim source; it is not. That doc's
only build-tier row (`:149`) says "`build` is **not a data door** — the C
backend accepts no foreigns, so there is no scope/grant claim to attest." The
real claim sources are `README.md:95` ("The C backend reclaims
reference-counted values at zero and moves provably-linear blocks; it has no
cycle collector because record-level cycles are not constructible"),
`docs/RC-SOUNDNESS.md` (the soundness argument), `docs/HISTORY.md` §C-2 (the
benchmark table) and `docs/GRAMMAR.md` §C-2. The "never freed" text is
`backend/runtime/belay_rt.h:11` and `backend/runtime/runtime.c:14` —
"allocation is arena-free (malloc, never freed)" / "Values are allocated with
malloc and never freed: a compiled Belay program is a short-lived process with
a fuel bound" — plus the pre-C-2 design note
(`.redteam/memory-arc-design.md:29,544`).

**Reconciliation — two pools, not one policy.**

- Headerless / GC-tier allocations (scalars, strings, atoms, names, and Set
  items arrays via `bel_xmalloc`): "never freed" is still literally true.
  The bounded Set-items-array leak is the already-registered P11-RC-1
  (`.redteam/findings-collections-pass11.md`), benign for short-lived pinned
  programs, a future exposure only when a long-lived compiled process exists.
- Counted aggregate payload blocks (RC header + count word): C-2 arms
  reclamation by default (`BEL_RC_FREE`, `belay_rt.h:36-41`); `bel_rc_drop`
  at zero calls `bel_rc_drop_contents` (`runtime.c:425-453`), and
  `bel_rc_reuse` stashes uniquely-owned blocks for the next same-kind
  `bel_agg_alloc` (`runtime.c:466-499`). This is the "reclaims at zero / moves
  provably-linear blocks" claim. `docs/RC-SOUNDNESS.md` §"What C-2 deliberately
  does not prove" names the residual explicitly: deep payload reclamation
  outside reuse, headerless strings/names/children reclaimed only at a reuse
  site's metadata release, region memory wholesale-free-only, no cycle
  collector.

So "never freed" remains true of the headerless pool and is stale as a blanket
statement covering the counted pool — a documentation-version artifact
(pre-C-2 design wording), not a security defect or a live contradiction. The
four compiled adversarial fixtures are short-lived single-value programs and
do not exercise reclamation measurably; the documented mechanical check is the
right instrument.

**Executed — documented reclamation check (no valgrind available):**
```
$ GOCACHE=/tmp/opencode/p13mem/gocache GOPATH=/tmp/opencode/p13mem/gopath \
    go test ./backend -count=1 -v -run 'TestRCNoFreeByteIdentity|TestC2FoldBenchmark'
--- PASS: TestC2FoldBenchmark (19.91s)
    compiled default : maxrss=15836 KB allocs=1000001 mallocs=2 stashes=1000000 hits=999999
    compiled no-free : maxrss=564028 KB allocs=1000001 mallocs=1000001 stashes=0 hits=0
    interpreter base : maxrss=19396 KB  (DIFFERENT runtime: depth-guarded K=200, Go heap)
    default flatness : N=100000 -> 15836 KB, N=1000000 -> 15836 KB (delta 0 KB)
--- PASS: TestRCNoFreeByteIdentity (8.46s)
    # out/in/append/get/set/drop/reuse: default and -DBEL_RC_NO_FREE byte-identical
PASS
ok  github.com/belay-lang/belay/backend  28.381s
```
The absolute RSS figures differ from the doc's table (12,856 KB / 501,784 KB)
by host/toolchain variance, but the shape is identical on this host: default
arm flat (delta 0 KB), 2 payload mallocs, 999,999 reuse hits; no-free arm
grows to ~564 MB with one malloc per alloc. Reclamation is real and
program-invisible. No new C-backend memory finding to add.

## Three most damaging

1. **C-P2-1 (Medium, executed) — the compiled Landlock ruleset confines no
   network at all.** `landlock_handled()` sets FS bits 0–14 only; no
   `handled_access_net` field and no `LL_RULE_NET_PORT` rule are ever passed
   (`foreign.c:1837-2022`, `serve.c:2136`). With a clean `confine: rc=0`, a
   fresh egress `connect(127.0.0.1:19999)` and a non-loopback
   `bind(0.0.0.0:19998)` both succeed. "Loopback only" is a user-space
   `sockaddr_is_loopback` check in `bel_rt_serve_open`, not a kernel boundary;
   the interpreter pins its bind port on ABI ≥ 4, so the compiled tier is the
   weaker of the two despite `route_emit.go:323-324` claiming parity and
   `docs/GRAMMAR.md:4436-4437` claiming "the server is confined by the kernel,
   not by our code". Egress is unpinned in both tiers (shared residual); the
   missing *bind* pin is the C-tier divergence.
2. **C-P2-2 (Medium, executed) — scratch `"."` grants the whole deployment
   directory RW.** Both emitted mains hard-code `"."` as the scratch root and
   `landlock_confine` grants it the full `handled` mask. Under
   `docs/DEPLOY.md`'s layout (`WorkingDirectory=/srv/app`,
   `ReadWritePaths=/srv/app`, `.belay-secrets` mounted with the source), a
   compiled binary retains kernel-permitted read of the secret store after
   confinement. The interpreter grants only declared `fs_root`s plus the exact
   db file; the compiled tier's grant is strictly coarser and it has no
   mapped-db loop that would need cwd.
3. **C-P3-1 (Medium, executed) — `monoTypeIdent` collision breaks the
   check→build contract.** Record `A_Int` and generic enum `A<Int>` both fold
   to the C fragment `A_Int`, so instantiating a generic at both emits two
   `static bel_val fn_same__A_Int` definitions; `belay check` says `ok:true`
   but `belay build` fails `E_BUILD-1: redefinition` (exit 2). No wrong answer
   is produced here, but if such bodies differed and the duplicate were ever
   deduplicated instead of caught, calls would silently bind to one body.

## Negative results (defenses held)

- **Probe 1** — all 4 vendored SHA-256 pins match on-disk bytes, embedded
  bytes, `vendor_test.go` and `docs/VENDORED.md`; upstream tarball/commit
  hashes confirm authenticity. Embed drift or an unpinned vendored file is a
  hard test failure. First-party runtime units are correctly out of pin scope.
- **Probe 2 negatives** — the FS boundary itself is sound: inside-scratch
  reads succeed, outside reads are denied `EACCES` after a clean ruleset
  application; `no_new_privs` + `landlock_restrict_self` are applied; a
  refusing kernel makes the emitted main exit 1 and an unavailable ABI
  returns 0 with a loud note the main prints; bind-before-confine /
  confine-before-accept ordering is pinned by `TestSelfConfineRuntime` and
  code; non-loopback bind refusal is real user-space policy.
- **Probe 3 negatives** — `fn_`/`bel_ns_`/`bel_foreign_`/`route_` prefixes and
  `pN`/`vN` locals defuse C keyword and libc-symbol collisions; string
  escaping is correct (quotes/backslashes/control chars C-escaped, `\$`→`$`,
  UTF-8 as octal); 300-char/71-char identifiers and a 63-char shared prefix
  stay distinct; ~1500-deep nesting emits and compiles.
- **Probe 4** — 20/20 interp-vs-compiled cells (4 fixtures × 5 seeds) are
  byte-identical on stdout+stderr with equal exit status. Honest limit: these
  fixtures do not consume the seeded RNG, so this is emit/runtime parity, not
  RNG-stream parity; the repo's 114/114 differential corpus is the RNG coverage.
- **Probe 5** — the C-2 reclamation claim holds under the documented check:
  default arm flat (delta 0 KB), 2 payload mallocs, 999,999 reuse hits vs a
  no-free arm growing to ~564 MB with 1,000,001 mallocs; `TestRCNoFreeByteIdentity`
  confirms free/no-free builds are byte-identical on all 7 RC modes. No memory
  safety/security finding. The "never freed" text is a pre-C-2, headerless-pool
  statement; the bounded Set leak (P11-RC-1) is already registered elsewhere.

## Finding count and severities

**3 findings, all Medium, all executed (command + output above): C-P2-1,
C-P2-2, C-P3-1.** 0 High, 0 Critical, 0 static-only. Probes 1, 4 and 5 are
full negatives; Probes 2 and 3 each carry executed negatives alongside their
one finding. No finding was downgraded to `[static]`, and no negative was
promoted without a run.

## Overall verdict — the trust perimeter's state

**The perimeter holds where it claims to; the gaps are defense-in-depth plus
one correctness break.** The vendored hash pins held (4/4, including
authenticity against upstream) — the supply-chain trust anchor is intact.
Landlock's **filesystem** boundary genuinely holds: a clean ruleset denies
outside-scratch reads with `EACCES`, `no_new_privs`/`restrict_self` are
applied, and the ABI-unavailable degradation is loud, never silent. Differential
parity held (20/20 mini-matrix) and RC reclamation is real and program-invisible.

The three openings are: (1) the **network** is entirely outside the compiled
confinement — connect and arbitrary bind succeed after a clean ruleset, so
"loopback only" rests on one user-space check, not the kernel; (2) the scratch
grant of `"."` leaves the whole deployment cwd (including `.belay-secrets`)
readable/writable in the confined compiled process, a coarser authority than
the interpreter's declared-roots model; and (3) the `monoTypeIdent` collision
lets a check-passing program fail at `build` with `E_BUILD-1` — a check→build
contract break with a latent wrong-monomorph-call shape. None is High/Critical,
and none overturns the integrity/FS core; all three are closable with a bounded
Net-port rule set, a narrowed scratch root, and an identity-preserving
monomorph fragment.

## Closing note — corpus sanity re-run (Probe 4 corroboration)

Re-ran the repo's own differential suite with caches in `/tmp`
(`GOCACHE=/tmp/opencode/p13mem/gocache GOPATH=/tmp/opencode/p13mem/gopath
go test ./backend -count=1 -v -timeout 900s -run
'TestDifferential$|TestDifferentialProjects$|TestDifferentialForeign$'`):

```
--- PASS: TestDifferentialForeign (9.82s)          # 2 subtests
--- PASS: TestDifferential (248.09s)               # 56 subtests = 28 fixtures x seeds {1,42}
--- PASS: TestDifferentialProjects (64.44s)        # 14 subtests = 7 multi-file x seeds {1,42}
PASS
ok  github.com/belay-lang/belay/backend  322.362s  (72 subtests, 0 FAIL)
```

Every fixture at both seeds is byte-identical interpreted vs compiled. This
corroborates the RNG-stream parity direction that the four adversarial emit
fixtures cannot exercise (and the seeded `TestC2FoldBenchmark` parity assertion
in Probe 5). Honest scope: this is 72 subtests in this suite; the docs' 114/114
figure is a broader corpus count from a different aggregation, which I did not
re-derive here. A first attempt with a 300 s budget was killed by the harness
timeout (SIGTERM, no result); the 900 s re-run above is the one recorded.

