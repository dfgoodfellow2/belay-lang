package backend

// The ASan target (C1-3c): the same identity and foreign harnesses that the
// ordinary runtime tests drive, recompiled with AddressSanitizer and
// UndefinedBehaviorSanitizer and re-run under them.
//
// WHY this is a deliverable and not just a test: decision α treats the audit as
// the artifact, not a side effect of writing the code. The sanitizer run is the
// first mechanical evidence that belay_rt's C-1 surface (the identity table and
// the foreign harness) is memory-honest *as compiled*, not merely as reasoned
// about in a note. It is opt-in because it needs a sanitizer-capable compiler
// and inflates the ordinary `go test` wall time; the ordinary suite still
// compiles and runs both harnesses without it.
//
// The leak policy (C-1 §6.3): detect_leaks is DISABLED. The GC tier is
// deliberately malloc-never-free — a principal row's role/user/school strings
// outlive every reader by design, and the C backend's original contract leaks
// per request. LeakSanitizer would therefore report the intentional design as a
// finding and teach the wrong lesson. The sanitizer's job here is the class of
// bug that is never intentional: out-of-bounds access, use-after-free,
// double-free, and undefined behavior. Those are exactly what the receipt/
// monotonic/latch/reader paths and the spawn/teardown/timeout paths exercise.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// requireASan gates the target on the operator's explicit opt-in. A silent skip
// would let a green `go test ./...` imply sanitizer coverage that never ran.
func requireASan(t *testing.T) {
	t.Helper()
	if os.Getenv("BELAY_ASAN") != "1" {
		t.Skip("BELAY_ASAN=1 not set; the ASan target is opt-in and needs a sanitizer-capable compiler")
	}
}

// asanRunEnv is the environment every sanitized harness runs under.
//
//   - detect_leaks=0 is the C-1 §6.3 leak policy: malloc-never-free is by
//     design, so the sanitizer must audit overflow/UAF/double-free, not the
//     intentional lifetime.
//   - abort_on_error=0 lets ASan report and exit instead of raising; the test
//     checks stderr, so a non-crashing diagnostic is easier to attribute.
//   - UBSan's halt_on_error=0 keeps the process alive so the whole mode runs and
//     every undefined-behavior report lands on stderr.
func asanRunEnv() []string {
	return append(os.Environ(),
		"ASAN_OPTIONS=detect_leaks=0:abort_on_error=0",
		"UBSAN_OPTIONS=halt_on_error=0:print_stacktrace=1",
	)
}

// buildASanHarness compiles one harness against the embedded runtime exactly as
// backend.Build does (the same three translation units: harness.c, runtime.c,
// foreign.c), but with the sanitizer flags instead of the ordinary -O2 build.
// Mirroring Build matters: a sanitizer-only include or link difference would
// make the audit evidence describe a different artifact than the one shipped.
// buildASanHarness takes optional extra compiler flags. The C2-3 stats modes
// need -DBEL_RC_STATS, and the ASan target must audit the same instrumentation
// the benchmark and the ordinary stats test compile, so the flag travels
// through this one seam instead of a second near-identical builder.
func buildASanHarness(t *testing.T, harnessC, name string, extra ...string) string {
	t.Helper()
	requireCC(t)
	cc, ok := FindCC()
	if !ok {
		t.Skip("no C compiler found (cc, gcc, clang); skipping ASan target")
	}

	dir := t.TempDir()
	files := []struct {
		name string
		data []byte
	}{
		{"belay_rt.h", runtimeHeader},
		{"runtime.c", runtimeSource},
		{"foreign.c", foreignSource},
		{"scheduler.c", schedulerSource},
		// AP-2b-ii: runtime.c's identity dispatch references the session store
		// (login/principal/logout/verify_csrf), so every harness links the same
		// session substrate Build does. Omitting it would make the ASan target a
		// different artifact than the shipped one.
		{"session.c", sessionSource},
		// C3-2/C3-3b: serve.c is the HTTP perimeter and the route dispatcher;
		// Build links it (and its picohttpparser dependency) into every binary,
		// so the sanitizer target audits the same dispatch surface — a body
		// route's bind rides it.
		{"serve.c", serveSource},
		// The body-binder arc: Build links body_bind.c into every binary, so
		// the sanitizer target audits the same translation unit set.
		{"body_bind.c", bodyBindSource},
		{"harness.c", []byte(harnessC)},
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.name), f.data, 0o644); err != nil {
			t.Fatalf("write %s: %v", f.name, err)
		}
	}
	// session.c hashes tokens with the vendored Monocypher, exactly as Build.
	if err := os.MkdirAll(filepath.Join(dir, "vendor"), 0o755); err != nil {
		t.Fatalf("mkdir vendor: %v", err)
	}
	for _, f := range VendoredFiles() {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(f.Name)), f.Data, 0o644); err != nil {
			t.Fatalf("write %s: %v", f.Name, err)
		}
	}

	bin := filepath.Join(dir, name)
	// -g/-O1/-fno-omit-frame-pointer are the sanitizer-recommended shape: line
	// information and a walkable stack for the report, at a cost that keeps the
	// target usable. C11 and the TU list match backend.Build.
	args := []string{
		"-std=c11", "-g", "-O1", "-fno-omit-frame-pointer",
		"-fsanitize=address,undefined", "-I", "vendor",
	}
	args = append(args, extra...)
	args = append(args, "-o", bin, "harness.c", "runtime.c", "foreign.c", "scheduler.c",
		"serve.c", "session.c", "body_bind.c", "vendor/monocypher.c",
		"vendor/picohttpparser.c")
	cmd := exec.Command(cc, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile ASan harness %s: %v\n%s", name, err, out)
	}
	return bin
}

