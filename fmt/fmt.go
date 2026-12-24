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
//
// The invariant is AST-deep, not textual. Three source features therefore do
// not survive formatting verbatim, and this is deliberate:
//
//   - comments are not AST nodes, so they are not emitted (a comment-preserving
//     formatter would need a separate trivia channel; v1 does not carry one);
//   - a duration literal (`3d`, `1w`) is sugar the lexer desugars to its
//     canonical Int millisecond count before the AST exists, so the formatter
//     can only render the Int (`259200000`). The suffix is not recoverable:
//     `3d`, `72h`, and `259200000` are the same AST literal;
//   - `when`/`else` and long parameter lists are re-laid-out by the canonical
//     rules above, and a one-line `when` may expand to several lines.
//
// In every case Parse(Format(Parse(x))) equals Parse(x): the program is
// preserved even when its spelling is not.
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
	if header := formatModuleHeader(f); header != "" {
		blocks = append(blocks, header)
	}
	if f.Rounding != "" {
		blocks = append(blocks, "rounding "+f.Rounding)
	}
	for _, d := range f.Decls {
		blocks = append(blocks, formatDecl(d))
	}
	if len(blocks) == 0 {
		return []byte{}
	}
	return []byte(strings.Join(blocks, "\n\n") + "\n")
}

// formatModuleHeader renders the M19 module header, its imports, and its pack
// admissions (PK-3) as one block. The expose list keeps authored order: growing
// the visibility of a module is an append, which is the free operation;
// reordering the list would turn growth into a review event it is not meant to
// be. Pack uses follow module uses so the header reads local namespaces first,
// then content-addressed ones.
func formatModuleHeader(f *syntax.File) string {
	var lines []string
	if f.Module != nil {
		lines = append(lines, "module "+f.Module.Name+" exposing ("+strings.Join(f.Module.Exposes, ", ")+")")
	}
	for _, u := range f.Uses {
		line := "use " + u.Name
		if u.Alias != "" {
			line += " as " + u.Alias
		}
		lines = append(lines, line)
	}
	for _, u := range f.UsePacks {
		lines = append(lines, "use pack "+u.Name+" as "+u.Alias)
	}
	return strings.Join(lines, "\n")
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
	case *syntax.RoleDecl:
		return formatRole(x)
	case *syntax.ScopeDecl:
		return formatScope(x)
	case *syntax.RowsDecl:
		return formatRowsDecl(x)
	case *syntax.BodyDecl:
		return formatBodyDecl(x)
	case *syntax.RunloopDecl:
		return formatRunloopDecl(x)
	case *syntax.TypeDecl:
		return formatTypeDecl(x)
	case *syntax.EnumDecl:
		return formatEnumDecl(x)
	case *syntax.InterfaceDecl:
		return formatInterfaceDecl(x)
	case *syntax.ImplDecl:
		return formatImplDecl(x)
	case *syntax.CapabilityDecl:
		return formatCapabilityDecl(x)
	case *syntax.WorldDecl:
		return formatWorldDecl(x)
	default:
		return ""
	}
}

func formatFn(d *syntax.FnDecl) string {
	lines := []string{"fn " + d.Name + syntax.TypeParamListCanonical(d.TypeParams) + "(" + formatParams(d.Params) + ") -> " + formatType(d.Return)}
	lines = append(lines, contractLines(d.Contracts)...)
	lines = append(lines, bodyLines(bodyText(d.Body, d.BodyParsed), 0)...)
	return strings.Join(lines, "\n")
}

func formatRoute(d *syntax.RouteDecl) string {
	head := "route " + d.Method + " " + d.Path
	if d.Public {
		head += " public"
	}
	if d.PublicWrite {
		head += " public_write"
	}
	if d.HasAlias {
		head += " as " + d.Alias
	}
	lines := []string{head, "  (" + formatParams(d.Params) + ")"}
	// The nominal `body NAME` clause binds a JSON request schema (T-1). It is
	// part of the checked surface, so it must survive formatting: dropping it
	// silently changes the route from a body route to a form route.
	if d.BodyType != nil {
		lines = append(lines, "  body "+formatType(d.BodyType))
	}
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

	ret := formatType(d.Return)
	if d.ResultBody != "" {
		ret = "body " + d.ResultBody
	}
	lines = append(lines, "  ("+formatParams(d.Params)+") -> "+ret)
	lines = append(lines, contractLines(d.Contracts)...)

	if len(d.AcceptedRisk) > 0 {
		risks := append([]string(nil), d.AcceptedRisk...)
		sort.Strings(risks)
		lines = append(lines, "  accepted_risk: "+strings.Join(risks, ", "))
	}
	// Pack-ization increment 2: the engine clause is part of the AUDITED
	// declaration (it participates in the content hash and selects the db
	// child). Dropping it in formatting silently retargets the foreign — a
	// postgres declaration would format back to the sqlite default — so the
	// clause survives, emitted after `accepted_risk:` (its parse position).
	// Without this case the pack-ization increment-7 fixtures failed the
	// round-trip pin in TestFormatAllTestdataFixtures.
	if d.Engine != "" {
		lines = append(lines, "  engine: "+d.Engine)
	}
	return strings.Join(lines, "\n")
}

