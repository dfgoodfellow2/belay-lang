package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// SE-1 layer 4: the world's declared secret-name set resolves a dotted
// `secrets.NAME` citation. A declared name types as `Secret<String>`; an
// unlisted one is E_SECRET_UNDECLARED with a did-you-mean over the declared
// set; bare `secrets` is never a value. A nil set keeps the ordinary
// unknown-symbol behavior, so a standalone single-file check is unchanged.

// secretsWorld is the fixture world: two provisioned names, the canonical
// per-entry spelling.
const secretsWorld = `world local {
  secrets: "stripe_api_key"
  secrets: "session_key"
}
`

// checkSecrets parses and checks an inline source with the given declared
// secret-name set. The dotted door lives in the module block, so the source
// carries the module header (ensureModule/parseTestSource supply it).
func checkSecrets(t *testing.T, src string, secrets map[string]bool) *check.Result {
	t.Helper()
	full := ensureModule("world_secrets_test.belay", []byte(src))
	f, err := parseTestSource("world_secrets_test.belay", full)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return check.CheckWithOptions(full, f, check.CheckOptions{Secrets: secrets})
}

// TestSecretsDottedHit pins the door's hit side: a declared name cited as
// `secrets.NAME` types as the restricted string wrapper, and the body is clean.
func TestSecretsDottedHit(t *testing.T) {
	res := checkSecrets(t, `fn main() -> Secret<String> {
  secrets.stripe_api_key
}
`, map[string]bool{"stripe_api_key": true})
	if errs := res.Errors; len(errs) != 0 {
		t.Fatalf("declared citation errors = %v, want none", errs)
	}
}

// TestSecretsDottedHitNotString is the anti-oracle at the return boundary: a
// Secret<String> value flowing into a String return is E_SECRET_LEAK — the
// dedicated refusal, never an implicit unwrap — and the message names the
// wrapper it refused to release.
func TestSecretsDottedHitNotString(t *testing.T) {
	res := checkSecrets(t, `fn main() -> String {
  secrets.stripe_api_key
}
`, map[string]bool{"stripe_api_key": true})
	leaks := errorsWithCode(res.Errors, belayerr.ESecretLeak)
	if len(leaks) != 1 {
		t.Fatalf("E_SECRET_LEAK count = %d, want 1; errors: %v", len(leaks), res.Errors)
	}
	if !strings.Contains(leaks[0].Msg, "Secret<String>") {
		t.Errorf("E_SECRET_LEAK message = %q, want it to mention Secret<String>", leaks[0].Msg)
	}
	if n := len(errorsWithCode(res.Errors, belayerr.ESecretUndeclared)); n != 0 {
		t.Errorf("E_SECRET_UNDECLARED count = %d, want 0 (the citation is declared)", n)
	}
}

// TestSecretsIdentityVerifySink pins the one declared sink: a dotted secret
// cited at Identity.verify's credential position checks clean. The credential
// parameter is where the world's secret is meant to cross, so the door is
// exactly as wide as the credential — and no wider.
func TestSecretsIdentityVerifySink(t *testing.T) {
	p := worldProject("local", `world local {
  capability IdentityCapability: Identity
  secrets: "student_key"
}

role R

fn main(identity: IdentityCapability) -> Result<Principal<R, Read>, AuthError>
{
  identity.verify("student@demo.belay", secrets.student_key)
}
`)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("credential-sink errors = %v, want none", errs)
	}
}

// TestSecretsNonCredentialParam is the anti-oracle at the sink boundary: the
// same declared citation at a NON-credential position — here verify's email
// parameter, by swapping the arguments — is E_SECRET_LEAK. The credential slot
// is the only door, and reordering does not launder the secret through it.
func TestSecretsNonCredentialParam(t *testing.T) {
	p := worldProject("local", `world local {
  capability IdentityCapability: Identity
  secrets: "student_key"
}

role R

fn main(identity: IdentityCapability) -> Result<Principal<R, Read>, AuthError>
{
  identity.verify(secrets.student_key, "student@demo.belay")
}
`)
	leaks := errorsWithCode(p.AllErrors(), belayerr.ESecretLeak)
	if len(leaks) != 1 {
		t.Fatalf("E_SECRET_LEAK count = %d, want 1; errors: %v", len(leaks), p.AllErrors())
	}
	var position bool
	for _, h := range leaks[0].Hints {
		if strings.Contains(h, "argument 1") {
			position = true
		}
	}
	if !position {
		t.Errorf("hints %v, want the refused position (argument 1)", leaks[0].Hints)
	}
}

