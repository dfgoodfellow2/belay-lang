//go:build linux

package interp

// RUN-4 self-confinement tests. The degradation notes are unit-pinned for ABI
// 0, 3, and 4. The probe test re-execs the test binary so the irreversible
// ruleset applies to a child, then asserts the kernel blocks writes outside the
// declared root and (on ABI >= 4) binds outside the granted port.

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestLinuxConfinementStatusNotes pins the loud degradation strings: an old
// kernel is paths-only, an ABI 1-3 kernel confines paths but not ports, and
// ABI 4 is the full tier.
func TestLinuxConfinementStatusNotes(t *testing.T) {
	none := linuxConfinementStatus(0, true)
	if none.Applied || none.Mechanism != "path-check" {
		t.Fatalf("abi 0 status = %+v, want path-check and not applied", none)
	}
	if !strings.Contains(none.Note, "landlock unavailable") {
		t.Fatalf("abi 0 note = %q, want the landlock-unavailable line", none.Note)
	}

	old := linuxConfinementStatus(3, true)
	if old.Mechanism != "landlock" || old.PortRuled {
		t.Fatalf("abi 3 status = %+v, want landlock without a port rule", old)
	}
	if !strings.Contains(old.Note, "ABI 4") {
		t.Fatalf("abi 3 note = %q, want the ABI-4 port-pin explanation", old.Note)
	}

	full := linuxConfinementStatus(4, true)
	if full.Mechanism != "landlock" || !full.PortRuled {
		t.Fatalf("abi 4 status = %+v, want landlock with a port rule", full)
	}
	if full.Note != "" {
		t.Fatalf("abi 4 note = %q, want no degradation", full.Note)
	}
}

// TestSelfConfineBlocksOutsideWrites is the kernel backstop probe. On a
// Landlock-capable kernel the child writes inside the granted root, fails to
// write outside it, and (ABI >= 4) can bind only the granted port.
func TestSelfConfineBlocksOutsideWrites(t *testing.T) {
	if !landlockAvailable() {
		t.Skip("landlock is unavailable on this kernel; the paths-only note is pinned by TestLinuxConfinementStatusNotes")
	}
	abi := landlockVersion()

	root := t.TempDir()
	outside := t.TempDir()
	dbPath := filepath.Join(root, "app.sqlite")
	if err := os.WriteFile(dbPath, []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}
	port := freeTCPPort(t)

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, selfConfineProbeArg, root, outside, dbPath, strconv.Itoa(port))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("self-confine probe failed: %v\n%s", err, out)
	}
	var res probeResult
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("probe output = %q: %v", out, err)
	}
	if res.Error != "" {
		t.Fatalf("probe reported: %s", res.Error)
	}
	if !res.Applied {
		t.Fatalf("probe did not apply a ruleset (abi %d, note %q)", res.ABI, res.Note)
	}
	if !res.Inside {
		t.Fatal("post-confinement write inside the declared root failed")
	}
	if !res.OutsideBlocked {
		t.Fatal("post-confinement write outside the declared root succeeded; the kernel did not confine it")
	}
	if abi >= 4 {
		if !res.PortRuled {
			t.Fatalf("ABI %d probe did not install a port rule", abi)
		}
		if !res.BindGranted {
			t.Fatal("the granted bind port was refused after confinement")
		}
		if !res.BindDenied {
			t.Fatal("binding an ungranted port succeeded; the ABI-4 port pin did not apply")
		}
	} else {
		t.Logf("landlock ABI %d: filesystem confinement is pinned; the bindable-port rule needs ABI 4 (the degradation note covers it)", abi)
	}
}

// freeTCPPort asks the kernel for a currently free loopback port, then releases
// it for the probe. A lost race is a test failure, not a silent pass.
func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}
