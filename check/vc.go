package check

import (
	"strconv"
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// Skip records one construct the M3 translator could not encode, together with
// the reason. A skipped construct never becomes a proof: its claim's verdict is
// unknown, and the reason is carried into the diagnostic so an agent can see
// exactly why the gate did not decide it.
type Skip struct {
	Claim  string
	Reason string
}

// DisplayName maps an SMT symbol back to the source name a counterexample
// should print. Atoms and literals keep their source spelling; law quantifiers
// keep the quantifier's name even when bound to a function parameter.
type DisplayName struct {
	SMT  string
	Name string
}

// VC is one verification condition: a claim to prove under a set of
// assumptions. SMT renders the whole SMT-LIB2 script, including the negated
// goal, so a solver result of `unsat` means the claim holds.
//
// Opaque is the honesty flag. It is set when the translation contains
// uninterpreted predicates (contract verbs, law calls, fields) or when an
// assumption had to be dropped. An `unsat` result is still a proof for every
// interpretation of those symbols; a `sat` model is only a counterexample when
// Opaque is false.
//
// OpaqueCitation (M31) narrows that: it is set when a CITED verb fell through
// to the uninterpreted path. The unknown verdict is by design then, and the
// diagnostic teaches that instead of suggesting a rewrite.
type VC struct {
	File        string
	Function    string
	Kind        string // "ensures", "call", or "law"
	Callee      string // for Kind == "call", the resolved callee name
	Claim       string // canonical claim text, for diagnostics
	Line        int
	Col         int
	Decls       []string
	Assumptions []string
	Goal        string
	Opaque      bool
	// OpaqueCitation is set when an opaque cited verb made the claim
	// undecidable (M31).
	OpaqueCitation bool
	Unencodable    string // non-empty: the claim is outside the fragment
	Skips          []Skip
	Display        []DisplayName
	// Guards are the side conditions this claim depends on: a nonzero divisor
	// (bitblast div/mod) or a no-overflow range fact (the fast Int path).
	// guardedGoal makes the goal conditional on them, and a PROVEN verdict is
	// only honest when every guard is ENTAILED by the surrounding assumptions —
	// a merely assumed guard would certify a claim where the runtime divides by
	// zero or wraps. evaluate() enforces that rule.
	Guards []string
	uSort  bool
	// Bitblast marks a VC encoded over (_ BitVec 64) instead of SMT Int. Its
	// model values are two's-complement bitvectors and are rendered as signed
	// int64 counterexample values.
	Bitblast bool
	// bv is the bitblasted re-encoding of this same claim, built eagerly by
	// the VC constructors and used only by the retry tier when the Int path
	// could not decide. It is nil when no retry was constructed.
	bv *VC
}

// The SMT-LIB2 text-assembly contract. SMT() is exactly SMTPrefix, then every
// row's Line(), then SMTSuffix; nothing else. The constants are exported
// because they are the seam the self-hosted emitter mirrors: the Belay module
// testdata/selfhost/emitter.belay assembles the same bytes from the same rows
// (M11). Changing one side without the other is a differential-test failure.
const (
	// SMTPrefix is the first line of every emitted script.
	SMTPrefix = "(set-logic ALL)\n"
	// SMTSuffix closes the query and asks for a model.
	SMTSuffix = "(check-sat)\n(get-model)\n"
)

// SMTKind classifies one row of the assembly. The numeric values are the wire
// format of the self-hosted emitter: a (kind, text) row carries its kind as an
// Int (0 declaration, 1 assumption, 2 goal), so the Belay side can branch on it
// without a new data type.
type SMTKind int

const (
	// SMTDeclaration is a declaration line: the text is already complete
	// SMT-LIB2 (`(declare-const x Int)`, `(declare-fun f (U) Int)`, or the
	// uninterpreted sort `(declare-sort U 0)`).
	SMTDeclaration SMTKind = iota
	// SMTAssumption is one assertion: wrapped as `(assert <text>)`.
	SMTAssumption
	// SMTGoal is the negated claim: wrapped as `(assert (not <text>))`.
	SMTGoal
)

// SMTRow is one unit of text assembly: a kind that selects the wrapper and the
// term text the translator rendered. Rows are the intermediate structured input
// of the Belay emitter — the Go side renders terms, the Belay side assembles
// text.
type SMTRow struct {
	Kind SMTKind
	Text string
}

// Line renders the row's complete line, including the terminating newline.
func (r SMTRow) Line() string {
	switch r.Kind {
	case SMTAssumption:
		return "(assert " + r.Text + ")\n"
	case SMTGoal:
		return "(assert (not " + r.Text + "))\n"
	}
	return r.Text + "\n"
}

// SMTRows renders the verification condition as its ordered (kind, text) rows:
// the uninterpreted sort when used, then every declaration, then every
// assumption, then the negated goal when present.
func (vc *VC) SMTRows() []SMTRow {
	rows := make([]SMTRow, 0, len(vc.Decls)+len(vc.Assumptions)+2)
	if vc.uSort {
		rows = append(rows, SMTRow{Kind: SMTDeclaration, Text: "(declare-sort U 0)"})
	}
	for _, d := range vc.Decls {
		rows = append(rows, SMTRow{Kind: SMTDeclaration, Text: d})
	}
	for _, a := range vc.Assumptions {
		rows = append(rows, SMTRow{Kind: SMTAssumption, Text: a})
	}
	if vc.Goal != "" {
		rows = append(rows, SMTRow{Kind: SMTGoal, Text: vc.Goal})
	}
	return rows
}

// SMT renders the verification condition as an SMT-LIB2 script. The goal is
// negated because the runner checks satisfiability: unsat means the claim is
// valid for the assumptions.
func (vc *VC) SMT() string {
	var b strings.Builder
	b.WriteString(SMTPrefix)
	for _, r := range vc.SMTRows() {
		b.WriteString(r.Line())
	}
	b.WriteString(SMTSuffix)
	return b.String()
}

// sortKind is the translator's sort classification. M3 has exactly two SMT
// sorts: Int, and an uninterpreted U for strings, atoms, capabilities, and
// every other type. A comparison is translated only when both sides are Int.
// sortString is the same U sort, distinguished so the len-concat rewrite can
// ask "is this term a string?" without guessing (M10).
type sortKind int

const (
	sortInt sortKind = iota
	sortString
	sortList
	sortMap
	sortOpaque
)

func (s sortKind) smt() string {
	if s == sortInt {
		return "Int"
	}
	return "U"
}

// smtMode selects the numeric encoding of one translation context. modeInt is
// the fast, mathematical-integer path (the M3/M12 default). modeBV is the
// bitblast-retry tier: integers become fixed-width 64-bit bitvectors, so
// nonlinear and div/mod terms become finite circuits that z3 can decide,
// exactly matching the runtime's wrapping int64 semantics.
type smtMode int

const (
	modeInt smtMode = iota
	modeBV
)

// term is one translated SMT expression.
type term struct {
	smt     string
	sort    sortKind
	boolean bool
	// lenSmt is an SMT Int term for a string-sorted term's byte length. It is
	// the len-concat lemma applied by construction: `a ++ b` carries
	// `(+ (len a) (len b))` so length claims need no quantified axiom.
	lenSmt string
}

func intTerm(v string) term { return term{smt: v, sort: sortInt} }

// lookupFunc resolves a source symbol to a term. It returns false when the
// symbol is unknown, in which case the translator declares an uninterpreted
// constant for it.
type lookupFunc func(name string) (term, bool)

// vcContext is the per-claim translation state: declared symbols, uninterpreted
// verbs, assumptions, and the provenance needed for an honest verdict.
type vcContext struct {
	symbols     map[string]term
	inline      map[string]term // let-bound and result terms substituted at use sites
	used        map[string]bool
	decls       []string
	funs        map[string]string
	funDecls    map[string]string
	strFuns     map[string]string
	assumptions []string
	skips       []Skip
	incomplete  bool     // an assumption could not be encoded
	opaqueNames []string // uninterpreted constants/functions, by SMT name
	lenFn       string   // the uninterpreted byte-length function, once declared
	uSort       bool
	display     []DisplayName
	// mode selects Int or BV64 numeric rendering. The default is modeInt.
	mode smtMode
	// guards are the honest side conditions a claim depends on: `divisor != 0`
	// for div/mod subterms in the bitblast tier, and (modeInt) no-overflow range
	// facts for integer arithmetic. guardedGoal turns them into the antecedent
	// of the claim, and they are copied to VC.Guards so the evaluator can
	// require each to be entailed before a PROVEN verdict.
	guards    []pendingGuard
	guardSeen map[string]bool
	// lenAxioms are the range axioms for the uninterpreted `len` function,
	// declared once when `len` is first used. They keep length arithmetic in the
	// linear int64 range so concat/push guards are entailed.
	lenAxioms []string
	// opaqueCitation is set when a contract citation fell through to the
	// uninterpreted-function path: the cited verb has no definition the prover
	// can read, so the unknown verdict is by design, not a defect (M31).
	opaqueCitation bool
}

// pendingGuard is a side condition collected during translation. expr is the
// arithmetic subterm the guard protects; it is empty for div guards, which are
// always relevant to the claim. text is the SMT guard itself. Only guards whose
// subterm actually appears in the finished claim (or its assumptions) are
// surfaced, so an unused let binding cannot force an honest claim to UNKNOWN.
type pendingGuard struct {
	expr string
	text string
}

func newVCContext() *vcContext { return newVCContextMode(modeInt) }

func newVCContextMode(mode smtMode) *vcContext {
	return &vcContext{
		symbols:   make(map[string]term),
		inline:    make(map[string]term),
		used:      make(map[string]bool),
		funs:      make(map[string]string),
		funDecls:  make(map[string]string),
		strFuns:   make(map[string]string),
		mode:      mode,
		guardSeen: make(map[string]bool),
	}
}

// sortSMT renders a translator sort in the context's numeric mode.
func (c *vcContext) sortSMT(s sortKind) string {
	if s == sortInt && c.mode == modeBV {
		return "(_ BitVec 64)"
	}
	return s.smt()
}

// intLiteral renders an integer literal in the current mode. Int mode keeps
// the source text (byte-identical to the pre-M13 goldens); BV mode renders a
// 64-bit bitvector literal.
func (c *vcContext) intLiteral(text string) (term, bool) {
	if c.mode == modeInt {
		return intTerm(text), true
	}
	n, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return term{}, false
	}
	return term{smt: "(_ bv" + strconv.FormatUint(n, 10) + " 64)", sort: sortInt}, true
}

// zero is the additive identity in the current mode.
func (c *vcContext) zero() string {
	if c.mode == modeBV {
		return "(_ bv0 64)"
	}
	return "0"
}

// one is the multiplicative identity in the current mode, used by the
// len-append rewrite's `+ 1`.
func (c *vcContext) one() string {
	if c.mode == modeBV {
		return "(_ bv1 64)"
	}
	return "1"
}

// arithSMT applies an arithmetic operator in the current mode. The Int branch
// produces exactly the pre-M13 strings.
func (c *vcContext) arithSMT(op, l, r string) string {
	if c.mode == modeBV {
		switch op {
		case "+":
			return "(bvadd " + l + " " + r + ")"
		case "-":
			return "(bvsub " + l + " " + r + ")"
		case "*":
			return "(bvmul " + l + " " + r + ")"
		case "/":
			return "(bvsdiv " + l + " " + r + ")"
		case "%":
			return "(bvsrem " + l + " " + r + ")"
		}
	}
	return "(" + op + " " + l + " " + r + ")"
}

// negSMT applies unary negation in the current mode.
func (c *vcContext) negSMT(t string) string {
	if c.mode == modeBV {
		return "(bvneg " + t + ")"
	}
	return "(- " + t + ")"
}

// relSMT applies a comparison relation in the current mode. `=` and `distinct`
// are mode-independent; the orderings become signed bitvector comparisons.
func (c *vcContext) relSMT(op, l, r string) string {
	if c.mode == modeBV {
		switch op {
		case "<":
			op = "bvslt"
		case "<=":
			op = "bvsle"
		case ">":
			op = "bvsgt"
		case ">=":
			op = "bvsge"
		}
	}
	return "(" + op + " " + l + " " + r + ")"
}

// addGuard records a side condition once, in canonical text form. The same
// guard is never added twice, so a repeated division or arithmetic subterm
// contributes one guard. An empty expr marks an always-relevant guard (a
// nonzero divisor); otherwise expr is the protected arithmetic subterm, used to
// drop guards for values the claim never mentions.
func (c *vcContext) addGuard(expr, guard string) {
	if c.guardSeen[guard] {
		return
	}
	c.guardSeen[guard] = true
	c.guards = append(c.guards, pendingGuard{expr: expr, text: guard})
}

// int64MinSMT and int64MaxSMT are the signed 64-bit bounds, rendered so z3
// parses the negative minimum as a numeral application.
const (
	int64MinSMT = "(- 9223372036854775808)"
	int64MaxSMT = "9223372036854775807"
)

// arithRangeGuard is the side condition that the arithmetic term e is
// representable as a runtime int64. In modeInt, SMT integers are mathematical
// and unbounded; a term outside this range is exactly where the runtime wraps.
func arithRangeGuard(e string) string {
	return "(and (<= " + int64MinSMT + " " + e + ") (<= " + e + " " + int64MaxSMT + "))"
}

// checkedArith renders an arithmetic operator and, on the fast Int path,
// records the no-overflow range guard for the result. BV64 wraps by
// construction, so it needs no range guard.
func (c *vcContext) checkedArith(op, l, r string) string {
	e := c.arithSMT(op, l, r)
	if c.mode == modeInt {
		c.addGuard(e, arithRangeGuard(e))
	}
	return e
}

// checkedNeg renders unary integer negation and, on the fast Int path, records
// the same no-overflow range guard checkedArith records for binary arithmetic.
// `-INT64_MIN` wraps to INT64_MIN at run time while SMT integers are
// unbounded, so without the guard `requires n < 0; ensures -n > 0` was falsely
// PROVEN at n = INT64_MIN (Kimi #1). BV64 uses bvneg, which wraps by
// construction and needs no guard.
func (c *vcContext) checkedNeg(t string) string {
	e := c.negSMT(t)
	if c.mode == modeInt {
		c.addGuard(e, arithRangeGuard(e))
	}
	return e
}

