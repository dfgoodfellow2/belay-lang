package interp

import (
	"sort"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// This file is RUN-1: route execution without sockets. A route is a checked fn
// body addressed by its declared HTTP coordinate. Execution reuses the entry
// binder and runEntryFunc, so there is no second evaluation semantics.
//
// Binding is the ratified D-ROUTE law:
//
//   - request parameters bind by name;
//   - a `Tainted<String>` parameter binds the request text as a plain
//     StringValue (taint is static: the declared type carries it into the body);
//   - a typed parameter (`Int`, `Bool`) parses or fails with a diagnostic that
//     names the route and the parameter;
//   - capabilities and sessions bind by declaration (a session starts Guest);
//   - `Principal<Role>` binds only from the harness (`--as`, or the annotation
//     fallback). Request data can NEVER construct one: the IDOR invariant is a
//     loud refusal, not a silent ignore.
//
// The dispatch table is Program.Routes, built from syntax.RouteEntries, the
// same derivation the checker's route law reads. No route runs that was not
// checked and enumerated (D-DISPATCH).

// RouteAuth is the harness-resolved identity for one HTTP request (RUN-2).
// The request cookie never enters the language: the transport adapter resolves
// its opaque token to a live SessionValue in this process's store and passes it
// here. A nil Session means the request carried no live session, so a
// `Session<...>` parameter binds Guest and a `Principal<...>` parameter is
// refused (the adapter preflights it to a 401 before the body runs).
//
// A nil *RouteAuth selects the non-socket RUN-1 binder unchanged.
type RouteAuth struct {
	Session *SessionValue
}

// RunRoute executes the declared route at method+path with the supplied
// request parameters. It is deterministic: the same program, route, params,
// and seed produce byte-identical output. It is the non-socket binder: no
// inbound cookie, so identity comes from the harness defaults exactly as in
// RUN-1. The socket listener calls RunRouteAuth instead.
func (in *Interp) RunRoute(method, path string, params map[string]string) (Value, *belayerr.Err) {
	return in.RunRouteAuth(method, path, params, nil)
}

// RunRouteAuth executes the declared route with a harness-resolved request
// identity (RUN-2/D-ROUTE). Transport changes; route semantics do not: the
// same dispatch table, binder, fuel, and task machinery run. auth is non-nil
// only from the HTTP adapter, where a live cookie session may bind a
// `Session<...>` parameter and is the ONLY source for a `Principal<...>`.
func (in *Interp) RunRouteAuth(method, path string, params map[string]string, auth *RouteAuth) (Value, *belayerr.Err) {
	return in.RunRouteAuthJSON(method, path, params, auth, nil)
}

// RunRouteAuthJSON is RunRouteAuth with a decoded JSON body for a route that
// declares one (T-1). The transport adapter decodes the request text into the
// neutral JSONValue tree and applies the byte/depth/array caps; this method
// binds the tree through the same schema binder the deterministic path uses.
// A nil body for a body-declaring route is a client fault, not a 500.
func (in *Interp) RunRouteAuthJSON(method, path string, params map[string]string, auth *RouteAuth, body *JSONValue) (Value, *belayerr.Err) {
	rt := in.prog.Route(method, path)
	if rt == nil {
		want := strings.ToUpper(strings.TrimSpace(method)) + " " + path
		hints := make([]string, 0, 3)
		if names := in.prog.RouteNames(); len(names) > 0 {
			hints = append(hints, "declared routes: "+strings.Join(names, ", "))
		} else {
			hints = append(hints, "this program declares no routes")
		}
		hints = append(hints,
			"pass `--route 'METHOD /path'` naming a declared route",
			"route parameters are supplied with `--param name=value`")
		return nil, belayerr.Runtime(1, 1,
			"no declared route matches `"+want+"`", hints...)
	}
	args, berr := in.bindRouteArgs(rt, params, auth, body)
	if berr != nil {
		return nil, berr
	}
	// T-3: re-read the route's declared page bound as a runtime guard. A
	// `requires` is a check-time assumption, not a proven claim (the prover
	// emits no VC for it), so this guard is the enforcement for a concrete
	// request: a client can still supply a subject above the cap, and an
	// over-cap page is a client fault, never a silent clamp. This runs after
	// binding and before any body effect, so the refusal is the same for `run`
	// and `serve`.
	if berr := in.enforceRouteBounds(rt, args); berr != nil {
		return nil, berr
	}
	// AP-3: the freshness window. A stale (or absent) session yields the stale
	// error VALUE, exactly as a body returning it would (403 over the socket).
	if stale, ok := in.enforceRouteFreshness(rt, auth); ok {
		return stale, nil
	}
	// SE-1: the secret door, after binding/bounds/freshness and before the
	// body. A route body is a fn body, so it meets the same admission rule
	// RunEntry enforces: no declared secret runs unprovisioned.
	if err := in.runSecretDoor(); err != nil {
		return nil, err
	}
	return in.runEntryFunc(rt.Fn, args)
}

// PrincipalNeed is one route parameter's Principal requirement at the
// transport boundary. The HTTP adapter preflights it against the live session
// before the body runs (RUN-2); the binder then repeats the check as a
// fail-closed backstop.
type PrincipalNeed struct {
	Role  string
	Write bool
}

// RouteAcceptsGuestSession reports whether a route binds a `Session<Guest>`
// parameter — the login shape the serve adapter's demo-tier attempt budget
// recognizes. It is signature metadata only: the binder still owns the state a
// session carries, and transport policy is not inferred from the route body.
func RouteAcceptsGuestSession(rt *Route) bool {
	if rt == nil || rt.Fn == nil {
		return false
	}
	for _, p := range rt.Fn.Params {
		if state, ok := sessionState(p.Type); ok && state == "Guest" {
			return true
		}
	}
	return false
}

// RoutePrincipalNeeds returns every Principal requirement in a route's
// signature, in parameter order. A route with none needs no socket identity.
func RoutePrincipalNeeds(rt *Route) []PrincipalNeed {
	if rt == nil || rt.Fn == nil {
		return nil
	}
	var out []PrincipalNeed
	for _, p := range rt.Fn.Params {
		if role, ok := principalRole(p.Type); ok {
			out = append(out, PrincipalNeed{Role: role, Write: principalWriteFlag(p.Type)})
		}
	}
	return out
}

// bindRouteArgs binds one route's parameters from the request map and the gym.
// It refuses request data aimed at an authority parameter: identity, a session,
// and capabilities are minted by the harness or declared, never by the request.
//
// auth non-nil is the RUN-2 socket binder. Its session is the only source for
// a Principal at the transport boundary: there is no `--as` fallback and no
// annotation-derived role over HTTP, so a missing or mismatched session is a
// denial (the adapter maps it to 401), never a fabricated identity.
func (in *Interp) bindRouteArgs(rt *Route, req map[string]string, auth *RouteAuth, jsonBody *JSONValue) ([]Value, *belayerr.Err) {
	fn := rt.Fn
	args := make([]Value, len(fn.Params))
	declared := make(map[string]bool, len(fn.Params))
	declaredList := make([]string, 0, len(fn.Params))

	for i, p := range fn.Params {
		declared[p.Name] = true
		declaredList = append(declaredList, p.Name+" ("+typeLabel(p.Type)+")")
		raw, supplied := req[p.Name]

		if p.Name == "body" && rt.BodyType != nil {
			// T-1: the declared JSON body is a separate namespace. It is never
			// supplied as request text; the transport decoded it into the
			// neutral tree and this binder walks the schema.
			if supplied {
				return nil, routeParamErr(rt, p.Name,
					"is the declared JSON body; it cannot be supplied as a request parameter",
					"send it as the request's JSON object instead").MarkJSONBodyFault()
			}
			if jsonBody == nil {
				return nil, routeParamErr(rt, p.Name,
					"is required: the route declares `body "+typeLabel(rt.BodyType)+"`, and the request carried no JSON body",
					"send an `application/json` object matching the schema").MarkJSONBodyFault()
			}
			v, err := in.bindBodyRecord(rt, rt.BodyType, *jsonBody, 0)
			if err != nil {
				return nil, err
			}
			args[i] = v
			continue
		}

		if role, ok := principalRole(p.Type); ok {
			if supplied {
				return nil, routeParamErr(rt, p.Name,
					"is `"+typeLabel(p.Type)+"`; identity is minted only by the harness (`--as`), never from request data")
			}
			write := principalWriteFlag(p.Type)
			if auth != nil {
				// RUN-2: the socket's sealed mint. The Principal comes from
				// the live session the adapter resolved from the cookie, and
				// ONLY from it. There is deliberately no annotation fallback:
				// over HTTP that would fabricate an identity.
				if auth.Session == nil {
					return nil, routeParamErr(rt, p.Name,
						"requires an authenticated session, and the request carried none")
				}
				if auth.Session.Role != role {
					return nil, routeParamErr(rt, p.Name,
						"requires role `"+role+"`, and the request session is not authorized for it")
				}
				if write && !auth.Session.Write {
					return nil, routeParamErr(rt, p.Name,
						"requires a CSRF-verified write session, and the request session is read-only")
				}
				args[i] = in.gym.principalForSession(*auth.Session, write)
				continue
			}
			if in.gym.asRole != "" {
				args[i] = in.gym.principalForRole(in.gym.asRole, write)
			} else {
				args[i] = in.gym.PrincipalFor(p.Type, p.Name)
			}
			continue
		}
		if state, ok := sessionState(p.Type); ok {
			if supplied {
				return nil, routeParamErr(rt, p.Name,
					"is `"+typeLabel(p.Type)+"`; a session is bound by the gym, never from request data")
			}
			if auth != nil {
				// The socket binder hands over the live session when the
				// cookie resolved; otherwise the request is Guest. The
				// declared state is a static contract on what the body may
				// do, not a runtime filter: the store still owns the role.
				if auth.Session != nil {
					args[i] = *auth.Session
				} else {
					args[i] = SessionValue{State: "Guest"}
				}
				continue
			}
			args[i] = SessionValue{State: state}
			continue
		}
		if v, handled, berr := in.bindLoopHandle(p.Type, p.Name, rt.Fn.Line, rt.Fn.Col); handled {
			if berr != nil {
				return nil, berr
			}
			args[i] = v
			continue
		}
		if in.gym.Bindable(p.Type) {
			if supplied {
				return nil, routeParamErr(rt, p.Name,
					"is the capability `"+typeLabel(p.Type)+"`; capabilities bind by declaration, never from request data")
			}
			args[i] = in.gym.CapabilityFor(p.Type, p.Name)
			continue
		}
		if !supplied {
			return nil, routeParamErr(rt, p.Name,
				"was not supplied; pass `--param "+p.Name+"=...`",
				"declared parameters: "+strings.Join(declaredList, ", ")).MarkClientFault()
		}
		v, err := bindRequestValue(rt, p, raw)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}

	var unknown []string
	for name := range req {
		if !declared[name] {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, belayerr.Runtime(rt.Fn.Line, rt.Fn.Col,
			"route `"+rt.Label()+"` has no parameter `"+unknown[0]+"`",
			"declared parameters: "+strings.Join(declaredList, ", "),
			"supply only declared parameters with `--param name=value`").MarkClientFault()
	}
	return args, nil
}

// enforceRouteBounds applies a route's declared `requires at_most(N, subject)`
// policy as a fail-closed runtime guard (T-3). A bare `requires` is a
// check-time ASSUMPTION, not a proven claim: the prover emits no VC for it (it
// has nothing to refute). This guard is therefore the enforcement for the
// concrete request. A client can supply a subject above the cap, and an
// over-cap page is refused (a client fault → 400 over the socket, `E_RUNTIME`
// under `belay run`), never silently clamped.
//
// The enforced shape is: a plain citation (no compound claim), the `at_most`
// verb, and a cap and subject that each name either an integer literal or a
// bound `Int` parameter. A symbolic cap (`at_most(limit, n)`) is resolved
// against the concrete request values, because both operands are already bound
// before the body runs. Named arguments are accepted when they spell the
// conventional `cap`/`subject` labels. A compound claim, a non-`Int` operand,
// or a cap that cannot be resolved is left unenforced by this guard; the
// boundary is stated rather than claimed as proof.
func (in *Interp) enforceRouteBounds(rt *Route, args []Value) *belayerr.Err {
	for _, c := range rt.Contracts {
		if c.Kind != syntax.ContractRequires || c.Claim != nil {
			continue
		}
		if c.Verb.Name != "at_most" || !c.Verb.HasArgs || len(c.Verb.Args) != 2 {
			continue
		}
		capArg, subjArg, ok := atMostOperands(c.Verb.Args)
		if !ok {
			continue
		}
		if subjArg.Kind != syntax.ArgSym {
			continue
		}
		subject, ok := routeIntParam(rt, args, subjArg.Value)
		if !ok {
			continue
		}
		cap, ok := routeCapValue(rt, args, capArg)
		if !ok {
			continue
		}
		if subject > cap {
			return belayerr.Runtime(rt.Fn.Line, rt.Fn.Col,
				"route `"+rt.Label()+"` parameter `"+subjArg.Value+"` = "+
					strconv.FormatInt(subject, 10)+
					" exceeds its declared bound `at_most("+
					strconv.FormatInt(cap, 10)+", "+subjArg.Value+")`",
				"supply `"+subjArg.Value+"` at most "+strconv.FormatInt(cap, 10),
				"the bound is checked, not clamped: an over-cap page is a client fault").MarkClientFault()
		}
	}
	return nil
}

// atMostOperands identifies the cap and subject arguments of an `at_most`
// citation. Positional calls are `at_most(cap, subject)`; a named-argument call
// must use the conventional `cap`/`subject` (or `limit`/`value`) labels. Any
// other naming is outside the enforced shape.
func atMostOperands(args []syntax.Arg) (capArg, subjArg syntax.Arg, ok bool) {
	if args[0].Name == "" && args[1].Name == "" {
		return args[0], args[1], true
	}
	haveCap, haveSubj := false, false
	for _, a := range args {
		switch a.Name {
		case "cap", "limit", "bound":
			capArg, haveCap = a, true
		case "subject", "value", "subject_value":
			subjArg, haveSubj = a, true
		}
	}
	return capArg, subjArg, haveCap && haveSubj
}

// routeIntParam resolves a bound Int parameter to its concrete value.
func routeIntParam(rt *Route, args []Value, name string) (int64, bool) {
	for i, p := range rt.Fn.Params {
		if p.Name != name || i >= len(args) {
			continue
		}
		v, ok := args[i].(IntValue)
		if !ok {
			return 0, false
		}
		return int64(v), true
	}
	return 0, false
}

// routeCapValue reads the cap of an `at_most` citation: a positive integer
// literal, or a bound Int parameter resolved against the concrete arguments.
func routeCapValue(rt *Route, args []Value, capArg syntax.Arg) (int64, bool) {
	switch capArg.Kind {
	case syntax.ArgLiteral:
		if capArg.Lit != syntax.LitInt {
			return 0, false
		}
		n, err := strconv.ParseInt(strings.TrimSpace(capArg.Value), 10, 64)
		if err != nil {
			return 0, false
		}
		return n, true
	case syntax.ArgSym:
		return routeIntParam(rt, args, capArg.Value)
	}
	return 0, false
}

// bindBodyRecord binds one decoded JSON object to a declared body schema. It
// walks the declared type graph, so the taint and parse rules are the same
// facts the checker enforced: a string binds only through `Tainted<String>`
// and an Int only from an integer JSON number. Missing fields and unknown keys
// are client faults, symmetric with the parameter binder's unknown-parameter
// refusal.
func (in *Interp) bindBodyRecord(rt *Route, t *syntax.Type, v JSONValue, depth int) (Value, *belayerr.Err) {
	if t == nil || t.Kind != syntax.TypeName {
		return nil, bodyFieldErr(rt, "", "names no declared body schema")
	}
	decl := in.prog.Bodies[t.Name]
	if decl == nil {
		return nil, bodyFieldErr(rt, "", "names `"+t.Name+"`, which is not a declared body schema")
	}
	if v.Kind != JSONObject {
		return nil, bodyFieldErr(rt, "", "must be a JSON object")
	}
	if depth > 64 {
		// The transport caps nesting at 8; this is a fail-closed backstop for a
		// direct interpreter caller that bypasses the decoder.
		return nil, bodyFieldErr(rt, "", "nesting is too deep")
	}
	rec := &RecordValue{Type: t.Name, Order: make([]string, 0, len(decl.Fields)), Fields: make(map[string]Value, len(decl.Fields))}
	for _, f := range decl.Fields {
		mv, ok := v.Member(f.Name)
		if !ok {
			return nil, bodyFieldErr(rt, f.Name, "is required; the JSON object is missing it",
				"declared body fields: "+strings.Join(bodyFieldNames(decl), ", "))
		}
		bv, err := in.bindBodyValue(rt, f.Name, f.Type, f.Taint, mv, depth+1)
		if err != nil {
			return nil, err
		}
		rec.Order = append(rec.Order, f.Name)
		rec.Fields[f.Name] = bv
	}
	for _, m := range v.Object {
		if !bodyFieldDeclared(decl, m.Key) {
			return nil, bodyFieldErr(rt, m.Key, "is not a declared body field",
				"declared body fields: "+strings.Join(bodyFieldNames(decl), ", "))
		}
	}
	return rec, nil
}

// bindBodyValue binds one value against one declared type. path names the field
// (or field element) for the diagnostic.
func (in *Interp) bindBodyValue(rt *Route, path string, t *syntax.Type, tainted bool, v JSONValue, depth int) (Value, *belayerr.Err) {
	if depth > 64 {
		return nil, bodyFieldErr(rt, path, "nesting is too deep")
	}
	if t == nil {
		return nil, bodyFieldErr(rt, path, "has no declared type")
	}
	if v.Kind == JSONNull {
		return nil, bodyFieldErr(rt, path, "may not be null; every declared field is required")
	}
	if t.Kind != syntax.TypeName {
		return nil, bodyFieldErr(rt, path, "has a type that is not JSON-representable")
	}
	switch t.Name {
	case "Tainted":
		if len(t.Args) != 1 {
			return nil, bodyFieldErr(rt, path, "uses a malformed `Tainted<...>` type")
		}
		return in.bindBodyValue(rt, path, t.Args[0], true, v, depth)
	case "List":
		if len(t.Args) != 1 {
			return nil, bodyFieldErr(rt, path, "uses a malformed `List<...>` type")
		}
		if v.Kind != JSONArray {
			return nil, bodyFieldErr(rt, path, "must be a JSON array")
		}
		out := make(ListValue, 0, len(v.Array))
		for i := range v.Array {
			elem, err := in.bindBodyValue(rt, path+"["+strconv.Itoa(i)+"]", t.Args[0], false, v.Array[i], depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, elem)
		}
		return out, nil
	case "String":
		if !tainted {
			// Fail-closed backstop: the checker refuses a clean String leaf, so
			// this can only be reached by a hand-built program.
			return nil, bodyFieldErr(rt, path,
				"is a clean `String`; JSON request strings enter as `Tainted<String>`",
				"declare the field `"+path+": Tainted<String>`")
		}
		if v.Kind != JSONString {
			return nil, bodyFieldErr(rt, path, "must be a JSON string")
		}
		return StringValue(v.Str), nil
	case "Int":
		if v.Kind != JSONNumber {
			return nil, bodyFieldErr(rt, path, "must be a JSON integer")
		}
		n, err := strconv.ParseInt(v.Num, 10, 64)
		if err != nil {
			return nil, bodyFieldErr(rt, path,
				"is not a 64-bit integer: "+strconv.Quote(v.Num),
				"JSON numbers must be integer-valued; a fractional number is refused, never truncated")
		}
		return IntValue(n), nil
	case "Bool":
		if v.Kind != JSONBool {
			return nil, bodyFieldErr(rt, path, "must be `true` or `false`")
		}
		return BoolValue(v.Bool), nil
	case "Decimal":
		// TF-4b: a Decimal field captures a JSON number EXACTLY at its declared
		// scale. A number whose fractional digits do not fit the scale is
		// refused (never truncated), naming the field path — the Int
		// fraction-refusal rule generalized. Numbers are validated by
		// conversion, so a Decimal field is CLEAN (the Int precedent).
		if len(t.Args) != 1 {
			return nil, bodyFieldErr(rt, path, "uses a malformed `Decimal<...>` type")
		}
		scale, ok := decimalScaleArg(t.Args[0])
		if !ok {
			return nil, bodyFieldErr(rt, path, "has a malformed Decimal scale")
		}
		if v.Kind != JSONNumber {
			return nil, bodyFieldErr(rt, path, "must be a JSON number")
		}
		n, ok := parseJSONDecimal(v.Num, scale)
		if !ok {
			return nil, bodyFieldErr(rt, path,
				"does not fit `Decimal<"+strconv.Itoa(scale)+">`: "+strconv.Quote(v.Num),
				"the fractional digits must fit the declared scale; a fractional number is refused, never truncated",
				"declare the field with a larger scale if the value is intended")
		}
		return DecimalValue{N: n, Scale: scale}, nil
	}
	if in.prog.Bodies[t.Name] == nil {
		return nil, bodyFieldErr(rt, path, "has type `"+t.Name+"`, which is not a declared body schema")
	}
	return in.bindBodyRecord(rt, t, v, depth)
}

// bodyFieldNames returns a schema's field names in declaration order.
func bodyFieldNames(decl *syntax.BodyDecl) []string {
	names := make([]string, 0, len(decl.Fields))
	for _, f := range decl.Fields {
		names = append(names, f.Name)
	}
	return names
}

// bodyFieldDeclared reports whether the schema names key.
func bodyFieldDeclared(decl *syntax.BodyDecl, key string) bool {
	for _, f := range decl.Fields {
		if f.Name == key {
			return true
		}
	}
	return false
}

// bodyFieldErr builds a client-fault diagnostic naming the route and the body
// field. The transport maps it to 400, never 500.
func bodyFieldErr(rt *Route, field, detail string, extra ...string) *belayerr.Err {
	hints := append([]string{"the body schema is declared in the route signature"}, extra...)
	name := "the JSON body"
	if field != "" {
		name = "field `" + field + "`"
	}
	return belayerr.Runtime(rt.Fn.Line, rt.Fn.Col,
		"route `"+rt.Label()+"` JSON body "+name+" "+detail, hints...).MarkJSONBodyFault()
}

// bindRequestValue converts one request string to the parameter's declared
// type. Taint is a static property, so an unwrapped `Tainted<String>` is a
// plain StringValue at runtime; a bare clean String is refused here as a
// fail-closed backstop (the checker already refuses it).
func bindRequestValue(rt *Route, p syntax.Param, raw string) (Value, *belayerr.Err) {
	t := requestType(p.Type)
	if t == nil {
		return nil, routeParamErr(rt, p.Name, "has an unknown type")
	}
	if t.Kind == syntax.TypeName && t.Name == "String" {
		if !isTaintedType(p.Type) {
			return nil, routeParamErr(rt, p.Name,
				"is a clean `String`; request data enters as `Tainted<String>`",
				"declare it `"+p.Name+": Tainted<String>`")
		}
		return StringValue(raw), nil
	}
	if t.Kind == syntax.TypeName && t.Name == "Int" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, belayerr.Runtime(rt.Fn.Line, rt.Fn.Col,
				"route `"+rt.Label()+"` parameter `"+p.Name+"` is not an Int: "+strconv.Quote(raw),
				"typed route parameters parse from the request; supply a 64-bit signed integer",
				"e.g. `--param "+p.Name+"=42`").MarkClientFault()
		}
		return IntValue(n), nil
	}
	if t.Kind == syntax.TypeName && t.Name == "Bool" {
		switch raw {
		case "true":
			return BoolValue(true), nil
		case "false":
			return BoolValue(false), nil
		}
		return nil, routeParamErr(rt, p.Name,
			"is not a Bool: "+strconv.Quote(raw),
			"supply `true` or `false`").MarkClientFault()
	}
	return nil, routeParamErr(rt, p.Name,
		"has type `"+typeLabel(p.Type)+"`, which is not request-bindable",
		"request parameters bind `Tainted<String>`, `Int`, or `Bool`").MarkClientFault()
}

