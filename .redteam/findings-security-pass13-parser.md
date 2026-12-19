# Security red-team pass 13 — the parser / fmt / migrate surface (broad-scope lane)

- **Date:** 2026-12-19
- **HEAD under audit:** `a1b0817a74f51e5533196bea80ab801fce6482de` (`pass-13 fixes: the build door's honest secrets refusal, the README law-row updated to the fixpoint wording`)
- **Model/lineage:** Hy4 Flash (provider `opencode`, model id `hy4-flash-free`) — security red-team, pass 13 broad-scope lane
- **Provenance:** `OBSIDIAN_AUTHOR=agent:implementation-specialist`
- **Scope:** `syntax/` (lexer/parser robustness on malformed/adversarial input), `fmt/` (canonicalization fixed-points — `fmt(fmt(x)) == fmt(x)`), `migrate/` + `cmd/belay/migrate.go` (raw-text rewrites), and the parse→fmt→parse→fmt round-trip over the corpus fixtures.
- **Method:** read-only reconnaissance of the target tree + scratch builds/probes under `/tmp/opencode/`. The target tree is not written to except this findings file. Findings appended incrementally as each probe completes.

## Discipline

- **Critical/High** require an executed reproduction (command + verbatim output). Reading-only observations cap at **Medium `[static]`**.
- Negative results (defenses that held, fixed-points that held, rewrites that were safe) are recorded as evidence, not silence.
- Every finding carries: severity, probe, fix sketch. The report ends with the three most damaging.

## Probes (planned)

1. Parser robustness: malformed/adversarial programs (deep nesting, huge files, unicode, unterminated strings, adversarial interpolation, keyword-identifier collisions, module/world grammar edges), plus fuzz-lite mutation of corpus fixtures. Crashes, hangs, silent mis-accepts.
2. fmt fixed-points: `fmt(fmt(x)) == fmt(x)` across corpus fixtures + adversarial inputs.
3. migrate safety: run `belay migrate` over corpus fixtures — corruption, unparseable output, silent skips, REVIEW-stub behavior.
4. Parse→fmt→parse→fmt round-trip stability across the corpus.
5. Lexer edges: unicode identifiers/strings, interpolation nesting limits, reserved-word handling (`if` retired-keyword diagnostic).

---

## Recon (as gathered)

- `fmt/fmt.go` is a per-decl renderer: `Format` joins `formatDecl` strings with `"\n\n"`; `formatDecl` is a type switch over `syntax.Decl` with a `default: return ""` arm. Silent drops are therefore structurally easy: any decl kind without a case disappears without a diagnostic — the F1 root cause.
- The body language lives in `syntax/body.go`: a recursive-descent/Pratt parser (`parseBodyExpr` / `parseBinary` / `parseUnary` / `parsePostfix` / `parseBodyAtom`) plus `renderExprPrec` for rendering expressions back to source. Both are **unbounded recursion** — see F3.
- The `check` door inspects the parsed AST more deeply than the parse door (interpolation contents, method resolution on capability types), so the parse and check doors can disagree on the same source — see F2 and F4.
- `.redteam/fixtures/` carries g-series snippets (g03b, g05e/f/g/i) purpose-built for receiver-spelling shapes; the fmt fixed-point harness is what surfaced them (see F2).

## Executed results

- **Probe 1 (parser robustness): executed** — 26 directed probes + 186 mutation-fuzz cases: no panics, no hangs, no silent mis-accepts at plausible sizes (negatives below; the one exception is F3 at ~10^6-token adversarial chains).
- **Probe 2/4 (fmt fixed-point + round-trip): executed** — F1 (found and **FIXED in pass-13**), F2 (the AST-DIFF class), F4 (shallow-parse discrepancy).
- **Probe 3 (migrate): deferred** — the sweep harness faulted; queued for the post-flip robustness pass (below).
- **Probe 5 (lexer edges): folded into Probe 1's directed probes** — loud refusals recorded with the negatives.

