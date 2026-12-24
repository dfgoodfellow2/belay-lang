package syntax

import (
	"strconv"
	"strings"
)

// File is one parsed Belay source file. The registry header, when present, is
// a file-level pragma (the append-only VERBS registry pins a whole version).
// The module header (M19) names the file's namespace and the items other files
// may cite; a file without one is an implicit legacy module named by its
// basename that exposes everything.
type File struct {
	// Rounding is the program's single scale-crossing rounding policy (NT-1),
	// declared once as `rounding half_up`. Empty means the default `half_up`.
	Rounding string
	Registry *RegistryDecl
	Module   *ModuleDecl
	Uses     []UseDecl
	UsePacks []UsePackDecl
	Decls    []Decl
}

// ModuleDecl is the `module NAME exposing (item, ...)` header (M19). It is the
// first declaration in a file (after an optional registry pragma). The expose
// list names the fn, type, and enum declarations other modules may cite through
// qualified access. Routes are entry points, foreigns are project-scoped seams,
// laws are project-scoped, verbs are registry-level, and worlds are
// project-level, so none of those is module-exposed.
type ModuleDecl struct {
	Name    string
	Exposes []string
	Line    int
	Col     int
}

// UseDecl is one namespace import (M19): `use NAME` or `use NAME as ALIAS`.
// The import makes the module's exposed items reachable as `NAME.item` or
// `ALIAS.item`. Imports carry no list of names: the module header's expose list
// is the authority.
type UseDecl struct {
	Name  string // the imported module's name
	Alias string // "" when the import uses the module's own name
	Line  int
	Col   int
}

// UsePackDecl is one pack admission statement (PK-3): `use pack OWNER/IDENT as
// ALIAS`. The pack is a content-addressed unit of modules, not a local file;
// admission resolves the consumer's pin and expands the pack's files into the
// construct before it is built. The alias is mandatory and is the only
// qualifier: a pack's two-segment name is never spelled in a citation.
type UsePackDecl struct {
	Name  string // the pack's two-segment name, e.g. `acme/auth`
	Alias string // the qualifier, e.g. `auth`
	Line  int
	Col   int
}

// RegistryDecl is the `registry NAME VERSION` header of a VERBS file.
type RegistryDecl struct {
	Name    string // e.g. acme/auth
	Version string // e.g. v0.4.1
}

// Decl is one top-level declaration.
type Decl interface{ declNode() }

// FnDecl is a function with a signature, an optional contract block, and a
// parsed body. Body is the canonical re-render source; BodyParsed is the same
// body as a statement/expression tree with positions stripped, and is nil when
// the body uses syntax outside the M2 body grammar (the formatter then falls
// back to the canonical text).
type FnDecl struct {
	Name       string
	TypeParams []TypeParam
	Params     []Param
	Return     *Type
	Contracts  []Contract
	Body       string
	BodyParsed *Body
}

// RouteDecl is the route form: a function viewed from the HTTP altitude.
type RouteDecl struct {
	Method   string // GET, POST, PUT, DELETE
	Path     string // e.g. /student/:id/report
	Alias    string // explicit `as name` override, "" when absent
	HasAlias bool
	// Public marks an intentionally anonymous route (M36a parser surface; the
	// world blanket that consumes it lands in M36b). A public route may carry
	// no Session and no identity-bound capability.
	Public bool
	// PublicWrite marks an anonymous route that changes state (Q7). It is the
	// loud form: the route still names no Principal, but the declaration says
	// so and the M36b world policy can require rate limiting and audit.
	PublicWrite bool
	Params      []Param
	// BodyType names the nominal `body` schema this route binds from its JSON
	// request. nil means the route is a form route (the RUN-1 surface). A
	// route is one kind or the other, never both.
	BodyType *Type
	Return   *Type // nil when the route declares no return type
	// Contracts and Body follow the signature.
	Contracts  []Contract
	Body       string
	BodyParsed *Body
}

// ForeignDecl is a quarantined foreign wrapper. M1 records the declared
// surface; the seam itself is M5.
type ForeignDecl struct {
	Name    string
	Trusted bool // declared trusted tier (audit-facing); default is sandboxed
	// Engine names the database engine this foreign implements (pack-ization
	// increment 2). A mapped db foreign with no `engine:` clause is refused
	// at the doors (E_ENGINE_UNDECLARED, storage-generalization ruling 6 —
	// there is no default engine). Empty means "not an engine declaration".
	// The field participates in the audited content hash, so a renamed
	// engine re-audits.
	Engine string
	// Plain is the sealed-at-rest opt-out (storage-generalization §9.2.2,
	// sealed-at-rest I6): mapped engines seal their fields blobs by default;
	// the engine declaration's `plain` word opts THIS declaration out — all
	// tables plaintext or none, one audited path, no per-table opt-out. The
	// word is accepted only attached to an `engine:` clause (the parser
	// refuses it on a non-engine foreign) and participates in the audited
	// content hash, so flipping the at-rest protection level re-audits.
	Plain        bool
	Bounds       []VerbInstance
	Params       []Param
	Return       *Type
	AcceptedRisk []string
	// Contracts are the seam's declared requires/ensures (TF-1). They cross
	// into call-site analysis but are never proven: a trusted foreign's
	// ensures records audit-verified, naming the .belay-audit grant.
	Contracts []Contract
	// ResultBody names the `body` schema a structured foreign result declares
	// (TF-2): `-> body ParsedClaim`. The schema supplies field types and
	// per-field taint; the runtime validates the returned Row against it.
	ResultBody string
}

