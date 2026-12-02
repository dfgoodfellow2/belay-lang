package main

import (
	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// runloopRuntimeRefusal is the post-gate door check for a runloop declaration
// (IT5-1d). A runloop is check-complete — IT5-1c enforces every row — but it
// has no interpreter runtime until IT5-2, so the runtime doors refuse it
// honestly instead of executing a declaration with no semantics.
//
// It is deliberately NOT part of gateProject: `belay check` shares that gate
// and must stay green on a valid runloop program. Each runtime door (`run`,
// `build`, `serve`) calls this after gateProject and after the gate's own
// diagnostics, so a program with a real check error keeps the actionable
// diagnosis and a check-clean one meets this refusal. The C backend's
// E_BUILD surface is untouched: build refuses before lowering.
//
// The scan walks the parsed declarations in file order, so the first runloop in
// the project is the one named; provenance is the `runloop` keyword's position.
func runloopRuntimeRefusal(project *check.Project) *belayerr.Err {
	if project == nil {
		return nil
	}
	for _, f := range project.Files {
		if f == nil || f.AST == nil {
			continue
		}
		for _, d := range f.AST.Decls {
			if rl, ok := d.(*syntax.RunloopDecl); ok {
				return belayerr.RunloopRuntime(rl.Line, rl.Col, rl.Name)
			}
		}
	}
	return nil
}
