package check

import (
	"math"
	"strconv"
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// This file is M14a's field-claim prover: a deliberately small, fast, and
// deterministic decision procedure over the claim fragment that runs inside
// the checker (no z3, no subprocess). It answers three ways — true, false, or
// unknown — and every "unknown" answer is sound: dropping a fact can only make
// a claim less provable, never wrongly proven or wrongly refuted.
//
// The fragment is linear integer arithmetic over variables and a single
// interval per variable. Branch assumptions from `when`/`dispatch` supply
// bounds (is_positive(x) is x >= 1, is_negative(x) is x <= -1, and so on),
// `let` bindings are inlined, and a declared struct's field invariants are
// attached whenever a field access is seen. Interval arithmetic over linear
// forms then decides comparisons; Boolean connectives use three-valued logic.
//
// The stated limits, all conservative:
//   - one interval per variable: relation correlation across variables is not
//     tracked (`x - y >= 0` cannot be combined with `x + y >= 0`);
//   - assumptions with more than one variable are ignored, not approximated;
//   - `*` is linear only when one operand is constant; `/` and `%` are
//     unsupported;
//   - `!=` assumptions are ignored (they do not bound intervals);
//   - only self-referential field claims (`balance >= 0`) propagate through a
//     field access; a claim mentioning a sibling field needs both fields bound
//     at a construction site.

// claimTri is a three-valued claim result. Unknown is never a proof.
type claimTri int

const (
	claimUnknown claimTri = iota
	claimTrue
	claimFalse
)

func triNot(t claimTri) claimTri {
	switch t {
	case claimTrue:
		return claimFalse
	case claimFalse:
		return claimTrue
	}
	return claimUnknown
}

func triAnd(a, b claimTri) claimTri {
	if a == claimFalse || b == claimFalse {
		return claimFalse
	}
	if a == claimTrue && b == claimTrue {
		return claimTrue
	}
	return claimUnknown
}

func triOr(a, b claimTri) claimTri {
	if a == claimTrue || b == claimTrue {
		return claimTrue
	}
	if a == claimFalse && b == claimFalse {
		return claimFalse
	}
	return claimUnknown
}

// inf sentinels keep interval arithmetic away from the int64 edges. They are
// larger in magnitude than any value a source program can produce, so a bound
// beyond them is still correctly treated as unbounded.
const (
	negInf = math.MinInt64 / 4
	posInf = math.MaxInt64 / 4
)

func satAdd(a, b int64) int64 {
	if b > 0 && a > posInf-b {
		return posInf
	}
	if b < 0 && a < negInf-b {
		return negInf
	}
	return a + b
}

func satSub(a, b int64) int64 {
	if b == math.MinInt64 {
		return satAdd(a, posInf)
	}
	return satAdd(a, -b)
}

func satMul(a, b int64) int64 {
	if a == 0 || b == 0 {
		return 0
	}
	x := a * b
	if x/b != a {
		if (a > 0) == (b > 0) {
			return posInf
		}
		return negInf
	}
	return x
}

// floorDiv divides a by a positive b, rounding toward negative infinity.
func floorDiv(a, b int64) int64 {
	q := a / b
	r := a % b
	if r != 0 && r < 0 {
		q--
	}
	return q
}

// ceilDiv divides a by a positive b, rounding toward positive infinity.
func ceilDiv(a, b int64) int64 { return -floorDiv(-a, b) }

// linTerm is a linear integer form: sum(coeff[v] * v) + c. ok=false means the
// expression is outside the fragment. arith marks a term built from runtime
// `+ - *` (which wrap at int64); ovf marks a term whose construction saturated,
// i.e. a coefficient or constant that does not fit int64. Either makes a proof
// about the term unsafe unless the interval bounds keep it in range, which
// boundEnv.mayOverflow decides (M22 overflow refusal).
type linTerm struct {
	coeff map[string]int64
	c     int64
	ok    bool
	arith bool
	ovf   bool
}

func constTerm(c int64) linTerm { return linTerm{coeff: map[string]int64{}, c: c, ok: true} }

func varTerm(name string) linTerm { return linTerm{coeff: map[string]int64{name: 1}, ok: true} }

// saturated reports whether v is one of the saturation sentinels used by the
// prover's arithmetic. Reaching a sentinel from a finite input means the exact
// value did not fit and the term may overflow int64 at run time.
func saturated(v int64) bool { return v == posInf || v == negInf }

func (t linTerm) isConst() bool { return t.ok && len(t.coeff) == 0 }

// sameAs reports whether two linear terms denote the same computation: the
// same coefficients, the same constant, and the same arithmetic/overflow
// markers. Reflexive comparisons over such a term are decidable under wrapping
// (M31); anything less is left to the interval prover.
func (t linTerm) sameAs(o linTerm) bool {
	if !t.ok || !o.ok || t.c != o.c || t.ovf != o.ovf || t.arith != o.arith || len(t.coeff) != len(o.coeff) {
		return false
	}
	for v, k := range t.coeff {
		if o.coeff[v] != k {
			return false
		}
	}
	return true
}

func (t linTerm) neg() linTerm {
	if !t.ok {
		return t
	}
	out := linTerm{coeff: make(map[string]int64, len(t.coeff)), c: satSub(0, t.c), ok: true, arith: t.arith}
	out.ovf = t.ovf || (saturated(out.c) && !saturated(t.c))
	for v, k := range t.coeff {
		out.coeff[v] = -k
	}
	return out
}

func (t linTerm) add(o linTerm) linTerm {
	if !t.ok || !o.ok {
		return linTerm{}
	}
	out := linTerm{
		coeff: make(map[string]int64, len(t.coeff)+len(o.coeff)),
		c:     satAdd(t.c, o.c),
		ok:    true,
		arith: t.arith || o.arith,
		ovf:   t.ovf || o.ovf,
	}
	if saturated(out.c) && !saturated(t.c) && !saturated(o.c) {
		out.ovf = true
	}
	for v, k := range t.coeff {
		out.coeff[v] = k
	}
	for v, k := range o.coeff {
		sum := satAdd(out.coeff[v], k)
		if saturated(sum) && !saturated(out.coeff[v]) && !saturated(k) {
			out.ovf = true
		}
		out.coeff[v] = sum
	}
	for v, k := range out.coeff {
		if k == 0 {
			delete(out.coeff, v)
		}
	}
	return out
}

func (t linTerm) sub(o linTerm) linTerm { return t.add(o.neg()) }

func (t linTerm) mulConst(k int64) linTerm {
	if !t.ok {
		return t
	}
	out := linTerm{coeff: make(map[string]int64, len(t.coeff)), c: satMul(t.c, k), ok: true, arith: t.arith, ovf: t.ovf}
	if saturated(out.c) && !saturated(t.c) {
		out.ovf = true
	}
	for v, c := range t.coeff {
		nv := satMul(c, k)
		if saturated(nv) && !saturated(c) {
			out.ovf = true
		}
		out.coeff[v] = nv
	}
	return out
}

// varBound is one variable's inclusive integer interval. A missing side is
// unbounded.
type varBound struct {
	lo, hi int64
	hasLo  bool
	hasHi  bool
}

// boundEnv collects one interval per variable. bad records a contradictory
// path (an assumption set with no integer solution), on which every claim is
// vacuously true.
type boundEnv struct {
	m   map[string]varBound
	bad bool
}

func newBoundEnv() *boundEnv { return &boundEnv{m: make(map[string]varBound)} }

func (b *boundEnv) bound(v string) varBound { return b.m[v] }

func (b *boundEnv) setLo(v string, lo int64) {
	x := b.m[v]
	if !x.hasLo || lo > x.lo {
		x.lo = lo
		x.hasLo = true
	}
	b.m[v] = x
	b.check(v, x)
}

func (b *boundEnv) setHi(v string, hi int64) {
	x := b.m[v]
	if !x.hasHi || hi < x.hi {
		x.hi = hi
		x.hasHi = true
	}
	b.m[v] = x
	b.check(v, x)
}

func (b *boundEnv) check(v string, x varBound) {
	if x.hasLo && x.hasHi && x.lo > x.hi {
		b.bad = true
	}
}

// addLE records d <= 0. A form with more than one variable is ignored
// (conservative); a constant form is checked for consistency.
func (b *boundEnv) addLE(d linTerm) {
	if !d.ok {
		return
	}
	if len(d.coeff) == 0 {
		if d.c > 0 {
			b.bad = true
		}
		return
	}
	if len(d.coeff) > 1 {
		return
	}
	var v string
	var k int64
	for name, coeff := range d.coeff {
		v, k = name, coeff
	}
	if k == 0 {
		return
	}
	rem := -d.c
	if k > 0 {
		b.setHi(v, floorDiv(rem, k))
		return
	}
	// k < 0: k*x <= rem  <=>  (-k)*x >= -rem  <=>  x >= ceil(-rem / -k).
	b.setLo(v, ceilDiv(-rem, -k))
}

func (b *boundEnv) addEQ(d linTerm) {
	b.addLE(d)
	b.addLE(d.neg())
}

// addCompare records a comparison. Both sides must be in the fragment;
// `!=` is recorded as nothing (it does not bound an interval).
func (b *boundEnv) addCompare(op string, l, r linTerm) {
	d := l.sub(r)
	switch op {
	case "<=":
		b.addLE(d)
	case "<":
		b.addLE(d.add(constTerm(1))) // integers: d < 0 <=> d + 1 <= 0
	case ">=":
		b.addLE(d.neg())
	case ">":
		b.addLE(d.neg().add(constTerm(1)))
	case "==":
		b.addEQ(d)
	case "!=":
	}
}

// interval evaluates a linear form against the variable bounds.
func (b *boundEnv) interval(t linTerm) (lo, hi int64) {
	if !t.ok {
		return negInf, posInf
	}
	lo, hi = t.c, t.c
	for v, k := range t.coeff {
		x := b.bound(v)
		vl, vh := int64(negInf), int64(posInf)
		if x.hasLo {
			vl = x.lo
		}
		if x.hasHi {
			vh = x.hi
		}
		if k >= 0 {
			lo = satAdd(lo, satMul(k, vl))
			hi = satAdd(hi, satMul(k, vh))
		} else {
			lo = satAdd(lo, satMul(k, vh))
			hi = satAdd(hi, satMul(k, vl))
		}
	}
	return lo, hi
}

// mulFits multiplies two int64 values with an overflow check.
func mulFits(a, b int64) (int64, bool) {
	if a == 0 || b == 0 {
		return 0, true
	}
	if (a == math.MinInt64 && b == -1) || (b == math.MinInt64 && a == -1) {
		return 0, false
	}
	r := a * b
	if r/b != a {
		return 0, false
	}
	return r, true
}

// addFits adds two int64 values with an overflow check.
func addFits(a, b int64) (int64, bool) {
	if b > 0 && a > math.MaxInt64-b {
		return 0, false
	}
	if b < 0 && a < math.MinInt64-b {
		return 0, false
	}
	return a + b, true
}

// mayOverflow reports whether the runtime value of t is not guaranteed to fit
// in int64 for every assignment the current bounds admit. Only terms built from
// runtime arithmetic are considered (a bare variable is an exact int64 value).
// A term that saturated during construction, that references a variable with no
// bound on a side that can grow, or whose finite contributions exceed int64, is
// overflow-possible. The prover then declines to decide, and the construction
// records a runtime FieldCheck instead of a false proof.
func (b *boundEnv) mayOverflow(t linTerm) bool {
	if !t.ok || !t.arith {
		return false
	}
	if t.ovf {
		return true
	}
	lo, hi := t.c, t.c
	for v, k := range t.coeff {
		x := b.bound(v)
		if !x.hasLo || !x.hasHi {
			// An unbounded side lets the term grow past int64.
			return true
		}
		var vlo, vhi int64
		if k >= 0 {
			vlo, vhi = x.lo, x.hi
		} else {
			vlo, vhi = x.hi, x.lo
		}
		clo, ok := mulFits(k, vlo)
		if !ok {
			return true
		}
		chi, ok := mulFits(k, vhi)
		if !ok {
			return true
		}
		if lo, ok = addFits(lo, clo); !ok {
			return true
		}
		if hi, ok = addFits(hi, chi); !ok {
			return true
		}
	}
	return lo < math.MinInt64 || hi > math.MaxInt64
}

// evalCompare decides a comparison by interval containment.
func (b *boundEnv) evalCompare(op string, l, r linTerm) claimTri {
	if !l.ok || !r.ok {
		return claimUnknown
	}
	// M31: a reflexive comparison compares the SAME linear term with itself.
	// It is decidable even when that term can wrap at int64, because both sides
	// are the same deterministic computation, so they produce the same wrapped
	// value. This is what makes `ensures smt.eq(result, n)` with body `n`
	// provable at `belay check` instead of reading as an alarming unproven.
	if l.sameAs(r) {
		switch op {
		case "==", "<=", ">=":
			return claimTrue
		case "!=", "<", ">":
			return claimFalse
		}
	}
	// An arithmetic operand that can wrap at int64 makes interval reasoning
	// unsound: the interval prover assumes monotone mathematical integers. When
	// either side can exceed the int64 range, refuse to decide; the caller then
	// records the runtime FieldCheck, which evaluates the wrapped value (M22).
	if b.mayOverflow(l) || b.mayOverflow(r) {
		return claimUnknown
	}
	d := l.sub(r)
	lo, hi := b.interval(d)
	zeroIn := lo <= 0 && hi >= 0
	switch op {
	case ">=":
		if lo >= 0 {
			return claimTrue
		}
		if hi < 0 {
			return claimFalse
		}
	case ">":
		if lo > 0 {
			return claimTrue
		}
		if hi <= 0 {
			return claimFalse
		}
	case "<=":
		if hi <= 0 {
			return claimTrue
		}
		if lo > 0 {
			return claimFalse
		}
	case "<":
		if hi < 0 {
			return claimTrue
		}
		if lo >= 0 {
			return claimFalse
		}
	case "==":
		if lo == 0 && hi == 0 {
			return claimTrue
		}
		if !zeroIn {
			return claimFalse
		}
	case "!=":
		if !zeroIn {
			return claimTrue
		}
		if lo == 0 && hi == 0 {
			return claimFalse
		}
	}
	return claimUnknown
}

// claimant linearizes body and claim expressions for one site. It holds the
// scope (for `let` inlining and field invariants) and the bound environment.
type claimant struct {
	c        *checker
	scope    *Scope
	env      *boundEnv
	inline   map[string]bool
	invSeen  map[string]bool
	declared []string
}

func newClaimant(c *checker, scope *Scope) *claimant {
	return &claimant{
		c:       c,
		scope:   scope,
		env:     newBoundEnv(),
		inline:  make(map[string]bool),
		invSeen: make(map[string]bool),
	}
}

// linBody converts a body expression into a linear form. Field accesses attach
// the field's declared invariant to the environment as a side effect.
func (p *claimant) linBody(e syntax.BodyExpr) linTerm {
	switch x := e.(type) {
	case *syntax.ParenBodyExpr:
		return p.linBody(x.Inner)
	case *syntax.LitBodyExpr:
		if x.Kind == syntax.LitInt {
			n, err := strconv.ParseInt(x.Text, 10, 64)
			if err != nil {
				return linTerm{}
			}
			return constTerm(n)
		}
		return linTerm{}
	case *syntax.SymExpr:
		if strings.Contains(x.Name, ".") {
			p.addFieldInvariant(x.Name)
			return varTerm(x.Name)
		}
		if p.inline[x.Name] {
			return linTerm{}
		}
		sym, ok := p.scope.Lookup(x.Name)
		if !ok {
			return linTerm{}
		}
		if sym.Value != nil {
			p.inline[x.Name] = true
			t := p.linBody(sym.Value)
			delete(p.inline, x.Name)
			return t
		}
		if sym.Type.IsUnknown() {
			return linTerm{}
		}
		if typeHead(sym.Type.Text) != "Int" {
			return linTerm{}
		}
		return varTerm(x.Name)
	case *syntax.FieldBodyExpr:
		path, ok := accessPath(x)
		if !ok {
			return linTerm{}
		}
		p.addFieldInvariant(path)
		return varTerm(path)
	case *syntax.UnaryExpr:
		if x.Op != "-" {
			return linTerm{}
		}
		return markArith(p.linBody(x.Operand).neg())
	case *syntax.BinExpr:
		l := p.linBody(x.Left)
		r := p.linBody(x.Right)
		switch x.Op {
		case "+":
			return markArith(l.add(r))
		case "-":
			return markArith(l.sub(r))
		case "*":
			if l.isConst() {
				return markArith(r.mulConst(l.c))
			}
			if r.isConst() {
				return markArith(l.mulConst(r.c))
			}
			return linTerm{}
		}
		return linTerm{}
	}
	return linTerm{}
}

// linClaim converts a field-claim expression into a linear form, resolving
// bare names through the construction bindings first.
func (p *claimant) linClaim(e syntax.Expr, bind map[string]syntax.BodyExpr) linTerm {
	switch x := e.(type) {
	case *syntax.NameExpr:
		if bind != nil {
			if v, ok := bind[x.Name]; ok {
				return p.linBody(v)
			}
			// NT-2: a claim that names an Interval endpoint of a constructed
			// field (`iv.lo`/`iv.hi`) inlines to the concrete Decimal endpoint
			// when the bound value is `interval(<literal>, <literal>)`. The two
			// endpoints share a scale, so comparing their scaled Ints is the
			// Decimal comparison — the constant comparison decides the claim.
			if t, ok := intervalEndpointConst(bind, x.Name); ok {
				return t
			}
		}
		p.addFieldInvariant(x.Name)
		return varTerm(x.Name)
	case *syntax.LitExpr:
		if x.Kind == syntax.LitInt {
			n, err := strconv.ParseInt(x.Text, 10, 64)
			if err != nil {
				return linTerm{}
			}
			return constTerm(n)
		}
		return linTerm{}
	case *syntax.NegExpr:
		return markArith(p.linClaim(x.Operand, bind).neg())
	case *syntax.BinaryExpr:
		l := p.linClaim(x.Left, bind)
		r := p.linClaim(x.Right, bind)
		switch x.Op {
		case "+":
			return markArith(l.add(r))
		case "-":
			return markArith(l.sub(r))
		case "*":
			if l.isConst() {
				return markArith(r.mulConst(l.c))
			}
			if r.isConst() {
				return markArith(l.mulConst(r.c))
			}
		}
	}
	return linTerm{}
}

// markArith records that a linear form was built from a runtime arithmetic
// operation, so mayOverflow treats its value as wrap-prone.
func markArith(t linTerm) linTerm {
	t.arith = true
	return t
}

// addFieldInvariant attaches a self-referential field claim when path names a
// declared struct field. Claims that mention sibling fields are skipped: the
// access path gives no value for them.
func (p *claimant) addFieldInvariant(path string) {
	if p.c == nil {
		return
	}
	parts := strings.Split(path, ".")
	if len(parts) < 2 {
		return
	}
	sym, ok := p.scope.Lookup(parts[0])
	if !ok {
		return
	}
	typ := sym.Type
	for i := 1; i < len(parts); i++ {
		td := p.c.types[typeHead(typ.Text)]
		if td == nil || td.Kind != "struct" {
			return
		}
		f := td.Field(parts[i])
		if f == nil {
			return
		}
		if f.Claim != nil {
			key := path + "|" + f.Name
			if !p.invSeen[key] && selfOnlyClaim(f.Claim, f.Name) {
				p.invSeen[key] = true
				bind := map[string]syntax.BodyExpr{f.Name: &syntax.SymExpr{Name: path}}
				p.addClaimAssume(f.Claim, bind, false)
			}
		}
		typ = f.Type
	}
}

// addClaimAssume records a claim as a fact (or its negation) when it is inside
// the conjunction-only fragment. Disjunctions are dropped conservatively.
func (p *claimant) addClaimAssume(e syntax.Expr, bind map[string]syntax.BodyExpr, negated bool) {
	x, ok := e.(*syntax.BinaryExpr)
	if !ok {
		return
	}
	if isCompareOp(x.Op) {
		op := x.Op
		if negated {
			op = negateCompare(op)
		}
		p.env.addCompare(op, p.linClaim(x.Left, bind), p.linClaim(x.Right, bind))
		return
	}
	switch x.Op {
	case "and":
		if !negated {
			p.addClaimAssume(x.Left, bind, false)
			p.addClaimAssume(x.Right, bind, false)
		}
	case "or":
		if negated {
			p.addClaimAssume(x.Left, bind, true)
			p.addClaimAssume(x.Right, bind, true)
		}
	case "implies":
		if negated {
			p.addClaimAssume(x.Left, bind, false)
			p.addClaimAssume(x.Right, bind, true)
		}
	}
}

// addBoolBody records a Bool-valued body expression as an assumption. It is
// the Bool-symbol citation path: `let ok = n < 0` then `when ok`.
func (p *claimant) addBoolBody(e syntax.BodyExpr, negated bool) {
	switch x := e.(type) {
	case *syntax.ParenBodyExpr:
		p.addBoolBody(x.Inner, negated)
	case *syntax.BinExpr:
		if isCompareOp(x.Op) {
			op := x.Op
			if negated {
				op = negateCompare(op)
			}
			p.env.addCompare(op, p.linBody(x.Left), p.linBody(x.Right))
			return
		}
		switch x.Op {
		case "and":
			if !negated {
				p.addBoolBody(x.Left, false)
				p.addBoolBody(x.Right, false)
			}
		case "or":
			if negated {
				p.addBoolBody(x.Left, true)
				p.addBoolBody(x.Right, true)
			}
		case "implies":
			if negated {
				p.addBoolBody(x.Left, false)
				p.addBoolBody(x.Right, true)
			}
		}
	}
}

// addAssume records one branch assumption.
func (p *claimant) addAssume(a branchAssume) {
	if !a.Cond.HasArgs {
		if sym, ok := p.scope.Lookup(a.Cond.Name); ok && sym.Value != nil {
			p.addBoolBody(sym.Value, a.Negated)
		}
		return
	}
	for _, rel := range conditionRelations(a.Cond) {
		op := rel.op
		if a.Negated {
			if rel.noNegate {
				continue
			}
			op = negateCompare(op)
		}
		p.env.addCompare(op, p.linBody(rel.left), p.linBody(rel.right))
	}
}

// relation is one comparison extracted from a Base condition verb.
type relation struct {
	op       string
	left     syntax.BodyExpr
	right    syntax.BodyExpr
	noNegate bool // the verb's negation is not a single relation (in_range)
}

// conditionRelations translates a Base condition verb into integer relations.
// Unknown verbs, String predicates, and divisible_by stay opaque.
func conditionRelations(v syntax.VerbInstance) []relation {
	arg := func(i int) syntax.BodyExpr {
		if i >= len(v.Args) {
			return nil
		}
		switch a := v.Args[i]; a.Kind {
		case syntax.ArgSym:
			return &syntax.SymExpr{Name: a.Value}
		case syntax.ArgLiteral:
			if a.Lit == syntax.LitInt {
				return &syntax.LitBodyExpr{Kind: syntax.LitInt, Text: a.Value}
			}
		}
		return nil
	}
	two := func(op string) []relation {
		l, r := arg(0), arg(1)
		if l == nil || r == nil {
			return nil
		}
		return []relation{{op: op, left: l, right: r}}
	}
	unary := func(op string) []relation {
		x := arg(0)
		if x == nil {
			return nil
		}
		return []relation{{op: op, left: x, right: &syntax.LitBodyExpr{Kind: syntax.LitInt, Text: "0"}}}
	}
	switch v.Name {
	case "is_positive":
		return unary(">")
	case "is_zero":
		return unary("==")
	case "is_negative":
		return unary("<")
	case "is_less_than":
		return two("<")
	case "is_at_most":
		return two("<=")
	case "is_equal":
		return two("==")
	case "is_not_equal":
		return two("!=")
	case "is_greater_than":
		return two(">")
	case "is_at_least":
		return two(">=")
	case "expired":
		return two(">")
	case "in_range":
		value, lo, hi := arg(0), arg(1), arg(2)
		if value == nil || lo == nil || hi == nil {
			return nil
		}
		return []relation{
			{op: "<=", left: lo, right: value, noNegate: true},
			{op: "<", left: value, right: hi, noNegate: true},
		}
	}
	return nil
}

// decide answers a field claim (or any claim in the fragment) under the current
// assumptions and bindings.
func (p *claimant) decide(e syntax.Expr, bind map[string]syntax.BodyExpr) claimTri {
	if p.env.bad {
		return claimTrue
	}
	switch x := e.(type) {
	case *syntax.BinaryExpr:
		if isCompareOp(x.Op) {
			return p.env.evalCompare(x.Op, p.linClaim(x.Left, bind), p.linClaim(x.Right, bind))
		}
		switch x.Op {
		case "and":
			return triAnd(p.decide(x.Left, bind), p.decide(x.Right, bind))
		case "or":
			return triOr(p.decide(x.Left, bind), p.decide(x.Right, bind))
		case "implies":
			return triOr(triNot(p.decide(x.Left, bind)), p.decide(x.Right, bind))
		}
	}
	return claimUnknown
}

func isCompareOp(op string) bool {
	switch op {
	case "<", "<=", ">", ">=", "==", "!=":
		return true
	}
	return false
}

func negateCompare(op string) string {
	switch op {
	case "<":
		return ">="
	case "<=":
		return ">"
	case ">":
		return "<="
	case ">=":
		return "<"
	case "==":
		return "!="
	case "!=":
		return "=="
	}
	return op
}

// selfOnlyClaim reports whether every bare name in a claim is fieldName. Such
// a claim can be re-attached to an arbitrary access path; a claim that mentions
// a sibling field cannot.
func selfOnlyClaim(e syntax.Expr, fieldName string) bool {
	ok := true
	var walk func(syntax.Expr)
	walk = func(e syntax.Expr) {
		switch x := e.(type) {
		case *syntax.NameExpr:
			if x.Name != fieldName {
				ok = false
			}
		case *syntax.NegExpr:
			walk(x.Operand)
		case *syntax.NotExpr:
			walk(x.Operand)
		case *syntax.BinaryExpr:
			walk(x.Left)
			walk(x.Right)
		case *syntax.CallExpr:
			for _, a := range x.Args {
				walk(a)
			}
		}
	}
	walk(e)
	return ok
}

// accessPath renders a purely symbolic field chain (`a.b.c`) as a string. Any
// other receiver shape is outside the fragment.
func accessPath(e syntax.BodyExpr) (string, bool) {
	switch x := e.(type) {
	case *syntax.SymExpr:
		return x.Name, true
	case *syntax.FieldBodyExpr:
		recv, ok := accessPath(x.Recv)
		if !ok {
			return "", false
		}
		return recv + "." + x.Name, true
	}
	return "", false
}

// intervalEndpointConst resolves a dotted claim name `X.lo`/`X.hi` when `X` is
// bound (at construction) to `interval(<decimal-literal>, <decimal-literal>)`.
// It returns the concrete scaled Int of that endpoint. Both endpoints share a
// scale (the checker enforces it), so the scaled Ints compare exactly as the
// Decimals do — the constructed-field route to a PROVEN containment claim.
func intervalEndpointConst(bind map[string]syntax.BodyExpr, name string) (linTerm, bool) {
	dot := strings.IndexByte(name, '.')
	if dot <= 0 || strings.Contains(name[dot+1:], ".") {
		return linTerm{}, false
	}
	head, rest := name[:dot], name[dot+1:]
	if rest != "lo" && rest != "hi" {
		return linTerm{}, false
	}
	v, ok := bind[head]
	if !ok {
		return linTerm{}, false
	}
	call, ok := unparen(v).(*syntax.CallBodyExpr)
	if !ok {
		return linTerm{}, false
	}
	sym, ok := call.Callee.(*syntax.SymExpr)
	if !ok || sym.Name != "interval" || len(call.Args) != 2 {
		return linTerm{}, false
	}
	arg := call.Args[0]
	if rest == "hi" {
		arg = call.Args[1]
	}
	n, ok := decimalLiteralValue(arg)
	if !ok {
		return linTerm{}, false
	}
	return constTerm(n), true
}
