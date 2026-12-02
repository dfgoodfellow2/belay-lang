package construct

import (
	"sort"

	"github.com/belay-lang/belay/syntax"
)

// This file implements the M36b scoped-authority surface:
//
//   - the role -> scope map built from `scope Name(key: T) for Role`;
//   - sealed-argument validation for DbScope/Session/Principal;
//   - structural typing of `db.scoped(p)` and the `_for` verbs;
//   - the scope receiver's own verbs;
//   - R5 (no unscoped row verb with a Principal) and R6 (no widening/escape).
//
// The design's division is preserved: the language owns the nominal scope and
// the role mapping; the provider owns the predicate. The checker never invents
// a filter — it only makes the unfiltered call inexpressible.

// ScopeInfo is the checker's view of one scope declaration.
type ScopeInfo struct {
	Name string
	// Key is the scope's key type. A scoped row verb takes exactly this key;
	// the request's id is only a key within the scope, never an owner id.
	Key Type
	// Role is the declared role this scope serves ("" for a legacy contract
	// scope, which is not derivable from a Principal).
	Role      string
	Line, Col int
}

// collectScopes indexes the scope declarations in one file. Declaration order
// is preserved for duplicate diagnostics; the map is keyed by name.
func collectScopes(decls []syntax.Decl) map[string]*ScopeInfo {
	out := make(map[string]*ScopeInfo)
	for _, d := range decls {
		x, ok := d.(*syntax.ScopeDecl)
		if !ok {
			continue
		}
		if _, exists := out[x.Name]; exists {
			continue
		}
		out[x.Name] = &ScopeInfo{
			Name: x.Name,
			Key:  FromSyntax(x.Param.Type),
			Role: x.For,
		}
	}
	return out
}

// mergeScopes adds every scope other does not already define.
func mergeScopes(dst, other map[string]*ScopeInfo) {
	for name, info := range other {
		if _, exists := dst[name]; !exists {
			dst[name] = info
		}
	}
}

// RowsSchema is the checker's view of an optional `rows NAME { ... }`
// declaration (IT-3 phase 2). Fields maps each declared field name to its
// canonical type; Order preserves declaration order for diagnostics. At most
// one schema is used per program: collectRowsSchema and mergeRowsSchema pick
// the lexicographically smallest name deterministically, so two files that
// declare different schemas do not make the check nondeterministic.
type RowsSchema struct {
	Name   string
	Fields map[string]Type
	Order  []string
}

// collectRowsSchema indexes this file's rows declaration, if any. A nil result
// means no schema is declared and aggregate field references stay dynamic.
func collectRowsSchema(decls []syntax.Decl) *RowsSchema {
	var out *RowsSchema
	for _, d := range decls {
		x, ok := d.(*syntax.RowsDecl)
		if !ok {
			continue
		}
		if out != nil && out.Name <= x.Name {
			continue
		}
		fields := make(map[string]Type, len(x.Fields))
		order := make([]string, 0, len(x.Fields))
		for _, f := range x.Fields {
			fields[f.Name] = FromSyntax(f.Type)
			order = append(order, f.Name)
		}
		out = &RowsSchema{Name: x.Name, Fields: fields, Order: order}
	}
	return out
}

// mergeRowsSchema merges another file's schema into dst, keeping the
// lexicographically smallest name so the project-wide choice is deterministic.
func mergeRowsSchema(dst, other *RowsSchema) *RowsSchema {
	if other == nil {
		return dst
	}
	if dst == nil || other.Name < dst.Name {
		return other
	}
	return dst
}

// buildRoleScope derives the role -> scope map. A role has at most one scope in
// M36; a duplicate is a declaration defect reported by checkScopeDecls and the
// lexicographically first name wins here, deterministically.
func buildRoleScope(scopes map[string]*ScopeInfo) map[string]string {
	names := make([]string, 0, len(scopes))
	for name := range scopes {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make(map[string]string)
	for _, name := range names {
		info := scopes[name]
		if info == nil || info.Role == "" {
			continue
		}
		if _, exists := out[info.Role]; !exists {
			out[info.Role] = info.Name
		}
	}
	return out
}

// CollectScopes indexes one file's scope declarations.
func CollectScopes(decls []syntax.Decl) map[string]*ScopeInfo { return collectScopes(decls) }

// MergeScopes adds every scope other does not already define.
func MergeScopes(dst, other map[string]*ScopeInfo) { mergeScopes(dst, other) }

// CollectRowsSchema indexes one file's optional rows declaration.
func CollectRowsSchema(decls []syntax.Decl) *RowsSchema { return collectRowsSchema(decls) }

// MergeRowsSchema merges two schemas deterministically.
func MergeRowsSchema(dst, other *RowsSchema) *RowsSchema { return mergeRowsSchema(dst, other) }

// BuildRoleScope derives the role -> scope map.
func BuildRoleScope(scopes map[string]*ScopeInfo) map[string]string { return buildRoleScope(scopes) }
