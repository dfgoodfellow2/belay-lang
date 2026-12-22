// Package checkbridge is the site's single check path into the Belay
// compiler (an in-module import of check, syntax, and errors). It is
// platform-neutral Go (stdlib + the imported checker only) so the native
// build-time gate and the browser WASM shell run the exact same code: prepend
// a module header when the snippet lacks one, parse with syntax.Parse, and
// check with check.Check.
package checkbridge

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Diagnostic is one compiler diagnostic in the fields the site and the
// playground render. It is derived from the live check result, never
// hand-copied.
type Diagnostic struct {
	Line  int      `json:"line"`
	Col   int      `json:"col"`
	Code  string   `json:"code"`
	Msg   string   `json:"msg"`
	Hints []string `json:"hints"`
}

// Diagnostics is the ordered list of diagnostics for one source. It is a
// slice type (never nil from Check) so the JSON shape is always an array.
type Diagnostics []Diagnostic

// Check parses and checks one in-memory source with the checker package's
// entry points: syntax.Parse builds the AST, then check.Check runs the
// declaration and body checks and returns structured diagnostics. A minimal
// snippet needs no world or filesystem setup. The returned error is reserved
// for internal bridge failures; compiler diagnostics are returned in the
// Diagnostics slice, including syntax errors.
func Check(name, src string) (Diagnostics, error) {
	return CheckWithPins(name, src, nil)
}

// CheckWithPins is Check with an in-memory pin-record table (check's PinFS
// seam, TP-1). A snippet whose runloop declares `pin "<file>"` cannot read a
// sidecar from disk — the source is in memory — so the embedding supplies the
// committed record's bytes keyed by PinKey(name, pin). A nil map keeps the
// default sidecar-from-disk resolution, which is what the plain Check path
// uses.
func CheckWithPins(name, src string, pins map[string][]byte) (Diagnostics, error) {
	src = withModuleHeader(name, src)
	f, err := syntax.Parse(name, []byte(src))
	if err != nil {
		if e, ok := err.(*belayerr.Err); ok {
			return fromList(belayerr.List{e}), nil
		}
		return fromList(belayerr.List{belayerr.Parse(1, 1, err.Error())}), nil
	}
	// A pinned snippet needs SourcePath (it keys the PinFS table); a pinless
	// snippet keeps the zero-value options the plain Check path always used.
	opts := check.CheckOptions{PinFS: pins}
	if pins != nil {
		opts.SourcePath = name
	}
	return fromList(check.CheckWithOptions([]byte(src), f, opts).Errors), nil
}

// CheckJSON returns the stable JSON payload for the WASM boundary:
//
//	{"diagnostics":[{"line":1,"col":1,"code":"E_...","msg":"...","hints":["..."]}]}
//
// The top-level "diagnostics" key is always present and always an array (empty
// when the source is check-green); every diagnostic's "hints" key is always an
// array (possibly empty). Key order is fixed by the struct layout and HTML
// escaping is disabled so messages stay readable. On an internal bridge error
// CheckJSON returns "" and a non-nil error; the WASM shell turns that into
// {"error":"..."} so JavaScript handles both outcomes with one shape check
// (presence of "error").
func CheckJSON(name, src string) (string, error) {
	diags, err := Check(name, src)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(struct {
		Diagnostics Diagnostics `json:"diagnostics"`
	}{Diagnostics: diags}); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// Header exposes the module-header prepend for embeddings that must build the
// same headered source the Check path uses (sitegen's snippet gate synthesizes
// covering pin records for pinned snippets and needs identical bytes).
func Header(name, src string) string {
	return withModuleHeader(name, src)
}

// withModuleHeader mirrors cmd/belay's withModuleHeader: docs/SKILLS.md fences
// omit the module line because the verifier prepends
// `module <basename> exposing ()`. A snippet that already declares a module
// is left untouched.
func withModuleHeader(name, src string) string {
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "module ") {
			return src
		}
	}
	base := strings.TrimSuffix(name, ".belay")
	if base == "" {
		base = "snippet"
	}
	return "module " + base + " exposing ()\n" + src
}

// fromList copies a structured error list into the template/wire-facing form.
// Hints are always a non-nil slice so the JSON encoding is [] rather than null.
func fromList(errs belayerr.List) Diagnostics {
	out := make(Diagnostics, 0, len(errs))
	for _, e := range errs {
		if e == nil {
			continue
		}
		hints := make([]string, len(e.Hints))
		copy(hints, e.Hints)
		out = append(out, Diagnostic{
			Line:  e.Line,
			Col:   e.Col,
			Code:  string(e.Code),
			Msg:   e.Msg,
			Hints: hints,
		})
	}
	return out
}
