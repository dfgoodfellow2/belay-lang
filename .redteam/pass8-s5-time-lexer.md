# Pass 8 — Slot S5: the time surface (duration literals + the formatting verb)

Repo `Personal/belay` @ `612e662`; experiments under `/tmp/opencode/pass8-s5/` (fresh HEAD binary, a pre-change baseline binary built from `c92044c`, and a syntax white-box probe). Ruling read: `.redteam/time-followon-design.md`.

| ID | severity | status | impact | recommendation |
|---|---|---|---|---|
| **P8-S5-1** | Low | CONFIRMED | **Keyword adjacency changed token streams**: `3and`/`3or`/`3implies` previously lexed `TokInt(3)` + keyword (parse OK, then E_TYPE "type mismatch: got Int, want Bool"); now hard-error `E_PARSE "`and` is not a duration unit"`. Never a valid program (typing-invalid before), but the design's additive-claim wording ("Int immediately followed by Ident was a parse error") covers only Int+Ident — keyword tokens parsed fine before. The message/hints also imply the word is a calendar unit, which it is not. | Document the keyword-adjacency change in the design note (or exclude reserved keywords from the letter-run refusal); fix the message wording for non-unit letter runs. |
| **P8-S5-2** | Low | CONFIRMED | **`1y`/`mo` refusal hint does not steer to the ratified composition**: it says "write the millisecond count instead", never the ruling's `1d * 365` mapping (design §1.1/§4). Error-text fidelity gap only. | Reword the hint: "for a calendar span, compose exact durations (e.g. `1d * 365`) or pass the span as configuration." |
| **P8-S5-3** | Low | CONFIRMED (mechanized) / unreachable | `adjacent()` compares `next.Pos == prev.Pos + len(prev.Text)`, but an absorbed duration's `Text` is the canonical millis string (len ≠ source span). Mechanized: `3d(` → Text "259200000" (len 9) at pos 0, `(` at pos 2 → `0+9 != 2` → false (normal `3(` is true). Only caller is call-style type application (`parse.go:1477`) whose `prev` is TokIdent/TokPath — a duration Int cannot reach it. `School(3d)` refuses honestly. | Prefer span comparison over Text length; document as latent/unreachable. |
| **P8-S5-4** | Info/Low | CONFIRMED | **Downstream diagnostics lose the source spelling**: `describeToken` (tok.go:374) spells `TokInt` from canonical Text, so `let 3d = 1` reports "found integer 259200000" instead of `3d`. Design §2.1 claimed the original spelling is recoverable from the span — recoverable but unused. | Recover the source spelling from the span in `describeToken`/parse errors. |

## CLEAN (verified, no findings)
- All five units lex correctly; `0d`/`00d`/25-zero overflow-free zeros → 0.
- Overflow boundary+1 verified for EVERY unit; the "largest fitting duration" hint numerically correct for all five (s `9223372036854775`; m `153722867280912`; h `2562047788015`; d `106751991167`; w `15250284452`); boundary values themselves lex.
- Honest refusals name the full contiguous unit run (`3D`,`3W`,`3dd`,`3d3`,`3s2`,`3dx`,`3_d`,`3d_`,`3and`,`3or`,`3implies`) with the s/m/h/d/w set; non-ASCII digits (`٣d`,`３d`,`3٣`) refuse honestly (pre-existing generic "byte value" message — not duration-specific).
- String boundaries intact; spans preserved at file start / after blank lines / after a preceding line.
- **Cross-engine formatter differential BYTE-IDENTICAL**: lower/upper bounds exact and ±1ms, 1900/2100 non-leap vs 2000 leap Feb 29, negative epoch with sub-second millis (floor not truncate, both engines), saturation clamps both bounds; `belay run` vs native C binary byte-identical on every value.
- Absorption reaches all positions: law claims (`(1d * 365) == 31536000000` renders and proves), contract args (`requires is_less_than(x, 1d)`, `ensures is_equal(result, 2h)`), spawn bodies/args (`spawner.spawn("worker", out, 4h)`).
- Corpus: `t4_duration_refuse_mo/y` honest E_PARSE naming the unit; `t4_duration_ladder` run twice byte-identical (determinism pinned).

## NOT VERIFIED (labeled, not findings)
- `3d.foo` / `x.3d` dotted shapes vs the pre-change binary (validity unconfirmed; likely parse errors before and after).

## Slot summary
- CONFIRMED: 4, all Low/Info — the time surface is the cleanest slot of pass 8. The ratified semantics (exact millis, honest refusals, saturation, byte-identity) held everywhere probed; the findings are error-text fidelity and two latent lexer-hygiene items. Repo unmodified; nothing staged.
