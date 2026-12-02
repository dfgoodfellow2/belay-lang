package check

import (
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

func (c *checker) checkImpl(x *syntax.ImplDecl, site syntax.DeclSite, sites []syntax.ImplMethodSite) {
	if len(x.Methods) == 0 {
		c.add(implError(site, x, "the impl declares no methods"))
	}

	if !c.auth.IsInterface(x.Interface) {
		c.add(belayerr.UnknownInterface(site.Line, site.Col, x.Interface, "impl", c.auth.InterfaceNames()))
	} else {
		c.checkImplShape(x, site)
	}

	for i := range x.Methods {
		m := &x.Methods[i]
		msite := site
		var bs syntax.BlockSite
		haveBody := false
		if i < len(sites) {
			msite = syntax.DeclSite{Line: sites[i].Line, Col: sites[i].Col}
			bs = sites[i].Body
			haveBody = true
		}
		name := x.Interface + "." + m.Name + " for " + x.For
		// M36a R3: an impl method is a declaration with a body, so it follows
		// the same identity rule as a fn. An implementation of an
		// identity-bound interface therefore declares its Principal.
		c.checkIdentityParams("impl method `"+name+"`", m.Params, msite, false)
		// M30: an impl's obligation is the union of the interface method's
		// contracts and the impl's own (M26 rule 1). Compute the union before
		// the body check so M33's caller-context discharge sees every
		// precondition the method may assume.
		union := plainContracts(m.Contracts)
		if c.auth != nil && c.auth.IsInterface(x.Interface) {
			union = mergeContracts(plainContracts(c.auth.MethodContracts(x.Interface, m.Name)), union)
		}
		c.requires = requiresOnly(union)
		c.checkFunction(name, "impl", nil, m.Params, m.Return, msite, bs, haveBody)
		c.recordScopeProvenance(union)
		c.requires = nil
		c.checkContractWords(m.Contracts, msite)
		// Audit the union with the impl body available, so `result` binds to
		// the return value and a provably-wrong implementation is refuted at
		// `belay check`, not only by the separate proof gate.
		c.checkContractOperandsBody(union, m.Params, m.BodyParsed, msite)
		c.auditContractsBody(name, m.Params, union, m.BodyParsed, msite)
	}
}

// checkImplShape validates the implementing type and the method set.
func (c *checker) checkImplShape(x *syntax.ImplDecl, site syntax.DeclSite) {
	head := typeHead(x.For)
	// M26 (DECIDED): a base primitive (Int/String/Bool) may implement a Base
	// VALUE-TYPE interface (`impl Ordered for Int`), but never a non-Value
	// authority interface. GRAMMAR M18a rule 4 says an impl target must be a
	// declared concrete type; a language primitive cannot supply declared
	// authority (`DbRead`, `FsRead`, a user interface), and accepting it let a
	// GET route hand an Int to a DbRead-typed parameter (Haiku #1).
	if isBasePrimitive(head) {
		if iface := c.auth.Ifaces[x.Interface]; iface != nil && !iface.Value {
			c.add(implError(site, x,
				"implementing type `"+x.For+"` is a language primitive, but `"+x.Interface+"` names authority",
				"GRAMMAR M18a rule 4: an impl target must be a declared concrete type",
				"a base primitive never supplies authority: declare `type T { ... }` and implement the interface for T",
				"only a Base value-type interface (Ordered) may be implemented by Int, String, or Bool"))
		}
	}
	if head == "" || (c.types[head] == nil && !isBasePrimitive(head)) {
		c.add(implError(site, x, "implementing type `"+x.For+"` is not a declared type",
			"declare it first: `type "+x.For+" { ... }` or `enum "+x.For+" { ... }`",
			"`Int`, `String`, and `Bool` are declared by the language and may be implemented directly",
			"an interface names authority; an impl says which concrete type supplies it"))
	} else if c.auth.Declared(head) {
		c.add(implError(site, x, "implementing type `"+x.For+"` is itself an interface or capability",
			"implement an interface for a concrete declared type"))
	}

	wanted, order := c.auth.MethodSet(x.Interface)
	seen := make(map[string]bool, len(x.Methods))
	for i := range x.Methods {
		m := &x.Methods[i]
		msite := site
		if seen[m.Name] {
			c.add(implError(site, x, "method `"+m.Name+"` is implemented more than once",
				"each interface method has exactly one implementation"))
			continue
		}
		seen[m.Name] = true
		wm, ok := wanted[m.Name]
		if !ok {
			c.add(implError(msite, x, "method `"+m.Name+"` is not declared by interface `"+x.Interface+"`",
				"implemented methods: "+strings.Join(order, ", "),
				"an impl implements exactly the interface's method set"))
			continue
		}
		if reason := signatureMismatch(wm, m, x.For, syntax.IsBaseInterface(x.Interface)); reason != "" {
			c.add(implError(msite, x, reason,
				"interface signature: `"+wm.String(x.Interface)+"`"))
		}
	}
	for _, name := range order {
		if !seen[name] {
			c.add(implError(site, x, "method `"+name+"` is not implemented",
				"missing signature: `"+wanted[name].String(x.Interface)+"`",
				"every interface method must be implemented"))
		}
	}
}

// signatureMismatch returns "" when an impl method satisfies an interface
// signature, or a human-readable reason. Parameter names are documentation
// (calls are positional); arity, parameter types, and the return type must
// match exactly.
//
// self is the impl's `for` type. A Base interface may spell its implementing
// type as `T` (the implicit self type; InterfaceDecl has no type parameters in
// M20), so every `T` in the declared signature is substituted with self before
// comparison. `impl Ordered for Int` therefore matches `less(a: T, b: T)`,
// while `impl Ordered for String` matches the same declaration with T = String.
// baseIface scopes the implicit self-type convention (M24): only a Base
// interface may spell the implementing type as `T`. A user interface has no
// type-parameter list, so its `T` is an ordinary type named T and must be
// matched literally.
func signatureMismatch(wm InterfaceMethodInfo, m *syntax.ImplMethod, self string, baseIface bool) string {
	wantText := func(t Type) string {
		if !baseIface {
			return t.String()
		}
		return substituteSelf(t.String(), self)
	}
	if len(m.Params) != len(wm.Params) {
		return "method `" + m.Name + "` takes " + itoa(len(m.Params)) + " parameter(s), the interface declares " + itoa(len(wm.Params))
	}
	for i, p := range m.Params {
		got := FromSyntax(p.Type)
		want := wantText(wm.Params[i].Type)
		if got.String() != want {
			return "parameter " + itoa(i+1) + " of `" + m.Name + "` is `" + got.String() + "`, the interface declares `" + want + "`"
		}
	}
	gotRet := FromSyntax(m.Return)
	wantRet := wantText(wm.Return)
	if gotRet.String() != wantRet {
		return "`" + m.Name + "` returns `" + gotRet.String() + "`, the interface declares `" + wantRet + "`"
	}
	return ""
}

// substituteSelf replaces the implicit self-type `T` in a canonical type text
// with the implementing type. It rewrites whole identifier tokens only, so
// `List<T>` becomes `List<Int>` and a name that merely contains `T` is left
// alone.
func substituteSelf(text, self string) string {
	if text == "" || self == "" {
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		c := text[i]
		if isIdentByte(c) {
			j := i
			for j < len(text) && isIdentByte(text[j]) {
				j++
			}
			if text[i:j] == "T" {
				b.WriteString(self)
			} else {
				b.WriteString(text[i:j])
			}
			i = j
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

// isIdentByte reports whether c can appear in a type-name identifier. Type
// names are ASCII in v1; this is deliberately narrower than Unicode so the
// self substitution never rewrites inside a literal.
func isIdentByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

// basePrimitiveTypes are the types declared by the language itself rather than
// by a `type`/`enum` declaration. They are legitimate `impl` targets (M20 ships
// `impl Ordered for Int` and `impl Ordered for String`). This is the documented
// allowlist; a user struct or enum still has to be declared.
var basePrimitiveTypes = map[string]bool{
	"Int":    true,
	"String": true,
	"Bool":   true,
}

// isBasePrimitive reports whether name is a language-declared primitive type.
func isBasePrimitive(name string) bool { return basePrimitiveTypes[name] }

// implError builds an E_INTERFACE diagnostic at site for impl problem msg.
func implError(site syntax.DeclSite, x *syntax.ImplDecl, msg string, hints ...string) *belayerr.Err {
	return belayerr.ImplMismatch(site.Line, site.Col, x.Interface, x.For, msg, hints...)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
