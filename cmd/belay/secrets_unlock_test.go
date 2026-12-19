package main

// secrets_unlock_test.go pins SE-2b: the unlock at serve/run. Every test here
// exercises the REAL `.belay-secrets` store (secretsstore.Init + Set), never
// the gym's scripted fakes — the gym keeps ScriptedSecrets only for `belay
// test` and for programs that declare no secrets at all. The decided
// behavior, one test per decision:
//
//   - a provisioned store unlocks (interactive prompt or --secrets-key-file)
//     and the run shows the belt's `secret(student_key)` redaction, never the
//     provisioned plaintext;
//   - a PARTIAL store refuses with E_SECRET_MISSING naming the missing name
//     and the `belay secrets set` repair — impossible under ScriptedSecrets,
//     which provisions every name, so this is the proof the real store is
//     what got installed;
//   - a wrong passphrase (key-file form) is a loud exit-1 refusal of the
//     whole run with no run output — never a silent pass;
//   - no store on disk is fail-closed: the run refuses with E_SECRET_MISSING
//     instead of a fake credential;
//   - the key-file path never touches the prompt; a key file readable by
//     group/other is refused; an empty key file is refused;
//   - serve unlocks once in loadServe and both gyms resolve through the
//     store: the route door resolves `secret(student_key)` with the right
//     key file, refuses on a wrong passphrase, and stays fail-closed with no
//     store.

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/secretsstore"
)

// The common fixture world: the repo world declares a runtime fs_root (the
// shape M28b needs for a project world to run at all) and two secret names —
// two, because the partial-store and provision-both cases are only
// distinguishable when more than one name is declared. The program returns
// the secret and NEVER prints it: `out.print(secrets.x)` is an E_SECRET_LEAK
// refusal at check time, and the run door's own stdout is the boundary the
// belt redacts at.
const secretsRepoWorld = `world local {
  fs_root: "./data"
  secrets: "student_key"
  secrets: "other_key"
}
`

const secretsEntryProgram = secretsRepoWorld + `
fn main() -> Secret<String>
{
  secrets.student_key
}
`

const secretsServeProgram = secretsRepoWorld + `
route GET /key public -> Secret<String>
{
  secrets.student_key
}
`

// hushMarker is the deliberately recognizable value sealed into the store. If
// any boundary leaks the provisioned value, this marker shows up in the run's
// output and the test fails — the same discipline the interp belt tests use.
const hushMarker = "hushhush-marker-se-2b"

// repoRootFor returns the fake repository root a writeRepoProgram program
// lives in: the program is <root>/src/<name>, so the root is two dirs up.
func repoRootFor(program string) string {
	return filepath.Dir(filepath.Dir(program))
}

