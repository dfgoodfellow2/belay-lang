package interp

import "testing"

// AP-2b: the auth-core production tier splits the credential check (`verify`)
// from the mint (`mint`). The route body verifies first, then mints for the
// verified principal; the kernel/foreign never receives a password at mint time.
// This drives both foreign ops through the harness: verify -> ok evidence ->
// subject/role -> mint -> a live token, and a wrong secret never reaches mint.
func TestAuthCoreMintFromPrincipal(t *testing.T) {
	decl := authCoreFixtureDecl(t)
	h, _ := authHarness(t, decl)

	call := func(op, a, b string) *RowValue {
		t.Helper()
		v, err := h.Call(decl, []Value{AtomValue(op), StringValue(a), StringValue(b)}, 1, 1)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		row, ok := v.(*RowValue)
		if !ok {
			t.Fatalf("%s result = %T, want AuthEvidence object", op, v)
		}
		return row
	}

	// 1. The credential check: correct secret verifies.
	ev := call(".verify", "student@prod.belay", "prod-secret")
	if got := coreRowString(ev, "status"); got != "ok" {
		t.Fatalf("verify status = %q, want ok", got)
	}
	subject := coreRowString(ev, "subject")
	role := coreRowString(ev, "role")
	if subject != "s1" || role != "Student" {
		t.Fatalf("verify subject/role = %q/%q, want s1/Student", subject, role)
	}

	// 2. The mint: the verified subject/role produce a live token (no password).
	ev = call(".mint", subject, role)
	if got := coreRowString(ev, "status"); got != "ok" {
		t.Fatalf("mint status = %q, want ok", got)
	}
	token := coreRowString(ev, "token")
	if token == "" {
		t.Fatal("mint evidence has no session token")
	}
	if got := coreRowString(ev, "scope"); got != "Student(s1)" {
		t.Fatalf("mint scope = %q, want Student(s1) (looked up by subject)", got)
	}

	// 3. The minted token validates and then destroys — the mint is real.
	if got := coreRowString(call(".validate", token, ""), "status"); got != "ok" {
		t.Fatalf("validate(minted) = %q, want ok", got)
	}
	if got := coreRowString(call(".destroy", token, ""), "status"); got != "ok" {
		t.Fatalf("destroy(minted) = %q, want ok", got)
	}
	if got := coreRowString(call(".validate", token, ""), "status"); got != "denied" {
		t.Fatalf("validate-after-destroy = %q, want denied", got)
	}

	// 4. The negative control: a wrong secret denies at verify and never mints.
	bad := call(".verify", "student@prod.belay", "wrong")
	if got := coreRowString(bad, "status"); got != "denied" {
		t.Fatalf("verify(wrong) = %q, want denied", got)
	}
	if tok := coreRowString(bad, "token"); tok != "" {
		t.Fatalf("verify(wrong) carried a token %q, want none", tok)
	}
}
