//go:build js && wasm

// Command wasm is the Belay site's check bridge compiled for the browser.
// It is a thin, UI-agnostic shell: it registers exactly one global function,
// belayCheck(name, src), which returns the JSON produced by
// checkbridge.CheckJSON. No DOM access, no site state, no network calls.
//
// JavaScript convention:
//   - success: a JSON string {"diagnostics":[...]} (possibly empty array)
//   - failure: a JSON string {"error":"..."} (bad arguments or internal error)
//
// Build with GOOS=js GOARCH=wasm; the site build does this automatically
// (see sitegen/main.go buildWasm), emitting check.wasm + wasm_exec.js into
// public/assets/.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"syscall/js"

	"github.com/belay-lang/belay/sitegen/checkbridge"
)

// keep the callback alive for the lifetime of the program.
var belayCheckFunc js.Func

func main() {
	belayCheckFunc = js.FuncOf(belayCheck)
	js.Global().Set("belayCheck", belayCheckFunc)
	select {}
}

func belayCheck(this js.Value, args []js.Value) (result any) {
	defer func() {
		if r := recover(); r != nil {
			result = errorJSON(fmt.Sprintf("belayCheck: panic: %v", r))
		}
	}()
	if len(args) != 2 || args[0].Type() != js.TypeString || args[1].Type() != js.TypeString {
		return errorJSON("belayCheck(name, src): want two string arguments")
	}
	out, err := checkbridge.CheckJSON(args[0].String(), args[1].String())
	if err != nil {
		return errorJSON("belayCheck: " + err.Error())
	}
	return out
}

func errorJSON(msg string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(struct {
		Error string `json:"error"`
	}{Error: msg})
	// Encode always appends a newline; trim it via slicing so callers get a
	// single compact JSON value just like CheckJSON.
	s := buf.String()
	if len(s) > 0 && s[len(s)-1] == '\n' {
		s = s[:len(s)-1]
	}
	return s
}
