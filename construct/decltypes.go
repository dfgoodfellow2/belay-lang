package construct

import (
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// TypeDeclInfo is the checker's view of one user-defined type declaration
// (M14a). Structs expose Fields; enums expose Cases. The table is project-wide
// so a struct declared in one file constructs and types in every other file,
// exactly like a function.
type TypeDeclInfo struct {
	Name       string
	Kind       string // "struct" or "enum"
	TypeParams []string
	Fields     []FieldInfo
	Cases      []CaseInfo
	// Body marks a nominal `body` schema (T-1). A body is a record for field
	// access, but only a body may be attached to a route and only a body is
	// held to the total taint rule.
	Body bool
	Line int
	Col  int
}

// FieldInfo is one declared struct field. Claim is nil when the field carries
// no `where` invariant. A Taint field's reads are typed Tainted<Type>.
type FieldInfo struct {
	Name  string
	Type  Type
	Taint bool
	Claim syntax.Expr
}

// ClaimText renders the field's invariant canonically ("" when absent).
func (f FieldInfo) ClaimText() string {
	if f.Claim == nil {
		return ""
	}
	return syntax.RenderClaim(f.Claim)
}

// CaseInfo is one enum alternative. HasPayload distinguishes `authed(p)` from
// `guest`; PayloadName is the binding name declared with the payload (the case
// body chooses its own binding name, which may differ).
//
// PayloadNames/PayloadTypes hold every payload in declaration order (T-2
// multi-payload cases). PayloadName/PayloadType stay as the first payload so
// single-payload checks are unchanged.
type CaseInfo struct {
	Name         string
	PayloadName  string
	PayloadType  Type
	PayloadNames []string
	PayloadTypes []Type
	HasPayload   bool
}

// Field returns the field named name, or nil.
func (d *TypeDeclInfo) Field(name string) *FieldInfo {
	if d == nil {
		return nil
	}
	for i := range d.Fields {
		if d.Fields[i].Name == name {
			return &d.Fields[i]
		}
	}
	return nil
}

// FieldNames returns the declared field names in declaration order.
func (d *TypeDeclInfo) FieldNames() []string {
	if d == nil {
		return nil
	}
	names := make([]string, len(d.Fields))
	for i, f := range d.Fields {
		names[i] = f.Name
	}
	return names
}

// Case returns the case named name, or nil.
func (d *TypeDeclInfo) Case(name string) *CaseInfo {
	if d == nil {
		return nil
	}
	for i := range d.Cases {
		if d.Cases[i].Name == name {
			return &d.Cases[i]
		}
	}
	return nil
}

// CaseNames returns the declared case names in declaration order.
func (d *TypeDeclInfo) CaseNames() []string {
	if d == nil {
		return nil
	}
	names := make([]string, len(d.Cases))
	for i, c := range d.Cases {
		names[i] = c.Name
	}
	return names
}

// collectTypes indexes the type declarations in decls. The Base enums (M16:
// Result, LookupError) are registered first and are reserved: a user
// declaration with a Base name never overrides them (reportReservedTypes
// reports the reuse as a diagnostic). The first declaration of any other name
// wins; duplicate reporting is the project namespace pass's job (or, in a
// standalone check, CheckWithOptions reports the duplicates itself).
func collectTypes(decls []syntax.Decl) map[string]*TypeDeclInfo {
	out := make(map[string]*TypeDeclInfo)
	for _, d := range syntax.BaseEnums() {
		out[d.Name] = enumInfo(d)
	}
	for _, d := range decls {
		switch x := d.(type) {
		case *syntax.TypeDecl:
			if _, exists := out[x.Name]; exists {
				continue
			}
			info := &TypeDeclInfo{Name: x.Name, Kind: "struct"}
			for _, f := range x.Fields {
				info.Fields = append(info.Fields, FieldInfo{
					Name:  f.Name,
					Type:  FromSyntax(f.Type),
					Taint: f.Taint,
					Claim: f.Claim,
				})
			}
			out[x.Name] = info
		case *syntax.BodyDecl:
			if _, exists := out[x.Name]; exists {
				continue
			}
			info := &TypeDeclInfo{Name: x.Name, Kind: "struct", Body: true}
			for _, f := range x.Fields {
				info.Fields = append(info.Fields, FieldInfo{
					Name:  f.Name,
					Type:  FromSyntax(f.Type),
					Taint: f.Taint,
					Claim: f.Claim,
				})
			}
			out[x.Name] = info
		case *syntax.EnumDecl:
			if _, exists := out[x.Name]; exists {
				continue
			}
			out[x.Name] = enumInfo(x)
		}
	}
	return out
}

// enumInfo converts one enum declaration, keeping its type parameters so
// payload types can be substituted at a use site.
func enumInfo(x *syntax.EnumDecl) *TypeDeclInfo {
	info := &TypeDeclInfo{Name: x.Name, Kind: "enum", TypeParams: append([]string(nil), x.TypeParams...)}
	for _, c := range x.Cases {
		ci := CaseInfo{Name: c.Name}
		for _, p := range c.CaseParams() {
			ci.HasPayload = true
			ci.PayloadNames = append(ci.PayloadNames, p.Name)
			ci.PayloadTypes = append(ci.PayloadTypes, FromSyntax(p.Type))
		}
		if ci.HasPayload {
			ci.PayloadName = ci.PayloadNames[0]
			ci.PayloadType = ci.PayloadTypes[0]
		}
		info.Cases = append(info.Cases, ci)
	}
	return info
}

// TypeArgs returns the canonical type arguments of a single application,
// `["Report", "AuthError"]` for `Result<Report, AuthError>`. A bare name or a
// union has no arguments.
func (t Type) TypeArgs() []string {
	if t.Unknown {
		return nil
	}
	alts := splitUnion(t.Text)
	if len(alts) != 1 {
		return nil
	}
	_, args := splitTypeApp(alts[0])
	if args == "" {
		return nil
	}
	parts := splitTypeArgs(args)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// PayloadType returns a case's payload type as seen by a value of type recv.
// For an enum with type parameters the receiver's arguments are substituted
// (`Result<Report, AuthError>.err` binds `reason: AuthError`); an enum without
// parameters returns its declared payload type unchanged.
func (d *TypeDeclInfo) PayloadType(caseName string, recv Type) Type {
	cs := d.Case(caseName)
	if cs == nil || !cs.HasPayload {
		return UnknownType()
	}
	if len(d.TypeParams) == 0 {
		return cs.PayloadType
	}
	args := recv.TypeArgs()
	if len(args) != len(d.TypeParams) {
		return UnknownType()
	}
	subs := make(map[string]string, len(args))
	for i, p := range d.TypeParams {
		subs[p] = args[i]
	}
	return Type{Text: substituteTypeParams(cs.PayloadType.Text, subs)}
}

// PayloadTypesFor returns every payload type of a case as seen by a value of
// type recv, substituting the enum's type parameters when present. It is the
// multi-payload companion to PayloadType; a nullary case returns nil.
func (d *TypeDeclInfo) PayloadTypesFor(caseName string, recv Type) []Type {
	cs := d.Case(caseName)
	if cs == nil || !cs.HasPayload {
		return nil
	}
	if len(d.TypeParams) == 0 {
		return append([]Type(nil), cs.PayloadTypes...)
	}
	args := recv.TypeArgs()
	if len(args) != len(d.TypeParams) {
		return nil
	}
	subs := make(map[string]string, len(args))
	for i, p := range d.TypeParams {
		subs[p] = args[i]
	}
	out := make([]Type, len(cs.PayloadTypes))
	for i, pt := range cs.PayloadTypes {
		out[i] = Type{Text: substituteTypeParams(pt.Text, subs)}
	}
	return out
}

// substituteTypeParams replaces whole identifier tokens that name a type
// parameter. Payload types are simple canonical renderings (`T`, `List<T>`),
// so a token scan is exact and avoids a second type parser.
func substituteTypeParams(text string, subs map[string]string) string {
	if len(subs) == 0 {
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		c := text[i]
		if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			j := i + 1
			for j < len(text) {
				d := text[j]
				if d == '_' || d >= 'a' && d <= 'z' || d >= 'A' && d <= 'Z' || d >= '0' && d <= '9' {
					j++
					continue
				}
				break
			}
			tok := text[i:j]
			if repl, ok := subs[tok]; ok {
				b.WriteString(repl)
			} else {
				b.WriteString(tok)
			}
			i = j
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

// mergeTypes adds every type in src to dst when dst does not already have the
// name. It is used to build the project-wide table in declaration order.
func mergeTypes(dst map[string]*TypeDeclInfo, src map[string]*TypeDeclInfo) {
	for name, info := range src {
		if _, exists := dst[name]; !exists {
			dst[name] = info
		}
	}
}

// typeHead returns the head of a canonical type rendering: `Account` from
// `Account`, and `SessionState` from a union or an application. It is the key
// for looking up whether a value's type names a declared struct or enum.
func typeHead(text string) string {
	text = strings.TrimSpace(text)
	if i := strings.IndexAny(text, "<([| "); i >= 0 {
		text = strings.TrimSpace(text[:i])
	}
	return text
}

// TypeHead returns the head of a declared type spelling (`List<Int>` -> `List`).
func TypeHead(text string) string { return typeHead(text) }

// CollectTypes indexes one file's type declarations.
func CollectTypes(decls []syntax.Decl) map[string]*TypeDeclInfo { return collectTypes(decls) }

// MergeTypes adds every type src does not already define.
func MergeTypes(dst, src map[string]*TypeDeclInfo) { mergeTypes(dst, src) }
