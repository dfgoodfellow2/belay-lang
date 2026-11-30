package interp

// RUN-4: self-confinement for a long-lived server.
//
// The M32 rulesets confine foreign CHILDREN. `belay serve` is the first
// long-lived process that must confine ITSELF: after the listening socket is
// open it applies the same Landlock ruleset shape to the current process, so
// the kernel — not an adapter bug, not a user-space path check — is what keeps
// the server inside the world's declared fs roots and the database file.
//
// The ruleset grants:
//
//   - every declared fs_root read/write (the world's real-fs surface),
//   - the database file read/write (the persistent data foreign's file),
//   - the system runtime read/execute (the loader, shared libraries, and the
//     public TLS trust store), exactly as the foreign tier already grants.
//
// Landlock is irreversible, so this is only safe because a server never needs
// host I/O outside those paths after it starts. A process that applied it and
// then wanted a broader path would have to restart; that is the point.
//
// Landlock's domain is thread-scoped at the kernel level. The caller should
// apply it on the thread that will perform the confined work (the probe test
// locks its OS thread) and may rely on inherit-on-clone for threads and
// children it starts afterwards. The server applies it to its serving thread.
//
// Degradation is never silent. A kernel without Landlock reports a loud
// paths-only note; a kernel whose ABI is older than 4 reports that filesystem
// confinement is active but bindable-port pinning is not; a non-Linux platform
// reports the documented loopback-only fallback and says the database path is
// path-checked but not kernel-enforced.

// SelfConfineOptions describes the confinement a server asks the kernel for.
type SelfConfineOptions struct {
	// Roots are the world's resolved, absolute fs roots. Each is granted
	// read/write. Empty means the world declared no real-fs surface.
	Roots []string
	// DBPath is the resolved database file's absolute path, or "" when the
	// server runs on ScratchDB. The file is granted read/write.
	DBPath string
	// Port is the granted TCP bind port. On Landlock ABI >= 4 it is the only
	// port the process may bind; 0 skips the port rule.
	Port int
}

// SelfConfinement is the outcome of a self-confinement attempt, rendered in
// the startup banner and as one loud stderr line when it is partial.
type SelfConfinement struct {
	// Applied is true when the kernel accepted the ruleset.
	Applied bool
	// ABI is the Landlock ABI version (0 when unavailable/not Linux).
	ABI int
	// PortRuled is true when the bindable-port rule was installed (ABI >= 4).
	PortRuled bool
	// Mechanism names the effective tier: "landlock" or "path-check".
	Mechanism string
	// Note is the loud degradation line; empty when the confinement is full.
	Note string
}

// SelfConfine applies the server's confinement to the current thread. It
// returns a status describing the effective tier and, for an unavailable or
// older mechanism, the loud note the caller must print. A non-nil error means
// a capable kernel REFUSED the ruleset (a defect): the caller must fail closed
// rather than serve unconfined.
func SelfConfine(opts SelfConfineOptions) (SelfConfinement, error) {
	return selfConfinePlatform(opts)
}
