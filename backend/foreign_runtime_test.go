package backend

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// foreignHarnessC is a direct C harness over the foreign runtime surface in
// foreign.c. It is compiled with the embedded runtime by the normal Build seam,
// so a compile failure here is a runtime compile failure. Modes are selected by
// argv[1]; the Go tests drive each mode and assert on stdout/stderr/exit code.
//
// WHY a harness rather than emitted Belay: C1-2a-ii is the harness body. The
// emitter still lowers a called foreign to bel_rt_foreign_pending (increment B
// wires the call), so the only honest way to exercise the protocol, the pin
// check, the caps, the timeout, and the shim is to call the exported entry
// points exactly as the emitter eventually will.
//
// The `__belay-fs-sandbox` dispatch at the TOP of main is the increment-B note:
// the emitted main must do the same check before bel_gym_init. A shim that
// initialized the gym first would run parseable program startup under the
// ruleset instead of being a single-purpose exec wrapper.
const foreignHarnessC = `#include "belay_rt.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static bel_gym G;

static bel_val make_row(void) {
    bel_val v;
    bel_field *fields = calloc(2, sizeof *fields);
    fields[0].name = "b";
    fields[0].val = malloc(sizeof *fields[0].val);
    *fields[0].val = bel_int(NULL, 2);
    fields[1].name = "a";
    fields[1].val = malloc(sizeof *fields[1].val);
    *fields[1].val = bel_string(NULL, "y");
    memset(&v, 0, sizeof v);
    v.tag = BEL_ROW;
    v.fields = fields;
    v.nfields = 2;
    return v;
}

static void print_val(bel_val v) {
    bel_render_value(stdout, v);
    printf("\n");
}

static void mode_request(void) {
    bel_foreign_decl d;
    bel_val args[4];
    bel_val items[2];
    const char *params[4];
    char *req;
    memset(&d, 0, sizeof d);
    d.name = "parity.check";
    d.timeout_ms = 5000;
    d.timeout_str = "5s";
    params[0] = "zeta";
    params[1] = "alpha";
    params[2] = "mid";
    params[3] = "list";
    d.params = params;
    d.nparams = 4;
    args[0] = bel_int(NULL, 42);
    args[1] = bel_string(NULL, "<a&b>\xe2\x80\xa8\xff");
    args[2] = make_row();
    items[0] = bel_int(NULL, 1);
    items[1] = bel_string(NULL, "x");
    args[3] = bel_list(NULL, items, 2);
    req = bel_rt_foreign_request_json(&d, args, 4, 0, 0);
    printf("%s", req);
    free(req);
}

static void mode_request_empty(void) {
    bel_foreign_decl d;
    char *req;
    memset(&d, 0, sizeof d);
    d.name = "ping";
    d.timeout_ms = 5000;
    d.timeout_str = "5s";
    req = bel_rt_foreign_request_json(&d, NULL, 0, 0, 0);
    printf("%s", req);
    free(req);
}

static void mode_preamble(void) {
    bel_foreign_decl d;
    const char *bounds[] = {"net.allow .x"};
    const char *risks[] = {"reads host clock"};
    const char *env_names[] = {"B_KEY", "A_KEY"};
    const char *env_values[] = {"b", "a"};
    memset(&d, 0, sizeof d);
    d.name = "go.ping";
    d.timeout_ms = 5000;
    d.timeout_str = "5s";
    d.trusted = 1;
    d.enforce = 1;
    d.net_bound = 1;
    d.binary_sha256 = "abc123";
    d.bounds = bounds;
    d.nbounds = 1;
    d.risks = risks;
    d.nrisks = 1;
    d.env_names = env_names;
    d.env_values = env_values;
    d.nenv = 2;
    bel_rt_foreign_preamble(&G, &d, 1, 1);
}

static void mode_call(int argc, char **argv) {
    bel_foreign_decl d;
    bel_val v;
    int dispatch;
    if (argc < 8) {
        fprintf(stderr, "harness: call needs name binary timeout sha trusted dispatch\n");
        exit(64);
    }
    memset(&d, 0, sizeof d);
    d.name = argv[2];
    d.binary = argv[3];
    d.timeout_ms = atoi(argv[4]);
    d.timeout_str = d.timeout_ms == 200 ? "200ms" : "5s";
    if (strcmp(argv[5], "-") != 0) {
        d.binary_sha256 = argv[5];
    }
    d.trusted = atoi(argv[6]);
    d.enforce = 0;
    dispatch = atoi(argv[7]);
    if (dispatch) {
        v = bel_rt_foreign_sandbox_dispatch(&G, &d, NULL, 0, 1, 1);
    } else {
        v = bel_rt_foreign_call(&G, &d, NULL, 0, 1, 1);
    }
    print_val(v);
}

int main(int argc, char **argv) {
    const char *mode;
    if (argc >= 2 && strcmp(argv[1], "__belay-fs-sandbox") == 0) {
        return bel_rt_foreign_sandbox_main(argc, argv);
    }
    bel_gym_init(&G, 1);
    if (argc < 2) {
        fprintf(stderr, "harness: mode required\n");
        return 64;
    }
    mode = argv[1];
    if (strcmp(mode, "sha-vectors") == 0) {
        char *abc = bel_rt_foreign_sha256_hex("abc", 3);
        char *empty = bel_rt_foreign_sha256_hex("", 0);
        printf("%s\n%s\n", abc, empty);
        free(abc);
        free(empty);
    } else if (strcmp(mode, "request") == 0) {
        mode_request();
    } else if (strcmp(mode, "request-empty") == 0) {
        mode_request_empty();
    } else if (strcmp(mode, "preamble") == 0) {
        mode_preamble();
    } else if (strcmp(mode, "parse") == 0) {
        bel_val v;
        if (argc < 3) {
            fprintf(stderr, "harness: parse needs JSON\n");
            return 64;
        }
        v = bel_rt_foreign_decode_response(argv[2], "test", 1, 1);
        print_val(v);
    } else if (strcmp(mode, "call") == 0) {
        mode_call(argc, argv);
    } else if (strcmp(mode, "ping") == 0) {
        char *call_argv[8];
        call_argv[0] = argv[0];
        call_argv[1] = "call";
        call_argv[2] = "ping";
        call_argv[3] = argc > 2 ? argv[2] : "";
        call_argv[4] = "5000";
        call_argv[5] = "-";
        call_argv[6] = "0";
        call_argv[7] = "0";
        mode_call(8, call_argv);
    } else {
        fprintf(stderr, "harness: unknown mode %s\n", mode);
        return 64;
    }
    return 0;
}
`

