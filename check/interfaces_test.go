package check_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// interfacesProject loads named fixtures from testdata/interfaces as one
// project.
func interfacesProject(t *testing.T, names ...string) *check.Project {
	t.Helper()
	return interfacesProjectInWorld(t, "demo", names...)
}

// interfacesProjectInWorld loads interfaces fixtures targeting one world.
func interfacesProjectInWorld(t *testing.T, world string, names ...string) *check.Project {
	t.Helper()
	sources := make([]check.Source, 0, len(names))
	for _, name := range names {
		path := filepath.Join("..", "testdata", "interfaces", name)
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read fixture %s: %v", name, err)
		}
		sources = append(sources, check.Source{Name: path, Src: src})
	}
	return check.LoadProjectInWorld(sources, world)
}

// requireCode asserts that list contains exactly want occurrences of code.
func requireCode(t *testing.T, list belayerr.List, code belayerr.Code, want int) []*belayerr.Err {
	t.Helper()
	got := errorsWithCode(list, code)
	if len(got) != want {
		t.Fatalf("%s diagnostics = %d, want %d: %v", code, len(got), want, list)
	}
	return got
}

func TestInterfaceRegistrationUnknowns(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "unknown extends",
			src: `interface A extends Missing {
  fn m() -> Int
}
`,
			want: []string{"unknown interface `Missing` in `extends` of interface `A`", "DbRead"},
		},
		{
			name: "unknown capability interface",
			src: `capability Store: DbRead, MissingInterface
`,
			want: []string{"unknown interface `MissingInterface` in capability `Store`"},
		},
		{
			name: "extends cycle",
			src: `interface A extends B {
  fn a() -> Int
}

interface B extends A {
  fn b() -> Int
}
`,
			want: []string{"participates in an extends cycle", "A -> B -> A"},
		},
		{
			name: "conflicting composed method",
			src: `interface Left {
  fn value() -> Int
}

interface Right {
  fn value() -> String
}

capability Both: Left, Right
`,
			want: []string{"method `value` is declared by `Left` and `Right` with different signatures", "unambiguous"},
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			res := checkSource(t, tt.src)
			errs := requireCode(t, res.Errors, belayerr.EInterface, 1)
			joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
			for _, want := range tt.want {
				if !strings.Contains(joined, want) {
					t.Errorf("diagnostic missing %q:\n%s", want, joined)
				}
			}
		})
	}
}

func TestInterfaceReservedNames(t *testing.T) {
	for _, src := range []string{
		"interface DbRead {\n  fn m() -> Int\n}\n",
		"interface Result {\n  fn m() -> Int\n}\n",
		"capability FsCapability: DbRead\n",
		"capability LookupError: DbRead\n",
	} {
		res := checkSource(t, src)
		errs := requireCode(t, res.Errors, belayerr.ECollision, 1)
		if !strings.Contains(errs[0].Msg, "reserved Base name") {
			t.Errorf("src %q: message = %q, want the reservation", src, errs[0].Msg)
		}
		if !strings.Contains(strings.Join(errs[0].Hints, "\n"), "Base types, interfaces, capabilities, and worlds") {
			t.Errorf("src %q: hints = %v, want the Base reservation hint", src, errs[0].Hints)
		}
	}
}

func TestImplCoverageAndSignatures(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "missing method",
			src: `interface Reader read {
  fn fetch() -> Int
  fn size() -> Int
}

type Mock {
  rows: Int
}

impl Reader for Mock {
  fn fetch() -> Int {
    0
  }
}
`,
			want: "method `size` is not implemented",
		},
		{
			name: "return type mismatch",
			src: `interface Reader read {
  fn fetch() -> Int
}

type Mock {
  rows: Int
}

impl Reader for Mock {
  fn fetch() -> String {
    "x"
  }
}
`,
			want: "returns `String`, the interface declares `Int`",
		},
		{
			name: "parameter type mismatch",
			src: `interface Reader read {
  fn fetch(id: Int) -> Int
}

type Mock {
  rows: Int
}

impl Reader for Mock {
  fn fetch(id: String) -> Int {
    0
  }
}
`,
			want: "parameter 1 of `fetch` is `String`, the interface declares `Int`",
		},
		{
			name: "extra method",
			src: `interface Reader read {
  fn fetch() -> Int
}

type Mock {
  rows: Int
}

impl Reader for Mock {
  fn fetch() -> Int {
    0
  }
  fn extra() -> Int {
    0
  }
}
`,
			want: "method `extra` is not declared by interface `Reader`",
		},
		{
			name: "undeclared implementing type",
			src: `interface Reader read {
  fn fetch() -> Int
}

impl Reader for Ghost {
  fn fetch() -> Int {
    0
  }
}
`,
			want: "implementing type `Ghost` is not a declared type",
		},
		{
			name: "unknown interface",
			src: `type Mock {
  rows: Int
}

impl Missing for Mock {
  fn fetch() -> Int {
    0
  }
}
`,
			want: "unknown interface `Missing` in impl",
		},
		{
			name: "duplicate method",
			src: `interface Reader read {
  fn fetch() -> Int
}

type Mock {
  rows: Int
}

impl Reader for Mock {
  fn fetch() -> Int {
    0
  }
  fn fetch() -> Int {
    1
  }
}
`,
			want: "method `fetch` is implemented more than once",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			res := checkSource(t, tt.src)
			if len(res.Errors) == 0 {
				t.Fatalf("errors = 0, want an E_INTERFACE")
			}
			joined := res.Errors[0].Msg + "\n" + strings.Join(res.Errors[0].Hints, "\n")
			if res.Errors[0].Code != belayerr.EInterface {
				t.Errorf("code = %s, want %s", res.Errors[0].Code, belayerr.EInterface)
			}
			if !strings.Contains(joined, tt.want) {
				t.Errorf("diagnostic missing %q:\n%s", tt.want, joined)
			}
		})
	}
}