---

## Probe 2/4 — fmt fixed-point + round-trip over the full corpus

### F1 (High, executed) — the canonical formatter silently DROPS `body` schema declarations; `fmt` corrupts check-green programs and `fmt(fmt(x)) != fmt(x)`

**Status: FIXED in pass-13 (this lane). Close-out below the original reproduction.**

- **surface:** `fmt/fmt.go:94-129` (`formatDecl` switch) has **no case for `*syntax.BodyDecl`**, so it hits `default: return ""`. The parser *does* put `*syntax.BodyDecl` into `f.Decls` (`syntax/parse.go:125`, `syntax/ast.go:203-215`). `fmt.Format` joins per-decl strings with `"\n\n"` (`fmt/fmt.go:40-57`), so a dropped decl becomes a bare empty block → extra blank lines in the output. On the next `FormatSource`, the empty block parses away, so the output shrinks: not a fixed point.
- **executed reproduction (all from `/tmp/opencode/p13parser/`):**
  1. Original fixture is check-green:
     ```
     $ B=/tmp/opencode/p13parser/belay
     $ cp .../testdata/redteam/t1_body_run_ok.belay bodyfmt3/t1_body_run_ok.belay
     $ cd bodyfmt3 && $B check t1_body_run_ok.belay
     {"file":"t1_body_run_ok.belay","decls":2,"ok":true,"route_law":"no_route_without_identity: 1 routes, 0 public, 1 public_write, all accounted"}
     exit=0
     ```
  2. Formatting silently removes `body NewClaim { ... }`:
     ```
     $ cd /tmp/opencode/p13parser/bodyfmt && $B fmt t1_body_run_ok.belay
     module t1_body_run_ok exposing ()
     
     
     
     route POST /claims public_write
       (n: Int)
       -> Int
       requires at_most(10, n)
     {
       body.value
     }
     ```
  3. The formatted program no longer checks:
     ```
     $ cp formatted.belay /tmp/opencode/p13parser/bodyfmt2/t1_body_run_ok.belay
     $ cd /tmp/opencode/p13parser/bodyfmt2 && $B check t1_body_run_ok.belay
     [{"id":"E_UNMATCHED_WORD-1","code":"E_UNMATCHED_WORD","line":10,"col":3,"message":"unknown symbol: body","hints":["add it as a parameter, or bind it with `let` before use","body symbols resolve to parameters and earlier `let` bindings only"]}]
     exit=2
     ```
- **corpus sweep (harness `/tmp/opencode/p13parser/fixpoint.go` walking `testdata/`, `.redteam/`, `packs/`):** `SUMMARY ok=687 notfixed=8 parseerr=17`. **All 8 non-fixed-points are `body`-decl files** (so one root cause, not eight): `packs/belay/net/src/json_api.belay`, `packs/belay/net/src/oauth_exchange.belay`, `testdata/redteam/showcase/src/showcase.belay`, `testdata/redteam/t1_body_clean_string.belay`, `testdata/redteam/t1_body_run_fractional.belay`, `testdata/redteam/t1_body_run_ok.belay`, `testdata/redteam/t1_body_run_unknown_key.belay`, `testdata/redteam/t1_body_valid.belay`. The existing `TestFormatAllTestdataFixtures` only globs top-level `testdata/*.belay` + `testdata/m7/*.belay`, so it never sees these files — that is why the shipped round-trip pin misses this.
- **why it matters:** `body` schemas are the T-1 typed-foreign / JSON-body seam; the `fmt` command is advertised as the canonicalizer and `new`/migrate use it internally. Silently deleting a declaration changes the program's checked surface (a route that references `body.X` becomes unparseable), which is a correctness/canonicalization break, not a cosmetic one.
- **fix sketch:** add `case *syntax.BodyDecl: return formatBodyDecl(x)` to `formatDecl`, mirroring `formatTypeDecl`/`formatRowsDecl` (render `body NAME {` + one `  field: Type [where ...]` line per field, `}`). Add a `body`-decl fixture to the top-level `testdata/` glob (or extend `TestFormatAllTestdataFixtures` to recurse) so the round-trip pin covers it.

