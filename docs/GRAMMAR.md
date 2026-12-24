# Belay grammar

Status: **RUN-4** (current). This document records the surface grammar and the
arcs through M44 and the RUN-1–RUN-4 run door. The canonical verb list is
`belay verbs` (machine-derived from the dispatch tables and Base registries);
`docs/BUILTINS.md` is generated from it with `belay verbs --markdown` and must
not be edited by hand. `docs/SKILLS.md` is the agent-facing golden path; its
fenced programs are machine-checked by `TestSkillsSnippets`. The interpreter and
C backend
execute the *runnable* subset (the C backend takes no
foreigns, emits routes as entry points through the C3-3b route emission, and
rejects channels) and share
the value, rendering, branch, collection, record/enum, and interpolation
semantics. It
covers declarations, signatures, contract
blocks, law claims, parsed bodies (statements plus an implicit-return
expression with operators and `when`), user-defined struct and enum types with
field claims, memberwise construction, record update, and the runtime semantics
the interpreter and C backend share. `when` replaces the M7 `if`/`else` form,
and `dispatch` covers a law-declared partition. M10 adds the String-only `++`
operator and type-directed methods on built-in values; strings are UTF-8 byte
sequences. M12 widens law claim operands to carry the body term grammar
(arithmetic, `len(term)`, and `++` in length positions), so a central law can
state a length sum. M13 adds `/` and `%` at the multiplicative tier, pinned to
Go truncation everywhere, plus the `divisible_by` Base condition and the
bitblast-retry proof tier over BV64. M15 adds collection literals and
comprehensions: `[a, b]` is a list, `[k: v]` is a map, `[:]` is the empty map,
and `[expr for x in xs where cond]` filters and maps in one pass. M16 adds the
Base `Result<T, E>` and `LookupError` enums, expected-type-directed generic
enum checking, typed error enums in signatures, and the crash/Result boundary.
M17 adds **string ergonomics** and keeps it provable: **interpolation**
(`$name`, `${expr}`) that evaluates as the `++` chain it denotes, so a length
claim over an interpolated string is proven by the len-concat rewrite; **multi-line
literals** (`"""` with Swift-style indentation stripping); and a **method
surface** (`split`, `join`, `trim`, `replace`, `starts_with`, `ends_with`,
`upper`, `lower`) on the M10 type-directed mechanism, byte-level and
differential-pinned against the C runtime. A literal dollar is `\$`, and
`belay migrate` rewrites pre-interpolation source.
The `belay migrate` tool also rewrites legacy if/else source.
M18a adds **capability interfaces**: `interface` declarations with method
contracts, explicit `impl Iface for T` satisfaction, and `capability Name: A,
B` heads bound to their interface sets. Declared authority gives capability
methods precise return types, makes `E_NO_CAP` name the missing interface, and
replaces the M4 GET-safety name heuristic with a structural read-closure rule.
M18b adds **capability worlds**: named profiles selected with `--world`
(default `demo`, the gym's profile), with declaration-time `E_WORLD` when a
signature needs authority the world does not provide, and runtime dispatch over
the declared tables.
M19 adds **modules and visibility**: an explicit `module NAME exposing (...)`
header, `use NAME [as ALIAS]` imports, and qualified cross-module access with
two-state visibility (exposed vs file-private). A file without a header is an
implicit legacy module exposing everything.
M20 adds **parametric verbs and functions**: inline `<T: Bound>` type
parameters, checked once with T abstract; call-site bound satisfaction through
declared impls; generic contracts proven for all T satisfying the bound; and C
monomorphization (one C function per used type combination). `Ordered` is the
first Base value-type interface, and `<`/`<=` are defined over String (byte
order). M22 is the **soundness arc** (overflow guards, taint through access,
audited foreigns, `Result` for fs/db misses, the z3-free default check), and
M23 is the **tooling arc** (contract and `when` citations resolve against one
vocabulary, so a typo is `E_UNMATCHED_WORD`; `belay migrate` handles modern
file shapes and preserves comments).

The normative one-page production set:

```ebnf
File      := ModuleHeader? UseDecl* Decl*                                  # M19
ModuleHeader := "module" NAME "exposing" "(" (NAME ("," NAME)*)? ")"       # M19
UseDecl   := "use" NAME ("as" NAME)?                                        # M19
Decl      := FnDecl | RouteDecl | ForeignDecl | VerbDecl | LawDecl | ScopeDecl
           | TypeDecl | EnumDecl | InterfaceDecl | ImplDecl | CapabilityDecl | WorldDecl
WorldDecl := "world" NAME "{" ("fs_root" ":" STRING | "capability" NAME ":" NAME ("," NAME)*)* "}"   # M18b; fs_root M28b
FnDecl    := "fn" NAME TypeParams? "(" Params? ")" "->" Type CONTRACTS? Block
RouteDecl := "route" HTTPVERB PATH Params? ("->" Type)? CONTRACTS? Block
ForeignDecl := "foreign" NAME BOUNDS? Params "->" Type AcceptedRisk*
VerbDecl  := "verb" NAME TypeParams? "(" Params? ")" ":" ENSURES+
LawDecl   := "law" NAME ":" ("for" Quantified)* Claim+
TypeParams := "<" TypeParam ("," TypeParam)* ">"              # fn/verb only (M20)
TypeParam := ident (":" NAME ("," NAME)*)?                    # bounds are interfaces
ScopeDecl := "scope" NAME "(" Param ")"
InterfaceDecl := "interface" NAME ["read"] ["extends" NAME ("," NAME)*] "{" InterfaceMethod* "}"
InterfaceMethod := "fn" NAME "(" Params? ")" "->" Type CONTRACTS?   # no body
ImplDecl  := "impl" NAME "for" NAME "{" ImplMethod* "}"
ImplMethod := "fn" NAME "(" Params? ")" "->" Type CONTRACTS? Block
CapabilityDecl := "capability" NAME ":" NAME ("," NAME)*
CONTRACTS := REQUIRES* ENSURES*            # sections in this order, lines canonically sorted
REQUIRES  := "requires" (VerbInstance | CompoundClaim)
ENSURES   := "ensures" (VerbInstance | CompoundClaim)
CompoundClaim := "!" Claim                 # M20; the claim grammar is entered by `!`
VerbInstance := NAME ( "(" ARGS ")" )?
ARGS := positional for arity ≤ 2; named (`name: value`) for arity ≥ 3 (canonical)
        # a label must match a declared parameter name, else E_NAMED_ARG (M24)
NAME := ident | pack.ident                 # core verbs + project composites unqualified; packs qualified
CLAIM := comparison over terms and verb results (ops: == != < <= in and or implies)
Term := arithmetic over values: + - * / % unary -, len(term), and ++ (M12/M13)
Type := TypeAtom ("|" TypeAtom)*
TypeAtom := ident | ident "<" Type ("," Type)* ">"
```

## Supplemental productions

The block above is the design's compact spec. These are the productions the
parser actually implements, made explicit.

```ebnf
Params       := "(" [ Param ("," Param)* [","] ] ")"
Param        := ident ":" Type

Arguments    := "(" [ Arg ("," Arg)* [","] ] ")"
Arg          := [ ident ":" ] ArgValue
ArgValue     := sym | atom | STRING | INT
sym          := ident ("." ident)*
atom         := "." ident ("." ident)*

Quantified   := ident ":" Type

Claim        := Implies
Implies      := OrExpr ("implies" OrExpr)*
OrExpr       := AndExpr ("or" AndExpr)*
AndExpr      := Comparison ("and" Comparison)*
Comparison   := Term [ ("==" | "!=" | "<" | "<=" | "in") Term ]
Term         := Additive
Additive     := Multiplicative (("+" | "-" | "++") Multiplicative)*
Multiplicative := Unary (("*" | "/" | "%") Unary)*
Unary        := "-" Unary | Postfix
Postfix      := Atom ("(" [ Claim ("," Claim)* [","] ] ")")*
Atom         := STRING | INT | NAME | "(" Claim ")"
Type         := TypeAtom ("|" TypeAtom)*
TypeAtom     := NAME [ TypeArgs ]
TypeArgs     := "<" Type ("," Type)* [","] ">"
              | "[" Type ("," Type)* [","] "]"      # accepted, normalized to <...>
              | "(" Type ("," Type)* [","] ")"      # call-style, e.g. School("apsis")

BOUNDS       := "bounds" Bound ("," Bound)*
Bound        := NAME "(" Arguments ")"
AcceptedRisk := "accepted_risk" ":" ident ("," ident)*
Block        := "{" Body? "}"
```

`Term` is **precedence-climbing**, not right-recursive: `a - b - c` parses
left-associatively as `(a - b) - c`, `*`/`/`/`%` bind tighter than
`+`/`-`/`++`, and prefix `-` binds between the two. This mirrors
`parseTermPrec` (which reads the pinned table in `syntax/ops.go`); an earlier
flat production that grouped to the right was wrong. `in` is a **claim-tier**
comparison only: `parseComparison` accepts it in a law claim, and it is
deliberately absent from `syntax.BinaryOperators` because it is not a body
operator.

**Type-name resolution (M24).** A signature type is resolved against the
declared struct/enum table, the Base types (`Result`, `LookupError`, `Row`,
`FsNode`, `AuditEntry`, `Unit`), the primitives and collection heads
(`Int`, `String`, `Bool`, `Atom`, `List`, `Map`, `Tainted`, `Validated`), the
signature's type parameters, and the project's interfaces and capability
heads. The rule is two-tier: an **unapplied** unknown head is
`E_UNKNOWN_TYPE` with did-you-mean candidates; an **applied** unknown head is
a legal **opaque type scheme** (`Principal<Student>`, `Report<Private>`) whose
arguments are part of the opaque type and are not resolved separately; a
**known** head resolves its arguments, so `List<Ghost>` is still an error. An
unapplied `Capability`-suffixed head is `E_UNKNOWN_TYPE` with did-you-mean
candidates (M26); the historical `*` prefix was never part of the grammar, so
this is neither a typo nor an open legacy seam.

Two file-level extensions sit outside `Decl` because they are pragmas, not
declarations:

```ebnf
RegistryHeader := "registry" NAME VERSION       # optional, once, first
RouteAlias     := "route" HTTPVERB PATH ["as" ident] ...
```

`HTTPVERB` is one of `GET POST PUT DELETE`.

## Lexical rules

- **Comments.** `#` starts a line comment and runs to end of line. Comments
  are skipped everywhere except inside an opaque body, where they are retained
  verbatim.
- **Whitespace.** Space, tab, CR, and LF are insignificant between tokens
  outside bodies. Inside a body, a newline is a statement boundary (see "M7
  body grammar"); `see ambiguity 11` for claims.
- **Identifiers.** ASCII `[A-Za-z_][A-Za-z0-9_]*`. A dotted continuation is
  allowed after a dot, and a dotted segment may begin with a digit, so a
  version such as `v0.4.1` is one token. A `/` continuation keeps registry
  names such as `acme/auth` together.
- **Paths.** A token beginning with `/` is a route path and may contain `:`
  path parameters (`/student/:id/report`). A token beginning with `.` is an
  atom (`.report_read`). Dotted names (`pack.privacy.no_egress`) are paths
  too. All three share the internal `PATH` token kind; the parser classifies
  by prefix.
- **Strings.** Double-quoted, with `\n`, `\t`, `\r`, `\"`, and `\\` escapes.
  A string is a UTF-8 byte sequence; `len` is byte length (see "M10 strings
  and builtin methods").
- **Operators.** `+ - * / %` and `++` lex only inside a body (and in law-claim
  term positions). `++` is a single concatenation token; `+ +` stays two
  additive tokens, and `+++` is `++` followed by `+`. At the top level `++` is
  a lexical error.
- **Integers.** Decimal digits. A digit run immediately followed (no
  whitespace) by `s`, `m`, `h`, `d`, or `w` is a duration literal and lexes to
  the canonical millisecond `Int` (see "T-4 follow-on").
- **Bodies.** A body is a statement list plus an optional final expression
  (see "M7 body grammar"). An empty body is legal. The lexer captures each
  `{ ... }` as one brace-balanced, comment-and-string-aware token internally,
  then re-lexes that text in body mode, and keeps the canonical text as the
  lossless re-render source. A body still outside the M7 grammar (for example
  `match`) stays opaque for formatting and is reported by `belay check` as
  `E_PARSE` at its absolute position.
- **`trusted`.** Not a reserved word. Immediately after `foreign` it is
  read contextually as the trusted-tier modifier; elsewhere it is an ordinary
  identifier.

Reserved words (the lexer's entire table, `syntax/tok.go`): `fn route foreign
verb law scope requires ensures bounds accepted_risk for all in and or implies
as let when dispatch on type enum taint where GET POST PUT DELETE registry
interface impl extends capability world module exposing use`. `if` and `else`
remain lexically reserved only so the parser can reject them with the M9a
migration diagnostic; they are not part of the grammar. `read` (interface
modifier) and `trusted` (foreign modifier) are contextual identifiers, not
reserved words.

The last two groups are later breaking reservations: `interface`, `impl`,
`extends`, and `capability` arrived with M18a; `world` with M18b; and `module`,
`exposing`, and `use` with M19. A pre-M18 program that used one of these as an
identifier (for example `let world = 1`) now stops at `E_PARSE`; the repair is
to rename the binding (`let realm = 1`). The reservation is deliberate: each
word heads a declaration form, so leaving it usable as a name would make the
header ambiguous.

## M9a body grammar

```ebnf
Body       := Stmt* (Expr | WhenExpr | DispatchExpr)?
Stmt       := LetStmt | CallStmt | WhenStmt | DispatchStmt
LetStmt    := "let" ident (":" Type)? "=" Expr
CallStmt   := Postfix                      # bare call used for its effect
WhenStmt   := WhenExpr                     # branch values discarded
Expr       := Binary
Binary     := Unary (binop Unary)*         # precedence climbing, see the table
Unary      := "-" Unary | Postfix
Postfix    := Atom ( "(" Args? ")" | "." ident )*
Atom       := sym | string | int | bool | atom | "(" Expr ")" | WhenExpr |
              DispatchExpr | "..." |
              ListLit | MapLit | Comprehension          # M15 collection family
bool       := "true" | "false"                        # M31 reserved atoms
WhenExpr   := "when" Citation "{" Body "}"
              ("else" (WhenExpr | "{" Body "}"))?
DispatchExpr := DispatchStmt                          # M31 value form
ListLit    := "[" [ Expr ("," Expr)* [","] ] "]"
MapLit     := "[" ":" "]"                            # empty map
            | "[" Expr ":" Expr ("," Expr ":" Expr)* [","] "]"
Comprehension := "[" Expr "for" ident "in" Expr ("where" Expr)? "]"
Citation   := NAME ("(" CondArgs ")")?     # Bool verb or Bool symbol
CondArgs   := CondArg ("," CondArg)* [","]
CondArg    := sym | atom | STRING | INT    # no nested expressions
Args       := Expr ("," Expr)* [","]
sym        := ident ("." ident)*            # lexer merges dotted names
atom       := "." ident ("." ident)*        # atom literal, e.g. .report_read
```

### M9a rules

1. **Citation-only conditions.** A `when` condition is a citation, never an
   operator expression: a Bool verb instance (`is_positive(n)`) or a
   Bool-typed symbol (a parameter or an earlier `let`, e.g.
   `let ok = n < 0` then `when ok`). Comparison or arithmetic in a condition
   is `E_PARSE` with the migration hint ("move the computation to a `let` or a
   condition verb"). `if`/`else` are retired and produce the same hint; run
   `belay migrate` (M9b) to rewrite them.
2. **`else when` chains.** `when c1 { ... } else when c2 { ... } else { ... }`
   nests in the else position. Canonical form keeps the chain on the
   closing-brace line.
3. **Statement vs expression.** In value position (a `let` initializer, a call
   argument, the final expression) a `when` requires an `else` and every
   branch must end in a value. In statement position `else` is optional; a
   false condition with no `else` is a runtime error (`E_RUNTIME`: "when fell
   through — add an else branch"), never a silent skip.

   **M31 unit bodies.** A body whose final statement is an effect ends
   implicitly in Unit: a trailing bare call, or a trailing `when` **with no
   `else`** (the audit_label pattern), which is therefore a statement, not a
   value. A body ending in a `let` still requires a return expression. The
   checker requires the declared return type to accept Unit; a non-Unit
   declared return is `E_TYPE` ("got `Unit`, want `T`"), so the relaxation
   never reintroduces a check-green/run-red body.
4. **Branch assumptions (provability boost).** The condition is assumed in the
   then branch's VCs and its negation in the else branch's VCs. Branches only
   add assumptions, so provability is monotone.
5. **Base condition verbs.** `is_positive`, `is_zero`, `is_negative`,
   `is_empty`, `nonempty`, `in_range(value, lo, hi)`, `expired(now, t)`,
   `is_less_than`, `is_at_most`, `is_equal`, `is_not_equal`,
   `is_greater_than`, `is_at_least`, `divisible_by(x, n)`. Int-shaped verbs
   have fragment-decidable SMT encodings (`is_negative(n)` is `(< n 0)`);
   `in_range` is **half-open `[lo, hi)`**; `expired(now, t)` means `now > t`;
   `divisible_by(x, n)` means `x % n == 0` (sign-independent: Go's remainder
   is zero on both sides of zero) and is encoded by the bitblast tier as
   `bvsrem(x, n) == 0` under an `n != 0` assumption. String predicates stay
   opaque to the proof fragment. Base verbs execute as citations **and**, from
   M25, as value-position Bool expressions (`let ok = is_positive(n)`); the two
   forms share one semantics in the interpreter and C backend (see "M25").
6. **Holes.** `...` is a typed hole; a hole is not a citation. Bind it first
   (`let c = ...`) and cite `c` as a Bool symbol.

### M7 body rules (historical; branch forms retired by M9a)

These are the rules that landed with M7.1/M7.2. Rules 1–2 and 5–8 remain the
operator and statement grammar; rules 3–4 describe the original `if`/`else`
branches, which **M9a retired** in favour of `when`/`dispatch` (see "M9a body
grammar" above — read a branch statement there). Later milestones also
superseded some "later milestone" notes here: cross-file checking (M4), taint
(M8), and user-defined types (M14a) have landed.

1. **Newlines are significant (Python-shaped).** Inside a body the lexer
   emits a statement boundary at a newline. A newline **does not** end a
   statement when:
   - the line ends with a binary operator (`+ - * / % ++ == != < <= and or
     implies`) or an open paren `(`; or
   - the next significant line begins with a binary operator or a closing
     paren `)`.

   The second form is *leading continuation*: `let x = a` followed by a line
   starting with `+ b` is one expression. Blank lines collapse into one
   boundary. Canonical form keeps continuations with the operator at the end
   of the preceding line.
2. **The last expression is the implicit return.** A body must end with an
   expression (or be empty). A body with statements and no final expression is
   a parse error; silently dropping the bindings' work would hide intent. A
   trailing bare call is that value (session-41 decision 4); use
   `let _ = f(x)` to discard a call's result deliberately.
3. **Statement forms.** A non-final expression statement must be a bare call
   (an effect) or a branch statement. In M7.1 that branch was `if`; since M9a
   it is `when` (or `dispatch`). Any other non-final expression is `E_PARSE`:
   only the final expression returns. `let` bindings, bare calls, and branch
   statements are the three statement forms.
4. **`if`/`else` (RETIRED in M9a).** The rules below record the M7.1 form as
   history; `if`/`else` now parse as `E_PARSE` with the migration hint and
   `belay migrate` rewrites them. `if COND { ... } else { ... }`; `else if`
   chains nest in the else position. A condition is an ordinary body
   expression, so it includes arithmetic and comparisons
   (`if x + 1 < n { ... }`).
   - **Statement position** (followed by another statement): an `if` may omit
     `else`, and each branch is a statement list. A branch's trailing
     expression is the branch's value and is discarded.
   - **Expression position** (a `let` value, an argument, an operand, or the
     body's final expression): every branch must end with a value, and an
     `if` without `else` is `E_PARSE` — an expression must cover every branch.
5. **Holes.** `...` is a typed hole. It is not a value: the checker reports
   `E_HOLE` with the expected type and in-scope candidates, then treats the
   hole's type as `Unknown` so one hole does not cascade into type errors.
   Holes compose with operators and conditions (`... + 1`) and keep their
   source positions.
6. **Capability method calls are effects.** A call whose receiver is a
   parameter whose type head contains `Capability` is an effect invocation. It
   is allowed (the capability is in scope) and recorded in the per-function
   summary. Its result is opaque (`Unknown`), as is any field selected from an
   opaque result.
7. **Callee heads.** The lexer merges dotted names, so `db.row(id)` is one
   symbol head `db` with method tail `row`. If the head resolves in the
   environment, it is a receiver/method. If the head does not resolve and is
   capitalized (`Report.render(...)`), it is treated as a type/static call and
   its result is opaque. If the head does not resolve and is lowercase, it is a
   typo: `E_UNMATCHED_WORD` with did-you-mean candidates. Bare calls (`f(x)`)
   are recorded for cross-file resolution and are not rejected.
8. **Locality.** Only parameters and earlier `let` bindings are in scope.
   Cross-file functions, stdlib signatures, taint, and requirement checking are
   later milestones; the checker records an effect/call summary as the seam
   they consume.

### Historical note

The M2 body grammar (operator-free; statements newline-insensitive; `if` and
nested blocks opaque) is **superseded**. Those rules are kept only as history:
the operator-free fragment is now a strict subset of the M7 grammar, and every
M2-legal body parses identically except that newlines now separate statements.
`match` remains outside the grammar and stays opaque for formatting.

### EG-2 multi-line positions

A newline is whitespace inside the balanced brackets of exactly three
positions:

1. **enum variant payload lists** — `Pair(\n a: Int,\n b: Int\n)`;
2. **record-constructor argument lists** — `MasteryRow(\n student: 1,\n ...\n)`;
3. **`when`-arm event declarations** — `when Msg.Pair(\n a,\n b\n) -> handle(...)`.

Nothing else widens: statements, citations, list/map literals, and every other
bracket context keep the pinned single-line/continuation rules. The reason is
that the single-line discipline here was a parser accident, not a readability
decision; 200-character constructor calls and split arms were shaped by the
parser rather than the reader.

**Narrowing finding.** Two positions already tolerated multi-line input before
this rule: `when`-arm event declarations because the arms block is re-lexed in
declaration mode (where newlines are whitespace), and record constructors
because the body lexer's open-paren continuation swallowed the first break. The
real gap was the enum payload list, re-lexed in body mode; the fix is the soft
newline in that list. The constructor path is gated on a constructor callee (an
uppercase head or dotted enum case) so ordinary lowercase function calls do not
gain multi-line arguments by accident.

**Premature breaks name the rule.** A line break where it is not allowed is
`E_PARSE` "a line break is not allowed here", with hints naming the single-line
rule and the three permitted multi-line positions, instead of a bare
`expected an expression`.

**Formatter policy.** Multi-line input is accepted at parse and normalized by
`belay fmt` to the canonical one-line form (fmt normalizes elsewhere the same
way); formatting that output is a fixed point. The spine fixture stays one-line
and needs no migration.

## M9b dispatch and migration

```ebnf
Stmt       := ... | DispatchStmt
DispatchStmt := "dispatch" ident "on" NAME "{" DispatchCase+ "}"
DispatchCase := "when" CasePattern "{" Body "}"
CasePattern  := Citation | NAME "(" ident ")"   # payload binder (M14a/M16)
```

A `CasePattern` is normally a citation (`when is_active(u)`). For an enum or
`Result` subject it is a case name with a **fresh payload binder**
(`when ok(v) { ... }`, `when authed(p) { p }`): the binder's type is
substituted from the subject's declared payload, and it is in scope only in
that case body (M14a rule 9, M16 rule 5).

Rules:

1. **Partition law shape.** The partition name resolves to a `law` with exactly
   one quantifier and exactly one claim that is a flat `or` chain of
   single-argument Bool verb applications over that quantifier:

   ```belay
   law account:
     for u: Account
     is_active(u) or is_locked(u) or is_closed(u)
   ```

   The law does double duty: its claim is the totality obligation (checked by
   the proof gate) and its verb set is the dispatch's case set.
2. **Set equality is exhaustiveness.** Each case cites a partition verb with
   the dispatched symbol as its only argument. The case set must equal the
   law's verb set: a missing verb, a verb not in the partition, or a duplicate
   is `E_DISPATCH`, and the diagnostic names the offending verb(s). A partition
   name that does not resolve to such a law is `E_DISPATCH` with "declare the
   partition law first". Partition laws are project-wide, so a dispatch may
   cite a law declared in another file. A z3 cover check (case conditions
   implying the law claim) is a future refinement.
3. **Statement form and value form (M31).** In statement position `dispatch`
   discards its branch values. Since M31 it is also a body atom in value
   position (`let x = dispatch ...`, a call argument, a top-level trailing
   dispatch): the taken branch's value is the dispatch's value, and every
   branch must agree on its type (`E_TYPE` naming both disagreeing branches; an
   effect-only branch is Unit). Exhaustiveness is the same check in both
   positions — value position never skips it. A dispatch that ends a **nested**
   branch stays a statement (back-compat), and at top level a trailing dispatch
   is the body's value. Cases are tried in order and the first true case runs.
   No true case is a runtime error (`E_RUNTIME`, "dispatch fell through —
   partition violated?"): it means the law was violated at runtime or the
   checker was bypassed.
4. **Branch assumptions.** Each case's condition is an assumption in that
   case's VCs, exactly as for `when`.
5. **`match` is subsumed.** Type predicates are Bool verbs with partition
   exhaustiveness, so there is no separate `match`-over-sums production.

### `belay migrate`

The parser rejects `if`/`else` with a migration hint; `belay migrate` rewrites
the source text (it cannot use the main parser, which rejects the old form).

- A Bool-symbol condition becomes `when ok`.
- A comparison over Int operands `a < b` becomes the executable Base citation
  `when is_less_than(a, b)` (or `is_at_most`/`is_equal`/`is_not_equal`), with a
  named `verb` declaration emitted as the documented record:
  `verb is_a_under_b(a: Int, b: Int): ensures is_less_than(a, b)`.
  Naming rule: `is_<lhs>_<relation>_<rhs>` where relation is `under` (`<`),
  `at_most` (`<=`), `equal` (`==`), or `not_equal` (`!=`). `>` is not a body
  operator; it exists only in field claims, so the migrator has no `over`
  relation. A comparison whose operands are not Int (two Strings, for example)
  has no executable Base comparison verb, so it becomes the generic REVIEW stub
  below with honest (non-Int) parameter types.
- Arithmetic and other conditions get a generic `is_condition_<params>`
  proposal. Its ensures line is a non-self-citing REVIEW stub,
  `ensures is_equal(0, 0)`, preceded by
  `# REVIEW: migrate proposed this verb — verify the claim`. The stub never
  cites the proposed verb: the contract DAG forbids self-citation, so the
  generated file stays checkable and a human replaces the claim.
- A dotted operand is split for the parameter list: `r.balance < n` proposes
  `is_r_balance_under_n(r_balance: Int, n: Int)` while the call site keeps the
  path, `when is_r_balance_under_n(r.balance, n)`. A slug collision with a
  different guard gets a deterministic suffix (`_2`), so no guard is dropped.
- The proposed `verb` block is inserted after any leading comments and after
  the M19 `module`/`use` header block (and after a `registry` line), never
  before them.
- `else if` chains become `else when` chains; a plain `else` is preserved.
- Default mode prints a unified diff; `-w` rewrites in place. Migrating
  migrated code is a no-op (idempotent), and a file with nothing to rewrite is
  returned byte-for-byte, preserving its comments.

## M10 strings and builtin methods

```ebnf
Expr       := Binary
Binary     := Unary (binop Unary)*         # `++` shares the additive tier
Postfix    := Atom ( "(" Args? ")" | "." ident )*
```

Rules:

1. **`++` is String concatenation.** It is a distinct operator from `+`,
   slots at the additive tier (same binding power as `+ -`, left-associative),
   and is String-only: `String ++ String -> String`. `+` stays Int-only, so
   `s + t` is `E_TYPE` with the hint to use `++`. The lexer emits one
   `TokConcat` token for `++`; `+ +` remains two additive tokens, and `++` is
   only legal inside a body (top level is a lexical error). A trailing `++`
   continues a line, exactly like `+`.
2. **Type-directed methods on built-in values.** A method call
   `recv.method(args)` whose receiver's inferred type is a built-in resolves
   through a fixed table:

   | Receiver | Method       | Signature                              |
   |----------|--------------|----------------------------------------|
   | `String` | `len`        | `len() -> Int`                         |
   | `String` | `prefix`     | `prefix(n: Int) -> String`             |
   | `String` | `suffix`     | `suffix(n: Int) -> String`             |
   | `String` | `contains`   | `contains(sub: String) -> Bool`        |
   | `String` | `quote`      | `quote() -> String`                    |
   | `Int`    | `to_str`     | `to_str() -> String`                   |

   This is the M10 baseline. M15 extends it with the parametric `List`/`Map`
   receivers (below) and M17b adds `String.split/trim/replace/starts_with/
   ends_with/upper/lower` plus `List<String>.join` (see "M17b method surface").
   `builtins/builtins.go` is the source of truth for each method's *shape*
   (receiver, arity, parameter and return types); the three tables in this
   document mirror it. Element constraints the parametric table cannot express
   (`List<String>.join`, `List<Int>.sum`) are enforced in `check/check.go`, so
   the table carries shape and the checker carries the constraints.

   The receiver must be exactly the builtin type: a `Tainted<String>` is not a
   `String`, so method resolution does not launder taint. The one exception is
   the htmx escape verb `html` (see "M17b method surface"): `t.html()` on a
   `Tainted<String>` returns a clean `String` — the escape IS the
   decontamination, so the taint is consumed, never silently dropped. An
   `Unknown` receiver (a capability result) keeps the M2 rule and the call stays
   opaque. A method that is not in the table, a wrong arity, or a wrong argument
   type is `E_TYPE` naming the signature. Non-builtin receivers resolve as
   before (capability method, foreign, namespace, or function call).
3. **Byte semantics.** A Belay string is a UTF-8 byte sequence. `len` is the
   number of BYTES (not code points); `prefix`/`suffix` count bytes and clamp:
   `n <= 0` yields `""`, `n >= len` yields the whole string. `contains` is a
   byte-substring search. Bytes are never re-encoded, so every operation has
   the same result in the interpreter and the C runtime (differential-tested).
4. **Quoting.** `s.quote()` returns the string's literal rendering: printable
   ASCII passes through, `"` `\` and the common controls use short escapes,
   and every other byte is `\xNN`. `"é"` quotes as `"\xc3\xa9"`. The same
   rule renders a String value canonically (`Render` in Go, `bel_quote` in C).
5. **Proofs.** String VALUES are opaque: there is no SMT string theory, and a
   claim that inspects contents stays UNKNOWN (honest). Lengths are the
   provable projection: `len` is an uninterpreted `U -> Int` function and the
   **len-concat rewrite** emits `len(a ++ b)` as `len(a) + len(b)`, with a
   literal's length known exactly. Length arithmetic over concatenations is
   therefore decided by linear arithmetic:
   `ensures smt.eq(out_len, 6)` over a concatenation of literals is PROVEN.
   Let-inlining substitutes the rewritten length term at claim use sites, so
   the claims language itself is unchanged in M10 (monotone, per P3); M12
   later widens claim term positions to state the same sums inside a law.
6. **Emitter rationale.** `++`, `to_str`, and `quote` are the surface an
   SMT-LIB2 emitter written in Belay needs: terse string building without
   verb chains, integer rendering, and correct escaping.

## M12 law claim terms

A law claim's TERM positions — the operands of a comparison — carry the body
term grammar. The claim structure above them (`and`, `or`, `implies`,
comparisons, `in`) is unchanged: only the term positions widen, so a law still
reads as a claim, not as an arbitrary expression.

```ebnf
# Terms use the same precedence-climbing grammar as bodies (see the top-of-file
# productions): additive/`++` tier, then multiplicative, then unary, then
# postfix/atom. The old flat right-recursive `Term` production was wrong; do
# not reintroduce it.
Unary     := "-" Unary | Postfix
Postfix   := Atom ("(" [ Claim ("," Claim)* [","] ] ")")*
Atom      := STRING | INT | NAME | "(" Claim ")"
```

Rules:

1. **One term grammar, shared table.** The law term tier reuses the pinned
   operator table (`syntax.BinaryOperators`) and climbing rule as body
   expressions; it is the additive level and below, so comparisons, `and`,
   `or`, and `implies` stay at the claim tier. Precedence and canonical
   parentheses therefore agree at every site.
2. **Int terms.** `+ - *`, unary `-`, and `len(term)` are Int-valued.
   `len(term)` is the free-call spelling of the builtin `.len()`; its argument's
   term carries the provable byte length and the String value stays opaque.
3. **`++` in length positions.** `++` is allowed in law terms. The translator's
   structural len-concat rewrite makes `len(a ++ b)` equal `len(a) + len(b)`
   by construction, so a length sum needs no axiom and no search. A non-len use
   of `++` yields an opaque String value; a String comparison is therefore
   outside the fragment and honestly UNKNOWN. There is no special case.
4. **Nonlinear and division arithmetic.** The Int path refuses `var * var` and
   every `/`/`%` term with a recorded skip and the claim is UNKNOWN; `const *
   value` stays linear and decidable. The M13 bitblast-retry tier re-encodes
   the claim over `(_ BitVec 64)`: `*` is a finite circuit, and `/`/`%` use
   `bvsdiv`/`bvsrem`, which are exactly Go's truncation. It is on by default
   for `belay proof` and never runs in `belay check` (`--bitblast=false`
   disables it). Wrapping is a ring, so ring identities prove; **order does not
   survive wraparound**.
5. **String content stays out.** String equality and ordering in law claims
   remain unencodable (UNKNOWN), exactly as before M12: strings have no
   provable value, only lengths.
6. **Binding and the vacuous rule.** Quantifiers still bind by parameter-type
   matching. When no function parameter matches the law's quantifiers, the law
   is a **translation-level law**: if every claim translates fully (nothing
   unencodable, no opaque term) it is decided directly and can be PROVEN;
   otherwise it is VACUOUS. This is how the flagship

   ```belay
   law len_concat:
     for a: String
     for b: String
     len(a ++ b) == len(a) + len(b)
   ```

   is PROVEN with no function binding: both sides rewrite to the same length
   sum, a reflexive identity for the solver.

**The call-result rule: proofs compose through the call chain.** At a call
site, the callee's **proven** `ensures` is assumable about the returned value
— in-project callees only; an UNKNOWN or VIOLATED guarantee is never assumed.
One VC is discharged per proof frame (the top call does not inline its
callee's body), but frames compose: a bounded fixpoint over the declaration
graph propagates each function's proven guarantees to its callers, so a
guarantee earned at the leaf reaches every call above it in the chain —
forward references included, in any declaration order. The honest gaps are
exactly two: a **cycle** in the call graph leaves every member permanently
UNKNOWN (each member's guarantee would have to assume itself), and a
**contract-less intermediary** leaves its callers UNKNOWN under the interface
rule (no proven contract, no assumable guarantee).

## M15 collections and comprehensions

```ebnf
ListLit       := "[" [ Expr ("," Expr)* [","] ] "]"
MapLit        := "[" ":" "]"                        # empty map
               | "[" Expr ":" Expr ("," Expr ":" Expr)* [","] "]"
Comprehension := "[" Expr "for" ident "in" Expr ("where" Expr)? "]"
```

Rules:

1. **The bracket family; braces stay blocks-only.** A list is `[a, b]`; a map
   is `[k: v, ...]`; the empty map is `[:]` and the empty list is `[]`. Braces
   remain blocks and record updates; no collection ever uses them. Shape
   disambiguation is one rule: **a colon per pair means a map**. A first
   expression followed by `:` is a map; followed by `for` it is a
   comprehension; anything else is a list. Elements, keys, and values are full
   body expressions, so M7 operators (`+ - * / % ++`, comparisons,
   `and/or/implies`, calls, fields, `when`) compose inside literals.
2. **No self-inferred literal type.** A collection literal must be typed by its
   context — a `let` annotation, a parameter type, a return type, or a call
   argument. A bare literal is `E_TYPE` with the hint
   `collection literal requires a type — annotate the binding`:
   `let m: Map<String, Int> = ["apsis": 1]`. Element types are homogeneous: a
   mixed literal is an element-wise `E_TYPE`.
3. **Types.** `List<T>` and `Map<K, V>` are ordinary parametric type
   applications (the same `Name<Args>` grammar as capability types), parsed by
   the existing type parser. They are first-class: parameters, return types,
   fields, and bindings.
4. **Methods (parametric).** The builtin table gains collection receivers and
   substitutes the receiver's type arguments into `$E`/`$K`/`$V` templates:

   | Receiver | Method | Signature |
   |----------|--------|-----------|
   | `List<T>` | `len` | `len() -> Int` |
   | `List<T>` | `count` | `count() -> Int` |
   | `List<T>` | `push` | `push(value: T) -> List<T>` |
   | `List<T>` | `get` | `get(index: Int) -> Result<T, LookupError>` |
   | `List<T>` | `first` | `first() -> Result<T, LookupError>` |
   | `List<T>` | `sum` | `sum() -> Int` (requires `List<Int>`) |
   | `Map<K, V>` | `get` | `get(key: K) -> Result<V, LookupError>` |
   | `Map<K, V>` | `contains` | `contains(key: K) -> Bool` (R3a: O(n) CPU, O(1) fuel) |
   | `Map<K, V>` | `set` | `set(key: K, value: V) -> Map<K, V>` |
   | `Map<K, V>` | `len` | `len() -> Int` |
   | `Map<K, V>` | `keys` | `keys() -> List<K>` |
   | `Map<K, V>` | `values` | `values() -> List<V>` |

   M17b adds `List<String>.join(sep: String) -> String` (see "M17b method
   surface"); it needs the element constraint the parametric template cannot
   express, so the checker rejects `List<Int>.join` with `E_TYPE`.

   `push` and `set` are **immutable**: they return a new collection and leave
   the receiver unchanged, matching record update. Bounds and lookup follow the
   division precedent: a literal index against a list of statically known
   length that is out of range is rejected at check time (and `first()` on a
   known-empty list too). Every other lookup miss is a **value**, not a crash
   (M16): `get`/`first` return `Result<T, LookupError>` and the runtime yields
   `lookup_outcome := ok(T) | err(LookupError)` with `LookupError` cases
   `out_of_bounds`, `missing_key`, and `empty`. A checker-bypassed mistyped
   element remains an `E_RUNTIME` alarm (`sum requires Int elements`). No
   symbolic interval prover is wired into the body VC path for bounds.
5. **Deterministic iteration (sorted keys).** A map is **sorted by key**: the
   runtime stores parallel key/value arrays in canonical key order, `set`
   inserts at the sorted position (or updates a duplicate in place), and
   `keys()`/`values()`, iteration, and canonical rendering follow that order.
   The order is per key type (keys are homogeneous): `Int` numeric, `String`
   and `Atom` byte-lexicographic, `Bool` false<true, `Unit` trivial. Canonical
   rendering is content-shaped — the same content produces the same bytes
   regardless of construction history (a determinism upgrade over insertion
   order). There is no hash order to disagree between the interpreter and C.
   Duplicate literal keys are last-wins at their sorted position. Map equality
   is by key association; list equality is element-wise. This is **the Map
   semantic** (ratified 2026-12-05, in the free pre-release window): it keeps a
   later binary-search substrate non-breaking while the lookup algorithm stays
   a linear scan until a measured trigger fires. This semantic was decided
   pre-release — the versioning policy's free window used as designed;
   binary-search lookup remains trigger-gated on the sorted substrate.

   **If a program needs insertion history, record it as data.** The Map's
   iteration is content-shaped (sorted by key) — a collection that silently
   remembered its own insertion sequence would be hidden state. When history
   matters to semantics, keep it explicitly: a `List<K>` alongside the Map (the
   order events arrived), or the store pattern — R2's `created_at` records when
   each row was created, as data. An `insertion_order()` verb (a side
   sequence-map maintained on `set()`, read sorted by sequence) is a named
   future riding that precedent, gated on a consumer asking. The doctrine:
   history belongs in the log and in your state as values — not implied by
   container internals.
5a. **Sets (R3b).** `Set<T>` is a **view** over the map machinery — one
   sorted-key association-list backing, two honest names (the Go
   `container/set`-is-a-map pattern). The construction verbs are `set()` (empty;
   the element type comes from the annotation) and `set_from_list(xs: List<T>)`,
   which dedupes into **sorted key order** (the Map semantic): a duplicate is
   dropped and the unique elements follow the key's canonical order. The verbs are `contains(e: T) -> Bool`,
   `insert(e: T) -> Set<T>` (immutable — returns a new set; inserting a present
   element is a no-op), `len() -> Int`, and `to_list() -> List<T>` (sorted key
   order). Elements are the Map key domain (scalars: `Int`, `String`, `Bool`,
   `Atom`, `Unit`); composite/record elements ride the typed-keys design (R3d).
   `union` is the binary set-combine verb (the family arc); `intersect` remains a
   **named future** (views before set-algebra). A set
   is not wire/event-bindable, and the compiled tier carries a thin `BEL_SET`
   tag whose ops delegate to the map helpers.
5b. **Record keys (RK-1).** A Map key may be a **flat record of scalar fields**
   (`Int`, `String`, `Bool`, `Atom`, `Unit`, `Decimal`) — one level; a record
   containing a record/list/map field is refused (`E_TYPE` naming the field and
   the one-level boundary). Record keys are compared **structurally** (same
   declared type and equal fields; a different record type is unequal even with
   matching values), and under the sorted Map semantic they order by
   **structural-lexicographic** compare over their declared fields, each field's
   own canonical order. `set(key, cell)` upserts at the sorted position. Record
   key claims prove on the constructed-field route (constant key fields). This
   is the composite-key idiom (the attendance-cells shape). Option 3 — a
   binary-search lookup on the now-ordered substrate — remains a named future,
   trigger-gated on a measured consumer.
5c. **The collection family (the family arc).** Collection verbs land in
   **family-complete sets** — membership, combine, canonical order — so no
   collection type is the one an agent stumbles on. This is the first
   symmetry-motivated verb set (prior verbs were consumer-named); the
   family-completeness criterion joins the gate.

   | Collection | Membership | Combine | Canonical order |
   |---|---|---|---|
   | `List<T>` | `len`, `get`, `first` | `concat(other)` | `sort()` (stable) |
   | `Map<K,V>` | `contains`, `get` | `merge(other)` | sorted key order |
   | `Set<T>` | `contains` | `union(other)` | sorted key order |

   `List.concat(other) -> List<T>` is immutable, left-then-right, O(1) fuel.
   `List.sort() -> List<T>` is a **STABLE** sort (equal elements keep positional
   order) over the Ordered domain — `Int`, `String`, `Bool`, `Decimal`
   (the NT-1/EG-3 per-type comparisons compose). Record-element sorting
   (`sort_by`) is a named future. `Map.merge(other)` is **right-wins**: for a
   key in both maps, the argument's value wins, applied at the sorted position —
   the family duplicate rule, no new semantic fork. `Set.union(other)` inserts
   the right set's elements into a copy of the left; dedupe is natural and the
   result is sorted.

   **Why merge is right-wins (the researched rationale).** (1) *Ecosystem norm:*
   Python PEP 584's literal standard ("the last-seen value, that from the
   right-hand operand, wins"), JS spread / `Object.assign`, `dict.update`,
   Elixir `Map.merge` — every major dynamic language converged on right-wins.
   (2) *House consistency:* the existing duplicate rule (map literals
   last-wins; sorted insertion compacts last-wins) is already right-wins; merge
   inherits it. (3) *Coverage without surface:* left-wins is free by operand swap
   (`b.merge(a)`); a combinator (`merge_with(fn)`, Java `toMap`'s merge-function)
   is a named future gated on a consumer; fail-on-collision would only ever be a
   strict `-> Result` shape on demand. (4) *The agent-first ground:* going
   against the ecosystem standard would make it confusing for agents, who carry
   the convention's expectations; the standard IS the default, and the spec
   preference "ecosystem-convention defaults" records it as a standing rule.
   Direction (verbatim-adjacent): *right-wins: for a key in both maps, the
   argument's value wins* — defaults-then-overrides layering, and the
   `a.update(b)` intuition.

   Named futures: `sort_by` on record elements; `Set.intersect` and richer set
   algebra beyond binary union; `Map.merge_with(combinator)`.
6. **Comprehensions.** `[expr for x in xs where cond]` iterates `xs` (which
   must be `List<T>`), binds `x: T`, optionally filters with `cond`, and
   produces `List<U>` where `U` is `expr`'s type. The `where` filter is a Bool
   **expression** (M7 operators allowed; the comparison surface is `<`/`<=`
   because `>`/`>=` are absent). This is **data filtering, not control flow**:
   unlike a `when` branch, whose condition is a citation, a comprehension
   produces a value and never branches program control. A comprehension is the
   one collection expression with a self-inferred type, because the source
   supplies the element type; an expected `List<T>` additionally checks the
   body against `T`. Each element charges one fuel tick in both runtimes.
   **Map sources (R3c):** `[expr for k, v in m]` iterates a `Map<K, V>` in its
   sorted key order, binding `k: K` and `v: V`; both binders are required
   (`for k, v`), and a `where` filter applies per entry. The result is
   `List<expr type>`. A one-binder comprehension over a map, or a two-binder
   comprehension over a list, is `E_TYPE`. The **Map-result form**
   (`[k: v2 for ...]`) is a named future — the parser's colon disambiguator
   treats it as a map literal and refuses the trailing `for`.
7. **Taint composes element-wise.** `List<Tainted<X>>` may not flow into
   `List<X>` (the element is tainted); a tainted element read is
   `Tainted<X>`; `Map<K, Tainted<V>>` behaves the same for values and keys. The
   property is static-only: runtime collections carry no tags.
8. **Proofs: len-append.** `.len()` on a list or map is an SMT Int when its
   length is known: a literal carries its entry count, and `xs.push(x)` carries
   `(+ (len xs) 1)` **by construction** — the len-append rewrite, the list
   mirror of len-concat. `testdata/proof_len_append.belay` is PROVEN with no
   axiom. The pushed element is represented as an opaque `U` constant
   (`pushelem`), so the push function keeps one `(U U) U` SMT signature and the
   element's sort never leaks into the length term. Non-length collection
   claims (contents, membership, ordering) stay opaque/UNKNOWN honestly; a
   comprehension's length is unknown because the filter decides it.
9. **Sets are deferred.** The roadmap names sets; M15 implements lists and maps
   only, and no set literal or method exists.

## M16 Result and the error philosophy

```ebnf
# Base enums (available to every program, no declaration):
#   enum Result<T, E> { ok(value: T)  err(reason: E) }
#   enum LookupError  { out_of_bounds  empty  missing_key  missing }

EnumCaseValue := NAME "." NAME                       # nullary case, e.g. AuthError.denied
EnumConstruct := NAME "." NAME "(" Expr ")"           # payload case, e.g. Result.ok(v)
```

Rules:

1. **Base enums.** `Result<T, E>` and `LookupError` ship in the Base position:
   they need no declaration, exactly as Base condition verbs are citations
   without a registry entry. Base type names are **reserved**: a user `type` or
   `enum` declaring `Result` or `LookupError` is `E_COLLISION` ("reserved Base
   type name"), never a silent shadow.
2. **Expected-type-directed generic enums (no inference).** An enum may declare
   type parameters (`enum Envelope<T> { ... }`). Construction of a parameterized
   enum reads its arguments from the **expected type**, matching M15's
   collection-literal rule: a `let` annotation, parameter, call argument, or
   return type supplies them, and `when` branches receive the expected type from
   the enclosing return. A bare `Result.ok(x)` with no expected `Result<...>` is
   `E_TYPE` with the hint `parameterized enum construction requires a type —
   annotate the binding`. There is no unification/inference over type variables;
   the printed type is exactly the expected canonical type.
3. **Typed error enums per signature.** A function or route returning
   `Result<T, E>` must name a **declared enum** (or a union of declared enums)
   on the error side; otherwise `E_RESULT` ("error type `X` is not a declared
   enum"). `Result` also requires exactly two type arguments. The error type is
   part of the reviewed signature, so an agent cannot invent an undocumented
   failure mode. The success side is unrestricted (`Report`, `Int`, a struct...).
4. **Construction and nullary cases.** A payload case is built with a call:
   `Result.ok(v)`, `Result.err(AuthError.denied)`, `SessionState.authed(p)`. A
   nullary case is a value written as the dotted case name:
   `AuthError.denied`, `LookupError.out_of_bounds`. Using a payload case without
   its argument, or a parameterized case without an expected type, is a
   construction diagnostic.
5. **Handling is dispatch (one idiom).** Handle a Result with enum dispatch in
   statement position:

   ```
   dispatch r on Result {
     when ok(v) { ... v has type T ... }
     when err(e) { ... e has type E ... }
   }
   ```

   The label must be the enum name (`Result`); the case set is exhaustive by the
   declaration, and payload bindings are substituted from the subject's type
   arguments (`Result<Report, AuthError>` binds `v: Report`, `e: AuthError`).
   Dispatch branch values are discarded in statement position; since **M31**
   expression-position dispatch is real (see M31 below), so the same case set
   can yield a value (`let label = dispatch ...`). Only the **`?` operator and
   an unwrap operator remain deferred** (pending gym data); a Result is either
   handled at a boundary by dispatching or propagated outward as a value. A
   branch body may bind lets and perform effects; the value form requires every
   branch to agree on a type.
6. **The crash/Result boundary (the philosophy, per operation).**

   | Situation | Outcome |
   |---|---|
   | `xs.get(i)` out of bounds | `Result.err(LookupError.out_of_bounds)` |
   | `m.get(k)` key absent | `Result.err(LookupError.missing_key)` |
   | `xs.first()` on an empty list | `Result.err(LookupError.empty)` |
   | `fs.read(path)` file absent | `Result.err(LookupError.missing)` |
   | `db.row(id)` row absent | `Result.err(LookupError.missing)` |
   | Division by zero | `E_RUNTIME` crash (VC assumes divisor != 0) |
   | Field claim violated | `E_RUNTIME` crash |
   | Partition / enum dispatch fell through | `E_RUNTIME` crash |
   | Checker-bypassed operator/method type mismatch | `E_RUNTIME` crash |

   The dividing line: **expected, data-dependent failures are values; law
   violations crash.** A crash means a law was broken or the checker was
   bypassed — it is an alarm, not a value. Both runtimes construct the same
   `EnumValue` / `bel_enum` shapes, so a Result is byte-identical across the
   interpreter and C.
7. **Totality audit.** After the conversion sweep, the remaining `E_RUNTIME`
   crash set is exactly the law-breakage set: div-by-zero, field-claim
   violation, branch/dispatch fallthrough, and checker-bypassed type mismatches.
   Missing-data failures (a lookup miss, an absent scratch file, a missing db
   row) are `Result` values, never crashes. `TestCrashSetIsLawBreakage` pins the
   interpreter set; a `belay check` pass that lists every remaining crash path is
   future work.

## M17 string interpolation, multi-line literals, and the method surface

M17 makes the strings section ergonomic **and** keeps it provable. M17a landed
the surface (lexer, parser, canonical renderer, migrate escape rewrite); M17b
lands the semantics: interpolation evaluates as the `++` chain it denotes, both
runtimes agree byte-for-byte, and a length claim over an interpolated string is
proven by the len-concat rewrite, by construction.

```ebnf
# Inside a single-line string literal (one lexed unit):
InterpString := '"' InterpPart* '"'
InterpPart   := TEXT                      # literal run; `\$` is a literal dollar
             | "$" ident                  # bare symbol reference
             | "${" Expr "}"              # any body expression, single-line
# Multi-line literal: the delimiter lines are structural.
MultiString  := '"""' NEWLINE Line* Indent '"""'
```

Rules:

1. **Two interpolation tiers.** `$name` interpolates a symbol; `${expr}`
   interpolates any body expression. `${` may nest braces and strings
   (`"${f("}")}"` captures `f("}")`); a newline inside a hole is an error. The
   hole is parsed by the ordinary body-expression parser, so interpolation has
   exactly one expression grammar, shared with statements.
2. **Escaping.** `\$` is the only way to write a literal dollar. A `$` followed
   by neither an identifier start nor `{` is a hard lexical error whose hint is
   `write \$ for a literal dollar`; `$$` is therefore an error, not an escape.
   `\n \t \r \" \\` keep their M10 meanings. The canonical renderer re-escapes a
   literal `$` and any other byte it must, and `syntax.QuoteString` is the one
   rule used for body, contract, type, and claim literals.
3. **Canonical form keeps the authored shape.** Interpolation is parsed into
   segments (literal / `$sym` / `${expr}`), not desugared to a `++` chain, so
   rendering reproduces what the author wrote: `$name` stays bare and
   `${name}` stays braced (a braced hole is not collapsed to the bare form).
   This mirrors the `else when` chain precedent. The checker types the segment
   sequence as a `++` concat chain in M17b; interpolation is not itself an
   operator.
4. **Condition boundary unchanged (M9a).** An interpolated string is a `String`
   value, never a `when` condition: conditions remain citations.
5. **Three rejection sites.** Interpolation is a *value* form only. A `$` string
   in a **type literal** (`School("$x")`), a **contract argument**
   (`requires owned("$x")`), or a **claim/law atom** (`a == "$x"`) is a parse
   error with a citation-only hint: claims cite names, they do not compute.
   Escaping makes the intent explicit where a literal dollar really is wanted.
6. **Multi-line literals (`"""`).** The opening delimiter must be followed
   immediately by a newline. The closing delimiter must be alone on its line
   (only whitespace before it). That line's whitespace prefix is the **baseline**
   and is stripped from every line; a whitespace-only line becomes empty; a
   non-blank line indented less than the baseline is a lexical error. The value
   is the stripped lines joined with `\n`, so a blank line before the closing
   delimiter (the Swift idiom) produces a trailing newline. There are **no
   escapes and no interpolation** inside a multi-line literal in v1: `\` and `$`
   are content bytes. Both are deferred (see the deferral list below).
7. **Formatting.** A multi-line literal is rendered with its delimiters at the
   start of the line and its content relative to them; the formatter's uniform
   body indent then becomes the stripping baseline, so the value survives
   `Format(Parse(x))` and formatting is a fixed point. Inside a nested block the
   continuation lines are indented by the enclosing body level only, so a
   multi-line literal there can look under-aligned; the value is unaffected.
   Alignment polish is deferred with the M17b docs.

**Migration (session-53 addendum).** A pre-interpolation literal may contain a
bare `$`, which is now a lexical error. `belay migrate` performs the mechanical
escape rewrite for a `$` that cannot start interpolation: a bare `$` (for
example `$5` or a trailing `$`) inside an ordinary single-line string becomes
`\$`. A `$` followed by an identifier start or `{` (`$name`, `${expr}`) is
valid M17 interpolation and is preserved, so migrating post-M17 code is a
no-op. The scan is string-aware (comments untouched, `"""` content untouched,
an existing `\$` preserved) and reports the count (`N dollar escape(s)`). It
runs before the if/else rewrite and is idempotent.

8. **Semantics: interpolation is the `++` chain (M17b).** A part renders with
   the **display rule**: a `String` contributes its raw bytes, every other
   value its canonical `Render` form (`Int` digits, `true`/`false`, an atom
   with its dot, `Type{field: ...}`, `Type.case(payload)`). The parts
   concatenate in source order. The interpreter (`evalInterp`) and the C
   backend (`bel_interp` per part, folded with `bel_concat`) implement exactly
   that rule, and the differential suite pins them byte-identical, including
   UTF-8 bytes and `\$`.
9. **Displayability is checked.** An interpolated part must be `Int`,
   `String`, `Bool`, `Atom`, `Unknown`, or a declared record/enum (Base enums
   included); a `Validated<T>` is checked through to its payload. A `List`,
   `Map`, capability, or `Unit` part is `E_TYPE` with the render-set hint.
10. **Interpolation is a TAINT SINK.** A `Tainted<T>` part is `E_TAINT`:
    splicing untrusted data into a string is the injection path taint exists to
    close. Sanitize first (`Validated<T>`) and interpolate the clean value.
11. **Lengths stay provable (the headline).** The VC translates an
    interpolated literal as the `++` chain: a literal run is a string constant
    with its exact byte length, a `String` part keeps its own length term, and
    the fold is `concatTerm`, so the value carries
    `len(interp) = sum of part lengths` by construction. A claim such as
    `"$a$b"` with `len == a.len() + b.len()`, or `"Hi $a!"` with
    `len == a.len() + 4`, is **PROVEN** with no axiom and no SMT string theory
    (the string VALUES stay opaque). Skip trail: `interpolation is opaque; only
    its byte length is provable (len-concat lemma)`.
12. **Non-String parts are opaque, never sort-confused.** A part whose value is
    not a `String` renders at run time, and the rendered width is unrelated to
    the value (`len(7)` is not `len("7")`). Such a part becomes an **opaque
    String constant with an uninterpreted length**, so a claim equating the
    interpolated length with the `Int` is honestly **UNKNOWN** — never falsely
    proven — and the skip says `a non-String interpolation part is rendered at
    run time; its byte length is not provable`.

## M17b method surface

Extends the M10 type-directed table (the third section of
`builtins/builtins.go`, with the M10 baseline and the M15 parametric
collection table). All operations are **byte-level** and the
interpreter and C runtime implement the same rules (differential-pinned).

| Receiver | Method | Signature |
|---|---|---|
| `String` | `split` | `split(sep: String) -> List<String>` |
| `List<String>` | `join` | `join(sep: String) -> String` |
| `String` | `trim` | `trim() -> String` |
| `String` | `replace` | `replace(from: String, to: String) -> String` |
| `String` | `starts_with` | `starts_with(p: String) -> Bool` |
| `String` | `ends_with` | `ends_with(p: String) -> Bool` |
| `String` | `upper` | `upper() -> String` |
| `String` | `lower` | `lower() -> String` |
| `String` | `html` | `html() -> String` |

Pinned edge rules:

1. **`split`.** A non-empty separator splits on every non-overlapping
   occurrence, so `"a,b,,c".split(",")` has 4 elements and `"".split(",")` is
   `[""]`. An **empty** separator yields one element per **byte**
   (`"ab".split("")` is `["a","b"]`, `"é".split("")` is two byte strings), and
   `"".split("")` is the empty list.
2. **`join`** requires a `List<String>`: the parametric table cannot express the
   element constraint, so the checker rejects `List<Int>.join` (`E_TYPE`, "map
   the elements to String first") and the runtime names the offending index if
   the check was bypassed.
3. **`trim`** cuts the ASCII whitespace set space, `\t`, `\n`, `\r` from both
   ends only.
4. **`replace`** replaces every non-overlapping occurrence, left to right. An
   **empty `from` returns the receiver unchanged** (pinned: Go's `ReplaceAll`
   would instead insert at every byte boundary).
5. **`upper`/`lower` are ASCII-only.** Non-ASCII bytes pass through unchanged.
   UTF-8 case mapping is locale-dependent and **deferred**.
6. **`html` is the taint-consuming escape (htmx-door chain).** It entity-escapes
   the five metacharacters `<`, `>`, `&`, `"`, `'` in ONE pass (`&lt;` `&gt;`
   `&amp;` `&#34;` `&#39;`), so already-escaped text escapes again visibly
   (`&amp;` → `&amp;amp;`). On a `Tainted<String>` receiver it returns a clean
   `String` — the escape IS the decontamination (the one exception to the
   "Tainted is not a builtin receiver" rule). UTF-8 passes through byte-verbatim.

**Migration.** `belay migrate` escapes a `$` in an ordinary single-line string
to `\$` when that `$` cannot start interpolation (a bare `$`, not `$name` or
`${expr}`), string-aware and idempotent, so pre-interpolation source keeps its
meaning while post-M17 interpolation is left alone. It reports the count.

**Deferred.** Interpolation and escapes inside multi-line literals; format specs
(`{x:>10}`); raw strings (`r"..."`); UTF-8 case mapping; Unicode-aware
`split`/`trim`.

## M18a capability interfaces

Capability interfaces are the authority vocabulary: an `interface` declares a
method set, an explicit `impl` says which concrete type supplies it, and a
`capability` binds a head to its authority set. Satisfaction is **declared,
never inferred** (the ocap rule): having a method of the right name does not
grant authority; an `impl` grants it.

```ebnf
InterfaceDecl  := "interface" NAME ["read"] ["extends" NAME ("," NAME)*] "{" InterfaceMethod* "}"
InterfaceMethod := "fn" NAME "(" Params? ")" "->" Type CONTRACTS?   # signature only, no body
ImplDecl       := "impl" NAME "for" NAME "{" ImplMethod* "}"
ImplMethod     := "fn" NAME "(" Params? ")" "->" Type CONTRACTS? Block
CapabilityDecl := "capability" NAME ":" NAME ("," NAME)*
```

Rules:

1. **Shapes and modifiers.** `read` is an identifier, not a keyword (like
   `trusted` on a foreign), so existing programs may still use `read` as a
   name; it is accepted at most once. It may appear **before or after**
   `extends` (`interface Foo read extends Bar` and
   `interface Foo extends Bar read` both parse); the canonical form places
   `read` before `extends`. `extends A, B` names the interfaces
   whose method sets this interface composes; duplicates are rejected and the
   graph must be acyclic (a cycle is `E_INTERFACE`). Interface methods are
   signatures with optional contract blocks and **no body**; every impl
   supplies one.
2. **Declared authority and closure.** The **closure** of an interface is its
   transitive `extends` set including itself. The closure of a capability head
   is the union of its declared interfaces' closures. The closure is the
   capability's authority and its callable method surface. A parameter may be
   typed with an interface name or a declared capability head; both are
   authority-shaped. An interface or head
   declared in one file is visible in every file of a project.
3. **Contract obligations at impls.** An interface method's `requires` /
   `ensures` lines are the implementation's obligations and the caller's
   guarantees — assume-guarantee reasoning at the type level. For each impl
   method the proof gate merges the interface method's contracts with the
   impl's own written contracts (interface claims first, exact duplicates
   dropped), assumes the `requires` set, and checks the `ensures` set exactly
   as it does for an `fn`. `belay proof` therefore reports obligations named
   `impl <Iface> for <Type>.<method>`, and a broken implementation produces a
   counterexample at the impl method's position.
4. **Impl shape.** An impl's `for` type must be a declared concrete type, not
   an interface or capability; the method set must be exactly the interface's
   closure set (missing, extra, or duplicate methods are `E_INTERFACE`), and
   each signature must match canonically — arity, parameter types, and return
   type; parameter names are documentation because calls are positional. Each
   impl body is checked like an `fn` body, so typing, holes, and effects are
   identical. A duplicate `(interface, type)` pair across files is
   `E_COLLISION`. **The implicit self-type `T` is Base-only (M24):** a Base
   interface (today only `Ordered`) may spell the implementing type as `T`,
   and an impl substitutes its `for` type for every `T`; a user interface has
   no type-parameter list, so its `T` is an ordinary type named `T` and must
   be matched literally.
5. **Precise capability typing.** A method call on declared authority resolves
   through the closure to the declared signature, so its **return type is
   known**. `Unknown` is retired for declared heads: `db.row(1)` on a
   `DbRead`-shaped value is a `Row`, and returning it where `String` is
   declared is `E_TYPE`. An undeclared `Capability`-suffixed head is
   `E_UNKNOWN_TYPE` (M26), so no unnamed authority surface remains to keep
   opaque. An undeclared method
   on declared authority is `E_TYPE` with the declared method list as a hint.
6. **Precise `E_NO_CAP`.** Capability compatibility is declared. A required
   **interface** is satisfied when the provided authority's closure includes
   the required interface's whole closure (transitively). A required
   **capability head** keeps the head-and-arguments rule, and an undeclared
   head keeps the legacy M2 rule. A miss names the **missing interface** in
   the hint (`missing interface: DbWrite`) instead of describing an opaque
   head match. An `Unknown` or non-authority provided type never satisfies a
   requirement.
7. **Deny-by-default read classification (structural GET-safety).** An
   interface is read-authority **only when it declares `read`**; a new
   interface is write-class by default. A type is read-safe when every
   interface in its closure — declared or merely referenced — is declared
   `read`, and the closure is non-empty. An undeclared head is write-class by
   default. This replaces the M4 name heuristic (`Read`, `read`, a standalone
   `ro`) structurally: a head named `FalseReadCapability` that declares
   `DbWrite` is refused, while a `DbRead`-typed parameter passes for the
   declaration, not the spelling. A `GET` route taking a non-read authority
   parameter is `E_GET_SAFETY` at declaration time, naming the write-class
   interfaces in the closure.
8. **Base tables.** These ship in the Base position (no declaration needed);
   their names are reserved in the same namespace as Base types and enums, so a
   user `interface`, `capability`, `type`, or `enum` reusing one is
   `E_COLLISION`.

   | Base interface | Read | Methods |
   |---|---|---|
   | `Ordered` | n/a (value type) | `less(a: T, b: T) -> Bool` (three strict-order laws) |
   | `Audit` | yes | `count() -> Int`; `entries() -> List<AuditEntry>`; `record(event: Atom \| String) -> AuditEntry` |
   | `Clock` | yes | `iso() -> String`; `now() -> Int` |
   | `Time` | yes | `now() -> Int` (epoch millis; one read verb, no formatting) |
   | `DbRead` | yes | `count() -> Int`; `row(id: Int) -> Result<Row, LookupError>`; `rows() -> List<Row>` |
   | `DbWrite` | no | extends `DbRead`; `delete(id: Int) -> Bool` |
   | `FsRead` | yes | `exists(path: String) -> Bool`; `list(path: String) -> List<String>`; `read(path: String) -> Result<String, LookupError>` |
   | `FsWrite` | no | extends `FsRead`; `delete(path: String) -> Unit`; `write(path: String, content: String) -> FsNode` |
   | `Net` | no | `send(url: String, body: String) -> Bool` |
   | `Print` | yes | `print(value: String) -> Unit`; `write(value: String) -> Unit` |
   | `Random` | yes | `int(max: Int) -> Int`; `next() -> Int` |

   | Base capability head | Declared interface set |
   |---|---|
   | `AuditCapability` | `Audit` |
   | `ClockCapability` | `Clock` |
   | `DbCapability` | `DbRead`, `DbWrite` |
   | `FsCapability` | `FsRead`, `FsWrite` |
   | `NetCapability` | `Net` |
   | `PrintCapability` | `Print` |
   | `RandomCapability` | `Random` |
   | `TimeCapability` | `Time` |

   Composition follows the Go rule: a write interface extends its read half,
   so `DbWrite` carries `DbRead`'s methods and authority.

   **`Ordered` is a value-type interface, not authority.** It describes
   ordinary values (it pins `<`), so a parameter typed `Ordered` is not
   capability authority: it is not world-governed, records no capability
   effect, and is not GET-authority. Its methods are pure comparisons. Only
   the Base table can mark an interface as a value type; a user `interface` is
   authority-shaped exactly as before. `Ordered`'s `T` is the self-type
   convention described in M18a rule 4.
9. **Print value-position v0 boundary.** Capability-method **arity** is checked
   against the declared signature. Argument **types** are not rejected yet: the
   demo surface has value-polymorphic methods (`Print.print` accepts any
   displayable value) and Belay has no value-position "any" type, so the
   declared Parameter is `String` as an honest v0 spelling. Arguments are still
   checked for symbol resolution and effects. Exact argument typing is part of
   M18b, where declared runtime tables drive both the checker and the runtime.
10. **Runtime boundary.** M18a's declarations govern the checker: typing,
    capability compatibility, impl obligations, and GET-safety. M18b extends the
    same tables to the runtime (see the M18b section): capability dispatch
    reads the declared interface sets, with the type-head name mapping only as
    the fallback for a declared head; an undeclared head is `E_UNKNOWN_TYPE`.
11. **Errors.** `E_INTERFACE` covers malformed declarations and impls: unknown
    `extends` target, inheritance cycle, conflicting method in a composed set,
    unknown capability interface, missing/extra/duplicate impl methods, and
    signature mismatch. Unknown interface names carry did-you-mean candidates
    over the declared set.

## M18b capability worlds

A **world** is a named capability profile: it says which capabilities exist in
a deployment and what authority each one provides there. Worlds are the
WASI-inspired half of the capability model. The **same interface declarations**
are shared by every world, and a world may only **narrow** a capability's
declared interface set — never widen it — so "same world, less permissions"
becomes literal: the same interfaces, safer implementations.

```ebnf
WorldDecl       := "world" NAME "{" WorldEntry* "}"
WorldEntry      := "capability" NAME ":" NAME ("," NAME)*
                 | "fs_root" ":" STRING                       # M28b
```

Rules:

1. **Shape and canonical form.** A world body is a list of entries, each
   starting with the `capability` keyword or the `fs_root` pseudo-keyword, so
   no separator is needed. The canonical form sorts entries by their rendered
   line, one entry per line. Roots are plain string literals: an empty or
   interpolated root is a parse error, because a root is reviewed deployment
   content, not a computed runtime value. A world declaration has no body other
   than its entries.
2. **Selection.** A project targets one world per invocation: `belay check
   --world NAME` and `belay run --world NAME`. The default is `demo`, the Base
   world and the gym's profile. `demo` always has a runtime. A project world
   runs when it declares at least one `fs_root` (M28b): the same gym backs its
   sandbox tier (the virtual filesystem) and its real tier
   (`belay run --fs-real`). A world with no roots stays check-time only, so
   `belay run --world <other>` is `E_WORLD` before any body runs. `belay proof`
   and `belay build` use the default world; `belay build` refuses a
   root-declaring program (`E_BUILD`) because the C fs is not root-confined.
3. **Narrowing only.** An entry's capability head must be a declared
   capability (Base or `capability NAME: ...`), and the set it grants — the
   union of its interfaces' **closures** — must be a subset of the closure of
   the head's declared set. Narrowing is therefore structural, not nominal:
   `capability Store: DbWrite` may be provided as `Store: DbRead`, because
   `DbRead` is inside `DbWrite`'s closure. Widening (or an unrelated interface)
   is `E_WORLD`. The demo world is
   the worked example: the Base capability type `DbCapability` is declared
   `DbRead, DbWrite`, while the demo world provides `DbCapability: DbRead` —
   the declared interface set stays narrowed. That narrowing does **not** make
   the demo ScratchDb read-only: the scoped db verbs are structural on every
   db head, so the write surface is the scoped verbs carried by a
   `Principal<R, Write>` — `db.insert_for` (a row or a LIST — bulk is the
   collections form, one call all-or-nothing)/`update_for`/`delete_for`
   write, the keyed family `upsert_for`/`delete_for_key` write,
   `rows_for`/`row_for`/`row_for_key`/`count_for` read — and a write's
   authority is the principal's write bit, enforced again at the store seam
   (a read principal's insert is `DbError.denied`), not the world's interface
   set. The route-head
   example is in § RUN-3. The runtime enforces the narrowed set for everything
   else: a method outside it is refused even if the backing family has it.
4. **World checking.** Every authority parameter of every `fn` and `route`
   must be provided by the target world. A declared capability head must appear
   in the world's provided heads; an interface-typed parameter must have its
   whole closure inside the union of the world's provided interface closures. A
   parameter the world does not provide is `E_WORLD`, reported at the
   declaration, naming the missing authority and listing what the world does
   provide.
5. **The legacy boundary (closed by M26).** Worlds govern **declared**
   authority. An undeclared `Capability`-suffixed head is `E_UNKNOWN_TYPE`, so
   no name-dispatched opaque surface reaches the world machinery; declared
   heads are governed, and pre-world programs that spelled a declared head keep
   their semantics.
6. **Runtime dispatch via declared tables.** A capability head resolves to a
   gym family through the interfaces its world provides (`DbRead`/`DbWrite` ->
   db, `FsRead`/`FsWrite` -> fs, `Net` -> net, `Clock`, `Random`, `Print`,
   `Audit`). An interface-typed parameter binds to the demonstrated capability
   that provides it, so `fn main(db: DbRead)` runs against the ScratchDb. The
   type-head name mapping remains only as the fallback for an undeclared head.
   `Gym.VerifyWorld` checks at startup that every method the world's declared
   interfaces require exists in the backing family, so the conformance claim is
   machine-checked.
7. **Reserved names and duplicates.** `demo` is a reserved Base world name; a
   user `world demo` is `E_COLLISION`. Two declarations of one world name are
   `E_COLLISION`. Worlds live in a namespace of their own, separate from
   functions, types, interfaces, and capabilities.
8. **Errors.** `E_WORLD` covers an unknown selected world, a missing declared
   capability or interface, a world that widens a capability, a world providing
   an undeclared capability, and a runtime without an implementation. An
   unknown interface inside an entry is `E_INTERFACE` (reported once; widening
   is not repeated for it). An `fs_root` that does not exist, is not a
   directory, or cannot be resolved is `E_WORLD` at load time (M28b).


## M19 modules and visibility

A **module** is one file's namespace. An explicit header names it and lists what
other modules may cite; an import brings a module's exposed names into scope
under a qualifier. The file is the namespace, so the module name must match the
file basename.

```ebnf
File         := ModuleHeader? UseDecl* Decl*
ModuleHeader := "module" NAME "exposing" "(" (NAME ("," NAME)*)? ")"
UseDecl      := "use" NAME ("as" NAME)?
```

Rules:

1. **Header shape and canonical form.** The module header is the first
   declaration in a file (an optional `registry` pragma may precede it). It is
   written on one line: `module users exposing (balance_of, Account)`. The
   expose list keeps **authored order**; growth appends. `exposing ()` is a
   module that exposes nothing (routes, foreigns, laws, verbs, and worlds are
   legal declarations that are not module items). Imports follow, one per line,
   then the declarations; the formatter emits that header block.
2. **The file is the namespace.** `users.belay` must declare `module users`; a
   mismatch is `E_PARSE` with the rename hint. The rule applies to `.belay`
   files; a display name such as `<stdin>` has no basename to match. Duplicate
   `module NAME` across two files is `E_COLLISION`.
3. **Imports and qualification.** A cross-module reference must be qualified:
   `users.balance_of(...)` after `use users`, or `u.balance_of(...)` after
   `use users as u`. A known module that is not imported is `E_UNMATCHED_WORD`
   ("module `users` is not imported"); an unknown import is
   `E_UNMATCHED_WORD` with module candidates. One import qualifier may be bound
   once per file. An unqualified reference between two **explicit** modules is
   `E_PRIVATE` ("`balance_of` is declared in module `users`") with the
   qualified spelling as the repair.
4. **Two-state visibility.** An item is **exposed** (named in the header) or
   **private** (file-visible only). Exposure is enforced **cross-module only**:
   inside its own module every declaration is reachable, qualified or not — so a
   module may self-qualify a private call (`users.secret(...)` inside
   `users.belay`). A qualified private reference from another module is
   `E_PRIVATE`: "`users.secret` is not exposed by module `users`" with "expose
   it in the module header".
5. **Monotone exposure.** Appending a name to the expose list is free and makes
   it newly citable; removing one narrows visibility and is a reviewed
   expose-list diff. The compiler records the list but does not gate the
   narrowing: review sees the diff.
6. **Non-exposable kinds.** Only `fn`, `type`, and `enum` names may appear in an
   expose list. Routes are HTTP entry points; foreigns are project-scoped seams;
   laws are project-scoped claims; verbs are registry-level; worlds are
   project-level profiles; interfaces and capabilities are project-wide (M18).
   Exposing one is `E_UNMATCHED_WORD` with the kind's rationale; a qualified
   reference to one is `E_PRIVATE` with the same rationale.
7. **Every file declares its module.** The implicit legacy module is **removed**
   (MF-1). A file with no header is `E_PARSE`; the explicit header is the only
   module form. The pre-M19 unqualified cross-file call and its exemption from
   qualification are gone with it, so there is no runtime exception to mirror.
   Rule 2's basename match still applies to real `.belay` files; a display name
   such as `<stdin>` has no basename to match.
8. **One dictionary.** Modules add visibility and provenance, not a second
   declaration dictionary: the project keeps one shared top-level name table,
   so a duplicate item name across modules remains `E_COLLISION`. `use` changes
   how a name is reached, not which declaration owns it.
9. **Type-reference limitation.** Qualified type and enum construction
   (`users.Account(...)`, `users.State.case`) is supported and exposure-checked,
   but an unqualified cross-module **type reference** in a signature or `let`
   annotation remains allowed in M19 (the pre-M19 global type table). The
   intentional narrowing is deferred; function and route calls enforce
   qualification.
10. **The runtime is the project (MF-1..MF-4).** The interpreter and the C
    backend run the **whole project**, not one file. The CONSTRUCT resolves
    every file once; the runtime tables (functions, types, routes, foreigns,
    worlds, interfaces, and capabilities) are project-wide; and the C backend
    assembles one translation unit. A self-qualified call, a cross-file
    qualified call, and a cross-file construction are one mechanism. There is no
    one-file approximation and no implicit-module exception left to mirror. The
    file is a source; the construct is the program.

## MF-3 — multi-file execution and the one translation unit

MF-3 extends the runtime from "one file's program" to "the project's program."
The CONSTRUCT layer (§M19, MF-1/MF-2) already resolves N sources into one
neutral program; MF-3 makes the engines consume that program end to end.

The construct sorts the merged source set (consumer files plus admitted packs)
into one canonical order before any pass, so resolution, diagnostics, and the
emitted C are a function of the file set and never of the authored order.
A pack alias is a per-file namespace: an alias may coincide with another
admitted pack's module name, because the alias table and the module table are
distinct and the collision has no runtime effect.

**One TU.** `backend.EmitProgram` lowers the whole construct to one C source
string in deterministic load order: forward declarations, function bodies,
type-namespace wrappers, and the dispatch preamble. `backend.Build` compiles
that one source. The construct's one-dictionary rule means the unity build has
no duplicate top-level symbols to resolve, so the one-TU shape adds no new
linking rule.

**Project-wide monomorphization.** The checker records generic instantiations
per file. The build door concatenates every file's records (it does **not**
deduplicate them: each call site still needs its own rewrite), and the backend
plans one C function per distinct `(Function, TypeArgs)` combination, keyed by
the project-global caller name and call position. Two files instantiating
`same<T>` at `Int` therefore emit one `fn_same__Int`, and every call site in
every file is rewritten to it. A generic with no recorded combination emits
nothing.

**Differential parity.** Multi-file differential fixtures are executed under
the interpreter and as native binaries and compared byte-for-byte at seeds 1
and 42, exactly as single-file fixtures are. Both engines receive the same
construct, so the comparison tests execution semantics rather than a one-file
approximation of resolution. The matrix covers cross-module types/enums,
records, strings, the aggregate reductions, arena operations, routes present in
another module, and a generic instantiated across files.

**The digest pin.** `(*construct.Program).Digest()` is a SHA-256 over the
**sorted** source set (each display name and exact bytes) plus the selected
world. Two loads of the same file set produce the same digest regardless of the
authored argument order; a changed byte, name, or world produces a different
one. It is the cheap determinism pin now and the key a future build cache would
use; the cache itself is not built.

**Refusals are unchanged.** Channels, tasks, and foreigns remain
interpreter-only; a multi-file project does not make any of them emittable. The
C backend still refuses each with the same `E_BUILD` rationale.

## The multi-file project format (MF-4)

The arc's artifact is the **project**, not the file. The CONSTRUCT resolves N
sources once (MF-1); the checker judges them (MF-2); the interpreter, the C
backend, and the listener consume the same resolved program (MF-3); and the
corpus pins the input format (MF-4).

**The door contract.** Every door takes one explicit source list:

```ebnf
Door   := ("check" | "proof" | "run" | "build" | "serve" | "test") Flag* Source*
Source := FILE | DIR
```

A `Source` is a `.belay` file or a directory. A directory expands to its
**immediately contained** `*.belay` files, sorted by name; nested directories
are not followed (recursion is a named future, not a silent walk). The list is
sorted canonically before any pass, so the authored order never changes the
digest, the diagnostics, or the emitted C. A single file is a project of one:
`belay check a.belay` and `belay check .` (when `.` holds only `a.belay`) are
the same program. `belay test` treats named sources as one project while
keeping its single-file records. Stdin is one anonymous source for
`check`/`proof`; it must carry a module header, and its `<stdin>` display name
has no basename to match.

**The deterministic artifact.** `(*construct.Program).Digest()` is a SHA-256
over the sorted `(display name, exact bytes)` set plus the selected world. Two
loads of the same file set produce the same digest regardless of argument
order; a changed byte, name, or world produces a different one. Diagnostics
sort by `(canonical file order, line, column, code)`. The shuffle test permutes
the source list and asserts identical digest, diagnostics, and C.

**The corpus fixture format.** A directory fixture is one project:

```text
testdata/redteam/<name>/
  .belay-policy     # optional: the human grant a door needs (p7_b4a)
  sources           # optional: one relative source path per line, `#` comments
  src/*.belay       # the project when `sources` is absent (immediately contained)
  check.expect      # one sidecar per door
  run.expect
```

A directory containing `src/` is **one project fixture**, not one fixture per
source. The corpus runner reads the explicit `sources` manifest when present
(the duplicate-module fixture needs two same-named files in distinct
directories), else the immediately contained `src/*.belay` files, sorts the
list, and runs each root `*.expect` sidecar as one door over that one project.
Sidecars keep the records-with-`tool` shape
(`{"tool":"check","expect":"ok"}`, `E_CODE` for a refusal, optional `world` and
`args`). A project with no root sidecar, an unreadable source list, a missing
source, and an orphaned sidecar are all explicit `fail` records. The `mf_*`
fixtures pin the matrix: the cross-file qualified call (`check`), the cross-file
spawn (`run`), the cross-file route (`check`, serve-shaped), the qualified
private escape (`E_PRIVATE`), the duplicate module (`E_COLLISION` through a
`sources` manifest), and the missing header (`E_PARSE`).

**The arc's final state.**

| Batch | Landed | State |
|---|---|---|
| **MF-1** | the CONSTRUCT layer (`construct.Program`); the legacy implicit module removed; the checker consumes the neutral program | landed |
| **MF-2** | the five doors take the explicit sorted source list; `belay test` project mode; cross-file spawn checks; the exposure diagnostics centralize | landed |
| **MF-3** | the interpreter and emitter execute the project; C parity multi-file with one TU and a project-wide monomorphization plan; the qualified-generic fix; `Digest()` | landed |
| **MF-4** | the corpus covers the project format (dir-as-project, per-door sidecars); the grammar and README truth the arc | landed |

Deferred and named, not hidden: the **type-reference narrowing** (rule 9 —
unqualified cross-module type references in signatures stay allowed); **nested
directory recursion** for a door's source expansion; the **typed-keys note**;
and the **pack redesign against MF's reality** (packs remain unloaded; MF makes
code libraries designable).

## M20 parametric verbs and functions

A `fn` or `verb` may declare inline type parameters with bounds. Bounds are
interface names; the bound system IS the interface system (there is no second
constraint language).

```ebnf
FnDecl      := "fn" NAME TypeParams? "(" Params? ")" "->" Type Contracts? Body
VerbDecl    := "verb" NAME TypeParams? "(" Params? ")" ":" Ensures+
TypeParams  := "<" TypeParam ("," TypeParam)* ">"
TypeParam   := NAME (":" NAME ("," NAME)*)?
```

Bounds are accepted on `fn` and `verb` type parameters only. An `enum`'s type
parameters use the separate unbounded `EnumTypeParams` form
(`enum Box<T> { ... }`), because enum payload substitution does not consult
interface satisfaction.

Examples:

```walden
fn sort<T: Ordered>(xs: List<T>) -> List<T>
fn identity<T>(x: T) -> T
fn pair<K, V>(k: K, v: V) -> Pair<K, V>
verb sorted<T: Ordered>(xs: List<T>):
  ensures ordered(xs)
```

Rules:

1. **Comma-rule limitation.** A comma after a bound is ambiguous between
   "another bound" and "the next parameter". The parser looks ahead: a comma
   followed by an identifier that is itself followed by `:` starts a NEW
   parameter; otherwise the identifier is another bound. So `<T: A, B>` gives T
   the bounds A and B, `<T: A, U: B>` introduces T and U, and an unbounded
   parameter must come first (`<T, U: A>`). A trailing comma is accepted.
2. **Type parameters are abstract-but-bounded.** `T` is an explicit type kind,
   not `Unknown`: `Unknown` unifies freely, while a `Param` unifies with itself
   or (at a flow boundary) with a concrete type that satisfies ALL its bounds.
3. **Check once, generically.** The body is checked ONCE with T abstract (the
   Dafny model); one check covers every instantiation. An unbounded T may be
   passed and stored but has no operations; an `Ordered` T admits `<` and `<=`
   (which mean the implementor's `less`).
4. **Bound resolution and satisfaction.** A bound must name a declared
   interface (Base or project) **at the declaration site**; an unknown bound is
   `E_UNKNOWN_TYPE` with did-you-mean candidates, so an uncalled generic cannot
   carry a meaningless bound (M24). At a call site, the type arguments are
   inferred structurally from the actual argument types, then each concrete
   type must satisfy every bound through a declared impl (the M18a `Satisfies`
   rule). A failure is `E_TYPE`: "`Foo` does not satisfy `Ordered`". There is no
   expected-type-directed generic inference in M20 (an uninferable, bounded
   parameter is an error).
5. **Generic proofs.** A generic fn's contracts generate VCs with T as a fresh
   uninterpreted constant and the bound's interface contracts as quantified
   assumptions, so a claim is PROVEN once for all T satisfying the bound.
   Nonlinear generic claims stay UNKNOWN (bitblasting needs a concrete width).
6. **The Ordered interface.** `Ordered` is the first Base value-type interface.
   `<` on an `Ordered T` means the impl's `less`. Every implementor proves the
   three strict-order laws at its impl sites: irreflexivity (`!less(a, a)`),
   transitivity (`less(a, b) and less(b, c) implies less(a, c)`), and asymmetry
   (`less(a, b) implies !less(b, a)`). Asymmetry is stated over `less` alone so
   it stays in the Boolean fragment for an abstract T. Base ships
   `impl Ordered for Int` (int64 order) and `impl Ordered for String` (byte
   order); Int's three laws are PROVEN, String's byte-order laws are honestly
   UNKNOWN in the Int SMT fragment.
7. **String ordering.** `<` and `<=` are defined over `String` by BYTE order
   (lexicographic over the UTF-8 bytes), identical in the interpreter and the C
   runtime. Ordering over any other non-Int type is `E_TYPE`.
8. **Monomorphization (C backend).** Each USED type combination of a generic
   function becomes its own C function (`fn_sort__Int`, `fn_sort__String`);
   call sites are rewritten to the concrete name, and an unused combination
   emits nothing. The interpreter erases the type at run time (values are
   tagged) and the checker's generic proof covers the behavior. A generic `main`
   is `E_BUILD` (no concrete instantiation).
9. **Compound contract claims.** A contract line that starts with `!` is parsed
   with the claim grammar into a compound Boolean claim (`Contract.Claim`),
   e.g. `ensures !less(b, a)`. Every other line keeps the M1–M19 single-citation
   shape (so named arguments and existing source are unchanged). This is how an
   interface states a law and how a generic fn states a negative postcondition;
   `!` is claim-tier logical negation (the body tier still spells inequality
   `!=`).

## Operator precedence (pinned)

The table below is the single source of truth (`syntax.BinaryOperators` in
`syntax/ops.go`), lowest binding power first. Everything is left-associative
except `implies`, which is right-associative in both the table and the parsers
(law/field claims and bodies): `a implies b implies c` is
`a implies (b implies c)`. The `in` row is **claim-tier only** and has no
`BinaryOperators` entry.

| Level | Operators              | Associativity | Notes                          |
|-------|------------------------|---------------|--------------------------------|
| 1     | `implies`              | right         | `a implies b implies c` =      |
|       |                        |               | `a implies (b implies c)`      |
| 2     | `or`                   | left          |                                |
| 3     | `and`                  | left          |                                |
| 4     | `== != < <=`           | left          | comparisons share one level    |
| 4     | `in`                   | claim only    | membership in a law claim; not |
|       |                        |               | a body operator (no table row) |
| 5     | `+ - ++`               | left          | `+` Int; `++` String concat    |
| 6     | `* / %`                | left          | `* / %` are Int; Go truncation |
| 7     | unary `-`              | prefix        | binds tighter than `*`         |
| 8     | calls, field access,   | postfix       | binds tightest                |
|       | parenthesized group    |               |                                |

`/` and `%` are present at level 6 (M13). Their semantics are Go truncation
everywhere: the interpreter uses Go `/`/`%`, the C backend uses C99 truncating
division, and the bitblast tier uses BV64 `bvsdiv`/`bvsrem`. SMT-LIB's Int
`div`/`mod` are not used (they differ on negative operands), so the Int path
records a skip instead of guessing. `INT64_MIN / -1` wraps to `INT64_MIN`
(remainder 0) in Go and in the C runtime. `>` and `>=` are not infix operators;
write `b < a` or extend the table deliberately.

**The arithmetic/concat split, plainly.** `+` is defined over `Int` only;
string concatenation is `++` at the same additive tier. Mixing them is a
check-time `E_TYPE` whose hint names the split: "arithmetic `+` is defined
over Int; use `++` for string concatenation".

**Ring versus order (M13).** Wrapping 64-bit arithmetic is a commutative ring,
so `a * b == b * a` and `(a + b) * (a - b) == a * a - b * b` are valid under
`bv*` circuits. Order is not a ring axiom and is not preserved by wraparound:
`a*b == b*a implies a - 1 < a` is true over the true integers but false at
`a = INT64_MIN` (`a - 1` wraps to `INT64_MAX`). The bitblast tier reports that
counterexample honestly.


## Canonical form

There is exactly one formatted form. Everything below is enforced by
`fmt.Format`.

- **Indent** is two spaces; a file ends with exactly one trailing newline.
- **Declarations stay in source order.** Order is semantics: registry
  declaration order is dependency order, and law order is review order.
- **`fn`** prints the signature on one line (type parameters, when present,
  print inline as `<T: Ordered>`), then the contract block, then the
  body:

  ```belay
  fn student_report(p: Principal<Student> | Principal<Teacher>, id: S) -> Report<Private>
    requires lawful_student_data_access(p, id)
    requires live(p)
    ensures safe_report_render(result, student_db, id)
  {
    Report.render(row.mastery)
  }
  ```

- **`route`** prints the header, then an indented parameter line, then an
  optional return line, contracts, and body. `as name` stays on the header:

  ```belay
  route GET /student/:id/report as student_report_view
    (p: Principal<Student> | Principal<Teacher>, id: S)
    -> Report<Private>
    requires live(p)
  {
  }
  ```

- **`foreign`** prints bounds, the signature, then accepted risks:

  ```belay
  foreign go.parse_meal
    bounds net.to(.gemini_api)
    (img: Tainted<Bytes>, net: NetCapability) -> Tainted<Meal>
    accepted_risk: cost, latency
  ```

- **`verb`** prints its inline type parameters (when present) after the name,
  then one `ensures` constituent per line; constituents are sorted.
- **`law`** prints `for` bindings in source order, then one claim per line.
  Claim order is preserved because implication order is semantic.
- **Contracts:** `requires` lines before `ensures` lines, and each section is
  sorted lexicographically by its canonical rendering. The parser canonicalizes
  contract order at parse time, so `fmt` and AST equality agree.
- **Claims:** `->` is normalized to `implies`. Grouping parentheses are
  re-inserted only where precedence requires them. Law claim terms share the
  body precedence table and canonical spacing (M12), so
  `len(a ++ b) == len(a) + len(b)` prints bare.
- **Body statements:** one statement per line; every `let` prints as
  `let name: Type = expr` (annotation preserved only when written).
- **Body expressions:** minimal parentheses from the pinned precedence table,
  single spaces around every binary operator, no space after unary `-`, and
  calls/field selections printed as written (`f(x)`, `x.f`). Collection
  literals print `[a, b]`, `[k: v]`, `[:]`, and
  `[expr for x in xs where cond]` (no trailing comma; one space after `,` and
  around `:`). Parentheses are
  emitted only when grouping or associativity demands them:
  - `a + b * c` stays bare; `(a + b) * c` keeps its parentheses.
  - `a implies b implies c` is right-associative and prints without inner
    parentheses; `(a implies b) implies c` prints with them.
  - `-x * y` is `(-x) * y` and prints `-x * y`; `-(x * y)` prints
    `-(x * y)`.
  - Continuations keep the binary operator at the end of the first line.
- **Body `when`/`dispatch`:** `when cond {` then a two-space-indented body,
  then `}`; `else when` and a plain `else` follow on the closing-brace line. A
  `dispatch` prints its cases the same way, one `when` case per line. An empty
  branch collapses to `{}`. (The retired `if`/`else` form is not formatted: the
  parser rejects it.)
- **Bounds and accepted risks** are sorted.
- **The registry header** prints first, once.
- **Comments** outside bodies are not represented in the AST and are therefore
  dropped by the formatter. Comments inside bodies survive.

Round-trip invariant: `Format(Parse(x))` is a fixed point, and
`Parse(Format(Parse(x)))` equals `Parse(x)` as an AST.

## Design rules (the distilled book)

Canonical as of session 88 (2026-11-27). The eleven-rule book is retired; design
rules are cited by pillar+letter. The full text lives in the design note
(`## Design rules (the distilled book)`); this is the citation key.

> **The north star.** "Belay makes the security-critical things hard to skip and
> the right way easy to learn — so an agent can build more, with fewer wrong
> turns, and what ships is hard to mistake for something else." The human
> creates the idea; the agent builds it. (Design note, session 92 — canonized
> session 93.)
>
> **The MECHANISM line.** "Belay reads like a specification that happens to
> execute. The signature is the review surface, and the body is the thing the
> machine checks against it." — the tagline, and the mechanism by which the star
> is delivered; it is not the star. (Design note, session 76 — labelled M41.)

- **PROVABLE** — **P1** the signature is the review surface; **P2** undecided
  teaches, refuted rejects; **P3** provability only grows (a named soundness
  retraction is the one permitted regression; the maintained list is
  [Soundness retractions](#soundness-retractions-p3)); **P4** policies are
  provable, mechanisms are auditable.
- **SAFE** — **S1** fail closed; **S2** bind trust to content, never to spelling
  (including the executing artifact): a system-signed, environment-injected
  grant, never an agent-passable flag; the agent can request but never grant,
  the hash covers the binary, and the grant file is transport, not authority;
  **S3** scoping is total.
- **AGENT-FIRST** — **A1** every rejection is local, cheap, and points at the
  next move; **A2** knobs are declared, not ambient.

**The `.belay-policy` pattern (S2) — LANDED (M39).** The six
dangerous-operation flags (`--allow-unaudited-trusted`, `--fs-real`,
`--foreign-env`, `--as`, `--no-enforce`, and `--listen` from RUN-2) only
*select* among grants pre-authorized in `.belay-policy`, which is transport for
a system-signed, environment-injected grant; an agent-created policy in a
source directory is refused. A governed flag without its grant is `E_POLICY`.
See § M39 for the inventory, the file format, and the resolution rule; the
soundness ledger is § Soundness retractions.

**The sealed-data principle (S-family-adjacent, under P4).** Rows are
**db-owned opaque values**, like the sealed `Principal`: the store stamps the
identity columns (`id`, `owner`, `school`) and `created_at` from the scope,
never from the request, so an inserted row is always the scope's own. The
language grants exactly one construction, and the checker validates it: a
`rows` declaration names the row's schema, and a memberwise literal such as
`Notes(title: t)` is held to it at check time (an unknown field is
`E_AGG_FIELD` with a did-you-mean list, a missing or positional one is
`E_TYPE`, and a construction with no declared schema is `E_SCOPE`). Data is
still minted only by the trusted db foreign at the store boundary —
`db.insert_for(p, Notes(title: t))` inserts a new row (the one-element form of
the bulk call — bulk is collections on the verb, `insert_for(p, [r…])`, not a
second verb), `upsert_for` replaces by the declared natural key,
`update_for` and
`delete_for` mutate existing ones, `delete_for_key` deletes by the key, and
`rows_for`/`row_for`/`row_for_key`/`count_for` read
them back — so the scope is pushed into the foreign, and the store owns the
row. This is the data half of the same rule that seals identity — construction
is authority, and authority is minted at a boundary, never fabricated in the
body. The worked example is in § RUN-3.

### Soundness retractions (P3)

P3 permits exactly one kind of regression: a **named soundness retraction** — a
claim that used to be green and is now honestly weaker, because the old green
was unsound. This is the maintained ledger. It is append-only: a new retraction
gets a new entry, and an entry is never deleted or reworded into a weaker
admission. Each entry has a milestone id, the **retracted** claim, the
**replacement** rule that supersedes it, why keeping the old green was unsound,
and the regression test that pins the corrected behavior. "Provability only
grows" is therefore checkable here, not re-derived from milestone prose.

Since M43 the ledger is **structurally pinned**, not prose-pinned:
`cmd/belay/m43_ledger_test.go` parses this section (id, retracted, replacement)
and asserts the exact entry-id set. Prose may churn freely; the id set may not
shrink without a deliberate test edit, and that edit is itself a **P3 event** — a
retraction of the ledger — that must ship with its own entry here. The ledger is
load-bearing: the corpus considers it on every `belay test`.

**M22 — overflow claims are conditional, not PROVEN.**
*Retracted:* Int `+ - *` verification conditions were discharged over unbounded
mathematical integers, so a claim such as `successor(n) ensures result > n` was
PROVEN for every input.
*Replacement:* Since M22 a claim is PROVEN only when the no-overflow range guard
is entailed by the assumptions; otherwise it is UNKNOWN (the BV64 bitblast tier
remains the complete-for-wrapping backstop).
*Why the old green was unsound:* the interpreter's Int is 64-bit and wraps. A
proof over unbounded Int certifies a claim the executing program can violate at
`INT64_MAX`/`INT64_MIN`; the proof covered a different arithmetic than the one
that runs.
*Pins:* `check/bitblast_test.go:TestOverflowGuardConditional` (the guard is
recorded and the claim is UNKNOWN when not entailed) and
`check/proof_test.go:TestUnaryNegOverflowConditional` (unary negation gets the
same treatment).

**M26 — a vacuous law is not a proof (exit 0 → exit 3).**
*Retracted:* a central law with no matching function subject ("true because
there are no subjects") was counted as success and the proof gate exited 0.
*Replacement:* Since M26 it is recorded as `VACUOUS` and exits 3 unless the
operator passes the explicit `--allow-vacuous`.
*Why the old green was unsound:* vacuity proves a claim about the empty set of
subjects, not about the program's functions. Reporting it as a proof is a
synthetic pass: the claim the author meant to make was never tested.
*Pins:* `cmd/belay/main_test.go:TestRunProofVacuousExitsNonzero` (exit 3 and a
`VACUOUS` record) and `check/proof_test.go:TestProveLawBindingAndVacuous` (the
vacuous law is marked and explained).

**M34 — an undecided discharge requirement is an error (run-green → exit 2).**
*Retracted:* when a callee dropped a field-claim runtime guard by assuming its
`requires`, a caller whose argument left that requirement UNKNOWN was advisory
(undecided teaches) and the program stayed green at `check`/`run`.
*Replacement:* Since M34 an UNDECIDED requirement at such a call site is an
error: the gate doors exit 2, while `proof` exits 3 for the unknown/vacuous case
— see the class × door × exit matrix (design note, session 93).
*Why the old green was unsound:* the omitted runtime guard was the only
enforcement of the invariant. Trusting an unproven promise handed the callee's
field claim to any caller that happened to omit the check — the wave-5
critical. "Undecided" was being read as "permitted."
*Pins:* `cmd/belay/m34_test.go:TestM34UndecidedDischargeCallerRejected` (check
and run both exit 2, with the repair hints) and
`check/m34_test.go:TestM34RequiresDischargeIsRecorded` (the marker the gate
consumes is recorded, so the enforcement cannot silently disappear).

## Contract rules (from the design record)

1. **Symbol citation only (M20 exception: leading `!`).** A contract line is
   exactly one verb instance. An argument is a symbol, an atom, or a literal.
   There is no general expression sub-language in contracts. M20 admits one
   compound form: a line that STARTS with `!` is parsed with the claim grammar
   (`ensures !less(b, a)`), so an interface can state a negative law and a
   generic fn a negative postcondition. Composite *bodies* may use expressions;
   contract *lines* may not (beyond that `!` form).

   **The `deprecated` marking line (D-V2).** `deprecated "<migration path>"` is
   an advisory contract line on a `fn`/verb (after the signature, before the
   body). `check` emits exactly ONE claims row per declaration with
   `status: deprecated` and the message as the reason — not per call site, and
   never a refusal. `belay proof` surfaces the row as `DEPRECATED`; it is
   advisory and does not affect the proof exit code. The line exists so the
   migration path is machine-readable at every consumer's check.
2. **One dictionary, three roles.** The same verb vocabulary powers contracts
   (attached to signatures), central laws (program-scoped claims), and **Base
   condition verbs cited in `when` conditions** (`when is_positive(n)`), where
   the citation is executable at run time and, for the Int verbs, decidable in
   the proof fragment. A contract word, a law word, and a condition word are
   the same dictionary entry viewed from three positions.
3. **No `for` at function level.** "All calls" is the implicit quantifier.
   `for` appears only in central laws.
4. **Canonical order everywhere.** Fixed section order and alphabetical lines
   keep diffs stable and make formatting non-negotiable.
5. **Provenance in names.** Core verbs and project composites are unqualified;
   imported packs are qualified (`packs.privacy.no_egress`) so provenance is
   visible at every citation.
6. **Unmatched words are rejected loudly.** Contract words are recorded and
   checked with the `E_UNMATCHED_WORD` diagnostic (did-you-mean candidates plus
   the two legal next moves). Resolution itself starts when a symbol table
   exists; body symbols are already resolved against the local environment.

## Route rules

- **`:param` binds declared parameters by name.** `/student/:id/report` binds
  the declared parameter `id`; the path is where the parameter comes from, and
  it is typed in the signature. No string parsing in the body.
- **Expansion.** A route expands to `fn <derived-name>(...)` plus a
  registration event. Names are derived implicitly: drop the HTTP verb,
  snake_case path segments, exclude `:params`
  (`/student/:id/report` -> `student_report`).
- **`as` override.** A route may take an explicit `as name` override; the
  override wins. Collisions between derived names are `E_COLLISION` errors
  unless one route takes the override.
- **GET-safety.** `GET` is safe: a GET route may not take write-class
  capability parameters. The prohibition is a declaration-time `E_GET_SAFETY`
  (M4, re-specified structurally at M18a). **The M4 name heuristic is
  retired:** whether a parameter is read-safe is decided from the *declared*
  interface closure, not from `Read`/`read`/`ro` in the type name. An
  interface has read authority only when it declares `read`; a GET parameter
  is safe only when every interface in its closure is declared `read` and the
  closure is non-empty (deny by default; see M18a rule 7). A head named
  `FalseReadCapability` that declares `DbWrite` is refused, and a `DbRead`
  parameter passes by declaration. From M22 the data-dependent misses beneath
  a read capability are values (`Result.err(LookupError.missing)`), so a safe
  GET has neither write authority nor an expected-failure crash.

## Ambiguities resolved while implementing M1 surface syntax

These are the places where the one-page grammar and the worked examples did
not line up, and the reading this implementation chose. They are kept as the
historical M1 record for the declaration surface; the body productions added in
M2 are specified in "M7 body grammar" above, and the body checker's rules
(holes, effects, callee heads) are stated there.

1. **Type bracket syntax.** The production block writes `ident"["Type"]"`
   (bracket-looking rendering), while every example uses angle brackets:
   `Result<Meal, ParseError>`, `DbCapability<School("apsis")>`. M1 accepts
   `<...>` canonically and also accepts `[...]`, normalizing it to `<...>`.
2. **Call-style type arguments.** `School("apsis")` applies a type name to a
   string literal. M1 parses `Name(args)` as call-style type application and
   requires the `(` to be adjacent to the name; otherwise a following
   parenthesized law claim would be misread as type arguments.
3. **Multi-row foreigns.** Design examples show one `foreign` with several
   signature rows (kinetistasis auth). The `ForeignDecl` production is
   single-signature. M1 implements the single-signature form; a second row is a
   parse error. Per-function foreign promotion (M5) will need the row list.
4. **Contract section order.** `CONTRACTS := REQUIRES* ENSURES*` says the
   sections are ordered, but the formatter's job is to normalize hand-written
   input that may not be. M1's parser accepts either keyword in any order and
   canonicalizes the AST; the formatter always emits requires first.
5. **`accepted_risk` punctuation.** The production writes `AcceptedRisk*`,
   while examples write `accepted_risk: a, b`. M1 requires the colon and reads
   one or more comma-separated names per line, accumulating repeated lines.
6. **`trusted` tier modifier.** Design examples write `foreign trusted
   go.kin_auth`; `trusted` is absent from the keyword list. M1 treats it as a
   contextual identifier immediately after `foreign`, preserving the design
   surface without reserving a word the spec did not reserve.

   **TF-1 — the seam contract.** A `foreign` declaration may carry the ordinary
   `requires`/`ensures` contract lines. They cross into call-site analysis, but
   the implementation is Go and cannot be proven: a trusted, audited foreign's
   `ensures` records the claim status **`audit-verified`** — never `proven` —
   with the hash-pinned `.belay-audit` grant and the CI conformance fixtures as
   the evidence. An untrusted (or unaudited) foreign gets no such row; its story
   is the untrusted-taint path. The canonical foreign text — and therefore the
   audit hash — includes the contract lines, so a post-audit `ensures` edit
   invalidates the grant and forces re-audit. `audit-verified` is advisory at
   check and at `belay proof`; it never changes an exit code.

   **TF-2 — structured results.** A foreign may declare `-> body Schema` where
   `Schema` is a `body` declaration: the static result type is the schema, whose
   fields carry their declared types and per-field taint; the runtime validates
   the returned JSON object against the schema and refuses missing, extra, or
   mistyped fields with a path-named `E_FOREIGN` (the shape belt). An untrusted
   foreign taints the whole result; a trusted one lets clean fields flow clean.
   The schema name is seam-owned and not constructible in Belay code — map the
   Row in checked code. Decimal-typed fields are now captured exactly (TF-4b):
   the binder converts the raw JSON number to the scaled Int when the fraction
   fits the declared scale, refusing otherwise.
   Behavior is pinned by conformance fixtures (input → output); a foreign whose
   behavior drifts fails CI, and the binary hash in `.belay-audit` makes the
   drift a trust failure too. The result crosses as an opaque Row, never as a
   wire-built record: the mapping is checked Belay code, so fabrication stays
   unrepresentable and the Row/Record render parity hazard is avoided.
7. **`registry` header.** Required by every VERBS fixture but absent from
   `Decl`. M1 models it as an optional `File.Registry` pragma that must appear
   first and at most once.
8. **Implication spelling.** The `CLAIM` production lists `implies`; the
   `audit_truth` example writes `->` and calls a member path
   (`e.by.has_provenance()`). M1 accepts `->` as implication in claims, accepts
   call terms, and canonicalizes the operator to `implies`.
9. **Named arguments at arity >= 3.** The rule is spec'd, but M1 had no verb
   signatures, so the parser could not know an arity or a parameter name. The
   formatter preserves positional/named arguments exactly as written. **M24
   resolves the enforcement:** a label is checked against the callee's declared
   parameter names for Base condition verbs, project composites, and interface
   methods; a miss is `E_NAMED_ARG` with did-you-mean candidates. Opaque core
   verbs and the `smt.` pack declare no names, so their citations stay
   positional/opaque.
10. **`as` route override.** Missing from `RouteDecl` but required by the
    session-35 expansion rule. M1 accepts `as name` after the path.
11. **Claim boundaries.** There are no newline tokens, so claims are parsed as
    greedy expressions that stop at the next declaration keyword. One claim
    per line is canonical; two adjacent name-only claims on one line still
    parse as two claims. Because term operators are greedy too, a line that
    BEGINS with a binary operator continues the previous claim (the same
    continuation rule as bodies); the canonical form never produces one.
12. **`bounds` syntax.** To avoid consuming the following signature's `(` as a
    bound's argument list, M1 requires each bound to be a call:
    `bounds name(args)`.
13. **Route parameter parentheses.** `RouteDecl` writes `Params?` without
    parentheses. M1 parses an optional `(...)` group (the design's route
    examples always have one), and canonical output always prints the
    parentheses, including `()` when the route takes no parameters.

## M22 the soundness arc

M22 fixes the red-team panel's root-caused criticals and turns every attacker
fixture into a regression test (`testdata/redteam/`). The surface changes:

1. **Taint propagates through access.** `Tainted<R>` field access yields
   `Tainted<FieldType>`; a method call on a tainted receiver (or with a tainted
   argument) yields `Tainted<Unknown>`; capability-method arguments are
   flow-checked against the declared interface parameter types (`fs.write(path,
   content: String)` rejects `Tainted<String>`); interpolating a record or enum
   that carries a `taint` field is `E_TAINT`. `Print` remains value-polymorphic
   at run time (its declared `String` parameter is a v0 stand-in for "any
   displayable value"), but it is still a taint sink.

2. **Overflow guards on the fast Int path.** `modeInt` arithmetic (`+ - *`)
   records a range guard; a claim is PROVEN only when the guard is entailed by
   the assumptions (a merely assumed guard would certify a claim where the
   runtime wraps). `successor(n) ensures result > n` is honestly UNKNOWN;
   `belay proof`'s BV64 tier remains the complete-for-wrapping backstop. A
   map-literal `len` is exact only when every key is a distinct static literal or
   atom; duplicate or symbolic keys leave the length uninterpreted.

3. **The audited-foreigns gate (hash-pinned).** `foreign trusted` requires both
   the canonical name and the SHA-256 of the foreign declaration's canonical
   text in a `.belay-audit` file in the project root (the file is transport for
   a system-signed grant, not the authority itself):

   ```text
   # .belay-audit — grant transport (system-signed); agents must not edit this file
   trusted go.clean_attack hash 2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae
   ```

   Both `hash <sha256>` and `hash:<sha256>` are accepted. The pinned text is the
   declaration's tier, name, parameter types, return type, bounds, and accepted
   risks, so a grant binds the *audited declaration*, not merely its name. An
   entry with no hash grants nothing. A grant whose hash does not match the
   current declaration is
   `E_FOREIGN: audit grant for `X` does not match the foreign declaration` —
   auditing declaration A does not trust declaration B. Without a grant,
   `belay check` reports
   `E_FOREIGN: foreign `X` is trusted but has no audit grant`. The deliberate
   escape is `--allow-unaudited-trusted` (on `check`, `run`, `proof`). Source
   alone cannot confer trust. The flag only selects a grant pre-authorized in
   `.belay-policy`, itself transport for a system-signed, environment-injected
   grant — S2 (M41 alignment).

   **Honesty note (M26, updated by M32).** The sandboxed foreign tier isolates
   the network (`unshare -r -n`) and, since M32, confines the filesystem with a
   kernel Landlock ruleset: read/write only beneath the call's fresh scratch
   directory, read/execute only the foreign binary and the system runtime
   (loader, shared libraries, public TLS trust, `/dev/null`). Absolute host
   paths such as `/etc/hostname` are denied. The audit line is
   `fs=landlock (scratch-only)`; a kernel without Landlock reports the loud
   `fs confinement: cwd-only (landlock unavailable)` fallback and keeps the old
   cwd-only behavior. Virtual-tree mapping of the scratch (so a foreign can use
   portable absolute paths) remains future work. Hash-pinning plus the
   system-signed grant (the file is transport) are still the trust boundary; Landlock is the mechanical
   containment boundary. (M28b/M32 scope the gym's capability fs separately: it
   is declared-root-confined, openat2-resolved, and fails closed on hard links
   and special nodes.)

4. **`fs.read` / `db.row` return `Result`.** The Base signatures are now
   `FsRead.read(path: String) -> Result<String, LookupError>` and
   `DbRead.row(id: Int) -> Result<Row, LookupError>`. A missing file or row is
   `Result.err(LookupError.missing)` — an expected data-dependent failure is a
   value, not an `E_RUNTIME` crash. The remaining `E_RUNTIME` set is exactly the
   law-breakage set: div-by-zero, field-claim violations, and branch/dispatch
   fallthrough.

   At M22 a `dispatch` was a statement, so a caller used the payload inside
   the branch. (M31 changed this: dispatch is an expression atom now, so
   `let ok = dispatch ...` yields the branch value — see M31. The historical
   example below still works, with its statement semantics.) Value-position
   capability calls themselves work (M25): `let r = db.row(1)` binds the
   `Result`, and the value may be passed to another function or dispatch.

   ```belay
   let r = db.row(1)
   dispatch r on Result {
     when ok(row) { let _ = out.print(row.name) }
     when err(e)  { let _ = out.print(e) }
   }
   ```

5. **`belay check` runs the z3-free decidable fragment.** After body checking,
   a conservative interval prover decides linear contract claims over parameters
   using the `requires` bounds. The results are advisory, structured, non-fatal
   items in the check summary:

   ```json
   {"file":"x.belay","decls":2,"ok":true,
    "claims":[{"function":"f","claim":"ensures is_negative(n)",
               "line":4,"col":1,"status":"violated"}]}
   ```

   `status` is `proven`, `violated`, or `unproven`; an overflow-possible or
   opaque claim is `unproven` (honest), and none of them changes the exit code.
   The design decision: **check teaches, proof enforces** — `belay proof` is the
   z3 gate, and the documented agent loop runs both. A provably false contract
   is no longer silently green.

## M23 the tooling arc

M23 makes the citation vocabulary explicit and stops the migration tool from
writing files the compiler rejects.

1. **Unmatched words are errors.** A contract citation (`requires`/`ensures`,
   plain or M20 compound) and a `when` condition or non-enum dispatch case word
   resolve against exactly one candidate set:

   - Base condition verbs (`is_positive`, `is_less_than`, ...);
   - the core opaque contract vocabulary, `syntax.CoreContractVerbs`
     (`live`, `pins`, `precedes`, `provenance_chain`, `redacts`, `scoped_to`,
     `within_local_transport`), whose meaning is opaque to the proof fragment;
   - the qualified `smt.` pack (`smt.eq`, `smt.ne`, `smt.lt`, `smt.le`,
     `smt.gt`, `smt.ge`);
   - declared interface names and their method names (the `less` in an
     `Ordered` law);
   - composite verbs declared in the file or, in a project check, in any file;
   - partition-law verb names (the case set of a dispatch).

   Resolution is **exact-match-only**. A word matching nothing is
   `E_UNMATCHED_WORD`, with `errors.DidYouMean` suggestions drawn from the same
   set (`ensures is_positve(n)` suggests `is_positive`) and the two legal next
   moves (define a composite; propose an atomic verb). A declared-but-opaque
   verb is *not* an error: it stays an opaque Bool citation, which is the seam
   the proof gate reports as UNKNOWN. Only a miss is loud. This replaces the
   old behavior where a typo was accepted silently and the proof gate blamed
   "the M3 fragment".

   The diagnostic anchors at the declaration site (the contract AST deliberately
   carries no positions, so `Format(Parse(x))` stays comparable); the message
   names the offending word and the candidates.

2. **`belay migrate` handles modern file shapes.**
   - The proposed `verb` block is inserted after leading comments and after the
     M19 `module`/`use` header (and after a `registry` line), never before a
     header the parser requires to be first.
   - A dotted operand is split for the parameter list: `r.balance < n` proposes
     `verb is_r_balance_under_n(r_balance: Int, n: Int)` while the call site
     keeps the path, `when is_r_balance_under_n(r.balance, n)`.
   - A slug collision with a different guard gets a deterministic suffix
     (`_2`), and dedupe keys on `(name, guard)`, so no guard is silently
     dropped.
   - Top-level comments survive: a file with nothing to rewrite is returned
     byte-for-byte, and a migrated file keeps its leading comment block above
     the proposed verbs.
   - The `$` escape is conditional: only a `$` that cannot start interpolation
     (a bare `$` such as `$5` or a trailing `$`) is escaped; `$name` and
     `${expr}` are preserved, so migrating post-M17 code is a no-op.
   - A generic (`is_condition_<params>`) proposal's ensures line is a
     **non-self-citing REVIEW stub**: `ensures is_equal(0, 0)` preceded by
     `# REVIEW: migrate proposed this verb — verify the claim`. The contract DAG
     forbids self-citation, so the stub is checkable and a human replaces the
     claim. Migrate output round-trips through `belay check`.

## M24 the cleanup batch

M24 closes the spec-review items that survived the M22/M23 passes. It adds no
new surface form; it makes existing rules true and consistent.

1. **`implies` associativity.** The claim parsers (`parseImplies`,
   `parseFieldImplies`) now right-associate like the pinned table and the body
   parser: `a implies b implies c` is `a implies (b implies c)`. Before, a
   right-nested claim survived `belay fmt` as unparenthesized text and
   re-parsed left-nested, changing the proof verdict. A format round trip now
   preserves the AST.
2. **`Ordered` is a value-type interface.** `Ordered` is declared `value` in
   the Base table: a parameter typed `Ordered` is an ordinary value, not
   capability authority. It is not world-governed, records no effect, and is
   not GET-authority. User interfaces remain authority-shaped; only Base can
   declare a value type.
3. **Worlds narrow by closure.** A world entry's grant is the union of its
   interfaces' closures, and it may only narrow the closure of the capability's
   declared set. `capability Store: DbWrite` may be provided as
   `Store: DbRead`; the reverse is `E_WORLD`.
4. **Signature type names resolve.** An **unapplied** unknown type head in a
   fn/route/foreign/verb/impl signature is `E_UNKNOWN_TYPE` with did-you-mean
   candidates. An **applied** unknown head is a legal opaque type scheme
   (`Principal<Student>`, `Report<Private>`); a **known** head resolves its
   arguments (`List<Ghost>` errors). Base now declares `Row`, `FsNode`,
   `AuditEntry`, and `Unit` in the reserved namespace. A type-parameter
   **bound** must name a declared interface at the declaration site; an
   unknown bound is `E_UNKNOWN_TYPE` even for an uncalled generic.
5. **Named arguments are enforced.** A label on a contract or `when` citation
   must match a declared parameter name of a Base condition verb, a project
   composite, or an interface method; otherwise `E_NAMED_ARG` with
   did-you-mean candidates. Opaque core verbs and the `smt.` pack declare no
   names and stay exempt. Positional calls are unchanged.
6. **The `T` self-type convention is Base-only.** A Base interface may spell
   the implementing type as `T`; an impl substitutes its `for` type. A user
   interface has no type-parameter list, so its `T` is an ordinary type and
   matches literally.
7. **The emitter's length laws are central laws.** The SMT emitter's byte
   lengths are `ensures` postconditions on its own functions in
   `testdata/selfhost/emitter.belay` (three wrappers, `tagged_line`, the frame's
   prefix/suffix/total, and `emitted_length`), plus two quantified laws in
   `emitter_laws.belay`. The standard gate proves all of them
   (`8 proven` + `3 proven`, no UNKNOWN) — the demonstration that M12
   (term-carrying law claims), M15 (`List<SmtRow>`), and M17 (interpolation
   lengths) compose: each interpolated wrapper's length is its text length plus
   a fixed constant, by construction, with no SMT string theory.

## M25 Base condition verbs in value position

M25 closes the M9a limitation. A Base condition verb is no longer
citation-only: it is also a **Bool-valued call expression**, so
`let ok = is_positive(n)` types and executes like any other Bool expression.

1. **Value position is a call.** `is_positive(n)`, `in_range(value, lo, hi)`,
   `divisible_by(x, n)`, `is_empty(s)`, and the rest of
   `syntax.BaseConditionVerbs` type as `Bool` wherever an `Expr` is expected
   (a `let` initializer, a call argument, an operand, the final expression).
   Arity and the declared argument sorts are `E_TYPE`. Labels follow the M24
   rule **positionally**: the label at argument `i` must equal the verb's
   declared parameter name at `i`, exactly as in a citation
   (`is_positive(value: n)` is accepted; `in_range(lo: 0, value: n, hi: 3)` is
   accepted, while `in_range(lo: 0, n, hi: 3)` is `E_NAMED_ARG` because `lo` is
   not position 0's name `value`). The arguments are
   full expressions, so they may evaluate effects, which are recorded
   normally.
2. **One semantics.** The interpreter and the C backend lower a value call
   through the same Base table and the same relation as the citation path:
   `in_range` stays half-open `[lo, hi)`, `expired` stays `now > t`,
   `divisible_by` stays `x % n == 0` with the divisor guard, and the String
   predicates stay byte-level. A cited verb and the same verb in value
   position agree byte for byte.
3. **A declared spelling wins.** A local, `fn`, `foreign`, or type of the same
   name keeps its meaning; the Base table is a fallback, not a reserved
   takeover. A project verb has no runtime definition, so `let x =
   my_verb(n)` remains an unresolved/external call — only Base verbs convert.
4. **Capability methods were already value expressions.** `let r = db.row(1)`,
   `show(db.row(1), out)`, `"${db.count()}"`, and a returned capability call
   bind the interface's declared return type and still record the capability
   effect. M25 pins this behavior across check, run, and C; it adds no new
   capability mechanism. A `Result` is a value and may be passed to a
   dispatch boundary.
5. **Dispatch was statement-only at M25 (superseded by M31).** M25 kept
   `dispatch` a statement and re-scoped the M16-deferred limitation rather than
   lifting it. **M31 closes that limitation**: dispatch is now a body atom in
   value position too, while the statement form and nested-branch trailing
   dispatches are unchanged. The M25 text is retained as history; see M31 for
   the current rule.
6. **Enum field reads are rejected at check time.** A field read on a known
   enum is `E_TYPE` ("`Result` is an enum and has no field `name`") with the
   dispatch repair, closing the `db.row(2).name` check-green/run-red gap. A
   declared struct field read is unchanged; a Base opaque value (a `Row`
   payload, a foreign result) keeps the honest M2 opaque answer.

## M26 the wave-2 fix arc

M26 closes the seams verified by red-team pass 2. It introduces no new surface
syntax; it tightens the rules the existing surface is checked against.

1. **Interface composition is a union of contracts (M18a/M20 refinement).** An
   impl's obligation is the union of every `ensures` declared by any interface
   in the composed closure that declares the method, not the first declaration
   in alphabetical order. The order is child-first, so an interface's meaning
   never depends on its name. Compound M20 laws (`ensures !pred(...)`) are part
   of the union and are discharged per implementor by inlining the method body;
   the authority table used is the project table, so a user interface's law is
   never silently dropped.
2. **Authority impl targets.** A base primitive (`Int`, `String`, `Bool`) may
   implement only a Base value-type interface (`Ordered`). Implementing a
   non-value authority interface with a primitive is `E_INTERFACE` at the
   declaration (M18a rule 4). A child interface may not redeclare an inherited
   method with a different signature; that is `E_INTERFACE` naming both
   interfaces.
3. **Named arguments on user-interface methods.** A label on a user-interface
   method citation is checked against that method's declared parameter names.
   A user declaration takes precedence over a same-named Base method; two user
   interfaces with different parameter names produce an explicit `E_NAMED_ARG`
   ambiguity rather than a silent skip.
4. **Laws enter `belay check`.** A program-scoped `law` is decided by the
   z3-free advisory prover and reported as a `claims` item (`proven`,
   `violated`, or `unproven`). No law is ever silently green; `belay proof`
   remains the enforcing gate.
5. **Arithmetic guards.** Unary negation carries the same int64 range guard as
   binary `+ - *`. `requires n < 0; ensures -n > 0` is UNKNOWN, never PROVEN at
   `INT64_MIN`. A vacuous law is not a proof: `belay proof` exits 3 for it
   unless `--allow-vacuous` is passed.
6. **Dispatch typing.** A dispatch subject's type must equal the partition
   law's quantifier type, and a Base-verb partition member must accept that
   type; a mismatch is `E_DISPATCH` at check time.
7. **The undeclared capability seam is closed.** An unapplied `Capability`-suffixed
   type name that is not declared is `E_UNKNOWN_TYPE` with did-you-mean. The
   gym binds only declared heads (Base-declared heads keep their shipped
   family); the old name-based dispatch of an unchecked head is gone.
8. **Taint and crash enforcement.** `Print` rejects any value carrying tainted
   data through `taintCarrier` (a `taint` field, a nested record, or a `Tainted`
   type argument). A route with no declared return type may not return tainted
   data (`E_TAINT`). Record update re-checks sibling-dependent claims on
   unchanged fields as runtime guards. `NotExpr` field claims are enforced at
   run time, and any recorded obligation whose shape the runtime cannot decide
   fails closed (`E_RUNTIME "field claim not runtime-checkable"`).
9. **Calls and conditions.** `fn`, `route`, and `foreign` calls are arity-checked
   at check time (`E_TYPE`). A `when` or dispatch citing a declared project
   composite — a proof-only `verb` with no runtime definition — is a check-time
   `E_TYPE` ("condition verb `X` has no runtime definition"). `belay migrate`
   therefore cites the executable Base comparison verb for Int comparisons and
   emits the typed REVIEW stub for non-Int comparisons.
10. **Trust binds content.** `.belay-audit` grants require `hash <sha256>`, the
    SHA-256 of the foreign declaration's canonical text. A grant whose hash does
    not match the declaration is denied; auditing one declaration does not trust
    another. `--allow-unaudited-trusted` remains the explicit escape. Since M32
    the sandboxed foreign tier's filesystem is OS-confined by Landlock to the
    scratch directory (the preamble says `fs=landlock (scratch-only)`, or the
    loud cwd-only fallback when the kernel lacks Landlock). The gym's capability
    fs tier is declared-root-confined and openat2-resolved, and the `--fs-real`
    grant is its human anchor.

## M27 typed channels

M27 introduces the first slice of the concurrency substrate: a typed channel and
the capability verbs that operate on it. It adds one applied type head and four
Base capability interfaces; it does not add a scheduler, closures, or `spawn`.

### The type

```ebnf
ChanType := "chan" "<" Type ">"        # `chan[Type]` is accepted and canonicalizes to `<...>`
                                         # bare `chan` only as the creation output
```

`chan<T>` follows the `Result<T, E>` / `List<T>` applied-head pattern. `chan` is
a **known** Base head (registered in `BaseTypeNames`), so its argument is
resolved: `chan<Ghost>` is `E_UNKNOWN_TYPE`. An applied scheme with no
declaration (`Report<Private>`) remains opaque, exactly as before. M36a makes
`Principal` a **known sealed head**; see the M36a section below.

A bare `chan` (no argument) is the **element-unresolved** form a `new` call
returns. It is legal in a signature or a `let` only as that creation output; a
`send` or `recv` on it fails closed with `E_TYPE` and the repair “annotate the
channel: `let ch: chan<Int> = channels.new(8)`”. This is deliberate: element
inference would erase the type that makes the taint sink meaningful.

### The verbs

Four Base capability interfaces ship in the Base position and compose into
`ChanCapability`, which the `demo` world provides:

```belay
interface ChanMake {
  fn new(capacity: Int) -> chan
}
interface ChanSend {
  fn send(ch: chan, value: T) -> Result<Unit, ChanError>
}
interface ChanRecv {
  fn recv(ch: chan) -> Result<T, ChanError>
}
interface ChanClose {
  fn close(ch: chan) -> Result<Unit, ChanError>
}
```

The declared `T` and `chan` are **documentation-shaped**, not enforced: an
`interface` declaration has no type parameters (M20 keeps the interface grammar
fixed), so a truly generic `send(ch: chan<T>, value: T)` cannot be declared.
Instead the checker types the four verbs **structurally** from the receiver's
`chan<Element>` text:

- `send(ch: chan<E>, value: E) -> Result<Unit, ChanError>`
- `recv(ch: chan<E>) -> Result<E, ChanError>`
- `close(ch: chan<E>) -> Result<Unit, ChanError>` (a bare `chan` is also
  closeable: cleanup needs no element)
- `new(capacity: Int) -> chan<E>`

`new` is the **single expected-type-directed exception** in the language: a
capacity cannot determine an element, so the annotation (or the parameter or
return type) supplies `E`. There is no general inference; every other channel
verb reads its element from its channel argument.

The four verbs are intercepted only when the receiver's interface closure
declares a channel interface and the method is one of the four. A user
capability that composes a channel interface keeps declared-signature typing for
its other methods.

### Errors

`ChanError` is a Base enum (reserved, alongside `Result` and `LookupError`):

```belay
enum ChanError {
  closed
  full
  empty
}
```

Channel failures are **values**, not crashes (the M16 error philosophy):

- `send` on a full channel → `Result.err(ChanError.full)`; on a closed channel
  → `Result.err(ChanError.closed)`. A send never silently drops a value.
- `recv` **drains the buffer first**, then reports `Result.err(ChanError.closed)`
  on a closed channel or `Result.err(ChanError.empty)` on a live empty one.
  Draining before reporting closed is the no-lost-messages guarantee: a value
  sent before close is still observable after close.
- `close` is **idempotent** and returns `Result.ok(Unit)`; closing twice is a
  cleanup retry, not a data-loss event. `closed` is observable through
  `send`/`recv`.
- `new(capacity)` with `capacity < 0` is `E_RUNTIME`. `capacity == 0` is the
  **unbuffered rendezvous** from M28a (see the M28a section): send and recv
  suspend the task instead of reporting `full`/`empty`.

### Taint through channels

`send` flow-checks the value against the channel's structural element type by
the M26 rule. A `Tainted<String>` sent into a `chan<String>` is `E_TAINT` at the
capability sink. `chan<Tainted<String>>` is an honest type: a tainted value is
accepted and `recv` returns the `Tainted` wrapper, so sanitizer rules still
apply downstream. Taint is never inferred away by channel creation or use.

### The law

`testdata/chan_roundtrip.belay` carries the M27 contract:

```belay
fn chan_roundtrip(x: Int, cap: Int, channels: ChanCapability) -> Int
  requires smt.ge(cap, 1)
  ensures smt.eq(result, x)
```

It is **PROVEN** by `belay proof`. The channel operations are real (create, send,
recv), but the M27 proof fragment has **no channel theory**: the proof covers
the helper's *value contract*, not “the received value equals the sent value”
derived from delivery semantics. FIFO ordering and the `full`/`empty`/`closed`
outcomes are pinned by the interpreter tests. This is stated in the fixture and
the README rather than dressed up as a delivery proof; the channel-aware VC is
deferred, now with a declared axiom list (M28a).

### The three deliberate v1 constraints

1. **Spawn was deferred at M27.** The task substrate landed in M28a
   (`spawn`/`poll`, unbuffered rendezvous); a buffered channel is still a
   sequential FIFO whose `full`/`empty` outcomes are values.
2. **C is boundary-rejected.** `belay build` returns `E_BUILD` “channels are
   interpreter-only at M27” rather than emitting C with different semantics.
   The differential harness therefore carries no channel fixtures (there is no
   second implementation to compare against).
3. **An explicit `chan<E>` annotation is required at creation.** `new` returns a
   bare `chan`; a `send`/`recv` on it is `E_TYPE` with the annotate repair. The
   type system refuses to infer the element, which keeps the taint sink exact.

## M28a deterministic concurrency

M28a adds the scheduler that makes the M27 substrate concurrent. The model is
deliberately single-threaded and deterministic: the same program and seed
produce the same execution, byte for byte. Real threads and an OS-backed
production world are deferred to M28b.

### The types

```ebnf
TaskType     := "task"                  # opaque handle returned by `spawn`
TaskStatus   := "TaskStatus"            # Base enum, below
```

`task` and `TaskStatus` are Base type names (reserved). `TaskStatus` is a Base
enum:

```belay
enum TaskStatus {
  running
  ok
  crashed(reason: String)
}
```

A task does **not** carry a payload in its status. A task that computes a value
communicates it over a channel; the status is the lifecycle, the channel is the
payload. That keeps the status monomorphic and the data path explicit.

### The verbs

```belay
interface Spawn {
  fn spawn(name: String) -> task            # documentation-shaped: args are structural
  fn poll(t: task) -> TaskStatus
}
```

`SpawnCapability` names the capability and the `demo` world provides it.

`spawn` is the **second structurally-typed verb family** (the channel verbs are
the first), for the same reason: `InterfaceDecl` has no type parameters, so a
variadic forward to an arbitrary task signature cannot be declared. The checker
resolves the **string literal** name to a same-file `fn` and types the remaining
arguments positionally against that fn's declared parameter types (see
`check.checkSpawnMethod`). This is an S2 dispatch: the literal's *content*
is resolved and type-checked, not trusted by spelling. A computed name, an
unknown name, a route, a generic task, or a cross-file task is `E_TYPE`; there
is no dynamic spawn in v1 (no fn values exist).

Because a task receives ordinary typed arguments, it can receive a
`ChanCapability` or a `chan<Int>` — which is how a task gets a channel without
global state:

```belay
fn producer(channels: ChanCapability, ch: chan<Int>, n: Int) -> Unit
{
  let s: Result<Unit, ChanError> = channels.send(ch, n)
}

fn main(channels: ChanCapability, spawner: SpawnCapability) -> Result<Int, ChanError>
{
  let ch: chan<Int> = channels.new(0)
  let t: task = spawner.spawn("producer", channels, ch, 42)
  channels.recv(ch)
}
```

Arity and each argument's type are checked against `producer`'s declaration, so
taint is preserved at the task boundary: a `Tainted<String>` argument cannot be
laundered through a task's clean parameter, and a task declared to take
`Tainted<String>` is honest.

### The scheduler model

Four rules define the execution, and all four are documented in
`interp/sched.go`:

1. **Run to completion, except at a rendezvous.** A started task runs until it
   returns, fails, or blocks on an **unbuffered** channel operation. It is never
   preempted at an arbitrary step, so its effects between blocking points are
   atomic with respect to other tasks.
2. **The pump.** A blocked task keeps its Go call stack and runs ready tasks
   until its rendezvous can complete; suspension is that nesting, not a saved
   continuation. Nested blocking nests pumps, bounded by the call-depth guard.
3. **The seeded pick.** `spawn` appends to a FIFO ready queue and does not
   preempt. With one ready task the scheduler takes it; with several it draws an
   index from a scheduler stream seeded from the run seed. That stream is
   **separate** from `random`, so scheduling never perturbs `random` and vice
   versa. Pick order is the model's only seeded choice: same program + seed is
   identical; different seeds may interleave differently.
4. **The drain.** After the main task returns, the run runs every ready task to
   completion before reporting the main task's value.

`poll(t)` is both the lifecycle read and the deterministic **join**: it runs
ready tasks until the target settles, then reports `TaskStatus`. A task cannot
poll itself (that join never terminates).

### A crash is a value; a hidden crash is not

A failure inside a spawned task is `TaskStatus.crashed(reason)` — data the
poller observes, never interpreter death (S1). Reporting a terminal status
marks the crash observed. At the end of the run, a crashed task that was **never
polled** fails the run closed with `E_RUNTIME` naming the task and its reason:
a crash is a value, but a value nobody looked at is a lost failure. An `ok`
task needs no observation.

A run with no ready task and everything blocked is `E_DEADLOCK` (a new code),
not a hang. Fuel is shared: ticks are charged across tasks, and exhaustion is a
run failure (`E_FUEL`), not a task crash value.

### Unbuffered rendezvous (capacity 0)

`channels.new(0)` is legal. On an unbuffered channel:

- `send` hands the value to a parked receiver if one is waiting; otherwise it
  **parks** the sender and pumps until a receiver takes the value.
- `recv` takes the oldest parked sender's value if one is waiting; otherwise it
  **parks** the receiver and pumps until a send arrives.
- Waiters are FIFO per channel and direction. A parked task **resumes after the
  pump that satisfied it unwinds**, i.e. after the satisfying task finishes or
  blocks; the resume order is therefore fully determined.
- `close` wakes every parked waiter with `ChanError.closed` (a send never
  silently loses its value: the sender is told), and is idempotent.
- A rendezvous that can never complete is `E_DEADLOCK`.

Buffered channels (capacity ≥ 1) keep M27's semantics exactly: `full` and
`empty` are results, and no task parks.

### The channel ordering axiom (declared, not yet encoded)

The decided add is a channel-aware proof: a channel is an abstract sequence,
and delivery obeys these **declared axioms**:

1. **Send appends.** A send on a live channel appends its value to the
   channel's abstract sequence.
2. **Recv pops the head.** A recv removes and returns the sequence's head.
3. **No lost messages.** A value delivered to a channel is either received or
   the send reports an error; it is never silently dropped.

**Decision: deferred, honestly.** The existing SMT fragment translates *claim
expressions*; it does not symbolically execute a body's effects, and it has no
sequence theory. Deriving `recv(send(x)) == x` would need both (body-state
reasoning plus a sequence encoding), which is more than this landing's budget.
So `chan_roundtrip` stays PROVEN as a **value contract**, and the axioms above
are pinned by the interpreter tests rather than by the solver. The value
contract is not weakened; the delivery claim is simply not overclaimed.

### What is real, what is deferred

Real: the types, the verbs, the checker's structural typing, the scheduler, the
rendezvous, `E_DEADLOCK`, the fail-closed crash audit, the shared fuel, and the
`chan_roundtrip` value proof. Deferred: real threads; **M28b** lands the
real-fs tier (declared-root confinement and the `--fs-real` grant). `belay
build` refuses task programs with `E_BUILD` ("tasks are interpreter-only at
M28a"), exactly as it refuses channel programs.

## M28b real-fs worlds: declared roots

M28b adds the first **real-filesystem tier**. The virtual scratch filesystem
stays the default, byte for byte: a program that never declares a root, or runs
without the grant, behaves exactly as at M28a. A world that declares roots is
runtime-backed by the same gym, and the run may be granted real host I/O —
confined, structurally, to those roots.

### The declaration

```ebnf
WorldEntry := "capability" NAME ":" NAME ("," NAME)*
            | "fs_root" ":" STRING
```

```belay
world local {
  fs_root: "./data"
  fs_root: "../fixtures"
  capability FsCapability: FsRead, FsWrite
  capability PrintCapability: Print
}
```

Roots are **content-checked at load** (S2): each declaration is resolved
relative to the source file's directory, symlink-resolved, and must name an
existing directory. Duplicates collapse in declaration order. A bad root is
`E_WORLD`, in both tiers — the declaration is a claim about the deployment, not
a comment. The first surviving root is the **primary** root.

### The real/sandbox split

- **Sandbox (default).** `belay run --world local prog.belay` uses the virtual
  scratch filesystem. Roots are still resolved and checked, but nothing on the
  host is read or written. This is the tier a test suite or a CI job uses.
- **Real (`--fs-real`).** `belay run --world local --fs-real prog.belay` is the
  human grant: the same fs verbs now hit the host filesystem, confined to the
  declared roots. The flag is the grant and the roots are the content anchor;
  there is no self-service widening from source. `--fs-real` without a
  root-declaring world is `E_WORLD` before the body runs.

The same program produces the same value shapes in both tiers, which is what
makes the sandbox a faithful rehearsal.

### Structural confinement

Path resolution is the boundary, not a cwd:

1. A **relative** path resolves against the primary root, and the cleaned result
   must stay inside it. `..` traversal that would leave the root is denied.
2. An **absolute** path already inside a declared root is used as the host path
   (`absolute-in-root works`).
3. Any other **absolute** path is the sandbox's virtual `/...` path and is
   rebased into the primary root: `/notes/report.txt` means
   `<primary>/notes/report.txt`, and `/etc/passwd` means
   `<primary>/etc/passwd`. It can never name the host's `/etc/passwd`.
4. **Symlinks are resolved** and the resolved target must stay inside a declared
   root. A link inside a root that points outside is a denial, not a door.
   Writes resolve the deepest existing ancestor before creating missing parent
   directories, then re-check the parent, so a symlink cannot be used to escape
   during `MkdirAll`.

This closes the absolute-path hole for capability fs I/O: an absolute path is
either inside a declared root or is interpreted as a virtual path inside one.
Nothing a program spells reaches outside the declaration.

The foreign harness is a **separate** boundary and is unchanged: its sandboxed
tier still confines only the working directory, and an absolute path in a
foreign remains unconfined (see the M26 honesty note). M28b closes the
interpreter's fs tier; it does not claim the foreign tier is hermetic. The
confinement checks are also resolution-time, not race-proof: the gym is a
single-process interpreter and the roots are a reviewed deployment declaration,
not a kernel sandbox.

### Failure model

The M16/M22 value/diagnostic split applies:

- `fs.read` on a confined or missing path is
  `Result.err(LookupError.missing)` — a lookup value.
- `fs.exists` is `false`; `fs.list` is the empty list.
- `fs.write` and `fs.delete` return no `Result`, so a denied path is
  `E_FS_CONFINE` — a distinct program-visible authority diagnostic, not an
  `E_RUNTIME` law violation. A missing in-root delete stays `E_RUNTIME`, like
  the sandbox's "no such file".

`belay build` refuses any program that declares an `fs_root` world with
`E_BUILD` ("real-fs worlds are interpreter-only at M28b"): the C runtime's fs is
not root-confined, so emitting it would widen the program's authority.

### What is real, what is deferred

Real: the declaration syntax, load-time content checking, the primary-root
model, the real/sandbox split, structural path confinement (absolute, relative,
`..`, symlinks), the value/`E_FS_CONFINE` split, and the sandbox-parity tests.
Deferred: multiple-root search semantics beyond "primary + host-absolute" (the
first root owns relative paths), race-proof enforcement, and an OS sandbox.
M29 lands `belay test`; see the next section.

## M29 `belay test`

```ebnf
TestCommand := "test" ["--seed" INT] ["--corpus" PATH] [FILE ...]
Sidecar     := "{" "tool" ":" ("check" | "proof" | "run")
               "," "expect" ":" ("ok" | DIAG_CODE)
               ["," "world" ":" STRING] "}"
TestRecord  := "{" "name" ":" STRING "," "kind" ":" KIND
               "," "verdict" ":" VERDICT ["," "reason" ":" STRING] "}"
KIND        := "law" | "claim" | "corpus"
VERDICT     := "pass" | "fail" | "sampled" | "unproven" | "unsampleable"
Summary     := "{" "seed" ":" INT "," "tests" ":" "[" TestRecord* "]"
               "," "counts" ":" Counts "}"
Counts      := "{" "pass" ":" INT "," "fail" ":" INT
               "," "sampled" ":" INT
               "," "unproven" ":" INT "," "unsampleable" ":" INT
               "," "total" ":" INT "}"
```

1. **Laws are executed, not read.** For every central `law`, the runner binds
   each quantifier to a concrete `Int` from a fixed domain: `-2..2` plus
   `INT64_MIN`, `INT64_MIN+1`, `INT64_MAX-1`, `INT64_MAX`. It evaluates every
   claim with the interpreter's runtime claim evaluator (arithmetic `+ - *`,
   comparisons, `and`/`or`/`implies`, `not`). A sample that falsifies a claim is
   a genuine counterexample and the record is `fail` with the sample in the
   reason.
2. **Sampling is bounded, deterministic, boundary-inclusive — and not a
   proof.** With several quantifiers the full Cartesian product is used when it
   fits the 256-sample budget; beyond that the runner keeps a one-variable
   boundary sweep (the other variables at zero) and fills the rest from a
   stream seeded by `--seed`. The default seed is the fixed value `1`, so CI is
   reproducible. A passing sample is recorded `sampled` (M29 called it `pass`;
   M30 renamed it so evidence never looks like a decision) with reason text
   saying it is evidence, not proof. The enforcing gate remains `belay proof`.
3. **Unsampleable is an outcome.** A law whose quantifier is not `Int`
   (`String`, `Route<StudentData>`, `AuditEvent`, ...) or whose claim calls a
   predicate (a citation such as `divisible_by` or
   `requires_identity_binding`) is recorded `unsampleable` with the reason. It
   is never silently skipped or counted as a pass (S1).
4. **Contract claims reuse `check`.** The z3-free prover's `ensures` and law
   records become `claim` tests: `proven` -> `pass`, `violated` -> `fail`,
   `unproven` -> `unproven` (non-fatal). This mirrors the existing boundary:
   `belay check` teaches, `belay proof` enforces.
5. **The corpus expectation is content, not a name (S2).** Every
   `testdata/redteam/name.belay` has a sidecar `name.belay.expect`:
   `{"tool": "check|proof|run", "expect": "ok|E_CODE"}`. The runner executes
   that gate in-process, extracts the first diagnostic code from stderr, and
   compares. `ok` means exit 0; `E_CODE` means nonzero with that first code.
   A missing sidecar, an undecodable sidecar, an empty `expect`, and an orphaned
   sidecar (no matching fixture) are all `fail` records.
   **A directory fixture is one project (MF-4).** A directory containing `src/`
   is executed once over its whole source list (an explicit `sources` manifest
   when present, else the immediately contained `src/*.belay` files, sorted),
   and its door sidecars are the root `*.expect` files (`check.expect`,
   `run.expect`, ...) in the same records-with-`tool` shape. The record name is
   the sidecar's path relative to the corpus root (`mf_cross_call/check.expect`),
   so a project's several doors stay distinct. A project with no root sidecar or
   an unreadable source list is an explicit `fail`; nested sources never become
   independent fixtures.
   **`world` (M40) is an optional capability world** for the gate, defaulting
   to `demo` exactly as the CLI does: `{"tool": "check", "expect": "E_UNKNOWN",
   "world": "local"}` runs `belay check --world local <fixture>`. A fixture that
   declares its own project world (and names capabilities that world provides)
   must select it here, because the default `demo` world rejects such a
   signature with `E_WORLD`. Redeclaring `world demo` inside the fixture is not
   the fix: a duplicate world is `E_COLLISION` (M34). `world` applies to
   `check` and `run`; `proof` is world-independent and ignores it. The fixture
   itself never needs to change, so the same bytes can pin the verdict in more
   than one world.
6. **`run` entries are determinism tests.** A corpus `run` entry executes twice
   at the pinned seed; differing output, diagnostics, or exit code fails the
   record. This is how M28a's scheduler is pinned from the CLI
   (`control_concurrent_determinism.belay`).
7. **Exit codes.** `belay test` writes one JSON summary to stdout. Exit `0`
   means no record has verdict `fail`; exit `1` means at least one does.
   `pass`, `sampled`, `unproven`, and `unsampleable` do not fail, but only
   `pass` is a decided success: `sampled` is evidence and never satisfies an
   all-`pass` bar (M30). `unproven` and `unsampleable` are explicit statements
   of what was not decided.
8. **Selection.** Named files contribute law and claim tests. With no files,
   the runner uses the default corpus `testdata/redteam`. With files, the
   corpus is included only when `--corpus` is given explicitly.
9. **Generation pass.** The committed sidecars were produced by
   `BELAY_UPDATE_EXPECT=1 go test ./cmd/belay -run TestTestCorpusExpectations`:
   the human-chosen `tool` is preserved and only `expect` is refreshed from
   actual behavior. Generation surfaced a real divergence: `belay check`
   rejects `w2_h01_control_no_impl.belay` with `E_NO_CAP` while `belay run`
   exits 0, because `run` does not consume same-file call-requirement
   obligations. The corpus pins the `check` verdict; the divergence is recorded
   and left for a later hardening pass.

## M30 the wave-3 fix arc: one gate, three doors

```ebnf
AuditFile   := "trusted" NAME "hash" SHA256        # one unique line per NAME
SourceGrant := ".belay-audit"                       # grant transport, ABOVE the source
```

1. **One obligation surface, three doors.** `belay check`, `belay run`, and
   `belay test` consume the same project gate. The gate is the project loader
   (declaration collisions, GET-safety, duplicate impls, reserved/duplicate
   worlds, cross-file capability requirements and call obligations) plus the
   z3-free contract audit. A program the gate rejects exits 2 at `check` and at
   `run` **before** `LoadInWorld` (it never executes) and fails at `test`.
   `belay test` no longer uses a weaker single-file checker configuration.
2. **Every declaration kind is audited.** `fn`, `route`, `impl`, `interface`,
   and `law` contracts all reach the z3-free prover. An impl's obligation is
   the M26 union of the interface method's contracts and the impl's own,
   audited with the impl body in scope: when the return is cheaply decidable
   (a literal or simple expression), `result` binds to it, so
   `impl Guard for Counter { fn count() -> Int { 5 } }` against
   `ensures is_at_least(result, 10)` is refuted at `check`.
3. **Spawn is a call edge.** `spawn("task", args...)` records the named task's
   `requires` as a call obligation at the spawn site (the task-name literal is
   skipped by an argument offset). Spawning cannot bypass a precondition that a
   direct call would have to discharge.
4. **Contract operands resolve.** The cited WORD is exact-match checked (M23);
   the OPERANDS now resolve against the enclosing declaration's parameters, its
   body `let` locals, and `result`. An unbound head is `E_UNMATCHED_WORD` with
   did-you-mean. For a dotted operand the HEAD is the binding
   (`r.balance` binds through `r`). `belay migrate` emits the proposed verb's
   guard in the sanitized parameter spelling (`is_less_than(r_balance, n)`)
   while the call site keeps the path (`when is_less_than(r.balance, n)`).
5. **M22 refined: undecided teaches, refuted rejects.** The z3-free prover
   still records every obligation with verdict `proven | violated | unproven`.
   `unproven` is advisory and non-fatal (the fast gate teaches).
   `violated` is a REFUTATION and an `E_COUNTEREXAMPLE` error in `check`,
   `run`, and `test`. A decided counterexample is never green.
6. **The canonical grant root.** `.belay-audit` is grant transport (the grant is
   system-signed, and the file never confers authority by itself). It resolves
   UPWARD from the source file, bounded by the repository root (the nearest
   `.git`): the **nearest** `.belay-audit` inside that boundary is canonical,
   and the source's own directory is a candidate only when it is the repository
   root. A `.belay-audit` **above** the repository root is outside the trust
   root and grants nothing. A source with **no** `.git` ancestor is refused
   outright (`NoRepo`, the shared no-root hint): walking higher would only
   reach agent-writable territory. A `.belay-audit` in the source's own
   directory (when that is not the repository root) is agent-writable
   territory and is refused unless `--allow-unaudited-trusted` is passed.
   `check`, `proof`, `run`, `test`, and `build` share the resolver, so the
   verdict on identical bytes cannot depend on the caller's working directory.
   A NAME granted on more than one line grants nothing and is an explicit
   `E_FOREIGN` ambiguity: the human line must be unique (S1). The
   content-hash pin still binds the audited declaration (M26).
7. **Named-argument precedence.** A user interface method declaration takes
   precedence over a same-named Base condition verb, so a citation label is
   checked against the user's declared parameter names rather than silently
   passing against the Base verb's.
8. **The `sampled` verdict.** A law that holds on every bounded concrete sample
   is `sampled`, a distinct count from `pass`. It is non-fatal but it is
   evidence, not a decision, so a sampled-only law never satisfies an all-pass
   CI bar. A named file with no law and no contract claim records
   `unsampleable` ("no laws or contract claims were selected"), never a
   synthetic `pass`.
9. **Corpus discovery is recursive.** `belay test --corpus DIR` walks
   subdirectories. A nested fixture is executed; a nested missing sidecar or an
   orphaned sidecar is an explicit `fail` at any depth, never a silent skip.
   A subdirectory containing `src/` is a project fixture (rule 5): the walk
   stops there, its sources are one project, and its root sidecars are the
   doors. This is how a multi-file project joins the corpus without its files
   being mistaken for N one-file fixtures.
10. **Three doors agree.** The wave-3 family (`testdata/redteam/w3_*`) rejects
    identically at every door: `check` exit 2 with the code, `run` exit 2
    before executing, `test` exit 1. Positive controls (`w3_impl_provable`, a
    correctly migrated `w3_mig_dotted`) pass `check` and `test`, so the gate
    does not over-reject.

## M31 the ergonomic slice

M31 acts on the session-74 retrospective (the first evidence base for
"ergonomics are agent-relative"). It adds the one highly-requested expression
form and a teaching bundle. No existing program changes meaning.

```ebnf
Atom         := ... | DispatchExpr | bool          # M31 additions
DispatchExpr := DispatchStmt                       # value position
bool         := "true" | "false"                   # reserved atoms
Body         := Stmt* (Expr | WhenExpr | DispatchExpr)?
```

Rules:

1. **Dispatch is an atom in expression position.** `let x = dispatch s on P
   { ... }`, a call argument, a parenthesized `(dispatch ...)`, and a
   top-level trailing dispatch all yield the taken branch's value. The
   partition/enum exhaustiveness check is identical in both positions and is
   never skipped in value position.
2. **Branch-type agreement.** In value mode every case body must agree on a
   type (the ordinary branch join). A disagreement is `E_TYPE` naming both
   branches; an effect-only branch yields Unit, so an all-effects dispatch is a
   legal Unit value. This is how handlers stop needing sentinel returns.
3. **The statement form is unchanged.** A `dispatch` in statement position
   still discards branch values (mixed effect/value cases are legal there). A
   dispatch that ends a **nested** branch stays a statement, so every pre-M31
   program means what it meant. Only a top-level trailing dispatch became the
   body's value.
4. **Interpolation restriction.** A dispatch inside a single-line `${...}`
   hole is `E_PARSE` — its canonical form is a multi-line block and cannot
   round-trip inside a string literal. The hint is the reviewed path:
   "bind it first: `let x = dispatch ...`", then interpolate `$x`.
5. **Tick parity.** Value-position dispatch charges two steps (the expression
   node plus the dispatch) and the statement form one, in both the interpreter
   and the C backend. `TestDispatchExpressionTickParity` pins the counts and
   their source positions.
6. **Body-aware proving at check.** The z3-free prover binds `result` to the
   declared body's value for `fn` and `route` (impl methods already did). A
   reflexive comparison over the SAME linear term is decided even when the term
   can wrap at int64 (both sides are the same deterministic computation), so
   `ensures smt.eq(result, n)` with body `n` is PROVEN at `check`; genuinely
   unbounded or non-identical terms remain honestly `unproven`.
7. **Proving-context hint.** A construction-site field claim that records a
   required runtime check carries a `hint` in the INFO `field_checks` record:
   "this claim is a runtime guard; it is provable inside a `when` branch that
   establishes it (and by the caller's `requires`)".
8. **Opaque vocabulary is opaque by design.** `E_UNKNOWN` for an intentionally
   opaque verb citation says "this claim is opaque by design; `belay proof`
   will not decide it" and never suggests rewriting the claim. `VC.OpaqueCitation`
   marks the cited-seam case; an untranslatable claim keeps the generic hint.
9. **Citation-only `when` conditions teach the naming repair.** `when a < b`
   stays `E_PARSE` but its hints include "name the predicate so it can be
   reviewed: `let a_first = a < b`".
10. **Bool literals.** `true` and `false` are reserved words and body atoms
    with real Bool values; `fn f() -> Bool { true }` checks green, renders as
    its source spelling, and interpolates as `true`/`false`.
11. **Unit bodies and the honesty check.** A body whose final statement is an
    effect — a bare call, or a trailing `when` with no `else` — yields Unit
    implicitly; no sentinel return is needed. The checker requires the declared
    return type to accept Unit: a non-Unit declared return with no result is
    `E_TYPE` "got `Unit`, want `T`", closing the pre-M31 check-green/run-red
    hole (`fn f() -> Int {}`). A body ending in a `let` still needs a return
    expression.

**Real vs deferred.** Real: the value form in both runtimes, branch agreement,
tick parity, the body-aware decision, the four teaching diagnostics, Bool
literals, and Unit bodies with the honesty check. Deferred: `?` (still pending
gym data), a single-line dispatch rendering for interpolation holes (the
restriction is the reviewed path), and onboarding-oriented work beyond the
language surface.

## M32 OS-level confinement: Landlock foreigns and openat2 real fs

M32 replaces two honest limits with kernel enforcement. It adds no language
syntax; it changes what the two host-facing tiers actually guarantee and what
the audit preamble may claim.

### The foreign tier: Landlock, applied by a re-exec shim

The sandboxed foreign tier already removed the network (`unshare -r -n`). Since
M32 it also confines the filesystem with a Landlock ruleset (Linux 5.13+).

- **The ruleset.** Handled access includes the filesystem rights the kernel ABI
  supports (execute, read/write file, read dir, remove, make, refer, truncate).
  Granted: every handled right beneath the call's fresh scratch directory;
  read+execute the foreign binary; read/execute the system runtime — `/usr`,
  `/bin`, `/sbin`, `/lib*`, `/etc/ld.so.{cache,conf}`, `/etc/ld.so.conf.d`,
  `/etc/localtime`, the public TLS trust dirs, and `/dev/{null,urandom,random,zero}`.
  `/etc` as a tree is deliberately **not** granted. A hostile foreign reading
  `cat /etc/hostname` or an absolute secret under `/tmp` gets EACCES.
- **The shim, not the parent.** Landlock restrictions are irreversible and
  thread-scoped. The interpreter is long-lived: restricting the parent would
  forfeit the interpreter's own host I/O for the rest of the run, including the
  next foreign call's scratch setup. The harness therefore re-execs the
  interpreter binary with the hidden `__belay-fs-sandbox` argument; that fresh
  process creates the ruleset, sets `no_new_privs`, calls
  `landlock_restrict_self`, and then `exec`s the foreign from the restricted
  thread. The restriction inherits across that exec (and across the earlier
  `unshare` exec). The parent is untouched; the child is confined. The docs say
  this explicitly because "the parent self-restricts" is the usual Landlock
  pattern and this implementation deliberately does not do it.
- **The guarantee.** After the shim applies the ruleset, the shim and every
  process it execs may read/write only beneath the scratch dir, read/execute
  the foreign binary, and read/execute the listed runtime; every other path is
  denied by the kernel. The preamble line is `fs=landlock (scratch-only)`.
- **Fallback.** A kernel without Landlock (pre-5.13, disabled, or an
  architecture whose syscall numbers the runtime does not pin) keeps the
  M31 behavior: out of process, scratch cwd, no OS filesystem boundary. The
  preamble then says `fs=cwd-only` and appends the loud
  `harness: fs confinement: cwd-only (landlock unavailable)`. The harness never
  prints `fs=landlock` unless the ruleset was applied. `--no-enforce` disables
  both dimensions and says so.

### The real-fs tier: openat2 RESOLVE_IN_ROOT and the inode boundary

M28b's `confineRealPath` checks remain the first line (they produce the
diagnostics and keep path mapping deterministic). M32 adds the OS layer:

- **Every open goes through `openat2`** (Linux 5.6+) relative to a declared
  root directory fd, with `RESOLVE_IN_ROOT | RESOLVE_NO_MAGICLINKS`. `..` is
  clamped at the root, absolute symlinks are reinterpreted inside it, symlink
  loops cannot leave, and `/proc`-style magic links are refused. Resolution
  races therefore cannot escape even though the user-space checks are not
  race-proof on their own.
- **Hard links fail closed: `st_nlink > 1`.** openat2 confines paths, not
  inodes. An in-root name hard-linked to an out-of-root inode is
  indistinguishable by path resolution. After every open, `fstat` rejects a
  multiply-linked regular file with `E_FS_CONFINE`. This also rejects a
  legitimately in-root hard link; that conservatism is the precise guarantee —
  the runtime cannot prove where the other names are, so it does not open the
  file. The **write path opens without `O_TRUNC`** and truncates only after the
  check, so a denied write cannot destroy outside content.
- **Special nodes fail closed.** A FIFO can block a read forever outside the
  fuel budget; sockets and device nodes act outside the filesystem abstraction.
  The runtime classifies the node with `O_PATH` (no I/O, so a FIFO cannot
  block) and returns `E_FS_CONFINE` naming the node type. Opens use
  `O_NONBLOCK` so a race that lands on a FIFO still cannot wedge the call.
  Deletion is allowed (unlinking a planted special node or one hard-link name
  is safe); it unlinks through an openat2-resolved parent.
- **Fallback.** Without openat2 the user-space checks and the
  special-node/hard-link post-checks still run; only race-proof resolution is
  lost. The docs state that rather than implying parity.

### Diagnostics and tests

The read/write asymmetry is unchanged: a missing or lexically confined lookup
is a value (`Result.err(LookupError.missing)`, `false`, `[]`), while an
authority denial — including a FIFO, device, socket, or hard link — is
`E_FS_CONFINE`. `errors.ConfinedBy` carries the reason clause
("a FIFO cannot be confined", "a multiply-linked file cannot be confined to the
root") so the diagnostic names the actual boundary. Regressions pin the w3-01
hostile-foreign absolute read (secret absent, scratch read/write still works,
preamble states the tier), the w3-02 hard-link read/write (outside content
untouched), the non-blocking FIFO denial, and the cwd-only fallback preamble.

**Real vs deferred.** Real: the Landlock shim and both preamble tiers, openat2
resolution with `RESOLVE_IN_ROOT`, hard-link and special-node denial, and the
degraded fallbacks. Deferred: a per-endpoint net grant (M5a's coarsening still
stands) and a virtual-tree view of the scratch dir for portable foreign paths.

## M33 the work list and caller-context proofs

M33 makes the agent loop's contract explicit: the fast gate emits a named
obligations list, construction claims discharge from the caller's proof context,
and diagnostics carry stable IDs (batch 3). This section records the language
rules; the artifact shapes are in the README.

### The obligations list (batch 1)

`belay check --obligations` writes `obligations.json`: every claim the z3-free
gate did not decide, plus every recorded runtime field guard. Each item is
`{surface, kind, claim, reason, what_would_decide_it}` with `kind` one of
`contract`, `law`, or `field-claim-guard`. Proven claims are omitted; a decided
violation is a diagnostic (exit 2), not a work item. The exit code is unchanged
— the list is a work list, not a verdict.

### The discharge rule (batch 2)

**A field claim is proven at the construction site when the caller's context
establishes it; a runtime guard is the honest fallback.** The prover's context
at a construction is, in this order:

1. the enclosing declaration's `requires` clauses, bound to its parameters (an
   impl method assumes the union of the interface method's and its own
   requires, M26 rule 1); a precondition is a caller-guaranteed fact, so the
   callee may assume it — the Dafny well-formedness model;
2. the active `when` / `dispatch` branch conditions on the path (M9a/M14a);
3. inlined `let` terms and the invariants of fields read on the way.

If the context decides the claim true, no runtime check is recorded:

```belay
type Account {
  owner: String
  balance: Int where balance >= 0
}

fn open_account(owner: String, deposit: Int) -> Account
  requires smt.ge(deposit, 0)
{
  Account(owner: owner, balance: deposit)   # balance >= 0 PROVEN; no guard
}
```

The rule adds assumptions to the prover, so it can change a verdict in **both**
directions: an unproven claim can become proven (the intended discharge), and a
claim that was only unprovable can become **provably false** once a precondition
supplies the missing fact (`E_CLAIM`). It never weakens a claim that was already
proven. The M33 wording "never changes a prior verdict in the other direction"
described only the softening half; M34 makes the soundness precondition explicit
(see below).

A precondition that does not establish the claim leaves the guard exactly as
before:

```belay
fn open(deposit: Int) -> Deposit
  requires is_positive(deposit)
{
  Deposit(balance: deposit)   # claim balance >= 10 is still unproven -> guard
}
```

When the context proves the negation, the construction is `E_CLAIM` as before.
The M31 guard hint ("provable inside a `when` branch … and by the caller's
`requires`") remains attached to every unprovable construction: it names the
two doors M33 now walks automatically.

### Stable diagnostic IDs and the telemetry note (batch 3)

Every diagnostic JSON object carries an `id`: the stable code plus a per-code
ordinal in surface order (`E_TAINT-1`, `E_TYPE-2`). The assignment is
deterministic for a given program and gate; the ordinal counts per code, so a
log groups by kind without parsing prose and a line joins its diagnostic.

`belay check --diag-log FILE` appends `{id, code, surface}` per diagnostic to a
JSONL file. It is off by default, local-only, and append-only. The compiler's
telemetry responsibility stops at the ID: the agent loop records the next
action and whether it recovered without re-asking, on its own machine. Sharing
is opt-in, never automatic — automatic telemetry would be the surveillance the
language's authority model exists to prevent.

## M34 the discharge rule is enforced at every call site

**Door accounting (M41).** The "exit 2" shorthand in this section is the gate
doors' verdict (`check`, `run`, and `build`); `proof` reports an undecided
obligation as exit 3 (unknown/vacuous), and an unproven `test` record is
non-fatal. The class × door × exit matrix in the design note (section
`### The class × door × exit matrix`, session 93) is the per-door authority;
this section's shorthand is corrected there.

M33's caller-context discharge assumes a `requires` clause because the caller
establishes it. That is the Dafny well-formedness model only if callers are
actually verified. M34 closes the two places where they were not:

1. **Dotted calls carry obligations.** A capability/interface method call
   (`src.fetch(-5)`) used to be skipped by the call-obligation pass
   (`callVCsMode` ignored any callee containing `.`). The checker now records
   the authority head and method (`Call.MethodHead`/`Call.Method`), and the
   obligation pass resolves the declared method through the authority table,
   binding the actual arguments to its declared parameters exactly as for a bare
   call. A method that declares no `requires` (Print, Random, the channel verbs)
   produces no obligation, so the fix cannot over-reject.
2. **The discharge has an enforcement precondition.** A function whose field
   claim was proven *only* because of `requires` is marked
   `RequiresDischarge` (decided with and without the preconditions, so a claim
   provable from branch conditions alone is not marked). Every call site of such
   a function must **PROVE** the requirement:
   - a definite violation is `E_COUNTEREXAMPLE` (unchanged);
   - an **undecided** obligation is now an error at the gate doors too
     (`E_UNKNOWN`, exit 2) with M34 teaching hints; `proof` reports it as
     unknown (exit 3) rather than a pass. This is the deliberate deviation from
     "check surfaces only definite violations". The alternative — admitting the
     undecided call and running with the guard removed — is precisely the
     wave-5 critical
     (`balance: -2` through a green pipeline). An invariant is either proven or
     enforced, never assumed on an unproven promise.

```belay
fn open_account(owner: String, deposit: Int) -> Account
  requires smt.ge(deposit, 0)
{
  Account(owner: owner, balance: deposit)   # guard omitted: M33 discharge
}

fn main(out: PrintCapability, dice: RandomCapability) -> Int {
  let d = dice.int(2) - 3                   # opaque: d is not provably >= 0
  let a = open_account("ada", d)            # E_UNKNOWN: the guard was
  ...                                       # discharged, so d must be proven
}
```

The gate rejects this program at `check` **and** `run` (both exit 2); it never
executes with a violated invariant. A caller that passes a provable value
(`open_account("ada", 5)`) stays green and the guard stays omitted.

3. **No nil-set asymmetry.** The interpreter's obligation set is always
   materialized: an empty, non-nil set means the checker decided no guards are
   needed and the runtime inserts none (parity with `check`). `nil` is reserved
   for direct interpreter use with no checker summary, where every claim-bearing
   construction guards. Before M34 an empty checker result collapsed to `nil`,
   so `run` guarded every discharged claim — the check-green/run-red divergence
   S2 found. check and run now agree on discharged constructions in both
   directions.

**Scope (honest interim).** `RequiresDischarge` is a per-function boolean, not
a per-call-site reachability proof: if a function drops any guard on a
precondition, every undecided call requirement to it is rejected. This is
conservative (it may reject a caller whose argument is true but unprovable) and
deliberately so. Full call-site-sensitive discharge — keep the guard for the
unproven sites and omit it for the proven ones — is the natural next increment;
it needs per-call metadata that the M34 hot-fix does not add.

**M40 batch 3 — the obligation union and the order-independent marker.** M34
asked the right question but answered it with too little of the program. Two
order dependencies remained. First, a dotted call's obligation
came only from the interface's `requires`, so an impl that promised MORE than
its interface was invisible at every call site. Second, `RequiresDischargeFor`
returned the FIRST matching impl summary, so a guard-dropping implementor
declared after a plain sibling was masked. Batch 3 fixes both:

- The call obligation is the **union** of the authority head's interface
  `requires` and EVERY explicit implementor's `requires` (walked over the head's
  closure, deterministically sorted), so a stronger impl precondition is
  enforced wherever the call appears.
- `RequiresDischargeFor` is the **OR** of every matching implementor summary, so
  if ANY implementor dropped a field guard by assuming `requires`, every call
  site must establish the union.

The verdict is therefore independent of declaration order.
`testdata/redteam/w40_impl_stronger_requires.belay` and
`w40_impl_only_requires.belay` are `E_COUNTEREXAMPLE`;
`w40_multiple_impl_discharge.belay` and its `_reordered` twin are `E_UNKNOWN`.
`cmd/belay/m40_discharge_test.go` drives all four through `check --world local`
(the fixtures declare their own project world), and
`check/m40_discharge_test.go` pins the union and the OR directly.

**Accepted conservatism.** The union is intentionally over-approximate: a call
that can only reach a weaker implementor is still required to satisfy the
strongest implementor's precondition. Rejecting a true-but-unproven argument is
the safe direction; silently reaching a body whose runtime guard was omitted is
not. The `RequiresDischarge` marker also keeps M34's **per-function** scope, not
a per-call-site reachability proof: one guard-dropping body makes every
undecided call to that function an error. The finer per-call-site increment
(keep the guard only where the obligation is unproven) remains future work.

**Still open (Low, S1 F2).** A method call on a non-authority local receiver
(`s.greet()` on a concrete value) is typed opaque by `check` and refused by
`run` (`E_RUNTIME`: "value of type Source is not callable"). This is fail-closed
at the runtime and is not part of the discharge hole; it is recorded here so the
divergence is not mistaken for silent acceptance.

The positive M33 control is unchanged: a function with a caller-established
precondition and no uncalled obligation keeps its discharge and records no
`field_checks`.

## M14a user-defined types and field claims

```ebnf
TypeDecl   := "type" NAME "{" Field+ "}"
Field      := ["taint"] ident ":" Type ["where" FieldClaim]
EnumDecl   := "enum" NAME EnumTypeParams? "{" EnumCase ("," EnumCase)* [","] "}"
EnumTypeParams := "<" ident ("," ident)* ">"   # unbounded; bounds are fn/verb only
EnumCase   := ident ["(" ident ":" Type ")"]

FieldClaim := FieldImplies
FieldImplies := FieldOr ("implies" FieldOr)*
FieldOr    := FieldAnd ("or" FieldAnd)*
FieldAnd   := FieldComp ("and" FieldComp)*
FieldComp  := Term [ ("==" | "!=" | "<" | "<=" | ">" | ">=") Term ]

NamedArg   := ident ":" Expr
Construction := NAME "(" NamedArg ("," NamedArg)* [","] ")"
EnumCaseValue := NAME "." ident                       # nullary case value (M16)
EnumConstruction := NAME "." ident "(" [Expr] ")"
Update     := "{" Expr "|" UpdateField ("," UpdateField)* [","] "}"
UpdateField := ident "=" Expr
```

Rules:

1. **Field separators.** Struct fields are newline-separated in canonical
   form; commas are also accepted. The body is re-lexed in body mode, so a
   claim never swallows the next field.
2. **Types are first-class names.** A declared struct name is an ordinary
   `Type` (`Account`, `Account | Guest`), and an enum name is the type of its
   constructor values. Declarations are project-wide like functions; a
   duplicate type name is `E_COLLISION`.
3. **Memberwise construction.** A bare call whose callee is a declared struct
   is construction, not a function call. Every field must be named exactly
   once: a missing field, an unknown field, a duplicate, or a positional
   argument is `E_TYPE`. Each value is checked against the declared field
   type, and the result's type is the struct name.
4. **Construction checking (the centerpiece).** Each field's `where` claim is
   decided at the construction site against the current context: the enclosing
   declaration's `requires` (M33's caller-context discharge), branch
   assumptions from `when`/`dispatch`, inlined `let` terms, and the invariants
   of fields read on the way. Three outcomes:
   - **provable** — statically verified, no runtime check;
   - **unprovable** — a REQUIRED RUNTIME CHECK is recorded (`field_checks` in
     `belay check` output, INFO, exit 0). M14b inserts the guard in the
     interpreter and the C backend;
   - **provably false** — `E_CLAIM` naming the type, field, and claim.
   The prover is fast, deterministic, and z3-free: linear terms with one
   interval per variable. It is deliberately conservative (unknown is never a
   proof): multi-variable assumptions, nonlinear `*`, `/`, `%`, and `!=`
   assumptions are dropped, which can only make a claim less provable.
5. **Invariant propagation.** A value of a declared struct type carries its
   field claims. Reading `acct.balance` makes `balance >= 0` an assumption at
   any later site. Only self-referential claims (`balance >= 0`) propagate
   through an access path; a claim naming a sibling field needs both fields
   bound where it is decided.
6. **Taint fields.** `taint token: String` makes a read of that field
   `Tainted<String>`; the M8 flow rule then rejects it at a `Validated<T>` or
   plain sink with `E_TAINT`, naming the field access as the source. Taint is
   static and costs nothing at runtime. There is no in-language sanitize verb:
   a `Tainted` value becomes trusted only through a trusted foreign whose
   declared return type is the validated shape (audited in `.belay-audit`,
   wired with `--foreign`); the bare `Validated(t)` constructor is currently
   refused at run (flagged, not usable).
7. **`>` and `>=`** are accepted only in a field claim. Body and law-claim
   operator tables are unchanged (M13's surface rule holds).
8. **Enum construction.** `SessionState.authed(p)` resolves by the enum
   declaration; the payload is type-checked. A nullary case is a VALUE written
   as the dotted case name (`SessionState.guest`, `AuthError.denied`,
   `LookupError.empty`); a payload case is constructed with a call. M16 adds
   the nullary value form and parameterized enums (`Result<T, E>`), whose
   construction is expected-type-directed with no inference.
9. **Enum dispatch.** `dispatch s on <label>` where `s` has a declared enum
   type needs no partition law: exhaustiveness is the declaration's case set.
   The label must be the **enum name** (`dispatch s on SessionState`); a
   partition-law name here is `E_DISPATCH` ("dispatch on an enum requires the
   enum name as the label"), which keeps runtime dispatch keyed by the type
   declaration. The case set must equal the enum's cases (missing/extra/
   duplicate is `E_DISPATCH`). A payload case cites a binding:
   `when authed(p) { ... }` puts `p` in scope with the declared payload type
   in that case body. At run time the subject's case selects the arm and the
   payload is bound; falling through is `E_RUNTIME "dispatch fell through —
   enum violated?"`, never a silent no-op.
10. **Record update.** `{ recv | field = value, ... }` is an expression that
    produces a new value of the receiver's declared struct type: named fields
    are replaced, every other field is copied unchanged, and the old value is
    untouched (no setters). Only the changed fields' claims are re-decided
    (statically when provable; a runtime check is recorded when not); the
    unchanged fields' claims are not re-checked, because those values already
    satisfied them when they were constructed. Field selectors use `=`, not
    `:` (`{ acct | balance = acct.balance + d }`).
11. **Taint is static-only.** A `taint` field read is typed `Tainted<T>`, but
    the runtime value is untagged: the interpreter and C backend never see the
    wrapper. There is no runtime taint cost, and M8's flow rule is the whole
    enforcement.
12. **Runtime (M14b).** The interpreter and C backend execute records,
    construction, field reads, record update, enum construction/dispatch, and
    derived structural equality (records: same type and all fields equal;
    enums: same type, case, and payload). Both insert field-claim guards only
    where the checker recorded a required runtime check; a statically proven
    claim has no guard in either runtime. `belay run` and a compiled binary are
    byte-identical for the same program and seed (differential suite).

## What M7.1 deliberately did not do (historical)

This section is the M7.1 landing note, retained as history. It is placed after
M14a because milestone sections were appended in landing order rather than
renumbered. Each bullet below is marked with the later milestone that resolved
it where one did.

- No name resolution for contract words: they are recorded, not looked up.
  (Still true: contract-word resolution begins when a symbol table exists.)
- No arity or named-argument normalization for verbs. **RESOLVED (M24):**
  named-argument labels are enforced against declared parameter names
  (`E_NAMED_ARG`); the formatter still preserves the authored positional/
  named form.
- No taint flow, guard coverage, cross-file capability requirements, or law
  proving. Body checking is local to parameters and earlier `let` bindings;
  capability method results are opaque `Unknown` until stdlib and foreign
  signatures exist. **RESOLVED:** taint (M8), cross-file requirements (M4), and
  law proving (M3) have since landed; capability results stay opaque by design.
- **No type checking, VC generation, interpretation, or C emission for the new
  body forms.** Operators and `if`/`else` parse and format canonically; the
  checker skips operator/`if` statements, the interpreter refuses them, and
  the C backend rejects them until M7.2. **RESOLVED by M7.2** (checker, VC,
  interpreter, and C parity), and further extended by M9a/M9b (branch forms),
  M10/M13 (operators), M14 (records/enums), and M15 (collections).
- `match` and other block expressions remain outside the grammar; such a body
  stays opaque for formatting and is `E_PARSE` in `belay check`. (Still true:
  exhaustiveness is the dispatch partition/enum, so no `match` production.)
- At M7.1, no `div`/`mod`, `>`, or `>=` (M13 subsequently added `/` and `%`;
  `>` and `>=` remain absent outside field claims).
- No formatting of comments outside bodies. (Still true: the AST does not
  retain them.)

The parser round-trips every fixture in `testdata/`; `fmt` is a fixed point on
all of them.

## M36a identity types

The identity surface turns "serve this route without an identity" into a
compile error. It is deliberately small: one sealed type, one modifier, one
checker rule, and four diagnostics. Scoped row authority (`DbScope`, R5/R6) and
the CSRF write bit are M36b.

### Declarations

```belay
role Student                    # a nominal role: no values, fields, or ctor
role Teacher
role Admin
role Guest                      # Base pre-login marker; never a Principal

scope Student(id: Int) for Student kind owner   # role -> data-view mapping (M36b verbs)
scope Legacy(id: SchoolId)           # legacy contract scope, no `for` clause

interface DbRead read binds_identity {
  fn count() -> Int
}

capability DbCapability: DbRead, DbWrite binds_identity
```

- `role` is a **contextual** keyword, not reserved: `fn role(role: Int)` still
  parses. At top level it is recognized only where a declaration can begin.
- `scope ... for ROLE` is the M36a addition; the `for` clause is optional so
  every pre-M36 contract scope keeps its meaning. The optional `kind TOKEN`
  clause (I2) declares the scope's tenancy kind on the role→scope edge —
  `owner`, `org`, or `admin`, the same closed set the claim carries. A `kind`
  on a no-`for` scope is refused (no role edge to bind), and a token outside
  the set is `E_TYPE` naming the set. Without the clause the kind is derived
  from the role's legacy name mapping; with it, the declared kind is
  authoritative end to end (predicate, wire `kind`, claim).
- **The honest-role refusal (I3).** A role that maps to a declared data scope
  but has neither a `kind` clause nor a legacy name-derived mapping
  (`Student`/`Teacher`/`Admin`) refuses `E_TYPE` at check time the moment the
  program reaches a db surface (`db.scoped`, `Notes.scoped`, or a one-shot
  `*_for` verb): a db scope over such a role would answer zero rows — the
  predicate selectors match nothing — and silence is the trap. The diagnostic
  names the role and the scope and hints the repair
  (`kind owner|org|admin`); a program that never reaches db still checks
  clean, and `System` keeps its `""` mapping (the flagged safe default).
- `binds_identity` is a contextual modifier on an interface or capability. It
  is transitive through `extends` and through a capability's interface set; a
  world narrowing the set cannot remove it. Base `DbRead` and `DbWrite` carry
  the mark, so the row/IDOR class is bound immediately.
- `public` / `public_write` are contextual route modifiers after the path.
  M36a parses and records them; the world blanket that consumes them is M36b.

### The sealed type

```belay
Principal<Student>              # read authority: identity proved
Principal<Student | Teacher>    # a union: the value is one alternative
Principal                       # E_TYPE: the role argument is required
Principal<Student, Write>       # write authority (M36b): state-changing + CSRF-verified
Principal<Ghost>                # E_TYPE: the role must be declared
Principal<Guest>                # E_TYPE: a guest is not an identity
```

`Principal`, `DbScope`, and `Session` are reserved Base type names, so a user
declaration cannot shadow the seal. The only legal door is the audited
`Identity` capability (`login`/`bind`); there is no constructor, literal,
cast, or foreign return of a Principal. `DbScope` and `Session` are accepted as
sealed opaque heads in M36a; their argument semantics land in M36b.

### R3: `E_NO_IDENTITY`

For every declaration with parameters (`fn`, `route`, `impl` method, `foreign`)
including `main`:

> If a parameter's type is a raw identity-bound capability/interface, the
> declaration must also declare a top-level `Principal<...>` parameter.

A `DbScope<S>` is a **carrier**, not a requirement: it is self-identifying
because only `db.scoped(p)` produces one (M36b). The exemption is already
encoded in the checker's predicate. A `public` route cannot take identity-bound
authority; the hint says so instead of suggesting a Principal.

### Diagnostics

| Code | Trigger | Teaching hint |
|---|---|---|
| `E_NO_IDENTITY` | Raw bound capability/interface with no Principal (R3); foreign with a bound parameter; identity-required route in a world without identity | Add `p: Principal<Role>`; or mark the route `public`; a foreign returns evidence |
| `E_IDENTITY_FORGE` | `Principal(...)` / `Principal<Role>(...)`; a foreign naming Principal in its return | Use `identity.login`/`identity.bind`; identity does not cross the seam |
| `E_SCOPE` | **Reserved (M36b)**: unscoped row verb, scope widening/escape, role with no scope | Use `scoped(p)` / `row_for(p, id)`; keep the scope local |
| `E_SESSION` | **Reserved (M36b)**: read principal on a state-changing route, GET with write principal, public route with Session | Add the write bit + `verify_csrf`; remove the session |

`E_WORLD` is the existing world code; M36a adds the identity case: a
world with identity-required routes but no capability whose closure includes
`Identity`.

**`identity.verify` (AP-2a) — the demo's credential check.** The gym's `Identity`
gains `verify(email: Tainted<String>, secret: Tainted<String>) -> Result<Principal<R>, AuthError>`: it resolves a seeded email and checks the secret constant-time, returning the verified `Principal`, with a miss (`AuthError.denied`) for a wrong secret or unknown email. This is the gym demo's **stand-in** for an app's real credential check — a real app verifies via its own store (a db lookup + its chosen hash) and never hands the kernel a password. `verify` is implemented in all three backends: the gym (the seeded table), the audit-core foreign (`verify` op over `BELAY_AUTH_USERS`), and the compiled demo tier (`bel_dispatch`'s `identity` case over its seeded twin of the gym table). `AuthError` is reused rather than a new `IdentityError` (one identity-error idiom).

**`identity.login(p)` (AP-2b-i) — the kernel does not know passwords.** The login
verb changed contract: it is `login(p: Principal<R, Read>) -> Result<Session<R>, AuthError>`,
minting a session for an **already-verified** principal. The credential check is
the route body's explicit work — `let checked = identity.verify(email, secret)`,
then `identity.login(p)` on the `ok` arm (the `err` arm returns the `AuthError`).
The two verbs are the honest-dialect seam: `verify` is where a real app puts its
db lookup and hash comparison; `login` is where the kernel's authority — the
session store — is exercised. The old `login(session, id, secret)` is gone; the
seeded table now serves only `verify` (the wrong-secret / unknown-user denial is
preserved on the `verify` err path). This landed in the interpreter and the
auth-core production tier (the foreign gained a `mint` op over the verified
subject+role, `authcore.MintFromPrincipal` — one store, one verifier); the
compiled tier still refuses `identity.login` (AP-2b-ii closes that).

### The gym tier (deterministic users)

The `demo` world provides `IdentityCapability: Identity`. Its implementation is
a **fixed** user table (not seed-derived, so tests are stable):

| id | email | secret (public test credential) | device secret | role | scope |
|---|---|---|---|---|---|
| `s1` | `student@demo.belay` | `demo-student` | `device-s1` | `Student` | `Student(s1)` |
| `s2` | `other@demo.belay` | `demo-other` | `device-s2` | `Student` | `Student(s2)` |
| `t1` | `teacher@demo.belay` | `demo-teacher` | `device-t1` | `Teacher` | `School(sch1)` |
| `t2` | `teacher2@demo.belay` | `demo-teacher2` | `device-t2` | `Teacher` | `School(sch2)` |
| `a1` | `admin@demo.belay` | `demo-admin` | `device-a1` | `Admin` | `All` |

`login` compares the email and secret against **every** entry in constant time
(no early return), so an unknown user and a wrong secret share one result:
`Result.err(AuthError.denied)` — a value, never a crash and never an
account-existence oracle. Success rotates to a fresh server-side session id.
**`identity.bind(email, device_secret)` (F-A-1) — the remember-device credential.**
`bind` resolves a long-lived **device secret** (a separate credential from the
login password — the OWASP remember-device refinement) to a `Principal`. It
compares email AND the device secret against every seeded entry, constant-time;
knowing the email alone is NOT a credential, and the login password is not the
device secret — both are `AuthError.denied` (no oracle). The pass-11 HIGH (bind
matched the email, so `bind(email) -> login(p)` minted a session with no
credential check) is closed: the pack's `device.belay` now takes
`email` + `device_credential` and calls `bind(email, device_credential)`. The
device-enrollment/provisioning flow (minting and delivering the device secret) is
the app's domain; the gym seeds one per user. (The check-level verify→login
provenance enforcement is the F-A-2 follow-up.)

*Timing note (P11-A-LOW-1):* the compiled demo tier's `identity.verify` uses a
plain string compare — it is a FIXTURE, not the production credential path (the
audited `go.auth_core` foreign owns the real hash comparison). The interpreter's
table-wide constant-time compare is the demo's reference shape.

`principal(session)` reads the current identity from the live store;
`logout(session)` deletes it and is **idempotent** (always `Result.ok(())`);
`verify_csrf` in the gym is the **test tier**: it accepts the literal token
`demo-csrf-<subject>` (for example `demo-csrf-s1`) and rejects every other
value with `AuthError.csrf`; on success it returns the session with its write
bit set. This spelling is a documented test convenience, not a security claim.
The production tier (`go.auth_core`) derives its synchronizer token from the
session `jti` under the core's separate HMAC domain (`authcore/session.go`) and
never accepts the demo spelling. A production program must not depend on
`demo-csrf-*`.

`belay run --as student|teacher|admin` is a **test-harness** identity: it binds
the seeded Principal, prints a loud banner (`identity: s1 (Student, scope
Student(s1))`), records `delegated_by: .test_harness` in the audit log, and is
`E_WORLD` outside the demo world. The annotation's role is the fallback when
`--as` is absent.

`--as` is also a governed flag, and its **usage and demo-world validation runs
before policy resolution** (`cmd/belay/run.go:99-155`): an unknown role or a
non-demo world is the local `E_WORLD`/usage error, not `E_POLICY`. Hence a
`--as` selection in the wrong world is diagnosable without a human grant, while
a well-formed `--as` in the demo world still needs `grant --as` in the
repository's `.belay-policy` before it can bind identity.

### Batch-2 deviation, stated

R3 applies to `main`, so the **minimal Principal binder landed in batch 2**
(the role came from the parameter annotation). Batch 3 replaces it with the
seeded users and the full `--as` selection. The C backend cannot bind identity
and refuses a `Principal` entry parameter with `E_BUILD`; identity-bound
programs are interpreter-only until the production core (M36c). That coverage
loss is deliberate and visible in the differential matrix.

### Extension note: `logout`

The design's `Identity` interface (`login`/`bind`/`principal`/`verify_csrf`)
omitted `logout`, while §2.9 and the gym milestone require it. `logout` was
added deliberately: it is idempotent and always returns
`Result.ok(Unit)`, because logging out a session that is already gone is a
cleanup retry, not a failure.

## M36b scoped authority, the blanket, and CSRF-by-type

M36b makes the row/IDOR question unaskable and the unauthenticated route
unwritable. The surface is four pieces: the derived `DbScope`, the world
blanket, the session write bit, and the runtime/obligation record.

### `DbScope<S>`: the only row view

```belay
scope Student(id: Int) for Student kind owner
scope School(id: Int) for Teacher kind org
scope Admin(id: Int) for Admin kind admin

let s  = db.scoped(p)      # DbScope<Student> for p: Principal<Student>
let s2 = db.scoped(p)      # DbScope<School>  for p: Principal<Teacher>
let sw = db.scoped(p)      # DbScope<Student, Write> for Principal<Student, Write>
```

- `scoped(p)` is the only producer. `DbScope<...>(...)` is `E_IDENTITY_FORGE`;
  there is no constructor, cast, or conversion.
- The scope is computed from the **role**, never from a request parameter. A
  role with no `scope ... for` declaration is `E_SCOPE` at the derivation.
- The receiver surface is `rows()`, `rows_since(t)`, `row(id)`, `count()` and, on
  a write scope only, `update(id, row)` and `delete(id)`. `narrow()` drops the
  Write bit and never changes `S`.
- `rows_since(t)` is the scoped range query (R2): the rows the scope may see
  whose store-stamped `created_at` is `>= t` (an Int epoch-millis lower bound).
  The scope predicate (owner/org/expiry) is preserved — it is `rows()`'s set
  with one lower time bound, never a widening. `created_at` is the store's own
  clock per tier: the gym's ScratchDB stamps a deterministic **logical** spread
  (rows 1..N, 20 days apart from `demoEpoch`, so a 90-day lookback selects a
  stable prefix), while the SQLite foreign stamps **wall** time at insert. It is
  store-internal (a column / side map), not a row field, so row rendering is
  unchanged.
- The one-shot forms on a raw capability are `rows_for(p)`, `row_for(p, id)`,
  `count_for(p)`, and (write) `update_for(p, id, row)` / `delete_for(p, id)` —
  plus the keyed family `upsert_for(p, row)` / `row_for_key(p, key)` /
  `delete_for_key(p, key)` (record-surface I1/I2, scoped like every verb, the
  key a within-scope selector) and the bulk form `insert_for(p, [r…])`
  (record-surface I3, one call all-or-nothing).
- A miss is `LookupError.missing`, identical for "does not exist" and "not
  yours" — the anti-oracle rule. Writes may report `DbError.denied` only after
  the same scope check.

### R5: no unscoped query with identity

A declaration with a top-level `Principal` may not call `row`, `rows`, `count`,
or `delete` on a raw identity-bound receiver. The verbs still exist for the
trusted runtime; app code reaches rows only through a scope:

```text
E_SCOPE  `db.row(id)` is an unscoped query; `db: DbRead` is identity-bound (R5)
  hint: `let s = db.scoped(p)` then `s.row(id)` (scope: Student)
  hint: or `db.row_for(p, id)` for a one-shot call
```

### R6: no widening, no escape

1. No constructor (`DbScope<Student>(...)` is `E_IDENTITY_FORGE`).
2. No subtyping: a scope never flows into `DbRead`/`DbCapability`/another scope
   (`E_SCOPE`).
3. No widening method: `narrow` may only drop `Write`.
4. No derivation without a matching Principal/role scope.
5. No escape: not a return type, record field, channel payload, `spawn`
   argument, or stored closure. A scope is request-scoped.

### R7: the world blanket and `public` / `public_write`

Every route is identity-required by default. A route with no Principal must be
one of the enumerated exceptions:

```belay
route GET /health public
  () -> String
{ "ok" }

route POST /login public
  (session: Session<Guest>, email: Tainted<String>, secret: Tainted<String>,
   identity: IdentityCapability) -> Result<Session<Student>, AuthError>
{
  let checked = identity.verify(email, secret)
  dispatch checked on Result {
    when ok(p) { identity.login(p) }
    when err(e) { Result.err(e) }
  }
}

route POST /signup public_write
  (email: Tainted<String>, secret: Tainted<String>, id: Int,
   identity: IdentityCapability) -> Int
  requires at_most(10, id)
{ 0 }
```

- `public` is read-only anonymous; it may not take a Principal, a non-Guest
  Session, or identity-bound data authority (`E_TYPE` / `E_SESSION`).
- `public_write` is a named anonymous write: non-GET, `at_most` required,
  `Tainted` string inputs, and no Session or identity-bound data capability.
  A state-changing route marked only `public` is `E_SESSION`.
- The login template is the documented `public` write exception: its only state
  change is the session mint inside the audited core. The checker recognizes it
  structurally (`Guest` session + Identity source).
- The derived law is printed in the check summary:
  `no_route_without_identity: N routes, M public, K public_write, all accounted`.
  It is computed by enumeration, not authored, so it cannot be forgotten.

### RUN-1: route execution (no sockets)

A route is addressable at run time without a socket or listener:

```console
$ belay run testdata/identity/login_gym.belay \
    --route 'POST /login' \
    --param email=student@demo.belay --param secret=demo-student
routes: 1 checked and dispatchable [POST /login]
<session Student>
```

`--route` takes `METHOD /path`, matched exactly against the program's declared
routes; `:params` are not substituted into the path. Request values bind by name
through repeatable `--param name=value`. A route-only program with no `--route`
is still `E_NO_MAIN`, but the diagnostic names `--route` and the declared routes
instead of pretending the file is empty.

**Composed runs.** On a program that also declares a runloop, `--route` does not
replace the loop: the replay runs first (the committed pin record when
`--events` is absent) and the loop settles, then the requested route dispatches
against the settled state — the composed semantics the compiled door's combined
main serves. The dispatch gets a fresh interpreter over the same gym, resetting
per-request fuel exactly as `serve` does, so a long replay cannot starve the
route. A replay that failed or refused an event keeps its honest partial
outcome: the loop's verdict is printed and **no dispatch is layered on top of a
failed run**.

**Binding (D-ROUTE).** A route body is a checked `fn` body, so it executes
through the same binder and task machinery as `fn main`; there is no second
evaluation semantics.

- **Request strings are tainted by declaration.** A request-bound `String`
  parameter MUST be declared `Tainted<String>`. HTTP input is hostile by
  definition, so a clean `String` parameter is a laundering hole and is refused
  at **check time** with `E_TAINT`, naming the route and the parameter. Taint is
  static, so the runtime binds a plain `StringValue`; the declared type carries
  the taint into the body, and no runtime tag is needed (or stripped).
- **Typed parameters parse or fail.** `Int` (and `Bool`) parameters parse from
  the request text. A parse failure is a local `E_RUNTIME` naming the route and
  the parameter, never a silent zero.
- **Capabilities and sessions bind by declaration.** A capability parameter is
  supplied by the world's gym tables; a `Session<State>` starts in its declared
  guest state (a non-socket run has no inbound cookie). Request data aimed at
  either parameter is refused.
- **Principal is harness-sealed (the IDOR invariant).** `Principal<Role>` is
  minted only by the harness boundary: `--as` when present, otherwise the
  parameter annotation's role. It is NEVER constructed from request data. A
  `--param` naming a Principal parameter is a loud refusal, so a route
  parameter can never become an identity.

**Dispatch accounting (D-DISPATCH).** `syntax.RouteEntries` is the one route
derivation; `check.RouteLaw` and the interpreter's dispatch table both read it.
The run preamble accounts every route as checked and dispatchable, and a
requested method/path that is not in the law is a loud refusal listing the
declared routes. No route runs that was not checked.

**Response mapping (D-RESP, non-socket form).** A route body's value maps to a
response deterministically:

| Body value | Response |
|---|---|
| `Result.ok(v)` | 200, the run value `v` on stdout |
| `Result.err(AuthError.denied)` | 401, `{"status":401,"error":"AuthError.denied"}` |
| `Result.err(AuthError.expired)` | 401, `{"status":401,"error":"AuthError.expired"}` — the session ended; re-authenticate |
| `Result.err(AuthError.csrf)` | 403, `{"status":403,"error":"AuthError.csrf"}` — authenticated, action forbidden |
| `Result.err(LookupError.missing)` | 404, `{"status":404,"error":"LookupError.missing"}` |
| anything else (including other `Result.err` cases) | coarse 500, `{"status":500,"error":"internal"}`, no internal detail |
| a non-`Result` value | 200, the value |

`AuthError.expired` is 401 because an ended session and an unrecognized credential
have the same repair: authenticate again. `AuthError.csrf` is 403 because the
request is authenticated but may not perform the action. The remaining
`AuthError` cases (`locked`, `missing`, `unavailable`) stay coarse 500: they
name account or verifier state the client must not be able to probe.

The mapping lives in `interp.MapRouteResponse`. **The socket is RUN-2**: the
listener reuses this exact mapping; only the transport changes.

**Determinism.** Same program + same `--route`/`--param` + same seed produces
byte-identical output. This non-socket mode is the deterministic test surface;
RUN-2 is integration-tested over a socket.

### RUN-2: the HTTP listener (deployment transport)

`belay serve` exposes a checked program's declared routes over HTTP. The
listener is **deployment configuration, never a program capability** (D-NET):
the language has no socket, the program never receives a connection, and
outbound net stays `E_RUNTIME` NONE. The only new thing a program can cause is
that its *declared* routes answer requests, which the route law already
enumerates.

```console
$ belay serve --listen 127.0.0.1:8080 testdata/identity/serve_gym.belay
headline: testdata/identity/serve_gym.belay
  listen: 127.0.0.1:8080 — loopback only in v1 (deployment transport, D-NET)
  routes: 2 routes, 1 public, 0 public_write — no_route_without_identity: ...
  world: demo — sandboxed gym (virtual filesystem, no network)
  ...
  transport: deployment-owned HTTP; the program never receives a socket, outbound net stays NONE
  sessions: per-process, in-memory — restart = re-login (D-SESS)
policy: grant --listen pre-authorized by /path/to/.belay-policy
serve: listening on http://127.0.0.1:8080 (loopback only; sessions are per-process)
```

**The governed flag.** `--listen` is a dangerous operation, so it joins the
closed governed-flag inventory: it is a *selection* among grants the human
wrote in `.belay-policy`, exactly like `--fs-real`. Without `grant --listen`,
`belay serve` is `E_POLICY` and no socket opens. The grant authorizes the
transport, not the address.

**Loopback only in v1.** The default and the only accepted bindings are
loopback (`127.0.0.1`, `::1`, `localhost`, or `:0` for an ephemeral port). A
non-loopback bind is refused loudly.

**Named limitation: public bind (deferred deliberately).** A public bind is a
named future arc, not an accidental omission. It requires TLS termination (the
session cookie and the CSRF write bit cross the wire) plus a threat-model note
covering the operator, the network policy, and rate/abuse handling. The reason
it is deferred is consent: today running the server is a local deployment act
with a loopback-only consent surface; once the socket is public, the consent
surface itself changes (who sees the headline, who can reach login, what
"deployment-owned transport" promises), and that change deserves its own
review rather than a flag's side effect.

**Transport mapping, not new route semantics.** The adapter matches method and
path against the dispatch table (`syntax.RouteEntries` → `Program.Routes`),
binding `:name` segments, and passes the *declared* pattern to the same RUN-1
binder (`RunRouteAuth`). Request parameters come from the path, the query
string, and a bounded URL-encoded form body; deployment `--param` values are
defaults. Every source feeds the same taint and type rules: a `String` parameter
must still be `Tainted<String>`, `Int`/`Bool` parse or fail, and a capability or
`Principal` can never come from request data.

**Responses reuse D-RESP unchanged.** `interp.MapRouteResponse` maps the route
value exactly as the non-socket form does: 200 value, 401 `AuthError.denied` or
`AuthError.expired` (re-authenticate), 403 `AuthError.csrf` (authenticated but
forbidden), 404 `LookupError.missing`, and coarse 500 for anything else. A
transport miss (undeclared method/path, including a wrong-case method) is also
404, and the adapter matches the method exactly as the route law declares it.
No response body names a scope, a parameter, or an internal error. T-2 extends
this one table with the `Reply` cases and the two `DbError` rows (201/204/409/
422 below); the socket still has no second mapping.

**The cookie mint is harness-only.** A route that returns a session-bearing
value (`Result.ok(session)` or a bare `Session`) sets
`Set-Cookie: belay_session=<opaque token>`; `HttpOnly`, `SameSite=Lax`,
`Path=/`, and session-scoped. The token is 32 random bytes, **never the gym's
predictable integer session id**: the id is not a bearer credential. On each
request the adapter resolves token → per-process session store → live
`SessionValue`; `Principal<Role>` is then minted by the harness (role match and
the CSRF write bit enforced) before the body runs. This is D-ROUTE's sealed mint
on the transport face: the language cannot construct a Principal, and request
data can never become one. There is deliberately no `--as` or annotation
fallback over HTTP.

**Sessions are per-process (D-SESS), loudly.** The store is in memory for the
life of the process. A restart forgets every session, so an old cookie resolves
to Guest and a Principal route answers 401: restart = re-login. The gym's
logical clock advances one step per request that reaches the runtime (R4; see
T7), so session TTL expiry is deterministic and replayable over the listener. A
stateless cookie was **rejected**: a self-contained token cannot be revoked
before its TTL, which contradicts TTL-only revocation and the logout path.
Logout deletes the server record; the cookie becomes inert on the next request.

**The headline is unconditional.** `belay serve` always prints the M42 claim
headline, the listen address, the time tier, and the D-NET/D-SESS lines at
startup — there is no "only when a governed flag is present" condition, because
the listener itself is the deployment act. Running the server IS the consent.

**Consent is stderr; stdout is program output.** The banner, the policy
preamble, the routes/listening lines, and the tier-override WARNING all go to
**stderr** (P7-B4b). Stdout is reserved for the program's own `print` output, so
one capture of stderr shows the complete consent story (including the effective
tier and the time source) and a stdout redirect can neither hide consent nor
inject operator text into a consumer of program data.

**Testing boundary.** `belay serve` is integration-tested only (real loopback
sockets, a cookie-jar client, real timing). The deterministic, byte-identical
surface remains `belay run --route` (RUN-1). RUN-3 added real data behind the
same verbs, and RUN-4 wires that data foreign into the listener: production
scoped routes over real SQL now answer over HTTP, and the server confines
itself with Landlock after the socket opens (see RUN-4 below). The transport
contract is unchanged.

### T-1: JSON request bodies (a declared schema, taint-total)

A route may declare a **nominal JSON body schema**. The body is a declaration
kind of its own, not a reused `type`, because request shapes and response
records obey different rules: every string leaf of a request body must be
tainted. `body` is a contextual keyword (the `role`/`read` pattern), so an
identifier or field may still be named `body`.

```belay
body NewClaim {
  name: Tainted<String>
  value: Int
  ok: Bool
  tags: List<Tainted<String>>
  address: Address
}

body Address {
  street: Tainted<String>
}

route POST /claims
  (p: Principal<Admin, Write>)
  body NewClaim
  -> Int
{
  body.value
}
```

**The shape is closed.** A body field is `Tainted<String>`, `Int`, `Bool`,
`List<E>` of those, or a named body reference. There is no anonymous object
literal, no union, no `Map`, no capability, and no recursion (direct or through
a named reference); each is `E_TYPE` at check time, so nesting depth is a
property of the declared type graph. Inline `body { ... }` sugar is
deliberately absent: the named declaration is the reviewable shape.

**The taint rule is total (D-ROUTE, extended).** A JSON string is hostile by
definition, so a clean `String` leaf is `E_TAINT` naming the body and the field,
even when no route references the schema. Taint is static: the runtime binds a
plain `StringValue` and the declared type carries the taint into the body, with
the binder refusing a clean `String` again as a fail-closed backstop.
`List<Tainted<String>>` composes element-wise. A body value therefore cannot
launder HTTP text into a clean sink: the only door from `Tainted` to a trusted
shape is a trusted foreign whose declared return type is the validated shape
(audited in `.belay-audit`, wired with `--foreign`) — no in-language
`validate`/sanitize verb exists, and the bare `Validated(t)` constructor is
currently refused at run (flagged, not usable). The rule is total, exactly like
a route parameter.

**Missing, null, unknown, fractional: 400.** Every declared field is required;
a missing field or JSON `null` is a client fault. A JSON key not in the schema
is refused, symmetric with the binder's unknown-parameter refusal: silent
ignore would hide a rename. Belay has no decimal type, so a JSON number must be
a 64-bit signed integer; a fractional or out-of-range number is refused, never
truncated. Unknown keys and shape errors are `400` with the stable public code
`BadRequest.json`.

**Transport: decode after the preflight, bind in `interp`.** The listener runs
the identity preflight first, then decodes the body in the same slot the form
body occupies, so an unauthenticated request never reaches the parser. The
adapter owns the JSON text parse and the hard caps; the interpreter owns the
schema binder, so the socket path and `belay run --json-body` are literally the
same taint/type code.

| Cap | Value | Failure |
|---|---|---|
| Total body bytes (`serveMaxJSONBytes`) | 1 MiB | `413 PayloadTooLarge` |
| Object/array nesting depth | ≤ 8 | `400 BadRequest.json` |
| Array element count | ≤ 1024 per array | `400 BadRequest.json` |

**Content-Type.** An absent `Content-Type` is treated as JSON (many clients
omit it); `application/json` with optional parameters is accepted; any other
explicit type is `415 UnsupportedMediaType`, never guessed. A JSON route reads
no form body: one route is one body kind, so "where did this value come from?"
is answerable from the declaration. Path and query parameters still bind for
fields that are not body fields.

**The CLI surface.** `belay run --route 'POST /claims' --json-body '{"name":
"ada","value":7}'` is deterministic and byte-identical for the same input; it
uses the same binder as the socket. The four request classes are:

| Class | Status | Public code |
|---|---|---|
| malformed JSON, missing/null field, unknown key, wrong shape, depth/array cap | 400 | `BadRequest.json` |
| body over 1 MiB | 413 | `PayloadTooLarge` |
| explicit non-JSON `Content-Type` | 415 | `UnsupportedMediaType` |
| no client fault (the body binds) | route's normal outcome | — |

No JSON input can produce a 500: every rejection is a bounded client fault
counted in the frame-rejection and client-fault telemetry classes.

### T-2: the response surface (a closed vocabulary, headers derived)

T-2 closes the response seam. A route may return `Result<T, E>` (the unchanged
200-only success shape) or `Reply<T, E>`, a Base enum whose cases are the only
statuses a route may choose. There is no status integer and no header map: the
status lives in the case, so "200 for an error" is unwritable.

```belay
enum Reply<T, E> {
  ok(value: T)                    # 200
  created(value: T, location: String)  # 201 + Location
  no_content                      # 204
  conflict(reason: E)             # 409
  unprocessable(reason: E)        # 422
  err(reason: E)                  # the existing coarse error map
}
```

**The declared return type decides.** `-> Result<T, E>` keeps the original
mapping; `-> Reply<T, E>` selects the richer one. `Reply.ok` maps exactly like
`Result.ok`, so a route can switch forms without changing its success behavior.
A multi-payload case is constructed positionally (`Reply.created(v, loc)`) or by
declared name (`Reply.created(value: v, location: loc)`); arity is checked (two
on `created`, one on the other payload cases, none on `no_content`). A nullary
case of a parameterized enum (`Reply.no_content`) is a value under an expected
`Reply<...>`; a bare use is `E_TYPE`.

**D-RESP, one table for both forms.** `interp.MapRouteResponse` is the single
mapping the non-socket `run` and the socket `serve` share.

| Body value | Response |
|---|---|
| `Result.ok(v)` | 200 |
| `Result.err(AuthError.denied)` / `.expired` | 401 |
| `Result.err(AuthError.csrf)` | 403 |
| `Result.err(LookupError.missing)` | 404 |
| `Result.err(DbError.conflict)` / `.stale` | 409, coarse `Conflict` |
| `Reply.ok(v)` | 200 |
| `Reply.created(v, location)` | 201 + `Location: location` |
| `Reply.no_content` | 204, no body |
| `Reply.conflict(reason)` | 409, `{"status":409,"error":"Conflict"}` |
| `Reply.unprocessable(reason)` | 422, `{"status":422,"error":"Unprocessable"}` |
| `Reply.err(reason)` | the `Result.err` rows above |
| anything else (unknown `AuthError`, other `DbError`, unknown case) | 500, `{"status":500,"error":"internal"}` |

`DbError.conflict` and `.stale` share one coarse 409 body so a stale write is
not a separate oracle. `Reply.conflict`/`.unprocessable` reason values are
**logged, never sent**: the body is the same coarse envelope as every other
failure, and the operator log holds the reason. D-RESP's rule holds — errors get
less informative at the network than at the check door.

**Headers are derived, not declared.** A declared-body (JSON) route returns
`application/json` for 200/201; a form route keeps `text/plain; charset=utf-8`
for its 200. A `Reply` on a form route is JSON by construction (the enum is the
typed transport surface). A 204 has no body and no `Content-Type`. Every
response — including a 204, every mapped failure, and a transport miss — sets
`X-Content-Type-Options: nosniff`, closing MIME-sniffing confusion.

**`Location` is validated at the sink.** `created` carries a clean `String` (the
compiler already refuses laundering request data into a clean string, and
`Int.to_str` builds `/accounts/7` server-side). The adapter validates it again
as defense in depth: it must start with `/`, must not be protocol-relative
(`//`), and must contain no CR, LF, or other control byte. A value that fails is
a logged 500 — a server bug refused loud, never a sanitized header.

**The htmx fragment door (`Hx`).** Beside `Result` and `Reply`, a route may
return `Hx`, the closed Base response enum:
`Hx.fragment(html)` (200, `text/html`) and
`Hx.headers(html, trigger, redirect, push_url, retarget)` (200, `text/html` +
the four `HX-*` headers; empty string = that header omitted). The `html` payload
is a render sink: a `Tainted<String>` is refused at check unless it passes the
`html` escape verb (see "M17b method surface"), whose clean result is the only
way untrusted data reaches a fragment body. Each header value is re-validated at
the sink (no CR/LF/control bytes) — the same defense in depth the 201 `Location`
gets.

**The non-socket mirror.** `belay run --route` prints the body value for 200 and
201 (a 201's `Location` is transport-only and is not printed), prints nothing
for 204, and prints the coarse `{"status":N,"error":"..."}` envelope for every
mapped failure. The socket sends the header; the deterministic surface carries
the same status choice.

### T-3: pagination, negotiation, and the honesty pass

T-3 closes the transport arc by pinning the read surface's bound, stating the
negotiation rule v1 actually implements, and reconciling every doc claim with
the code. It adds no new status and no new rendering path.

**Pagination is offset/limit with the existing `at_most` verb.** The page bound
is a declared contract on the route, not a framework envelope and not a silent
server default:

```belay
type Page {
  items: List<Int>
  total: Int
}

route GET /items
  (p: Principal<Student>, limit: Int, offset: Int)
  -> Page
  requires at_most(100, limit)
{
  let rows = db.rows_for(p, ...)   # the scope does the proving
  Page(items: rows, total: db.count_for(p, ...))
}
```

The route decided `items`/`total`; the language supplies no `edges`/`nodes`/
`cursor` vocabulary. The bound is inclusive (100 is allowed, 101 is not).

**Over-cap is a client fault, never a clamp.** A bare `requires` is a
check-time assumption, not a proven claim: the prover emits no VC for it (there
is nothing to refute), so the route does not claim it as "proved". T-3
re-reads the narrow shape at the request seam as a fail-closed guard, because a
concrete request can still carry a subject above the cap. An over-cap `limit`
is refused before any page is built: over the socket it is `400
BadRequest.parameter`; `belay run` reports `E_RUNTIME` (exit 4). A clamp was
deliberately rejected — it would hide a client bug and make the page size
unpredictable.

The runtime guard is deliberately narrow and honest about its boundary. It
enforces `requires at_most(<cap>, <subject>)` where the cap is an integer
literal or a bound `Int` parameter and the subject names a bound `Int`
parameter. A symbolic cap (`at_most(limit, n)`) is resolved against the
concrete request values, because both operands are bound before the body runs;
the conventional named form (`cap:`/`subject:`) is accepted. A compound claim,
a non-`Int` operand, or a cap that cannot be resolved is left unenforced by the
runtime guard; the boundary is stated rather than claimed as proof, and the
contract remains a check-time assumption either way.

**Negotiation in v1: JSON in, JSON out, iff the body is declared.** A route that
declares a `body` always answers `application/json` (200/201) and reads only
`application/json` (or an absent `Content-Type`); a form route keeps
`text/plain; charset=utf-8` for its 200 and reads query/form data. There is one
rendering path per route kind, so the success body is never type-switched.

- `Accept` is **ignored** in v1. There is no `406`, no q-value parsing, and no
  representation matrix — a second rendering path is a named future, not a
  one-line check.
- `415` is **request-side only**: an explicit non-JSON `Content-Type` on a
  declared-body route is refused; the response side never emits `415`.
- `204` has no body and no `Content-Type`; `201` carries a validated `Location`.

**The status vocabulary, stated once.** This is the complete closed set; a route
selects one only through a declared `Result`/`Reply` case, and the adapter never
invents a status:

| Status | Selected by |
|---|---|
| `200` | `Result.ok` / `Reply.ok` (the success value) |
| `201` | `Reply.created` (+ validated `Location`) |
| `204` | `Reply.no_content` (no body, no `Content-Type`) |
| `400` | a client fault: unknown/missing/mistyped parameter, `BadRequest.form`, `BadRequest.json`, an over-cap `at_most` subject |
| `401` | `AuthError.denied` / `AuthError.expired` (the uniform re-authenticate answer) |
| `403` | `AuthError.csrf` (authenticated, write not permitted) |
| `404` | `LookupError.missing`, or a transport miss (unknown method/path) |
| `409` | `DbError.conflict` / `DbError.stale`, or `Reply.conflict` |
| `413` | a declared JSON body over the 1 MiB byte cap |
| `415` | an explicit non-JSON `Content-Type` on a declared-body route |
| `422` | `Reply.unprocessable` (syntactically fine, semantically invalid) |
| `500` | everything unmapped (unknown `AuthError`, other `DbError`, raw runtime error, invalid `Location`), opaque body, detail logged only |

### The transport arc's final state

| Phase | State |
|---|---|
| T-1 JSON body binding | landed: a nominal `body` schema, `Tainted<String>` at every string leaf (`E_TAINT`), the shared binder for `run`/`serve`, fail-closed caps (1 MiB/413, depth 8 and array 1024/400, non-JSON/415), decode after the identity preflight |
| T-2 response surface | landed: the closed `Reply<T,E>` enum, the two `DbError` rows, derived content types, validated `Location`, 204 no-body, unconditional `nosniff`, the coarse body for 409/422 with the reason logged only |
| T-3 pagination, negotiation, honesty | landed: the `at_most` page bound with an over-cap client fault (no clamp), the JSON-iff-declared negotiation rule, this status vocabulary, the corpus fixtures below, and the README/GRAMMAR/taxonomy reconciliation |

The transport fixtures join the existing waves. The corpus tools are `check`,
`proof`, and `run`; the socket-only assertions (415, `nosniff`, the over-cap
400) are Go integration tests in `cmd/belay/serve_json_test.go` and
`serve_reply_test.go`, because the corpus has no socket runner.

| Fixture | Gate | Pins |
|---|---|---|
| `t3_pagination_at_most` | `check` | the offset/limit pattern: a user-declared `Page` envelope bounded by `requires at_most(100, limit)` |
| `t3_pagination_within_cap` | `run` | `limit=100` (the inclusive cap) binds and the route runs |
| `t3_pagination_over_cap` | `run` | `limit=101` is a client fault (`E_RUNTIME`, exit 4), never a clamped page |

**Named futures, not silent drops.** Cursor/keyset pagination (a stable total
order, an opaque/signed token, a defined taint path for the client cursor),
`Accept`/`406` negotiation, `application/problem+json`, optional/defaulted body
fields, and a decimal type for fractional JSON numbers each have their own
design question and are outside this arc (the `TimeCapability` rider is now T-4
below). The remaining deferred transport work — public bind/TLS, streaming,
multipart, compression, redirects, CORS, and cookies beyond `belay_session` —
stays named in the design note.

### T-4: the time capability (read-only, tiered sourcing)

The `time` family is the deployment-facing clock read. It is a declared
capability parameter like `db`/`fs` (A2: declared, never ambient), and it has
**one verb**: `t.now() -> Int`, epoch milliseconds. There is no `Date` type, no
formatting, and no setter. A program reads time; it never sets, skews, or
chooses the source (D-T-b). The source is selected by the **harness at
construction**, before the program runs.

| Tier | `t.now()` source | Properties |
|---|---|---|
| gym (`belay run`/`check`) | the gym's logical clock — the same sequence `clock.now` reads | one observation per call, advances `clockStepMillis` (1 s); an identical program replays byte-for-byte, including fuel |
| serve (local) | the deployment's wall clock, injected by the harness (`SetWallClock`) | live, epoch millis, floored monotonic (a backward wall step returns the last value); the per-request R4 step still advances `clock` |
| attested (TR-3 data tier) | the deployment authority — the same host clock the foreign uses | serve injects it; a v2 scope omits `now` and the foreign stamps liveness with that same authority, so `time` and scope expiry do not fork |

**The clock reconciliation.** `clock` remains the **gym-internal deterministic
alias**: its `now`/`iso` verbs read the logical clock and are what traces and
fixtures record. `time` is the **deployment-facing family**: a deployment
program reads `time.now`, and serve supplies its source. Within a tier the two
share one source — the gym tier's `time.now` is exactly `clock.now`'s logical
sequence (one observation per call), and the serve tier's `clock` still steps
per request while `time` reads the wall. They cannot fork into two authorities,
because only the harness picks the source and `clock` is documented as the
logical alias rather than a second deployment clock. This was the smaller
change: absorbing `clock` would break the existing deterministic fixtures for no
security gain.

**Read-only by type.** `Time` declares only `now`; there is no `set`, `skew`,
`advance`, or `sleep` verb, and no ambient `BELAY_*` variable feeds it. The
source is a construction-time property of the `Gym`, reachable only from the
harness; the checked surface offers no mutation (D-T-b).

**Authority time stays out (D-T-c).** Session expiry, CSRF windows, and the
login attempt budget remain **harness/foreign-owned**. They are evaluated
against the harness clock and the session store, not against anything a program
can influence through `time.now`. The capability is an observation, not a
handle on the authority clock: reading it cannot extend a session, satisfy a
CSRF window, or reset a login budget.

**Fixtures.** The corpus carries no socket runner, so the serve/attested halves
are Go tests: the gym tier pins the replayable logical sequence
(`interp/time_test.go`), and the socket test pins that `time.now` is live wall
time and monotonic (`cmd/belay/serve_test.go`). `belay verbs` lists
`time.now`, and `docs/BUILTINS.md` is generated from the same table.

### T-4 follow-on: durations are sugar, the calendar is configuration

The fate-of-the-rider round closed T-4 by answering two questions T-4 left
open: how a program writes a duration, and what happens to calendar spans the
language cannot represent exactly. Both answers keep the authority story of
`time` unchanged — the capability still only observes, and nothing here can
read or move the harness clock.

**Ruling A: durations are pure sugar over `Int`.** A contiguous run of digits
immediately followed by one of five fixed-length suffixes lexes to a single
`TokInt` whose decimal text is the canonical **millisecond** count. There is no
`Duration` type, no conversion verb, and no new expression grammar: after the
lexer the value is an ordinary `Int`, so it composes with plain arithmetic,
compares like an `Int`, and formats through `Int.to_time_str` (below). The
rejected alternative — a nominal `Duration` type — would have added a type, a
conversion surface, and a second cross-engine representation for a value that
is already an integer count of milliseconds.

| Suffix | Meaning | Canonical millis |
|---|---|---|
| `s` | seconds | 1000 |
| `m` | minutes | 60000 |
| `h` | hours | 3600000 |
| `d` | days | 86400000 |
| `w` | weeks | 604800000 |

Downstream everything is canonical millis: `9w` is the `Int` literal
`5443200000`, `2h + 30m` is an ordinary addition of two `Int` literals, and the
suffix never reaches the parser. The C runtime and the interpreter therefore
agree on the value by construction, not by a shared duration library.

**The refusals are honest, not approximations.** Only the five suffixes above
are durations. `mo`, `q`, `y`, and every other letter run (including a
misspelling such as `3dx`, where the whole contiguous run `dx` is named) are
refused with `E_PARSE`. The diagnostic is the lexer's, not the parser's generic
"invalid token": it names the offending unit, states the accepted suffix set
`s/m/h/d/w`, and repeats the adjacency rule. Calendar guidance is **conditional**:
only the three calendar units (`mo`, `q`, `y`) get the "no fixed length" phrasing
and the `1d * 365` composition steering. Any other run — a typo such as `3dx`, or
a mis-split such as `3and` — gets the neutral suffix-set and adjacency hints,
because naming the calendar there would send the author looking for a conversion
the language deliberately does not have. The parser defers to `lx.Err()` when the offending token is
`TokInvalid`, so `belay check` shows the unit-naming message (pinned by
`TestParseDurationRefusalSurfacesSuffixSet`). Two more rules complete the
shape: a suffix binds only with **no whitespace** (`3d` is a duration; `3 d` is
`Int` + identifier and remains a parse error), and the range check happens **at
multiply time** — the digits must fit and `digits × factor` must fit the signed
64-bit `Int`, so `9223372036854775807w` is refused rather than wrapping, while
the largest fitting duration of each unit still lexes.

**The calendar is configuration, not a primitive.** A month, a quarter, and a
year have no fixed length: they depend on a start date, a time zone, and a
business calendar. Rather than bake one approximation into the language, the
ruling is that **calendar spans are app-owned `Int` configuration** — a
day-count table, a month list, a billing-period policy that the program reads
as ordinary data and applies with the sugar and arithmetic above. The compiler
never guesses 30 days for a month or 365 for a year. This is the same boundary
as **D-T-c**: authority time (session expiry, CSRF windows, login budgets)
stays harness/foreign-owned, and a program's calendar arithmetic is its own
policy, evaluated on values it already holds, never against the authority
clock. For a calendar unit the refusal message therefore steers the author to
compose exact durations (`1d * 365`) or to their own calendar config, never to a
hidden conversion.

**`Int.to_time_str`.** The formatting companion is the one new verb on the
time surface and it reads no time source: `ms.to_time_str() -> String` renders
an `Int` as UTC in the fixed shape `YYYY-MM-DDTHH:MM:SSZ`. It is pure (no
locale, no host clock, no capability), fixed-shape (one output form, no
fractional seconds), and **total**: values outside year 0001-9999 saturate at
`0001-01-01T00:00:00Z` / `9999-12-31T23:59:59Z` rather than producing year 0,
a negative year, or an error. Reverse-parsing (`String` → epoch millis) is
deferred to a later arc; there is no parse method on this surface. The
interpreter and the C runtime share one civil-date algorithm, so the string is
byte-identical across engines.

**Fixtures.** `t4_duration_ladder` pins the positive control: the five suffixes
lex to canonical millis, compose with `Int` arithmetic and comparison, and feed
`Int.to_time_str` (a `run` fixture whose output is byte-identical across the
gym's two passes). `t4_duration_refuse_mo` and `t4_duration_refuse_y` pin the
honest refusal for a calendar unit each (`check`, `E_PARSE`). The lexer and
parser rules are unit-pinned in `syntax/duration_test.go`, including the
diagnostic handoff above.

### NT-1: `Decimal<scale>` — exact fixed point, type-level scale

A `Decimal<scale>` is an exact fixed-point number carried as an `Int` scaled by
`10^scale`: `1.25` is the scaled Int `125` at scale `2`. The scale is a **type
argument**, not a value, so it is known at check time and no runtime schema is
needed. A decimal literal (`1.25`) parses to the **smallest fitting scale** from
its digits (`1.25` → scale `2`; `1.250` → scale `3`); the shapes differ and the
checker treats them as different types. Negative literals are not a form (use
subtraction); the renderer prints a sign for a negative scaled value.

```belay
rounding half_up          # the program's single scale-crossing policy

fn total() -> Decimal<2>
{
  let a: Decimal<2> = 1.25
  let b: Decimal<2> = 2.50
  a + b                    # Decimal<2>, 3.75
}
```

**The rounding policy is declared ONCE, program-level.** Scale-crossing ops
(only division and narrowing `to_scale`) inherit it; a second `rounding` line is
an `E_PARSE`, so "mixing policies" is unrepresentable rather than a precedence
puzzle. The only supported mode today is `half_up` (away from zero); any other
mode is refused at check. This is the one-idiom rule: rounding is a program
property, not a per-op flag.

**Arithmetic rules.** `+` and `-` require the same scale; `/` keeps the left
operand's scale under the declared rounding; `*` **composes** scales
(`Decimal<2> × Decimal<2> → Decimal<4>`). Mixing scales, or combining `Decimal`
with `Int`, is `E_TYPE` naming the explicit conversion — there is no implicit
widening. Comparisons (`<`, `<=`, `==`, `!=`) are Int comparisons on the scaled
values and require the same scale. Overflow follows the language's existing
ring semantics (two's-complement wrap through `uint64_t`); refusing arithmetic on
overflow remains named future work.

**`to_scale(n)` is the only conversion, and it is named.** Its target is a
literal scale (`a.to_scale(3)`), and it rescales with half-up rounding (e.g.
`3.1250` at scale 4 → `3.13` at scale 2). There is no implicit widening or
narrowing. Decimal's type is seam-owned: it is constructible only from a literal,
a same-scale op, or `to_scale`.

**The wire is the scaled Int.** An event payload declared `Decimal<scale>` binds
the incoming integer as the scaled value at the type-level scale — the existing
`Int` wire shape, so FRICTION-1 (the single wire vocabulary) stays closed and no
new event encoding appears.

**JSON capture (TF-4b).** A `body` schema field declared `Decimal<scale>` binds
a JSON number **exactly** at that scale — on both surfaces (a route body and a
foreign `-> body Schema` result). A number whose fractional digits do not fit
the declared scale is refused (never truncated), naming the field path; the
declared-scale fit is the fraction-refusal rule generalized. Numbers are
validated by conversion, so a Decimal field is **clean** (the `Int` precedent);
strings enter as `Tainted<String>`, integers as `Int`, and JSON "floats" as
`Decimal` — the decode is exact and typed end to end.

**The prover passthrough (no new solver).** Because a Decimal comparison is an
Int comparison on scaled values, the z3-free prover linearizes a Decimal-typed
variable exactly like an Int variable and decides Decimal laws at check (a law
such as `for a: Decimal<2>; a <= a` is `proven`). There is no Decimal solver and
no Decimal-specific proof fragment; the existing machinery already decides it.

**The three tiers land together.** The checker owns the grammar, scale rules,
and policy declaration; the interpreter carries `DecimalValue{N, Scale}` and
mirrors the arithmetic in `decimalDiv`/`convertDecimal`; the C tier carries a
`BEL_DECIMAL` tag with a `scale` field and a `bel_decimal` constructor whose
`bel_add/sub/mul/div`, comparisons, `to_scale`, and render mirror the interpreter
exactly. `TestDifferential` pins interp↔C byte-identical output for the
`decimal.belay` fixture (literals, `+ - * /` with composition and half-up
division, `to_scale`, comparisons, render) at both seeds. The pair this rung
starts is `Decimal<scale>` + Decimal-endpoint intervals (NT-2); both are
ratified, and NT-1 is the fast rung.

### NT-2: `Interval<scale>` — the honest enclosure

An `Interval<2>` is two `Decimal<2>` endpoints `[lo, hi]` of the **same scale**
(the scale is a type argument, mirroring `Decimal<2>`). It is the fallback rung:
the guaranteed-containment answer for computations a `Decimal` cannot close
exactly (division with a non-terminating expansion, ratios).

```belay
rounding half_up

fn third() -> Interval<2>
{
  wide_div(1.00, 3.00)   # [0.33, 0.34] — contains 1/3
}
```

**Construction is the only way one exists, and v1 intervals are never empty by
construction.** `interval(lo, hi)` takes two same-scale Decimals; a literal
`lo > hi` is a check-time refusal (`E_CLAIM`), and a symbolic `lo > hi` is a
runtime refusal. The empty interval can only arise from computation (no
solution), and v1 has no solving ops — so an empty interval is unrepresentable
here. A programming error (swapped endpoints) is deliberately distinct from a
computed emptiness.

**Arithmetic rounds OUTWARD — the containment law, "Thou Shalt Not Lie."**
`+`/`-` are componentwise and exact at the same scale; `*` takes the four
products' min/max at the composed scale (`Interval<2> × Interval<2> →
Interval<4>`); `/` takes the four quotients' outward (floor/ceil) hull and keeps
the left scale. Structural `==`/`!=` compare both endpoints. Mixing scales, or
an Interval with a non-Interval, is `E_TYPE`. `<`/`<=` are **not** defined on
intervals: intervals are not a total order.

**Zero-crossing division is refused fail-closed.** Dividing by an interval
whose `[lo, hi]` straddles zero (`lo <= 0 <= hi`) has no honest v1 enclosure
shape; the refusal names the boundary. Zero-crossing division and the
empty-interval proof are named follow-ups (they wait for solving ops).

**The escalation is explicit, never ambient.** `wide_div(a, b)` returns the
guaranteed enclosure of the exact quotient at the operands' scale — `[floor,
ceil]` outward. A `Decimal` operation never silently becomes an `Interval`; the
program declares the escalation by calling the named operation. (`wide_mul` is
omitted: Decimal multiplication is exact, so its enclosure is a point and the
interval `*` already covers it — the one-idiom rule.)

**The containment invariant.** On the **constructed-field** route the law is
provable: a `type` whose Interval field carries the claim `iv.lo <= iv.hi`,
constructed with constant endpoints, binds the concrete Decimals so the
z3-free prover decides it (`proven`, no runtime guard). The **quantified** form
(`for iv: Interval<2>; iv.lo <= iv.hi`) is honestly `unproven`: a two-variable
relation is outside the z3-free fragment (`addLE` records single-variable bounds
only). Extending it is a named future, deliberately not in this arc.

**Not in scope (honest list).** Intervals are not wire/event-bindable — they are
for computation, not events. Solving ops and computed empty intervals are
out of scope. `<`/`<=` are not defined (no total order).

**The three tiers land together.** The checker owns the type, construction, and
scale rules; the interpreter carries `IntervalValue{Lo, Hi}` with outward
`+ - * /`, `wide_div`, and render `[lo, hi]`; the C tier carries a
`BEL_INTERVAL` tag (appended last for tag stability) with the same outward ops,
`bel_interval`/`bel_wide_div`, and render. `TestDifferential` pins interp↔C
byte-identical output for `interval.belay` at both seeds, and both tiers refuse
zero-crossing division with the same message.

### RUN-3: real data (the RowStore seam + belay-db)

RUN-3 makes `db.*` answer from real data without changing the language. The
verbs a program writes are the **dialect-neutral protocol**; a trusted foreign,
`go.sqlite`, owns the dialect. SQL never appears in-language, so SQL injection
is not merely filtered — it is inexpressible.

```belay
foreign trusted go.sqlite
  (op: String) -> Row

route POST /student/:id/report
  (p: Principal<Student, Write>, db: DbCapability, id: Int)
  -> Result<Row, LookupError>
{
  db.row_for(p, id)
}
```

```console
$ belay run --as student     --foreign go.sqlite=./belay-db --db-path ./data/app.sqlite     --route 'POST /student/:id/report' --param id=1 app.belay
db: go.sqlite (sqlite foreign, persistent) backend sqlite, file ./data/app.sqlite, confinement landlock (read/write beneath ./data only)
Row{id: 1, name: "Ritchie", owner: .s1, school: .sch1, tag: .gamma, value: 909}
```

**The store is create-empty (storage-generalization §8.5, landed I5).** Declare
is DDL-from-metadata and nothing else: the wire's `declare` op
(`internal/dbproto`'s `OpDeclare`) carries the schema metadata — the table's
name and typed fields — and the child emits idempotent `CREATE TABLE IF NOT
EXISTS` DDL from it. There is no demo table, no hidden seed, no init-time rows:
a fresh mapped store holds exactly the rows the app has written. The row above
exists because the app wrote it first — through `belay new --seed`'s demo seed
route or through an insert route of its own, both ordinary Belay writes through
the real identity/write path. A store no app has written reads as the honest
missing (`LookupError.missing`), never a demo row: **the only seeding is app
source.** (The sandbox tier keeps its deterministic demo fixture — language
behavior; the child tier is create-empty by design.)

**The seam.** `interp.RowStore` is the interface the gym holds. It owns the
twelve verbs (`row`, `rows`, `count`, `rows_for`, `count_for`, `row_for`,
`insert_for` — whose collections form is the bulk call —, `update_for`,
`delete_for`, and the keyed family `upsert_for`/`row_for_key`/`delete_for_key`)
and the scope semantics with them:
admin/owner/
org filtering, the write bit, expiry, and the anti-oracle rule (an
out-of-scope read is the same answer as a missing row). `ScratchDB` implements
it unchanged, so every existing run is byte-identical. `sqliteStore` (in
`interp/dbcore.go`) implements the same interface over the foreign.

**The authcore pattern for data.** `go.sqlite` mirrors `go.auth_core`: a
declared `foreign trusted`, mapped with `--foreign NAME=path`, hash-pinned by
the existing `.belay-audit` `binary_sha256` machinery. Doctors stay out of the
language: `modernc.org/sqlite` is imported **only** by `cmd/belay-db`, so the
interpreter core and the C backend never link a database driver.

**Persistent child, framed protocol.** Unlike auth-core's one-shot invocation,
the data foreign is spawned **once per run** and keeps the SQLite connection
open. One JSON request per line on stdin, one JSON response per line on stdout;
the interpreter closes the child at process exit. A crashed or
protocol-violating child is a loud `E_FOREIGN`, never a silent ScratchDB
fallback or a fabricated missing row. A `health` handshake runs at startup, so
an unopenable database fails before any body effect. One accepted request frame
is capped at **1 MiB**; an oversized frame is discarded and answered with a
protocol error, and the child keeps serving (it does not exit on attacker-sized
input). The tagged-value codec validates at unmarshal: **exactly one** of
`i`/`s`/`a`/`b`, so a multi-pointer value is refused rather than decoded
lossily and a zero-pointer value is a loud error.

**Scope pushed down, belt kept.** A scoped request carries the scope
`{kind, owner, org, table}`. The foreign generates a parameterized predicate:
`WHERE owner = ?` for an owner-kind scope, `WHERE org = ?` for an org-kind
scope, no predicate for an admin, and no rows for any other scope or an expired
one. The interpreter re-applies the same owner/org filter in memory on the
returned rows. The WHERE clause is the authority; the in-memory filter is the
belt.

**Errors over the wire.** A miss is `missing` (the same answer for out-of-range
and out-of-scope), a write denial is `DbError.denied`, and an expired scope
reads nothing and writes nothing. The foreign never returns a distinct
out-of-scope error, so the scope cannot become an existence oracle over SQL.

**The sealed-data principle, landed as the insert path.** Rows are
**db-owned opaque values**, like `Principal`: the store stamps the identity
columns (`id`, `owner`, `school`) and `created_at` from the scope, never from
the request, so an inserted row is always the scope's own. A body cannot
fabricate a row — there is no free-standing row literal — but it can
**construct** one, and the construction is checked: a `rows` declaration names
the row's schema, and the memberwise form `Notes(title: t)` is validated
against that schema at check time (an unknown field is `E_AGG_FIELD` with a
did-you-mean list, a missing or positional one is `E_TYPE`, and a construction
with no declared schema is `E_SCOPE`). The store, not the body, owns the
identity columns. The write verbs are `insert_for` (a new row; a List argument
is the bulk call, one transaction, all-or-nothing), `upsert_for` (insert-or-
REPLACE by the declared natural key — native-atomic, the store's single
statement), `update_for`
(a merge, never a replace), `delete_for`, and the keyed delete
`delete_for_key`, each held to the same
`Principal<R, Write>` rule as every other `_for` write; a read principal's
insert is refused at the seam as `DbError.denied`. The read verbs
(`rows_for`, `row_for`, `row_for_key`, `count_for`, and the aggregates) take a plain
`Principal<R>`.

**The write surface on a route head.** The db parameter is a capability head —
`db: DbCapability`, or a narrowed interface parameter such as `db: DbRead` —
and the world's declared interface set does not decide writability: the scoped
verbs are structural on every db head, and the write authority is the
principal. So `db: DbWrite` is not the write surface (`E_WORLD` in the demo
world — use `db: DbCapability` instead); the pair that writes is `db:
DbCapability` + `Principal<R, Write>` on the route head, and the pair that
reads is `db: DbRead` + `Principal<R>`. Worked end to end:

```belay
rows Notes {
  title: String
}

body NewNote {
  title: Tainted<String>
}

role User
role Admin

scope User(id: Int) for User

# The write path: a Write principal on the route head inserts. The body's
# memberwise Notes(title: ...) is checked against the rows schema; the store
# stamps id/owner/school and created_at from the scope, never the request.
route POST /note
  (p: Principal<User, Write>, db: DbCapability)
  body NewNote
  -> Result<Row, DbError>
{
  db.insert_for(p, Notes(title: body.title.html()))
}

# The read path: a plain principal reads back through the scoped read verbs.
route GET /notes/count
  (p: Principal<User>, db: DbRead) -> Int
{
  db.count_for(p)
}
```

```console
$ belay run --as student --route 'POST /note' --json-body '{"title":"hello & <x>"}' app.belay
Row{id: 11, owner: .s1, school: ., title: "hello &amp; &lt;x&gt;"}
```

The returned `Row` is the store's stamped copy: `id` 11 is the next row, and
`owner` `.s1` with `school` `.` come from the scope, while the tainted request
string was decontaminated by `.html()` before it reached the row. A scope's
`rows_for(p)`/`count_for(p)` read back exactly the rows that scope may see —
in one run, `count_for(p)` reports the seeded rows visible to the scope plus
this one (a non-socket run reseeds the deterministic gym each time; a
persistent insert-and-read-back pair is the sqlite foreign's job — the
section's opening example reads a persisted row over `go.sqlite`). The same
loop in one body:

```belay
fn main(p: Principal<Student, Write>, db: DbRead) -> Int
{
  let _ = db.insert_for(p, Notes(title: "first note"))
  db.count_for(p)
}
```

```console
$ belay run --as student app.belay
5
```

`count_for` sees the inserted row in the same run: the four seeded rows the
scope owns, plus the one `insert_for` added.

**Bulk is collections on the verb (record-surface I3, landed).** The bulk
spelling is not a second verb: `insert_for` takes a Row **or a List of Rows** —
`db.insert_for(p, [Notes(title: "a"), Notes(title: "b")])` inserts the list as
ONE call. The parent chunks the list by measured size against the child's
1 MiB frame cap (`Rows`/`Batch`/`Final` on the wire, one op), the child holds
ONE transaction per call across the frames and commits on the last, and the
call is **all-or-nothing**: any failing record rolls the whole call back and
the refusal names the batch-relative record. No other op can interleave onto
the child mid-call (the round-trip lock), so the per-row loop is never the way
to insert several rows — the degenerate case is the one-element list, the same
verb, the same spelling. The empty list is the legal degenerate call: a live
write scope inserts nothing and answers an empty list — no frames cross the
wire.

**Nullable fields: `?` and the has-guard (record-surface I4, landed).** A
`rows` schema field may carry a trailing `?` — `title: String?` — making it
OPTIONAL in the record constructor: the omission is legal, and it rides the
wire as the key's ABSENCE (no null representation exists to send, store, or
compare against — the 4-tag vocabulary is unchanged). The read-back is
checker-proven: a read of a nullable field carries the `has(field)`
obligation, discharged ONLY by an enclosing non-negated
`when row.has(.field)` guard citation — the taint discipline applied to
absence. An unguarded read is `E_HAS_GUARD` naming the receiver, the field,
and the exact guard spelling; the guard is never a value (`row.has(.title)`
in value position is `E_TYPE`). Aggregates skip absent entries: the `avg`
divisor is the folded COUNT, never `len(rows)`, and all-absent is the empty
fact (`sum` 0; `avg`/`min`/`max` `err(LookupError.empty)`) — a PRESENT
non-Int still fails closed (`E_RUNTIME`). A nullable field may not be the key
(`E_ROW_KEY`), and a `Secret<String>?` composes: the no-echo wrap walks
present fields only, so an absent token answers through the guard's else
branch without any Secret value existing for that row.

**The natural key and the keyed verbs (record-surface I1/I2, landed).** A
`rows` schema may mark exactly one field as the table's natural key —
`sku: String key` (composite plumbing ships later; a second key field is a
check refusal). The `KeyFields` list rides the declare channel, the child's
DDL carries the UNIQUE expression index, and the keyed family joins the
scoped verbs, scoped like every verb: `upsert_for(p, row)` is insert-or-
REPLACE-ALL-FIELDS by the key — native-atomic in the child's single
`ON CONFLICT` statement, never a check-then-act pair in the program, and
REPLACE never merge (a field the source dropped is dropped; the identity
columns and `created_at` stay the row's own); `row_for_key(p, key)` reads by
the key; `delete_for_key(p, key)` deletes by the key. The key is a
WITHIN-SCOPE selector: another owner's key answers exactly like a missing one
(the scope is never an existence oracle), a denied upsert never creates a
duplicate beside, and an `upsert_for` on a keyless table refuses at check —
never a silent plain insert. The duplicate-key story: a record literal whose
key duplicates a sibling's in the same call is refused at check; a duplicate
against stored rows is the store's native conflict, surfaced as the replace
(above) — the upsert IS the duplicate-key story.

**Updates merge, never replace.** `update_for` overlays the fields a request
names onto the stored row; a field it does not name keeps its value. A partial
update therefore cannot silently drop `tag`/`value` (the earlier whole-row
replace could, and a raw second consumer did). The interpreter path already
sends the full row, so its behavior is unchanged; the wire semantics now match
that contract instead of clobbering unnamed columns. `ScratchDB.Update` merges
the same way, so the deterministic and production backends agree.

**The file is confined.** The database path is resolved in the interpreter
through the world's declared `fs_root`s (`resolveConfinedTarget`, symlink-aware)
before the child spawns; a path that escapes is `E_FS_CONFINE`. On Linux the
foreign runs through the same Landlock shim as other foreign children, with the
database's directory as the one extra read/write grant (scratch stays the cwd).
The demo world, which has no declared root, is the deterministic test surface:
there an explicit **absolute** `--db-path` is the harness affordance. A project
world always confines the file to a declared root.

**The file is the trust boundary (trusted consumer).** The SQLite file is the
real confidentiality boundary, and this section says so plainly: anyone who can
read the file has the full table, independent of the language's scope verbs.
Scope enforcement is **foreign-side**: `belay-db` pushes `{kind, owner, org, table}`
into the parameterized WHERE clause and the interpreter re-applies the filter in
memory. That governs callers that speak the protocol; it does not govern a
process that opens the file directly. A second consumer with stdio or file
access can read every row, so the unscoped raw `row`/`rows`/`count` verbs are
gated behind `--admin` — the interpreter passes it as the trusted consumer via
`BELAY_DB_ADMIN=1`, and a second consumer that starts the binary without that
opt-in is refused. That gate makes the unscoped surface **explicit**, not
secret; it is not a cryptographic boundary. Deployment must confine the file
itself: filesystem permissions plus the Landlock grant above are what keep
"scoped reads" true for an untrusted local process. The trust arc has landed its
full hybrid: **phase 1 documents and confines** (TR-1), and **phase 2 attests
the two claims** — the scope (a MAC over `kind`/`owner`/`org` with the
foreign's clock authoritative — TR-3) and the grant (`grant/v1` — TR-4).
**TR-5** makes the tier a declared part of the world and prints it at every
door. The full audit surface and the deployment checklist are in
`docs/DATA-PLANE-AUDIT.md`.

**Multi-dialect position: the Postgres engine is landed (pack-ization
increments 1–7).** SQLite is the bundled **reference** engine (`belay-db` the
reference child); Postgres is the pack-shipped alternative behind the same
`RowStore` protocol — and there is **no default engine** (storage-
generalization ruling 6): a db foreign the program actually *maps* must declare
its engine with the `engine:` clause, and one with no clause refuses at the
run/serve doors with `E_ENGINE_UNDECLARED` before any child spawns (the corpus
record `testdata/redteam/st2_engine_undeclared/` pins the refusal). The verbs stay
the language surface — nothing above the seam changes when the engine does.
The full story:

1. **The engine clause is part of the audited declaration.** A db foreign
   declares its engine with the `engine:` clause:

   ```belay
   foreign trusted go.postgres
     (op: String) -> Row
     engine: go.postgres
   ```

   The clause is checked against the **closed engine set** (`check.knownDBEngines`:
   `go.sqlite`, `go.postgres`); an unknown engine (`go.mysql`, a typo) is a
   check refusal naming the set — there is no silent fallback to sqlite. The
   clause is written into `CanonicalForeignText`, so a postgres declaration's
   `ForeignHash` differs from every sqlite declaration's: retargeting a
   program sqlite → postgres is a **human re-audit**, never an agent edit.

2. **The engine pack.** `belay/postgres` (`packs/belay/postgres/`) is an
   ordinary `pack/v1` pack whose whole checked surface is that one foreign
   declaration; admission verifies the manifest's authored foreign hash
   against the declaration in both directions. The pack ships Belay sources
   and declarations, never binaries; the consumer installs it (`belay packs
   install belay/postgres --from <tree>`, `belay packs lock`), then the human
   pins three facts in `.belay-audit`: the pack content hash (`pack
   belay/postgres sha256:…`), the declaration hash, and the child executable
   (`trusted go.postgres hash <ForeignHash> binary_sha256 <sha256>`) — the
   three-pin story. The worked wiring is `packs/belay/postgres/README.md`.

3. **The child is a distinct executable per engine.** One `binary_sha256` pin
   must never cover two dialects, so `go.postgres`'s child is `belay-db-pg`
   (`dbEngineChildren`; the bundled sqlite child `belay-db` stays the
   reference implementation). The two children speak the **same
   dialect-neutral wire** (`internal/dbproto`): identical ops, tagged
   `i/s/a/b` values, v1/v2 scope MAC tiers, the same refusal texts — proven
   op-family by op-family by the parity harness
   (`cmd/belay-db-pg/parity_test.go`), which drives the same request sequence
   against both children and asserts byte-identical responses (the one
   expected dialect-specific field, the child-side `sql` diagnostic text, is
   deleted before compare).

4. **The shared-table model, DDL from the declare op.** One table carries the
   `owner` and `school` scope columns beside a JSONB `fields` column — the
   scope is a filter over rows, not a namespace, and the anti-oracle is a
   predicate, so the RowStore parity matrix is meaningful byte-for-byte. The
   child owns the DDL idempotently, and the ONLY DDL path is the declare op:
   the wire's `declare` (`OpDeclare`) carries the `SchemaMeta` — table name +
   typed fields — and the child emits `CREATE TABLE IF NOT EXISTS` from it
   (the `ensureCreatedAt` idiom, no migrations framework). The child's table
   registry starts EMPTY at startup, and its allowlist refuses any op naming a
   table no declare op named (the child-side face of declare-first). A
   declared table starts EMPTY — no demo rows, no seed: declare is
   create-empty, and the only seeding is app source (§8.5). The child's
   `binary_sha256` pin is the trust boundary for a schema, because the child
   is the only process that sees SQL.

5. **The DSN is a sealed-store secret, not a flag.** The connection string is
   a `Secret<String>` under the fixed, engine-derived name **`postgres.dsn`**,
   provisioned by the human (`belay secrets set postgres.dsn`) and unlocked at
   run/serve (SE-2b's unlock path; `--secrets-key-file` on headless hosts). The
   resolved value is delivered to the child as the spawn env `BELAY_DB_DSN` —
   the same channel `BELAY_DB_PATH`/`SEED`/`TIER` already use — never argv
   (`ps` must not show a connect string), never the wire (the child protocol
   has no op for it and none is added), never logged or recorded. The honest
   exposure note: an env var is readable by the same UID via
   `/proc/<pid>/environ` — the accepted channel class for the sqlite
   path/seed today; the fd-3 pattern is the available hardening, flagged, not
   built for v1. A store that is missing or holds no `postgres.dsn` refuses
   loudly at the doors **before any child spawns**:

   ```text
   E_SECRET_MISSING: the go.postgres engine reads its connection DSN from the
   `.belay-secrets` store, but no store was unlocked
     hint: provision the DSN: `belay secrets set postgres.dsn`
   ```

   Never a silent fallback to the sqlite child.

6. **The store seals its fields at rest (storage-generalization §9, I6).**
   A **mapped** engine's child seals every row's `fields` blob with
   XChaCha20-Poly1305 before it touches the file, and opens it before any
   `fill*` runs — so every verdict a route answers is the PLAINTEXT value,
   byte-identical to the unsealed tier (the parity harness verifies it live).
   Sealing is the **default**; the opt-out is the bare word `plain` on the
   engine clause, part of the audited declaration:

   ```belay
   foreign trusted go.sqlite
     (op: String) -> Row
     engine: go.sqlite plain
   ```

   A `plain` word is accepted only attached to an engine clause — a stray
   `plain` on a non-engine foreign is a targeted parse refusal. There is no
   per-table opt-out: all of a store's tables are sealed or none (one audited
   path; the mis-declaration failure mode — passwords on disk in the clear —
   stays refused). The seal key is the fixed secret **`db.key`**,
   auto-generated into the unlocked `.belay-secrets` store on the first
   sealed use (the `postgres.dsn` pattern: provisioning through the store,
   never argv, never the wire, never logged), with the optional
   `db.key.prev` carrying the previous era for the dual-era read window
   (read current + previous, write current; rotation is a deployment-run
   re-encrypt, no online rotation in v1). The key rides spawn env
   `BELAY_DB_SEAL_KEY` / `BELAY_DB_SEAL_KEY_PREV`, and the declared `plain`
   opt-out rides `BELAY_DB_SEAL=plain`. The delivered-mode contract is
   fail-closed: the child's at-rest mode comes ONLY from its delivered
   configuration — a child started with neither the marker nor a key refuses
   loudly at startup (a missing delivery must never become a silent
   plaintext store), and a sealed row meeting a plaintext child (or a blob
   that fails to unseal under the loaded key) is a loud canary refusal,
   never silent garbage. A pre-I6 unsealed
   database still reads under sealed mode — its rows were already plaintext
   at rest; the row's next write seals it. A **locked** secrets store behind
   a sealed db is unreadable BY DESIGN: the doors refuse with
   `E_SECRET_MISSING` naming `belay secrets init`, never a plaintext
   fallback. (The scaffold states the mode in its emitted declaration; an
   explicit `sealed` word on the engine clause is the recorded follow-up —
   the grammar does not yet accept it.)

   **The `Secret<String>` field layer (storage-generalization §9.2.3, I7).**
   A `rows` schema may declare a field of exactly `Secret<String>` — the only
   Secret shape the layer defines (`Secret<Int>`, a container inner, or a
   union carrying a Secret alternative is `E_TYPE` at the declaration, never
   a silently plain-sealed field). The memberwise record constructor is the
   db seam: the app's own plaintext — a clean `String` — flows into the field
   with no widening and no laundering, and the 4-tag wire vocabulary is
   unchanged (the field rides the `s` tag plus the per-field `Secrecy` flag
   on the declare channel). The anti-oracle stays closed at the seam: an
   already-restricted `secrets.NAME` value NEVER flows into the field
   (`E_SECRET_LEAK` — a restricted value would ride the wire into the child
   process).

   **Per-field envelopes; the fields-only mode.** The child envelopes each
   Secret field with its own era-tagged AEAD envelope INSIDE the fields
   blob, FIRST, before the whole-blob seal — field-envelope ALWAYS, blob-seal
   unless `plain`: ciphertext survives the engine-level opt-out (the owner's
   ruling — an opted-out store is a cheaper store, never a leakier one).
   Field envelopes are AEAD under the same db key over a distinct AAD domain
   — `belay-db-seal-field/v1 <table>.<field>`, against the blob seal's
   `belay-db-seal/v1 <table>` — so the two layers share no associated-data
   space and a ciphertext spliced across layers cannot open. `plain` WITH a delivered key
   is the **fields-only mode**: blob sealing off, Secret fields still
   enveloped (the interpreter delivers the `plain` marker AND the key
   together; the both-set shape is a child that starts and serves).
   `plain` without a key stays legal only for a no-secret schema — a
   secret-bearing schema arriving with neither is refused at declare, before
   the table registers, rather than silently storing plaintext.

   **No echo.** A Secret field read back wraps as the opaque runtime value:
   every render path sees `secret(<Schema>.<field>)` and never the stored
   value — print, diagnostics, the final value, JSON. The at-rest half is
   the envelope; the read-back half is the wrap; both are pinned (the
   children's seal tests carry the stored-byte evidence, and the corpus's
   `db_secret_*` fixtures carry the program-facing half).

   **The advisory lint.** A plain `String` field whose name normalizes to the
   closed trigger list — `password`, `passwd`, `userpassword`, `username`,
   `email`, `token`, `accesstoken`, `secret`, `apikey`, `privatekey` —
   records a green, exit-neutral advisory claim suggesting `Secret<String>`:

   ```text
   field `password` is plain `String`; a name in the advisory trigger list
   suggests `Secret<String>` — advisory only
   ```

   Advisory only: the lint never refuses and changes no exit code, and a
   Secret-declared field never emits one (the type already spoke). Name
   lists are incomplete and fail silently, so the lint teaches and never
   protects — the type is the mechanism.

7. **The pool is sized for resilience, and the concurrency rider matures at I8.** `belay-db-pg` serves through a small
   bounded `pgxpool` (MaxConns 4, MinConns 1, MaxConnLifetime 30m,
   MaxConnIdleTime 5m, HealthCheckPeriod 1m) so a dropped or server-restarted
   connection is re-established instead of killing the child. The serve door
   is now **concurrent, bounded by its admission gate** (`--max-in-flight`,
   default 64 — the named `serveMaxInFlight` constant), but the child remains
   the single-writer serialization point (the db child-set at set size 1), so
   the pool never carries more than one in-flight query in practice; the pool
   is the connection layer only, never a worker pool. Pool sizing under the
   concurrent serve's burstiness is the **I8 owner question** (the rider,
   recorded 2026-12-20): nothing here pre-builds for it, and no v1 surface
   depends on it.

**CRUD limit, named honestly.** The verbs cover single-row CRUD and the closed
aggregate family (`count`/`sum`/`avg`/`min`/`max`, IT-3) within a scope. Joins,
`GROUP BY`, and cross-scope reports are **not** in the verb set; they are named,
audited foreigns or future verb extensions with their own checker and obligation
work. Pretending the scoped surface is a query language would be dishonest.

**The serve limitation is closed (RUN-4).** `belay serve` now wires the data
foreign the same way `belay run` does: `--foreign go.sqlite=...` plus
`--db-path` resolve through the world's declared roots, spawn the persistent
child once, and answer scoped routes from real SQL. A production-world route
with a `Principal` is exercised over the listener, not only at the interpreter
level. See **RUN-4: confinement + consent** below for the grant conjunction
and the self-applied kernel confinement.

### RUN-4: confinement + consent (serve reads real data under self-Landlock)

RUN-4 closes the RUN-3 limitation and makes the listener's headline true: the
server reads and writes real data, and the **kernel**, not the adapter code,
keeps it inside the world's declared surface.

**The db grant is a conjunction, not a flag.** Mapping `go.sqlite` grants the
data tier only when *all three* hold:

1. the foreign is **declared** (`foreign trusted go.sqlite`) in the served
   program;
2. the declaration is **hash-pinned** in the human-owned `.belay-audit` (the
   same grant `belay run` already enforces);
3. the database file resolves **beneath a declared `fs_root`** (or, in the
   demo world with no roots, an explicit absolute `--db-path` is the documented
   test-surface affordance).

A missing element is a loud `E_`-class refusal that names the missing element:
no declaration is an undeclared-foreign error, no pin is `E_FOREIGN`, and a
path outside every root is `E_FS_CONFINE`. No new flag creates authority; the
conjunction is the grant.

**Self-Landlock after bind.** `belay serve` binds the socket first (so `:0`
announces the real port), then applies a Landlock ruleset to **its own
process**: read/write only beneath the declared fs roots and the database file,
read/execute the system runtime, and — on Landlock **ABI ≥ 4** (kernel 6.7+) —
bind only the granted TCP port. The rule shape is the M32 foreign-tier ruleset,
but the target is the current process instead of a child. **The server is
confined by the kernel, not by our code**: an adapter bug cannot open a path or
port outside the ruleset, because the kernel denies it first. Landlock is
irreversible, which is exactly why it belongs to a long-lived server that never
needs host I/O outside those paths after startup.

**The compiled serve mirrors the same ruleset** (the C-parity arc's increment
2, C-P2-1 closed): the emitted binary confines **itself** after its own bind —
the identical FS grant set plus the ABI ≥ 4 `BIND_TCP` pin scoped to exactly
the port it bound (the resolved port, never the requested spelling), the same
loud degradation notes below ABI 4 and on kernels without Landlock, and no
opt-out. The parity harness (`backend/parity_test.go`) drives both doors — the
real `belay serve` and the emitted serve binary — through the same capability
worlds and hard-asserts the confinement outcome, the errno on the denied
operation, and the announcement notes byte-identically.

**Degradation is loud, per ABI and platform.** The server never silently serves
unconfined while claiming confinement:

| Host | Effective tier | Loud line |
|---|---|---|
| Linux, Landlock ABI ≥ 4 | filesystem + bind-port rule | none (full) |
| Linux, Landlock ABI 1–3 | filesystem only; ports unpinned | `confinement: landlock ABI N — paths only (bindable-port pin needs ABI 4, kernel 6.7+)` |
| Linux, no Landlock | user-space path checks only | `confinement: landlock unavailable on this kernel — paths only (the db path is path-checked but not kernel-enforced)` |
| non-Linux | loopback-only, path checks only | `confinement: loopback-only; the db path is path-checked but not kernel-enforced on this platform` |

A capable kernel that *refuses* the ruleset is a defect and the server fails
closed (it does not serve unconfined). The startup banner always states the
data line (`reads/writes <file> via go.sqlite (under <root>)` or `ScratchDB`),
the listen line, and the confinement line.

**The port pin is TCP-bind scoped.** Landlock ABI 4 governs `bind(2)` on TCP.
A process that negotiates MPTCP uses a different protocol path; the
filesystem ruleset remains the primary kernel backstop, and the port rule is
defense-in-depth on the bind the server actually made. The banner says
"bind TCP port N only" rather than overclaiming.

**What is wired and what is tested.** `belay serve` picks up `--foreign`,
`--db-path`, the audit/policy flags, and the world selection exactly as
`belay run` does. Over-the-wire tests pin: login → opaque cookie → scoped read
from a real `.sqlite` (200) → out-of-scope id as the same 404 (anti-oracle) →
unmapped runs stay on `ScratchDB`. The conjunction's elements are each pinned
as loud refusals, and a re-exec probe proves post-confinement writes outside
the roots fail (and, on ABI ≥ 4, that an ungranted TCP port cannot bind).

### TR-1: the trust arc opens (document-and-confine)

The trust arc's phase 1 is ratified and landed: **document the boundary, confine
the deployment, and stop the false claim.** Phase 2 (attestation) is TR-2/TR-3
and is gated on the key-provenance answer; it is **not** present yet, and no line
in the product pretends it is.

**The claim, said plainly.** The data plane's honest statement is conjunctive:

> **the file is the boundary AND the foreign trusts its caller.**

The SQLite file is the confidentiality boundary: anyone who can read it has the
full table. Scope enforcement is foreign-side and governs callers that speak the
protocol; it does not govern a process that opens the file, and it does not
attest the caller. The language's scope guarantee stops at the stdio pipe. The
full audit surface is `docs/DATA-PLANE-AUDIT.md`; the deployment checklist there
(file mode/owner, Landlock, separate uid/container) is what keeps the file
boundary real.

**The loud tier line.** `belay serve` prints it in the unconditional banner and
`belay run` prints it whenever a data foreign or grants are in play:

```text
data tier: trusted-consumer local (world local: declared local; unattested v1; keyless) — the file is the boundary
data tier: attested (world apsis: declared shared; key: supervisor-fd; tier shared; scope/v3 MAC verified, foreign clock authoritative)
```

The tier is the **world's declared `deployment:`** (TR-5), not ambient
environment state. `--deployment`/`BELAY_DEPLOYMENT` are overrides that print a
loud `WARNING … overrides world … declared deployment` when they contradict the
world. The operator therefore always sees which boundary is in force, where the
tier came from, and (in an attested tier) the key SOURCE. TR-3's downgrade rule
refuses an unkeyed claim outside a declared `local` tier.

**The raw-op gate is permanent (`--admin`, Q16).** The unscoped
`row`/`rows`/`count` verbs require `--admin` / `BELAY_DB_ADMIN=1`, the
interpreter's trusted-consumer opt-in. It is **process configuration set by the
supervisor**, a better shape than a caller-settable scope field, and it makes the
unscoped surface explicit rather than secret. It is **not sufficient in an
attested tier**: a flag a second consumer can pass is not attestation, so TR-3
removes the raw surface from the attested wire.

**The scope match is structural (S2).** A `BELAY_GRANTS` token's scope must
equal the need's normalized scope exactly; the old bidirectional
case-insensitive substring (where a `data` token matched `world local: data/`,
and a token for `local` matched it too) is gone. `*` is meaningful only in the
standing human-owned `.belay-policy` tier; a per-run token carrying `*` or an
empty scope is refused at parse with `E_POLICY` ("only a standing
`.belay-policy` grant may carry a wildcard"). Trust binds to content, never to
spelling.

**What phase 1 verified and adopted from P6-B2.** Raw ops admin-gated (both flag
and `BELAY_DB_ADMIN=1`), the exactly-one-pointer codec, the 1 MiB frame cap with
supervision, `update_for` merging named fields, and the path confinement
(`E_FS_CONFINE`). The second-consumer fixture asserts the unkeyed raw surface is
refused; the confinement fixtures assert the file path cannot escape a declared
root. The P6-001 asserted-scope class remains **documented and tier-conditioned**
until TR-3 attests it; a doc-only closure is not a closure.

### TR-2: the signing primitive (canonical claims + HMAC-SHA256)

TR-2 builds the audited-crypto primitive the attested tier will attach. **It is
not on the wire yet**: `belay-db` still accepts the v1 scope and the checker
still reads unsigned `BELAY_GRANTS`. TR-3 attaches the scope claim to the data
foreign; TR-4 attaches the grant claim to the checker. Nothing here changes a
program's syntax or a gate's verdict.

**Canonical claim encoding (TLV, fixed order).** A claim is one domain header
line followed by `tag:decimal-length:value\n` fields in a fixed order. The
length prefix means a value can never be confused with a separator; a value
carrying a line break or NUL is refused. Two encoders cannot disagree, and the
parser refuses any bytes the canonical encoder would not reproduce (`E_CANON`).

```text
grant/v1                                    scope/v3
capability:7:fs-real                        kind:5:owner
scope:18:world local: data/                 owner:2:s1
expires_at:10:1790000000                    org:0:
source:2:ci                                 write:1:0
grant_id:6:g-0001                           expires_at:10:1790000000
                                            scope_id:5:owner
                                            clock:7:foreign
                                            table:0:
```

- **Grant claim fields:** `capability`, `scope`, `expires_at`, `source`,
  `grant_id`. `source` is a signed claim, not a label; `grant_id` makes an audit
  line traceable. The capability is the normalized id, never an alias.
- **Scope claim fields:** `kind` (`owner`/`org`/`admin` — the closed set, and
  the same tokens a `scope` declaration's `kind` clause declares), `owner`,
  `org`, `write`, `expires_at`, `scope_id`, `clock`, `table`. `scope_id` must
  equal `kind`; `clock` is structurally `foreign`; `table` is the MAC-bound
  selector (empty means the claim does not narrow reach beyond the scope
  itself). The per-kind field rules hold: an `owner` claim must carry its
  `owner`, an `org` claim its `org`. **`now` is not encodable**, which
  removes the P6-001 `now:0` resurrection vector: liveness is the foreign's
  clock, never the caller's.

**MAC and domain separation.** `HMAC-SHA256(key, domain || "\n" || canonical
bytes)`, base64url on the wire. The domain labels are `grant/v1` and
`scope/v3`. The label is written twice — as the canonical header and as the MAC
prefix — so a verifier handed the wrong claim type fails the explicit domain
check before comparison. A grant MAC therefore cannot be replayed as a scope MAC
even with the same key and analogous values. Verification is constant-time
(`hmac.Equal`); a short key is `E_KEY`, malformed bytes are `E_CANON`, and a
well-formed mismatch is a refusal (never a fallback to unverified fields).

**Key provenance (the crux), fail-closed.** Attestation only helps if the key is
outside the agent's reach. The audited loader tries an explicit ladder:

1. **Supervisor fd** — fd 3 by convention, or the fd named by `--key-fd`. The
   supervisor writes the secret and never exposes a path the agent can reopen.
2. **Read-only secret mount** — an operator-mounted file (secret volume,
   `LoadCredential`, a `0400` file). A path under the repository/workspace is
   **refused** (agent-writable), as is a group/other-writable file.
3. **Keyring** — a deployment-supplied lookup (kernel keyring or secret
   service), injected as a function so the audited loader has no ambient
   dependency.
4. **`BELAY_KEY` environment** — **local tier only**, with a loud warning. The
   environment is transport, never authority; in `ci`/`shared` the loader
   refuses it even as the only source.

A configured rung that fails **does not fall through** to a weaker one: that is
the fail-closed rule. The key floor is 32 bytes; a short/empty key is `E_KEY`.
The key is never logged, formatted, serialized, or placed in an error.

**New diagnostics.** `E_KEY` — missing, weak, or refused key source (use the
supervisor channel; ≥32 bytes; never an agent-writable path). `E_CANON` — a
claim that does not re-encode canonically (separator, unknown/duplicate field,
wrong domain, malformed MAC encoding). Both carry A1 next-move hints.

**Why no wire consumer yet.** A claim primitive that changes the wire before the
deployment key story is ratified would make attestation silently optional. TR-2
ships the reviewed primitive and its provenance; TR-3 introduces wire v2, drops
the caller-supplied `now`, removes the raw ops from the attested wire, and
applies the downgrade rule (an unkeyed claim is refused outside a declared
`local` tier). Until that wire landed, the TR-1 tier line was the honest
statement; with TR-5 it names the world's declared tier and its source.

### TR-3: the attested scope (wire v3)

TR-3 attaches the TR-2 primitive to the data foreign. The tier is **declared by
the operator** (`--deployment local|ci|shared`, or `BELAY_DEPLOYMENT`), never
sniffed from the host: detection by uid or container marker is ambient and
fragile. `local` keeps phase 1 exactly (the keyless trusted consumer); `ci` and
`shared` require an attested key and a MAC'd v3 scope. The mode is **not**
either/or: v1 and v3 live side by side and the declared tier selects.

**Wire v3.** A scoped request carries `version: 3`, the claim fields
(`kind`, `owner`, `org`, `table`, `write`, `expires_at`, `scope_id`) and a `mac`
(base64url HMAC-SHA256 over the TR-2 canonical `scope/v3` bytes). **`now` is
not on the v3 wire.** The foreign recomputes the canonical claim from the
fields it received (with exactly the request's table selector as the MAC-bound
`table`), verifies the MAC in constant time, and only then builds the
`WHERE`. A bad MAC is a refusal (`E_SCOPE` at the seam); it never falls back to
unverified fields. A MAC'd message that carries a caller `now` is refused, so
the P6-001 resurrection vector is structurally absent.

**The foreign clock is authoritative.** Liveness for a v3 claim is
`expires_at` compared against the foreign's own clock (wall time; a test may pin
it at process start with `--clock-ms`, never per request). The caller cannot
move it. The interpreter still checks expiry before sending (defense in depth),
but the verifier's clock is what a second consumer cannot bend.

**The downgrade rule.** A v1/unkeyed claim is accepted **only** in a declared
`local` tier, and the preamble says so (`data tier: trusted-consumer local
(unattested v1; keyless)`). In `ci`/`shared` a v1 claim is refused with
`E_SCOPE`, not accepted with a warning: a silent downgrade would make
attestation optional in practice. The raw `row`/`rows`/`count` ops are **absent
from the attested wire** even with `--admin` (Q16): a flag a second consumer can
pass is not attestation.

**Key plumbing.** In an attested tier the interpreter loads the key through the
TR-2 ladder (supervisor fd / read-only mount / keyring), forwards it to the
foreign over an inherited descriptor (fd 3), and prints the effective key
**source** in the tier line, never material:

```text
data tier: attested (key: supervisor-fd; tier shared; scope/v3 MAC verified, foreign clock authoritative)
```

No key in an attested tier is a fail-closed `E_DEPLOYMENT` (attestation
required, no element), naming the provenance ladder; a *configured* source that
is weak or refused is `E_KEY`. The foreign refuses to start without a verifiable
key rather than run unverified. `BELAY_GRANTS` signing lands in TR-4.

**What this closes.** The pass-6 second consumer can no longer assert `Admin`,
substitute a wrong-key claim, or supply `now: 0`; a v1 claim outside `local` is
refused. The file remains the confidentiality boundary: attestation narrows the
caller trust, it does not make the file boundary disappear (see
`docs/DATA-PLANE-AUDIT.md`).

### TR-4: the signed grant (`BELAY_GRANTS` v2)

TR-4 closes the last assertion-by-environment path. The grant transport keeps
its deliberately dumb shape — who/what/where/until — but the payload is now a
**signed grant/v1 claim**:

```json
[
  {
    "capability": "fs-real",
    "scope": "world local: data/",
    "expires_at": 1767225600,
    "source": "deploy:release-42",
    "grant_id": "g-0001",
    "mac": "base64url…"
  }
]
```

The MAC is the TR-2 primitive over the canonical claim
`capability, scope, expires_at, source, grant_id` (normalized capability id, not
an alias; the scope is an exact structural id). It is the **same deployment
master key** the TR-3 scope uses, separated by the mandatory `grant/v1` domain
label: a scope MAC cannot verify as a grant MAC even with the same key and
analogous values. v1 uses one master plus domain labels rather than two
independent secrets because the label is already inside the MAC input and one
secret is one thing to provision; derived per-domain subkeys remain the
fallback for a deployment that cannot share the master.

**Verification is fail-closed.** `ParseGrantTokensWithConfig` reconstructs the
claim, verifies the MAC in constant time, and only then lets the token grant.
A forged MAC, a wrong key, a scope/v3 MAC under a grant's domain, a missing key, or a token with no
`grant_id` is **absent** with a loud `E_POLICY`; the checker never falls back to
the unauthenticated fields. An expired token remains absent with its own
`E_POLICY`. The signed `source` and `grant_id` are recorded in the preamble
(`policy: grant … from … , grant_id …, signed by supervisor-fd`), and no key
material appears there.

**The downgrade rule is now symmetric.** A plain (unkeyed) token is the v1
wire. It is accepted **only** in the declared `local` tier; `ci`/`shared` refuse
it with `E_DEPLOYMENT` (attestation required, no verified claim). An attested
tier with no key is `E_DEPLOYMENT` at resolution, before any grant is read. A
local tier may verify a signed token when the operator explicitly configured a
key source; with no key it still accepts the plain token, because the local user
is the grantor.

**Structural matching carries over.** A signed token's scope goes through the
same TR-1 matcher: normalized exact equality, no substring, no per-run `*`.
Signing does not revive the spelling heuristic. The standing `.belay-policy`
tier is unchanged: it remains the operator's wildcard (the "don't ask again"
grant), and `Covers` still returns early for it.

**The claim.** The agent can request authority, never grant it — and now cannot
forge it either. The key provenance is the trust root: a key the agent can read
is a speed bump, so an attested tier takes it from a supervisor fd or read-only
mount, never the environment.

### TR-5: the deployment matrix (tiers declared and loud)

TR-5 is the trust arc's honesty pass. It makes the deployment tier a **declared
part of the world**, gives the "attestation required but no key/claim" case its
own diagnostic, and prints the tier everywhere a data foreign or grants are in
play.

**The tier is declared in the world (primary), not ambient.** A world carries an
operator-owned `deployment:` entry:

```belay
world apsis {
  deployment: shared          # local | ci | shared
  fs_root: "./data"
  capability DbCapability: DbRead, DbWrite
}
```

An undeclared world is the local gym default. `--deployment` /
`BELAY_DEPLOYMENT` (and the foreign's `BELAY_DB_TIER`) are **overrides**: when one
contradicts the world, the door prints
`WARNING: --deployment=ci overrides world "apsis" declared deployment: local`
and then honours the explicit choice. The world is operator-owned, so a tier
typo is `E_DEPLOYMENT` at check; the world's declaration is validated with the
closed set `local, ci, shared`.

**`E_DEPLOYMENT` is its own code.** It means "the tier requires attestation but
the deployment cannot supply the element that would make the claim true" — no
signing key at tier resolution, a signed grant with no verifier key, or a plain
grant in `ci`/`shared`. Its hints always name the tier, the missing element, and
the next move (provision the key; or declare `deployment: local` if that is the
truth). `E_POLICY` stays for policy-file and malformed/forged/expired-token
matters; `E_KEY` stays for a *configured* key source that is weak, refused, or
agent-writable; `E_SCOPE` stays for a bad scope claim at the foreign.

**Every door prints the tier it is actually running.** `serve` prints it in the
unconditional banner; `run` prints it when a data foreign or grants are in play;
`check` and `proof` print it when the tier is attested or `BELAY_GRANTS` is set
(and accept `--deployment`/`--key-fd`/`--key-mount` so an explicit override is
not silently ignored); `test` inherits the same resolution through the doors it
invokes; `build` is deliberately **not a data door** (the C backend accepts no
foreigns, so there is no scope or grant claim to attest).

**The claim, once.** Local = **document-and-confine** (the keyless trusted
consumer; the file is the boundary); attested tiers = **verified claims** (the
scope and grant MACs verify before authority is used). The residual is named in
`docs/DATA-PLANE-AUDIT.md`: one master key plus mandatory domain labels
(`grant/v1`, `scope/v3`), with independent derived subkeys as the
documented fallback for a deployment that cannot share the master; a compromised
supervisor or a readable file is outside what the claim proves. `belay doctor`
— a local check of file modes, root confinement, and per-tier key presence, in a
plain-language readiness report — is the arc's named future mechanical item.

### `Session` typestate and `E_SESSION`

```belay
Session<Guest>       # pre-login
Session<Student>     # authenticated, read
Session<Student, Write>  # authenticated + CSRF-verified
Principal<Student, Write> # the handler's write authority
```

- A non-GET route with a read Principal is `E_SESSION`; a GET with a write
  Principal is `E_SESSION`.
- `db.scoped(p)` on a write principal yields `DbScope<S, Write>`; a write verb
  on a read scope is `E_SCOPE`.
- `identity.verify_csrf(session, token)` returns
  `Result<Session<R, Write>, AuthError>`; a mismatch is `AuthError.csrf`.
- **Session variance at the identity-method dispatch (the storage-arc I5
  amendment).** The identity methods (`login`/`bind`/`principal`/`logout`/
  `verify_csrf`) accept a session argument of ANY `Session<State>`: at that
  dispatch the checker skips the exact-state flow check when both sides are
  Session-headed. The runtime always accepted this — `argSession` binds any
  `SessionValue`, the route binder treats the declared state as a static
  contract on what the body may do (the store still owns the role), and the
  compiled tier's `verify_csrf` checks only the session tag + token — so the
  checker being stricter than the runtime was an inconsistency, struck
  2026-12-22. The reason the rule must exist: the elevation idiom
  (`public` route + `Session<Guest>` + `IdentityCapability` + `verify_csrf`,
  the login-template shape) needs a session that the route's declared state
  does not pin — a `Session<Guest>` route parameter binds the LIVE session when
  the cookie resolved. This is variance for the identity session parameter
  ONLY, not general session covariance: a non-Session argument is still
  `E_TYPE`, and route params / let boundaries elsewhere still flow-check exact
  states. Pinned by `check/identity_test.go`'s
  `TestVerifyCsrfAcceptsAnySessionState` /
  `TestIdentitySessionArgumentStillRefusesNonSession`.
- The write bit is the CSRF-relevant authority: a state-changing handler cannot
  obtain write authority without the core's transition.

### `live(p)` obligations and expiry

Session expiry is time-dependent, so it is a **recorded runtime obligation**,
not a proof. Every declaration with a Principal records:

```text
kind: runtime
claim: live(p: Principal<Student>)
reason: time-dependent: session expiry is not statically decidable
```

`belay check --obligations` includes it. The gym's logical clock and
`SetSessionTTL` make expiry deterministic; `identity.principal` returns
`AuthError.expired` past the TTL, and identity-bound storage calls fail closed
(scoped reads as `LookupError.missing`). `scoped_to(p, resource)` is discharged
**by scope** when the body derives a scope from `p`; otherwise it remains an
obligation. The provider's filter is still the audited boundary.

### Vocabulary ledger

| Word | M36b semantics |
|---|---|
| `no_route_without_identity` | R7 blanket + `public`/`public_write`; derived by enumeration |
| `scoped_to(p, resource)` | Provenance: a scope-derived read discharges it; otherwise an obligation |
| `live(p)` | Runtime obligation at every identity boundary; `AuthError.expired` |
| `requires_role(p, .r)` | **Deprecated**: subsumed by the `Principal<r>` parameter type |
| `expires` | **Folded** into `live` and the `Session` policy |

### Honest deviations

- The `_for`/`scoped` verbs are **structural** in the checker and runtime; they
  are not declared on the Base `DbRead`/`DbWrite` interfaces because the
  interface grammar has no type parameters and a user `impl` would otherwise be
  forced to implement impossible generic methods.
- Mid-request expiry cannot be an `AuthError.expired` value on a
  `Result<Row, LookupError>`; expiry is checked at the identity boundary and
  scoped reads fail closed as `LookupError.missing`.
- `scoped_to` provenance is partial: it records the discharge and suppresses the
  matching obligation, but it does not prove the provider's predicate.
- `at_most` is a known citation and a `public_write` requirement. T-3 gives the
  literal-cap/Int-subject shape a narrow runtime guard (over-cap is a client
  fault), but the policy claim still has no SMT encoding.

## M36c the production auth foreign

M36c closes the identity arc by giving `Identity` a production implementation
that lives outside the language, where crypto correctness can actually be
audited. The language-side contract is the same shape both tiers: app code
checks the credential (`identity.verify`, or its own db+hash), calls
`identity.login(p)`, receives a `Session`, and reads a `Principal`. The **world**
and the **audit grant** choose the implementation.

```belay
role Student
scope Student(id: Int) for Student kind owner

type AuthEvidence {
  status: String
  subject: String
  role: String
  scope_value: String      # the wire key is `scope`; `scope` is a keyword
  expires_at: Int
  token: String
}

foreign trusted go.auth_core
  bounds fs.ro(.auth_keys), net.to(.oidc_jwks)
  (op: String, id: Tainted<String>, secret: Tainted<String>) -> AuthEvidence
  accepted_risk: argon2_tuning, clock_skew, jwks_cache_age, session_store_latency

world apsis_web {
  fs_root: "./data"
  capability DbCapability: DbRead, DbWrite
  capability DbReadCapability: DbRead
  capability IdentityCapability: Identity
}
```

### The foreign returns evidence, not identity

`AuthEvidence` is a plain record. It carries a status (an `AuthError` case
name), a subject, a role, a scope, timestamps, and an opaque session token. It
**cannot** carry a `Principal`, `Session`, or `DbScope`: a foreign whose return
type names any of the three is `E_IDENTITY_FORGE`, in any position including a
`Result` payload. The interpreter's `AuthCore` backend mints the sealed values
after the core answers (`interp/identity_core.go`). Capabilities never cross
the seam.

There is deliberately **no Belay `impl Identity for AuthCore`**. The `Identity`
methods return sealed `Session`/`Principal` values, and the language has no
constructor for them; writing an impl body would require inventing the
constructor the seal exists to deny. The production implementation is the
audited foreign plus the interpreter backend, and the Belay-side authority
surface is the foreign declaration and its hash pin. This is a stated fragment
limit, not a silent gap (S2).

### Selection and the audit gate

- A run selects the production tier when the program declares `go.auth_core`
  and maps its binary (`--foreign go.auth_core=<path>`). `gym.SetIdentityCore`
  installs the backend; otherwise the seeded gym tier remains.
- `.belay-audit` pins the canonical declaration text (tier, name, parameters,
  return, bounds, accepted risks) by SHA-256. A changed declaration is
  `E_FOREIGN` ("audit grant ... does not match") until re-audited. The grant is
  system-signed (the `.belay-audit` file is transport) and must live above the
  source root. `--allow-unaudited-trusted` is the loud escape.
- The environment is scrubbed for every foreign. A **trusted** foreign may
  receive named variables via `--foreign-env NAME`; the preamble records the
  names, never the values. Sandboxed foreigns never receive them.

### The production crypto (the audit surface)

- **Passwords:** Argon2id, m = 19 MiB, t = 2, p = 1, 16-byte salt, 32-byte key,
  PHC encoding; constant-time compare; a dummy hash for unknown users; no
  password in logs or errors.
- **Sessions:** HMAC-SHA256 over a versioned claims payload; key from
  `BELAY_AUTH_KEY` (≥ 32 bytes, never hardcoded); `exp` with bounded skew;
  logout revokes by `jti` in `BELAY_AUTH_STATE_DIR` (stateless-token limit
  documented); CSRF derived from `jti` under a separate HMAC domain.
- **The memory budget is a declared knob (M39/A2):**
  `BELAY_ARGON_MAX_MIB` caps the Argon2 memory a stored hash may request. The
  default is 128 MiB, the floor is 19 MiB, and the hard cap is 1024 MiB. An
  unparseable, below-floor, or above-cap value still falls back to 128 MiB but
  the fallback is loud: `authcore` writes a line naming the rejected value and
  the budget in force (S1). The variable is read once at the auth-core process
  start; the `belay` driver does not read it. (M39b's `.belay-policy` makes the
  override a declared grant; the file is transport for the system signature, and
  the environment name remains the transport to the trusted foreign.)
- **OIDC (optional):** RS256 against a pinned JWKS; `iss`, `aud`, `exp`, `iat`,
  `nonce`, `azp`; no `alg: none`, no header-supplied key.
- The full checklist and human sign-off live in `docs/AUTH-AUDIT.md`.

### Errors and the C backend

Auth failures are values: `AuthError.denied` for an unknown user and a wrong
password, `AuthError.expired` at the boundary, `AuthError.csrf` on a token
mismatch, `AuthError.unavailable` when the core is unconfigured. A tampered
session token yields `denied`; it is never a crash. The C backend has no auth
core and refuses an identity-bound or foreign-auth program with `E_BUILD`
(interpreter + foreign harness only).

### Honest limits

- Durable revocation requires a shared state directory; without one a destroyed
  token remains valid until it expires.
- One process per foreign call means the core is stateless; a shared session
  store is future work.
- bcrypt legacy migration and the full OIDC authorization flow are noted
  follow-ups, not claimed.

### The binary pin (M37)

The `.belay-audit` grant has two independent SHA-256 pins:

```
trusted go.auth_core hash <declaration-sha256> binary_sha256 <executable-sha256>
```

`hash` pins the **canonical declaration text** (`check.CanonicalForeignText`):
tier, name, parameter types, return type, bounds, accepted risks. It answers
“did a human review this seam shape?”. It cannot answer “is this the code that
runs?” — any executable can stand behind identical text.

`binary_sha256` (optional) pins the **resolved executable**. The harness hashes
the path after `PATH` lookup and absolutization, immediately before exec, and
refuses a mismatch with `E_FOREIGN` (“binary ... does not match its audit
pin”). The check runs on the same path the harness is about to run, so PATH
resolution and symlinks cannot hide a substitution. A present pin is never
disabled by `--allow-unaudited-trusted`.

When the field is absent the grant is **declaration-only**: the run is still
allowed, but the preamble says so loudly
(`binary not pinned (declaration-only grant)`). This is a recorded posture, not
a silent claim of trust.

The two pins move independently: changing the declaration changes `hash` and
leaves the binary hash alone; rebuilding the binary can change `binary_sha256`
with no declaration change. Re-audit and update whichever changed.

The repository's own grant is TEST-ONLY and stays declaration-only: the test
suite builds `cmd/auth-core` per run, so a checked-in binary hash would be
stale. `interp/m37_test.go` computes the current hash dynamically and exercises
both the green path and the substituted-binary refusal. A deployment that ships
one artifact pins that artifact's hash in its own grant. The scope wire key
(`scope`) and the Belay record field (`scope_value`, because `scope` is a
declaration keyword) are aliased: the core emits both, the runtime prefers
`scope`, and the harness/backend fall back to `scope_value`.

### The kernel session store (AP-1)

The runtime owns sessions in-process: revocation is natural (a deleted record
cannot resolve) and the single-binary story holds. A stateless JWT cannot be
revoked ("you can't un-sign a JWT"), so the security-first story selects a
store-backed opaque token by construction — the deliberate JWT rejection.

**The record.** Each session carries: a **lineage id** (rotation descendants
share it, so revoke-by-lineage kills the family), a **session id** (the
in-process handle), the holder's **Principal** (role/user/school + write bit),
a **created** instant, an **idle-expires** deadline (the sliding window), an
**absolute-expires** deadline (the fixed cap), and a **device/profile tag** (the
remember-device credential carries its own TTL profile). The token itself is
never carried as data: the store keys on a digest (C tier) / an opaque id (gym),
and `Render` shows only the opaque `<session Role>` form — the anti-oracle rule.

**The dual TTLs.** Resolve checks **idle first, then absolute**: either deadline
passed is `expired` and the record is deleted on observation (expiry is
cleanup). A live resolve **refreshes the idle deadline** to `now + idle_ttl`
(the write-back — resolve is the one path every request crosses) while the
**absolute cap never moves**. So an active session slides forward until it hits
the fixed absolute lifetime, which no activity extends.

**The deterministic gym.** Tokens are seeded via the random capability, and
expiry is a **logical-clock comparison** (`nowMillis()`), so a trace replays to
identical session ids, lineages, and expiry decisions; the wall clock is used
only in the production foreign (the R2 `created_at` tier-clock precedent, stated
twice). A parity test asserts the two tiers agree on every record transition's
**status** (tokens differ by construction: deterministic ids in the gym, OS
entropy in the C store).

**AP-1 scope.** This increment lands the record and the store primitives
(mint/resolve/revoke, dual-TTL enforcement) in both tiers. The lifecycle verbs
(revoke-lineage, revoke-all-for-holder, the badge-checked identity-capability
surface), the freshness window, and the compiled `identity.login` dispatch case
landed in AP-2 (the dispatch case) and AP-3 (the lifecycle + freshness). The
serve transport now sets both TTLs (the idle policy is wired through the login
path).

### The lifecycle verbs and the freshness window (AP-3)

AP-3 completes A-S2's 90% core in the gym and compiled tiers. Two badge-checked
identity-capability verbs join the surface (the route's Principal requirement is
the badge; the preflight enforces role + write):

| Verb | Meaning | Source |
|---|---|---|
| `revoke_lineage(session) -> Result<Int, AuthError>` | revoke every session in the presented session's **lineage** — the rotated descendants die with the logical session; returns the count | OWASP verbatim: "all session IDs belonging to the same logical session must be revoked together" |
| `revoke_all(p) -> Result<Int, AuthError>` | revoke every session held by the principal's **holder** (user + role); returns the count — the credential-change rule: a password reset revokes all the holder's sessions | Better-Auth credential-change revocation |

**Rotation lineage.** `RotateSession` mints a fresh session id carrying the SAME
lineage and created instant, then deletes the old id (Django `cycle_key` /
OWASP session-fixation defense). A rotation is **not** a re-authentication: the
created instant is preserved, so freshness survives rotation. `revoke_lineage`
then kills the surviving descendant (and any sibling in the family).

**The freshness window — a boundary CLAIM, not a condition verb.** A privileged
route declares `requires fresh(p, window)`:

```belay
route POST /account/destroy
  (p: Principal<Student, Write>) -> Int
  requires fresh(p, 2000)
{ 1 }
```

`fresh` is in the core opaque contract vocabulary (`syntax.CoreContractVerbs`);
the prover treats it as opaque (UNKNOWN). The grammar decision (recorded): the
Base condition verbs are a *pure* value evaluator with no session/clock context,
so freshness is enforced at the route preflight exactly like the T-3
`requires at_most(N, subject)` guard — the smaller honest surface. The
**enforced shape** is `fresh(<principal-param>, <Int literal in milliseconds>)`;
any other spelling (a compound claim, a non-Principal first argument, a symbolic
window) is a proof-only assumption the guard leaves unenforced — the same stated
boundary as `at_most`. Freshness is **since the last full authentication**
(the record's `created`; re-auth flows are AP-4).

A **stale** session (older than the window) or an absent one yields the value
`Result.err(AuthError.stale)` — an authentication failure is a value, never a
crash (rule 10). Over the socket the interpreter maps it to `403` and the
compiled serve refuses with `403 AuthError.stale` before the body runs; the
re-authentication is the repair. `AuthError.stale` joins the enum alongside
`denied`/`expired`/`csrf`.

**The millisecond clock.** The compiled record now uses one millisecond instant
(`bel_now_millis(g)` = `BEL_EPOCH_MS + clock_at·1000`) for `created`, both TTL
deadlines, and freshness, matching the interpreter's `nowMillis()` — fixing a
pre-existing seconds/millis incoherence so the window literal means the same
thing in both tiers.

**The auth-core (JWT) tier.** `revoke_lineage`/`revoke_all` return
`AuthError.unavailable` there: the production auth-core store has no lineage
index and no subject → token listing in v1. The gym and compiled stores
implement both fully; an app dispatches on `unavailable`.

**v1 scope — named futures.** 2FA challenge state (the runloop-shaped state
machine), device-binding attestation, and impersonation (the admin plugin,
audited) remain named futures. `revoke_all(p)` revokes the **acting** holder's
sessions (the credential-change case); an admin revoking **another** user is the
impersonation plugin.

**The auth template pack (AP-4).** The pack half of auth pack v1 ships at
`packs/belay/auth` (canonical `pack/v1`, name `belay/auth`): the login route
template (`verify` → `login(p)`, plus the freshness-gated route), the revocation
flows (credential-change `revoke_all`, logout-everywhere `revoke_lineage`), the
remember-device exchange (`bind(device_credential)` → `login(p)`), and the
transport-config documentation (HttpOnly/Secure/SameSite at the serve seam — the
kernel issues the token, the transport carries it). The revocation flows are
`fn`s, not routes: a route-bound concrete `Principal<Student>` does not unify
with the interface verbs' rigid `R` (a checker boundary, not a kernel change).
The scaffolder (SC-1) embeds these templates as pinned fixtures.

**The project manifest (`belay.toml`, v1).** `belay new <name>` emits a minimal
TOML manifest with two keys:

```toml
name = "myapp"
toolchain = "M44"
```

`name` is the project name (also the module name of `src/<name>.belay`).
`toolchain` is the compiler version label **recorded at birth** — the upgrade
anchor from the first file (the go.mod pattern). Enforcement (a version check on
`build`) is a **named follow-up**: v1 records the pin; it does not yet refuse a
mismatch. The golden-path skeleton the scaffold emits is check-green and
run-green (the generator runs `belay pin --update --events` and `belay check`
in-process before returning 0), and the generated tree is a pinned fixture
(template drift fails CI). The data plane is identity-complete in the skeleton;
the session/login flow is auth-pack surface (`packs/belay/auth/`).

## NET-1 the net capability (the host scope)

The network authority is a host-scoped client, the `db` precedent applied to the
wire: the capability is kernel surface, the transport is the audited `go.net`
foreign (NET-2), and the pack is small.

**The declaration.** A net capability declares its host allow-list and its
transport config:

```belay
capability HttpNet: Net hosts ["api.github.com", "api.example.com"] max_response_bytes 1048576 connect_timeout_ms 2000 total_timeout_ms 8000
```

- **The host allow-list** is the SSRF story as a declaration: the deployment names the
  hosts the program may reach, and a host outside the list is refused in the type
  system. Dynamic hosts are a named future; NET-1 binds a declared string literal.
- **The config** (`max_response_bytes`, `connect_timeout_ms`, `total_timeout_ms`) is
  declared together, each a positive integer — there is **no zero default** (a zero
  cap or timeout is a fail-open hole). The size cap bounds responses (decompression
  bombs); the connect/total deadlines bound a hung peer. Retries are none in v1 (a
  caller semantic decision); redirects are refused.

**The contract.** `net.host(h)` mints a sealed `NetHost` bound to a declared host; a
Tainted host is `E_TAINT` (a user-provided host can never choose the target — the
SSRF hole closed structurally). The scoped client's verbs return
`Result<Response, NetError>`:

- `c.get(path)` / `c.post(path, body)` — `post` renders its body as JSON.
- `Response { status: Int, body: Tainted<String> }` — a 2xx is `Result.ok`;
  a non-2xx is `Result.err(NetError.status)`; a miss/over-cap is `NetError.refused`;
  a deadline is `NetError.timeout`. A `NetHost` is sealed and non-storable
  (not a record field or enum payload — it dies with the request, like DbScope).

**The deterministic test story.** NET-1's transport is **scripted**: a test installs
a response table (`host+path -> {status, body, delay}`) and the gym returns those
bytes; a miss fails closed. This is the "mockable external calls in `belay test`"
ask. The real transport is the audited `go.net` foreign (NET-2): resolve-once,
private/metadata range checks, connect-to-resolved, TLS against the original
hostname. Monocypher has no TLS, so the transport is a foreign, not the vendored TCB.

**The response decode (NET-1c).** `resp.body_json("Schema")` decodes the response
body through the SAME schema binder a request body uses — exact `Decimal` capture
included, and a fractional JSON number for an `Int` field is a refusal (never a
truncation). Two paths, one binder: on the scripted gym the transport carries a
PRE-PARSED `JSONValue` tree (the test data is structured; the interpreter parses
no text), and on `serve` the adapter installs a decode HOOK (the adapter owns the
JSON parser; the interpreter core gains no JSON library). A decode failure is the
value `Result.err(NetError.refused)`.

**The compiled tier (NET-1d).** `belay build` refuses a net program with an
`E_BUILD` naming NET-2: the kernel contract is check/run-green today, and the
compiled transport lands with the foreign. There is never a silent
check-green/build-red state.

**The `go.net` foreign (NET-2).** The production transport is the audited
`go.net` foreign (the `go.sqlite`/`go.auth_core` pattern): the app declares it
`foreign trusted go.net (op: Atom, host/path/method/body, the policy Ints) -> Row`
and the capability dispatch synthesizes the call into that surface. The kernel
declares the policy; the foreign ENFORCES it:

| Defense | Mechanism |
|---|---|
| SSRF / IMDS | resolve-once, then refuse private (RFC 1918), loopback, link-local (169.254, the metadata endpoint), multicast, unspecified — NAMING the address |
| DNS rebinding / TOCTOU | connect to the RESOLVED address; the hostname survives only for Host/SNI/cert verification |
| redirect bypass | redirects are NOT followed — a 3xx is returned as a response |
| TLS | verified against the ORIGINAL hostname (Go stdlib TLS; the TCB is the foreign's, audited, not the vendored C) |
| decompression/oversize | the body is capped DURING read; over `max_response_bytes` is a refusal, never a silent truncation |
| hang | the connect/total deadlines are enforced |

The declaration is gated by the human grant: `trusted go.net hash <sha256>` in
`.belay-audit` admits it; without the grant the trust is `E_FOREIGN`; a changed
declaration (hash mismatch) is refused naming the audit grant. The evidence
carries a `resolved` address record (the audit story; carried but not yet
surfaced to app code — a named future). The deterministic gym's scripted
transport (`Gym.SetNetResponses`) and the foreign enforce the SAME observable
contract (status/refusal semantics); the scripted path has no network, so TLS
and the range check live in the foreign.

**The net pack (NET-3).** The small A-S4 rider ships at `packs/belay/net`
(canonical `pack/v1`, `belay/net`): the JSON-API template (the meal-parse shape —
`net.host` -> `get` -> `body_json` with exact-Decimal capture) and the OAuth2-RP
code-exchange flow (`post("/token", ...)` -> `body_json`), both check-green and
run-green on the scripted gym transport (the OAuth exchange is testable without
the internet, its token-endpoint responses scripted). The boundaries: ID-token
(JWT) verification is the auth-core OIDC rider, not this pack; the retry-policy
surface is a named future. No kernel change — the flows ride the capability
(NET-1) and the audited foreign (NET-2).

## M39 the policy file (human grants are files, not flags)

M39 lands `.belay-policy`, the dangerous-operation counterpart to
`.belay-audit`. It also closes four rule-compliance findings: the silent
`--fs-real` tier, the missing P3 ledger, the silently-discarded Argon2 ceiling
configuration, and the ambient `BELAY_ARGON_MAX_MIB` knob.

### The governed-flag inventory (closed)

These six flags are the whole dangerous-operation surface. Each is a
**selection** among grants a human pre-authorized; the flag itself never creates
authority.

| Flag | Commands | Authority granted |
|---|---|---|
| `--allow-unaudited-trusted` | `check`, `proof`, `run` | accept `foreign trusted` with no `.belay-audit` grant; also accepts a sibling grant |
| `--fs-real` | `run` | real host filesystem I/O, confined to the world's declared `fs_root` directories |
| `--foreign-env NAME` | `run` | forward one named environment variable to trusted foreigns |
| `--as ROLE` | `run` | bind a seeded test-harness Principal in the demo world |
| `--no-enforce` | `run` | skip OS isolation for sandboxed foreigns |
| `--listen ADDR` | `serve` | open a loopback deployment listener (RUN-2); authorizes the transport, not the address |

Adding a seventh governed flag is a design decision: the inventory lives in
`check.GovernedFlags` and is mirrored here.

### The file

```text
# .belay-policy — grant transport (system-signed); agents must not edit this file
grant --allow-unaudited-trusted
grant --fs-real
grant --foreign-env
grant --as
grant --no-enforce
argon_max_mib 256
```

- One `grant <flag>` line per governed flag. An unknown name or flag grants
  nothing (fail closed): a typo cannot widen authority.
- `argon_max_mib <N>` is the Argon2 memory ceiling the driver forwards to the
  trusted `go.auth_core` foreign. Valid range: 19..1024 MiB. An out-of-range or
  unparseable value keeps the 128 MiB default and is reported loudly on stderr;
  the first reviewable line wins, and a duplicate is reported and ignored.
  This **moves M38's ceiling override out of ambient environment**: the policy
  value is the authority, and a run that forwards `BELAY_ARGON_MAX_MIB` by name
  without an `argon_max_mib` grant is `E_POLICY`.
- The file is resolved UPWARD from the source, bounded by the repository root
  (the nearest `.git`), exactly like `.belay-audit`: the **nearest** file inside
  that boundary is canonical, and a file **above** the repository root is
  ignored. A source with no `.git` ancestor is refused outright (`NoRepo` and
  the shared no-root hint) rather than walking into agent-writable territory.
  A `.belay-policy` in the source's own directory is agent-writable
  territory and is always refused (unless that directory is the repository
  root itself); there is no escape flag, because the escape
  would itself need policy authority.

**M40 batch 2 — status.** Both resolvers are now bounded by the repository:
nearest `.belay-audit`/`.belay-policy` inside the nearest `.git` wins, a grant
above the repository root is inert, and a source with no repository boundary is
refused (`NoRepo`). This closes the audit's root-level escape, where a source
at the repository root could skip its own file for an outer one. The fixtures
`testdata/w40_{1,3,5,6}` pin the outer-grant, no-repo, root-governs, and
nearest-wins cases at the resolver and at the CLI; the boundary remains a
**location-restricted convention** — nothing proves human authorship of the
`.git` marker or the grant file. That static-forgery variant is the documented
limit of the boundary, not a batch-4 deliverable; see § M40 below.

**M40 batch 3 — status.** The discharge is now enforced at every call site and
is independent of declaration order: a dotted call unions the interface's
`requires` with every implementor's, and the discharge marker is the OR across
implementors (see the M34 section below). The four `testdata/redteam/w40_impl_*`
fixtures and `cmd/belay/m40_discharge_test.go` pin the verdicts at the CLI. The
corpus sidecar's optional `world` field selects the gate's capability world, so
a fixture that declares its own project world can pin a verdict without editing
the fixture bytes.

### E_POLICY

A governed flag without its grant is `E_POLICY` (exit 2) at every door that
accepts it. The message names the flag; the hints say the grant is not
pre-authorized and instruct the agent to ask the human to add the line. The
command line never suggests self-authorization.

### The loud preamble

`belay run` records each governed grant and its authorizing file before any
body effect:

```text
policy: grant --fs-real pre-authorized by /repo/.belay-policy
fs: real host I/O confined to declared roots [/repo/data]
```

The `--as` banner, the `--no-enforce` degradation warning, and the trusted-tier
harness lines continue to appear as before. The sandbox tier emits no `fs:`
grant line, so the two filesystem tiers are no longer indistinguishable in
their output.

### The other compliance fixes

- **The soundness-retraction ledger** is § Soundness retractions above
  (M22/M26/M34), referenced from P3's rule text.
- **Unavailable auth evidence carries a reason.** `authcore.Evidence.reason`
  names the configuration failure (malformed `BELAY_AUTH_USERS`, missing
  `BELAY_AUTH_KEY`) and `cmd/auth-core` echoes it to stderr; the status remains
  `unavailable`, which is still a value the caller handles.
- **The demo CSRF scheme is a claim.** The gym's test-tier token is
  `demo-csrf-<subject>`; the production foreign derives its token from the
  session `jti`. Both spellings are documented where `verify_csrf` is
  described.
- **`belay proof` records an empty selection.** A claim-free file prints
  `proof: nothing considered (no contract claims or laws in the input)` after
  the zero counts, instead of leaving the emptiness implicit.

## M40 the trust root is bounded by the repository (final)

M40 closes the rule-compliance audit's four families in four batches. The
claim is deliberately narrow: each door enforces the rule it advertises, and
the grant files are bounded by the repository. The `.git` boundary remains a
location convention, not a signature (stated at the end of this section).

### The four batches

| Batch | Closes | Evidence |
|---|---|---|
| b1 | **S1 at the doors.** A `DbScope` escaped through construction, channel element types, and `spawn` arguments; `belay build` lowered without the shared gate, so a rejected program could become a binary | `check/w40_scope_spawn_test.go`, `testdata/redteam/w40_scope_spawn_{escape,ok}.belay`, `cmd/belay/build_test.go` |
| b2 | **S2 for the grant files.** Both resolvers walk nearest-first inside the nearest `.git`; a grant above the repository root is inert; a source with no `.git` ancestor is refused (`NoRepo`) | `testdata/w40_{1,3,5,6}`, `check/w40_fixtures_test.go`, `cmd/belay/w40_gate_test.go` |
| b3 | **The discharge at dotted calls.** The obligation is the union of the interface's `requires` and every explicit implementor's; the discharge marker is the OR across implementors, so declaration order cannot change a verdict | `testdata/redteam/w40_impl_*`, `cmd/belay/m40_discharge_test.go` |
| b4 | **The declared positions and the smaller scope gaps.** Record fields, nested `List<DbScope<...>>`, and enum payloads are storage and are `E_SCOPE`; `public_write` clean-input is recursive; a scoped row key is checked against the scope's declared key type | `check/m40_scope_decl_test.go`, `testdata/redteam/w40_{scope_in_record,scope_in_record_ok,public_write_composite}.belay` |

### Declared positions (batch 4)

M36b's R6 rule already said "not a record field", but the checker enforced only
the return, channel, and spawn positions. A declaration is storage: a scope
copied into a record field or an enum payload can be returned, spawned, or
retained past the request that derived it. Batch 4 walks every declared field
and every enum payload, follows named declared types (with a recursion guard),
and reports `E_SCOPE` at the declaration:

```text
E_SCOPE  a scope cannot be stored; derive it where used, from a Principal
  hint: `Holder` declares a `DbScope` field: a record is storage, and a scope dies with its request
  hint: pass the Principal and derive `db.scoped(p)` in the body; keep the record free of authority
```

`w40_scope_in_record` pins the reject (field, nested generic, and payload in one
file); `w40_scope_in_record_ok` is the positive control (the record holds only
ordinary data, and the handler derives and immediately uses its own
`db.scoped(p)`).

The same batch makes the smaller scope claims true:

- `public_write` input validation is **recursive**: a clean `List<String>`, a
  `Map<String, ...>`, or a declared record with an untainted `String` field is
  `E_SESSION`, exactly like a bare `String`. A `Tainted`/`Validated` wrapper or
  a `taint` field marks the value and stops the walk. The repair is to composite
  over `Tainted<String>` leaves.
- A scoped row verb (`row`, `update`, `delete`, and the `_for` forms) checks
  its key against the key type the scope declares (`scope Student(id: Int)`);
  a mismatch is `E_SCOPE` naming both the argument type and the declared key.
  The request id is a key within the scope, never an owner id. When a union
  role or an unmapped role leaves no single key, the check falls back to
  well-formedness rather than inventing a rejection.

### The boundary and its limit

The trust root is **bounded by the repository**. `ResolvePolicy` and
`ResolveAuditConfig` walk nearest-first, stop at the nearest `.git` ancestor,
treat the nearest grant inside that boundary as canonical, ignore a grant above
the repository root, and refuse a source with no `.git` ancestor (`NoRepo` plus
the shared no-root hint). A `.belay-policy` or `.belay-audit` beside the source
is agent-writable and is refused unless the source directory is the repository
root itself.

The limit is explicit: **the `.git` boundary is a path convention, not a
signature.** Nothing in the resolver verifies that the `.git` entry or the grant
file is human-authored, so an agent with write access to the repository can
still forge both (the audit's F2 static variant). The accurate claim is
"bounded by the repository", not "unforgeable". The discharge check (batch 3)
has its own documented limit: `RequiresDischarge` is **per function, not per
call site**, so one guard-dropping body makes every undecided call to that
function an error; per-call-site discharge is the next increment. The separate
findings around `--allow-vacuous`, the ambient TTL, and `Validated<T>` are
different audit families and are not claimed by this four.

### `--as` and policy ordering

`--as ROLE` is a governed flag, but its usage and demo-world validation runs
**before** `ResolvePolicy` (`cmd/belay/run.go:99-155`). An unknown role or a
non-demo world is the local `E_WORLD`/usage error, not `E_POLICY`; a well-formed
`--as` in the demo world still requires `grant --as` in the repository's
`.belay-policy` before it can bind identity.

## M42 the request artifact: authority needs are legible

M42 makes a missing governed capability a **structured request**, not a dead
end and not agent prose. The checker already knows what the program declares and
which authority the selected world and the human grant files provide; batch 1
turns the difference into one plain-language work item that a human conversation
can cite.

### The request

`belay check --obligations` includes `kind: "grant"` items in
`obligations.json`. A grant item carries the M33 shape plus three fields:

```json
{
  "surface": "src/report.belay:8",
  "kind": "grant",
  "claim": "grant --fs-real",
  "reason": "the report route reads `notes/report.txt` under the world's `data/` root",
  "what_would_decide_it": "ask the human to add `grant --fs-real` to .belay-policy (human-owned, above the source), then run with `--fs-real`",
  "request_id": "req-6d2f0a1c9b8e4f70",
  "capability": "--fs-real",
  "scope": "world local: data/"
}
```

The reason is **machine-derived from the program's own declarations**, never
from a comment or an agent's message: the route or function name, the fs verbs
and literal paths, the declared world roots, and the trusted foreign name. The
same derivation applies to the other authority doors:

| Need | `capability` | `scope` | Source |
|---|---|---|---|
| real filesystem I/O | `--fs-real` | world + declared roots | fs-root world and fs capability use, or an unsatisfied `FsCapability` call requirement (`E_NO_CAP` on a governed head) |
| a boundary that would be `E_FS_CONFINE` | `fs_root` | world + escaping path | a literal fs path outside every declared root |
| a trusted foreign | `trusted foreign` | foreign name | a `foreign trusted` declaration with a missing or stale `.belay-audit` hash |
| a governed command-line flag | the flag | project policy | `E_POLICY` before a project loads |

`request_id` is a deterministic hash of `(capability, scope, reason)`. It
deliberately excludes file paths and line numbers, so the same program yields
the same id across runs, working directories, and display names.

A request never changes the exit code. It is a work item, not a verdict: the
gate still rejects what it rejects, and a request is not a grant.

### The consent model

The agent can **request** authority; it can never **grant** it. The grant files
(`.belay-policy`, `.belay-audit`) are human-owned transport, bounded by the
repository (M39/M40), and the request artifact names the line the human would
add. `E_POLICY` now points at the request (“this capability was requested; ask
the human to allow it — see obligations.json”).

- **Local run: the human running the command is the consent.** A person who
  invokes `belay run --fs-real` has already made the authority decision; the
  policy grant records that decision and the preamble names it.
- **Online chat: the claim headline is the permission prompt.** In an agent
  conversation the human cannot see a command line, so the artifact's
  capability, scope, and plain-language reason are what the surface renders as
  the permission prompt. The headline itself lands in batch 2; batch 1 ships
  the legible request it will render.

Batch 2 is the headline, batch 3 is the environment grant, and batch 4 is the
sealed defaults and the landing.

## M42 batch 2: the claim headline

Batch 1 made a missing capability a structured request. Batch 2 turns the whole
checked program into one **claim headline**: a compact, deterministic summary a
non-expert can read before authorising a run. It is T8's compact machine-derived
handoff, and it is the face of P1 — if the signature is the review surface, the
headline is what the review surface says about *this deployment*.

### What the headline contains

Every line is projected from the program, its selected world, and the human
grant files. Nothing is authored by the agent and nothing is free text.

| Line | Source |
|---|---|
| routes | the derived route law: total, public, public_write, and the law text itself |
| world / tier | the selected world; `demo` is the sandboxed gym, an fs-root world is real-filesystem-capable, a rootless project world is check-time only |
| capabilities | authority heads required by signatures and satisfied call requirements, rendered with a short plain-language phrase |
| needs | batch 1's un-granted requests (`request_id`, capability, scope, reason) |
| granted | only policy/audit grants that actually cover a need the program has |
| laws / obligations | central laws declared and obligation counts by class (`contract`, `law`, `field-claim-guard`, `runtime`) |
| sampled | sampling counts when a door samples; `belay check` does not, so it is omitted there |

The plain form is what a human reads:

```text
headline: report.belay
  routes: 1 route, 0 public, 1 public_write — no_route_without_identity: ...
  world: local — real filesystem (declared roots)
  declared roots: data/
  capabilities: filesystem access (FsCapability)
  needs:
    --fs-real — the report route reads `notes/report.txt` under the world's `data/` root
  laws: 0 declared
  obligations: contract 0, law 0, field-claim-guard 0, runtime 0
```

The machine form is the same `check.Headline` struct as JSON. `belay check
--headline` prints the plain form; `--headline-json` prints the JSON. Both
replace the ordinary check summary on stdout when selected, so the surface stays
unambiguous. A governed `belay run` (a run that records `--fs-real`, `--as`, or
another grant) prints the same headline in its preamble before the grant lines
and before any body effect.

### Stability and the consent model

The headline is **byte-identical for the same program**. Every slice is ordered
(capabilities sorted, requests in derivation order, obligations in the fixed
class order); nothing iterates a map. The same property makes the online-chat
permission prompt safe to diff: a changed headline means the program's authority
claims changed, not that the renderer reordered them.

The consent model is unchanged from batch 1:

- **Local run: the human running the command is the consent.** The headline and
  the grant preamble are the record of what that decision covered.
- **Online chat: the claim headline is the permission prompt.** A chat surface
  renders the headline — routes, tier, capabilities, needs, laws — as the thing
  the human approves. The surface itself is the deployment's job; the language's
  job is to make the claim legible and stable enough to prompt on.

Batch 3 is the environment grant, and batch 4 is the sealed defaults and the
landing.

## M42 batch 3: the environment grant

Batch 3 adds the second consent tier. The standing `.belay-policy` file is the
**don't-ask-again** tier: a human reviewed it above the source, and it covers
every run in the repository. A per-run token is the **this-run-only** tier: it
arrives in the run environment, names exactly what it covers, and expires.

### The token

> **TR-1/TR-4 supersede the v1 details below.** Scope matching is normalized
> exact equality (never substring), a per-run `*` is refused, and the token now
> carries a `grant_id` + `mac` signed under `grant/v1`. See **TR-4: the signed
> grant** for the current wire and verification rules.

`BELAY_GRANTS` is a JSON array. The shape is deliberately dumb — who/what/
where/until, with no policy grammar:

```json
[
  {
    "capability": "--fs-real",
    "scope": "world local: data/",
    "expires_at": 1767225600,
    "source": "deploy:release-42"
  }
]
```

- `capability` is the governed authority (`--fs-real`, `--allow-unaudited-trusted`,
  `trusted foreign`, ...). It may be spelled with or without the leading `--`.
- `scope` is where it applies. `*` or an empty string is a wildcard; otherwise
  matching is the same substring rule the request artifact uses (`local` covers
  `world local: data/`).
- `expires_at` is unix seconds. It is **required**: a grant must say until.
- `source` is provenance for the human and the preamble, not authority.

Resolution order is the environment then the standing file. `GrantsFlag` and
`Covers` consult both tiers; a per-run token covers only the invocation that
carried it. `--fs-real` and audited-foreign needs both resolve against both
tiers. The checker never reads a grant from an agent-writable path: only the
process environment and the upward-resolved `.belay-policy`/`.belay-audit`
files are sources.

### TTL and revocation

`expires_at` is checked when the policy resolves, before any grant is honoured.
An expired token is **absent** and produces a loud `E_POLICY` diagnostic naming
the capability, scope, expiry, and source; the run door exits 2, like the other
policy refusals. Malformed JSON, a missing capability, or a missing expiry is
the same fail-closed shape. TTL is the only revocation in v1: there is no
revocation list, no refresh, and no re-signing path.

A per-run token that matches no real need is reported as **unused** (“nothing
unaccounted”). Standing policy grants are not called unused: they are the
reusable tier and may cover another program.

### T7: the session TTL is policy-owned

The ambient `BELAY_AUTH_TTL_SECONDS` knob is retired as authority. The human
policy declares `session_ttl_seconds N` (validated to 1..86400 seconds); the
driver forwards that value to the trusted auth foreign. If the ambient variable
is still set, the driver prints a loud deprecation and ignores it. An invalid or
duplicate policy value keeps the auth core's default in force and is reported
loudly.

**R4: the demo tier honors the same policy, and the clock steps per request.**
`belay run` and `belay serve` now install the policy's `session_ttl_seconds`
into the gym's session store too (the 12 h gym default remains only when no
policy sets a value). Because a listener may serve far longer than a wall-clock
test wants to wait, `serve` advances the gym's **harness** clock **exactly one
step per request that reaches the runtime** — one `clockStepMillis` (1 s), the
same unit `clock.now` uses. The step is **per request count, never per
wall-clock instant**, so an identical request sequence observes identical
timestamps and deterministic replay survives. A request refused at preflight
never runs a body and never advances the clock; `belay run` is a single-shot
program, not a request stream, so only `serve` takes the per-request step.

The logical clock is **split** (P7-B4a, D-T-c). The per-request step advances a
**harness-owned** counter that the program cannot reach; `clock.now` reports a
value that includes that step **plus** the program's own observations, so every
observed timestamp is byte-identical to the pre-split single counter. **Expiry
reads the harness step alone**: a program spinning `clock.now` moves only its
own observation counter and cannot advance the authority. The result is that a
small policy TTL can fire on serve — the session resolves `AuthError.expired`
(401) once the accumulated **request** steps pass the TTL — while a public
program that observes the clock many times cannot mass-expire live sessions.

### Transport

The v1 transport was **UNSIGNED**; **TR-4 signs it** with the audited TR-2
`grant/v1` primitive. A plain token survives only in the declared `local` tier
(the trusted-consumer downgrade), where the local user is the grantor. In
`ci`/`shared` the token carries a MAC and a key from the TR-2 provenance ladder;
a forged or unauthenticated grant is absent with `E_POLICY`. The environment is
transport, not authority, wherever attestation is required.

Batch 4 is the sealed defaults and the landing.

## M43 the ledger is structural and the verdict is content-bound

M43 closes two stability gaps without adding language surface.

### The kernel spec is bound by hash

`belay proof --verdict <path>` used to record the flag and consume nothing, so
the "reviewed kernel spec" was a spelling, not a trust input. Since M43 the spec
is bound to its content (S2): the proof computes the file's SHA-256 and records
`{path, hash}` in a `.belay-sha256` sidecar beside the spec, and prints the pair
in its preamble (`verdict: kernel spec <path> sha256 <hash>`). A later proof of
the same path compares the recorded hash with the current bytes. Equal bytes
proceed (and the hash is re-recorded); different bytes are `E_VERDICT_DRIFT` and
exit 2 — the proof was reviewed against the old content, so the new content is
unreviewed and must be re-reviewed. The repair is human re-review, which
re-records the hash; no flag silently re-pins. Omitting `--verdict` leaves the
proof output unchanged.

### The retraction ledger is structurally pinned

The P3 ledger (§ Soundness retractions) is parsed structurally by
`cmd/belay/m43_ledger_test.go`: every entry must carry an id (`M<n>`), the
retracted claim, and the replacement rule, and the test asserts the exact set of
entry ids. Prose can change freely; there is no golden text. The set is
**append-only**: the pinned set is the current one, so removing an entry requires
a deliberate test edit, and that edit is a **P3 event** (a retraction of the
ledger itself) that must ship with its own ledger entry. The ledger is
load-bearing, not documentation: the corpus considers it on every `belay test`.

## M42 batch 4: sealed defaults and the landing

Batch 4 closes M42 by making the built-in defaults **sealed** and by naming
where the arc stops. A default is a maintainer decision fixed at build time.
Like `Principal`, it has no runtime constructor: no flag, policy line,
environment variable, or program can rewrite it. A deployment can request an
exception through the human-owned policy inside the ceilings, but the default
posture itself is not agent-writable (A2: knobs declared, not ambient; P4:
policies provable, mechanisms auditable).

### The sealed register

`check/defaults.go` is the single register. Every value carries the maintainer
decision it seals:

| Sealed default | Value | Decision |
|---|---|---|
| `DefaultArgonMaxMiB` | 128 MiB | the reviewed Argon2 budget; 1 GiB was an attacker-controlled DoS |
| `ArgonMinMiB` | 19 MiB | the OWASP Argon2id memory floor |
| `ArgonMaxMiB` | 1024 MiB | the hard per-verification cap |
| `DefaultSessionTTLSeconds` | 900 s | the auth core's 15-minute session lifetime (T7) |
| `SessionTTLMaxSeconds` | 86400 s | the 24-hour session cap (T7) |
| `GovernedFlags` | the six flags | the whole trusted surface (M39; `--listen` added RUN-2); the sealed default is "none granted" |

The values are **structurally pinned**: `check/defaults_test.go` asserts each
exact number and the flag order, and cross-checks authcore's runtime constants
so the two packages cannot fork. A value change is a deliberate maintainer act
that must edit the pin in the same commit and say why the default moved. These
are load-bearing policy, not tuning constants.

### Loud provenance

A default that is actually in force is not silent. When the trusted auth core
is in play, the run preamble records each unset policy value with the existing
line shape:

```text
policy: sealed default argon_max_mib 128 MiB (maintainer-sealed; no policy override)
policy: sealed default session_ttl_seconds 900 s (maintainer-sealed; no policy override)
```

A policy override replaces its default line with the established grant line
(`policy: grant argon_max_mib N pre-authorized by …`). An invalid value was
already loud; it now names the sealed default it falls back to. A run without
the auth core emits neither line, so the sandbox tier stays byte-identical.

### The M42 model is complete

The four batches form one consent pipeline:

1. **Request** — a missing capability is a structured `grant` obligation with a
   machine-derived reason; the agent can request, never grant.
2. **Headline** — the checked program becomes one deterministic claim surface a
   human can approve before a run.
3. **Environment grant** — a per-run, TTL-only token tier beside the standing
   human-owned policy file.
4. **Sealed defaults** — what neither tier overrides is fixed by maintainers,
   recorded loudly, and structurally pinned.

The consent model is unchanged: on a local run the human invoking the command,
plus the grant preamble, is the consent; in an online chat the claim headline is
the permission prompt. The request artifact is what the agent may ask for; the
defaults are what it may never rewrite.

### Where M42 stops

v1 transport for the per-run tier remains **UNSIGNED**. The signing service is a
**bolt-on add-on arc**, not core: a deployment that needs origin proof adds a
small audited service behind the existing token shape, exactly as the auth core
sits behind a declared interface. The language keeps the token grammar dumb and
the defaults sealed; signature infrastructure is deployment, not a new policy
language. That closes M42.

## Status: M44 (telemetry — the tool that checks everything sends nothing)

M44 closes T10 (measured feedback) under the posture the user ratified (D-T1):
**zero egress**. The design statement is also the claim, and it is load-bearing:

> **the tool that checks everything sends nothing.**

There is no upload path in v1 — not enabled, not opt-in-coded, not behind a
flag, an environment variable, or a build tag. The `telemetry` package imports
nothing from `net`; a test parses the package's real import declarations
(including its test files) and fails on `net`, `net/*`, or `golang.org/x/net`.
If the only package that knows where measurements go cannot dial out, no
measurement can leave the machine.

### What is counted

The store is local JSONL at `$XDG_STATE_HOME/belay/telemetry.jsonl` (default
`~/.local/state/belay/telemetry.jsonl`; `BELAY_TELEMETRY_PATH` relocates it for
tests). Every record is `{ts, run_id, event, door, outcome, count,
duration_ms}`. `run_id` is random per invocation — it is not a persistent
identity, and nothing links two runs.

| Event class | Outcomes |
|---|---|
| `gate` (`check`, `proof`, `test`, `build`) | exit class: `ok`, `io`, `reject`, `unknown`, `stopped`, and a coarse `duration_ms` in 10 ms buckets |
| `run` | exit class, with `E_FUEL` promoted to its own `fuel` outcome |
| `serve` | response classes `200`, `400`, `401`, `404`, `500`; plus `login_budget_trip`, `token_eviction`, `login_client_eviction`, `frame_rejection`, and `client_fault` |
| budget/cap | the exhaustion and cap events above, surfaced separately by the summary |

Serve counters are aggregated in memory under their own mutex and flushed once
on shutdown; a request never writes a telemetry file on the hot path. Gate and
run doors emit one event per invocation.

### What is never counted

Never a path, file name, file content, query string, credential, token, agent
prose, program text, or diagnostic message. There is no field for them, and the
event constructors take classes and integers only. The struct is the contract:
a future field that could carry user data is a deliberate schema change, not an
accident of an error string.

### The store is bounded

`MaxBytes` is a sealed 5 MiB cap (structurally pinned by
`telemetry/telemetry_test.go`, the M43 pattern applied to our own state). An
append that would cross the cap first drops the **oldest complete lines**,
sweeping from a line boundary so a reader never sees half an event. The store
therefore has a stated maximum: the gym's sessions lesson, applied to ourselves.
The history is a suffix, not an archive; it is not a product dataset.

### The declared off knob

`BELAY_TELEMETRY=off` disables emission (A2: knobs are declared, not ambient).
The switch is documented, and when it is set the driver prints a loud startup
line saying local counters are not written. An unrecognized value is reported
and leaves emission on rather than silently disabling. There is no `--upload`
control because there is no upload code.

### The consumer surface

`belay telemetry` prints counts by class and outcome, the last-run line, and the
budget/cap events. `--json` prints the same shape for agents, which is T10's
point: the agent reads its own measured feedback locally, without a service in
the loop. Producing the summary opens a file and writes stdout.

### Where M44 stops

Upload may become a **named future arc**, built the way the audited auth core
and the quarantined `belay-db` foreign were built: a separate, audited,
declared boundary behind an interface, with its own consent surface and its own
threat review. It does not exist today, and nothing in the binary dials out.
The zero-egress claim is not a default that a setting can flip; it is the v1
design, and changing it is a new arc that must argue for itself in public.

## IT-1 the collection loop (the default iteration shape)

`for x in xs { ... }` walks a finite `List<T>` exactly once, in list order; the
`Map<K, V>` form is `for k, v in m { ... }` in sorted key order. The trip count
is `len(xs)` (or `len(m)`) by construction, the body is effect-only (it must
produce `Unit`), and there is no `break`/`continue`/`return`/`goto`: every
element is visited exactly once. Each visit charges one fuel tick. A loop whose
body tries to carry a value is `E_TYPE` (accumulation is the aggregation family,
not a loop variable), an early exit is `E_LOOP_ESCAPE`, and a non-collection
source is `E_ITER_NOT_COLLECTION`. Nesting is legal; the product is the bound.

## IT-2 the counted loop's bound (`at_most` is the contract)

**Surface.** `for i in 0..n at_most(N) { ... }` iterates the half-open range
`[0, n)` (generally `lo..hi`) with the index bound as `Int`. `hi < lo` is zero
trips, not an error; `lo`, `hi`, and `N` are evaluated once, before the loop.
The counted form is for effects over a numeric range; a data walk is the
collection loop, and building a list is the comprehension.

**The bound is not optional.** A counted loop without `at_most(N)` is
`E_LOOP_UNBOUNDED`, a hard check error: the declared cap IS the loop's fuel, so
a loop with no cap has an ambient cost. The diagnostic offers the two bounded
alternatives (a collection loop, or recursion with `requires decreases(xs)`).

**One word, two positions.** `at_most` means "at most N" in both places it
appears: the loop header is a structural bound, and the contract line
(`requires at_most(cap, subject)`, the `public_write` rate cap) is a policy
claim. The header bound emits the same inequality as a derived contract clause,
`ensures at_most(N, hi - lo)`, recorded on the function summary — the agent
writes the bound once, in the header, and the checker writes the claim (P1).

**Proof door: PROVEN or UNKNOWN, never a synthetic pass.** The z3-free interval
prover decides the derived claim when the range and cap are literal or
bounded (`for i in 0..10 at_most(20)` is PROVEN). A symbolic trip count
(`for i in 0..n at_most(10)`) is UNKNOWN with an honest reason; `belay proof`
reports it as an obligation (exit 3 per the matrix), and the runtime guard is
what enforces it. The bound is a field-claim-guard-class obligation, not a
contract that every symbolic loop must statically satisfy.

**Runtime: check the bound before start, fail closed on exceed.** At loop entry
the interpreter (and the C binary) affordability-check the declared `N` ticks
against the remaining budget: if the budget is below `N`, the loop fails with
`E_FUEL` **before the first body step**. This is a pre-check of the declared
**header** budget, not a deduction and not a reservation of the body's cost:
the loop's header ticks and the body's own work charge the global `--fuel` as
they execute, so a body that exhausts the budget can still stop mid-loop with
`E_FUEL` after earlier effects. `at_most(N)` caps trip count, not body cost;
size `--fuel` for the body, or keep expensive effects outside the loop. If the
real trip count exceeds `N`, the loop stops with
`LoopError.bound_exceeded` (`E_RUNTIME`, exit 4), naming the actual count and
the declared cap. It **never truncates**: silently stopping at
`N` would lose work the program named. The C backend emits the same reservation
and guard (`bel_rt_loop_trips`); an emitted counted loop never truncates, and a
program that cannot carry the guard is refused rather than miscompiled.

## IT-3 the aggregate verbs (count and its siblings)

`count` is no longer alone. The aggregate family is closed — `count`, `sum`,
`avg`, `min`, `max` — and it is a verb family, not a user-facing `fold`: a new
aggregation is a new named verb with a lemma, never a lambda. The receiver names
the set; the verb names the aggregate.

**Two receivers, one rule: the scope does the proving.** On a `DbScope<S>`, the
aggregate reads exactly `rows()`'s set — the same provider predicate, the same
role → scope derivation, the same `live(p)` check, reads only. There is no
aggregate-specific widening path and no "aggregate over all rows" verb. The raw
capability carries the one-shot forms beside `count_for`:

| Receiver | Verb | Type | Empty set |
|---|---|---|---|
| `DbScope<S>` | `count()` | `Int` | `0` |
| `DbScope<S>` | `sum(field)` | `Int` | `0` |
| `DbScope<S>` | `avg(field)` | `Result<Int, LookupError>` | `err(empty)` |
| `DbScope<S>` | `min(field)` | `Result<Int, LookupError>` | `err(empty)` |
| `DbScope<S>` | `max(field)` | `Result<Int, LookupError>` | `err(empty)` |
| `DbRead` (raw) | `sum_for(p, field)` | `Int` | `0` |
| `DbRead` (raw) | `avg_for(p, field)` | `Result<Int, LookupError>` | `err(empty)` |
| `DbRead` (raw) | `min_for(p, field)` / `max_for(p, field)` | `Result<Int, LookupError>` | `err(empty)` |
| `List<Int>` | `sum()` | `Int` | `0` |
| `List<Int>` | `avg()` | `Result<Int, LookupError>` | `err(empty)` |
| `List<T: Ordered>` | `min()` / `max()` | `Result<T, LookupError>` | `err(empty)` |

The `List.min()`/`List.max()` rows generalize the existing IT-3 Int aggregates
(no second method name): the receiver may be `List<Int>` or `List<String>`.
Ordering is the pinned `<` — String is byte-lexicographic, the same comparison
the interpreter and the C runtime share. `Ordered` statically also admits a user
`impl Ordered for Foo`, but the runtime has no compiled comparison for it, so
`List<Foo>.min()` is refused honestly (`E_TYPE`) instead of dispatching to a
comparison that cannot exist. Map the elements to Int or String first.

### Scalar `min` / `max` (EG-3)

The free pair `min(a, b)` and `max(a, b)` is total, pure, allocation-free, and
branchless over the same pinned `<`: `Int` and `String` (byte order). It is a
kernel-narrow primitive, not a general `fold`. The selection on equality is
`min → b`, `max → a`, mirroring the C selectors.

The pair carries **summary claims** in the `at_most` pattern: the checker
records `min(a,b) <= a and min(a,b) <= b`, totality
`min(a,b) == a or min(a,b) == b`, and associativity
`min(min(a,b),c) == min(a,min(b,c))` (mirrored for `max`). The z3-free prover
decides them by the bounded two-case total-order split (`a < b`, `b <= a`), so
they land as `proven` rows with that receipt; a claim it could not decide would
land `unproven` with its reason, never a synthetic pass.

**No clamp builtin.** `max(lo, min(x, hi))` is the taught composition: explicit
is the default, and clamp would hide the `lo > hi` tie-break and the bound
inclusivity. The spine's `clamp_mastery` is rewritten to that composition.

**The empty set is decided, not inherited (Q4).** `sum(empty)` is `0` (the
monoid identity; deliberately unlike SQL's `NULL`) and `count(empty)` is `0`.
`avg`/`min`/`max` on an empty set are `Result.err(LookupError.empty)` — there is
no null and no sentinel. A report that must distinguish "no rows" from "sum is
zero" calls `count()` first or matches the `Result`.

**`avg` truncates, pinned to Go (Q6).** All arithmetic is `Int`; `avg` is
`sum / count` with Go's division truncating toward zero (`-3 / 2` is `-1`, not
`-2`). This is documented, not "mathematically exact"; a decimal/rational type is
a separate arc. `avg` never divides by zero because the empty case is a `Result`
before the division.

**A Principal is required (Q12 / R3).** An aggregate reads rows, so R3 applies:
a `DbScope` receiver is self-identifying (R4), and the raw one-shots take a
`Principal` exactly like `count_for`. A raw `db.sum(...)` has no scope to prove
its set: with a `Principal` in the declaration it is `E_SCOPE` (derive the scope,
or call `sum_for(p, ...)`); without one it is `E_NO_IDENTITY`. There is no
unscoped aggregate.

**Field selection is an atom.** `s.sum(.amount)` names a column with an atom
literal, consistent with the contract-arg discipline. Without a declared `rows`
schema the field is dynamic at the seam: a missing or non-`Int` field is a
fail-closed runtime `E_RUNTIME` that names the field and the first offending row,
never a silently skipped row (skipping would turn a type error into a wrong
number). The compile-time field check (`E_AGG_FIELD`) is the named later phase,
enabled by an optional `rows` declaration; it is not part of IT-3.

**Pushdown is an optimization, not a new trust.** The provider may compute the
fold inside its scoped query; the in-memory ScratchDB folds the same scoped rows.
Both apply the same scope predicate `rows()` uses, and the SQLite foreign
re-applies its in-memory visibility belt before folding, so a pushdown bug cannot
widen a scope. The field name is **never** interpolated into SQL: the foreign's
row payload is a JSON column, so it folds typed values in Go — both
injection-proof and exact (SQL `SUM` would skip a `NULL`, hiding a bad field).
A pushdown that omits the predicate is a provider bug, exactly as `rows()` would
be; the differential test pins pushdown-vs-scratch agreement.

**What is proven, and what is not.** Proven by construction: the aggregate is
total over the scoped set, the empty cases are exact, and the receiver's scope is
`rows()`'s scope. Not proven in this phase: the numeric value over a symbolic
collection — `sum(xs)` is opaque to SMT unless `xs` is a literal. The algebra
(`sum(xs ++ ys) == sum(xs) + sum(ys)`, `min(xs) <= x`, `avg == sum / count`) is a
named lemma pack for a later phase, not a shipped axiom.

**C parity.** The `List` reductions are implemented in the C runtime
(`bel_list_avg`/`bel_list_min`/`bel_list_max`) and pinned by the collections
differential fixture; `min`/`max` cover Int and String, while `avg` stays Int.
The scalar pair lowers to `bel_rt_min`/`bel_rt_max` over the same `bel_lt` the
language's `<` uses. The C backend's aggregate surface is the `List`
reductions; scoped aggregates arrive with backend identity support, a named
limit — the C backend refuses identity-bound programs (`E_BUILD`) today, so a
`DbScope` aggregate never reaches C and is not silently miscompiled.

### The fused `*_by` family (group the scoped set — keys sorted)

The aggregate family's grouped counterpart is fused, not a separate grouping
pipeline: an aggregate verb and its group key are one call, and the result is a
deterministic `Map<String, Int>`. There is no `group_by` combinator and no
lambda; the closed family grows by named verbs.

| Receiver | Verb | Type | Empty set |
|---|---|---|---|
| `DbScope<S>` | `count_by(group)` | `Map<String, Int>` | `[:]` |
| `DbScope<S>` | `sum_by(group, field)` | `Map<String, Int>` | `[:]` |
| `DbScope<S>` | `avg_by(group, field)` | `Map<String, Int>` | `[:]` |
| `DbScope<S>` | `min_by(group, field)` | `Map<String, Int>` | `[:]` |
| `DbScope<S>` | `max_by(group, field)` | `Map<String, Int>` | `[:]` |
| `DbRead` (raw) | `count_by_for(p, group)` | `Map<String, Int>` | `[:]` |
| `DbRead` (raw) | `sum_by_for(p, group, field)` / `avg_by_for` / `min_by_for` / `max_by_for` | `Map<String, Int>` | `[:]` |

**The scope does the proving here too.** A `*_by` verb reads exactly `rows()`'s
set — same provider predicate, same role → scope derivation, same `live(p)`
check, reads only. The anti-oracle carries over unchanged: a row outside the
scope is not in any group, so a grouped aggregate cannot test whether it exists.
The raw one-shots take a `Principal` exactly like `count_for`; a raw grouped
aggregate with a `Principal` is `E_SCOPE` and without one `E_NO_IDENTITY` (R3).

**Grouping happens in Go after the scoped fetch.** The group field is a field
*name*, never SQL: every backend's `RowsFor` result is folded in memory, so the
field name is injection-proof and a bad field cannot be hidden by SQL `NULL`
semantics. This is the same discipline the ungrouped pushdown uses (its field
also never reaches SQL).

**Keys are String or Atom values, sorted.** v1 supports the row fields' existing
key shapes: an `AtomValue` renders to its canonical string form (leading dot
kept, e.g. `".sch1"`) and a `StringValue` to its text. Any other key shape is a
fail-closed runtime stop, never a stringified Int or record. Keys are sorted
lexicographically, so the sorted-key `Map` is byte-deterministic across
runs and platforms (the gym determinism thesis). An empty set is an empty map.

**`avg_by` truncates per group.** All arithmetic is `Int`; each group's
`avg_by` is that group's `total / count` with Go's truncation toward zero (Q6),
computed after the group is complete, so it never divides by zero.

**The compile-time field check has landed (E_AGG_FIELD).** An optional `rows`
declaration names the opaque row's schema:

```belay
rows Entry { id: Int, name: String, amount: Int, owner: Atom, school: Atom }
```

With a declared schema, **every** aggregate field atom — the folded field and
the `*_by` group key alike — is validated at check time: a field the schema does
not declare is `E_AGG_FIELD` naming the verb and the field (with the declared
fields as a did-you-mean list), and a declared field of the wrong type is
`E_AGG_TYPE` (a value field must be `Int`; a group key must be `Atom` or
`String`). Without a schema the field remains dynamic at the seam and a bad
field is the existing fail-closed runtime `E_RUNTIME`. One schema is used per
program (the lexicographically smallest name when several files declare one);
the Q5 deferral is resolved.

**C backend: interpreter-only, a named limit.** There is no C-side `*_by`
implementation. The C backend refuses identity-bound programs (`E_BUILD`), so a
`DbScope` grouped aggregate never reaches C and is not silently miscompiled; the
C aggregate surface stays the `List<Int>` reductions.

## IT-4 the iteration arc's honesty pass (the bounded forms are the tested truth)

IT-4 closes the iteration arc by pinning the new surface in the red-team corpus
and truthting the docs to the implementation. The fixtures are the
`it2_`/`it3_` set beside the older `w2_`/`w3_` waves:

| Fixture | Gate | Pins |
|---|---|---|
| `it2_unbounded_counted_loop` | `check` | `E_LOOP_UNBOUNDED`: a counted loop with no `at_most(N)` has ambient cost |
| `it2_loop_bound_exceeded` | `run` | `LoopError.bound_exceeded` (`E_RUNTIME`, exit 4): a wrong cap fails closed, never truncates |
| `it2_loop_break_escape` | `check` | `E_LOOP_ESCAPE`: `break` destroys "every element exactly once" |
| `it2_loop_non_collection` | `check` | `E_ITER_NOT_COLLECTION`: a numeric source is the counted form's job |
| `it3_cross_scope_aggregate` | `run` | the aggregate equals the manual fold of `rows()`, and the owner scope is narrower than admin — no cross-scope widening |
| `it3_aggregate_bad_field` | `run` | a non-`Int` field is a fail-closed `E_RUNTIME`, never a skipped row or a wrong number |
| `it3_aggregate_empty_set` | `run` | an empty scope has `sum=0`, `count=0`, `avg=err(LookupError.empty)` |

The attack taxonomy gains one class for the arc: unbounded iteration, silent
truncation, early-exit property destruction, aggregate oracle/empty-set
confusion, and field-name injection are closed by the bounded loop forms plus
the no-SQL-from-field-names fold (the field is an `Atom`; the provider folds
typed values in Go). These are availability/omission properties, not CWE rows.

### The arc's final state

| Phase | State |
|---|---|
| IT-1 collection loop | landed: effect-only, bounded by `len`, no early exit, deterministic order |
| IT-2 counted loop | landed: `at_most(N)` is a hard requirement, a derived claim, a header-budget affordability check, and a fail-closed guard in the interpreter and C (body work charges global fuel; mid-loop `E_FUEL` possible) |
| IT-3 aggregate verbs | landed: `count`/`sum`/`avg`/`min`/`max` on `DbScope` and `_for`, `List<Int>` reductions, empty-set `Result`s, pushdown parity; the fused `*_by` family (`count_by`/`sum_by`/`avg_by`/`min_by`/`max_by` and `_by_for`) with sorted `Map<String, Int>` keys; the optional `rows` schema and the compile-time `E_AGG_FIELD`/`E_AGG_TYPE` field check |
| IT-4 fixtures, taxonomy, docs | landed: the corpus pins above, the taxonomy class, this honesty pass |
| IT-5 run loop | landed: the `runloop` form, its check-time rows, the two-mode runtime (gym fold / serve live inbox), per-handler fuel, per-event identity, the bounded drain, `LoopHandle.send`, and the doors — see the IT-5 section below; the compiled scheduler lands in C-3 (the runloop lowers and `build` replays one baked trace) |

**Named, not silently dropped.** SQL `GROUP BY` and cross-scope reports remain
out of the verb set: the fused `*_by` family is the language's grouping surface,
and a report over two scopes is still a future verb with its own checker work.
The aggregate lemma pack (`sum(xs ++ ys) == sum(xs) + sum(ys)`, `min(xs) <= x`,
`avg == sum / count`) is a future P3-monotone extension designed with the SMT
owner. Joins remain out. The C backend's aggregate surface is still the `List`
reductions; scoped aggregates (grouped or not) wait on backend identity support,
a named limit.

## IT-5 the runloop

A Belay service is a closed handler loop over a durable input stream: typed
state proven by contracts, pinned identity, pulled metrics. IT-5 makes that
shape a declaration, a set of check-time rows, and one runtime shared by the
gym and a serving process. This section states the surface as implemented
(IT5-1 through IT5-4).

### The form

```
runloop orders
  on inbox(OrderMsg)
  capacity 1024
  drain at_most(4096)
  state OrderBook
  init empty_book()
  invariant book_consistent
  ensures book_ordered
  pin "orders.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(order) -> on_placed(book, order)
  when OrderMsg.Paid(id) -> on_paid(book, id)
  when OrderMsg.Shipped(id) -> on_shipped(book, id)
  when OrderMsg.Cancelled(id, reason) -> on_cancelled(book, id, reason)
}
```

Header clauses are fixed and appear in this order:

| Clause | Law |
|---|---|
| `on inbox(Type)` | `Type` is a declared `enum`; its variants are the whole admitted vocabulary |
| `capacity N` | a positive `Int` literal: the live queue's bound (harness backpressure, never a drop) |
| `drain at_most(D)` | a positive `Int` literal: the shutdown drain's ceiling |
| `state Type` | a declared record (`type`) or `enum`; the value threaded through every handler |
| `init fn(args...)` | a declared function returning the state; arguments are literals only |
| `invariant fn` (optional) | `fn(state: Type) -> Bool`; the induction every `ok` must preserve. The checker records the claim `init establishes <invariant>` as unproven with `citation enforced at belay proof` — it is a contract, not a runtime check |
| `ensures law` (optional) | a declared `law` evaluated over the final replayed state. The law reference resolves at check time; evaluation is concrete (the replay is concrete), not symbolic |
| `pin "<file>"` (optional in form, mandatory in effect) | the committed replay record beside the source. `check` refuses a runloop with no pin (`E_RUNLOOP_UNPINNED`), verifies the record's presence/format (`E_PIN_MALFORMED`), and verifies every declared arm is exercised (`E_PIN_ARM_UNCOVERED`). The record is generated by `belay pin --update`, never hand-written |
| `with name: CapType, ...` (optional) | declared grants; the only authority the handlers may name, plus an optional `LoopHandle<inbox>` for self-enqueue. A grant is required exactly when a handler (or init) references it; a pure loop declares no `with`, and a reference without a grant is `E_RUNLOOP_CAPABILITY_UNDECLARED` |

WHY `with` is optional: least-authority consistency. Authority is named where
used and absent where unused — an unused grant is authority noise that hides
which loops actually hold the capability. Named grants are the signal; a pure
loop stays silent.

The arms block is the **closed handler set**: one `when Enum.Variant(bindings...)
-> handler(args...)` per inbox variant. The dotted enum qualifier is source
spelling; the variant name is the runtime key. There is no `else`, no `_`, and
no catch-all — a new inbox variant must break the program at check time.

A handler's signature is positional: an **optional leading `Principal`** of a
role this module declares, then the folded state, then the variant's payload
parameters in declared order, then trailing capabilities covered by the `with`
grants, and optionally the loop's own `LoopHandle<inbox>` as a trailing
parameter. It must return `Result<state, E>`. `ok` folds the new state; `err` is
a terminal rejection for that event — the state is unchanged and the loop
continues (§6). `init` is pure: no `Principal`, no loop identity.

### Event payloads and enum binding (R1)

An inbox variant's payload fields are the event's wire shape. Each field must be
a wire-bindable scalar (`Int`, `String`, `Bool`, `Time`, `Decimal<scale>`), a
`Tainted`/`List` of those, or **a declared enum in the same program**. An enum
payload binds the wire's **variant NAME** — a diffable, honest string — not an
Int tag:

```
enum AttendanceCode { Present Late Absent }
enum AttendanceMsg  { Judged(code: AttendanceCode) Closed }

# trace: {"variant":"Judged","fields":{"code":"Late"}}
```

`{"code":"Late"}` binds to `AttendanceCode.Late`; the handler receives the enum
VALUE and dispatches on it (`dispatch code on AttendanceCode { when Late { ... } }`)
exactly as any other enum value. An unknown variant name is refused fail-closed,
naming the declared variants. Only **nullary** enum variants are bindable today:
an enum whose variants carry payloads is refused as an event payload type
(nested enum payloads are a named future). The pin record needs no version bump —
its `fields` are opaque JSON, so the variant-name string passes through unchanged.

This closes FRICTION-1: the attendance/diet sealed code sets ride the wire as
their declared enum, rather than degrading to validated `Int`s.

### Checker rows (all check-time)

Every row below is decided before any green; there is no runtime probing and no
"try it and see". Dispatch totality in particular is a **check-time law**, so a
missing arm is a compile-time rejection even when the trace would never carry
that variant.

| Code | Rejects |
|---|---|
| `E_RUNLOOP_INBOX` | an inbox type that is not a declared enum; a non-positive `capacity`; a `LoopHandle<M>` whose `M` is not the running loop's inbox; a payload field whose type is neither a declared enum nor a wire-bindable scalar (R1) |
| `E_RUNLOOP_DRAIN` | a missing or non-positive `drain at_most(D)` |
| `E_RUNLOOP_STATE_TYPE` | a state that is not a declared record/enum; an `init` whose return is not the state; a handler whose return is not `Result<state, E>` |
| `E_RUNLOOP_STATE_AUTHORITY` | authority stored in the state: `Principal`, `Session`, `DbScope`, `RegionBuf`, `Arena`, or `LoopHandle`, including inside a nested state field. State is durable data, never authority retained past a handler |
| `E_RUNLOOP_HANDLER` | a missing handler/init/invariant; wrong arity or parameter types; a capability parameter not covered by `with`; an `invariant` that is not `fn(state) -> Bool`; an undeclared grant or a principal role the module does not declare |
| `E_RUNLOOP_UNMATCHED` | an inbox variant with no arm (dispatch is total) |
| `E_RUNLOOP_DUP` | two arms for one variant |
| `E_RUNLOOP_WILDCARD` | an `else`/`_` arm — a wildcard would hide a newly added variant |
| `E_RUNLOOP_CAPABILITY_UNDECLARED` | a handler (or init) references a capability or `LoopHandle` that no `with` grant names; the diagnostic names the loop, arm/handler, and capability |
| `E_RUNLOOP_UNPINNED` | a runloop with no `pin` clause — the committed replay record is mandatory in effect, the same shape `at_most` applies to unbounded iteration |
| `E_PIN_MALFORMED` | the pin record is missing, unreadable, or fails the committed format (the hint distinguishes missing from corrupt) |
| `E_PIN_ARM_UNCOVERED` | the record does not exercise every declared dispatch arm at least once; the diagnostic names the uncovered arm(s) |

The `LoopHandle` rows are exact-message: the handle's `M` must be the declared
inbox of the loop it enqueues into. There is no subtyping across inboxes, and
the handle is legal only when the loop grants `LoopHandle<M>` in `with`.

### The pinned replay record (TP-1)

A pinned loop owns a committed sidecar next to its source: a **line-oriented,
deterministic, diffable** record generated by `belay pin --update`. The record
is the trace the loop was actually replayed over, plus the state digest after
each event:

```
{"v":1}
{"index":0,"variant":"Judged","fields":{"item":1,"score":10},"state":"<sha256>"}
{"index":1,"variant":"Timer","fields":{"now":1000},"state":"<sha256>"}
{"final":"<sha256>"}
```

- The FIRST line is the version header, `{"v":1}`. A record without it, or with a
  newer version, is refused with `E_PIN_MALFORMED`; the refusal names the
  version and the toolchain, and regeneration is `belay pin --update`. The
  format cannot evolve silently — strict parsing is a security property — so
  the header is the evolution path: a new version is a toolchain capability
  announced in release notes, and an old reader refuses a newer record rather
  than misreading it. Version-1 records are read by newer toolchains — pinned
  by a hand-crafted record test, so the format cannot drift under the reader.
- Every event line is the gym trace shape (`variant`, optional `fields`) plus
  `index` (0-based, contiguous) and `state` (the lowercase 64-hex SHA-256 of
  the canonical rendered state after that event).
- The terminal line carries the final state digest. It is the only non-event
  line; nothing follows it.
- `Shutdown` is a harness control marker, not an app event, and is never part
  of a record's event lines.
- The digest is `sha256("belay.pin.state.v1\0" + interp.Render(state))`, the
  same canonical rendering both tiers print, so a compiled replay can produce
  identical digests.

WHY this shape: the existing `run --events` trace is already JSONL
`{"variant":...,"fields":{...}}`. The record **aligns with that vocabulary**
rather than inventing a second wire format — its event lines are the trace
shape with two review fields added, so the reader and the generator cannot
drift into different terms. A terminal manifest line carries the final digest
explicitly, which a plain trace has nowhere to put. The index makes a diff
name the first changed event; the per-event digest makes a handler edit that
changes the fold visible without replaying by eye.

| Door | Pin behavior (TP-1/TP-2) |
|---|---|
| `check` | refuses an unpinned loop (`E_RUNLOOP_UNPINNED`), verifies the record exists/parses (`E_PIN_MALFORMED`) and covers every arm (`E_PIN_ARM_UNCOVERED`), and resolves the `ensures` law. It does **not** replay. |
| `run` | replays the stream (or the committed record when `--events` is absent) and compares event-by-event against the record. The **first** differing event is `E_REPLAY_DIVERGENCE` (index, arm, record-vs-replay state-digest delta), exit 2. The `ensures` law is evaluated over the final state; false is `E_PIN_ENSURES`, exit 4. `run` **never rewrites** the record. |
| `build` | a pinned loop **default-bakes the committed record** (an explicit `--events` still wins). The compiled static replay evaluates the invariant per event and the `ensures` once over the final state; a false verdict stops the process with `E_PIN_ENSURES` (same fail-closed class as `E_RUNLOOP_INVARIANT`). Unpinned build behavior is unchanged. |
| `serve` | **never loads a pin.** The live `--loop-events` stream is unchanged; production pays nothing for the gym artifact. |

WHY run's diagnosis names the first differing event: a divergent pin is
reviewed, not blindly regenerated. One transition (index, arm, digest pair) is
what a human can audit; a whole-record diff buries the relevant edit. WHY
`ensures` is evaluated at run: it is the regeneration teeth. Without it,
`belay pin --update` is mechanically always green and the review convention is
pure trust. WHY serve never loads: pins are gym artifacts for CI and review,
not production machinery — the trace-bloat pitfall stays closed.

The build door's fallback discipline is a **separate seam**, never a silent
drop: an explicit `--events` wins; otherwise a pinned loop bakes its committed
record; an unpinned loop keeps its existing behavior. The compiled tier cannot
detect source-vs-record divergence, because the record is the bake input — it
replays exactly what it was given, and its verdict is the invariant/ensures
check over that replay. Divergence detection belongs to the run door's compare
and to a deliberate re-bake.

The compiled and interpreter evaluators share an explicit claim fragment:
closed Int claims, one quantifier bound to the state, record Int fields,
arithmetic, and `and`/`or`/`implies`. A predicate call (for example
`is_at_least(...)`), a string term, or a nested non-Int term is outside that
fragment; build refuses it with `E_BUILD` naming the claim, and the interpreter
run door fails closed with `E_PIN_ENSURES`. A binary that could never pass is
worse than an honest refusal, so there is no silent compiled pass.

### Two modes, one machinery

The event sequence is **input**, not an ambient clock. Both driving modes call
the same `init`, the same per-event transition, and the same finish tail; there
is no divergent semantics to audit twice.

- **Gym fold (`run --events`)** — a static event list is folded in order:
  `state(n) = fold(init, handle, events[0..n])`. The same trace replays to the
  same state and the same per-event accounting, so loop behavior is
  deterministic and testable like any other interpreter entry.
- **Serve live inbox (`serve --loop-events`)** — the harness feeds a durable,
  append-only JSONL stream and blocks when the bounded queue is at capacity.
  Each admitted event takes the identical transition. Shutdown — a queued
  `Shutdown` marker or the harness's stop signal — runs the same bounded drain
  and settle.

`Shutdown` is a reserved, harness-only control event; it is not an app-visible
inbox variant and cannot be handled. The event stream's file, offsets, fsync,
and process lifetime belong to the deployment.

### Fuel and identity

Fuel follows **option B**: each handled event is an independently bounded unit.
The per-handler budget resets around every handler invocation, the delta is
recorded per event, and a handler that exhausts its fresh budget fails the loop
with `E_FUEL` (exit 4) — never an unbounded fold.

Identity is **per-event**: each handled event mints a fresh `Principal` for a
handler's leading `Principal` parameter. The loop itself has no identity. The
mint has no unique token by design (`PrincipalValue`), so the honest observable
is the per-event role receipt recorded on each `LoopEvent`; a mint that cannot
read its declared role is a failed admission (the event is `ok=false`, the state
is unchanged), never a crash.

### Shutdown and the bounded drain

After `Shutdown`, events still queued are dispatched FIFO up to the declared
`drain at_most(D)`. One event beyond the ceiling is fail-closed: it is
`E_DRAIN_EXCEEDED` (`E_RUNTIME`, exit 4), never a silent truncation. Children are
settled at shutdown bounded by the declared capacity (the in-flight work bound).
A repeated `Shutdown` marker is skipped, not counted.

### The stream contract

The language owns the shape; the deployment owns the plumbing. A Belay service
declares the inbox enum, the durable state, the init, the invariant, the grants,
and the closed handler set; the trace or the served stream supplies the ordered
events. The deployment supplies the bytes, the durability, and the process—the
language does not grow a scheduler, a wall clock, or an ambient cadence. A
`Timer(now)` is an ordinary inbox variant the deployment produces; due-ness is
data compared by a handler, not a runtime retry or a stored "due" flag.

### `LoopHandle.send`: enqueue-only authority

`LoopHandle<M>` is the program's authority to offer one message to a loop's
inbox. Its complete verb set is `send(message)`. It cannot pop, inspect, read,
stop, or drain the loop, and it cannot be stored (the state-authority row
refuses it). `send` reports admission as a **value**:

```
send(msg) -> Result.ok(())                       admitted
send(msg) -> Result.err(EnqueueError.full)       queue at capacity
send(msg) -> Result.err(EnqueueError.stopped)    loop stopped/closed
```

A full queue or a stopped loop is expected, data-dependent behavior, never an
`E_` runtime fault and never a crash. A wrong argument shape is a type-law
violation at the call site.

### The doors

| Door | Truth |
|---|---|
| `belay check` | validates every row above and stays green on a valid loop; it never needs a trace |
| `belay run --events <file>` | **executes** the loop as the program's entry (gym fold); `--events` is JSONL, `Shutdown` is injected at the end when absent, and no trace runs `init` plus an empty drain. v1 runs one loop per program; a second loop is refused with the declaration names |
| `belay serve --loop-events <file>` | **hosts** the loop against the live append-only stream; a declared loop with no `--loop-events` stream is `E_RUNLOOP_RUNTIME` (the stream is its only producer), the stream is refused when no loop is declared, and a mapped database on a live loop is refused for now with `E_RUNLOOP_RUNTIME` |
| `belay build` | **lowers and executes** a runloop: the compiled main bakes the arm table, the init wrapper, and the trace, then replays it. A program that also declares routes gets the combined main (C3-4d): `--serve` hosts the live loop and answers the route table |

### The worked example

`testdata/apsis_spine.belay` is the canonical spine and the reference service
workload: a sealed event grammar (`SpineMsg`), a pure record state
(`MasteryState`), functional row updates, the closed handler set, and the badge
check that reads `p.role()` before touching state. Its committed trace
(`testdata/apsis_spine.trace.jsonl`) and sidecars
(`testdata/redteam/apsis_spine/{check,run}.expect`) pin the shape: check-green,
then a byte-exact deterministic fold. Build new services from that skeleton — a
new event is a new variant, a new transition is a pure handler, and a new reader
reads the same state.

## The serve's concurrency (the host's story, not the language's)

The concurrency arc (design-concurrency §9, landed 2026-12-23) adds **zero
language surface**: no keyword, no verb, no type, no annotation. A program
cannot name concurrency (a route is already a pure fn) and cannot observe the
schedule except through the two documented streams (§4.3). The whole story is
the host's, and it is honest:

- **The host owns the mutation.** Language-level values stay immutable; the
  mutable host infrastructure — the session store, the adapter's token and
  budget maps, the operator log — is guarded by name (the
  HOST-OWNS-MUTATION RULE, one RWMutex per guarded store). A route body is a
  pure function over its inputs, so concurrent bodies cannot corrupt each
  other's values.
- **The serve is concurrent and bounded.** `belay serve` runs route bodies
  concurrently behind the admission gate: `--max-in-flight N` bounds how many
  bodies evaluate at once (the preflight and the response write sit outside
  the bound). The default is the named constant `serveMaxInFlight = 64` — a
  reviewable constant, never a magic number ("defaults never expose");
  `--max-in-flight 0` is the operator's explicit unbounded opt-out, never a
  default. The flag is a plain deployment knob, not a governed one: it
  creates no authority, so it appears in the consent banner instead of the
  policy preamble.
- **The program-identity property is pinned.** The same requests served
  concurrently produce the same responses as served serially: each response
  byte-identical to its serial twin, the store's final state identical, zero
  data races under the detector. The program-observable streams (`random`,
  the harness `clock`) derive from the door's ADMISSION ORDER — the order
  requests are admitted is a defined, door-owned input — never from
  goroutine scheduling, map iteration, or wall-clock noise.
- **The runloop trace is admission-order-equivalent.** The loop's inbox
  serializes admission (its mutex IS the ordering), so a loop fed events
  concurrently commits the byte-identical `tracepin.Record` a serial replay
  commits over the same admission order. Admission order is trace order;
  nothing untraced can enter the record.
- **The honest ceilings.** The bound governs evaluation, not the database: db
  throughput stays one child round-trip at a time (the child is the
  single-writer serialization point; the future child pool is the I8 rider).
  The compiled C serve stays serialized (the parity contract is not
  widened). A mapped database plus a live loop is refused (each Gym would
  open its own db client on the same file).

## M-arc② the ArenaCapability (confined regions beside the GC)

The memory arc's second milestone lands the language's opt-in second pool. The
GC stays the default and is untouched: a program that never declares
`ArenaCapability` allocates exactly as before. The arena is for measured tasks —
a request body, a parse pass, a render buffer — where one boundary dies all at
once. The decision and its trade-offs are in the memory-arc design note; this
section is the surface as implemented.

### The two-pool cooperation rule

- **The GC never traces region memory.** Regions are not roots and are never
  reachable from the managed heap's graph.
- **Regions never hold GC-owned values unless copied.** `a.copy(v)` deep-copies
  a checked value into region memory; a copied-in value shares no bytes with
  its GC original.
- **Crossing is a copy at a named boundary.** Allocation site decides
  ownership: an ordinary constructor always allocates in the GC, so copy-out
  needs no verb (`doc ++ ""` is a GC copy even when `doc` is region-owned).
- **Aliasing is unobservable.** There is no pointer or identity surface, so
  region memory can be freed wholesale without a per-object ownership proof.

### The surface

```belay
fn export(mem: ArenaCapability, db: DbRead, p: Principal<Student>)
    -> Reply<String, DbError> {
  let a: Arena = mem.new(4 * 1024)     # quota in bytes; omit for the sealed 1 MiB
  let row: Row = a.copy(db.rows_for(p).first()?)
  let doc: String = a.copy(row.name)
  let out: String = doc ++ " (" ++ row.id.to_str() ++ ")"   # copy-out: GC
  a.free_region()                       # wholesale, O(1), deterministic
  Reply.ok(out)
}
```

| Verb | Meaning |
|---|---|
| `arena.new([quota])` | mints an `Arena` handle: the region's sealed identity (id, quota, used, liveness). Omit the quota for the sealed 1 MiB default. One capability may mint many arenas. |
| `a.alloc(sz)` | the primitive: reserves `sz` bytes, checked against the region's remaining bound. Returns the opaque, non-indexable `RegionBuf`. |
| `a.copy(v)` | the typed front door: deep-copies a checked value into the region and returns a region-owned `v`. |
| `a.free_region()` | frees the whole region in O(1). No refund, no destructors, no per-object free. |

`Arena` is a sealed Base type in the `Principal`/`Session` family: there is no
literal, no constructor, and no `impl`; app code cannot mint one. There is no
per-object `free`, in v1 or later.

### The quota (sealed)

The quota is spatial safety's allocation half and narrows CWE-770 **for region
memory** (the GC's own heap stays uncapped). The sealed register lives in
`check/defaults.go` and is pinned by a test. The four sealed numbers, stated
once:

| Sealed constant | Value | Meaning |
|---|---|---|
| `RegionMinQuotaBytes` | 1 KiB | the floor on any declared quota: smaller regions are useless bump blocks |
| `DefaultRegionQuotaBytes` | 1 MiB | the quota when `arena.new` omits it; matches the transport's request-body bound |
| `RegionQuotaCeilingBytes` | 64 MiB | the hard ceiling for any declared quota |
| `RegionMaxAllocBytes` | 1 MiB | the largest single allocation |

A literal quota below the floor or above the ceiling is `E_REGION_QUOTA` at
check; a symbolic quota is the same refusal at run time. Three enforcement
points: declaration (`arena.new` validates the quota), per allocation
(`alloc`/`copy` check `sz > 0`, `sz <= max-alloc`, and `sz <= quota - used`), and
a static fold for literal sizes (a fast path, never the mechanism; the
interpreter registry re-checks every case). A literal `alloc` size that is zero
or negative is `E_REGION_QUOTA` at check even when no `arena.new` registered the
handle; a symbolic size waits for the runtime belt. Allocation is charged as
fuel (one tick plus one per 64 bytes); `free_region` charges one fixed tick and
refunds nothing, so a loop cannot allocate-and-free for free.

### The escape checks

Region membership is **flow-tracked** (no new type syntax): a `let` whose
initializer is `a.copy(...)` or `a.alloc(...)` is tagged `@a`, and the tag
propagates through a plain symbol and a field read. An ordinary constructor is
GC. In v1 a region value may be stored only in a local of the body that owns the
arena, or inside a flat record obtained by `a.copy(record)`.

| Diagnostic | Fires when | Next move |
|---|---|---|
| `E_REGION_ESCAPE` | a region value is returned, stored in a GC record field, passed as a call argument, sent, spawned, written, audited, or flows into an untyped/opaque destination | copy out with an ordinary constructor first, or keep it body-local and free after the last read |
| `E_REGION_CONTAINER` | a region value is placed in a GC `List`/`Map`, or a value enters a region container of a different region (phase a/b) | copy out, or build a same-region container with `a.list(...)`/`a.map(...)` (M-arc④) |
| `E_REGION_QUOTA` | a quota below the 1 KiB floor or above the ceiling, a zero/negative/oversized literal allocation, or an allocation past the remaining bound | request a quota in [1 KiB, 64 MiB], or free and start fresh |
| `E_REGION_DEAD` | a read or allocation after `free_region()`, or a second `free_region()` | copy out before freeing; write the free once |
| `E_REGION_FORGE` | an attempt to name or construct an `Arena` outside `arena.new` | take `mem: ArenaCapability` and call `mem.new(quota)` |

Liveness is tracked per program point inside the owning body, and a branch join
fails closed: a value is dead after an `if` if **any** path freed it. The
interpreter's registry is the runtime belt: an `Arena` used after its free, a
double free, an allocation after free, or a read of a region value after free
is a loud `E_REGION_DEAD` naming the region and both sites, never a silent
alias. The runtime keeps a monotonic, never-reused `region_id` for exactly this
diagnostic; a mint also prints one loud preamble line naming the quota, id, and
source.

### What this milestone does not do

The Go interpreter's arena is a contract and a diagnostic surface, not a
throughput win (`a.copy` is one copy) and the host GC still owns the heap. The C
backend's real bump allocation and explicit region threading landed in
milestone ③ (below), and region-typed containers landed in milestone ④ (below).
Deep region tags remain named research. GC memory is uncapped, cross-region
copies do not exist, region transfer across threads is a named future, and there
is no borrow checker anywhere in the design.

## M-arc③ the C backend's region (bump allocation, explicit threading)

The memory arc's third milestone makes the arena survive compilation. The two
tiers keep the same contract and the same diagnostics, but they implement it
with the tools each runtime has:

| | Go interpreter | C backend |
|---|---|---|
| What a region is | a registry entry (`id`, `quota`, `used`, `alive`, sites) | a `bel_arena` (`id`, `cap`, `used`, `base`, `alive`) |
| How a value is tagged | a `RegionValue` wrapper; every read unwraps and checks liveness | the `bel_arena *region` header field threaded through construction |
| Allocation | registry check `sz <= quota - used`, charged as fuel | real bump allocation; the **same** `sz <= cap - used` check, every build |
| Liveness | always on: `E_REGION_DEAD` naming both sites | **debug-only** (`BEL_REGION_DEBUG`); release fails closed through the bound |
| Free | mark the entry dead, keep it for diagnostics | `free(base)`, then `cap = used = 0` |
| Copy into the region | `cloneValue` into a `RegionValue` | `bel_arena_copy` deep-copies every owned byte through arena-taking constructors |

Both tiers are **bounds, not promises**. The checker proves the common case;
neither runtime trusts that proof for an allocation. In C the spatial check is
unconditional, and a freed arena (cap `0`, used `0`) refuses every non-zero
allocation even without the liveness branch. `-O2` release builds carry no
`BEL_REGION_DEBUG`; the sanitizer/debug build does, and turns a use-after-free
into a loud `E_REGION_DEAD`.

### Explicit threading

There is no ambient current arena. Every value constructor takes the owning
`bel_arena *` first (`NULL` = the GC tier), and the emitter threads the handle's
pointer from the binding:

```c
static bel_val fn_main(bel_gym *g, int line, int col, bel_val p0) {
  bel_val b0 = bel_arena_handle(bel_arena_new(g, bel_int(NULL, INT64_C(4096)).i, 5, 18));
  bel_val t1 = bel_arena_copy(b0.region, bel_string(NULL, "hello"));
  bel_val t2 = bel_concat(g, t1, bel_string(NULL, "!"), 6, 14);
  bel_val t3 = bel_arena_free_region(g, b0.region, 8, 3);
  return t2;
}
```

`a.copy(v)` is the GC-interop boundary: the argument is evaluated as a GC value,
then `bel_arena_copy` rebuilds it entirely in the bump block. `free_region` is
the one wholesale reset. The emitted runtime prints the interpreter's
`region: arena_new quota … bytes — 0/… bytes used, id … (new at L:C)` line at
mint, so compiled and interpreted output are byte-identical.

### Fixtures and sanitizer

`backend/testdata/differential/arena_{copy,alloc,preamble}.belay` join
`differentialFixtures`; `TestDifferential` pins byte-identical output for both
seeds. The compiled fixtures pass ASan+UBSan with no findings (leak detection
off, because the GC tier is knowingly malloc-never-free). Milestone ③ adds the
C bump allocator and the explicit threading; region-typed containers landed in
milestone ④ (below), deep region tags remain research, and the default GC path's
leak-per-request limit is unchanged.

## M-arc④ region-typed containers (phase b — the container carries the region)

The memory arc's fourth milestone lands the container half of §3.9 of the design
note. The phasing was ratified before any code, and it is the honest boundary of
this milestone:

| Phase | Status | Meaning |
|---|---|---|
| (a) containers forbidden | landed (M-arc②) | a region value in a `List`/`Map` was `E_REGION_CONTAINER` |
| (b) region-typed containers | **landed here** | the container carries its region monomorphically; same-region elements may enter; the wholesale free covers the container |
| (c) deep region tags | **RESEARCH — not scheduled** | every nested container and element carries its own region tag (the deep-taint analogue) |

### The surface

`a.list(v)` and `a.map(v)` build a container whose owned bytes live in region
`a`. The argument is an ordinary `List`/`Map` (or omitted for an empty
container); the result's *type* stays the ordinary `List<T>` / `Map<K, V>`. The
region is the checker's flow tag (D-M-1 form 1), not new type text: this
milestone deliberately does **not** spell `R<@a, T>`.

```belay
fn main(mem: ArenaCapability, out: PrintCapability) -> Int {
  let a: Arena = mem.new(4096)
  let x: Int = a.copy(1)
  let y: Int = a.copy(2)
  let xs: List<Int> = a.list([x, y])          # every element lives in `a`
  for v in xs { let _ = out.print(v.to_str()) }  # the binder inherits `@a`
  let total: Int = xs.sum()                    # `sum` returns a GC Int (copy-out)
  a.free_region()                              # the whole container is dead
  total
}
```

| Verb | Meaning |
|---|---|
| `a.list([...])` / `a.list(xs)` | deep-copies a `List<T>` into region `a`; result is region-owned `List<T>` |
| `a.map([...])` / `a.map(m)` | deep-copies a `Map<K, V>` into region `a`; result is region-owned `Map<K, V>` |

The element type comes from the expected `List<T>`/`Map<K, V>` (a collection
literal rule); an unannotated call is `E_TYPE` with the annotate hint.

### The rules

- **Monomorphic membership.** A region container has exactly one region. A GC
  value may be copied in (it is cloned into the region), a value from the same
  region may enter, and a value from a different region is
  `E_REGION_CONTAINER` naming both regions. A GC container with a region element
  remains refused: that is the deep-tag case, phase (c).
- **Construction copies.** `a.list(v)`/`a.map(v)` deep-copies the argument into
  the region; a same-region element is unwrapped to the container's single tag,
  because the container's region covers every element (no per-element tag is
  needed — that is the point of phase (b)). The copy charges quota and fuel like
  `a.copy`.
- **Shallow escape.** The container is a region value tagged `@a`: a return, a
  GC record field, a call argument, a send, a spawn argument, a DB write, an
  audit record, or a GC container element is `E_REGION_ESCAPE`. A `for` binder
  over a region container inherits `@a`, so an element cannot cross a call
  boundary either.
- **Wholesale death.** `free_region` kills the container with every other value
  in the region. A read after it is `E_REGION_DEAD`: at check time in the owning
  body, and through the registry at run time.
- **Two-tier parity.** The interpreter wraps the container in
  `RegionValue{ID, Inner}` so every read unwraps through the registry; C stamps
  `bel_arena *` in the value header and `bel_arena_copy` deep-copies
  `BEL_LIST`/`BEL_MAP` into the bump block. Iteration needs no new lowering in
  either tier.

### What this milestone does not do (phase c, named research)

- **No `R<@a, T>` spelling.** The region lives in the checker's flow state, not
  in the type text, so a helper still cannot hand a region container back across
  a call boundary. The type form waits on that surface, not on the container.
- **No deep region tags.** Every nested container or opaque element does not
  carry its own region; only the outermost container does. The deep-taint
  analogue, variance/containment, and an inference story are **named research,
  not scheduled**.
- **Cross-region and region transfer.** Cross-region copies and `iso`-like
  thread transfer remain out of the arc.
- **The runtime belt is not the mechanism for membership.** Cross-region
  *programs* are refused by the checker; evaluation unwraps symbol reads, so a
  cross-region wrapper does not normally survive to the constructor. The
  interpreter's `containerElem` still refuses one if it reaches it, and C's
  bounds remain unconditional.
- **No GC-memory cap.** The quota still applies only to region memory.

## C-2 the memory model (Perceus RC in the codegen)

The C-2 arc gives the compiled tier deterministic lifetime management without a
collector: C2-1 lands the analyzer and the emission, C2-2 the two-pool fix, and
C2-3 site-directed reuse. The written soundness argument — the theorem, the four
obligations, the counted/unproven boundary, the reuse ruling, and the TCB-shrink
claim with its measurements — is `docs/RC-SOUNDNESS.md`. This section is the
surface as implemented: what the model is, and what each door says about it.

### The value graph is well-founded and acyclic

A value-graph edge points from a container to a child (a record field, a list
element, a map key or value, an enum payload). Construction evaluates operands
before allocating the parent, `let` is non-recursive, and there is no mutation
surface, so every edge points at a strictly older value: cycles are not
constructible. The graph is a well-founded DAG, not a tree — sharing is real
(`bel_record_with` reuses unchanged payloads) — but every edge is acyclic. This
is the premise that makes recursive drop terminate: a drop that descends into a
payload cannot revisit a block. There is no cycle collector because no
primitive can build a cycle.

### Perceus-style RC, placed by the compiler

`backend/rc.go` proves linearity for one body at a time and consumes
whole-program freshness summaries; `backend/emit.go` places the operations. The
rule is one sentence: **where the analyzer proves, it moves and drops; where it
cannot prove, it counts and never leaks.** `bel_rc_dup` is the only increment
and is emitted only for a value the analyzer proved RC-managed, at every read
but the last; `bel_rc_drop` follows the statement of the last use, and a binding
with zero uses is dropped right after its defining statement. An **escaping**
use — call argument or receiver, constructor operand, list/map element, alias,
loop source, branch body, returned result — sets the binding's escape flag and
makes it COUNT: the count word is left untouched and no drop is emitted.
Parameters are always borrowed, and a call result is owned only when the callee
proves `ResultFresh`. There is no inference and no ownership type in the
surface: the proof is a static, per-body fact.

### The reserved `rc` word lives on the block

The count lives on the payload block (`bel_rc_hdr`, prepended by
`bel_agg_alloc` only when the arena is `NULL`), never in the `bel_val`
descriptor: a descriptor is copied by value, and a copied counter counts
nothing. `uint32_t rc` is reserved in every shareable payload header even where
the linear path never touches it — one layout and one audit surface, with no ABI
fork at the first counted site. `bel_rc_primary` names the one header-bearing
block a value owns: an aggregate's `fields` / `items` / `keys` / `values` array.
Scalars, strings, atoms, capabilities, principals, runtime projections, and
region blocks have no counted block and are never touched. Under
`BEL_RC_DEBUG`, a drop below zero, a dup of a zero count, or an operation on a
block the allocator did not make dies with `E_RC_LEDGER`.

### The two-pool rule: the region tag is the dispatch key

There is one rule, no third state, and no retag:

> A value is either region-owned (freed as a unit, never counted) or RC-managed
> (counted where shared, dropped at last use). Crossing the boundary is a copy
> at a named site.

Every aggregate store dispatches on the tag. `bel_pool_store` — the construction
seam — copies a region value **out** and a foreign-pool value **in**, and shares
a value the destination pool already owns. `bel_store_update` — the update seam
(push/set/record_with) — `dup`s an RC value because the old aggregate is still
live, and copies a region value across the boundary exactly as above.
`bel_val_new_a` stamps the destination tag so a child slot never inherits the
source's. This is what makes arming reclamation sound: a region aggregate may
not hold an RC child (its wholesale free would dangle the child), and an RC
aggregate may not alias a region child (the bump block's death would dangle it).
Region blocks stay headerless and uncounted; `bel_arena_free` is their only
reclamation.

### Site-directed reuse

Reuse is a compiler decision, not a runtime policy. `rcAdjacency` marks a drop
as a reuse site when the very next top-level statement constructs a fresh
aggregate whose payload class intersects the dropped value's class. The
emitter's stage order is the proof — the drop is emitted after statement `i`,
the construction evaluates during statement `i+1` — so no value-flow analysis is
needed. At run time, `bel_rc_reuse` stashes a uniquely owned block (count 1) in
a one-slot-per-class stash that the next same-kind `bel_agg_alloc` drains; a
shared block (count > 1) falls back to the ordinary decrement, because reusing
a block another owner still reads would be a use-after-free; and a region block
is never reused. There is no free list and no size class, so the allocation
profile remains a function of the code, not of allocation history. A top-level,
last-use update receiver is a reuse site (`let b = a with ...` hands the old
fields block to the new record's construction), which is sound only with the
alias discipline: a stored field that is the receiver or a child of it raises
the count, and any alias of the receiver in the body marks it escape, so no drop
— and therefore no reuse — is emitted.

### Fuel neutrality

The three primitives charge **zero fuel** and print nothing. They are memory
operations placed between the program's steps, not steps: the compiled tier's
observable event sequence (ticks, output, receipts, errors) is identical with
reclamation armed, disarmed, and absent. `TestRCNoFreeByteIdentity` pins the
strongest form — the default and `-DBEL_RC_NO_FREE` builds are byte-identical —
and the differential corpus pins interpreted-vs-compiled parity over the same
programs.

### The door-truth table

| Door | Truth |
|---|---|
| `belay check` | validates the program; the memory model is invisible. There is no RC diagnostic and no syntax to write one: the analyzer counts, reuses, or moves, and the program never names a count. A check-clean program stays clean. |
| `belay run` | executes in the interpreter's own Go-heap semantics; it does not consume the RC analysis. Its output is byte-identical to the compiled tier's (the differential net). |
| `belay test` | runs the differential corpus: 114/114, byte-identical interpreted vs compiled. `TestRCNoFreeByteIdentity`, `TestTwoPool*`, and the ASan RC surface run in the same gate. |
| `belay proof` | unaffected: the RC analysis is a lifetime analysis, not a contract VC, so no claim changes verdict. |
| `belay build` | lowers the same checked bodies to C, emits `dup` / `drop` / `reuse`, and links the runtime's four primitives. Reclamation is armed by default (`BEL_RC_FREE`); `-DBEL_RC_NO_FREE` exists only as the benchmark comparison arm. |
| `belay build` (a runloop) | **lowers and executes** the loop: the compiled scheduler owns the accumulator root and replays the baked trace. `run --events` and `serve --loop-events` execute the same loop. The only remaining `E_RUNLOOP_RUNTIME` cases are `serve` refusing a declared loop with no `--loop-events` stream (`cmd/belay/serve.go:721`) and refusing a live loop with a mapped database (`:736`, a second db client would contend with the loop's own Gym). |

The compiled tier's memory is invisible to programs: no program can observe a
free, a stash, or a count, and no reclaim decision depends on timing or heap
pressure. That invisibility is proved by the differential net, not asserted.

## C-3 the compiled serve tier (a Belay web backend compiled to C)

C-3 closes the compiled target: **a Belay web backend compiled to C — proofs,
Perceus-RC stability, sealed identity, pure-C serve, Landlock-confined.** A
checked program with routes compiles to one C binary that listens on loopback,
parses HTTP with a vendored parser, binds parameters and the session principal,
renders the response, hosts a runloop against a durable stream, and applies a
kernel-enforced Landlock ruleset to itself after bind. Nothing about the
language changes: the listener is deployment transport, the program never
receives a socket, and outbound net stays NONE. Every route and loop body was
checked before it lowered, and the compiled tier consumes the same checked
artifacts (`Program.Routes`, the runloop spec) the interpreter dispatches over.

### The arc

| Link | What landed |
|---|---|
| C3-1 — the vendored TCB | Monocypher 4.0.3 (BLAKE2b, ChaCha20/Poly1305, constant-time compare, wipe) and picohttpparser at commit `dd573d8`, taken verbatim and pinned by SHA-256 in [`docs/VENDORED.md`](VENDORED.md). The audit claim is by reference: the Cure53 report audited Monocypher 3.1.1, and the 3.1.1→4.0.3 delta is named rather than inherited silently. No crypto or HTTP parser is written in-tree. |
| C3-2 — the serve perimeter | `backend/runtime/serve.c`: the loopback socket loop, the bounded allocation-free picohttpparser call, request limits (headers, header bytes, body, total), the canonical response renderer, and the replay driver the differential net uses. Framing ambiguity (double `Content-Length`, `Content-Length` + `Transfer-Encoding`) fails closed as malformed. |
| C3-3 — sessions, dispatch, route emission | `backend/runtime/session.c` is the opaque session store (D-SESS): OS entropy (`getrandom`, `/dev/urandom` fallback) minted into a bearer token, only a BLAKE2b-256 digest kept at rest, constant-time lookup, bounded oldest-born eviction, rotation, revoke, delete-on-expiry. `bel_rt_serve_route_dispatch` matches method+path, binds path parameters, and runs the session preflight. `backend/route_emit.go` derives the C route table from `Program.Routes` and emits each checked body — **routes-as-entry lands here**. |
| C3-4 — the live loop, confinement, combined main | `bel_rt_loop_host_*` (`scheduler.c`) feeds the live inbox and pumps the loop; the serve tick hook advances it between requests. The compiled server confines **itself** (`bel_rt_self_confine`): the startup order is pinned **bind, confine, accept** — the listener exists before the ruleset is applied, so the ruleset needs no bind rule, and no request is accepted before confinement. A program that declares both routes and a runloop gets one combined main (`--serve` hosts the live loop and answers routes; otherwise the baked replay). |
| C3-5 — parity and audit | `TestServeParity` drives the compiled serve and the interpreter's `belay serve` through real loopback sockets and compares canonicalized wire bytes; the C-3 serve surfaces join the C-1 audit (see the artifact outside the repository). |

The runloop these links lower is the one worked end-to-end in
`testdata/apsis_spine.belay` (IT-5's worked example): the compiled scheduler
consumes the same checked arm table and state shape the interpreter folds.

### The wire-parity claim

For the sequences both tiers answer, the compiled serve is **indistinguishable
from the interpreter at the wire**. `TestServeParity` runs three sequences
against each tier:

1. `GET /health` → `200` `{"status":"ok"}` (public route).
2. `GET /me` with the tier's own token → `200` `{"status":"ok"}` (a
   `Principal<Student>` parameter binds through the auth preflight).
3. `GET /me` with a bogus token → `401` `{"status":401,"error":"AuthError.denied"}`.

The comparison is deliberately explicit. The status line is kept byte-identical;
`Date` and `Connection` are dropped (Go adds `Date`, the C loop adds
`Connection: close`, and neither is part of the program's contract); the
surviving header lines are **sorted**, because Go and the C renderer order them
differently; the body is kept byte-identical. Status line + sorted headers +
body match across tiers for all three sequences, including the negative one.

The standing parity harness (`backend/parity_test.go`, the C-parity arc's
increment 1) generalizes this from one program to the **six-world capability
matrix** — `fs-sandbox`, `fs-real`, `scratch`, `secrets`, `network`,
`response` — driving the same world through both doors and diffing the
canonical wire, the confinement outcome, and the serve announcements. Since the
arc closed, every cell hard-asserts (zero skips): the compiled tier maps
`Result`, `Reply`, and `Hx` — the `text/html` fragment door with the validated
`HX-*` channel — at full parity with the interpreter, binds typed JSON request
bodies at full error parity (the 415/413/400 wire and the operator log, the
taint discharged statically — the body-binder arc's 13 response-world body
cells, `.redteam/design-body-binder-catchup.md`), and confines itself with
the same Landlock ruleset (the ABI ≥ 4 bind-port pin included).

### The named limitation — CLOSED (AP-2)

**`identity.login` compiles.** The former named limitation is closed: the
compiled tier lowers the login verb, and a compiled login route mints a real
session and sets the cookie. The mechanisms, in order:

- **The contract — `login(p: Principal)`.** The kernel does not know passwords.
  The route body performs the credential check (`identity.verify` in the demo, or
  the app's own db lookup + hash) and passes the **verified** Principal; `login`
  mints the session from it. This matches the interpreter (AP-2b-i) so the two
  tiers are the same program shape.
- **The side channel (A-S4 — the kernel issues the token, the transport carries
  it).** `identity.login` mints the token into the serve store and records it in
  a request-scoped slot on the gym (`login_token`); the serve adapter reads that
  slot **after** the body returns and sets `Set-Cookie`. The returned `Session`
  value is **tokenless** (D-SESS): the token never enters the value model, and no
  app-code path can observe it — the anti-oracle holds (A-S3). A second login in
  one request replaces the slot (last-mint-wins); the slot is cleared per
  request, so it never leaks across requests.
- **The per-request request token (A-S3).** `principal`, `logout`, and
  `verify_csrf` need the presented session, but the `Session` value is tokenless,
  so the dispatch reads a per-request `request_token` the transport set — runtime
  knowledge only, never readable by the program. `logout` self-revokes it;
  `verify_csrf` promotes the stored write bit in place (interp parity).
- **Dual TTL.** The compiled login record carries both clocks (12 h absolute /
  30 min idle, the interpreter's defaults), closing the AP-1 deviation where the
  serve transport minted an absolute-only record.

`TestCompiledLoginServe` proves the whole path over a real socket (login → 200 +
`Set-Cookie: belay_session=…; HttpOnly` → the cookie reaches a
`Principal<Student>` route; wrong secret / bogus / missing cookie → 401
`AuthError.denied`); `TestIdentityLoginDispatch` (+ its ASan target) pin the
dispatch, the store record, last-mint-wins, self-revoke, and CSRF promotion.
`identity.login` is no longer interpreter-only. The compiled serve remains the
ScratchDB demo tier: a live loop with a mapped database is refused with
`E_RUNLOOP_RUNTIME` (a second db client would contend with the loop's own Gym),
and real-data C bindings remain future work. *(AP-3 update: the
revoke-all-for-holder and revoke-lineage verbs landed — see "The lifecycle verbs
and the freshness window (AP-3)" above.)*

### The doors

| Door | Truth |
|---|---|
| `belay check` | unchanged: validates routes, loops, contracts, and the memory model; it never needs a socket or a trace |
| `belay run` | the interpreter executes routes deterministically (`--route`) and a runloop from a finite trace (`--events`); on a program with both, `--route` replays the events, settles the loop, then dispatches against the settled state — a failed or refused replay dispatches nothing |
| `belay serve` | the interpreter serves routes over loopback HTTP and hosts a runloop against `--loop-events`; the stream is required for a declared loop and refused without one |
| `belay build` | emits a C binary. A plain program has its `main`; a route program is served; a runloop program replays its baked trace; a program with both gets the combined main (`--serve` = live loop + routes) |
| the compiled binary | binds loopback, confines itself (Landlock), then accepts; parses with the vendored parser; dispatches the checker's route table; keeps sessions per process; **compiles `identity.login` (AP-2)** — a login route mints and sets the cookie via the request-scoped side channel. It has no mapped-db live loop |