// writeSecretsRepoProgram is writeRepoProgram plus the `./data` directory the
// fixture world's declared fs_root resolves to (a declared deployment root
// that does not exist is a configuration defect, so the fixture provides it).
func writeSecretsRepoProgram(t *testing.T, name, content string, grants ...string) string {
	t.Helper()
	prog := writeRepoProgram(t, name, content, grants...)
	if err := os.MkdirAll(filepath.Join(filepath.Dir(prog), "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	return prog
}

// provisionStore lays down the REAL store at the repo root: Init creates
// `.belay-secrets` (the same file the human's `belay secrets init` creates)
// and Set seals each entry under the passphrase. This is the provisioning
// half of SE-2a — exactly what the human does before a deployment runs.
func provisionStore(t *testing.T, repoRoot, pass string, entries map[string]string) {
	t.Helper()
	if err := secretsstore.Init(repoRoot, pass); err != nil {
		t.Fatalf("secretsstore.Init(%s): %v", repoRoot, err)
	}
	for name, value := range entries {
		if err := secretsstore.Set(repoRoot, pass, name, value, false); err != nil {
			t.Fatalf("secretsstore.Set(%s): %v", name, err)
		}
	}
}

// writeKeyFile writes a --secrets-key-file fixture: the file's bytes are the
// store passphrase (the trailing newline stands in for what a
// systemd-creds-decrypted credential file typically carries). perm is
// explicit so the too-permissive fixture can be written without the OS
// silently tightening it.
func writeKeyFile(t *testing.T, repoRoot, pass string, perm os.FileMode) string {
	t.Helper()
	path := filepath.Join(repoRoot, "belay-secrets-passphrase")
	if err := os.WriteFile(path, []byte(pass+"\n"), perm); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	return path
}

// countPrompt replaces the interactive prompt with a counting spy and
// restores it at test end. A test that drives the key-file path asserts the
// count stays at zero: headless unlock must never attempt a prompt.
func countPrompt(t *testing.T, pass string) *int {
	t.Helper()
	old := promptSecret
	calls := 0
	promptSecret = func(string) (string, error) {
		calls++
		if pass == "" {
			return "", errors.New("prompt must not be reached by this test")
		}
		return pass, nil
	}
	t.Cleanup(func() { promptSecret = old })
	return &calls
}

// TestRunUnlockProvisionsDeclaredSecrets pins the happy interactive unlock:
// the store provisions BOTH declared names, the prompt is asked exactly once,
// the run exits 0, and stdout shows the belt's `secret(student_key)` redaction
// — the provisioned marker plaintext never appears anywhere.
func TestRunUnlockProvisionsDeclaredSecrets(t *testing.T) {
	prog := writeSecretsRepoProgram(t, "unlock.belay", secretsEntryProgram)
	provisionStore(t, repoRootFor(prog), "pw one", map[string]string{
		"student_key": hushMarker,
		"other_key":   "also-" + hushMarker,
	})
	calls := countPrompt(t, "pw one")

	code, stdout, stderr := runCLI(t, "", "run", "--world", "local", prog)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "secret(student_key)") {
		t.Errorf("stdout = %q, want the redacted secret(student_key) spelling", stdout)
	}
	if strings.Contains(stdout, hushMarker) {
		t.Errorf("stdout = %q, leaked the provisioned marker value", stdout)
	}
	if *calls != 1 {
		t.Errorf("prompt called %d times, want exactly once (one passphrase, no echo confirmation)", *calls)
	}
}

// TestRunUnlockPartialStoreNamesMissing pins the real-store proof: a store
// that provisions student_key but NOT other_key refuses with E_SECRET_MISSING
// naming the missing name and the `belay secrets set` repair. Under the gym's
// ScriptedSecrets every name is provisioned, so this refusal can only come
// from the real store being installed on the run.
func TestRunUnlockPartialStoreNamesMissing(t *testing.T) {
	prog := writeSecretsRepoProgram(t, "partial.belay", secretsEntryProgram)
	provisionStore(t, repoRootFor(prog), "pw one", map[string]string{
		"student_key": hushMarker,
		// other_key deliberately missing.
	})
	countPrompt(t, "pw one")

	code, _, stderr := runCLI(t, "", "run", "--world", "local", prog)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (a run-door refusal, stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "E_SECRET_MISSING") {
		t.Errorf("stderr = %q, want the E_SECRET_MISSING code", stderr)
	}
	if !strings.Contains(stderr, "other_key") {
		t.Errorf("stderr = %q, want the refusal to name the missing secret", stderr)
	}
	if !strings.Contains(stderr, "belay secrets set other_key") {
		t.Errorf("stderr = %q, want the `belay secrets set other_key` repair hint", stderr)
	}
}

// TestRunUnlockWrongPassphraseKeyFileIsLoud pins the headless refusal: a key
// file holding the WRONG passphrase refuses the whole run with exit 1 before
// any run output — never a silent pass, never garbage output.
func TestRunUnlockWrongPassphraseKeyFileIsLoud(t *testing.T) {
	prog := writeSecretsRepoProgram(t, "wrongpw.belay", secretsEntryProgram)
	provisionStore(t, repoRootFor(prog), "pw one", map[string]string{
		"student_key": hushMarker,
		"other_key":   "also-" + hushMarker,
	})
	keyFile := writeKeyFile(t, repoRootFor(prog), "not-the-passphrase", 0o600)
	countPrompt(t, "")

	code, stdout, stderr := runCLI(t, "", "run", "--world", "local", "--secrets-key-file", keyFile, prog)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (a loud unlock refusal, stdout %q stderr %q)", code, stdout, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want no run output after a refused unlock", stdout)
	}
	if !strings.Contains(stderr, "unlocking .belay-secrets") {
		t.Errorf("stderr = %q, want the unlock failure naming the store", stderr)
	}
	if !strings.Contains(stderr, "wrong passphrase") {
		t.Errorf("stderr = %q, want the honest wrong-passphrase refusal", stderr)
	}
}