// VerbDecl is a project-scoped composite verb definition (VERBS.belay).
type VerbDecl struct {
	Name       string
	TypeParams []TypeParam
	Params     []Param
	Ensures    []VerbInstance
}

// LawDecl is a program-scoped, universally quantified claim in the central,
// human-owned law file.
type LawDecl struct {
	Name   string
	For    []Quantifier
	Claims []Expr
}

// RoleDecl declares a nominal identity role (M36a):
//
//	role Student
//	role Teacher
//	role Admin
//	role Guest
//
// A role has no values, fields, or constructors: it is a type-level name used
// as the argument of `Principal<R>` (and, from M36b, as the key of the
// role-to-scope map). `Guest` is the Base marker for the pre-login session
// state and is not a Principal. Declaring a role is additive: the checker's
// sealed-Principal rule lands in M36a batch 2.
type RoleDecl struct {
	Name string
}

// ScopeDecl declares a named scope over a typed identifier:
//
//	scope Org(id: OrgId)
//	scope Student(id: Int) for Student
//
// The pre-M36 form (no `for`) names a contract scope. M36a adds the optional
// `for ROLE` clause, which maps a declared role to the data view a
// `Principal<ROLE>` may derive (M36b's `db.scoped(p)`). For is empty when the
// declaration keeps the legacy contract-scope shape; an empty For is therefore
// NOT "for the empty role", it is "no role mapping".
type ScopeDecl struct {
	Name  string
	Param Param
	For   string // declared role this scope serves, "" when absent
	// Kind is the declared tenancy kind token on the role→scope edge
	// (tenancy RFC ruling Q1, I2): `scope X(...) for R kind owner|org|admin`.
	// Empty when absent. A kind on a scope with no `for` clause is a checker
	// refusal (there is no role edge to bind); the token set is closed —
	// owner/org/admin — and validated at check time.
	Kind string
}

// TypeDecl is a user-defined struct declaration (M14a):
//
//	type Account {
//	  owner: String
//	  balance: Int where balance >= 0
//	  taint token: String
//	}
//
// Fields are declared one per line (commas are accepted as separators). A
// field's optional Claim is a boolean field-claim expression over the struct's
// field names; it must hold of every value of the type and is enforced at
// construction.
type TypeDecl struct {
	Name   string
	Fields []FieldDecl
}

// FieldDecl is one struct field. Taint marks a tainted field: reading it
// yields Tainted<Type>. Claim is nil when the field carries no invariant.
// Key marks the record-surface arc's natural-key field (I1): a field the
// table's rows schema declares `name: Type key`. The marker is only
// meaningful on a rows schema — a `type`/`body` field carrying it is refused
// by the checker — and the checker is the marker's authority: at most one key
// per schema, never on a Secret field (the key is the record's public
// identity), and implicitly required (the identity cannot be absent).
// Nullable marks the record-surface arc's nullable field (I4): a field the
// table's rows schema declares `name: Type?` (the marker is a trailing `?`
// after the type; the TYPE itself is not widened — a named value is still
// checked against the declared inner type). It is only meaningful on a rows
// schema — a `type`/`body` field carrying it is refused by the checker — and
// it is the checker's authority that a nullable key is a contradiction: the
// key is the record's identity and cannot be absent.
type FieldDecl struct {
	Name     string
	Taint    bool
	Key      bool
	Nullable bool
	Type     *Type
	Claim    Expr
}

// BodyDecl is a nominal JSON request body schema (T-1):
//
//	body NewClaim {
//	  name: Tainted<String>
//	  value: Int
//	}
//
// A body schema is deliberately NOT a `type`: every string leaf must be
// `Tainted<String>`, which makes request shapes total at check time and keeps
// them distinct from response records (whose fields are usually clean). A route
// attaches one with `body NewClaim`; nesting is through named body references
// and `List<...>` only.
type BodyDecl struct {
	Name   string
	Fields []FieldDecl
}

// RowsDecl declares a rows schema — a table (storage-generalization §3.1):
//
//	rows Entry {
//	  name: String
//	  amount: Int
//	}
//
// A field may be marked the table's natural key (record-surface arc I1):
//
//	rows Entry {
//	  path: String key
//	}
//
// — at most one key field per schema (the checker is the authority; the
// metadata carries `KeyFields` composite-ready from day one, so a later
// composite key is a validation relaxation, not a plumbing change).
//
// A field may be marked nullable (record-surface arc I4): a trailing `?`
// after the type makes the field optional in the record literal, and its
// absence is the key's omission on the wire — the JSONB natural model, no
// new tag (§3.4). Absence is NOT a value: reading the field back requires a
// checker-proven has guard (`when row.has(.title)`), and the type itself is
// not widened — a named value is checked against the declared inner type.
//
// A rows schema is deliberately NOT a `type`: it describes the opaque `Row` the
// data foreign returns, so it has no constructors and no values of its own. It
// is dynamic at the seam without a declaration; with one, every aggregate field
// atom is validated at check time (E_AGG_FIELD / E_AGG_TYPE). A program may
// declare any number of schemas — each is a real table, and the schema's name
// is the namespace for its table mint (`Entry.scoped(p)`) and its record
// constructor (`Entry(...)`). The table is the schema's name lowercased
// (`rows Entry` → `entry`); there is no decl-level alias surface — composition
// over tables and filters is functions, not aliases (§8.2).
type RowsDecl struct {
	Name   string
	Fields []FieldDecl
}

