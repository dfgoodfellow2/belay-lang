package interp

import (
	"fmt"
	"io"
	"math/rand/v2"
	"path"
	"sort"
	"strings"
	"time"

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
	db     *ScratchDB

	fs      map[string]string
	audit   []AuditEntryValue
	rng     *rand.Rand
	clockAt int64    // number of clock observations so far
	foreign *Harness // out-of-process foreign harness, nil when unconfigured

	// chans is the M27 channel store, keyed by channel identity. Each channel
	// is a bounded FIFO of values. Identity is a monotonic integer handed out
	// by chanNext, so a channel value is cheap to copy and two channels are
	// never confused. The store is per-Gym (per-run), which is what keeps
	// channel behavior deterministic and seedable: there is no scheduler and
	// therefore no interleaving to randomize.
	chans    map[int64]*chanState
	chanNext int64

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
}

// NewGym builds a run's demo capability profile. stdout receives print output;
// a nil writer discards it.
func NewGym(seed int64, stdout io.Writer) *Gym {
	return NewGymInWorld(seed, stdout, "demo")
}

// NewGymInWorld builds the runtime for one capability world. Today the gym
// implements `demo`; a project-declared world has no runtime yet and `belay run`
// refuses it before this point.
func NewGymInWorld(seed int64, stdout io.Writer, world string) *Gym {
	if stdout == nil {
		stdout = io.Discard
	}
	if world == "" {
		world = "demo"
	}
	return &Gym{
		seed:   seed,
		stdout: stdout,
		db:     NewScratchDB(seed),
		fs:     make(map[string]string),
		rng:    rand.New(rand.NewPCG(uint64(seed), 0x9e3779b97f4a7c15)),
		world:  world,
		chans:  make(map[int64]*chanState),
	}
}

// World returns the capability profile this gym implements.
func (g *Gym) World() string { return g.world }

// SetCapabilityTables installs the program's declared world tables. They are
// the source of runtime dispatch: a head's gym family and allowed method set
// come from the interfaces it declares, not from its spelling.
func (g *Gym) SetCapabilityTables(caps map[string][]string, kinds map[string]string, methods map[string][]string) {
	g.caps, g.kinds, g.methods = caps, kinds, methods
}

// SetForeignHarness installs the out-of-process foreign harness. Without one,
// a foreign call keeps its E_FOREIGN "not available in the gym" diagnostic.
func (g *Gym) SetForeignHarness(h *Harness) { g.foreign = h }

// ForeignHarness returns the installed harness, or nil.
func (g *Gym) ForeignHarness() *Harness { return g.foreign }

// GymCapabilities returns the capability families the gym grants, in the order
// used by diagnostics.
func GymCapabilities() []string {
	return []string{"fs", "db", "clock", "random", "print", "audit", "chan"}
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
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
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
	case strings.Contains(h, "clock"):
		return "clock"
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
	case "db":
		return []string{"count", "row", "rows"}
	case "clock":
		return []string{"iso", "now"}
	case "random":
		return []string{"int", "next"}
	case "print":
		return []string{"print", "write"}
	case "audit":
		return []string{"count", "entries", "record"}
	case "chan":
		return []string{"close", "new", "recv", "send"}
	default:
		return nil
	}
}

