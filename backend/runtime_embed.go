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

// RuntimeFiles returns the embedded C runtime header and source. It exists for
// tests and for tooling that wants the exact runtime the compiler compiles.
func RuntimeFiles() (header, source []byte) {
	return runtimeHeader, runtimeSource
}