// runASanHarness runs one sanitized harness mode and returns stdout, stderr, and
// the process exit code. A signal or spawn failure is a test failure.
func runASanHarness(t *testing.T, bin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = asanRunEnv()
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run ASan harness %v: %v", args, err)
		}
		code = exitErr.ExitCode()
	}
	return out.String(), errb.String(), code
}

// assertASanClean fails on any sanitizer diagnostic. The markers are the
// stable prefixes both runtimes use; matching them is stronger than relying on
// the exit code, because a non-fatal UBSan report (halt_on_error=0) leaves the
// exit code untouched.
func assertASanClean(t *testing.T, label, stderr string) {
	t.Helper()
	for _, marker := range []string{
		"AddressSanitizer",
		"LeakSanitizer",
		"UndefinedBehaviorSanitizer",
		"runtime error:",
	} {
		if strings.Contains(stderr, marker) {
			t.Fatalf("%s: sanitizer reported %q:\n%s", label, marker, stderr)
		}
	}
}

// TestASanIdentitySurface runs the identity harness's receipt, monotonic, latch,
// and reader modes under ASan+UBSan. These are the paths that grow the table,
// realloc it, read through a handle, and kill an expired row — the allocation
// and bounds surface where a real memory bug would hide. Every mode must exit 0
// with no sanitizer output.
func TestASanIdentitySurface(t *testing.T) {
	requireASan(t)
	bin := buildASanHarness(t, identityHarnessC, "asan_identity")

	for _, mode := range []string{"receipts", "monotonic", "latch", "readers"} {
		mode := mode
		t.Run(mode, func(t *testing.T) {
			stdout, stderr, code := runASanHarness(t, bin, mode)
			assertASanClean(t, "identity/"+mode, stderr)
			if code != 0 {
				t.Fatalf("identity/%s exit = %d, want 0\nstdout:\n%s\nstderr:\n%s",
					mode, code, stdout, stderr)
			}
			// Guard against a vacuous pass: the mode must have produced its
			// canonical evidence, not silently returned before the work.
			if mode == "receipts" && !strings.Contains(stdout, "mint: h=1 role=Student user=s1 school= write=0 exp=0") {
				t.Errorf("identity/receipts missing the first mint receipt:\n%s", stdout)
			}
		})
	}
}

