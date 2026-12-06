package interp

// F-A-1: bind's credential is a device secret, not the email (the pass-11
// bind-for-email hole closes).

import (
	"io"
	"testing"
)

func TestBindRequiresDeviceSecret(t *testing.T) {
	g := NewGym(1, io.Discard)

	// The device secret resolves to the holder.
	if v := g.bind("student@demo.belay", "device-s1"); !resultIsOK(v) {
		t.Fatalf("bind(email, device-secret) = %v, want ok", v)
	}
	// The email ALONE is not enough (the hole): empty device secret -> denied.
	if v := g.bind("student@demo.belay", ""); resultIsOK(v) {
		t.Fatalf("bind(email, \"\") = %v, want denied (email alone is not a credential)", v)
	}
	// The LOGIN password is not the device secret -> denied.
	if v := g.bind("student@demo.belay", "demo-student"); resultIsOK(v) {
		t.Fatalf("bind(email, password) = %v, want denied (the device secret is separate)", v)
	}
	// A wrong device secret -> denied.
	if v := g.bind("student@demo.belay", "device-x"); resultIsOK(v) {
		t.Fatalf("bind(email, wrong-device) = %v, want denied", v)
	}
	// Unknown email -> denied even with a valid-looking device secret.
	if v := g.bind("ghost@demo.belay", "device-s1"); resultIsOK(v) {
		t.Fatalf("bind(unknown-email, ...) = %v, want denied", v)
	}
}

// TestBindLoginChainRequiresDeviceSecret pins the pack chain: bind -> login
// mints only with the device secret; the email-only chain is denied.
func TestBindLoginChainRequiresDeviceSecret(t *testing.T) {
	g := NewGym(1, io.Discard)

	denied := g.bind("admin@demo.belay", "")
	if resultIsOK(denied) {
		t.Fatalf("bind(admin email, \"\") = %v, want denied", denied)
	}
	ok := g.bind("admin@demo.belay", "device-a1")
	e, isEnum := ok.(EnumValue)
	if !isEnum || e.Case != "ok" {
		t.Fatalf("bind(admin, device secret) = %v, want ok", ok)
	}
	p := e.Payload.(PrincipalValue)
	if p.Role != "Admin" {
		t.Fatalf("bind admin principal role = %q, want Admin", p.Role)
	}
	if v := g.login(p); !resultIsOK(v) {
		t.Fatalf("login(bound admin) = %v, want ok", v)
	}
}
