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

// C3-2: the serve perimeter translation unit — the loopback listener, the
// serialized accept loop, the picohttpparser request view, the response-rendering
// discipline, and the request-sequence replay driver. It is compiled beside the
// scheduler and the vendored TCB by Build; the emitted program does not route
// into it until C3-3, but the build pins the unit so the shipped binary and the
// harness compile the identical C.
//
//go:embed runtime/serve.c
var serveSource []byte

// C3-3: the opaque session store — the server-side revocation table. A separate
// translation unit so the session substrate (entropy, BLAKE2b-256 digests, the
// bounded table) is audited independently of the transport and the route
// dispatch. It is compiled beside serve.c by Build and the serve harness.
//
//go:embed runtime/session.c
var sessionSource []byte

// The body-binder arc increment 1: the schema-directed JSON body binder — a
// separate translation unit so the request-side walk (the emitted schema
// tables + the bounded pull parser) is audited independently of the transport
// and the response mapping. It is compiled beside serve.c by Build and every
// harness that mirrors Build.
//
//go:embed runtime/body_bind.c
var bodyBindSource []byte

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

// ServeSource returns the C3-2 serve perimeter translation unit. It is the
// canonical runtime/serve.c the compiler ships and the C3-2 harness compiles.
func ServeSource() []byte { return serveSource }

// SessionSource returns the C3-3 session store translation unit. It is the
// canonical runtime/session.c the compiler ships and the session harness
// compiles.
func SessionSource() []byte { return sessionSource }

// BodyBindSource returns the body-binder arc's schema-directed JSON body
// parser translation unit — the canonical runtime/body_bind.c the compiler
// ships beside serve.c.
func BodyBindSource() []byte { return bodyBindSource }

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
