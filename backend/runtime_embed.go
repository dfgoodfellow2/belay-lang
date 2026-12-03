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

// The vendored TCB additions (C3-1). These are verbatim upstream files, pinned
// by SHA-256 in docs/VENDORED.md; they are embedded so a build needs nothing
// outside the compiler binary. Keep the bytes byte-identical to upstream — the
// pin is the audit claim, and an edit here silently voids it.
//
//go:embed runtime/vendor/monocypher.c
var monocypherSource []byte

//go:embed runtime/vendor/monocypher.h
var monocypherHeader []byte

//go:embed runtime/vendor/picohttpparser.c
var picohttpparserSource []byte

//go:embed runtime/vendor/picohttpparser.h
var picohttpparserHeader []byte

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

// VendoredFile is one vendored translation unit or header, named relative to
// the vendored directory a build writes into (e.g. "vendor/monocypher.c").
type VendoredFile struct {
	Name string
	Data []byte
}

// VendoredFiles returns the C3-1 vendored TCB sources in the order Build
// writes them. Monocypher and picohttpparser are vendor-and-pin members: the
// bytes are upstream's, and docs/VENDORED.md records their hashes and audits.
// Tests use this to compile the vendored units in isolation; Build uses it to
// stage them beside the emitted program.
func VendoredFiles() []VendoredFile {
	return []VendoredFile{
		{Name: "vendor/monocypher.c", Data: monocypherSource},
		{Name: "vendor/monocypher.h", Data: monocypherHeader},
		{Name: "vendor/picohttpparser.c", Data: picohttpparserSource},
		{Name: "vendor/picohttpparser.h", Data: picohttpparserHeader},
	}
}