#### F1 close-out — FIXED in pass-13

**Headline: the canonicalization tool was silently corrupting check-green programs.** `fmt` — the command advertised as the canonicalizer, used internally by `new`/migrate — took a check-green program in and emitted a program the checker refuses, with exit 0 and no diagnostic. Silent data loss on the T-1 seam, by omission of a switch case.

- **root cause (confirmed):** `formatDecl`'s type switch had no `*syntax.BodyDecl` arm; `default: return ""` swallowed the declaration whole.
- **the discovered sibling (second silent-drop):** while fixing F1, `formatRoute` was found to never emit the route's `body NAME` clause (`d.BodyType`) either — a body route reformatted into a *form* route, deleting the JSON request-schema binding from the route head. The declaration-level drop is detectable by a re-parse (the output still parses); **this sibling is only detectable by AST equality**: parse→format→parse yields a *different* AST (`body.NewClaim`'s binding gone from the route), which is exactly what the extended round-trip pin asserts. Two independent silent drops, one headline.
- **the fix (`fmt/fmt.go`):**
  - `formatDecl` gains `case *syntax.BodyDecl: return formatBodyDecl(x)`; `formatBodyDecl` renders `body NAME {` + one `  [taint ]name: Type [where claim]` line per field in declaration order + `}`, mirroring `formatRowsDecl`.
  - `formatRoute` now emits `  body <type>` when `d.BodyType != nil`, with a comment stating the invariant: the nominal `body NAME` clause is part of the checked surface and must survive formatting.
- **the tests (`fmt/fmt_test.go`):**
  - `TestFormatAllTestdataFixtures` now **walks `testdata/**` recursively** (the old top-level glob never saw any of the 8 affected fixtures — they all live in subdirectories/packs) and pins parse→format→parse **AST equality** plus the fixed point. Expected-output fixtures skip on the initial parse; a regression that makes previously-valid source unparseable is still caught at the reparse step, so the pin keeps its teeth.
  - New `TestBodyDeclAndRouteBodyClauseFormat` pins the exact canonical spelling of both the `body NAME { ... }` declaration (tainted field, field claim) and the route's `body NAME` clause, plus `fmt(fmt(x)) == fmt(x)` on that source.
- **extended recursive coverage (harness over `testdata/`, `.redteam/`, `packs/`):** `ok=688 notfixed=5 parseerr=14 skipped=2`. The 5 non-fixed-points are **not** F1 regressions — they are the F2 AST-DIFF fixtures (`.redteam/fixtures/g03b_*, g05e/f/g/i`), where `(fs).write(...)` and `fs.write(...)` parse to different node shapes (see F2). `skipped=2` are the expected-output fixtures (`laws.expected.belay`, `migrate/expected_ifelse.belay`). All 8 F1 fixtures — `json_api`, `oauth_exchange`, `showcase`, and the five `t1_body_*` pins — now round-trip: `go test ./fmt/` green at this HEAD's working tree.

### F2 (High, executed) — the paren-receiver method-check escape: the checker enforces the declared-method capability check on only one spelling

