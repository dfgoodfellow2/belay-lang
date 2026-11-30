//go:build linux

package interp

// M32: OS-level confinement primitives for the Linux interpreter. Two kernel
// mechanisms live here, both reached through raw syscalls so the interpreter
// adds no dependency for OS confinement:
//
//   - Landlock (Linux 5.13+): the sandboxed foreign tier's filesystem sandbox.
//     The parent starts a dedicated exec shim (this binary with a hidden
//     argument), the shim self-restricts with a ruleset that grants the scratch
//     directory read/write and the foreign binary plus the system runtime
//     read/execute, and only then execs the foreign. Landlock restrictions are
//     irreversible and thread-scoped, so the parent must NOT restrict itself;
//     the shim exists exactly so confinement applies to the child only. This is
//     the one deliberate deviation from "the parent self-restricts": a
//     long-lived interpreter that confined itself would lose its own host I/O
//     for the rest of the run.
//
//   - openat2(2) with RESOLVE_IN_ROOT (Linux 5.6+): the real-fs tier's
//     structural path resolution. Every open is resolved relative to a declared
//     root dirfd, so `..` is clamped, absolute symlinks are reinterpreted
//     inside the root, and magic links are refused. The user-space
//     confineRealPath checks stay first for diagnostics; openat2 is the layer
//     that closes resolution races. Post-open fstat adds the two things path
//     resolution cannot see: special nodes (FIFO/socket/device) and hard links
//     (a file with st_nlink > 1 cannot be proven in-root).
//
// Kernel gaps degrade honestly. An old kernel (no Landlock, no openat2, or an
// architecture whose syscall numbers this file does not pin) keeps the
// documented fallbacks and the preamble names the tier.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// Linux open flags Go's syscall package does not export on every release.
const (
	oPath = 0x200000 // O_PATH
	// atFDCWD is the openat2 probe's cwd sentinel.
	atFDCWD = -100
	// prSetNoNewPrivs is PR_SET_NO_NEW_PRIVS, required by landlock_restrict_self.
	prSetNoNewPrivs = 38
)

// Landlock access rights (include/uapi/linux/landlock.h).
const (
	llAccessExecute    = 1 << 0
	llAccessWriteFile  = 1 << 1
	llAccessReadFile   = 1 << 2
	llAccessReadDir    = 1 << 3
	llAccessRemoveDir  = 1 << 4
	llAccessRemoveFile = 1 << 5
	llAccessMakeChar   = 1 << 6
	llAccessMakeDir    = 1 << 7
	llAccessMakeReg    = 1 << 8
	llAccessMakeSock   = 1 << 9
	llAccessMakeFIFO   = 1 << 10
	llAccessMakeBlock  = 1 << 11
	llAccessMakeSym    = 1 << 12
	llAccessRefer      = 1 << 13 // ABI 2
	llAccessTruncate   = 1 << 14 // ABI 3
)

// Landlock syscall ABI constants.
const (
	llCreateRulesetVersion = 1
	llRulePathBeneath      = 1
)

// openat2 resolve flags (include/uapi/linux/openat2.h).
const (
	resolveNoMagiclinks = 0x02
	resolveInRoot       = 0x10
)

// confineSyscallNums pins the syscall numbers for the architectures whose
// numbering this file can assert. mips/alpha/ia64/parisc use a different table;
// on those the mechanisms report unavailable and the fallbacks apply.
func confineSyscallNums() (openat2, llCreate, llAdd, llRestrict uintptr, ok bool) {
	switch runtime.GOARCH {
	case "amd64", "arm64", "riscv64", "386":
		return 437, 444, 445, 446, true
	}
	return 0, 0, 0, 0, false
}

// openHow is struct open_how (24 bytes).
type openHow struct {
	flags   uint64
	mode    uint64
	resolve uint64
}

// landlockPathBeneathAttr is the packed struct landlock_path_beneath_attr
// (12 bytes). Go pads it to 16; the kernel copies exactly 12, so the wrapper
// passes sizeof=12.
type landlockPathBeneathAttr struct {
	allowedAccess uint64
	parentFD      int32
	_             [4]byte
}

// ---------------------------------------------------------------------------
// openat2
// ---------------------------------------------------------------------------

var openat2State struct {
	once sync.Once
	ok   bool
}