// guardedGoal makes a claim conditional on its relevant side conditions: the
// goal becomes `(=> (and guards...) claim)`. A guard is relevant when it is
// always-on (a divisor) or when its arithmetic subterm appears in the goal or
// assumptions. The guards are deliberately NOT assumptions; evaluate()
// separately requires each to be entailed by the surrounding assumptions before
// a PROVEN verdict stands. Negating the implication still yields a genuine
// counterexample (guards hold, claim false).
func (c *vcContext) guardedGoal(goal string, assumptions []string) (string, []string) {
	scope := goal + "\n" + strings.Join(assumptions, "\n")
	var guards []string
	for _, g := range c.guards {
		if g.expr == "" || mentions(scope, g.expr) {
			guards = append(guards, g.text)
		}
	}
	if len(guards) == 0 {
		return goal, nil
	}
	conj := guards[0]
	if len(guards) > 1 {
		conj = "(and " + strings.Join(guards, " ") + ")"
	}
	return "(=> " + conj + " " + goal + ")", guards
}

// guardDivisor records the honest side condition `divisor != 0` for a
// bitblasted div/mod subterm. The Int path never encodes division, so it adds
// no guard.
func (c *vcContext) guardDivisor(divisor string) {
	if c.mode != modeBV {
		return
	}
	c.addGuard("", "(distinct "+divisor+" "+c.zero()+")")
}

// divisibleByTerm encodes `divisible_by(x, n)` in the bitblast tier as
// `bvsrem(x, n) == 0` under the nonzero-divisor guard. The Int path has no
// exact encoding, so ok is false and the caller records a skip.
func (c *vcContext) divisibleByTerm(args []term) (term, bool) {
	if c.mode != modeBV || len(args) != 2 || !isIntTerm(args[0]) || !isIntTerm(args[1]) {
		return term{}, false
	}
	c.guardDivisor(args[1].smt)
	rem := c.arithSMT("%", args[0].smt, args[1].smt)
	return term{smt: c.relSMT("=", rem, c.zero()), boolean: true}, true
}

// lookup resolves a declared constant.
func (c *vcContext) lookup(name string) (term, bool) {
	t, ok := c.symbols[name]
	return t, ok
}

// skip records an untranslatable construct.
func (c *vcContext) skip(claim, reason string) {
	c.skips = append(c.skips, Skip{Claim: claim, Reason: reason})
}

// markOpaque records an uninterpreted symbol whose meaning is unknown.
func (c *vcContext) markOpaque(smt string) {
	c.opaqueNames = append(c.opaqueNames, smt)
}

// usesOpaque reports whether the assumptions or goal actually mention an
// uninterpreted symbol, or whether an assumption had to be dropped. Opacity is
// use-sensitive: an unconstrained local that a claim never mentions must not
// turn a real counterexample into an unknown.
func (c *vcContext) usesOpaque(assumptions []string, goal string) bool {
	if c.incomplete {
		return true
	}
	if len(c.opaqueNames) == 0 {
		return false
	}
	text := goal + "\n" + strings.Join(assumptions, "\n")
	for _, name := range c.opaqueNames {
		if mentions(text, name) {
			return true
		}
	}
	return false
}

// sanitize converts a Belay name into an SMT simple symbol.
func sanitize(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '\'':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	s := b.String()
	if s == "" {
		s = "x"
	}
	if s[0] >= '0' && s[0] <= '9' {
		s = "v_" + s
	}
	return s
}

// unique returns base, or base_2, base_3, ... when base is already used.
func (c *vcContext) unique(base string) string {
	name := base
	for n := 2; c.used[name]; n++ {
		name = base + "_" + strconv.Itoa(n)
	}
	c.used[name] = true
	return name
}

// declareConst declares (or returns) a constant under a source key. The display
// name is what a counterexample prints.
func (c *vcContext) declareConst(key, display string, sort sortKind) term {
	if t, ok := c.symbols[key]; ok {
		return t
	}
	if sort != sortInt {
		c.uSort = true
	}
	name := c.unique(sanitize(key))
	c.decls = append(c.decls, "(declare-const "+name+" "+c.sortSMT(sort)+")")
	t := term{smt: name, sort: sort}
	c.symbols[key] = t
	c.display = append(c.display, DisplayName{SMT: name, Name: display})
	return t
}

// declareBoolConst declares an uninterpreted Boolean constant. It is used for
// a bare name in a claim position; the value is opaque.
func (c *vcContext) declareBoolConst(key, display string) term {
	if t, ok := c.symbols[key]; ok {
		return t
	}
	name := c.unique(sanitize(key))
	c.decls = append(c.decls, "(declare-const "+name+" Bool)")
	t := term{smt: name, sort: sortOpaque, boolean: true}
	c.symbols[key] = t
	c.display = append(c.display, DisplayName{SMT: name, Name: display})
	c.markOpaque(name)
	return t
}

// literalConst declares an uninterpreted constant for an atom, string literal,
// or unknown symbol. Equal source literals share one constant.
func (c *vcContext) literalConst(prefix, display string) term {
	key := prefix + ":" + display
	return c.declareConst(key, display, sortOpaque)
}

// stringLit declares (or reuses) the U constant for a string literal and
// records its byte length. A literal's length is known exactly, so a claim
// about it is pure arithmetic after the rewrite.
func (c *vcContext) stringLit(s string) term {
	key := "str:" + strconv.Quote(s)
	if t, ok := c.symbols[key]; ok {
		// A contract argument may have declared the same literal first (as
		// an opaque U constant); upgrade this use to a string term.
		t.sort = sortString
		if t.lenSmt == "" {
			t.lenSmt = c.lengthLiteral(len(s))
		}
		c.symbols[key] = t
		return t
	}
	t := c.declareConst(key, strconv.Quote(s), sortString)
	t.lenSmt = c.lengthLiteral(len(s))
	c.symbols[key] = t
	return t
}

// lengthLiteral renders a known byte length in the current mode.
func (c *vcContext) lengthLiteral(n int) string {
	if c.mode == modeBV {
		return "(_ bv" + strconv.Itoa(n) + " 64)"
	}
	return strconv.Itoa(n)
}

// lenFunction declares, once, the uninterpreted byte-length function
// `len : U -> Int` (M10, session-44 decision 3). Lengths are provable through
// the len-concat rewrite; the string VALUE stays opaque, so no SMT string
// theory enters the fragment.
func (c *vcContext) lenFunction() string {
	if c.lenFn != "" {
		return c.lenFn
	}
	c.lenFn = c.unique("len")
	c.decls = append(c.decls, "(declare-fun "+c.lenFn+" (U) "+c.sortSMT(sortInt)+")")
	// Range axioms: a byte length is a non-negative int64, and bounding it at
	// MaxInt64/4 keeps a sum of a few lengths (concat chains, push counts) inside
	// the linear int64 range. Without them the no-overflow guard on length
	// arithmetic would be genuinely unprovable and honest length proofs would
	// regress to UNKNOWN. The bound is a proof-side fact about lengths, not a
	// runtime restriction (no real value approaches it).
	fn := c.lenFn
	const lenMax = 2305843009213693951 // floor(MaxInt64/4)
	if c.mode == modeInt {
		c.lenAxioms = []string{
			"(forall ((x U)) (>= (" + fn + " x) 0))",
			"(forall ((x U)) (<= (" + fn + " x) " + strconv.Itoa(lenMax) + "))",
		}
	} else {
		c.lenAxioms = []string{
			"(forall ((x U)) (bvsge (" + fn + " x) (_ bv0 64)))",
			"(forall ((x U)) (bvsle (" + fn + " x) (_ bv" + strconv.Itoa(lenMax) + " 64)))",
		}
	}
	return c.lenFn
}

// lenOf returns the SMT Int term for a string/list/map term's length. A known
// length (a literal, a concat sum, a pushed list, or a literal collection) is
// reused directly; otherwise the uninterpreted len function is applied.
func (c *vcContext) lenOf(t term) (string, bool) {
	switch t.sort {
	case sortString, sortList, sortMap:
	default:
		return "", false
	}
	if t.boolean {
		return "", false
	}
	if t.lenSmt != "" {
		return t.lenSmt, true
	}
	return "(" + c.lenFunction() + " " + t.smt + ")", true
}

// stringFunction declares one shared uninterpreted `(U U) -> U` function. It
// is used for concatenation: the value is opaque, but its length is the sum of
// its parts' lengths, recorded on the term.
func (c *vcContext) stringFunction(name string) string {
	key := "stringfun:" + name
	if fn, ok := c.strFuns[key]; ok {
		return fn
	}
	fn := c.unique(sanitize(name))
	c.strFuns[key] = fn
	c.decls = append(c.decls, "(declare-fun "+fn+" (U U) U)")
	return fn
}

// concatTerm builds the term for `a ++ b`: an opaque U value carrying the
// len-concat lemma, `len(a ++ b) = len(a) + len(b)`, by construction.
func (c *vcContext) concatTerm(l, r term) (term, bool) {
	if l.sort != sortString || r.sort != sortString || l.boolean || r.boolean {
		return term{}, false
	}
	ll, ok := c.lenOf(l)
	if !ok {
		return term{}, false
	}
	rl, ok := c.lenOf(r)
	if !ok {
		return term{}, false
	}
	name := c.stringFunction("concat")
	return term{
		smt:    "(" + name + " " + l.smt + " " + r.smt + ")",
		sort:   sortString,
		lenSmt: c.checkedArith("+", ll, rl),
	}, true
}

// listFunction declares one shared uninterpreted `(U U) -> U` function. It backs
// `push`: the list VALUE is opaque, but its length is carried by construction.
func (c *vcContext) listFunction(name string) string {
	key := "listfun:" + name
	if fn, ok := c.strFuns[key]; ok {
		return fn
	}
	fn := c.unique(sanitize(name))
	c.strFuns[key] = fn
	c.decls = append(c.decls, "(declare-fun "+fn+" (U U) U)")
	return fn
}

// pushTerm builds the term for `xs.push(x)`: an opaque U value carrying the
// len-append lemma by construction, `len(xs.push(x)) = len(xs) + 1`. This is
// the list mirror of the len-concat rewrite, so a length claim about an append
// needs no axiom and no search.
func (c *vcContext) pushTerm(recv, elem term) (term, bool) {
	if recv.sort != sortList || recv.boolean {
		return term{}, false
	}
	ll, ok := c.lenOf(recv)
	if !ok {
		return term{}, false
	}
	name := c.listFunction("push")
	return term{
		smt:    "(" + name + " " + recv.smt + " " + elem.smt + ")",
		sort:   sortList,
		lenSmt: c.checkedArith("+", ll, c.one()),
	}, true
}

// listLitTerm declares an opaque list constant for a literal, carrying its exact
// length (the element count). Equal literal renderings share one constant.
func (c *vcContext) listLitTerm(x *syntax.ListExpr) term {
	display := syntax.RenderBodyExpr(x)
	key := "listlit:" + display
	if t, ok := c.symbols[key]; ok {
		return t
	}
	t := c.declareConst(key, display, sortList)
	t.lenSmt = c.lengthLiteral(len(x.Elems))
	c.symbols[key] = t
	return t
}

// mapLitTerm declares an opaque map constant for a literal, carrying its exact
// length only when that length is statically certain. Runtime maps are
// insertion-ordered and deduplicate keys (last value wins, first position
// kept), so the syntactic entry count is NOT the runtime length when a key
// repeats. An exact length is therefore claimed only when every key is a
// distinct literal or atom; a duplicate key, or a key whose equality cannot be
// decided statically, leaves the length uninterpreted (honest UNKNOWN) rather
// than proving the entry count (M22, red-team Kimi #4 / Grok #9.1).
func (c *vcContext) mapLitTerm(x *syntax.MapExpr) term {
	display := syntax.RenderBodyExpr(x)
	key := "maplit:" + display
	if t, ok := c.symbols[key]; ok {
		return t
	}
	t := c.declareConst(key, display, sortMap)
	if n, ok := distinctStaticKeyCount(x.Entries); ok {
		t.lenSmt = c.lengthLiteral(n)
	} else {
		// The runtime collapses duplicate keys, so the entry count is not the
		// length. With no decidable key equality the length stays
		// uninterpreted; marking the map constant opaque keeps a satisfiable
		// model from being misread as a counterexample (an arbitrary `len`
		// interpretation is not the runtime one).
		c.markOpaque(t.smt)
		c.skip(display, "map literal length is not statically decidable (duplicate or symbolic keys); `len` is uninterpreted")
	}
	c.symbols[key] = t
	return t
}

// distinctStaticKeyCount returns the exact map length when every key is a
// distinct statically-decidable literal or atom. Duplicate or undecidable keys
// make the length unknown: the runtime dedup rule cannot be applied without
// value equality, so no count is claimed.
func distinctStaticKeyCount(entries []syntax.MapEntry) (int, bool) {
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		k, ok := staticMapKey(e.Key)
		if !ok {
			return 0, false
		}
		if seen[k] {
			return 0, false
		}
		seen[k] = true
	}
	return len(entries), true
}

// staticMapKey renders a map key as a kind-tagged canonical string when the key
// is a literal or an atom. Two such keys are equal at runtime exactly when
// their canonical strings match; anything else (a symbol, a call, arithmetic)
// is not statically decidable.
func staticMapKey(e syntax.BodyExpr) (string, bool) {
	switch x := unparen(e).(type) {
	case *syntax.LitBodyExpr:
		switch x.Kind {
		case syntax.LitInt:
			return "i:" + x.Text, true
		case syntax.LitString:
			return "s:" + x.Text, true
		}
		return "", false
	case *syntax.AtomExpr:
		return "a:" + x.Name, true
	}
	return "", false
}

