//go:build linux

package main

// The interactive secret-entry mechanism (SE-2a): a /dev/tty read with
// terminal echo disabled, so the value prompt is never echoed and never
// reads from stdin (piped program input must not be able to become a
// passphrase or a credential value).
//
// This is a //go:build linux file, not a unix file, deliberately:
// golang.org/x/sys@v0.49.0 defines TCGETS/TCSETS (and the
// IoctlGetTermios/IoctlSetTermios wrappers against them) only on Linux; a
// unix-tagged file would not compile on darwin/BSD.

import (
	"bufio"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// promptSecretTTY reads one line from the controlling terminal with echo
// off. The prompt is written to the tty, not to stdout, so a redirected
// stdout stays clean — that matters for `secrets get`, whose stdout must be
// only the value.
func promptSecretTTY(prompt string) (string, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", fmt.Errorf("no controlling terminal for interactive secret entry: %w", err)
	}
	defer tty.Close()

	fd := int(tty.Fd())
	old, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return "", fmt.Errorf("interactive secret entry: %w", err)
	}
	noecho := *old
	noecho.Lflag &^= unix.ECHO
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &noecho); err != nil {
		return "", fmt.Errorf("interactive secret entry: %w", err)
	}
	defer func() {
		// Restore the original termios even when the read path fails: a CLI
		// that leaves the terminal echo-off is its own denial of service.
		_ = unix.IoctlSetTermios(fd, unix.TCSETS, old)
	}()

	if _, err := tty.WriteString(prompt); err != nil {
		return "", fmt.Errorf("interactive secret entry: %w", err)
	}

	// Read one byte at a time: no buffering to flush, and the trailing
	// newline is consumed where it is typed.
	reader := bufio.NewReader(tty)
	var line []byte
	one := make([]byte, 1)
	for {
		n, err := reader.Read(one)
		if n > 0 {
			if one[0] == '\n' {
				break
			}
			if one[0] != '\r' {
				line = append(line, one[0])
			}
		}
		if err != nil {
			if len(line) == 0 {
				return "", fmt.Errorf("interactive secret entry: %w", err)
			}
			break // EOF after typed bytes: accept the line
		}
	}

	// The newline belongs to the terminal, not the value; print it after the
	// echo is restored so the next shell line starts fresh.
	fmt.Fprintln(tty)
	return string(line), nil
}