// openat2Supported reports whether this kernel implements openat2 with
// RESOLVE_IN_ROOT. The answer is cached for the process.
func openat2Supported() bool {
	openat2State.once.Do(func() {
		if _, _, _, _, ok := confineSyscallNums(); !ok {
			return
		}
		fd, err := openat2Raw(atFDCWD, ".", oPath|syscall.O_CLOEXEC, 0, resolveInRoot)
		if err == nil {
			syscall.Close(fd)
			openat2State.ok = true
			return
		}
		// ENOSYS is the honest "kernel too old". EPERM usually means seccomp
		// filters the syscall; treating that as unsupported keeps the
		// documented fallback rather than failing every open.
		openat2State.ok = !errors.Is(err, syscall.ENOSYS) && !errors.Is(err, syscall.EPERM)
	})
	return openat2State.ok
}

func openat2Raw(dirfd int, path string, flags int, mode uint32, resolve uint64) (int, error) {
	num, _, _, _, ok := confineSyscallNums()
	if !ok {
		return -1, syscall.ENOSYS
	}
	p, err := syscall.BytePtrFromString(path)
	if err != nil {
		return -1, err
	}
	how := openHow{flags: uint64(flags), mode: uint64(mode), resolve: resolve}
	r1, _, errno := syscall.Syscall6(num,
		uintptr(dirfd),
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&how)),
		unsafe.Sizeof(how),
		0, 0)
	runtime.KeepAlive(p)
	runtime.KeepAlive(&how)
	if errno != 0 {
		return -1, errno
	}
	return int(r1), nil
}

// ---------------------------------------------------------------------------
// Landlock
// ---------------------------------------------------------------------------

var landlockState struct {
	once    sync.Once
	version int
}

func landlockVersion() int {
	landlockState.once.Do(func() {
		_, create, _, _, ok := confineSyscallNums()
		if !ok {
			return
		}
		r1, _, errno := syscall.Syscall(create, 0, 0, llCreateRulesetVersion)
		if errno == 0 {
			landlockState.version = int(r1)
		}
	})
	return landlockState.version
}

// landlockAvailable reports whether this kernel implements Landlock (ABI >= 1).
func landlockAvailable() bool { return landlockVersion() >= 1 }

// errLandlockUnavailable is the honest degradation sentinel for hosts where
// the kernel cannot confine a foreign's filesystem.
var errLandlockUnavailable = errors.New("landlock is unavailable on this kernel")

func landlockHandled(abi int) uint64 {
	handled := uint64(llAccessExecute | llAccessWriteFile | llAccessReadFile |
		llAccessReadDir | llAccessRemoveDir | llAccessRemoveFile |
		llAccessMakeChar | llAccessMakeDir | llAccessMakeReg |
		llAccessMakeSock | llAccessMakeFIFO | llAccessMakeBlock |
		llAccessMakeSym)
	if abi >= 2 {
		handled |= llAccessRefer
	}
	if abi >= 3 {
		handled |= llAccessTruncate
	}
	return handled
}

func landlockCreate(handled uint64) (int, error) {
	_, create, _, _, ok := confineSyscallNums()
	if !ok {
		return -1, syscall.ENOSYS
	}
	attr := handled
	r1, _, errno := syscall.Syscall(create, uintptr(unsafe.Pointer(&attr)), 8, 0)
	runtime.KeepAlive(&attr)
	if errno != 0 {
		return -1, errno
	}
	return int(r1), nil
}