// comprehensionTerm declares an opaque list constant for a comprehension. Its
// length depends on the filter, so no exact length is claimed; `len()` over it
// uses the uninterpreted len function.
func (c *vcContext) comprehensionTerm(x *syntax.ComprehensionExpr) term {
	display := syntax.RenderBodyExpr(x)
	key := "comp:" + display
	if t, ok := c.symbols[key]; ok {
		return t
	}
	t := c.declareConst(key, display, sortList)
	c.symbols[key] = t
	return t
}

// opaqueFun applies an uninterpreted Boolean function. The symbol is keyed by
// name, arity, and argument sorts so two uses with different signatures never
// collide.
func (c *vcContext) opaqueFun(name string, args []term) term {
	sig := make([]string, len(args))
	for i, a := range args {
		sig[i] = a.sort.smt()
	}
	key := name + "(" + strings.Join(sig, ",") + ")"
	if fname, ok := c.funs[key]; ok {
		return term{smt: apply(fname, args), sort: sortOpaque, boolean: true}
	}
	fname := c.unique(sanitize(name))
	decl := "(declare-fun " + fname + " (" + strings.Join(sig, " ") + ") Bool)"
	c.funs[key] = fname
	c.funDecls[fname] = decl
	c.decls = append(c.decls, decl)
	c.markOpaque(fname)
	return term{smt: apply(fname, args), sort: sortOpaque, boolean: true}
}

func apply(fname string, args []term) string {
	if len(args) == 0 {
		return fname
	}
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = a.smt
	}
	return "(" + fname + " " + strings.Join(parts, " ") + ")"
}

// interpretedVerbs is the qualified `smt.` pack: the M3 mapping from contract
// verbs to SMT relations. Only qualified names are interpreted so the mapping
// never shadows a project composite or core verb.
var interpretedVerbs = map[string]struct {
	op    string
	arity int
}{
	"smt.eq": {"=", 2},
	"smt.ne": {"distinct", 2},
	"smt.lt": {"<", 2},
	"smt.le": {"<=", 2},
	"smt.gt": {">", 2},
	"smt.ge": {">=", 2},
}

// orderedAxioms returns the Ordered interface's three laws as universally
// quantified SMT assumptions and registers the uninterpreted `less` predicate.
// This is the M20 translation-level rule for a generic proof: T is a fresh
// uninterpreted constant, and the bound's contracts are assumed for ALL values
// of that sort. The claim then follows from the laws alone — for every T that
// satisfies the bound — which is exactly "proven once, generically".
//
// `less` is declared as `(U U) Bool`; the axioms are the strict-order laws:
// irreflexivity, asymmetry, and transitivity. They match the Base interface's
// contracts, now stated over the predicate alone so no concrete equality over T
// is needed.
func (c *vcContext) orderedAxioms() []string {
	c.uSort = true
	if _, ok := c.funs["less(U,U)"]; !ok {
		c.funs["less(U,U)"] = "less"
		c.decls = append(c.decls, "(declare-fun less (U U) Bool)")
	}
	return []string{
		"(forall ((ox U)) (not (less ox ox)))",
		"(forall ((ox U) (oy U)) (=> (less ox oy) (not (less oy ox))))",
		"(forall ((ox U) (oy U) (oz U)) (=> (and (less ox oy) (less oy oz)) (less ox oz)))",
	}
}

// translateArg translates one contract argument.
func (c *vcContext) translateArg(a syntax.Arg, lookup lookupFunc) (term, bool) {
	switch a.Kind {
	case syntax.ArgLiteral:
		if a.Lit == syntax.LitInt {
			return c.intLiteral(a.Value)
		}
		return c.literalConst("str", strconv.Quote(a.Value)), true
	case syntax.ArgAtom:
		return c.literalConst("atom", a.Value), true
	case syntax.ArgSym:
		if lookup != nil {
			if t, ok := lookup(a.Value); ok {
				return t, true
			}
		}
		return c.literalConst("sym", a.Value), true
	}
	return term{}, false
}

// translateVerb translates one contract verb instance. The returned reason is
// non-empty only when the verb is in the interpreted pack but its arguments do
// not fit the fragment.
func (c *vcContext) translateVerb(v syntax.VerbInstance, lookup lookupFunc) (term, bool, string) {
	args := make([]term, len(v.Args))
	for i, a := range v.Args {
		t, ok := c.translateArg(a, lookup)
		if !ok {
			return term{}, false, "unsupported contract argument"
		}
		args[i] = t
	}
	if v.Name == "divisible_by" {
		if len(args) != 2 {
			return term{}, false, "`divisible_by` expects 2 arguments"
		}
		for _, a := range args {
			if !isIntTerm(a) {
				return term{}, false, "`divisible_by` expects integer arguments"
			}
		}
		if t, ok := c.divisibleByTerm(args); ok {
			return t, true, ""
		}
		c.skip(v.Canonical(), "divisible_by requires the bitblast tier")
		return c.opaqueFun(v.Name, args), true, ""
	}
	if sig, ok := interpretedVerbs[v.Name]; ok {
		if len(args) != sig.arity {
			return term{}, false, "`" + v.Name + "` expects " + strconv.Itoa(sig.arity) + " arguments"
		}
		for _, a := range args {
			if a.sort != sortInt || a.boolean {
				return term{}, false, "`" + v.Name + "` compares non-integer values; only Int is in the M3 fragment"
			}
		}
		return term{smt: c.relSMT(sig.op, args[0].smt, args[1].smt), boolean: true}, true, ""
	}
	// A Base condition verb means the same thing in a contract as it does in a
	// `when` citation (rule: one dictionary, two roles). Its Int encoding is
	// the fragment's, so `ensures is_at_least(result, 0)` is decidable rather
	// than opaque. Non-Int or wrong-arity uses fall through to the opaque path,
	// exactly as they do in a condition.
	if t, ok := c.baseConditionTerm(v.Name, args); ok {
		return t, true, ""
	}
	// A cited verb with no readable definition is the opaque-by-design seam.
	c.opaqueCitation = true
	return c.opaqueFun(v.Name, args), true, ""
}

// translateClaim translates a law claim, which must be Boolean.
func (c *vcContext) translateClaim(e syntax.Expr, lookup lookupFunc) (term, bool, string) {
	switch x := e.(type) {
	case *syntax.BinaryExpr:
		switch x.Op {
		case "and", "or", "implies":
			l, lok, lreason := c.translateClaim(x.Left, lookup)
			if !lok {
				return term{}, false, lreason
			}
			r, rok, rreason := c.translateClaim(x.Right, lookup)
			if !rok {
				return term{}, false, rreason
			}
			op := x.Op
			if op == "implies" {
				op = "=>"
			}
			return term{smt: "(" + op + " " + l.smt + " " + r.smt + ")", boolean: true}, true, ""
		case "==", "!=", "<", "<=":
			l, lok, lreason := c.translateValue(x.Left, lookup)
			if !lok {
				return term{}, false, lreason
			}
			r, rok, rreason := c.translateValue(x.Right, lookup)
			if !rok {
				return term{}, false, rreason
			}
			if l.sort != sortInt || r.sort != sortInt || l.boolean || r.boolean {
				return term{}, false, "comparison `" + x.Op + "` over non-integer values is outside the M3 fragment"
			}
			op := x.Op
			switch op {
			case "==":
				op = "="
			case "!=":
				op = "distinct"
			}
			return term{smt: c.relSMT(op, l.smt, r.smt), boolean: true}, true, ""
		case "in":
			return term{}, false, "`in` over collections is outside the M3 decidable fragment"
		default:
			return term{}, false, "unsupported claim operator `" + x.Op + "`"
		}
	case *syntax.CallExpr:
		if x.Callee == "len" {
			return term{}, false, "`len(...)` is an Int term, not a Boolean claim"
		}
		if t, ok, reason := c.translateCall(x, lookup); ok {
			if !t.boolean {
				return term{}, false, "call `" + x.Callee + "` is not a Boolean claim"
			}
			return t, true, ""
		} else {
			return term{}, false, reason
		}
	case *syntax.NotExpr:
		t, ok, reason := c.translateClaim(x.Operand, lookup)
		if !ok {
			return term{}, false, reason
		}
		return term{smt: "(not " + t.smt + ")", boolean: true}, true, ""
	case *syntax.NameExpr:
		if lookup != nil {
			if t, ok := lookup(x.Name); ok {
				if t.boolean {
					return t, true, ""
				}
				return term{}, false, "`" + x.Name + "` is a value, not a Boolean claim"
			}
		}
		return c.declareBoolConst("pred:"+x.Name, x.Name), true, ""
	default:
		return term{}, false, "literal used as a claim is outside the M3 fragment"
	}
}

// translateValue translates a non-Boolean claim value.
func (c *vcContext) translateValue(e syntax.Expr, lookup lookupFunc) (term, bool, string) {
	switch x := e.(type) {
	case *syntax.LitExpr:
		if x.Kind == syntax.LitInt {
			t, ok := c.intLiteral(x.Text)
			if !ok {
				return term{}, false, "integer literal `" + x.Text + "` is outside the 64-bit bitvector range"
			}
			return t, true, ""
		}
		return c.literalConst("str", strconv.Quote(x.Text)), true, ""
	case *syntax.NameExpr:
		if lookup != nil {
			if t, ok := lookup(x.Name); ok {
				return t, true, ""
			}
		}
		return c.literalConst("sym", x.Name), true, ""
	case *syntax.CallExpr:
		if x.Callee == "len" {
			return c.lawLen(x, lookup)
		}
		return c.translateCall(x, lookup)
	case *syntax.BinaryExpr:
		return c.lawBin(x, lookup)
	case *syntax.NegExpr:
		inner, ok, reason := c.translateValue(x.Operand, lookup)
		if !ok {
			return term{}, false, reason
		}
		if !isIntTerm(inner) {
			return term{}, false, "unary `-` is defined over Int terms"
		}
		return term{smt: c.checkedNeg(inner.smt), sort: sortInt}, true, ""
	default:
		return term{}, false, "nested expression in value position is outside the M3 fragment"
	}
}

// lawLen translates `len(term)` in a law claim term position (M12). It is the
// free-call spelling of the builtin `.len()` method: the argument's term carries
// its byte length (a literal length, a concat sum from the len-concat rewrite,
// or the uninterpreted len function), so the result is an SMT Int. The String
// value itself stays opaque.
func (c *vcContext) lawLen(x *syntax.CallExpr, lookup lookupFunc) (term, bool, string) {
	if len(x.Args) != 1 {
		return term{}, false, "`len` takes exactly one String term"
	}
	inner, ok, reason := c.translateValue(x.Args[0], lookup)
	if !ok {
		return term{}, false, reason
	}
	if ls, ok := c.lenOf(inner); ok {
		return intTerm(ls), true, ""
	}
	return term{}, false, "`len` is defined over String, List, and Map terms"
}

// lawBin translates a law claim's term arithmetic (M12):
//
//	Int + - *   -> SMT Int arithmetic (`*` linear-only)
//	String ++   -> opaque U value carrying the len-concat sum by construction
//
// A non-linear `var * var` is refused with a reason so the dependent claim is
// UNKNOWN and the skip is recorded; the bitblast-retry tier is a later knob
// (session-47 rule 6), never the default path. `++` in a non-len position stays
// opaque: the term has the String sort and any String comparison remains
// outside the fragment, honestly unknown.
func (c *vcContext) lawBin(x *syntax.BinaryExpr, lookup lookupFunc) (term, bool, string) {
	switch x.Op {
	case "+", "-", "*":
		l, lok, lreason := c.translateValue(x.Left, lookup)
		if !lok {
			return term{}, false, lreason
		}
		r, rok, rreason := c.translateValue(x.Right, lookup)
		if !rok {
			return term{}, false, rreason
		}
		if !isIntTerm(l) || !isIntTerm(r) {
			return term{}, false, "arithmetic `" + x.Op + "` is defined over Int terms"
		}
		if c.mode == modeInt && x.Op == "*" && !isConstIntExpr(x.Left) && !isConstIntExpr(x.Right) {
			return term{}, false, "nonlinear multiplication `" + renderExpr(x) +
				"`: only `const * value` is in the provable fragment"
		}
		return term{smt: c.checkedArith(x.Op, l.smt, r.smt), sort: sortInt}, true, ""
	case "/", "%":
		l, lok, lreason := c.translateValue(x.Left, lookup)
		if !lok {
			return term{}, false, lreason
		}
		r, rok, rreason := c.translateValue(x.Right, lookup)
		if !rok {
			return term{}, false, rreason
		}
		if !isIntTerm(l) || !isIntTerm(r) {
			return term{}, false, "arithmetic `" + x.Op + "` is defined over Int terms"
		}
		if c.mode == modeInt {
			return term{}, false, "division requires the bitblast tier"
		}
		c.guardDivisor(r.smt)
		return term{smt: c.arithSMT(x.Op, l.smt, r.smt), sort: sortInt}, true, ""
	case "++":
		l, lok, lreason := c.translateValue(x.Left, lookup)
		if !lok {
			return term{}, false, lreason
		}
		r, rok, rreason := c.translateValue(x.Right, lookup)
		if !rok {
			return term{}, false, rreason
		}
		t, ok := c.concatTerm(l, r)
		if !ok {
			return term{}, false, "`++` concatenates String terms"
		}
		// The value is opaque; the length is carried by construction, so a
		// `len(...)` around this term needs no axiom.
		c.skip(renderExpr(x), "string concat is opaque; only its byte length is provable (len-concat lemma)")
		return t, true, ""
	}
	return term{}, false, "unsupported term operator `" + x.Op + "`"
}

// isConstIntExpr reports whether a law term is an integer literal, including a
// negated literal. Linear multiplication needs at least one such operand.
func isConstIntExpr(e syntax.Expr) bool {
	switch x := e.(type) {
	case *syntax.LitExpr:
		return x.Kind == syntax.LitInt
	case *syntax.NegExpr:
		l, ok := x.Operand.(*syntax.LitExpr)
		return ok && l.Kind == syntax.LitInt
	}
	return false
}