func TestDuplicateImplProjectCollision(t *testing.T) {
	a := `interface Reader read {
  fn fetch() -> Int
}

type Mock {
  rows: Int
}

impl Reader for Mock {
  fn fetch() -> Int {
    0
  }
}
`
	b := `impl Reader for Mock {
  fn fetch() -> Int {
    1
  }
}
`
	p := check.LoadProject([]check.Source{
		{Name: "a.belay", Src: []byte(a)},
		{Name: "b.belay", Src: []byte(b)},
	})
	errs := requireCode(t, p.AllErrors(), belayerr.ECollision, 1)
	if !strings.Contains(errs[0].Msg, "impl Reader for Mock") {
		t.Errorf("message = %q, want the duplicate impl named", errs[0].Msg)
	}
}

func TestInterfacesFixtureChecksClean(t *testing.T) {
	for _, name := range []string{"store.belay", "get_safe.belay"} {
		p := interfacesProject(t, name)
		if errs := p.AllErrors(); len(errs) != 0 {
			t.Errorf("%s: errors = %v, want none", name, errs)
		}
	}
	// precise.belay declares a project world (`local`) for its own interface.
	p := interfacesProjectInWorld(t, "local", "precise.belay")
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Errorf("precise.belay (world local): errors = %v, want none", errs)
	}
}

// TestPreciseTypingResolvesDeclaredReturns pins the Unknown-retirement with a
// fixture: `src.row(1)` is a `Row`, so returning it as `Row` is clean and
// returning it as `String` is E_TYPE.
func TestPreciseTypingResolvesDeclaredReturns(t *testing.T) {
	p := interfacesProjectInWorld(t, "local", "precise.belay")
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("precise.belay errors = %v, want none", errs)
	}

	res := checkSource(t, `interface RowSource read {
  fn row(id: Int) -> Row
}

fn wrong(src: RowSource) -> String
{
  src.row(1)
}
`)
	errs := requireCode(t, res.Errors, belayerr.EType, 1)
	if !strings.Contains(errs[0].Msg, "Int") && !strings.Contains(errs[0].Msg, "Row") {
		t.Errorf("message = %q, want the declared return type named", errs[0].Msg)
	}
}

// TestNoCapPreciseMissingInterface pins the E_NO_CAP precision: the callee
// needs the DbWrite interface and the caller holds only DbRead, so the
// diagnostic names the missing interface rather than an opaque capability head.
func TestNoCapPreciseMissingInterface(t *testing.T) {
	p := interfacesProject(t, "no_cap.belay")
	errs := requireCode(t, p.AllErrors(), belayerr.ENoCap, 1)
	e := errs[0]
	if e.Line != 14 || e.Col != 3 {
		t.Errorf("call position = %d:%d, want 14:3", e.Line, e.Col)
	}
	if !strings.Contains(e.Msg, "DbWrite") || !strings.Contains(e.Msg, "DbRead") {
		t.Errorf("message = %q, want both interfaces named", e.Msg)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "missing interface: DbWrite") {
		t.Errorf("hints should name the missing interface:\n%s", joined)
	}
	if strings.Contains(joined, "match on the capability head") {
		t.Errorf("hints still describe the retired head rule:\n%s", joined)
	}
}

