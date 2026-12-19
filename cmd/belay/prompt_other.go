//go:build !linux && !darwin

package main

// The honest fallback (SE-2a): interactive secret entry with echo disabled
// needs the termios ioctl pair, which golang.org/x/sys@v0.49.0 exposes on
// Linux (TCGETS/TCSETS) and darwin (TIOCGETA/TIOCSETA). The remaining
// platforms — windows chief among them — have no /dev/tty to open and no
// portable echo-off mechanism, so rather than pretend (a secrets CLI that
// echoes values to the screen is worse than none) they refuse loudly.
// Provision the store on a Linux or darwin host, or wire an alternative
// prompt into promptSecret.

import "errors"

// errNoInteractive is the refusal every prompt on a platform without the
// echo-off tty mechanism returns.
var errNoInteractive = errors.New("interactive secret entry is unsupported on this platform (the echo-off /dev/tty mechanism is Linux and darwin only); provision the store on a Linux or darwin host")

// promptSecretTTY is the tty door's name on the platforms that have no tty
// prompt: it refuses. It never reads stdin, because a piped program input
// must not be able to become a passphrase or a credential. Keeping the
// promptSecretTTY name here is what lets secrets_cli.go resolve the human
// path with one symbol on every platform — the refusal is loud, not silent.
func promptSecretTTY(prompt string) (string, error) {
	return "", errNoInteractive
}
