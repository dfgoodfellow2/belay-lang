package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestWave3FourDoorsAgree is the M30 one-gate regression, extended by M40/F4 to
// the fourth door: the wave-3 fixtures that `belay check` rejects must be
// rejected identically by `belay run` (before execution), fail `belay test`,
// and fail `belay build` without emitting a binary. The static gate, the
// execute door, the CI door, and the native-build door share one obligation
// surface; before M40 build lowered with a bare check and was silently green.
func TestWave3FourDoorsAgree(t *testing.T) {
	requireZ3CLI(t)
	reject := map[string]string{
		"w3_no_cap_print":      "E_NO_CAP",
		"w3_no_cap_int":        "E_NO_CAP",
		"w3_spawn_requires":    "E_COUNTEREXAMPLE",
		"w3_dup_launder":       "E_COLLISION",
		"w3_dup_fs_sink":       "E_COLLISION",
		"w3_dup_hidden_main":   "E_COLLISION",
		"w3_call_requires":     "E_COUNTEREXAMPLE",
		"w3_get_safety":        "E_GET_SAFETY",
		"w3_world_reserved":    "E_COLLISION",
		"w3_world_reserved_fs": "E_COLLISION",
		"w3_net_world":         "E_WORLD",
		"w3_iface_violated":    "E_COUNTEREXAMPLE",
		"w3_impl_violated":     "E_COUNTEREXAMPLE",
		"w3_mig_dotted_stale":  "E_UNMATCHED_WORD",
	}
	for name, want := range reject {
		name, want := name, want
		t.Run(name, func(t *testing.T) {
			path := filepath.Join("..", "..", "testdata", "redteam", name+".belay")

			checkCode, _, checkErr := runCLI(t, "", "check", path)
			if checkCode != 2 {
				t.Fatalf("check exit = %d, want 2 (stderr %q)", checkCode, checkErr)
			}
			checkList := decodeErrList(t, checkErr)
			if len(checkList) == 0 || string(checkList[0].Code) != want {
				t.Fatalf("check diagnostics = %v, want first %s", checkList, want)
			}

			runCode, runOut, runErr := runCLI(t, "", "run", path)
			if runCode != 2 {
				t.Fatalf("run exit = %d, want 2 before executing (stdout %q stderr %q)", runCode, runOut, runErr)
			}
			runList := decodeErrList(t, runErr)
			if len(runList) == 0 || string(runList[0].Code) != want {
				t.Fatalf("run diagnostics = %v, want first %s (the doors disagree)", runList, want)
			}

			testCode, _, _ := runCLI(t, "", "test", path)
			if testCode != 1 {
				t.Fatalf("test exit = %d, want 1 (the CI door must reject too)", testCode)
			}

			// The fourth door (M40/F4). No C compiler is needed: the gate
			// rejects before lowering. A rejected program must also leave no
			// binary behind, so a stale invocation cannot be mistaken for a
			// successful build.
			out := filepath.Join(t.TempDir(), "prog")
			buildCode, buildOut, buildErr := runCLI(t, "", "build", path, "-o", out)
			if buildCode != 2 {
				t.Fatalf("build exit = %d, want 2 (stdout %q stderr %q)", buildCode, buildOut, buildErr)
			}
			if buildOut != "" {
				t.Fatalf("build stdout = %q, want empty", buildOut)
			}
			if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("build emitted %s for a rejected program (stat err = %v)", out, err)
			}
		})
	}

	// The two positive controls prove the gate does not over-reject.
	for _, name := range []string{"w3_impl_provable", "w3_mig_dotted"} {
		name := name
		t.Run(name, func(t *testing.T) {
			path := filepath.Join("..", "..", "testdata", "redteam", name+".belay")
			if code, _, stderr := runCLI(t, "", "check", path); code != 0 {
				t.Fatalf("check exit = %d, want 0 (stderr %q)", code, stderr)
			}
			if code, stdout, _ := runCLI(t, "", "test", path); code != 0 {
				t.Fatalf("test exit = %d, want 0 (stdout %q)", code, stdout)
			}
		})
	}
}