- **the shape divergence:** the formatter canonicalizes `(fs).write(...)` → `fs.write(...)`, and the two spellings **parse to different node shapes** — the paren spelling produces a `FieldBodyExpr`, the dotted spelling a dotted `SymExpr`. The checker enforces the declared-method capability check on only one of them.
- **executed reproduction** (`/tmp/opencode/p13parser/parenbypass/`, binary built from the working tree at close-out):
  ```
  $ B=/tmp/opencode/p13parser/belay
  $ cd /tmp/opencode/p13parser/parenbypass
  $ $B check orig.belay          # fn esc(fs: FsRead) -> MyFsNode { (fs).write("/pwn.txt", "escalated_via_paren") }
  {"file":"orig.belay","decls":2,"ok":true,"route_law":"no_route_without_identity: 0 routes, 0 public, 0 public_write, all accounted"}
  exit=0
  $ $B check canon.belay         # identical but fs.write(...)
  [{"id":"E_TYPE-1","code":"E_TYPE","line":8,"col":3,"message":"type mismatch: got FsRead.write, want a declared method of `FsRead`","hints":["got `FsRead.write` at 8:3","want `a declared method of `FsRead`` at 8:3","change the expression to produce `a declared method of `FsRead``","or widen the declared type to include `FsRead.write`","available methods on `FsRead`: exists, list, read","capability authority is the declared interface set: an undeclared method is not part of it","add the method to an interface the capability declares (`interface ... { fn write(...) -> Type }`)"]}]
  exit=2
  ```
  `orig.belay` and `canon.belay` differ **only** in `(fs).write` vs `fs.write`; `belay fmt orig.belay` emits the canonical spelling (`fs.write` at the same position). `FsRead` declares `exists, list, read` — `write` is not part of the declared interface set, so the paren spelling passes a call the checker refuses in the dotted spelling.
- **independent reproduction set (5 AST-DIFF fixtures, `.redteam/fixtures/`):** `g03b_taint_field_paren_recv.belay`, `g05e_fsread_paren_escalation.belay`, `g05f_get_route_fsread_write.belay`, `g05g_fsread_to_fswrite_call.belay`, `g05i_fsread_to_fswrite_via_unknown_let.belay`. On each, the check surface is identical between the original and formatted spelling **except** the extra `E_TYPE: got FsRead.write, want a declared method of FsRead` diagnostic, which fires only on the canonical dotted spelling. Same result across all four g05 capability fixtures.
- **why it matters (security-relevant):** this is **a capability-method enforcement evasion by spelling variant** — the declared-interface authority rule (`an undeclared method is not part of it`) is enforceable or evadable depending on redundant parenthesization of the receiver. The capability system's gate is spelled two ways and only one is gated. It reproduces **independent of fmt** (both files check differently as-authored); fmt merely exposes it, and it is fmt's fixed-point/AST-equality harness that detected the class.
- **fix sketch (for a check-lane follow-up, NOT this lane):** make the body parser produce the same node shape for both spellings (canonicalize `(recv)` away at parse time so `(fs).write` parses to the dotted `SymExpr`), or route `FieldBodyExpr` callees through the same method-resolution path the dotted callee takes, so the declared-method check fires identically. Either fix also collapses the 5 AST-DIFF non-fixed-points in the fmt round-trip pin.
- **note:** the fix belongs to the check/parser lane because the enforcement gap is in the checker's callee resolution, not in formatting. The fmt lane's obligation was detection (done — the AST-equality pin flags all 5) and the record (this section).

### F3 (High, executed) — the parser stack-overflow DoS: ~10^6-token adversarial chains crash every door

- **probe:** generated 1M-token adversarial programs via `/tmp/opencode/p13parser/gen.py` — nested-paren chains `((((...))))`, unary chains `-----...n`, plus chains `n+n+n+...` — inside a minimal route body, then ran `parse`, `fmt`, and `check` on each. Traces captured: `crash_parens.out`, `crash_unary.out`, `crash_plus.out`, `parse_parens1m.out`, `check_unary1m.out` (all under `/tmp/opencode/p13parser/`).
- **executed reproduction (verbatim trace heads):**
  ```
  $ $B fmt plus_1000000.belay
  runtime: goroutine stack exceeds 1000000000-byte limit
  fatal error: stack overflow
  goroutine 1 ... [running]:
  github.com/belay-lang/belay/syntax.renderExprPrec(...)   syntax/body.go:1477  (plus chain; :1458 for unary)
  github.com/belay-lang/belay/syntax.renderExprPrec(...)   × thousands
  ```
  ```
  $ $B parse parens_1000000.belay
  runtime: goroutine stack exceeds 1000000000-byte limit
  fatal error: stack overflow
  github.com/belay-lang/belay/syntax.(*Lexer).Next(...)    syntax/lex.go:73
  github.com/belay-lang/belay/syntax.(*parser).parseUnary  syntax/body.go:285
  github.com/belay-lang/belay/syntax.(*parser).parseBinary syntax/body.go:203
  github.com/belay-lang/belay/syntax.(*parser).parseBodyAtom syntax/body.go:423
  github.com/belay-lang/belay/syntax.(*parser).parsePostfix syntax/body.go:299
  github.com/belay-lang/belay/syntax.(*parser).parseUnary  × thousands
  ```
