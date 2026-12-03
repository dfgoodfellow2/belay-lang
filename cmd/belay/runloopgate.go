package main

import (
	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// runloopDoorRefusal is the post-gate door check for a runloop declaration.
// `run` executes a runloop (IT5-2b-iii) and `serve` hosts one against a live
// event stream (IT5-3b), so only build refuses one today: the C tier's runloop
// lowering is a later chain link (identity landed at C1-1; the loop follows the
// subprocess harness, C1-2). The refusal names that chain position and the
// doors that do work, so the message is honest rather than a generic "not
// implemented".
//
// It is deliberately NOT part of gateProject: `belay check` shares that gate
// and must stay green on a valid runloop program. Each refusing door calls this
// after gateProject and after the gate's own diagnostics, so a program with a
// real check error keeps the actionable diagnosis and a check-clean one meets
// this refusal. The C backend's E_BUILD surface is untouched: build refuses
// before lowering.
//
// The scan walks the parsed declarations in file order, so the first runloop in
// the project is the one named; provenance is the `runloop` keyword's position.
func runloopDoorRefusal(project *check.Project, door string) *belayerr.Err {
	rl := firstRunloop(project)
	if rl == nil {
		return nil
	}
	switch door {
	case "build":
		return &belayerr.Err{
			Code: belayerr.ERunloopRuntime,
			Line: rl.Line,
			Col:  rl.Col,
			Msg:  "runloop `" + rl.Name + "`: build does not compile runloops yet",
			Hints: []string{
				"the runloop lowering is a later chain link in the C tier (identity landed at C1-1; the loop follows the subprocess harness, C1-2)",
				"`belay run --events <file>` replays a finite trace through the interpreter",
				"`belay serve --loop-events <file>` hosts the loop against a live append-only stream",
				"`belay check` stays green: it validates every runloop row (IT5-1c)",
			},
		}
	}
	return nil
}

// firstRunloop returns the first declared runloop in file order, or nil when
// the project declares none.
func firstRunloop(project *check.Project) *syntax.RunloopDecl {
	if project == nil {
		return nil
	}
	for _, f := range project.Files {
		if f == nil || f.AST == nil {
			continue
		}
		for _, d := range f.AST.Decls {
			if rl, ok := d.(*syntax.RunloopDecl); ok {
				return rl
			}
		}
	}
	return nil
}
