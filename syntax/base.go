package syntax

// Base type declarations (M16). These ship in the Base position: every
// program has them without declaring them, exactly as Base condition verbs
// are available as citations without a VERBS entry.
//
// The Base surface is deliberately tiny and security-shaped:
//
//	enum Result<T, E> {
//	  ok(value: T)
//	  err(reason: E)
//	}
//
//	enum LookupError {
//	  out_of_bounds
//	  empty
//	  missing_key
//	  missing
//	}
//
// Result is the universal outcome value. LookupError is the Base error enum
// for data-dependent lookups: an out-of-range index, `first()` of an empty
// list, a missing map key, and (M22) a missing scratch file or db row. Those are
// EXPECTED FAILURES — values, not crashes (the M16 error philosophy). A program
// declares its own error enums for everything else; a Result return names its
// error enum in the reviewed signature.
//
// Names here are RESERVED: a user declaration that reuses one is reported
// rather than silently shadowed (check.reportReservedTypes).

// BaseEnums returns the Base enum declarations. A fresh slice of fresh
// declarations is returned on every call so a caller may index or annotate
// them without touching shared state.
func BaseEnums() []*EnumDecl {
	return []*EnumDecl{
		{
			Name:       "Result",
			TypeParams: []string{"T", "E"},
			Cases: []EnumCase{
				{Name: "ok", Payload: &Param{Name: "value", Type: typeName("T")}},
				{Name: "err", Payload: &Param{Name: "reason", Type: typeName("E")}},
			},
		},
		{
			// Reply is the transport response surface (T-2): a CLOSED enum
			// whose cases are the only statuses a route may choose. The status
			// lives in the case, never in an integer, so a handler cannot
			// return "200 for an error" and there is no header map to smuggle.
			//
			//	ok(v)                200
			//	created(v, location) 201 + Location
			//	no_content           204, no body
			//	conflict(reason)     409 (reason logged, never sent)
			//	unprocessable(reason) 422 (reason logged, never sent)
			//	err(reason)          the existing coarse error map
			//
			// A route returning `Result<T, E>` keeps the 200-only success
			// shape; the declared return type decides which mapping applies.
			Name:       "Reply",
			TypeParams: []string{"T", "E"},
			Cases: []EnumCase{
				enumCase("ok", Param{Name: "value", Type: typeName("T")}),
				enumCase("created",
					Param{Name: "value", Type: typeName("T")},
					Param{Name: "location", Type: typeName("String")}),
				{Name: "no_content"},
				enumCase("conflict", Param{Name: "reason", Type: typeName("E")}),
				enumCase("unprocessable", Param{Name: "reason", Type: typeName("E")}),
				enumCase("err", Param{Name: "reason", Type: typeName("E")}),
			},
		},
		{
			// Hx is the htmx fragment response surface (htmx-door chain,
			// increment 1): a CLOSED enum whose cases are the only
			// html-fragment statuses a route may choose, mirroring Reply's
			// closed status vocabulary. The status lives in the case, never in
			// an integer, and the header channel is the four declared string
			// payloads — never an arbitrary header map to smuggle.
			//
			//	fragment(html)                                    200, text/html body
			//	headers(html, trigger, redirect, push_url, retarget)
			//	                                                   200, text/html body +
			//	                                                   the four HX-* headers
			//	                                                   (empty string = that
			//	                                                   header omitted)
			//
			// The `html` payload position is a render sink (checked in check/):
			// a Tainted value reaching it is E_TAINT until the `html` escape
			// verb lands (a later increment). The four header strings refuse
			// CR/LF/control bytes at check — the header-injection rule,
			// mirroring the 201 Location validation's spirit at check time.
			//
			// The header set is folded into the case payloads rather than a
			// Base record (`HxHeaders`): zero new kernel machinery, and
			// refactorable to a record later if header metadata grows. The
			// runtime mapping (text/html body, HX-* headers) lands in
			// increment 2.
			Name: "Hx",
			Cases: []EnumCase{
				enumCase("fragment", Param{Name: "html", Type: typeName("String")}),
				enumCase("headers",
					Param{Name: "html", Type: typeName("String")},
					Param{Name: "trigger", Type: typeName("String")},
					Param{Name: "redirect", Type: typeName("String")},
					Param{Name: "push_url", Type: typeName("String")},
					Param{Name: "retarget", Type: typeName("String")}),
			},
		},
		{
			Name: "LookupError",
			Cases: []EnumCase{
				{Name: "out_of_bounds"},
				{Name: "empty"},
				{Name: "missing_key"},
				{Name: "missing"},
			},
		},
		{
			// ChanError is the Base error enum for channel operations (M27).
			// Channels are the concurrency substrate; their failures are
			// EXPECTED (a full buffer, an empty buffer, a closed channel), so
			// they are values, not crashes — the M16 error philosophy applied
			// to the third Base subsystem.
			Name: "ChanError",
			Cases: []EnumCase{
				{Name: "closed"},
				{Name: "full"},
				{Name: "empty"},
			},
		},
		{
			// AuthError is the Base error enum for the identity subsystem
			// (M36a). Authentication failures are VALUES, never crashes (rule
			// 10): a denied credential, an expired session, a CSRF mismatch,
			// a locked account, a missing user, and an unavailable verifier
			// are all distinctions the audited core reports and the app
			// dispatches on. `denied` deliberately covers both an unknown
			// user and a wrong secret, so the enum does not become an
			// account-existence oracle.
			Name: "AuthError",
			Cases: []EnumCase{
				{Name: "denied"},
				{Name: "expired"},
				{Name: "stale"},
				{Name: "csrf"},
				{Name: "locked"},
				{Name: "missing"},
				{Name: "unavailable"},
			},
		},
		{
			// NET-1: the network failure enum. A request yields
			// `Result<Response, NetError>`: a non-2xx status is `status`
			// (the code is in the Response when the caller wants it), a dial or
			// read deadline is `timeout`, a refusal outside the capability
			// (allow-list, range, redirect) is `refused`, and an unconfigured
			// transport is `disabled`. Authentication failures stay values
			// (rule 10).
			Name: "NetError",
			Cases: []EnumCase{
				{Name: "status"},
				{Name: "timeout"},
				{Name: "refused"},
				{Name: "disabled"},
			},
		},
		{
			// DbError is the Base error enum for scoped database writes (M36b).
			// Reads use LookupError.missing so an out-of-scope id is
			// indistinguishable from a missing row (the anti-oracle rule);
			// writes may report a denial only after the read path established
			// scope, and a conflict/stale write is an expected value, never a
			// crash (rule 10).
			Name: "DbError",
			Cases: []EnumCase{
				{Name: "denied"},
				{Name: "conflict"},
				{Name: "stale"},
			},
		},
		{
			// TaskStatus is the Base lifecycle enum for a spawned task (M28a).
			// A spawned task's outcome is a VALUE observed by `poll`, never
			// interpreter death (rule 10): `running` while the task can still
			// make progress, `ok` when it returned, and `crashed(reason)` when
			// its body failed. The reason is the task's diagnostic message, so
			// a crash is inspectable data, not a lost failure.
			//
			// A task does not carry a return value in the status: a task that
			// computes something communicates it over a channel. The status is
			// the lifecycle, the channel is the payload.
			Name: "TaskStatus",
			Cases: []EnumCase{
				{Name: "running"},
				{Name: "ok"},
				{Name: "crashed", Payload: &Param{Name: "reason", Type: typeName("String")}},
			},
		},
	}
}

