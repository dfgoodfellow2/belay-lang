package backend

// The body-binder arc, increment 1: the emitter's schema-table machinery,
// GATED. The landed derivation (deriveRoutePlan) still refuses a body route
// with E_BUILD — the flip is increment 2's, deliberate: this increment lands
// the machinery with no behavior change. The gated derivation
// (deriveRoutePlanBody) is the test-visible entry point: it builds the same
// route plan plus the body-schema tables, and the tests here pin
//
//   - the tables: field names in declaration order, the type tags
//     (Tainted<String> -> BEL_BODY_STRING, the checker's clean-String
//     backstop tag for a hand-built shape), the Decimal scale, the List
//     element chains, and the DAG links for named body references;
//   - the DAG layout: a referenced schema is derived before its referent and
//     emitted once;
//   - the synthetic `body` parameter is skipped in the route entry (the
//     dispatcher appends the bound record as the last parameter);
//   - the emitted tables compile against the shipped runtime (Build's own
//     translation-unit list);
//   - the landed path is untouched: EmitProgram still refuses the same
//     program (TestRouteBodyRefusedAsLaterLink pins that side).

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/construct"
	"github.com/belay-lang/belay/interp"
)

// richBodyProgram is the full-shape body program: every admitted field type,
// a nested named body, and a List over a named body (the DAG).
const richBodyProgram = `module claims exposing ()

body Sub {
  tag: Tainted<String>
}

body Claim {
  name: Tainted<String>
  value: Int
  ok: Bool
  amount: Decimal<2>
  tags: List<Tainted<String>>
  sub: Sub
}

body Team {
  members: List<Sub>
}

role Admin

route POST /claims (p: Principal<Admin, Write>) body Claim -> Int
{
  0
}

route POST /teams (p: Principal<Admin, Write>) body Team -> Int
{
  0
}
`

// loadRouteProgram checks one source and returns the checked program.
func loadRouteProgram(t *testing.T, src string) *interp.Program {
	t.Helper()
	name := "route.belay"
	for _, line := range strings.Split(src, "\n") {
		if fields := strings.Fields(strings.TrimSpace(line)); len(fields) >= 2 && fields[0] == "module" {
			name = fields[1] + ".belay"
			break
		}
	}
	sources := []construct.Source{{Name: name, Src: []byte(src)}}
	p := check.LoadProjectWithOptions(sources, check.ProjectOptions{PinFS: runloopPinFS(name, src)})
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	prog, lerr := interp.LoadProgram(p.Program)
	if lerr != nil {
		t.Fatalf("lower: %v", lerr)
	}
	return prog
}

