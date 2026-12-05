// Command foreign-demo is Belay's fixture foreign binary: a tiny, honest
// foreign that speaks the harness protocol.
//
// Protocol: one line-delimited JSON request on stdin, one JSON response on
// stdout, one request per process invocation.
//
//	{"op":"call","fn":"<name>","args":{"<param>":<json>}}
//	{"ok":true,"result":<json>}  or  {"ok":false,"error":"..."}
//
// It implements three functions, chosen so the harness's enforcement can be
// observed rather than asserted:
//
//	ping                     -> true; proves the protocol round-trips
//	try_net                  -> attempts an HTTP GET; fails when no network exists
//	read_file(path:String)   -> reads a relative file; the harness sets cwd to
//	                            a fresh empty scratch directory
//
// The binary is intentionally not security code. It is the canary the tests
// use to show that the sandbox actually blocks what the declaration says is
// blocked.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type request struct {
	Op   string                     `json:"op"`
	Fn   string                     `json:"fn"`
	Args map[string]json.RawMessage `json:"args"`
}

type response struct {
	OK     bool   `json:"ok"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

func main() {
	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadBytes('\n')
	if err != nil && len(strings.TrimSpace(string(line))) == 0 {
		emit(response{Error: "protocol: no request on stdin"})
		return
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		emit(response{Error: "protocol: " + err.Error()})
		return
	}
	if req.Op != "call" {
		emit(response{Error: "protocol: unknown op " + fmt.Sprintf("%q", req.Op)})
		return
	}
	// The harness sends the full declared foreign name (`go.ping`,
	// `net.to`, ...). This demo strips the namespace prefix so one binary can
	// back several declarations; the protocol itself carries the name
	// verbatim, and a real foreign decides its own dispatch.
	fn := req.Fn
	if i := strings.LastIndexByte(fn, '.'); i >= 0 {
		fn = fn[i+1:]
	}
	switch fn {
	case "ping":
		emit(response{OK: true, Result: true})
	case "try_net":
		emit(tryNet())
	case "read_file":
		emit(readFile(req.Args))
	case "claim":
		emit(response{OK: true, Result: map[string]any{"name": "oats", "kcal": 120}})
	case "claim_missing":
		emit(response{OK: true, Result: map[string]any{"name": "oats"}})
	case "claim_wrong":
		emit(response{OK: true, Result: map[string]any{"name": "oats", "kcal": "lots"}})
	case "claim_extra":
		emit(response{OK: true, Result: map[string]any{"name": "oats", "kcal": 120, "smuggled": 1}})
	default:
		emit(response{Error: "unknown fn " + fmt.Sprintf("%q", req.Fn)})
	}
}

// tryNet attempts a real HTTP request. Under the sandboxed tier the network
// namespace has no route, so this fails; under the trusted tier it behaves
// like any other process on the host.
func tryNet() response {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://example.com/")
	if err != nil {
		return response{Error: "network unavailable: " + err.Error()}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return response{OK: true, Result: fmt.Sprintf("net-ok: HTTP %d", resp.StatusCode)}
}

// readFile reads a path relative to the process's working directory. It
// refuses absolute paths and `..` escapes on its own, but the harness is what
// makes the cwd an empty scratch tree; this function does not claim to be the
// enforcement.
func readFile(args map[string]json.RawMessage) response {
	var path string
	if err := json.Unmarshal(args["path"], &path); err != nil {
		return response{Error: "read_file: path argument must be a string"}
	}
	if path == "" {
		return response{Error: "read_file: empty path"}
	}
	if filepath.IsAbs(path) {
		return response{Error: "read_file: absolute paths are outside the scratch cwd"}
	}
	clean := filepath.Clean(path)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return response{Error: "read_file: path escapes the scratch cwd"}
	}
	data, err := os.ReadFile(clean)
	if err != nil {
		return response{Error: "read_file: " + err.Error()}
	}
	return response{OK: true, Result: string(data)}
}

func emit(resp response) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(resp)
}
