//go:build !linux

package interp

// RUN-4: non-Linux self-confinement. Landlock is a Linux kernel feature, so a
// server on another platform keeps the user-space path checks and says so
// loudly. The listener is still loopback-only (the D-NET deployment rule), and
// the database path was still resolved through the world's declared roots; what
// is missing is the kernel backstop. The note is the exact line the startup
// banner prints and runServe writes to stderr — never silent.

// selfConfinePlatform is the non-Linux degradation. No ruleset is applied, so
// the caller must not claim kernel enforcement.
func selfConfinePlatform(opts SelfConfineOptions) (SelfConfinement, error) {
	return SelfConfinement{
		Applied:   false,
		ABI:       0,
		PortRuled: false,
		Mechanism: "path-check",
		Note:      "confinement: loopback-only; the db path is path-checked but not kernel-enforced on this platform",
	}, nil
}
