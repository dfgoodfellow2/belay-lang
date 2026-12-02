package interp

import (
	"strconv"

	"github.com/belay-lang/belay/syntax"
)

// TypeInfo is the interpreter's runtime view of one user-defined type (M14b):
// a struct's declared fields (in declaration order, with their claims) or an
// enum's cases. The interpreter needs the field order for canonical rendering
// and the claim expressions for the runtime fallback guards.
type TypeInfo struct {
	Name   string
	Enum   bool
	Fields []FieldInfo
	Cases  []CaseInfo
}

// FieldInfo is one struct field. Claim is nil when the field carries no
// invariant. Taint is static-only: runtime values are untagged.
type FieldInfo struct {
	Name      string
	Taint     bool
	Claim     syntax.Expr
	ClaimText string
}

// CaseInfo is one enum case. HasPayload distinguishes `authed(p)` from
// `guest`. PayloadNames lists every payload in declaration order; PayloadName is
// the first, kept for single-payload consumers. PayloadTypes is aligned with
// PayloadNames and carries the declared payload syntax types (IT5-2b), so a
// runloop inbox arm can bind its payload by the declaration's own shape.
type CaseInfo struct {
	Name         string
	HasPayload   bool
	PayloadName  string
	PayloadNames []string
	PayloadTypes []*syntax.Type
}

// Field returns the field named name, or nil.
func (t *TypeInfo) Field(name string) *FieldInfo {
	if t == nil {
		return nil
	}
	for i := range t.Fields {
		if t.Fields[i].Name == name {
			return &t.Fields[i]
		}
	}
	return nil
}

// Case returns the case named name, or nil.
func (t *TypeInfo) Case(name string) *CaseInfo {
	if t == nil {
		return nil
	}
	for i := range t.Cases {
		if t.Cases[i].Name == name {
			return &t.Cases[i]
		}
	}
	return nil
}

// FieldObligation is one required runtime field-claim check, converted from
// the checker's INFO `field_checks` record. A construction or update site
// inserts a guard exactly when its (function, type, field, line, col) matches
// an obligation here; a statically proven claim has no obligation, so no
// runtime check is inserted.
type FieldObligation struct {
	Function     string
	Construction string
	Field        string
	Claim        string
	Line         int
	Col          int
}

// buildTypeInfo indexes type declarations for the interpreter. The Base enums
// (M16: Result, LookupError) are registered first so enum dispatch over a
// Result and construction of Result/LookupError values work without a program
// declaration. Body schemas (T-1) are records too, so a body value renders and
// supports field selection through the same table.
func buildTypeInfo(decls []syntax.Decl) map[string]*TypeInfo {
	out := make(map[string]*TypeInfo)
	for _, d := range syntax.BaseEnums() {
		out[d.Name] = enumTypeInfo(d)
	}
	for _, d := range decls {
		switch x := d.(type) {
		case *syntax.TypeDecl:
			if _, exists := out[x.Name]; exists {
				continue
			}
			ti := &TypeInfo{Name: x.Name}
			for _, f := range x.Fields {
				fi := FieldInfo{Name: f.Name, Taint: f.Taint, Claim: f.Claim}
				if f.Claim != nil {
					fi.ClaimText = syntax.RenderClaim(f.Claim)
				}
				ti.Fields = append(ti.Fields, fi)
			}
			out[x.Name] = ti
		case *syntax.BodyDecl:
			if _, exists := out[x.Name]; exists {
				continue
			}
			ti := &TypeInfo{Name: x.Name}
			for _, f := range x.Fields {
				fi := FieldInfo{Name: f.Name, Taint: f.Taint, Claim: f.Claim}
				if f.Claim != nil {
					fi.ClaimText = syntax.RenderClaim(f.Claim)
				}
				ti.Fields = append(ti.Fields, fi)
			}
			out[x.Name] = ti
		case *syntax.EnumDecl:
			if _, exists := out[x.Name]; exists {
				continue
			}
			out[x.Name] = enumTypeInfo(x)
		}
	}
	return out
}

// enumTypeInfo converts one enum declaration for the runtime.
func enumTypeInfo(x *syntax.EnumDecl) *TypeInfo {
	ti := &TypeInfo{Name: x.Name, Enum: true}
	for _, c := range x.Cases {
		ci := CaseInfo{Name: c.Name}
		for _, p := range c.CaseParams() {
			ci.HasPayload = true
			ci.PayloadNames = append(ci.PayloadNames, p.Name)
			ci.PayloadTypes = append(ci.PayloadTypes, p.Type)
		}
		if ci.HasPayload {
			ci.PayloadName = ci.PayloadNames[0]
		}
		ti.Cases = append(ti.Cases, ci)
	}
	return ti
}

// SetFieldObligations installs the checker's runtime-check set. A nil set is
// only for direct interpreter use where no checker summary exists; in that
// case every claim-bearing construction checks at runtime. An empty, non-nil
// set (M34) is authoritative: the checker decided this program needs no
// guards, so the interpreter inserts none. Callers that have a checker result
// must pass a materialized slice (possibly empty), never nil.
func (p *Program) SetFieldObligations(obs []FieldObligation) {
	p.FieldObligations = make(map[string]bool, len(obs))
	for _, o := range obs {
		p.FieldObligations[obligationKey(o.Function, o.Construction, o.Field, o.Line, o.Col)] = true
	}
}

func obligationKey(fn, typ, field string, line, col int) string {
	return fn + "|" + typ + "|" + field + "|" + strconv.Itoa(line) + "|" + strconv.Itoa(col)
}

// buildBodySchemas indexes the nominal body declarations a route may attach.
// It is a separate table from TypeInfo because binding walks the declared
// syntax types (including wrappers and list arguments), not the render view.
func buildBodySchemas(decls []syntax.Decl) map[string]*syntax.BodyDecl {
	out := make(map[string]*syntax.BodyDecl)
	for _, d := range decls {
		if b, ok := d.(*syntax.BodyDecl); ok {
			if _, exists := out[b.Name]; !exists {
				out[b.Name] = b
			}
		}
	}
	return out
}
