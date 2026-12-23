package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// The Secret<String> rows-field layer (storage-generalization §9.2.3, I7):
// a `Secret<String>` field is admitted at the rows schema, its record
// constructor is the db seam (a clean String flows in; the child envelopes it
// at rest), any other Secret head is refused at the declaration, and the
// advisory did-you-mean lint teaches `Secret<String>` for sensitive-looking
// plain-String names — advisory only, never a refusal.

// secretSchema is the minimal secret-bearing schema the flow tests use.
const secretSchema = `rows Credentials {
  label: String
  password: Secret<String>
}
`

// TestRowsSecretFieldRecordChecksClean pins the seam admission: a clean
// String flows into a `Secret<String>` field at the record constructor —
// the app's own plaintext value is what the child envelopes, so the write
// path stays green exactly like a plain String field's.
func TestRowsSecretFieldRecordChecksClean(t *testing.T) {
	src := secretSchema + `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  db.insert_for(p, Credentials(label: "work", password: "hunter2"))
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("secret-field record errors = %v, want none", res.Errors)
	}
}

// TestRowsSecretFieldTaintedRefused pins the taint face at the seam: a
// Tainted<String> value flowing into a `Secret<String>` field is E_TAINT —
// the flow rules keep working unchanged against the String position the seam
// checks the field value as.
func TestRowsSecretFieldTaintedRefused(t *testing.T) {
	src := secretSchema + `role Student
scope Student(id: Int) for Student

fn edit(user_input: Tainted<String>, p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  db.insert_for(p, Credentials(label: "work", password: user_input))
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.ETaint)
	if len(errs) != 1 {
		t.Fatalf("E_TAINT count = %d, want 1; errors: %v", len(errs), res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "`String`") {
		t.Errorf("E_TAINT message = %q, want the seam's String position named", errs[0].Msg)
	}
}

// TestRowsSecretFieldSecretValueRefused pins the anti-oracle at the seam: a
// Secret<String> VALUE (a `secrets.NAME` citation) flowing into a
// `Secret<String>` FIELD is E_SECRET_LEAK — the seam accepts the app's own
// plaintext, never an already-restricted value; a restricted value crossing
// the db seam would ride the wire into the child process.
func TestRowsSecretFieldSecretValueRefused(t *testing.T) {
	res := checkSecrets(t, secretSchema+`role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  db.insert_for(p, Credentials(label: "work", password: secrets.stripe_api_key))
}
`, map[string]bool{"stripe_api_key": true})
	leaks := errorsWithCode(res.Errors, belayerr.ESecretLeak)
	if len(leaks) != 1 {
		t.Fatalf("E_SECRET_LEAK count = %d, want 1; errors: %v", len(leaks), res.Errors)
	}
	if !strings.Contains(leaks[0].Msg, "Secret<String>") {
		t.Errorf("E_SECRET_LEAK message = %q, want it to mention Secret<String>", leaks[0].Msg)
	}
}

// TestRowsSecretHeadOnlyString pins the declaration-side validation: the only
// Secret field the layer defines is exactly `Secret<String>` (the envelope
// seals the `s` tag's string payload). `Secret<Int>`, a container inner, and a
// union carrying a Secret alternative are each E_TYPE at the `rows` schema —
// never a silently plain-sealed field.
func TestRowsSecretHeadOnlyString(t *testing.T) {
	cases := []struct {
		name   string
		typ    string
		insert string
	}{
		{"int_inner", "Secret<Int>", "0"},
		{"list_inner", "Secret<List<String>>", `["a"]`},
		{"union_secret", "Secret<String> | Int", `"a"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := `rows Credentials {
  label: String
  password: ` + tc.typ + `
}

role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  db.insert_for(p, Credentials(label: "work", password: ` + tc.insert + `))
}
`
			res := checkSource(t, src)
			errs := errorsWithCode(res.Errors, belayerr.EType)
			if len(errs) == 0 {
				t.Fatalf("E_TYPE missing for field type %q; errors: %v", tc.typ, res.Errors)
			}
			joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
			if !strings.Contains(joined, "Secret<String>") {
				t.Errorf("E_TYPE diagnostic = %s, want it to name the exact admitted shape", joined)
			}
		})
	}
}

// TestRowsSecretHeadStringClean is the positive control for the declaration
// validation: exactly `Secret<String>` is admitted with no error.
func TestRowsSecretHeadStringClean(t *testing.T) {
	src := secretSchema + `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  db.insert_for(p, Credentials(label: "work", password: "hunter2"))
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("Secret<String> field errors = %v, want none", res.Errors)
	}
}

// TestRowsSensitiveNameAdvisoryClaim pins the §9.2.3 advisory lint: a plain
// `String` field whose name normalizes (lowercased, non-alphanumerics
// stripped) to a closed-list trigger emits a ClaimAdvisory contract claim
// suggesting `Secret<String>`. The claim is green: it changes no exit code,
// adds no error, and rides the check summary's claims array.
func TestRowsSensitiveNameAdvisoryClaim(t *testing.T) {
	cases := []struct {
		field string
		want  bool
	}{
		{"password", true},
		{"user_password", true},
		{"UserPassword", true},
		{"passwd", true},
		{"userpassword", true},
		{"username", true},
		{"email", true},
		{"token", true},
		{"accesstoken", true},
		{"access_token", true},
		{"secret", true},
		{"apikey", true},
		{"api_key", true},
		{"privatekey", true},
		{"private_key", true},
		{"title", false},
		{"passwordHint", false},
		{"password123", false},
		{"emailbody", false},
		{"tokens", false},
	}
	for _, tc := range cases {
		t.Run(tc.field, func(t *testing.T) {
			src := `rows Users {
  ` + tc.field + `: String
}

role Student
scope Student(id: Int) for Student

fn work(p: Principal<Student>) -> Int
{
  0
}
`
			res := checkSource(t, src)
			if len(res.Errors) != 0 {
				t.Fatalf("errors = %v, want none (the advisory is never a refusal)", res.Errors)
			}
			found := false
			for _, cl := range res.Claims {
				if cl.Status == check.ClaimAdvisory && cl.Function == "Users" &&
					strings.Contains(cl.Claim, "`"+tc.field+"`") && strings.Contains(cl.Claim, "Secret<String>") {
					found = true
					if cl.Line == 0 || cl.Col == 0 {
						t.Errorf("advisory claim missing position: %+v", cl)
					}
					if cl.Reason == "" {
						t.Errorf("advisory claim missing reason: %+v", cl)
					}
				}
			}
			if found != tc.want {
				var got []string
				for _, cl := range res.Claims {
					got = append(got, cl.Function+": "+cl.Claim)
				}
				t.Errorf("field %q advisory claim = %v, want %v (claims: %v)", tc.field, found, tc.want, got)
			}
		})
	}
}

// TestRowsSecretFieldNameNoAdvisory pins the other side of the lint: a
// Secret-declared field never triggers the advisory (the type already said
// it), and the advisory is the ONLY behavioral difference a trigger name
// makes — no name-based refusal ever fires.
func TestRowsSecretFieldNameNoAdvisory(t *testing.T) {
	src := `rows Credentials {
  password: Secret<String>
}

role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  db.insert_for(p, Credentials(password: "hunter2"))
}
`
	res := checkSource(t, src)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
	for _, cl := range res.Claims {
		if cl.Status == check.ClaimAdvisory && cl.Function == "Credentials" {
			t.Errorf("unexpected advisory claim on a Secret-declared field: %+v", cl)
		}
	}
}
