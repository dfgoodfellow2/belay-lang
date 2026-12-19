//go:build !linux

package main

// The honest fallback (SE-2a): interactive secret entry with echo disabled
// needs TCGETS/TCSETS, and golang.org/x/sys@v0.49.0 exposes those (and the
// IoctlGetTermios/IoctlSetTermios wrappers) only on Linux. Rather than
// pretend on darwin/BSD — a secrets CLI that echoes values to the screen is
// worse than none — non-Linux platforms refuse loudly. Provision the store
// on a Linux host, or wire an alternative prompt into promptSecret.

import "errors"

// errNoInteractive is the refusal every prompt on a non-Linux host returns.
var errNoInteractive = errors.New("interactive secret entry is unsupported on this platform (the echo-off /dev/tty mechanism is Linux-only); provision the store on a Linux host")

// promptSecretFallback refuses; it never reads stdin, because a piped
// program input must not be able to become a passphrase or a credential.
func promptSecretFallback(prompt string) (string, error) {
	return "", errNoInteractive
}