// RunloopDecl is the runloop declaration (IT5-1a): the closed handler set's
// form.
//
//	runloop orders
//	  on inbox(OrderMsg)
//	  capacity 4096
//	  drain at_most(8192)
//	  state OrderDesk
//	  init load_desk(config)
//	  invariant desk_consistent
//	  ensures desk_ordered
//	  pin "orders.pin"
//	  with record: DbCapability, audit: AuditCapability
//	{
//	  when OrderMsg.Placed(p) -> open_order(p)
//	  when OrderMsg.Paid(id) -> settle(id)
//	}
//
// Header clauses are fixed and appear in order: `on inbox(Type)`, `capacity`,
// `drain at_most`, `state`, `init`, the optional `invariant`, the optional
// `ensures <law>` and `pin "<file>"` (in either order), and `with`. The arms
// block is the closed handler set: each arm names one inbox variant and the
// function that handles it. Nothing consumes the declaration yet; the
// construct tables, checker rows, and door refusals are IT5-1b through IT5-1d.
//
// Ensures names a declared law evaluated over the final replayed state; Pin
// names the committed replay record beside the source. Both are optional in
// the grammar and `pin` is mandatory in effect (check refuses an unpinned
// loop), exactly the `at_most` shape applied to iteration.
type RunloopDecl struct {
	Name      string
	Inbox     *Type
	Capacity  int
	Drain     int
	State     *Type
	Init      *RunloopCall
	Invariant string
	Ensures   string
	Pin       string
	Grants    []RunloopGrant
	Arms      []RunloopArm
	Line, Col int
}

// RunloopCall is a handler or init call shape: a function name plus simple
// symbol/literal arguments. It is deliberately not a general expression: a
// runloop's init and handlers are named entry points, never computations.
type RunloopCall struct {
	Name string
	Args []Arg
}

// Canonical renders the call shape in canonical form.
func (c *RunloopCall) Canonical() string {
	if c == nil {
		return ""
	}
	return c.Name + "(" + CanonicalArgs(c.Args) + ")"
}

// RunloopGrant is one `name: CapType` entry of a runloop's `with` clause. The
// name is the local binding the runloop body may use; CapType is the capability
// type supplying its authority.
type RunloopGrant struct {
	Name    string
	CapType *Type
}

// RunloopArm is one arm of a runloop's closed handler set:
//
//	when OrderMsg.Placed(p) -> open_order(p)
//
// Variant keeps the dotted source spelling (`Enum.Variant`) so the checker can
// resolve the enum without re-reading source. Bindings are the names the arm
// introduces (symbol arguments); Args are the handler's simple arguments.
type RunloopArm struct {
	Variant   string
	Bindings  []Arg
	Handler   string
	Args      []Arg
	Line, Col int
}

// CanonicalArgs renders a simple argument list in canonical form.
func CanonicalArgs(args []Arg) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = a.Canonical()
	}
	return strings.Join(parts, ", ")
}

func (*BodyDecl) declNode() {}

// EnumDecl is a sum declaration (M14a):
//
//	enum SessionState {
//	  guest
//	  authed(p: Principal)
//	  locked(until: Time)
//	}
//
// A case with a Payload carries exactly one typed value; a nullary case has a
// nil Payload. Construction is `SessionState.authed(p)`.
//
// TypeParams names an enum's type parameters (M16): `enum Result<T, E>` has
// TypeParams ["T", "E"] and a payload type that may mention them. Checking is
// expected-type-directed — no inference — exactly like a collection literal:
// the binding, parameter, or return type supplies the arguments.
type EnumDecl struct {
	Name       string
	TypeParams []string
	Cases      []EnumCase
}

// EnumCase is one enum alternative. Payload is nil for a nullary case.
//
// Payloads holds every declared payload in order. Payload is kept as the first
// payload (nil for a nullary case) so single-payload consumers stay unchanged;
// CaseParams is the one accessor new code should use. A case like
// `created(value: T, location: String)` has two payloads, and both are checked
// and constructed positionally (or by name).
type EnumCase struct {
	Name     string
	Payload  *Param
	Payloads []Param
}

// CaseParams returns every payload of the case in declaration order. A nullary
// case returns nil. A case built by older code that only set Payload still
// reports that one payload.
func (c EnumCase) CaseParams() []Param {
	if len(c.Payloads) > 0 {
		return c.Payloads
	}
	if c.Payload != nil {
		return []Param{*c.Payload}
	}
	return nil
}

// InterfaceDecl is a capability interface declaration (M18a):
//
//	interface DbRead read {
//	  fn count() -> Int
//	  fn row(id: Int) -> Row ensures live(id)
//	}
//
// An interface declares a method set with the same contracts `fn` declarations
// carry: an implementation must satisfy them (assume-guarantee at the type
// level). `read` is an opt-in marker: an interface is READ-AUTHORITY only when
// it declares `read`, so a new interface is write-class (deny by default) and
// a GET route cannot take it without an explicit decision.
//
// Extends names the interfaces whose method sets this interface composes; the
// composed (transitive) set is the interface's closure.
//
// Value marks a VALUE-TYPE interface: it describes ordinary values (Ordered
// pins `<`), so a parameter typed by it is not capability authority. Value
// interfaces never enter a world check, a capability effect summary, or
// GET-safety. Only the Base table can declare one (the interface grammar has
// no `value` modifier), so user interfaces remain authority-shaped.
type InterfaceDecl struct {
	Name  string
	Read  bool
	Value bool
	// BindsIdentity marks the interface's authority as identity-bound (M36a):
	// a declaration whose parameter uses this interface must also take a
	// `Principal`. The mark is transitive through `extends` and through a
	// capability's interface set; batch 1 records the declaration and the
	// M36a batch-2 checker enforces the structural rule.
	BindsIdentity bool
	Extends       []string
	Methods       []InterfaceMethod
}

