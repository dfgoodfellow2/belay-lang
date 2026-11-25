// Package fmt implements Belay's canonical formatter.
//
// There is exactly one formatted form. The formatter fixes:
//
//   - two-space indentation;
//   - one contract line per claim, `requires` before `ensures`, alphabetical
//     within each section;
//   - one law claim per line, claim order preserved (implication order matters);
//   - sorted verb constituents, bounds, and accepted risks;
//   - signature, route, foreign, verb, law, and scope layouts as below;
//   - a single trailing newline.
//
// Round-trip invariant: Format(Parse(x)) is a fixed point.
package fmt

import (
	"sort"
	"strconv"
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// Format renders a parsed file in canonical form.
func Format(f *syntax.File) []byte {
	var blocks []string
	if f.Registry != nil {
		blocks = append(blocks, "registry "+f.Registry.Name+" "+f.Registry.Version)
	}
	for _, d := range f.Decls {
		blocks = append(blocks, formatDecl(d))
	}
	if len(blocks) == 0 {
		return []byte{}
	}
	return []byte(strings.Join(blocks, "\n\n") + "\n")
}

// FormatSource parses src and returns its canonical bytes. Parse errors are
// returned unchanged so callers see the same structured diagnostic.
func FormatSource(filename string, src []byte) ([]byte, error) {
	f, err := syntax.Parse(filename, src)
	if err != nil {
		return nil, err
	}
	return Format(f), nil
}

func formatDecl(d syntax.Decl) string {
	switch x := d.(type) {
	case *syntax.FnDecl:
		return formatFn(x)
	case *syntax.RouteDecl:
		return formatRoute(x)
	case *syntax.ForeignDecl:
		return formatForeign(x)
	case *syntax.VerbDecl:
		return formatVerb(x)
	case *syntax.LawDecl:
		return formatLaw(x)
	case *syntax.ScopeDecl:
		return formatScope(x)
	default:
		return ""
	}
}

func formatFn(d *syntax.FnDecl) string {
	lines := []string{"fn " + d.Name + "(" + formatParams(d.Params) + ") -> " + formatType(d.Return)}
	lines = append(lines, contractLines(d.Contracts)...)
	lines = append(lines, bodyLines(bodyText(d.Body, d.BodyParsed), 0)...)
	return strings.Join(lines, "\n")
}

func formatRoute(d *syntax.RouteDecl) string {
	head := "route " + d.Method + " " + d.Path
	if d.HasAlias {
		head += " as " + d.Alias
	}
	lines := []string{head, "  (" + formatParams(d.Params) + ")"}
	if d.Return != nil {
		lines = append(lines, "  -> "+formatType(d.Return))
	}
	lines = append(lines, contractLines(d.Contracts)...)
	lines = append(lines, bodyLines(bodyText(d.Body, d.BodyParsed), 0)...)
	return strings.Join(lines, "\n")
}

func formatForeign(d *syntax.ForeignDecl) string {
	head := "foreign "
	if d.Trusted {
		head += "trusted "
	}
	head += d.Name
	lines := []string{head}

	if len(d.Bounds) > 0 {
		bounds := make([]string, len(d.Bounds))
		for i, b := range d.Bounds {
			bounds[i] = b.Canonical()
		}
		sort.Strings(bounds)
		lines = append(lines, "  bounds "+strings.Join(bounds, ", "))
	}

	lines = append(lines, "  ("+formatParams(d.Params)+") -> "+formatType(d.Return))

	if len(d.AcceptedRisk) > 0 {
		risks := append([]string(nil), d.AcceptedRisk...)
		sort.Strings(risks)
		lines = append(lines, "  accepted_risk: "+strings.Join(risks, ", "))
	}
	return strings.Join(lines, "\n")
}

func formatVerb(d *syntax.VerbDecl) string {
	lines := []string{"verb " + d.Name + "(" + formatParams(d.Params) + "):"}
	ensures := make([]string, len(d.Ensures))
	for i, e := range d.Ensures {
		ensures[i] = e.Canonical()
	}
	sort.Strings(ensures)
	for _, e := range ensures {
		lines = append(lines, "  ensures "+e)
	}
	return strings.Join(lines, "\n")
}

func formatLaw(d *syntax.LawDecl) string {
	lines := []string{"law " + d.Name + ":"}
	for _, q := range d.For {
		lines = append(lines, "  for "+q.Name+": "+formatType(q.Type))
	}
	for _, claim := range d.Claims {
		lines = append(lines, "  "+formatExpr(claim, 0, false))
	}
	return strings.Join(lines, "\n")
}

func formatScope(d *syntax.ScopeDecl) string {
	return "scope " + d.Name + "(" + formatParam(d.Param) + ")"
}

func formatParams(params []syntax.Param) string {
	parts := make([]string, len(params))
	for i, p := range params {
		parts[i] = formatParam(p)
	}
	return strings.Join(parts, ", ")
}

func formatParam(p syntax.Param) string {
	return p.Name + ": " + formatType(p.Type)
}

func formatType(t *syntax.Type) string {
	if t == nil {
		return ""
	}
	return t.String()
}

// contractLines emits canonical contract lines: requires section first, then
// ensures, each sorted by canonical rendering.
func contractLines(contracts []syntax.Contract) []string {
	requires := make([]string, 0, len(contracts))
	ensures := make([]string, 0, len(contracts))
	for _, c := range contracts {
		line := c.Verb.Canonical()
		if c.Kind == syntax.ContractRequires {
			requires = append(requires, line)
		} else {
			ensures = append(ensures, line)
		}
	}
	sort.Strings(requires)
	sort.Strings(ensures)
	out := make([]string, 0, len(contracts))
	for _, s := range requires {
		out = append(out, "  requires "+s)
	}
	for _, s := range ensures {
		out = append(out, "  ensures "+s)
	}
	return out
}

// bodyText chooses the canonical body text. When the body parsed cleanly and
// the parsed form renders back to exactly the stored canonical text, the
// rendering from the parsed form is used; otherwise (comments, redundant
// grouping, or syntax outside the body grammar) the stored canonical text is
// used verbatim. The two paths agree byte-for-byte whenever the parsed form is
// lossless, so formatting stays a fixed point.
func bodyText(raw string, parsed *syntax.Body) string {
	if parsed == nil {
		return raw
	}
	if rendered := syntax.RenderBody(parsed); rendered == raw {
		return rendered
	}
	return raw
}

// bodyLines renders a canonical body at the given indentation. An empty body
// collapses to `{}`.
func bodyLines(body string, indent int) []string {
	pad := strings.Repeat(" ", indent)
	if body == "" {
		return []string{pad + "{}"}
	}
	lines := []string{pad + "{"}
	for _, ln := range strings.Split(body, "\n") {
		if ln == "" {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, strings.Repeat(" ", indent+2)+ln)
	}
	lines = append(lines, pad+"}")
	return lines
}

// formatExpr renders a claim with minimal parentheses, preserving the parsed
// grouping. Precedence: implies < or < and < comparison < atom.
func formatExpr(e syntax.Expr, parentPrec int, right bool) string {
	switch x := e.(type) {
	case *syntax.BinaryExpr:
		p := exprPrec(x)
		s := formatExpr(x.Left, p, false) + " " + x.Op + " " + formatExpr(x.Right, p, true)
		if p < parentPrec || (p == parentPrec && right) {
			return "(" + s + ")"
		}
		return s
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
			args[i] = formatExpr(a, 0, false)
		}
		return x.Callee + "(" + strings.Join(args, ", ") + ")"
	default:
		return ""
	}
}

func exprPrec(e syntax.Expr) int {
	b, ok := e.(*syntax.BinaryExpr)
	if !ok {
		return 5
	}
	switch b.Op {
	case "implies":
		return 1
	case "or":
		return 2
	case "and":
		return 3
	default:
		return 4
	}
}
