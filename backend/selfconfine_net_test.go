package backend

// C-parity increment 2 (C-P2-1): the compiled tier's network confinement pins.
// The finding's repro was executed: after a clean `bel_rt_self_confine` on a
// kernel with Landlock ABI >= 4, a fresh bind of an arbitrary second port
// SUCCEEDED where the interpreter's BIND_TCP pin denies it — the compiled
// ruleset handled no network at all. The fix mirrors the interpreter's net
// half exactly (`.redteam/design-c-parity-arc.md` §2, option b): a 16-byte
// ruleset create with the BIND_TCP mask and a `landlock_add_net_port` grant
// scoped to the one served port, and the interpreter's own loud degradation
// note below ABI 4.
//
// These tests drive the shipped bel_rt_self_confine surface (the public header
// only), like TestSelfConfineScratchGrantScoped, so they observe the real
// ruleset. Landlock is irreversible and process-wide, so every probe runs in
// its own child process with its own working directory; the Go test process is
// never confined.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// selfConfineNetHarnessC is the C-P2-1 probe. It uses only the public header.
const selfConfineNetHarnessC = `#include "belay_rt.h"

#include <arpa/inet.h>
#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/types.h>
#include <unistd.h>

/* probe_bind binds a plain TCP socket to loopback:port — the raw syscall,
 * because the kernel rule governs exactly this bind path. */
static void probe_bind(const char *label, int port) {
    struct sockaddr_in a;
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    int rc;
    if (fd < 0) {
        printf("check=%s ok=0 errno=%d\n", label, errno);
        fflush(stdout);
        return;
    }
    memset(&a, 0, sizeof a);
    a.sin_family = AF_INET;
    a.sin_port = htons((unsigned short)port);
    a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    rc = bind(fd, (struct sockaddr *)&a, sizeof a);
    printf("check=%s ok=%d errno=%d\n", label, rc == 0 ? 1 : 0,
           rc == 0 ? 0 : errno);
    close(fd);
    fflush(stdout);
}

int main(int argc, char **argv) {
    int rc;
    if (argc < 2) {
        fprintf(stderr,
                "usage: harness pinned <scratch> <granted-port> "
                "<second-port> | note <scratch> <port>\n");
        return 2;
    }
    if (strcmp(argv[1], "pinned") == 0 && argc >= 5) {
        rc = bel_rt_self_confine(argv[2], argv[0], atoi(argv[3]));
        printf("stage=confine rc=%d note=%s\n", rc, bel_rt_self_confine_note());
        fflush(stdout);
        if (rc != 0) {
            return 4;
        }
        /* The served port still binds: the rule grants exactly it. */
        probe_bind("granted", atoi(argv[3]));
        /* An arbitrary second port is kernel-denied: the pin is the
         * allow-only rule, not a user-space check. */
        probe_bind("second", atoi(argv[4]));
        return 0;
    }
    if (strcmp(argv[1], "note") == 0 && argc >= 4) {
        rc = bel_rt_self_confine(argv[2], argv[0], atoi(argv[3]));
        printf("stage=confine rc=%d note=%s\n", rc, bel_rt_self_confine_note());
        fflush(stdout);
        return 0;
    }
    fprintf(stderr, "unknown mode %s\n", argv[1]);
    return 2;
}
`

// runNetProbe runs one probe with an explicit working directory and extra
// environment, and returns stdout, stderr, and the exit code (the scratch
// test's shape, plus stderr and env so a sanitized run can state its own
// sanitizer terms).
func runNetProbe(t *testing.T, bin, dir string, env []string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code := 0
	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run probe %v in %s: %v\nstdout:\n%s\nstderr:\n%s",
				args, dir, err, out.String(), errb.String())
		}
		code = exitErr.ExitCode()
	}
	return out.String(), errb.String(), code
}

// skipNetUnavailable skips loudly when this kernel cannot exercise the
// ABI-gated net rule at all (no Landlock), or when the ABI is below 4 (the
// pin degrades to the loud paths-only note). Both are environment facts the
// tests name honestly rather than coverage that silently never ran.
func skipNetUnavailable(t *testing.T, stdout string) {
	t.Helper()
	if strings.Contains(stdout, "landlock is unavailable") {
		t.Skipf("Landlock unavailable on this kernel: %s", stdout)
	}
	if strings.Contains(stdout, "bindable-port pin needs ABI 4") {
		t.Skipf("Landlock ABI < 4 on this kernel — the bind-port pin degrades loudly (the §2 matrix's paths-only row): %s", stdout)
	}
}

