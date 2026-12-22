package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// TestNoAuthFixtureIsENoIdentity pins the milestone's headline negative: a
// route that reads tenant rows through identity-bound `DbRead` without a
// Principal is E_NO_IDENTITY at the declaration.
func TestNoAuthFixtureIsENoIdentity(t *testing.T) {
	res := checkFixture(t, "identity/no_auth.belay")
	errs := errorsWithCode(res.Errors, belayerr.ENoIdentity)
	if len(errs) != 1 {
		t.Fatalf("E_NO_IDENTITY = %d, want 1: %v", len(errs), res.Errors)
	}
	joined := strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{"Principal<Student>", "binds_identity", "DbRead"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
}

// TestLoginGymChecksClean is the positive control: the login route declares a
// public route, a Guest session, tainted credentials, and the Identity
// capability, and checks green. The runtime login flow is batch 3.
func TestLoginGymChecksClean(t *testing.T) {
	res := checkFixture(t, "identity/login_gym.belay")
	if len(res.Errors) != 0 {
		t.Fatalf("login_gym.belay errors = %v, want none", res.Errors)
	}
}

// TestPrincipalConstructionIsAForge pins the unforgeable-token rule on the
// design's exact spelling: `Principal<Student>(id)` is E_IDENTITY_FORGE, not a
// call and not a type error.
func TestPrincipalConstructionIsAForge(t *testing.T) {
	for _, src := range []string{
		`role Student

fn f(id: Int) -> Int
{
  let p = Principal<Student>(id)
  0
}
`,
		`role Student

fn f(id: Int) -> Int
{
  let p = Principal(id)
  0
}
`,
	} {
		res := checkSource(t, src)
		errs := errorsWithCode(res.Errors, belayerr.EIdentityForge)
		if len(errs) != 1 {
			t.Fatalf("E_IDENTITY_FORGE = %d, want 1 for source:\n%s\nall: %v", len(errs), src, res.Errors)
		}
		joined := strings.Join(errs[0].Hints, "\n")
		if !strings.Contains(joined, "identity.login") {
			t.Errorf("hints missing the single legal door:\n%s", joined)
		}
	}
}

// TestSealedPrincipalArguments pins the E_TYPE edge cases: bare Principal,
// an undeclared role, and Guest as a Principal are all compile errors.
func TestSealedPrincipalArguments(t *testing.T) {
	bare := checkSource(t, `fn f(p: Principal) -> Int
{
  0
}
`)
	if errs := errorsWithCode(bare.Errors, belayerr.EType); len(errs) != 1 {
		t.Fatalf("bare Principal = %v, want one E_TYPE", bare.Errors)
	}

	unknown := checkSource(t, `fn f(p: Principal<Ghost>) -> Int
{
  0
}
`)
	errs := errorsWithCode(unknown.Errors, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("unknown role = %v, want one E_TYPE", unknown.Errors)
	}
	if !strings.Contains(strings.Join(errs[0].Hints, "\n"), "role Ghost") {
		t.Errorf("hints missing the declare hint: %v", errs[0].Hints)
	}

	guest := checkSource(t, `fn f(p: Principal<Guest>) -> Int
{
  0
}
`)
	if errs := errorsWithCode(guest.Errors, belayerr.EType); len(errs) != 1 {
		t.Fatalf("Guest principal = %v, want one E_TYPE", guest.Errors)
	}
}

// TestBindsIdentityIsTransitive pins the closure rule: a user interface that
// extends the marked DbRead is bound, so a fn using it without a Principal is
// E_NO_IDENTITY. A capability that opts in is bound even with unmarked
// interfaces.
func TestBindsIdentityIsTransitive(t *testing.T) {
	viaExtends := checkSource(t, `interface Tenant extends DbRead {
  fn tenant() -> Int
}

fn f(db: Tenant) -> Int
{
  db.count()
}
`)
	if errs := errorsWithCode(viaExtends.Errors, belayerr.ENoIdentity); len(errs) != 1 {
		t.Fatalf("extends transitivity = %v, want one E_NO_IDENTITY", viaExtends.Errors)
	}

	viaCapability := checkSource(t, `role Student

interface Plain {
  fn ping() -> Int
}

capability PlainCapability: Plain binds_identity

fn f(p: Principal<Student>, c: PlainCapability) -> Int
{
  c.ping()
}
`)
	if len(viaCapability.Errors) != 0 {
		t.Fatalf("capability opt-in with a Principal = %v, want none", viaCapability.Errors)
	}

	missingPrincipal := checkSource(t, `interface Plain {
  fn ping() -> Int
}

capability PlainCapability: Plain binds_identity

fn f(c: PlainCapability) -> Int
{
  c.ping()
}
`)
	if errs := errorsWithCode(missingPrincipal.Errors, belayerr.ENoIdentity); len(errs) != 1 {
		t.Fatalf("capability opt-in without a Principal = %v, want one E_NO_IDENTITY", missingPrincipal.Errors)
	}
}

// TestForeignCannotReturnPrincipal pins the seam rule: identity does not cross
// a foreign boundary in either direction.
func TestForeignCannotReturnPrincipal(t *testing.T) {
	res := checkSource(t, `role Student

foreign go.mint(payload: Tainted<String>) -> Principal<Student>
`)
	if errs := errorsWithCode(res.Errors, belayerr.EIdentityForge); len(errs) != 1 {
		t.Fatalf("foreign Principal return = %v, want one E_IDENTITY_FORGE", res.Errors)
	}
}

// TestForeignCannotReturnSealedIdentity pins the M36c extension: Session and
// DbScope are sealed exactly like Principal, in any position including a
// Result payload. A foreign returns evidence, never identity.
func TestForeignCannotReturnSealedIdentity(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"session", `role Student

foreign go.mint(payload: Tainted<String>) -> Session<Guest>
`},
		{"dbscope", `role Student
scope Student(id: Int) for Student

foreign go.mint(payload: Tainted<String>) -> DbScope<Student>
`},
		{"result-session", `role Student

foreign go.mint(payload: Tainted<String>) -> Result<Session<Student>, AuthError>
`},
		{"result-dbscope", `role Student
scope Student(id: Int) for Student

foreign go.mint(payload: Tainted<String>) -> Result<DbScope<Student>, AuthError>
`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := checkSource(t, tc.src)
			if errs := errorsWithCode(res.Errors, belayerr.EIdentityForge); len(errs) != 1 {
				t.Fatalf("foreign %s return = %v, want one E_IDENTITY_FORGE", tc.name, res.Errors)
			}
		})
	}
}

