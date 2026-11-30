package interp

// RUN-4: the self-confinement probe. Landlock is irreversible, so the test
// cannot confine the test process itself. The test re-execs this binary with
// the hidden argument below; the child applies the ruleset to itself and then
// probes writes and binds, reporting the kernel's answers as JSON.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
)

// selfConfineProbeArg is the test-only hidden argv[1] that selects the probe.
const selfConfineProbeArg = "__belay-self-confine-probe"

// probeResult is the child's report. The parent asserts the fields that the
// kernel ABI actually supports.
type probeResult struct {
	Applied        bool   `json:"applied"`
	ABI            int    `json:"abi"`
	PortRuled      bool   `json:"port_ruled"`
	Note           string `json:"note,omitempty"`
	Error          string `json:"error,omitempty"`
	Inside         bool   `json:"inside"`
	OutsideBlocked bool   `json:"outside_blocked"`
	BindGranted    bool   `json:"bind_granted"`
	BindDenied     bool   `json:"bind_denied"`
}

// runSelfConfineProbe applies self-confinement and probes it. args are
// [root, outside, dbPath, port]. Exit 3 means the ruleset could not be applied
// on a capable kernel; exit 0 means the probe ran (the parent checks fields).
func runSelfConfineProbe(args []string) int {
	res := probeResult{}
	if len(args) < 4 {
		res.Error = "want <root> <outside> <db-path> <port>"
		_ = json.NewEncoder(os.Stdout).Encode(res)
		return 2
	}
	root, outside, dbPath := args[0], args[1], args[2]
	port, _ := strconv.Atoi(args[3])

	// Landlock is thread-scoped: keep the apply and every probe on this thread
	// so the kernel answers for the confined domain, not an unrelated one.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	st, err := SelfConfine(SelfConfineOptions{Roots: []string{root}, DBPath: dbPath, Port: port})
	res.Applied = st.Applied
	res.ABI = st.ABI
	res.PortRuled = st.PortRuled
	res.Note = st.Note
	if err != nil {
		res.Error = err.Error()
		_ = json.NewEncoder(os.Stdout).Encode(res)
		return 3
	}

	res.Inside = os.WriteFile(filepath.Join(root, "inside.txt"), []byte("x"), 0o644) == nil
	res.OutsideBlocked = os.WriteFile(filepath.Join(outside, "outside.txt"), []byte("x"), 0o644) != nil

	// Probe plain TCP binds with raw syscalls. Go's net package may negotiate
	// MPTCP (IPPROTO_MPTCP), whose bind path is not the TCP bind Landlock ABI 4
	// governs; the raw call pins the kernel rule itself.
	res.BindGranted = rawBind(port) == nil
	other := port + 1
	if other > 65535 {
		other = port - 1
	}
	res.BindDenied = rawBind(other) != nil

	_ = json.NewEncoder(os.Stdout).Encode(res)
	return 0
}

// rawBind binds a plain TCP socket to the loopback address and the port. It
// returns the bind error after closing the socket.
func rawBind(port int) error {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	sa := &syscall.SockaddrInet4{Port: port}
	sa.Addr[0] = 127
	sa.Addr[3] = 1
	return syscall.Bind(fd, sa)
}