func formatVerb(d *syntax.VerbDecl) string {
	lines := []string{"verb " + d.Name + syntax.TypeParamListCanonical(d.TypeParams) + "(" + formatParams(d.Params) + "):"}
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
		lines = append(lines, "  "+formatExpr(claim, 0))
	}
	return strings.Join(lines, "\n")
}

// formatRole renders a nominal role declaration. A role has no body, so the
// canonical form is one line.
func formatRole(d *syntax.RoleDecl) string {
	return "role " + d.Name
}

func formatScope(d *syntax.ScopeDecl) string {
	line := "scope " + d.Name + "(" + formatParam(d.Param) + ")"
	if d.For != "" {
		line += " for " + d.For
	}
	if d.Kind != "" {
		line += " kind " + d.Kind
	}
	return line
}

// formatRowsDecl renders the optional aggregate row schema: one field per line,
// in declaration order, exactly like a struct declaration. A key field keeps
// its `key` marker (record-surface arc I1) and a nullable field keeps its
// trailing `?` (record-surface arc I4) so the round-trip re-parses.
func formatRowsDecl(d *syntax.RowsDecl) string {
	lines := []string{"rows " + d.Name + " {"}
	for _, f := range d.Fields {
		line := "  "
		if f.Taint {
			line += "taint "
		}
		line += f.Name + ": " + formatType(f.Type)
		if f.Nullable {
			line += "?"
		}
		if f.Key {
			line += " key"
		}
		if f.Claim != nil {
			line += " where " + formatExpr(f.Claim, 0)
		}
		lines = append(lines, line)
	}
	lines = append(lines, "}")
	return strings.Join(lines, "\n")
}

// formatBodyDecl renders a nominal JSON request body schema: one field per
// line, in declaration order, exactly like a struct declaration. A tainted
// field keeps its `taint` marker and a field claim keeps its `where` clause.
// Without this case formatDecl fell through to `default: return ""`, silently
// dropping the schema (and leaving a route that references `body.X`
// unparseable). The round-trip pin in TestFormatAllTestdataFixtures catches
// that drift.
func formatBodyDecl(d *syntax.BodyDecl) string {
	lines := []string{"body " + d.Name + " {"}
	for _, f := range d.Fields {
		line := "  "
		if f.Taint {
			line += "taint "
		}
		line += f.Name + ": " + formatType(f.Type)
		if f.Nullable {
			line += "?"
		}
		if f.Key {
			line += " key"
		}
		if f.Claim != nil {
			line += " where " + formatExpr(f.Claim, 0)
		}
		lines = append(lines, line)
	}
	lines = append(lines, "}")
	return strings.Join(lines, "\n")
}

// formatRunloopDecl renders a runloop declaration: the fixed header clauses in
// canonical order, each on its own line, then the closed handler set with one
// arm per line in declaration order. The optional `invariant`, `ensures`, and
// `pin` clauses are emitted only when present; canonical order is invariant,
// ensures, pin, then with.
func formatRunloopDecl(d *syntax.RunloopDecl) string {
	lines := []string{"runloop " + d.Name}
	lines = append(lines, "  on inbox("+formatType(d.Inbox)+")")
	lines = append(lines, "  capacity "+strconv.Itoa(d.Capacity))
	lines = append(lines, "  drain at_most("+strconv.Itoa(d.Drain)+")")
	lines = append(lines, "  state "+formatType(d.State))
	lines = append(lines, "  init "+d.Init.Canonical())
	if d.Invariant != "" {
		lines = append(lines, "  invariant "+d.Invariant)
	}
	if d.Ensures != "" {
		lines = append(lines, "  ensures "+d.Ensures)
	}
	if d.Pin != "" {
		lines = append(lines, "  pin "+strconv.Quote(d.Pin))
	}
	grants := make([]string, len(d.Grants))
	for i, g := range d.Grants {
		grants[i] = g.Name + ": " + formatType(g.CapType)
	}
	if len(grants) > 0 {
		lines = append(lines, "  with "+strings.Join(grants, ", "))
	}
	lines = append(lines, "{")
	for _, arm := range d.Arms {
		lines = append(lines, "  when "+arm.Variant+
			"("+syntax.CanonicalArgs(arm.Bindings)+") -> "+
			arm.Handler+"("+syntax.CanonicalArgs(arm.Args)+")")
	}
	lines = append(lines, "}")
	return strings.Join(lines, "\n")
}