// BaseTypeNames returns the reserved Base type names, sorted.
//
// `Row`, `FsNode`, and `AuditEntry` are the opaque value types the Base
// capability signatures mention; `Unit` is the no-value return. They are
// declared by the language exactly like `Result` and `LookupError`, so a user
// declaration reusing one is E_COLLISION and a signature may name them
// without a project declaration.
//
// `chan` is the one Base type CONSTRUCTOR (M27): `chan<T>` is the channel of
// T. Registering it here makes it a KNOWN head, so `chan<Ghost>` resolves its
// argument and errors (rule 10) instead of staying an opaque scheme. A bare
// `chan` (no argument) is the element-unresolved form channel creation
// returns; it is legal only where an annotation fixes the element type.
//
// `task` is the M28a handle a spawn returns, and `TaskStatus` is the enum its
// `poll` reports. Both are opaque to the type system: a task handle carries
// identity, not values, exactly like a channel handle.
func BaseTypeNames() []string {
	// Principal, DbScope, Session, and DbTable are SEALED identity/authority
	// types (M36a/M36b; DbTable is the storage-generalization I2 table-scoped
	// handle): they are reserved so a user declaration cannot shadow the seal.
	// A type named `Principal` would make the unforgeable token forgeable by
	// naming, which is exactly the property the type exists to deny.
	return []string{"Arena", "AuditEntry", "AuthError", "ChanError", "DbError", "DbScope", "DbTable", "FsNode", "Hx", "LookupError", "NetHost", "Principal", "RegionBuf", "Reply", "Response", "Result", "Row", "Session", "TaskStatus", "Unit", "chan", "task"}
}

// IsBaseType reports whether name is a reserved Base type name.
func IsBaseType(name string) bool {
	for _, n := range BaseTypeNames() {
		if n == name {
			return true
		}
	}
	return false
}

