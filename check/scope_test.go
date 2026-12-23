package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// TestR5UnscopedQueryIsRejected pins the IDOR closure at the type level: a
// declaration with a Principal may not call the raw row verbs. The repair is
// the scoped surface, and the diagnostic carries both shapes.
func TestR5UnscopedQueryIsRejected(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn peek(p: Principal<Student>, db: DbRead) -> Int
{
  db.count()
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EScope)
	if len(errs) != 1 {
		t.Fatalf("E_SCOPE = %d, want 1: %v", len(errs), res.Errors)
	}
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{"scoped(p)", "count_for", "scope: Student", "R5"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}
}

// TestScopedSurfaceChecksClean is the positive control: deriving a scope and
// using only its verbs is the legal shape.
func TestScopedSurfaceChecksClean(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn peek(p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}

fn one(p: Principal<Student>, db: DbRead) -> Int
{
  db.count_for(p)
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("scoped surface errors = %v, want none", res.Errors)
	}
}

// TestR6ScopeWideningIsRejected pins rule 2: a DbScope never widens into a raw
// authority through a let annotation, a return, or a call argument.
func TestR6ScopeWideningIsRejected(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn leak(p: Principal<Student>, db: DbRead) -> Int
{
  let s: DbRead = db.scoped(p)
  0
}
`
	res := checkSource(t, src)
	if errs := errorsWithCode(res.Errors, belayerr.EScope); len(errs) != 1 {
		t.Fatalf("widening E_SCOPE = %d, want 1: %v", len(errs), res.Errors)
	}
}

// TestR6ScopeReturnIsRejected pins rule 5: a scope is request-scoped and may
// not outlive the handler as a return value.
func TestR6ScopeReturnIsRejected(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn leak(p: Principal<Student>, db: DbRead) -> DbScope<Student>
{
  db.scoped(p)
}
`
	res := checkSource(t, src)
	if errs := errorsWithCode(res.Errors, belayerr.EScope); len(errs) != 1 {
		t.Fatalf("scope return E_SCOPE = %d, want 1: %v", len(errs), res.Errors)
	}
}

// TestR6ReadScopeRefusesWrite pins the write bit: an update on a read scope is
// E_SCOPE; the repair is a `Principal<R, Write>`.
func TestR6ReadScopeRefusesWrite(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  let _ = s.delete(1)
  0
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EScope)
	if len(errs) != 1 {
		t.Fatalf("read-scope write E_SCOPE = %d, want 1: %v", len(errs), res.Errors)
	}
	if !strings.Contains(strings.Join(errs[0].Hints, "\n"), "Write") {
		t.Errorf("hints should name the write bit: %v", errs[0].Hints)
	}
}

// TestScopeDeclarationsAreValidated pins the M36b declaration checks M36a
// deferred: the `for` role must exist and a role has one scope.
func TestScopeDeclarationsAreValidated(t *testing.T) {
	undeclared := checkSource(t, `scope Student(id: Int) for Ghost
`)
	if errs := errorsWithCode(undeclared.Errors, belayerr.EType); len(errs) != 1 {
		t.Fatalf("undeclared scope role = %v, want one E_TYPE", undeclared.Errors)
	}

	duplicate := checkSource(t, `role Student
scope One(id: Int) for Student
scope Two(id: Int) for Student
`)
	if errs := errorsWithCode(duplicate.Errors, belayerr.EType); len(errs) != 1 {
		t.Fatalf("duplicate role scope = %v, want one E_TYPE", duplicate.Errors)
	}

	unknown := checkSource(t, `role Student
fn f(s: DbScope<Ghost>) -> Int
{
  0
}
`)
	if errs := errorsWithCode(unknown.Errors, belayerr.EType); len(errs) != 1 {
		t.Fatalf("undeclared scope argument = %v, want one E_TYPE", unknown.Errors)
	}
}

// TestSealedArgumentsAreValidated pins the M36b sealed heads: bare DbScope, a
// bad Session state, a bad Principal marker, and bare Read/Write are E_TYPE.
func TestSealedArgumentsAreValidated(t *testing.T) {
	cases := []string{
		`fn f(s: DbScope) -> Int
{
  0
}
`,
		`role Student
fn f(s: Session<Ghost>) -> Int
{
  0
}
`,
		`role Student
fn f(p: Principal<Student, Bogus>) -> Int
{
  0
}
`,
		`role Student
fn f(p: Read) -> Int
{
  0
}
`,
	}
	for _, src := range cases {
		res := checkSource(t, src)
		if errs := errorsWithCode(res.Errors, belayerr.EType); len(errs) != 1 {
			t.Fatalf("sealed arg case %q = %v, want one E_TYPE", src, res.Errors)
		}
	}
}

