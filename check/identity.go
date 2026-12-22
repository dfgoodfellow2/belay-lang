package check

import (
	"sort"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

func HasPrincipal(params []syntax.Param) bool {
	for _, p := range params {
		if hasPrincipalType(p.Type) {
			return true
		}
	}
	return false
}

// hasPrincipalType reports whether t is `Principal<...>` at the top level or
// as any union alternative.
func hasPrincipalType(t *syntax.Type) bool {
	if t == nil {
		return false
	}
	if t.Kind == syntax.TypeUnion {
		for _, alt := range t.Union {
			if hasPrincipalType(alt) {
				return true
			}
		}
		return false
	}
	return t.Kind == syntax.TypeName && t.Name == "Principal"
}

// sealedIdentityCtor returns the sealed head when a call's callee names one of
// the unforgeable identity types. `Principal(...)` and the parser-accepted
// `Principal<Role>(...)` are both forges; `DbScope`/`Session` are sealed for
// the same reason and keep the diagnostic future-proof for M36b. `DbTable` —
// the table-scoped handle (storage-generalization I2) — joins the set: a
// handle is minted only by `Notes.scoped(p)`, never by naming.
func sealedIdentityCtor(callee syntax.BodyExpr) (string, bool) {
	sym, ok := callee.(*syntax.SymExpr)
	if !ok {
		return "", false
	}
	switch sym.Name {
	case "Principal", "DbScope", "Session", "DbTable":
		return sym.Name, true
	}
	return "", false
}

// containsPrincipalType reports whether a type mentions `Principal` anywhere:
// as the head, as a union alternative, or as a type argument (notably
// `Result<Principal<R>, AuthError>`). It is kept for callers that specifically
// ask about Principals; the seam check uses sealedIdentityNameInType, which
// covers every sealed token (M36c).
func containsPrincipalType(t *syntax.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case syntax.TypeUnion:
		for _, alt := range t.Union {
			if containsPrincipalType(alt) {
				return true
			}
		}
		return false
	case syntax.TypeName:
		if t.Name == "Principal" {
			return true
		}
		for _, arg := range t.Args {
			if containsPrincipalType(arg) {
				return true
			}
		}
	}
	return false
}

// sealedIdentityNameInType returns the first sealed identity head mentioned
// anywhere in t, or "" when none is. The sealed set is `Principal`, `Session`,
// `DbScope`, and `DbTable` (the table-scoped handle, storage-generalization
// I2): identity and table-scoped authority do not cross the foreign seam in
// any position, including a Result payload (design §2.11, M36c).
func sealedIdentityNameInType(t *syntax.Type) string {
	if t == nil {
		return ""
	}
	switch t.Kind {
	case syntax.TypeUnion:
		for _, alt := range t.Union {
			if name := sealedIdentityNameInType(alt); name != "" {
				return name
			}
		}
		return ""
	case syntax.TypeName:
		if t.Name == "Principal" || t.Name == "Session" || t.Name == "DbScope" || t.Name == "DbTable" {
			return t.Name
		}
		for _, arg := range t.Args {
			if name := sealedIdentityNameInType(arg); name != "" {
				return name
			}
		}
	}
	return ""
}

// containsSealedIdentityType reports whether a type mentions any sealed
// identity token.
func containsSealedIdentityType(t *syntax.Type) bool {
	return sealedIdentityNameInType(t) != ""
}

// boundParam returns the first parameter whose type is raw identity-bound
// authority, with the marked interface that carries the property.
func (c *checker) boundParam(params []syntax.Param) (name, typ, boundBy string, ok bool) {
	if c.auth == nil {
		return "", "", "", false
	}
	for _, p := range params {
		t := FromSyntax(p.Type)
		if bound, by := c.auth.RawBound(t); bound {
			return p.Name, t.String(), by, true
		}
	}
	return "", "", "", false
}

// checkIdentityParams applies R3 to one declaration with parameters. where
// names the declaration for the diagnostic ("route `/student/:id/report`").
// public marks a route the author intentionally made anonymous; the hint then
// says the capability must be removed rather than the Principal added.
func (c *checker) checkIdentityParams(where string, params []syntax.Param, site syntax.DeclSite, public bool) {
	param, typ, boundBy, ok := c.boundParam(params)
	if !ok {
		return
	}
	if HasPrincipal(params) {
		return
	}
	hints := make([]string, 0, 4)
	if public {
		hints = append(hints,
			"the route is marked `public`, so it cannot take identity-bound authority: remove `"+param+"` or drop the `public` mark")
	} else {
		role := "Role"
		if roles := c.roleNames(); len(roles) > 0 {
			role = roles[0]
		}
		hints = append(hints, "add `p: Principal<"+role+">` (the identity enters at a parameter)")
	}
	hints = append(hints,
		"a route that serves no per-user data may be marked `public`; a route that does gets a Principal",
		"`binds_identity` is declared on `"+boundBy+"`: the capability alone is not authority to read rows")
	c.add(belayerr.NoIdentity(site.Line, site.Col, where, param, typ, boundBy, hints...))
}

// roleNames returns the declared role names, sorted, for diagnostics.
func (c *checker) roleNames() []string {
	out := make([]string, 0, len(c.roles))
	for name := range c.roles {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// roleListHint renders the declared roles as one did-you-mean-style hint.
func (c *checker) roleListHint() string {
	roles := c.roleNames()
	if len(roles) == 0 {
		return "no roles are declared yet: start with `role Student`"
	}
	return "declared roles: " + strings.Join(roles, ", ")
}