func typeName(name string) *Type {
	return &Type{Kind: TypeName, Name: name}
}

// enumCase builds one Base enum case with the given payloads. Payload is kept
// in step with Payloads[0] so single-payload consumers and tests that read
// Payload directly still see the first payload.
func enumCase(name string, params ...Param) EnumCase {
	c := EnumCase{Name: name}
	if len(params) > 0 {
		c.Payloads = append([]Param(nil), params...)
		first := params[0]
		c.Payload = &first
	}
	return c
}

// resultOf builds `Result<okType, LookupError>`, the M16 outcome type used by
// data-dependent lookups (and, from M22, fs.read and db.row).
func resultOf(okType string) *Type {
	return &Type{
		Kind: TypeName,
		Name: "Result",
		Args: []*Type{typeName(okType), typeName("LookupError")},
	}
}

// resultChanOf builds `Result<okType, ChanError>`, the M27 outcome type for
// channel operations. Channel failures are expected (full, empty, closed), so
// they are Base error values exactly like a collection lookup miss.
func resultChanOf(okType string) *Type {
	return &Type{
		Kind: TypeName,
		Name: "Result",
		Args: []*Type{typeName(okType), typeName("ChanError")},
	}
}

// resultOfType builds `Result<ok, err>` for the identity surface, whose error
// half is AuthError rather than the lookup or channel enums.
func resultOfType(ok *Type, err string) *Type {
	return &Type{Kind: TypeName, Name: "Result", Args: []*Type{ok, typeName(err)}}
}

// sessionOf builds `Session<State>` for the Identity interface's declared
// surface. `Session` is a SEALED Base type (M36b): the declaration is the
// reviewed vocabulary here, and no app-code constructor exists.
func sessionOf(state string) *Type {
	return &Type{Kind: TypeName, Name: "Session", Args: []*Type{typeName(state)}}
}

// sessionOfType builds `Session<State, Mode>` (the CSRF write bit).
func sessionOfType(state, mode string) *Type {
	return &Type{Kind: TypeName, Name: "Session", Args: []*Type{typeName(state), typeName(mode)}}
}

// principalOf builds `Principal<Role[, Mode]>`, the sealed identity token.
func principalOf(role string, mode ...string) *Type {
	args := []*Type{typeName(role)}
	for _, m := range mode {
		args = append(args, typeName(m))
	}
	return &Type{Kind: TypeName, Name: "Principal", Args: args}
}

// dbScopeOf builds `DbScope<Scope[, Mode]>`, the sealed derived row view
// (M36b). Its only producer is `db.scoped(p)`; `Scope` here is the role or
// scope name the declaration documents (the checker resolves the concrete
// scope from the principal argument at the call site).
func dbScopeOf(name string, mode ...string) *Type {
	args := []*Type{typeName(name)}
	for _, m := range mode {
		args = append(args, typeName(m))
	}
	return &Type{Kind: TypeName, Name: "DbScope", Args: args}
}

// taintedOf builds `Tainted<String>`: credentials enter as tainted data and
// only the audited core consumes them.
func taintedOf(name string) *Type {
	return &Type{Kind: TypeName, Name: "Tainted", Args: []*Type{typeName(name)}}
}

// arenaOf builds `Arena`, the sealed handle `arena.new(quota)` returns. It is
// the region's identity: an unforgeable witness naming one region's quota,
// used bytes, and liveness. There is no literal and no constructor (M-arc②).
func arenaOf() *Type { return typeName("Arena") }

