package check

// This file is Belay's sealed-default register (M42 batch 4).
//
// A default here is a maintainer decision sealed at build time. There is no
// runtime constructor for these values, exactly as there is none for
// `Principal`: no CLI flag, no `.belay-policy` line, no environment variable,
// and no program can rewrite them. A deployment may request an exception
// through the human-owned policy within the ceilings below, but the defaults
// themselves are the language's reviewed posture (A2: knobs declared, not
// ambient; P4: policies provable, mechanisms auditable).
//
// Structural pinning: check/defaults_test.go asserts every exact value below.
// A value change is a deliberate maintainer act, not a local edit; it must
// change that test in the same commit and say why the default moved. Defaults
// are load-bearing policy, not tuning constants.

// GovernedFlags is the closed inventory of dangerous-operation flags that a
// `.belay-policy` grant must pre-authorize. It is ordered for deterministic
// preamble output. Adding a flag here is a maintainer decision, not a local
// change: the inventory is the whole trusted surface (M39), and the sealed
// default is "none of them": every governed flag is refused until a human
// grant names it.
var GovernedFlags = []string{
	"--allow-unaudited-trusted",
	"--fs-real",
	"--foreign-env",
	"--as",
	"--no-enforce",
	// RUN-2: opening a listening socket is deployment authority, never a
	// program capability (D-NET). The grant authorizes the transport; the
	// address is still the deployment's choice, loopback-only in v1.
	"--listen",
}

const (
	// DefaultArgonMaxMiB seals the Argon2 deployment budget (maintainer
	// decision, M37/M39): 128 MiB is the reviewed default ceiling for one
	// stored-hash verification. It replaces the former 1 GiB decode ceiling,
	// which was an attacker-controlled denial-of-service rather than a
	// legitimate profile. A policy may raise or lower the budget inside the
	// ceiling below, but this default is not runtime-writable.
	DefaultArgonMaxMiB = 128

	// ArgonMinMiB seals the OWASP Argon2id memory floor (maintainer decision,
	// M37): a policy value below 19 MiB is refused and the sealed default
	// stays in force. It is the same baseline authcore.Hash always produces.
	ArgonMinMiB = 19

	// ArgonMaxMiB seals the hard per-verification Argon2 memory cap
	// (maintainer decision, M37): a policy value above 1 GiB is refused,
	// because 1 GiB per verification is a denial-of-service vector.
	ArgonMaxMiB = 1024

	// DefaultSessionTTLSeconds seals the auth core's default session lifetime
	// (maintainer decision, T7): 15 minutes, matching authcore.SessionTTL. It
	// applies when `.belay-policy` does not set `session_ttl_seconds`, and no
	// ambient BELAY_AUTH_TTL_SECONDS can override it.
	DefaultSessionTTLSeconds = 900

	// SessionTTLMaxSeconds seals the 24-hour hard cap on a policy-owned
	// session lifetime (maintainer decision, T7), matching
	// authcore.MaxSessionTTL. A larger request is refused loudly and the
	// sealed default stays in force.
	SessionTTLMaxSeconds = 86400

	// DefaultRegionQuotaBytes seals the arena's default quota (maintainer
	// decision, M-arc②). 1 MiB is the form/frame bound the language already
	// uses (cmd/belay serveMaxFormBytes), so the default matches an existing
	// bound rather than inventing a policy. An omitted `arena.new` quota takes
	// this value, and the preamble names it as a sealed default.
	DefaultRegionQuotaBytes int64 = 1 << 20

	// RegionMinQuotaBytes seals the floor on any declared region quota
	// (maintainer decision, P7-005/P7-006): 1 KiB. The smallest technically
	// viable region is one byte, but a region smaller than a meaningful bump
	// block is useless; the floor keeps every minted region honest. A literal
	// quota below it is refused at check and a symbolic one at run time.
	RegionMinQuotaBytes int64 = 1 << 10

	// RegionQuotaCeilingBytes seals the hard ceiling on any declared region
	// quota (maintainer decision, M-arc②): 64 MiB. A larger request is refused
	// loudly; a deployment policy cannot exceed it. The ceiling is what keeps
	// "CWE-770 closed for region memory" a true statement.
	RegionQuotaCeilingBytes int64 = 64 << 20

	// RegionMaxAllocBytes seals the largest single allocation into a region
	// (maintainer decision, M-arc②): 1 MiB. It bounds one allocation's spatial
	// check and keeps a single request from consuming a region in one call.
	RegionMaxAllocBytes int64 = 1 << 20
)