// TestStructuralGetSafety pins both sides of the retirement headline:
//
//   - a GET route on `DbRead` (a declared read interface) is clean;
//   - a capability whose NAME contains `Read` but whose declared set includes
//     `DbWrite` is E_GET_SAFETY. The name heuristic is dead.
func TestStructuralGetSafety(t *testing.T) {
	safe := interfacesProject(t, "get_safe.belay")
	if errs := safe.AllErrors(); len(errs) != 0 {
		t.Fatalf("read-authority GET route errors = %v, want none", errs)
	}

	unsafeProject := interfacesProject(t, "get_unsafe_readname.belay")
	errs := requireCode(t, unsafeProject.AllErrors(), belayerr.EGetSafety, 1)
	e := errs[0]
	if e.Line != 8 || e.Col != 1 {
		t.Errorf("position = %d:%d, want 8:1", e.Line, e.Col)
	}
	joined := e.Msg + "\n" + strings.Join(e.Hints, "\n")
	for _, want := range []string{"FalseReadCapability", "DbWrite", "read-authority", "declared"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "heuristic") {
		t.Errorf("the retired heuristic must not be described:\n%s", joined)
	}

	// A name-only read marker with no declaration at all is refused too:
	// undeclared authority is deny-by-default. GET-safety is a project check.
	nameOnly := check.LoadProject([]check.Source{{
		Name: "name_only.belay",
		Src: []byte(`role Student

route GET /x (p: Principal<Student>, db: DbCapability<Read>) -> Int
{
  0
}
`),
	}})
	if errs := errorsWithCode(nameOnly.AllErrors(), belayerr.EGetSafety); len(errs) == 0 {
		t.Fatalf("a write head with a Read name should be E_GET_SAFETY: %v", nameOnly.AllErrors())
	}

	undeclared := check.LoadProject([]check.Source{{
		Name: "undeclared.belay",
		Src: []byte(`role Student

route GET /x (p: Principal<Student>, db: MysteryCapability) -> Int
{
  0
}
`),
	}})
	errs = requireCode(t, undeclared.AllErrors(), belayerr.EGetSafety, 1)
	if !strings.Contains(strings.Join(errs[0].Hints, "\n"), "MysteryCapability") {
		t.Errorf("hints should name the undeclared head: %v", errs[0].Hints)
	}
}

// TestImplContractObligations pins the headline proof result: the interface's
// contract is the impl's obligation. `Counter.count` promises a non-negative
// result; the honest impls prove it, and the broken impl is refuted.
func TestImplContractObligations(t *testing.T) {
	requireZ3(t)

	proven := interfacesProject(t, "store.belay").Prove(z3Solver(), check.ProofOptions{})
	if proven.Violated != 0 || proven.Unknown != 0 {
		t.Fatalf("store.belay proof = %d proven, %d unknown, %d violated; want all proven: %v",
			proven.Proven, proven.Unknown, proven.Violated, proven.Claims)
	}
	if proven.Proven != 3 {
		t.Errorf("store.belay proven = %d, want 3 impl obligations", proven.Proven)
	}
	for _, c := range proven.Claims {
		if !strings.Contains(c.Function, "impl Counter") {
			t.Errorf("claim function = %q, want an impl obligation", c.Function)
		}
	}

	violated := interfacesProject(t, "contract_violated.belay").Prove(z3Solver(), check.ProofOptions{})
	if violated.Violated != 1 || violated.Proven != 0 {
		t.Fatalf("contract_violated proof = %d proven, %d violated; want one violation",
			violated.Proven, violated.Violated)
	}
	c := violated.Claims[0]
	if !strings.Contains(c.Function, "BrokenCounter") {
		t.Errorf("violation function = %q, want the broken impl", c.Function)
	}
	if c.Line != 16 || c.Col != 3 {
		t.Errorf("violation position = %d:%d, want the impl method 16:3", c.Line, c.Col)
	}
}

