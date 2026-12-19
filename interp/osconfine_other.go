//go:build !linux && !windows

package interp

// M32: the OS confinement mechanisms are Linux kernel features. On the other
// unix platforms the real-fs tier keeps the M28b user-space checks and the
// foreign tier is cwd-only; both report the degraded tier honestly. The
// functions here keep the interpreter buildable and keep the fallbacks
// explicit. windows has its own file (osconfine_windows.go) because its
// syscall surface differs — syscall.Open returns a Handle, not an int fd —
// and it fails closed instead of degrading.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

type fileKind int

const (
	fileKindOther fileKind = iota
	fileKindRegular
	fileKindDir
	fileKindFIFO
	fileKindSocket
	fileKindDevice
)

var errLandlockUnavailable = errors.New("landlock is unavailable on this platform")

func landlockAvailable() bool { return false }

func landlockRestrict(scratch, exe string, extraRoots ...string) error {
	return errLandlockUnavailable
}

func openat2Supported() bool { return false }

func kindOfFileMode(m os.FileMode) fileKind {
	switch {
	case m.IsRegular():
		return fileKindRegular
	case m.IsDir():
		return fileKindDir
	case m&os.ModeNamedPipe != 0:
		return fileKindFIFO
	case m&os.ModeSocket != 0:
		return fileKindSocket
	case m&os.ModeDevice != 0:
		return fileKindDevice
	}
	return fileKindOther
}

func rejectKind(kind fileKind, allowDir bool) error {
	switch kind {
	case fileKindRegular:
		return nil
	case fileKindDir:
		if allowDir {
			return nil
		}
		return denyConfined("a directory cannot be read as a file")
	case fileKindFIFO:
		return denyConfined("a FIFO cannot be confined (a read may block forever outside the fuel budget)")
	case fileKindSocket:
		return denyConfined("a socket cannot be confined")
	case fileKindDevice:
		return denyConfined("a device node cannot be confined")
	default:
		return denyConfined("a non-regular node cannot be confined")
	}
}

// openConfined is the degraded, path-check-only open: the M28b EvalSymlinks
// checks already ran, and the special-node policy is still enforced. Device
// and hard-link checks are unavailable without fstat's Unix fields here.
func openConfined(root, hostPath string, flags int, mode uint32, allowDir bool) (int, error) {
	rel, err := filepath.Rel(root, hostPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return -1, errFSConfined
	}
	if rel == "." && !allowDir {
		return -1, errFSConfined
	}
	if info, lerr := os.Lstat(hostPath); lerr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			if tgt, terr := os.Stat(hostPath); terr == nil {
				if kerr := rejectKind(kindOfFileMode(tgt.Mode()), allowDir); kerr != nil {
					return -1, kerr
				}
			}
		} else if kerr := rejectKind(kindOfFileMode(info.Mode()), allowDir); kerr != nil {
			return -1, kerr
		}
	} else if !errors.Is(lerr, os.ErrNotExist) {
		return -1, lerr
	}
	fd, oerr := syscall.Open(hostPath, flags|syscall.O_CLOEXEC|syscall.O_NONBLOCK, mode)
	if oerr != nil {
		return -1, oerr
	}
	return fd, nil
}

func removeConfined(root, hostPath string) error {
	rel, err := filepath.Rel(root, hostPath)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return errFSConfined
	}
	return os.Remove(hostPath)
}