// routeParamErr builds a binding diagnostic that always names the route and the
// parameter, so a caller can repair the invocation without reading the program.
func routeParamErr(rt *Route, param, detail string, extra ...string) *belayerr.Err {
	hints := append([]string{"route parameters bind by name from `--param name=value`"}, extra...)
	return belayerr.Runtime(rt.Fn.Line, rt.Fn.Col,
		"route `"+rt.Label()+"` parameter `"+param+"` "+detail, hints...)
}

// requestType unwraps `Tainted<T>` to T. Taint is static-only; binding never
// strips anything at runtime because there is no runtime tag to strip.
func requestType(t *syntax.Type) *syntax.Type {
	for t != nil && t.Kind == syntax.TypeName && t.Name == "Tainted" && len(t.Args) == 1 {
		t = t.Args[0]
	}
	return t
}

// isTaintedType reports whether a parameter type is Tainted anywhere at the top
// level (including a union alternative).
func isTaintedType(t *syntax.Type) bool {
	if t == nil {
		return false
	}
	if t.Kind == syntax.TypeUnion {
		for _, alt := range t.Union {
			if isTaintedType(alt) {
				return true
			}
		}
		return false
	}
	return t.Kind == syntax.TypeName && t.Name == "Tainted"
}

// D-RESP (non-socket form) maps a route body's value to a response. The socket
// mode (RUN-2) reuses this mapping: transport changes, semantics do not.
const (
	RouteStatusOK           = 200
	RouteStatusCreated      = 201
	RouteStatusNoContent    = 204
	RouteStatusBadRequest   = 400
	RouteStatusUnauthorized = 401
	RouteStatusForbidden    = 403
	RouteStatusNotFound     = 404
	RouteStatusConflict     = 409
	// RouteStatusUnprocessableEntity is the 422 the Reply.unprocessable case
	// maps to: syntactically fine, semantically invalid.
	RouteStatusUnprocessableEntity = 422
	RouteStatusInternal            = 500

	// T-1 request-body classes. 413 is the truthful answer for a body over the
	// byte cap; 415 for an explicit non-JSON Content-Type on a JSON route. Both
	// are client faults and carry the coarse failure envelope.
	RouteStatusPayloadTooLarge      = 413
	RouteStatusUnsupportedMediaType = 415
)