// TestInterfaceTypeInParameterPosition pins interface-as-authority typing: a
// parameter declared with an interface name is a capability (effect recorded,
// method surface declared), not an unknown nominal type.
func TestInterfaceTypeInParameterPosition(t *testing.T) {
	res := checkSource(t, `role Student

fn count(p: Principal<Student>, db: DbRead) -> Int
{
  db.count_for(p)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("interface-typed parameter errors = %v, want none", res.Errors)
	}
	fn, ok := res.Summary.Function("count")
	if !ok {
		t.Fatal("summary missing `count`")
	}
	if len(fn.Capabilities) != 1 || fn.Capabilities[0] != "db" {
		t.Errorf("capabilities = %v, want [db]", fn.Capabilities)
	}
	if len(fn.Effects) != 1 || fn.Effects[0].Method != "count_for" {
		t.Errorf("effects = %v, want one count_for effect", fn.Effects)
	}
}

// TestUndeclaredCapabilityRejected pins M26: the legacy undeclared-head
// boundary is closed. `LedgerCapability` names nothing, so it is
// E_UNKNOWN_TYPE at declaration (Kimi #3, Grok t10/t11).
func TestUndeclaredCapabilityRejected(t *testing.T) {
	res := checkSource(t, `fn f(store: LedgerCapability) -> String
{
  store.reconcile()
}
`)
	if errs := resultErrorsWithCode(res, belayerr.EUnknownType); len(errs) == 0 {
		t.Fatalf("undeclared capability head: want E_UNKNOWN_TYPE, got %v", res.Errors)
	}
}

// TestComposedImplObligationsAreUnion pins S1 (M26): an implementation of an
// interface in a composed set must discharge the union of every contract
// declared by any interface in the closure, and the verdict must not depend on
// the interface names' alphabetical order.
func TestComposedImplObligationsAreUnion(t *testing.T) {
	requireZ3(t)
	for _, name := range []string{
		"redteam/w2_s1_contract_order.belay",
		"redteam/w2_s1_contract_order_zeta.belay",
	} {
		t.Run(name, func(t *testing.T) {
			res := checkProjectFixture(t, name).Prove(z3Solver(), check.ProofOptions{})
			if res.Violated != 1 {
				t.Fatalf("%s proof = %d proven, %d unknown, %d violated; want the child's >=10 obligation violated: %v",
					name, res.Proven, res.Unknown, res.Violated, res.Claims)
			}
			found := false
			for _, c := range res.Claims {
				if strings.Contains(c.Claim, "is_at_least(result, 10)") {
					found = true
				}
			}
			if !found {
				t.Errorf("%s: claims missing the child's >=10 obligation: %v", name, res.Claims)
			}
		})
	}
}

// TestUserInterfaceLawDischarged pins S2 (M26): a compound interface law on a
// project-declared interface is discharged exactly once (counterexampled here),
// never silently dropped by a Base-only authority table.
func TestUserInterfaceLawDischarged(t *testing.T) {
	requireZ3(t)
	res := checkProjectFixture(t, "redteam/w2_s2_user_iface_law.belay").Prove(z3Solver(), check.ProofOptions{})
	if len(res.Claims) == 0 {
		t.Fatal("user interface law produced no claim; the law was silently dropped")
	}
	if res.Violated != 1 || res.Unknown != 0 {
		t.Fatalf("S2 proof = %d proven, %d unknown, %d violated; want the law counterexampled once: %v",
			res.Proven, res.Unknown, res.Violated, res.Claims)
	}
	if len(res.Claims) != 1 {
		t.Errorf("S2 claims = %d, want one (no duplicate ordinary-path UNKNOWN): %v", len(res.Claims), res.Claims)
	}
}

// TestComposedMethodConflictIsInterfaceError pins S3 (M26): a child interface
// may not redeclare an inherited method with a different signature.
func TestComposedMethodConflictIsInterfaceError(t *testing.T) {
	res := checkFixture(t, "redteam/w2_s3_composed_conflict.belay")
	errs := requireCode(t, res.Errors, belayerr.EInterface, 1)
	if !strings.Contains(errs[0].Msg, "count") || !strings.Contains(errs[0].Msg, "different signatures") {
		t.Errorf("diagnostic = %q, want the conflicting `count`", errs[0].Msg)
	}
}

// TestAuthorityImplRejectsBasePrimitive pins Haiku #1 (M26): a base primitive
// may not implement a non-Value authority interface. The control (no impl)
// still fails the call site with E_NO_CAP.
func TestAuthorityImplRejectsBasePrimitive(t *testing.T) {
	res := checkProjectFixture(t, "redteam/w2_h01_impl_int_authority.belay")
	errs := requireCode(t, res.AllErrors(), belayerr.EInterface, 1)
	if !strings.Contains(errs[0].Msg, "language primitive") || !strings.Contains(errs[0].Msg, "DbRead") {
		t.Errorf("diagnostic = %q, want the primitive/authority rejection", errs[0].Msg)
	}

	// The call-site requirement (E_NO_CAP) is a project-level check, so the
	// no-impl control is loaded as a project.
	control := checkProjectFixture(t, "redteam/w2_h01_control_no_impl.belay")
	if cerrs := errorsWithCode(control.AllErrors(), belayerr.ENoCap); len(cerrs) == 0 {
		t.Fatalf("control without impl: want E_NO_CAP, got none (all: %v)", control.AllErrors())
	}
}

// TestSyntaxParseOfFixtures ensures every M18a fixture parses.
func TestSyntaxParseOfFixtures(t *testing.T) {
	dir := filepath.Join("..", "testdata", "interfaces")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".belay") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := syntax.Parse(e.Name(), src); err != nil {
			t.Errorf("%s: parse: %v", e.Name(), err)
		}
	}
}
