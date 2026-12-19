// secrets_cli.go is the human's door to the local secret store (SE-2a): init,
// set, list, get, generate. The store is the human's; agents must never
// invoke `secrets` commands — the human provisions credentials, the program
// consumes them through the interp.SecretStore seam, and nothing in the
// toolchain ever prints a value twice (generated values are displayed once,
// stored ciphertext-only).
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/secretsstore"
)

// secretsUsage is the human-only help text.
const secretsUsage = `belay secrets — the human's local secret store (SE-2a)

Usage:
  belay secrets init
        create ` + "`.belay-secrets`" + ` at the project root (the nearest ancestor with a
        .belay-policy, .belay-audit, or .git marker, else the current
        directory). Prompts twice for a passphrase; the passphrase is the
        root of the chain of trust — there is no recovery.
  belay secrets set [--force] NAME
        prompt for the value (never echoed) and seal it into the store.
        An existing NAME is refused without --force.
  belay secrets list
        print the stored names, one per line. No passphrase needed: names
        are stored in the clear by design, values are not.
  belay secrets get NAME
        open the store, print the value for NAME once. Wrong passphrase is
        a loud refusal, never garbage.
  belay secrets generate [--force] NAME
        generate a 32-byte crypto/rand credential (hex), seal it, and print
        it exactly once. For credentials no human ever types.

The store is the human's; agents must never invoke ` + "`secrets`" + ` commands.
Everything is XChaCha20-Poly1305-sealed at rest under an Argon2id
passphrase key (authcore's pinned profile); only values are sealed.
`

// promptSecret is the interactive entry point, swappable for tests. The
// platform-specific implementation lives in prompt_linux.go and
// prompt_darwin.go (echo disabled via /dev/tty termios — Linux's TCGETS/
// TCSETS, darwin's TIOCGETA/TIOCSETA) and prompt_other.go (an honest
// refusal on the platforms with no echo-off tty, windows chief among
// them); tests replace it so no test ever reads a terminal.
var promptSecret = promptSecretTTY

// Compile-time assertion: the opened store installs directly as a run's
// secret provisioning seam. Importing interp here is safe — interp does not
// import this package, and the store package does not import interp.
var _ interp.SecretStore = (*secretsstore.Handle)(nil)

// runSecrets dispatches the `belay secrets` door.
func runSecrets(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, secretsUsage)
		return 2
	}
	switch args[0] {
	case "init":
		return runSecretsInit(args[1:], stdout, stderr)
	case "set":
		return runSecretsSet(args[1:], stdout, stderr)
	case "list":
		return runSecretsList(args[1:], stdout, stderr)
	case "get":
		return runSecretsGet(args[1:], stdin, stdout, stderr)
	case "generate":
		return runSecretsGenerate(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, secretsUsage)
		return 0
	default:
		fmt.Fprintf(stderr, "belay secrets: unknown subcommand %q\n\n", args[0])
		fmt.Fprint(stderr, secretsUsage)
		return 2
	}
}

// fail reports a secrets error to stderr and maps it to an exit code. All
// secrets failures are operator errors (usage, refusals, wrong passphrase),
// not program errors: exit 1, never 2/3/4.
func fail(stderr io.Writer, err error) int {
	if errors.Is(err, secretsstore.ErrNoStore) {
		fmt.Fprintf(stderr, "belay secrets: %v\n", err)
		return 1
	}
	fmt.Fprintf(stderr, "belay secrets: %v\n", err)
	return 1
}

// runSecretsInit creates the store: twice-passphrase confirmation, so a
// typo at creation never locks a credential set behind an unknown key.
func runSecretsInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("secrets init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "belay secrets init: takes no arguments")
		return 2
	}

	pass, err := promptSecret("New passphrase: ")
	if err != nil {
		fmt.Fprintf(stderr, "belay secrets: %v\n", err)
		return 1
	}
	again, err := promptSecret("Confirm passphrase: ")
	if err != nil {
		fmt.Fprintf(stderr, "belay secrets: %v\n", err)
		return 1
	}
	if pass != again {
		fmt.Fprintln(stderr, "belay secrets: passphrases do not match; nothing was created")
		return 1
	}

	if err := secretsstore.Init("", pass); err != nil {
		return fail(stderr, err)
	}
	root, err := secretsstore.StoreRoot("")
	if err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "secrets store created at %s\n", root)
	return 0
}