// RouteResponse is the mapped response for one executed route.
//
// Value is set for a 200/201; Error names the stable public outcome for a
// mapped failure. Location is the 201 Location header (a clean String the
// adapter still validates). JSON marks a body that must be rendered as JSON
// regardless of the route kind (a Reply on a form route). HTML carries an Hx
// fragment body (text/html); Headers carries the declared HX-* header channel
// (validated at check, re-validated here as defense in depth). LogReason is
// operator-only: it carries the conflict/unprocessable reason to the log and is
// NEVER written to the network body (the anti-oracle rule). A 500 deliberately
// carries no internal detail.
type RouteResponse struct {
	Status    int
	Value     Value
	Error     string
	Location  string
	JSON      bool
	HTML      string
	Headers   map[string]string
	LogReason string
}

// enumPayloadAt returns one payload of an EnumValue by index, tolerating the
// legacy single-Payload field.
func enumPayloadAt(e EnumValue, i int) Value {
	ps := e.PayloadValues()
	if i >= 0 && i < len(ps) {
		return ps[i]
	}
	return nil
}

// enumPayloadString returns a String payload, or "" when the payload is not a
// String. Location is declared `String` in Reply.created; a non-string value
// can only come from a hand-built program, so it falls through to the adapter's
// validation and becomes a loud server fault.
func enumPayloadString(e EnumValue, i int) string {
	if s, ok := enumPayloadAt(e, i).(StringValue); ok {
		return string(s)
	}
	return ""
}

