package authcore

import "testing"

// AP-2a: the auth-core backend's `verify` op — the credential check WITHOUT
// minting a session. Correct credentials yield principal evidence; a wrong
// secret or unknown email is `denied`.
func TestVerifyPrincipal(t *testing.T) {
	hash, err := Hash("demo-secret")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	users := []User{{ID: "s1", Email: "student@x", Role: "Student", Scope: "Student(s1)", Hash: hash}}

	ok := VerifyPrincipal(users, "student@x", "demo-secret")
	if ok.Status != StatusOK || ok.Subject != "s1" || ok.Role != "Student" {
		t.Fatalf("verify(good) = %+v, want ok/s1/Student", ok)
	}
	if got := VerifyPrincipal(users, "student@x", "wrong"); got.Status != StatusDenied {
		t.Fatalf("wrong secret = %+v, want denied", got)
	}
	if got := VerifyPrincipal(users, "nobody@x", "demo-secret"); got.Status != StatusDenied {
		t.Fatalf("unknown email = %+v, want denied", got)
	}
}
