package check

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/belay-lang/belay/builtins"
	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// scopeNames returns the declared scope names, sorted, for diagnostics.
func (c *checker) scopeNames() []string {
	out := make([]string, 0, len(c.scopes))
	for name := range c.scopes {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// reservedRowHeads returns the closed reserved-head set for a rows-schema
// NAME (storage-generalization §11.10): the db receiver head, whose `scoped`
// mint the schema dispatch would shadow, and every built-in verb name, whose
// bare-call surface the record-constructor dispatch precedes. The set is
// closed: it grows only with the builtin table it mirrors.
func reservedRowHeads() map[string]bool {
	out := map[string]bool{"db": true}
	for _, m := range builtins.Methods {
		out[m.Name] = true
	}
	for _, f := range builtins.Functions {
		out[f.Name] = true
	}
	return out
}

// rowsSchemaNames returns the declared rows-schema names, sorted, for
// did-you-mean diagnostics.
func (c *checker) rowsSchemaNames() []string {
	out := make([]string, 0, len(c.rowsSchemas))
	for name := range c.rowsSchemas {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// checkRowsDecls validates the `rows NAME { ... }` declarations of one file
// (storage-generalization I2). A schema IS a table, and its name is a
// namespace for the mint and the record constructor, so:
//
//   - a schema or field named one of the auto-injected tenancy columns
//     (`id`, `owner`, `org`, `created_at`) is E_ROW_RESERVED — the column
//     exists before the app names a single field, and there is no
//     declaration-level opt-out (ruling 3);
//   - a schema named like a reserved call head (`db`, a built-in verb, a
//     declared fn/foreign/type) is E_ROW_RESERVED — the mint and the record
//     constructor dispatch BEFORE ordinary call resolution, so the collision
//     is refused, never silently shadowed;
//   - a schema named like a Base type is E_COLLISION (the same rule a type
//     declaration obeys);
//   - two schemas of one name in one file is E_COLLISION. Across files the
//     construct keeps the first declaration (the house rule), so the
//     duplicate is only a same-file defect here.
func (c *checker) checkRowsDecls(f *syntax.File, sites []syntax.DeclSite) {
	if f == nil {
		return
	}
	heads := reservedRowHeads()
	seen := make(map[string]syntax.DeclSite)
	for i, d := range f.Decls {
		x, ok := d.(*syntax.RowsDecl)
		if !ok {
			continue
		}
		site := syntax.DeclSite{}
		if i < len(sites) {
			site = sites[i]
		}
		sawKey := ""
		if construct.ReservedTenancyColumn(x.Name) {
			c.add(belayerr.RowReserved(site.Line, site.Col, "schema", x.Name, x.Name))
			continue
		}
		if heads[x.Name] {
			c.add(belayerr.RowNameReserved(site.Line, site.Col, x.Name, x.Name,
				"a reserved receiver or built-in verb head"))
			continue
		}
		if syntax.IsBaseName(x.Name) {
			c.add(belayerr.ReservedType(site.Line, site.Col, x.Name, "rows schema"))
			continue
		}
		if _, ok := c.types[x.Name]; ok {
			c.add(belayerr.RowNameReserved(site.Line, site.Col, x.Name, x.Name,
				"a declared type"))
			continue
		}
		if _, ok := c.sigs[x.Name]; ok {
			c.add(belayerr.RowNameReserved(site.Line, site.Col, x.Name, x.Name,
				"a declared fn"))
			continue
		}
		if _, ok := c.foreignSigs[x.Name]; ok {
			c.add(belayerr.RowNameReserved(site.Line, site.Col, x.Name, x.Name,
				"a declared foreign"))
			continue
		}
		if prev, dup := seen[x.Name]; dup {
			c.add(belayerr.NameCollision(site.Line, site.Col, x.Name,
				"rows schema", "rows schema", "", "", prev.Line, prev.Col))
			continue
		}
		seen[x.Name] = site
		for _, field := range x.Fields {
			if construct.ReservedTenancyColumn(field.Name) {
				c.add(belayerr.RowReserved(site.Line, site.Col, "field", field.Name, x.Name))
			}
			c.checkRowsFieldKey(site, x.Name, field, &sawKey)
			c.checkRowsFieldSecretHead(site, x.Name, field)
			c.lintSensitiveRowsField(site, x.Name, field)
		}
	}
}

// checkRowsFieldSecretHead validates one rows field's Secret wrapper shape
// (storage-generalization §9.2.3, the I7 field layer). The only Secret field
// the sealed-at-rest layer defines is exactly `Secret<String>`: the field
// envelope seals the `s` tag's string payload, so that is the only inner the
// wire, the metadata secrecy flag, and both children have a defined shape for.
// Any other Secret head — `Secret<Int>`, `Secret<List<String>>`, or a union
// carrying a Secret alternative — is E_TYPE at the declaration, never a
// silently plain-sealed field: a union alternative would read as clean to the
// secrecy flag and store plaintext while the program believes it declared a
// secret.
func (c *checker) checkRowsFieldSecretHead(site syntax.DeclSite, schema string, field syntax.FieldDecl) {
	t := construct.FromSyntax(field.Type)
	if !t.IsSecret() {
		return
	}
	inner, ok := t.SecretInner()
	if ok && inner.Text == "String" {
		return
	}
	e := belayerr.TypeMismatch(site.Line, site.Col, field.Type.String(), "Secret<String>",
		site.Line, site.Col)
	e.Hints = append(e.Hints,
		"a rows field of the Secret layer is exactly `Secret<String>`: the envelope seals the string payload the `s` tag carries",
		"the field `"+field.Name+"` of `"+schema+"` declared `"+field.Type.String()+"`")
	c.add(e)
}

// checkRowsFieldKey validates one rows field's natural-key marker
// (record-surface arc I1, design-record-surface §4.1): at most one `key`
// field per schema, and the key field must be a plain non-nullable scalar —
// today that is exactly "not Secret" (every non-Secret rows field is a
// 4-tag scalar and required-exactly-once in the record constructor; I4's
// nullable `?` joins this refusal when it lands, the key cannot be absent —
// it is the identity). The marker's composite future is a validation
// relaxation: KeyFields already rides the declare channel as a slice.
func (c *checker) checkRowsFieldKey(site syntax.DeclSite, schema string, field syntax.FieldDecl, sawKey *string) {
	if !field.Key {
		return
	}
	if *sawKey != "" {
		c.add(belayerr.RowKey(site.Line, site.Col, "rows", schema, field.Name,
			"the schema already declares the key field `"+*sawKey+"` — a table's natural key is exactly one field (composite keys are a later relaxation, not a second marker)",
			"keep `"+*sawKey+"` as the key and drop the marker on `"+field.Name+"`"))
		return
	}
	t := construct.FromSyntax(field.Type)
	if t.IsSecret() {
		c.add(belayerr.RowKey(site.Line, site.Col, "rows", schema, field.Name,
			"a key field must be a plain non-nullable scalar; `"+field.Type.String()+"` is a Secret field, and a secret key is a contradiction — the key is the record's public identity the belt reads",
			"declare `"+field.Name+"` as its plain scalar type and keep the secret in a separate Secret<String> field"))
		return
	}
	// The nullable-key contradiction (record-surface arc I4,
	// design-record-surface §3.2/§3.3): the key is the record's identity, and
	// the identity cannot be absent. The keyed index (upsert conflicts, keyed
	// reads) extracts the key from the fields blob; a missing key is no key at
	// all — every row would look keyless — so `key` + `?` on one field is
	// refused, never silently total.
	if field.Nullable {
		c.add(belayerr.RowKey(site.Line, site.Col, "rows", schema, field.Name,
			"a key field cannot be nullable: the key is the record's identity and cannot be absent — the keyed index needs a total field",
			"drop the `?` on `"+field.Name+"`; the `?` optionality belongs on a non-key field"))
		return
	}
	*sawKey = field.Name
}

// secretLintTriggers is the CLOSED advisory trigger list (§9.2.3 ruling 3):
// a plain `String` rows field whose name normalizes (lowercased, every
// non-alphanumeric stripped) to an exact member gets the did-you-mean
// advisory. It is deliberately closed and exact — no substring match, no
// stemming, no guess at a name outside it — because the lint is a teaching
// surface only: NO name-list-guessing ever refuses a field or seals one
// (the type `Secret<String>` is the mechanism; name lists are incomplete and
// fail silently).
var secretLintTriggers = map[string]bool{
	"password":     true,
	"passwd":       true,
	"userpassword": true,
	"username":     true,
	"email":        true,
	"token":        true,
	"accesstoken":  true,
	"secret":       true,
	"apikey":       true,
	"privatekey":   true,
}

// normalizeFieldName lowercases name and strips every non-alphanumeric byte:
// `user_password`, `UserPassword`, and `user-password` all normalize to
// `userpassword` — the one comparison the trigger list makes.
func normalizeFieldName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// lintSensitiveRowsField is the §9.2.3 advisory did-you-mean lint: a plain
// `String` field whose name hits the closed trigger list emits a
// ClaimAdvisory contract claim suggesting `Secret<String>`. The claim is
// green — never an error, never counted in a verdict tally, never exit-code
// changing — and rides the check summary's claims array (stdout-pinnable),
// exactly like the other advisory rows. A Secret-declared field never
// triggers it (the type already said it), and a non-String field never does
// (a `Tainted<String>` body value is a taint concern, not a sealed-field
// suggestion).
func (c *checker) lintSensitiveRowsField(site syntax.DeclSite, schema string, field syntax.FieldDecl) {
	t := construct.FromSyntax(field.Type)
	if t.Text != "String" {
		return
	}
	if !secretLintTriggers[normalizeFieldName(field.Name)] {
		return
	}
	c.contractClaims = append(c.contractClaims, ContractClaim{
		Function: schema,
		Claim:    "field `" + field.Name + "` is plain `String`; a name in the advisory trigger list suggests `Secret<String>` — advisory only",
		Line:     site.Line,
		Col:      site.Col,
		Status:   ClaimAdvisory,
		Reason:   "the name normalizes to a closed-list trigger (`password`, `passwd`, `userpassword`, `username`, `email`, `token`, `accesstoken`, `secret`, `apikey`, `privatekey`); no name-based refusal ever fires — the type is the mechanism",
	})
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
			// citation type and is not a data-scope derivation source. A
			// `kind` clause on it is refused (I2, ruling Q1): a kind binds a
			// role to a tenancy predicate, and a no-`for` scope has no role
			// edge to bind.
			if x.Kind != "" {
				c.add(belayerr.IdentityType(site.Line, site.Col,
					"scope `"+x.Name+"` declares `kind "+x.Kind+"` but has no `for` clause",
					"a kind binds a role to a tenancy predicate; a legacy contract scope has no role edge to bind",
					"add the role mapping (`for ROLE`) before the kind clause",
					"or drop the kind clause from the contract scope"))
			}
			continue
		}
		if x.Kind != "" && !knownScopeKinds[x.Kind] {
			c.add(belayerr.IdentityType(site.Line, site.Col,
				"scope `"+x.Name+"` declares unknown kind "+strconv.Quote(x.Kind),
				"a kind token is one member of the closed tenancy set (tenancy RFC ruling Q1)",
				"known kinds: "+strings.Join(knownScopeKindNames(), ", "),
				"write `kind owner`, `kind org`, or `kind admin`"))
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

// dbTableInfo is the parsed shape of the table-scoped handle type minted by
// `Notes.scoped(p)` (storage-generalization I2). It is DISTINCT from
// `DbScope<S>`: the handle carries the table its scope was minted over, which
// is the same table the claim's Table field attests.
//
//	DbTable<Notes, Student>          read-only over table `notes`
//	DbTable<Notes, Student, Write>   the write view
type dbTableInfo struct {
	Table  string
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

// dbTableTypeInfo parses a canonical DbTable type — the table-scoped handle
// minted by `Notes.scoped(p)`. The first argument names the rows schema, the
// second the scope (a union of declared scope names, exactly like DbScope's),
// and an optional third is the Write marker.
func dbTableTypeInfo(text string) dbTableInfo {
	var out dbTableInfo
	for _, alt := range splitUnion(text) {
		head, args := splitTypeApp(alt)
		if head != "DbTable" {
			return dbTableInfo{}
		}
		parts := sealedArgParts(args)
		if len(parts) < 2 {
			return dbTableInfo{}
		}
		if len(parts) > 3 || (len(parts) == 3 && parts[2] != "Write") {
			return dbTableInfo{}
		}
		out.Table = parts[0]
		for _, scope := range splitUnion(parts[1]) {
			if scope != "" {
				out.Scopes = append(out.Scopes, scope)
			}
		}
		if len(parts) == 3 {
			out.Write = true
		}
	}
	out.OK = len(out.Scopes) > 0 && out.Table != ""
	return out
}

// containsSealedScopeType reports whether a canonical checker type mentions a
// sealed scope (DbScope, or the table-scoped DbTable handle) anywhere:
// directly, as a union alternative, or nested inside a type argument
// (`List<DbScope<Student>>`, `Result<DbTable<Notes, S>, E>`). It mirrors
// containsSealedIdentityType for the checker's canonical Type, so callers that
// hold an inferred type (a spawn argument, a container element) can apply the
// same sealed-token rule.
func containsSealedScopeType(t Type) bool {
	if t.Unknown {
		return false
	}
	return canonicalTypeContainsHead(t.Text, "DbScope") || canonicalTypeContainsHead(t.Text, "DbTable")
}

// canonicalTypeContainsHead walks canonical type text, respecting unions and
// nested applications, and reports whether any head is name.
func canonicalTypeContainsHead(text, name string) bool {
	for _, alt := range splitUnion(text) {
		head, args := splitTypeApp(alt)
		if head == name {
			return true
		}
		if args == "" {
			continue
		}
		for _, arg := range splitTypeArgs(args) {
			if canonicalTypeContainsHead(arg, name) {
				return true
			}
		}
	}
	return false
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

// declStoresScope reports whether the named declared type stores a sealed db
// authority (a DbScope or a table-scoped DbTable handle), directly or through
// another declared type. A record field and an enum payload are storage
// positions: a scope copied there can be returned, spawned, or retained past
// the request that derived it. seen guards recursive records.
func (c *checker) declStoresScope(name string, seen map[string]bool) bool {
	if seen == nil {
		seen = make(map[string]bool)
	}
	if seen[name] {
		return false
	}
	seen[name] = true
	info := c.types[name]
	if info == nil {
		return false
	}
	for _, f := range info.Fields {
		if c.typeTextStoresScope(f.Type.Text, seen) {
			return true
		}
	}
	for _, cs := range info.Cases {
		if cs.HasPayload && c.typeTextStoresScope(cs.PayloadType.Text, seen) {
			return true
		}
	}
	return false
}

// typeTextStoresScope walks canonical type text and follows named declared
// types. canonicalTypeContainsHead already covers unions and type arguments
// (`List<DbScope<S>>`, `Result<DbTable<Notes, S>, E>`); the named follow
// catches a record that embeds another record whose field is the scope.
func (c *checker) typeTextStoresScope(text string, seen map[string]bool) bool {
	if text == "" {
		return false
	}
	if canonicalTypeContainsHead(text, "DbScope") || canonicalTypeContainsHead(text, "DbTable") {
		return true
	}
	for _, alt := range splitUnion(text) {
		head, _ := splitTypeApp(alt)
		head = strings.TrimSpace(head)
		if head == "" || seen[head] {
			continue
		}
		if _, ok := c.types[head]; ok && c.declStoresScope(head, seen) {
			return true
		}
	}
	return false
}

// cleanPublicInput reports whether a public_write parameter type carries an
// untainted `String` that an anonymous route would accept as trusted. The
// check is recursive through List/Map element types and declared record fields:
// a clean `List<String>` and a record with an untainted String field are as
// untrusted as a bare `String`. A `Tainted<...>` wrapper (or a `taint` field)
// marks the whole value and stops the walk. seen guards recursive records.
func (c *checker) cleanPublicInput(text string, seen map[string]bool) bool {
	if text == "" {
		return false
	}
	if seen == nil {
		seen = make(map[string]bool)
	}
	for _, alt := range splitUnion(text) {
		head, args := splitTypeApp(alt)
		head = strings.TrimSpace(head)
		if head == "" {
			continue
		}
		switch head {
		case "Tainted", "Validated", "Secret":
			// The wrapper (or a `taint` field) marks the value; do not look
			// through it for a clean leaf. A Secret is never a clean public
			// input (SE-1): it is the restricted tier, not trusted text.
			continue
		case "String":
			return true
		case "List", "Map", "chan":
			for _, a := range splitTypeArgs(args) {
				if c.cleanPublicInput(a, seen) {
					return true
				}
			}
			continue
		}
		// A generic argument may itself carry a clean String
		// (`Box<String>`), and a declared record's fields are storage.
		for _, a := range splitTypeArgs(args) {
			if c.cleanPublicInput(a, seen) {
				return true
			}
		}
		if seen[head] {
			continue
		}
		info := c.types[head]
		if info == nil {
			continue
		}
		seen[head] = true
		for _, f := range info.Fields {
			if f.Taint {
				continue
			}
			if c.cleanPublicInput(f.Type.Text, seen) {
				return true
			}
		}
		for _, cs := range info.Cases {
			if cs.HasPayload && c.cleanPublicInput(cs.PayloadType.Text, seen) {
				return true
			}
		}
	}
	return false
}

// scopeKeyForRoles resolves the one declared key type shared by every mapped
// scope a principal's roles reach. ok is false when any role is unmapped or
// the mapped scopes disagree: key enforcement refines a program the scope map
// can pin, and an under-specified map must never manufacture a rejection.
func (c *checker) scopeKeyForRoles(roles []string) (Type, bool) {
	if len(roles) == 0 {
		return Type{}, false
	}
	names := make([]string, 0, len(roles))
	for _, role := range roles {
		name, ok := c.roleScope[role]
		if !ok || name == "" {
			return Type{}, false
		}
		names = append(names, name)
	}
	return c.scopeKeyForScopes(names)
}

// scopeKeyForScopes resolves the one declared key type shared by names. A
// union receiver whose scopes disagree has no single key, so the check is
// skipped rather than guessed.
func (c *checker) scopeKeyForScopes(names []string) (Type, bool) {
	if len(names) == 0 {
		return Type{}, false
	}
	var key Type
	found := false
	for _, name := range names {
		info := c.scopes[name]
		if info == nil || info.Key.Unknown || info.Key.String() == "" {
			return Type{}, false
		}
		if !found {
			key, found = info.Key, true
			continue
		}
		if key.String() != info.Key.String() {
			return Type{}, false
		}
	}
	return key, found
}

// --- declaration state ---------------------------------------------------

// setPrincipalContext records the current declaration's top-level Principal.
// R5 reads it: a declaration with a Principal may not call an unscoped row
// verb on a raw identity-bound receiver.
func (c *checker) setPrincipalContext(params []syntax.Param) {
	c.hasPrincipal = false
	c.principalRoles = nil
	c.principalParam = ""
	c.principalWrite = false
	c.scopeDerived = false
	for _, p := range params {
		info := principalTypeInfo(FromSyntax(p.Type).String())
		if !info.OK {
			continue
		}
		c.hasPrincipal = true
		c.principalParam = p.Name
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
	for _, name := range c.auth.ClosureNames(head) {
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
		c.scopeDerived = true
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
	case "sum_for", "avg_for", "min_for", "max_for":
		// IT-3: the one-shot aggregate beside count_for. It reads rows, so R3
		// applies: the Principal is the first argument and the field is an
		// atom selector.
		c.expectArgs(x, method, 2)
		if _, ok := c.checkPrincipalArg(fs, scope, x, 0, method); !ok {
			return UnknownType(), true
		}
		c.checkAggField(fs, scope, x, 1, method, aggValueField, nil)
		if method == "sum_for" {
			return IntType(), true
		}
		return ResultType(IntType(), LookupErrorType()), true
	case "count_by_for", "sum_by_for", "avg_by_for", "min_by_for", "max_by_for":
		// IT-3 phase 2: the raw grouped one-shots beside count_for. R3 applies
		// exactly as for the ungrouped one-shots: the Principal scopes the set.
		// The result is Map<String, Int>; the group field is checked before the
		// folded value field.
		if method == "count_by_for" {
			c.expectArgs(x, method, 2)
		} else {
			c.expectArgs(x, method, 3)
		}
		if _, ok := c.checkPrincipalArg(fs, scope, x, 0, method); !ok {
			return UnknownType(), true
		}
		c.checkAggField(fs, scope, x, 1, method, aggGroupField, nil)
		if method != "count_by_for" {
			c.checkAggField(fs, scope, x, 2, method, aggValueField, nil)
		}
		return MapType(StringType(), IntType()), true
	case "sum", "avg", "min", "max":
		// IT-3 Q12/R3: a raw aggregate has no scope, so it cannot prove its row
		// set. With a Principal in the declaration the repair is the scoped
		// receiver (E_SCOPE); without one the aggregate has no identity at all
		// (E_NO_IDENTITY). There is no unscoped aggregate verb.
		c.expectArgs(x, method, 1)
		c.checkAggField(fs, scope, x, 0, method, aggValueField, nil)
		if c.hasPrincipal {
			scopeHint := "scope: " + c.currentScopeHint()
			if c.currentScopeHint() == "" {
				scopeHint = "declare `scope ... for Role` so the principal has a data view"
			}
			c.add(belayerr.Scope(x.Line, x.Col,
				"`"+head+"."+method+"(...)` is an unscoped aggregate; `"+head+"` is identity-bound (R5)",
				"`let s = db.scoped(p)` then `s."+method+"(.amount)` ("+scopeHint+")",
				"or `db."+method+"_for(p, .amount)` for a one-shot call",
				"the aggregate's row set is the scope's set: there is no unscoped aggregate"))
		} else {
			c.add(belayerr.NoIdentityAggregate(x.Line, x.Col, head, method,
				"an aggregate reads rows, so it needs a Principal (R3)",
				"add `p: Principal<Role>` and `let s = db.scoped(p)`; then `s."+method+"(.amount)`",
				"or `db."+method+"_for(p, .amount)` for a one-shot call"))
		}
		if method == "sum" {
			return IntType(), true
		}
		return ResultType(IntType(), LookupErrorType()), true
	case "count_by", "sum_by", "avg_by", "min_by", "max_by":
		// A raw grouped aggregate has no scope to prove its set, exactly like
		// `db.sum(...)`. With a Principal the repair is the scoped receiver or
		// the `_by_for` one-shot (E_SCOPE); without one there is no identity
		// (E_NO_IDENTITY). The grouped family is never a raw unscoped verb.
		want := 1
		if method != "count_by" {
			want = 2
		}
		c.expectArgs(x, method, want)
		c.checkAggField(fs, scope, x, 0, method, aggGroupField, nil)
		if method != "count_by" {
			c.checkAggField(fs, scope, x, 1, method, aggValueField, nil)
		}
		if c.hasPrincipal {
			c.add(belayerr.Scope(x.Line, x.Col,
				"`"+head+"."+method+"(...)` is an unscoped grouped aggregate; `"+head+"` is identity-bound (R5)",
				"`let s = db.scoped(p)` then `s."+method+"(...)`",
				"or `db."+method+"_for(p, ...)` for a one-shot call",
				"the aggregate's row set is the scope's set: there is no unscoped aggregate"))
		} else {
			c.add(belayerr.NoIdentityAggregate(x.Line, x.Col, head, method,
				"a grouped aggregate reads rows, so it needs a Principal (R3)",
				"add `p: Principal<Role>` and `let s = db.scoped(p)`; then `s."+method+"(...)`",
				"or `db."+method+"_for(p, ...)` for a one-shot call"))
		}
		return MapType(StringType(), IntType()), true
	case "row_for":
		c.expectArgs(x, method, 2)
		info, ok := c.checkPrincipalArg(fs, scope, x, 0, method)
		if !ok {
			return UnknownType(), true
		}
		// M40: the key is the scope's declared key type, not merely an Int.
		// `s.row(1)` stays clean when the scope declares `id: Int`.
		key, keyOK := c.scopeKeyForRoles(info.Roles)
		c.checkScopedKey(fs, scope, x, 1, method, key, keyOK, IntType())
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
		key, keyOK := c.scopeKeyForRoles(info.Roles)
		c.checkScopedKey(fs, scope, x, 1, method, key, keyOK, UnknownType())
		if len(x.Args) > 2 {
			c.checkExpr(fs, scope, x.Args[2], UnknownType(), "row argument to `update_for`")
		}
		return ResultType(Type{Text: "Row"}, Type{Text: "DbError"}), true
	case "insert_for":
		c.expectArgs(x, method, 2)
		info, ok := c.checkPrincipalArg(fs, scope, x, 0, method)
		if !ok {
			return UnknownType(), true
		}
		if !info.Write {
			c.add(belayerr.Scope(x.Line, x.Col,
				"`insert_for` needs write authority; the principal is read-only (R6)",
				"take `p: Principal<R, Write>` and derive the write scope",
				"the write bit is minted only by `identity.verify_csrf`"))
		}
		if len(x.Args) > 1 {
			// The collections form (record-surface arc I3, design-record-
			// surface §2.1): a list literal is admitted where a record was
			// admitted — bulk is a FORM of the same verb, not a family
			// member. Each element is a row argument exactly as the
			// single-row form's is (a record literal is held to its schema's
			// memberwise rules; anything else is checked as an expression
			// and guarded at runtime), and the call returns the stamped rows
			// as a list. The single-row form is unchanged.
			if list, ok := x.Args[1].(*syntax.ListExpr); ok {
				for _, el := range list.Elems {
					if record, ok := el.(*syntax.CallBodyExpr); ok {
						c.checkRowRecord(fs, scope, record, method, c.rowRecordSchema(record))
					} else {
						c.checkExpr(fs, scope, el, UnknownType(), "row argument to `"+method+"`")
					}
				}
				return ResultType(ListType(Type{Text: "Row"}), Type{Text: "DbError"}), true
			}
			if record, ok := x.Args[1].(*syntax.CallBodyExpr); ok {
				c.checkRowRecord(fs, scope, record, method, c.rowRecordSchema(record))
			} else {
				c.checkExpr(fs, scope, x.Args[1], UnknownType(), "row argument to `insert_for`")
			}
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
		key, keyOK := c.scopeKeyForRoles(info.Roles)
		c.checkScopedKey(fs, scope, x, 1, method, key, keyOK, UnknownType())
		return ResultType(UnitType(), Type{Text: "DbError"}), true
	case "upsert_for":
		// The keyed write (record-surface arc I2, design-record-surface §4.3
		// + the owner's flag ruling 2): the record literal names its table,
		// so the keyless refusal is ALWAYS a check-time judgment here — a
		// keyless table refuses the verb (never a silent plain insert), and a
		// keyed table's record is checked memberwise exactly like insert_for's.
		c.expectArgs(x, method, 2)
		info, ok := c.checkPrincipalArg(fs, scope, x, 0, method)
		if !ok {
			return UnknownType(), true
		}
		if !info.Write {
			c.add(belayerr.Scope(x.Line, x.Col,
				"`upsert_for` needs write authority; the principal is read-only (R6)",
				"take `p: Principal<R, Write>` and derive the write scope",
				"the write bit is minted only by `identity.verify_csrf`"))
		}
		if len(x.Args) > 1 {
			if record, ok := x.Args[1].(*syntax.CallBodyExpr); ok {
				schema := c.rowRecordSchema(record)
				if schema != nil && len(schema.KeyFields) == 0 {
					c.add(belayerr.KeyedVerbNeedsKey(record.Line, record.Col, method, schema.Name))
				}
				c.checkRowRecord(fs, scope, record, method, schema)
			} else {
				c.checkExpr(fs, scope, x.Args[1], UnknownType(), "row argument to `upsert_for`")
			}
		}
		return ResultType(Type{Text: "Row"}, Type{Text: "DbError"}), true
	case "row_for_key", "delete_for_key":
		// The keyed READ and the keyed delete (record-surface arc I2, §4.4 +
		// the owner's flag ruling 1): the key argument is the declared key
		// field's type. The verbs take a Principal, so the table resolves the
		// way the runtime resolves it — exactly one declared schema names it;
		// with zero or several the runtime's declare-first/ambiguity refusal
		// is the judgment, and the key argument stays
		// well-formedness-checked. A resolvable keyless table refuses AT
		// CHECK (the owner's ruling — never a silent miss).
		c.expectArgs(x, method, 2)
		info, ok := c.checkPrincipalArg(fs, scope, x, 0, method)
		if !ok {
			return UnknownType(), true
		}
		if method == "delete_for_key" && !info.Write {
			c.add(belayerr.Scope(x.Line, x.Col,
				"`delete_for_key` needs write authority; the principal is read-only (R6)",
				"take `p: Principal<R, Write>` and derive the write scope",
				"the write bit is minted only by `identity.verify_csrf`"))
		}
		schema, resolvable := c.keyedVerbSchema()
		if resolvable {
			if len(schema.KeyFields) == 0 {
				c.add(belayerr.KeyedVerbNeedsKey(x.Line, x.Col, method, schema.Name))
			} else if len(x.Args) > 1 {
				want := schema.Fields[schema.KeyFields[0]]
				got := c.checkExpr(fs, scope, x.Args[1], want, "key argument to `"+method+"`")
				// The key argument is the declared key field's type, not a
				// loose string: the mismatch is the standard flow boundary
				// (E_TYPE naming both types), so a String key against an Int
				// key field refuses at check.
				c.expectType(scope, method, x.Args[1], got, want,
					"the key argument is the declared key field's type (`"+schema.KeyFields[0]+": "+want.String()+"`)")
			}
		} else if len(x.Args) > 1 {
			c.checkExpr(fs, scope, x.Args[1], UnknownType(), "key argument to `"+method+"`")
		}
		if method == "row_for_key" {
			return ResultType(Type{Text: "Row"}, Type{Text: "DbError"}), true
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
	c.checkRoleKindBinding(x.Args[idx], info.Roles)
	return info, true
}

// legacyRoleKind is the checker's copy of the storage arc's name-derived role
// mapping — the same compatibility shim interp/gym.go carries (the import
// direction forbids sharing it, so the two tables must stay in lockstep; the
// runtime one is the authority). A program that declares no `kind` clause
// keeps working on the demo school vocabulary: `Student` maps to the owner
// predicate, `Teacher` to org, `Admin` to admin. Everything else — including
// `System`, which was never in the claim's closed set — maps to "".
func legacyRoleKind(role string) string {
	switch role {
	case "Student":
		return "owner"
	case "Teacher":
		return "org"
	case "Admin":
		return "admin"
	}
	return ""
}

// checkRoleKindBinding is the honest-role refusal (tenancy RFC ruling Q3,
// §8.3): at the db-scope derivation point — the only place "db-reaching" is
// knowable — a role that maps to a declared data scope but resolves to NO
// tenancy kind (no `kind` clause and no legacy name-derived mapping) refuses:
// the runtime predicate selectors match nothing and every db surface over
// this role answers zero rows, silently. The repair is the declared binding
// (`kind owner|org|admin` on the role→scope edge); the legacy exemption keeps
// the demo vocabulary working with no clause. It never fires for a role with
// no declared scope (R6 rule 4's own refusal covers the mint), a declared
// `kind`, a legacy-mapped role, or a program that never reaches a db surface
// — this helper runs only on a db-head verb's Principal argument.
func (c *checker) checkRoleKindBinding(arg syntax.BodyExpr, roles []string) {
	for _, role := range roles {
		scopeName := c.roleScope[role]
		if scopeName == "" {
			continue
		}
		if c.roleKind[role] != "" || legacyRoleKind(role) != "" {
			continue
		}
		line, col := exprPos(arg)
		c.add(belayerr.IdentityType(line, col,
			"scope `"+scopeName+"` is for role `"+role+"`, which has no kind binding and no legacy mapping; a db scope over this role would answer zero rows",
			"declare the kind: `scope "+scopeName+"("+c.scopeKeySignature(scopeName)+") for "+role+" kind owner|org|admin`",
			"legacy roles Student/Teacher/Admin keep their name-derived mapping"))
	}
}

// scopeKeySignature renders one scope's declared key parameter for a repair
// hint (`id: Int`); an unresolvable key keeps the conventional placeholder.
func (c *checker) scopeKeySignature(scopeName string) string {
	info := c.scopes[scopeName]
	if info == nil || info.Key.Unknown || info.Key.String() == "" {
		return "id: Int"
	}
	name := info.KeyName
	if name == "" {
		name = "id"
	}
	return name + ": " + info.Key.String()
}

// aggFieldKind distinguishes the two field positions of the aggregate family:
// a value field is folded and must be Int, while a group field becomes a map
// key and must be Atom or String (the v1 key shapes).
type aggFieldKind int

const (
	aggValueField aggFieldKind = iota
	aggGroupField
)

// checkAggField checks the atom field selector of an aggregate verb (IT-3).
// `s.sum(.amount)` names a row column with an atom, consistent with the
// contract-arg discipline. A String expression is refused now. When a `rows`
// schema is bound to the receiver the atom is also validated at check time: an
// undeclared field is E_AGG_FIELD and a wrongly typed field is E_AGG_TYPE.
// Without a schema (a table-unbound `db.scoped(p)` receiver) the field stays
// dynamic and a bad field is the runtime fail-closed E_RUNTIME (the original
// IT-3 behavior).
func (c *checker) checkAggField(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, idx int, method string, kind aggFieldKind, schema *RowsSchema) {
	if idx >= len(x.Args) {
		return
	}
	got := c.checkExpr(fs, scope, x.Args[idx], UnknownType(), "field selector of `"+method+"`")
	if got.Unknown {
		return
	}
	if got.String() != "Atom" {
		line, col := exprPos(x.Args[idx])
		e := belayerr.TypeMismatch(line, col, got.String(), "Atom", line, col)
		e.Hints = append(e.Hints,
			"`"+method+"` selects a field with an atom literal, e.g. `s."+method+"(.amount)`",
			"the field names a row column; it is not a String expression")
		c.add(e)
		return
	}
	c.checkAggSchema(x, idx, method, kind, schema)
}

// checkAggSchema validates a literal atom field selector against the rows
// schema bound to the receiver (nil: no schema, the field stays dynamic). Only
// a literal is checkable: a variable Atom is dynamic by construction and keeps
// the runtime guard. The group field is held to the v1 key shapes
// (Atom/String); a folded value field must be Int.
func (c *checker) checkAggSchema(x *syntax.CallBodyExpr, idx int, method string, kind aggFieldKind, schema *RowsSchema) {
	if schema == nil || idx >= len(x.Args) {
		return
	}
	atom, ok := x.Args[idx].(*syntax.AtomExpr)
	if !ok {
		return
	}
	field := strings.TrimPrefix(atom.Name, ".")
	line, col := exprPos(x.Args[idx])
	declared, ok := schema.Fields[field]
	if !ok {
		c.add(belayerr.AggField(line, col, method, field, schema.Order))
		return
	}
	if kind == aggGroupField {
		if declared.String() != "Atom" && declared.String() != "String" {
			c.add(belayerr.AggType(line, col, method, field, declared.String(), "Atom or String"))
		}
		return
	}
	if declared.String() != "Int" {
		c.add(belayerr.AggType(line, col, method, field, declared.String(), "Int"))
	}
}

// --- the has-guard citation (record-surface arc I4, §3.5) -----------------

// declaredRowsFields lists every field the declared rows schemas name, in
// schema-name order with per-schema declaration order preserved and duplicates
// dropped. It is the did-you-mean surface for a has-guard atom that names no
// declared field: with one schema it is exactly that schema's field order.
func (c *checker) declaredRowsFields() []string {
	names := make([]string, 0, len(c.rowsSchemas))
	for name := range c.rowsSchemas {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]string, 0, len(names)*4)
	seen := make(map[string]bool)
	for _, name := range names {
		for _, field := range c.rowsSchemas[name].Order {
			if !seen[field] {
				seen[field] = true
				out = append(out, field)
			}
		}
	}
	return out
}

// nullableRowsField reports whether SOME declared rows schema marks the field
// nullable. The obligation is field-name-shaped because a Row value is opaque:
// the checker cannot bind a read-back value to its one declaring schema, so
// any schema's `?` on the name makes the read carry the presence obligation.
// The rule is sound (a guarded read is always legal) and the over-obligation
// it can impose on a same-named non-nullable field is discharged by the same
// one-line guard, which the diagnostic spells out.
func (c *checker) nullableRowsField(field string) bool {
	for _, schema := range c.rowsSchemas {
		if schema.Nullable[field] {
			return true
		}
	}
	return false
}

// hasGuardEntailed reports whether the current branch-assumption stack
// (the M34 `assumes` seam, pushed by `when`/dispatch arms) carries a
// non-negated `recv.has(.field)` citation. The has-guard is a CITATION, not a
// value: the checker proves it, exactly like the taint discipline's guard
// proofs — so one enclosing guard discharges the obligation, a negated else
// branch (absence proven on another path) never does, and a sibling row's
// guard never discharges this row's read.
func (c *checker) hasGuardEntailed(recv, field string) bool {
	want := recv + ".has"
	for i := len(c.assumes) - 1; i >= 0; i-- {
		a := c.assumes[i]
		if a.Negated || a.Cond.Name != want {
			continue
		}
		if len(a.Cond.Args) == 1 && a.Cond.Args[0].Kind == syntax.ArgAtom &&
			a.Cond.Args[0].Value == "."+field {
			return true
		}
	}
	return false
}

// checkHasCitation types the record-surface arc's has-guard citation:
// `when row.has(.field) { ... }`. The condition is a Bool guard predicate on a
// Row receiver — checked, not evaluated: the checker records the citation in
// the branch assumption stack (the caller's pushAssume) and the body's
// nullable reads discharge against it. handled=false falls through to the
// ordinary citation paths, so a non-`has` word, a non-Row receiver, a missing
// receiver, a `has` over no rows schemas, or a non-atom argument keeps its
// existing refusal.
func (c *checker) checkHasCitation(scope *Scope, v syntax.VerbInstance, line, col int) (Type, bool) {
	if !v.HasArgs || len(v.Args) != 1 || v.Args[0].Kind != syntax.ArgAtom {
		return Type{}, false
	}
	atom := v.Args[0].Value
	if !strings.HasPrefix(atom, ".") || len(atom) < 2 {
		return Type{}, false
	}
	field := strings.TrimPrefix(atom, ".")
	recv := hasGuardReceiver(v.Name)
	if recv == "" || typeHead(receiverRowType(c, scope, recv, line, col).Text) != "Row" {
		return Type{}, false
	}
	if len(c.rowsSchemas) == 0 {
		return Type{}, false
	}
	var declared bool
	for _, schema := range c.rowsSchemas {
		if _, ok := schema.Fields[field]; ok {
			declared = true
			break
		}
	}
	if !declared {
		// §3.5: the atom reuses the aggregate family's field resolution, so a
		// misspelled field is refused, never a silent false.
		c.add(belayerr.AggField(line, col, recv+".has", field, c.declaredRowsFields()))
		return BoolType(), true
	}
	return BoolType(), true
}

// hasGuardReceiver splits a has-guard citation's dotted callee into the
// receiver path: `row.has` names receiver `row`; `x.row.has` names `x.row`.
// A callee that does not end in the `has` word returns "".
func hasGuardReceiver(name string) string {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 || name[dot+1:] != "has" {
		return ""
	}
	return name[:dot]
}

// receiverRowType resolves a has-guard receiver's value type: a plain local
// through the scope, a dotted chain through the field-access resolver. An
// unresolvable receiver is Unknown, which the caller refuses (falling through
// to the ordinary citation paths).
func receiverRowType(c *checker, scope *Scope, recv string, line, col int) Type {
	if !strings.Contains(recv, ".") {
		if sym, ok := scope.Lookup(recv); ok {
			return sym.Type
		}
		return UnknownType()
	}
	return c.fieldAccessType(scope, recv, line, col)
}

// checkHasValuePosition refuses the has-guard cited as a value (record-surface
// arc I4, §3.5): `row.has(.field)` is a when-condition citation proven by the
// checker, never a Bool value a comparison could consume. The gate mirrors
// checkHasCitation's receiver gate exactly, so the same spelling is admissible
// in a condition and refused in value position.
func (c *checker) checkHasValuePosition(scope *Scope, x *syntax.CallBodyExpr, sym *syntax.SymExpr) {
	recv := hasGuardReceiver(sym.Name)
	if recv == "" || len(x.Args) != 1 || len(c.rowsSchemas) == 0 {
		return
	}
	atom, ok := x.Args[0].(*syntax.AtomExpr)
	if !ok {
		return
	}
	field := strings.TrimPrefix(atom.Name, ".")
	if field == "" || typeHead(receiverRowType(c, scope, recv, x.Line, x.Col).Text) != "Row" {
		return
	}
	c.add(belayerr.HasGuardValue(x.Line, x.Col, recv, field))
}

// rowRecordSchema resolves the rows schema a record literal names: the
// callee's head IS the schema selector (`Notes(title: "x")` names `notes`).
// Storage-generalization I2 pluralized the schema table, so the record
// constructor resolves BY NAME; a callee that names no rows schema returns nil
// and the caller falls through to ordinary expression checking (a declared
// struct construction or an unknown-symbol error), never a wrong-table read.
func (c *checker) rowRecordSchema(record *syntax.CallBodyExpr) *RowsSchema {
	sym, ok := record.Callee.(*syntax.SymExpr)
	if !ok {
		return nil
	}
	return c.rowsSchemas[sym.Name]
}

// keyedVerbSchema resolves the rows schema the table-unbound keyed verbs
// (`row_for_key`/`delete_for_key`) address at check time (record-surface arc
// I2): the one-shot keyed verbs take a Principal, so the table resolves the
// way the runtime's dbTableFor does — exactly one declared schema names it.
// With zero declared schemas (the runtime's declare-first refusal) or several
// (the runtime's ambiguity refusal), the judgment is the runtime's: ok=false
// and the key argument stays well-formedness-checked. `upsert_for` never uses
// this helper — its record literal names the table, so its keyless judgment
// is always check-time.
func (c *checker) keyedVerbSchema() (*RowsSchema, bool) {
	if len(c.rowsSchemas) == 1 {
		for _, rs := range c.rowsSchemas {
			return rs, true
		}
	}
	return nil, false
}

// checkRowRecord validates a row record literal for `insert`/`insert_for`
// against the rows schema the record's callee names. Without a schema the
// record stays unchecked and the runtime row guard is fail-closed; with a
// schema the record is held to the memberwise-construction rules exactly like
// a struct: every field named once, each value checked against the declared
// field type.
func (c *checker) checkRowRecord(fs *FunctionSummary, scope *Scope, record *syntax.CallBodyExpr, verb string, schema *RowsSchema) Type {
	if schema == nil {
		c.add(belayerr.Scope(record.Line, record.Col,
			verb+": no rows schema is declared; declare one with `rows <Name> { ... }` first"))
		return Type{Text: "Row"}
	}
	values := make(map[string]syntax.BodyExpr, len(record.Args))
	for _, a := range record.Args {
		na, ok := a.(*syntax.NamedArgExpr)
		if !ok {
			c.add(belayerr.Construction(record.Line, record.Col, schema.Name,
				"positional argument in a row record",
				"name each field: `"+schema.Name+"("+strings.Join(schema.Order, ": ..., ")+": ...)`"))
			continue
		}
		if _, declared := schema.Fields[na.Name]; !declared {
			c.add(belayerr.AggField(na.Line, na.Col, verb, na.Name, schema.Order,
				belayerr.DidYouMean(na.Name, schema.Order)...))
			continue
		}
		if _, dup := values[na.Name]; dup {
			c.add(belayerr.Construction(na.Line, na.Col, schema.Name,
				"field `"+na.Name+"` is given more than once"))
			continue
		}
		values[na.Name] = na.Value
	}

	// Field values are checked in declaration order so diagnostics are stable.
	// The required set is the non-nullable fields (record-surface arc I4,
	// design-record-surface §3.3): a `?` field is OPTIONAL in the record
	// literal — its omission is legal and the wire omits the key — while a
	// non-nullable field's omission still refuses. Presence rules otherwise
	// unchanged: a nullable field named twice is still the duplicate refusal,
	// and a value named is checked against the declared INNER type (absence is
	// not a value, so the type is never widened).
	required := make([]string, 0, len(schema.Order))
	for _, name := range schema.Order {
		if !schema.Nullable[name] {
			required = append(required, name)
		}
	}
	for _, name := range schema.Order {
		v, ok := values[name]
		if !ok {
			if schema.Nullable[name] {
				// The §3.3 relaxation: a nullable field's omission is legal.
				// The constructed record simply lacks the key; the read-back
				// side proves presence with the has-guard before any access.
				continue
			}
			if len(required) == len(schema.Order) {
				c.add(belayerr.Construction(record.Line, record.Col, schema.Name,
					"missing field `"+name+"`",
					"every field is required: "+strings.Join(schema.Order, ", ")))
			} else {
				c.add(belayerr.Construction(record.Line, record.Col, schema.Name,
					"missing field `"+name+"`",
					"every non-nullable field is required: "+strings.Join(required, ", "),
					"a `?` field is optional in the record literal: its absence is the key's omission on the wire"))
			}
			continue
		}
		want := schema.Fields[name]
		// The Secret<String> seam admission (§9.2.3, I7): the record
		// constructor IS the db seam, so a Secret field's value is checked as
		// the plain String the wire will carry — a clean String flows in and
		// the child envelopes it at rest, while the existing flow rules keep
		// working unchanged: a Tainted value is FlowTainted (E_TAINT) and a
		// Secret value is FlowLeak (E_SECRET_LEAK), exactly as at any plain
		// String position — the seam accepts the app's own plaintext value,
		// never an already-restricted one.
		if inner, ok := want.SecretInner(); ok && want.IsSecret() && inner.Text == "String" {
			want = Type{Text: "String"}
		}
		where := "field `" + name + "` of `" + schema.Name + "`"
		got := c.checkExpr(fs, scope, v, want, where)
		if !c.checkFlowAt(scope, v, got, want, record.Line, record.Col, where) {
			continue
		}
	}
	return Type{Text: "Row"}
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

// dbReceiver is one method-bearing db receiver: the table-unbound `DbScope<S>`
// (minted by `db.scoped(p)`) or the table-scoped `DbTable<T, S[, Write]>`
// handle (storage-generalization I2, minted by `Notes.scoped(p)`). The verb
// surface is shared; the receiver decides the write-view spelling, the narrow
// result, and whether a rows schema is bound (schema-aware field and record
// checking rides the handle, per the I2 ruling — a plain DbScope stays
// dynamic).
type dbReceiver struct {
	// kind is "DbScope" or "DbTable": the head the diagnostics name.
	kind string
	// table is the rows-schema name the handle carries (DbTable only).
	table string
	// scopes is the receiver's declared scope union.
	scopes []string
	// write is the write bit.
	write bool
	// schema is the rows schema bound to the receiver, or nil when the
	// receiver is table-unbound and aggregate field atoms stay dynamic.
	schema *RowsSchema
}

// scopeText renders the receiver's scope union for diagnostics; an empty union
// keeps the design's `S` placeholder.
func (r dbReceiver) scopeText() string {
	text := strings.Join(r.scopes, " | ")
	if len(r.scopes) == 0 {
		text = "S"
	}
	return text
}

// writeView spells the write view a read-only receiver's mutating verb asks
// for: `DbScope<S, Write>` or `DbTable<T, S, Write>`.
func (r dbReceiver) writeView() string {
	if r.kind == "DbTable" {
		return "DbTable<" + r.table + ", " + r.scopeText() + ", Write>"
	}
	return "DbScope<" + r.scopeText() + ", Write>"
}

// narrowType is `narrow`'s result: the same receiver with only the Write bit
// dropped (R6 rule 3 — narrow never changes the scope, and on a handle it
// never changes the table either).
func (r dbReceiver) narrowType() Type {
	if r.kind == "DbTable" {
		return Type{Text: "DbTable<" + r.table + ", " + r.scopeText() + ">"}
	}
	return Type{Text: "DbScope<" + r.scopeText() + ">"}
}

// checkDbReceiverMethod types a method call on a db receiver. The receiver is
// a local value, not an authority handle; its surface is the scope's own verbs.
// The body is shared by checkScopeMethod (the table-unbound DbScope) and
// checkTableMethod (the table-scoped DbTable handle); the receiver descriptor
// carries the only differences.
func (c *checker) checkDbReceiverMethod(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, method string, r dbReceiver) Type {
	key, keyOK := c.scopeKeyForScopes(r.scopes)
	switch method {
	case "rows":
		c.expectArgs(x, method, 0)
		return ListType(Type{Text: "Row"})
	case "rows_since":
		// R2: the scoped range query. `t` is an epoch-millis Int lower bound; the
		// result is the scope's visible rows at/after t.
		c.expectArgs(x, method, 1)
		if len(x.Args) == 1 {
			c.checkExpr(fs, scope, x.Args[0], IntType(), "argument to `rows_since`")
		}
		return ListType(Type{Text: "Row"})
	case "count":
		c.expectArgs(x, method, 0)
		return IntType()
	case "sum", "avg", "min", "max":
		// IT-3: the aggregate family beside count. The receiver is the scope,
		// so the scope does the proving; the field is an atom selector. A bad
		// field is a runtime E_RUNTIME while the receiver is table-unbound;
		// with a schema bound to the receiver (the DbTable handle) it becomes
		// E_AGG_FIELD at check time (Q5 phase 2, storage-generalization I2).
		c.expectArgs(x, method, 1)
		c.checkAggField(fs, scope, x, 0, method, aggValueField, r.schema)
		if method == "sum" {
			return IntType()
		}
		return ResultType(IntType(), LookupErrorType())
	case "count_by", "sum_by", "avg_by", "min_by", "max_by":
		// IT-3 phase 2: the fused grouped family. The receiver is the scope, so
		// the row set is exactly rows()'s set. The result is Map<String, Int>
		// with keys sorted at run time; the group field is checked before the
		// folded value field.
		if method == "count_by" {
			c.expectArgs(x, method, 1)
		} else {
			c.expectArgs(x, method, 2)
		}
		c.checkAggField(fs, scope, x, 0, method, aggGroupField, r.schema)
		if method != "count_by" {
			c.checkAggField(fs, scope, x, 1, method, aggValueField, r.schema)
		}
		return MapType(StringType(), IntType())
	case "row":
		c.expectArgs(x, method, 1)
		c.checkScopedKey(fs, scope, x, 0, method, key, keyOK, UnknownType())
		return ResultType(Type{Text: "Row"}, LookupErrorType())
	case "update":
		c.expectArgs(x, method, 2)
		if !r.write {
			c.add(belayerr.Scope(x.Line, x.Col,
				"the receiver is read-only; `update` needs `"+r.writeView()+"` (R6)",
				"derive it from `p: Principal<R, Write>`",
				"the write bit is minted only by `identity.verify_csrf`"))
		}
		c.checkScopedKey(fs, scope, x, 0, method, key, keyOK, UnknownType())
		if len(x.Args) > 1 {
			c.checkExpr(fs, scope, x.Args[1], UnknownType(), "row argument to `update`")
		}
		return ResultType(Type{Text: "Row"}, Type{Text: "DbError"})
	case "insert":
		c.expectArgs(x, method, 1)
		if !r.write {
			c.add(belayerr.Scope(x.Line, x.Col,
				"the receiver is read-only; `insert` needs `"+r.writeView()+"` (R6)",
				"derive it from `p: Principal<R, Write>`",
				"the write bit is minted only by `identity.verify_csrf`"))
		}
		if len(x.Args) > 0 {
			if record, ok := x.Args[0].(*syntax.CallBodyExpr); ok {
				// The record literal names its own table (`Notes(...)`); the
				// schema resolves by that name, not by the receiver. A callee
				// that names no rows schema falls through to ordinary
				// expression checking.
				if schema := c.rowRecordSchema(record); schema != nil {
					c.checkRowRecord(fs, scope, record, method, schema)
				} else {
					c.checkExpr(fs, scope, x.Args[0], UnknownType(), "row argument to `insert`")
				}
			} else {
				c.checkExpr(fs, scope, x.Args[0], UnknownType(), "row argument to `insert`")
			}
		}
		return ResultType(Type{Text: "Row"}, Type{Text: "DbError"})
	case "delete":
		c.expectArgs(x, method, 1)
		if !r.write {
			c.add(belayerr.Scope(x.Line, x.Col,
				"the receiver is read-only; `delete` needs `"+r.writeView()+"` (R6)",
				"derive it from `p: Principal<R, Write>`",
				"the write bit is minted only by `identity.verify_csrf`"))
		}
		c.checkScopedKey(fs, scope, x, 0, method, key, keyOK, UnknownType())
		return ResultType(UnitType(), Type{Text: "DbError"})
	case "narrow":
		c.expectArgs(x, method, 0)
		// R6 rule 3: narrow may only drop the Write bit, never change S.
		return r.narrowType()
	}
	c.add(belayerr.Scope(x.Line, x.Col,
		"`"+r.kind+"` has no method `"+method+"`",
		"available: rows, rows_since(t), row(id), count, update(id, row), insert(row), delete(id), narrow",
		"row access is always through the scope derived from the Principal"))
	return UnknownType()
}

// checkScopeMethod types a method call on a `DbScope<S>` value. The receiver is
// a local value, not an authority handle; its surface is the scope's own verbs.
// schema is the rows schema bound to the receiver, or nil: a DbScope is
// table-unbound, so its aggregate field atoms stay dynamic (the I2 ruling —
// schema-aware checking rides the DbTable handle, never the plain scope).
func (c *checker) checkScopeMethod(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, info dbScopeInfo, method string, schema *RowsSchema) Type {
	return c.checkDbReceiverMethod(fs, scope, x, method, dbReceiver{
		kind:   "DbScope",
		scopes: info.Scopes,
		write:  info.Write,
		schema: schema,
	})
}

// checkTableMethod types a method call on the table-scoped `DbTable<T, S[, Write]>`
// handle minted by `Notes.scoped(p)` (storage-generalization I2). The verb
// surface is the DbScope's, and the rows schema bound to the handle — the same
// table the claim's Table field attests — makes the aggregate field atoms and
// the insert row records schema-aware.
func (c *checker) checkTableMethod(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, info dbTableInfo, method string) Type {
	return c.checkDbReceiverMethod(fs, scope, x, method, dbReceiver{
		kind:   "DbTable",
		table:  info.Table,
		scopes: info.Scopes,
		write:  info.Write,
		schema: c.rowsSchemas[info.Table],
	})
}

// checkTableScopedMint types the table-scoped handle mint `Notes.scoped(p)`
// (storage-generalization §8.1): the rows schema's name is the receiver head,
// `scoped` is the verb, and the handle binds the table at creation. The scope
// arithmetic is exactly `db.scoped(p)`'s — the same Principal argument, the
// same role-to-scope resolution, the same R6-rule-4 refusal — only the result
// carries the table, which is what makes the handle's later verbs schema-aware.
func (c *checker) checkTableScopedMint(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, schema *RowsSchema) Type {
	c.expectArgs(x, "scoped", 1)
	info, ok := c.checkPrincipalArg(fs, scope, x, 0, "scoped")
	if !ok {
		return UnknownType()
	}
	c.scopeDerived = true
	scopeText, missing := c.scopeForRoles(info.Roles)
	if len(missing) > 0 {
		c.add(belayerr.Scope(x.Line, x.Col,
			"role `"+missing[0]+"` has no data scope (R6 rule 4)",
			"declare it first: `scope "+missing[0]+"(id: Int) for "+missing[0]+"`",
			"a role with no scope cannot reach rows at all",
			"an admin is an ordinary named scope, not an exemption"))
		return UnknownType()
	}
	if info.Write {
		return Type{Text: "DbTable<" + schema.Name + ", " + scopeText + ", Write>"}
	}
	return Type{Text: "DbTable<" + schema.Name + ", " + scopeText + ">"}
}

// checkScopedKey checks a scoped row key against the scope's declared key
// type. When the key type is unresolvable (an unmapped role or scopes with
// disagreeing keys), fallback preserves the old well-formedness check and no
// E_SCOPE is invented. A resolvable key that does not match is E_SCOPE naming
// the declared type; the request id is a key within the scope, never an owner
// id.
func (c *checker) checkScopedKey(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, idx int, method string, key Type, keyOK bool, fallback Type) {
	if idx >= len(x.Args) {
		return
	}
	line, col := exprPos(x.Args[idx])
	if !keyOK {
		c.checkExpr(fs, scope, x.Args[idx], fallback, "row key of `"+method+"`")
		return
	}
	got := c.checkExpr(fs, scope, x.Args[idx], UnknownType(), "row key of `"+method+"`")
	if got.Unknown || got.String() == key.String() {
		return
	}
	c.add(belayerr.Scope(line, col,
		"row key has type `"+got.String()+"`, but the scope declares key `"+key.String()+"` (R6)",
		"a scoped row verb takes exactly the scope key `"+key.String()+"`",
		"the request id is a key within the scope, never an owner id"))
}

// --- R7: the world blanket and route policy ------------------------------

// routeParamCleanString reports whether a request-bound parameter is declared
// as a bare clean `String` (or has one as a union alternative). Such a
// parameter would accept hostile HTTP text as trusted: RUN-1 refuses it at
// check time. `Tainted<String>`, typed scalars, and authority parameters are
// not clean strings.
func routeParamCleanString(t *syntax.Type) bool {
	if t == nil {
		return false
	}
	if t.Kind == syntax.TypeUnion {
		for _, alt := range t.Union {
			if routeParamCleanString(alt) {
				return true
			}
		}
		return false
	}
	return t.Kind == syntax.TypeName && t.Name == "String"
}

// routeIdentityInfo summarizes a route's principal parameters.
func routeIdentityInfo(params []syntax.Param) (has, write bool) {
	for _, p := range params {
		info := principalTypeInfo(FromSyntax(p.Type).String())
		if !info.OK {
			continue
		}
		has = true
		write = write || info.Write
	}
	return has, write
}

// hasSessionParam reports whether a route carries a Session in any position.
func hasSessionParam(params []syntax.Param) bool {
	for _, p := range params {
		if containsHead(p.Type, "Session") {
			return true
		}
	}
	return false
}

// onlyGuestSessions reports whether every Session parameter is the pre-login
// `Session<Guest>` state. The login route is the one public route allowed to
// carry it.
func onlyGuestSessions(params []syntax.Param) bool {
	found := false
	for _, p := range params {
		if !containsHead(p.Type, "Session") {
			continue
		}
		found = true
		if !sessionIsGuest(p.Type) {
			return false
		}
	}
	return found
}

// sessionIsGuest reports whether a Session type names the Guest state at every
// union alternative.
func sessionIsGuest(t *syntax.Type) bool {
	if t == nil {
		return false
	}
	if t.Kind == syntax.TypeUnion {
		for _, alt := range t.Union {
			if !sessionIsGuest(alt) {
				return false
			}
		}
		return true
	}
	if t.Kind != syntax.TypeName || t.Name != "Session" {
		return false
	}
	if len(t.Args) == 0 {
		return true
	}
	state := t.Args[0]
	return state.Kind == syntax.TypeName && state.Name == "Guest"
}

// hasIdentitySource reports whether a route parameter is an Identity
// capability/interface.
func (c *checker) hasIdentitySource(params []syntax.Param) bool {
	for _, p := range params {
		typ := FromSyntax(p.Type)
		if !c.auth.IsAuthority(typ) {
			continue
		}
		head, ok := c.auth.HeadOf(typ)
		if !ok {
			continue
		}
		for _, name := range c.auth.ClosureNames(head) {
			if name == "Identity" {
				return true
			}
		}
	}
	return false
}

// isLoginRoute recognizes the login template: `public`, a state-changing
// method, the pre-login Guest session, and the Identity source. Its only state
// change is the session mint inside the audited core, so it is the documented
// `public` write exception.
func (c *checker) isLoginRoute(x *syntax.RouteDecl) bool {
	return x.Public && x.Method != "GET" && onlyGuestSessions(x.Params) && c.hasIdentitySource(x.Params)
}

// hasAtMost reports whether the declaration declares the `at_most` policy
// clause `public_write` requires.
func hasAtMost(contracts []syntax.Contract) bool {
	for _, ct := range contracts {
		if ct.Verb.Name == "at_most" {
			return true
		}
	}
	return false
}

// checkRoutePolicy applies R7 and the M36b session typestate to one route.
// Every route is identity-required by default; `public` (read-only anonymous)
// and `public_write` (a named anonymous write) are the only exceptions, and
// both are enumerated by the derived route law.
func (c *checker) checkRoutePolicy(x *syntax.RouteDecl, site syntax.DeclSite) {
	hasP, writeP := routeIdentityInfo(x.Params)
	routeName := x.Path
	anonymous := x.Public || x.PublicWrite

	// RUN-1: a request-bound string parameter is hostile by definition. It
	// must enter as `Tainted<String>`; a bare `String` would launder HTTP input
	// into a trusted position at the declaration. Typed parameters (`Int`,
	// `Bool`) parse from the request and need no taint mark.
	for _, p := range x.Params {
		typ := FromSyntax(p.Type)
		if typ.Unknown || c.auth.IsAuthority(typ) || containsHead(p.Type, "Session") || containsHead(p.Type, "Principal") {
			continue
		}
		if routeParamCleanString(p.Type) {
			c.add(belayerr.RouteParamTaint(site.Line, site.Col, x.Method+" "+x.Path, p.Name))
		}
	}

	// 1. Identity is the default. A route with no Principal must say why.
	if !hasP {
		if param, typ, boundBy, ok := c.boundParam(x.Params); ok {
			if anonymous {
				c.add(belayerr.SessionErr(site.Line, site.Col,
					"`"+x.Method+" "+routeName+"` is anonymous but takes identity-bound `"+param+": "+typ+"` (R7)",
					"a public/public_write route cannot carry an identity-bound capability",
					"remove `"+param+"`, or add `p: Principal<Role>` and drop the public mark",
					"the bound interface is `"+boundBy+"`"))
			} else {
				role := "Role"
				if roles := c.roleNames(); len(roles) > 0 {
					role = roles[0]
				}
				c.add(belayerr.NoIdentity(site.Line, site.Col,
					"route `"+routeName+"`", param, typ, boundBy,
					"add `p: Principal<"+role+">` (the identity enters at a parameter)",
					"or mark the route `public` if it serves no per-user data",
					"`binds_identity` is declared on `"+boundBy+"`: the capability alone is not authority to read rows"))
			}
		} else if !anonymous {
			hints := []string{}
			if roles := c.roleNames(); len(roles) > 0 {
				hints = append(hints, "declared roles: "+strings.Join(roles, ", "))
			}
			c.add(belayerr.NoIdentityRoute(site.Line, site.Col, x.Method+" "+routeName, hints...))
		}
	}

	// 2. A public route is genuinely anonymous.
	if x.Public && hasP {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"route `"+routeName+"` is marked `public` but declares a Principal",
			"a public route cannot require identity: remove one",
			"`public` means read-only anonymous; per-user data takes a Principal"))
	}
	if anonymous && hasSessionParam(x.Params) {
		// The login template is the one allowed anonymous Session: it carries
		// the pre-login Guest state and mints the authenticated session inside
		// the audited core. Any other anonymous Session is E_SESSION.
		login := x.Public && onlyGuestSessions(x.Params) && c.hasIdentitySource(x.Params)
		if !login {
			c.add(belayerr.SessionErr(site.Line, site.Col,
				"anonymous route `"+routeName+"` takes a `Session` (R7)",
				"a public/public_write route may not read a session: E_SESSION",
				"the login route is `public` and mints its session inside the audited core",
				"signup/reset is `public_write` with Tainted inputs and Identity"))
		}
	}

	// 3. The CSRF write bit is the state-changing route's authority.
	if x.Method == "GET" && hasP && writeP {
		c.add(belayerr.SessionErr(site.Line, site.Col,
			"GET route `"+routeName+"` declares a write principal (E_SESSION)",
			"a GET must be safe: use `Principal<Role>`",
			"a write needs a non-GET method and `identity.verify_csrf`"))
	}
	if x.Method != "GET" && hasP && !writeP {
		c.add(belayerr.SessionErr(site.Line, site.Col,
			"state-changing route `"+routeName+"` declares a read principal (E_SESSION)",
			"use `p: Principal<Role, Write>`; the harness mints it only from a CSRF-verified session",
			"the login template calls `identity.verify_csrf(session, token)` for unsafe methods"))
	}

	// 4. `public_write` is a recognized declaration, never an ambient default.
	// The login template is the documented `public` write exception: its only
	// state change is the session mint inside the audited core.
	if x.Public && x.Method != "GET" && !c.isLoginRoute(x) {
		c.add(belayerr.SessionErr(site.Line, site.Col,
			"state-changing route `"+routeName+"` is marked only `public` (E_SESSION)",
			"mark it `public_write` and name its write authority",
			"`public` is read-only anonymous; an anonymous write is a visible declaration"))
	}
	if x.PublicWrite {
		if x.Method == "GET" {
			c.add(belayerr.SessionErr(site.Line, site.Col,
				"`public_write` route `"+routeName+"` is a GET (E_SESSION)",
				"an anonymous write needs a non-GET method",
				"a safe anonymous read is `public`"))
		}
		if !hasAtMost(x.Contracts) {
			c.add(belayerr.SessionErr(site.Line, site.Col,
				"`public_write` route `"+routeName+"` declares no rate policy (E_SESSION)",
				"add `requires at_most(N, subject)` so the anonymous write is bounded",
				"an anonymous write must carry its rate limit and audit"))
		}
		for _, p := range x.Params {
			typ := FromSyntax(p.Type)
			if typ.Unknown || c.auth.IsAuthority(typ) || containsHead(p.Type, "Session") || containsHead(p.Type, "Principal") {
				continue
			}
			// M40/F1: "clean input" is recursive. A clean `List<String>`, a
			// `Map<String, ...>`, or a declared record with an untainted
			// String field is as untrusted as a bare `String`; only the
			// `Tainted`/`taint` marking makes an anonymous input honest.
			if c.cleanPublicInput(typ.Text, nil) {
				c.add(belayerr.SessionErr(site.Line, site.Col,
					"`public_write` route `"+routeName+"` takes a clean `String` (`"+p.Name+": "+typ.String()+"`, E_SESSION)",
					"anonymous inputs are untrusted: declare them `Tainted<String>` (or `List<Tainted<String>>`)",
					"the audited core validates the credential, not the route"))
			}
		}
	}
}

// RouteLaw renders the derived central law: the route enumeration itself is the
// proof that no route is unaccounted. It is computed from declarations, never
// authored, so it cannot be forgotten or weakened.
func RouteLaw(files ...*syntax.File) string {
	// D-DISPATCH: the law reads the SAME derivation the interpreter uses to
	// dispatch a route. The enumeration is the proof; there is no second list
	// that could drift from it.
	total, public, publicWrite := 0, 0, 0
	for _, e := range syntax.RouteEntries(files...) {
		total++
		if e.Decl.Public {
			public++
		}
		if e.Decl.PublicWrite {
			publicWrite++
		}
	}
	return fmt.Sprintf("no_route_without_identity: %d routes, %d public, %d public_write, all accounted",
		total, public, publicWrite)
}

// recordScopeProvenance records a `scoped_to` contract as discharged BY SCOPE
// when the body derived a scope from a Principal. This is the M36b provenance
// elaboration: the claim no longer becomes an unproven obligation. The
// provider's filter correctness remains the audited boundary.
func (c *checker) recordScopeProvenance(contracts []syntax.Contract) {
	if !c.scopeDerived || len(c.summary.Functions) == 0 {
		return
	}
	fs := &c.summary.Functions[len(c.summary.Functions)-1]
	for _, ct := range contracts {
		if ct.Verb.Name != "scoped_to" && !strings.Contains(ct.Canonical(), "scoped_to") {
			continue
		}
		fs.ScopeProven = append(fs.ScopeProven, ct.Canonical())
	}
}

// checkScopeWiden reports R6 widening/escape when a DbScope value flows into a
// position that is not the same scope (or a narrowed read view of it).
func (c *checker) checkScopeWiden(line, col int, got, want Type, where string) bool {
	gotInfo := dbScopeTypeInfo(got.String())
	if !gotInfo.OK {
		return false
	}
	wantInfo := dbScopeTypeInfo(want.String())
	if want.Unknown {
		// M40: fail closed. A scope flowing into an untyped/opaque position is
		// still an escape, not a silent permission: the destination may copy
		// it into a record, a container, or a task whose lifetime outlives the
		// request. Only an explicit, same-scope destination is safe.
		hints := []string{
			"a `DbScope` may not flow into an untyped or opaque position (R6 rules 2 and 5)",
			"make the destination explicit: pass it to a callee whose parameter is the same DbScope",
			"or use the scope's own verbs in this body and never store or return it",
		}
		if where != "" {
			hints = append(hints, "scope escapes in "+where)
		}
		c.add(belayerr.Scope(line, col,
			"a `"+got.String()+"` cannot flow into an untyped position (R6 rules 2 and 5)", hints...))
		return true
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

// checkScopeEscape rejects a sealed db authority in return position. A scope
// (or the table-scoped DbTable handle, storage-generalization I2) is
// request-scoped: returning it would outlive the request that derived it
// (R6 rule 5).
func (c *checker) checkScopeEscape(ret *syntax.Type, site syntax.DeclSite, where string) {
	if ret == nil {
		return
	}
	if containsHead(ret, "DbScope") {
		c.add(belayerr.Scope(site.Line, site.Col,
			"a `DbScope` cannot be a return type ("+where+", R6 rule 5)",
			"a scope is request-scoped: pass the row, not the scope",
			"the scope is derived from a Principal inside the handler"))
	}
	if containsHead(ret, "DbTable") {
		c.add(belayerr.Scope(site.Line, site.Col,
			"a `DbTable` cannot be a return type ("+where+", R6 rule 5)",
			"a table-scoped handle is request-scoped: pass the row, not the handle",
			"the handle is derived from `Notes.scoped(p)` inside the handler"))
	}
	// F-I: the same R6-rule-5 refusal for the sealed NetHost scoped client.
	if containsHead(ret, "NetHost") {
		c.add(belayerr.Scope(site.Line, site.Col,
			"a `NetHost` cannot be a return type ("+where+", R6 rule 5)",
			"a NetHost is request-scoped: pass the client's result, not the client",
			"the client is derived from `net.host(...)` inside the handler"))
	}
}

// chanOfSealed returns the sealed head (DbScope, DbTable, or NetHost) nested
// inside a `chan<...>` type, or "". A channel of a sealed authority is a
// storage position (F-I): the value could outlive the request that minted it.
func chanOfSealed(t *syntax.Type) string {
	if t == nil {
		return ""
	}
	if t.Kind == syntax.TypeName && t.Name == "chan" && len(t.Args) == 1 {
		for _, head := range []string{"DbScope", "DbTable", "NetHost"} {
			if containsHead(t.Args[0], head) {
				return head
			}
		}
	}
	for _, a := range t.Args {
		if s := chanOfSealed(a); s != "" {
			return s
		}
	}
	if t.Kind == syntax.TypeUnion {
		for _, u := range t.Union {
			if s := chanOfSealed(u); s != "" {
				return s
			}
		}
	}
	return ""
}

// declStoresNetHost reports whether the named declared type stores a NetHost,
// directly or through another declared type. A NetHost is requested-scope
// authority; like DbScope it must not be stored in a record field or an enum
// payload (it can be retained past the request that minted it).
func (c *checker) declStoresNetHost(name string, seen map[string]bool) bool {
	if seen == nil {
		seen = make(map[string]bool)
	}
	if seen[name] {
		return false
	}
	seen[name] = true
	info := c.types[name]
	if info == nil {
		return false
	}
	for _, f := range info.Fields {
		if c.typeTextStoresNetHost(f.Type.Text, seen) {
			return true
		}
	}
	for _, cs := range info.Cases {
		if cs.HasPayload && c.typeTextStoresNetHost(cs.PayloadType.Text, seen) {
			return true
		}
	}
	return false
}

func (c *checker) typeTextStoresNetHost(text string, seen map[string]bool) bool {
	if text == "" {
		return false
	}
	if canonicalTypeContainsHead(text, "NetHost") {
		return true
	}
	for _, alt := range splitUnion(text) {
		head, _ := splitTypeApp(alt)
		head = strings.TrimSpace(head)
		if head == "" || seen[head] {
			continue
		}
		if _, ok := c.types[head]; ok && c.declStoresNetHost(head, seen) {
			return true
		}
	}
	return false
}