// baseReplyType is the Base response enum's name (T-2).
const baseReplyType = "Reply"

// baseHxType is the Base htmx fragment response enum's name (htmx-door chain,
// increment 2). It is a closed enum like Reply; the runtime mapping renders its
// cases as text/html with a declared HX-* header channel.
const baseHxType = "Hx"

// MapRouteResponse applies D-RESP. One mapping serves the non-socket and socket
// forms: transport changes, status/body semantics do not.
//
//	Result.ok(v)                          -> 200, v
//	Result.err(AuthError.denied)          -> 401
//	Result.err(AuthError.expired)         -> 401
//	Result.err(AuthError.csrf)            -> 403
//	Result.err(LookupError.missing)       -> 404
//	Result.err(DbError.conflict)          -> 409
//	Result.err(DbError.stale)             -> 409 (coarse, same body as conflict)
//
//	Reply.ok(v)                           -> 200
//	Reply.created(v, location)            -> 201 + Location
//	Reply.no_content                      -> 204, no body
//	Reply.conflict(reason)                -> 409 (reason logged, never sent)
//	Reply.unprocessable(reason)           -> 422 (reason logged, never sent)
//	Reply.err(reason)                     -> the Result.err mapping above
//
// anything else (including other Result.err cases and unknown Reply shapes)
// -> coarse 500 with no internal detail.
//
// The AuthError mapping is the identity enum's own distinction: an ended session
// and an unrecognized credential are both "authenticate again" (401), while a
// CSRF refusal is an authenticated request that may not perform the action
// (403). AuthError.locked, .missing, and .unavailable stay coarse 500: they
// name verifier/account state the client must not be able to probe (no
// account-existence oracle). DbError.conflict and .stale share one coarse 409
// body so a stale write is not a separate oracle.
//
// A non-Result, non-Reply route value is a successful body and maps to 200.
func MapRouteResponse(v Value) RouteResponse {
	if e, ok := v.(EnumValue); ok {
		switch e.Type {
		case baseResultType:
			return mapResultEnum(e)
		case baseReplyType:
			return mapReplyEnum(e)
		case baseHxType:
			return mapHxEnum(e)
		}
	}
	return RouteResponse{Status: RouteStatusOK, Value: v}
}