// runSecretsSet prompts for the value (never echoed) and seals it.
func runSecretsSet(args []string, stdout, stderr io.Writer) int {
	force := flag.NewFlagSet("secrets set", flag.ContinueOnError)
	setForce := force.Bool("force", false, "overwrite an existing NAME")
	force.SetOutput(stderr)
	if err := force.Parse(args); err != nil {
		return 2
	}
	if force.NArg() != 1 {
		fmt.Fprintln(stderr, "belay secrets set: usage: belay secrets set [--force] NAME")
		return 2
	}
	name := force.Arg(0)
	if strings.ContainsAny(name, "\n\r") || name == "" {
		fmt.Fprintln(stderr, "belay secrets set: NAME must be non-empty and contain no newlines")
		return 2
	}

	pass, err := promptSecret("Passphrase: ")
	if err != nil {
		fmt.Fprintf(stderr, "belay secrets: %v\n", err)
		return 1
	}
	value, err := promptSecret("Value for " + name + ": ")
	if err != nil {
		fmt.Fprintf(stderr, "belay secrets: %v\n", err)
		return 1
	}

	if err := secretsstore.Set("", pass, name, value, *setForce); err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "sealed %s\n", name)
	return 0
}

// runSecretsList prints names only — no passphrase is ever requested, so a
// human can name the repair for E_SECRET_MISSING without giving a
// passphrase to a script.
func runSecretsList(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "belay secrets list: takes no arguments")
		return 2
	}
	names, err := secretsstore.List("")
	if err != nil {
		return fail(stderr, err)
	}
	if len(names) == 0 {
		fmt.Fprintln(stdout, "(no secrets stored)")
		return 0
	}
	for _, name := range names {
		fmt.Fprintln(stdout, name)
	}
	return 0
}

// runSecretsGet opens the store and prints the value once. The value goes
// to stdout and is never repeated, never logged, never echoed back in a
// confirmation.
func runSecretsGet(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "belay secrets get: usage: belay secrets get NAME")
		return 2
	}
	name := args[0]
	pass, err := promptSecret("Passphrase: ")
	if err != nil {
		fmt.Fprintf(stderr, "belay secrets: %v\n", err)
		return 1
	}
	h, err := secretsstore.Open("", pass)
	if err != nil {
		return fail(stderr, err)
	}
	defer h.Close()
	value, ok := h.Lookup(name)
	if !ok {
		fmt.Fprintf(stderr, "belay secrets: no secret named %s (see `belay secrets list`)\n", name)
		return 1
	}
	fmt.Fprintln(stdout, value)
	return 0
}

// runSecretsGenerate provisions a generated credential and displays it
// exactly once — after this printing, the value exists only sealed on disk
// wherever the human pasted it.
func runSecretsGenerate(args []string, stdout, stderr io.Writer) int {
	gen := flag.NewFlagSet("secrets generate", flag.ContinueOnError)
	genForce := gen.Bool("force", false, "overwrite an existing NAME")
	gen.SetOutput(stderr)
	if err := gen.Parse(args); err != nil {
		return 2
	}
	if gen.NArg() != 1 {
		fmt.Fprintln(stderr, "belay secrets generate: usage: belay secrets generate [--force] NAME")
		return 2
	}
	name := gen.Arg(0)
	if name == "" || strings.ContainsAny(name, "\n\r") {
		fmt.Fprintln(stderr, "belay secrets generate: NAME must be non-empty and contain no newlines")
		return 2
	}

	pass, err := promptSecret("Passphrase: ")
	if err != nil {
		fmt.Fprintf(stderr, "belay secrets: %v\n", err)
		return 1
	}
	value, err := secretsstore.Generate("", pass, name, *genForce)
	if err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stderr, "displayed once — store it now; it will not be shown again:\n")
	fmt.Fprintln(stdout, value)
	return 0
}
