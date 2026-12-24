package construct

import (
	"sort"
	"strings"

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
	// KeyName is the declared key parameter's name, so a repair hint can
	// render the scope's own signature (`scope X(id: Int) for R kind ...`).
	KeyName string
	// Role is the declared role this scope serves ("" for a legacy contract
	// scope, which is not derivable from a Principal).
	// Kind is the declared tenancy kind token on the role→scope edge
	// (tenancy RFC ruling Q1, I2): owner/org/admin, or "" when the scope
	// carries no `kind` clause (the legacy name-derived mapping applies on
	// the demo vocabulary; I3's honest-role refusal refuses an unbound role
	// the moment the program reaches a db surface).
	Role      string
	Kind      string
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
			Name:    x.Name,
			Key:     FromSyntax(x.Param.Type),
			KeyName: x.Param.Name,
			Role:    x.For,
			Kind:    x.Kind,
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

// RowsSchema is the checker's view of one `rows NAME { ... }` declaration
// (storage-generalization §3.1: a rows schema IS a table declaration). Fields
// maps each declared field name to its canonical type; Order preserves
// declaration order for diagnostics. A program declares any number of
// schemas — collectRowsSchemas and mergeRowsSchemas build a map keyed by the
// declared name with NO name pick, so `rows Notes` and `rows Salaries` are
// two real tables in one program.
//
// Table is the table selector the wire requests carry: the schema's name
// lowercased (`rows Notes` → `notes`). There is no decl-level alias surface
// (§8.2's ruling: composition is functions, not aliases), so the lowering is
// the whole story.
//
// Secrecy and Queryable carry the §11-pinned reserved flags on a field:
// Secrecy marks a field the sealed-at-rest layer envelopes individually (the
// `Secret<String>` field layer, the arc's I7), and Queryable marks a field a
// future field-query may filter on (§10: defaults never expose). Neither flag
// has a source spelling yet; the maps exist so the construct table is the one
// place the flags live when the syntax lands.
//
// Nullable carries the record-surface arc's nullable flag (I4, keyed by field
// name like the other flags): a field whose rows-schema declaration carries
// the trailing `?`. A nullable field is OPTIONAL in the record literal — its
// omission is legal and the wire omits the key (§3.3/§3.4) — and its type in
// Fields is the declared inner type, never a widened `Type?`: absence is not
// a value (the three-valued trap is structurally avoided).
type RowsSchema struct {
	Name   string
	Table  string
	Fields map[string]Type
	Order  []string
	// KeyFields is the natural-key surface (record-surface arc I1): the
	// schema's `key`-marked field names, in declaration order. Composite-ready
	// from day one (the metadata carries the slice; single = length 1), so a
	// later composite key is a validation relaxation, not a plumbing change.
	// A keyless schema carries nil.
	KeyFields []string
	Secrecy   map[string]bool
	Queryable map[string]bool
	Nullable  map[string]bool
}

// reservedTenancyColumns is the auto-injected set (ruling 2): every declared
// table carries id/owner/org/created_at structurally, so an app-declared
// field or schema with one of these names is E_ROW_RESERVED.
var reservedTenancyColumns = []string{"id", "owner", "org", "created_at"}

// ReservedTenancyColumn reports whether name is one of the auto-injected
// tenancy columns. The compare is on the lowercased name because a table's
// name IS its schema's name lowercased: `rows Id` selects the `id` column the
// same way `rows Notes` selects `notes`.
func ReservedTenancyColumn(name string) bool {
	lower := strings.ToLower(name)
	for _, r := range reservedTenancyColumns {
		if lower == r {
			return true
		}
	}
	return false
}

// collectRowsSchemas indexes this file's rows declarations into a map keyed by
// the declared name. The first declaration of a name wins; within one file a
// duplicate is a declaration defect the checker reports (E_COLLISION), so the
// pick only matters across files, where the house rule is "first wins".
// Collecting is diagnosis-free by construction.
func collectRowsSchemas(decls []syntax.Decl) map[string]*RowsSchema {
	out := make(map[string]*RowsSchema)
	for _, d := range decls {
		x, ok := d.(*syntax.RowsDecl)
		if !ok {
			continue
		}
		if _, exists := out[x.Name]; exists {
			continue
		}
		fields := make(map[string]Type, len(x.Fields))
		order := make([]string, 0, len(x.Fields))
		secrecy := map[string]bool{}
		nullable := map[string]bool{}
		var keys []string
		for _, f := range x.Fields {
			t := FromSyntax(f.Type)
			fields[f.Name] = t
			order = append(order, f.Name)
			// The natural-key surface (record-surface arc I1): a `key`-marked
			// field's name joins KeyFields in declaration order. The marker's
			// validity (one key per schema, never Secret, never outside a rows
			// schema) is the checker's judgment, not the construct's — the
			// collect stays diagnosis-free by construction.
			if f.Key {
				keys = append(keys, f.Name)
			}
			// The nullable surface (record-surface arc I4, §3.2): a `?`-marked
			// field's name joins Nullable. The marker's validity (never on a
			// key — the identity cannot be absent; never outside a rows
			// schema) is the checker's judgment; the collect stays
			// diagnosis-free by construction.
			if f.Nullable {
				nullable[f.Name] = true
			}
			// The Secrecy flag is the §9.2.3 field class, decided by the TYPE
			// (never the name): a field declared `Secret<String>` is a Secret
			// field the sealed-at-rest layer envelopes individually. The inner
			// must be exactly `String` — the sealed-at-rest layer seals the
			// tagged wire value, and only the `s` tag's string payload has a
			// defined envelope shape today.
			if inner, ok := t.SecretInner(); ok && t.IsSecret() && inner.Text == "String" {
				secrecy[f.Name] = true
			}
		}
		out[x.Name] = &RowsSchema{
			Name:      x.Name,
			Table:     strings.ToLower(x.Name),
			Fields:    fields,
			Order:     order,
			KeyFields: keys,
			Secrecy:   secrecy,
			Queryable: map[string]bool{},
			Nullable:  nullable,
		}
	}
	return out
}

// mergeRowsSchemas adds every schema other does not already define: the map
// is keyed by the declared name and the first declaration of a name wins.
func mergeRowsSchemas(dst, other map[string]*RowsSchema) {
	for name, schema := range other {
		if _, exists := dst[name]; !exists {
			dst[name] = schema
		}
	}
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

// CollectRowsSchemas indexes one file's rows declarations into a map keyed by
// the declared name.
func CollectRowsSchemas(decls []syntax.Decl) map[string]*RowsSchema { return collectRowsSchemas(decls) }

// MergeRowsSchemas adds every schema other does not already define.
func MergeRowsSchemas(dst, other map[string]*RowsSchema) { mergeRowsSchemas(dst, other) }

// BuildRoleKind derives the role -> declared-kind map.
func BuildRoleKind(scopes map[string]*ScopeInfo) map[string]string { return buildRoleKind(scopes) }

// BuildRoleScope derives the role -> scope map.
func BuildRoleScope(scopes map[string]*ScopeInfo) map[string]string { return buildRoleScope(scopes) }

// buildRoleKind derives the role -> declared-kind map (tenancy RFC ruling Q2,
// I2: the binding derives from the program's declared ScopeDecls — no second
// source of truth). Same discipline as buildRoleScope: a duplicate role is a
// declaration defect reported by checkScopeDecls and the lexicographically
// first name wins here, deterministically. A scope with no `kind` clause
// contributes nothing — the legacy name-derived mapping covers the demo
// vocabulary (gym.go's legacyRoleKind), and I3's honest-role refusal refuses
// an unbound role the moment the program reaches a db surface.
func buildRoleKind(scopes map[string]*ScopeInfo) map[string]string {
	names := make([]string, 0, len(scopes))
	for name := range scopes {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make(map[string]string)
	for _, name := range names {
		info := scopes[name]
		if info == nil || info.Role == "" || info.Kind == "" {
			continue
		}
		if _, exists := out[info.Role]; !exists {
			out[info.Role] = info.Kind
		}
	}
	return out
}