func landlockAddPath(rulesetFD int, path string, access uint64) error {
	_, _, add, _, ok := confineSyscallNums()
	if !ok {
		return syscall.ENOSYS
	}
	fd, err := syscall.Open(path, oPath|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	attr := landlockPathBeneathAttr{allowedAccess: access, parentFD: int32(fd)}
	// The syscall is (ruleset_fd, rule_type, rule_attr, flags): there is no
	// size argument (unlike create_ruleset), and a non-zero flags is EINVAL.
	_, _, errno := syscall.Syscall6(add,
		uintptr(rulesetFD),
		llRulePathBeneath,
		uintptr(unsafe.Pointer(&attr)),
		0, 0, 0)
	runtime.KeepAlive(&attr)
	if errno != 0 {
		return errno
	}
	return nil
}

// confineGrant is one read-only grant the foreign needs to start at all: the
// loader, the shared libraries, and the public TLS trust store. These are
// runtime, not secrets; /etc itself is deliberately NOT granted (that is what
// keeps /etc/hostname unreadable).
type confineGrant struct {
	path   string
	access uint64
}

// Read-only grant masks. READ_DIR is invalid on a non-directory (the kernel
// returns EINVAL from landlock_add_rule), so files and directories are kept
// distinct and landlockRestrict re-checks each node with stat.
const (
	roFile = uint64(llAccessReadFile)
	roDir  = uint64(llAccessReadFile | llAccessReadDir | llAccessExecute)
)

func systemConfinementGrants() []confineGrant {
	return []confineGrant{
		{"/usr", roDir},
		{"/bin", roDir},
		{"/sbin", roDir},
		{"/lib", roDir},
		{"/lib64", roDir},
		{"/lib32", roDir},
		{"/libx32", roDir},
		{"/etc/ld.so.cache", roFile},
		{"/etc/ld.so.conf", roFile},
		{"/etc/ld.so.conf.d", roDir},
		{"/etc/localtime", roFile},
		{"/etc/ssl", roDir},
		{"/etc/ca-certificates", roDir},
		{"/etc/pki", roDir},
		{"/dev/null", llAccessReadFile | llAccessWriteFile},
		{"/dev/urandom", roFile},
		{"/dev/random", roFile},
		{"/dev/zero", roFile},
	}
}

// landlockRestrict applies the foreign-tier ruleset to the CALLING process and
// returns. It is called only from the exec shim (sandbox_exec.go), which
// immediately execs the foreign; the parent interpreter never calls it.
//
// The guarantee: after this returns, the process (and everything it execs) may
// read/write only beneath scratch; read/execute the foreign binary; and
// read/execute the system runtime listed above. Every other path — absolute or
// relative — is denied by the kernel. This includes /etc/hostname and any
// secret under /tmp outside the scratch dir.
func landlockRestrict(scratch, exe string, extraRoots ...string) error {
	abi := landlockVersion()
	if abi < 1 {
		return errLandlockUnavailable
	}
	handled := landlockHandled(abi)
	rulesetFD, err := landlockCreate(handled)
	if err != nil {
		return fmt.Errorf("create ruleset: %w", err)
	}
	defer syscall.Close(rulesetFD)

	if err := landlockAddPath(rulesetFD, scratch, handled); err != nil {
		return fmt.Errorf("grant scratch %s: %w", scratch, err)
	}
	// RUN-3: a persistent data foreign may need one declared directory (the db
	// root) beyond its scratch cwd. The harness passes it explicitly; every
	// other path stays denied. The grant is read/write so SQLite can create the
	// database, journal, and any WAL siblings inside the declared root.
	for _, root := range extraRoots {
		if root == "" {
			continue
		}
		if err := landlockAddPath(rulesetFD, root, handled); err != nil {
			return fmt.Errorf("grant root %s: %w", root, err)
		}
	}
	resolvedExe, rerr := filepath.EvalSymlinks(exe)
	if rerr != nil {
		resolvedExe = exe
	}
	if err := landlockAddPath(rulesetFD, resolvedExe, llAccessExecute|llAccessReadFile); err != nil {
		return fmt.Errorf("grant foreign binary %s: %w", resolvedExe, err)
	}
	for _, g := range systemConfinementGrants() {
		info, serr := os.Stat(g.path)
		if serr != nil {
			continue
		}
		// Pick the mask from the node type so READ_DIR never reaches a file.
		access := g.access
		switch {
		case info.IsDir():
			access = roDir
		case info.Mode().IsRegular():
			access = roFile
		}
		if err := landlockAddPath(rulesetFD, g.path, access); err != nil {
			if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.EACCES) {
				continue
			}
			return fmt.Errorf("grant runtime %s: %w", g.path, err)
		}
	}

	if _, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0); errno != 0 {
		return fmt.Errorf("set no_new_privs: %w", errno)
	}
	_, _, _, restrict, ok := confineSyscallNums()
	if !ok {
		return syscall.ENOSYS
	}
	if _, _, errno := syscall.Syscall(restrict, uintptr(rulesetFD), 0, 0); errno != 0 {
		return fmt.Errorf("landlock_restrict_self: %w", errno)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Real-fs node classification and confined opens
// ---------------------------------------------------------------------------

type fileKind int

const (
	fileKindOther fileKind = iota
	fileKindRegular
	fileKindDir
	fileKindFIFO
	fileKindSocket
	fileKindDevice
)

func classifyMode(mode uint32) fileKind {
	switch mode & syscall.S_IFMT {
	case syscall.S_IFREG:
		return fileKindRegular
	case syscall.S_IFDIR:
		return fileKindDir
	case syscall.S_IFIFO:
		return fileKindFIFO
	case syscall.S_IFSOCK:
		return fileKindSocket
	case syscall.S_IFCHR, syscall.S_IFBLK:
		return fileKindDevice
	}
	return fileKindOther
}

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

func fdStat(fd int) (dev, nlink uint64, kind fileKind, err error) {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return 0, 0, fileKindOther, err
	}
	return uint64(st.Dev), uint64(st.Nlink), classifyMode(st.Mode), nil
}

