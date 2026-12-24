package syntax_test

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return src
}

func parseDisplayName(name string) string {
	if name == "laws.expected.belay" {
		return "laws.belay"
	}
	return name
}

func parseFixture(t *testing.T, name string) *syntax.File {
	t.Helper()
	f, err := syntax.Parse(parseDisplayName(name), readFixture(t, name))
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return f
}

func TestParseReportFixture(t *testing.T) {
	f := parseFixture(t, "report.belay")
	if f.Registry != nil {
		t.Fatalf("report fixture should not have a registry header")
	}
	if len(f.Decls) != 5 {
		t.Fatalf("got %d declarations, want 5", len(f.Decls))
	}

	sc0, ok := f.Decls[2].(*syntax.ScopeDecl)
	if !ok || sc0.Name != "Org" || sc0.Param.Name != "id" || sc0.Param.Type.Name != "OrgId" {
		t.Fatalf("unexpected first scope: %#v", f.Decls[2])
	}
	sc1, ok := f.Decls[3].(*syntax.ScopeDecl)
	if !ok || sc1.Name != "Student" || sc1.Param.Type.Name != "S" {
		t.Fatalf("unexpected second scope: %#v", f.Decls[3])
	}

	fn, ok := f.Decls[4].(*syntax.FnDecl)
	if !ok || fn.Name != "student_report" {
		t.Fatalf("unexpected function decl: %#v", f.Decls[4])
	}
	if len(fn.Params) != 3 {
		t.Fatalf("got %d params, want 3", len(fn.Params))
	}
	if fn.Params[0].Type.Kind != syntax.TypeUnion || len(fn.Params[0].Type.Union) != 2 {
		t.Errorf("first param should be a union: %#v", fn.Params[0].Type)
	}
	db := fn.Params[1].Type
	if db.Name != "DbCapability" || db.Style != syntax.ArgsAngle || len(db.Args) != 1 {
		t.Fatalf("second param type: %#v", db)
	}
	org := db.Args[0]
	if org.Name != "Org" || org.Style != syntax.ArgsParen || len(org.Args) != 1 {
		t.Fatalf("Org application: %#v", org)
	}
	if org.Args[0].Kind != syntax.TypeLiteral || org.Args[0].Lit != "apsis" {
		t.Errorf("Org literal = %#v", org.Args[0])
	}
	if fn.Return.Name != "Report" || len(fn.Return.Args) != 1 || fn.Return.Args[0].Name != "Private" {
		t.Errorf("return type = %#v", fn.Return)
	}

	if len(fn.Contracts) != 3 {
		t.Fatalf("got %d contracts, want 3", len(fn.Contracts))
	}
	if fn.Contracts[0].Kind != syntax.ContractRequires || fn.Contracts[0].Verb.Name != "lawful_student_data_access" {
		t.Errorf("contract 0 = %#v", fn.Contracts[0])
	}
	if fn.Contracts[1].Kind != syntax.ContractRequires || fn.Contracts[1].Verb.Name != "live" {
		t.Errorf("contract 1 = %#v", fn.Contracts[1])
	}
	if fn.Contracts[2].Kind != syntax.ContractEnsures || fn.Contracts[2].Verb.Name != "safe_report_render" {
		t.Errorf("contract 2 = %#v", fn.Contracts[2])
	}
	args := fn.Contracts[0].Verb.Args
	if len(args) != 2 || args[0].Kind != syntax.ArgSym || args[0].Value != "p" || args[1].Value != "id" {
		t.Errorf("contract args = %#v", args)
	}
	if !bytes.Contains([]byte(fn.Body), []byte("Report.render(row_result)")) {
		t.Errorf("body missing render call: %q", fn.Body)
	}
	if bytes.Contains([]byte(fn.Body), []byte("  let row")) {
		t.Errorf("body was not dedented: %q", fn.Body)
	}
}

func TestParseVerbsFixture(t *testing.T) {
	f := parseFixture(t, "verbs.belay")
	if f.Registry == nil || f.Registry.Name != "acme/auth" || f.Registry.Version != "v0.4.1" {
		t.Fatalf("registry = %#v", f.Registry)
	}
	if len(f.Decls) != 3 {
		t.Fatalf("got %d declarations, want 3", len(f.Decls))
	}

	audited, ok := f.Decls[0].(*syntax.VerbDecl)
	if !ok || audited.Name != "audited" {
		t.Fatalf("decl 0 = %#v", f.Decls[0])
	}
	if len(audited.Ensures) != 2 || audited.Ensures[0].Name != "precedes" || audited.Ensures[1].Name != "provenance_chain" {
		t.Errorf("audited ensures = %#v", audited.Ensures)
	}

	lawful, ok := f.Decls[1].(*syntax.VerbDecl)
	if !ok || lawful.Name != "lawful_student_data_access" {
		t.Fatalf("decl 1 = %#v", f.Decls[1])
	}
	if len(lawful.Params) != 2 || lawful.Params[0].Type.Kind != syntax.TypeUnion {
		t.Errorf("lawful params = %#v", lawful.Params)
	}
	if len(lawful.Ensures) != 2 {
		t.Fatalf("lawful ensures = %#v", lawful.Ensures)
	}
	if lawful.Ensures[0].Name != "audited" || lawful.Ensures[1].Name != "scoped_to" {
		t.Errorf("ensures not canonical: %#v", lawful.Ensures)
	}
	auditedArgs := lawful.Ensures[0].Args
	if len(auditedArgs) != 2 {
		t.Fatalf("audited args = %#v", auditedArgs)
	}
	if auditedArgs[0].Kind != syntax.ArgAtom || auditedArgs[0].Value != ".student_data_read" {
		t.Errorf("atom arg = %#v", auditedArgs[0])
	}
	if auditedArgs[1].Name != "by" || auditedArgs[1].Kind != syntax.ArgSym || auditedArgs[1].Value != "p" {
		t.Errorf("named arg = %#v", auditedArgs[1])
	}

	safe, ok := f.Decls[2].(*syntax.VerbDecl)
	if !ok || safe.Name != "safe_report_render" {
		t.Fatalf("decl 2 = %#v", f.Decls[2])
	}
	if len(safe.Ensures) != 2 || safe.Ensures[0].Name != "redacts" || safe.Ensures[1].Name != "within_local_transport" {
		t.Errorf("safe ensures = %#v", safe.Ensures)
	}
}