// translateCall translates a verb result or member call. Interpreted `smt.`
// relations become comparisons; everything else is an opaque Boolean function.
func (c *vcContext) translateCall(x *syntax.CallExpr, lookup lookupFunc) (term, bool, string) {
	args := make([]term, len(x.Args))
	for i, a := range x.Args {
		t, ok, reason := c.translateValue(a, lookup)
		if !ok {
			return term{}, false, reason
		}
		args[i] = t
	}
	if x.Callee == "divisible_by" {
		if len(args) != 2 {
			return term{}, false, "`divisible_by` expects 2 arguments"
		}
		for _, a := range args {
			if !isIntTerm(a) {
				return term{}, false, "`divisible_by` expects integer arguments"
			}
		}
		if t, ok := c.divisibleByTerm(args); ok {
			return t, true, ""
		}
		c.skip(x.Callee+"("+joinTerms(args)+")", "divisible_by requires the bitblast tier")
		return c.opaqueFun(x.Callee, args), true, ""
	}
	if sig, ok := interpretedVerbs[x.Callee]; ok {
		if len(args) != sig.arity {
			return term{}, false, "`" + x.Callee + "` expects " + strconv.Itoa(sig.arity) + " arguments"
		}
		for _, a := range args {
			if a.sort != sortInt || a.boolean {
				return term{}, false, "`" + x.Callee + "` compares non-integer values; only Int is in the M3 fragment"
			}
		}
		return term{smt: c.relSMT(sig.op, args[0].smt, args[1].smt), boolean: true}, true, ""
	}
	// M26: a claim call may name a Base condition verb. It means the same thing
	// it does in a VerbInstance contract (`ensures is_at_least(result, 0)`) and
	// in a `when` citation, so an inlined interface law such as
	// `ensures !ok(x)` with `ok(x) { is_positive(x) }` is decidable rather than
	// opaque. Non-Int or wrong-arity uses fall through to the opaque path.
	if t, ok := c.baseConditionTerm(x.Callee, args); ok {
		return t, true, ""
	}
	// A cited call with no readable definition is the opaque-by-design seam.
	c.opaqueCitation = true
	return c.opaqueFun(x.Callee, args), true, ""
}

// sortOfType classifies a declared type. Only the exact Int type has an
// integer interpretation, and the exact String type is the string sort (also
// SMT U, but carrying the len-concat length discipline). Unions, capabilities,
// and unknowns are all uninterpreted.
func sortOfType(t *syntax.Type) sortKind {
	if t == nil {
		return sortOpaque
	}
	if t.Kind == syntax.TypeName {
		switch t.Name {
		case "Int":
			if len(t.Args) == 0 {
				return sortInt
			}
		case "String":
			if len(t.Args) == 0 {
				return sortString
			}
		case "List":
			return sortList
		case "Map":
			return sortMap
		}
	}
	return sortOpaque
}

// bodyTerm translates a body expression into an SMT term for let-inlining, the
// M7.2 bridge between body operators and the unchanged claims language:
//
//	Int + - *          -> SMT Int arithmetic (`*` linear-only)
//	String ++          -> opaque U value with a provable byte length
//	<str>.len()        -> SMT Int length (`len` uninterpreted; concat rewrites)
//	unary -            -> SMT negation
//	== != < <=         -> SMT relations
//	and or implies     -> SMT Boolean connectives
//	if/else            -> ite
//
// Everything else (calls, fields, atoms, other methods) is refused with a
// reason so the caller can record an honest per-claim UNKNOWN instead of
// guessing.
func (c *vcContext) bodyTerm(e syntax.BodyExpr) (term, bool, string) {
	switch x := unparen(e).(type) {
	case *syntax.LitBodyExpr:
		if x.Kind == syntax.LitInt {
			t, ok := c.intLiteral(x.Text)
			if !ok {
				return term{}, false, "integer literal `" + x.Text + "` is outside the 64-bit bitvector range"
			}
			return t, true, ""
		}
		return c.stringLit(x.Text), true, ""
	case *syntax.InterpStringExpr:
		return c.interpTerm(x)
	case *syntax.SymExpr:
		if strings.Contains(x.Name, ".") {
			return term{}, false, "field selection `" + x.Name + "` is opaque"
		}
		if t, ok := c.inline[x.Name]; ok {
			return t, true, ""
		}
		if t, ok := c.lookup(x.Name); ok {
			return t, true, ""
		}
		return term{}, false, "`" + x.Name + "` is not a declared integer value"
	case *syntax.UnaryExpr:
		if x.Op != "-" {
			return term{}, false, "unsupported unary operator `" + x.Op + "`"
		}
		inner, ok, reason := c.bodyTerm(x.Operand)
		if !ok {
			return term{}, false, reason
		}
		if !isIntTerm(inner) {
			return term{}, false, "unary `-` is defined over Int"
		}
		return term{smt: c.checkedNeg(inner.smt), sort: sortInt}, true, ""
	case *syntax.BinExpr:
		return c.binTerm(x)
	case *syntax.CallBodyExpr:
		return c.methodTerm(x)
	case *syntax.ListExpr:
		return c.listLitTerm(x), true, ""
	case *syntax.MapExpr:
		return c.mapLitTerm(x), true, ""
	case *syntax.ComprehensionExpr:
		return c.comprehensionTerm(x), true, ""
	case *syntax.IfExpr:
		return c.ifTerm(x)
	case *syntax.WhenExpr:
		return c.whenTerm(x)
	}
	return term{}, false, "expression is outside the provable body fragment (calls, fields, atoms, and other methods stay opaque)"
}

// interpTerm translates an interpolated literal as the `++` chain it denotes
// (M17b). Each part contributes a String term whose byte length is known or
// carried: a literal run is a string constant with its exact length, a
// String-sorted expression keeps its own length term, and every other part —
// an Int, a Bool, a record, or anything outside the fragment — becomes an
// OPAQUE rendered string constant with an uninterpreted length.
//
// That last rule is the sort-confusion guard: an Int term must never be merged
// as if it were the string it renders to, because `len(n)` and `len("42")` are
// unrelated (a two-digit Int renders to two bytes; a five-digit one does not).
// Only the rendered constant's (unknown) length enters, so no false claim is
// provable.
//
// The merge is concatTerm, so the value carries
// `len(interp) = sum of part lengths` by construction — the interpolation
// length-provability result, the same lemma `++` uses. The string VALUE stays
// opaque; a skip records that only its byte length is provable.
func (c *vcContext) interpTerm(x *syntax.InterpStringExpr) (term, bool, string) {
	var acc term
	have := false
	for _, seg := range x.Segs {
		var part term
		if seg.Kind == syntax.InterpLit {
			part = c.stringLit(seg.Lit)
		} else {
			t, ok, _ := c.bodyTerm(seg.Expr)
			if ok && t.sort == sortString && !t.boolean {
				part = t
			} else {
				// The part renders to text whose length is unrelated to any
				// value term: keep it opaque, with no known length.
				part = c.renderedStringConst(syntax.RenderBodyExpr(seg.Expr))
				c.skip("interpolation part "+syntax.RenderBodyExpr(seg.Expr),
					"a non-String interpolation part is rendered at run time; its byte length is not provable")
			}
		}
		if !have {
			acc, have = part, true
			continue
		}
		merged, ok := c.concatTerm(acc, part)
		if !ok {
			return term{}, false, "string interpolation parts must be String terms"
		}
		acc = merged
	}
	if !have {
		acc = c.stringLit("")
	}
	c.skip(syntax.RenderBodyExpr(x),
		"interpolation is opaque; only its byte length is provable (len-concat lemma)")
	return acc, true, ""
}

// renderedStringConst declares the opaque String constant standing for a
// non-String interpolation part's rendered text. Equal part renderings share
// one constant. Its length is deliberately unknown: only the uninterpreted
// `len` function applies.
func (c *vcContext) renderedStringConst(display string) term {
	key := "interp:" + display
	if t, ok := c.symbols[key]; ok {
		return t
	}
	t := c.declareConst(key, display, sortString)
	c.markOpaque(t.smt)
	return t
}

// methodTerm translates the provable built-in method calls: `.len()` on a
// String, List, or Map receiver, and `.push(...)` on a List. A receiver's term
// carries its length (a literal count, a concat sum, or a pushed list's
// `len + 1`), so a length question is SMT Int arithmetic. Every other method
// (prefix, suffix, contains, quote, to_str, get, first, sum, set, keys,
// values) is opaque: the claim language has no theory to decide it.
func (c *vcContext) methodTerm(x *syntax.CallBodyExpr) (term, bool, string) {
	method, recvExpr, ok := methodReceiver(x.Callee)
	if !ok {
		return term{}, false, "call `" + syntax.RenderBodyExpr(x) + "` is outside the provable body fragment"
	}
	recv, ok, reason := c.bodyTerm(recvExpr)
	if !ok {
		return term{}, false, reason
	}
	switch method {
	case "len":
		if len(x.Args) != 0 {
			return term{}, false, "`len` takes no arguments"
		}
		ls, ok := c.lenOf(recv)
		if !ok {
			return term{}, false, "`len` is defined over String, List, and Map receivers"
		}
		return term{smt: ls, sort: sortInt}, true, ""
	case "push":
		if len(x.Args) != 1 {
			return term{}, false, "`push` takes exactly one argument"
		}
		// The pushed value's identity does not affect the length, and its
		// term may have any sort (Int, String, another list). Represent it as
		// an opaque U constant so the push function keeps one fixed SMT
		// signature while the len-append rewrite still applies.
		elem := c.literalConst("pushelem", syntax.RenderBodyExpr(x.Args[0]))
		t, ok := c.pushTerm(recv, elem)
		if !ok {
			return term{}, false, "`push` is defined over List receivers"
		}
		c.skip(syntax.RenderBodyExpr(x), "list push is opaque; only its length is provable (len-append lemma)")
		return t, true, ""
	}
	return term{}, false, "method `" + method + "` on a collection is opaque; only `len` and `push` lengths are provable"
}

// methodReceiver splits a method callee into its method name and receiver
// expression. A dotted symbol `out.len` is one lexer token; the head is the
// receiver and the single tail segment is the method.
func methodReceiver(callee syntax.BodyExpr) (string, syntax.BodyExpr, bool) {
	switch x := unparen(callee).(type) {
	case *syntax.SymExpr:
		head, rest, tail := splitHead(x.Name)
		if !tail || strings.Contains(rest, ".") {
			return "", nil, false
		}
		return rest, &syntax.SymExpr{Name: head, Line: x.Line, Col: x.Col}, true
	case *syntax.FieldBodyExpr:
		return x.Name, x.Recv, true
	}
	return "", nil, false
}

// binTerm translates one infix body operator application.
func (c *vcContext) binTerm(x *syntax.BinExpr) (term, bool, string) {
	switch x.Op {
	case "+", "-", "*":
		l, lok, lreason := c.bodyTerm(x.Left)
		if !lok {
			return term{}, false, lreason
		}
		r, rok, rreason := c.bodyTerm(x.Right)
		if !rok {
			return term{}, false, rreason
		}
		if !isIntTerm(l) || !isIntTerm(r) {
			return term{}, false, "arithmetic `" + x.Op + "` is defined over Int"
		}
		if c.mode == modeInt && x.Op == "*" && !isConstInt(x.Left) && !isConstInt(x.Right) {
			return term{}, false, "nonlinear multiplication `" + syntax.RenderBodyExpr(x) +
				"`: only `const * value` is in the provable fragment"
		}
		return term{smt: c.checkedArith(x.Op, l.smt, r.smt), sort: sortInt}, true, ""
	case "/", "%":
		l, lok, lreason := c.bodyTerm(x.Left)
		if !lok {
			return term{}, false, lreason
		}
		r, rok, rreason := c.bodyTerm(x.Right)
		if !rok {
			return term{}, false, rreason
		}
		if !isIntTerm(l) || !isIntTerm(r) {
			return term{}, false, "arithmetic `" + x.Op + "` is defined over Int"
		}
		if c.mode == modeInt {
			return term{}, false, "division requires the bitblast tier"
		}
		c.guardDivisor(r.smt)
		return term{smt: c.arithSMT(x.Op, l.smt, r.smt), sort: sortInt}, true, ""
	case "++":
		l, lok, lreason := c.bodyTerm(x.Left)
		if !lok {
			return term{}, false, lreason
		}
		r, rok, rreason := c.bodyTerm(x.Right)
		if !rok {
			return term{}, false, rreason
		}
		t, ok := c.concatTerm(l, r)
		if !ok {
			return term{}, false, "`++` concatenates String values"
		}
		// The string value itself is opaque. Recording the skip keeps the
		// honesty trail visible: only the byte length is provable, via the
		// len-concat lemma applied by construction.
		c.skip(syntax.RenderBodyExpr(x), "string concat is opaque; only its byte length is provable (len-concat lemma)")
		return t, true, ""
	case "==", "!=", "<", "<=":
		l, lok, lreason := c.bodyTerm(x.Left)
		if !lok {
			return term{}, false, lreason
		}
		r, rok, rreason := c.bodyTerm(x.Right)
		if !rok {
			return term{}, false, rreason
		}
		if !isIntTerm(l) || !isIntTerm(r) {
			return term{}, false, "comparison `" + x.Op + "` over non-integer values is outside the provable fragment"
		}
		op := x.Op
		switch op {
		case "==":
			op = "="
		case "!=":
			op = "distinct"
		}
		return term{smt: c.relSMT(op, l.smt, r.smt), boolean: true}, true, ""
	case "and", "or", "implies":
		l, lok, lreason := c.bodyTerm(x.Left)
		if !lok {
			return term{}, false, lreason
		}
		r, rok, rreason := c.bodyTerm(x.Right)
		if !rok {
			return term{}, false, rreason
		}
		if !l.boolean || !r.boolean {
			return term{}, false, "`" + x.Op + "` combines Boolean claims"
		}
		op := x.Op
		if op == "implies" {
			op = "=>"
		}
		return term{smt: "(" + op + " " + l.smt + " " + r.smt + ")", boolean: true}, true, ""
	}
	return term{}, false, "unsupported body operator `" + x.Op + "`"
}

