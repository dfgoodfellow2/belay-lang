package backend

// C-P2-2: the scratch-grant scoping pins. The finding's repro was executed:
// a compiled serve whose scratch grant was spelled "." received the whole
// deployment cwd read/write — a planted .belay-secrets stayed readable after
// a clean Landlock ruleset application. The fix scopes the grant to the
// dedicated ".belay-scratch" subtree (created on demand) and refuses grants
// that name or directly contain a sensitive store. These tests drive the
// shipped bel_rt_self_confine surface (the public header only), like
// TestSelfConfineRuntime, so they observe the real ruleset.
//
// Landlock is irreversible and process-wide, so every probe runs in its own
// child process with its own working directory; the Go test process is never
// confined.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scratchHarnessC is the C-P2-2 probe. It uses only the public header.
const scratchHarnessC = `#include "belay_rt.h"

#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

static void probe_read(const char *label, const char *path) {
    int fd = open(path, O_RDONLY);
    printf("check=%s ok=%d errno=%d\n", label, fd >= 0 ? 1 : 0,
           fd >= 0 ? 0 : errno);
    if (fd >= 0) {
        close(fd);
    }
}

int main(int argc, char **argv) {
    int rc;
    if (argc < 2) {
        fprintf(stderr,
                "usage: harness scoped <scratch> <secrets> <decoy> "
                "<writepath> <outside> | refuse <scratch>\n");
        return 2;
    }
    if (strcmp(argv[1], "scoped") == 0 && argc >= 7) {
        /* The repro spelling exactly: the scratch grant passed as "." from a
         * cwd that holds a planted .belay-secrets. No port is named (0): the
         * FS-only shape C-P2-1 leaves the foreign shim and the non-net
         * callers on. */
        rc = bel_rt_self_confine(argv[2], argv[0], 0);
        printf("stage=confine rc=%d note=%s\n", rc, bel_rt_self_confine_note());
        fflush(stdout);
        if (rc != 0) {
            return 4;
        }
        /* The planted store must be refused with EACCES, loud and honest. */
        probe_read("secrets", argv[3]);
        /* So must any other cwd file: the grant no longer covers the cwd. */
        probe_read("decoy", argv[4]);
        /* And the scoped subtree must be a real scratch: write + read back. */
        {
            int fd = open(argv[5], O_RDWR | O_CREAT, 0600);
            char buf[8];
            ssize_t n;
            printf("check=scratchwrite ok=%d errno=%d\n", fd >= 0 ? 1 : 0,
                   fd >= 0 ? 0 : errno);
            if (fd >= 0) {
                n = write(fd, "scoped", 6);
                printf("scratchwrite wrote=%d\n", (int)n);
                if (lseek(fd, 0, SEEK_SET) == 0 && read(fd, buf, 6) == 6) {
                    buf[6] = '\0';
                    printf("scratchwrite readback=%s\n", buf);
                } else {
                    printf("scratchwrite readback=<failed> errno=%d\n", errno);
                }
                close(fd);
            }
        }
        /* The classic outside check: a sibling directory stays denied. */
        probe_read("outside", argv[6]);
        return 0;
    }
    if (strcmp(argv[1], "refuse") == 0 && argc >= 3) {
        rc = bel_rt_self_confine(argv[2], argv[0], 0);
        printf("stage=confine rc=%d note=%s\n", rc, bel_rt_self_confine_note());
        fflush(stdout);
        /* rc=0 means the grant was accepted — the deny-list failed. */
        return rc == 0 ? 7 : 0;
    }
    fprintf(stderr, "unknown mode %s\n", argv[1]);
    return 2;
}
`

// runScratchProbe runs one probe with an explicit working directory and
// returns stdout plus the exit code.
func runScratchProbe(t *testing.T, bin string, dir string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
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
	return out.String(), code
}

