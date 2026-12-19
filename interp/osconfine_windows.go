//go:build windows

package interp

// M32 (windows): the OS confinement mechanisms — openat2(2) with
// RESOLVE_IN_ROOT, fstat's Unix-only nlink/device fields, Landlock — do not
// exist on this platform, and the syscall surface differs (syscall.Open
// returns a Handle, not an int fd). Pretending the real-fs tier still
// confines would make the `--fs-real` gate a lie here (a hard link shares
// its inode with a name outside the root, and nothing can prove otherwise),
// so every OS-layer seam fails closed with an honest not-supported error;
// the fs verbs map it to a loud diagnostic. The M28b user-space path checks
// (confineRealPath, EvalSymlinks) stay portable and still gate fs.exists.

import "errors"

var errLandlockUnavailable = errors.New("landlock is unavailable on this platform")

func landlockAvailable() bool { return false }

func landlockRestrict(scratch, exe string, extraRoots ...string) error {
	return errLandlockUnavailable
}

func openat2Supported() bool { return false }

// errFSRealUnsupported is the fail-closed refusal every confined OS-layer
// open or remove returns on windows: the platform offers no mechanism that
// proves the declared-root confinement the fs-real gate promises.
var errFSRealUnsupported = errors.New("the real-filesystem tier is not supported on this platform: windows has no OS mechanism (openat2-style race-proof resolution, hard-link detection, Landlock) that proves the declared-root confinement — use the sandbox tier, or run --fs-real on a Linux host")

func openConfined(root, hostPath string, flags int, mode uint32, allowDir bool) (int, error) {
	return -1, errFSRealUnsupported
}

func removeConfined(root, hostPath string) error {
	return errFSRealUnsupported
}