// InterfaceMethod is one signature in an interface body: params, a return type,
// and an optional contract block. Interface methods have no body; every
// implementation supplies one.
type InterfaceMethod struct {
	Name      string
	Params    []Param
	Return    *Type
	Contracts []Contract
}

// ImplDecl is an explicit satisfaction declaration (M18a):
//
//	impl DbRead for ScratchDb {
//	  fn count() -> Int {
//	    10
//	  }
//	}
//
// Satisfaction is declared, never inferred (the ocap rule): a type satisfies an
// interface only because an impl says so. Each method's body must satisfy the
// interface method's contracts; the impl's own contract lines add to them.
type ImplDecl struct {
	Interface string
	For       string
	Methods   []ImplMethod
}

// ImplMethod is one method implementation: the signature it satisfies plus a
// body. Body is the canonical re-render source; BodyParsed is the same body
// with positions stripped (nil when the body is outside the parsed grammar),
// exactly like FnDecl.
type ImplMethod struct {
	Name       string
	Params     []Param
	Return     *Type
	Contracts  []Contract
	Body       string
	BodyParsed *Body
}

// CapabilityDecl declares a capability type's interface set (M18a):
//
//	capability DbCapability: DbRead, DbWrite
//
// The declaration is head-level: every application of the head
// (`DbCapability<Org("apsis")>`) carries the declared set. The interface set
// IS the capability's authority: a parameter typed with the capability can
// invoke exactly the methods of that closure, and GET-safety is decided from
// the declared set instead of a name marker.
type CapabilityDecl struct {
	Name       string
	Interfaces []string
	// Hosts is the NET-1 host allow-list: the hosts a `net` capability may
	// reach (`capability NetCapability: Net hosts ["api.github.com"]`). It is
	// the SSRF story as a declaration — the deployment names the hosts the
	// program may call, and a host outside the list is refused in the type
	// system. Empty for non-net capabilities. Dynamic host binding is a named
	// future.
	Hosts []string
	// NET-1b: the net transport config. Declared together (no zero default):
	// max_response_bytes is the response body cap, connect_timeout_ms and
	// total_timeout_ms are the dial and total deadlines (millis). Present iff
	// any is nonzero; a partial or zero declaration is a parse diagnostic.
	MaxResponseBytes int64
	ConnectTimeoutMS int64
	TotalTimeoutMS   int64
	// BindsIdentity is the capability-level opt-in/confirmation of the
	// identity binding (M36a). It is documentary when the interface closure
	// already carries the mark, and a checked declaration when the capability
	// composes only unmarked interfaces. Transitivity lives in the checker
	// (M36a batch 2); batch 1 only records it.
	BindsIdentity bool
}

// WorldDecl is a named capability profile (M18b, WASI-inspired):
//
//	world apsis {
//	  fs_root: "./data"
//	  capability DbCapability: DbRead, DbWrite
//	  capability NetCapability: Net
//	}
//
// A world names which capabilities EXIST in a deployment and the authority each
// one provides there. The declaration is a profile, not a new type: a head must
// already be declared (Base or a `capability` declaration), and a world entry
// may NARROW that head's interface set, never widen it. Signatures keep asking
// for the interface they need; the world decides whether the authority is
// supplied.
//
// The Base world `demo` is the gym profile: it provides the read-only ScratchDb,
// the virtual filesystem, clock, random, print, and audit, and no network. The
// demo realm's older slogan ("same world, less permissions") becomes literal:
// the SAME interface declarations, implementations that are provably safer.
//
// M28b: a world may also declare filesystem ROOTS. A root is the deployment
// anchor for real-fs I/O: when the run is granted `--fs-real`, the gym's fs
// verbs resolve every path inside one of these roots and can reach nothing
// else. A world that declares a root is runtime-backed by the gym (its sandbox
// tier is today's virtual filesystem); a world with no roots stays check-time
// only unless it is `demo`. The root strings are content-checked at load time
// (existence, directory-ness, symlink resolution), not trusted as spelling.
type WorldDecl struct {
	Name string
	// Deployment is the operator-owned data-plane trust tier the world
	// declares (`local` | `ci` | `shared`). It replaces env/flag-only
	// declaration as the primary source (trust-arc TR-5): the world is the
	// deployment profile, and the tier is part of that profile. Empty means
	// undeclared, which the checker treats as the local gym default.
	Deployment   string
	FSRoots      []FSRoot
	Capabilities []WorldCapability
	// Secrets are the world's declared secret names (SE-1). Each is a value
	// the human provisions for this deployment; citing a name outside this
	// list is refused. Entries are spelled `secrets: "name"` with an optional
	// `as provided | as generated` kind hint.
	Secrets []SecretDecl
}

// SecretDecl is one `secrets: "name"` entry in a world body (SE-1). Kind is
// the optional provisioning hint, `provided` or `generated`; empty means the
// default (provided). The name is a clean string literal: a secret is a
// reviewed deployment declaration, never a computed value.
type SecretDecl struct {
	Name string
	Kind string
}

// FSRoot is one `fs_root: "path"` entry in a world body (M28b). Path is the
// declared root as written; it is resolved relative to the source file's
// directory and content-checked when the run starts. Line and Col locate the
// declaration for diagnostics.
type FSRoot struct {
	Path      string
	Line, Col int
}

