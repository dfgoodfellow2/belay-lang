package interp

import (
	"io"
	"testing"
)

// AP-2a: the gym's verify affordance — the demo's credential check (the stand-in
// for an app's db lookup + hash verify). It resolves a seeded email AND checks
// the secret (constant-time in the implementation); a miss is AuthError.denied.
func TestGymVerify(t *testing.T) {
	g := NewGym(1, io.Discard)

	ok := g.verify("student@demo.belay", "demo-student")
	e, isEnum := ok.(EnumValue)
	if !isEnum || e.Case != "ok" {
		t.Fatalf("verify(good) = %v, want Result.ok", ok)
	}
	p, isPrincipal := e.Payload.(PrincipalValue)
	if !isPrincipal || p.Role != "Student" || p.User != "s1" {
		t.Fatalf("verify principal = %+v, want Student/s1", e.Payload)
	}

	// The negative control: wrong secret and unknown email both deny.
	for _, tc := range []struct{ name, email, secret string }{
		{"wrong-secret", "student@demo.belay", "not-the-secret"},
		{"unknown-email", "nobody@demo.belay", "demo-student"},
	} {
		v := g.verify(tc.email, tc.secret)
		ev, ok := v.(EnumValue)
		if !ok || ev.Case != "err" {
			t.Fatalf("%s: verify = %v, want Result.err", tc.name, v)
		}
		if errv, ok := ev.Payload.(EnumValue); !ok || errv.Case != "denied" {
			t.Fatalf("%s: err payload = %v, want AuthError.denied", tc.name, ev.Payload)
		}
	}
}