// TestRoleAndScopeShareAName pins the namespace rule: a role and a scope may
// share a name, but two roles may not.
func TestRoleAndScopeShareAName(t *testing.T) {
	shared := checkSource(t, `role Student
scope Student(id: Int) for Student

fn f(p: Principal<Student>) -> Int
{
  0
}
`)
	if len(shared.Errors) != 0 {
		t.Fatalf("role+scope sharing a name = %v, want none", shared.Errors)
	}

	dup := loadProject([]check.Source{{Name: "dup.belay", Src: []byte(`role Student
role Student
`)}})
	if errs := errorsWithCode(dup.AllErrors(), belayerr.ECollision); len(errs) != 1 {
		t.Fatalf("duplicate role = %v, want one E_COLLISION", dup.AllErrors())
	}
}

// TestVerifyCsrfAcceptsAnySessionState pins the identity-session state
// variance (the storage-arc amendment): `verify_csrf`'s entire purpose is
// running BEFORE the session state upgrades — it takes the fresh login's
// `Session<Guest>` and mints the write bit. The runtime dispatch already
// accepts any SessionValue (`argSession`); only the checker demanded the exact
// `Session<R>`, which made the elevation route the route law itself names
// ("the login template calls `identity.verify_csrf(session, token)` for
// unsafe methods") inexpressible. A `Session<Guest>` passed to
// `verify_csrf` inside a login-shaped route checks green, and the other
// session-consuming verbs take any state the same way.
func TestVerifyCsrfAcceptsAnySessionState(t *testing.T) {
	elevation := `role Student

route POST /csrf public
  (session: Session<Guest>, token: Tainted<String>,
   identity: IdentityCapability) -> Result<Session<R, Write>, AuthError>
{
  identity.verify_csrf(session, token)
}
`
	if res := checkSource(t, elevation); len(res.Errors) != 0 {
		t.Fatalf("elevation route = %v, want none", res.Errors)
	}
}

// TestIdentitySessionArgumentStillRefusesNonSession pins the narrowness: the
// variance admits any `Session<State>`, never a non-Session value in the
// session slot, and never a general session covariance elsewhere (a route
// parameter boundary is unchanged).
func TestIdentitySessionArgumentStillRefusesNonSession(t *testing.T) {
	wrong := `role Student

route POST /csrf public
  (n: Int, session: Session<Guest>, token: Tainted<String>,
   identity: IdentityCapability) -> Result<Session<R, Write>, AuthError>
{
  identity.verify_csrf(n, token)
}
`
	res := checkSource(t, wrong)
	errs := errorsWithCode(res.Errors, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("non-Session session argument = %v, want one E_TYPE", res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "got Int, want Session<R>") {
		t.Errorf("refusal does not name the mismatch: %q", errs[0].Msg)
	}
}
