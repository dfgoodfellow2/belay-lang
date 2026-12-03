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
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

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
}

// routePlan is the whole program's route emission, in declaration order.
type routePlan struct {
	routes []routeEmit
}

// deriveRoutePlan builds the emission plan from prog.Routes. A route that
// declares a JSON request body is refused: the landed dispatch surface binds
// path parameters only, and the compiled tier has no C JSON body binder. That
// is an honest chain-position refusal, not a silent omission of the route.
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

// emitRouteWrappersAndTable writes the dispatch wrappers, the per-route
// parameter arrays, and the route entry array. Definitions are ordered so every
// reference has a definition above it: wrappers call the emitted bodies, and
// the table names the wrappers.
func emitRouteWrappersAndTable(w *strings.Builder, rp *routePlan) {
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
			strconv.Itoa(needs) + ", " + strconv.Itoa(guest) + ", " + re.handlerCName + "},\n")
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
	// is BOUND, so the kernel-chosen port is known and no bind-port rule is
	// needed. The compiled serve now restricts ITSELF — the same Landlock
	// confinement the interpreter's serve applies after its bind — and only
	// then enters the accept loop (bel_rt_serve_run). A capable kernel that
	// refuses the ruleset is fatal; an unavailable kernel degrades with a note,
	// never silently claiming confinement. There is deliberately no opt-out:
	// serve.go's serve path always calls interp.SelfConfine, so the compiled
	// tier mirrors it by always confining.
	w.WriteString("  if (bel_rt_self_confine(\".\", argv[0]) != 0) {\n")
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