// ifTerm translates `if cond { then } else { else }` as an SMT ite. Only pure
// branch values are inlined; a branch with statements degrades the dependent
// claim to UNKNOWN rather than inventing a value.
func (c *vcContext) ifTerm(x *syntax.IfExpr) (term, bool, string) {
	if x.Else == nil {
		return term{}, false, "`if` without `else` has no value"
	}
	if len(x.Then.Stmts) > 0 || !x.Then.HasResult {
		return term{}, false, "`if` branch with statements is outside the inlined fragment"
	}
	if len(x.Else.Stmts) > 0 || !x.Else.HasResult {
		return term{}, false, "`if` branch with statements is outside the inlined fragment"
	}
	cond, ok, reason := c.bodyTerm(x.Cond)
	if !ok {
		return term{}, false, reason
	}
	if !cond.boolean {
		return term{}, false, "`if` condition is not a Boolean claim"
	}
	thenT, ok, reason := c.bodyTerm(x.Then.Result)
	if !ok {
		return term{}, false, reason
	}
	elseT, ok, reason := c.bodyTerm(x.Else.Result)
	if !ok {
		return term{}, false, reason
	}
	if thenT.sort != elseT.sort || thenT.boolean != elseT.boolean {
		return term{}, false, "`if` branches have different sorts"
	}
	return term{
		smt:     "(ite " + cond.smt + " " + thenT.smt + " " + elseT.smt + ")",
		sort:    thenT.sort,
		boolean: thenT.boolean,
	}, true, ""
}

// whenTerm translates a when/else value as an SMT ite. Only pure branch values
// are inlined; a statement-bearing branch degrades the dependent claim to
// UNKNOWN rather than inventing a value. The condition is a citation, so it is
// encoded through conditionTerm (Base verbs become relations; unknown verbs
// stay opaque).
func (c *vcContext) whenTerm(x *syntax.WhenExpr) (term, bool, string) {
	if x.Else == nil {
		return term{}, false, "`when` without `else` has no value"
	}
	if len(x.Then.Stmts) > 0 || !x.Then.HasResult {
		return term{}, false, "`when` branch with statements is outside the inlined fragment"
	}
	if len(x.Else.Stmts) > 0 || !x.Else.HasResult {
		return term{}, false, "`when` branch with statements is outside the inlined fragment"
	}
	cond, ok, reason := c.conditionTerm(x.Cond, false)
	if !ok {
		return term{}, false, reason
	}
	thenT, ok, reason := c.bodyTerm(x.Then.Result)
	if !ok {
		return term{}, false, reason
	}
	elseT, ok, reason := c.bodyTerm(x.Else.Result)
	if !ok {
		return term{}, false, reason
	}
	if thenT.sort != elseT.sort || thenT.boolean != elseT.boolean {
		return term{}, false, "`when` branches have different sorts"
	}
	return term{
		smt:     "(ite " + cond.smt + " " + thenT.smt + " " + elseT.smt + ")",
		sort:    thenT.sort,
		boolean: thenT.boolean,
	}, true, ""
}

// conditionTerm encodes a when condition citation as an SMT Boolean term.
// Base verbs with Int arguments get their fragment-decidable meaning, so a
// branch assumption is a real fact (`is_negative(n)` becomes `(< n 0)`).
// Unknown verbs, string predicates, and non-Int arguments stay opaque; that is
// honest, and negation of an opaque fact is still a sound assumption.
func (c *vcContext) conditionTerm(v syntax.VerbInstance, negated bool) (term, bool, string) {
	var out term
	if !v.HasArgs {
		if t, ok := c.inline[v.Name]; ok && t.boolean {
			out = t
		} else if t, ok := c.lookup(v.Name); ok && t.boolean {
			out = t
		} else {
			out = c.declareBoolConst("cond:"+v.Name, v.Name)
		}
	} else {
		args := make([]term, len(v.Args))
		for i, a := range v.Args {
			t, ok := c.translateArg(a, c.lookup)
			if !ok {
				return term{}, false, "unsupported condition argument"
			}
			args[i] = t
		}
		if v.Name == "divisible_by" {
			if t, ok := c.divisibleByTerm(args); ok {
				out = t
			} else {
				if c.mode != modeBV {
					c.skip(v.Canonical(), "divisible_by requires the bitblast tier")
				}
				out = c.opaqueFun(v.Name, args)
			}
		} else if t, ok := c.baseConditionTerm(v.Name, args); ok {
			out = t
		} else {
			out = c.opaqueFun(v.Name, args)
		}
	}
	if negated {
		out = term{smt: "(not " + out.smt + ")", sort: sortOpaque, boolean: true}
	}
	return out, true, ""
}

// baseConditionTerm maps a Base condition verb over integer arguments to its
// SMT relation. ok is false when the verb is not Base, has the wrong arity, or
// has a non-integer argument; the caller then falls back to an opaque function.
func (c *vcContext) baseConditionTerm(name string, args []term) (term, bool) {
	ints := func(n int) bool {
		if len(args) != n {
			return false
		}
		for _, a := range args {
			if !isIntTerm(a) {
				return false
			}
		}
		return true
	}
	rel := func(op string, n int) (term, bool) {
		if !ints(n) {
			return term{}, false
		}
		return term{smt: c.relSMT(op, args[0].smt, args[1].smt), boolean: true}, true
	}
	switch name {
	case "is_positive":
		if !ints(1) {
			return term{}, false
		}
		return term{smt: c.relSMT(">", args[0].smt, c.zero()), boolean: true}, true
	case "is_negative":
		if !ints(1) {
			return term{}, false
		}
		return term{smt: c.relSMT("<", args[0].smt, c.zero()), boolean: true}, true
	case "is_zero":
		if !ints(1) {
			return term{}, false
		}
		return term{smt: c.relSMT("=", args[0].smt, c.zero()), boolean: true}, true
	case "is_less_than":
		return rel("<", 2)
	case "is_at_most":
		return rel("<=", 2)
	case "is_equal":
		if len(args) == 2 && isIntTerm(args[0]) && isIntTerm(args[1]) {
			return term{smt: c.relSMT("=", args[0].smt, args[1].smt), boolean: true}, true
		}
		return term{}, false
	case "is_not_equal":
		if len(args) == 2 && isIntTerm(args[0]) && isIntTerm(args[1]) {
			return term{smt: c.relSMT("distinct", args[0].smt, args[1].smt), boolean: true}, true
		}
		return term{}, false
	case "is_greater_than":
		return rel(">", 2)
	case "is_at_least":
		return rel(">=", 2)
	case "in_range":
		if !ints(3) {
			return term{}, false
		}
		return term{smt: "(and " + c.relSMT("<=", args[1].smt, args[0].smt) + " " + c.relSMT("<", args[0].smt, args[2].smt) + ")", boolean: true}, true
	case "expired":
		if !ints(2) {
			return term{}, false
		}
		return term{smt: c.relSMT(">", args[0].smt, args[1].smt), boolean: true}, true
	}
	return term{}, false
}

func joinTerms(args []term) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = a.smt
	}
	return strings.Join(parts, " ")
}

// isIntTerm reports whether a term is a plain SMT Int value (not Boolean).
func isIntTerm(t term) bool { return t.sort == sortInt && !t.boolean }

// isConstInt reports whether an expression is an integer literal, including a
// negated literal. Linear multiplication needs at least one such operand.
func isConstInt(e syntax.BodyExpr) bool {
	switch x := unparen(e).(type) {
	case *syntax.LitBodyExpr:
		return x.Kind == syntax.LitInt
	case *syntax.UnaryExpr:
		if x.Op != "-" {
			return false
		}
		l, ok := unparen(x.Operand).(*syntax.LitBodyExpr)
		return ok && l.Kind == syntax.LitInt
	}
	return false
}

// operatorRoot reports whether a binding's value is an operator, if/else,
// when, collection literal/comprehension, or provable-length expression, the
// values that need let-inlining.
func operatorRoot(e syntax.BodyExpr) bool {
	switch unparen(e).(type) {
	case *syntax.BinExpr, *syntax.UnaryExpr, *syntax.IfExpr, *syntax.WhenExpr,
		*syntax.ListExpr, *syntax.MapExpr, *syntax.ComprehensionExpr,
		*syntax.InterpStringExpr:
		return true
	case *syntax.CallBodyExpr:
		c := unparen(e).(*syntax.CallBodyExpr)
		return isLenMethodCall(c) || isPushMethodCall(c)
	}
	return false
}

// isLenMethodCall reports whether e is a zero-argument `.len()` call, the one
// built-in method whose result is an SMT Int.
func isLenMethodCall(x *syntax.CallBodyExpr) bool {
	if len(x.Args) != 0 {
		return false
	}
	method, _, ok := methodReceiver(x.Callee)
	return ok && method == "len"
}

// isPushMethodCall reports whether e is a one-argument `.push(...)` call, whose
// length is provable by the len-append rewrite.
func isPushMethodCall(x *syntax.CallBodyExpr) bool {
	if len(x.Args) != 1 {
		return false
	}
	method, _, ok := methodReceiver(x.Callee)
	return ok && method == "push"
}

// firstReason returns reason when non-empty, else fallback.
func firstReason(reason, fallback string) string {
	if strings.TrimSpace(reason) != "" {
		return reason
	}
	return fallback
}

// MethodResolver resolves a dotted capability/interface call to its declared
// contract surface (M34). It returns nil for a call that carries no
// obligations: an unresolved authority head, an unknown method, or a method
// whose declaration has no `requires` clauses. A resolver is a pure lookup, so
// the same call spelling under different receiver types stays unambiguous.
type MethodResolver func(call Call) *FnLike

// methodContracts returns the proof-facing surface of one declared method: its
// parameter names and the union of the method's plain `requires` clauses over
// the authority closure. It returns nil when there is nothing to enforce, so a
// capability call with no precondition (Print, Random, ...) generates no
// obligation and cannot be over-rejected.
//
// M40: the obligation is the union of the interface's declared `requires` AND
// every explicit implementor's declared `requires`. A dotted call is resolved
// through the authority head, so the checker cannot know which implementor the
// receiver will be at runtime; omitting an implementor's stronger precondition
// would let a call site reach a body that dropped a runtime guard (S1). The
// union is INTENTIONALLY conservative: a call that only ever reaches a weaker
// implementor is still required to satisfy the strongest implementor's
// precondition. That over-rejection is the safe direction and is documented in
// the README/GRAMMAR.
func methodContracts(auth *AuthorityTable, call Call) *FnLike {
	if auth == nil || call.MethodHead == "" || call.Method == "" {
		return nil
	}
	m, ok := auth.Method(call.MethodHead, call.Method)
	if !ok {
		return nil
	}
	reqs := mergeContracts(
		requiresOnly(plainContracts(auth.MethodContracts(call.MethodHead, call.Method))),
		requiresOnly(plainContracts(auth.ImplMethodContracts(call.MethodHead, call.Method))))
	if len(reqs) == 0 {
		return nil
	}
	params := make([]syntax.Param, len(m.Params))
	for i, p := range m.Params {
		params[i] = syntax.Param{Name: p.Name}
	}
	return &FnLike{
		Name:      call.MethodHead + "." + call.Method,
		Kind:      "method",
		Params:    params,
		Contracts: reqs,
	}
}

// fnEnv is the proof environment of one function: its parameters, local
// bindings, return expression, and contract block. A fresh vcContext is built
// from it for every claim so declarations never leak between claims.
type fnEnv struct {
	name       string
	kind       string
	typeParams []syntax.TypeParam
	params     []syntax.Param
	locals     []syntax.Stmt
	hasResult  bool
	result     syntax.BodyExpr
	// callees holds the file's FULL fn declaration table, by name — every
	// same-file fn, declared before or after the caller. It is the
	// sort-recovery table for direct calls: a call result whose sort cannot
	// be read off the caller's fragment is recovered from the callee's
	// declared body instead of becoming an untyped U constant. Forward
	// references compose exactly like preceding declarations. Callees
	// outside the table (foreigns, cross-file names) stay opaque; a member
	// of a call cycle never gains a sort and stays honestly opaque too.
	callees map[string]*FnLike
	// provenEnsures holds the ensures claims already discharged PROVEN in
	// the proof pass's accumulated fixpoint table, keyed by the callee
	// declaration pointer with the claim texts ("ensures <canonical>") as
	// the set. runProofFixpoint re-evaluates in rounds, so a caller
	// converges onto the guarantees its same-file callees proved regardless
	// of source order; a callee with no entry (a cycle member, a not-yet-
	// discharged claim, or an unproven contract) contributes nothing and
	// its guarantee is never assumed. A guarantee is proven per site and
	// assumed where it is used.
	provenEnsures map[*FnLike]map[string]bool
	requires      []syntax.VerbInstance
	ensures       []syntax.VerbInstance
	// requiresClaims and ensuresClaims are the compound Boolean contract lines
	// (M20). They are translated through the claim grammar, with type
	// parameters as fresh constants and the bounds' laws as assumptions.
	requiresClaims []syntax.Expr
	ensuresClaims  []syntax.Expr
	line           int
	col            int
}

func newFnEnv(fn *FnLike) *fnEnv {
	env := &fnEnv{
		name:       fn.Name,
		kind:       fn.Kind,
		typeParams: fn.TypeParams,
		params:     fn.Params,
		line:       fn.Line,
		col:        fn.Col,
	}
	if fn.Body != nil {
		env.locals = fn.Body.Stmts
		env.hasResult = fn.Body.HasResult
		env.result = fn.Body.Result
	}
	for _, c := range fn.Contracts {
		if c.Kind == syntax.ContractDeprecated {
			// D-V2: the marking line is advisory, not a VC.
			continue
		}
		// A compound claim is not a single citation; route it to the claim
		// path so the assumption/goal keeps its Boolean structure.
		if c.Claim != nil {
			if c.Kind == syntax.ContractRequires {
				env.requiresClaims = append(env.requiresClaims, c.Claim)
			} else {
				env.ensuresClaims = append(env.ensuresClaims, c.Claim)
			}
			continue
		}
		if c.Kind == syntax.ContractRequires {
			env.requires = append(env.requires, c.Verb)
		} else {
			env.ensures = append(env.ensures, c.Verb)
		}
	}
	return env
}