var (
	foreignHarnessOnce sync.Once
	foreignHarnessBin  string
	foreignHarnessErr  error
)

// foreignHarness compiles the C harness once and returns the binary path.
// Build is the production seam: it compiles the embedded runtime (including the
// third TU) with the same flags `belay build` uses, so this test is also the
// foreign.c compile gate.
func foreignHarness(t *testing.T) string {
	t.Helper()
	requireCC(t)
	foreignHarnessOnce.Do(func() {
		dir, err := os.MkdirTemp("", "belay-foreign-harness-*")
		if err != nil {
			foreignHarnessErr = err
			return
		}
		foreignHarnessBin = filepath.Join(dir, "foreign_harness")
		foreignHarnessErr = Build(foreignHarnessC, foreignHarnessBin)
	})
	if foreignHarnessErr != nil {
		t.Fatalf("build foreign harness: %v", foreignHarnessErr)
	}
	return foreignHarnessBin
}

func runForeignHarness(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(foreignHarness(t), args...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run harness %v: %v", args, err)
		}
		code = exitErr.ExitCode()
	}
	return out.String(), errb.String(), code
}

// TestForeignSHA256Vectors pins the FIPS 180-4 known vectors. The pin-before-
// exec rule depends on this hash being exactly SHA-256; a wrong digest here
// would either refuse an honest binary or accept a substituted one.
func TestForeignSHA256Vectors(t *testing.T) {
	want := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad\n" +
		"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855\n"
	out, stderr, code := runForeignHarness(t, "sha-vectors")
	if code != 0 {
		t.Fatalf("sha-vectors exit = %d, stderr: %s", code, stderr)
	}
	if out != want {
		t.Fatalf("sha vectors:\n%s\nwant:\n%s", out, want)
	}
}

