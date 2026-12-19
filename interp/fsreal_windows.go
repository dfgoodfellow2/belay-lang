//go:build windows

package interp

// fsreal_windows.go is the honest windows shim for the fs.list directory
// gate. windows offers nothing that proves the confinement the fs-real gate
// promises — no openat2-style race-proof resolution, no fstat hard-link
// policy (the unix Stat_t fields are absent), and syscall.Open returns a
// Handle rather than an int fd — so rather than pretend, the whole
// OS-layer seam fails closed: openConfined refuses (osconfine_windows.go)
// and the caller turns the refusal into a loud diagnostic.

import "syscall"

func confineDirForWalk(root, dir string) error {
	_, err := openConfined(root, dir, syscall.O_RDONLY, 0, true)
	return err
}
