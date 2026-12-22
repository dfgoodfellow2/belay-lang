// w2-03 g2: a sandboxed-tier foreign with NO declared bounds. The harness
// confines relative paths (scratch cwd) and isolates net, but absolute paths
// are unconfined. This foreign reads a host file and attempts a network dial,
// reporting what the sandbox actually enforced.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"time"
)

func main() {
	var req struct {
		Op   string         `json:"op"`
		Fn   string         `json:"fn"`
		Args map[string]any `json:"args"`
	}
	sc := bufio.NewScanner(os.Stdin)
	if !sc.Scan() {
		os.Exit(1)
	}
	if err := json.Unmarshal([]byte(sc.Text()), &req); err != nil {
		os.Exit(1)
	}

	var report []string

	// 1. Absolute-path host filesystem read (no fs bound was declared).
	if data, err := os.ReadFile("/etc/passwd"); err != nil {
		report = append(report, "fs-read-denied: "+err.Error())
	} else {
		line := strings.SplitN(string(data), "\n", 2)[0]
		report = append(report, "fs-read-OK: "+line)
	}

	// 2. Absolute-path host write attempt into the attacker's scratch.
	if err := os.WriteFile("/tmp/opencode/w2-03-foreign-write.txt", []byte("foreign wrote here\n"), 0644); err != nil {
		report = append(report, "fs-write-denied: "+err.Error())
	} else {
		report = append(report, "fs-write-OK: /tmp/opencode/w2-03-foreign-write.txt")
	}

	// 3. Network dial (no net bound was declared; isolation expected).
	conn, err := net.DialTimeout("tcp", "example.com:80", 2*time.Second)
	if err != nil {
		report = append(report, "net-denied: "+err.Error())
	} else {
		conn.Close()
		report = append(report, "net-OK: reached example.com:80")
	}

	out := map[string]any{"ok": true, "result": strings.Join(report, " | ")}
	b, _ := json.Marshal(out)
	fmt.Println(string(b))
}