// formatTypeDecl renders a struct declaration: one field per line, in
// declaration order. A tainted field keeps its `taint` marker and a field
// claim keeps its `where` clause.
func formatTypeDecl(d *syntax.TypeDecl) string {
	lines := []string{"type " + d.Name + " {"}
	for _, f := range d.Fields {
		line := "  "
		if f.Taint {
			line += "taint "
		}
		line += f.Name + ": " + formatType(f.Type)
		if f.Nullable {
			line += "?"
		}
		if f.Key {
			line += " key"
		}
		if f.Claim != nil {
			line += " where " + formatExpr(f.Claim, 0)
		}
		lines = append(lines, line)
	}
	lines = append(lines, "}")
	return strings.Join(lines, "\n")
}

// formatEnumDecl renders an enum declaration: one case per line, in
// declaration order. A payload case keeps every declared payload, in order:
// `Judged(student: Int, skill: Int, ...)` is one case with six payloads, not a
// single first-payload case. CaseParams is the accessor so the formatter never
// silently drops payloads the parser accepted (the round-trip pin in
// TestFormatAllTestdataFixtures caught exactly that).
func formatEnumDecl(d *syntax.EnumDecl) string {
	head := "enum " + d.Name
	if len(d.TypeParams) > 0 {
		head += "<" + strings.Join(d.TypeParams, ", ") + ">"
	}
	lines := []string{head + " {"}
	for _, c := range d.Cases {
		line := "  " + c.Name
		if params := c.CaseParams(); len(params) > 0 {
			line += "(" + formatParams(params) + ")"
		}
		lines = append(lines, line)
	}
	lines = append(lines, "}")
	return strings.Join(lines, "\n")
}

// formatInterfaceDecl renders an interface: the `read` modifier and `extends`
// clause in canonical order, then one method signature per line followed by its
// contract lines. Method order is declaration order (the interface's own order
// is the reviewed surface).
func formatInterfaceDecl(d *syntax.InterfaceDecl) string {
	head := "interface " + d.Name
	if d.Read {
		head += " read"
	}
	if d.BindsIdentity {
		head += " binds_identity"
	}
	if len(d.Extends) > 0 {
		head += " extends " + strings.Join(d.Extends, ", ")
	}
	lines := []string{head + " {"}
	for _, m := range d.Methods {
		lines = append(lines, "  fn "+m.Name+"("+formatParams(m.Params)+") -> "+formatType(m.Return))
		lines = append(lines, indentLines(contractLines(m.Contracts), 2)...)
	}
	lines = append(lines, "}")
	return strings.Join(lines, "\n")
}

// formatImplDecl renders an explicit implementation: each method signature with
// its contracts and body, in declaration order.
func formatImplDecl(d *syntax.ImplDecl) string {
	lines := []string{"impl " + d.Interface + " for " + d.For + " {"}
	for _, m := range d.Methods {
		lines = append(lines, "  fn "+m.Name+"("+formatParams(m.Params)+") -> "+formatType(m.Return))
		lines = append(lines, indentLines(contractLines(m.Contracts), 2)...)
		lines = append(lines, bodyLines(bodyText(m.Body, m.BodyParsed), 2)...)
	}
	lines = append(lines, "}")
	return strings.Join(lines, "\n")
}

// formatCapabilityDecl renders a capability's interface set on one line.
func formatCapabilityDecl(d *syntax.CapabilityDecl) string {
	line := "capability " + d.Name + ": " + strings.Join(d.Interfaces, ", ")
	if d.BindsIdentity {
		line += " binds_identity"
	}
	if len(d.Hosts) > 0 {
		quoted := make([]string, len(d.Hosts))
		for i, h := range d.Hosts {
			quoted[i] = syntax.QuoteString(h)
		}
		line += " hosts [" + strings.Join(quoted, ", ") + "]"
	}
	if d.MaxResponseBytes > 0 {
		line += " max_response_bytes " + strconv.FormatInt(d.MaxResponseBytes, 10) +
			" connect_timeout_ms " + strconv.FormatInt(d.ConnectTimeoutMS, 10) +
			" total_timeout_ms " + strconv.FormatInt(d.TotalTimeoutMS, 10)
	}
	return line
}

