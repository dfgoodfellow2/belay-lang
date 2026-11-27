package check

import (
	"fmt"
	"sort"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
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

// scopeNames returns the declared scope names, sorted, for diagnostics.
func (c *checker) scopeNames() []string {
	out := make([]string, 0, len(c.scopes))
	for name := range c.scopes {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// checkScopeDecls validates the scope declarations in one file (M36b). M36a
// parsed `scope ... for Role` but never resolved the role or the key type.
func (c *checker) checkScopeDecls(f *syntax.File, sites []syntax.DeclSite) {
	if f == nil {
		return
	}
	known := c.signatureTypeNames(nil)
	knownSet := make(map[string]bool, len(known))
	for _, n := range known {
		knownSet[n] = true
	}
	seenRole := make(map[string]string)
	for i, d := range f.Decls {
		x, ok := d.(*syntax.ScopeDecl)
		if !ok {
			continue
		}
		site := syntax.DeclSite{}
		if i < len(sites) {
			site = sites[i]
		}
		if x.For == "" {
			// A legacy contract scope keeps its pre-M36 shape; its key is a
			// citation type and is not a data-scope derivation source.
			continue
		}
		if c.roles != nil && !c.roles[x.For] {
			c.add(belayerr.IdentityType(site.Line, site.Col,
				"scope `"+x.Name+"` is for `"+x.For+"`, which is not a declared role",
				"a role is a nominal name: declare `role "+x.For+"` first",
				"or map the scope to an existing role"))
			continue
		}
		if prev, exists := seenRole[x.For]; exists {
			c.add(belayerr.IdentityType(site.Line, site.Col,
				"role `"+x.For+"` already has scope `"+prev+"`",
				"a role has at most one data scope in M36",
				"give the role a single scope, or give this scope a different role"))
		} else {
			seenRole[x.For] = x.Name
		}
		c.checkTypeName(x.Param.Type, knownSet, known, site, "scope `"+x.Name+"` key")
	}
}

// --- sealed type parsing -------------------------------------------------

// sealedArgParts splits a canonical type application's comma-separated
// arguments at the top level.
func sealedArgParts(args string) []string {
	if strings.TrimSpace(args) == "" {
		return nil
	}
	var out []string
	depth := 0
	inString := false
	start := 0
	for i := 0; i < len(args); i++ {
		c := args[i]
		if inString {
			if c == '\\' {
				i++
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '<', '(', '[':
			depth++
		case '>', ')', ']':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(args[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(args[start:]))
	return out
}

// principalInfo is the parsed shape of a canonical `Principal<...>` type.
type principalInfo struct {
	Roles []string
	Write bool
	OK    bool
}

// principalTypeInfo parses a canonical Principal type. Every union alternative
// must be a Principal; roles may themselves be a union.
func principalTypeInfo(text string) principalInfo {
	var out principalInfo
	for _, alt := range splitUnion(text) {
		head, args := splitTypeApp(alt)
		if head != "Principal" {
			return principalInfo{}
		}
		parts := sealedArgParts(args)
		if len(parts) == 0 {
			return principalInfo{}
		}
		for _, role := range splitUnion(parts[0]) {
			if role != "" {
				out.Roles = append(out.Roles, role)
			}
		}
		if len(parts) > 1 && parts[1] == "Write" {
			out.Write = true
		}
	}
	out.OK = len(out.Roles) > 0
	return out
}

// dbScopeInfo is the parsed shape of a canonical `DbScope<...>` type.
type dbScopeInfo struct {
	Scopes []string
	Write  bool
	OK     bool
}

// dbScopeTypeInfo parses a canonical DbScope type.
func dbScopeTypeInfo(text string) dbScopeInfo {
	var out dbScopeInfo
	for _, alt := range splitUnion(text) {
		head, args := splitTypeApp(alt)
		if head != "DbScope" {
			return dbScopeInfo{}
		}
		parts := sealedArgParts(args)
		if len(parts) == 0 {
			return dbScopeInfo{}
		}
		for _, scope := range splitUnion(parts[0]) {
			if scope != "" {
				out.Scopes = append(out.Scopes, scope)
			}
		}
		if len(parts) > 1 && parts[1] == "Write" {
			out.Write = true
		}
	}
	out.OK = len(out.Scopes) > 0
	return out
}

// containsHead reports whether a declared type mentions name anywhere: as a
// head, a union alternative, or a type argument.
func containsHead(t *syntax.Type, name string) bool {
	if t == nil {
		return false
	}
	if t.Kind == syntax.TypeUnion {
		for _, alt := range t.Union {
			if containsHead(alt, name) {
				return true
			}
		}
		return false
	}
	if t.Kind != syntax.TypeName {
		return false
	}
	if t.Name == name {
		return true
	}
	for _, arg := range t.Args {
		if containsHead(arg, name) {
			return true
		}
	}
	return false
}

// isMarker reports whether t is exactly the sealed Base marker name.
func isMarker(t *syntax.Type, name string) bool {
	return t != nil && t.Kind == syntax.TypeName && t.Name == name && len(t.Args) == 0
}

// --- declaration state ---------------------------------------------------

// setPrincipalContext records the current declaration's top-level Principal.
// R5 reads it: a declaration with a Principal may not call an unscoped row
// verb on a raw identity-bound receiver.
func (c *checker) setPrincipalContext(params []syntax.Param) {
	c.hasPrincipal = false
	c.principalRoles = nil
	c.principalWrite = false
	for _, p := range params {
		info := principalTypeInfo(FromSyntax(p.Type).String())
		if !info.OK {
			continue
		}
		c.hasPrincipal = true
		c.principalRoles = append(c.principalRoles, info.Roles...)
		c.principalWrite = c.principalWrite || info.Write
		return
	}
}

// currentScopeHint names the scope a Principal implies, for R5's repair hint.
func (c *checker) currentScopeHint() string {
	for _, role := range c.principalRoles {
		if scope, ok := c.roleScope[role]; ok {
			return scope
		}
	}
	return ""
}

// --- scope method typing -------------------------------------------------

// isDbHead reports whether a capability head's closure declares the Base db
// interfaces. The scoped verbs are typed structurally on such a receiver,
// exactly like the channel and spawn verb families: the declared interface
// grammar has no type parameters, so the concrete scope comes from the
// principal argument.
func (c *checker) isDbHead(head string) bool {
	for _, name := range c.auth.closureNames(head) {
		if name == "DbRead" || name == "DbWrite" {
			return true
		}
	}
	return false
}

// checkDbScopedMethod types the db scoped surface. handled is false for an
// ordinary declared method, which keeps the existing declared-signature path.
func (c *checker) checkDbScopedMethod(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, head, method string) (Type, bool) {
	switch method {
	case "scoped":
		c.expectArgs(x, method, 1)
		info, ok := c.checkPrincipalArg(fs, scope, x, 0, method)
		if !ok {
			return UnknownType(), true
		}
		scopeText, missing := c.scopeForRoles(info.Roles)
		if len(missing) > 0 {
			c.add(belayerr.Scope(x.Line, x.Col,
				"role `"+missing[0]+"` has no data scope (R6 rule 4)",
				"declare it first: `scope "+missing[0]+"(id: Int) for "+missing[0]+"`",
				"a role with no scope cannot reach rows at all",
				"an admin is an ordinary named scope, not an exemption"))
			return UnknownType(), true
		}
		if info.Write {
			return Type{Text: "DbScope<" + scopeText + ", Write>"}, true
		}
		return Type{Text: "DbScope<" + scopeText + ">"}, true
	case "rows_for":
		c.expectArgs(x, method, 1)
		if _, ok := c.checkPrincipalArg(fs, scope, x, 0, method); !ok {
			return UnknownType(), true
		}
		return ListType(Type{Text: "Row"}), true
	case "count_for":
		c.expectArgs(x, method, 1)
		if _, ok := c.checkPrincipalArg(fs, scope, x, 0, method); !ok {
			return UnknownType(), true
		}
		return IntType(), true
	case "row_for":
		c.expectArgs(x, method, 2)
		if _, ok := c.checkPrincipalArg(fs, scope, x, 0, method); !ok {
			return UnknownType(), true
		}
		if len(x.Args) > 1 {
			c.checkExpr(fs, scope, x.Args[1], IntType(), "row key of `row_for`")
		}
		return ResultType(Type{Text: "Row"}, LookupErrorType()), true
	case "update_for":
		c.expectArgs(x, method, 3)
		info, ok := c.checkPrincipalArg(fs, scope, x, 0, method)
		if !ok {
			return UnknownType(), true
		}
		if !info.Write {
			c.add(belayerr.Scope(x.Line, x.Col,
				"`update_for` needs write authority; the principal is read-only (R6)",
				"take `p: Principal<R, Write>` and derive the write scope",
				"the write bit is minted only by `identity.verify_csrf`"))
		}
		for i := 1; i < len(x.Args) && i < 3; i++ {
			c.checkExpr(fs, scope, x.Args[i], UnknownType(), "argument to `update_for`")
		}
		return ResultType(Type{Text: "Row"}, Type{Text: "DbError"}), true
	case "delete_for":
		c.expectArgs(x, method, 2)
		info, ok := c.checkPrincipalArg(fs, scope, x, 0, method)
		if !ok {
			return UnknownType(), true
		}
		if !info.Write {
			c.add(belayerr.Scope(x.Line, x.Col,
				"`delete_for` needs write authority; the principal is read-only (R6)",
				"take `p: Principal<R, Write>` and derive the write scope",
				"the write bit is minted only by `identity.verify_csrf`"))
		}
		if len(x.Args) > 1 {
			c.checkExpr(fs, scope, x.Args[1], UnknownType(), "row key of `delete_for`")
		}
		return ResultType(UnitType(), Type{Text: "DbError"}), true
	case "row", "rows", "count", "delete":
		// R5: the unscoped verb still exists for the trusted runtime, but a
		// declaration that has a Principal cannot reach it. This is the
		// structural IDOR closure: the only row access available to app code
		// is a scope derived from its Principal.
		if c.hasPrincipal {
			c.addScopedQueryError(x, head, method)
		}
		return UnknownType(), false
	}
	return UnknownType(), false
}

// checkPrincipalArg checks one argument and returns its parsed Principal shape.
func (c *checker) checkPrincipalArg(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, idx int, method string) (principalInfo, bool) {
	if idx >= len(x.Args) {
		return principalInfo{}, false
	}
	got := c.checkExpr(fs, scope, x.Args[idx], UnknownType(),
		"principal argument to `"+method+"`")
	info := principalTypeInfo(got.String())
	if !info.OK {
		line, col := exprPos(x.Args[idx])
		c.add(belayerr.Scope(line, col,
			"`"+method+"` requires a Principal, got `"+got.String()+"` (R6 rule 4)",
			"scopes are derived from a Principal: `let s = db.scoped(p)`",
			"a raw id or a Tainted credential is not an identity"))
		return principalInfo{}, false
	}
	return info, true
}

// scopeForRoles maps the principal's roles to one scope text. missing lists
// roles with no declared scope, in principal order.
func (c *checker) scopeForRoles(roles []string) (string, []string) {
	var scopes []string
	var missing []string
	seen := make(map[string]bool)
	for _, role := range roles {
		name, ok := c.roleScope[role]
		if !ok {
			missing = append(missing, role)
			continue
		}
		if !seen[name] {
			seen[name] = true
			scopes = append(scopes, name)
		}
	}
	if len(scopes) == 0 {
		return "", missing
	}
	return strings.Join(scopes, " | "), missing
}

// expectArgs reports an arity mismatch for a structural method.
func (c *checker) expectArgs(x *syntax.CallBodyExpr, method string, want int) {
	if len(x.Args) == want {
		return
	}
	c.add(belayerr.Scope(x.Line, x.Col,
		fmt.Sprintf("`%s` takes %d argument(s), got %d", method, want, len(x.Args)),
		"capability method calls are positional and exact"))
}

// addScopedQueryError emits R5 with the design's repair hints.
func (c *checker) addScopedQueryError(x *syntax.CallBodyExpr, head, method string) {
	scope := c.currentScopeHint()
	scopeHint := "scope: " + scope
	if scope == "" {
		scopeHint = "declare `scope ... for Role` so the principal has a data view"
	}
	c.add(belayerr.Scope(x.Line, x.Col,
		"`"+head+"."+method+"()` is an unscoped query; `"+head+"` is identity-bound (R5)",
		"`let s = db.scoped(p)` then `s."+scopeRowVerb(method)+"` ("+scopeHint+")",
		"or `db."+method+"_for(p)` for a one-shot call",
		"the request's id is only a key within the scope, never an owner id"))
}

// scopeRowVerb names the scope-receiver spelling of an unscoped verb.
func scopeRowVerb(method string) string {
	switch method {
	case "row":
		return "row(id)"
	case "rows":
		return "rows()"
	case "count":
		return "count()"
	case "delete":
		return "delete(id)"
	}
	return method
}

// --- the scope receiver --------------------------------------------------

// checkScopeMethod types a method call on a `DbScope<S>` value. The receiver is
// a local value, not an authority handle; its surface is the scope's own verbs.
func (c *checker) checkScopeMethod(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, info dbScopeInfo, method string) Type {
	scopeText := strings.Join(info.Scopes, " | ")
	if len(info.Scopes) == 0 {
		scopeText = "S"
	}
	switch method {
	case "rows":
		c.expectArgs(x, method, 0)
		return ListType(Type{Text: "Row"})
	case "count":
		c.expectArgs(x, method, 0)
		return IntType()
	case "row":
		c.expectArgs(x, method, 1)
		c.checkScopeKey(fs, scope, x, 0, method)
		return ResultType(Type{Text: "Row"}, LookupErrorType())
	case "update":
		c.expectArgs(x, method, 2)
		if !info.Write {
			c.add(belayerr.Scope(x.Line, x.Col,
				"the scope is read-only; `update` needs `DbScope<"+scopeText+", Write>` (R6)",
				"derive it from `p: Principal<R, Write>`",
				"the write bit is minted only by `identity.verify_csrf`"))
		}
		c.checkScopeKey(fs, scope, x, 0, method)
		if len(x.Args) > 1 {
			c.checkExpr(fs, scope, x.Args[1], UnknownType(), "row argument to `update`")
		}
		return ResultType(Type{Text: "Row"}, Type{Text: "DbError"})
	case "delete":
		c.expectArgs(x, method, 1)
		if !info.Write {
			c.add(belayerr.Scope(x.Line, x.Col,
				"the scope is read-only; `delete` needs `DbScope<"+scopeText+", Write>` (R6)",
				"derive it from `p: Principal<R, Write>`",
				"the write bit is minted only by `identity.verify_csrf`"))
		}
		c.checkScopeKey(fs, scope, x, 0, method)
		return ResultType(UnitType(), Type{Text: "DbError"})
	case "narrow":
		c.expectArgs(x, method, 0)
		// R6 rule 3: narrow may only drop the Write bit, never change S.
		return Type{Text: "DbScope<" + scopeText + ">"}
	}
	c.add(belayerr.Scope(x.Line, x.Col,
		"`DbScope` has no method `"+method+"`",
		"available: rows, row(id), count, update(id, row), delete(id), narrow",
		"row access is always through the scope derived from the Principal"))
	return UnknownType()
}

// checkScopeKey checks a scoped row key against the scope's declared key type.
// The receiver's scope is not carried on the call node here, so the key is
// checked for well-formedness; the scope key's declared type is part of the
// receiver annotation the caller wrote (`DbScope<Student>`), and the runtime
// provider pins the filter.
func (c *checker) checkScopeKey(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, idx int, method string) {
	if idx >= len(x.Args) {
		return
	}
	c.checkExpr(fs, scope, x.Args[idx], UnknownType(), "row key of `"+method+"`")
}

// --- widening and escapes ------------------------------------------------

// checkScopeWiden reports R6 widening/escape when a DbScope value flows into a
// position that is not the same scope (or a narrowed read view of it).
func (c *checker) checkScopeWiden(line, col int, got, want Type, where string) bool {
	gotInfo := dbScopeTypeInfo(got.String())
	if !gotInfo.OK {
		return false
	}
	wantInfo := dbScopeTypeInfo(want.String())
	if want.Unknown {
		return false
	}
	if !wantInfo.OK {
		hints := []string{
			"a DbScope is not a DbRead/DbCapability: there is no subtyping (R6 rule 2)",
			"pass the scope to a callee whose parameter is the same DbScope",
			"or pass the row value, not the scope",
		}
		if where != "" {
			hints = append(hints, "scope widens in "+where)
		}
		c.add(belayerr.Scope(line, col,
			"a `"+got.String()+"` cannot flow into `"+want.String()+"` (R6 rule 2)", hints...))
		return true
	}
	if strings.Join(gotInfo.Scopes, "|") != strings.Join(wantInfo.Scopes, "|") {
		c.add(belayerr.Scope(line, col,
			"`"+got.String()+"` cannot widen to `"+want.String()+"` (R6 rules 2-3)",
			"a scope's S never changes upward",
			"narrow may only drop the Write bit: `DbScope<S, Write>` -> `DbScope<S>`"))
		return true
	}
	return false
}

// checkScopeEscape rejects a DbScope in return position. A scope is
// request-scoped: returning it would outlive the request that derived it
// (R6 rule 5).
func (c *checker) checkScopeEscape(ret *syntax.Type, site syntax.DeclSite, where string) {
	if ret == nil || !containsHead(ret, "DbScope") {
		return
	}
	c.add(belayerr.Scope(site.Line, site.Col,
		"a `DbScope` cannot be a return type ("+where+", R6 rule 5)",
		"a scope is request-scoped: pass the row, not the scope",
		"the scope is derived from a Principal inside the handler"))
}