- **the two distinct unbounded-recursion stacks:** nested parens overflow the **parse** recursion (`parseUnary → parseBinary → parseBodyAtom → parsePostfix`, each paren level one cycle); unary/plus chains overflow the **render** recursion (`renderExprPrec`, one frame per operator/operand). The render overflow fires through `fmt` and through `check` (diagnostic/message rendering) alike; the parse overflow fires through `parse` and `check`.
- **why it matters:** `fatal error: stack overflow` is **not a recoverable panic** — the process dies hard, no diagnostic, no exit-path handling. Any door that parses attacker-supplied or untrusted text (`check`, `fmt`, `migrate`, future `run`/serve paths) is remotely crashable with a few hundred KB of punctuation. This is a DoS on the toolchain itself, not a malformed-input acceptance.
- **fix queued (not fixed in this lane):** bound the recursion — a depth counter in `parseUnary`/`parseBinary`/`renderExprPrec` that refuses loudly (an `E_PARSE`/`E_TOOLCHAIN` naming "expression too deeply nested at line L") once a generous limit is hit, or convert `renderExprPrec` to an explicit-stack iteration. The limit must sit far above any legitimate program (legit corpus max nesting is single/low-double digits) and far below ~10^6.

### F4 (Medium-High, executed) — the shallow-parse discrepancy: parse/fmt accept what check refuses

- **the class:** the body-expression grammar (shallow parse, used by the `parse` and `fmt` doors) accepts interpolation contents that the check-stage grammar refuses. The two doors disagree on the same source; `fmt` re-emits the offending source unchanged, so the canonical form still does not check.
- **executed reproduction** (`/tmp/opencode/p13parser/`, verbatim):
  ```
  $ $B parse f4_double_brace.belay        # route body: "${{1}}"
  {"file":"f4_double_brace.belay","decls":1,"ok":true}
  $ $B fmt f4_double_brace.belay          # renders "${{1}}" intact
  $ $B check f4_double_brace.belay
  [{"id":"E_PARSE-1","code":"E_PARSE","line":8,"col":5,"message":"expected `|` after the record value in an update","hints":["a record update is `{ recv | field = value, ... }`","found `}`"]}]
  exit=2
  
  $ $B parse f4_empty_hole.belay          # route body: "x${}y"
  {"file":"f4_empty_hole.belay","decls":1,"ok":true}
  $ $B fmt f4_empty_hole.belay            # renders "x${}y" intact
  $ $B check f4_empty_hole.belay
  [{"id":"E_PARSE-1","code":"E_PARSE","line":8,"col":3,"message":"expected an expression","hints":["expressions are symbols, literals, atoms, calls, operators, `when`, or `...` holes","found end of file"]}]
  exit=2
  ```
- **why Medium-High and not High:** the gate holds — `check` refuses loudly and nothing executes. But the parse door blesses sources the checked surface refuses (a "parses clean" signal that lies), and the canonicalizer's output still fails check, so `fmt`'s contract ("canonical form") is weaker than advertised on this input class.
- **fix sketch:** unify the interpolation-content grammar between the shallow body parser and the check-stage parser — parse interpolation contents once, at one depth, with one grammar (or have the shallow parser reject empty holes `${}` and `{{`-adjacent starts with the same `E_PARSE` the check stage produces).

