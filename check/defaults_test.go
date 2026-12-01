package check_test

import (
	"testing"
	"time"

	"github.com/belay-lang/belay/authcore"
	"github.com/belay-lang/belay/check"
)

// TestM42SealedDefaultsAreStructurallyPinned pins every built-in default by
// exact value (M42 batch 4). A default is a sealed maintainer decision, not a
// tuning constant: changing one is a deliberate maintainer act that must edit
// this table in the same commit and record why the default moved. If this test
// fails, the question is not "how do I update the number" but "who approved
// moving the language's default posture".
func TestM42SealedDefaultsAreStructurallyPinned(t *testing.T) {
	cases := []struct {
		name string
		got  int
		want int
	}{
		{"DefaultArgonMaxMiB", check.DefaultArgonMaxMiB, 128},
		{"ArgonMinMiB", check.ArgonMinMiB, 19},
		{"ArgonMaxMiB", check.ArgonMaxMiB, 1024},
		{"DefaultSessionTTLSeconds", check.DefaultSessionTTLSeconds, 900},
		{"SessionTTLMaxSeconds", check.SessionTTLMaxSeconds, 86400},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("%s = %d, want %d (a sealed default changed; a maintainer act must update this pin)", tc.name, tc.got, tc.want)
		}
	}
	// M-arc②: the sealed arena posture is pinned by exact value. Moving any of
	// these is a maintainer act, not a tuning edit.
	regionCases := []struct {
		name string
		got  int64
		want int64
	}{
		{"DefaultRegionQuotaBytes", check.DefaultRegionQuotaBytes, 1 << 20},
		{"RegionMinQuotaBytes", check.RegionMinQuotaBytes, 1 << 10},
		{"RegionQuotaCeilingBytes", check.RegionQuotaCeilingBytes, 64 << 20},
		{"RegionMaxAllocBytes", check.RegionMaxAllocBytes, 1 << 20},
	}
	for _, tc := range regionCases {
		if tc.got != tc.want {
			t.Errorf("%s = %d, want %d (a sealed arena default changed; a maintainer act must update this pin)", tc.name, tc.got, tc.want)
		}
	}
}

// TestM42SealedDefaultsMatchAuthcore keeps the compiler's sealed register and
// the auth core's runtime constants from drifting. The defaults are one
// maintainer decision even though two packages consume them; a value that
// disagrees is a fork, not a default.
func TestM42SealedDefaultsMatchAuthcore(t *testing.T) {
	if check.DefaultArgonMaxMiB != authcore.DefaultArgonMaxMiB {
		t.Errorf("DefaultArgonMaxMiB = %d, want authcore's %d", check.DefaultArgonMaxMiB, authcore.DefaultArgonMaxMiB)
	}
	if check.ArgonMinMiB != authcore.ArgonMemoryKiB/1024 {
		t.Errorf("ArgonMinMiB = %d, want authcore's baseline %d", check.ArgonMinMiB, authcore.ArgonMemoryKiB/1024)
	}
	if check.DefaultSessionTTLSeconds != int(authcore.SessionTTL/time.Second) {
		t.Errorf("DefaultSessionTTLSeconds = %d, want authcore's %d", check.DefaultSessionTTLSeconds, int(authcore.SessionTTL/time.Second))
	}
	if check.SessionTTLMaxSeconds != int(authcore.MaxSessionTTL/time.Second) {
		t.Errorf("SessionTTLMaxSeconds = %d, want authcore's %d", check.SessionTTLMaxSeconds, int(authcore.MaxSessionTTL/time.Second))
	}
}

// TestM42GovernedFlagsAreStructurallyPinned pins the closed governed-flag
// vocabulary AND its order. The order drives deterministic preamble output;
// a new flag is new trusted surface and must be a deliberate maintainer act.
func TestM42GovernedFlagsAreStructurallyPinned(t *testing.T) {
	want := []string{
		"--allow-unaudited-trusted",
		"--fs-real",
		"--foreign-env",
		"--as",
		"--no-enforce",
		// RUN-2: the listener is deployment authority (D-NET), sealed behind
		// the same policy file as the other dangerous operations.
		"--listen",
	}
	if len(check.GovernedFlags) != len(want) {
		t.Fatalf("GovernedFlags = %v, want exactly %v", check.GovernedFlags, want)
	}
	for i, flag := range want {
		if check.GovernedFlags[i] != flag {
			t.Errorf("GovernedFlags[%d] = %q, want %q (order is the preamble contract)", i, check.GovernedFlags[i], flag)
		}
		if !check.IsGoverned(flag) {
			t.Errorf("IsGoverned(%q) = false, want true", flag)
		}
	}
	if check.IsGoverned("--not-a-flag") {
		t.Error("IsGoverned accepted a flag outside the sealed inventory")
	}
}

// TestM42SealedCeilingsAreEnforced pins that the policy parser uses the sealed
// ceilings, not inline numbers: the floor and cap reject, and the boundary
// values accept. A drift here would silently widen the reviewed range.
func TestM42SealedCeilingsAreEnforced(t *testing.T) {
	for _, c := range []struct {
		argon string
		ok    bool
	}{
		{"18", false},  // below ArgonMinMiB
		{"19", true},   // exactly the floor
		{"1024", true}, // exactly the cap
		{"1025", false},
	} {
		pol := check.ParsePolicy([]byte("argon_max_mib " + c.argon + "\n"))
		got := pol.ArgonMaxMiB != 0
		if got != c.ok {
			t.Errorf("argon_max_mib %s accepted = %v, want %v", c.argon, got, c.ok)
		}
	}
	for _, c := range []struct {
		ttl string
		ok  bool
	}{
		{"0", false},
		{"1", true},
		{"86400", true},
		{"86401", false},
	} {
		pol := check.ParsePolicy([]byte("session_ttl_seconds " + c.ttl + "\n"))
		got := pol.SessionTTLSeconds != 0
		if got != c.ok {
			t.Errorf("session_ttl_seconds %s accepted = %v, want %v", c.ttl, got, c.ok)
		}
	}
}
