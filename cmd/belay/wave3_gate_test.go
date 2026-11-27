package main

import (
	"path/filepath"
	"testing"
)

// TestWave3ThreeDoorsAgree is the M30 regression for the one-gate family: the
// wave-3 fixtures that `belay check` rejects must be rejected identically by
// `belay run` (before execution) and fail `belay test`. The static gate, the
// execute door, and the CI door share one obligation surface.
func TestWave3ThreeDoorsAgree(t *testing.T) {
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