func methodSignature(kind, method string) string {
	sigs := map[string]string{
		"fs.read":       "read(path: String) -> String",
		"fs.write":      "write(path: String, content: String) -> FsNode",
		"fs.exists":     "exists(path: String) -> Bool",
		"fs.list":       "list(path: String) -> List<String>",
		"fs.delete":     "delete(path: String) -> Unit",
		"db.row":        "row(id: Int) -> Row",
		"db.count":      "count() -> Int",
		"db.rows":       "rows() -> List<Row>",
		"clock.now":     "now() -> Int",
		"clock.iso":     "iso() -> String",
		"random.next":   "next() -> Int",
		"random.int":    "int(max: Int) -> Int",
		"print.print":   "print(value) -> Unit",
		"print.write":   "write(value) -> Unit",
		"audit.record":  "record(event: Atom | String) -> AuditEntry",
		"audit.count":   "count() -> Int",
		"audit.entries": "entries() -> List<AuditEntry>",
		"chan.new":      "new(capacity: Int) -> chan<T>",
		"chan.send":     "send(ch: chan<T>, value: T) -> Result<Unit, ChanError>",
		"chan.recv":     "recv(ch: chan<T>) -> Result<T, ChanError>",
		"chan.close":    "close(ch: chan<T>) -> Result<Unit, ChanError>",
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

func (c *gymCap) Call(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	if c.kind == "net" {
		return nil, belayerr.Runtime(line, col, "no network in the gym", []string{
			"the gym profile grants fs, db, clock, random, print, audit, and channels; net is NONE in v0",
			"a demo that needs the network is a demo of the wrong thing",
			"remove the call, or run it outside the gym",
		}...)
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
	case "db":
		return c.callDB(method, args, line, col)
	case "clock":
		return c.callClock(method, args, line, col)
	case "random":
		return c.callRandom(method, args, line, col)
	case "print":
		return c.callPrint(method, args, line, col)
	case "audit":
		return c.callAudit(method, args, line, col)
	case "chan":
		return c.callChan(method, args, line, col)
	}
	// Unreachable: capabilityKind only maps to the families above.
	return nil, belayerr.Runtime(line, col, "capability `"+c.kind+"` has no runtime")
}

func (c *gymCap) callFS(method string, args []Value, line, col int) (Value, *belayerr.Err) {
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
		c.g.fs[p] = content
		return FsNodeValue{Path: p, Content: content}, nil
	case "read":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		p, err := argPath(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		content, ok := c.g.fs[p]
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
		_, ok := c.g.fs[p]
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
		for k := range c.g.fs {
			if pathUnder(k, p) {
				keys = append(keys, k)
			}
		}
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
		if _, ok := c.g.fs[p]; !ok {
			return nil, belayerr.Runtime(line, col,
				"no such file in the scratch fs: "+fmt.Sprintf("%q", p))
		}
		delete(c.g.fs, p)
		return UnitValue{}, nil
	}
	return nil, belayerr.Runtime(line, col, "capability `fs` has no method `"+method+"`")
}

func (c *gymCap) callDB(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	switch method {
	case "row":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		id, err := argInt(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		row, ok := c.g.db.Row(id)
		if !ok {
			// M22: a missing row is expected data-dependent failure, a value.
			return resultErr("missing"), nil
		}
		return resultOK(row), nil
	case "count":
		if err := wantArgs(c.kind, method, args, 0, line, col); err != nil {
			return nil, err
		}
		return IntValue(c.g.db.Count()), nil
	case "rows":
		if err := wantArgs(c.kind, method, args, 0, line, col); err != nil {
			return nil, err
		}
		rows := c.g.db.Rows()
		out := make(ListValue, len(rows))
		for i, r := range rows {
			out[i] = r
		}
		return out, nil
	}
	return nil, belayerr.Runtime(line, col, "capability `db` has no method `"+method+"`")
}

func (c *gymCap) callClock(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	if err := wantArgs(c.kind, method, args, 0, line, col); err != nil {
		return nil, err
	}
	ms := demoEpoch.UnixMilli() + c.g.clockAt*clockStepMillis
	c.g.clockAt++
	if method == "iso" {
		return StringValue(time.UnixMilli(ms).UTC().Format(time.RFC3339)), nil
	}
	return IntValue(ms), nil
}

func (c *gymCap) callRandom(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	switch method {
	case "next":
		if err := wantArgs(c.kind, method, args, 0, line, col); err != nil {
			return nil, err
		}
		return IntValue(int64(c.g.rng.Uint64() >> 1)), nil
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
		return IntValue(c.g.rng.Int64N(max)), nil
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
		entry := AuditEntryValue{Seq: int64(len(c.g.audit)) + 1, Event: args[0]}
		c.g.audit = append(c.g.audit, entry)
		return entry, nil
	case "count":
		if err := wantArgs(c.kind, method, args, 0, line, col); err != nil {
			return nil, err
		}
		return IntValue(len(c.g.audit)), nil
	case "entries":
		if err := wantArgs(c.kind, method, args, 0, line, col); err != nil {
			return nil, err
		}
		out := make(ListValue, len(c.g.audit))
		for i, e := range c.g.audit {
			out[i] = e
		}
		return out, nil
	}
	return nil, belayerr.Runtime(line, col, "capability `audit` has no method `"+method+"`")
}

// chanState is one channel in the gym: a bounded FIFO of values plus the
// closed flag. It is deliberately a plain buffer with no goroutine and no
// scheduler: M27 is the substrate (type, verbs, laws, errors), not concurrency.
// Send appends at the tail, recv pops from the head, so ordering is exactly
// FIFO and a run of the same program is reproducible.
type chanState struct {
	capacity int
	buf      []Value
	closed   bool
}

// callChan implements the M27 channel family. Every operation is sequential in
// the running body: there is no interleaving, so ordering is deterministic by
// construction and the seed has nothing to randomize here.
//
// The failure model is runtime-honest and value-shaped (the M16 error
// philosophy):
//
//   - new(capacity) with capacity <= 0 is a program error (E_RUNTIME): an
//     unbuffered rendezvous needs a scheduler, deferred to M28.
//   - send on a full channel is Result.err(ChanError.full); send on a closed
//     channel is Result.err(ChanError.closed). A send never silently drops.
//   - recv drains the buffer first, then reports Result.err(ChanError.closed)
//     on a closed channel or Result.err(ChanError.empty) on a live empty one.
//     Draining before reporting closed is what makes "no lost messages" true:
//     a value sent before close is still observable after close.
//   - close is IDEMPOTENT and returns Result.ok(Unit): closing twice is a
//     cleanup retry, not a data-loss event. (send/recv on the closed channel
//     still report `closed`, which is where the closed outcome is observable.)
func (c *gymCap) callChan(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	switch method {
	case "new":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		capacity, err := argInt(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		if capacity <= 0 {
			return nil, belayerr.Runtime(line, col,
				"chan.new requires a positive capacity", []string{
					fmt.Sprintf("got %d", capacity),
					"M27 channels are buffered only; an unbuffered rendezvous needs a scheduler (M28)",
					"try `let ch: chan<Int> = channels.new(1)`",
				}...)
		}
		c.g.chanNext++
		id := c.g.chanNext
		c.g.chans[id] = &chanState{capacity: int(capacity)}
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
		if len(ch.buf) >= ch.capacity {
			return resultErrChan("full"), nil
		}
		ch.buf = append(ch.buf, args[1])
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
		ch.closed = true
		return resultOK(UnitValue{}), nil
	}
	return nil, belayerr.Runtime(line, col, "capability `chan` has no method `"+method+"`")
}

// chanArg resolves one argument to its channel state. A non-channel argument
// and a channel id the gym never issued are both runtime errors: the first is
// a checker bypass, the second a corrupted handle.
func (c *gymCap) chanArg(method string, args []Value, idx, line, col int) (*chanState, *belayerr.Err) {
	ch, ok := args[idx].(ChanValue)
	if !ok {
		return nil, argTypeErr(c.kind, method, idx, args[idx], "chan", line, col)
	}
	state := c.g.chans[ch.ID]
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

func (m *missingCap) Call(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	world := m.world
	if world == "" {
		world = "demo"
	}
	msg := "capability `" + m.label + "` is not provided by world `" + world + "`"
	if m.param != "" {
		msg = "capability `" + m.label + "` (parameter `" + m.param + "`) is not provided by world `" + world + "`"
	}
	return nil, belayerr.Runtime(line, col, msg, []string{
		"world `" + world + "` grants fs, db, clock, random, print, audit, and channels; net is NONE",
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