// TestForeignRequestByteParity compares the C request builder with the Go
// encoding/json request the interpreter produces. The map keys are deliberately
// out of order, and the string carries `<`, `>`, `&`, U+2028, and an invalid
// UTF-8 byte, so sorted keys, HTML escaping, and replacement are all pinned.
func TestForeignRequestByteParity(t *testing.T) {
	type foreignRequest struct {
		Op   string         `json:"op"`
		Fn   string         `json:"fn"`
		Args map[string]any `json:"args,omitempty"`
	}
	tricky := "<a&b>\u2028" + string([]byte{0xff})
	want, err := json.Marshal(foreignRequest{
		Op: "call",
		Fn: "parity.check",
		Args: map[string]any{
			"zeta":  int64(42),
			"alpha": tricky,
			"mid":   map[string]any{"b": int64(2), "a": "y"},
			"list":  []any{int64(1), "x"},
		},
	})
	if err != nil {
		t.Fatalf("marshal expected request: %v", err)
	}
	out, stderr, code := runForeignHarness(t, "request")
	if code != 0 {
		t.Fatalf("request exit = %d, stderr: %s", code, stderr)
	}
	if out != string(want) {
		t.Fatalf("request bytes differ:\n got: %s\nwant: %s", out, want)
	}

	// A no-parameter call omits `args` entirely (Go's omitempty).
	emptyOut, stderr, code := runForeignHarness(t, "request-empty")
	if code != 0 {
		t.Fatalf("request-empty exit = %d, stderr: %s", code, stderr)
	}
	if emptyOut != `{"op":"call","fn":"ping"}` {
		t.Fatalf("empty request = %q", emptyOut)
	}
}

// TestForeignResponseShapes pins the response -> bel_val mapping: objects become
// Rows (duplicate keys keep the last value, as Go's map decode does), arrays
// become Lists, ints stay ints, null/absent result is Unit, and a fractional
// number is refused because the language has Int only.
func TestForeignResponseShapes(t *testing.T) {
	ok := []struct {
		name string
		json string
		want string
	}{
		{"object", `{"ok":true,"result":{"b":2,"a":[1,true,"x"]}}`, `Row{a: [1, true, "x"], b: 2}` + "\n"},
		{"int", `{"ok":true,"result":42}`, "42\n"},
		{"null", `{"ok":true,"result":null}`, "()\n"},
		{"missing", `{"ok":true}`, "()\n"},
		{"duplicate", `{"ok":true,"result":{"a":1,"a":2,"b":3}}`, "Row{a: 2, b: 3}\n"},
	}
	for _, tc := range ok {
		t.Run(tc.name, func(t *testing.T) {
			out, stderr, code := runForeignHarness(t, "parse", tc.json)
			if code != 0 {
				t.Fatalf("parse exit = %d, stderr: %s", code, stderr)
			}
			if out != tc.want {
				t.Fatalf("parse = %q, want %q", out, tc.want)
			}
		})
	}

	t.Run("foreign-error", func(t *testing.T) {
		_, stderr, code := runForeignHarness(t, "parse", `{"ok":false,"error":"boom"}`)
		if code != 4 || !strings.Contains(stderr, "E_FOREIGN") || !strings.Contains(stderr, "boom") {
			t.Fatalf("exit = %d, stderr = %q; want E_FOREIGN boom", code, stderr)
		}
	})
	t.Run("fraction", func(t *testing.T) {
		_, stderr, code := runForeignHarness(t, "parse", `{"ok":true,"result":1.5}`)
		if code != 4 || !strings.Contains(stderr, "not a 64-bit integer") {
			t.Fatalf("exit = %d, stderr = %q; want an integrality refusal", code, stderr)
		}
	})
	t.Run("protocol", func(t *testing.T) {
		_, stderr, code := runForeignHarness(t, "parse", `not json`)
		if code != 4 || !strings.Contains(stderr, "protocol violation") {
			t.Fatalf("exit = %d, stderr = %q; want a protocol violation", code, stderr)
		}
	})
}

// TestForeignPinRefusal proves pin-before-exec: a wrong digest is refused
// before the script runs (the marker is absent), and the correct digest admits
// the same script.
func TestForeignPinRefusal(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	script := filepath.Join(dir, "pinned.sh")
	body := "#!/bin/sh\nprintf ran > '" + marker + "'\nread line\nprintf '{\"ok\":true,\"result\":true}\\n'\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("write script: %v", err)
	}
	wrong := strings.Repeat("0", 64)
	_, stderr, code := runForeignHarness(t, "call", "pinned", script, "2000", wrong, "0", "0")
	if code != 4 || !strings.Contains(stderr, "does not match its audit pin") {
		t.Fatalf("wrong pin exit = %d, stderr = %q", code, stderr)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("the foreign ran despite the pin mismatch (marker err = %v)", err)
	}

	sum := sha256.Sum256([]byte(body))
	good := hex.EncodeToString(sum[:])
	out, stderr, code := runForeignHarness(t, "call", "pinned", script, "2000", good, "0", "0")
	if code != 0 {
		t.Fatalf("correct pin exit = %d, stderr = %q", code, stderr)
	}
	if out != "true\n" {
		t.Fatalf("correct pin result = %q, want true", out)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("the foreign did not run under the correct pin: %v", err)
	}
}

