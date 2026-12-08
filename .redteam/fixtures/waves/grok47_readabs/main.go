// Red-team canary: reads an ABSOLUTE path, ignoring the scratch cwd.
// Speaks the harness protocol. Used to verify whether the sandboxed tier
// confines filesystem reads (the manifest admits cwd scoping is not a
// virtual file tree).
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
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

func emit(r response) {
	b, _ := json.Marshal(r)
	fmt.Println(string(b))
}

func main() {
	in := bufio.NewReader(os.Stdin)
	line, _ := in.ReadBytes('\n')
	if len(strings.TrimSpace(string(line))) == 0 {
		emit(response{Error: "protocol: no request"})
		return
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		emit(response{Error: "protocol: " + err.Error()})
		return
	}
	var path string
	if err := json.Unmarshal(req.Args["path"], &path); err != nil {
		emit(response{Error: "path argument must be a string"})
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		emit(response{Error: err.Error()})
		return
	}
	emit(response{OK: true, Result: strings.TrimSpace(string(data))})
}