// Base capability interfaces (M18a). They ship in the Base position exactly as
// BaseEnums do: every program has them without declaring them, and their names
// are reserved.
//
// The set is the gym's capability families split by authority, not by
// implementation. A read interface is opt-in (`read`): an interface that does
// not say `read` is write-class, so new authority is denied by default and a
// GET route cannot acquire it without an explicit decision. `DbWrite` and
// `FsWrite` compose their read halves with `extends`, the Go rule (small
// interfaces, composed by need).
//
// The declared method surface is the gym's v0 surface (documented in the
// README). Worlds and runtime dispatch over these tables are M18b; M18a uses
// the declarations for typing, contracts, capability compatibility, and
// structural GET-safety.
func BaseInterfaces() []*InterfaceDecl {
	return []*InterfaceDecl{
		{
			// Ordered is the first Base VALUE-TYPE interface (M20). Unlike
			// the capability interfaces below, it grants no authority; it
			// pins what `<` means for a type so a generic function can be
			// checked once over an abstract T.
			//
			// `T` here is the implicit SELF TYPE. InterfaceDecl has no
			// type-parameter list (M20 keeps the interface grammar fixed), so
			// a Base interface may spell the implementing type as `T`; an
			// impl substitutes its `for` type for every `T` when the checker
			// compares signatures. This is the one self-type convention, and
			// it is documented friction: a user interface cannot introduce a
			// type parameter, so Ordered is written in Base where the
			// convention is trusted.
			//
			// The three contracts are the strict-weak-order laws. Every
			// implementor PROVES them at its impl sites (the M18a
			// impl-obligation machinery). A generic function may then assume
			// them for an abstract T, which is what makes a generic ordering
			// claim provable: the generic proof uses the interface contracts
			// as assumptions, and the per-impl proofs discharge them once per
			// concrete type.
			Name:  "Ordered",
			Read:  true,
			Value: true,
			Methods: []InterfaceMethod{
				{
					Name:      "less",
					Params:    []Param{{Name: "a", Type: typeName("T")}, {Name: "b", Type: typeName("T")}},
					Return:    typeName("Bool"),
					Contracts: orderedContracts(),
				},
			},
		},
		{
			Name: "Audit",
			Read: true,
			Methods: []InterfaceMethod{
				{Name: "count", Return: typeName("Int")},
				{Name: "entries", Return: &Type{Kind: TypeName, Name: "List", Args: []*Type{typeName("AuditEntry")}}},
				{Name: "record", Params: []Param{{Name: "event", Type: &Type{Kind: TypeUnion, Union: []*Type{typeName("Atom"), typeName("String")}}}}, Return: typeName("AuditEntry")},
			},
		},
		{
			Name: "Clock",
			Read: true,
			Methods: []InterfaceMethod{
				{Name: "iso", Return: typeName("String")},
				{Name: "now", Return: typeName("Int")},
			},
		},
		{
			// Time is the DEPLOYMENT-facing clock read (time capability).
			// It is deliberately one verb returning one integer: epoch
			// milliseconds. There is no Date type, no formatting, and no
			// setter. The program reads time; it never sets, skews, or
			// chooses the source (D-T-b). The source is tier-selected by the
			// harness: the gym's logical clock under `belay run`/`check`, the
			// deployment's wall clock under `belay serve`, and the deployment
			// authority in an attested tier (the same clock authority the
			// TR-3 foreign uses).
			//
			// `Clock` (above) is the gym's deterministic alias used by traces
			// and fixtures; `Time` is the family a deployment program reads.
			// The two share one source within a tier, so they cannot fork.
			Name: "Time",
			Read: true,
			Methods: []InterfaceMethod{
				{Name: "now", Return: typeName("Int")},
			},
		},
		{
			// Identity is the sole door to a Principal (M36a). It is
			// deliberately NOT `binds_identity`: the login route must hold
			// it before any Principal exists, and the audited core is the
			// SOURCE of identity, not a consumer. The gym implements the
			// same interface with seeded users; the production tier is the
			// audited foreign behind the audit gate (M36c). The `R` spelling
			// is documentation of the resolved role, exactly like Ordered's
			// implicit self type: no construction is legal in app code, so
			// the runtime core, not the checker, supplies the value.
			Name: "Identity",
			Methods: []InterfaceMethod{
				// AP-2b: login mints for a VERIFIED principal. The kernel does
				// not know passwords; the route body checks credentials (via
				// `verify` in the gym, or its own db+hash) and passes the
				// Principal.
				{Name: "login",
					Params: []Param{
						{Name: "p", Type: principalOf("R", "Read")},
					},
					Return: resultOfType(sessionOf("R"), "AuthError")},
				// AP-2a: the credential-check affordance. The gym's stand-in for
				// the app's real check (db lookup + hash verify): it resolves a
				// seeded email AND checks the secret, returning the verified
				// Principal (wrong secret / unknown email -> the AuthError).
				{Name: "verify",
					Params: []Param{
						{Name: "email", Type: taintedOf("String")},
						{Name: "secret", Type: taintedOf("String")},
					},
					Return: resultOfType(principalOf("R", "Read"), "AuthError")},
				// F-A-1: bind resolves a remember-DEVICE credential (a separate
				// long-lived secret), not the email. Knowing the email alone is
				// not enough; the provisioning flow is the app's domain.
				{Name: "bind",
					Params: []Param{
						{Name: "email", Type: taintedOf("String")},
						{Name: "device_secret", Type: taintedOf("String")},
					},
					Return: resultOfType(principalOf("R", "Read"), "AuthError")},
				{Name: "principal",
					Params: []Param{{Name: "session", Type: sessionOf("R")}},
					Return: resultOfType(principalOf("R", "Read"), "AuthError")},
				{Name: "verify_csrf",
					Params: []Param{
						{Name: "session", Type: sessionOf("R")},
						{Name: "token", Type: taintedOf("String")},
					},
					Return: resultOfType(sessionOfType("R", "Write"), "AuthError")},
				{Name: "logout",
					Params: []Param{{Name: "session", Type: sessionOf("R")}},
					Return: resultOfType(typeName("Unit"), "AuthError")},
				// AP-3: the lineage/holder lifecycle verbs (badge-checked by the
				// route's Principal requirement). revoke_lineage kills the
				// presented session's logical session (rotated descendants too);
				// revoke_all kills every session for the principal's holder (the
				// credential-change rule). Both return the number revoked.
				{Name: "revoke_lineage",
					Params: []Param{{Name: "session", Type: sessionOf("R")}},
					Return: resultOfType(typeName("Int"), "AuthError")},
				{Name: "revoke_all",
					Params: []Param{{Name: "p", Type: principalOf("R", "Read")}},
					Return: resultOfType(typeName("Int"), "AuthError")},
			},
		},
		{
			// DbRead is identity-bound (M36a): rows are tenant data, so the
			// forgotten-Principal misconfiguration (CWE-306 / the Apsis hole)
			// must be unwritable. DbWrite inherits the mark through `extends`;
			// the explicit mark below is documentary and keeps the intent
			// visible at the declaration.
			Name:          "DbRead",
			Read:          true,
			BindsIdentity: true,
			Methods: []InterfaceMethod{
				{Name: "count", Return: typeName("Int")},
				{Name: "row", Params: []Param{{Name: "id", Type: typeName("Int")}}, Return: resultOf("Row")},
				{Name: "rows", Return: &Type{Kind: TypeName, Name: "List", Args: []*Type{typeName("Row")}}},
			},
		},
		{
			Name:          "DbWrite",
			Extends:       []string{"DbRead"},
			BindsIdentity: true,
			Methods: []InterfaceMethod{
				{Name: "delete", Params: []Param{{Name: "id", Type: typeName("Int")}}, Return: typeName("Bool")},
			},
		},
		{
			Name: "FsRead",
			Read: true,
			Methods: []InterfaceMethod{
				{Name: "exists", Params: []Param{{Name: "path", Type: typeName("String")}}, Return: typeName("Bool")},
				{Name: "list", Params: []Param{{Name: "path", Type: typeName("String")}}, Return: &Type{Kind: TypeName, Name: "List", Args: []*Type{typeName("String")}}},
				{Name: "read", Params: []Param{{Name: "path", Type: typeName("String")}}, Return: resultOf("String")},
			},
		},
		{
			Name:    "FsWrite",
			Extends: []string{"FsRead"},
			Methods: []InterfaceMethod{
				{Name: "delete", Params: []Param{{Name: "path", Type: typeName("String")}}, Return: typeName("Unit")},
				{Name: "write", Params: []Param{{Name: "path", Type: typeName("String")}, {Name: "content", Type: typeName("String")}}, Return: typeName("FsNode")},
			},
		},
		{
			// NET-1: the network authority is a HOST-SCOPED client. `net.host(h)`
			// mints a `NetHost` bound to a host that must be in the capability's
			// declared allow-list (the SSRF story as a type). The request verbs
			// (`get`/`post`) land on `NetHost` in the structural checker path; the
			// declared surface here names the one capability verb.
			Name: "Net",
			Methods: []InterfaceMethod{
				{Name: "host", Params: []Param{{Name: "h", Type: typeName("String")}}, Return: typeName("NetHost")},
			},
		},
		{
			// Print accepts any displayable value at run time; the declared
			// surface names String because the value-position "any" type does
			// not exist yet (honest v0, documented in the README).
			Name: "Print",
			Read: true,
			Methods: []InterfaceMethod{
				{Name: "print", Params: []Param{{Name: "value", Type: typeName("String")}}, Return: typeName("Unit")},
				{Name: "write", Params: []Param{{Name: "value", Type: typeName("String")}}, Return: typeName("Unit")},
			},
		},
		{
			Name: "Random",
			Read: true,
			Methods: []InterfaceMethod{
				{Name: "int", Params: []Param{{Name: "max", Type: typeName("Int")}}, Return: typeName("Int")},
				{Name: "next", Return: typeName("Int")},
			},
		},
		{
			// The M27 channel substrate. Channels are the concurrency
			// primitive; these four interfaces are the capability vocabulary
			// a world grants to create, send on, receive from, and close a
			// channel.
			//
			// The declared types are DOCUMENTATION-shaped, not the enforced
			// types. `InterfaceDecl` has no type parameters (M20 keeps the
			// interface grammar fixed), so `T` here cannot be a real generic
			// parameter; the checker resolves channel methods structurally
			// from the receiver's `chan<Element>` type instead. This is the
			// smallest shape that type-checks end-to-end and keeps the exact
			// element type (and therefore taint) at every call site.
			//
			// `chan` (bare, no argument) is the element-unresolved channel a
			// `new` call returns; an annotation (`let ch: chan<Int> = ...`)
			// fixes the element type. `Result<Unit, ChanError>` and
			// `Result<T, ChanError>` are the runtime-honest outcomes: full,
			// empty, and closed are VALUES, not crashes.
			Name: "ChanMake",
			Methods: []InterfaceMethod{
				{Name: "new", Params: []Param{{Name: "capacity", Type: typeName("Int")}}, Return: typeName("chan")},
			},
		},
		{
			Name: "ChanSend",
			Methods: []InterfaceMethod{
				{Name: "send",
					Params: []Param{{Name: "ch", Type: typeName("chan")}, {Name: "value", Type: typeName("T")}},
					Return: resultChanOf("Unit")},
			},
		},
		{
			Name: "ChanRecv",
			Methods: []InterfaceMethod{
				{Name: "recv",
					Params: []Param{{Name: "ch", Type: typeName("chan")}},
					Return: resultChanOf("T")},
			},
		},
		{
			Name: "ChanClose",
			Methods: []InterfaceMethod{
				{Name: "close",
					Params: []Param{{Name: "ch", Type: typeName("chan")}},
					Return: resultChanOf("Unit")},
			},
		},
		{
			// The M28a task substrate. `Spawn` is the capability vocabulary a
			// world grants to start a task and observe its lifecycle.
			//
			// `spawn` is the SECOND structurally-typed verb family, for the
			// same reason the channel verbs are structural: `InterfaceDecl`
			// has no type parameters, so a spawn that forwards an arbitrary
			// argument list to an arbitrary task signature cannot be declared.
			// The declared `spawn(name: String) -> task` is DOCUMENTATION-
			// shaped; the checker resolves the literal name to a same-file fn
			// and types every remaining argument positionally against that
			// fn's declared parameters (see check.checkSpawnMethod). A task
			// therefore receives exactly what its declaration says — including
			// a `ChanCapability` or a `chan<Int>`, which is how a task gets a
			// channel to communicate on.
			//
			// `poll` is the lifecycle read AND the deterministic join: it runs
			// ready tasks until the polled task settles, then reports
			// `TaskStatus`. A crash is a status value, never interpreter death.
			Name: "Spawn",
			Methods: []InterfaceMethod{
				{Name: "spawn",
					Params: []Param{{Name: "name", Type: typeName("String")}},
					Return: typeName("task")},
				{Name: "poll",
					Params: []Param{{Name: "task", Type: typeName("task")}},
					Return: typeName("TaskStatus")},
			},
		},
		{
			// The memory-arc region authority (M-arc②). `new(quota)` mints an
			// `Arena` handle: the sealed witness naming one region, its quota
			// in bytes, its used bytes, and its liveness. One capability may
			// mint many arenas (Q-B); the handle is not a strategy object a
			// program can implement or forge.
			//
			// The handle's verbs (`alloc`, `copy`, `free_region`) are typed
			// STRUCTURALLY, like the channel and spawn verbs: `Arena` is a
			// sealed Base type, not an interface, so `alloc`/`copy` are not
			// declared here. `copy` returns the argument's own type, which an
			// interface grammar without type parameters cannot express.
			//
			// The quota is in bytes with the sealed defaults in
			// check/defaults.go: 1 MiB default, 64 MiB ceiling, 1 MiB
			// max-alloc. There is no per-object free, ever (D-M-5).
			Name: "ArenaFactory",
			Read: true,
			Methods: []InterfaceMethod{
				{Name: "new", Params: []Param{{Name: "quota", Type: typeName("Int")}}, Return: arenaOf()},
			},
		},
	}
}