// TestWritePrincipalAndScopeCheckClean is the positive control for the write
// half: `Principal<R, Write>` derives a write scope.
func TestWritePrincipalAndScopeCheckClean(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  let _ = s.delete(1)
  0
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("write scope errors = %v, want none", res.Errors)
	}
}

// TestCheckScopeWidenDirect pins the exported check helper's rule numbers for
// a call-argument flow that the annotation path does not exercise.
func TestCheckScopeWidenDirect(t *testing.T) {
	// A scope passed where a raw capability is required: the project pass
	// reports E_SCOPE (R6 rule 2). This is the cross-declaration shape.
	sources := []check.Source{
		{Name: "a.belay", Src: []byte(`role Student
scope Student(id: Int) for Student

fn needs(db: DbRead) -> Int
{
  db.count()
}
`)},
		{Name: "b.belay", Src: []byte(`role Student
scope Student(id: Int) for Student

fn leak(p: Principal<Student>, db: DbRead) -> Int
{
  let s: DbScope<Student> = db.scoped(p)
  needs(s)
}
`)},
	}
	p := loadProject(sources)
	if errs := errorsWithCode(p.AllErrors(), belayerr.EScope); len(errs) == 0 {
		t.Fatalf("scope-to-authority call = %v, want E_SCOPE", p.AllErrors())
	}
}

// --- M36b batch 2: the blanket, CSRF-by-type, live obligations --------------

func TestRouteBlanketRequiresPublicOrPrincipal(t *testing.T) {
	res := checkSource(t, `route GET /health () -> String
{
  "ok"
}
`)
	errs := errorsWithCode(res.Errors, belayerr.ENoIdentity)
	if len(errs) != 1 {
		t.Fatalf("blanket E_NO_IDENTITY = %d, want 1: %v", len(errs), res.Errors)
	}
	if !strings.Contains(strings.Join(errs[0].Hints, "\n"), "public") {
		t.Errorf("hints should name the public escape: %v", errs[0].Hints)
	}
}

func TestPublicRouteCannotRequireIdentity(t *testing.T) {
	res := checkSource(t, `role Student
route GET /x public (p: Principal<Student>) -> Int
{
  0
}
`)
	if errs := errorsWithCode(res.Errors, belayerr.EType); len(errs) != 1 {
		t.Fatalf("public+Principal = %v, want one E_TYPE", res.Errors)
	}
}

func TestStateChangingRouteNeedsWritePrincipal(t *testing.T) {
	res := checkSource(t, `role Student
route POST /note (p: Principal<Student>) -> Int
{
  0
}
`)
	if errs := errorsWithCode(res.Errors, belayerr.ESession); len(errs) != 1 {
		t.Fatalf("POST read principal = %v, want one E_SESSION", res.Errors)
	}
}

func TestGetRouteCannotUseWritePrincipal(t *testing.T) {
	res := checkSource(t, `role Student
route GET /note (p: Principal<Student, Write>) -> Int
{
  0
}
`)
	if errs := errorsWithCode(res.Errors, belayerr.ESession); len(errs) != 1 {
		t.Fatalf("GET write principal = %v, want one E_SESSION", res.Errors)
	}
}

func TestAnonymousRouteCannotTakeSession(t *testing.T) {
	res := checkSource(t, `role Student
route GET /me public (session: Session<Student>) -> Int
{
  0
}
`)
	if errs := errorsWithCode(res.Errors, belayerr.ESession); len(errs) == 0 {
		t.Fatalf("public Session = %v, want E_SESSION", res.Errors)
	}
}

func TestPublicWriteNeedsAtMost(t *testing.T) {
	missing := checkSource(t, `route POST /signup public_write
  (email: Tainted<String>, identity: IdentityCapability, id: Int) -> Int
{
  0
}
`)
	if errs := errorsWithCode(missing.Errors, belayerr.ESession); len(errs) != 1 {
		t.Fatalf("public_write without at_most = %v, want one E_SESSION", missing.Errors)
	}

	clean := checkSource(t, `route POST /signup public_write
  (email: Tainted<String>, identity: IdentityCapability, id: Int) -> Int
  requires at_most(10, id)
{
  0
}
`)
	if len(clean.Errors) != 0 {
		t.Fatalf("public_write with at_most = %v, want none", clean.Errors)
	}
}

