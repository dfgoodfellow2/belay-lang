package interp

import (
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// The M36c production identity backend. `AuthCore` is the runtime
// implementation of the Base `Identity` interface backed by the audited
// `go.auth_core` foreign. It is selected explicitly: a world/run that maps the
// foreign and declares it trusted (hash-pinned in .belay-audit) installs this
// backend; otherwise the gym's SeededIdentity remains the test tier.
//
// The foreign answers with AuthEvidence, never with identity: a plain record
// carrying status/subject/role/scope/expiry and an opaque session token. This
// file is the ONLY place that turns that evidence into a `SessionValue` or a
// `PrincipalValue`. That is the sealed mint the design describes, implemented
// next to the interface rather than as a Belay `impl` body: the language has no
// session/principal constructor, and inventing one would defeat the seal.
//
// Auth failures are VALUES (`AuthError.<case>`), never crashes (rule 10). A
// tampered token yields `AuthError.denied`; an expired one `AuthError.expired`.

// authCoreBackend binds the audited foreign declaration to the harness.
type authCoreBackend struct {
	decl    *syntax.ForeignDecl
	harness *Harness
}

// SetIdentityCore installs the production identity backend. The declaration is
// the audited `go.auth_core` seam; the harness must already map its binary.
// Installing a nil declaration returns to the seeded gym backend.
func (g *Gym) SetIdentityCore(decl *syntax.ForeignDecl) {
	if decl == nil || g.foreign == nil || !g.foreign.Has(decl.Name) {
		g.authCore = nil
		return
	}
	g.authCore = &authCoreBackend{decl: decl, harness: g.foreign}
}

// IdentityBackend names the active identity implementation for the run banner.
func (g *Gym) IdentityBackend() string {
	if g.authCore != nil {
		return "auth_core (audited foreign)"
	}
	return "seeded (gym test credentials)"
}

// callAuthCore dispatches one Identity method through the foreign. Arguments
// are positional by the declaration's parameter names, matching the harness
// protocol; the declaration is `(op, id, secret)` in the fixture.
func (c *gymCap) callAuthCore(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	g := c.g
	switch method {
	case "login":
		// AP-2b: mint for the VERIFIED principal. The route body verified the
		// credential (via `verify`), so the foreign's `mint` op takes the
		// subject and role and mints a token (the scope is looked up by subject).
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		ev, ferr := g.callCore("mint", p.User, p.Role, line, col)
		if ferr != nil {
			return nil, ferr
		}
		if status := coreRowString(ev, "status"); status != "ok" {
			return resultErrAuth(authCase(status)), nil
		}
		return resultOK(SessionValue{
			State:     coreRowString(ev, "role"),
			Role:      coreRowString(ev, "role"),
			User:      coreRowString(ev, "subject"),
			ExpiresAt: coreRowInt(ev, "expires_at"),
			Token:     coreRowString(ev, "token"),
		}), nil
	case "verify":
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		email, err := argString(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		secret, err := argCredential(c.kind, method, args, 1, line, col)
		if err != nil {
			return nil, err
		}
		ev, ferr := g.callCore("verify", email, secret, line, col)
		if ferr != nil {
			return nil, ferr
		}
		return g.principalFromEvidence(ev, line, col), nil
	case "bind":
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		// F-A-1: the interface gains a device_secret. The auth-core tier's bind
		// stays token-based (the audited foreign's own bind semantics); the
		// device-secret column is the gym/demo story. The second arg is the
		// evidence token the foreign resolves.
		if _, err := argString(c.kind, method, args, 0, line, col); err != nil {
			return nil, err
		}
		evidence, err := argString(c.kind, method, args, 1, line, col)
		if err != nil {
			return nil, err
		}
		ev, ferr := g.callCore("bind", evidence, "", line, col)
		if ferr != nil {
			return nil, ferr
		}
		return g.principalFromEvidence(ev, line, col), nil
	case "principal":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		session, err := argSession(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		ev, ferr := g.callCore("validate", session.Token, "", line, col)
		if ferr != nil {
			return nil, ferr
		}
		return g.principalFromEvidence(ev, line, col), nil
	case "verify_csrf":
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		session, err := argSession(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		token, err := argString(c.kind, method, args, 1, line, col)
		if err != nil {
			return nil, err
		}
		ev, ferr := g.callCore("verify_csrf", session.Token, token, line, col)
		if ferr != nil {
			return nil, ferr
		}
		if status := coreRowString(ev, "status"); status != "ok" {
			return resultErrAuth(authCase(status)), nil
		}
		return resultOK(SessionValue{
			State:     coreRowString(ev, "role"),
			Role:      coreRowString(ev, "role"),
			User:      coreRowString(ev, "subject"),
			Write:     true,
			ExpiresAt: coreRowInt(ev, "expires_at"),
			Token:     session.Token,
		}), nil
	case "logout":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		session, err := argSession(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		ev, ferr := g.callCore("destroy", session.Token, "", line, col)
		if ferr != nil {
			return nil, ferr
		}
		// Logout is idempotent; only an unavailable core is an error value.
		if status := coreRowString(ev, "status"); status == "unavailable" {
			return resultErrAuth("unavailable"), nil
		}
		return resultOK(UnitValue{}), nil
	case "revoke_lineage", "revoke_all":
		// AP-3 deviation: the production auth-core JWT store has no lineage
		// index and no subject -> token listing in v1, so lineage-wide and
		// holder-wide revocation are unavailable there. The gym and compiled
		// tiers implement both fully; the app can dispatch on `unavailable`.
		return resultErrAuth("unavailable"), nil
	}
	return nil, belayerr.Runtime(line, col, "capability `identity` has no method `"+method+"`")
}

// callCore invokes the foreign and requires an evidence object. A protocol
// failure (no binary, malformed reply) is E_FOREIGN; an auth failure is a
// status field inside the object.
func (g *Gym) callCore(op, a, b string, line, col int) (*RowValue, *belayerr.Err) {
	if g.authCore == nil {
		return nil, belayerr.Runtime(line, col, "identity backend is not installed")
	}
	args := make([]Value, len(g.authCore.decl.Params))
	for i := range g.authCore.decl.Params {
		switch i {
		case 0:
			args[i] = AtomValue("." + op)
		case 1:
			args[i] = StringValue(a)
		case 2:
			args[i] = StringValue(b)
		default:
			args[i] = StringValue("")
		}
	}
	v, err := g.authCore.harness.Call(g.authCore.decl, args, line, col)
	if err != nil {
		return nil, err
	}
	row, ok := v.(*RowValue)
	if !ok {
		return nil, belayerr.ForeignFailure(line, col, g.authCore.decl.Name,
			"the auth core did not return AuthEvidence",
			"the foreign must return exactly one evidence object")
	}
	return row, nil
}

// principalFromEvidence mints a Principal when the evidence is ok. A non-ok
// status becomes the matching AuthError value.
func (g *Gym) principalFromEvidence(ev *RowValue, line, col int) Value {
	if status := coreRowString(ev, "status"); status != "ok" {
		return resultErrAuth(authCase(status))
	}
	scope := evidenceScope(ev)
	return resultOK(PrincipalValue{
		Role:      coreRowString(ev, "role"),
		User:      coreRowString(ev, "subject"),
		School:    schoolFromScope(scope),
		ExpiresAt: coreRowInt(ev, "expires_at"),
	})
}

// evidenceScope reads the scope claim from evidence. The wire key is `scope`;
// the Belay `AuthEvidence` record spells the field `scope_value` because
// `scope` is a declaration keyword (M37). Prefer the wire key, fall back to the
// alias so either shape is read end to end.
func evidenceScope(ev *RowValue) string {
	if scope := coreRowString(ev, "scope"); scope != "" {
		return scope
	}
	return coreRowString(ev, "scope_value")
}

// authCase keeps an unexpected status from inventing an AuthError case: only
// the six declared cases are values; anything else is `denied`.
func authCase(status string) string {
	switch status {
	case "denied", "expired", "csrf", "locked", "missing", "unavailable":
		return status
	default:
		return "denied"
	}
}

func coreRowString(row *RowValue, name string) string {
	if row == nil {
		return ""
	}
	if s, ok := row.Fields[name].(StringValue); ok {
		return string(s)
	}
	if a, ok := row.Fields[name].(AtomValue); ok {
		return strings.TrimPrefix(string(a), ".")
	}
	return ""
}

func coreRowInt(row *RowValue, name string) int64 {
	if n, ok := rowInt(row, name); ok {
		return n
	}
	if s, ok := row.Fields[name].(StringValue); ok {
		n, _ := strconv.ParseInt(string(s), 10, 64)
		return n
	}
	return 0
}

// schoolFromScope reads the school identity out of a production scope string
// (`School(sch1)`). The scope is configuration from the audited provisioning
// map, never a request value; an unrecognized shape yields "".
func schoolFromScope(scope string) string {
	if !strings.HasPrefix(scope, "School(") || !strings.HasSuffix(scope, ")") {
		return ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(scope, "School("), ")")
}