// orderedContracts builds the Ordered interface's three law lines from the
// claim grammar (M20). `less` is the interface method; the laws say it is a
// strict weak order:
//
//  1. irreflexive        `!less(a, a)`
//  2. transitive         `less(a, b) and less(b, c) implies less(a, c)`
//  3. asymmetric         `less(a, b) implies !less(b, a)`
//
// Asymmetry is the equality-consistency law (with irreflexivity, it says `less`
// never relates a value to itself, so `a < b` and `b < a` cannot both hold).
// It is stated over `less` alone, not over `==`, because a generic proof has T
// abstract: `a != b` over an uninterpreted T would need concrete equality,
// while asymmetry stays in the Boolean fragment and composes with the other
// two laws.
//
// The Verb field of each Contract is the line's primary citation, so a
// pre-M20 consumer that reads only Verb still sees a `less` citation; the Claim
// carries the full Boolean law. A per-impl proof discharges these lines once
// per concrete type, and a generic body assumes them for an abstract T.
func orderedContracts() []Contract {
	call := func(x, y string) Expr {
		return &CallExpr{Callee: "less", Args: []Expr{&NameExpr{Name: x}, &NameExpr{Name: y}}}
	}
	citation := func(x, y string) VerbInstance {
		return VerbInstance{
			Name:    "less",
			HasArgs: true,
			Args:    []Arg{{Kind: ArgSym, Value: x}, {Kind: ArgSym, Value: y}},
		}
	}
	irreflexive := Contract{
		Kind:  ContractEnsures,
		Verb:  citation("a", "a"),
		Claim: &NotExpr{Operand: call("a", "a")},
	}
	transitive := Contract{
		Kind: ContractEnsures,
		Verb: citation("a", "c"),
		Claim: &BinaryExpr{
			Op: "implies",
			Left: &BinaryExpr{
				Op:    "and",
				Left:  call("a", "b"),
				Right: call("b", "c"),
			},
			Right: call("a", "c"),
		},
	}
	asymmetric := Contract{
		Kind: ContractEnsures,
		Verb: citation("a", "b"),
		Claim: &BinaryExpr{
			Op:    "implies",
			Left:  call("a", "b"),
			Right: &NotExpr{Operand: call("b", "a")},
		},
	}
	return []Contract{irreflexive, transitive, asymmetric}
}

