package check

import (
	"github.com/belay-lang/belay/construct"
	"github.com/belay-lang/belay/syntax"
)

// The CONSTRUCT layer owns the neutral program vocabulary. The checker keeps
// the established public names through aliases, so every existing caller and
// test reads the same type while construction itself happens in `construct`.
type (
	Type                = construct.Type
	TypeParam           = construct.TypeParam
	TypeDeclInfo        = construct.TypeDeclInfo
	FieldInfo           = construct.FieldInfo
	CaseInfo            = construct.CaseInfo
	Partition           = construct.Partition
	ScopeInfo           = construct.ScopeInfo
	RowsSchema          = construct.RowsSchema
	FuncSignature       = construct.FuncSignature
	ForeignSig          = construct.ForeignSig
	WorldCapabilityInfo = construct.WorldCapabilityInfo
	WorldInfo           = construct.WorldInfo
	WorldTable          = construct.WorldTable
	InterfaceInfo       = construct.InterfaceInfo
	ParamInfo           = construct.ParamInfo
	InterfaceMethodInfo = construct.InterfaceMethodInfo
	CapabilityInfo      = construct.CapabilityInfo
	AuthorityTable      = construct.AuthorityTable
	FnLike              = construct.FnLike

	FlowKind = construct.FlowKind
)

const (
	FlowOK       = construct.FlowOK
	FlowTainted  = construct.FlowTainted
	FlowMismatch = construct.FlowMismatch
	FlowLeak     = construct.FlowLeak
)

func typeHead(text string) string { return construct.TypeHead(text) }

func splitTypeArgs(s string) []string { return construct.SplitTypeArgs(s) }

func substituteTypeVars(text string, bindings map[string]string) string {
	return construct.SubstituteTypeVars(text, bindings)
}

func matchTypeVars(pattern, concrete string, tvars map[string]bool, bindings map[string]string) bool {
	return construct.MatchTypeVars(pattern, concrete, tvars, bindings)
}

func splitTypeApp(s string) (head, args string) { return construct.SplitTypeApp(s) }

func splitUnion(s string) []string { return construct.SplitUnion(s) }

func collectTypes(decls []syntax.Decl) map[string]*TypeDeclInfo {
	return construct.CollectTypes(decls)
}

func mergeTypes(dst, src map[string]*TypeDeclInfo) { construct.MergeTypes(dst, src) }

func TaintOf(t Type) Type { return construct.TaintOf(t) }

func Flow(got, want Type) FlowKind { return construct.Flow(got, want) }

func Comparable(a, b Type) bool { return construct.Comparable(a, b) }

func foreignSigOf(d *syntax.ForeignDecl) ForeignSig { return construct.ForeignSigOf(d) }

func buildSignatures(src []byte, f *syntax.File) map[string]*FuncSignature {
	return construct.BuildSignatures(src, f)
}

func foreignSignatures(f *syntax.File) map[string]ForeignSig {
	return construct.ForeignSignatures(f)
}

func collectScopes(decls []syntax.Decl) map[string]*ScopeInfo {
	return construct.CollectScopes(decls)
}

func mergeScopes(dst, other map[string]*ScopeInfo) { construct.MergeScopes(dst, other) }

func collectRowsSchemas(decls []syntax.Decl) map[string]*RowsSchema {
	return construct.CollectRowsSchemas(decls)
}

func mergeRowsSchemas(dst, other map[string]*RowsSchema) {
	construct.MergeRowsSchemas(dst, other)
}

func buildRoleScope(scopes map[string]*ScopeInfo) map[string]string {
	return construct.BuildRoleScope(scopes)
}

func buildRoleKind(scopes map[string]*ScopeInfo) map[string]string {
	return construct.BuildRoleKind(scopes)
}

func collectPartitions(decls []syntax.Decl) map[string]*Partition {
	return construct.CollectPartitions(decls)
}

func collectRoles(decls []syntax.Decl) map[string]bool { return construct.CollectRoles(decls) }

func mergeRoles(dst, other map[string]bool) { construct.MergeRoles(dst, other) }

func collectVerbParams(decls []syntax.Decl) map[string][]string {
	return construct.CollectVerbParams(decls)
}

func newAuthorityTable() *AuthorityTable { return construct.NewAuthorityTable() }

func authorityFor(decls []syntax.Decl, sites []syntax.DeclSite) *AuthorityTable {
	return construct.AuthorityFor(decls, sites)
}

func mergeAuthority(dst, other *AuthorityTable) { construct.MergeAuthority(dst, other) }

func newWorldTable() *WorldTable { return construct.NewWorldTable() }

func worldsFor(decls []syntax.Decl, sites []syntax.DeclSite) *WorldTable {
	return construct.WorldsFor(decls, sites)
}

func mergeWorlds(dst, other *WorldTable) { construct.MergeWorlds(dst, other) }

func ParamType(name string, bounds []string) Type { return construct.ParamType(name, bounds) }

func UnknownType() Type { return construct.UnknownType() }

func IntType() Type { return construct.IntType() }

func BoolType() Type { return construct.BoolType() }

func StringType() Type { return construct.StringType() }

func UnitType() Type { return construct.UnitType() }

func ListType(elem Type) Type { return construct.ListType(elem) }

func ResultType(ok, err Type) Type { return construct.ResultType(ok, err) }

func LookupErrorType() Type { return construct.LookupErrorType() }

func MapType(key, val Type) Type { return construct.MapType(key, val) }

func ChanType(elem Type) Type { return construct.ChanType(elem) }

func TaskType() Type { return construct.TaskType() }

func TaskStatusType() Type { return construct.TaskStatusType() }

func FromSyntax(t *syntax.Type) Type { return construct.FromSyntax(t) }

func Unify(got, want Type) bool { return construct.Unify(got, want) }

func CapabilityCompatible(actual, required Type) bool {
	return construct.CapabilityCompatible(actual, required)
}

func ReadOnlyCapability(t Type) bool { return construct.ReadOnlyCapability(t) }

const (
	taintHead     = "Tainted"
	validatedHead = "Validated"

	// secretHead mirrors construct's private wrapper-head constant so the
	// checker's carrier walks can name the same wrapper without a second
	// spelling drifting apart.
	secretHead = "Secret"
)

func CleanFlow(got, want Type) FlowKind { return construct.CleanFlow(got, want) }