// mapResultEnum maps a `Result<T, E>` outcome through the D-RESP table.
func mapResultEnum(e EnumValue) RouteResponse {
	switch e.Case {
	case "ok":
		return RouteResponse{Status: RouteStatusOK, Value: enumPayloadAt(e, 0)}
	case "err":
		return mapRouteErr(enumPayloadAt(e, 0))
	}
	return RouteResponse{Status: RouteStatusInternal, Error: "internal"}
}

// mapReplyEnum maps the closed Reply<T, E> response vocabulary. The status
// lives in the case; there is no integer or header map to choose. A conflict or
// unprocessable reason is carried to the operator log only, never the body.
func mapReplyEnum(e EnumValue) RouteResponse {
	switch e.Case {
	case "ok":
		return RouteResponse{Status: RouteStatusOK, Value: enumPayloadAt(e, 0), JSON: true}
	case "created":
		return RouteResponse{
			Status:   RouteStatusCreated,
			Value:    enumPayloadAt(e, 0),
			Location: enumPayloadString(e, 1),
			JSON:     true,
		}
	case "no_content":
		return RouteResponse{Status: RouteStatusNoContent, JSON: true}
	case "conflict":
		return RouteResponse{
			Status:    RouteStatusConflict,
			Error:     "Conflict",
			JSON:      true,
			LogReason: "Reply.conflict(" + Render(enumPayloadAt(e, 0)) + ")",
		}
	case "unprocessable":
		return RouteResponse{
			Status:    RouteStatusUnprocessableEntity,
			Error:     "Unprocessable",
			JSON:      true,
			LogReason: "Reply.unprocessable(" + Render(enumPayloadAt(e, 0)) + ")",
		}
	case "err":
		resp := mapRouteErr(enumPayloadAt(e, 0))
		resp.JSON = true
		return resp
	}
	return RouteResponse{Status: RouteStatusInternal, Error: "internal"}
}

