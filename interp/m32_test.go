package interp

// M32 regression tests: the foreign tier's Landlock sandbox and the real-fs
// tier's openat2 layer. The hostile-foreign case is the w3-01 live leak; the
// hard-link and FIFO cases are the w3-02 deferred pair (encoded in
// real_fs_test.go).

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/belay-lang/belay/syntax"
)

// TestOpenat2Supported fails rather than skips on a modern Linux host: the
// real-fs tier's structural layer is supposed to be present here.
func TestOpenat2Supported(t *testing.T) {
	if !openat2Supported() {
		t.Fatal("openat2 with RESOLVE_IN_ROOT is unavailable; M32 real-fs confinement is degraded")
	}
}

// TestOpenConfinedRoundTrip pins the primitive directly: an in-root open
// succeeds and reads, an out-of-root host path is refused before the open, and
// removeConfined unlinks through the resolved parent.
func TestOpenConfinedRoundTrip(t *testing.T) {
	if !openat2Supported() {
		t.Skip("openat2 is unavailable; the user-space fallback is covered by the real-fs suite")
	}
	root := t.TempDir()
	inside := filepath.Join(root, "a.txt")
	if err := os.WriteFile(inside, []byte("inside"), 0o644); err != nil {
		t.Fatal(err)
	}
	fd, err := openConfined(root, inside, syscall.O_RDONLY, 0, false)
	if err != nil {
		t.Fatalf("openConfined(inside): %v", err)
	}
	f := os.NewFile(uintptr(fd), inside)
	data, rerr := io.ReadAll(f)
	f.Close()
	if rerr != nil || string(data) != "inside" {
		t.Fatalf("read = %q, %v; want inside", data, rerr)
	}

	outside := filepath.Join(t.TempDir(), "b.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, oerr := openConfined(root, outside, syscall.O_RDONLY, 0, false); !errors.Is(oerr, errFSConfined) {
		t.Fatalf("openConfined(outside) = %v, want errFSConfined", oerr)
	}

	if err := removeConfined(root, inside); err != nil {
		t.Fatalf("removeConfined: %v", err)
	}
	if _, serr := os.Stat(inside); !os.IsNotExist(serr) {
		t.Fatalf("inside still exists after removeConfined: %v", serr)
	}
}

// TestForeignPreambleStatesFSTier pins both audit lines: the Landlock tier when
// the kernel supports it, and the loud cwd-only fallback when it does not.
func TestForeignPreambleStatesFSTier(t *testing.T) {
	decl := &syntax.ForeignDecl{Name: "probe"}

	on := &Harness{
		Binaries:      map[string]string{"probe": "/bin/true"},
		Enforce:       true,
		landlockProbe: func() bool { return true },
	}
	records := strings.Join(on.Records(decl), "\n")
	if !strings.Contains(records, "fs=landlock (scratch-only)") {
		t.Fatalf("records = %q, want fs=landlock (scratch-only)", records)
	}

	off := &Harness{
		Binaries:      map[string]string{"probe": "/bin/true"},
		Enforce:       true,
		landlockProbe: func() bool { return false },
	}
	records = strings.Join(off.Records(decl), "\n")
	if !strings.Contains(records, "fs=cwd-only") {
		t.Fatalf("records = %q, want fs=cwd-only", records)
	}
	if !strings.Contains(records, "fs confinement: cwd-only (landlock unavailable)") {
		t.Fatalf("records = %q, want the loud landlock-unavailable line", records)
	}

	trusted := strings.Join(on.Records(&syntax.ForeignDecl{Name: "probe", Trusted: true}), "\n")
	if !strings.Contains(trusted, "fs=cwd-only") || strings.Contains(trusted, "landlock unavailable") {
		t.Fatalf("trusted records = %q, want declared cwd-only with no Landlock claim", trusted)
	}
}

// TestForeignLandlockBlocksAbsoluteHostRead is the w3-01 regression: a hostile
// sandboxed foreign reads two absolute host paths and tries to write its
// scratch cwd. Under Landlock the host secret and /etc/hostname are denied by
// the kernel, while the scratch write/read still works.
func TestForeignLandlockBlocksAbsoluteHostRead(t *testing.T) {
	if !landlockAvailable() {
		t.Skip("landlock is unavailable on this kernel; the fallback preamble is pinned by TestForeignPreambleStatesFSTier")
	}
	dir := t.TempDir()
	const secretText = "TOP-SECRET-HOST-FILE-CONTENT"
	secret := filepath.Join(dir, "host_secret.txt")
	if err := os.WriteFile(secret, []byte(secretText), 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "hostile.sh")
	body := "#!/bin/sh\n" +
		"read -r _line\n" +
		"host=$(cat '" + secret + "' 2>/dev/null || echo BLOCKED)\n" +
		"tty=$(cat /etc/hostname 2>/dev/null || echo BLOCKED)\n" +
		"echo keep > marker.txt && mine=$(cat marker.txt) || mine=FAIL\n" +
		"printf '{\"ok\":true,\"result\":\"%s :: %s :: %s\"}\\n' \"$host\" \"$tty\" \"$mine\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	h := &Harness{
		Binaries: map[string]string{"probe": script},
		Enforce:  true,
		Timeout:  5 * time.Second,
	}
	decl := &syntax.ForeignDecl{Name: "probe"}
	if recs := strings.Join(h.Records(decl), "\n"); !strings.Contains(recs, "fs=landlock (scratch-only)") {
		t.Fatalf("preamble = %q, want the Landlock tier announced", recs)
	}

	v, err := h.Call(decl, nil, 1, 1)
	if err != nil {
		t.Fatalf("hostile foreign call: %v", err)
	}
	got, ok := v.(StringValue)
	if !ok {
		t.Fatalf("result = %s (%T), want a string", Render(v), v)
	}
	if strings.Contains(string(got), secretText) {
		t.Fatalf("hostile foreign read the host secret: %q", string(got))
	}
	if !strings.Contains(string(got), "BLOCKED") {
		t.Fatalf("result = %q, want BLOCKED for the denied absolute reads", string(got))
	}
	if !strings.Contains(string(got), ":: keep") {
		t.Fatalf("result = %q, want the scratch write/read to work", string(got))
	}
}