func TestParseLawsFixture(t *testing.T) {
	f := parseFixture(t, "laws.belay")
	if len(f.Decls) != 2 {
		t.Fatalf("got %d declarations, want 2", len(f.Decls))
	}

	flag, ok := f.Decls[0].(*syntax.LawDecl)
	if !ok || flag.Name != "no_unauth_student_data" {
		t.Fatalf("decl 0 = %#v", f.Decls[0])
	}
	if len(flag.For) != 1 || flag.For[0].Name != "r" || flag.For[0].Type.Name != "Route" {
		t.Errorf("quantifier = %#v", flag.For)
	}
	if len(flag.Claims) != 1 {
		t.Fatalf("claims = %#v", flag.Claims)
	}
	call, ok := flag.Claims[0].(*syntax.CallExpr)
	if !ok || call.Callee != "requires_identity_binding" || len(call.Args) != 1 {
		t.Errorf("first claim = %#v", flag.Claims[0])
	}

	audit, ok := f.Decls[1].(*syntax.LawDecl)
	if !ok || audit.Name != "audit_truth" {
		t.Fatalf("decl 1 = %#v", f.Decls[1])
	}
	if len(audit.Claims) != 1 {
		t.Fatalf("audit claims = %#v", audit.Claims)
	}
	impl, ok := audit.Claims[0].(*syntax.BinaryExpr)
	if !ok || impl.Op != "implies" {
		t.Fatalf("claim should normalize -> to implies: %#v", audit.Claims[0])
	}
	left, ok := impl.Left.(*syntax.BinaryExpr)
	if !ok || left.Op != "in" {
		t.Errorf("left of implies = %#v", impl.Left)
	}
	right, ok := impl.Right.(*syntax.CallExpr)
	if !ok || right.Callee != "e.by.has_provenance" {
		t.Errorf("right of implies = %#v", impl.Right)
	}
}

func TestRoundTripFixtures(t *testing.T) {
	for _, name := range []string{"report.belay", "verbs.belay", "laws.belay", "laws.expected.belay"} {
		t.Run(name, func(t *testing.T) {
			first := parseFixture(t, name)
			normalized := *first
			if normalized.Module != nil {
				m := *normalized.Module
				m.Line, m.Col = 0, 0
				normalized.Module = &m
			}
			formatted := belayfmt.Format(first)

			second, err := syntax.Parse(name+" (formatted)", formatted)
			if err != nil {
				t.Fatalf("reparse formatted %s: %v\n%s", name, err, formatted)
			}
			if second.Module != nil {
				m := *second.Module
				m.Line, m.Col = 0, 0
				second.Module = &m
			}
			if !reflect.DeepEqual(&normalized, second) {
				t.Fatalf("AST changed after round trip for %s", name)
			}
			if again := belayfmt.Format(second); !bytes.Equal(formatted, again) {
				t.Fatalf("formatter is not a fixed point for %s", name)
			}
		})
	}
}