// TestASanForeignSurface runs the foreign harness's pin, timeout, and live-ping
// paths under ASan+UBSan. The pin path exercises the digest read and the refusal
// before exec; the timeout path exercises fork/pipe/poll/kill/wait and the
// teardown of a scratch tree; the ping path exercises a real spawn, response
// read, decode, and cleanup. Each must be sanitizer-clean, including the error
// paths where a double-free or use-after-free tends to appear.
func TestASanForeignSurface(t *testing.T) {
	requireASan(t)
	bin := buildASanHarness(t, foreignHarnessC, "asan_foreign")

	t.Run("pin", func(t *testing.T) {
		dir := t.TempDir()
		marker := filepath.Join(dir, "ran")
		script := filepath.Join(dir, "pinned.sh")
		body := "#!/bin/sh\nprintf ran > '" + marker + "'\nread line\nprintf '{\"ok\":true,\"result\":true}\\n'\n"
		if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
			t.Fatalf("write script: %v", err)
		}

		wrong := strings.Repeat("0", 64)
		_, stderr, code := runASanHarness(t, bin, "call", "pinned", script, "2000", wrong, "0", "0")
		assertASanClean(t, "foreign/pin-wrong", stderr)
		if code != 4 || !strings.Contains(stderr, "does not match its audit pin") {
			t.Fatalf("wrong pin exit = %d, stderr = %q; want 4 and a pin refusal", code, stderr)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatalf("the foreign ran despite the pin mismatch (marker err = %v)", err)
		}

		sum := sha256.Sum256([]byte(body))
		good := hex.EncodeToString(sum[:])
		stdout, stderr, code := runASanHarness(t, bin, "call", "pinned", script, "2000", good, "0", "0")
		assertASanClean(t, "foreign/pin-good", stderr)
		if code != 0 || stdout != "true\n" {
			t.Fatalf("correct pin exit = %d, stdout = %q, stderr = %q; want 0/true", code, stdout, stderr)
		}
		if _, err := os.Stat(marker); err != nil {
			t.Fatalf("the foreign did not run under the correct pin: %v", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		script := filepath.Join(t.TempDir(), "slow.sh")
		if err := os.WriteFile(script, []byte("#!/bin/sh\nread line\nsleep 30\n"), 0o755); err != nil {
			t.Fatalf("write script: %v", err)
		}
		start := time.Now()
		_, stderr, code := runASanHarness(t, bin, "call", "slow", script, "200", "-", "0", "0")
		assertASanClean(t, "foreign/timeout", stderr)
		if code != 4 || !strings.Contains(stderr, "timeout") || !strings.Contains(stderr, "killed") {
			t.Fatalf("timeout exit = %d, stderr = %q; want a timeout kill", code, stderr)
		}
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Fatalf("timeout took %s, want a prompt kill", elapsed)
		}
	})

	t.Run("ping", func(t *testing.T) {
		stdout, stderr, code := runASanHarness(t, bin, "ping", foreignDemo(t))
		assertASanClean(t, "foreign/ping", stderr)
		if code != 0 || stdout != "true\n" {
			t.Fatalf("ping exit = %d, stdout = %q, stderr = %q; want 0/true", code, stdout, stderr)
		}
	})

	// The request builder and response decoder are the runtime's string
	// handling: sorted keys, HTML escaping, invalid UTF-8, duplicate keys, and
	// the refusal paths. A bug here would be an overrun or a double-free in the
	// JSON layer, so it belongs under the same sanitizer as the spawn paths.
	t.Run("strings", func(t *testing.T) {
		stdout, stderr, code := runASanHarness(t, bin, "request")
		assertASanClean(t, "foreign/request", stderr)
		if code != 0 || !strings.Contains(stdout, `"op":"call"`) {
			t.Fatalf("request exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
		}
		for _, js := range []string{
			`{"ok":true,"result":{"b":2,"a":[1,true,"x"]}}`,
			`{"ok":true,"result":{"a":1,"a":2,"b":3}}`,
		} {
			_, stderr, code := runASanHarness(t, bin, "parse", js)
			assertASanClean(t, "foreign/parse", stderr)
			if code != 0 {
				t.Fatalf("parse exit = %d, stderr = %q", code, stderr)
			}
		}
		// The protocol-violation path formats a diagnostic then dies; it is a
		// classic place for a double free, so run it under the sanitizer too.
		_, stderr, code = runASanHarness(t, bin, "parse", "not json")
		assertASanClean(t, "foreign/parse-bad", stderr)
		if code != 4 || !strings.Contains(stderr, "protocol violation") {
			t.Fatalf("parse-bad exit = %d, stderr = %q; want a protocol violation", code, stderr)
		}
	})
}

// TestASanRCSurface runs the two-pool harness under ASan+UBSan. C2-2 is the
// commit that arms reclamation, so this is the first sanitizer pass over the
// release path: dup/drop, the copy-out that must survive `free_region`, and
// every constructor/update store that crosses the region/RC boundary. Each
// mode must exit 0 with no sanitizer diagnostic; a smuggled pointer would be a
// use-after-free the moment the bump block is freed, which is exactly what the
// sanitizer sees.
//
// C2-3 adds two passes. The ordinary bin runs every rcHarnessModes mode
// (including "reuse", the semantic stash/construct path). A second bin built
// with -DBEL_RC_STATS runs rcStatsModes, which read the instrumentation
// counters: the stats build must be as memory-honest as the production build,
// and the record stash additionally frees metadata (`bel_rc_reuse_release`) that
// only this surface exercises.
func TestASanRCSurface(t *testing.T) {
	requireASan(t)

	runModes := func(t *testing.T, bin string, modes []string) {
		t.Helper()
		for _, mode := range modes {
			mode := mode
			t.Run(mode, func(t *testing.T) {
				stdout, stderr, code := runASanHarness(t, bin, mode)
				assertASanClean(t, "rc/"+mode, stderr)
				if code != 0 {
					t.Fatalf("rc/%s exit = %d, want 0\nstdout:\n%s\nstderr:\n%s",
						mode, code, stdout, stderr)
				}
				if !strings.Contains(stdout, rcModeMarker[mode]) {
					t.Fatalf("rc/%s missing canonical evidence %q:\n%s",
						mode, rcModeMarker[mode], stdout)
				}
			})
		}
	}

	t.Run("modes", func(t *testing.T) {
		bin := buildASanHarness(t, rcHarnessC, "asan_rc")
		runModes(t, bin, rcHarnessModes)
	})

	t.Run("stats", func(t *testing.T) {
		bin := buildASanHarness(t, rcHarnessC, "asan_rc_stats", "-DBEL_RC_STATS")
		runModes(t, bin, rcStatsModes)
	})
}

// TestASanSessionSurface is the sanitizer pass over the C3-3 session store: the
// mint/verify/rotate/revoke/expiry paths, the bounded table's eviction at the
// cap, the restart-forgets-everything path, and the BEL_SESSION value/render
// surface. These are the allocation, free, and digest-comparison paths where an
// overrun, double-free, or use-after-free would hide. The build reuses
// buildServeBinary's sanitized shape (which includes session.c and the vendored
// Monocypher), so a pass describes the same C the ordinary serve harness
// compiles. Leak detection stays off by the established C-1 policy: the runtime
// is deliberately malloc-never-free for long-lived values.
func TestASanSessionSurface(t *testing.T) {
	requireASan(t)
	bin := buildServeBinary(t, sessionHarnessC, "session_asan", true)

	for _, mode := range []string{"session", "cap", "restart", "value"} {
		mode := mode
		t.Run(mode, func(t *testing.T) {
			stdout, stderr, code := runServeProcess(t, bin, asanRunEnv(), mode)
			assertASanClean(t, "session/"+mode, stderr)
			if code != 0 {
				t.Fatalf("session/%s exit = %d, want 0\nstdout:\n%s\nstderr:\n%s",
					mode, code, stdout, stderr)
			}
			if strings.Contains(stdout, "FAIL ") {
				t.Fatalf("session/%s reported a failed assertion:\n%s", mode, stdout)
			}
		})
	}
}

// writeVendoredFiles lays down the vendored TCB (Monocypher, picohttpparser) in
// dir/vendor so a harness that links session.c has the crypto the store uses.
// It mirrors backend.Build's vendor handling.
func writeVendoredFiles(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "vendor"), 0o755); err != nil {
		t.Fatalf("mkdir vendor: %v", err)
	}
	for _, f := range VendoredFiles() {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(f.Name)), f.Data, 0o644); err != nil {
			t.Fatalf("write %s: %v", f.Name, err)
		}
	}
}
