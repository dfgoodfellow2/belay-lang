package main

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/belay-lang/belay/secretsstore"
)

// The CLI tests run in plain temp dirs with no .belay-policy/.belay-audit/
// .git marker: the documented cwd fallback in secretsstore.resolveDir is
// what makes `belay secrets` work (and testable) outside a repo. t.Chdir
// scopes every call to the temp dir; the store lands there, never in this
// repository.

// swapPrompt replaces the interactive prompt with canned answers and
// restores it at test end. No test ever reads a terminal.
func swapPrompt(t *testing.T, answers ...string) {
	t.Helper()
	old := promptSecret
	i := 0
	promptSecret = func(string) (string, error) {
		if i >= len(answers) {
			return "", errors.New("no more canned prompt answers")
		}
		a := answers[i]
		i++
		return a, nil
	}
	t.Cleanup(func() { promptSecret = old })
}

// capture redirects the CLI's streams to strings for the duration of f.
func capture(t *testing.T) (stdout, stderr *strings.Builder) {
	t.Helper()
	return &strings.Builder{}, &strings.Builder{}
}

// TestSecretsCLIRoundTrip: init (twice-passphrase) → set → list → get,
// entirely through runSecrets, in a plain temp dir.
func TestSecretsCLIRoundTrip(t *testing.T) {
	workDir := t.TempDir()
	t.Chdir(workDir)
	swapPrompt(t, "pw one", "pw one") // init's twice-passphrase
	var stdout, stderr strings.Builder
	if code := runSecrets([]string{"init"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("init exit = %d, stderr: %s", code, stderr.String())
	}
	if _, err := os.Stat(".belay-secrets"); err != nil {
		t.Fatalf("store file not created in cwd (the fallback): %v", err)
	}

	// Mismatched twice-passphrase: nothing is created.
	t.Chdir(t.TempDir())
	swapPrompt(t, "pw one", "pw TWO")
	stdout, stderr = strings.Builder{}, strings.Builder{}
	if code := runSecrets([]string{"init"}, nil, &stdout, &stderr); code == 0 {
		t.Fatal("mismatched init passphrases must exit nonzero")
	}
	if !strings.Contains(stderr.String(), "do not match") {
		t.Fatalf("mismatch message missing: %q", stderr.String())
	}
	if _, err := os.Stat(".belay-secrets"); !os.IsNotExist(err) {
		t.Fatal("a failed init must not leave a store file behind")
	}

	// set + list + get against the working store: back to the directory the
	// working store was initialized in (the cwd is the store root by the
	// documented no-marker fallback).
	t.Chdir(workDir)

	// set + list + get against the working store.
	swapPrompt(t, "pw one", "value-12345")
	stdout, stderr = strings.Builder{}, strings.Builder{}
	if code := runSecrets([]string{"set", "api-key"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("set exit = %d, stderr: %s", code, stderr.String())
	}

	swapPrompt(t, "pw one")
	stdout, stderr = strings.Builder{}, strings.Builder{}
	if code := runSecrets([]string{"list"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("list exit = %d, stderr: %s", code, stderr.String())
	}
	if got := stdout.String(); got != "api-key\n" {
		t.Fatalf("list output = %q, want %q", got, "api-key\n")
	}

	// get prompts for the passphrase only — the value is never requested via
	// the prompt and never echoed to stderr.
	swapPrompt(t, "pw one")
	stdout, stderr = strings.Builder{}, strings.Builder{}
	if code := runSecrets([]string{"get", "api-key"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("get exit = %d, stderr: %s", code, stderr.String())
	}
	if got := stdout.String(); got != "value-12345\n" {
		t.Fatalf("get output = %q, want %q", got, "value-12345\n")
	}
	if strings.Contains(stderr.String(), "value-12345") {
		t.Fatal("the value leaked to stderr; the prompt stream must stay clean")
	}
}

// TestSecretsCLIDuplicateAndForce: the CLI forwards the overwrite discipline.
func TestSecretsCLIDuplicateAndForce(t *testing.T) {
	t.Chdir(t.TempDir())
	swapPrompt(t, "pw", "pw")
	var stdout, stderr strings.Builder
	if code := runSecrets([]string{"init"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("init exit = %d, stderr: %s", code, stderr.String())
	}

	swapPrompt(t, "pw", "first")
	if code := runSecrets([]string{"set", "api-key"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("set exit = %d, stderr: %s", code, stderr.String())
	}

	// Duplicate without --force: refused, original survives.
	swapPrompt(t, "pw", "second")
	if code := runSecrets([]string{"set", "api-key"}, nil, &stdout, &stderr); code == 0 {
		t.Fatal("duplicate set without --force must exit nonzero")
	}

	// With --force: overwritten.
	swapPrompt(t, "pw", "second")
	if code := runSecrets([]string{"set", "--force", "api-key"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("forced set exit = %d, stderr: %s", code, stderr.String())
	}
	swapPrompt(t, "pw")
	stdout = strings.Builder{}
	if code := runSecrets([]string{"get", "api-key"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("get exit = %d, stderr: %s", code, stderr.String())
	}
	if got := stdout.String(); got != "second\n" {
		t.Fatalf("get after force = %q, want %q", got, "second\n")
	}
}

// TestSecretsCLIGenerateDisplayedOnce: the generated credential goes to
// stdout exactly once, and the store holds it.
func TestSecretsCLIGenerateDisplayedOnce(t *testing.T) {
	t.Chdir(t.TempDir())
	swapPrompt(t, "pw", "pw")
	var stdout, stderr strings.Builder
	if code := runSecrets([]string{"init"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("init exit = %d, stderr: %s", code, stderr.String())
	}

	swapPrompt(t, "pw")
	stdout, stderr = strings.Builder{}, strings.Builder{}
	if code := runSecrets([]string{"generate", "token"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("generate exit = %d, stderr: %s", code, stderr.String())
	}
	lines := strings.Split(strings.TrimRight(stdout.String(), "\n"), "\n")
	if len(lines) != 1 || len(lines[0]) != 64 {
		t.Fatalf("generate stdout = %q; the value must be one 64-hex-char line", stdout.String())
	}
	gen1 := lines[0]

	// Refusal without --force, then force.
	swapPrompt(t, "pw")
	if code := runSecrets([]string{"generate", "token"}, nil, &stdout, &stderr); code == 0 {
		t.Fatal("duplicate generate without --force must exit nonzero")
	}
	swapPrompt(t, "pw")
	stdout = strings.Builder{}
	if code := runSecrets([]string{"generate", "--force", "token"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("forced generate exit = %d, stderr: %s", code, stderr.String())
	}
	gen2 := strings.TrimRight(stdout.String(), "\n")
	if gen2 == gen1 {
		t.Fatal("forced regeneration produced the same value; generation must be non-deterministic")
	}

	// The store holds the latest generated value.
	swapPrompt(t, "pw")
	stdout = strings.Builder{}
	if code := runSecrets([]string{"get", "token"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("get exit = %d, stderr: %s", code, stderr.String())
	}
	if got := stdout.String(); got != gen2+"\n" {
		t.Fatalf("get = %q, want the forced generation %q", got, gen2)
	}
}

// TestSecretsCLIErrors: unknown subcommand, missing store, wrong passphrase,
// and a missing name all exit nonzero with a repairable message.
func TestSecretsCLIErrors(t *testing.T) {
	// Unknown subcommand.
	stdout, stderr := strings.Builder{}, strings.Builder{}
	if code := runSecrets([]string{"frobnicate"}, nil, &stdout, &stderr); code != 2 {
		t.Fatalf("unknown subcommand exit = %d, want 2", code)
	}

	// No store at all.
	t.Chdir(t.TempDir())
	swapPrompt(t, "pw")
	stdout, stderr = strings.Builder{}, strings.Builder{}
	if code := runSecrets([]string{"get", "api-key"}, nil, &stdout, &stderr); code != 1 {
		t.Fatalf("get with no store exit = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), secretsstore.ErrNoStore.Error()) {
		t.Fatalf("no-store message missing: %q", stderr.String())
	}

	// Store exists; wrong passphrase on get is a loud refusal.
	swapPrompt(t, "pw", "pw")
	if code := runSecrets([]string{"init"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("init exit = %d, stderr: %s", code, stderr.String())
	}
	swapPrompt(t, "WRONG")
	stdout, stderr = strings.Builder{}, strings.Builder{}
	if code := runSecrets([]string{"get", "api-key"}, nil, &stdout, &stderr); code != 1 {
		t.Fatalf("get with wrong passphrase exit = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "wrong passphrase") {
		t.Fatalf("wrong-passphrase message missing: %q", stderr.String())
	}

	// Missing name names the repair.
	swapPrompt(t, "pw")
	stdout, stderr = strings.Builder{}, strings.Builder{}
	if code := runSecrets([]string{"get", "nope"}, nil, &stdout, &stderr); code != 1 {
		t.Fatalf("get missing name exit = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "belay secrets list") {
		t.Fatalf("repair hint missing: %q", stderr.String())
	}
}

// TestSecretsCLIHelpIsHumanOnly: the help text says the store is the
// human's and agents must never invoke secrets commands.
func TestSecretsCLIHelpIsHumanOnly(t *testing.T) {
	stdout, stderr := strings.Builder{}, strings.Builder{}
	if code := runSecrets([]string{"help"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("help exit = %d", code)
	}
	for _, want := range []string{
		"The store is the human's; agents must never invoke",
		"init",
		"set",
		"list",
		"get",
		"generate",
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("help text missing %q in:\n%s", want, stdout.String())
		}
	}
}

// TestSecretsStoreInstallsAsSecretStore: the compile-time seam is also
// exercised at runtime — an opened store provisions a run's lookups.
func TestSecretsStoreInstallsAsSecretStore(t *testing.T) {
	t.Chdir(t.TempDir())
	swapPrompt(t, "pw", "pw")
	var stdout, stderr strings.Builder
	if code := runSecrets([]string{"init"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("init exit = %d, stderr: %s", code, stderr.String())
	}
	swapPrompt(t, "pw", "the-credential")
	if code := runSecrets([]string{"set", "api-key"}, nil, &stdout, &stderr); code != 0 {
		t.Fatalf("set exit = %d, stderr: %s", code, stderr.String())
	}
	swapPrompt(t, "pw")
	h, err := secretsstore.Open("", "pw")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer h.Close()
	// The Handle satisfies the seam the harness provisions through; a
	// deployment installs it with Gym.SetSecrets.
	var store interface {
		Lookup(name string) (string, bool)
	} = h
	got, ok := store.Lookup("api-key")
	if !ok || got != "the-credential" {
		t.Fatalf("Lookup through the seam = (%q, %v)", got, ok)
	}
}
