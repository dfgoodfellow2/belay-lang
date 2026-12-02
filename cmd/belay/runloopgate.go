package main

import (
	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// runloopDoorRefusal is the post-gate door check for a runloop declaration.
// `run` executes a runloop now (IT5-2b-iii), so only the other two runtime
// doors refuse one: build has no C lowering and serve has no stream reader yet.
// Each refusal names what is missing and the door that does work today, so the
// message is honest rather than a generic "not implemented".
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
				"the C tier does not compile runloops yet (the C-1 identity arc)",
				"`belay run --events <file>` is the green door: the interpreter replays the trace",
				"`belay check` stays green: it validates every runloop row (IT5-1c)",
			},
		}
	case "serve":
		return &belayerr.Err{
			Code: belayerr.ERunloopRuntime,
			Line: rl.Line,
			Col:  rl.Col,
			Msg:  "runloop `" + rl.Name + "`: serve cannot host a runloop yet",
			Hints: []string{
				"serve hosts runloops when the stream reader lands (IT5-3)",
				"`belay run --events <file>` is the green door today: the interpreter replays the trace",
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