// hasOrderedBound reports whether any type parameter is bounded by Ordered.
// Those functions receive the Ordered laws as SMT assumptions, which is what
// makes a claim about an abstract T provable.
func (e *fnEnv) hasOrderedBound() bool {
	for _, tp := range e.typeParams {
		for _, b := range tp.Bounds {
			if b == "Ordered" {
				return true
			}
		}
	}
	return false
}

// branchAssume is one when-condition fact in scope on a path. Negated records
// that the path took the else side (or fell through a when with no else).
type branchAssume struct {
	Cond    syntax.VerbInstance
	Negated bool
	Line    int
	Col     int
}

// fnPath is one control-flow path through a function body: the `let` bindings
// that dominate the path, the value the path returns, and the when conditions
// (or their negations) assumed along the way. A body without when/dispatch has
// exactly one path, so claim counts are unchanged from M8.
type fnPath struct {
	locals    []syntax.Stmt
	result    syntax.BodyExpr
	hasResult bool
	assumes   []branchAssume
}

// paths enumerates every branch path of the function body. Each path becomes
// one VC per ensures claim, with its condition assumptions added; branches only
// ADD assumptions, so provability is monotone.
func (e *fnEnv) paths() []fnPath {
	return e.expandStmts(e.locals, nil, nil, func(locals []syntax.Stmt, assumes []branchAssume) []fnPath {
		if e.hasResult {
			return e.expandResult(e.result, locals, assumes)
		}
		return []fnPath{{locals: locals, assumes: assumes}}
	})
}

type pathCont func(locals []syntax.Stmt, assumes []branchAssume) []fnPath

func (e *fnEnv) expandStmts(stmts []syntax.Stmt, locals []syntax.Stmt, assumes []branchAssume, k pathCont) []fnPath {
	if len(stmts) == 0 {
		return k(locals, assumes)
	}
	st := stmts[0]
	rest := stmts[1:]
	restK := func(l []syntax.Stmt, a []branchAssume) []fnPath {
		return e.expandStmts(rest, l, a, k)
	}
	switch st.Kind {
	case syntax.StmtLet:
		return e.expandStmts(rest, appendStmt(locals, st), assumes, k)
	case syntax.StmtWhen:
		w := st.When
		if w == nil {
			return restK(locals, assumes)
		}
		var out []fnPath
		out = append(out, e.expandBranch(w.Then, locals, addAssume(assumes, w.Cond, false), restK)...)
		if w.Else != nil {
			out = append(out, e.expandBranch(w.Else, locals, addAssume(assumes, w.Cond, true), restK)...)
		} else {
			// Falling through a when with no else is a runtime error; for
			// proof purposes the continuation is still reachable only under
			// the negated condition, which is the sound assumption.
			out = append(out, restK(locals, addAssume(assumes, w.Cond, true))...)
		}
		return out
	case syntax.StmtDispatch:
		d := st.Dispatch
		if d == nil {
			return restK(locals, assumes)
		}
		var out []fnPath
		for _, cs := range d.Cases {
			out = append(out, e.expandBranch(cs.Body, locals, addAssume(assumes, cs.Cond, false), restK)...)
		}
		// The partition is exhaustive, so there is no fallthrough proof path.
		return out
	default:
		// A discarded expression statement has no proof effect.
		return restK(locals, assumes)
	}
}

// expandBranch processes a branch body whose value is discarded, then continues
// with k. Nested whens in a discarded trailing expression still split paths, so
// an `else when` statement chain enumerates correctly.
func (e *fnEnv) expandBranch(b *syntax.Body, locals []syntax.Stmt, assumes []branchAssume, k pathCont) []fnPath {
	if b == nil {
		return k(locals, assumes)
	}
	next := func(l []syntax.Stmt, a []branchAssume) []fnPath {
		if b.HasResult {
			return e.expandDiscard(b.Result, l, a, k)
		}
		return k(l, a)
	}
	return e.expandStmts(b.Stmts, locals, assumes, next)
}

// expandDiscard walks a discarded trailing expression. Only a when splits
// paths; any other expression has no proof effect.
func (e *fnEnv) expandDiscard(expr syntax.BodyExpr, locals []syntax.Stmt, assumes []branchAssume, k pathCont) []fnPath {
	switch x := unparen(expr).(type) {
	case *syntax.WhenExpr:
		var out []fnPath
		out = append(out, e.expandBranch(x.Then, locals, addAssume(assumes, x.Cond, false), k)...)
		if x.Else != nil {
			out = append(out, e.expandBranch(x.Else, locals, addAssume(assumes, x.Cond, true), k)...)
		}
		return out
	}
	return k(locals, assumes)
}

// expandResult expands a when in value position. Each branch contributes its
// own result expression and condition assumption.
func (e *fnEnv) expandResult(expr syntax.BodyExpr, locals []syntax.Stmt, assumes []branchAssume) []fnPath {
	switch x := unparen(expr).(type) {
	case *syntax.WhenExpr:
		var out []fnPath
		out = append(out, e.expandResultBranch(x.Then, locals, addAssume(assumes, x.Cond, false))...)
		if x.Else != nil {
			out = append(out, e.expandResultBranch(x.Else, locals, addAssume(assumes, x.Cond, true))...)
		}
		return out
	}
	return []fnPath{{locals: locals, assumes: assumes, result: expr, hasResult: true}}
}

func (e *fnEnv) expandResultBranch(b *syntax.Body, locals []syntax.Stmt, assumes []branchAssume) []fnPath {
	if b == nil {
		return nil
	}
	return e.expandStmts(b.Stmts, locals, assumes, func(l []syntax.Stmt, a []branchAssume) []fnPath {
		if !b.HasResult {
			return []fnPath{{locals: l, assumes: a}}
		}
		return e.expandResult(b.Result, l, a)
	})
}

func appendStmt(locals []syntax.Stmt, st syntax.Stmt) []syntax.Stmt {
	out := make([]syntax.Stmt, len(locals), len(locals)+1)
	copy(out, locals)
	return append(out, st)
}

func addAssume(assumes []branchAssume, cond syntax.VerbInstance, negated bool) []branchAssume {
	out := make([]branchAssume, len(assumes), len(assumes)+1)
	copy(out, assumes)
	return append(out, branchAssume{Cond: cond, Negated: negated})
}

// newContext builds the single-path context used by call obligations and by
// bodies without when (the common case).
func (e *fnEnv) newContext() (*vcContext, []string) {
	return e.newContextMode(modeInt)
}

func (e *fnEnv) newContextMode(mode smtMode) (*vcContext, []string) {
	return e.newContextPathMode(fnPath{locals: e.locals, result: e.result, hasResult: e.hasResult}, mode)
}

// newContextPath builds a fresh translation context: parameters and locals
// become constants, integer-valued bindings get equality assumptions, requires
// become assumptions, and the path's when conditions (or their negations)
// become assumptions. The returned strings are the assumptions in canonical
// order: bindings first, then requires, then branch assumptions.
func (e *fnEnv) newContextPath(path fnPath) (*vcContext, []string) {
	return e.newContextPathMode(path, modeInt)
}

func (e *fnEnv) newContextPathMode(path fnPath, mode smtMode) (*vcContext, []string) {
	c := newVCContextMode(mode)
	sorts := make(map[string]sortKind)

	for _, p := range e.params {
		s := sortOfType(p.Type)
		c.declareConst(p.Name, p.Name, s)
		sorts[p.Name] = s
	}

	for _, st := range path.locals {
		s := sortOpaque
		if st.Ann != nil {
			s = sortOfType(st.Ann)
		} else {
			s = sortOfValue(st.Value, sorts)
		}
		if operatorRoot(st.Value) {
			// Let-inlining: an arithmetic or branch binding becomes a term
			// substituted at every claim use site, so a contract about a
			// computed value translates to SMT without changing the claims
			// language. A value outside the fragment (nonlinear `*`, a call,
			// a statement-bearing branch) stays an opaque constant and
			// records exactly why the dependent claims are UNKNOWN.
			t, ok, reason := c.bodyTerm(st.Value)
			switch {
			case ok && t.boolean:
				// A Boolean binding is useful only as a later `if`
				// condition. Claims keep seeing an opaque constant, so
				// citing one stays honest instead of sort-confused.
				c.inline[st.Name] = t
				sorts[st.Name] = sortOpaque
				ot := c.declareConst(st.Name, st.Name, sortOpaque)
				c.markOpaque(ot.smt)
				c.skip("let "+st.Name, "Boolean binding is inlined for `when` conditions only; a claim sees it as opaque")
			case ok && t.sort == sortInt && s == sortInt:
				c.inline[st.Name] = t
				c.symbols[st.Name] = t
				sorts[st.Name] = sortInt
			case ok && t.sort == sortString && s == sortString:
				// A concatenation (or any String-valued expression) has an
				// opaque VALUE but a provable byte length: the term carries
				// the len-concat sum, so length claims inline through it.
				c.inline[st.Name] = t
				c.symbols[st.Name] = t
				sorts[st.Name] = sortString
			case ok && t.sort == sortList && s == sortList:
				// A list literal or a push is opaque as a value, but carries a
				// provable length (literal count, or `len(xs) + 1`), so the
				// len-append rewrite inlines through the binding.
				c.inline[st.Name] = t
				c.symbols[st.Name] = t
				sorts[st.Name] = sortList
			case ok && t.sort == sortMap && s == sortMap:
				c.inline[st.Name] = t
				c.symbols[st.Name] = t
				sorts[st.Name] = sortMap
			default:
				ot := c.declareConst(st.Name, st.Name, s)
				sorts[st.Name] = s
				c.markOpaque(ot.smt)
				c.skip("let "+st.Name, firstReason(reason, "binding value is outside the integer fragment"))
			}
			continue
		}
		t := c.declareConst(st.Name, st.Name, s)
		sorts[st.Name] = s
		switch {
		case s == sortInt && literalInt(st.Value):
			if lit, ok := c.intLiteral(st.Value.(*syntax.LitBodyExpr).Text); ok {
				c.assumptions = append(c.assumptions, c.relSMT("=", t.smt, lit.smt))
			} else {
				c.markOpaque(t.smt)
				c.skip("let "+st.Name, "integer literal is outside the 64-bit bitvector range")
			}
		case s == sortInt:
			if sym, ok := unparen(st.Value).(*syntax.SymExpr); ok {
				if vt, ok := c.lookup(sym.Name); ok && vt.sort == sortInt {
					c.assumptions = append(c.assumptions, "(= "+t.smt+" "+vt.smt+")")
					continue
				}
			}
			c.markOpaque(t.smt)
			c.skip("let "+st.Name, "binding value is outside the integer fragment")
		case s == sortString:
			// A string binding is an opaque U constant, but a literal's
			// length is exact, so record it for the len-concat rewrite.
			if lit, ok := unparen(st.Value).(*syntax.LitBodyExpr); ok && lit.Kind == syntax.LitString {
				t.lenSmt = c.lengthLiteral(len(lit.Text))
				c.symbols[st.Name] = t
				continue
			}
			if sym, ok := unparen(st.Value).(*syntax.SymExpr); ok {
				if vt, ok := c.lookup(sym.Name); ok && vt.sort == sortString {
					c.assumptions = append(c.assumptions, "(= "+t.smt+" "+vt.smt+")")
					continue
				}
			}
			c.markOpaque(t.smt)
			c.skip("let "+st.Name, "binding string value is opaque; only its byte length is provable")
		default:
			if sym, ok := unparen(st.Value).(*syntax.SymExpr); ok {
				if vt, ok := c.lookup(sym.Name); ok && vt.sort == s {
					c.assumptions = append(c.assumptions, "(= "+t.smt+" "+vt.smt+")")
					continue
				}
			}
			c.markOpaque(t.smt)
			c.skip("let "+st.Name, "binding value is opaque")
		}
	}

	if path.hasResult {
		s := sortOfValue(path.result, sorts)
		// A direct call's result has no structural sort in the caller's
		// fragment, so sortOfValue reports opaque. When the callee is a
		// resolvable declaration in this program, recover the sort from the
		// callee's body result: the value stays opaque, but claims about the
		// result encode against the right sort instead of failing with a
		// sort-confusion diagnostic. An unresolvable callee stays opaque.
		recoveredCall := false
		if x, ok := unparen(path.result).(*syntax.CallBodyExpr); ok && s == sortOpaque {
			if rs := e.callResultSort(x, nil); rs != sortOpaque {
				s = rs
				recoveredCall = true
			}
		}
		if operatorRoot(path.result) {
			t, ok, reason := c.bodyTerm(path.result)
			if ok && t.sort == sortInt && s == sortInt {
				c.inline["result"] = t
				c.symbols["result"] = t
				sorts["result"] = sortInt
			} else if ok && t.sort == sortString && s == sortString {
				c.inline["result"] = t
				c.symbols["result"] = t
				sorts["result"] = sortString
			} else if ok && t.sort == sortList && s == sortList {
				c.inline["result"] = t
				c.symbols["result"] = t
				sorts["result"] = sortList
			} else if ok && t.sort == sortMap && s == sortMap {
				c.inline["result"] = t
				c.symbols["result"] = t
				sorts["result"] = sortMap
			} else {
				rt := c.declareConst("result", "result", s)
				sorts["result"] = s
				c.markOpaque(rt.smt)
				c.skip("result", firstReason(reason, "return expression is outside the integer fragment"))
			}
		} else {
			t := c.declareConst("result", "result", s)
			sorts["result"] = s
			switch {
			case recoveredCall:
				c.markOpaque(t.smt)
				// Stage A lane 2: a direct call to a preceding callee whose
				// ensures claims were already discharged PROVEN contributes
				// those claims — instantiated with the call's actual arguments
				// for the callee's parameters and this result constant for
				// `result` — as assumptions of the caller's VC. The callee's
				// requires stay the separate call-obligation pass's duty; the
				// guarantee itself is what composition may rely on. Without a
				// proven guarantee the value stays honestly opaque.
				if e.assumeCalleeEnsures(c, unparen(path.result).(*syntax.CallBodyExpr), t) {
					c.skip("result", "call result constrained by the callee's proven ensures (direct callee, stage 1)")
				} else {
					c.skip("result", "call result's value is opaque; its sort is recovered from the callee's declaration")
				}
			case s == sortInt && literalInt(path.result):
				if lit, ok := c.intLiteral(path.result.(*syntax.LitBodyExpr).Text); ok {
					c.assumptions = append(c.assumptions, c.relSMT("=", t.smt, lit.smt))
				} else {
					c.markOpaque(t.smt)
					c.skip("result", "integer literal is outside the 64-bit bitvector range")
				}
			case s == sortInt:
				if sym, ok := unparen(path.result).(*syntax.SymExpr); ok {
					if vt, ok := c.lookup(sym.Name); ok && vt.sort == sortInt {
						c.assumptions = append(c.assumptions, "(= "+t.smt+" "+vt.smt+")")
						break
					}
				}
				c.markOpaque(t.smt)
				c.skip("result", "return expression is outside the integer fragment")
			default:
				if sym, ok := unparen(path.result).(*syntax.SymExpr); ok {
					if vt, ok := c.lookup(sym.Name); ok && vt.sort == s {
						c.assumptions = append(c.assumptions, "(= "+t.smt+" "+vt.smt+")")
						break
					}
				}
				c.markOpaque(t.smt)
				c.skip("result", "return expression is opaque")
			}
		}
	}

	assumptions := append([]string(nil), c.assumptions...)
	for _, r := range e.requires {
		claim := "requires " + r.Canonical()
		t, ok, reason := c.translateVerb(r, c.lookup)
		if !ok {
			c.incomplete = true
			c.skip(claim, reason)
			continue
		}
		assumptions = append(assumptions, t.smt)
	}
	for _, rc := range e.requiresClaims {
		claim := "requires " + syntax.RenderClaim(rc)
		t, ok, reason := c.translateClaim(rc, c.lookup)
		if !ok {
			c.incomplete = true
			c.skip(claim, reason)
			continue
		}
		assumptions = append(assumptions, t.smt)
	}
	if e.hasOrderedBound() {
		assumptions = append(assumptions, c.orderedAxioms()...)
	}
	for _, a := range path.assumes {
		claim := "when " + a.Cond.Canonical()
		if a.Negated {
			claim = "else " + claim
		}
		t, ok, reason := c.conditionTerm(a.Cond, a.Negated)
		if !ok {
			c.incomplete = true
			c.skip(claim, reason)
			continue
		}
		assumptions = append(assumptions, t.smt)
	}
	return c, assumptions
}

