package interp

import (
	"fmt"
	"io"
	"math/rand/v2"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// demoEpoch is the fixed instant the gym clock starts from. The clock is
// logical, not wall-clock: every observation advances it by one step. Two runs
// of the same program therefore observe the same timestamps, which is what
// reproducibility requires. The decision and its trade-off are documented in
// the README.
var demoEpoch = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

// clockStepMillis is how far the logical demo clock advances per observation.
const clockStepMillis int64 = 1000

// Gym is the demo capability profile runtime. It owns the in-memory scratch
// filesystem, the seeded ScratchDb, the logical clock, the seeded random
// source, the audit log, and the print sink. One Gym belongs to one run.
type Gym struct {
	seed   int64
	stdout io.Writer
	db     RowStore // RUN-3: the seam; ScratchDB or the belay-db foreign
	// dbName, dbDialect, and dbConfinement describe the installed data foreign
	// for the run banner. All three are empty on the ScratchDB tier; dbDialect
	// is the engine's banner label, derived from the declaration (pack-ization
	// increment 2).
	dbName        string
	dbDialect     string
	dbConfinement string
	// dataTrust is the DECLARED data-plane tier and signing key (TR-3). The
	// zero value is the keyless local tier: exactly the pre-TR-3 behavior.
	dataTrust DataTrust

	fs map[string]string
	// audit is the append-only audit sink. THE GUARD (the census, §2.2):
	// auditMu is ONE sync.RWMutex over the slice — record is a write
	// (append), count/entries read it back, so appends and reads are
	// synchronized; the demo tier's coarse lock is the honest statement.
	auditMu sync.RWMutex
	audit   []AuditEntryValue
	// fs is the sandbox scratch filesystem (the M28a map). THE GUARD (the
	// census, §2.2): fsMu is ONE sync.RWMutex over the map — write/delete
	// take the write lock, read/exists/list the read lock. The fs-real tier
	// does not consult the map (callFSReal), so the guard covers exactly the
	// sandbox store's shared surface.
	fsMu sync.RWMutex

	// The logical clock is SPLIT (P7-B4a, D-T-c). reqSteps is HARNESS-OWNED:
	// AdvanceRequestClock advances it exactly once per served request, and no
	// language surface can reach it. It is the ONLY counter session and scope
	// expiry read (nowMillis) — the expiry authority, deliberately NOT
	// program-observable, so a program spinning clock.now cannot mass-expire
	// sessions (D-T-c, the p7_b4a fixture's attack).
	//
	// reqSteps is an ATOMIC counter (the I2 cutover): the adapter advances it
	// per request while concurrent bodies read it through nowMillis (session
	// TTL checks, the freshness window), so the expiry authority's one write
	// per request must never race a body's read.
	//
	// The PROGRAM-OBSERVABLE half of the old split — the clock's obsSteps and
	// the `random` stream — is NO LONGER HERE (the concurrency arc's I4
	// cutover, design-concurrency §4.3, owner ruling 1:
	// ADMISSION-ORDER-SEEDED). Both streams are per-request state owned by the
	// request's Interp (rng/harnessSteps/obsSteps there), derived from (gym
	// seed, the request's admission sequence number) at SetAdmission time. A shared
	// gym-level stream would make one request's observations shift every other
	// request's values — a schedule leak into program values. The gym keeps
	// only the seed the streams derive from.
	reqSteps atomic.Int64 // harness request steps (expiry authority)

	// principalNext is the next harness-bound principal handle. Handle 0 is
	// Guest and is never minted, so the first mint is h=1 — exactly the C
	// runtime's bel_gym_init (runtime.c). It exists only to print the receipt:
	// a Go PrincipalValue carries no handle, and nothing in the language may
	// observe this counter. THE GUARD (the census, §2.2 — "mint counters;
	// assign under the session lock"): the increment runs under sessionMu,
	// the same one lock the session store guards, so concurrent binds mint
	// unique handles with no lost update.
	principalNext uint32

	foreign *Harness // out-of-process foreign harness, nil when unconfigured

	// wallClock, when non-nil, is the deployment's wall-clock source injected
	// by the harness at construction (serve calls SetWallClock). Nil keeps the
	// gym's logical clock. The program can neither see nor set it: only the
	// harness constructs a Gym, and no language surface mutates it (D-T-b).
	// timeLast is the monotonic floor for wall readings so a program never
	// observes the deployment clock moving backwards. THE GUARD (the census,
	// §2.2): timeMu is ONE sync.Mutex over the (timeLast, timeSeen) pair —
	// the floor is a two-field invariant, so its read-modify-write in
	// callTime and its reset in SetWallClock hold one lock, never an
	// unsynchronized pair.
	wallClock func() int64
	timeMu    sync.Mutex
	timeLast  int64
	timeSeen  bool

	// M28b: the real-filesystem tier. fsRoots are the world's declared roots,
	// resolved and content-checked at load; fsReal selects the real host
	// filesystem (confined to those roots) instead of the virtual scratch map.
	// Both are inert defaults: an unconfigured gym is exactly the M28a sandbox.
	fsRoots []string
	fsReal  bool

	// chans is the M27 channel store, keyed by channel identity. Each channel
	// is a bounded FIFO of values. Identity is a monotonic integer handed out
	// by chanNext, so a channel value is cheap to copy and two channels are
	// never confused. The store is per-Gym (per-run), which is what keeps
	// channel behavior deterministic and seedable. THE GUARD (the census,
	// §2.2): chanMu is ONE sync.RWMutex over the REGISTRY — the map and the
	// chanNext counter (mint under the write lock, lookup under the read
	// lock). A channel's FIFO state itself is NOT shared across requests: a
	// ChanValue never crosses a request boundary (capabilities bind per
	// request), so one channel's buffer/parked queues are touched by one
	// request's interpreter flow — the guard's job is the shared registry,
	// not per-channel serialization.
	chanMu   sync.RWMutex
	chans    map[int64]*chanState
	chanNext int64

	// M-arc②: the region registry. One Gym owns one run's arenas. IDs are a
	// monotonic uint32 assigned at `arena.new`, never reused; a dead entry is
	// kept (alive=false) so a later use can name the id and both sites. The
	// registry is the deterministic interpreter's use-after-free belt. THE
	// GUARD (the census, §2.2): regionMu is ONE sync.RWMutex over the
	// REGISTRY — the map and the regionNext counter (the mint in newRegion
	// under the write lock, the lookup in regionByID under the read lock). A
	// region's own quota fields (alive/used/freeSite) are touched by the one
	// request that owns the Arena handle, so they stay outside the registry
	// lock, exactly like a channel's FIFO.
	regionMu   sync.RWMutex
	regions    map[uint32]*region
	regionNext uint32

	// M28a: the deterministic scheduler's data. prog is the run's program, so
	// a db scope can resolve a role's declared kind. The task table itself is
	// NOT stored here: as of the concurrency arc's I2 cutover the M28a split
	// ("state in the gym, control in the interpreter") is complete on both
	// halves — the running *Interp is threaded through every Capability.Call
	// (I1, the B1 fix) AND owns its run's task table, ready queue, and seeded
	// pick stream (I2). A serve's concurrent requests therefore share no
	// per-run scheduler state: a request's appends, its picks, and its
	// end-of-run crash scan touch only its own Interp's table, never another
	// request's tasks.
	//
	// The gym's seed still feeds each run's scheduler stream: every Interp
	// derives its own seeded pick rand from it (interp.New), so scheduling
	// stays deterministic per run and the program's `random` stream never
	// perturbs it.
	prog *Program

	// M36a identity state. sessions is the server-side store keyed by a
	// monotonic id (the raw token/cookie never reaches app code); sessionNext
	// makes ids deterministic per run. asRole is the test-harness identity
	// selected by `belay run --as`; empty means "use the annotation's role".
	//
	// THE HOST-OWNS-MUTATION RULE (the concurrency arc's named rule,
	// design-concurrency §3.3, owner ruling 3 of 2026-12-23). The host owns
	// ALL mutable state; the program owns none. This store is host
	// infrastructure behind the identity capability seam — exactly like the
	// adapter's cookie-token map or the TCP listen queue — never "a mutable
	// table inside a language function": the program's only view of a session
	// is the immutable SessionValue minted at the harness boundary. A mutable
	// structure that cannot name its host-side guard is a defect, not a
	// feature. This is the store's named guard:
	//
	// sessionMu is ONE sync.RWMutex, unsharded (ruling 3 — the one-mutex
	// answer is the chosen lesson; sharding revisits only on a measured
	// workload). Reads scale via RLock; writes are login/elevation only
	// (login, rotation, logout, the revocations, CSRF elevation) plus the
	// resolve path's own maintenance writes (expiry cleanup, the sliding
	// idle refresh). A concurrent serve shares this one store across
	// requests; the guard is what makes that honest.
	sessionMu sync.RWMutex

	sessions    map[int64]SessionValue
	sessionNext int64
	lineageNext int64
	// sessionTTLMillis is the absolute session lifetime and
	// sessionIdleTTLMillis the sliding idle lifetime, both in the gym's logical
	// clock. Policy knobs, not language constants (M36b, AP-1).
	sessionTTLMillis     int64
	sessionIdleTTLMillis int64
	asRole               string
	asUser               string

	// M36c: the production identity backend. Non-nil when the run maps the
	// audited `go.auth_core` foreign; then login/principal/csrf/logout go
	// through the harness and the interpreter mints Session/Principal from the
	// evidence. Nil keeps the seeded gym tier.
	authCore *authCoreBackend

	// SE-1: secrets is the run's secret store, the only source a
	// `secrets.NAME` resolution reads. The default is the deterministic
	// ScriptedSecrets store (same seed → same fake values); a deployment
	// installs its real store through SetSecrets before the run starts.
	secrets SecretStore

	// world is the capability profile this gym implements (M18b). The gym is
	// the `demo` world's runtime; any other name is refused before a body runs.
	world string
	// caps maps a provided capability head to the interface set provided in
	// this world; kinds maps an authority name to its gym family; methods maps
	// an authority name to the method names its interfaces declare. These are
	// the DECLARED tables runtime dispatch reads, replacing the name scan
	// wherever a declaration exists.
	caps    map[string][]string
	kinds   map[string]string
	methods map[string][]string
	// netConfig maps a net capability head to its declared transport config;
	// netResponses is the SCRIPTED transport's response table (host\x00path ->
	// response). Miss is fail-closed. Tests install the table with
	// SetNetResponses; the real transport is the go.net foreign (NET-2).
	netConfig    map[string]NetConfig
	netResponses map[string]NetResponse
}

// NewGym builds a run's demo capability profile. stdout receives print output;
// a nil writer discards it.
func NewGym(seed int64, stdout io.Writer) *Gym {
	return NewGymInWorld(seed, stdout, "demo")
}

// NewGymInWorld builds the runtime for one capability world. `demo` always has
// a runtime; a project world runs when it declares at least one fs_root, and a
// rootless project world is refused before this point.
func NewGymInWorld(seed int64, stdout io.Writer, world string) *Gym {
	if stdout == nil {
		stdout = io.Discard
	}
	if world == "" {
		world = "demo"
	}
	return &Gym{
		seed:          seed,
		stdout:        stdout,
		principalNext: 1, // handle 0 is Guest; the first mint is h=1 (C-1)
		db:            NewScratchDB(seed),
		fs:            make(map[string]string),
		world:         world,
		chans:         make(map[int64]*chanState),
		// M-arc②: one region registry per run.
		regions: make(map[uint32]*region),
		// M36a: one session store per run. A fresh Guest session is bound at
		// the harness boundary; login mints a new authenticated id.
		sessions: make(map[int64]SessionValue),
		// M36b: the session policy's absolute lifetime. The gym's logical clock
		// advances one second per observation, so tests can shrink this knob to
		// exercise expiry deterministically. The default is the design's 12 h.
		sessionTTLMillis:     DefaultSessionTTLMillis,
		sessionIdleTTLMillis: DefaultSessionIdleTTLMillis,
		// SE-1: the deterministic secret store. Same program + same seed
		// resolves the same fake values, so replay discipline covers secrets
		// too; SetSecrets replaces it for a provisioned deployment.
		secrets: ScriptedSecrets(seed),
	}
}

// World returns the capability profile this gym implements.
func (g *Gym) World() string { return g.world }

// SetCapabilityTables installs the program's declared world tables. They are
// the source of runtime dispatch: a head's gym family and allowed method set
// come from the interfaces it declares, not from its spelling.
func (g *Gym) SetCapabilityTables(caps map[string][]string, kinds map[string]string, methods map[string][]string, netConfig map[string]NetConfig) {
	g.caps, g.kinds, g.methods = caps, kinds, methods
	g.netConfig = netConfig
}

// SetSecrets installs the run's secret store (SE-1). It sits alongside
// SetCapabilityTables because it is the same altitude of harness-owned
// provisioning: the deployment supplies values; the program only ever sees
// the opaque SecretValue handles. Nil is refused at the door, not stored.
func (g *Gym) SetSecrets(s SecretStore) { g.secrets = s }

// SetForeignHarness installs the out-of-process foreign harness. Without one,
// a foreign call keeps its E_FOREIGN "not available in the gym" diagnostic.
func (g *Gym) SetForeignHarness(h *Harness) { g.foreign = h }

// SetProgram installs the run's program. `spawn` resolves a task name through
// it, so a gym without a program can still bind capabilities but cannot spawn.
//
// Storage-generalization I3: installing the program materializes its declared
// `rows` schemas as ScratchDB tables, before any body runs — a `rows`
// declaration IS a table declaration (§3.1). A program with no declared schema
// materializes nothing (no rows, no seeded `students`); a CRUD verb on it
// refuses declare-first at the verb layer. The foreign store is untouched: the
// child learns its table through the declare op, not through this install.
func (g *Gym) SetProgram(p *Program) {
	g.prog = p
	if sdb, ok := g.db.(*ScratchDB); ok && p != nil {
		sdb.Materialize(p.RowsSchemas)
	}
}

// ForeignHarness returns the installed harness, or nil.
func (g *Gym) ForeignHarness() *Harness { return g.foreign }

// GymCapabilities returns the capability families the gym grants, in the order
// used by diagnostics.
func GymCapabilities() []string {
	return []string{"fs", "db", "clock", "time", "random", "print", "audit", "chan", "spawn", "identity", "arena"}
}

// CapabilityFor binds one declared capability-typed parameter to a gym object.
// The mapping is by type head: `FsCapability` → fs, `DbCapability` → db,
// `NetCapability` → the no-network stub, and so on. A capability the profile
// does not provide is bound as a stub whose every method errors, so a program
// that never uses it still runs. A type with no capability head is bound as a
// stub too; the entry binder rejects it before the body runs.
func (g *Gym) CapabilityFor(t *syntax.Type, param string) Value {
	head, ok := AuthorityHead(t)
	if !ok {
		return CapValue{Cap: &missingCap{label: typeLabel(t), param: param, world: g.world}}
	}
	kind := g.kindFor(head)
	if kind == "" {
		return CapValue{Cap: &missingCap{label: head, param: param, world: g.world}}
	}
	return CapValue{Cap: &gymCap{g: g, kind: kind, head: head, allowed: g.allowedMethods(head)}}
}

// PrincipalFor mints the harness-bound identity proof for a `Principal<Role>`
// parameter (M36a/M36b). The role comes from the annotation and the user from
// the fixed seed table; `--as` overrides both at the entry binder. The write
// bit comes from the annotation's second argument.
func (g *Gym) PrincipalFor(t *syntax.Type, param string) Value {
	role, _ := principalRole(t)
	return g.mintPrincipal(role, principalWriteFlag(t))
}

// mintPrincipal is the harness-boundary mint AND its receipt. The compiled
// tier's bel_rt_principal_mint prints the canonical line for every row it
// appends; the interpreter prints the identical line at the identical boundary
// (before the body runs, in parameter order), so a divergence in identity is
// visible in the output rather than hidden behind two plausible values.
//
// WHY cross-tier receipt parity per C-1 §6.2: the checker teaches, and the
// receipt is the evidence both tiers agree. The format is copied from
// runtime.c's bel_receipt_row: `mint: h=%u role=%s user=%s org=%s
// write=%d exp=%d`.
//
// principalForRole stays a pure value builder: session reads, route binds, and
// loop-event mints reuse it without printing a receipt, because the compiled
// tier has no corresponding mint row for those paths. This helper is the one
// receipt-emitting mint, called by the entry binder and the `--as` bypass.
func (g *Gym) mintPrincipal(role string, write bool) PrincipalValue {
	p := g.principalForRole(role, write)
	// The mint counter assigns under the session lock (the census, §2.2 —
	// "mint counters; assign under the session lock"): concurrent binds mint
	// unique handles with no lost update. The receipt print releases the lock
	// first — the print is stdout io, not store state.
	g.sessionMu.Lock()
	idx := g.principalNext
	g.principalNext++
	g.sessionMu.Unlock()
	w := 0
	if write {
		w = 1
	}
	fmt.Fprintf(g.stdout, "mint: h=%d role=%s user=%s org=%s write=%d exp=%d\n",
		idx, p.Role, p.User, p.Org, w, p.ExpiresAt)
	return p
}

// principalForRole builds a PrincipalValue for a role, using the fixed seeded
// user as the scope input. A role with no seeded user still gets a principal
// (the login/bind path is the real source); its scope has no rows.
func (g *Gym) principalForRole(role string, write bool) PrincipalValue {
	user, ok := SeededUserForRole(role)
	if !ok {
		return PrincipalValue{Role: role, Write: write}
	}
	return PrincipalValue{
		Role:  role,
		User:  user.ID,
		Org:   orgForUser(user),
		Write: write,
	}
}

// orgForUser extracts the org id from a seeded teacher's scope spelling
// (`Org(sch1)`). A student/admin has no org; an admin sees all rows.
func orgForUser(u SeedUser) string {
	if u.Role != "Teacher" {
		return ""
	}
	if i := strings.Index(u.Scope, "("); i >= 0 && strings.HasSuffix(u.Scope, ")") {
		return u.Scope[i+1 : len(u.Scope)-1]
	}
	return ""
}

// legacyRoleKind is the storage arc's name-derived role mapping, kept as the
// compatibility shim (tenancy RFC §8.2's resolved fallback table): a program
// that declares no `kind` clause keeps working on the demo school vocabulary.
// `Student` maps to the owner predicate, `Teacher` to org, `Admin` to admin.
// `System` maps to "" — it was never in the claim's closed set, so a System
// principal always answered zero rows; "" is behavior-preserving (the §8.5
// flag, decided by absence not by a ghost token). I3's honest-role refusal is
// the end-date logic for this shim: a db-reaching program whose role has no
// declared kind and no entry here now refuses at check.
func legacyRoleKind(role string) string {
	switch role {
	case "Student":
		return "owner"
	case "Teacher":
		return "org"
	case "Admin":
		return "admin"
	}
	return ""
}

// roleKindsFromScopes lowers the construct's scope table into the role ->
// declared-kind map (tenancy RFC ruling Q2: the program's ScopeDecls are the
// ONE source of the binding — no second source of truth).
func roleKindsFromScopes(scopes map[string]*construct.ScopeInfo) map[string]string {
	out := make(map[string]string, len(scopes))
	for _, info := range scopes {
		if info == nil || info.Role == "" || info.Kind == "" {
			continue
		}
		if _, exists := out[info.Role]; !exists {
			out[info.Role] = info.Kind
		}
	}
	return out
}

// roleKind resolves a role's tenancy kind: the program's declared kind
// bindings first (program-derived, ruling Q2), the legacy name-derived
// mapping second. A role with neither binding resolves to "" — the predicate
// selectors match nothing, which is the zero-row answer, exactly as before.
func (g *Gym) roleKind(role string) string {
	if g.prog != nil {
		if kind, ok := g.prog.RoleKinds[role]; ok && kind != "" {
			return kind
		}
	}
	return legacyRoleKind(role)
}

// DefaultSessionTTLMillis is the design's absolute session lifetime (12 h).
// The gym's logical clock advances one second per observation; a test shrinks
// the knob to exercise expiry deterministically.
const DefaultSessionTTLMillis int64 = 12 * 60 * 60 * 1000

// DefaultSessionIdleTTLMillis is the sliding idle lifetime (30 min): activity
// refreshes it, so a session idles out well before its absolute lifetime.
const DefaultSessionIdleTTLMillis int64 = 30 * 60 * 1000

// SetSessionTTL installs a session lifetime for tests and for a demo policy.
func (g *Gym) SetSessionTTL(ms int64) {
	if ms > 0 {
		g.sessionTTLMillis = ms
	}
}

// SetSessionIdleTTL installs the sliding idle lifetime for tests and policy.
func (g *Gym) SetSessionIdleTTL(ms int64) {
	if ms > 0 {
		g.sessionIdleTTLMillis = ms
	}
}

// AdvanceRequestClock advances the gym's harness clock exactly one step for one
// request served (R4). The bump is one clockStepMillis — the same unit
// clock.now uses — so a session TTL expressed in the logical clock can expire
// on the serve path, where wall-clock time would otherwise never move it.
//
// P7-B4a: this advances the HARNESS-OWNED counter (reqSteps), the only input to
// expiry. A program spinning clock.now advances only its own per-request
// obsSteps (the I4 cutover — the stream lives on the request's Interp) and
// therefore cannot mass-expire sessions (D-T-c).
//
// The step is per REQUEST COUNT, never per wall-clock instant: serving the same
// requests in the same order observes the same timestamps, so deterministic
// replay survives. A `belay run` is a single-shot program, not a request
// stream, so only the listener calls this; a run's clock is still advanced by
// clock.now observations exactly as before.
func (g *Gym) AdvanceRequestClock() {
	g.reqSteps.Add(1)
}

// SetWallClock injects the deployment's wall clock (epoch milliseconds) as the
// source for the `time` family. It is the HARNESS's construction-time choice:
// serve calls it; a program can never reach it, so the program never sets,
// skews, or chooses its source (D-T-b). Passing nil restores the gym's logical
// clock, which is the default for `belay run`/`check`.
func (g *Gym) SetWallClock(fn func() int64) {
	g.wallClock = fn
	// The reset holds the floor's guard (the census, §2.2), even though the
	// call is load-time: the invariant is the pair, so every site that
	// touches it synchronizes.
	g.timeMu.Lock()
	g.timeLast = 0
	g.timeSeen = false
	g.timeMu.Unlock()
}

// TimeTier names the tier-selected source of `time.now`:
//
//   - "logical": the gym's replayable logical clock (run/check); the default;
//   - "wall": the deployment's injected wall clock (serve, local tier);
//   - "attested": the deployment authority — the same wall clock TR-3 treats
//     as authoritative for scope liveness (serve, attested data tier).
//
// The tier is set by the deployment, never by the program.
func (g *Gym) TimeTier() string {
	if g.wallClock == nil {
		return "logical"
	}
	if g.dataTrust.attested() {
		return "attested"
	}
	return "wall"
}

// TimeSource is the human-readable form of TimeTier, for banners and tests.
func (g *Gym) TimeSource() string {
	switch g.TimeTier() {
	case "attested":
		return "deployment wall clock (attested; anchored to the TR-3 foreign's clock authority)"
	case "wall":
		return "deployment wall clock"
	default:
		return "gym logical clock"
	}
}

// nowMillis is the HARNESS time: demoEpoch plus the request counter alone. It
// is the authority session and scope expiry read (P7-B4a, D-T-c): a program can
// move nothing it reads, so nothing a program does can expire its own session.
// It does not advance the clock.
func (g *Gym) nowMillis() int64 {
	return demoEpoch.UnixMilli() + g.reqSteps.Load()*clockStepMillis
}

// gymStreamBase is the PCG stream constant the program `random` family has
// used since the seeded gym landed. It is also the C runtime's pcg_lo in
// bel_gym_init, so stream position 0 is the cross-engine contract: `belay
// run`, the compiled tier, and a serve's first-admitted request all draw from
// the same seeded stream (the differential parity's byte-for-byte story).
const gymStreamBase uint64 = 0x9e3779b97f4a7c15

// admissionStream builds the program `random` stream for one ADMISSION
// position (design-concurrency §4.3, owner ruling 1 of 2026-12-23:
// ADMISSION-ORDER-SEEDED). Position 0 IS the legacy gym stream; position k
// starts a fresh PCG over the same seed with the stream constant advanced two
// steps per position, so no two admission positions ever share a stream and no
// position ever shares the scheduler's stream (a different constant entirely).
// The derivation is a pure function of (gym seed, admission sequence): two
// serves of the same request sequence in the same admission order produce
// identical observations regardless of OS interleaving — the values are
// admission-order-dependent, never goroutine-lottery-dependent.
func admissionStream(seed int64, seq int64) *rand.Rand {
	return rand.New(rand.NewPCG(uint64(seed), gymStreamBase+2*uint64(seq)))
}

// observedMillis is the value the logical tier of clock.now/time.now presents
// to ONE request: demoEpoch plus (the request's harness base + the request's
// OWN observations)·step. The request's Interp owns both halves (I4): its
// harnessSteps is the admission-derived base — the position this request's
// arrival occupies in the harness clock, seq+1 on the serve door and 0 on the
// run/check/loop doors — and obsSteps counts only this request's observations.
// The value is therefore a pure function of (admission order, the request's
// own observation count): scheduling other requests shifts nobody's clock,
// and in serial serving (admission order ≡ execution order) the sequence a
// serial serve observes is exactly the pinned deterministic one.
//
// The expiry authority deliberately does not read this (nowMillis reads
// reqSteps alone): a program spinning clock.now advances only its own
// obsSteps, so it cannot move the harness clock a TTL expires on (D-T-c).
func (in *Interp) observedMillis() int64 {
	return demoEpoch.UnixMilli() + (in.harnessSteps+in.obsSteps)*clockStepMillis
}

// principalFromValue returns the identity and scope a Principal implies, for
// the db scoped surface.
func (g *Gym) scopeFromPrincipal(p PrincipalValue) ScopeValue {
	org := p.Org
	if org == "" {
		if u, ok := SeededUserForRole(p.Role); ok {
			org = orgForUser(u)
		}
	}
	return ScopeValue{
		Scope:     g.roleKind(p.Role),
		Role:      p.Role,
		User:      p.User,
		Org:       org,
		Write:     p.Write,
		ExpiresAt: p.ExpiresAt,
	}
}

// principalWriteFlag reports whether a `Principal<..., Write>` annotation
// carries the CSRF write bit.
func principalWriteFlag(t *syntax.Type) bool {
	if t == nil {
		return false
	}
	if t.Kind == syntax.TypeUnion {
		for _, alt := range t.Union {
			if principalWriteFlag(alt) {
				return true
			}
		}
		return false
	}
	if t.Kind != syntax.TypeName || t.Name != "Principal" || len(t.Args) < 2 {
		return false
	}
	mode := t.Args[1]
	return mode.Kind == syntax.TypeName && mode.Name == "Write"
}

// PrincipalWrite is the exported form of principalWriteFlag for the build
// gate. The emitter consults the SAME annotation the interpreter does, so the
// compiled entry binder mints exactly the identity `belay run` would.
func PrincipalWrite(t *syntax.Type) bool { return principalWriteFlag(t) }

// Bindable reports whether the gym can bind a parameter of this type: a
// capability head or interface the selected world provides. M26: an undeclared
// `*Capability` head is NOT bindable. The old M2 fallback bound it by name
// (FileCapability -> the fs family, AuditLogCapability -> audit) while the
// checker left its methods unchecked, an executable taint-laundering and
// audit-forgery path (Kimi #3, Grok t10/t11).
func (g *Gym) Bindable(t *syntax.Type) bool {
	head, ok := AuthorityHead(t)
	if !ok {
		return false
	}
	if _, ok := g.kinds[head]; ok {
		return true
	}
	// A Base-declared head keeps its shipped family even without a program
	// table (a bare gym, or a world-absent Base head whose runtime then
	// reports the missing authority). An UNDECLARED head is not bindable.
	return syntax.IsBaseCapability(head) || syntax.IsBaseInterface(head)
}

// kindFor resolves an authority head to its gym family. The program/world
// tables win (M18b); a Base-declared head falls back to the shipped family
// mapping. An UNDECLARED head has no family and therefore no authority: the
// name-based dispatch that bound it is closed along with the checker seam that
// left those heads unchecked (M26).
func (g *Gym) kindFor(head string) string {
	if k, ok := g.kinds[head]; ok && k != "" {
		return k
	}
	if syntax.IsBaseCapability(head) || syntax.IsBaseInterface(head) {
		return capabilityKind(head)
	}
	return ""
}

// allowedMethods returns the method set a world's capability provides, or nil
// when no declaration narrows it (the gym family's full surface applies).
func (g *Gym) allowedMethods(head string) map[string]bool {
	names, ok := g.methods[head]
	if !ok || len(names) == 0 {
		return nil
	}
	set := make(map[string]bool, len(names)+len(dbScopedVerbs))
	for _, n := range names {
		set[n] = true
	}
	// M36b: the scoped verbs are structural on every db head, including a
	// narrowed interface-typed parameter such as `db: DbRead`.
	if g.kindFor(head) == "db" {
		for _, n := range dbScopedVerbs {
			set[n] = true
		}
	}
	return set
}

// VerifyWorld checks the world's conformance claim: every method the declared
// interfaces require of a provided capability must exist in the gym family that
// backs it. This is what makes "same interfaces, safer implementations" a
// machine check rather than a slogan — the demo ScratchDb must provide exactly
// the read surface its world declares.
func (g *Gym) VerifyWorld(p *Program) *belayerr.Err {
	if p == nil {
		return nil
	}
	heads := make([]string, 0, len(p.Capabilities))
	for head := range p.Capabilities {
		heads = append(heads, head)
	}
	sort.Strings(heads)
	for _, head := range heads {
		kind := p.Kinds[head]
		if kind == "" {
			return belayerr.WorldDefect(1, 1,
				"world `"+g.world+"` provides `"+head+"`, but no runtime implements it",
				"a world capability must resolve to an implementation family",
				"declare the interface it provides with a Base family (DbRead, FsWrite, Print, ...)")
		}
		have := capabilityMethods(kind)
		for _, method := range p.Methods[head] {
			if !containsString(have, method) {
				return belayerr.WorldDefect(1, 1,
					"world `"+g.world+"` declares `"+head+"."+method+"`, but the `"+kind+"` runtime has no such method",
					"the runtime must implement every method of the interfaces a world provides",
					"implemented by `"+kind+"`: "+strings.Join(have, ", "))
			}
		}
	}
	return nil
}

// capabilityHead returns the first union alternative whose head contains
// "Capability". Kind and Name are already separated by the parser, so no
// string surgery on type arguments is needed.
func capabilityHead(t *syntax.Type) (string, bool) {
	if t == nil {
		return "", false
	}
	if t.Kind == syntax.TypeUnion {
		for _, alt := range t.Union {
			if h, ok := capabilityHead(alt); ok {
				return h, true
			}
		}
		return "", false
	}
	if t.Kind == syntax.TypeName && strings.Contains(t.Name, "Capability") {
		return t.Name, true
	}
	return "", false
}

// capabilityKind maps a capability head to a gym family. The mapping is
// name-based because capability declarations are not a first-class stdlib yet;
// this is the honest v0 stand-in.
func capabilityKind(head string) string {
	h := strings.ToLower(head)
	switch {
	case strings.Contains(h, "audit"):
		return "audit"
	case strings.Contains(h, "arena"):
		return "arena"
	case strings.Contains(h, "clock"):
		return "clock"
	case strings.Contains(h, "time"):
		return "time"
	case strings.Contains(h, "random"):
		return "random"
	case strings.Contains(h, "print"), strings.Contains(h, "output"):
		return "print"
	case strings.Contains(h, "fs"), strings.Contains(h, "file"):
		return "fs"
	case strings.Contains(h, "db"), strings.Contains(h, "database"), strings.Contains(h, "scratch"):
		return "db"
	case strings.Contains(h, "net"), strings.Contains(h, "network"):
		return "net"
	case strings.Contains(h, "chan"):
		return "chan"
	case strings.Contains(h, "spawn"):
		return "spawn"
	}
	return ""
}

// CapabilityKind reports the gym family a declared parameter type binds to.
// ok is false when the type is not a capability at all; kind is empty when the
// type names a capability the gym profile does not provide (the runtime binds a
// missing stub, matching CapabilityFor). The C backend uses this so its
// capability dispatch is the same name-based mapping as the interpreter's.
func CapabilityKind(t *syntax.Type) (kind string, ok bool) {
	head, ok := capabilityHead(t)
	if !ok {
		return "", false
	}
	return capabilityKind(head), true
}

// CapabilityLabel returns the declared capability head, used for diagnostics
// and for the runtime stub's name when kind is empty.
func CapabilityLabel(t *syntax.Type) string {
	if head, ok := capabilityHead(t); ok {
		return head
	}
	return typeLabel(t)
}

func typeLabel(t *syntax.Type) string {
	if t == nil {
		return "unknown"
	}
	return t.String()
}

// capabilityMethods returns the callable surface of one gym capability family,
// sorted. Net has none by design.
func capabilityMethods(kind string) []string {
	switch kind {
	case "fs":
		return []string{"delete", "exists", "list", "read", "write"}
	case "arena":
		// M-arc②: the allocator authority mints regions (`new`); the Arena
		// handle it returns carries `alloc`, `copy`, and `free_region`. The
		// handle verbs are listed here so the machine-derived reference shows
		// them, but they are dispatched structurally by the Arena receiver,
		// not by the capability handle. There is deliberately no `free`.
		return []string{"alloc", "copy", "free_region", "new"}
	case "db":
		return append([]string{"count", "row", "rows"}, dbScopedVerbs...)
	case "clock":
		return []string{"iso", "now"}
	case "time":
		return []string{"now"}
	case "random":
		return []string{"int", "next"}
	case "print":
		return []string{"print", "write"}
	case "audit":
		return []string{"count", "entries", "record"}
	case "chan":
		return []string{"close", "new", "recv", "send"}
	case "spawn":
		return []string{"poll", "spawn"}
	case "identity":
		// M36a batch 2 declares the surface; batch 3 seeds the users and
		// wires the deterministic login flow.
		return []string{"bind", "login", "logout", "principal", "revoke_all", "revoke_lineage", "verify", "verify_csrf"}
	case "net":
		// F-F/NET-5: the capability head's method is `host` (it mints the sealed
		// scoped client); `get`/`post` are receiver-structural on the NetHost,
		// not capability methods. Without this row VerifyWorld refused a net
		// program at the run door (the d79dd04 class — the kind mapping landed,
		// the runtime method table did not).
		return []string{"host"}
	default:
		return nil
	}
}

// dbScopedVerbs is the structural scoped surface the db family implements. It
// is not declared by the Base interfaces (the interface grammar has no type
// parameters), so the world table adds it for every db head. The keyed family
// (record-surface arc I2, design-record-surface §4.3/§4.4 + flag ruling 1)
// joins it: upsert_for, the keyed READ row_for_key, and the keyed delete
// delete_for_key — scoped like every verb, keyed on the table's natural key.
var dbScopedVerbs = []string{"scoped", "rows_for", "row_for", "count_for", "insert_for", "update_for", "delete_for",
	"upsert_for", "row_for_key", "delete_for_key",
	"sum_for", "avg_for", "min_for", "max_for",
	"count_by_for", "sum_by_for", "avg_by_for", "min_by_for", "max_by_for"}

func methodSignature(kind, method string) string {
	sigs := map[string]string{
		"fs.read":   "read(path: String) -> String",
		"fs.write":  "write(path: String, content: String) -> FsNode",
		"fs.exists": "exists(path: String) -> Bool",
		"fs.list":   "list(path: String) -> List<String>",
		"fs.delete": "delete(path: String) -> Unit",
		// M-arc②: the region surface. `new` mints a sealed Arena handle; the
		// quota is bytes (0 omits it and takes the sealed 1 MiB default). The
		// handle verbs are structurally typed; `copy` returns the argument's
		// own type as a region-owned value, `alloc` returns the opaque,
		// non-indexable RegionBuf primitive. There is no per-object free.
		"arena.new":         "new(quota: Int) -> Arena",
		"arena.alloc":       "alloc(sz: Int) -> RegionBuf",
		"arena.copy":        "copy(value: T) -> T",
		"arena.free_region": "free_region() -> Unit",
		"db.row":            "row(id: Int) -> Row",
		"db.count":          "count() -> Int",
		"db.rows":           "rows() -> List<Row>",
		"db.scoped":         "scoped(p: Principal<R>) -> DbScope<R>",
		"db.rows_for":       "rows_for(p: Principal<R>) -> List<Row>",
		"db.row_for":        "row_for(p: Principal<R>, id: Int) -> Result<Row, LookupError>",
		"db.count_for":      "count_for(p: Principal<R>) -> Int",
		"db.sum_for":        "sum_for(p: Principal<R>, field: Atom) -> Int",
		"db.avg_for":        "avg_for(p: Principal<R>, field: Atom) -> Result<Int, LookupError>",
		"db.min_for":        "min_for(p: Principal<R>, field: Atom) -> Result<Int, LookupError>",
		"db.max_for":        "max_for(p: Principal<R>, field: Atom) -> Result<Int, LookupError>",
		"db.count_by_for":   "count_by_for(p: Principal<R>, group: Atom) -> Map<String, Int>",
		"db.sum_by_for":     "sum_by_for(p: Principal<R>, group: Atom, field: Atom) -> Map<String, Int>",
		"db.avg_by_for":     "avg_by_for(p: Principal<R>, group: Atom, field: Atom) -> Map<String, Int>",
		"db.min_by_for":     "min_by_for(p: Principal<R>, group: Atom, field: Atom) -> Map<String, Int>",
		"db.max_by_for":     "max_by_for(p: Principal<R>, group: Atom, field: Atom) -> Map<String, Int>",
		"db.update_for":     "update_for(p: Principal<R, Write>, id: Int, row: Row) -> Result<Row, DbError>",
		"db.delete_for":     "delete_for(p: Principal<R, Write>, id: Int) -> Result<Unit, DbError>",
		"db.insert_for":     "insert_for(p: Principal<R, Write>, row: Row | List<Row>) -> Result<Row | List<Row>, DbError>",
		// The keyed family (record-surface arc I2, §4.3/§4.4): the key
		// argument is the declared key field's type — the checker holds it to
		// exactly that type; the table-bound surface refuses a keyless table
		// at check. The read spells its principal like `row_for` (the family's
		// read shape); the writes take the Write bit.
		"db.upsert_for":     "upsert_for(p: Principal<R, Write>, row: Row) -> Result<Row, DbError>",
		"db.row_for_key":    "row_for_key(p: Principal<R>, key) -> Result<Row, DbError>",
		"db.delete_for_key": "delete_for_key(p: Principal<R, Write>, key) -> Result<Unit, DbError>",
		"clock.now":         "now() -> Int",
		"clock.iso":         "iso() -> String",
		"time.now":          "now() -> Int",
		"random.next":       "next() -> Int",
		"random.int":        "int(max: Int) -> Int",
		"print.print":       "print(value) -> Unit",
		"print.write":       "write(value) -> Unit",
		"audit.record":      "record(event: Atom | String) -> AuditEntry",
		"audit.count":       "count() -> Int",
		"audit.entries":     "entries() -> List<AuditEntry>",
		"chan.new":          "new(capacity: Int) -> chan<T>",
		"chan.send":         "send(ch: chan<T>, value: T) -> Result<Unit, ChanError>",
		"chan.recv":         "recv(ch: chan<T>) -> Result<T, ChanError>",
		"chan.close":        "close(ch: chan<T>) -> Result<Unit, ChanError>",
		// spawn is structurally typed: the declared `name` parameter is
		// documentation-shaped and the remaining arguments are checked
		// positionally against the named task's own signature.
		"spawn.spawn": "spawn(name: String, args...) -> task",
		"spawn.poll":  "poll(t: task) -> TaskStatus",
		// The Identity surface (M36a). The gym's seeded implementation lands
		// in batch 3; the signatures stay here so world verification and the
		// diagnostic surface are honest today.
		"identity.login":          "login(p: Principal<R>) -> Result<Session<R>, AuthError>",
		"identity.verify":         "verify(email, secret) -> Result<Principal<R>, AuthError>",
		"identity.bind":           "bind(email, device_secret) -> Result<Principal<R>, AuthError>",
		"identity.principal":      "principal(session) -> Result<Principal<R>, AuthError>",
		"identity.verify_csrf":    "verify_csrf(session, token) -> Result<Session<R, Write>, AuthError>",
		"identity.logout":         "logout(session) -> Result<Unit, AuthError>",
		"identity.revoke_lineage": "revoke_lineage(session) -> Result<Int, AuthError>",
		"identity.revoke_all":     "revoke_all(p: Principal<R>) -> Result<Int, AuthError>",
	}
	return sigs[kind+"."+method]
}

// gymCap is one capability handle. Calls dispatch into the owning Gym.
type gymCap struct {
	g    *Gym
	kind string
	// head is the declared capability type the value was bound as, and allowed
	// is the world's provided method set for it (nil = no narrowing declared).
	head    string
	allowed map[string]bool
}

func (c *gymCap) Name() string      { return c.kind }
func (c *gymCap) Methods() []string { return capabilityMethods(c.kind) }

func (c *gymCap) Call(in *Interp, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	if c.kind == "net" {
		// NET-1b: `net.host(h)` mints the sealed scoped client bound to a
		// declared host, carrying the capability's transport config. The
		// allow-list and taint checks are the checker's (NET-1a); a runtime
		// call here is already a declared host.
		if method != "host" {
			return nil, belayerr.Runtime(line, col,
				"capability `net` has no method `"+method+"`",
				"`net.host(h)` mints a scoped client; then `c.get(path)` / `c.post(path, body)`")
		}
		if len(args) != 1 {
			return nil, belayerr.Runtime(line, col, "`net.host` expects 1 argument (host)")
		}
		h, ok := args[0].(StringValue)
		if !ok {
			return nil, belayerr.Runtime(line, col, "`net.host` host must be a String")
		}
		cfg := c.g.netConfig[c.head]
		return NetHostValue{Host: string(h), MaxBytes: cfg.MaxBytes,
			ConnectMS: cfg.ConnectMS, TotalMS: cfg.TotalMS}, nil
	}
	methods := capabilityMethods(c.kind)
	if !containsString(methods, method) {
		hints := make([]string, 0, len(methods)+1)
		for _, cand := range belayerr.DidYouMean(method, methods) {
			hints = append(hints, "did you mean `"+cand+"`?")
		}
		if len(methods) > 0 {
			hints = append(hints, "available methods on `"+c.kind+"`: "+strings.Join(methods, ", "))
		}
		return nil, belayerr.Runtime(line, col,
			"capability `"+c.kind+"` has no method `"+method+"`", hints...)
	}

	if c.allowed != nil && !c.allowed[method] {
		hints := []string{
			"world `" + c.g.world + "` provides `" + c.head + "` with a narrowed interface set",
			"the implementation is deliberately safer than the full capability type",
		}
		if c.head != "" {
			if names, ok := c.g.methods[c.head]; ok && len(names) > 0 {
				hints = append(hints, "provided methods: "+strings.Join(names, ", "))
			}
		}
		return nil, belayerr.Runtime(line, col,
			"capability `"+c.head+"` does not provide `"+method+"` in world `"+c.g.world+"`", hints...)
	}

	switch c.kind {
	case "fs":
		return c.callFS(method, args, line, col)
	case "arena":
		return c.callArena(method, args, line, col)
	case "db":
		return c.callDB(method, args, line, col)
	case "clock":
		return c.callClock(in, method, args, line, col)
	case "time":
		return c.callTime(in, method, args, line, col)
	case "random":
		return c.callRandom(in, method, args, line, col)
	case "print":
		return c.callPrint(method, args, line, col)
	case "audit":
		return c.callAudit(method, args, line, col)
	case "chan":
		return c.callChan(in, method, args, line, col)
	case "spawn":
		return c.callSpawn(in, method, args, line, col)
	case "identity":
		return c.callIdentity(method, args, line, col)
	}
	// Unreachable: capabilityKind only maps to the families above.
	return nil, belayerr.Runtime(line, col, "capability `"+c.kind+"` has no runtime")
}

func (c *gymCap) callFS(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	// M28b: the real-fs tier shares the fs vocabulary but not the storage.
	// Without the grant (fsReal false) this branch is never taken, so the
	// sandbox behavior below is exactly M22's.
	if c.g.fsReal {
		return c.callFSReal(method, args, line, col)
	}
	switch method {
	case "write":
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		p, err := argPath(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		content, err := argString(c.kind, method, args, 1, line, col)
		if err != nil {
			return nil, err
		}
		c.g.fsMu.Lock()
		c.g.fs[p] = content
		c.g.fsMu.Unlock()
		return FsNodeValue{Path: p, Content: content}, nil
	case "read":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		p, err := argPath(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		c.g.fsMu.RLock()
		content, ok := c.g.fs[p]
		c.g.fsMu.RUnlock()
		if !ok {
			// M22: a missing file is expected data-dependent failure, a value.
			return resultErr("missing"), nil
		}
		return resultOK(StringValue(content)), nil
	case "exists":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		p, err := argPath(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		c.g.fsMu.RLock()
		_, ok := c.g.fs[p]
		c.g.fsMu.RUnlock()
		return BoolValue(ok), nil
	case "list":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		p, err := argPath(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		var keys []string
		c.g.fsMu.RLock()
		for k := range c.g.fs {
			if pathUnder(k, p) {
				keys = append(keys, k)
			}
		}
		c.g.fsMu.RUnlock()
		sort.Strings(keys)
		out := make(ListValue, len(keys))
		for i, k := range keys {
			out[i] = StringValue(k)
		}
		return out, nil
	case "delete":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		p, err := argPath(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		// The exists check and the delete hold ONE write lock, so a
		// concurrent delete can never slip between them: the refusal and the
		// deletion are atomic against the map.
		c.g.fsMu.Lock()
		if _, ok := c.g.fs[p]; !ok {
			c.g.fsMu.Unlock()
			return nil, belayerr.Runtime(line, col,
				"no such file in the scratch fs: "+fmt.Sprintf("%q", p))
		}
		delete(c.g.fs, p)
		c.g.fsMu.Unlock()
		return UnitValue{}, nil
	}
	return nil, belayerr.Runtime(line, col, "capability `fs` has no method `"+method+"`")
}

func (c *gymCap) callDB(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	v, err := c.callDBInner(method, args, line, col)
	if err == nil {
		if serr := c.g.takeStoreError(line, col); serr != nil {
			return nil, serr
		}
	}
	return v, err
}

func (c *gymCap) callDBInner(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	switch method {
	case "row":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		id, err := argInt(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		table, terr := c.g.dbTableFor(ScopeValue{}, line, col)
		if terr != nil {
			return nil, terr
		}
		row, ok := c.g.db.Row(table, id)
		if !ok {
			// M22: a missing row is expected data-dependent failure, a value.
			return resultErr("missing"), nil
		}
		return resultOK(row), nil
	case "count":
		if err := wantArgs(c.kind, method, args, 0, line, col); err != nil {
			return nil, err
		}
		table, terr := c.g.dbTableFor(ScopeValue{}, line, col)
		if terr != nil {
			return nil, terr
		}
		return IntValue(c.g.db.Count(table)), nil
	case "rows":
		if err := wantArgs(c.kind, method, args, 0, line, col); err != nil {
			return nil, err
		}
		table, terr := c.g.dbTableFor(ScopeValue{}, line, col)
		if terr != nil {
			return nil, terr
		}
		rows := c.g.db.Rows(table)
		out := make(ListValue, len(rows))
		for i, r := range rows {
			out[i] = r
		}
		return out, nil
	case "scoped":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		return c.g.scopeFromPrincipal(p), nil
	case "rows_for":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		sv := c.g.scopeFromPrincipal(p)
		table, terr := c.g.dbTableFor(sv, line, col)
		if terr != nil {
			return nil, terr
		}
		rows := c.g.db.RowsFor(table, sv, c.g.nowMillis())
		out := make(ListValue, len(rows))
		for i, r := range rows {
			out[i] = r
		}
		return out, nil
	case "count_for":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		sv := c.g.scopeFromPrincipal(p)
		table, terr := c.g.dbTableFor(sv, line, col)
		if terr != nil {
			return nil, terr
		}
		return IntValue(c.g.db.CountFor(table, sv, c.g.nowMillis())), nil
	case "sum_for", "avg_for", "min_for", "max_for":
		// IT-3: the one-shot aggregate beside count_for. It reads rows, so R3
		// applies: the Principal is mandatory (the checker rejects a raw
		// aggregate; this is the checked spelling). The row set is the same
		// scope-derived set rows_for uses.
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		field, err := aggFieldArg(c.kind, method, args, 1, line, col)
		if err != nil {
			return nil, err
		}
		op := strings.TrimSuffix(method, "_for")
		sv := c.g.scopeFromPrincipal(p)
		table, terr := c.g.dbTableFor(sv, line, col)
		if terr != nil {
			return nil, terr
		}
		value, status := c.g.db.AggregateFor(table, sv, c.g.nowMillis(), op, field)
		return aggValue(method, value, status, field, line, col)
	case "count_by_for", "sum_by_for", "avg_by_for", "min_by_for", "max_by_for":
		// IT-3 phase 2: the raw grouped one-shots beside count_for. R3 applies
		// exactly as for the ungrouped one-shots: the Principal is mandatory,
		// and the row set is the same scope-derived set rows_for uses. The
		// grouping is the shared in-memory fold, never SQL.
		op := strings.TrimSuffix(strings.TrimSuffix(method, "_for"), "_by")
		want := 2
		if op != "count" {
			want = 3
		}
		if err := wantArgs(c.kind, method, args, want, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		group, err := aggFieldArg(c.kind, method, args, 1, line, col)
		if err != nil {
			return nil, err
		}
		valueField := ""
		if want == 3 {
			valueField, err = aggFieldArg(c.kind, method, args, 2, line, col)
			if err != nil {
				return nil, err
			}
		}
		sv := c.g.scopeFromPrincipal(p)
		table, terr := c.g.dbTableFor(sv, line, col)
		if terr != nil {
			return nil, terr
		}
		rows := c.g.db.RowsFor(table, sv, c.g.nowMillis())
		groups, bad, status := groupScopedRows(rows, op, group, valueField)
		return groupValue(method, groups, bad, status, line, col)
	case "row_for":
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		id, err := argInt(c.kind, method, args, 1, line, col)
		if err != nil {
			return nil, err
		}
		sv := c.g.scopeFromPrincipal(p)
		table, terr := c.g.dbTableFor(sv, line, col)
		if terr != nil {
			return nil, terr
		}
		row, ok := c.g.db.RowFor(table, sv, c.g.nowMillis(), id)
		if !ok {
			return resultErr("missing"), nil
		}
		return resultOK(row), nil
	case "update_for":
		if err := wantArgs(c.kind, method, args, 3, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		id, err := argInt(c.kind, method, args, 1, line, col)
		if err != nil {
			return nil, err
		}
		row, ok := args[2].(*RowValue)
		if !ok {
			return nil, argTypeErr(c.kind, method, 2, args[2], "Row", line, col)
		}
		sv := c.g.scopeFromPrincipal(p)
		table, terr := c.g.dbTableFor(sv, line, col)
		if terr != nil {
			return nil, terr
		}
		updated, ok := c.g.db.UpdateFor(table, sv, c.g.nowMillis(), id, row)
		if !ok {
			return resultErrDb("denied"), nil
		}
		return resultOK(updated), nil
	case "insert_for":
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		sv := c.g.scopeFromPrincipal(p)
		// The collections form (record-surface arc I3, design-record-surface
		// §2.1): a List<Row> argument dispatches to the bulk path — ONE call,
		// chunked across the child's frames by measured size, all-or-nothing
		// per call (ruling 2: any failing record rolls the whole call back).
		// A single RowValue stays the single-row path, byte-identical with
		// the pre-arc wire.
		if list, ok := args[1].(ListValue); ok {
			rows := make([]*RowValue, 0, len(list))
			for i, el := range list {
				row, ok := el.(*RowValue)
				if !ok {
					return nil, belayerr.Runtime(line, col,
						fmt.Sprintf("element %d of the list argument to `%s.%s` must be a Row, got %s", i, c.kind, method, TypeName(el)))
				}
				rows = append(rows, row)
			}
			// The list is ONE call into ONE table: the first record's Table
			// tag resolves the selector exactly as the single-row path's
			// does, and every tagged record must name the SAME table — a
			// list spanning two tables is a refusal, never a guessed split.
			sel := sv
			if len(rows) > 0 && rows[0].Table != "" {
				sel.Table = strings.ToLower(rows[0].Table)
			}
			table, terr := c.g.dbTableFor(sel, line, col)
			if terr != nil {
				return nil, terr
			}
			for _, row := range rows {
				if row.Table != "" && strings.ToLower(row.Table) != table {
					return nil, belayerr.Runtime(line, col,
						fmt.Sprintf("`%s.%s` list spans tables: a record tagged %q sits beside records for %q — split the call per table", c.kind, method, row.Table, table))
				}
			}
			inserted, ok := c.g.db.BulkInsertFor(table, sv, c.g.nowMillis(), rows)
			if !ok {
				return resultErrDb("denied"), nil
			}
			out := make(ListValue, len(inserted))
			for i := range inserted {
				out[i] = inserted[i]
			}
			return resultOK(out), nil
		}
		row, ok := args[1].(*RowValue)
		if !ok {
			return nil, argTypeErr(c.kind, method, 1, args[1], "Row", line, col)
		}
		// Storage-generalization I3: the row literal carries its own table tag
		// (stamped by evalRowsConstruction), so `db.insert_for(p, Notes(...))`
		// inserts into exactly the table the declaration named — the tag is
		// validated declared like a scope's bound table. A hand-built row (no
		// tag) resolves the ordinary way: the scope's binding, or the single
		// declared schema.
		sel := sv
		if row.Table != "" {
			sel.Table = strings.ToLower(row.Table)
		}
		table, terr := c.g.dbTableFor(sel, line, col)
		if terr != nil {
			return nil, terr
		}
		inserted, ok := c.g.db.InsertFor(table, sv, c.g.nowMillis(), row)
		if !ok {
			return resultErrDb("denied"), nil
		}
		return resultOK(inserted), nil
	case "delete_for":
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		id, err := argInt(c.kind, method, args, 1, line, col)
		if err != nil {
			return nil, err
		}
		sv := c.g.scopeFromPrincipal(p)
		table, terr := c.g.dbTableFor(sv, line, col)
		if terr != nil {
			return nil, terr
		}
		if !c.g.db.DeleteFor(table, sv, c.g.nowMillis(), id) {
			return resultErrDb("denied"), nil
		}
		return resultOK(UnitValue{}), nil
	case "upsert_for":
		// The keyed write (record-surface arc I2, §4.3): insert-or-REPLACE-
		// all-fields by the declared natural key. The parent never
		// checks-then-acts — the row goes over the wire and the child's
		// single `ON CONFLICT` statement closes the race. The table resolves
		// via the row's Table tag exactly as `insert_for`'s does.
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		row, ok := args[1].(*RowValue)
		if !ok {
			return nil, argTypeErr(c.kind, method, 1, args[1], "Row", line, col)
		}
		sv := c.g.scopeFromPrincipal(p)
		sel := sv
		if row.Table != "" {
			sel.Table = strings.ToLower(row.Table)
		}
		table, terr := c.g.dbTableFor(sel, line, col)
		if terr != nil {
			return nil, terr
		}
		updated, ok := c.g.db.UpsertFor(table, sv, c.g.nowMillis(), row)
		if !ok {
			return resultErrDb("denied"), nil
		}
		return resultOK(updated), nil
	case "row_for_key", "delete_for_key":
		// The keyed READ and the keyed delete (record-surface arc I2, §4.4 +
		// the owner's flag ruling 1): the key is a within-scope selector, so
		// the scope's predicate applies exactly as to `row_for`/`delete_for`,
		// and an absent key answers the same denial shape (the scope is never
		// an existence oracle). The key field comes from the declared schema
		// the table resolves to — a keyless table is refused loudly here (the
		// belt behind the checker's check-time refusal; the runtime never
		// answers a keyed verb with a guessed key).
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		sv := c.g.scopeFromPrincipal(p)
		table, terr := c.g.dbTableFor(sv, line, col)
		if terr != nil {
			return nil, terr
		}
		schema := c.g.rowsSchemaForTable(table)
		keyField := ""
		if schema != nil && len(schema.KeyFields) > 0 {
			keyField = schema.KeyFields[0]
		}
		if keyField == "" {
			return nil, belayerr.Runtime(line, col,
				"`"+method+"` addresses table `"+table+"`, which declares no `key` field", []string{
					"mark the natural key: `rows " + schemaNameFor(table, schema) + " { path: String key, ... }`",
					"the keyed verbs conflict on the table's natural key; a keyless table refuses them",
					"the record-surface arc (design-record-surface §4.3): never a silent plain insert",
				}...)
		}
		key := &RowValue{Fields: map[string]Value{keyField: args[1]}}
		if method == "row_for_key" {
			row, ok := c.g.db.RowForKey(table, sv, c.g.nowMillis(), key)
			if !ok {
				return resultErrDb("denied"), nil
			}
			return resultOK(row), nil
		}
		if !c.g.db.DeleteForKey(table, sv, c.g.nowMillis(), key) {
			return resultErrDb("denied"), nil
		}
		return resultOK(UnitValue{}), nil
	}
	return nil, belayerr.Runtime(line, col, "capability `db` has no method `"+method+"`")
}

func (c *gymCap) callClock(in *Interp, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	if err := wantArgs(c.kind, method, args, 0, line, col); err != nil {
		return nil, err
	}
	// The I4 cutover: the observation order is the request's OWN stream. The
	// base came from the admission sequence (harnessSteps); each observation
	// advances this request's clock exactly one step, and no other request's
	// observations shift it.
	ms := in.observedMillis()
	in.obsSteps++
	if method == "iso" {
		return StringValue(time.UnixMilli(ms).UTC().Format(time.RFC3339)), nil
	}
	return IntValue(ms), nil
}

// callTime implements the deployment-facing `time` family. It has one verb,
// `now`, returning epoch milliseconds; there is no Date type, no formatting,
// and no setter.
//
// The source is TIER-SELECTED and never program-chosen (D-T-b):
//
//   - gym tier (no injected wall clock): read the SAME logical clock
//     clock.now reads, advancing one observation exactly like callClock, so a
//     recorded sequence replays byte-for-byte;
//   - wall/attested tier (serve injected the deployment clock): return the
//     injected reading, floored at the last value so the program never sees
//     time run backwards. The per-request R4 step still advances `clock`; the
//     two families share one authority per tier and cannot fork.
func (c *gymCap) callTime(in *Interp, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	if method != "now" {
		return nil, belayerr.Runtime(line, col, "capability `time` has no method `"+method+"`")
	}
	if err := wantArgs(c.kind, method, args, 0, line, col); err != nil {
		return nil, err
	}
	if c.g.wallClock != nil {
		ms := c.g.wallClock()
		// THE GUARD: the monotonic floor is a two-field invariant
		// (timeLast, timeSeen), so the read-modify-write holds timeMu.
		c.g.timeMu.Lock()
		if c.g.timeSeen && ms < c.g.timeLast {
			ms = c.g.timeLast
		}
		c.g.timeLast = ms
		c.g.timeSeen = true
		c.g.timeMu.Unlock()
		return IntValue(ms), nil
	}
	// The gym tier reads the SAME per-request logical stream clock.now reads,
	// advancing one observation exactly like callClock, so a recorded sequence
	// replays byte-for-byte (the admission-derived base + this request's own
	// observations — see Interp.observedMillis).
	ms := in.observedMillis()
	in.obsSteps++
	return IntValue(ms), nil
}

func (c *gymCap) callRandom(in *Interp, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	switch method {
	case "next":
		if err := wantArgs(c.kind, method, args, 0, line, col); err != nil {
			return nil, err
		}
		// The I4 cutover: the stream is the request's own, derived from (gym
		// seed, the request's admission sequence) — see admissionStream. One
		// request's draws never shift another request's values.
		return IntValue(int64(in.rng.Uint64() >> 1)), nil
	case "int":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		max, err := argInt(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		if max <= 0 {
			return nil, belayerr.Runtime(line, col,
				"random.int requires a positive bound", []string{
					fmt.Sprintf("got %d", max),
					"try `random.int(100)`",
				}...)
		}
		return IntValue(in.rng.Int64N(max)), nil
	}
	return nil, belayerr.Runtime(line, col, "capability `random` has no method `"+method+"`")
}

func (c *gymCap) callPrint(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
		return nil, err
	}
	var werr error
	if method == "print" {
		_, werr = fmt.Fprintln(c.g.stdout, Display(args[0]))
	} else {
		_, werr = fmt.Fprint(c.g.stdout, Display(args[0]))
	}
	if werr != nil {
		return nil, belayerr.Runtime(line, col, "write print output: "+werr.Error())
	}
	return UnitValue{}, nil
}

func (c *gymCap) callAudit(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	switch method {
	case "record":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		switch args[0].(type) {
		case AtomValue, StringValue:
		default:
			return nil, belayerr.Runtime(line, col,
				"audit.record expects an Atom or String event, got "+TypeName(args[0]), []string{
					"try `audit.record(.report_read)`",
				}...)
		}
		// THE GUARD: the append and the seq it stamps are one write under
		// auditMu, so a concurrent record can never mint a duplicate seq or
		// lose an entry.
		c.g.auditMu.Lock()
		entry := AuditEntryValue{Seq: int64(len(c.g.audit)) + 1, Event: args[0]}
		c.g.audit = append(c.g.audit, entry)
		c.g.auditMu.Unlock()
		return entry, nil
	case "count":
		if err := wantArgs(c.kind, method, args, 0, line, col); err != nil {
			return nil, err
		}
		c.g.auditMu.RLock()
		n := len(c.g.audit)
		c.g.auditMu.RUnlock()
		return IntValue(n), nil
	case "entries":
		if err := wantArgs(c.kind, method, args, 0, line, col); err != nil {
			return nil, err
		}
		c.g.auditMu.RLock()
		out := make(ListValue, len(c.g.audit))
		for i, e := range c.g.audit {
			out[i] = e
		}
		c.g.auditMu.RUnlock()
		return out, nil
	}
	return nil, belayerr.Runtime(line, col, "capability `audit` has no method `"+method+"`")
}

// chanState is one channel in the gym: a bounded FIFO of values plus the
// closed flag.
//
// M28a: capacity 0 is the UNBUFFERED rendezvous. Such a channel has no buffer;
// it hands a value from a sender to a receiver directly, and the side that
// arrives first parks. Only an unbuffered channel parks a task: a buffered
// channel keeps M27's value-shaped outcomes (full, empty, closed) and never
// suspends one. Send appends at the tail, recv pops from the head, so buffered
// ordering is exactly FIFO and a run of the same program is reproducible.
type chanState struct {
	capacity int
	buf      []Value
	closed   bool

	// senders and recvs are the FIFO queues of parked halves of an unfinished
	// rendezvous. An entry is removed by whoever resolves it (the matching
	// verb) or by close, which marks every entry closed. The parked TASK is not
	// queued here: it stays on the Go stack inside its pump, so no wakeup is
	// needed — the pump stops when the entry's flag flips and the task resumes
	// where it blocked.
	senders []*parkedSend
	recvs   []*parkedRecv
}

// parkedSend is one suspended send on an unbuffered channel.
type parkedSend struct {
	value  Value
	taken  bool // a recv consumed the value
	closed bool // the channel closed while the sender waited
	task   int64
}

// parkedRecv is one suspended recv on an unbuffered channel. A parked receiver
// has nowhere to put a value handed over by a send, so the handover writes
// value/got here.
type parkedRecv struct {
	value  Value
	got    bool // a send handed over a value
	closed bool // the channel closed while the receiver waited
	task   int64
}

// callChan implements the M27 channel family plus the M28a rendezvous.
//
// The failure model is runtime-honest and value-shaped (the M16 error
// philosophy):
//
//   - new(capacity) with capacity < 0 is a program error (E_RUNTIME).
//     capacity == 0 is the unbuffered rendezvous, legal once a scheduler
//     exists (M28a); capacity >= 1 is a bounded buffer.
//   - Buffered: send on a full channel is Result.err(ChanError.full); recv on
//     a live empty one is Result.err(ChanError.empty). A send never silently
//     drops.
//   - Unbuffered: send and recv SUSPEND the task instead of reporting
//     full/empty. The value is handed over directly when the peer is already
//     parked; otherwise the task parks and the scheduler runs ready tasks until
//     the rendezvous completes (see sched.go for the pump, the seeded pick, and
//     the resume ordering). A rendezvous that can never complete is
//     E_DEADLOCK, not a hang.
//   - send on a closed channel is Result.err(ChanError.closed) for both kinds;
//     a task parked on a channel that is closed wakes with `closed` (the value
//     is never silently lost: the sender is told).
//   - recv drains the buffer first, then reports closed. Draining before
//     reporting closed is what makes "no lost messages" true: a value sent
//     before close is still observable after close.
//   - close is IDEMPOTENT and returns Result.ok(Unit): closing twice is a
//     cleanup retry, not a data-loss event.
func (c *gymCap) callChan(in *Interp, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	switch method {
	case "new":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		capacity, err := argInt(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		if capacity < 0 {
			return nil, belayerr.Runtime(line, col,
				"chan.new requires a non-negative capacity", []string{
					fmt.Sprintf("got %d", capacity),
					"`0` is the unbuffered rendezvous: send and recv wait for a peer (M28a)",
					"a positive capacity is a bounded buffer; a full or empty buffer is a value",
					"try `let ch: chan<Int> = channels.new(0)`",
				}...)
		}
		// The registry mint (counter + map insert) is one write under the
		// chan guard (the census, §2.2): two concurrent requests can mint
		// channels at once, and the ids must never collide.
		c.g.chanMu.Lock()
		c.g.chanNext++
		id := c.g.chanNext
		c.g.chans[id] = &chanState{capacity: int(capacity)}
		c.g.chanMu.Unlock()
		return ChanValue{ID: id}, nil
	case "send":
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		ch, err := c.chanArg(method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		if ch.closed {
			return resultErrChan("closed"), nil
		}
		// COPY-ON-BOUNDARY (memory-arc milestone ①): the channel retains a
		// store-owned clone, never the sender's value. A buffered send parks it
		// in the FIFO; a rendezvous parks it in a parkedSend or writes it into
		// a parkedRecv. Every one of those sites outlives the send statement,
		// so a region-owned value must not be reachable through it.
		if ch.capacity == 0 {
			return c.rendezvousSend(in, ch, cloneValue(args[1]), line, col)
		}
		if len(ch.buf) >= ch.capacity {
			return resultErrChan("full"), nil
		}
		ch.buf = append(ch.buf, cloneValue(args[1]))
		return resultOK(UnitValue{}), nil
	case "recv":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		ch, err := c.chanArg(method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		if len(ch.buf) > 0 {
			v := ch.buf[0]
			ch.buf = ch.buf[1:]
			return resultOK(v), nil
		}
		if ch.capacity == 0 {
			return c.rendezvousRecv(in, ch, line, col)
		}
		if ch.closed {
			return resultErrChan("closed"), nil
		}
		return resultErrChan("empty"), nil
	case "close":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		ch, err := c.chanArg(method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		// Closing wakes every parked half with `closed`. The waiters' pumps
		// then stop and their calls return ChanError.closed; the sender is
		// told the value was not delivered, so a close is never a silent drop.
		if !ch.closed {
			ch.closed = true
			for _, s := range ch.senders {
				s.closed = true
			}
			for _, r := range ch.recvs {
				r.closed = true
			}
			ch.senders, ch.recvs = nil, nil
		}
		return resultOK(UnitValue{}), nil
	}
	return nil, belayerr.Runtime(line, col, "capability `chan` has no method `"+method+"`")
}

// rendezvousSend is the unbuffered send: hand the value to a parked receiver,
// or park and pump until one arrives. The rendezvous is FIFO: the oldest parked
// receiver takes this value.
func (c *gymCap) rendezvousSend(in *Interp, ch *chanState, v Value, line, col int) (Value, *belayerr.Err) {
	if in == nil {
		return nil, belayerr.Runtime(line, col,
			"an unbuffered channel needs the running scheduler", []string{
				"chan.new(0) is the rendezvous form; it suspends a task until a peer arrives",
				"this gym call has no scheduler attached, so no task can be suspended",
			}...)
	}
	if len(ch.recvs) > 0 {
		r := ch.recvs[0]
		ch.recvs = ch.recvs[1:]
		r.value, r.got = v, true
		return resultOK(UnitValue{}), nil
	}
	ps := &parkedSend{value: v, task: in.taskID()}
	ch.senders = append(ch.senders, ps)
	if err := in.pumpUntil(func() bool { return ps.taken || ps.closed },
		"send on an unbuffered channel", line, col); err != nil {
		return nil, err
	}
	if ps.closed && !ps.taken {
		return resultErrChan("closed"), nil
	}
	return resultOK(UnitValue{}), nil
}

// rendezvousRecv is the unbuffered recv: take the oldest parked sender's value,
// or park and pump until a send arrives. Closing while parked reports
// ChanError.closed, never an empty value.
func (c *gymCap) rendezvousRecv(in *Interp, ch *chanState, line, col int) (Value, *belayerr.Err) {
	if in == nil {
		return nil, belayerr.Runtime(line, col,
			"an unbuffered channel needs the running scheduler", []string{
				"chan.new(0) is the rendezvous form; it suspends a task until a peer arrives",
				"this gym call has no scheduler attached, so no task can be suspended",
			}...)
	}
	if len(ch.senders) > 0 {
		s := ch.senders[0]
		ch.senders = ch.senders[1:]
		s.taken = true
		return resultOK(s.value), nil
	}
	if ch.closed {
		return resultErrChan("closed"), nil
	}
	pr := &parkedRecv{task: in.taskID()}
	ch.recvs = append(ch.recvs, pr)
	if err := in.pumpUntil(func() bool { return pr.got || pr.closed },
		"recv on an unbuffered channel", line, col); err != nil {
		return nil, err
	}
	if pr.closed && !pr.got {
		return resultErrChan("closed"), nil
	}
	return resultOK(pr.value), nil
}

// callSpawn implements the M28a task family. `spawn` is structurally typed: the
// declared `name` parameter is documentation-shaped, and the remaining
// arguments are the already-evaluated bindings for the named task. `poll` is
// the lifecycle read and the deterministic join (see pollTask).
func (c *gymCap) callSpawn(in *Interp, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	switch method {
	case "spawn":
		if len(args) < 1 {
			hints := []string{}
			if sig := methodSignature(c.kind, method); sig != "" {
				hints = append(hints, "signature: `"+sig+"`")
			}
			hints = append(hints, "the first argument is the task's function name, bound by a string literal")
			return nil, belayerr.Runtime(line, col,
				"`spawn.spawn` expects a task name and its arguments", hints...)
		}
		name, err := argString(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		if in == nil || c.g.prog == nil {
			return nil, belayerr.Runtime(line, col,
				"`spawn` needs a running program", []string{
					"a task is a named function plus its arguments; there is no program to resolve the name in",
				}...)
		}
		return in.spawnTask(name, args[1:], line, col)
	case "poll":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		if in == nil {
			return nil, belayerr.Runtime(line, col, "`poll` needs the running scheduler")
		}
		return in.pollTask(args[0], line, col)
	}
	return nil, belayerr.Runtime(line, col, "capability `spawn` has no method `"+method+"`")
}

// chanArg resolves one argument to its channel state. A non-channel argument
// and a channel id the gym never issued are both runtime errors: the first is
// a checker bypass, the second a corrupted handle. The registry lookup takes
// the chan guard's read lock; the returned state is the one request-owned
// FIFO the caller then uses (the guard covers the registry, not the FIFO).
func (c *gymCap) chanArg(method string, args []Value, idx, line, col int) (*chanState, *belayerr.Err) {
	ch, ok := args[idx].(ChanValue)
	if !ok {
		return nil, argTypeErr(c.kind, method, idx, args[idx], "chan", line, col)
	}
	c.g.chanMu.RLock()
	state := c.g.chans[ch.ID]
	c.g.chanMu.RUnlock()
	if state == nil {
		return nil, belayerr.Runtime(line, col,
			fmt.Sprintf("channel handle #%d is not live in this run", ch.ID), []string{
				"a channel is created by `channels.new(capacity)`",
				"channel values cannot be forged; an id the run never issued is a runtime error",
			}...)
	}
	return state, nil
}

// missingCap is a capability the gym profile does not provide. It exists so a
// program that never calls it still runs; the first call names the gap.
type missingCap struct {
	label string
	param string
	world string
}

func (m *missingCap) Name() string      { return m.label }
func (m *missingCap) Methods() []string { return nil }

func (m *missingCap) Call(_ *Interp, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	world := m.world
	if world == "" {
		world = "demo"
	}
	msg := "capability `" + m.label + "` is not provided by world `" + world + "`"
	if m.param != "" {
		msg = "capability `" + m.label + "` (parameter `" + m.param + "`) is not provided by world `" + world + "`"
	}
	return nil, belayerr.Runtime(line, col, msg, []string{
		"world `" + world + "` grants fs, db, clock, random, print, audit, channels, and tasks; net is NONE",
		"capability method results are not modeled for this type",
		"remove the call, or declare a world that provides it (`belay check --world ...`)",
	}...)
}

// wantArgs enforces exact arity and produces a signature hint.
func wantArgs(kind, method string, args []Value, want, line, col int) *belayerr.Err {
	if len(args) == want {
		return nil
	}
	hints := []string{}
	if sig := methodSignature(kind, method); sig != "" {
		hints = append(hints, "signature: `"+sig+"`")
	}
	return belayerr.Runtime(line, col,
		fmt.Sprintf("`%s.%s` expects %d argument(s), got %d", kind, method, want, len(args)),
		hints...)
}

func argString(kind, method string, args []Value, idx, line, col int) (string, *belayerr.Err) {
	s, ok := args[idx].(StringValue)
	if !ok {
		return "", argTypeErr(kind, method, idx, args[idx], "String", line, col)
	}
	return string(s), nil
}

// argCredential reads one credential argument (SE-1 Layer 5, the runtime half
// of sink admission). It accepts a plain String or the opaque SecretValue the
// `secrets` door resolves; anything else keeps argString's refusal. It exists
// ONLY for the declared sink positions — the credential index of
// Identity.verify and Identity.bind — so a secret can flow into exactly one
// place and nowhere else; every other string argument stays String-only, and
// a SecretValue reaching any other parameter is the loud type error.
func argCredential(kind, method string, args []Value, idx, line, col int) (string, *belayerr.Err) {
	switch s := args[idx].(type) {
	case StringValue:
		return string(s), nil
	case SecretValue:
		return s.secret(), nil
	}
	return "", argTypeErr(kind, method, idx, args[idx], "String", line, col)
}

func argInt(kind, method string, args []Value, idx, line, col int) (int64, *belayerr.Err) {
	n, ok := args[idx].(IntValue)
	if !ok {
		return 0, argTypeErr(kind, method, idx, args[idx], "Int", line, col)
	}
	return int64(n), nil
}

func argPath(kind, method string, args []Value, idx, line, col int) (string, *belayerr.Err) {
	raw, err := argString(kind, method, args, idx, line, col)
	if err != nil {
		return "", err
	}
	p, ok := scratchPath(raw)
	if !ok {
		return "", belayerr.Runtime(line, col,
			"invalid scratch path: "+fmt.Sprintf("%q", raw), []string{
				"paths are non-empty strings, scoped under the virtual root `/`",
				"try `/notes/report.txt`",
			}...)
	}
	return p, nil
}

func argTypeErr(kind, method string, idx int, got Value, want string, line, col int) *belayerr.Err {
	hints := []string{}
	if sig := methodSignature(kind, method); sig != "" {
		hints = append(hints, "signature: `"+sig+"`")
	}
	return belayerr.Runtime(line, col,
		fmt.Sprintf("argument %d to `%s.%s` must be %s, got %s",
			idx+1, kind, method, want, TypeName(got)), hints...)
}

// scratchPath normalizes a path inside the virtual root. `path.Clean` resolves
// `..` against the root, so traversal cannot leave the scratch tree: the root
// is the whole world in the gym.
func scratchPath(raw string) (string, bool) {
	if raw == "" || strings.ContainsRune(raw, 0) {
		return "", false
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	return path.Clean(raw), true
}

func pathUnder(p, prefix string) bool {
	if prefix == "/" {
		return true
	}
	return p == prefix || strings.HasPrefix(p, prefix+"/")
}

func containsString(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}
