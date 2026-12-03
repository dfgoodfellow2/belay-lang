package backend

import _ "embed"

// The C runtime ships inside the compiler binary so `belay build` works from an
// installed toolchain with no data directory to find. The source files under
// runtime/ are the canonical copies and are embedded here verbatim.
//
//go:embed runtime/belay_rt.h
var runtimeHeader []byte

//go:embed runtime/runtime.c
var runtimeSource []byte

//go:embed runtime/foreign.c
var foreignSource []byte

//go:embed runtime/scheduler.c
var schedulerSource []byte

// RuntimeFiles returns the embedded C runtime header, source, and foreign
// harness unit. It exists for tests and for tooling that wants the exact
// runtime the compiler compiles.
//
// foreign.c is the third translation unit C1-2a-i stages: the harness body
// (C1-2a-ii) lands here, and keeping it separate means the harness can grow its
// own process-control dependencies without threading them through the value
// runtime's includes. Until then it is a header-only placeholder that compiles.
func RuntimeFiles() (header, source, foreign []byte) {
	return runtimeHeader, runtimeSource, foreignSource
}

// SchedulerSource returns the CS-1 scheduler translation unit. It is a fourth
// TU compiled beside runtime.c and foreign.c by Build; RuntimeFiles keeps its
// historical three-value shape for the harness builders that do not link the
// scheduler. The bytes returned here are the canonical runtime/scheduler.c the
// compiler ships.
func SchedulerSource() []byte { return schedulerSource }
