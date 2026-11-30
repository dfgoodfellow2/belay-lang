//go:build linux

package interp

// RUN-4: the Linux self-confinement implementation. It reuses the M32 Landlock
// primitives (the same syscall numbers, access masks, and system-runtime
// grants) but applies the ruleset to the CALLING process instead of wrapping a
// child. The new piece is the network-port rule: Landlock ABI 4 (kernel 6.7+)
// can restrict bindable TCP ports, so the server is locked to the one port it
// actually bound.

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// Landlock network access rights and rule type (include/uapi/linux/landlock.h).
const (
	llAccessNetBindTCP = 1 << 0
	llRuleNetPort      = 2
)

// landlockNetPortAttr is struct landlock_net_port_attr (16 bytes).
type landlockNetPortAttr struct {
	allowedAccess uint64
	port          uint64
}

// landlockRulesetAttrNet is the ABI >= 4 ruleset attribute (16 bytes): the
// filesystem mask plus the network mask. Older kernels know only the first
// field, so the caller passes a smaller size in that case.
type landlockRulesetAttrNet struct {
	handledAccessFS  uint64
	handledAccessNet uint64
}

// landlockCreateNet creates a ruleset that handles both filesystem and network
// access. handledNet == 0 falls back to the existing 8-byte create so an older
// kernel never sees an attribute larger than it knows.
func landlockCreateNet(handledFS, handledNet uint64) (int, error) {
	if handledNet == 0 {
		return landlockCreate(handledFS)
	}
	_, create, _, _, ok := confineSyscallNums()
	if !ok {
		return -1, syscall.ENOSYS
	}
	attr := landlockRulesetAttrNet{handledAccessFS: handledFS, handledAccessNet: handledNet}
	r1, _, errno := syscall.Syscall(create, uintptr(unsafe.Pointer(&attr)),
		unsafe.Sizeof(attr), 0)
	runtime.KeepAlive(&attr)
	if errno != 0 {
		return -1, errno
	}
	return int(r1), nil
}

// landlockAddNetPort grants (or restricts to) one TCP bind port. The syscall
// takes (ruleset_fd, rule_type, rule_attr, flags); flags must be zero.
func landlockAddNetPort(rulesetFD int, port int, access uint64) error {
	_, _, add, _, ok := confineSyscallNums()
	if !ok {
		return syscall.ENOSYS
	}
	attr := landlockNetPortAttr{allowedAccess: access, port: uint64(port)}
	_, _, errno := syscall.Syscall6(add,
		uintptr(rulesetFD),
		llRuleNetPort,
		uintptr(unsafe.Pointer(&attr)),
		0, 0, 0)
	runtime.KeepAlive(&attr)
	if errno != 0 {
		return errno
	}
	return nil
}

// selfConfinePlatform is the Linux entry point. A kernel that lacks Landlock
// degrades to a paths-only note; a capable kernel that refuses the ruleset is
// an error the caller must treat as fatal.
func selfConfinePlatform(opts SelfConfineOptions) (SelfConfinement, error) {
	abi := landlockVersion()
	st := linuxConfinementStatus(abi, opts.Port > 0)
	if abi < 1 {
		return st, nil
	}

	handledFS := landlockHandled(abi)
	var handledNet uint64
	if abi >= 4 && opts.Port > 0 {
		handledNet = llAccessNetBindTCP
	}
	rulesetFD, err := landlockCreateNet(handledFS, handledNet)
	if err != nil {
		return st, fmt.Errorf("create self-confinement ruleset: %w", err)
	}
	defer syscall.Close(rulesetFD)

	for _, root := range opts.Roots {
		if root == "" {
			continue
		}
		if err := landlockAddPath(rulesetFD, root, handledFS); err != nil {
			return st, fmt.Errorf("grant fs root %s: %w", root, err)
		}
	}
	if opts.DBPath != "" {
		// The data child created the file before the socket opened. Grant the
		// exact file read/write; if it is unexpectedly absent, the containing
		// root (if any) is already granted and the child owns the open handle.
		if _, statErr := os.Stat(opts.DBPath); statErr == nil {
			if err := landlockAddPath(rulesetFD, opts.DBPath, dbFileAccess(abi)); err != nil {
				return st, fmt.Errorf("grant db file %s: %w", opts.DBPath, err)
			}
		}
	}
	if err := addSystemRuntimeGrants(rulesetFD); err != nil {
		return st, err
	}
	if handledNet != 0 {
		if err := landlockAddNetPort(rulesetFD, opts.Port, llAccessNetBindTCP); err != nil {
			return st, fmt.Errorf("grant bind port %d: %w", opts.Port, err)
		}
	}

	if _, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0); errno != 0 {
		return st, fmt.Errorf("set no_new_privs: %w", errno)
	}
	_, _, _, restrict, ok := confineSyscallNums()
	if !ok {
		return st, syscall.ENOSYS
	}
	if _, _, errno := syscall.Syscall(restrict, uintptr(rulesetFD), 0, 0); errno != 0 {
		return st, fmt.Errorf("landlock_restrict_self: %w", errno)
	}

	st.Applied = true
	return st, nil
}

// dbFileAccess is the read/write mask valid on a regular file. READ_DIR and
// MAKE_* are invalid on a file, so they are not included.
func dbFileAccess(abi int) uint64 {
	mask := uint64(llAccessReadFile | llAccessWriteFile)
	if abi >= 3 {
		mask |= llAccessTruncate
	}
	return mask
}

// addSystemRuntimeGrants is the same read-only runtime grant the foreign shim
// uses: the loader, shared libraries, and the public TLS trust store. /etc
// itself is deliberately not granted.
func addSystemRuntimeGrants(rulesetFD int) error {
	for _, g := range systemConfinementGrants() {
		info, serr := os.Stat(g.path)
		if serr != nil {
			continue
		}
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
	return nil
}

// linuxConfinementStatus renders the tier a given ABI would provide without
// applying anything. It is the single source of the degradation notes, so the
// banner, the stderr line, and the tests agree.
func linuxConfinementStatus(abi int, portRequested bool) SelfConfinement {
	st := SelfConfinement{ABI: abi, Mechanism: "path-check"}
	switch {
	case abi < 1:
		st.Note = "confinement: landlock unavailable on this kernel — paths only (the db path is path-checked but not kernel-enforced)"
	case abi < 4 && portRequested:
		st.Mechanism = "landlock"
		st.Note = fmt.Sprintf("confinement: landlock ABI %d — paths only (bindable-port pin needs ABI 4, kernel 6.7+)", abi)
	default:
		st.Mechanism = "landlock"
		st.PortRuled = abi >= 4 && portRequested
	}
	return st
}