// BaseImpls returns the Base `impl` declarations: the concrete types that ship
// already satisfying a Base interface (M20).
//
// `Ordered` needs at least two implementors for a generic sort to be useful,
// so Base ships `impl Ordered for Int` and `impl Ordered for String`. Int uses
// the language's 64-bit `<`. String uses BYTE ordering: a Belay string is a
// UTF-8 byte sequence, so `less(a, b)` is a lexicographic comparison of the
// encoded bytes. That is the intended v1 semantics (session-44 decision 4 made
// string operations byte-level); the runtime comparison is wired with the
// monomorphized backend in the M20 landing, and the impl bodies here are the
// reviewed statement of the contract.
//
// Base impls are TRUSTED like Base interfaces (they carry no source position
// and are skipped by registration diagnostics). The checker seeds them into
// the AuthorityTable when it is built (newAuthorityTable), so a project's
// `impl Ordered for Int` is seen as a duplicate of the Base entry by the
// impl-uniqueness check.
func BaseImpls() []*ImplDecl {
	return []*ImplDecl{
		{
			Interface: "Ordered",
			For:       "Int",
			Methods: []ImplMethod{{
				Name:   "less",
				Params: []Param{{Name: "a", Type: typeName("Int")}, {Name: "b", Type: typeName("Int")}},
				Return: typeName("Bool"),
				Body:   "a < b",
			}},
		},
		{
			Interface: "Ordered",
			For:       "String",
			Methods: []ImplMethod{{
				Name:   "less",
				Params: []Param{{Name: "a", Type: typeName("String")}, {Name: "b", Type: typeName("String")}},
				Return: typeName("Bool"),
				Body:   "a < b",
			}},
		},
	}
}

