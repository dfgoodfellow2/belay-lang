//go:build !linux && !windows

package interp

// fsreal_other.go is the degraded unix shim for the fs.list directory gate
// (the darwin/BSD half of M32: the race-proof gate is openat2 with
// RESOLVE_IN_ROOT, a Linux kernel feature that does not exist here). The
// tier keeps the M28b user-space checks: openConfined re-runs the
// node-kind policy on the resolved path, and the open surfaces an
// unreadable root as a loud error instead of a silently empty walk.
//
// There is no O_DIRECTORY here — the flag is not defined by every non-Linux
// syscall package — so the gate leans on openConfined's kind check plus the
// caller's os.Stat IsDir test. What is lost is only the race-proof
// resolution this tier never had; that loss is documented, not hidden.

import "syscall"

// confineDirForWalk is the non-Linux unix gate: the same confined open and
// immediate close as the Linux half, minus the O_DIRECTORY enforcement.
func confineDirForWalk(root, dir string) error {
	dfd, err := openConfined(root, dir, syscall.O_RDONLY, 0, true)
	if err != nil {
		return err
	}
	syscall.Close(dfd)
	return nil
}