func TestLoginTemplateStaysPublic(t *testing.T) {
	res := checkFixture(t, "identity/login_gym.belay")
	if len(res.Errors) != 0 {
		t.Fatalf("login template errors = %v, want none", res.Errors)
	}
}

func TestRouteLawIsDerived(t *testing.T) {
	p := loadProject([]check.Source{{Name: "r.belay", Src: []byte(`role Student
route GET /health public () -> Int
{
  0
}

route POST /signup public_write
  (email: Tainted<String>, identity: IdentityCapability, id: Int) -> Int
  requires at_most(10, id)
{
  0
}

route GET /me (p: Principal<Student>) -> Int
{
  0
}
`)}})
	want := "no_route_without_identity: 3 routes, 1 public, 1 public_write, all accounted"
	if p.RouteLaw != want {
		t.Fatalf("route law = %q, want %q", p.RouteLaw, want)
	}
}

func TestLiveObligationIsRecorded(t *testing.T) {
	res := checkSource(t, `role Student
scope Student(id: Int) for Student

fn peek(p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
	var live int
	for _, fn := range res.Summary.Functions {
		live += len(fn.LiveObligations)
	}
	if live != 1 {
		t.Fatalf("live obligations = %d, want 1", live)
	}
	obs := check.ObligationsForFile("x.belay", res)
	found := false
	for _, o := range obs {
		if o.Kind == check.ObligationRuntime && strings.Contains(o.Claim, "live(") {
			found = true
			if !strings.Contains(o.Reason, "time-dependent") {
				t.Errorf("runtime obligation reason = %q", o.Reason)
			}
		}
	}
	if !found {
		t.Fatalf("obligations = %v, want a runtime live entry", obs)
	}
}

func TestScopedToIsDischargedByScope(t *testing.T) {
	res := checkSource(t, `role Student
scope Student(id: Int) for Student

fn peek(p: Principal<Student>, db: DbRead, id: Int) -> Int
  requires scoped_to(p, id)
{
  let s = db.scoped(p)
  s.count()
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
	var proven int
	for _, fn := range res.Summary.Functions {
		proven += len(fn.ScopeProven)
	}
	if proven != 1 {
		t.Fatalf("scoped_to discharges = %d, want 1", proven)
	}
	for _, o := range check.ObligationsForFile("x.belay", res) {
		if strings.Contains(o.Claim, "scoped_to") {
			t.Fatalf("scoped_to leaked as an obligation: %+v", o)
		}
	}
}

// TestScopeKindClauseIsValidated pins the I2 kind clause (tenancy RFC ruling
// Q1): a declared token from the closed set is accepted, an unknown token is
// refused naming the set, a kind on a legacy no-`for` scope is refused, the
// duplicate-scope rule is unchanged by the clause, and an absent clause stays
// diagnostic-free.
func TestScopeKindClauseIsValidated(t *testing.T) {
	accepted := checkSource(t, `role Agent
scope AgentRows(id: Int) for Agent kind owner

fn peek(p: Principal<Agent>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}
`)
	if len(accepted.Errors) != 0 {
		t.Fatalf("declared kind = %v, want none", accepted.Errors)
	}

	unknown := checkSource(t, `role Agent
scope AgentRows(id: Int) for Agent kind Ghost
`)
	errs := errorsWithCode(unknown.Errors, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("unknown kind = %v, want one E_TYPE", unknown.Errors)
	}
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{
		"declares unknown kind \"Ghost\"",
		"known kinds: admin, org, owner",
		"kind owner", "kind org", "kind admin",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("unknown-kind diagnostic missing %q:\n%s", want, joined)
		}
	}

	noFor := checkSource(t, `scope Legacy(id: Int) kind owner
`)
	errs = errorsWithCode(noFor.Errors, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("kind on no-`for` scope = %v, want one E_TYPE", noFor.Errors)
	}
	joined = errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{
		"declares `kind owner` but has no `for` clause",
		"no role edge to bind",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("no-`for` diagnostic missing %q:\n%s", want, joined)
		}
	}

	// One-scope-per-role is unchanged: the kind clause does not create a
	// second role→scope edge.
	duplicate := checkSource(t, `role Agent
scope One(id: Int) for Agent kind owner
scope Two(id: Int) for Agent kind org
`)
	if errs := errorsWithCode(duplicate.Errors, belayerr.EType); len(errs) != 1 {
		t.Fatalf("duplicate scope with kinds = %v, want one E_TYPE", duplicate.Errors)
	}

	// The absent clause is diagnostic-free on a legacy role shape.
	absent := checkSource(t, `role Agent
scope AgentRows(id: Int) for Agent
`)
	if len(absent.Errors) != 0 {
		t.Fatalf("absent clause = %v, want none", absent.Errors)
	}
}