func literalInt(e syntax.BodyExpr) bool {
	x, ok := unparen(e).(*syntax.LitBodyExpr)
	return ok && x.Kind == syntax.LitInt
}

func unparen(e syntax.BodyExpr) syntax.BodyExpr {
	for {
		p, ok := e.(*syntax.ParenBodyExpr)
		if !ok {
			return e
		}
		e = p.Inner
	}
}

// sortOfValue infers the translator sort of a body expression. Operators are
// classified structurally so an arithmetic or Int-branch binding is known to be
// integer-valued before it is inlined.
func sortOfValue(e syntax.BodyExpr, sorts map[string]sortKind) sortKind {
	switch x := unparen(e).(type) {
	case *syntax.LitBodyExpr:
		if x.Kind == syntax.LitInt {
			return sortInt
		}
		return sortString
	case *syntax.InterpStringExpr:
		// An interpolated literal is a String by construction (M17b).
		return sortString
	case *syntax.SymExpr:
		if s, ok := sorts[x.Name]; ok {
			return s
		}
		return sortOpaque
	case *syntax.UnaryExpr:
		return sortInt
	case *syntax.BinExpr:
		switch x.Op {
		case "+", "-", "*", "/", "%":
			return sortInt
		case "++":
			return sortString
		}
		return sortOpaque
	case *syntax.CallBodyExpr:
		// `len()` is the one built-in method with an SMT Int result;
		// `push` returns a list whose length is `len + 1`. Other methods stay
		// opaque.
		if m, recv, ok := methodReceiver(x.Callee); ok {
			rs := sortOfValue(recv, sorts)
			switch {
			case m == "len" && (rs == sortString || rs == sortList || rs == sortMap):
				return sortInt
			case m == "push" && rs == sortList:
				return sortList
			}
		}
		return sortOpaque
	case *syntax.ListExpr:
		return sortList
	case *syntax.MapExpr:
		return sortMap
	case *syntax.ComprehensionExpr:
		return sortList
	case *syntax.IfExpr:
		ts := branchSort(x.Then, sorts)
		es := branchSort(x.Else, sorts)
		if ts == es {
			return ts
		}
		return sortOpaque
	case *syntax.WhenExpr:
		ts := branchSort(x.Then, sorts)
		es := branchSort(x.Else, sorts)
		if ts == es {
			return ts
		}
		return sortOpaque
	}
	return sortOpaque
}

// branchSort infers the sort of a branch body's value.
func branchSort(b *syntax.Body, sorts map[string]sortKind) sortKind {
	if b == nil || !b.HasResult {
		return sortOpaque
	}
	return sortOfValue(b.Result, sorts)
}

// plainCalleeName reports the callee name when e is a plain named call
// `callee(args)` — a resolvable same-program declaration, not a built-in
// method on a receiver and not a capability call. Only such calls can have
// their result sort recovered; everything else stays opaque.
func plainCalleeName(e syntax.BodyExpr) (string, bool) {
	x, ok := unparen(e).(*syntax.CallBodyExpr)
	if !ok {
		return "", false
	}
	if _, _, isMethod := methodReceiver(x.Callee); isMethod {
		return "", false
	}
	sym, ok := unparen(x.Callee).(*syntax.SymExpr)
	if !ok {
		return "", false
	}
	return sym.Name, true
}

// callResultSort recovers the result sort of one direct call from the callee's
// declaration. The callee must be in the environment's same-file table (a
// declaration that precedes the caller), have a parsed body with a result, and
// not sit on a call cycle; otherwise the sort stays opaque. A sort is never
// guessed.
func (e *fnEnv) callResultSort(call *syntax.CallBodyExpr, seen map[string]bool) sortKind {
	name, ok := plainCalleeName(call)
	if !ok || seen[name] {
		return sortOpaque
	}
	fn, ok := e.callees[name]
	if !ok || fn == nil {
		return sortOpaque
	}
	next := make(map[string]bool, len(seen)+1)
	for k := range seen {
		next[k] = true
	}
	next[name] = true
	return e.declResultSort(fn, next)
}

// declResultSort derives the result sort of one fn-like declaration from its
// body: the declared parameter sorts seed the scope, `let` bindings contribute
// their inferred sorts, and the body result's sort is read off structurally.
// Nested direct calls resolve through the same callee table with a seen-set
// guarding cycles; anything outside the fragment stays opaque.
func (e *fnEnv) declResultSort(fn *FnLike, seen map[string]bool) sortKind {
	if fn.Body == nil || !fn.Body.HasResult {
		return sortOpaque
	}
	sorts := make(map[string]sortKind, len(fn.Params))
	for _, p := range fn.Params {
		sorts[p.Name] = sortOfType(p.Type)
	}
	for _, st := range fn.Body.Stmts {
		if st.Kind != syntax.StmtLet || st.Value == nil || st.Name == "" {
			continue
		}
		sorts[st.Name] = e.resultSortValue(st.Value, sorts, seen)
	}
	return e.resultSortValue(fn.Body.Result, sorts, seen)
}

// resultSortValue is sortOfValue extended with direct-call resolution: a call
// to a resolvable callee recovers its sort from the callee's body result, and
// a branchy body agrees only when every branch result has the same sort. All
// other cases are decided by sortOfValue, unchanged.
func (e *fnEnv) resultSortValue(ev syntax.BodyExpr, sorts map[string]sortKind, seen map[string]bool) sortKind {
	switch x := unparen(ev).(type) {
	case *syntax.CallBodyExpr:
		if s := e.callResultSort(x, seen); s != sortOpaque {
			return s
		}
	case *syntax.IfExpr:
		ts := e.branchSortValue(x.Then, sorts, seen)
		es := e.branchSortValue(x.Else, sorts, seen)
		if ts == es {
			return ts
		}
		return sortOpaque
	case *syntax.WhenExpr:
		ts := e.branchSortValue(x.Then, sorts, seen)
		es := e.branchSortValue(x.Else, sorts, seen)
		if ts == es {
			return ts
		}
		return sortOpaque
	}
	return sortOfValue(ev, sorts)
}

// branchSortValue is branchSort with the same direct-call resolution.
func (e *fnEnv) branchSortValue(b *syntax.Body, sorts map[string]sortKind, seen map[string]bool) sortKind {
	if b == nil || !b.HasResult {
		return sortOpaque
	}
	return e.resultSortValue(b.Result, sorts, seen)
}

// assumeCalleeEnsures instantiates the callee's PROVEN ensures claims at this
// call and adds them as assumptions of the caller's context. The callee's
// parameters bind from the call's actual arguments and `result` binds to the
// recovered-sort result constant, so the guarantee the callee proved constrains
// exactly this call's result. It reports whether at least one proven guarantee
// was assumed. A callee with no proven ensures, an arity mismatch, an argument
// outside the M3 fragment, or a guarantee that fails to translate contributes
// nothing (each recorded with an honest skip): a guarantee is never guessed.
func (e *fnEnv) assumeCalleeEnsures(c *vcContext, call *syntax.CallBodyExpr, result term) bool {
	name, ok := plainCalleeName(call)
	if !ok {
		return false
	}
	fn, ok := e.callees[name]
	if !ok || fn == nil {
		return false
	}
	proven := e.provenEnsures[fn]
	if len(proven) == 0 {
		// The callee precedes the caller but its ensures claims were not all
		// discharged PROVEN (or have not been decided yet); nothing is assumed.
		return false
	}
	if len(call.Args) != len(fn.Params) {
		c.skip("result", "call arity does not match `"+name+"`; its proven ensures are not assumed")
		return false
	}
	sub := make(map[string]term, len(fn.Params))
	for i, p := range fn.Params {
		t, ok := c.argTerm(call.Args[i])
		if !ok {
			c.skip("result", "call argument `"+syntax.RenderBodyExpr(call.Args[i])+
				"` is outside the M3 fragment; the callee's proven ensures are not assumed")
			return false
		}
		sub[p.Name] = t
	}
	lookup := func(name string) (term, bool) {
		if name == "result" {
			return result, true
		}
		if t, ok := sub[name]; ok {
			return t, true
		}
		return c.lookup(name)
	}
	assumed := false
	for _, ct := range fn.Contracts {
		if ct.Kind != syntax.ContractEnsures {
			continue
		}
		claim := "ensures " + ct.Canonical()
		if !proven[claim] {
			continue
		}
		if bad, ok := guaranteeInstantiable(ct, fn.Params); !ok {
			c.skip("assumed "+claim, "guarantee cites `"+bad+
				"`, which is neither a callee parameter nor `result`; it is not instantiated at the call")
			continue
		}
		var t term
		var ok bool
		var reason string
		if ct.Claim != nil {
			t, ok, reason = c.translateClaim(ct.Claim, lookup)
		} else {
			t, ok, reason = c.translateVerb(ct.Verb, lookup)
		}
		if !ok {
			c.skip("assumed "+claim, "callee guarantee is outside the M3 decidable fragment: "+reason)
			continue
		}
		c.assumptions = append(c.assumptions, t.smt)
		assumed = true
	}
	return assumed
}

// guaranteeInstantiable reports whether a callee contract line cites only the
// callee's parameters and `result` — the names an instantiation can bind. A
// guarantee citing any other name (a callee local, a dotted field path, a type
// parameter) would translate against the caller's scope and could bind a
// callee-local name to a caller variable, which would be a false assumption.
// The returned string names the first offending citation.
func guaranteeInstantiable(ct syntax.Contract, params []syntax.Param) (string, bool) {
	bound := make(map[string]bool, len(params)+1)
	for _, p := range params {
		bound[p.Name] = true
	}
	bound["result"] = true
	if ct.Claim != nil {
		for _, n := range claimFreeNames(ct.Claim) {
			if !bound[n] {
				return n, false
			}
		}
		return "", true
	}
	if !ct.Verb.HasArgs {
		return "", true
	}
	for _, a := range ct.Verb.Args {
		if a.Kind != syntax.ArgSym || bound[a.Value] {
			continue
		}
		return a.Value, false
	}
	return "", true
}

// claimFreeNames collects every symbol a claim cites, in source order. The
// claim grammar's value tier is NameExpr symbols, literals, verb calls, the
// comparison/logic operators, and unary negation — nothing else appears.
func claimFreeNames(e syntax.Expr) []string {
	switch x := e.(type) {
	case *syntax.NameExpr:
		return []string{x.Name}
	case *syntax.CallExpr:
		var out []string
		for _, a := range x.Args {
			out = append(out, claimFreeNames(a)...)
		}
		return out
	case *syntax.BinaryExpr:
		return append(claimFreeNames(x.Left), claimFreeNames(x.Right)...)
	case *syntax.NegExpr:
		return claimFreeNames(x.Operand)
	case *syntax.NotExpr:
		return claimFreeNames(x.Operand)
	}
	return nil
}

// contractVCs builds one VC per ensures claim. Requires are assumptions, so
// each goal is checked under all of them. Each claim also carries a bitblasted
// twin in vc.bv for the retry tier; the Int variants are what callers see.
func (e *fnEnv) contractVCs() []*VC {
	ints := e.contractVCsMode(modeInt)
	bvs := e.contractVCsMode(modeBV)
	for i := range ints {
		if i < len(bvs) {
			ints[i].bv = bvs[i]
		}
	}
	return ints
}