// BaseImplNames returns the `Interface for Type` spellings of the Base impls,
// sorted. It is the candidate list for duplicate-impl diagnostics.
func BaseImplNames() []string {
	out := make([]string, 0, len(BaseImpls()))
	for _, d := range BaseImpls() {
		out = append(out, d.Interface+" for "+d.For)
	}
	return out
}

// BaseInterfaceNames returns the reserved Base interface names, sorted.
func BaseInterfaceNames() []string {
	out := make([]string, 0, len(BaseInterfaces()))
	for _, d := range BaseInterfaces() {
		out = append(out, d.Name)
	}
	return out
}

// IsBaseInterface reports whether name is a reserved Base interface name.
func IsBaseInterface(name string) bool {
	for _, n := range BaseInterfaceNames() {
		if n == name {
			return true
		}
	}
	return false
}

// IsBaseName reports whether name is any reserved Base name: a Base type, a
// Base interface, or a Base capability. Base names share one reserved
// namespace because all three appear in type position.
func IsBaseName(name string) bool {
	return IsBaseType(name) || IsBaseInterface(name) || IsBaseCapability(name) || IsBaseWorld(name)
}

// BaseCapabilityDecls returns the Base capability declarations: the gym's
// capability heads bound to their authority sets. A program may add its own
// capability declarations; these are reserved and present everywhere.
func BaseCapabilityDecls() []*CapabilityDecl {
	return []*CapabilityDecl{
		{Name: "ArenaCapability", Interfaces: []string{"ArenaFactory"}},
		{Name: "AuditCapability", Interfaces: []string{"Audit"}},
		{Name: "ChanCapability", Interfaces: []string{"ChanMake", "ChanSend", "ChanRecv", "ChanClose"}},
		{Name: "ClockCapability", Interfaces: []string{"Clock"}},
		{Name: "DbCapability", Interfaces: []string{"DbRead", "DbWrite"}},
		{Name: "FsCapability", Interfaces: []string{"FsRead", "FsWrite"}},
		{Name: "IdentityCapability", Interfaces: []string{"Identity"}},
		{Name: "NetCapability", Interfaces: []string{"Net"}},
		{Name: "PrintCapability", Interfaces: []string{"Print"}},
		{Name: "RandomCapability", Interfaces: []string{"Random"}},
		{Name: "SpawnCapability", Interfaces: []string{"Spawn"}},
		{Name: "TimeCapability", Interfaces: []string{"Time"}},
	}
}