func TestLawsFormatsToExpected(t *testing.T) {
	got := belayfmt.Format(parseFixture(t, "laws.belay"))
	want := readFixture(t, "laws.expected.belay")
	if !bytes.Equal(got, want) {
		t.Fatalf("laws canonical form mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// TestClaimImpliesRightAssoc pins the claim parser to the pinned table:
// `a implies b implies c` is `a implies (b implies c)`, in both the parsed AST
// and the formatter's re-parse. The pre-M24 parser built a left-associative
// loop, so `belay fmt` dropped the parentheses from a right-nested claim and
// the re-parsed claim changed meaning (and its proof verdict).
func TestClaimImpliesRightAssoc(t *testing.T) {
	parse := func(t *testing.T, src string) *syntax.File {
		t.Helper()
		f, err := syntax.Parse("implies.belay", []byte(src))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		return f
	}
	claims := func(t *testing.T, f *syntax.File) []syntax.Expr {
		t.Helper()
		if len(f.Decls) != 1 {
			t.Fatalf("decls = %d, want 1", len(f.Decls))
		}
		law, ok := f.Decls[0].(*syntax.LawDecl)
		if !ok {
			t.Fatalf("decl = %#v", f.Decls[0])
		}
		return law.Claims
	}

	const rightNested = `law t:
  for n: Int
  is_positive(n) implies (is_zero(n) implies is_negative(n))
`
	first := parse(t, rightNested)
	root, ok := claims(t, first)[0].(*syntax.BinaryExpr)
	if !ok || root.Op != "implies" {
		t.Fatalf("claim = %#v, want implies", claims(t, first)[0])
	}
	if _, ok := root.Right.(*syntax.BinaryExpr); !ok {
		t.Fatalf("right of implies = %#v, want a nested implies (right-assoc)", root.Right)
	}

	formatted := belayfmt.Format(first)
	second := parse(t, string(formatted))
	if got := claims(t, second)[0]; !reflect.DeepEqual(claims(t, first)[0], got) {
		t.Fatalf("AST changed after format round trip\n--- formatted ---\n%s\n--- got ---\n%#v\n--- want ---\n%#v",
			formatted, got, claims(t, first)[0])
	}

	const leftNested = `law t:
  for n: Int
  (is_positive(n) implies is_zero(n)) implies is_negative(n)
`
	left := parse(t, leftNested)
	lroot, ok := claims(t, left)[0].(*syntax.BinaryExpr)
	if !ok {
		t.Fatalf("claim = %#v", claims(t, left)[0])
	}
	if _, ok := lroot.Left.(*syntax.BinaryExpr); !ok {
		t.Fatalf("left of implies = %#v, want a nested implies (explicit parens)", lroot.Left)
	}
	leftFormatted := belayfmt.Format(left)
	if !strings.Contains(string(leftFormatted), "(is_positive(n) implies is_zero(n)) implies is_negative(n)") {
		t.Fatalf("left-nested claim lost its parentheses:\n%s", leftFormatted)
	}
	leftAgain := parse(t, string(leftFormatted))
	if !reflect.DeepEqual(claims(t, left)[0], claims(t, leftAgain)[0]) {
		t.Fatal("left-nested claim did not round-trip AST-equal")
	}
}

func TestParseRouteWithAlias(t *testing.T) {
	src := `route GET /student/:id/report as student_report_view
  (p: Principal<Student> | Principal<Teacher>, id: S) -> Report<Private>
  requires live(p)
  ensures safe_report_render(result, id)
{ ... }
`
	f, err := syntax.Parse("route.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(f.Decls) != 1 {
		t.Fatalf("decls = %d", len(f.Decls))
	}
	r, ok := f.Decls[0].(*syntax.RouteDecl)
	if !ok {
		t.Fatalf("decl = %#v", f.Decls[0])
	}
	if r.Method != "GET" || r.Path != "/student/:id/report" {
		t.Errorf("method/path = %s %s", r.Method, r.Path)
	}
	if !r.HasAlias || r.Alias != "student_report_view" {
		t.Errorf("alias = %#v", r)
	}
	if len(r.Params) != 2 || r.Return == nil || r.Return.Name != "Report" {
		t.Errorf("signature = %#v", r)
	}
	if len(r.Contracts) != 2 || r.Body != "..." {
		t.Errorf("contracts/body = %#v body=%q", r.Contracts, r.Body)
	}
}

func TestParseForeign(t *testing.T) {
	src := `foreign trusted go.kin_auth
  bounds net.to(.google_jwks), fs.ro(.jwt_keys)
  (pw: Tainted<Password>) -> Bool
  accepted_risk: timing_side_channels, jwt_alg_pinning
`
	f, err := syntax.Parse("foreign.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	d, ok := f.Decls[0].(*syntax.ForeignDecl)
	if !ok {
		t.Fatalf("decl = %#v", f.Decls[0])
	}
	if !d.Trusted || d.Name != "go.kin_auth" {
		t.Errorf("foreign = %#v", d)
	}
	if len(d.Bounds) != 2 {
		t.Fatalf("bounds = %#v", d.Bounds)
	}
	if d.Bounds[0].Name != "fs.ro" || d.Bounds[1].Name != "net.to" {
		t.Errorf("bounds should be sorted: %#v", d.Bounds)
	}
	if d.Bounds[1].Args[0].Kind != syntax.ArgAtom || d.Bounds[1].Args[0].Value != ".google_jwks" {
		t.Errorf("bound atom = %#v", d.Bounds[1].Args)
	}
	if len(d.AcceptedRisk) != 2 || d.AcceptedRisk[0] != "jwt_alg_pinning" {
		t.Errorf("accepted risks should be sorted: %#v", d.AcceptedRisk)
	}
}

// TestParseForeignEngine pins the pack-ization increment-2 engine clause: a
// foreign may name the db engine it implements with `engine: NAME`, and the
// clause parses into ForeignDecl.Engine exactly like `accepted_risk:`.
func TestParseForeignEngine(t *testing.T) {
	src := `foreign trusted go.sqlite
  (op: String) -> Row
  engine: go.sqlite
`
	f, err := syntax.Parse("engine.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	d, ok := f.Decls[0].(*syntax.ForeignDecl)
	if !ok {
		t.Fatalf("decl = %#v", f.Decls[0])
	}
	if d.Engine != "go.sqlite" {
		t.Fatalf("engine = %q, want go.sqlite", d.Engine)
	}

	// The engine clause is contextual (not a reserved word), so a foreign with
	// no clause keeps an empty Engine — the default.
	bare, err := syntax.Parse("bare.belay", []byte("foreign trusted go.sqlite\n  (op: String) -> Row\n"))
	if err != nil {
		t.Fatalf("parse bare: %v", err)
	}
	if bd, _ := bare.Decls[0].(*syntax.ForeignDecl); bd.Engine != "" {
		t.Fatalf("bare engine = %q, want empty", bd.Engine)
	}

	// Pack-ization increment 1: the set opens for go.postgres, and the parser
	// accepts the name exactly like any engine — the clause is engine-neutral.
	pg, err := syntax.Parse("pg.belay", []byte("foreign trusted go.postgres\n  (op: String) -> Row\n  engine: go.postgres\n"))
	if err != nil {
		t.Fatalf("parse go.postgres: %v", err)
	}
	if pd, _ := pg.Decls[0].(*syntax.ForeignDecl); pd.Engine != "go.postgres" {
		t.Fatalf("go.postgres engine = %q, want go.postgres", pd.Engine)
	}
}

// TestParseForeignPlain pins the sealed-at-rest opt-out (storage-
// generalization §9.2.2, I6): the bare contextual word `plain` immediately
// after the engine clause parses into ForeignDecl.Plain; a `plain` on a
// non-engine foreign is a targeted parse refusal, never a silently ignored
// word.
func TestParseForeignPlain(t *testing.T) {
	src := "foreign trusted go.sqlite\n  (op: String) -> Row\n  engine: go.sqlite plain\n"
	f, err := syntax.Parse("plain.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	d, ok := f.Decls[0].(*syntax.ForeignDecl)
	if !ok {
		t.Fatalf("decl = %#v", f.Decls[0])
	}
	if !d.Plain {
		t.Fatal("plain = false, want the opt-out parsed")
	}
	if d.Engine != "go.sqlite" {
		t.Fatalf("engine = %q, want go.sqlite", d.Engine)
	}

	// No word keeps Plain false — the default (sealed).
	bare, err := syntax.Parse("bare.belay", []byte("foreign trusted go.sqlite\n  (op: String) -> Row\n  engine: go.sqlite\n"))
	if err != nil {
		t.Fatalf("parse bare: %v", err)
	}
	if bd, _ := bare.Decls[0].(*syntax.ForeignDecl); bd.Plain {
		t.Fatal("bare plain = true, want the default (sealed)")
	}

	// A stray `plain` with no engine clause refuses with the targeted text.
	_, err = syntax.Parse("stray.belay", []byte("foreign trusted go.sqlite\n  (op: String) -> Row\n  plain\n"))
	if err == nil {
		t.Fatal("stray plain = nil error, want a parse refusal")
	}
	if !strings.Contains(err.Error(), "plain` sealing opt-out belongs to an engine declaration") {
		t.Fatalf("error = %v, want the targeted refusal", err)
	}
}

func TestParseEmptyAndMinimalForms(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{"empty function", "fn f() -> T {}"},
		{"empty verb", "verb v():\n  ensures ok()"},
		{"scope", "scope Org(id: OrgId)"},
		{"bare foreign", "foreign go.f(p: X) -> Y"},
		{"law without quantifier", "law simple: a == b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := syntax.Parse(tt.name, []byte(tt.src)); err != nil {
				t.Fatalf("parse: %v", err)
			}
		})
	}
}

func TestParseCanonicalizesContractOrder(t *testing.T) {
	src := `fn f() -> T
  ensures z()
  requires b()
  requires a()
{}`
	f, err := syntax.Parse("order.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	fn := f.Decls[0].(*syntax.FnDecl)
	want := []string{"a", "b", "z"}
	for i, w := range want {
		if fn.Contracts[i].Verb.Name != w {
			t.Errorf("contract %d = %s, want %s", i, fn.Contracts[i].Verb.Name, w)
		}
	}
	if fn.Contracts[0].Kind != syntax.ContractRequires || fn.Contracts[2].Kind != syntax.ContractEnsures {
		t.Errorf("contract sections not canonical: %#v", fn.Contracts)
	}
}

func TestDeriveRouteName(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{"/student/:id/report", "student_report"},
		{"/v1/parse/meal", "v1_parse_meal"},
		{"/login", "login"},
		{"/", "root"},
		{"/student/:id/report-card", "student_report_card"},
	}
	for _, tt := range tests {
		if got := syntax.DeriveRouteName("GET", tt.path); got != tt.want {
			t.Errorf("DeriveRouteName(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}

func TestCheckRoutesCollision(t *testing.T) {
	src := readFixture(t, "collision.belay")
	f, err := syntax.Parse("collision.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	infos := syntax.RouteInfos(src, f)
	if len(infos) != 2 {
		t.Fatalf("route infos = %d, want 2", len(infos))
	}
	if infos[0].Name != "student_report" || infos[1].Name != "student_report" {
		t.Errorf("derived names = %q, %q", infos[0].Name, infos[1].Name)
	}
	if infos[0].Line != 6 || infos[1].Line != 11 {
		t.Errorf("declaration lines = %d, %d, want 6, 11", infos[0].Line, infos[1].Line)
	}

	errs := syntax.CheckRoutes(src, f)
	if len(errs) != 1 {
		t.Fatalf("diagnostics = %d, want 1: %v", len(errs), errs)
	}
	e := errs[0]
	if e.Code != belayerr.ECollision {
		t.Errorf("code = %s, want %s", e.Code, belayerr.ECollision)
	}
	if e.Line != 11 || e.Col != 1 {
		t.Errorf("position = %d:%d, want 11:1", e.Line, e.Col)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{"as name", "first declared at 6:1", "/student/:id/report"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
}

func TestCheckRoutesAliasOverrides(t *testing.T) {
	src := []byte(`route GET /student/:id/report as student_report_view
  (id: S) -> Report<Private>
{}

route GET /student/report/:id
  (id: S) -> Report<Private>
{}
`)
	f, err := syntax.Parse("alias.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if errs := syntax.CheckRoutes(src, f); len(errs) != 0 {
		t.Fatalf("alias should suppress the collision, got %v", errs)
	}
	infos := syntax.RouteInfos(src, f)
	if infos[0].Name != "student_report_view" || infos[1].Name != "student_report" {
		t.Errorf("effective names = %q, %q", infos[0].Name, infos[1].Name)
	}
}

func TestCheckRoutesDuplicateAliases(t *testing.T) {
	src := []byte(`route GET /one as shared
  () -> T
{}

route POST /two as shared
  () -> T
{}
`)
	f, err := syntax.Parse("alias.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	errs := syntax.CheckRoutes(src, f)
	if len(errs) != 1 || errs[0].Code != belayerr.ECollision {
		t.Fatalf("diagnostics = %v, want one E_COLLISION", errs)
	}
	if errs[0].Line != 5 {
		t.Errorf("collision line = %d, want 5", errs[0].Line)
	}
}

func TestParseErrorsAreStructured(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{"missing declaration", "fn"},
		{"missing return type", "fn f() ->"},
		{"missing body brace", "fn f() -> T"},
		{"unterminated block", "fn f() -> T {"},
		{"bad route method", "route PATCH /x\n{}\n"},
		{"bad contract arg", "fn f() -> T\n  requires live(+)\n{}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := syntax.Parse(tt.name, []byte(tt.src))
			if err == nil {
				t.Fatal("expected an error")
			}
			e, ok := err.(*belayerr.Err)
			if !ok {
				t.Fatalf("error type = %T, want *errors.Err", err)
			}
			if e.Code != belayerr.EParse {
				t.Errorf("code = %s, want %s", e.Code, belayerr.EParse)
			}
			if e.Line < 1 || e.Col < 1 {
				t.Errorf("bad position %d:%d", e.Line, e.Col)
			}
			if len(e.Hints) == 0 {
				t.Errorf("parse error should carry hints: %#v", e)
			}
		})
	}
}

// TestParseLawClaimTermsWiden pins the M12 grammar: a law claim's term operands
// carry the body term language (arithmetic, `len(...)`, `++`), while the claim
// structure (comparisons, and/or/implies) is unchanged.
func TestParseLawClaimTermsWiden(t *testing.T) {
	src := `law len_concat:
  for a: String
  for b: String
  len(a ++ b) == len(a) + len(b)
`
	f, err := syntax.Parse("terms.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	law, ok := f.Decls[0].(*syntax.LawDecl)
	if !ok || law.Name != "len_concat" {
		t.Fatalf("decl = %#v", f.Decls[0])
	}
	if len(law.For) != 2 || law.For[0].Type.Name != "String" || law.For[1].Type.Name != "String" {
		t.Fatalf("quantifiers = %#v", law.For)
	}
	claim, ok := law.Claims[0].(*syntax.BinaryExpr)
	if !ok || claim.Op != "==" {
		t.Fatalf("claim = %#v", law.Claims[0])
	}
	left, ok := claim.Left.(*syntax.CallExpr)
	if !ok || left.Callee != "len" || len(left.Args) != 1 {
		t.Fatalf("left = %#v, want len(...)", claim.Left)
	}
	concat, ok := left.Args[0].(*syntax.BinaryExpr)
	if !ok || concat.Op != "++" {
		t.Fatalf("len argument = %#v, want a ++ b", left.Args[0])
	}
	right, ok := claim.Right.(*syntax.BinaryExpr)
	if !ok || right.Op != "+" {
		t.Fatalf("right = %#v, want len(a) + len(b)", claim.Right)
	}
	if lc, ok := right.Left.(*syntax.CallExpr); !ok || lc.Callee != "len" {
		t.Fatalf("right.Left = %#v, want len(a)", right.Left)
	}
}

// TestParseLawClaimTermPrecedence checks that the law term tier uses the shared
// operator table: `*` binds tighter than `+`, and unary `-` tighter than `*`.
func TestParseLawClaimTermPrecedence(t *testing.T) {
	src := `law arith:
  for n: Int
  -n * 2 < 0
  n + 2 * 3 == 7
`
	f, err := syntax.Parse("arith.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	law := f.Decls[0].(*syntax.LawDecl)
	if len(law.Claims) != 2 {
		t.Fatalf("claims = %d, want 2", len(law.Claims))
	}
	second := law.Claims[1].(*syntax.BinaryExpr)
	sum := second.Left.(*syntax.BinaryExpr)
	if sum.Op != "+" {
		t.Fatalf("left = %q, want +", sum.Op)
	}
	if mul, ok := sum.Right.(*syntax.BinaryExpr); !ok || mul.Op != "*" {
		t.Fatalf("sum right = %#v, want 2 * 3", sum.Right)
	}
	first := law.Claims[0].(*syntax.BinaryExpr)
	prod := first.Left.(*syntax.BinaryExpr)
	if prod.Op != "*" {
		t.Fatalf("first left = %q, want *", prod.Op)
	}
	neg, ok := prod.Left.(*syntax.NegExpr)
	if !ok {
		t.Fatalf("product left = %#v, want unary -n", prod.Left)
	}
	if name, ok := neg.Operand.(*syntax.NameExpr); !ok || name.Name != "n" {
		t.Fatalf("unary operand = %#v, want n", neg.Operand)
	}
}

// TestParseLawClaimGroupingStillClaimLevel checks that parenthesized Boolean
// claim structure and parenthesized term grouping coexist: the claim tier wins
// for `(a or b) and c`, and arithmetic grouping works inside a comparison.
func TestParseLawClaimGroupingStillClaimLevel(t *testing.T) {
	src := `law mixed:
  for n: Int
  (n < 1 or n < 2) and (n + 1) * 2 == 4
`
	f, err := syntax.Parse("mixed.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	claim := f.Decls[0].(*syntax.LawDecl).Claims[0].(*syntax.BinaryExpr)
	if claim.Op != "and" {
		t.Fatalf("root = %q, want and", claim.Op)
	}
	if or, ok := claim.Left.(*syntax.BinaryExpr); !ok || or.Op != "or" {
		t.Fatalf("left = %#v, want the grouped disjunction", claim.Left)
	}
	eq, ok := claim.Right.(*syntax.BinaryExpr)
	if !ok || eq.Op != "==" {
		t.Fatalf("right = %#v, want the arithmetic comparison", claim.Right)
	}
	mul, ok := eq.Left.(*syntax.BinaryExpr)
	if !ok || mul.Op != "*" {
		t.Fatalf("comparison left = %#v, want (n + 1) * 2", eq.Left)
	}
}

// TestParseInterfaceImplCapability pins the M18a declaration shapes: the
// interface method set with contracts, the explicit impl with its method bodies
// (parsed like fn bodies), and the capability's interface set. The Base tables
// ship the gym's authority vocabulary and reserve their names.
func TestParseInterfaceImplCapability(t *testing.T) {
	src := []byte(`interface Counter read extends Base {
  fn count() -> Int
    ensures is_at_least(result, 0)
  fn reset() -> Int
}

impl Counter for MockCounter {
  fn count() -> Int
  {
    3
  }
  fn reset() -> Int
  {
    0
  }
}

capability Store: DbRead, DbWrite
`)
	f, err := syntax.Parse("test.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(f.Decls) != 3 {
		t.Fatalf("decls = %d, want 3", len(f.Decls))
	}

	iface, ok := f.Decls[0].(*syntax.InterfaceDecl)
	if !ok {
		t.Fatalf("decl 0 = %T, want *InterfaceDecl", f.Decls[0])
	}
	if iface.Name != "Counter" || !iface.Read {
		t.Errorf("interface = %q read=%v, want Counter read", iface.Name, iface.Read)
	}
	if !reflect.DeepEqual(iface.Extends, []string{"Base"}) {
		t.Errorf("extends = %v, want [Base]", iface.Extends)
	}
	if len(iface.Methods) != 2 || iface.Methods[0].Name != "count" || len(iface.Methods[0].Contracts) != 1 {
		t.Fatalf("methods = %#v, want count (1 contract) then reset", iface.Methods)
	}
	if iface.Methods[0].Contracts[0].Kind != syntax.ContractEnsures {
		t.Errorf("contract kind = %v, want ensures", iface.Methods[0].Contracts[0].Kind)
	}

	impl, ok := f.Decls[1].(*syntax.ImplDecl)
	if !ok {
		t.Fatalf("decl 1 = %T, want *ImplDecl", f.Decls[1])
	}
	if impl.Interface != "Counter" || impl.For != "MockCounter" {
		t.Errorf("impl = %s for %s, want Counter for MockCounter", impl.Interface, impl.For)
	}
	if len(impl.Methods) != 2 || impl.Methods[0].Body != "3" {
		t.Errorf("impl methods = %#v, want two methods with canonical bodies", impl.Methods)
	}

	cap, ok := f.Decls[2].(*syntax.CapabilityDecl)
	if !ok {
		t.Fatalf("decl 2 = %T, want *CapabilityDecl", f.Decls[2])
	}
	if !reflect.DeepEqual(cap.Interfaces, []string{"DbRead", "DbWrite"}) {
		t.Errorf("capability set = %v, want [DbRead DbWrite]", cap.Interfaces)
	}
}

// TestBaseAuthorityTables pins the Base interface/capability surface to the
// gym's capability families and the reserved-name set.
func TestBaseAuthorityTables(t *testing.T) {
	names := syntax.BaseInterfaceNames()
	want := []string{"Ordered", "Audit", "Clock", "Time", "Identity", "DbRead", "DbWrite", "FsRead", "FsWrite", "Net", "Print", "Random", "ChanMake", "ChanSend", "ChanRecv", "ChanClose", "Spawn", "ArenaFactory"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("Base interfaces = %v, want %v", names, want)
	}
	for _, n := range want {
		if !syntax.IsBaseInterface(n) || !syntax.IsBaseName(n) {
			t.Errorf("`%s` should be a reserved Base name", n)
		}
	}
	// Read authority is opt-in; write interfaces compose their read half.
	if !syntax.BaseInterfaces()[0].Read && names[0] == "Audit" {
		t.Errorf("Audit should be read-authority")
	}
	dbWrite := map[string]bool{}
	for _, d := range syntax.BaseInterfaces() {
		if d.Name == "DbWrite" {
			if d.Read {
				t.Error("DbWrite must not be read-authority")
			}
			for _, e := range d.Extends {
				dbWrite[e] = true
			}
		}
	}
	if !dbWrite["DbRead"] {
		t.Error("DbWrite must extend DbRead (composition)")
	}
	caps := map[string][]string{}
	for _, d := range syntax.BaseCapabilityDecls() {
		caps[d.Name] = d.Interfaces
	}
	if !reflect.DeepEqual(caps["DbCapability"], []string{"DbRead", "DbWrite"}) {
		t.Errorf("DbCapability set = %v", caps["DbCapability"])
	}
	if !reflect.DeepEqual(caps["NetCapability"], []string{"Net"}) {
		t.Errorf("NetCapability set = %v", caps["NetCapability"])
	}
	for _, n := range syntax.BaseCapabilityNames() {
		if !syntax.IsBaseCapability(n) || !syntax.IsBaseName(n) {
			t.Errorf("`%s` should be a reserved Base name", n)
		}
	}
}

// TestParseWorldDecl pins the M18b world shape and the Base world table: a
// world is a named profile of declared capabilities, and `demo` is the gym's
// profile with a deliberately read-only ScratchDb and no network.
func TestParseWorldDecl(t *testing.T) {
	src := []byte(`world apsis {
  capability DbCapability: DbRead, DbWrite
  capability NetCapability: Net
}
`)
	f, err := syntax.Parse("test.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(f.Decls) != 1 {
		t.Fatalf("decls = %d, want 1", len(f.Decls))
	}
	w, ok := f.Decls[0].(*syntax.WorldDecl)
	if !ok {
		t.Fatalf("decl = %T, want *WorldDecl", f.Decls[0])
	}
	if w.Name != "apsis" || len(w.Capabilities) != 2 {
		t.Fatalf("world = %#v, want apsis with two capabilities", w)
	}
	if !reflect.DeepEqual(w.Capabilities[0].Interfaces, []string{"DbRead", "DbWrite"}) {
		t.Errorf("DbCapability set = %v", w.Capabilities[0].Interfaces)
	}

	base := syntax.BaseWorlds()
	if len(base) != 1 || base[0].Name != "demo" {
		t.Fatalf("Base worlds = %v, want [demo]", syntax.BaseWorldNames())
	}
	sets := map[string][]string{}
	for _, c := range base[0].Capabilities {
		sets[c.Name] = c.Interfaces
	}
	if !reflect.DeepEqual(sets["DbCapability"], []string{"DbRead"}) {
		t.Errorf("demo DbCapability set = %v, want the read-only narrowing", sets["DbCapability"])
	}
	if _, hasNet := sets["NetCapability"]; hasNet {
		t.Error("demo must not provide NetCapability")
	}
	if !syntax.IsBaseWorld("demo") || !syntax.IsBaseName("demo") {
		t.Error("demo must be a reserved Base name")
	}
}

// TestParseWorldFSRoots pins the M28b world extension: a world body may carry
// `fs_root: "path"` entries alongside capability entries, and the root strings
// are kept verbatim with their declaration positions.
func TestParseWorldFSRoots(t *testing.T) {
	src := []byte(`world local {
  fs_root: "./data"
  capability FsCapability: FsRead, FsWrite
  fs_root: "../fixtures"
}
`)
	f, err := syntax.Parse("test.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(f.Decls) != 1 {
		t.Fatalf("decls = %d, want 1", len(f.Decls))
	}
	w, ok := f.Decls[0].(*syntax.WorldDecl)
	if !ok {
		t.Fatalf("decl = %T, want *WorldDecl", f.Decls[0])
	}
	if w.Name != "local" {
		t.Errorf("name = %q, want local", w.Name)
	}
	if len(w.FSRoots) != 2 {
		t.Fatalf("roots = %#v, want 2", w.FSRoots)
	}
	if w.FSRoots[0].Path != "./data" || w.FSRoots[0].Line != 2 {
		t.Errorf("root[0] = %#v, want ./data at line 2", w.FSRoots[0])
	}
	if w.FSRoots[1].Path != "../fixtures" || w.FSRoots[1].Line != 4 {
		t.Errorf("root[1] = %#v, want ../fixtures at line 4", w.FSRoots[1])
	}
	if len(w.Capabilities) != 1 || w.Capabilities[0].Name != "FsCapability" {
		t.Errorf("capabilities = %#v, want FsCapability", w.Capabilities)
	}
}

// TestParseWorldDeployment pins the TR-5 world extension: the operator-owned
// data tier is a bare identifier entry, parsed once; a duplicate is a parse
// error. The checker (not the parser) validates the value.
func TestParseWorldDeployment(t *testing.T) {
	src := []byte(`world apsis {
  deployment: shared
  fs_root: "./data"
  capability DbCapability: DbRead
}
`)
	f, err := syntax.Parse("test.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	w, ok := f.Decls[0].(*syntax.WorldDecl)
	if !ok {
		t.Fatalf("decl = %T, want *WorldDecl", f.Decls[0])
	}
	if w.Deployment != "shared" {
		t.Fatalf("deployment = %q, want shared", w.Deployment)
	}

	dup := []byte("world apsis {\n  deployment: local\n  deployment: ci\n}\n")
	if _, err := syntax.Parse("test.belay", dup); err == nil {
		t.Fatal("duplicate deployment parsed, want a declaration error")
	}
}

// TestParseWorldFSRootRejections pins the two declaration defects a root cannot
// have: an empty path and an interpolated path (a root is reviewed content, not
// a computed runtime value).
func TestParseWorldFSRootRejections(t *testing.T) {
	for _, tc := range []struct {
		name string
		root string
	}{
		{"empty", `fs_root: ""`},
		{"interpolated", `fs_root: "${dir}/data"`},
		{"not a string", `fs_root: 42`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte("world local {\n  " + tc.root + "\n}\n")
			_, err := syntax.Parse("test.belay", src)
			if err == nil {
				t.Fatalf("parse accepted %q, want a parse error", tc.root)
			}
		})
	}
}

// TestParseIdentityDeclarations pins the M36a additive syntax surface: `role`
// declarations, the `scope ... for ROLE` mapping, `binds_identity` on an
// interface and a capability, and the `public`/`public_write` route modifiers.
// Batch 1 is parser-only, so nothing here is rejected by the checker yet.
func TestParseIdentityDeclarations(t *testing.T) {
	src := []byte(`role Guest
role Student
role Teacher

scope Student(id: Int) for Student
scope Legacy(id: Int)

interface DbRead read binds_identity {
  fn count() -> Int
}

capability DbCapability: DbRead, DbWrite binds_identity

route GET /health public
  () -> String
{ "ok" }

route POST /signup public_write
  (name: Tainted<String>) -> Unit
{ }
`)
	f, err := syntax.Parse("identity.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(f.Decls) != 9 {
		t.Fatalf("decls = %d, want 9", len(f.Decls))
	}

	var roles []string
	for _, d := range f.Decls[0:3] {
		r, ok := d.(*syntax.RoleDecl)
		if !ok {
			t.Fatalf("decl = %T, want *RoleDecl", d)
		}
		roles = append(roles, r.Name)
	}
	if got, want := strings.Join(roles, ","), "Guest,Student,Teacher"; got != want {
		t.Errorf("roles = %q, want %q", got, want)
	}

	sc := f.Decls[3].(*syntax.ScopeDecl)
	if sc.Name != "Student" || sc.For != "Student" {
		t.Errorf("scope = %#v, want Student for Student", sc)
	}
	legacy := f.Decls[4].(*syntax.ScopeDecl)
	if legacy.Name != "Legacy" || legacy.For != "" {
		t.Errorf("legacy scope = %#v, want empty For", legacy)
	}

	iface := f.Decls[5].(*syntax.InterfaceDecl)
	if !iface.Read || !iface.BindsIdentity {
		t.Errorf("interface modifiers = read:%v binds_identity:%v, want both", iface.Read, iface.BindsIdentity)
	}
	cap := f.Decls[6].(*syntax.CapabilityDecl)
	if !cap.BindsIdentity || len(cap.Interfaces) != 2 {
		t.Errorf("capability = %#v, want two interfaces + binds_identity", cap)
	}

	get := f.Decls[7].(*syntax.RouteDecl)
	if !get.Public || get.PublicWrite {
		t.Errorf("GET modifiers = public:%v public_write:%v, want public only", get.Public, get.PublicWrite)
	}
	post := f.Decls[8].(*syntax.RouteDecl)
	if post.Public || !post.PublicWrite {
		t.Errorf("POST modifiers = public:%v public_write:%v, want public_write only", post.Public, post.PublicWrite)
	}
}

// TestParsePublicWriteRoute pins the Q7 `public_write` modifier separately so
// the two flags cannot be confused.
func TestParsePublicWriteRoute(t *testing.T) {
	f, err := syntax.Parse("signup.belay", []byte(`route POST /signup public_write
  (name: Tainted<String>) -> Unit
{ }
`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	r := f.Decls[0].(*syntax.RouteDecl)
	if r.Public || !r.PublicWrite {
		t.Fatalf("modifiers = public:%v public_write:%v, want public_write only", r.Public, r.PublicWrite)
	}
}

// TestParseIdentityDeclSites checks that DeclSites reports a contextual `role`
// declaration at its keyword position and that the following declarations keep
// their own positions (the checker aligns decls to sites by index).
func TestParseIdentityDeclSites(t *testing.T) {
	src := []byte(`role Student
role Teacher
scope Student(id: Int) for Student
route GET /health public
  () -> String
{ "ok" }
`)
	sites := syntax.DeclSites(src)
	if len(sites) != 4 {
		t.Fatalf("sites = %#v, want 4", sites)
	}
	if sites[0].Line != 1 || sites[0].Col != 1 || sites[1].Line != 2 || sites[1].Col != 1 {
		t.Errorf("role sites = %#v, want lines 1-2 at column 1", sites[0:2])
	}
	if sites[2].Line != 3 || sites[3].Line != 4 {
		t.Errorf("following sites = %#v, want lines 3,4", sites[2:])
	}
}

// TestRoleStaysContextual pins the additive property: `role` is not a reserved
// word, so it remains usable as a function name, a parameter name, and a type
// field, and a law claim list stops before a following role declaration.
func TestRoleStaysContextual(t *testing.T) {
	src := []byte(`law named:
  a == b

role Student

fn role(role: Int) -> Int { role }

type Holder {
  role: Int
}
`)
	f, err := syntax.Parse("contextual.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(f.Decls) != 4 {
		t.Fatalf("decls = %d, want 4 (law, role, fn, type)", len(f.Decls))
	}
	if _, ok := f.Decls[1].(*syntax.RoleDecl); !ok {
		t.Fatalf("decl[1] = %T, want *RoleDecl", f.Decls[1])
	}
	fn, ok := f.Decls[2].(*syntax.FnDecl)
	if !ok || fn.Name != "role" || len(fn.Params) != 1 || fn.Params[0].Name != "role" {
		t.Fatalf("fn = %#v, want fn role(role: Int)", f.Decls[2])
	}
}

// TestParseScopeKindClause pins the I2 kind clause (tenancy RFC ruling Q1):
// `scope X(...) for R kind TOKEN` parses the token into ScopeDecl.Kind beside
// the role mapping, and the positional form on a no-`for` scope also parses
// (carrying Kind with an empty For) so the checker can refuse it there — a
// legacy contract scope has no role edge for the kind to bind.
func TestParseScopeKindClause(t *testing.T) {
	f, err := syntax.Parse("kinds.belay", []byte(`role Agent
role Librarian
scope AgentRows(id: Int) for Agent kind owner
scope Library(id: Int) for Librarian kind org
scope Legacy(id: Int) kind admin
scope Plain(id: Int) for Agent
`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(f.Decls) != 6 {
		t.Fatalf("decls = %d, want 6", len(f.Decls))
	}
	sc := f.Decls[2].(*syntax.ScopeDecl)
	if sc.Name != "AgentRows" || sc.For != "Agent" || sc.Kind != "owner" {
		t.Errorf("scope = %#v, want AgentRows for Agent kind owner", sc)
	}
	sc = f.Decls[3].(*syntax.ScopeDecl)
	if sc.Name != "Library" || sc.For != "Librarian" || sc.Kind != "org" {
		t.Errorf("scope = %#v, want Library for Librarian kind org", sc)
	}
	// The positional form parses; the refusal lives in the checker.
	sc = f.Decls[4].(*syntax.ScopeDecl)
	if sc.Name != "Legacy" || sc.For != "" || sc.Kind != "admin" {
		t.Errorf("legacy scope = %#v, want Legacy with empty For kind admin", sc)
	}
	// The absent clause stays empty.
	sc = f.Decls[5].(*syntax.ScopeDecl)
	if sc.Name != "Plain" || sc.Kind != "" {
		t.Errorf("absent-kind scope = %#v, want empty Kind", sc)
	}
}

// TestKindStaysContextual pins that `kind` is a contextual keyword beside
// `for`: a role named Kind, a parameter named kind, and a field named kind all
// still parse, and an identifier `kind` after a role mapping only opens the
// clause (no other declaration can begin with it).
func TestKindStaysContextual(t *testing.T) {
	f, err := syntax.Parse("contextual.belay", []byte(`role Kind

fn f(kind: Int) -> Int { kind }

type Holder {
  kind: Int
}
`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(f.Decls) != 3 {
		t.Fatalf("decls = %d, want 3 (role, fn, type)", len(f.Decls))
	}
	if r := f.Decls[0].(*syntax.RoleDecl); r.Name != "Kind" {
		t.Errorf("role = %#v, want Kind", r)
	}
	fn := f.Decls[1].(*syntax.FnDecl)
	if fn.Name != "f" || fn.Params[0].Name != "kind" {
		t.Errorf("fn = %#v, want f(kind: Int)", fn)
	}
	if ty := f.Decls[2].(*syntax.TypeDecl); ty.Fields[0].Name != "kind" {
		t.Errorf("field = %#v, want kind", ty.Fields[0])
	}
}

// rowsKeyFields finds one rows declaration's fields by name, failing the
// test when the declaration or a field is missing.
func rowsKeyFields(t *testing.T, f *syntax.File, schema string) []syntax.FieldDecl {
	t.Helper()
	for _, d := range f.Decls {
		rd, ok := d.(*syntax.RowsDecl)
		if !ok || rd.Name != schema {
			continue
		}
		return rd.Fields
	}
	t.Fatalf("no rows declaration %q in %#v", schema, f.Decls)
	return nil
}

// TestRowsKeyFieldParses pins the natural-key marker's parse face (record-
// surface arc I1, design-record-surface §4.1): the contextual identifier
// `key` directly after a field's type marks it `Key: true` — on a one-field
// schema and alongside other fields — and TWO marked fields still parse, the
// checker (not the parser) being the marker's authority on the one-key rule.
func TestRowsKeyFieldParses(t *testing.T) {
	f, err := syntax.Parse("keys.belay", []byte(`rows Entry {
  path: String key
}

rows Multi {
  path: String key
  title: String
  n: Int key
}
`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	entry := rowsKeyFields(t, f, "Entry")
	if len(entry) != 1 || entry[0].Name != "path" || !entry[0].Key {
		t.Fatalf("Entry fields = %#v, want path: String key", entry)
	}
	multi := rowsKeyFields(t, f, "Multi")
	if len(multi) != 3 {
		t.Fatalf("Multi fields = %d, want 3", len(multi))
	}
	if !multi[0].Key || multi[1].Key || !multi[2].Key {
		t.Fatalf("Multi key markers = %v/%v/%v, want true/false/true",
			multi[0].Key, multi[1].Key, multi[2].Key)
	}
}

// TestKeyStaysALegalFieldName pins the marker's loose-form guard: `key` is a
// contextual identifier, never a reserved word — a field NAMED `key` in the
// loose same-line form parses exactly as before the marker existed, on one
// line (comma-separated) and in the bracketed list form. The marker is the
// ident only when the next token is not the `:` of the field form, so
// `key: Int` is a field, byte-for-byte the pre-marker behavior.
func TestKeyStaysALegalFieldName(t *testing.T) {
	f, err := syntax.Parse("keyname.belay", []byte(`type Holder {
  a: String, key: Int
}

rows Entry {
  name: String, key: Int
}
`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	holder := f.Decls[0].(*syntax.TypeDecl)
	if holder.Fields[1].Name != "key" || holder.Fields[1].Key {
		t.Fatalf("Holder field = %#v, want the plain field `key`", holder.Fields[1])
	}
	entry := rowsKeyFields(t, f, "Entry")
	if len(entry) != 2 || entry[1].Name != "key" || entry[1].Key {
		t.Fatalf("Entry fields = %#v, want name: String + the plain field `key`", entry)
	}
}