// WorldCapability is one capability provided by a world: the head and the
// interface set that is actually available there.
type WorldCapability struct {
	Name       string
	Interfaces []string
}

func (*FnDecl) declNode()         {}
func (*RouteDecl) declNode()      {}
func (*ForeignDecl) declNode()    {}
func (*VerbDecl) declNode()       {}
func (*LawDecl) declNode()        {}
func (*RoleDecl) declNode()       {}
func (*ScopeDecl) declNode()      {}
func (*RowsDecl) declNode()       {}
func (*RunloopDecl) declNode()    {}
func (*TypeDecl) declNode()       {}
func (*EnumDecl) declNode()       {}
func (*InterfaceDecl) declNode()  {}
func (*ImplDecl) declNode()       {}
func (*CapabilityDecl) declNode() {}
func (*WorldDecl) declNode()      {}

// Param is a named, typed parameter: `p: Principal<Student>`.
type Param struct {
	Name string
	Type *Type
}

// TypeParam is one inline type parameter of a generic `fn` or `verb` (M20):
//
//	fn sort<T: Ordered>(xs: List<T>) -> List<T>
//
// Bounds names the interfaces the parameter must satisfy. The bound is the
// interface system: a call site must supply a concrete type that has an
// explicit `impl` of every bound (M18a satisfaction), and the generic body is
// checked once with the parameter abstract and the bound's contracts assumed.
//
// An empty Bounds list means the parameter is unbounded: the body may pass it
// around and store it, but cannot call anything on it.
type TypeParam struct {
	Name   string
	Bounds []string
}

// Canonical renders one type parameter: `T` or `T: Ordered, Comparable`.
func (tp TypeParam) Canonical() string {
	if len(tp.Bounds) == 0 {
		return tp.Name
	}
	return tp.Name + ": " + strings.Join(tp.Bounds, ", ")
}

// TypeParamListCanonical renders a parameter list including the angle brackets:
// `<T: Ordered, U>`; an empty list renders as the empty string.
func TypeParamListCanonical(tps []TypeParam) string {
	if len(tps) == 0 {
		return ""
	}
	parts := make([]string, len(tps))
	for i, tp := range tps {
		parts[i] = tp.Canonical()
	}
	return "<" + strings.Join(parts, ", ") + ">"
}

// Quantifier is one `for id: Type` binding in a central law.
type Quantifier struct {
	Name string
	Type *Type
}

// ContractKind distinguishes the two directions of a contract.
type ContractKind int

const (
	ContractRequires ContractKind = iota
	ContractEnsures
	// ContractDeprecated is the advisory marking line (D-V2): it is not a
	// proof obligation, it is a machine-readable deprecation row with its
	// migration path as the reason.
	ContractDeprecated
)

// String renders the contract keyword.
func (k ContractKind) String() string {
	switch k {
	case ContractRequires:
		return "requires"
	case ContractDeprecated:
		return "deprecated"
	default:
		return "ensures"
	}
}

// Contract is one line of a contract block: a keyword and a claim. M1-M19
// contracts were exactly one verb instance (a symbol citation). M20 widens the
// representation so an interface method can state a LAW about its own values
// (the Ordered interface: `ensures !less(a, a)` and the transitivity claim).
//
// Verb stays populated whenever the claim is a single citation, so every
// pre-M20 consumer (call summaries, dispatch partitions, field claims, the VC
// term translator) keeps reading the same shape. Claim is the full expression
// when the line is a compound claim; it is nil for a plain citation, in which
// case Verb is authoritative. Canonical renders whichever is richer.
type Contract struct {
	Kind  ContractKind
	Verb  VerbInstance
	Claim Expr
	// Deprecated carries the advisory message for ContractDeprecated. It is a
	// plain string, not a claim: the marking line names the migration path.
	Deprecated string
}

// Canonical renders the contract's claim in canonical form. A plain citation
// renders through VerbInstance.Canonical (unchanged from M1-M19); a compound
// claim renders through RenderClaim.
func (c Contract) Canonical() string {
	if c.Kind == ContractDeprecated {
		return strconv.Quote(c.Deprecated)
	}
	if c.Claim != nil {
		return RenderClaim(c.Claim)
	}
	return c.Verb.Canonical()
}

// VerbInstance is a citation of a named, proven symbol with optional
// arguments. `HasArgs` distinguishes `live(p)` from `live` and `live()`.
type VerbInstance struct {
	Name    string
	Args    []Arg
	HasArgs bool
}

// Canonical renders the instance in canonical form. The parser, the formatter,
// and the contract sorter all share this one rendering so ordering is stable.
func (v VerbInstance) Canonical() string {
	var b strings.Builder
	b.WriteString(v.Name)
	if v.HasArgs {
		b.WriteByte('(')
		for i, a := range v.Args {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(a.Canonical())
		}
		b.WriteByte(')')
	}
	return b.String()
}

// ArgKind classifies a contract argument.
type ArgKind int

const (
	ArgSym     ArgKind = iota // parameter, result, named scope, or plain symbol
	ArgLiteral                // string or integer literal
	ArgAtom                   // dotted atom literal, e.g. .report_read
)

// Arg is one contract argument. Contract arguments are symbols, atoms, or
// literals only; there is no expression sub-language (session 18 rule).
type Arg struct {
	Name  string // named-argument label, "" for positional
	Kind  ArgKind
	Value string // symbol path, atom (with dot), or literal text
	Lit   LitKind
}