// hxHeaderFields is the closed HX-* header channel (htmx-door chain,
// increment 2): each header key and its payload index in the `headers` case.
// The set is fixed — a route can never reach an arbitrary header, so it cannot
// touch Set-Cookie, Location, or Content-Type directly (the anti-oracle
// discipline the 201 Location validation already encodes).
var hxHeaderFields = []struct {
	key   string
	index int
}{
	{"HX-Trigger", 1},
	{"HX-Redirect", 2},
	{"HX-Push-Url", 3},
	{"HX-Retarget", 4},
}

// mapHxEnum maps the closed Hx fragment response vocabulary. The status lives
// in the case, never in an integer, exactly like Reply:
//
//	Hx.fragment(html)      -> 200, text/html body
//	Hx.headers(html, ...)  -> 200, text/html body + the four HX-* headers
//	                         (empty string = that header omitted)
//
// Each header value is re-validated here as defense in depth: the checker
// already refused a literal CR/LF/control byte at construction, so a bad value
// reaching the mapping is a hand-built program (a server bug), mapped to the
// coarse 500 with an operator-only LogReason naming the header.
func mapHxEnum(e EnumValue) RouteResponse {
	html := enumPayloadString(e, 0)
	switch e.Case {
	case "fragment":
		return RouteResponse{Status: RouteStatusOK, HTML: html}
	case "headers":
		hdrs := make(map[string]string)
		for _, f := range hxHeaderFields {
			v := enumPayloadString(e, f.index)
			if v == "" {
				continue
			}
			if !ValidHeaderValue(v) {
				return RouteResponse{
					Status:    RouteStatusInternal,
					Error:     "internal",
					LogReason: "Hx.headers(" + f.key + ") carries a control byte",
				}
			}
			hdrs[f.key] = v
		}
		return RouteResponse{Status: RouteStatusOK, HTML: html, Headers: hdrs}
	}
	return RouteResponse{Status: RouteStatusInternal, Error: "internal"}
}