// TestHonestRoleRefusal pins the I3 honest-role refusal (tenancy RFC ruling
// Q3, §8.3): a db-reaching role that maps to a declared data scope but
// resolves to no tenancy kind — no `kind` clause and no legacy name-derived
// mapping — refuses at check time instead of silently zero-rowing at run
// time. The non-firing cases are pinned alongside: the legacy vocabulary, a
// declared kind, a program that never reaches db, and a no-`for` contract
// scope (no role edge to bind).
func TestHonestRoleRefusal(t *testing.T) {
	// The refusal itself, exact message pinned (the design's E_TYPE shape).
	refused := checkSource(t, `role Agent
scope AgentRows(id: Int) for Agent

fn peek(p: Principal<Agent>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}
`)
	errs := errorsWithCode(refused.Errors, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("unbound kind over db = %v, want one E_TYPE", refused.Errors)
	}
	const wantMsg = "scope `AgentRows` is for role `Agent`, which has no kind binding and no legacy mapping; a db scope over this role would answer zero rows"
	if errs[0].Msg != wantMsg {
		t.Errorf("message = %q, want %q", errs[0].Msg, wantMsg)
	}
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{
		"declare the kind: `scope AgentRows(id: Int) for Agent kind owner|org|admin`",
		"legacy roles Student/Teacher/Admin keep their name-derived mapping",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("hint missing %q:\n%s", want, joined)
		}
	}

	// The one-shot verbs are db-reaching too (risk register c: the refusal
	// must not depend on the mint spelling).
	oneshot := checkSource(t, `role Agent
scope AgentRows(id: Int) for Agent

fn peek(p: Principal<Agent>, db: DbRead) -> Int
{
  db.count_for(p)
}
`)
	if errs := errorsWithCode(oneshot.Errors, belayerr.EType); len(errs) != 1 {
		t.Fatalf("one-shot verb = %v, want one E_TYPE", oneshot.Errors)
	}

	// ...and a db reach through a call chain (the mint lives in a helper the
	// entry fn calls) still derives, so it still refuses.
	chain := checkSource(t, `role Agent
scope AgentRows(id: Int) for Agent

fn mint(p: Principal<Agent>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}

fn entry(p: Principal<Agent>, db: DbRead) -> Int
{
  mint(p, db)
}
`)
	if errs := errorsWithCode(chain.Errors, belayerr.EType); len(errs) != 1 {
		t.Fatalf("call-chain reach = %v, want one E_TYPE", chain.Errors)
	}

	// The legacy exemption: Student keeps its name-derived mapping with no
	// clause — zero diagnostics, bit-identical to the pre-I2 program.
	legacy := checkSource(t, `role Student
scope StudentRows(id: Int) for Student

fn peek(p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}
`)
	if len(legacy.Errors) != 0 {
		t.Fatalf("legacy role = %v, want none", legacy.Errors)
	}

	// A declared kind binds the role: zero diagnostics.
	declared := checkSource(t, `role Agent
scope AgentRows(id: Int) for Agent kind org

fn peek(p: Principal<Agent>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}
`)
	if len(declared.Errors) != 0 {
		t.Fatalf("declared kind = %v, want none", declared.Errors)
	}

	// A program that never reaches a db surface is not refused: the refusal
	// is scoped to db-reaching programs only.
	nonDb := checkSource(t, `role Agent
scope AgentRows(id: Int) for Agent

fn hello() -> String
{
  "hi"
}
`)
	if len(nonDb.Errors) != 0 {
		t.Fatalf("non-db program = %v, want none", nonDb.Errors)
	}

	// A contract scope with no `for` has no role edge to bind — it never
	// enters the derivation, so it never fires (I2 already refuses `kind` on
	// it; an unadorned one stays diagnostic-free).
	noFor := checkSource(t, `scope Legacy(id: Int)

role Student
scope StudentRows(id: Int) for Student

fn peek(p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}
`)
	if len(noFor.Errors) != 0 {
		t.Fatalf("no-`for` contract scope = %v, want none", noFor.Errors)
	}
}