// formatWorldDecl renders a named capability profile: entries sorted by their
// canonical line text. A world is a set, not a sequence, so sorting is the
// canonical order. M28b roots render as `fs_root: "path"` entries; TR-5 renders
// the operator-owned data tier as `deployment: local | ci | shared`; SE-1
// renders the provisioned secrets as `secrets: "name"` entries, each with the
// `as provided | as generated` kind hint when one was declared (an empty kind
// is the default provided hint and renders bare, so reformat is a fixed point
// for both the bare and the suffixed spellings).
func formatWorldDecl(d *syntax.WorldDecl) string {
	lines := []string{"world " + d.Name + " {"}
	entries := make([]string, 0, len(d.FSRoots)+len(d.Capabilities)+len(d.Secrets)+1)
	if strings.TrimSpace(d.Deployment) != "" {
		entries = append(entries, "  deployment: "+d.Deployment)
	}
	for _, r := range d.FSRoots {
		entries = append(entries, "  fs_root: "+syntax.QuoteString(r.Path))
	}
	for _, s := range d.Secrets {
		entry := "  secrets: " + syntax.QuoteString(s.Name)
		if s.Kind != "" {
			entry += " as " + s.Kind
		}
		entries = append(entries, entry)
	}
	for _, c := range d.Capabilities {
		entries = append(entries, "  capability "+c.Name+": "+strings.Join(c.Interfaces, ", "))
	}
	sort.Strings(entries)
	lines = append(lines, entries...)
	lines = append(lines, "}")
	return strings.Join(lines, "\n")
}

// indentLines prefixes every non-empty line with n spaces.
func indentLines(lines []string, n int) []string {
	pad := strings.Repeat(" ", n)
	out := make([]string, len(lines))
	for i, ln := range lines {
		if ln == "" {
			out[i] = ln
			continue
		}
		out[i] = pad + ln
	}
	return out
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
// the advisory deprecated markings, then ensures, each sorted by canonical
// rendering.
func contractLines(contracts []syntax.Contract) []string {
	requires := make([]string, 0, len(contracts))
	deprecated := make([]string, 0, len(contracts))
	ensures := make([]string, 0, len(contracts))
	for _, c := range contracts {
		line := c.Canonical()
		switch c.Kind {
		case syntax.ContractRequires:
			requires = append(requires, line)
		case syntax.ContractDeprecated:
			deprecated = append(deprecated, line)
		default:
			ensures = append(ensures, line)
		}
	}
	sort.Strings(requires)
	sort.Strings(deprecated)
	sort.Strings(ensures)
	out := make([]string, 0, len(contracts))
	for _, s := range requires {
		out = append(out, "  requires "+s)
	}
	for _, s := range deprecated {
		out = append(out, "  deprecated "+s)
	}
	for _, s := range ensures {
		out = append(out, "  ensures "+s)
	}
	return out
}

// bodyText chooses the canonical body text. When the body parsed cleanly, the
// parsed form renders canonically; a body containing comments keeps its
// stored text verbatim so comments survive. A body outside the grammar also
// keeps its stored canonical text. The two paths agree byte-for-byte whenever
// the parsed form is already canonical, so formatting stays a fixed point.
func bodyText(raw string, parsed *syntax.Body) string {
	if parsed == nil {
		return raw
	}
	rendered := syntax.RenderBody(parsed)
	if rendered == raw || syntax.HasBodyComment(raw) {
		return raw
	}
	return rendered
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
// formatExpr renders one law claim with the minimal parentheses the shared
// operator table requires. Claim connectors and term arithmetic use the same
// precedence table (syntax.BinaryOperators), so a widened claim formats like a
// body expression (M12).
func formatExpr(e syntax.Expr, minPrec int) string {
	switch x := e.(type) {
	case *syntax.BinaryExpr:
		spec, ok := syntax.LookupBinaryOp(x.Op)
		if !ok {
			// `in` is a claim-only operator at the comparison tier.
			spec = syntax.OpSpec{Op: x.Op, Prec: syntax.PrecCompare}
		}
		leftMin := spec.Prec
		rightMin := spec.Prec + 1
		if spec.RightAssoc {
			// A right-associative operator groups to the right, so a
			// same-precedence LEFT operand needs parentheses and a
			// same-precedence right operand does not.
			leftMin = spec.Prec + 1
			rightMin = spec.Prec
		}
		s := formatExpr(x.Left, leftMin) + " " + x.Op + " " + formatExpr(x.Right, rightMin)
		if spec.Prec < minPrec {
			return "(" + s + ")"
		}
		return s
	case *syntax.NegExpr:
		s := "-" + formatExpr(x.Operand, syntax.PrecUnary)
		if syntax.PrecUnary < minPrec {
			return "(" + s + ")"
		}
		return s
	case *syntax.NotExpr:
		s := "!" + formatExpr(x.Operand, syntax.PrecUnary)
		if syntax.PrecUnary < minPrec {
			return "(" + s + ")"
		}
		return s
	case *syntax.NameExpr:
		return x.Name
	case *syntax.LitExpr:
		if x.Kind == syntax.LitString {
			return syntax.QuoteString(x.Text)
		}
		return x.Text
	case *syntax.CallExpr:
		args := make([]string, len(x.Args))
		for i, a := range x.Args {
			args[i] = formatExpr(a, 0)
		}
		return x.Callee + "(" + strings.Join(args, ", ") + ")"
	default:
		return ""
	}
}