// BaseCapabilityNames returns the reserved Base capability names, sorted.
func BaseCapabilityNames() []string {
	out := make([]string, 0, len(BaseCapabilityDecls()))
	for _, d := range BaseCapabilityDecls() {
		out = append(out, d.Name)
	}
	return out
}

// IsBaseCapability reports whether name is a reserved Base capability name.
func IsBaseCapability(name string) bool {
	for _, n := range BaseCapabilityNames() {
		if n == name {
			return true
		}
	}
	return false
}

// Base world: the demo capability profile (M18b). It ships in the Base
// position and is the default world: `belay run` and `belay check` with no
// `--world` target it. Every program sees it without declaring it.
//
// The demo world is the gym's profile, described as authority rather than as
// code: the virtual filesystem (read and write), the seeded read-only ScratchDb,
// the logical clock, the seeded random source, print, and audit, plus the M27
// in-process channel substrate and the M28a deterministic task scheduler.
// `NetCapability` is deliberately ABSENT: there is no network in the demo world.
//
// The db entry is a deliberate NARROWING of the Base capability type
// (`DbCapability` is declared `DbRead, DbWrite`): the demo database can be read
// but not written. This is the demo realm restated literally — the same
// interface declarations, safer implementations — and the runtime enforces the
// narrowed set (a write method is E_RUNTIME in the demo world).
func BaseWorlds() []*WorldDecl {
	return []*WorldDecl{
		{
			Name:       "demo",
			Deployment: "local",
			Capabilities: []WorldCapability{
				// The memory-arc region authority (M-arc②): an opt-in,
				// confined, quota-bounded second pool beside the GC. The GC
				// stays the default; a program never thinks about memory
				// unless it declares this capability.
				{Name: "ArenaCapability", Interfaces: []string{"ArenaFactory"}},
				{Name: "AuditCapability", Interfaces: []string{"Audit"}},
				{Name: "ChanCapability", Interfaces: []string{"ChanMake", "ChanSend", "ChanRecv", "ChanClose"}},
				{Name: "ClockCapability", Interfaces: []string{"Clock"}},
				{Name: "DbCapability", Interfaces: []string{"DbRead"}},
				{Name: "FsCapability", Interfaces: []string{"FsRead", "FsWrite"}},
				// The gym's identity source (M36a): seeded users and the
				// test-credential flow. Its runtime lands in batch 3; the
				// declaration makes an identity-required route checkable in
				// the demo world today.
				{Name: "IdentityCapability", Interfaces: []string{"Identity"}},
				{Name: "PrintCapability", Interfaces: []string{"Print"}},
				{Name: "RandomCapability", Interfaces: []string{"Random"}},
				{Name: "SpawnCapability", Interfaces: []string{"Spawn"}},
				// The deployment-facing clock read. The demo world's source is
				// the logical clock (replayable); serve injects the wall clock
				// at construction. The program only ever reads it.
				{Name: "TimeCapability", Interfaces: []string{"Time"}},
			},
		},
	}
}

// BaseWorldNames returns the reserved Base world names, sorted.
func BaseWorldNames() []string {
	out := make([]string, 0, len(BaseWorlds()))
	for _, d := range BaseWorlds() {
		out = append(out, d.Name)
	}
	return out
}

// IsBaseWorld reports whether name is a reserved Base world name.
func IsBaseWorld(name string) bool {
	for _, n := range BaseWorldNames() {
		if n == name {
			return true
		}
	}
	return false
}
