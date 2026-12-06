package check

// NET-1 layer (a) sub-step (iv): the host-scope structural case. The `net`
// capability's one verb is `host(h)`, which mints a sealed `NetHost` bound to a
// declared host. The allow-list check is the SSRF boundary made type-system
// structural: a host outside the capability's declared allow-list is refused,
// and a Tainted host is E_TAINT (a user-provided host can never choose the
// target).

import (
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// isNetHead reports whether an authority head's closure includes the Net
// interface.
func (c *checker) isNetHead(head string) bool {
	for _, name := range c.auth.ClosureNames(head) {
		if name == "Net" {
			return true
		}
	}
	return false
}

// isNetHostType reports whether a canonical checker type is the sealed scoped
// client.
func isNetHostType(t Type) bool { return t.Text == "NetHost" }

// checkNetHostCall types `net.host(h)` and enforces the SSRF boundary: the host
// must be a clean string literal in the capability's declared allow-list.
func (c *checker) checkNetHostCall(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, head string) Type {
	c.expectArgs(x, "host", 1)
	if len(x.Args) != 1 {
		for _, a := range x.Args {
			c.checkExpr(fs, scope, a, UnknownType(), "argument to `net.host`")
		}
		return Type{Text: "NetHost"}
	}
	arg := x.Args[0]
	got := c.checkExpr(fs, scope, arg, Type{Text: "String"}, "host of `net.host`")
	if strings.HasPrefix(got.Text, "Tainted<") {
		c.add(belayerr.TaintedFlow(x.Line, x.Col, got.Text,
			"String (a declared host literal)", x.Line, x.Col))
		return Type{Text: "NetHost"}
	}
	lit, isLit := arg.(*syntax.LitBodyExpr)
	if !isLit || lit.Kind != syntax.LitString || lit.Multi {
		e := belayerr.TypeMismatch(x.Line, x.Col, got.Text,
			"a declared host string literal", x.Line, x.Col)
		e.Hints = append(e.Hints,
			"the host is a declaration-time constant, never a runtime value (dynamic hosts are a named future)",
			"`net.host(\"api.github.com\")` mints a client bound to that declared host")
		c.add(e)
		return Type{Text: "NetHost"}
	}
	hosts := c.auth.HostsOf(head)
	for _, h := range hosts {
		if h == lit.Text {
			return Type{Text: "NetHost"}
		}
	}
	e := belayerr.TypeMismatch(x.Line, x.Col, "host `"+lit.Text+"`",
		"a host in capability `"+head+"`'s allow-list", x.Line, x.Col)
	declared := "(none declared)"
	if len(hosts) > 0 {
		declared = strings.Join(hosts, ", ")
	}
	e.Hints = append(e.Hints,
		"declared hosts on `"+head+"`: "+declared,
		"the allow-list is the SSRF boundary: a host outside it cannot be reached",
		"a dynamic host is a named future; NET-1 binds a declared literal")
	c.add(e)
	return Type{Text: "NetHost"}
}

// checkNetHostMethod types the scoped client's request verbs structurally. Both
// return `Result<Response, NetError>`; the response decode lands in layer (c).
func (c *checker) checkNetHostMethod(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, method string, expected Type) Type {
	result := ResultType(Type{Text: "Response"}, Type{Text: "NetError"})
	switch method {
	case "get":
		c.expectArgs(x, method, 1)
		if len(x.Args) >= 1 {
			c.checkExpr(fs, scope, x.Args[0], Type{Text: "String"}, "path of `net.get`")
		}
		return result
	case "post":
		c.expectArgs(x, method, 2)
		if len(x.Args) >= 1 {
			c.checkExpr(fs, scope, x.Args[0], Type{Text: "String"}, "path of `net.post`")
		}
		if len(x.Args) >= 2 {
			c.checkExpr(fs, scope, x.Args[1], UnknownType(), "body of `net.post`")
		}
		return result
	}
	c.add(belayerr.Scope(x.Line, x.Col,
		"`NetHost` has no method `"+method+"`",
		"the scoped client methods are `get` and `post`"))
	return UnknownType()
}