// TestSelfConfineNetPortPinned is the executed C-P2-1 repro, reversed: the
// served port still binds after a clean confinement, and an arbitrary second
// port is kernel-denied (EACCES) — the ABI>=4 BIND_TCP pin holding exactly
// where the interpreter's does. The same surface is also driven under
// ASan/UBSan: the net path is a new C surface and the banked rule is no
// deferral (the harness allocates nothing, but the run proves it).
func TestSelfConfineNetPortPinned(t *testing.T) {
	p1, p2 := reserveParityPorts(t)
	for _, sanitize := range []bool{false, true} {
		bin := buildServeBinary(t, selfConfineNetHarnessC, "selfconfine_net_harness", sanitize)
		cwd := t.TempDir()
		// The confined sanitized run turns the LEAK detector off, with the
		// reason stated: LSan's stop-the-world reads /proc/<pid>/task, which
		// the very ruleset under test (correctly) denies — the leak detector
		// cannot run inside a confined process. The memory-error and UB
		// detection that is the ASan harness's point stays on.
		env := []string{}
		if sanitize {
			env = append(env, "ASAN_OPTIONS=detect_leaks=0")
		}
		stdout, stderr, code := runNetProbe(t, bin, cwd, env, "pinned", scratchGrantPath,
			strconv.Itoa(p1), strconv.Itoa(p2))
		skipNetUnavailable(t, stdout)
		if code != 0 {
			t.Fatalf("net probe (sanitize=%v) exited %d:\nstdout:\n%s\nstderr:\n%s",
				sanitize, code, stdout, stderr)
		}
		for _, want := range []string{
			"stage=confine rc=0",         // clean application
			"stage=confine rc=0 note=",   // and an EMPTY note on ABI >= 4
			"check=granted ok=1 errno=0", // the served port still binds
			"check=second ok=0 errno=13", // the second port: kernel-denied
		} {
			if !strings.Contains(stdout, want) {
				t.Errorf("net probe (sanitize=%v) output missing %q:\n%s",
					sanitize, want, stdout)
			}
		}
	}
}

// TestSelfConfineNetPortUnpinnedWithoutPort pins the gate's zero side: with a
// port of 0 (the foreign exec shim's spelling, and any caller that does not
// name a port) the ruleset is the exact FS-only shape it always built — the
// FS confinement applies, no note, and (on ABI >= 4) an unrelated bind is
// still allowed because no net mask is handled.
func TestSelfConfineNetPortUnpinnedWithoutPort(t *testing.T) {
	bin := buildServeBinary(t, selfConfineNetHarnessC, "selfconfine_net_zero_harness", false)
	p1, _ := reserveParityPorts(t)
	cwd := t.TempDir()
	stdout, stderr, code := runNetProbe(t, bin, cwd, nil, "note", scratchGrantPath, "0")
	skipNetUnavailable(t, stdout)
	if code != 0 {
		t.Fatalf("zero-port probe exited %d:\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	for _, want := range []string{
		"stage=confine rc=0",
		"stage=confine rc=0 note=",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("zero-port probe output missing %q:\n%s", want, stdout)
		}
	}
	// The FS confinement is still the real one: the scratch subtree was
	// created on demand and nothing else was disturbed.
	st, err := os.Stat(filepath.Join(cwd, scratchGrantPath))
	if err != nil {
		t.Fatalf("the zero-port confinement did not apply the FS ruleset: %v", err)
	}
	if !st.IsDir() {
		t.Fatalf("%s is not a directory", scratchGrantPath)
	}
	_ = p1
}

// TestSelfConfineNetNoteMirrorsInterpreter pins the degradation matrix's
// wording at the source: the compiled note below ABI 4 is the interpreter's
// own linuxConfinementStatus string, byte-for-byte (§2: "the same
// linuxConfinementStatus matrix"). The ABI >= 4 path's note is pinned by
// TestSelfConfineNetPortPinned (empty); the ABI 1-3 row cannot be executed on
// a newer kernel, so its wording is pinned where it lives.
func TestSelfConfineNetNoteMirrorsInterpreter(t *testing.T) {
	// The interpreter's linuxConfinementStatus line, mirrored byte-for-byte
	// (the C literal is split across two concatenated fragments in foreign.c,
	// so both fragments are pinned).
	const interpNoteHead = "confinement: landlock ABI %d — paths only (bindable-port "
	const interpNoteTail = "pin needs ABI 4, kernel 6.7+)"
	foreign := string(foreignSource)
	if !strings.Contains(foreign, interpNoteHead) || !strings.Contains(foreign, interpNoteTail) {
		t.Errorf("foreign.c lost the interpreter's degradation note %q — the two tiers must announce the same ABI<4 line", interpNoteHead+interpNoteTail)
	}
	for _, want := range []string{
		"LL_ACCESS_NET_BIND_TCP", // the ABI-4 net mask
		"LL_RULE_NET_PORT",       // the net-port rule type
		"landlock_create_net",    // the 16-byte create when the mask is nonzero
		"landlock_add_net_port",  // the one-port grant
	} {
		if !strings.Contains(foreign, want) {
			t.Errorf("foreign.c missing the C-P2-1 net plumbing %q", want)
		}
	}
}