// TestRunUnlockNoStoreFailsClosed pins the fail-closed rule: no store file on
// disk means no name has a provisioned value, so the run refuses with
// E_SECRET_MISSING (the nil handle replaces the gym's scripted store) —
// never a fake credential, and never a prompt for a store that is not there.
func TestRunUnlockNoStoreFailsClosed(t *testing.T) {
	prog := writeSecretsRepoProgram(t, "nostore.belay", secretsEntryProgram)
	calls := countPrompt(t, "")

	code, _, stderr := runCLI(t, "", "run", "--world", "local", prog)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (fail-closed E_SECRET_MISSING, stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "E_SECRET_MISSING") {
		t.Errorf("stderr = %q, want the E_SECRET_MISSING code", stderr)
	}
	if !strings.Contains(stderr, "student_key") {
		t.Errorf("stderr = %q, want the refusal to name the declared secret", stderr)
	}
	if *calls != 0 {
		t.Errorf("prompt called %d times with no store on disk, want 0", *calls)
	}
}

// TestRunUnlockKeyFileCorrectNeverPrompts pins the headless path: a correct
// key file unlocks the store with NO prompt ever attempted, and the run shows
// the same redaction the interactive path does.
func TestRunUnlockKeyFileCorrectNeverPrompts(t *testing.T) {
	prog := writeSecretsRepoProgram(t, "keyfile.belay", secretsEntryProgram)
	provisionStore(t, repoRootFor(prog), "pw one", map[string]string{
		"student_key": hushMarker,
		"other_key":   "also-" + hushMarker,
	})
	keyFile := writeKeyFile(t, repoRootFor(prog), "pw one", 0o600)
	calls := countPrompt(t, "")

	code, stdout, stderr := runCLI(t, "", "run", "--world", "local", "--secrets-key-file", keyFile, prog)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "secret(student_key)") {
		t.Errorf("stdout = %q, want the redacted secret(student_key) spelling", stdout)
	}
	if strings.Contains(stdout, hushMarker) {
		t.Errorf("stdout = %q, leaked the provisioned marker value", stdout)
	}
	if *calls != 0 {
		t.Errorf("prompt called %d times on the key-file path, want 0", *calls)
	}
}

// TestRunUnlockKeyFilePermRefused pins the key-file hardening: a file
// readable by group or other is one `cat` away from every other account on
// the host, so the unlock refuses it instead of using it.
func TestRunUnlockKeyFilePermRefused(t *testing.T) {
	prog := writeSecretsRepoProgram(t, "perm.belay", secretsEntryProgram)
	provisionStore(t, repoRootFor(prog), "pw one", map[string]string{
		"student_key": hushMarker,
		"other_key":   "also-" + hushMarker,
	})
	keyFile := writeKeyFile(t, repoRootFor(prog), "pw one", 0o644)

	code, _, stderr := runCLI(t, "", "run", "--world", "local", "--secrets-key-file", keyFile, prog)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (a too-permissive key file must be refused, stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "readable beyond its owner") {
		t.Errorf("stderr = %q, want the owner-only refusal naming the mode", stderr)
	}
}

// TestRunUnlockKeyFileEmptyRefused pins the empty-file refusal: a key file
// that carries no passphrase is a mis-provisioned credential, not an empty
// one, so the unlock refuses instead of opening the store under "".
func TestRunUnlockKeyFileEmptyRefused(t *testing.T) {
	prog := writeSecretsRepoProgram(t, "emptykey.belay", secretsEntryProgram)
	provisionStore(t, repoRootFor(prog), "pw one", map[string]string{
		"student_key": hushMarker,
		"other_key":   "also-" + hushMarker,
	})
	keyFile := writeKeyFile(t, repoRootFor(prog), "", 0o600)

	code, _, stderr := runCLI(t, "", "run", "--world", "local", "--secrets-key-file", keyFile, prog)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (an empty key file must be refused, stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "is empty") {
		t.Errorf("stderr = %q, want the empty key-file refusal", stderr)
	}
}

