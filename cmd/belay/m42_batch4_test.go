package main

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
)

// TestM42SealedDefaultsAreLoud pins the provenance half of batch 4: when the
// auth core is in play, an unset policy value is recorded as a maintainer-
// sealed default rather than disappearing into the implementation. A policy
// override replaces its default line with the existing grant line.
func TestM42SealedDefaultsAreLoud(t *testing.T) {
	empty := check.Policy{Grants: map[string]bool{}}

	lines := policyPreambleLines(empty, []string{"--fs-real"}, true)
	text := strings.Join(lines, "\n")
	for _, want := range []string{
		"policy: sealed default argon_max_mib 128 MiB (maintainer-sealed; no policy override)",
		"policy: sealed default session_ttl_seconds 900 s (maintainer-sealed; no policy override)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("preamble = %q, missing %q", text, want)
		}
	}

	// A policy value is the authority; its grant line replaces the default.
	overridden := check.Policy{
		Grants:            map[string]bool{"--fs-real": true},
		ArgonMaxMiB:       256,
		SessionTTLSeconds: 600,
	}
	text = strings.Join(policyPreambleLines(overridden, []string{"--fs-real"}, true), "\n")
	if strings.Contains(text, "sealed default") {
		t.Errorf("preamble = %q, want no sealed-default line when the policy sets both values", text)
	}
	for _, want := range []string{
		"policy: grant argon_max_mib 256",
		"policy: grant session_ttl_seconds 600",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("preamble = %q, missing %q", text, want)
		}
	}

	// Without the auth core the argon/TTL defaults are not applied, so no
	// provenance line is emitted (the sandbox stays byte-identical).
	text = strings.Join(policyPreambleLines(empty, []string{"--fs-real"}, false), "\n")
	if strings.Contains(text, "sealed default") {
		t.Errorf("preamble = %q, want no sealed-default line without the auth core", text)
	}
}
