package check_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/pack"
	"github.com/belay-lang/belay/syntax"
)

// These tests pin AUTH-1, the first pack-with-foreign: the auth pack ships
// vocabulary, the flagship law, the OAuth flow as ordinary fns, and a foreign
// declaration. Every case copies the REAL tree from packs/acme/auth/ into a
// temporary store, computes the pin from those exact bytes, and grants the
// foreign declaration by its canonical hash — the same two human lines a
// consumer writes into .belay-audit.
//
// The pack is never trusted by installation: the tests prove the consumer's
// checker re-proves the flagship law (D-P-6) and that a route serving student
// data without an identity binding is refused by the route law.

const authPackDir = "../packs/acme/auth"

// authConsumerSource is the green consumer. `student_report` is a pack FN, so
// it is cited through the alias (`auth.student_report`). `lawful_student_data_access`
// is a VERB, so it is cited BARE: verbs are not alias-citable; they merge into
// the project-wide vocabulary once the pack is admitted.
const authConsumerSource = `module app exposing ()

use pack acme/auth as auth

fn main(p: Principal<Student>, id: Int) -> Int
  requires lawful_student_data_access(p, id)
{
  auth.student_report(p, id)
}
`

// authUnboundRouteSource is the proof case: a route that serves the pack's
// student-data read without declaring a Principal. Two independent mechanisms
// refuse it:
//
//   - E_NO_IDENTITY: the built-in blanket `no_route_without_identity` enumerates
//     every route and refuses one that declares no Principal and is not public.
//     That blanket is the floor; the pack adds the typed Principal seam, the
//     vocabulary, and the re-provable core above it.
//   - E_TYPE: the call `auth.student_report(id, id)` cannot satisfy the pack
//     fn's `Principal<Student> | Principal<Teacher>` parameter.
//
// The explicit `as unbound_report` keeps the route's default name from
// colliding with the pack fn, so the refusal is about identity, not naming.
const authUnboundRouteSource = `module app exposing ()

use pack acme/auth as auth

route GET /student/:id/report as unbound_report
  (id: Int) -> Int
{
  auth.student_report(id, id)
}
`

// copyRealAuthPack copies packs/acme/auth/ into dst, returning the manifest
// bytes and the file set. The pin is computed from the copied real files, not
// from a hard-coded constant: the test is a guard on the checked-in manifest
// as much as on admission.
func copyRealAuthPack(t *testing.T, dst string) (*pack.Manifest, []pack.File) {
	t.Helper()
	m, files, err := pack.LoadDir(authPackDir)
	if err != nil {
		t.Fatalf("load real auth pack: %v", err)
	}
	for _, f := range files {
		writeFile(t, filepath.Join(dst, f.Name), string(f.Bytes))
	}
	raw, err := os.ReadFile(filepath.Join(authPackDir, pack.ManifestFile))
	if err != nil {
		t.Fatalf("read real auth manifest: %v", err)
	}
	writeFile(t, filepath.Join(dst, pack.ManifestFile), string(raw))
	return m, files
}

// authPackFixture copies the real pack into a fresh repo-like root and writes
// the consumer's two trust lines: the content pin and the foreign declaration
// grant. It returns the root and the pin hash.
func authPackFixture(t *testing.T) (root, hash string) {
	t.Helper()
	root = t.TempDir()
	writeRepo(t, root)

	m, files := copyRealAuthPack(t, filepath.Join(root, "packs", "acme", "auth"))
	hash = pack.ContentHash(files, m.World)
	if hash != m.ContentHash {
		t.Fatalf("checked-in manifest hash %s does not match the real bytes %s; regenerate packs/acme/auth/pack.manifest",
			m.ContentHash, hash)
	}

	fd := readAuthForeignDecl(t)
	writeFile(t, filepath.Join(root, ".belay-audit"),
		"pack acme/auth "+hash+"\n"+
			"trusted go.google_oauth hash "+check.ForeignHash(fd)+"\n")
	return root, hash
}

// readAuthForeignDecl parses the real foreign declaration so the grant is
// computed from the declaration the pack actually ships.
func readAuthForeignDecl(t *testing.T) *syntax.ForeignDecl {
	t.Helper()
	path := filepath.Join(authPackDir, "src", "google_oauth.belay")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read foreign declaration: %v", err)
	}
	f, err := syntax.Parse(path, src)
	if err != nil {
		t.Fatalf("parse foreign declaration: %v", err)
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok && fd.Name == "go.google_oauth" {
			return fd
		}
	}
	t.Fatalf("no `go.google_oauth` foreign declaration in %s", path)
	return nil
}

// TestAuthPackGreenConsumer is AUTH-1's happy path: the real pack admits
// through the pin, the foreign grant satisfies the trusted tier, and a consumer
// citing the exposed fn checks green.
func TestAuthPackGreenConsumer(t *testing.T) {
	root, _ := authPackFixture(t)

	p := loadAdmissionProject(t, root, authConsumerSource)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("the auth pack consumer must check green, got:\n%s", errs)
	}

	pf, ok := p.File("acme/auth/src/student_data.belay")
	if !ok || pf.Result == nil {
		t.Fatalf("pack file missing from the construct")
	}
	if pf.Pack != "acme/auth@v0.1.0" {
		t.Errorf("pack provenance = %q, want acme/auth@v0.1.0", pf.Pack)
	}
}

// TestAuthPackUnboundRouteRefused is the proof: a route that reaches for
// student data without an identity binding is refused. The route law fires
// E_NO_IDENTITY (no Principal), and the pack fn's signature independently fires
// E_TYPE. Installation proves only the hash; the consumer's checker is what
// refuses the unbound route.
func TestAuthPackUnboundRouteRefused(t *testing.T) {
	root, _ := authPackFixture(t)

	p := loadAdmissionProject(t, root, authUnboundRouteSource)
	if e := findCode(p.AllErrors(), belayerr.ENoIdentity); e == nil {
		t.Fatalf("want E_NO_IDENTITY for an unbound student-data route, got:\n%s", p.AllErrors())
	}
	if e := findCode(p.AllErrors(), belayerr.EType); e == nil {
		t.Fatalf("want E_TYPE from the pack fn's Principal parameter, got:\n%s", p.AllErrors())
	}
}

// TestAuthPackFlagshipLawProvenInConsumer pins requirement (c): the pack's
// flagship law is re-proved by the CONSUMER's z3-free claimant. Admission does
// not prove it; `belay check` decides the decidable equality over the bound
// Route<StudentData> here, in the consumer's context.
func TestAuthPackFlagshipLawProvenInConsumer(t *testing.T) {
	root, _ := authPackFixture(t)

	p := loadAdmissionProject(t, root, authConsumerSource)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("the auth pack consumer must check green, got:\n%s", errs)
	}

	pf, ok := p.File("acme/auth/src/laws.belay")
	if !ok || pf.Result == nil {
		t.Fatalf("pack law file missing from the construct")
	}
	var law *check.ContractClaim
	for i := range pf.Result.Claims {
		// L2: the binding advisory shares the law's Function value but is a
		// separate vocabulary row; the pin selects the law's own verdict.
		if pf.Result.Claims[i].Status == check.ClaimAdvisory {
			continue
		}
		if pf.Result.Claims[i].Function == "law no_unauth_student_data" {
			law = &pf.Result.Claims[i]
		}
	}
	if law == nil {
		t.Fatalf("no claim for `law no_unauth_student_data`: %#v", pf.Result.Claims)
	}
	if law.Status != check.ClaimProven {
		t.Fatalf("flagship law status = %s, want proven (reason: %s)", law.Status, law.Reason)
	}
}
