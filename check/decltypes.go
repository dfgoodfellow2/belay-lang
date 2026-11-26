package check

import (
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// TypeDeclInfo is the checker's view of one user-defined type declaration
// (M14a). Structs expose Fields; enums expose Cases. The table is project-wide
// so a struct declared in one file constructs and types in every other file,
// exactly like a function.
type TypeDeclInfo struct {
	Name   string
	Kind   string // "struct" or "enum"
	Fields []FieldInfo
	Cases  []CaseInfo
	Line   int
	Col    int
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
type CaseInfo struct {
	Name        string
	PayloadName string
	PayloadType Type
	HasPayload  bool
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

// collectTypes indexes the type declarations in decls. The first declaration of
// a name wins; duplicate reporting is the project namespace pass's job (or, in
// a standalone check, CheckWithOptions reports the duplicates itself).
func collectTypes(decls []syntax.Decl) map[string]*TypeDeclInfo {
	out := make(map[string]*TypeDeclInfo)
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
		case *syntax.EnumDecl:
			if _, exists := out[x.Name]; exists {
				continue
			}
			info := &TypeDeclInfo{Name: x.Name, Kind: "enum"}
			for _, c := range x.Cases {
				ci := CaseInfo{Name: c.Name}
				if c.Payload != nil {
					ci.HasPayload = true
					ci.PayloadName = c.Payload.Name
					ci.PayloadType = FromSyntax(c.Payload.Type)
				}
				info.Cases = append(info.Cases, ci)
			}
			out[x.Name] = info
		}
	}
	return out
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