func (e *fnEnv) contractVCsMode(mode smtMode) []*VC {
	paths := e.paths()
	out := make([]*VC, 0, len(e.ensures)*len(paths))
	for _, ensures := range e.ensures {
		claim := "ensures " + ensures.Canonical()
		for _, path := range paths {
			c, assumptions := e.newContextPathMode(path, mode)
			vc := &VC{
				Function: e.name,
				Kind:     "ensures",
				Claim:    claim,
				Line:     e.line,
				Col:      e.col,
				Bitblast: mode == modeBV,
			}
			goal, ok, reason := c.translateVerb(ensures, c.lookup)
			if !ok {
				vc.Unencodable = "ensures is outside the M3 decidable fragment: " + reason
				c.skip(claim, reason)
				vc.Skips = c.skips
				out = append(out, vc)
				continue
			}
			assumptions = append(assumptions, c.lenAxioms...)
			c.assumptions = nil // assumptions are rendered separately
			vc.Decls = c.decls
			vc.Assumptions = assumptions
			vc.Goal, vc.Guards = c.guardedGoal(goal.smt, assumptions)
			vc.Opaque = c.usesOpaque(assumptions, vc.Goal)
			vc.OpaqueCitation = c.opaqueCitation
			vc.uSort = c.uSort
			vc.Display = c.display
			vc.Skips = c.skips
			out = append(out, vc)
		}
	}
	// M20: compound ensures claims (e.g. `ensures !less(b, a)`) go through the
	// claim grammar. For a generic fn, T is a fresh constant and the bound's
	// laws are assumptions, so the claim is proven once for all T.
	for _, claimExpr := range e.ensuresClaims {
		claim := "ensures " + syntax.RenderClaim(claimExpr)
		for _, path := range paths {
			c, assumptions := e.newContextPathMode(path, mode)
			vc := &VC{
				Function: e.name,
				Kind:     "ensures",
				Claim:    claim,
				Line:     e.line,
				Col:      e.col,
				Bitblast: mode == modeBV,
			}
			goal, ok, reason := c.translateClaim(claimExpr, c.lookup)
			if !ok {
				vc.Unencodable = "ensures is outside the M3 decidable fragment: " + reason
				c.skip(claim, reason)
				vc.Skips = c.skips
				out = append(out, vc)
				continue
			}
			assumptions = append(assumptions, c.lenAxioms...)
			c.assumptions = nil
			vc.Decls = c.decls
			vc.Assumptions = assumptions
			vc.Goal, vc.Guards = c.guardedGoal(goal.smt, assumptions)
			vc.Opaque = c.usesOpaque(assumptions, vc.Goal)
			vc.OpaqueCitation = c.opaqueCitation
			vc.uSort = c.uSort
			vc.Display = c.display
			vc.Skips = c.skips
			out = append(out, vc)
		}
	}
	return out
}

// callVCs builds one requirement obligation per call to a same-file function
// that has a requires block. The caller's own requires and bindings are the
// assumptions; the callee's requirement, with actual arguments substituted, is
// the goal. This is the single-file composition of the M2 Summary seam.
func (e *fnEnv) callVCs(body *syntax.Body, calls []Call, callees map[string]*FnLike, methods MethodResolver) []*VC {
	ints := e.callVCsMode(body, calls, callees, methods, modeInt)
	bvs := e.callVCsMode(body, calls, callees, methods, modeBV)
	if len(ints) == len(bvs) {
		for i := range ints {
			ints[i].bv = bvs[i]
		}
	}
	return ints
}

func (e *fnEnv) callVCsMode(body *syntax.Body, calls []Call, callees map[string]*FnLike, methods MethodResolver, mode smtMode) []*VC {
	if body == nil {
		return nil
	}
	var out []*VC
	for _, call := range calls {
		// M19: a qualified cross-module callee records its bare target; use
		// it so the callee's contracts become obligations exactly as for an
		// unqualified same-file call. An unqualified call has no Target.
		name := call.Callee
		if call.Target != "" {
			name = call.Target
		}
		callee, ok := callees[name]
		if !ok || callee.Name == "" {
			// M34: a dotted capability/interface call resolves through the
			// authority table's declared method. Before M34 these calls were
			// skipped entirely, so a callee could assume a `requires` that no
			// caller was ever asked to establish. A method with no declared
			// precondition returns nil here and still generates nothing.
			if methods != nil && call.MethodHead != "" {
				callee = methods(call)
				ok = callee != nil
			}
		}
		if !ok || callee.Name == "" {
			continue
		}
		ce := findCall(body, call.Line, call.Col)
		if ce == nil {
			continue
		}
		// M30: a structural spawn records the call edge with the task-name
		// literal as argument 0; the callee's parameters bind from there.
		args := ce.Args
		if call.ArgOffset > 0 && call.ArgOffset <= len(args) {
			args = args[call.ArgOffset:]
		}
		if len(args) != len(callee.Params) {
			claim := "call " + callee.Name
			out = append(out, &VC{
				Function:    e.name,
				Kind:        "call",
				Callee:      callee.Name,
				Claim:       claim,
				Line:        call.Line,
				Col:         call.Col,
				Unencodable: "call arity does not match `" + callee.Name + "`",
				Opaque:      true,
				Bitblast:    mode == modeBV,
			})
			continue
		}
		for _, req := range callee.Contracts {
			if req.Kind != syntax.ContractRequires {
				continue
			}
			c, assumptions := e.newContextMode(mode)
			sub := make(map[string]term, len(callee.Params))
			argNames := make(map[string]string, len(callee.Params))
			bad := ""
			for i, p := range callee.Params {
				argNames[p.Name] = syntax.RenderBodyExpr(args[i])
				t, ok := c.argTerm(args[i])
				if !ok {
					bad = "argument `" + syntax.RenderBodyExpr(args[i]) + "` is outside the M3 fragment"
					break
				}
				sub[p.Name] = t
			}
			claim := "call " + callee.Name + " requires " + renderVerbWithSub(req.Verb, argNames)
			vc := &VC{
				Function: e.name,
				Kind:     "call",
				Callee:   callee.Name,
				Claim:    claim,
				Line:     call.Line,
				Col:      call.Col,
				Bitblast: mode == modeBV,
			}
			if bad != "" {
				vc.Unencodable = bad
				c.skip(claim, bad)
				vc.Skips = c.skips
				out = append(out, vc)
				continue
			}
			lookup := func(name string) (term, bool) {
				if t, ok := sub[name]; ok {
					return t, true
				}
				return c.lookup(name)
			}
			goal, ok, reason := c.translateVerb(req.Verb, lookup)
			if !ok {
				vc.Unencodable = "callee requirement is outside the M3 decidable fragment: " + reason
				c.skip(claim, reason)
				vc.Skips = c.skips
				out = append(out, vc)
				continue
			}
			assumptions = append(assumptions, c.lenAxioms...)
			c.assumptions = nil
			vc.Decls = c.decls
			vc.Assumptions = assumptions
			vc.Goal, vc.Guards = c.guardedGoal(goal.smt, assumptions)
			vc.Opaque = c.usesOpaque(assumptions, vc.Goal)
			vc.OpaqueCitation = c.opaqueCitation
			vc.uSort = c.uSort
			vc.Display = c.display
			vc.Skips = c.skips
			out = append(out, vc)
		}
	}
	return out
}

// renderVerbWithSub renders a contract verb with call-site argument names
// substituted for the callee's parameters, so a violated call obligation
// points at the actual values used at the call.
func renderVerbWithSub(v syntax.VerbInstance, sub map[string]string) string {
	var b strings.Builder
	b.WriteString(v.Name)
	if !v.HasArgs {
		return b.String()
	}
	b.WriteByte('(')
	for i, a := range v.Args {
		if i > 0 {
			b.WriteString(", ")
		}
		if a.Kind == syntax.ArgSym {
			if repl, ok := sub[a.Value]; ok {
				if a.Name != "" {
					b.WriteString(a.Name)
					b.WriteString(": ")
				}
				b.WriteString(repl)
				continue
			}
		}
		b.WriteString(a.Canonical())
	}
	b.WriteByte(')')
	return b.String()
}

// argTerm translates a caller-side call argument. Symbols, literals, and
// inlinable arithmetic are simple enough to substitute; anything else makes the
// obligation unknown rather than guessed.
func (c *vcContext) argTerm(e syntax.BodyExpr) (term, bool) {
	switch x := unparen(e).(type) {
	case *syntax.SymExpr:
		if t, ok := c.inline[x.Name]; ok {
			return t, true
		}
		if t, ok := c.lookup(x.Name); ok {
			return t, true
		}
		return c.literalConst("sym", x.Name), true
	case *syntax.LitBodyExpr:
		if x.Kind == syntax.LitInt {
			return intTerm(x.Text), true
		}
		return c.literalConst("str", strconv.Quote(x.Text)), true
	case *syntax.AtomExpr:
		return c.literalConst("atom", x.Name), true
	default:
		if t, ok, _ := c.bodyTerm(e); ok {
			return t, true
		}
		return term{}, false
	}
}

// findCall returns the call expression at the given absolute position.
func findCall(body *syntax.Body, line, col int) *syntax.CallBodyExpr {
	if body == nil {
		return nil
	}
	for _, st := range body.Stmts {
		switch st.Kind {
		case syntax.StmtIf:
			if found := findCallIf(st.If, line, col); found != nil {
				return found
			}
			continue
		case syntax.StmtWhen:
			if found := findCallWhen(st.When, line, col); found != nil {
				return found
			}
			continue
		case syntax.StmtDispatch:
			if found := findCallDispatch(st.Dispatch, line, col); found != nil {
				return found
			}
			continue
		}
		if found := findCallExpr(st.Value, line, col); found != nil {
			return found
		}
	}
	if body.HasResult {
		return findCallExpr(body.Result, line, col)
	}
	return nil
}

// findCallIf searches an if condition and both branch bodies for a call.
func findCallIf(x *syntax.IfExpr, line, col int) *syntax.CallBodyExpr {
	if x == nil {
		return nil
	}
	if found := findCallExpr(x.Cond, line, col); found != nil {
		return found
	}
	if found := findCall(x.Then, line, col); found != nil {
		return found
	}
	return findCall(x.Else, line, col)
}

// findCallWhen searches a when's branch bodies for a call. Condition citations
// contain no calls (their arguments are symbols, atoms, and literals).
func findCallWhen(x *syntax.WhenExpr, line, col int) *syntax.CallBodyExpr {
	if x == nil {
		return nil
	}
	if found := findCall(x.Then, line, col); found != nil {
		return found
	}
	return findCall(x.Else, line, col)
}

// findCallDispatch searches every dispatch case body for a call.
func findCallDispatch(d *syntax.DispatchStmt, line, col int) *syntax.CallBodyExpr {
	if d == nil {
		return nil
	}
	for _, cs := range d.Cases {
		if found := findCall(cs.Body, line, col); found != nil {
			return found
		}
	}
	return nil
}

func findCallExpr(e syntax.BodyExpr, line, col int) *syntax.CallBodyExpr {
	switch x := e.(type) {
	case *syntax.CallBodyExpr:
		if x.Line == line && x.Col == col {
			return x
		}
		if found := findCallExpr(x.Callee, line, col); found != nil {
			return found
		}
		for _, a := range x.Args {
			if found := findCallExpr(a, line, col); found != nil {
				return found
			}
		}
	case *syntax.FieldBodyExpr:
		return findCallExpr(x.Recv, line, col)
	case *syntax.ParenBodyExpr:
		return findCallExpr(x.Inner, line, col)
	case *syntax.BinExpr:
		if found := findCallExpr(x.Left, line, col); found != nil {
			return found
		}
		return findCallExpr(x.Right, line, col)
	case *syntax.UnaryExpr:
		return findCallExpr(x.Operand, line, col)
	case *syntax.IfExpr:
		return findCallIf(x, line, col)
	case *syntax.WhenExpr:
		return findCallWhen(x, line, col)
	}
	return nil
}

// typeMatches reports whether a parameter type satisfies a law's quantified
// type. Exact canonical equality wins; a bare type name matches an applied type
// with the same head (`Principal` matches `Principal<Student>`), and unions
// match when any alternative does.
func typeMatches(q, p *syntax.Type) bool {
	if q == nil || p == nil {
		return false
	}
	if q.String() == p.String() {
		return true
	}
	if q.Kind == syntax.TypeUnion {
		for _, alt := range q.Union {
			if typeMatches(alt, p) {
				return true
			}
		}
	}
	if p.Kind == syntax.TypeUnion {
		for _, alt := range p.Union {
			if typeMatches(q, alt) {
				return true
			}
		}
	}
	if q.Kind == syntax.TypeName && p.Kind == syntax.TypeName && len(q.Args) == 0 && q.Name == p.Name {
		return true
	}
	return false
}

// renderExpr renders a law claim back to canonical-ish text for diagnostics.
// Parentheses follow the same pinned precedence table as the parser and body
// renderer, so a diagnostic never prints a claim that means something else.
func renderExpr(e syntax.Expr) string { return renderExprPrec(e, syntax.PrecIfExpr) }

func renderExprPrec(e syntax.Expr, minPrec int) string {
	switch x := e.(type) {
	case *syntax.NameExpr:
		return x.Name
	case *syntax.LitExpr:
		if x.Kind == syntax.LitString {
			return strconv.Quote(x.Text)
		}
		return x.Text
	case *syntax.CallExpr:
		args := make([]string, len(x.Args))
		for i, a := range x.Args {
			args[i] = renderExprPrec(a, syntax.PrecIfExpr)
		}
		return x.Callee + "(" + strings.Join(args, ", ") + ")"
	case *syntax.BinaryExpr:
		prec := syntax.PrecCompare
		rightAssoc := false
		if spec, ok := syntax.LookupBinaryOp(x.Op); ok {
			prec = spec.Prec
			rightAssoc = spec.RightAssoc
		}
		leftMin, rightMin := prec, prec+1
		if rightAssoc {
			leftMin, rightMin = prec+1, prec
		}
		s := renderExprPrec(x.Left, leftMin) + " " + x.Op + " " + renderExprPrec(x.Right, rightMin)
		if prec < minPrec {
			return "(" + s + ")"
		}
		return s
	case *syntax.NegExpr:
		s := "-" + renderExprPrec(x.Operand, syntax.PrecUnary)
		if syntax.PrecUnary < minPrec {
			return "(" + s + ")"
		}
		return s
	}
	return ""
}