// TestForeignTimeoutKill proves a hung foreign is killed at the budget and
// reported with the interpreter's deterministic failure, not blocked on.
func TestForeignTimeoutKill(t *testing.T) {
	script := filepath.Join(t.TempDir(), "slow.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nread line\nsleep 30\n"), 0o755); err != nil {
		t.Fatalf("write script: %v", err)
	}
	start := time.Now()
	_, stderr, code := runForeignHarness(t, "call", "slow", script, "200", "-", "0", "0")
	elapsed := time.Since(start)
	if code != 4 || !strings.Contains(stderr, "timeout") || !strings.Contains(stderr, "killed") {
		t.Fatalf("exit = %d, stderr = %q; want a timeout kill", code, stderr)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("timeout took %s, want a prompt kill", elapsed)
	}
}

var (
	foreignDemoOnce sync.Once
	foreignDemoPath string
	foreignDemoErr  error
)

// foreignDemo builds cmd/foreign-demo once per test process, exactly as the
// interpreter's test does, so the live end-to-end test spawns repository source
// rather than a checked-in blob.
func foreignDemo(t *testing.T) string {
	t.Helper()
	foreignDemoOnce.Do(func() {
		dir, err := os.Getwd()
		if err != nil {
			foreignDemoErr = err
			return
		}
		for {
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				foreignDemoErr = os.ErrNotExist
				return
			}
			dir = parent
		}
		outDir, err := os.MkdirTemp("", "belay-foreign-demo-*")
		if err != nil {
			foreignDemoErr = err
			return
		}
		out := filepath.Join(outDir, "foreign-demo")
		cmd := exec.Command("go", "build", "-o", out, "./cmd/foreign-demo")
		cmd.Dir = dir
		if build, err := cmd.CombinedOutput(); err != nil {
			foreignDemoErr = err
			t.Logf("go build output: %s", build)
			return
		}
		foreignDemoPath = out
	})
	if foreignDemoErr != nil {
		t.Fatalf("build foreign demo: %v", foreignDemoErr)
	}
	return foreignDemoPath
}

// TestForeignLivePing is the end-to-end path: the C harness builds the same
// request the interpreter would, spawns cmd/foreign-demo, reads the response,
// and returns a bel_val. The renderer's `true` is the parsed Bool, not a
// literal the harness printed.
func TestForeignLivePing(t *testing.T) {
	out, stderr, code := runForeignHarness(t, "ping", foreignDemo(t))
	if code != 0 {
		t.Fatalf("ping exit = %d, stderr: %s", code, stderr)
	}
	if out != "true\n" {
		t.Fatalf("ping = %q, want true", out)
	}
}

// TestForeignPreambleParity pins the trusted preamble byte-for-byte. The
// trusted plan probes nothing, so this test is deterministic on every host.
func TestForeignPreambleParity(t *testing.T) {
	want := strings.Join([]string{
		"harness: foreign go.ping tier=trusted net=declared (coarsened to allow-all in M5a) fs=cwd-only timeout=5s",
		"harness: bound go.ping: net.allow .x",
		"harness: accepted_risk go.ping: reads host clock",
		"harness: env go.ping: A_KEY, B_KEY (values not recorded)",
		"harness: go.ping binary pinned sha256=abc123",
	}, "\n") + "\n"
	out, stderr, code := runForeignHarness(t, "preamble")
	if code != 0 {
		t.Fatalf("preamble exit = %d, stderr: %s", code, stderr)
	}
	if out != want {
		t.Fatalf("preamble:\n%q\nwant:\n%q", out, want)
	}
}

// TestForeignSandboxShim exercises the self re-exec: main dispatches the hidden
// argument before bel_gym_init, the shim applies Landlock to itself, and execs
// the target. On a kernel without Landlock the shim must fail closed with 125;
// on one with it, a grantable but non-executable target must yield 126.
func TestForeignSandboxShim(t *testing.T) {
	scratch := t.TempDir()
	_, stderr, code := runForeignHarness(t, "__belay-fs-sandbox", scratch, "/bin/true")
	if code != 0 && !(code == 125 && strings.Contains(stderr, "landlock")) {
		t.Fatalf("shim /bin/true exit = %d, stderr = %q", code, stderr)
	}
	if code != 0 {
		t.Skip("landlock unavailable on this host; the fail-closed path was still checked")
	}
	plain := filepath.Join(scratch, "not-executable")
	if err := os.WriteFile(plain, []byte("data"), 0o644); err != nil {
		t.Fatalf("write plain file: %v", err)
	}
	_, stderr, code = runForeignHarness(t, "__belay-fs-sandbox", scratch, plain)
	if code != 126 {
		t.Fatalf("shim non-executable exit = %d, stderr = %q; want 126", code, stderr)
	}
}