// Canonical renders the argument in canonical form.
func (a Arg) Canonical() string {
	var v string
	if a.Kind == ArgLiteral && a.Lit == LitString {
		v = QuoteString(a.Value)
	} else {
		v = a.Value
	}
	if a.Name != "" {
		return a.Name + ": " + v
	}
	return v
}

// LitKind distinguishes literal payloads.
type LitKind int

const (
	LitString LitKind = iota
	LitInt
	// LitBool is `true` or `false` (M31). Text holds the source spelling.
	LitBool
	// LitDecimal is a scaled decimal literal (NT-1), e.g. `1.25`.
	LitDecimal
)

// TypeKind classifies a type expression.
type TypeKind int

const (
	TypeName    TypeKind = iota // ident, optionally applied to type arguments
	TypeUnion                   // A | B
	TypeLiteral                 // string literal type argument, e.g. Org("apsis")
)

// TypeArgStyle records how type arguments were written. `[T]` is normalized to
// the canonical `<T>` at parse time; `Org("apsis")` keeps its parentheses.
type TypeArgStyle int

const (
	ArgsNone TypeArgStyle = iota
	ArgsAngle
	ArgsParen
)

// Type is a minimal Belay type expression. The grammar stays tiny: a name, a
// name applied to arguments, or a union of those.
type Type struct {
	Kind  TypeKind
	Name  string
	Args  []*Type
	Style TypeArgStyle
	Lit   string
	Union []*Type
}

// String renders a type in canonical form. The formatter and the checker share
// this one rendering so diagnostics and source agree.
func (t *Type) String() string {
	if t == nil {
		return ""
	}
	switch t.Kind {
	case TypeLiteral:
		return QuoteString(t.Lit)
	case TypeUnion:
		parts := make([]string, len(t.Union))
		for i, alt := range t.Union {
			parts[i] = alt.String()
		}
		return strings.Join(parts, " | ")
	default:
		s := t.Name
		if len(t.Args) > 0 {
			open, close := "<", ">"
			if t.Style == ArgsParen {
				open, close = "(", ")"
			}
			parts := make([]string, len(t.Args))
			for i, a := range t.Args {
				// Decimal's type argument is an Int scale, not a type literal:
				// render it unquoted (`Decimal<2>`).
				if (t.Name == "Decimal" || t.Name == "Interval") && a.Kind == TypeLiteral {
					parts[i] = a.Lit
				} else {
					parts[i] = a.String()
				}
			}
			s += open + strings.Join(parts, ", ") + close
		}
		return s
	}
}

// Expr is a law claim expression.
type Expr interface{ exprNode() }

// NameExpr is a qualified name or dotted symbol used as a value.
type NameExpr struct{ Name string }

// LitExpr is a string or integer literal.
type LitExpr struct {
	Kind LitKind
	Text string
}

// CallExpr is a verb result or member call, e.g. `e.by.has_provenance()`.
type CallExpr struct {
	Callee string
	Args   []Expr
}

// BinaryExpr is a claim operator application. Claim connectors are
// == != < <= in and or implies; `->` in source is normalized to implies.
// A law claim's TERM positions (the operands of a comparison) also carry the
// body arithmetic operators + - * and String concatenation ++, so the same
// node represents both tiers (M12). The operator table is shared with body
// expressions (syntax.BinaryOperators), so precedence and associativity agree
// at every site.
type BinaryExpr struct {
	Op          string
	Left, Right Expr
}

// NegExpr is unary negation in a law claim's term position (M12). It is the
// same operator as the body's unary `-`, defined only over Int terms.
type NegExpr struct {
	Operand Expr
}

// NotExpr is logical negation of a Boolean claim (M20). It exists so an
// interface method can state a negative law such as
// `ensures !less(a, a)` (Ordered irreflexivity). `!` is the claim-tier
// operator only; the body tier keeps `!=`.
type NotExpr struct {
	Operand Expr
}

func (*NameExpr) exprNode()   {}
func (*LitExpr) exprNode()    {}
func (*CallExpr) exprNode()   {}
func (*BinaryExpr) exprNode() {}
func (*NegExpr) exprNode()    {}
func (*NotExpr) exprNode()    {}

// Body is a parsed function or route body: a statement list and, when the
// block ends in a value, one implicit-return expression. An empty body is
// legal (routes frequently declare only effects). A body with statements and
// no final value is not legal at the top level.
type Body struct {
	Stmts     []Stmt
	Result    BodyExpr
	HasResult bool
}

// StmtKind distinguishes the three statement forms of the M7 body grammar.
type StmtKind int

const (
	// StmtLet is `let NAME (: Type)? = Expr`.
	StmtLet StmtKind = iota
	// StmtExpr is a bare call used for its effect; its value is discarded.
	StmtExpr
	// StmtIf is the retired if/else statement form. The parser no longer
	// produces it; the kind remains so historical tooling compiles.
	StmtIf
	// StmtWhen is a `when` used for control flow; a branch value is discarded.
	StmtWhen
	// StmtDispatch is a `dispatch` over a law-declared partition.
	StmtDispatch
	// StmtFor is a loop statement: `for x in xs { ... }` (collection) or
	// `for i in lo..hi at_most(N) { ... }` (counted). A loop is effect-only
	// and produces Unit.
	StmtFor
)

// ForKind distinguishes the two loop forms.
type ForKind int