// TestSecretsDottedMiss pins the miss side: a name outside the declared set is
// refused once, with the did-you-mean over the declared names and the
// declared-secrets line.
func TestSecretsDottedMiss(t *testing.T) {
	res := checkSecrets(t, `fn main() -> Secret<String> {
  secrets.stript_api_key
}
`, map[string]bool{"stripe_api_key": true, "session_key": true})
	misses := errorsWithCode(res.Errors, belayerr.ESecretUndeclared)
	if len(misses) != 1 {
		t.Fatalf("E_SECRET_UNDECLARED count = %d, want 1; errors: %v", len(misses), res.Errors)
	}
	e := misses[0]
	if !strings.Contains(e.Msg, "stript_api_key") {
		t.Errorf("message = %q, want it to name the cited secret", e.Msg)
	}
	var didYouMean, declared bool
	for _, h := range e.Hints {
		if strings.Contains(h, "did you mean `stripe_api_key`?") {
			didYouMean = true
		}
		if strings.Contains(h, "declared secrets: session_key, stripe_api_key") {
			declared = true
		}
	}
	if !didYouMean {
		t.Errorf("hints %v, want a did-you-mean for stripe_api_key", e.Hints)
	}
	if !declared {
		t.Errorf("hints %v, want the declared-secrets line", e.Hints)
	}
}

// TestSecretsBareNamespace pins the bare namespace rule: `secrets` alone is
// never a value — the namespace is only ever a dotted citation of one declared
// secret — so citing it alone is the dedicated refusal.
func TestSecretsBareNamespace(t *testing.T) {
	res := checkSecrets(t, `fn main() -> String {
  secrets
}
`, map[string]bool{"stripe_api_key": true})
	misses := errorsWithCode(res.Errors, belayerr.ESecretUndeclared)
	if len(misses) != 1 {
		t.Fatalf("E_SECRET_UNDECLARED count = %d, want 1; errors: %v", len(misses), res.Errors)
	}
	if !strings.Contains(misses[0].Msg, "secrets") {
		t.Errorf("message = %q, want it to name the cited namespace", misses[0].Msg)
	}
}

// TestSecretsNilOptionsFallThrough pins the nil fall-through: a standalone
// check with no declared secret set keeps the pre-existing unknown-symbol
// diagnostic, so the door's behavior is unchanged outside a world context.
func TestSecretsNilOptionsFallThrough(t *testing.T) {
	res := checkSource(t, `fn main() -> String {
  secrets.stripe_api_key
}
`)
	unmatched := errorsWithCode(res.Errors, belayerr.EUnmatchedWord)
	if len(unmatched) != 1 {
		t.Fatalf("E_UNMATCHED_WORD count = %d, want 1; errors: %v", len(unmatched), res.Errors)
	}
	if n := len(errorsWithCode(res.Errors, belayerr.ESecretUndeclared)); n != 0 {
		t.Errorf("E_SECRET_UNDECLARED count = %d, want 0 with a nil secret set", n)
	}
}

// TestSecretsProjectWiring pins the project door: the selected world's
// declared names reach every per-file checker. A declared citation is clean;
// an undeclared one is the dedicated refusal.
func TestSecretsProjectWiring(t *testing.T) {
	p := worldProject("local", secretsWorld+`
fn main() -> Secret<String> {
  secrets.stripe_api_key
}
`)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("declared citation errors = %v, want none", errs)
	}

	p = worldProject("local", secretsWorld+`
fn main() -> Secret<String> {
  secrets.stript_api_key
}
`)
	misses := errorsWithCode(p.AllErrors(), belayerr.ESecretUndeclared)
	if len(misses) != 1 {
		t.Fatalf("E_SECRET_UNDECLARED count = %d, want 1; errors: %v", len(misses), p.AllErrors())
	}
	if !strings.Contains(misses[0].Msg, "stript_api_key") {
		t.Errorf("message = %q, want it to name the cited secret", misses[0].Msg)
	}
}
