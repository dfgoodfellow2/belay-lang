package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// This file is M40 batch 3 at the CLI boundary: the contract union and the
// order-independent whole-program discharge check must hold at the same door a
// human or CI uses. The four red-team fixtures pin both halves through
// `belay check --world local`:
//
//   - w40_impl_stronger_requires: the impl promises smt.ge(n, 10) while the
//     interface promises smt.ge(n, 0); a caller passing 0 must prove the
//     stronger implementor obligation, so the union is E_COUNTEREXAMPLE.
//   - w40_impl_only_requires: the interface promises nothing; the sole impl
//     promises smt.ge(n, 0) and drops its field guard. The caller passes -5,
//     so the impl obligation is E_COUNTEREXAMPLE.
//   - w40_multiple_impl_discharge and _reordered: one implementor drops a
//     guard, the other does not. The call obligation is non-linear, so the
//     solver is undecided; the whole-program OR of RequiresDischarge markers
//     must be true regardless of declaration order, making both E_UNKNOWN.
//
// The M34 positives are pinned alongside: the union must not over-reject a
// caller that establishes every declared precondition, and a proved M33
// discharge must keep its green result.

// m40DischargeCase names one fixture and the verdict its sidecar also pins.
type m40DischargeCase struct {
	name string
	code belayerr.Code
}

// TestM40DischargeFixturesAreEnforced drives each red-team fixture through the
// real check door. A fixture named in testdata/redteam declares its own project
// world, so `--world local` is required; without it the signature would be
// rejected as E_WORLD before the discharge question is ever asked.
func TestM40DischargeFixturesAreEnforced(t *testing.T) {
	requireZ3CLI(t)
	cases := []m40DischargeCase{
		{"w40_impl_stronger_requires.belay", belayerr.ECounterexample},
		{"w40_impl_only_requires.belay", belayerr.ECounterexample},
		{"w40_multiple_impl_discharge.belay", belayerr.EUnknown},
		{"w40_multiple_impl_discharge_reordered.belay", belayerr.EUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, "", "check", "--world", "local", fixture(filepath.Join("redteam", tc.name)))
			if code != 2 {
				t.Fatalf("exit = %d, want 2 (stdout %q stderr %q)", code, stdout, stderr)
			}
			list := decodeErrList(t, stderr)
			if len(list) != 1 {
				t.Fatalf("diagnostics = %v, want exactly one", list)
			}
			if list[0].Code != tc.code {
				t.Fatalf("code = %s, want %s (message %q)", list[0].Code, tc.code, list[0].Msg)
			}
			if !strings.Contains(list[0].Msg, "AcctSource.fetch") {
				t.Errorf("message = %q, want the dotted callee AcctSource.fetch", list[0].Msg)
			}
		})
	}
}

// TestM40M34PositivesStayGreen is the over-rejection guard. The contract union
// is deliberately conservative, but it must not turn a caller that proves every
// declared precondition into an error: iface_requires_ok establishes the
// interface requirement, and open_account keeps its M33 field-claim discharge.
func TestM40M34PositivesStayGreen(t *testing.T) {
	requireZ3CLI(t)
	cases := []struct {
		name string
		args []string
	}{
		{
			name: "iface_requires_ok",
			args: []string{"check", "--world", "local", fixture(filepath.Join("m34", "iface_requires_ok.belay"))},
		},
		{
			name: "open_account",
			args: []string{"check", fixture(filepath.Join("types", "open_account.belay"))},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, "", tc.args...)
			if code != 0 {
				t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
			}
			if strings.Contains(stdout, "field_checks") {
				t.Errorf("positive control emitted a runtime guard: %s", stdout)
			}
		})
	}
}

// m40SidecarWorldFixture is a clean program that declares a project world and a
// signature naming a capability only that world provides. Under the CLI default
// (`demo`) the signature is E_WORLD; under `local` it checks clean. No proof
// obligation is involved, so this test needs no solver.
const m40SidecarWorldFixture = `capability AcctStore: AcctSource

interface AcctSource read {
  fn fetch(n: Int) -> Int
}

fn drain(src: AcctSource) -> Int {
  src.fetch(0)
}

world local {
  fs_root: "/tmp/belay-m40-sidecar-fs"
  capability AcctStore: AcctSource
}

fn main() -> Int {
  0
}
`

// TestM40SidecarWorldIsConsumed proves the `world` sidecar field reaches the
// gate. The same fixture and the same `ok` expectation are run twice: without
// `world` the default `demo` rejects the signature (E_WORLD), and with
// `world: "local"` the check is green. Dropping the field during expectation
// regeneration would silently turn every project-world fixture into E_WORLD,
// which is exactly what this test makes visible.
func TestM40SidecarWorldIsConsumed(t *testing.T) {
	dir := t.TempDir()
	const fixtureName = "local_world.belay"
	if err := os.WriteFile(filepath.Join(dir, fixtureName), []byte(withModuleHeader(fixtureName, m40SidecarWorldFixture)), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	sidecar := filepath.Join(dir, fixtureName+".expect")

	writeSidecar := func(world string) {
		t.Helper()
		exp := corpusExpectation{Tool: "check", Expect: "ok", World: world}
		data, err := json.Marshal(exp)
		if err != nil {
			t.Fatalf("encode sidecar: %v", err)
		}
		if err := os.WriteFile(sidecar, append(data, '\n'), 0o644); err != nil {
			t.Fatalf("write sidecar: %v", err)
		}
	}

	// Without `world`, the gate uses `demo` and the signature names a
	// capability the world does not provide.
	writeSidecar("")
	code, stdout, stderr := runCLI(t, "", "test", "--corpus", dir)
	if code != 1 {
		t.Fatalf("without world: exit = %d, want 1 (stdout %q stderr %q)", code, stdout, stderr)
	}
	sum := decodeTestSummary(t, stdout)
	rec, ok := findTest(sum, fixtureName)
	if !ok {
		t.Fatalf("no corpus record in %s", stdout)
	}
	if rec.Verdict != testFail || !strings.Contains(rec.Reason, "E_WORLD") {
		t.Fatalf("record = %+v, want a fail naming E_WORLD", rec)
	}

	// With `world: "local"`, the same bytes pass. This is the proof that the
	// sidecar field is consumed rather than ignored.
	writeSidecar("local")
	code, stdout, stderr = runCLI(t, "", "test", "--corpus", dir)
	if code != 0 {
		t.Fatalf("with world local: exit = %d, want 0 (stdout %q stderr %q)", code, stdout, stderr)
	}
	sum = decodeTestSummary(t, stdout)
	rec, ok = findTest(sum, fixtureName)
	if !ok {
		t.Fatalf("no corpus record with world local in %s", stdout)
	}
	if rec.Verdict != testPass {
		t.Fatalf("record = %+v, want a pass under world local", rec)
	}
	if sum.Counts.Fail != 0 {
		t.Fatalf("counts = %+v, want no failures", sum.Counts)
	}
}