const (
	// ForCollection is `for x in xs { ... }`: iterate a finite List or Map
	// exactly once, in declared order. The bound is the collection's length.
	ForCollection ForKind = iota
	// ForCounted is `for i in lo..hi at_most(N) { ... }`: iterate the
	// half-open range [lo, hi) with a declared cap. IT-1 parses the form;
	// IT-2 lands its bound semantics. A counted loop without `at_most` is a
	// counted loop whose Bound is nil.
	ForCounted
)

// ForStmt is one loop statement (IT-1). The collection form uses Var and
// Source. The counted form uses Var, Lo, Hi, and the optional Bound (the
// `at_most(N)` argument); a nil Bound is the missing-cap form the checker
// reports as E_LOOP_UNBOUNDED in IT-2. Var2 is the map value binder: a Map
// loop is `for k, v in m { ... }`, so Var2 is empty for a List and every
// counted loop. Body is the loop body block; a loop is effect-only.
type ForStmt struct {
	Kind ForKind
	// Var is the loop variable (the element, the key, or the index).
	Var string
	// Var2 is the second binder for a Map loop (`for k, v in m`); empty
	// otherwise.
	Var2 string
	// Source is the collection expression (ForCollection only).
	Source BodyExpr
	// Lo and Hi are the half-open range bounds (ForCounted only).
	Lo, Hi BodyExpr
	// Bound is the `at_most(N)` argument (ForCounted only); nil when the
	// header omitted it.
	Bound               BodyExpr
	BoundLine, BoundCol int
	// Body is the effect-only loop body.
	Body      *Body
	Line, Col int
}

// Stmt is one body statement. `let` bindings use Name/Ann/Value; a discarded
// call uses Value; a `when` statement uses When; a `dispatch` uses Dispatch.
type Stmt struct {
	Kind            StmtKind
	Name            string
	Ann             *Type // nil when the binding is inferred
	AnnLine, AnnCol int   // position of the annotation type, when present
	Value           BodyExpr
	If              *IfExpr       // retired; always nil from the M9 parser
	When            *WhenExpr     // set for StmtWhen
	Dispatch        *DispatchStmt // set for StmtDispatch
	For             *ForStmt      // set for StmtFor
	Line, Col       int           // position of the statement
}

// BodyExpr is an expression in a body. The operators are `+ - *`, `++`
// (String concatenation), unary `-`, comparisons, and `and or implies`;
// branches are `when` expressions.
type BodyExpr interface{ bodyExpr() }

// SymExpr is a symbol used as a value. The lexer merges dotted names, so Name
// may contain `.` (e.g. `student_db.row`); resolution splits on the first dot.
type SymExpr struct {
	Name      string
	Line, Col int
}

// AtomExpr is an atom literal such as `.report_read`.
type AtomExpr struct {
	Name      string
	Line, Col int
}

// LitBodyExpr is a string or integer literal in a body. Multi marks a string
// written with the `"""` delimiter (M17a); Text is then the already stripped
// value, and canonical rendering re-emits the triple-quoted form so the
// authored shape survives a format round-trip.
type LitBodyExpr struct {
	Kind      LitKind
	Text      string
	Multi     bool
	Line, Col int
}

// InterpSegKind classifies one segment of an interpolated string expression.
type InterpSegKind int

const (
	// InterpLit is literal text (escapes decoded; a `$` here is a real dollar).
	InterpLit InterpSegKind = iota
	// InterpSym is an authored `$name`. Expr is the equivalent SymExpr.
	InterpSym
	// InterpExpr is an authored `${expr}`. Expr is the parsed expression.
	InterpExpr
)

// InterpSeg is one segment of an interpolated string expression.
type InterpSeg struct {
	Kind InterpSegKind
	Lit  string   // InterpLit
	Sym  string   // InterpSym: the identifier as written
	Expr BodyExpr // InterpSym and InterpExpr
}

// InterpStringExpr is a string literal with interpolation: `"Hi $name!"` or
// `"n=${n + 1}"` (M17a). Segments are kept rather than desugared to a `++`
// chain so canonical rendering reproduces the AUTHORED shape, exactly as an
// `else when` chain keeps its authored shape. The checker types it as a `++`
// concat chain; interpolation is not itself an operator, so the condition
// boundary is unchanged (an interpolated string is a String value, never a
// `when` condition).
type InterpStringExpr struct {
	Segs      []InterpSeg
	Line, Col int
}

// CallBodyExpr applies a callee expression to arguments.
type CallBodyExpr struct {
	Callee BodyExpr
	Args   []BodyExpr
	// TypeArgs carries the EXPLICIT type arguments of a sealed-identity
	// construction attempt (`Principal<Student>(...)`, M36a). The body
	// grammar has no general type-argument application; the parser accepts
	// the spelling only for the sealed heads so the checker can report
	// E_IDENTITY_FORGE on the design's literal forge form instead of a
	// misleading parse error. Nil for every ordinary call.
	TypeArgs  []*Type
	Line, Col int
}

// FieldBodyExpr selects a field (or names a method) on a receiver.
type FieldBodyExpr struct {
	Recv      BodyExpr
	Name      string
	Line, Col int
}

// NamedArgExpr is a named call argument, `field: value` (M14a). It is legal// only in a memberwise construction call; the checker rejects it in an
// ordinary call. Keeping the label as a node (rather than a parallel slice)
// means canonical rendering preserves it without changing CallBodyExpr's
// shape for every other consumer.
type NamedArgExpr struct {
	Name      string
	Value     BodyExpr
	Line, Col int
}

