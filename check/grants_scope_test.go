package check

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestGrantScopeMatchStructural pins the S2 fix: scope matching is normalized
// EXACT equality. Substring coincidence — the old bidirectional `Contains` —
// is not authority.
func TestGrantScopeMatchStructural(t *testing.T) {
	cases := []struct {
		name string
		got  string
		want string
		ok   bool
	}{
		{"exact", "world local: data/", "world local: data/", true},
		{"case-and-space-normalized", "  World  Local:  Data/ ", "world local: data/", true},
		{"substring-shorter-token", "data", "world local: data/", false},
		{"substring-database", "data", "database", false},
		{"reverse-substring-broader-need", "world local: data/", "local", false},
		{"different-world", "world ci: data/", "world local: data/", false},
		{"foreign-name-exact", "go.auth_core", "go.auth_core", true},
		{"foreign-name-near-miss", "go.auth", "go.auth_core", false},
		{"wildcard-is-not-a-token-match", "*", "world local: data/", false},
		{"empty-token-scope", "", "world local: data/", false},
		{"empty-need-scope", "local", "", false},
	}
	for _, tc := range cases {
		if got := grantScopeMatch(tc.got, tc.want); got != tc.ok {
			t.Errorf("%s: grantScopeMatch(%q, %q) = %v, want %v", tc.name, tc.got, tc.want, got, tc.ok)
		}
	}
}

// TestPerRunTokenWildcardRefused pins the parse-side half: a per-run grant must
// name an exact scope. `*` and empty are refused with an E_POLICY diagnostic
// (the standing `.belay-policy` tier is the only wildcard), so the token never
// reaches the resolved policy.
func TestPerRunTokenWildcardRefused(t *testing.T) {
	now := time.Now()
	expires := now.Add(time.Hour).Unix()
	for _, scope := range []string{"*", "", "  "} {
		raw := `[{"capability":"--fs-real","scope":"` + scope + `","expires_at":` + strconv.FormatInt(expires, 10) + `,"source":"ci"}]`
		tokens, diags := ParseGrantTokens(raw, now)
		if len(tokens) != 0 {
			t.Errorf("scope %q: tokens = %+v, want none", scope, tokens)
		}
		if len(diags) != 1 {
			t.Fatalf("scope %q: diagnostics = %d, want 1", scope, len(diags))
		}
		if diags[0].Code != "E_POLICY" {
			t.Errorf("scope %q: code = %s, want E_POLICY", scope, diags[0].Code)
		}
		if !strings.Contains(diags[0].Msg, "standing .belay-policy grant may carry a wildcard") {
			t.Errorf("scope %q: message = %q, want the wildcard rule named", scope, diags[0].Msg)
		}
	}

	// An exact structural scope is accepted and covers only its own need.
	raw := `[{"capability":"--fs-real","scope":"world local: data/","expires_at":` + strconv.FormatInt(expires, 10) + `,"source":"ci"}]`
	tokens, diags := ParseGrantTokens(raw, now)
	if len(diags) != 0 || len(tokens) != 1 {
		t.Fatalf("exact scope: tokens=%+v diags=%+v, want one token, no diagnostics", tokens, diags)
	}
	pol := Policy{Tokens: tokens}
	if !pol.Covers("--fs-real", "world local: data/") {
		t.Error("exact scope does not cover its own need")
	}
	if pol.Covers("--fs-real", "world local: database/") {
		t.Error("exact scope covers a near-miss need")
	}
}