// ValidHeaderValue reports whether a header value is safe to emit: no CR/LF or
// other control byte that could split or forge an HTTP header. It is the
// defense-in-depth twin of the check-time refusal (check/check.go): the checker
// refuses a literal control byte at construction; a hand-built value that
// reaches here is a server bug, refused loud rather than sanitized. It differs
// from validLocation by not requiring the rooted-path shape — header values
// need no leading `/`.
func ValidHeaderValue(v string) bool {
	for _, r := range v {
		if r == '\r' || r == '\n' || r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// mapRouteErr maps an expected error value to the outward status/body. Every
// unmapped case falls through to the coarse 500.
func mapRouteErr(p Value) RouteResponse {
	if e, ok := p.(EnumValue); ok {
		switch {
		case e.Type == "AuthError" && e.Case == "denied":
			return RouteResponse{Status: RouteStatusUnauthorized, Error: "AuthError.denied"}
		case e.Type == "AuthError" && e.Case == "expired":
			return RouteResponse{Status: RouteStatusUnauthorized, Error: "AuthError.expired"}
		case e.Type == "AuthError" && e.Case == "stale":
			// F-D: the AP-3 stale refusal maps to 403, not the coarse 500, so
			// MapAuthError's "cannot disagree" property holds for the case.
			return RouteResponse{Status: RouteStatusForbidden, Error: "AuthError.stale"}
		case e.Type == "AuthError" && e.Case == "csrf":
			return RouteResponse{Status: RouteStatusForbidden, Error: "AuthError.csrf"}
		case e.Type == baseLookupErrorType && e.Case == "missing":
			return RouteResponse{Status: RouteStatusNotFound, Error: "LookupError.missing"}
		case e.Type == "DbError" && (e.Case == "conflict" || e.Case == "stale"):
			return RouteResponse{Status: RouteStatusConflict, Error: "Conflict"}
		}
	}
	return RouteResponse{Status: RouteStatusInternal, Error: "internal"}
}

// MapAuthError maps one AuthError case through MapRouteResponse. The transport
// preflight and a route body therefore share one mapping: a preflight refusal
// and a body-returned AuthError cannot disagree about the outward status/body.
// An unknown case falls through to the coarse 500, exactly like MapRouteResponse.
func MapAuthError(caseName string) RouteResponse {
	return MapRouteResponse(EnumValue{
		Type:    baseResultType,
		Case:    "err",
		Payload: EnumValue{Type: "AuthError", Case: caseName},
	})
}

// decimalScaleArg extracts the integer scale from a `Decimal<scale>` type
// argument (an Int type literal).
func decimalScaleArg(t *syntax.Type) (int, bool) {
	if t == nil {
		return 0, false
	}
	lit := strings.TrimSpace(t.String())
	if t.Kind == syntax.TypeLiteral {
		lit = strings.TrimSpace(t.Lit)
	}
	n, err := strconv.Atoi(lit)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// parseJSONDecimal converts a raw JSON number to the scaled Int at `scale`,
// EXACTLY. A plain `[+-]?digits(.digits)?` spelling is accepted; more fractional
// digits than the scale do not fit and are refused (never truncated). Exponent
// forms are refused (consistent with the Int leaf, which admits integers only).
func parseJSONDecimal(num string, scale int) (int64, bool) {
	s := num
	sign := ""
	if len(s) > 0 && (s[0] == '-' || s[0] == '+') {
		if s[0] == '-' {
			sign = "-"
		}
		s = s[1:]
	}
	if s == "" {
		return 0, false
	}
	intPart, frac := s, ""
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		intPart, frac = s[:dot], s[dot+1:]
	}
	if intPart == "" || !allDecimalDigits(intPart) || !allDecimalDigits(frac) {
		return 0, false
	}
	if len(frac) > scale {
		return 0, false
	}
	digits := intPart + frac + strings.Repeat("0", scale-len(frac))
	if sign == "-" {
		digits = "-" + digits
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func allDecimalDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