// BinExpr is an infix operator application. Op is one of the pinned
// BinaryOperators; the tree shape already encodes precedence and
// associativity, so canonical rendering only re-inserts required parens.
type BinExpr struct {
	Op          string
	Left, Right BodyExpr
	Line, Col   int
}

// UnaryExpr is a prefix operator application. v1 has exactly unary `-`.
type UnaryExpr struct {
	Op        string
	Operand   BodyExpr
	Line, Col int
}

// IfExpr is the retired if/else node. The M9 parser never produces it; it is
// retained only so historical callers compile. New code must use WhenExpr.
type IfExpr struct {
	Cond      BodyExpr
	Then      *Body
	Else      *Body
	Line, Col int
}

// WhenExpr is the single branch idiom: `when <citation> { ... } else { ... }`.
// The condition is a citation, never an operator expression: either a Bool
// verb instance such as `is_positive(n)` or a Bool-typed symbol such as a
// let-bound `ok`. Else is nil for a statement-position when.
//
// `else when ...` chains are encoded as Else holding a body whose Result is the
// nested WhenExpr, mirroring the retired else-if encoding, so canonical
// rendering reproduces the chain.
type WhenExpr struct {
	Cond              VerbInstance
	CondLine, CondCol int
	Then              *Body
	Else              *Body
	Line, Col         int
}

// DispatchStmt is `dispatch <subject> on <partition> { when ... }`. The
// partition names a law whose single claim is an exhaustive disjunction of
// Bool verbs over the subject; the case set must match that verb set exactly.
//
// M31: the same node is both the statement form and the value form. In
// statement position its branch values are discarded; in expression position
// (a `let` value, an argument, an interpolation hole, or a body's trailing
// dispatch at top level) the taken branch's value is the dispatch's value and
// every branch must agree on its type.
type DispatchStmt struct {
	Subject       string
	Partition     string
	PartitionLine int
	PartitionCol  int
	Cases         []DispatchCase
	Line, Col     int
}

// DispatchCase is one `when <citation> { ... }` arm of a dispatch.
type DispatchCase struct {
	Cond              VerbInstance
	CondLine, CondCol int
	Body              *Body
	Line, Col         int
}

// ListExpr is a list literal: `[expr, ...]` or the empty list `[]`. M15 gives
// collection literals no self-inferred type; the checker requires an expected
// type from the binding annotation, parameter, or return type.
type ListExpr struct {
	Elems     []BodyExpr
	Line, Col int
}

// MapEntry is one `key: value` pair in a map literal. Keys and values are full
// body expressions.
type MapEntry struct {
	Key, Value BodyExpr
	Line, Col  int
}

// MapExpr is a map literal: `[key: value, ...]` or the empty map `[:]`. A
// literal is a map exactly when colon-separated pairs appear; a bare sequence of
// expressions is a list. Maps are insertion-ordered: the runtime preserves the
// order written here.
type MapExpr struct {
	Entries   []MapEntry
	Line, Col int
}

// ComprehensionExpr is `[body for x in source where cond]`: the filter-and-map
// form that avoids higher-order functions. Body and Where are full expressions
// (M7 operators). Where is nil when the comprehension has no filter. Unlike a
// bare collection literal, a comprehension HAS a self-inferred type
// (`List<body type>`), because its source supplies the element type.
type ComprehensionExpr struct {
	Body BodyExpr
	// Var is the list element binder, or the map KEY binder when Var2 is set.
	Var string
	// Var2 is the map VALUE binder (`[v for k, v in m]`); empty for a list
	// comprehension. A map source requires both binders.
	Var2      string
	Source    BodyExpr
	Where     BodyExpr // nil when absent
	Line, Col int
}

// UpdateField is one `field = value` assignment in a record update.
type UpdateField struct {
	Name      string
	Value     BodyExpr
	Line, Col int
}

// UpdateExpr is a record update: `{ recv | field = value, ... }`. It produces
// a new record of recv's declared type with the named fields replaced; every
// other field is copied unchanged. Only changed fields' claims are re-checked.
type UpdateExpr struct {
	Recv      BodyExpr
	Fields    []UpdateField
	Line, Col int
}

// HoleExpr is a typed hole: `...` in a body. Holes are reported, never filled.
type HoleExpr struct {
	Line, Col int
}

// ParenBodyExpr is legacy: the M7 parser encodes grouping in the tree shape
// and no longer produces this node. It remains so older tooling switches keep
// compiling; canonical rendering delegates to the inner expression.
type ParenBodyExpr struct {
	Inner BodyExpr
}

func (*SymExpr) bodyExpr()           {}
func (*AtomExpr) bodyExpr()          {}
func (*LitBodyExpr) bodyExpr()       {}
func (*InterpStringExpr) bodyExpr()  {}
func (*CallBodyExpr) bodyExpr()      {}
func (*FieldBodyExpr) bodyExpr()     {}
func (*NamedArgExpr) bodyExpr()      {}
func (*BinExpr) bodyExpr()           {}
func (*UnaryExpr) bodyExpr()         {}
func (*IfExpr) bodyExpr()            {}
func (*WhenExpr) bodyExpr()          {}
func (*HoleExpr) bodyExpr()          {}
func (*UpdateExpr) bodyExpr()        {}
func (*ListExpr) bodyExpr()          {}
func (*MapExpr) bodyExpr()           {}
func (*ComprehensionExpr) bodyExpr() {}
func (*ParenBodyExpr) bodyExpr()     {}
func (*DispatchStmt) bodyExpr()      {}