// TestServeUnlockKeyFileResolvesSecrets pins the serve unlock end to end: the
// right key file builds the runtime, and the route door — running through the
// SAME gym loadServe built — resolves `secrets.student_key` from the REAL
// store, riding out as the belt's `secret(student_key)` redaction.
func TestServeUnlockKeyFileResolvesSecrets(t *testing.T) {
	path := writeSecretsRepoProgram(t, "serve_unlock.belay", secretsServeProgram, "--listen")
	repoRoot := repoRootFor(path)
	provisionStore(t, repoRoot, "pw one", map[string]string{
		"student_key": hushMarker,
		"other_key":   "also-" + hushMarker,
	})
	keyFile := writeKeyFile(t, repoRoot, "pw one", 0o600)

	var progOut, loadErr bytes.Buffer
	rt, code := loadServe(oneSourceFile(path), path, serveConfig{
		seed:           1,
		fuel:           interp.DefaultFuel,
		world:          "local",
		secretsKeyFile: keyFile,
	}, &progOut, &loadErr)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, loadErr.String())
	}
	t.Cleanup(rt.close)

	in := interp.New(rt.prog, rt.gym, rt.opts)
	v, rerr := in.RunRouteAuth("GET", "/key", map[string]string{}, nil)
	if rerr != nil {
		t.Fatalf("route run: %v", rerr)
	}
	if got := interp.Render(v); got != "secret(student_key)" {
		t.Errorf("route return rendered %q, want secret(student_key)", got)
	}
	if strings.Contains(interp.Render(v)+progOut.String(), hushMarker) {
		t.Error("the serve boundary leaked the provisioned marker value")
	}
}

// TestServeUnlockWrongPassphraseRefused pins the serve refusal: a key file
// holding the wrong passphrase refuses the WHOLE serve at loadServe time —
// exit 1, no runtime, the first thing the operator sees.
func TestServeUnlockWrongPassphraseRefused(t *testing.T) {
	path := writeSecretsRepoProgram(t, "serve_wrongpw.belay", secretsServeProgram, "--listen")
	repoRoot := repoRootFor(path)
	provisionStore(t, repoRoot, "pw one", map[string]string{
		"student_key": hushMarker,
		"other_key":   "also-" + hushMarker,
	})
	keyFile := writeKeyFile(t, repoRoot, "not-the-passphrase", 0o600)

	var progOut, loadErr bytes.Buffer
	rt, code := loadServe(oneSourceFile(path), path, serveConfig{
		seed:           1,
		fuel:           interp.DefaultFuel,
		world:          "local",
		secretsKeyFile: keyFile,
	}, &progOut, &loadErr)
	if rt != nil {
		t.Cleanup(rt.close)
		t.Fatal("loadServe built a runtime over a wrong passphrase; the serve must refuse")
	}
	if code != 1 {
		t.Errorf("loadServe code = %d, want 1 (stderr %q)", code, loadErr.String())
	}
	if !strings.Contains(loadErr.String(), "unlocking .belay-secrets") ||
		!strings.Contains(loadErr.String(), "wrong passphrase") {
		t.Errorf("stderr = %q, want the loud unlock refusal", loadErr.String())
	}
}

// TestServeUnlockNoStoreRouteDoorRefuses pins serve's fail-closed shape: with
// no store on disk the runtime still BUILDS (a serve operator needs the load
// to succeed to see the banner and repair), but the nil handle is what the
// gyms carry — the route door refuses the run with E_SECRET_MISSING naming
// the human repair, never a scripted fake credential.
func TestServeUnlockNoStoreRouteDoorRefuses(t *testing.T) {
	path := writeSecretsRepoProgram(t, "serve_nostore.belay", secretsServeProgram, "--listen")

	var progOut, loadErr bytes.Buffer
	rt, code := loadServe(oneSourceFile(path), path, serveConfig{
		seed:  1,
		fuel:  interp.DefaultFuel,
		world: "local",
	}, &progOut, &loadErr)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (the no-store case fails closed at the door, not at load; stderr %q)", code, loadErr.String())
	}
	t.Cleanup(rt.close)

	in := interp.New(rt.prog, rt.gym, rt.opts)
	_, rerr := in.RunRouteAuth("GET", "/key", map[string]string{}, nil)
	if rerr == nil {
		t.Fatal("route run = nil, want the fail-closed E_SECRET_MISSING refusal")
	}
	if rerr.Code != belayerr.ESecretMissing {
		t.Errorf("door code = %s, want E_SECRET_MISSING", rerr.Code)
	}
	if !strings.Contains(rerr.Msg, "student_key") {
		t.Errorf("message = %q, want it to name the declared secret", rerr.Msg)
	}
	hinted := false
	for _, h := range rerr.Hints {
		if strings.Contains(h, "belay secrets set student_key") {
			hinted = true
		}
	}
	if !hinted {
		t.Errorf("hints %v, want the `belay secrets set student_key` repair hint", rerr.Hints)
	}
}