func TestRouteBodySchemaGatedEmission(t *testing.T) {
	prog := loadRouteProgram(t, richBodyProgram)
	if _, err := deriveRoutePlan(prog); err == nil {
		t.Fatal("deriveRoutePlan: want the landed E_BUILD refusal, got a plan")
	}
	rp, err := deriveRoutePlanBody(prog)
	if err != nil {
		t.Fatalf("deriveRoutePlanBody: %v", err)
	}
	if len(rp.bodies) != 3 {
		t.Fatalf("bodies = %d, want 3 (Sub, Claim, Team)", len(rp.bodies))
	}
	// The DAG order: Sub (referenced by both) is derived first.
	if rp.bodies[0].name != "Sub" {
		t.Fatalf("first body schema = %s, want Sub (the DAG dependency)", rp.bodies[0].name)
	}
	if got := []string{rp.bodies[1].name, rp.bodies[2].name}; got[0] != "Claim" || got[1] != "Team" {
		t.Fatalf("body order = %v, want Claim then Team", got)
	}

	claim := rp.bodies[1]
	wantTags := []struct {
		name string
		tag  string
	}{
		{"name", "BEL_BODY_STRING"},
		{"value", "BEL_BODY_INT"},
		{"ok", "BEL_BODY_BOOL"},
		{"amount", "BEL_BODY_DECIMAL"},
		{"tags", "BEL_BODY_LIST"},
		{"sub", "BEL_BODY_RECORD"},
	}
	if len(claim.fields) != len(wantTags) {
		t.Fatalf("claim fields = %d, want %d", len(claim.fields), len(wantTags))
	}
	for i, w := range wantTags {
		f := claim.fields[i]
		if f.name != w.name || f.t.tag != w.tag {
			t.Errorf("claim field %d = {%s %s}, want {%s %s}", i, f.name, f.t.tag, w.name, w.tag)
		}
	}
	if claim.fields[3].t.scale != 2 {
		t.Errorf("amount scale = %d, want 2", claim.fields[3].t.scale)
	}
	if claim.fields[4].t.elem == nil || claim.fields[4].t.elem.tag != "BEL_BODY_STRING" {
		t.Errorf("tags element is not BEL_BODY_STRING")
	}
	if claim.fields[5].t.ref == nil || claim.fields[5].t.ref.name != "Sub" {
		t.Errorf("sub does not reference the Sub schema")
	}

	// The route entries: the synthetic `body` parameter never becomes a
	// bel_route_param — a route carries exactly its declared Principal.
	for i, re := range rp.routes {
		if len(re.params) != 1 || re.params[0].name != "p" {
			t.Errorf("route %d carried %v; want only the declared Principal (the synthetic body param must be skipped)", i, re.params)
		}
	}
	if rp.routes[0].bodySchema == nil || rp.routes[0].bodySchema.name != "Claim" {
		t.Errorf("/claims does not name the Claim schema")
	}
	if rp.routes[1].bodySchema == nil || rp.routes[1].bodySchema.name != "Team" {
		t.Errorf("/teams does not name the Team schema")
	}

	// The emitted tables carry the shape the runtime parser reads.
	w := &strings.Builder{}
	emitBodySchemaTables(w, rp.bodies)
	csrc := w.String()
	for _, want := range []string{
		"static const bel_body_schema bel_body_s_Sub;",
		"static const bel_body_schema bel_body_s_Claim;",
		`static const bel_body_field bel_body_f_bel_body_s_Claim[] = {`,
		`{"name", &bel_body_ty_`,
		`{ "Claim", bel_body_f_bel_body_s_Claim, 6 };`,
		"BEL_BODY_DECIMAL, 2",
		"BEL_BODY_LIST, 0, &bel_body_ty_",
		"BEL_BODY_RECORD, 0, NULL, &bel_body_s_Sub",
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("emitted body tables missing %q:\n%s", want, csrc)
		}
	}

	// The tables compile against the shipped runtime — the same Build unit
	// list, so the emitted shape is buildable, not just well-formed text.
	requireCC(t)
	main := "#include \"belay_rt.h\"\n\n" + csrc + `int main(void) {
  return (int)(bel_body_s_Claim.nfields == 6 && bel_body_s_Sub.nfields == 1);
}
`
	out := t.TempDir() + "/body_tables"
	if err := Build(main, out); err != nil {
		t.Fatalf("Build body tables: %v\nC source:\n%s", err, main)
	}
}

// TestRouteBodySingleFieldGatedEmission pins the smallest body program (the
// routeBodyProgram fixture) through the gated derivation, and — with the
// table wired into the entry line — the entry initializer that the runtime
// dispatcher reads.
func TestRouteBodySingleFieldGatedEmission(t *testing.T) {
	prog := loadRouteProgram(t, routeBodyProgram)
	rp, err := deriveRoutePlanBody(prog)
	if err != nil {
		t.Fatalf("deriveRoutePlanBody: %v", err)
	}
	if len(rp.bodies) != 1 || rp.bodies[0].name != "Address" {
		t.Fatalf("bodies = %v, want one Address schema", rp.bodies)
	}
	w := &strings.Builder{}
	emitRouteWrappersAndTable(w, rp)
	csrc := w.String()
	for _, want := range []string{
		"static const bel_body_schema bel_body_s_Address = { \"Address\", bel_body_f_bel_body_s_Address, 1 };",
		"route_h0, INT64_C(0), bel_body_s_Address},",
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("emitted route table missing %q:\n%s", want, csrc)
		}
	}
	// The handler wrapper forwards the whole Fn.Params positionally — the
	// declared principal AND the synthetic body record the dispatcher
	// appended last (len(Fn.Params) == 2, while re.params carries only the
	// principal: the synthetic `body` never becomes a bel_route_param).
	if !strings.Contains(csrc, "route_claims(g, 13, 2, params[0], params[1]);") {
		t.Errorf("the wrapper does not forward the body record positionally:\n%s", csrc)
	}
}
