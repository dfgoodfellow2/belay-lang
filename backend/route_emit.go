package backend

// C3-3b-ii: the route emission. This file derives the C route table from the
// interpreter's own dispatch table (Program.Routes) and lowers each route body
// through the ordinary fn emitter. The runtime table is the landed
// bel_route_entry shape in runtime/belay_rt.h: method, path, name, the declared
// parameters in binding order, the two signature facts the transport
// preflights (needs_principal / accepts_guest), and the emitted handler.
//
// WHY the interpreter table is the source: D-DISPATCH says no route runs that
// was not checked and enumerated. Deriving the C table from Program.Routes (the
// same table RunRoute dispatches over) means the compiled serve has exactly the
// routes the checker audited, in declaration order, with the same parameter
// kinds the binder uses. There is no second route inventory to drift.
//
// The handler ABI is `bel_val (*)(bel_gym*, bel_val *params, int nparams)`:
// the dispatcher binds every parameter in declaration order and calls the
// wrapper, which forwards them positionally to the emitted body. The body is a
// normal emitted fn, so it charges the same call-entry tick (bel_enter), fuel,
// and depth the interpreter charges (`invoke`).

import (
	"fmt"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// scratchGrantPath is the scratch grant the emitted serve mains request
// (C-P2-2): the dedicated subtree under the deployment cwd, not the cwd
// itself. The runtime scopes the legacy "." spelling to this same subtree and
// refuses grants that name or directly contain a sensitive store, so the
// grant means exactly what its name says.
const scratchGrantPath = ".belay-scratch"

// routeParamEmit is one declared route parameter as the C table spells it.
// kind is the C enum constant (BEL_PARAM_STRING, ...). role/write are the
// identity requirement of a Principal parameter (or the state text of a
// Session parameter); capKind/capLabel describe a declared capability handle.
type routeParamEmit struct {
	name     string
	kind     string
	role     string
	write    bool
	capKind  string
	capLabel string
}

// routeEmit is one route's emission plan: the emitted body function, the
// dispatch wrapper, and the signature facts precomputed once.
type routeEmit struct {
	route          *interp.Route
	bodyCName      string
	handlerCName   string
	params         []routeParamEmit
	needsPrincipal bool
	acceptsGuest   bool
	freshWindow    int64
	// bodySchema is the route's declared JSON request body schema table
	// (nil for a route that declares none). It is set only by the gated
	// derivation (deriveRoutePlanBody); the landed derivation refuses a body
	// route with E_BUILD, so no plan it produces ever carries one.
	bodySchema *bodySchemaEmit
}

// routePlan is the whole program's route emission, in declaration order.
type routePlan struct {
	routes []routeEmit
	// bodies is the program's body-schema tables in dependency order (a
	// referenced schema is emitted before its referent; the checker refuses
	// recursion, so the graph is a finite DAG). Nil for a plan the landed
	// derivation built — no body route can be in it.
	bodies []*bodySchemaEmit
}

// deriveRoutePlan builds the emission plan from prog.Routes. A route that
// declares a JSON request body is refused: the landed dispatch surface binds
// path parameters only, and the compiled tier has no C JSON body binder. That
// is an honest chain-position refusal, not a silent omission of the route.
//
// The body-binder arc (increment 1) lands the machinery WITHOUT the flip: the
// schema-table emission and the runtime parser exist, but the E_BUILD refusal
// stays until increment 2 wires the error parity and flips the tests. The
// gated derivation is deriveRoutePlanBody — a test-visible entry point, so
// the machinery is exercisable without changing any program's behavior.
func deriveRoutePlan(prog *interp.Program) (*routePlan, error) {
	rp := &routePlan{}
	used := make(map[string]bool, len(prog.Routes))
	for i, rt := range prog.Routes {
		if rt == nil || rt.Fn == nil {
			continue
		}
		if rt.BodyType != nil {
			return nil, belayerr.Build(rt.Fn.Line, rt.Fn.Col,
				"route `"+rt.Label()+"` declares a JSON request `body`; the compiled serve tier's body binder is a later link",
				"the emitted C route table has no JSON body binder (the landed dispatch binds path parameters only)",
				"the compiled serve tier lands in chain order: the route table first, the JSON body binder next",
				"run the route with `belay serve` (the interpreter binds the body), or remove the `body` declaration")
		}

		// The body is a normal emitted fn. A route's effective name is derived
		// from its path (or `as name`); prefixing keeps route bodies out of the
		// ordinary fn namespace, and a suffix keeps two same-named routes
		// distinct if a hand-built program ever presents them.
		base := "route_" + cIdent(rt.Fn.Name)
		body := base
		for n := 2; used[body]; n++ {
			body = base + "_" + strconv.Itoa(n)
		}
		used[body] = true

		re := routeEmit{
			route:          rt,
			bodyCName:      body,
			handlerCName:   "route_h" + strconv.Itoa(i),
			needsPrincipal: len(interp.RoutePrincipalNeeds(rt)) > 0,
			acceptsGuest:   interp.RouteAcceptsGuestSession(rt),
		}
		// AP-3: the freshness window a route's `requires fresh(p, window)`
		// claim declares (milliseconds). 0 means no freshness claim; the
		// compiled preflight enforces it as a 403 AuthError.stale refusal.
		if w, ok := interp.RouteFreshWindow(rt); ok {
			re.freshWindow = w
		}
		for _, p := range rt.Fn.Params {
			pe, err := deriveRouteParam(prog, rt, p)
			if err != nil {
				return nil, err
			}
			re.params = append(re.params, pe)
		}
		rp.routes = append(rp.routes, re)
	}
	return rp, nil
}

// bodyTypeEmit is one declared body-field type as the C table spells it: a
// type tag plus, for Decimal the scale, for List the element type, and for a
// named body reference the referenced schema's table. Taint is deliberately
// absent: the checker discharges it statically, so a `Tainted<String>` leaf
// and a plain string leaf differ only in which tag the emitter spells
// (BEL_BODY_STRING versus the backstop BEL_BODY_CSTRING the checker never
// lets a checked program produce).
type bodyTypeEmit struct {
	tag   string
	scale int
	elem  *bodyTypeEmit
	ref   *bodySchemaEmit
}

// bodyFieldEmit is one declared body field: its name and its type node.
type bodyFieldEmit struct {
	name string
	t    *bodyTypeEmit
}

// bodySchemaEmit is one named body schema's emission: the record's declared
// type name and its fields in declaration order.
type bodySchemaEmit struct {
	name   string
	cname  string
	fields []bodyFieldEmit
}

// deriveRoutePlanBody is the body-binder arc's gated derivation: the same
// plan deriveRoutePlan builds, plus the body-schema tables for routes that
// declare a JSON request body. It is test-visible in increment 1 and is
// deliberately NOT what EmitProgram calls — the E_BUILD refusal in
// deriveRoutePlan stays until increment 2 wires the error parity and flips
// the tests, so no program's behavior changes in this increment.
func deriveRoutePlanBody(prog *interp.Program) (*routePlan, error) {
	rp := &routePlan{}
	used := make(map[string]bool, len(prog.Routes))
	schemas := make(map[string]*bodySchemaEmit)
	var order []*bodySchemaEmit
	building := make(map[string]bool)

	// ensureSchema resolves one named body schema, post-order: a referenced
	// schema is built (and ordered) before its referent, so the emitted DAG
	// lays out dependents after their dependencies. A cycle is impossible
	// after the checker (walkBodyRefs refuses it); a hand-built program
	// presenting one is refused fail-closed.
	var ensureSchema func(name string, line, col int) (*bodySchemaEmit, error)
	ensureSchema = func(name string, line, col int) (*bodySchemaEmit, error) {
		if s, ok := schemas[name]; ok {
			return s, nil
		}
		if building[name] {
			return nil, belayerr.Build(line, col,
				"recursive body schema: `"+name+"` contains itself",
				"the checker refuses recursive body schemas; this program reached the backend without one",
				"remove the cycle from the `body` declarations")
		}
		building[name] = true
		defer delete(building, name)
		decl := prog.Bodies[name]
		if decl == nil {
			return nil, belayerr.Build(line, col,
				"`"+name+"` is not a declared body schema",
				"the route table lowers `prog.Bodies`; a miss is impossible after the checker",
				"declare `body "+name+" { ... }`")
		}
		s := &bodySchemaEmit{name: name, cname: "bel_body_s_" + cIdent(name)}
		for _, f := range decl.Fields {
			bt, err := ensureBodyType(prog, f.Type, f.Taint, line, col, ensureSchema)
			if err != nil {
				return nil, err
			}
			s.fields = append(s.fields, bodyFieldEmit{name: f.Name, t: bt})
		}
		schemas[name] = s
		order = append(order, s)
		return s, nil
	}

	for i, rt := range prog.Routes {
		if rt == nil || rt.Fn == nil {
			continue
		}
		base := "route_" + cIdent(rt.Fn.Name)
		body := base
		for n := 2; used[body]; n++ {
			body = base + "_" + strconv.Itoa(n)
		}
		used[body] = true

		re := routeEmit{
			route:          rt,
			bodyCName:      body,
			handlerCName:   "route_h" + strconv.Itoa(i),
			needsPrincipal: len(interp.RoutePrincipalNeeds(rt)) > 0,
			acceptsGuest:   interp.RouteAcceptsGuestSession(rt),
		}
		if w, ok := interp.RouteFreshWindow(rt); ok {
			re.freshWindow = w
		}
		if rt.BodyType != nil {
			// A miss is impossible after the checker (routeBodyParams types
			// the synthetic `body` parameter with a declared schema name);
			// the fail-closed E_BUILD stays for a hand-built program.
			if rt.BodyType.Kind != syntax.TypeName || len(rt.BodyType.Args) != 0 {
				return nil, belayerr.Build(rt.Fn.Line, rt.Fn.Col,
					"route `"+rt.Label()+"` declares `"+rt.BodyType.String()+"` as its body",
					"a route attaches one nominal body: `body NewClaim`")
			}
			bs, err := ensureSchema(rt.BodyType.Name, rt.Fn.Line, rt.Fn.Col)
			if err != nil {
				return nil, err
			}
			re.bodySchema = bs
		}
		for _, p := range rt.Fn.Params {
			// The synthetic `body` parameter is a separate namespace, not a
			// request parameter: it never participates in path binding and
			// is not emitted as a bel_route_param. The dispatcher appends
			// the bound record as the LAST parameter, in the position the
			// synthetic append in interp/program.go puts it.
			if p.Name == "body" && rt.BodyType != nil {
				continue
			}
			pe, err := deriveRouteParam(prog, rt, p)
			if err != nil {
				return nil, err
			}
			re.params = append(re.params, pe)
		}
		rp.routes = append(rp.routes, re)
	}
	rp.bodies = order
	return rp, nil
}

// ensureBodyType lowers one declared body field's type to the C table's type
// node. The admitted shapes are the checker's (check/bodydecl.go
// validateBodyField): Tainted<String>, Int, Bool, Decimal<scale>, List<E> of
// those or a named body reference, and a named body reference. Anything else
// is a fail-closed E_BUILD — unreachable after the checker. line/col name the
// declaration site the diagnostic should point at (a body schema's fields
// carry no positions of their own).
func ensureBodyType(prog *interp.Program, t *syntax.Type, fieldTaint bool,
	line, col int,
	ensureSchema func(name string, line, col int) (*bodySchemaEmit, error)) (*bodyTypeEmit, error) {
	if t == nil {
		return nil, belayerr.Build(line, col,
			"body field has no declared type",
			"the checker refuses an untyped field; this program reached the backend without one")
	}
	// Taint is a checker fact: the wrapper is unwrapped, and a String leaf
	// carries its taint through the field modifier or the wrapper spelling —
	// the same fact validateBodyField and bindBodyValue read.
	tainted := fieldTaint
	for t.Kind == syntax.TypeName && t.Name == "Tainted" && len(t.Args) == 1 {
		tainted = true
		t = t.Args[0]
	}
	if t.Kind != syntax.TypeName {
		return nil, belayerr.Build(line, col,
			"body field type `"+t.String()+"` is not JSON-representable",
			"a body field is Tainted<String>, Int, Bool, Decimal<scale>, List<...>, or a named body reference")
	}
	switch t.Name {
	case "String":
		if tainted {
			return &bodyTypeEmit{tag: "BEL_BODY_STRING"}, nil
		}
		// The checker refuses a clean String leaf, so a checked program
		// never lands here; the backstop tag keeps a hand-built table as
		// honest as the interpreter's own refusal.
		return &bodyTypeEmit{tag: "BEL_BODY_CSTRING"}, nil
	case "Int":
		return &bodyTypeEmit{tag: "BEL_BODY_INT"}, nil
	case "Bool":
		return &bodyTypeEmit{tag: "BEL_BODY_BOOL"}, nil
	case "Decimal":
		if len(t.Args) != 1 {
			return nil, belayerr.Build(line, col,
				"body field type `"+t.String()+"` is malformed",
				"a Decimal field is `Decimal<scale>` with a non-negative integer scale")
		}
		scale, ok := decimalScaleEmitArg(t.Args[0])
		if !ok {
			return nil, belayerr.Build(line, col,
				"body field type `"+t.String()+"` has a malformed scale",
				"a Decimal field is `Decimal<scale>` with a non-negative integer scale")
		}
		return &bodyTypeEmit{tag: "BEL_BODY_DECIMAL", scale: scale}, nil
	case "List":
		if len(t.Args) != 1 {
			return nil, belayerr.Build(line, col,
				"body field type `"+t.String()+"` is malformed",
				"a list field is `List<E>` with exactly one element type")
		}
		elem, err := ensureBodyType(prog, t.Args[0], false, line, col, ensureSchema)
		if err != nil {
			return nil, err
		}
		if elem.tag == "BEL_BODY_LIST" {
			return nil, belayerr.Build(line, col,
				"body field type `"+t.String()+"` nests arrays",
				"nested arrays are not part of v1; use a named body for structured elements")
		}
		return &bodyTypeEmit{tag: "BEL_BODY_LIST", elem: elem}, nil
	}
	if len(t.Args) != 0 {
		return nil, belayerr.Build(line, col,
			"body field type `"+t.String()+"` is not JSON-representable",
			"a body field is Tainted<String>, Int, Bool, Decimal<scale>, List<...>, or a named body reference")
	}
	ref, err := ensureSchema(t.Name, line, col)
	if err != nil {
		return nil, err
	}
	return &bodyTypeEmit{tag: "BEL_BODY_RECORD", ref: ref}, nil
}

// decimalScaleEmitArg reads a Decimal<scale> argument the way
// interp.decimalScaleArg does (the literal text, an integer, non-negative).
func decimalScaleEmitArg(t *syntax.Type) (int, bool) {
	if t == nil {
		return 0, false
	}
	lit := t.String()
	if t.Kind == syntax.TypeLiteral {
		lit = t.Lit
	}
	n, err := strconv.Atoi(strings.TrimSpace(lit))
	if err != nil || n < 0 || n > 18 {
		return 0, false
	}
	return n, true
}

// deriveRouteParam classifies one declared route parameter the same way the
// interpreter binder does. The order matters: identity, then session, then a
// capability, then a request-bindable String/Int/Bool. Anything else cannot be
// emitted without inventing a binding, so it is refused rather than guessed.
func deriveRouteParam(prog *interp.Program, rt *interp.Route, p syntax.Param) (routeParamEmit, error) {
	out := routeParamEmit{name: p.Name}
	if role, ok := interp.PrincipalRole(p.Type); ok {
		out.kind = "BEL_PARAM_PRINCIPAL"
		out.role = role
		out.write = interp.PrincipalWrite(p.Type)
		return out, nil
	}
	if state := interp.SessionState(p.Type); state != "" {
		out.kind = "BEL_PARAM_SESSION"
		out.role = state
		return out, nil
	}
	if kind, ok := prog.CapabilityKind(p.Type); ok {
		if kind == "chan" || kind == "spawn" {
			return out, belayerr.Build(rt.Fn.Line, rt.Fn.Col,
				"route `"+rt.Label()+"`: parameter `"+p.Name+"` binds the `"+kind+"` capability, which the compiled serve tier does not host",
				"channels and tasks are later chain links on the compiled tier",
				"run the route with `belay serve`, or remove the capability parameter")
		}
		out.kind = "BEL_PARAM_CAP"
		out.capKind = kind
		out.capLabel = interp.CapabilityLabel(p.Type)
		return out, nil
	}
	if t := routeRequestType(p.Type); t != nil && t.Kind == syntax.TypeName {
		switch t.Name {
		case "String":
			out.kind = "BEL_PARAM_STRING"
			return out, nil
		case "Int":
			out.kind = "BEL_PARAM_INT"
			return out, nil
		case "Bool":
			out.kind = "BEL_PARAM_BOOL"
			return out, nil
		}
	}
	return out, belayerr.Build(rt.Fn.Line, rt.Fn.Col,
		"cannot emit route `"+rt.Label()+"`: parameter `"+p.Name+"` has type `"+typeLabel(p.Type)+"`",
		"the compiled route table binds Principal, Session, declared capabilities, Tainted<String>, Int, and Bool",
		"run the route with `belay serve`, or change the parameter type")
}

// routeRequestType unwraps `Tainted<T>` to T. Taint is static-only: the C
// binding and the interpreter binding agree on the runtime representation.
func routeRequestType(t *syntax.Type) *syntax.Type {
	for t != nil && t.Kind == syntax.TypeName && t.Name == "Tainted" && len(t.Args) == 1 {
		t = t.Args[0]
	}
	return t
}

// routeBodyFns returns the fn views of every route body, for namespace
// collection. A route body can call `Type.method(...)` just like a fn body, so
// the same wrapper set must cover both.
func routeBodyFns(rp *routePlan) []*interp.Func {
	if rp == nil {
		return nil
	}
	out := make([]*interp.Func, 0, len(rp.routes))
	for _, re := range rp.routes {
		out = append(out, re.route.Fn)
	}
	return out
}

// emitBodySchemaTables writes the body-schema tables above the route table:
// forward declarations for every schema instance (a named reference may point
// at a schema laid out later), the per-field type nodes, the field arrays, and
// the schema instances. The layout is deterministic from the checked program,
// and every reference has a definition or a forward declaration above it.
func emitBodySchemaTables(w *strings.Builder, bodies []*bodySchemaEmit) {
	if len(bodies) == 0 {
		return
	}
	for _, bs := range bodies {
		w.WriteString("static const bel_body_schema " + bs.cname + ";\n")
	}
	w.WriteString("\n")
	used := make(map[string]bool)
	tnode := func(base string) string {
		name := base
		for n := 2; used[name]; n++ {
			name = base + "_" + strconv.Itoa(n)
		}
		used[name] = true
		return name
	}
	var emitType func(prefix string, t *bodyTypeEmit)
	emitType = func(prefix string, t *bodyTypeEmit) {
		switch t.tag {
		case "BEL_BODY_LIST":
			emitType(prefix+"_e", t.elem)
			w.WriteString("static const bel_body_type " + prefix + " = { " +
				t.tag + ", 0, &" + prefix + "_e" + ", NULL };\n")
		case "BEL_BODY_RECORD":
			w.WriteString("static const bel_body_type " + prefix + " = { " +
				t.tag + ", 0, NULL, &" + t.ref.cname + " };\n")
		default:
			scale := ", NULL, NULL };\n"
			if t.tag == "BEL_BODY_DECIMAL" {
				w.WriteString("static const bel_body_type " + prefix + " = { " +
					t.tag + ", " + strconv.Itoa(t.scale) + scale)
				return
			}
			w.WriteString("static const bel_body_type " + prefix + " = { " +
				t.tag + ", 0" + scale)
		}
	}
	for _, bs := range bodies {
		for _, f := range bs.fields {
			emitType(tnode("bel_body_ty_"+bs.cname+"_"+cIdent(f.name)), f.t)
		}
	}
	w.WriteString("\n")
	for _, bs := range bodies {
		if len(bs.fields) == 0 {
			continue
		}
		w.WriteString("static const bel_body_field bel_body_f_" + bs.cname + "[] = {\n")
		for _, f := range bs.fields {
			w.WriteString("  {" + cString(f.name) + ", &bel_body_ty_" + bs.cname + "_" +
				cIdent(f.name) + "},\n")
		}
		w.WriteString("};\n")
	}
	w.WriteString("\n")
	for _, bs := range bodies {
		n := len(bs.fields)
		fields := "NULL"
		if n > 0 {
			fields = "bel_body_f_" + bs.cname
		}
		w.WriteString("static const bel_body_schema " + bs.cname + " = { " +
			cString(bs.name) + ", " + fields + ", " + strconv.Itoa(n) + " };\n")
	}
	w.WriteString("\n")
}

// emitRouteWrappersAndTable writes the dispatch wrappers, the per-route
// parameter arrays, and the route entry array. Definitions are ordered so every
// reference has a definition above it: the body-schema tables, then the
// wrappers (which call the emitted bodies), then the table (which names the
// wrappers and the body schemas).
func emitRouteWrappersAndTable(w *strings.Builder, rp *routePlan) {
	emitBodySchemaTables(w, rp.bodies)
	for i := range rp.routes {
		re := &rp.routes[i]
		if len(re.params) == 0 {
			continue
		}
		w.WriteString("static const bel_route_param " + re.handlerCName + "_params[] = {\n")
		for _, p := range re.params {
			role := "NULL"
			if p.role != "" {
				role = cString(p.role)
			}
			capKind := "NULL"
			if p.capKind != "" {
				capKind = cString(p.capKind)
			}
			capLabel := "NULL"
			if p.capLabel != "" {
				capLabel = cString(p.capLabel)
			}
			write := 0
			if p.write {
				write = 1
			}
			w.WriteString("  {" + cString(p.name) + ", " + p.kind + ", " + role + ", " +
				strconv.Itoa(write) + ", " + capKind + ", " + capLabel + "},\n")
		}
		w.WriteString("};\n\n")
	}

	for i := range rp.routes {
		re := &rp.routes[i]
		n := len(re.route.Fn.Params)
		w.WriteString("static bel_val " + re.handlerCName +
			"(bel_gym *g, bel_val *params, int nparams) {\n")
		if n == 0 {
			w.WriteString("  (void)params;\n  (void)nparams;\n")
			w.WriteString("  return " + re.bodyCName + "(g, " +
				strconv.Itoa(re.route.Fn.Line) + ", " + strconv.Itoa(re.route.Fn.Col) + ");\n")
		} else {
			w.WriteString("  (void)nparams;\n")
			args := make([]string, n)
			for k := range args {
				args[k] = "params[" + strconv.Itoa(k) + "]"
			}
			w.WriteString("  return " + re.bodyCName + "(g, " +
				strconv.Itoa(re.route.Fn.Line) + ", " + strconv.Itoa(re.route.Fn.Col) +
				", " + strings.Join(args, ", ") + ");\n")
		}
		w.WriteString("}\n\n")
	}

	w.WriteString("static const bel_route_entry bel_route_entries[] = {\n")
	for i := range rp.routes {
		re := &rp.routes[i]
		params := "NULL"
		if len(re.params) > 0 {
			params = re.handlerCName + "_params"
		}
		needs := 0
		if re.needsPrincipal {
			needs = 1
		}
		guest := 0
		if re.acceptsGuest {
			guest = 1
		}
		w.WriteString("  {" + cString(re.route.Method) + ", " + cString(re.route.Path) + ", " +
			cString(re.route.Label()) + ", " + params + ", " + strconv.Itoa(len(re.params)) + ", " +
			strconv.Itoa(needs) + ", " + strconv.Itoa(guest) + ", " + re.handlerCName + ", " +
			"INT64_C(" + strconv.FormatInt(re.freshWindow, 10) + ")")
		// The body-binder arc: the declared JSON body's schema table rides
		// last (the header appends it, so a positional hand-built table that
		// omits it zero-fills to NULL). Only a body route spells the member,
		// so a program without body routes emits the same entry line as
		// before this arc.
		if re.bodySchema != nil {
			w.WriteString(", " + re.bodySchema.cname)
		}
		w.WriteString("},\n")
	}
	w.WriteString("};\n\n")
}

// emitRouteServeMain writes the route-only program's main. A route-only program
// has no fn entry point (E_NO_MAIN under `belay run`), so the compiled binary's
// entry is the socket: parse `--port`, init the gym and the session store, hand
// the emitted table to the landed dispatcher through the serve loop, and print
// the actual listening address to stderr so a supervisor (and the serve gate)
// can reach a kernel-chosen port.
func emitRouteServeMain(w *strings.Builder, rp *routePlan, seed int64, foreignDecls map[string]string, foreignPreamble []string) {
	w.WriteString("typedef struct bel_route_serve_ctx {\n")
	w.WriteString("  bel_gym *gym;\n")
	w.WriteString("  const bel_route_table *table;\n")
	w.WriteString("} bel_route_serve_ctx;\n\n")

	w.WriteString("static int bel_route_serve_dispatch(void *ctx, const bel_http_request *req, bel_http_response *resp) {\n")
	w.WriteString("  bel_route_serve_ctx *c = (bel_route_serve_ctx *)ctx;\n")
	w.WriteString("  return bel_rt_serve_route_dispatch(c->gym, req, c->table, resp);\n")
	w.WriteString("}\n\n")

	w.WriteString("int main(int argc, char **argv) {\n")
	if len(foreignDecls) > 0 {
		w.WriteString("  if (argc > 1 && strcmp(argv[1], \"__belay-fs-sandbox\") == 0) {\n")
		w.WriteString("    return bel_rt_foreign_sandbox_main(argc, argv);\n")
		w.WriteString("  }\n")
	}
	w.WriteString("  int port = 0;\n")
	w.WriteString("  const char *host = \"127.0.0.1\";\n")
	w.WriteString("  for (int i = 1; i < argc; i++) {\n")
	w.WriteString("    if (strcmp(argv[i], \"--port\") == 0 && i + 1 < argc) {\n")
	w.WriteString("      port = atoi(argv[++i]);\n")
	w.WriteString("    }\n")
	w.WriteString("  }\n")
	w.WriteString("  bel_gym g;\n")
	w.WriteString("  bel_gym_init(&g, INT64_C(" + strconv.FormatInt(seed, 10) + "));\n")
	for _, cname := range foreignPreamble {
		w.WriteString("  bel_rt_foreign_preamble(&g, &" + cname + ", 1, 1);\n")
	}
	w.WriteString("  bel_session_store *sessions = bel_rt_session_store_new();\n")
	w.WriteString("  if (sessions == NULL) {\n")
	w.WriteString("    fprintf(stderr, \"serve: session store allocation failed\\n\");\n")
	w.WriteString("    return 1;\n")
	w.WriteString("  }\n")
	w.WriteString("  bel_route_table table;\n")
	w.WriteString("  table.entries = bel_route_entries;\n")
	w.WriteString("  table.nentries = " + strconv.Itoa(len(rp.routes)) + ";\n")
	w.WriteString("  table.sessions = sessions;\n")
	w.WriteString("  bel_route_serve_ctx ctx;\n")
	w.WriteString("  ctx.gym = &g;\n")
	w.WriteString("  ctx.table = &table;\n")
	w.WriteString("  bel_rt_serve_install_signal_handlers();\n")
	w.WriteString("  bel_serve_server *srv = bel_rt_serve_open(host, port, bel_route_serve_dispatch, &ctx);\n")
	w.WriteString("  if (srv == NULL) {\n")
	w.WriteString("    fprintf(stderr, \"serve: could not listen on %s:%d\\n\", host, port);\n")
	w.WriteString("    bel_rt_session_store_free(sessions);\n")
	w.WriteString("    return 1;\n")
	w.WriteString("  }\n")
	// C3-4c: the pinned startup order. The gym is initialized and the listener
	// is BOUND, so the kernel-chosen port is known — C-P2-1 passes it
	// (bel_rt_serve_port, the resolved port, never the requested spelling) and
	// the runtime pins the interpreter's ABI>=4 BIND_TCP rule on exactly that
	// port. The compiled serve now restricts ITSELF — the same Landlock
	// confinement the interpreter's serve applies after its bind — and only
	// then enters the accept loop (bel_rt_serve_run). A capable kernel that
	// refuses the ruleset is fatal; an unavailable kernel or an ABI below 4
	// degrades with the interpreter's own note, never silently claiming
	// confinement. There is deliberately no opt-out: serve.go's serve path
	// always calls interp.SelfConfine, so the compiled tier mirrors it by
	// always confining.
	//
	// C-P2-2: the scratch grant is the dedicated subtree, not the deployment
	// cwd. The "." spelling used to grant the whole directory read/write — a
	// planted .belay-secrets stayed readable after a clean confinement — so
	// the main now names ".belay-scratch" (created on demand by
	// bel_rt_self_confine; the runtime additionally scopes a "." spelling to
	// the same subtree and refuses grants that name or contain a sensitive
	// store). The runtime maps the old spelling too, so this line says what
	// the kernel actually grants.
	// C-P2-1: the resolved serve port rides the confinement call — the
	// kernel's BIND_TCP pin is scoped to exactly the port this serve bound.
	w.WriteString("  if (bel_rt_self_confine(\"" + scratchGrantPath +
		"\", argv[0], bel_rt_serve_port(srv)) != 0) {\n")
	w.WriteString("    fprintf(stderr, \"serve: self-confinement failed: %s\\n\", bel_rt_self_confine_note());\n")
	w.WriteString("    bel_rt_serve_free(srv);\n")
	w.WriteString("    bel_rt_session_store_free(sessions);\n")
	w.WriteString("    return 1;\n")
	w.WriteString("  }\n")
	w.WriteString("  if (bel_rt_self_confine_note()[0] != '\\0') {\n")
	w.WriteString("    fprintf(stderr, \"serve: %s\\n\", bel_rt_self_confine_note());\n")
	w.WriteString("  }\n")
	w.WriteString("  fprintf(stderr, \"serve: listening on http://%s:%d (loopback only; sessions are per-process)\\n\", host, bel_rt_serve_port(srv));\n")
	w.WriteString("  fflush(stderr);\n")
	w.WriteString("  int rc = bel_rt_serve_run(srv);\n")
	w.WriteString("  bel_rt_serve_free(srv);\n")
	w.WriteString("  bel_rt_session_store_free(sessions);\n")
	w.WriteString("  return rc == 0 ? 0 : 1;\n")
	w.WriteString("}\n")
}

// emitCombinedLoopServeMain writes the combined main for a program that
// declares one runloop AND routes (C3-4d). The entry has two modes:
//
//   - `--serve --port N --loop-events FILE`: the LIVE loop. The emitted spec's
//     host is created once (its init runs at new), the route table is bound to
//     the landed dispatcher, and a serve tick reads the durable stream. Each
//     complete line binds through bel_rt_json_bind_loop_event_spec, feeds the
//     host, and pumps it — so the loop handles events while the listener
//     answers routes. The startup order is the route-only main's: init the gym,
//     bind (bel_rt_serve_open), confine itself, then accept
//     (bel_rt_serve_run). The stream is opened before confinement so its
//     already-open descriptor keeps working under the ruleset.
//
//   - default / no --serve: the baked replay, through the same emitLoopReplay
//     the loop-only main uses. `build --events` parity is therefore preserved
//     byte for byte; the combined entry adds only the argv parse above it.
//
// A malformed stream line is non-fatal: the bind reports it, the line is
// skipped, and the listener keeps serving — the interpreter's
// "(line skipped)" discipline. A Shutdown line ends the loop, not the listener,
// exactly as the serve tick's contract states.
func emitCombinedLoopServeMain(w *strings.Builder, prog *interp.Program, ll *loopLowering, rp *routePlan, events []interp.RawLoopEvent, seed int64, foreignDecls map[string]string, foreignPreamble []string) error {
	idx := strconv.Itoa(ll.index)

	// The route dispatch context, shared with the route-only main's shape.
	w.WriteString("typedef struct bel_route_serve_ctx {\n")
	w.WriteString("  bel_gym *gym;\n")
	w.WriteString("  const bel_route_table *table;\n")
	w.WriteString("} bel_route_serve_ctx;\n\n")
	w.WriteString("static int bel_route_serve_dispatch(void *ctx, const bel_http_request *req, bel_http_response *resp) {\n")
	w.WriteString("  bel_route_serve_ctx *c = (bel_route_serve_ctx *)ctx;\n")
	w.WriteString("  return bel_rt_serve_route_dispatch(c->gym, req, c->table, resp);\n")
	w.WriteString("}\n\n")

	// The live-loop tick state: the host, the stream, and the partial line a
	// mid-write append leaves behind. Only complete lines are bound, exactly as
	// the interpreter's stream reader waits for its newline.
	w.WriteString("typedef struct bel_combined_loop_ctx {\n")
	w.WriteString("  bel_loop_host *host;\n")
	w.WriteString("  FILE *stream;\n")
	w.WriteString("  const char *path;\n")
	w.WriteString("  int done;\n")
	w.WriteString("  char partial[4096];\n")
	w.WriteString("  size_t npartial;\n")
	w.WriteString("} bel_combined_loop_ctx;\n\n")

	w.WriteString("static void bel_combined_handle_line(bel_combined_loop_ctx *c, const char *line) {\n")
	w.WriteString("  bel_loop_trace_event ev;\n")
	fmt.Fprintf(w, "  if (bel_rt_json_bind_loop_event_spec(&bel_loop_%s_spec, line, &ev) != 0) {\n", idx)
	w.WriteString("    fprintf(stderr, \"serve: --loop-events %s: %s (line skipped)\\n\", c->path, bel_rt_json_bind_last_error());\n")
	w.WriteString("    return;\n")
	w.WriteString("  }\n")
	w.WriteString("  bel_rt_loop_host_feed(c->host, ev.variant, ev.payloads, ev.np);\n")
	w.WriteString("  bel_rt_json_bind_event_free(&ev);\n")
	w.WriteString("}\n\n")

	w.WriteString("static int bel_combined_loop_tick(void *opaque) {\n")
	w.WriteString("  bel_combined_loop_ctx *c = (bel_combined_loop_ctx *)opaque;\n")
	w.WriteString("  char buf[4096];\n")
	w.WriteString("  if (c->done) {\n")
	w.WriteString("    return 1;\n")
	w.WriteString("  }\n")
	w.WriteString("  while (fgets(buf, (int)sizeof buf, c->stream) != NULL) {\n")
	w.WriteString("    size_t n = strlen(buf);\n")
	w.WriteString("    int complete = n > 0 && buf[n - 1] == '\\n';\n")
	w.WriteString("    if (c->npartial + n > sizeof(c->partial) - 1) {\n")
	w.WriteString("      fprintf(stderr, \"serve: --loop-events %s: line longer than %d bytes (line skipped)\\n\", c->path, (int)sizeof(c->partial) - 1);\n")
	w.WriteString("      c->npartial = 0;\n")
	w.WriteString("      continue;\n")
	w.WriteString("    }\n")
	w.WriteString("    memcpy(c->partial + c->npartial, buf, n);\n")
	w.WriteString("    c->npartial += n;\n")
	w.WriteString("    if (!complete) {\n")
	w.WriteString("      continue;\n")
	w.WriteString("    }\n")
	w.WriteString("    c->partial[c->npartial] = '\\0';\n")
	w.WriteString("    while (c->npartial > 0 && (c->partial[c->npartial - 1] == '\\n' || c->partial[c->npartial - 1] == '\\r')) {\n")
	w.WriteString("      c->partial[--c->npartial] = '\\0';\n")
	w.WriteString("    }\n")
	w.WriteString("    if (c->partial[0] != '\\0') {\n")
	w.WriteString("      bel_combined_handle_line(c, c->partial);\n")
	w.WriteString("    }\n")
	w.WriteString("    c->npartial = 0;\n")
	w.WriteString("  }\n")
	// A regular-file read at EOF stays at EOF; clearerr lets a later append be
	// seen on the next poll without reopening the stream under the ruleset.
	w.WriteString("  clearerr(c->stream);\n")
	w.WriteString("  if (bel_rt_loop_host_pump_live(c->host, stdout)) {\n")
	w.WriteString("    c->done = 1;\n")
	w.WriteString("  }\n")
	w.WriteString("  return c->done;\n")
	w.WriteString("}\n\n")

	w.WriteString("int main(int argc, char **argv) {\n")
	if len(foreignDecls) > 0 {
		w.WriteString("  if (argc > 1 && strcmp(argv[1], \"__belay-fs-sandbox\") == 0) {\n")
		w.WriteString("    return bel_rt_foreign_sandbox_main(argc, argv);\n")
		w.WriteString("  }\n")
	}
	w.WriteString("  int serve = 0;\n")
	w.WriteString("  int port = 0;\n")
	w.WriteString("  const char *loop_events = NULL;\n")
	w.WriteString("  for (int i = 1; i < argc; i++) {\n")
	w.WriteString("    if (strcmp(argv[i], \"--serve\") == 0) {\n")
	w.WriteString("      serve = 1;\n")
	w.WriteString("    } else if (strcmp(argv[i], \"--port\") == 0 && i + 1 < argc) {\n")
	w.WriteString("      port = atoi(argv[++i]);\n")
	w.WriteString("    } else if (strcmp(argv[i], \"--loop-events\") == 0 && i + 1 < argc) {\n")
	w.WriteString("      loop_events = argv[++i];\n")
	w.WriteString("    }\n")
	w.WriteString("  }\n")

	// Default: the baked replay, exactly the loop-only main's body. It owns its
	// own gym init, so the serve branch below stays a separate scope.
	w.WriteString("  if (!serve) {\n")
	if err := emitLoopReplay(w, prog, ll, events, seed, foreignPreamble); err != nil {
		return err
	}
	w.WriteString("    return 0;\n")
	w.WriteString("  }\n")

	// Serve: the live loop. A program with a declared runloop cannot be served
	// without a stream; refusing here mirrors the interpreter's serve gate
	// rather than inventing an idle loop.
	fmt.Fprintf(w, "  if (loop_events == NULL) {\n")
	fmt.Fprintf(w, "    fprintf(stderr, \"serve: runloop `%%s`: --serve needs --loop-events FILE\\n\", %s);\n", cString(ll.name))
	w.WriteString("    return 1;\n")
	w.WriteString("  }\n")

	w.WriteString("  const char *listen_host = \"127.0.0.1\";\n")
	w.WriteString("  bel_gym g;\n")
	fmt.Fprintf(w, "  bel_gym_init(&g, INT64_C(%d));\n", seed)
	for _, cname := range foreignPreamble {
		fmt.Fprintf(w, "  bel_rt_foreign_preamble(&g, &%s, 1, 1);\n", cname)
	}
	w.WriteString("  bel_session_store *sessions = bel_rt_session_store_new();\n")
	w.WriteString("  if (sessions == NULL) {\n")
	w.WriteString("    fprintf(stderr, \"serve: session store allocation failed\\n\");\n")
	w.WriteString("    return 1;\n")
	w.WriteString("  }\n")
	w.WriteString("  bel_route_table table;\n")
	w.WriteString("  table.entries = bel_route_entries;\n")
	fmt.Fprintf(w, "  table.nentries = %s;\n", strconv.Itoa(len(rp.routes)))
	w.WriteString("  table.sessions = sessions;\n")
	w.WriteString("  bel_route_serve_ctx ctx;\n")
	w.WriteString("  ctx.gym = &g;\n")
	w.WriteString("  ctx.table = &table;\n")
	w.WriteString("  bel_loop_host *loop_host = bel_rt_loop_host_new(&g, &bel_loop_" + idx + "_spec);\n")
	w.WriteString("  if (loop_host == NULL) {\n")
	w.WriteString("    fprintf(stderr, \"serve: runloop host allocation failed\\n\");\n")
	w.WriteString("    bel_rt_session_store_free(sessions);\n")
	w.WriteString("    return 1;\n")
	w.WriteString("  }\n")
	w.WriteString("  FILE *stream = fopen(loop_events, \"r\");\n")
	w.WriteString("  if (stream == NULL) {\n")
	w.WriteString("    fprintf(stderr, \"serve: --loop-events %s: cannot open for reading\\n\", loop_events);\n")
	w.WriteString("    bel_rt_loop_host_free(loop_host);\n")
	w.WriteString("    bel_rt_session_store_free(sessions);\n")
	w.WriteString("    return 1;\n")
	w.WriteString("  }\n")
	w.WriteString("  bel_combined_loop_ctx lctx;\n")
	w.WriteString("  lctx.host = loop_host;\n")
	w.WriteString("  lctx.stream = stream;\n")
	w.WriteString("  lctx.path = loop_events;\n")
	w.WriteString("  lctx.done = 0;\n")
	w.WriteString("  lctx.npartial = 0;\n")
	w.WriteString("  bel_rt_serve_install_signal_handlers();\n")
	w.WriteString("  bel_serve_server *srv = bel_rt_serve_open(listen_host, port, bel_route_serve_dispatch, &ctx);\n")
	w.WriteString("  if (srv == NULL) {\n")
	w.WriteString("    fprintf(stderr, \"serve: could not listen on %s:%d\\n\", listen_host, port);\n")
	w.WriteString("    fclose(stream);\n")
	w.WriteString("    bel_rt_loop_host_free(loop_host);\n")
	w.WriteString("    bel_rt_session_store_free(sessions);\n")
	w.WriteString("    return 1;\n")
	w.WriteString("  }\n")
	// The tick is installed after bind and before accept. The loop's stream is
	// read on the listener's own thread at the top of every poll iteration.
	w.WriteString("  bel_rt_serve_set_tick(srv, bel_combined_loop_tick, &lctx);\n")
	// C-P2-1: the resolved serve port rides the confinement call — the
	// kernel's BIND_TCP pin is scoped to exactly the port this serve bound
	// (see the route-only main above).
	w.WriteString("  if (bel_rt_self_confine(\"" + scratchGrantPath +
		"\", argv[0], bel_rt_serve_port(srv)) != 0) {\n")
	w.WriteString("    fprintf(stderr, \"serve: self-confinement failed: %s\\n\", bel_rt_self_confine_note());\n")
	w.WriteString("    bel_rt_serve_free(srv);\n")
	w.WriteString("    fclose(stream);\n")
	w.WriteString("    bel_rt_loop_host_free(loop_host);\n")
	w.WriteString("    bel_rt_session_store_free(sessions);\n")
	w.WriteString("    return 1;\n")
	w.WriteString("  }\n")
	w.WriteString("  if (bel_rt_self_confine_note()[0] != '\\0') {\n")
	w.WriteString("    fprintf(stderr, \"serve: %s\\n\", bel_rt_self_confine_note());\n")
	w.WriteString("  }\n")
	w.WriteString("  fprintf(stderr, \"serve: listening on http://%s:%d (loopback only; sessions are per-process)\\n\", listen_host, bel_rt_serve_port(srv));\n")
	w.WriteString("  fflush(stderr);\n")
	w.WriteString("  int rc = bel_rt_serve_run(srv);\n")
	w.WriteString("  bel_rt_serve_free(srv);\n")
	w.WriteString("  fclose(stream);\n")
	w.WriteString("  bel_rt_loop_host_free(loop_host);\n")
	w.WriteString("  bel_rt_session_store_free(sessions);\n")
	w.WriteString("  return rc == 0 ? 0 : 1;\n")
	w.WriteString("}\n")
	return nil
}
