package construct

import (
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// Taint is a wrapper property of types, not a third kind of type. `Tainted<T>`
// and `Validated<T>` parse through the same `Head<Args>` type syntax as
// capabilities; the checker reads the head name to decide flow. There is no
// built-in registry in M8: any type named `Tainted<...>` carries the property.
//
// The property is entirely static. Nothing about a Tainted or Validated value
// changes at runtime; the interpreter and the C backend never see a wrapper.
const (
	taintHead     = "Tainted"
	validatedHead = "Validated"

	// secretHead is the Secret wrapper head (SE-1). A `Secret<T>` value is an
	// opaque restricted string: it may cross only the sinks a world declares
	// (Identity verify/bind credential parameters, trusted-foreign
	// Secret<String> parameters) and may never be rendered, logged, embedded
	// in an error, or egressed.
	secretHead = "Secret"
)

// IsTainted reports whether the type carries the taint wrapper property. A
// single `Tainted<T>` qualifies, and so does a union with a Tainted
// alternative: a value of a union type may be the tainted alternative at
// runtime, so the whole value is treated as tainted. The property is shallow
// (the wrapper itself), matching the design's `Tainted<String>` /
// `Validated<Email>` shape; deep taint inside a container is future work.
func (t Type) IsTainted() bool {
	return t.hasHead(taintHead)
}

// IsValidated reports whether the type carries the Validated wrapper property.
func (t Type) IsValidated() bool {
	return t.hasHead(validatedHead)
}

// IsSecret reports whether the type carries the Secret wrapper property (SE-1).
// A single `Secret<T>` qualifies, and so does a union with a Secret
// alternative: a value of a union type may be the secret alternative at
// runtime, so the whole value is treated as secret. The property needs the
// parameterized form: a declared record named `Secret` with no type arguments
// (e.g. the red-team record `type Secret { taint value: String }`) is an
// ordinary aggregate, not the anti-oracle wrapper.
func (t Type) IsSecret() bool {
	if t.Unknown {
		return false
	}
	for _, alt := range splitUnion(t.Text) {
		if h, args := splitTypeApp(alt); h == secretHead && args != "" {
			return true
		}
	}
	return false
}

// hasHead reports whether any union alternative has the given wrapper head.
func (t Type) hasHead(head string) bool {
	if t.Unknown {
		return false
	}
	for _, alt := range splitUnion(t.Text) {
		if h, _ := splitTypeApp(alt); h == head {
			return true
		}
	}
	return false
}

// TaintedInner returns the payload of a single top-level `Tainted<...>`. A
// union is not unwrapped here: the caller uses TaintInner for compatibility.
func (t Type) TaintedInner() (Type, bool) { return wrapperInner(t, taintHead) }

// ValidatedInner returns the payload of a single top-level `Validated<...>`.
func (t Type) ValidatedInner() (Type, bool) { return wrapperInner(t, validatedHead) }

// SecretInner returns the payload of a single top-level `Secret<...>` (SE-1).
func (t Type) SecretInner() (Type, bool) { return wrapperInner(t, secretHead) }

func wrapperInner(t Type, head string) (Type, bool) {
	if t.Unknown {
		return Type{}, false
	}
	alts := splitUnion(t.Text)
	if len(alts) != 1 {
		return Type{}, false
	}
	h, args := splitTypeApp(alts[0])
	if h != head || args == "" {
		return Type{}, false
	}
	return typeFromCanonical(args), true
}

// TaintInner returns the first Tainted payload in a type, including a union
// alternative. Compatibility uses it; value extraction never does.
func (t Type) TaintInner() (Type, bool) {
	if t.Unknown {
		return Type{}, false
	}
	for _, alt := range splitUnion(t.Text) {
		h, args := splitTypeApp(alt)
		if h == taintHead && args != "" {
			return typeFromCanonical(args), true
		}
	}
	return Type{}, false
}

// typeFromCanonical turns canonical inner type text back into a Type. The
// canonical renderer is the parser's own output, so this is a string round
// trip, not a second grammar.
func typeFromCanonical(s string) Type {
	s = strings.TrimSpace(s)
	if s == "" || s == "Unknown" {
		return UnknownType()
	}
	return Type{Text: s}
}

// TaintOf wraps t in the taint property. Wrapping is idempotent: a value that
// is already Tainted is left alone. An Unknown result becomes
// `Tainted<Unknown>`, which is tainted but whose payload is open — the honest
// reading of a seam that returns a value with no declared shape.
func TaintOf(t Type) Type {
	if t.IsTainted() {
		return t
	}
	return Type{Text: taintHead + "<" + t.String() + ">"}
}

// FlowKind classifies the outcome of a value flowing into a position.
type FlowKind int

const (
	// FlowOK means the value may flow: same type, a compatible union
	// alternative, an Unknown on either side, or a clean value into a
	// taint-accepting position.
	FlowOK FlowKind = iota
	// FlowTainted means a Tainted value is reaching a position that does not
	// accept taint. It is E_TAINT, never an implicit conversion.
	FlowTainted
	// FlowMismatch means two concrete types disagree for reasons other than
	// taint; the caller reports E_TYPE as before.
	FlowMismatch
	// FlowLeak means a Secret value is reaching a position that is not a
	// declared sink (SE-1). It is E_SECRET_LEAK, never an implicit unwrap:
	// a Secret may cross only Identity verify/bind credential parameters and
	// trusted-foreign Secret<String> parameters.
	FlowLeak
)

// Flow decides whether a value of type got may flow into a position declared
// with type want. The rule is the design's flow rule:
//
//   - Unknown on either side succeeds (capability results stay opaque);
//   - a Tainted value may flow into another Tainted position (payloads must be
//     compatible), into Unknown, or into a param explicitly typed to accept
//     taint — which is exactly the Tainted wrapper;
//   - a Tainted value may NOT flow into Validated<...>, a plain type, or any
//     non-taint-accepting position: that is FlowTainted (E_TAINT);
//   - a clean value may flow into a Tainted position (adding taint is always
//     safe) when its payload fits;
//   - a Validated value is clean: it may flow into its payload type, another
//     Validated of a compatible payload, or a Tainted position whose payload
//     fits.
//
// There is no other conversion. Decontamination is an explicit call whose
// declared return type is Validated<T> or clean, or a trusted-tier foreign
// whose result is clean by audit.
func Flow(got, want Type) FlowKind {
	if got.Unknown || want.Unknown {
		return FlowOK
	}
	// Collections compose element-wise (M15). `List<Tainted<X>>` may not flow
	// into `List<X>`: the tainted element reaches the clean element position,
	// so the outcome is FlowTainted. Map keys and values are both checked.
	if ge, ok := got.ListElem(); ok {
		if we, ok := want.ListElem(); ok {
			return Flow(ge, we)
		}
	}
	if gk, gv, ok := got.MapKeyVal(); ok {
		if wk, wv, ok := want.MapKeyVal(); ok {
			for _, f := range []FlowKind{Flow(gk, wk), Flow(gv, wv)} {
				if f != FlowOK {
					return f
				}
			}
			return FlowOK
		}
	}
	// A Secret value is a restricted value (SE-1): it may flow only into a
	// Secret position, and a non-Secret value never implicitly becomes one.
	if got.IsSecret() {
		if want.IsSecret() {
			gi, _ := got.SecretInner()
			wi, _ := want.SecretInner()
			return CleanFlow(gi, wi)
		}
		return FlowLeak
	}
	if got.IsTainted() {
		if want.IsTainted() {
			gi, _ := got.TaintInner()
			wi, _ := want.TaintInner()
			return CleanFlow(gi, wi)
		}
		return FlowTainted
	}
	if want.IsTainted() {
		wi, ok := want.TaintInner()
		if !ok {
			return FlowMismatch
		}
		return CleanFlow(got, wi)
	}
	return CleanFlow(got, want)
}

// CleanFlow compares a value known not to be tainted (it may be Validated)
// with a position known not to be taint-accepting.
func CleanFlow(got, want Type) FlowKind {
	if got.Unknown || want.Unknown {
		return FlowOK
	}
	if got.IsTainted() {
		// Defensive: the caller handles taint, but nested wrappers are
		// still tainted and must not slip through a clean comparison.
		return FlowTainted
	}
	if got.IsSecret() {
		// Defensive: the caller handles secrets (SE-1), but a nested Secret
		// must not slip through a clean comparison into a non-sink.
		return FlowLeak
	}
	if got.IsValidated() {
		gi, ok := got.ValidatedInner()
		if !ok {
			return FlowMismatch
		}
		if want.IsValidated() {
			wi, ok := want.ValidatedInner()
			if !ok {
				return FlowMismatch
			}
			return CleanFlow(gi, wi)
		}
		return CleanFlow(gi, want)
	}
	if got.Text == want.Text {
		return FlowOK
	}
	if want.IsValidated() {
		// A plain value is not a validated value. The explicit sanitizer is
		// the design; there is no implicit promotion.
		return FlowMismatch
	}
	for _, alt := range splitUnion(want.Text) {
		if alt == got.Text {
			return FlowOK
		}
	}
	return FlowMismatch
}

// Comparable reports whether two values may be compared with `==`/`!=`. A
// tainted value is safe to compare against its clean payload: comparison is
// not a sink. This keeps taint from producing false positives in conditions.
// A Secret is refused against everything (SE-1): comparing a secret — even for
// equality — observes its value outside a declared sink, so no exception is
// made and no secret comparison is comparable.
func Comparable(a, b Type) bool {
	if a.Unknown || b.Unknown {
		return true
	}
	if a.IsSecret() || b.IsSecret() {
		return false
	}
	if Flow(a, b) == FlowOK || Flow(b, a) == FlowOK {
		return true
	}
	if a.IsTainted() {
		if ai, ok := a.TaintInner(); ok && CleanFlow(ai, b) == FlowOK {
			return true
		}
	}
	if b.IsTainted() {
		if bi, ok := b.TaintInner(); ok && CleanFlow(a, bi) == FlowOK {
			return true
		}
	}
	return false
}

// FuncSignature is the declaration surface of a project function or route, as
// the checker needs it to type calls and check argument flow. It is deliberately
// small: parameters and return only. Cross-file depth (contracts, laws) stays in
// the project proof pass.
type FuncSignature struct {
	Name       string
	Kind       string // "fn" or "route"
	TypeParams []syntax.TypeParam
	Params     []Type
	Return     Type
	Line       int
	Col        int
}

// ForeignSig is a foreign declaration's seam signature plus its trust tier. Per
// the seam's honesty rule, an untrusted foreign's result is Tainted by default;
// a trusted-tier foreign returns a clean value because the human audit bought
// that. Foreign params are declared by us, so they are checked as written.
type ForeignSig struct {
	Name       string
	Params     []Type
	Return     Type
	Trusted    bool
	ResultBody string
}

// ResultType is the type a call to the foreign produces. A structured result
// (`-> body Schema`, TF-2) is typed by the schema name so field access can use
// the schema's declared field types and per-field taint; an untrusted foreign
// taints the whole result (and therefore every field) as before.
func (f ForeignSig) ResultType() Type {
	ret := f.Return
	if f.ResultBody != "" {
		ret = Type{Text: f.ResultBody}
	}
	if f.Trusted {
		return ret
	}
	return TaintOf(ret)
}

// signatureOfFn builds a call signature from a declaration.
func signatureOfFn(name, kind string, typeParams []syntax.TypeParam, params []syntax.Param, ret *syntax.Type, site syntax.DeclSite) *FuncSignature {
	sig := &FuncSignature{
		Name:       name,
		Kind:       kind,
		TypeParams: append([]syntax.TypeParam(nil), typeParams...),
		Return:     FromSyntax(ret),
		Line:       site.Line,
		Col:        site.Col,
	}
	sig.Params = make([]Type, len(params))
	for i, p := range params {
		sig.Params[i] = FromSyntax(p.Type)
	}
	return sig
}

// foreignSigOf builds a seam signature from a foreign declaration.
func foreignSigOf(d *syntax.ForeignDecl) ForeignSig {
	if d == nil {
		return ForeignSig{}
	}
	sig := ForeignSig{
		Name:       d.Name,
		Return:     FromSyntax(d.Return),
		Trusted:    d.Trusted,
		ResultBody: d.ResultBody,
	}
	sig.Params = make([]Type, len(d.Params))
	for i, p := range d.Params {
		sig.Params[i] = FromSyntax(p.Type)
	}
	return sig
}

// buildSignatures indexes every fn and route in f by its call name. It uses the
// declaration side table for positions so an E_TYPE at a call argument can name
// the callee declaration. The first declaration of a name wins, matching the
// project namespace rule.
func buildSignatures(src []byte, f *syntax.File) map[string]*FuncSignature {
	sigs := make(map[string]*FuncSignature)
	if f == nil {
		return sigs
	}
	sites := syntax.DeclSites(src)
	si := 0
	for _, d := range f.Decls {
		var site syntax.DeclSite
		if si < len(sites) {
			site = sites[si]
		}
		si++
		switch x := d.(type) {
		case *syntax.FnDecl:
			if _, exists := sigs[x.Name]; !exists {
				sigs[x.Name] = signatureOfFn(x.Name, "fn", x.TypeParams, x.Params, x.Return, site)
			}
		case *syntax.RouteDecl:
			name := syntax.EffectiveRouteName(x)
			if _, exists := sigs[name]; !exists {
				sigs[name] = signatureOfFn(name, "route", nil, x.Params, x.Return, site)
			}
		case *syntax.RunloopDecl:
			// IT5-1b: a runloop is not a function signature. It is an entry
			// point whose `on`/`init`/`invariant` names are handler references,
			// not parameters; its callable surface is IT5-1c's concern, so it
			// contributes no entry to the signature table.
		}
	}
	return sigs
}

// foreignSignatures indexes every foreign declared in f.
func foreignSignatures(f *syntax.File) map[string]ForeignSig {
	out := make(map[string]ForeignSig)
	if f == nil {
		return out
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok {
			out[fd.Name] = foreignSigOf(fd)
		}
	}
	return out
}

// ForeignSigOf builds a seam signature from a foreign declaration.
func ForeignSigOf(d *syntax.ForeignDecl) ForeignSig { return foreignSigOf(d) }

// BuildSignatures indexes a file's fn and route declarations by call name.
func BuildSignatures(src []byte, f *syntax.File) map[string]*FuncSignature {
	return buildSignatures(src, f)
}

// ForeignSignatures indexes a file's foreign declarations.
func ForeignSignatures(f *syntax.File) map[string]ForeignSig { return foreignSignatures(f) }