func pathDevice(path string) (uint64, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Dev), nil
}

// rejectKind is the fail-closed node policy (rule 10). A FIFO can block a read
// forever outside the fuel budget; a socket and a device node act outside the
// filesystem abstraction. None of them can be "confined" by a path check, so
// they are E_FS_CONFINE before any I/O starts.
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

// openConfined opens hostPath, which the caller has already mapped into root,
// through openat2 with RESOLVE_IN_ROOT. Post-open fstat applies the hard-link
// and device policies. The returned fd is O_NONBLOCK so a race that lands on a
// FIFO cannot wedge the call before verification; regular files ignore it.
func openConfined(root, hostPath string, flags int, mode uint32, allowDir bool) (int, error) {
	rel, err := filepath.Rel(root, hostPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return -1, errFSConfined
	}
	if rel == "." && !allowDir {
		return -1, errFSConfined
	}
	rootDev, derr := pathDevice(root)
	if derr != nil {
		return -1, derr
	}
	if openat2Supported() {
		rootFd, oerr := syscall.Open(root, oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
		if oerr != nil {
			return -1, oerr
		}
		defer syscall.Close(rootFd)

		// Peek without I/O: O_PATH resolves the final path without opening it
		// for reading, so a FIFO is classified instead of blocking.
		pfd, perr := openat2Raw(rootFd, rel, oPath|syscall.O_CLOEXEC, 0, resolveInRoot|resolveNoMagiclinks)
		switch {
		case perr == nil:
			_, _, kind, serr := fdStat(pfd)
			syscall.Close(pfd)
			if serr != nil {
				return -1, serr
			}
			if kerr := rejectKind(kind, allowDir); kerr != nil {
				return -1, kerr
			}
		case errors.Is(perr, syscall.ENOENT):
			// Missing: legal only for a create; the real open decides.
		default:
			return -1, perr
		}

		fd, oerr := openat2Raw(rootFd, rel, flags|syscall.O_CLOEXEC|syscall.O_NONBLOCK, mode, resolveInRoot|resolveNoMagiclinks)
		if oerr != nil {
			return -1, oerr
		}
		if verr := verifyOpen(fd, rootDev, allowDir); verr != nil {
			syscall.Close(fd)
			return -1, verr
		}
		return fd, nil
	}

	// Degraded mode: the kernel has no openat2. The user-space confineRealPath
	// checks remain the boundary, and the post-open checks still reject special
	// nodes and hard links. What is lost is race-proof resolution: a symlink
	// swap between EvalSymlinks and open is not caught by the kernel.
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
	if verr := verifyOpen(fd, rootDev, allowDir); verr != nil {
		syscall.Close(fd)
		return -1, verr
	}
	return fd, nil
}

func verifyOpen(fd int, rootDev uint64, allowDir bool) error {
	dev, nlink, kind, err := fdStat(fd)
	if err != nil {
		return err
	}
	if kerr := rejectKind(kind, allowDir); kerr != nil {
		return kerr
	}
	if kind == fileKindDir {
		return nil
	}
	if dev != rootDev {
		return denyConfined("a file on a different device cannot be confined to the root")
	}
	if nlink > 1 {
		return denyConfined("a multiply-linked file cannot be confined to the root (a hard link may share the inode with a name outside)")
	}
	return nil
}

// removeConfined unlinks hostPath through an openat2-resolved parent directory.
// Unlinking a name is safe for hard links (it removes one directory entry) and
// for special nodes (removing a planted FIFO is desirable), so only the parent
// path is confined.
func removeConfined(root, hostPath string) error {
	rel, err := filepath.Rel(root, hostPath)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return errFSConfined
	}
	if !openat2Supported() {
		return os.Remove(hostPath)
	}
	rootFd, err := syscall.Open(root, oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(rootFd)
	dir, base := filepath.Dir(rel), filepath.Base(rel)
	parentFd := rootFd
	if dir != "." {
		parentFd, err = openat2Raw(rootFd, dir, oPath|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0, resolveInRoot|resolveNoMagiclinks)
		if err != nil {
			return err
		}
		defer syscall.Close(parentFd)
	}
	return syscall.Unlinkat(parentFd, base)
}
