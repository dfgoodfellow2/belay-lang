package main

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/interp"
)

// P7-B4a: the mass-expiry regression over a real listener. The fixture's
// checked-in policy (grant --listen, session_ttl_seconds 60) is copied into a
// temporary repository beside the source, exactly as a deployment would place
// it above the source.

const massExpiryFixture = "p7_b4a_mass_expiry"

// loadMassExpiryRuntime materializes the checked-in fixture in a temp
// repository (policy above src/) and loads the serve runtime. Both fixture
// files are read from testdata so the regression exercises the pinned source.
func loadMassExpiryRuntime(t *testing.T) *serveRuntime {
	t.Helper()
	base := filepath.Join("redteam", massExpiryFixture)
	src, err := os.ReadFile(fixture(filepath.Join(base, "src", massExpiryFixture+".belay")))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	pol, err := os.ReadFile(fixture(filepath.Join(base, ".belay-policy")))
	if err != nil {
		t.Fatalf("read fixture policy: %v", err)
	}

	path := writeRepoProgram(t, massExpiryFixture+".belay", string(src), "--listen")
	if err := os.WriteFile(policyPathFor(path), pol, 0o644); err != nil {
		t.Fatalf("install fixture policy: %v", err)
	}

	var out, errText bytes.Buffer
	rt, code := loadServe(path, serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"}, strings.NewReader(""), &out, &errText)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, errText.String())
	}
	t.Cleanup(rt.gym.Close)
	return rt
}

// getWho performs one authenticated GET /who and returns the status and body.
func getWho(t *testing.T, client *http.Client, base string) (int, string) {
	t.Helper()
	resp, err := client.Get(base + "/who")
	if err != nil {
		t.Fatalf("GET /who: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// TestServeMassExpiryAttackDefused is the D-1 regression: a public,
// unauthenticated `clock.now` spin advances only the program-observable counter,
// so a cookie that was live before the spin is still live after it. Under the
// pre-fix single counter this spin expired every session in the process.
func TestServeMassExpiryAttackDefused(t *testing.T) {
	rt := loadMassExpiryRuntime(t)
	base := startHandler(t, rt)
	client := jarClient(t)

	resp, body := login(t, client, base, "student@demo.belay", "demo-student")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body %q", resp.StatusCode, body)
	}
	sessionCookie(t, resp)

	// Baseline: the cookie is live before the attack.
	if status, got := getWho(t, client, base); status != http.StatusOK {
		t.Fatalf("baseline /who = %d, body %q; want 200", status, got)
	}

	// The attack: an anonymous client (no jar) spins clock.now well past the
	// 60 s TTL in observation count, with no identity at all.
	anon := &http.Client{Timeout: 30 * time.Second}
	for i := 0; i < 2; i++ {
		ar, err := anon.Get(base + "/spin")
		if err != nil {
			t.Fatalf("GET /spin: %v", err)
		}
		ab, _ := io.ReadAll(ar.Body)
		ar.Body.Close()
		if ar.StatusCode != http.StatusOK {
			t.Fatalf("anonymous /spin = %d, body %q; want 200", ar.StatusCode, ab)
		}
	}

	// DEFUSED: the same cookie is still live.
	status, got := getWho(t, client, base)
	if status != http.StatusOK {
		t.Fatalf("post-spin /who = %d, body %q; want 200 (the public clock spin mass-expired a live session)", status, got)
	}
	if strings.Contains(got, "AuthError") {
		t.Fatalf("post-spin /who body = %q, want the live route body", got)
	}
}

// TestServeMassExpiryTTLStillFires is the positive control: the split removes
// the program's authority over expiry, not the TTL itself. One harness step is
// charged per served request, so a request count past the 60 s policy TTL must
// still expire the session with the documented AuthError.expired.
func TestServeMassExpiryTTLStillFires(t *testing.T) {
	rt := loadMassExpiryRuntime(t)
	base := startHandler(t, rt)
	client := jarClient(t)

	resp, body := login(t, client, base, "student@demo.belay", "demo-student")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body %q", resp.StatusCode, body)
	}
	sessionCookie(t, resp)

	// 60 s TTL / 1 s per request: the session expires once the harness request
	// count passes 60. Drive /who until the documented 401 appears.
	var expired bool
	var lastStatus int
	var lastBody string
	for i := 0; i < 90; i++ {
		status, got := getWho(t, client, base)
		lastStatus, lastBody = status, got
		if status == http.StatusUnauthorized {
			expired = true
			if !strings.Contains(got, "AuthError.expired") {
				t.Fatalf("expired body = %q, want the documented AuthError.expired", got)
			}
			break
		}
	}
	if !expired {
		t.Fatalf("session never expired after 90 requests (last status %d, body %q); want the 60 s policy TTL to fire", lastStatus, lastBody)
	}
}
