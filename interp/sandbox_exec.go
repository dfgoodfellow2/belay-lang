package interp

// M32: the foreign filesystem sandbox's exec shim.
//
// Landlock is irreversible and applies to the calling thread (and everything it
// later execs). The long-lived interpreter must not confine itself, so the
// harness starts this binary with the hidden argument below; the shim is a
// fresh, single-purpose process that applies the ruleset to itself and then
// execs the foreign. The parent's own host I/O is untouched, and the foreign
// inherits the restriction across exec (including across the `unshare -r -n`
// wrapper, which runs before the shim and exits into it).
//
// The shim is also why the guarantee is stated precisely: the parent does NOT
// self-restrict. The confinement covers the shim and the foreign it execs, and
// nothing else.

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
)

// ForeignSandboxArg is the hidden argv[1] that selects the shim. The CLI and
// the test binaries dispatch it before normal argument handling.
const ForeignSandboxArg = "__belay-fs-sandbox"

// RunForeignSandbox applies the Landlock ruleset to this process and execs the
// foreign binary. args is [scratchDir, foreignPath]. It returns only on error:
// a successful exec replaces the process.
//
// Exit codes (only observed by the parent as a failed spawn): 125 means the
// sandbox could not be applied (fail closed — the foreign must not run
// unconfined once the harness planned confinement), 126 means the exec failed.
func RunForeignSandbox(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "belay fs sandbox: expected <scratch-dir> <foreign-binary> [extra-root...]")
		return 125
	}
	scratch, target := args[0], args[1]
	extraRoots := args[2:]

	// Keep the restriction and the exec on the same OS thread: Landlock is
	// thread-scoped, and execve replaces the process from the calling thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := landlockRestrict(scratch, target, extraRoots...); err != nil {
		fmt.Fprintf(os.Stderr, "belay fs sandbox: %v\n", err)
		return 125
	}
	if err := syscall.Exec(target, []string{target}, os.Environ()); err != nil {
		fmt.Fprintf(os.Stderr, "belay fs sandbox: exec %s: %v\n", target, err)
		return 126
	}
	return 0
}
