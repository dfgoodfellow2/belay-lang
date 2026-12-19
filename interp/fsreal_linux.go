//go:build linux

package interp

// fsreal_linux.go is the Linux half of the fs.list directory gate. Before
// filepath.Walk starts, the resolved walk root is opened through the real
// confined open — openat2(2) with RESOLVE_IN_ROOT against the declared root
// (M32) — so a node that was swapped in between the resolution checks and
// the walk is classified by the kernel, not by user space, and a
// not-a-directory or special node fails closed before any traversal.
//
// This is the one fsreal.go statement pair that cannot be shared: the
// syscall.O_DIRECTORY flag is not defined by every GOOS's syscall package,
// and the raw fd close is platform-shaped (syscall.Close takes an int fd on
// Linux, a syscall.Handle on windows). The shims are fsreal_other.go
// (degraded unix tier) and fsreal_windows.go (honest refusal).

import "syscall"

// confineDirForWalk opens the resolved walk root through the confined open
// and closes it immediately; the walk itself re-traverses through the os
// package. An errFSConfined cause maps to E_FS_CONFINE at the call site,
// everything else to an E_RUNTIME diagnostic.
func confineDirForWalk(root, dir string) error {
	dfd, err := openConfined(root, dir, syscall.O_RDONLY|syscall.O_DIRECTORY, 0, true)
	if err != nil {
		return err
	}
	syscall.Close(dfd)
	return nil
}