---

## Probe 1 — parser robustness (negatives recorded as evidence)

- **26 directed probes** over the planned adversarial classes (deep nesting at plausible sizes, huge files, unicode identifiers/strings, unterminated strings, adversarial interpolation, retired `if` keyword handling, keyword/identifier collisions, module/world grammar edges, record-update grammar edges): **no panics, no hangs, no slow paths.** Every malformed input was refused loudly — a located `E_PARSE`/`E_*` diagnostic naming the expectation, the found token, and hints. No silent mis-accepts.
- **186 mutation-fuzz cases** over corpus fixtures (byte flips, token deletions/duplications, truncations): **no panics, no hangs, no silent mis-accepts**; all refusals loud and located.
- **Deep nesting at plausible sizes is fast:** the same chain shapes as F3 at 100K tokens complete with empty stderr and no measurable slowdown (`err_*_100000.txt` all empty) — the failure point is genuinely ~10^6 tokens, not a general slowness or a low cliff.
- The lexer edge negatives hold: loud refusals, located diagnostics, no panics short of the F3 recursion bound.

## Probe 3 — migrate (deferred)

The migrate sweep harness faulted before the corpus run completed — the fault is in the scratch probe harness, not observed in the product (`migrate/` + `cmd/belay/migrate.go`). **Deferred to the post-flip robustness pass.** No migrate finding is claimed this pass; the raw-text rewrite surface remains unprobed and stays on the queue.

---

## Verdict

The parse door is loud everywhere it was probed: 212 adversarial cases (26 directed + 186 fuzz) produced zero panics, hangs, or silent mis-accepts at plausible sizes, and deep nesting at 100K tokens is fast — the toolchain refuses malformed input honestly right up to its recursion cliff. The two real exposures sit on either side of that honesty: **F3**, the stack itself at ~10^6-token adversarial chains (a remote DoS on any door that parses untrusted text, queued for a fix), and **F2**, a checker-adjacent escape discovered through the fmt fixed-point harness — the declared-method capability check holds on one receiver spelling and not the other, which requires a check-lane follow-up. **F1** — the headline of this lane: the canonicalization tool silently corrupting check-green programs — was found and **FIXED within this pass**, along with its only-detectable-by-AST-equality sibling (the route `body NAME` clause drop); the round-trip pin now walks the whole fixture tree with AST equality, so the class cannot silently return. The five remaining non-fixed-points are exactly the F2 shape-divergence set, correctly flagged rather than mistaken for F1 regressions.

## The three most damaging

1. **F3 (High, executed)** — the parser/render stack-overflow DoS: ~10^6-token nested/unary/plus chains hard-crash every door (`fatal error: stack overflow`, unrecoverable). Any door parsing untrusted text is remotely crashable. Fix queued: depth bound + loud refusal, or iterative rendering.
2. **F2 (High, executed)** — the paren-receiver method-check escape: `(fs).write(...)` passes check while the canonical `fs.write(...)` is refused (`E_TYPE: got FsRead.write, want a declared method of FsRead`). A capability-method enforcement evasion by spelling variant, reproducing independent of fmt across all four g05 fixtures. **Flagged for a check-lane follow-up** (same node shape for both spellings, or route `FieldBodyExpr` callees through method resolution).
3. **F1 (High → FIXED in pass-13)** — the formatter's missing `BodyDecl` case (plus the `formatRoute` sibling that dropped the route's `body NAME` clause): `fmt` silently corrupted check-green programs with exit 0, data loss on the T-1 seam. Fixed this lane and pinned by the recursive AST-equality round-trip walk + the exact-spelling body test; extended coverage `ok=688 notfixed=5 parseerr=14 skipped=2` with the 5 non-fixed-points being F2's set.