// TestSelfConfineScratchGrantScoped is the executed C-P2-2 repro, pinned in
// both directions: the planted .belay-secrets is refused after a clean
// confinement, and the scoped scratch subtree is genuinely usable.
func TestSelfConfineScratchGrantScoped(t *testing.T) {
	bin := buildServeBinary(t, scratchHarnessC, "scratch_scoped_harness", false)

	// The deployment cwd: the planted secret store, an ordinary file, and no
	// .belay-scratch yet (the on-demand creation is part of the pin).
	cwd := t.TempDir()
	secrets := filepath.Join(cwd, ".belay-secrets")
	if err := os.WriteFile(secrets, []byte("top-secret\n"), 0o600); err != nil {
		t.Fatalf("plant .belay-secrets: %v", err)
	}
	decoy := filepath.Join(cwd, "notes.txt")
	if err := os.WriteFile(decoy, []byte("notes\n"), 0o644); err != nil {
		t.Fatalf("plant notes.txt: %v", err)
	}

	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
		t.Fatalf("write outside marker: %v", err)
	}

	// The exact repro spelling: the scratch grant as "." from the planted cwd.
	stdout, code := runScratchProbe(t, bin, cwd, "scoped", ".", ".belay-secrets",
		"notes.txt", filepath.Join(".belay-scratch", "probe.txt"), outside)

	if strings.Contains(stdout, "landlock is unavailable") {
		t.Skipf("Landlock unavailable on this kernel: %s", stdout)
	}
	if code != 0 {
		t.Fatalf("scoped probe exited %d:\n%s", code, stdout)
	}
	for _, want := range []string{
		"stage=confine rc=0",
		"check=secrets ok=0 errno=13", // planted store: refused, EACCES
		"check=decoy ok=0 errno=13",   // the cwd itself: no longer granted
		"check=scratchwrite ok=1",     // the scoped scratch: writable
		"scratchwrite wrote=6",
		"scratchwrite readback=scoped",
		"check=outside ok=0 errno=13", // outside stays denied
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("probe output missing %q:\n%s", want, stdout)
		}
	}

	// The dedicated subtree was created on demand with 0700.
	scratch := filepath.Join(cwd, ".belay-scratch")
	st, err := os.Stat(scratch)
	if err != nil {
		t.Fatalf("the scoped scratch subtree was not created: %v", err)
	}
	if !st.IsDir() {
		t.Fatalf("%s is not a directory", scratch)
	}
	if perm := st.Mode().Perm(); perm != 0o700 {
		t.Errorf("scratch subtree mode = %o, want 700", perm)
	}
	// The secret store was never touched by the on-demand creation.
	sb, err := os.ReadFile(secrets)
	if err != nil || string(sb) != "top-secret\n" {
		t.Fatalf(".belay-secrets disturbed: %v %q", err, sb)
	}
}

// TestSelfConfineSensitiveStoreRefused pins the deny-list direction: a grant
// that names a sensitive store, or a scratch directory that directly contains
// one, is refused fail-closed with a loud note — never applied.
func TestSelfConfineSensitiveStoreRefused(t *testing.T) {
	bin := buildServeBinary(t, scratchHarnessC, "scratch_refuse_harness", false)

	// (a) the grant's spelling names the store. The store exists as a regular
	// file and must survive the refusal untouched (the refusal happens before
	// the on-demand creation, so no directory is created over it).
	cwd := t.TempDir()
	secrets := filepath.Join(cwd, ".belay-secrets")
	if err := os.WriteFile(secrets, []byte("pinned\n"), 0o600); err != nil {
		t.Fatalf("plant .belay-secrets: %v", err)
	}
	stdout, code := runScratchProbe(t, bin, cwd, "refuse", ".belay-secrets")
	if strings.Contains(stdout, "landlock is unavailable") {
		t.Skipf("Landlock unavailable on this kernel: %s", stdout)
	}
	if code != 0 {
		t.Fatalf("the sensitive-store grant was ACCEPTED (exit %d):\n%s", code, stdout)
	}
	for _, want := range []string{
		"stage=confine rc=-1",
		"sensitive store",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("refusal output missing %q:\n%s", want, stdout)
		}
	}
	if sb, err := os.ReadFile(secrets); err != nil || string(sb) != "pinned\n" {
		t.Fatalf(".belay-secrets disturbed by the refusal: %v %q", err, sb)
	}
	if st, err := os.Stat(secrets); err != nil || st.IsDir() {
		t.Fatalf(".belay-secrets is not the planted regular file: %v", err)
	}

	// (b) the planted-store class: a scratch grant over a directory that
	// directly contains a store must be refused, whatever the caller meant by
	// it. (A "." spelling in this cwd would NOT hit this check — it is scoped
	// to the empty .belay-scratch subtree, which excludes the stores; that is
	// TestSelfConfineScratchGrantScoped's direction.)
	holds := t.TempDir()
	for _, name := range []string{".belay-audit", ".belay-policy"} {
		if err := os.WriteFile(filepath.Join(holds, name), []byte("store\n"), 0o600); err != nil {
			t.Fatalf("plant %s: %v", name, err)
		}
	}
	stdout, code = runScratchProbe(t, bin, t.TempDir(), "refuse", holds)
	if strings.Contains(stdout, "landlock is unavailable") {
		t.Skipf("Landlock unavailable on this kernel: %s", stdout)
	}
	if code != 0 {
		t.Fatalf("a scratch holding a sensitive store was ACCEPTED (exit %d):\n%s", code, stdout)
	}
	for _, want := range []string{
		"stage=confine rc=-1",
		"holds the sensitive store",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("refusal output missing %q:\n%s", want, stdout)
		}
	}
}
