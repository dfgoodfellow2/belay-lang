package check

import (
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// This file owns the T-1 body schema law. A nominal `body` declaration is a
// request shape, so it is held to the total taint rule: every string leaf must
// be `Tainted<String>` (D-ROUTE's parameter rule extended to the nested field).
// The representation is deliberately closed — `Tainted<String>`, `Int`, `Bool`,
// `List<...>` of those, and named body references. There is no anonymous
// object, no union, and no recursion: depth is a property of the declared type
// graph and is check-time visible.

// routeBodyParams extends a route's declared parameters with the synthetic
// `body` binding (T-1). The body is a separate namespace: it is not a request
// parameter and cannot be supplied with `--param body=...`; the transport
// binds it from the decoded JSON object. A user parameter literally named
// `body` would shadow it, so that spelling is refused.
func (c *checker) routeBodyParams(x *syntax.RouteDecl, site syntax.DeclSite) []syntax.Param {
	params := append([]syntax.Param(nil), x.Params...)
	for _, p := range x.Params {
		if p.Name == "body" {
			e := belayerr.TypeMismatch(site.Line, site.Col, "route parameter `body`", "a distinct parameter name", site.Line, site.Col)
			e.Hints = append([]string{
				"`body` is reserved for the route's declared JSON body value",
				"rename the parameter (the body fields live in the separate `body` namespace)",
			}, e.Hints...)
			c.add(e)
		}
	}
	bt := x.BodyType
	if bt != nil {
		if bt.Kind != syntax.TypeName || len(bt.Args) != 0 {
			e := belayerr.TypeMismatch(site.Line, site.Col, bt.String(), "a declared body schema name", site.Line, site.Col)
			e.Hints = append([]string{
				"a route attaches one nominal body: `body NewClaim`",
				"declare it first: `body NewClaim { ... }`",
			}, e.Hints...)
			c.add(e)
		} else if td := c.types[bt.Name]; td == nil || !td.Body {
			e := belayerr.TypeMismatch(site.Line, site.Col, bt.String(), "a declared body schema", site.Line, site.Col)
			e.Hints = append([]string{
				"`" + bt.Name + "` is not a declared `body` schema",
				"declare it `body " + bt.Name + " { ... }`; a plain `type` record is a response shape, not a request shape",
			}, e.Hints...)
			c.add(e)
		}
		params = append(params, syntax.Param{Name: "body", Type: bt})
	}
	return params
}

// checkBodyDecl validates one nominal body schema: every field is
// JSON-representable and every string leaf is tainted. The schema itself is
// checked even when no route references it, so the taint rule cannot be dodged
// by declaring an unused body.
func (c *checker) checkBodyDecl(x *syntax.BodyDecl, site syntax.DeclSite) {
	if c == nil || x == nil {
		return
	}
	stack := map[string]bool{x.Name: true}
	for _, f := range x.Fields {
		if f.Key {
			c.add(belayerr.RowKey(site.Line, site.Col, "body", x.Name, f.Name,
				"the `key` marker is a rows-schema surface (the table's natural key); it has no meaning on a `body` field",
				"drop the marker — a request body has no natural key, the route's Principal is its identity"))
		}
		if f.Nullable {
			// The stray-`?` refusal (record-surface arc I4, §3.2): a body
			// field is always present in every request value — there is no
			// record-omission surface on the request side — so the marker is
			// refused, never silently ignored.
			c.add(belayerr.NullableMarker(site.Line, site.Col, "body", x.Name, f.Name))
		}
		if f.Name == "" || f.Type == nil {
			continue
		}
		c.validateBodyField(x.Name, f.Name, f.Type.String(), f.Taint, site, stack)
	}
}

// validateBodyField types one declared field. tainted carries the `taint`
// field modifier, which for a body string leaf is the same fact as spelling
// `Tainted<String>`: either way the field reads as tainted.
func (c *checker) validateBodyField(body, field, text string, tainted bool, site syntax.DeclSite, stack map[string]bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		c.add(belayerr.BodyFieldType(site.Line, site.Col, body, field, text, "the field has no declared type"))
		return
	}

	head, args := splitTypeApp(text)
	switch head {
	case "Tainted":
		parts := splitTypeArgs(args)
		if len(parts) != 1 || strings.TrimSpace(parts[0]) != "String" {
			c.add(belayerr.BodyFieldType(site.Line, site.Col, body, field, text,
				"only `Tainted<String>` carries a JSON string; other taint wrappers are not representable"))
			return
		}
		return
	case "List":
		parts := splitTypeArgs(args)
		if len(parts) != 1 || strings.TrimSpace(parts[0]) == "" {
			c.add(belayerr.BodyFieldType(site.Line, site.Col, body, field, text,
				"a list field is `List<E>` with exactly one element type"))
			return
		}
		elem := strings.TrimSpace(parts[0])
		elemHead, _ := splitTypeApp(elem)
		if elemHead == "List" {
			c.add(belayerr.BodyFieldType(site.Line, site.Col, body, field, text,
				"nested arrays are not part of v1; use a named body for structured elements"))
			return
		}
		c.validateBodyField(body, field, elem, false, site, stack)
		return
	case "String":
		if !tainted {
			c.add(belayerr.BodyFieldTaint(site.Line, site.Col, body, field))
		}
		return
	case "Int", "Bool":
		return
	case "Decimal":
		// TF-4b: a Decimal body field captures a JSON number exactly at its
		// declared scale. It is CLEAN (numbers are validated by conversion, the
		// Int precedent), so it carries no taint requirement. The scale must be
		// a non-negative integer.
		scale := strings.TrimSpace(args)
		if scale == "" || !isDecimalScaleDigits(scale) {
			c.add(belayerr.BodyFieldType(site.Line, site.Col, body, field, text,
				"a Decimal field is `Decimal<scale>` with a non-negative integer scale"))
			return
		}
		return
	}

	// A bare name is either a named body schema or something a request body
	// cannot carry. Applied non-body heads (Map, Principal, Session, a
	// capability) land here too and are refused with the same shape rule.
	if args != "" {
		c.add(belayerr.BodyFieldType(site.Line, site.Col, body, field, text,
			"only `List<...>`, `Tainted<String>`, `Int`, `Bool`, and named body references are representable"))
		return
	}
	td := c.types[head]
	if td == nil || !td.Body {
		c.add(belayerr.BodyFieldType(site.Line, site.Col, body, field, text,
			"`"+head+"` is not a declared body schema; declare it `body "+head+" { ... }` (a plain `type` record is not a request shape)"))
		return
	}
	if stack[head] {
		c.add(belayerr.BodyFieldType(site.Line, site.Col, body, field, text,
			"recursive body schema: a body may not contain itself, directly or through a named reference"))
		return
	}
	stack[head] = true
	for _, nf := range td.Fields {
		c.walkBodyRefs(body, nf.Type.Text, site, stack)
	}
	delete(stack, head)
}

// walkBodyRefs follows named body references for cycle detection only. Shape
// errors inside a referenced schema are reported at that schema's own
// declaration, so this walk adds no duplicate diagnostics.
func (c *checker) walkBodyRefs(body, text string, site syntax.DeclSite, stack map[string]bool) {
	text = strings.TrimSpace(text)
	head, args := splitTypeApp(text)
	switch head {
	case "String", "Int", "Bool":
		return
	case "List", "Tainted":
		for _, part := range splitTypeArgs(args) {
			c.walkBodyRefs(body, part, site, stack)
		}
		return
	}
	if args != "" {
		return
	}
	td := c.types[head]
	if td == nil || !td.Body {
		return
	}
	if stack[head] {
		c.add(belayerr.BodyFieldType(site.Line, site.Col, body, head, text,
			"recursive body schema: a body may not contain itself, directly or through a named reference"))
		return
	}
	stack[head] = true
	for _, nf := range td.Fields {
		c.walkBodyRefs(body, nf.Type.Text, site, stack)
	}
	delete(stack, head)
}

// isDecimalScaleDigits reports whether s is a non-empty run of decimal digits
// (a valid `Decimal<scale>` argument).
func isDecimalScaleDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}
