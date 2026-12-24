package check

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/belay-lang/belay/builtins"
	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Result is the outcome of checking one file. Errors are ordered by source
// position: declaration order, then statement order inside each body.
type Result struct {
	Errors  belayerr.List
	Summary *Summary
	// Claims are the z3-free contract-prover's advisory verdicts (M22). They
	// never change the exit code: `belay check` reports them so the default gate
	// teaches, while `belay proof` enforces. A violated claim is a warning here,
	// not an error.
	Claims []ContractClaim
	// Instantiations records every concretely-instantiated generic call in the
	// checked file (M20). The C backend's monomorphizer consumes this set: one
	// C function per distinct (Function, TypeArgs) pair, nothing for the rest.
	Instantiations []Instantiation
}

// CheckOptions carries the cross-file context a body check may need. M8 uses it
// for two things: foreign return taint (a foreign's declared signature and
// trust tier) and call signatures, so a callee's parameter types and return
// type — including a sanitizer's `Validated<T>` — reach the caller.
type CheckOptions struct {
	// Foreigns is the set of known foreign names. A dotted callee whose full
	// spelling is in the set resolves as a foreign call rather than an
	// unknown-symbol error.
	Foreigns map[string]bool
	// ForeignSigs adds each foreign's declared signature and trust tier. A
	// nil map is filled from the foreign declarations in f.
	ForeignSigs map[string]ForeignSig
	// Signatures indexes project functions and routes by call name. A nil map
	// is built from f alone; a project check passes the shared table so
	// cross-file calls type correctly.
	Signatures map[string]*FuncSignature
	// Partitions indexes the project's partition laws by name. A nil map is
	// built from f alone; a project check passes the shared table so a
	// dispatch can cite a law declared in another file.
	Partitions map[string]*Partition
	// Types indexes user-defined type declarations (M14a). A nil map is built
	// from f alone; a project check passes the shared table so a struct or
	// enum declared in another file constructs and types here.
	Types map[string]*TypeDeclInfo
	// Authority indexes capability interfaces and capability declarations
	// (M18a). A nil table is built from f alone plus the Base declarations; a
	// project check passes the shared project-wide table so an interface
	// declared in one file types a capability in another.
	Authority *AuthorityTable
	// Module is the file's M19 module view: its own namespace, its imports,
	// the project's module table, and the declaration-provenance table. A nil
	// context is built from f alone when f has an explicit header; a file
	// without a header is the implicit legacy boundary and needs none.
	Module *ModuleContext
	// Verbs is the project-wide composite verb name set (the VERBS registry).
	// A nil set means only verbs declared in this file are in scope. A project
	// check passes the shared table so a citation of a composite declared in
	// another file resolves instead of becoming E_UNMATCHED_WORD (M23).
	Verbs map[string]bool
	// VerbParams indexes each composite verb by its declared parameter names
	// (M24). It is the enforcement set for named arguments; a nil map means
	// only this file's composites are known.
	VerbParams map[string][]string
	// AuditedForeigns is the set of foreign names granted the `trusted` tier by
	// the human-owned `.belay-audit` file. A nil set grants nothing: `foreign
	// trusted` is then E_FOREIGN unless AllowUnauditedTrusted is set (M22).
	AuditedForeigns map[string]string
	// AllowUnauditedTrusted is the deliberate escape for the audit gate: it
	// accepts `foreign trusted` even without a grant. It exists for a
	// trusted-but-unaudited seam chosen with eyes open, never as the default.
	AllowUnauditedTrusted bool
	// GrantTokens are the valid per-run BELAY_GRANTS tokens (M42 b3). A token
	// covering `trusted foreign` for this name satisfies the audit gate for
	// this run without a `.belay-audit` hash.
	GrantTokens []GrantToken
	// AuditHint, when non-empty, is appended to every ForeignUnaudited hint.
	// The canonical audit-root resolver uses it to explain why a sibling grant
	// in agent-writable territory was refused (M30).
	AuditHint string
	// Roles is the project-wide set of declared role names (M36a). A nil set
	// makes the checker collect the roles declared in f, so a standalone file
	// resolves its own roles; a project passes the shared table so a role
	// declared in one file types a Principal in another.
	Roles map[string]bool
	// Scopes is the project-wide scope table (M36b). A nil map makes the
	// checker collect f's own `scope ... for` declarations; a project passes
	// the shared table so a scope declared in one file resolves in another.
	Scopes map[string]*ScopeInfo
	// RowsSchemas is the project-wide rows-schema table (IT-3 phase 2,
	// pluralized by storage-generalization I2): every `rows NAME { ... }`
	// declaration keyed by its declared name. A nil map makes the checker
	// collect f's own declarations; a project passes the shared table so a
	// schema declared in one file is a real table for every file.
	RowsSchemas map[string]*RowsSchema
	// LoopInboxes is the project-wide set of declared runloop inbox heads
	// (IT5-3a-iii). A `LoopHandle<M>` is legal only when M names one of these:
	// the handle's message type is the loop it may enqueue into. A nil set
	// makes the checker collect f's own runloop declarations, so a standalone
	// file resolves its own loops; a project passes the shared set.
	LoopInboxes map[string]bool
	// BodySchemas is the project-wide `body` schema table (TF-2). A structured
	// foreign result (`-> body Schema`) is typed by its schema fields.
	BodySchemas map[string]*syntax.BodyDecl
	// Laws is the project-wide set of declared law names (TP-1). A runloop's
	// optional `ensures <law>` resolves against it; a nil set collects f's own
	// laws, so a standalone file resolves its own declarations and a project
	// passes the shared table so an ensures can cite a law declared elsewhere.
	Laws map[string]bool
	// SourcePath is the checked source's display path. A runloop's `pin`
	// sidecar resolves next to it; an empty path (or "<stdin>") resolves
	// against the process working directory.
	SourcePath string
	// PinFS supplies in-memory pin records, keyed by PinKey(SourcePath, pin)
	// (see tracepin's caller in check/runloop.go). A nil map reads the sidecar
	// from disk. It is a test/embedding seam: the language row never weakens
	// the requirement, it only lets a virtual source carry its committed file.
	PinFS map[string][]byte
	// GeneratingPin makes the pin verb's check pass skip record presence,
	// format, and coverage while it is about to write the record. Every other
	// runloop row (including ensures resolution) still runs. It is set only by
	// `belay pin --update`, never by `check`.
	GeneratingPin bool
	// SkipPin skips the entire pin surface (unpinned refusal, record rows, and
	// ensures resolution). It is set only by `belay serve`: serve never loads a
	// pin, so a production deployment pays nothing for a gym artifact.
	SkipPin bool
	// Pack is the `name@version` provenance of the pack file being checked, or
	// empty for a consumer file (PK-6 / D-P-6). The checker uses it to name the
	// pack on a refuted pack law: installation only proves the hash, so the
	// refutation must point at the pack whose claim the consumer just
	// discharged. A project populates it from the neutral construct's File.Pack.
	Pack string
	// Secrets is the selected world's declared secret-name set (SE-1 layer 4).
	// A dotted `secrets.NAME` citation resolves against it: a declared name
	// types as `Secret<String>`, an unlisted one is E_SECRET_UNDECLARED with a
	// did-you-mean over the declared set. A nil set keeps the pre-existing
	// unknown-symbol behavior, so a standalone single-file check with no world
	// context is unchanged.
	Secrets map[string]bool
}

// standaloneModuleContext builds the single-file module view used by inline
// checks and the one-file doors.
func standaloneModuleContext(f *syntax.File) *ModuleContext {
	return construct.StandaloneContext(f)
}

// Check checks every function and route body in f. src must be the source that
// produced f: the checker re-lexes each captured block at its real position so
// body diagnostics carry absolute line/column, while the AST keeps its
// position-free parsed bodies for formatting and equality.
func Check(src []byte, f *syntax.File) *Result {
	return CheckWithOptions(src, f, CheckOptions{})
}

// CheckWithExternals checks a body with a set of known external names. M4 uses
// it so a call to a project-declared foreign (`net.to(...)`) resolves as a
// foreign call rather than an unknown-symbol error. A dotted callee whose full
// spelling is in foreigns is recorded in the summary and left opaque.
func CheckWithExternals(src []byte, f *syntax.File, foreigns map[string]bool) *Result {
	return CheckWithOptions(src, f, CheckOptions{Foreigns: foreigns})
}

// CheckWithOptions checks a file with explicit cross-file context. Same-file
// function signatures and foreign declarations are filled in automatically;
// the caller supplies anything from other files.
func CheckWithOptions(src []byte, f *syntax.File, opts CheckOptions) *Result {
	sigs := opts.Signatures
	if sigs == nil {
		sigs = buildSignatures(src, f)
	}
	fsigs := opts.ForeignSigs
	if fsigs == nil {
		fsigs = foreignSignatures(f)
	}
	// Copy the caller's foreign name set so filling in same-file names never
	// mutates shared project state.
	foreigns := make(map[string]bool, len(opts.Foreigns)+len(fsigs))
	for name, ok := range opts.Foreigns {
		if ok {
			foreigns[name] = true
		}
	}
	for name := range fsigs {
		foreigns[name] = true
	}
	partitions := opts.Partitions
	if partitions == nil {
		partitions = collectPartitions(f.Decls)
	}
	types := opts.Types
	standaloneTypes := types == nil
	if standaloneTypes {
		types = collectTypes(f.Decls)
	}
	auth := opts.Authority
	standaloneAuthority := auth == nil
	if standaloneAuthority {
		auth = authorityFor(f.Decls, syntax.DeclSites(src))
	}
	roles := opts.Roles
	if roles == nil {
		roles = collectRoles(f.Decls)
	}
	scopes := opts.Scopes
	if scopes == nil {
		scopes = collectScopes(f.Decls)
	}
	rowsSchemas := opts.RowsSchemas
	if rowsSchemas == nil {
		rowsSchemas = collectRowsSchemas(f.Decls)
	}
	loopInboxes := opts.LoopInboxes
	if loopInboxes == nil {
		loopInboxes = collectLoopInboxes(f.Decls)
	}
	bodySchemas := opts.BodySchemas
	if bodySchemas == nil {
		bodySchemas = collectBodySchemas(f.Decls)
	}
	laws := opts.Laws
	if laws == nil {
		laws = collectLaws(f.Decls)
	}
	mod := opts.Module
	if mod == nil {
		mod = standaloneModuleContext(f)
	}
	verbParams := opts.VerbParams
	if verbParams == nil {
		verbParams = collectVerbParams(f.Decls)
	}
	c := &checker{
		summary:       &Summary{},
		foreigns:      foreigns,
		foreignSigs:   fsigs,
		sigs:          sigs,
		partitions:    partitions,
		types:         types,
		auth:          auth,
		roles:         roles,
		scopes:        scopes,
		roleScope:     buildRoleScope(scopes),
		roleKind:      buildRoleKind(scopes),
		rowsSchemas:   rowsSchemas,
		loopInboxes:   loopInboxes,
		bodySchemas:   bodySchemas,
		rounding:      f.Rounding,
		laws:          laws,
		secrets:       opts.Secrets,
		sourcePath:    opts.SourcePath,
		pinFS:         opts.PinFS,
		generatingPin: opts.GeneratingPin,
		skipPin:       opts.SkipPin,
		module:        mod,
		verbParams:    verbParams,
		bodies:        make(map[string]*syntax.Body),
		fnParams:      make(map[string][]syntax.Param),
		builtinClaims: make(map[string]bool),
		// M22 audited-foreigns gate: nil grants nothing (the safe default).
		auditedForeigns:       opts.AuditedForeigns,
		allowUnauditedTrusted: opts.AllowUnauditedTrusted,
		grantTokens:           opts.GrantTokens,
		auditHint:             opts.AuditHint,
		pack:                  opts.Pack,
	}
	if c.rounding == "" {
		c.rounding = "half_up"
	} else if c.rounding != "half_up" {
		c.add(belayerr.Parse(1, 1, "unsupported rounding mode `"+c.rounding+"`",
			"the declared program-level policy governs every scale-crossing Decimal op",
			"supported mode: `half_up`"))
	}
	if standaloneTypes {
		c.reportTypeCollisions(src, f)
	}
	if standaloneAuthority {
		for _, e := range auth.Diagnostics() {
			c.add(e)
		}
	}
	c.buildCitationVocabulary(f, opts.Verbs)
	blocks := syntax.BlockSites(src)
	decls := syntax.DeclSites(src)
	// L2 (law-conformance arc): the binding advisory needs every fn-like
	// declaration in the file, because a law may bind functions declared
	// after it. One traversal, built before the walk.
	lawFns := lawBindingCandidates(src, f)
	// M36b: validate the role -> scope map declarations before any body check.
	c.checkScopeDecls(f, decls)
	// Storage-generalization I2: a rows schema IS a table, and its name is a
	// namespace for the mint and the record constructor — validate the
	// declarations (reserved tenancy names, reserved heads, same-file
	// duplicates) before any body check can dispatch through them.
	c.checkRowsDecls(f, decls)
	implMethodSites := syntax.ImplMethodSites(src, f)
	bi, di, ii := 0, 0, 0
	for _, d := range f.Decls {
		var site syntax.DeclSite
		if di < len(decls) {
			site = decls[di]
		}
		di++
		switch x := d.(type) {
		case *syntax.FnDecl:
			bs, ok := takeBlock(blocks, &bi)
			// M36a R3: a fn (including `main`) that uses identity-bound
			// authority must name the Principal. There is no `public`
			// escape for a fn: only a route has that world-level mark.
			c.checkIdentityParams("fn `"+x.Name+"`", x.Params, site, false)
			c.requires = requiresOnly(x.Contracts)
			c.checkFunction(x.Name, "fn", x.TypeParams, x.Params, x.Return, site, bs, ok)
			c.recordScopeProvenance(x.Contracts)
			c.requires = nil
			c.checkContractWords(x.Contracts, site)
			c.checkContractOperandsBody(x.Contracts, x.Params, x.BodyParsed, site)
			c.auditContractsBody(x.Name, x.Params, x.Contracts, x.BodyParsed, site)
		case *syntax.RouteDecl:
			bs, ok := takeBlock(blocks, &bi)
			// M36b R7: every route is identity-required by default; public and
			// public_write are the enumerated exceptions, and the session write
			// bit is CSRF-relevant by type.
			c.checkRoutePolicy(x, site)
			// T-1: a declared JSON body adds a synthetic `body` parameter whose
			// type is the nominal schema. It is checked and bound exactly like a
			// parameter, so taint and type rules have one implementation.
			routeParams := x.Params
			if x.BodyType != nil {
				routeParams = c.routeBodyParams(x, site)
			}
			c.requires = requiresOnly(x.Contracts)
			c.checkFunction(syntax.EffectiveRouteName(x), "route", nil, routeParams, x.Return, site, bs, ok)
			c.recordScopeProvenance(x.Contracts)
			c.requires = nil
			c.checkContractWords(x.Contracts, site)
			c.checkContractOperandsBody(x.Contracts, x.Params, x.BodyParsed, site)
			c.auditContractsBody(syntax.EffectiveRouteName(x), x.Params, x.Contracts, x.BodyParsed, site)
		case *syntax.ImplDecl:
			var ms []syntax.ImplMethodSite
			if ii < len(implMethodSites) {
				ms = implMethodSites[ii]
			}
			ii++
			c.checkImpl(x, site, ms)
		case *syntax.InterfaceDecl:
			// M30: interface-method contracts are obligations and caller
			// guarantees (GRAMMAR M26). They must enter the same advisory
			// prover as fn/route/impl contracts, or a provably-wrong program
			// is silently green at the check surface.
			for i := range x.Methods {
				m := &x.Methods[i]
				c.checkContractWords(m.Contracts, site)
				c.checkContractOperands(m.Contracts, m.Params, site)
				c.auditContracts(x.Name+"."+m.Name, m.Params, m.Contracts, site)
			}
		case *syntax.ForeignDecl:
			c.checkForeignTrust(x, site)
			c.checkForeignEngine(x, site)
			c.checkSignatureTypes(x.Params, x.Return, nil, site, "foreign `"+x.Name+"`")
			// TF-1: the seam contract. The lines are checked like any contract,
			// and a trusted+audited foreign's ensures records audit-verified
			// (never proven: the implementation is across the seam).
			c.checkContractWords(x.Contracts, site)
			c.checkContractOperands(x.Contracts, x.Params, site)
			c.auditForeignContracts(x, site)
			// M36a: identity does not cross the seam. A foreign returns
			// EVIDENCE (a plain record); the audited core's Belay-side impl
			// binds it to a Principal. Returning the sealed token would let
			// an untrusted binary mint identity.
			if name := sealedIdentityNameInType(x.Return); name != "" {
				c.add(belayerr.IdentityForge(site.Line, site.Col,
					"foreign `"+x.Name+"` names `"+name+"` in its return type",
					"identity does not cross the seam: return evidence (a plain record), not "+name,
					"the audited core binds evidence in its runtime `Identity` implementation",
					"`Principal`, `Session`, `DbScope`, and `DbTable` are minted only by the identity core or a scoped mint inside the request"))
			}
			// A foreign is a seam, not a handler: it never receives identity.
			if param, typ, boundBy, ok := c.boundParam(x.Params); ok {
				c.add(belayerr.NoIdentity(site.Line, site.Col,
					"foreign `"+x.Name+"`", param, typ, boundBy,
					"foreigns do not receive identity: return evidence and bind in the audited core",
					"`binds_identity` is an app-code rule; a foreign's parameter is a seam boundary"))
			}
		case *syntax.VerbDecl:
			c.checkSignatureTypes(x.Params, nil, x.TypeParams, site, "verb `"+x.Name+"`")
			c.checkVerbOperandList(x.Ensures, x.Params, site)
		case *syntax.LawDecl:
			// M26: program-scoped laws join the z3-free advisory prover, so
			// `belay check` never reports a false law as silently green
			// (DeepSeek wave-2 #1). The claim is advisory; `belay proof`
			// remains the enforcing gate.
			c.auditLaw(x, site)
			// L2: when the M3 binding heuristic matches only requires-only
			// functions, say so — the binding is vocabulary, not conformance.
			c.auditLawBindingAdvisory(x, site, lawFns)
		case *syntax.TypeDecl:
			// M40/F1: a record field is a storage position. A DbScope copied
			// into a declared type can outlive the request, so naming it in a
			// declaration is the escape. `let s = db.scoped(p)` and a
			// same-scope fn parameter are uses, not storage, and stay legal.
			for _, field := range x.Fields {
				if field.Key {
					c.add(belayerr.RowKey(site.Line, site.Col, "type", x.Name, field.Name,
						"the `key` marker is a rows-schema surface (the table's natural key); it has no meaning on a `type` field",
						"move the schema to `rows "+x.Name+"` if this shape is a table, or drop the marker"))
				}
				if field.Nullable {
					// The stray-`?` refusal (record-surface arc I4, §3.2): the
					// nullable field is a rows-schema record surface — the
					// record literal may omit it and the wire omits the key —
					// and a `type` record is always total, so the marker there
					// is refused, never silently ignored.
					c.add(belayerr.NullableMarker(site.Line, site.Col, "type", x.Name, field.Name))
				}
			}
			if c.declStoresScope(x.Name, nil) {
				c.add(belayerr.Scope(site.Line, site.Col,
					"a scope cannot be stored; derive it where used, from a Principal",
					"`"+x.Name+"` declares a `DbScope` field: a record is storage, and a scope dies with its request",
					"pass the Principal and derive `db.scoped(p)` in the body; keep the record free of authority"))
			}
			if c.declStoresNetHost(x.Name, nil) {
				c.add(belayerr.Scope(site.Line, site.Col,
					"a NetHost cannot be stored; it is request-scoped authority",
					"`"+x.Name+"` declares a `NetHost` field: a record is storage, and the host scope dies with its request",
					"call `net.host(...)` in the body and use the client there; keep the record free of authority"))
			}
		case *syntax.BodyDecl:
			// T-1: the total taint rule and the closed representation rule.
			c.checkBodyDecl(x, site)
		case *syntax.RunloopDecl:
			// IT5-1c: the checker rows. Every §2.1 row is enforced before any
			// green: inbox/capacity/drain, state type, state authority, init,
			// invariant, grants, arm totality, and handler signatures/returns.
			c.checkRunloop(x)
		case *syntax.EnumDecl:
			// M40/F1: an enum payload is a storage position exactly like a
			// record field. The wrapper is copied by construction and dispatch.
			if c.declStoresScope(x.Name, nil) {
				c.add(belayerr.Scope(site.Line, site.Col,
					"a scope cannot be stored; derive it where used, from a Principal",
					"`"+x.Name+"` carries a `DbScope` in an enum payload: a value is storage, and a scope dies with its request",
					"pass the Principal and derive `db.scoped(p)` in the body; keep the enum free of authority"))
			}
			if c.declStoresNetHost(x.Name, nil) {
				c.add(belayerr.Scope(site.Line, site.Col,
					"a NetHost cannot be stored; it is request-scoped authority",
					"`"+x.Name+"` carries a `NetHost` in an enum payload: a value is storage, and the host scope dies with its request",
					"call `net.host(...)` in the body and use the client there; keep the enum free of authority"))
			}
		}
	}
	c.summary.RouteLaw = RouteLaw(f)
	return &Result{Errors: c.errs, Summary: c.summary, Claims: c.contractClaims, Instantiations: c.instantiations}
}

// checker accumulates diagnostics and the per-file summary.
type checker struct {
	errs        belayerr.List
	summary     *Summary
	foreigns    map[string]bool
	foreignSigs map[string]ForeignSig
	sigs        map[string]*FuncSignature
	partitions  map[string]*Partition
	types       map[string]*TypeDeclInfo
	auth        *AuthorityTable
	// roles is the declared role namespace (M36a). It resolves the argument of
	// a sealed `Principal<R>` and supplies the suggestions on E_TYPE /
	// E_NO_IDENTITY. A project passes one shared table; a standalone check
	// collects the file's own declarations.
	roles map[string]bool
	// scopes is the declared scope table (M36b) and roleScope its derived
	// role -> scope map. The map is the only source of `db.scoped(p)`'s type.
	scopes    map[string]*ScopeInfo
	roleScope map[string]string
	// roleKind is the derived role -> declared-kind map (tenancy RFC ruling
	// Q2, I2): the program-derived binding the kind clause validates against
	// and I3's honest-role refusal consults. A role with no declared kind is
	// absent (or "") — the legacy name-derived mapping covers it at run time.
	roleKind map[string]string
	// rowsSchemas is the project's `rows NAME { ... }` table (IT-3 phase 2,
	// pluralized by storage-generalization I2), keyed by the declared name.
	// Every entry is a real table; the `Notes(...)` constructor resolves
	// against it by name, and the `Notes.scoped(p)` mint produces a
	// table-scoped handle bound to one entry.
	rowsSchemas map[string]*RowsSchema
	// loopInboxes is the set of declared runloop inbox heads (IT5-3a-iii).
	// `LoopHandle<M>` is accepted only when M names one of them.
	loopInboxes map[string]bool
	// bodySchemas is the `body` schema table (TF-2), used to type a structured
	// foreign result's fields (and their declared taint).
	bodySchemas map[string]*syntax.BodyDecl
	// rounding is the program's single scale-crossing policy (NT-1).
	rounding string
	// laws is the declared law namespace the `ensures` clause resolves
	// against (TP-1).
	laws map[string]bool
	// secrets is the selected world's declared secret-name set (SE-1 layer 4).
	// It resolves a dotted `secrets.NAME` citation to `Secret<String>` and
	// supplies the did-you-mean candidates on a miss. A nil set disables the
	// namespace: an unresolved `secrets` citation keeps the ordinary
	// unknown-symbol diagnostic, so a standalone check is unchanged.
	secrets map[string]bool
	// sourcePath, pinFS, and generatingPin are the pin-record resolution seam
	// (TP-1). The default reads the sidecar beside SourcePath; PinFS is the
	// in-memory check/test provision; generatingPin skips the record rows for
	// the verb that is writing the record.
	sourcePath    string
	pinFS         map[string][]byte
	generatingPin bool
	skipPin       bool
	// hasPrincipal, principalRoles, and principalWrite describe the
	// declaration currently being checked. R5 reads them to refuse an
	// unscoped row verb in a handler that has identity.
	hasPrincipal   bool
	principalRoles []string
	principalParam string
	principalWrite bool
	// scopeDerived records whether the current body derived a scope from its
	// Principal; it turns a `scoped_to` contract into a discharge.
	scopeDerived bool
	module       *ModuleContext
	// verbParams indexes composite verbs by declared parameter names (M24).
	verbParams map[string][]string
	// bodies and fnParams retain each fn's parsed body and declared parameters
	// after checkFunction. The runloop-laws adapter (checkRunlooplaw.go) reads a
	// handler's final `Result.ok(payload)` and the invariant fn's parameter to
	// decompose the preservation induction. The maps are populated for every
	// fn whether or not a runloop names it; the adapter only looks up names a
	// declaration actually cites.
	bodies   map[string]*syntax.Body
	fnParams map[string][]syntax.Param
	// auditedForeigns is the human-owned `.belay-audit` grant set (M22). A
	// `foreign trusted` name not in it is E_FOREIGN unless the escape is set.
	auditedForeigns       map[string]string
	allowUnauditedTrusted bool
	// grantTokens are the valid per-run BELAY_GRANTS tokens (M42 b3): a
	// `trusted foreign` token satisfies the audit gate for this run.
	grantTokens []GrantToken
	// auditHint explains a refused sibling grant on a ForeignUnaudited error.
	auditHint string
	// pack is the `name@version` provenance of the file being checked, or empty
	// for a consumer file (PK-6 / D-P-6). A refuted law carried by a pack names
	// this provenance, because the consumer's checker is what discharges it.
	pack string
	// assumes is the current path's branch-assumption stack. `when` pushes its
	// condition (or negation) while checking a branch; the field-claim prover
	// reads the stack at every construction site.
	assumes []branchAssume
	// requires is the enclosing declaration's `requires` clauses, in scope
	// while its body is checked (M33). A precondition is a caller-guaranteed
	// fact, so a construction-site field claim may be discharged by it — the
	// Dafny well-formedness model. Impl methods carry the union of the
	// interface method's and the impl's own requires.
	requires []syntax.Contract
	// requiresDischarged records whether some claim in the current body was
	// proven ONLY by assuming `requires` (M34). It is reset per function and
	// copied onto the summary so the gate can require every call site to
	// establish that precondition.
	requiresDischarged bool
	// typeParams is the current function's generic parameters (M20). It is nil
	// for a monomorphic fn and for every route and impl method. The body is
	// checked once with these parameters abstract; a call site instantiates
	// them and checks the bounds.
	typeParams map[string]*TypeParam
	// instantiations records each concretely-instantiated generic call (M20).
	// It is the seam the C backend's monomorphizer consumes: name the used
	// combinations, and generate nothing for the unused ones.
	instantiations []Instantiation
	// contractClaims accumulates the z3-free prover's advisory verdicts (M22).
	contractClaims []ContractClaim
	// builtinClaims dedupes the scalar built-in summary claims (EG-3) so a
	// program that calls min ten times records the family's claims once.
	builtinClaims map[string]bool
	// citationVocab is the sorted vocabulary a contract word or `when` citation
	// may resolve to (M23). citationKnown is its membership set. Both are built
	// once per file before body checking.
	citationVocab []string
	citationKnown map[string]bool
	// regions is the M-arc② flow state for the body being checked: each arena
	// local name maps to its region's check-time liveness and folded usage.
	// It is reset per function and is the source of E_REGION_DEAD at check.
	regions map[string]*regionCheck
}

// Instantiation is one call to a generic function at a concrete type
// combination (M20). Caller/Line/Col identify the call site; Function names the
// generic declaration; TypeArgs are the inferred concrete type texts in
// declaration order. The C backend emits one monomorphized function per
// distinct (Function, TypeArgs) pair.
type Instantiation struct {
	Function string
	Caller   string
	Line     int
	Col      int
	TypeArgs []string
}

// Key renders the instantiation's type combination canonically (`Int` or
// `Int, String`) for stable naming and deduplication.
func (i Instantiation) Key() string { return strings.Join(i.TypeArgs, ", ") }

// typeFromSyntax converts a declared type in the current generic environment.
// A bare type-parameter name becomes an explicit Param; a type that mentions a
// parameter keeps its canonical text (so `List<T>` still list-shapes correctly)
// and list-element extraction yields the parameter name as text.
func (c *checker) typeFromSyntax(t *syntax.Type) Type {
	if t == nil {
		return UnknownType()
	}
	switch t.Kind {
	case syntax.TypeLiteral:
		return Type{Text: t.String()}
	case syntax.TypeUnion:
		parts := make([]string, len(t.Union))
		for i, alt := range t.Union {
			parts[i] = c.typeFromSyntax(alt).String()
		}
		return Type{Text: strings.Join(parts, " | ")}
	default:
		if len(t.Args) == 0 {
			if tp := c.typeParams[t.Name]; tp != nil {
				return ParamType(tp.Name, tp.Bounds)
			}
			return Type{Text: t.Name}
		}
		args := make([]string, len(t.Args))
		for i, a := range t.Args {
			// NT-1: Decimal's type argument is an Int scale, not a type
			// literal: it must render unquoted (`Decimal<2>`), matching
			// syntax.Type.String.
			if (t.Name == "Decimal" || t.Name == "Interval") && a.Kind == syntax.TypeLiteral {
				args[i] = a.Lit
				continue
			}
			args[i] = c.typeFromSyntax(a).String()
		}
		open, close := "<", ">"
		if t.Style == syntax.ArgsParen {
			open, close = "(", ")"
		}
		return Type{Text: t.Name + open + strings.Join(args, ", ") + close}
	}
}

// unify is the bound-aware Unify. A type parameter accepts a concrete type only
// when the concrete type satisfies every bound (declared impls via the M18a
// table); a type parameter value flows into another position only when the
// position names the same parameter. Unknown still unifies freely.
func (c *checker) unify(got, want Type) bool {
	if got.Unknown || want.Unknown {
		return true
	}
	if want.Param != nil {
		if got.Param != nil {
			return got.Param.Name == want.Param.Name
		}
		for _, b := range want.Param.Bounds {
			if !c.auth.Satisfies(got, Type{Text: b}) {
				return false
			}
		}
		return true
	}
	if got.Param != nil {
		return want.Text == got.Param.Name
	}
	return Unify(got, want)
}

// flow is the bound-aware Flow used at body boundaries. Non-parameter types
// keep the M8 taint/flow rule; a parameter on either side is a unify check.
func (c *checker) flow(got, want Type) FlowKind {
	if got.Param != nil || want.Param != nil {
		if c.unify(got, want) {
			return FlowOK
		}
		return FlowMismatch
	}
	return Flow(got, want)
}

func (c *checker) add(e *belayerr.Err) {
	if e != nil {
		c.errs = append(c.errs, e)
	}
}

// knownDBEngines is the closed set of database engines the kernel drives
// (pack-ization increment 1). The sqlite child stays bundled as the default;
// `go.postgres` is legal now that the set opens — its child (`belay-db-pg`)
// is the pack's executable, and until it is built the child seam refuses
// honestly (interp.startDBClient). A declaration naming an engine outside the
// set is refused at check, so a typo can never silently fall back to sqlite.
var knownDBEngines = map[string]bool{"go.postgres": true, "go.sqlite": true}

// knownScopeKinds is the closed set of tenancy kinds the `kind` clause binds
// on the role→scope edge (tenancy RFC ruling Q1, I2). The tokens renamed from
// the storage arc's spelling (`Student`→`owner`, `Org`→`org`, `Admin`→
// `admin`) and the claim domain bumped `scope/v2` → `scope/v3` in the same
// increment, so the set is closed AND nameable: a token outside the set is a
// check refusal naming it, never a silent zero-row filter.
var knownScopeKinds = map[string]bool{"owner": true, "org": true, "admin": true}

func knownScopeKindNames() []string {
	out := make([]string, 0, len(knownScopeKinds))
	for name := range knownScopeKinds {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// checkForeignEngine validates the declared `engine:` clause (pack-ization
// increment 1). The clause names the db engine a foreign implements; the name
// must be a known engine (`go.sqlite`, or the pack-shipped `go.postgres`) or
// absent (the default). An unknown engine is a check refusal naming the closed
// set, never a silent fallback to the sqlite child.
func (c *checker) checkForeignEngine(d *syntax.ForeignDecl, site syntax.DeclSite) {
	if d == nil || d.Engine == "" {
		return
	}
	if knownDBEngines[d.Engine] {
		return
	}
	c.add(belayerr.ForeignFailure(site.Line, site.Col, d.Name,
		"unknown engine `"+d.Engine+"`",
		"the `engine:` clause names the db engine a foreign implements",
		"known engines: "+strings.Join(knownDBEngineNames(), ", ")))
}

func knownDBEngineNames() []string {
	out := make([]string, 0, len(knownDBEngines))
	for name := range knownDBEngines {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// checkForeignTrust enforces the audited-foreigns gate (M22): a `foreign
// trusted` declaration must be granted by a human-owned `.belay-audit` entry,
// unless the deliberate --allow-unaudited-trusted escape is set. Trust removes
// sandbox isolation and makes the result statically clean, so an agent must not
// be able to confer it by editing source alone.
func (c *checker) checkForeignTrust(d *syntax.ForeignDecl, site syntax.DeclSite) {
	if d == nil {
		return
	}
	// F-B: the net capability's transport must be the TRUSTED audited foreign.
	// A sandboxed `go.net` is not a transport (it cannot carry the SSRF policy),
	// so declaring one is a check refusal naming the trust requirement.
	if d.Name == "go.net" && !d.Trusted {
		c.add(belayerr.ForeignFailure(site.Line, site.Col, "go.net",
			"the net capability's transport must be `foreign trusted` (a sandboxed foreign is not a transport)",
			"declare `foreign trusted go.net (...)` and pin it in `.belay-audit`",
			"the net SSRF policy is enforced by the audited foreign; the sandboxed tier cannot carry it"))
		return
	}
	if !d.Trusted {
		return
	}
	if c.allowUnauditedTrusted || tokenCoversForeign(c.grantTokens, d.Name) {
		return
	}
	grant, ok := c.auditedForeigns[d.Name]
	if !ok {
		c.add(belayerr.ForeignUnaudited(site.Line, site.Col, d.Name, c.auditHint))
		return
	}
	// M26: the grant binds the audited declaration's content hash, not merely
	// its name. A changed declaration (or a forged name-only entry) is denied.
	want := ForeignHash(d)
	if !strings.EqualFold(grant, want) {
		c.add(belayerr.ForeignHashMismatch(site.Line, site.Col, d.Name, want, grant))
	}
}

// checkResultSignature validates the error half of a `Result<T, E>` return
// type (M16). The error type is part of the reviewed signature: it must name a
// declared error enum (one, or a union of declared enums). An agent therefore
// cannot invent an undocumented failure mode in a signature. A non-Result
// return is untouched.
func (c *checker) checkResultSignature(name string, ret *syntax.Type, site syntax.DeclSite) *belayerr.Err {
	if ret == nil || ret.Kind != syntax.TypeName || ret.Name != "Result" {
		return nil
	}
	if len(ret.Args) != 2 {
		return belayerr.ResultSignature(site.Line, site.Col, name,
			"`Result` takes exactly two type arguments: `Result<T, E>`",
			"the success type comes first, the declared error enum second",
			"e.g. `-> Result<Report, AuthError>`")
	}
	alts := []*syntax.Type{ret.Args[1]}
	if ret.Args[1].Kind == syntax.TypeUnion {
		alts = ret.Args[1].Union
	}
	for _, alt := range alts {
		if alt == nil || alt.Kind != syntax.TypeName {
			return belayerr.ResultSignature(site.Line, site.Col, name,
				"error type `"+alt.String()+"` is not a declared enum",
				"the error side names one declared error enum, or a union of them")
		}
		if td := c.types[alt.Name]; td == nil || td.Kind != "enum" {
			return belayerr.ResultSignature(site.Line, site.Col, name,
				"error type `"+alt.Name+"` is not a declared enum",
				"declare `enum "+alt.Name+" { ... }` before this signature",
				"the error type is part of the reviewed signature: name every failure mode")
		}
	}
	return nil
}

func takeBlock(blocks []syntax.BlockSite, i *int) (syntax.BlockSite, bool) {
	if *i >= len(blocks) {
		return syntax.BlockSite{}, false
	}
	bs := blocks[*i]
	(*i)++
	return bs, true
}

// checkFunction checks one signature and its body, recording a summary whether
// or not the body is complete. typeParams is non-empty for a generic fn (M20):
// each parameter becomes an abstract-but-bounded type in scope, and the body is
// checked ONCE with those parameters abstract (the Dafny model — one check
// covers every instantiation).
func (c *checker) checkFunction(name, kind string, typeParams []syntax.TypeParam, params []syntax.Param, ret *syntax.Type, site syntax.DeclSite, bs syntax.BlockSite, haveBody bool) {
	c.typeParams = make(map[string]*TypeParam, len(typeParams))
	c.requiresDischarged = false
	c.setPrincipalContext(params)
	c.regions = make(map[string]*regionCheck)
	for _, tp := range typeParams {
		c.typeParams[tp.Name] = &TypeParam{Name: tp.Name, Bounds: append([]string(nil), tp.Bounds...)}
	}
	fs := FunctionSummary{
		Name:   name,
		Kind:   kind,
		Return: c.typeFromSyntax(ret),
		Line:   site.Line,
		Col:    site.Col,
	}
	// M36b: every declaration with a Principal carries a runtime `live(p)`
	// obligation. Expiry is time-dependent, so the obligation is recorded, not
	// silently assumed; the harness fails closed at the identity boundary.
	if c.hasPrincipal {
		fs.LiveObligations = append(fs.LiveObligations, LiveObligation{
			Principal: c.principalParam,
			Role:      strings.Join(c.principalRoles, " | "),
			Line:      site.Line,
			Col:       site.Col,
		})
	}
	c.add(c.checkResultSignature(name, ret, site))
	c.checkSignatureTypes(params, ret, typeParams, site, kind+" `"+name+"`")
	c.checkScopeEscape(ret, site, kind+" `"+name+"`")
	scope := NewScope(nil)
	for _, p := range params {
		typ := c.typeFromSyntax(p.Type)
		sym := Symbol{Name: p.Name, Type: typ, Kind: SymParam, Line: site.Line, Col: site.Col}
		// IT5-3a-iii: a `LoopHandle<M>` parameter is enqueue-only authority.
		// It is marked SymCapability so the dotted-call branch types its one
		// verb structurally, exactly as the other capability handles do.
		if _, isHandle := isLoopHandleType(typ); c.auth.IsAuthority(typ) || isHandle {
			sym.Kind = SymCapability
			fs.Capabilities = append(fs.Capabilities, p.Name)
		}
		scope.Define(sym)
		fs.Params = append(fs.Params, ParamSummary{
			Name:       p.Name,
			Type:       typ,
			Capability: sym.Kind == SymCapability,
		})
	}

	if haveBody {
		body, err := syntax.ParseBody(bs.Text, bs.Line, bs.Col)
		if err != nil {
			c.add(err)
		} else if body != nil {
			c.bodies[name] = body
			c.fnParams[name] = params
			c.checkBody(&fs, scope, body, fs.Return, site)
		}
	}
	// M34: a body that dropped a guard on the strength of `requires` makes
	// those requirements caller obligations the gate must see proven.
	fs.RequiresDischarge = c.requiresDischarged
	c.summary.Functions = append(c.summary.Functions, fs)
}

// checkBody walks a body in three parts: `let` bindings, discarded expression
// and `if` statements, and the implicit-return expression. Types flow through
// operators structurally (see checkBin), and every branch gets a child scope so
// a branch-local binding never leaks into its sibling.
func (c *checker) checkBody(fs *FunctionSummary, scope *Scope, body *syntax.Body, ret Type, site syntax.DeclSite) {
	c.checkBodyStmts(fs, scope, body.Stmts)

	if body.HasResult {
		got := c.checkExpr(fs, scope, body.Result, ret, "return position of `"+fs.Name+"`")
		// M-arc②: a region-owned value must not be returned; it would outlive
		// `free_region()`. This is the check-time escape the runtime belt backs.
		c.regionSink(scope, body.Result, "return position of `"+fs.Name+"`", "escape")
		// M26: a route with no declared return type used to erase taint: its
		// result typed as Unknown, which flows into any clean String at the
		// caller (Kimi #4). A value crossing the route boundary unannotated is
		// a public sink; returning tainted data is E_TAINT.
		if ret.Unknown && fs.Kind == "route" && got.IsTainted() {
			srcLine, srcCol := c.taintSource(scope, body.Result)
			e := belayerr.TaintedFlow(site.Line, site.Col, got.String(), "a declared clean return type", srcLine, srcCol)
			e.Hints = append(e.Hints,
				"a route that returns a value must declare its return type",
				"a tainted value must not cross the route boundary as clean",
				"sanitize it first (`Tainted<T>` -> `Validated<T>`)")
			c.add(e)
		}
		// pass-13: the route return is a JSON surface, so a composite that
		// only carries a Secret (a record with a Secret-typed field, an enum
		// with a Secret payload, a Reply whose error enum carries a Secret)
		// is a leak even though the wrapper is not the head. The IsSecret
		// case is left to checkFlowAt's FlowLeak arm below — skipping it here
		// avoids double-reporting the same leak.
		if fs.Kind == "route" && !got.IsSecret() {
			if desc, ok := c.secretCarrier(got); ok {
				e := belayerr.SecretLeak(site.Line, site.Col, got.String(), "return position of `"+fs.Name+"`")
				if desc != "" {
					e.Hints = append(e.Hints, "the secret rides in "+desc)
				}
				c.add(e)
			}
		}
		c.checkFlowAt(scope, body.Result, got, ret, site.Line, site.Col, "return position of `"+fs.Name+"`")
		return
	}
	// M31: a body with no result is Unit-bodied (an empty body, or one that
	// ends in effects). The declared return type must accept Unit, or the
	// program is check-green/run-red: the contract says `Int`, the runtime
	// returns Unit. Closing this was prompted by the Unit-body relaxation.
	if !ret.Unknown && ret.Text != "Unit" {
		e := belayerr.TypeMismatch(site.Line, site.Col, "Unit", ret.String(), site.Line, site.Col)
		e.Hints = append([]string{
			"this body produces no value: it yields Unit",
			"end with an expression producing `" + ret.String() + "`",
			"or declare the return type `Unit`",
		}, e.Hints...)
		c.add(e)
	}
}

// checkBodyStmts checks one statement list into scope. A `let` defines a
// binding in the current scope; a bare call is checked for its effect with its
// value discarded; an `if` statement checks its condition and both branches,
// discarding any branch values.
func (c *checker) checkBodyStmts(fs *FunctionSummary, scope *Scope, stmts []syntax.Stmt) {
	for _, st := range stmts {
		switch st.Kind {
		case syntax.StmtLet:
			expected := UnknownType()
			where := "let binding `" + st.Name + "`"
			if st.Ann != nil {
				expected = c.typeFromSyntax(st.Ann)
				where = "let binding `" + st.Name + "`, annotated `" + expected.String() + "`"
			}
			got := c.checkExpr(fs, scope, st.Value, expected, where)

			typ := got
			if st.Ann != nil {
				// The annotation wins for the binding's type even when it is
				// wrong, so one mismatch does not cascade into later uses.
				typ = expected
				c.checkFlowAt(scope, st.Value, got, expected, st.AnnLine, st.AnnCol, where)
			}
			// M-arc②: an `arena.new` binding registers its region; any other
			// initializer inherits the region tag of its source (a copy or a
			// region-tagged symbol). A plain constructor is GC (copy-out).
			// An alias of an Arena handle (`a2 = a`) records ArenaRef so an
			// Arena verb through the alias resolves to the same region (P7-003).
			region := ""
			arenaRef := ""
			if quota, _, isNew := c.arenaNewCall(scope, st.Value); isNew {
				c.registerRegion(st.Name, quota, st.Line, st.Col)
			} else if ref := c.arenaAliasKey(scope, st.Value); ref != "" {
				arenaRef = ref
			} else {
				region = c.regionOfExpr(scope, st.Value)
			}
			scope.Define(Symbol{Name: st.Name, Type: typ, Kind: SymLocal, Line: st.Line, Col: st.Col, Value: st.Value, Region: region, ArenaRef: arenaRef})
		case syntax.StmtExpr:
			// A bare call used for its effect: the value is discarded, so
			// any type is acceptable.
			c.checkExpr(fs, scope, st.Value, UnknownType(), "discarded expression")
		case syntax.StmtIf:
			if st.If != nil {
				c.checkIf(fs, scope, st.If)
			}
		case syntax.StmtWhen:
			if st.When != nil {
				c.checkWhenStatement(fs, scope, st.When)
			}
		case syntax.StmtDispatch:
			if st.Dispatch != nil {
				c.checkDispatch(fs, scope, st.Dispatch)
			}
		case syntax.StmtFor:
			if st.For != nil {
				c.checkFor(fs, scope, st.For)
			}
		}
	}
}

// checkFor checks one loop statement (IT-1). The collection form iterates a
// finite List or Map exactly once, in declared order, binding the element (or
// key and value) in a child scope. The body is checked once with the binder at
// its element type, so it is correct for every element — universal
// quantification by construction, not a test on one. The body is effect-only:
// its value must be Unit.
//
// The counted form's `at_most(N)` is its bound (IT-2): the checker rejects a
// missing bound with E_LOOP_UNBOUNDED and records the derived `n <= N` claim on
// the function summary; the interpreter and C backend enforce it fail-closed.
// Its range types as Int and the index binds as Int.
func (c *checker) checkFor(fs *FunctionSummary, scope *Scope, x *syntax.ForStmt) {
	child := NewScope(scope)
	switch x.Kind {
	case syntax.ForCounted:
		if x.Var2 != "" {
			c.add(withHints(belayerr.TypeMismatch(x.Line, x.Col,
				"two binders", "one index variable", x.Line, x.Col),
				"a counted loop binds one index: `for i in 0..n at_most(N) { ... }`",
				"a Map loop is the collection form: `for k, v in m { ... }`"))
		}
		if x.Lo != nil {
			loT := c.checkExpr(fs, scope, x.Lo, IntType(), "lower bound of the counted loop")
			c.expectType(scope, "range", x.Lo, loT, IntType(),
				"a counted loop's range bounds are Int")
		}
		if x.Hi != nil {
			hiT := c.checkExpr(fs, scope, x.Hi, IntType(), "upper bound of the counted loop")
			c.expectType(scope, "range", x.Hi, hiT, IntType(),
				"a counted loop's range bounds are Int")
		}
		if x.Bound != nil {
			bT := c.checkExpr(fs, scope, x.Bound, IntType(), "`at_most` bound of the counted loop")
			c.expectType(scope, "at_most", x.Bound, bT, IntType(),
				"the `at_most` bound is an Int trip-count cap")
		}
		// IT-2: the bound is the loop's fuel. At_most is one word in two
		// positions (Q11): the header bound is structural, and it emits the
		// same `n <= N` inequality the policy `at_most` states. A header with
		// no bound is the omission the arc exists to catch, so it is a hard
		// check error, never an advisory.
		if x.Bound == nil {
			c.add(belayerr.LoopUnbounded(x.Line, x.Col))
		} else if x.Lo != nil && x.Hi != nil {
			c.recordLoopBound(fs, scope, x)
		}
		child.Define(Symbol{Name: x.Var, Type: IntType(), Kind: SymLocal, Line: x.Line, Col: x.Col})
	case syntax.ForCollection:
		srcT := c.checkExpr(fs, scope, x.Source, UnknownType(), "source of the loop")
		// M-arc④: iterating a region container hands out region-owned elements.
		// The binder inherits the container's flow tag, so escaping an element
		// is refused exactly as escaping the container itself is.
		srcRegion := c.regionOfExpr(scope, x.Source)
		switch {
		case srcT.Unknown:
			// An opaque source cannot be classified; bind the element as
			// Unknown so the body still type-checks, exactly as a
			// capability result does elsewhere.
			child.Define(Symbol{Name: x.Var, Type: UnknownType(), Kind: SymLocal, Line: x.Line, Col: x.Col, Region: srcRegion})
			if x.Var2 != "" {
				child.Define(Symbol{Name: x.Var2, Type: UnknownType(), Kind: SymLocal, Line: x.Line, Col: x.Col, Region: srcRegion})
			}
		case srcT.IsList():
			elem, _ := srcT.ListElem()
			if x.Var2 != "" {
				c.add(withHints(belayerr.TypeMismatch(x.Line, x.Col,
					"two binders", "one element variable", x.Line, x.Col),
					"a List loop binds one element: `for x in xs { ... }`",
					"a Map loop is the two-binder form: `for k, v in m { ... }`"))
			}
			child.Define(Symbol{Name: x.Var, Type: elem, Kind: SymLocal, Line: x.Line, Col: x.Col, Region: srcRegion})
		case srcT.IsMap():
			if x.Var2 == "" {
				c.add(withHints(belayerr.TypeMismatch(x.Line, x.Col,
					"one binder", "two binders (`k, v`)", x.Line, x.Col),
					"a Map loop binds both key and value: `for k, v in m { ... }`",
					"a List loop binds one element: `for x in xs { ... }`"))
				child.Define(Symbol{Name: x.Var, Type: UnknownType(), Kind: SymLocal, Line: x.Line, Col: x.Col, Region: srcRegion})
			} else {
				k, v, _ := srcT.MapKeyVal()
				child.Define(Symbol{Name: x.Var, Type: k, Kind: SymLocal, Line: x.Line, Col: x.Col, Region: srcRegion})
				child.Define(Symbol{Name: x.Var2, Type: v, Kind: SymLocal, Line: x.Line, Col: x.Col, Region: srcRegion})
			}
		default:
			line, col := exprPos(x.Source)
			c.add(belayerr.IterNotCollection(line, col, srcT.String()))
			child.Define(Symbol{Name: x.Var, Type: UnknownType(), Kind: SymLocal, Line: x.Line, Col: x.Col, Region: srcRegion})
			if x.Var2 != "" {
				child.Define(Symbol{Name: x.Var2, Type: UnknownType(), Kind: SymLocal, Line: x.Line, Col: x.Col, Region: srcRegion})
			}
		}
	default:
		line, col := exprPos(x.Source)
		c.add(belayerr.IterNotCollection(line, col, ""))
		child.Define(Symbol{Name: x.Var, Type: UnknownType(), Kind: SymLocal, Line: x.Line, Col: x.Col})
	}

	// The body is a block checked once in the child scope. A loop is
	// effect-only, so the body must produce Unit; a value is a shape error
	// with the two accumulation escapes named.
	bodyT := c.checkBranchInAs(fs, child, x.Body, "loop body", UnitType())
	if !bodyT.IsUnknown() && bodyT.Text != "Unit" {
		line, col := x.Line, x.Col
		if x.Body != nil && x.Body.HasResult {
			if l, cc := exprPos(x.Body.Result); l > 0 {
				line, col = l, cc
			}
		}
		c.add(withHints(belayerr.TypeMismatch(line, col,
			bodyT.String(), "Unit", x.Line, x.Col),
			"a loop body is effect-only: every statement produces Unit",
			"bind a value with `let`, or build a list with a comprehension: `[f(x) for x in xs]`",
			"accumulation is the aggregation family, not a loop variable"))
	}
}

// recordLoopBound derives and records one counted loop's bound claim (IT-2).
// The claim is the structural inequality `trips <= N`, rendered in the same
// `at_most` vocabulary as the policy form: the header bound IS a contract
// clause, just one the checker writes for the agent (Q11, P1). The z3-free
// interval prover decides it when the range and cap are literal or bounded;
// anything it cannot decide is an honest UNKNOWN, never a synthetic pass. The
// runtime guard is what enforces the claim at the run/build doors.
func (c *checker) recordLoopBound(fs *FunctionSummary, scope *Scope, x *syntax.ForStmt) {
	trips := loopTripsText(x)
	claim := "ensures at_most(" + syntax.RenderBodyExpr(x.Bound) + ", " + trips + ")"

	p := newClaimant(c, scope)
	// The trip count is `hi - lo`; the cap is the authored bound. The same
	// `<=` relation the policy `at_most` uses decides both.
	diff := markArith(p.linBody(x.Hi).sub(p.linBody(x.Lo)))
	status := ClaimUnproven
	reason := "the trip count is symbolic and not decided by the z3-free interval prover; the runtime guard enforces it"
	if p.env.evalCompare("<=", diff, p.linBody(x.Bound)) == claimTrue {
		status = ClaimProven
		reason = ""
	}

	line, col := x.BoundLine, x.BoundCol
	if line <= 0 {
		line, col = x.Line, x.Col
	}
	c.contractClaims = append(c.contractClaims, ContractClaim{
		Function: fs.Name,
		Claim:    claim,
		Line:     line,
		Col:      col,
		Status:   status,
		Reason:   reason,
	})
	fs.LoopBounds = append(fs.LoopBounds, LoopBound{
		Var:    x.Var,
		Claim:  claim,
		Status: status,
		Reason: reason,
		Line:   line,
		Col:    col,
	})
}

// loopTripsText renders the loop's trip-count expression for the derived claim.
// `0..n` is simply `n`; any other lower bound renders as `(hi - lo)`, the
// half-open trip count. `hi < lo` is zero trips at run time; the inequality
// `hi - lo <= N` still holds for every non-negative cap, so the claim stays
// sound.
func loopTripsText(x *syntax.ForStmt) string {
	hi := syntax.RenderBodyExpr(x.Hi)
	if lit, ok := x.Lo.(*syntax.LitBodyExpr); ok && lit.Kind == syntax.LitInt && lit.Text == "0" {
		return hi
	}
	return "(" + hi + " - " + syntax.RenderBodyExpr(x.Lo) + ")"
}

// withHints appends hints to a diagnostic, returning it for a one-expression
// add. It never mutates a shared diagnostic.
func withHints(e *belayerr.Err, hints ...string) *belayerr.Err {
	e.Hints = append(e.Hints, hints...)
	return e
}

// checkBranch checks one branch body in a child scope and returns the branch
// value's type. A branch that ends without an expression has the Unit type, so
// `if c { 1 } else { }` is a real mismatch rather than a silent success.
func (c *checker) checkBranch(fs *FunctionSummary, scope *Scope, body *syntax.Body, where string) Type {
	return c.checkBranchIn(fs, NewScope(scope), body, where)
}

// checkBranchIn checks a branch body in exactly the scope supplied. Enum
// dispatch uses it to bind a payload variable in the case scope.
func (c *checker) checkBranchIn(fs *FunctionSummary, scope *Scope, body *syntax.Body, where string) Type {
	return c.checkBranchInAs(fs, scope, body, where, UnknownType())
}

// checkBranchInAs checks a branch body in exactly the scope supplied, with an
// expected type that directs expected-type values (M31 value-mode dispatch).
func (c *checker) checkBranchInAs(fs *FunctionSummary, scope *Scope, body *syntax.Body, where string, expected Type) Type {
	c.checkBodyStmts(fs, scope, body.Stmts)
	if body.HasResult {
		return c.checkExpr(fs, scope, body.Result, expected, where)
	}
	return UnitType()
}

// checkBranchAs checks a branch body in a child scope with an expected type,
// so expected-type-directed values (a collection literal, a parameterized enum
// construction such as `Result.ok(x)`) read their type from the surrounding
// return or binding. The branch's own inferred type is still returned.
func (c *checker) checkBranchAs(fs *FunctionSummary, scope *Scope, body *syntax.Body, where string, expected Type) Type {
	child := NewScope(scope)
	c.checkBodyStmts(fs, child, body.Stmts)
	if body.HasResult {
		return c.checkExpr(fs, child, body.Result, expected, where)
	}
	return UnitType()
}

// checkIf checks an if condition and its branches. In value position (approved
// by the parser only when an `else` is present) the branch types must unify;
// a concrete mismatch is E_TYPE naming both branch types. A statement-position
// if checks the same way and discards its value.
func (c *checker) checkIf(fs *FunctionSummary, scope *Scope, x *syntax.IfExpr) Type {
	cond := c.checkExpr(fs, scope, x.Cond, BoolType(), "condition of `if`")
	if !Unify(cond, BoolType()) {
		line, col := exprPos(x.Cond)
		c.add(operatorTypeError(line, col, cond, "Bool", "`if` conditions are Bool comparisons"))
	}

	// M-arc②: region liveness is per program point and joins fail-closed. A
	// value is dead after the `if` if ANY path freed it.
	pre := c.snapshotRegions()
	thenT := c.checkBranch(fs, scope, x.Then, "then branch of `if`")
	afterThen := c.snapshotRegions()
	if x.Else == nil {
		// Statement position: no value is produced, but a free in the then
		// branch must not be presumed not to have happened.
		c.mergeRegions(pre, afterThen)
		return UnitType()
	}
	c.restoreRegions(pre)
	elseT := c.checkBranch(fs, scope, x.Else, "else branch of `if`")
	c.mergeRegions(afterThen, c.snapshotRegions())
	if joined, ok := joinIfBranches(thenT, elseT); ok {
		return joined
	}
	elseLine, elseCol := branchPos(x.Else, x.Line, x.Col)
	thenLine, thenCol := branchPos(x.Then, x.Line, x.Col)
	e := belayerr.TypeMismatch(elseLine, elseCol, elseT.String(), thenT.String(), thenLine, thenCol)
	e.Hints = append(e.Hints, "an `if` expression's branches must produce the same type")
	c.add(e)
	return UnknownType()
}

// checkWhenStatement checks a statement-position when: the condition must be a
// Bool citation and each branch is checked for its contents, but branch values
// are discarded (there is no result join in statement position).
func (c *checker) checkWhenStatement(fs *FunctionSummary, scope *Scope, x *syntax.WhenExpr) {
	cond := c.checkCondition(scope, x.Cond, x.CondLine, x.CondCol)
	if !Unify(cond, BoolType()) {
		c.add(operatorTypeError(x.CondLine, x.CondCol, cond, "Bool",
			"`when` conditions are Bool citations: a Bool verb or a Bool symbol"))
	}
	// M-arc②: region liveness joins fail-closed across `when` arms exactly as
	// it does across `if`: a region is dead after the join if ANY arm freed it.
	pre := c.snapshotRegions()
	c.pushAssume(x.Cond, x.CondLine, x.CondCol, false)
	c.checkBranch(fs, scope, x.Then, "when branch")
	c.popAssume()
	afterThen := c.snapshotRegions()
	if x.Else == nil {
		c.mergeRegions(pre, afterThen)
		return
	}
	c.restoreRegions(pre)
	c.pushAssume(x.Cond, x.CondLine, x.CondCol, true)
	c.checkBranch(fs, scope, x.Else, "else branch of `when`")
	c.popAssume()
	c.mergeRegions(afterThen, c.snapshotRegions())
}

// checkWhen checks a `when` condition citation and its branches. The condition
// must be Bool: either a Bool-typed symbol citation or a Bool verb instance.
// A verb that is not in the Base table is a legal but opaque Bool citation, so
// the checker never rejects a project verb merely because it cannot see its
// definition. The branch assumption itself is a VC concern; this pass only
// types the citation and the branches.
func (c *checker) checkWhen(fs *FunctionSummary, scope *Scope, x *syntax.WhenExpr, expected Type) Type {
	cond := c.checkCondition(scope, x.Cond, x.CondLine, x.CondCol)
	if !Unify(cond, BoolType()) {
		c.add(operatorTypeError(x.CondLine, x.CondCol, cond, "Bool",
			"`when` conditions are Bool citations: a Bool verb or a Bool symbol"))
	}

	c.pushAssume(x.Cond, x.CondLine, x.CondCol, false)
	pre := c.snapshotRegions()
	thenT := c.checkBranchAs(fs, scope, x.Then, "when branch", expected)
	afterThen := c.snapshotRegions()
	c.popAssume()
	if x.Else == nil {
		// A value-position `when` without an `else` produces Unit; the
		// region join still must not presume a then-arm free did not happen.
		c.mergeRegions(pre, afterThen)
		return UnitType()
	}
	c.restoreRegions(pre)
	c.pushAssume(x.Cond, x.CondLine, x.CondCol, true)
	elseT := c.checkBranchAs(fs, scope, x.Else, "else branch of `when`", expected)
	c.popAssume()
	// Fail-closed join: a region freed in either arm is dead after the join
	// (P7-004/P7-005). This mirrors checkIf exactly.
	c.mergeRegions(afterThen, c.snapshotRegions())

	if joined, ok := joinIfBranches(thenT, elseT); ok {
		return joined
	}
	elseLine, elseCol := branchPos(x.Else, x.Line, x.Col)
	thenLine, thenCol := branchPos(x.Then, x.Line, x.Col)
	e := belayerr.TypeMismatch(elseLine, elseCol, elseT.String(), thenT.String(), thenLine, thenCol)
	e.Hints = append(e.Hints, "a `when` expression's branches must produce the same type")
	c.add(e)
	return UnknownType()
}

// checkCondition types a condition citation and returns its type. A bare symbol
// citation resolves like any body symbol (so a Bool parameter or Bool let is
// legal). A verb citation is Bool; Base verbs additionally check arity and
// argument sorts. A declared or core verb stays opaque Bool, while a word that
// matches no candidate (Base verbs, the core vocabulary, the smt. pack,
// interfaces and their methods, declared composites, partition verbs) is an
// E_UNMATCHED_WORD typo (M23), not a silently opaque condition.
func (c *checker) checkCondition(scope *Scope, v syntax.VerbInstance, line, col int) Type {
	// The has-guard citation (record-surface arc I4, design-record-surface
	// §3.5): `row.has(.field)` is a Bool guard predicate on a Row receiver.
	// The caller's pushAssume records it in the branch assumption stack; the
	// obligation is discharged in fieldAccessType. Non-`has` citations keep
	// the ordinary paths untouched.
	if t, handled := c.checkHasCitation(scope, v, line, col); handled {
		return t
	}
	if !v.HasArgs {
		if c.knownCitation(v.Name) {
			return BoolType()
		}
		return c.checkSym(scope, &syntax.SymExpr{Name: v.Name, Line: line, Col: col}, UnknownType())
	}
	c.checkNamedArgs(v, line, col)
	if base, ok := syntax.LookupBaseConditionVerb(v.Name); ok {
		if len(v.Args) != len(base.Args) {
			e := belayerr.TypeMismatch(line, col,
				fmt.Sprintf("%d argument(s)", len(v.Args)),
				fmt.Sprintf("%d argument(s)", len(base.Args)), line, col)
			e.Hints = append(e.Hints, "`"+v.Name+"` is a Base condition verb with fixed arity")
			c.add(e)
			return BoolType()
		}
		for i, a := range v.Args {
			got, ok := c.conditionArgType(scope, a, line, col)
			if !ok || got.Unknown {
				continue
			}
			var want Type
			switch base.Args[i] {
			case syntax.CondInt:
				want = IntType()
			case syntax.CondString:
				want = Type{Text: "String"}
			default:
				continue
			}
			if !Unify(got, want) {
				c.add(operatorTypeError(line, col, got, want.String(),
					fmt.Sprintf("`%s` argument %d expects `%s`", v.Name, i+1, want.String())))
			}
		}
		return BoolType()
	}
	if !c.knownCitation(v.Name) {
		c.add(belayerr.UnmatchedWord(line, col, v.Name, c.citationVocab))
	}
	// M26: a project composite verb (`verb X: ensures ...`) is a proof-only
	// declaration with no runtime definition. Citing it in a `when` or dispatch
	// condition is check-green/run-red today (Haiku #3/#4), so reject it at
	// the local, cheap check gate instead.
	if _, isComposite := c.verbParams[v.Name]; isComposite {
		c.add(belayerr.UnexecutableCondition(line, col, v.Name))
	}
	// A project, core, or interface-method verb: resolve symbol arguments so
	// typos surface, but keep the result Bool and its meaning opaque.
	for _, a := range v.Args {
		if a.Kind == syntax.ArgSym {
			c.checkSym(scope, &syntax.SymExpr{Name: a.Value, Line: line, Col: col}, UnknownType())
		}
	}
	return BoolType()
}

// conditionArgType infers the type of one condition-verb argument. Condition
// arguments are citations (symbols, atoms, literals), so inference is direct.
func (c *checker) conditionArgType(scope *Scope, a syntax.Arg, line, col int) (Type, bool) {
	switch a.Kind {
	case syntax.ArgSym:
		return c.checkSym(scope, &syntax.SymExpr{Name: a.Value, Line: line, Col: col}, UnknownType()), true
	case syntax.ArgAtom:
		return Type{Text: "Atom"}, true
	case syntax.ArgLiteral:
		if a.Lit == syntax.LitString {
			return Type{Text: "String"}, true
		}
		return IntType(), true
	}
	return UnknownType(), false
}

// joinIfBranches joins the types of an if expression's two branches. It is
// Unify plus one taint-aware rule: when one branch is Tainted and the other is
// its clean payload, the result is Tainted, because the value chosen at runtime
// may be tainted. Taint never disappears through a branch join.
func joinIfBranches(thenT, elseT Type) (Type, bool) {
	if thenT.Unknown && elseT.Unknown {
		return UnknownType(), true
	}
	if thenT.Unknown {
		return elseT, true
	}
	if elseT.Unknown {
		return thenT, true
	}
	if thenT.Text == elseT.Text {
		return thenT, true
	}
	if Unify(thenT, elseT) && Unify(elseT, thenT) {
		return thenT, true
	}
	if joined, ok := joinTaint(thenT, elseT); ok {
		return joined, true
	}
	return UnknownType(), false
}

// joinTaint returns the tainted join of two branches when their payloads
// agree. A tainted branch taints the result; two tainted branches require
// compatible payloads in both directions.
func joinTaint(a, b Type) (Type, bool) {
	if a.IsTainted() && b.IsTainted() {
		ai, _ := a.TaintInner()
		bi, _ := b.TaintInner()
		if CleanFlow(ai, bi) == FlowOK && CleanFlow(bi, ai) == FlowOK {
			return a, true
		}
		return Type{}, false
	}
	if a.IsTainted() {
		if ai, ok := a.TaintInner(); ok && CleanFlow(b, ai) == FlowOK {
			return a, true
		}
	}
	if b.IsTainted() {
		if bi, ok := b.TaintInner(); ok && CleanFlow(a, bi) == FlowOK {
			return b, true
		}
	}
	return Type{}, false
}

// branchPos returns the position of a branch's value expression, falling back
// to the `if` keyword when the branch has no expression.
func branchPos(b *syntax.Body, line, col int) (int, int) {
	if b != nil && b.HasResult {
		return exprPos(b.Result)
	}
	return line, col
}

// operatorTypeError builds an E_TYPE diagnostic for a mistyped operator
// operand or condition, naming the expected type and the operator's rule.
func operatorTypeError(line, col int, got Type, want, rule string) *belayerr.Err {
	e := belayerr.TypeMismatch(line, col, got.String(), want, line, col)
	e.Hints = append(e.Hints, rule)
	return e
}

// checkBin types an infix operator application:
//
//   - - *               Int × Int -> Int
//     ++                  String × String -> String
//     < <=                Int × Int -> Bool
//     == !=               a × a     -> Bool (operands must unify)
//     and or implies      Bool × Bool -> Bool
func (c *checker) checkBin(fs *FunctionSummary, scope *Scope, x *syntax.BinExpr) Type {
	lt := c.checkExpr(fs, scope, x.Left, UnknownType(), "left operand of `"+x.Op+"`")
	rt := c.checkExpr(fs, scope, x.Right, UnknownType(), "right operand of `"+x.Op+"`")

	// NT-2: Interval arithmetic is componentwise over same-scale endpoints.
	// `+`/`-` are exact; `*` composes scales (the four products' min/max);
	// `/` keeps the left scale and is refused at runtime when the divisor
	// straddles zero. Structural `==`/`!=` compare both endpoints. Mixing
	// scales, or Interval with a non-Interval, is E_TYPE.
	ils, ilok := intervalScale(lt)
	irs, irok := intervalScale(rt)
	if ilok || irok {
		badInterval := func() {
			line, col := exprPos(x.Right)
			e := belayerr.TypeMismatch(line, col, rt.String(), lt.String(), x.Line, x.Col)
			e.Hints = append(e.Hints,
				"Interval arithmetic requires same-scale Interval operands",
				"an Interval's endpoints share one scale; build one with `interval(lo, hi)`")
			c.add(e)
		}
		switch x.Op {
		case "+", "-", "/":
			if ilok && irok && ils == irs {
				return lt
			}
			badInterval()
			return UnknownType()
		case "*":
			if ilok && irok && ils == irs {
				return Type{Text: fmt.Sprintf("Interval<%d>", ils+irs)}
			}
			badInterval()
			return UnknownType()
		case "==", "!=":
			if ilok && irok && ils == irs {
				return BoolType()
			}
			badInterval()
			return UnknownType()
		default:
			badInterval()
			return UnknownType()
		}
	}

	// NT-1: Decimal arithmetic is scale-directed. Same-scale +/- and same-scale
	// comparisons are Int comparisons on the scaled value; * composes scales;
	// division keeps the left scale under the declared policy. Mixing scales
	// (or Decimal with Int) is E_TYPE naming the explicit conversion.
	ls, lok := decimalScale(lt)
	rs, rok := decimalScale(rt)
	if lok || rok {
		badMix := func() {
			line, col := exprPos(x.Right)
			e := belayerr.TypeMismatch(line, col, rt.String(), lt.String(), x.Line, x.Col)
			e.Hints = append(e.Hints,
				"Decimal arithmetic requires the same scale (or a named conversion)",
				"convert explicitly with `d.to_scale(n)`; there is no implicit widening")
			c.add(e)
		}
		switch x.Op {
		case "+", "-":
			if lok && rok && ls == rs {
				return lt
			}
			badMix()
			return UnknownType()
		case "*":
			if lok && rok {
				return Type{Text: fmt.Sprintf("Decimal<%d>", ls+rs)}
			}
			badMix()
			return UnknownType()
		case "/":
			if lok && rok {
				return lt
			}
			badMix()
			return UnknownType()
		case "%":
			badMix()
			return UnknownType()
		case "<", "<=", "==", "!=":
			if lok && rok && ls == rs {
				return BoolType()
			}
			badMix()
			return UnknownType()
		}
	}

	switch x.Op {
	case "+", "-", "*", "/", "%":
		rule := "arithmetic `" + x.Op + "` is defined over Int"
		if x.Op == "/" || x.Op == "%" {
			rule += "; `/` and `%` truncate toward zero (Go semantics), and a zero divisor is a runtime error"
		}
		if x.Op == "+" && (isStringType(lt) || isStringType(rt)) {
			// `+` stays Int-only. Point at the deliberate spelling rather
			// than letting an agent guess at a coercion (M10).
			rule += "; use `++` for string concatenation"
		}
		c.expectType(scope, x.Op, x.Left, lt, IntType(), rule)
		c.expectType(scope, x.Op, x.Right, rt, IntType(), rule)
		return IntType()
	case "++":
		rule := "`++` concatenates String values; use `+` for Int arithmetic"
		c.expectType(scope, x.Op, x.Left, lt, StringType(), rule)
		c.expectType(scope, x.Op, x.Right, rt, StringType(), rule)
		return StringType()
	case "<", "<=":
		// M20: ordering is defined over Int and, by byte order, over String.
		// A String is a UTF-8 byte sequence (session-44 decision 4), so
		// `a < b` is a lexicographic comparison of the encoded bytes — the
		// same semantics the Base `impl Ordered for String` states.
		if isStringType(lt) && isStringType(rt) {
			return BoolType()
		}
		// A generic type parameter bounded by Ordered uses the bound's
		// `less`: `<` on an Ordered T means the impl's less. Both operands
		// must be the SAME parameter; comparing T with another U is a type
		// error even when both are ordered.
		if lt.Param != nil && rt.Param != nil && lt.Param.Name == rt.Param.Name && lt.HasBound("Ordered") {
			return BoolType()
		}
		rule := "ordering `" + x.Op + "` is defined over Int or String (byte order)"
		if lt.Param != nil || rt.Param != nil {
			rule = "ordering `" + x.Op + "` on a type parameter needs the bound `Ordered` and two values of the same parameter"
		}
		c.expectType(scope, x.Op, x.Left, lt, IntType(), rule)
		c.expectType(scope, x.Op, x.Right, rt, IntType(), rule)
		return BoolType()
	case "==", "!=":
		// Comparison is not a sink: a tainted value may be compared with its
		// clean payload without decontaminating it.
		if !Comparable(lt, rt) {
			line, col := exprPos(x.Right)
			wantLine, wantCol := exprPos(x.Left)
			e := belayerr.TypeMismatch(line, col, rt.String(), lt.String(), wantLine, wantCol)
			e.Hints = append(e.Hints, "`"+x.Op+"` compares two values of the same type")
			c.add(e)
		}
		return BoolType()
	case "and", "or", "implies":
		c.expectType(scope, x.Op, x.Left, lt, BoolType(), "`"+x.Op+"` combines Bool conditions")
		c.expectType(scope, x.Op, x.Right, rt, BoolType(), "`"+x.Op+"` combines Bool conditions")
		return BoolType()
	}
	// The parser only produces pinned operators; an unknown op is not a
	// body expression the checker can assign a type to.
	return UnknownType()
}

// isStringType reports whether t is exactly the built-in String type. A
// `Tainted<String>` is not a String: taint keeps its wrapper property, so a
// tainted value never silently resolves built-in receiver methods.
func isStringType(t Type) bool {
	return !t.Unknown && t.Text == builtins.String
}

// decimalScale extracts `Decimal<n>`'s type-level scale (NT-1).
func decimalScale(t Type) (int, bool) {
	if t.Unknown || typeHead(t.Text) != "Decimal" {
		return 0, false
	}
	args := t.TypeArgs()
	if len(args) != 1 {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(args[0]))
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// intervalScale extracts `Interval<n>`'s type-level scale (NT-2).
func intervalScale(t Type) (int, bool) {
	if t.Unknown || typeHead(t.Text) != "Interval" {
		return 0, false
	}
	args := t.TypeArgs()
	if len(args) != 1 {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(args[0]))
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// decimalLiteralScale infers the smallest fitting scale from a `1.25` literal.
func decimalLiteralScale(text string) int {
	if i := strings.IndexByte(text, '.'); i >= 0 {
		return len(text) - i - 1
	}
	return 0
}

// checkInterp types an interpolated literal (M17b). It is checked as the `++`
// concat chain it denotes, so the result is String and every part must have a
// canonical text form (see displayable). Interpolation is a SINK: a
// `Tainted<T>` part is E_TAINT, because splicing an untrusted value into a
// string is exactly the injection path taint tracking exists to close. A
// `Validated<T>` part is clean and is checked through to its payload.
func (c *checker) checkInterp(fs *FunctionSummary, scope *Scope, x *syntax.InterpStringExpr) Type {
	for _, seg := range x.Segs {
		if seg.Expr == nil {
			continue
		}
		t := c.checkExpr(fs, scope, seg.Expr, UnknownType(), "interpolation segment")
		line, col := exprPos(seg.Expr)
		// SE-1: interpolation renders its part verbatim, so a Secret spliced
		// into a string is exactly the leak the anti-oracle refuses. The check
		// sits above the taint arms, which a Secret does not trip on its own
		// (the wrapper carries no `taint` field).
		if t.IsSecret() {
			c.add(belayerr.SecretLeak(line, col, t.String(), "interpolation"))
			continue
		}
		// pass-13: a composite that only carries a Secret (a record with a
		// Secret-typed field, an enum with a Secret payload,
		// `List<Secret<String>>`) trips neither IsSecret (the wrapper is not
		// the head) nor taintCarrier (the wrapper carries no `taint` field),
		// so interpolation would render it verbatim. The walk closes that
		// composite leak path at the same seam.
		if desc, ok := c.secretCarrier(t); ok {
			e := belayerr.SecretLeak(line, col, t.String(), "interpolation")
			if desc != "" {
				e.Hints = append(e.Hints, "the secret rides in "+desc)
			}
			c.add(e)
			continue
		}
		if t.IsTainted() {
			srcLine, srcCol := c.taintSource(scope, seg.Expr)
			e := belayerr.TaintedFlow(line, col, t.String(), builtins.String, srcLine, srcCol)
			e.Hints = append(e.Hints,
				"interpolation is a sink: a tainted value spliced into a string is the injection path",
				"sanitize it first, then interpolate the clean value")
			c.add(e)
			continue
		}
		if field, ok := c.taintCarrier(t); ok {
			// M22: a declared record with a `taint` field (or a type with a
			// nested Tainted payload) renders that tainted value to text. The
			// rendered string inherits the taint, so interpolation is the sink.
			srcLine, srcCol := c.taintSource(scope, seg.Expr)
			e := belayerr.TaintedFlow(line, col, t.String(), builtins.String, srcLine, srcCol)
			e.Hints = append(e.Hints,
				"interpolation is a sink: this value carries tainted data and would splice it into a string")
			if field != "" {
				e.Hints = append(e.Hints,
					"field `"+field+"` is declared `taint`: sanitize it before rendering the record")
			}
			c.add(e)
			continue
		}
		if c.displayable(t) {
			continue
		}
		e := belayerr.TypeMismatch(line, col, t.String(), "a displayable value", line, col)
		e.Hints = append(e.Hints,
			"interpolated values render as text: Int, String, Atom, Bool, a declared record, or a declared enum",
			"collections and capabilities have no canonical text form in a string",
			"convert explicitly first (`n.to_str()`), or build the string with `++`")
		c.add(e)
	}
	return StringType()
}

// displayable reports whether a value of type t has a canonical text form for
// interpolation. The set is the runtime's Render domain plus the declared
// aggregates: Int, String, Atom, Bool, and any declared record or enum (Base
// enums included). Unknown stays allowed — the checker makes no claim it cannot
// refute, and the render path is total at run time. A Validated<T> is checked
// through to its payload; a Tainted<T> is handled by the caller (E_TAINT).
func (c *checker) displayable(t Type) bool {
	if t.Unknown {
		return true
	}
	if inner, ok := t.ValidatedInner(); ok {
		return c.displayable(inner)
	}
	switch t.Text {
	case builtins.String, builtins.Int, builtins.Bool, "Atom":
		return true
	case "Unit":
		return false
	}
	if t.IsList() || t.IsMap() || c.auth.IsAuthority(t) {
		return false
	}
	head := t.Text
	if i := strings.IndexAny(head, "<(["); i >= 0 {
		head = strings.TrimSpace(head[:i])
	}
	_, declared := c.types[head]
	return declared
}

// taintCarrier reports whether t renders tainted data even though it is not
// itself a `Tainted<...>`: a declared record carrying a `taint` field (or a
// field whose type is itself tainted, recursively), or a type with a nested
// `Tainted<...>` argument. The returned name is the field that carries the
// taint, when known. Interpolation is a sink, so such a value is E_TAINT
// (M22, the record-interpolation bypass).
func (c *checker) taintCarrier(t Type) (string, bool) {
	if t.Unknown {
		return "", false
	}
	if strings.Contains(t.Text, taintHead+"<") {
		return "", true
	}
	td := c.types[typeHead(t.Text)]
	if td == nil {
		return "", false
	}
	return c.typeTaintField(td, make(map[string]bool))
}

// typeTaintField walks a declared type's fields (following nested declared
// records) looking for a `taint` field or a field of tainted type.
func (c *checker) typeTaintField(td *TypeDeclInfo, seen map[string]bool) (string, bool) {
	if td == nil || seen[td.Name] {
		return "", false
	}
	seen[td.Name] = true
	for i := range td.Fields {
		f := &td.Fields[i]
		if f.Taint || strings.Contains(f.Type.Text, taintHead+"<") {
			return f.Name, true
		}
		if inner := c.types[typeHead(f.Type.Text)]; inner != nil {
			if name, ok := c.typeTaintField(inner, seen); ok {
				return name, true
			}
		}
	}
	return "", false
}

// secretCarrier reports whether t renders secret data even though it is not
// itself a `Secret<...>`: a type with a nested `Secret<...>` argument
// (`List<Secret<String>>`), a declared record carrying a Secret-typed field
// (recursively), or a declared enum case whose payload carries a Secret. The
// returned description names the field or case that carries the Secret when
// the walk found one, and "" when the Secret rides in a nested type argument
// (the value's own type text already names it). The rendering sinks consult
// this exactly as they consult taintCarrier, because a composite that only
// carries a Secret trips neither IsSecret (the wrapper is not the head) nor
// taintCarrier (the wrapper carries no `taint` field) — the composite leak
// path pass-13 closed.
func (c *checker) secretCarrier(t Type) (string, bool) {
	if t.Unknown {
		return "", false
	}
	if strings.Contains(t.Text, secretHead+"<") {
		return "", true
	}
	if td := c.types[typeHead(t.Text)]; td != nil {
		if desc, ok := c.typeSecretLeaf(td, make(map[string]bool)); ok {
			return desc, true
		}
	}
	// One TypeArgs() recursion subsumes the List/Map/Set element walks: the
	// canonical argument texts are the element positions (decltypes.go: a
	// union has no arguments, a single application yields its top-level
	// arguments), and the recursion re-enters the containment and declaration
	// walks on each.
	for _, arg := range t.TypeArgs() {
		if desc, ok := c.secretCarrier(Type{Text: arg}); ok {
			return desc, true
		}
	}
	return "", false
}

// typeSecretLeaf walks a declared type's fields and enum case payloads
// (following nested declared records, and through each type argument) looking
// for the first Secret leaf. It mirrors typeTaintField and carries the same
// cycle guard.
func (c *checker) typeSecretLeaf(td *TypeDeclInfo, seen map[string]bool) (string, bool) {
	if td == nil || seen[td.Name] {
		return "", false
	}
	seen[td.Name] = true
	for i := range td.Fields {
		f := &td.Fields[i]
		if f.Type.Unknown {
			continue
		}
		if strings.Contains(f.Type.Text, secretHead+"<") {
			return "field `" + f.Name + "`", true
		}
		if inner := c.types[typeHead(f.Type.Text)]; inner != nil {
			if desc, ok := c.typeSecretLeaf(inner, seen); ok {
				return desc, true
			}
		}
		for _, arg := range f.Type.TypeArgs() {
			if _, ok := c.secretCarrier(Type{Text: arg}); ok {
				return "field `" + f.Name + "`", true
			}
		}
	}
	for i := range td.Cases {
		cs := &td.Cases[i]
		for _, pt := range cs.PayloadTypes {
			if pt.Unknown {
				continue
			}
			if strings.Contains(pt.Text, secretHead+"<") {
				return "case `" + cs.Name + "`", true
			}
			if inner := c.types[typeHead(pt.Text)]; inner != nil {
				if desc, ok := c.typeSecretLeaf(inner, seen); ok {
					return desc, true
				}
			}
			for _, arg := range pt.TypeArgs() {
				if _, ok := c.secretCarrier(Type{Text: arg}); ok {
					return "case `" + cs.Name + "`", true
				}
			}
		}
	}
	return "", false
}

// checkUnary types a prefix operator. v1 has exactly unary `-` over Int.
func (c *checker) checkUnary(fs *FunctionSummary, scope *Scope, x *syntax.UnaryExpr) Type {
	ot := c.checkExpr(fs, scope, x.Operand, IntType(), "operand of unary `"+x.Op+"`")
	c.expectType(scope, x.Op, x.Operand, ot, IntType(), "unary `"+x.Op+"` is defined over Int")
	return IntType()
}

// expectType reports E_TYPE when got is concrete and does not satisfy want, or
// E_TAINT when a tainted operand reaches an operator that expects a plain type.
// Unknown unifies freely: a capability result stays acceptable until stdlib
// signatures exist.
func (c *checker) expectType(scope *Scope, op string, e syntax.BodyExpr, got, want Type, rule string) {
	switch c.flow(got, want) {
	case FlowOK:
		return
	case FlowTainted:
		line, col := exprPos(e)
		srcLine, srcCol := c.taintSource(scope, e)
		err := belayerr.TaintedFlow(line, col, got.String(), want.String(), srcLine, srcCol)
		err.Hints = append(err.Hints, rule)
		c.add(err)
	default:
		line, col := exprPos(e)
		c.add(operatorTypeError(line, col, got, want.String(), rule))
	}
}

// checkFlowAt applies the flow rule at a boundary (return, let annotation, or
// call argument). FlowOK is silent. FlowTainted is E_TAINT naming the tainted
// source and the sink. FlowMismatch keeps the existing E_TYPE shape, using the
// declaration position that supplied the expectation.
func (c *checker) checkFlowAt(scope *Scope, e syntax.BodyExpr, got, want Type, wantLine, wantCol int, where string) bool {
	// M36b R6: a DbScope never widens or escapes. The narrow direction is the
	// explicit `narrow()` method, not assignment.
	if line, col := exprPos(e); c.checkScopeWiden(line, col, got, want, where) {
		return false
	}
	switch c.flow(got, want) {
	case FlowOK:
		return true
	case FlowTainted:
		line, col := exprPos(e)
		srcLine, srcCol := c.taintSource(scope, e)
		err := belayerr.TaintedFlow(line, col, got.String(), want.String(), srcLine, srcCol)
		if where != "" {
			err.Hints = append(err.Hints, "tainted value flows in "+where)
		}
		c.add(err)
		return false
	case FlowLeak:
		// SE-1: a Secret value flowing outside a declared sink is the
		// anti-oracle refusal, not a type mismatch: the message names the
		// Secret wrapper and the sink, and the hints state the repair.
		line, col := exprPos(e)
		err := belayerr.SecretLeak(line, col, got.String(), where)
		c.add(err)
		return false
	default:
		line, col := exprPos(e)
		c.add(belayerr.TypeMismatch(line, col, got.String(), want.String(), wantLine, wantCol))
		return false
	}
}

// taintSource finds where a tainted value entered the body. A symbol reports
// its binding (a parameter's declaration or a `let` statement); a call reports
// the call site, which is where a foreign result crossed the seam. Everything
// else falls back to the expression's own position.
func (c *checker) taintSource(scope *Scope, e syntax.BodyExpr) (int, int) {
	switch x := e.(type) {
	case *syntax.ParenBodyExpr:
		return c.taintSource(scope, x.Inner)
	case *syntax.SymExpr:
		if head, _, tail := splitHead(x.Name); !tail {
			if sym, ok := scope.Lookup(head); ok && (sym.Line > 0 || sym.Col > 0) {
				return sym.Line, sym.Col
			}
		}
		return x.Line, x.Col
	default:
		return exprPos(e)
	}
}

// checkExpr checks e against expected and returns its inferred type. expected
// only shapes hole reports; compatibility is decided by the caller at the
// statement and return boundaries.
func (c *checker) checkExpr(fs *FunctionSummary, scope *Scope, e syntax.BodyExpr, expected Type, where string) Type {
	switch x := e.(type) {
	case *syntax.HoleExpr:
		c.reportHole(scope, x.Line, x.Col, expected, where)
		return UnknownType()
	case *syntax.LitBodyExpr:
		switch x.Kind {
		case syntax.LitString:
			return Type{Text: "String"}
		case syntax.LitBool:
			return BoolType()
		case syntax.LitDecimal:
			scale := decimalLiteralScale(x.Text)
			return Type{Text: "Decimal<" + strconv.Itoa(scale) + ">"}
		}
		return Type{Text: "Int"}
	case *syntax.InterpStringExpr:
		return c.checkInterp(fs, scope, x)
	case *syntax.AtomExpr:
		return Type{Text: "Atom"}
	case *syntax.ParenBodyExpr:
		return c.checkExpr(fs, scope, x.Inner, expected, where)
	case *syntax.SymExpr:
		return c.checkSym(scope, x, expected)
	case *syntax.FieldBodyExpr:
		recvT := c.checkExpr(fs, scope, x.Recv, UnknownType(), "")
		if path, ok := accessPath(x); ok {
			return c.fieldAccessType(scope, path, x.Line, x.Col)
		}
		// M25 precision: an enum has cases, not fields. This closes the
		// `db.row(2).name` gap where the M2 opaque rule let a field read on a
		// known Result pass `check` and fail at run time. A declared struct
		// still types through fieldAccessType above; a Base opaque value such
		// as Row has no declaration and keeps the honest M2 answer.
		if td := c.types[typeHead(recvT.Text)]; td != nil && td.Kind == "enum" && !recvT.Unknown {
			c.add(belayerr.EnumFieldAccess(x.Line, x.Col, td.Name, x.Name, td.CaseNames()))
			return UnknownType()
		}
		// Field access on an undeclared receiver (a capability result, a
		// foreign value) has no declared shape until the stdlib exists. A
		// tainted receiver must not launder through that opacity (M22).
		if recvT.IsTainted() {
			return TaintOf(UnknownType())
		}
		return UnknownType()
	case *syntax.NamedArgExpr:
		c.add(belayerr.Construction(x.Line, x.Col, "call",
			"named argument `"+x.Name+"` outside a memberwise construction"))
		c.checkExpr(fs, scope, x.Value, UnknownType(), where)
		return UnknownType()
	case *syntax.UpdateExpr:
		return c.checkUpdate(fs, scope, x)
	case *syntax.ListExpr:
		return c.checkList(fs, scope, x, expected)
	case *syntax.MapExpr:
		return c.checkMap(fs, scope, x, expected)
	case *syntax.ComprehensionExpr:
		return c.checkComprehension(fs, scope, x, expected)
	case *syntax.CallBodyExpr:
		return c.checkCall(fs, scope, x, expected)
	case *syntax.BinExpr:
		return c.checkBin(fs, scope, x)
	case *syntax.UnaryExpr:
		return c.checkUnary(fs, scope, x)
	case *syntax.IfExpr:
		return c.checkIf(fs, scope, x)
	case *syntax.WhenExpr:
		return c.checkWhen(fs, scope, x, expected)
	case *syntax.DispatchStmt:
		return c.checkDispatchValue(fs, scope, x, expected)
	}
	return UnknownType()
}

// collectionNeedsType is E_TYPE for a bare collection literal with no expected
// type. M15 decision 2: a collection literal has NO self-inferred type, so the
// definition must supply one (a `let` annotation, a parameter, or a return
// type). The hint is the fixed repair an agent keys off.
func collectionNeedsType(line, col int) *belayerr.Err {
	e := belayerr.TypeMismatch(line, col,
		"collection literal", "an annotated `List<T>` or `Map<K, V>`", line, col)
	e.Hints = []string{
		"collection literal requires a type — annotate the binding",
		"e.g. `let xs: List<Int> = [1, 2, 3]`",
		"or `let m: Map<String, Int> = [\"apsis\": 1]`",
		"comprehensions are the exception: their source list supplies the element type",
	}
	return e
}

// collectionMismatch reports a collection literal used where a non-collection
// type is expected.
func collectionMismatch(line, col int, got string, want Type) *belayerr.Err {
	e := belayerr.TypeMismatch(line, col, got, want.String(), line, col)
	e.Hints = append(e.Hints, "a collection literal produces a `List<...>` or `Map<...>` value")
	return e
}

// checkList checks a list literal against the expected type. Every element is a
// full body expression (M7 operators), checked against the expected element
// type; a mixed literal is therefore an element-wise E_TYPE. With no expected
// type the literal is E_TYPE with the annotate hint.
func (c *checker) checkList(fs *FunctionSummary, scope *Scope, x *syntax.ListExpr, expected Type) Type {
	want, ok := expected.ListElem()
	if !ok {
		if expected.Unknown {
			c.add(collectionNeedsType(x.Line, x.Col))
		} else {
			c.add(collectionMismatch(x.Line, x.Col, "List<...>", expected))
		}
		for _, e := range x.Elems {
			c.checkExpr(fs, scope, e, UnknownType(), "list element")
		}
		return UnknownType()
	}
	for _, e := range x.Elems {
		got := c.checkExpr(fs, scope, e, want, "list element of `"+expected.String()+"`")
		// M-arc②: a container element has no place to carry a region tag
		// (phase a), so a region value here is E_REGION_CONTAINER.
		c.regionSink(scope, e, "list element", "container")
		c.checkFlowAt(scope, e, got, want, x.Line, x.Col, "list element")
	}
	return expected
}

// isScalarKeyType reports whether head is in the Map key scalar domain (R3d).
func isScalarKeyType(head string) bool {
	switch head {
	case "Int", "String", "Bool", "Atom", "Unit", "Decimal":
		return true
	}
	return false
}

// checkMapKeyType admits a Map key type: a scalar, or a declared flat record
// whose every field is a scalar (one level). A nested record/list/map field is
// refused naming the field and the one-level boundary (R3d).
func (c *checker) checkMapKeyType(t Type, line, col int) {
	if t.Unknown {
		return
	}
	head := typeHead(t.Text)
	if isScalarKeyType(head) {
		return
	}
	td := c.types[head]
	if td == nil || td.Kind != "struct" {
		e := belayerr.TypeMismatch(line, col, t.String(), "a scalar or flat-record map key", line, col)
		e.Hints = append(e.Hints,
			"map keys are scalars (Int/String/Bool/Atom/Unit/Decimal) or a flat record of those (R3d)",
			"a record key must be a declared `type` with scalar fields, one level")
		c.add(e)
		return
	}
	for _, f := range td.Fields {
		if !isScalarKeyType(typeHead(f.Type.String())) {
			e := belayerr.TypeMismatch(line, col, f.Type.String(), "a scalar key field", line, col)
			e.Hints = append(e.Hints,
				"record key `"+td.Name+"` field `"+f.Name+"` is `"+f.Type.String()+"`",
				"a key record is ONE level of scalars (Int/String/Bool/Atom/Unit/Decimal); nested records/lists/maps are refused (R3d)")
			c.add(e)
			return
		}
	}
}

// checkMap checks a map literal against the expected type. Keys and values are
// full body expressions; a mixed key or value type is an element-wise E_TYPE.
// Insertion order is preserved by the runtime, so the literal is deterministic
// data. With no expected type the literal is E_TYPE with the annotate hint.
func (c *checker) checkMap(fs *FunctionSummary, scope *Scope, x *syntax.MapExpr, expected Type) Type {
	wk, wv, ok := expected.MapKeyVal()
	if ok {
		// RK-1: the key type must be a scalar or a flat record of scalars.
		c.checkMapKeyType(wk, x.Line, x.Col)
	}
	if !ok {
		if expected.Unknown {
			c.add(collectionNeedsType(x.Line, x.Col))
		} else {
			c.add(collectionMismatch(x.Line, x.Col, "Map<...>", expected))
		}
		for _, e := range x.Entries {
			c.checkExpr(fs, scope, e.Key, UnknownType(), "map key")
			c.checkExpr(fs, scope, e.Value, UnknownType(), "map value")
		}
		return UnknownType()
	}
	// pass-13 Candidate-1: under a `Map<Unknown, _>` annotation a map literal
	// whose Decimal keys do not all share one type-level scale is refused.
	// Keys that share an unscaled N but differ in scale (`1.25` vs `0.125`)
	// are distinct values exactly as keyEqual sees them, and on the
	// construction path they collided when the key order was compared by
	// unscaled N alone — the smaller-scale key shadowed silently. The literal
	// route is the seam where the collision is statically visible, so it is
	// refused and the author names the key's scale (`Map<Decimal<2>, _>`); a
	// single-scale literal stays legal, and the `Map<Unknown, _>` annotation
	// itself stays legal (checkMapKeyType's `t.Unknown` early return is
	// unchanged), so maps built key-by-key and merged later are checked here
	// but refused nowhere.
	var decKeys []struct {
		line, col, scale int
		got              string
	}
	for _, e := range x.Entries {
		gk := c.checkExpr(fs, scope, e.Key, wk, "map key of `"+expected.String()+"`")
		if wk.Unknown {
			if s, ok := decimalScale(gk); ok {
				line, col := exprPos(e.Key)
				decKeys = append(decKeys, struct {
					line, col, scale int
					got              string
				}{line, col, s, gk.String()})
			}
		}
		c.regionSink(scope, e.Key, "map key", "container")
		c.checkFlowAt(scope, e.Key, gk, wk, x.Line, x.Col, "map key")
		gv := c.checkExpr(fs, scope, e.Value, wv, "map value of `"+expected.String()+"`")
		c.regionSink(scope, e.Value, "map value", "container")
		c.checkFlowAt(scope, e.Value, gv, wv, x.Line, x.Col, "map value")
	}
	if wk.Unknown && len(decKeys) > 1 {
		scales := make(map[int]bool)
		for _, dk := range decKeys {
			scales[dk.scale] = true
		}
		if len(scales) > 1 {
			for _, dk := range decKeys {
				er := belayerr.TypeMismatch(dk.line, dk.col, dk.got, "a scale-explicit map key", dk.line, dk.col)
				er.Hints = append(er.Hints,
					"a scale-carrying key under `Map<Unknown, _>` shadows silently: keys that share an unscaled N but differ in scale collide in the sorted Map (pass-13 Candidate-1)",
					"annotate the map with the key's scale (`Map<Decimal<"+strconv.Itoa(dk.scale)+", _>`) so the key order is explicit")
				c.add(er)
			}
		}
	}
	return expected
}

// checkComprehension checks `[body for x in source where cond]`. The source
// must be a List<T>; x binds as T in a child scope, and the filter is a Bool
// body expression (M7 operators allowed). This is data-filtering, not control
// flow: a comprehension produces a value, unlike a `when` branch, which is a
// control-flow citation. The result is List<U> where U is the body's type.
//
// Comprehensions are the ONE collection expression with a self-inferred type:
// the source supplies the element type, so no binding annotation is required.
// If a List<T> expectation exists, the body is also checked against T so the
// diagnostic points at the element.
func (c *checker) checkComprehension(fs *FunctionSummary, scope *Scope, x *syntax.ComprehensionExpr, expected Type) Type {
	srcT := c.checkExpr(fs, scope, x.Source, UnknownType(), "source of comprehension")
	elemT := UnknownType()
	keyT, valT := UnknownType(), UnknownType()
	isMap := srcT.IsMap()
	if isMap {
		keyT, valT, _ = srcT.MapKeyVal()
		if x.Var2 == "" {
			line, col := exprPos(x.Source)
			e := belayerr.TypeMismatch(line, col, srcT.String(), "a map comprehension source", line, col)
			e.Hints = append(e.Hints,
				"a map comprehension binds both key and value: `[v for k, v in m]`",
				"a list comprehension takes one binder: `[x for x in xs]`")
			c.add(e)
		}
	} else if e, ok := srcT.ListElem(); ok {
		elemT = e
		if x.Var2 != "" {
			line, col := exprPos(x.Source)
			e := belayerr.TypeMismatch(line, col, srcT.String(), "a list comprehension source", line, col)
			e.Hints = append(e.Hints,
				"a list comprehension takes one binder: `[x for x in xs]`",
				"a map comprehension binds two: `[v for k, v in m]`")
			c.add(e)
		}
	} else if !srcT.Unknown {
		line, col := exprPos(x.Source)
		e := belayerr.TypeMismatch(line, col, srcT.String(), "List<T> or Map<K, V>", line, col)
		e.Hints = append(e.Hints,
			"a comprehension iterates a `List<T>` or a `Map<K, V>`",
			"bind the source as `let xs: List<Int> = [...]` first if its type is open")
		c.add(e)
	}

	child := NewScope(scope)
	if isMap {
		child.Define(Symbol{Name: x.Var, Type: keyT, Kind: SymLocal, Line: x.Line, Col: x.Col})
		if x.Var2 != "" {
			child.Define(Symbol{Name: x.Var2, Type: valT, Kind: SymLocal, Line: x.Line, Col: x.Col})
		}
	} else {
		child.Define(Symbol{Name: x.Var, Type: elemT, Kind: SymLocal, Line: x.Line, Col: x.Col})
		if x.Var2 != "" {
			child.Define(Symbol{Name: x.Var2, Type: UnknownType(), Kind: SymLocal, Line: x.Line, Col: x.Col})
		}
	}

	if x.Where != nil {
		wt := c.checkExpr(fs, child, x.Where, BoolType(), "filter of comprehension")
		c.expectType(child, "where", x.Where, wt, BoolType(),
			"a comprehension `where` is a Bool expression (data filtering, not a `when` citation)")
	}

	bodyExpected := UnknownType()
	if we, ok := expected.ListElem(); ok {
		bodyExpected = we
	}
	bodyT := c.checkExpr(fs, child, x.Body, bodyExpected, "body of comprehension")
	if we, ok := expected.ListElem(); ok {
		c.checkFlowAt(child, x.Body, bodyT, we, x.Line, x.Col, "comprehension element")
		return expected
	}
	if !expected.Unknown && !expected.IsList() {
		c.add(collectionMismatch(x.Line, x.Col, "List<...>", expected))
		return UnknownType()
	}
	return ListType(bodyT)
}

// checkSym resolves a value symbol. The lexer merges dotted names, so a symbol
// may carry a field/method tail; the first segment is the environment lookup.
func (c *checker) checkSym(scope *Scope, x *syntax.SymExpr, expected Type) Type {
	// M19: `module.item` resolves through the import table before the ordinary
	// dotted-symbol rules. A local binding owns its head first.
	if c.module != nil {
		if head, rest, tail := splitHead(x.Name); tail {
			if _, inScope := scope.Lookup(head); !inScope {
				// SE-1 layer 4: `secrets.NAME` resolves through the world's
				// declared secret set. A local binding owns its head first (we
				// are in the !inScope branch), and `secrets` is a world-owned
				// namespace, never a module or a local: a declared name types
				// as the restricted string wrapper, a miss is the dedicated
				// refusal with a did-you-mean over the declared names.
				if head == "secrets" && c.secrets != nil {
					if c.secrets[rest] {
						return Type{Text: "Secret<String>"}
					}
					c.add(belayerr.SecretUndeclared(x.Line, x.Col, rest, c.secretNames()))
					return UnknownType()
				}
				if c.module.IsPackAlias(head) {
					if typ, handled := c.checkPackQualifiedValue(scope, head, rest, x); handled {
						return typ
					}
				}
				if mod := c.module.QualifierModule(head); mod != nil {
					if typ, handled := c.checkQualifiedValue(mod, head, rest, x); handled {
						return typ
					}
				} else if pm := c.module.PackModuleNamed(head); pm != nil {
					// A pack-carried module reached without its alias: the
					// alias door is the only door, so the value does not
					// resolve (P8-S2-1).
					c.add(belayerr.PackModuleQualified(x.Line, x.Col, x.Name, pm.Name, pm.PackRef()))
					return UnknownType()
				} else if c.module.KnownModule(head) {
					c.add(belayerr.UnimportedModule(x.Line, x.Col, head))
					return UnknownType()
				}
			}
		}
	}
	head, rest, tail := splitHead(x.Name)
	sym, ok := scope.Lookup(head)
	if !ok {
		// M16: `AuthError.denied` names a nullary enum case as a value. M14's
		// construction form covers payload cases; a nullary case is written
		// as the dotted case name, which is also how a Base LookupError value
		// is spoken.
		if td := c.types[head]; td != nil && td.Kind == "enum" && tail && !strings.Contains(rest, ".") {
			cs := td.Case(rest)
			if cs == nil {
				c.add(belayerr.Construction(x.Line, x.Col, td.Name,
					"unknown case `"+rest+"`",
					"declared cases: "+strings.Join(td.CaseNames(), ", ")))
				return Type{Text: td.Name}
			}
			if cs.HasPayload {
				c.add(belayerr.Construction(x.Line, x.Col, td.Name,
					"case `"+rest+"` takes a payload",
					"construct it as `"+td.Name+"."+rest+"(value)`"))
				return Type{Text: td.Name}
			}
			if len(td.TypeParams) > 0 {
				// T-2: a nullary case of a parameterized enum (`Reply.no_content`)
				// is a value only under an expected `Reply<...>` type. The
				// expected type supplies the arguments; there is no inference.
				if expected.Unknown || typeHead(expected.Text) != td.Name ||
					len(expected.TypeArgs()) != len(td.TypeParams) {
					c.add(enumNeedsType(x.Line, x.Col, td.Name, rest))
					return UnknownType()
				}
				return expected
			}
			return Type{Text: td.Name}
		}
		if looksLikeTypeName(head) {
			// A type or namespace used as a value, e.g. `Report`.
			// M2 has no type namespaces to resolve; stay opaque.
			return UnknownType()
		}
		if head == "secrets" && c.secrets != nil {
			// SE-1 layer 4: bare `secrets` is never a value. The namespace is
			// only ever a dotted citation of one declared secret, so citing it
			// alone is the dedicated refusal too, not an unknown symbol.
			c.add(belayerr.SecretUndeclared(x.Line, x.Col, x.Name, c.secretNames()))
			return UnknownType()
		}
		c.add(belayerr.UnmatchedSymbol(x.Line, x.Col, head, scope.Names()))
		return UnknownType()
	}
	if sym.Region != "" {
		c.regionRead(sym.Region, x.Line, x.Col)
	}
	if tail {
		// `row.mastery`: a field access is typed when the receiver names a
		// declared struct (M14a); otherwise it stays opaque.
		return c.fieldAccessType(scope, x.Name, x.Line, x.Col)
	}
	return sym.Type
}

// checkQualifiedCall resolves a call whose callee is `module.item` or
// `module.Enum.case` (M19), or a pack citation `alias.item` / `alias.Enum.case`
// (PK-3). It reports the qualified-access diagnostics itself and returns
// handled=true when the callee is module- or pack-shaped; handled=false lets
// the ordinary paths handle a capability method, a field path, or a type
// namespace.
func (c *checker) checkQualifiedCall(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, sym *syntax.SymExpr, expected Type) (bool, Type) {
	if c.module == nil {
		return false, Type{}
	}
	head, rest, tail := splitHead(sym.Name)
	if !tail {
		return false, Type{}
	}
	// A local (a capability parameter, a record, a let binding) owns the head
	// before any module does.
	if _, inScope := scope.Lookup(head); inScope {
		return false, Type{}
	}
	// A pack alias is a citation door, not a module import: route it through
	// the pack's admitted modules before the module import table can see the
	// qualifier. The alias and a module import cannot share one head (the
	// parser reserves the qualifier namespace), so this order is exact.
	if c.module.IsPackAlias(head) {
		return c.checkPackQualifiedCall(fs, scope, x, sym, head, rest, expected)
	}
	mod := c.module.QualifierModule(head)
	if mod == nil {
		if pm := c.module.PackModuleNamed(head); pm != nil {
			// The qualifier names a pack module, not an alias: refuse rather
			// than resolve, so the caller must use the pack's alias door
			// (P8-S2-1).
			c.add(belayerr.PackModuleQualified(sym.Line, sym.Col, sym.Name, pm.Name, pm.PackRef()))
			return true, UnknownType()
		}
		if c.module.KnownModule(head) {
			c.add(belayerr.UnimportedModule(sym.Line, sym.Col, head))
			return true, UnknownType()
		}
		return false, Type{}
	}
	return c.checkQualifiedMember(fs, scope, x, sym, mod, head, rest, expected)
}

// checkQualifiedMember resolves `module.item` or `module.Enum.case` against an
// already-resolved module. Both the ordinary import path and the pack citation
// path share it: only the door differs, the item rules are one dictionary.
func (c *checker) checkQualifiedMember(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, sym *syntax.SymExpr, mod *Module, qualifier, rest string, expected Type) (bool, Type) {
	// `module.Enum.case(...)`: the item is the enum, the tail names a case.
	if strings.Contains(rest, ".") {
		item, caseName, _ := splitHead(rest)
		kind, rerr := mod.ResolveItem(c.module.Current, sym.Line, sym.Col, qualifier, item)
		if rerr != nil {
			c.add(rerr)
			return true, UnknownType()
		}
		if kind != "enum" {
			c.add(belayerr.Private(sym.Line, sym.Col, qualifier+"."+item, mod.Name, item))
			return true, UnknownType()
		}
		return c.checkQualifiedEnumCase(fs, scope, x, sym, qualifier, item, caseName, expected)
	}

	kind, rerr := mod.ResolveItem(c.module.Current, sym.Line, sym.Col, qualifier, rest)
	if rerr != nil {
		c.add(rerr)
		return true, UnknownType()
	}
	return true, c.checkQualifiedItem(fs, scope, x, sym, mod, qualifier, rest, kind, expected)
}

// checkPackQualifiedCall resolves a call cited through a pack alias. The alias
// names the pack, not a module; ResolvePackItem finds the admitted module that
// declares the item and enforces that pack author's expose list. Once the
// module is known, dispatch is identical to an imported module's.
func (c *checker) checkPackQualifiedCall(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, sym *syntax.SymExpr, alias, rest string, expected Type) (bool, Type) {
	if strings.Contains(rest, ".") {
		item, caseName, _ := splitHead(rest)
		mod, kind, rerr := c.module.ResolvePackItem(alias, item, sym.Line, sym.Col)
		if rerr != nil {
			c.add(rerr)
			return true, UnknownType()
		}
		if kind != "enum" {
			c.add(belayerr.Private(sym.Line, sym.Col, alias+"."+item, mod.Name, item))
			return true, UnknownType()
		}
		return c.checkQualifiedEnumCase(fs, scope, x, sym, alias, item, caseName, expected)
	}

	mod, kind, rerr := c.module.ResolvePackItem(alias, rest, sym.Line, sym.Col)
	if rerr != nil {
		c.add(rerr)
		return true, UnknownType()
	}
	if mod == nil {
		return true, UnknownType()
	}
	return true, c.checkQualifiedItem(fs, scope, x, sym, mod, alias, rest, kind, expected)
}

// checkQualifiedEnumCase constructs `qualifier.Enum.case(...)` once the item is
// known to be an exposed enum. The qualified spelling stays in the diagnostic
// hint, so a pack citation names the alias the reader wrote.
func (c *checker) checkQualifiedEnumCase(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, sym *syntax.SymExpr, qualifier, item, caseName string, expected Type) (bool, Type) {
	td := c.types[item]
	if td == nil || td.Kind != "enum" {
		return true, UnknownType()
	}
	inner := &syntax.CallBodyExpr{
		Callee: &syntax.SymExpr{Name: item + "." + caseName, Line: sym.Line, Col: sym.Col},
		Args:   x.Args,
		Line:   x.Line,
		Col:    x.Col,
	}
	return true, c.checkEnumConstruction(fs, scope, inner, td, caseName, expected)
}

// checkQualifiedItem dispatches one resolved module item. `qualifier` is the
// spelling the source used (`module` or a pack alias); `item` is the bare
// declaration name.
func (c *checker) checkQualifiedItem(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, sym *syntax.SymExpr, mod *Module, qualifier, item, kind string, expected Type) Type {
	switch kind {
	case "fn":
		sig := c.sigs[item]
		// A qualified generic call needs the same inference as a bare one:
		// its declared parameters mention abstract type variables, so check
		// the concrete arguments, infer the combination, and record the
		// project-wide instantiation for monomorphization.
		if sig != nil && len(sig.TypeParams) > 0 {
			return c.checkGenericCall(fs, scope, x, sig, sym.Name, item)
		}
		for i, arg := range x.Args {
			want := UnknownType()
			if sig != nil && i < len(sig.Params) {
				want = sig.Params[i]
			}
			got := c.checkExpr(fs, scope, arg, want, "call argument to `"+sym.Name+"`")
			if !want.IsUnknown() && !c.auth.IsAuthority(want) {
				c.checkFlowAt(scope, arg, got, want, x.Line, x.Col, "call argument to `"+sym.Name+"`")
			}
		}
		// Callee keeps the qualified spelling (provenance); Target is the bare
		// shared-dictionary entry the project resolves.
		fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: sym.Name, Target: item, Line: x.Line, Col: x.Col})
		if sig != nil {
			return sig.Return
		}
		return UnknownType()
	case "type":
		if td := c.types[item]; td != nil && td.Kind == "struct" {
			return c.checkConstruction(fs, scope, x, td)
		}
		return UnknownType()
	case "enum":
		c.add(belayerr.Construction(x.Line, x.Col, item,
			"`"+item+"` is an enum; construct one of its cases",
			"write `"+qualifier+"."+item+"."+firstCaseName(c.types[item])+"(...)`"))
		return UnknownType()
	}
	return UnknownType()
}

// checkQualifiedValue resolves a module-qualified value symbol (M19), such as a
// nullary enum case `module.State.guest` or a type name used as a value.
//
// A pack citation (`alias.item`) resolves the item through FileContext, which
// finds the admitted module and enforces that pack author's expose list. The
// resulting enum/type handling is the same one-dictionary rule as an import.
func (c *checker) checkQualifiedValue(mod *Module, qualifier, rest string, x *syntax.SymExpr) (Type, bool) {
	if strings.Contains(rest, ".") {
		item, caseName, _ := splitHead(rest)
		kind, rerr := mod.ResolveItem(c.module.Current, x.Line, x.Col, qualifier, item)
		if rerr != nil {
			c.add(rerr)
			return UnknownType(), true
		}
		if kind != "enum" {
			c.add(construct.NonExposedPackDiagnostic(x.Line, x.Col, qualifier, mod.Name, item, kind, mod.PackRef()))
			return UnknownType(), true
		}
		td := c.types[item]
		if td == nil || td.Kind != "enum" {
			return UnknownType(), true
		}
		if len(td.TypeParams) > 0 {
			c.add(belayerr.Construction(x.Line, x.Col, td.Name,
				"`"+td.Name+"."+caseName+"` is not a value",
				"a parameterized enum case is constructed as `"+qualifier+"."+td.Name+"."+caseName+"(payload)`"))
			return UnknownType(), true
		}
		cs := td.Case(caseName)
		if cs == nil {
			c.add(belayerr.Construction(x.Line, x.Col, td.Name,
				"unknown case `"+caseName+"`",
				"declared cases: "+strings.Join(td.CaseNames(), ", ")))
			return Type{Text: td.Name}, true
		}
		if cs.HasPayload {
			c.add(belayerr.Construction(x.Line, x.Col, td.Name,
				"case `"+caseName+"` takes a payload",
				"construct it as `"+qualifier+"."+td.Name+"."+caseName+"(value)`"))
			return Type{Text: td.Name}, true
		}
		return Type{Text: td.Name}, true
	}
	_, rerr := mod.ResolveItem(c.module.Current, x.Line, x.Col, qualifier, rest)
	if rerr != nil {
		c.add(rerr)
		return UnknownType(), true
	}
	// A type used as a value stays opaque, exactly like the unqualified path.
	return UnknownType(), true
}

// checkPackQualifiedValue resolves `alias.item` (and `alias.Enum.case`) as a
// value cited through a pack alias. The alias is resolved first: a citation
// that no admitted module owns is the pack's E_UNMATCHED_WORD, not a generic
// unmatched symbol. An unexposed item keeps the pack provenance on E_PRIVATE.
func (c *checker) checkPackQualifiedValue(scope *Scope, qualifier, rest string, x *syntax.SymExpr) (Type, bool) {
	item := rest
	if i := strings.Index(rest, "."); i >= 0 {
		item = rest[:i]
	}
	mod, _, rerr := c.module.ResolvePackItem(qualifier, item, x.Line, x.Col)
	if rerr != nil {
		c.add(rerr)
		return UnknownType(), true
	}
	if mod == nil {
		return UnknownType(), false
	}
	return c.checkQualifiedValue(mod, qualifier, rest, x)
}

// firstCaseName returns an enum's first declared case for a construction hint.
func firstCaseName(td *TypeDeclInfo) string {
	if td == nil || len(td.Cases) == 0 {
		return "case"
	}
	return td.Cases[0].Name
}

// checkCall checks arguments, records effects and unresolved callees, and
// returns the call's type. A call to a known function or route is typed by its
// declared signature (that is how a sanitizer's `Validated<T>` reaches the
// caller); a call to a foreign is typed by its seam signature, Tainted by
// default and clean for the trusted tier; capability method results stay
// Unknown, unchanged from M2.
func (c *checker) checkCall(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, expected Type) Type {
	callee := syntax.RenderBodyExpr(x.Callee)

	// M36a: sealed identity values have no constructor. `Principal<Student>(id)`
	// (the parser accepts the explicit type-argument spelling for exactly these
	// heads) and the bare `Principal(...)` are both forges, not calls. The
	// single legal door is the audited Identity capability, so the diagnostic
	// names it and returns Unknown to avoid a cascade.
	if name, ok := sealedIdentityCtor(x.Callee); ok {
		c.add(belayerr.IdentityForge(x.Line, x.Col,
			"`"+name+"` cannot be constructed; it is minted only by `identity.login` / `identity.bind`",
			"the login route calls `identity.verify(email, secret)` then `identity.login(p)` and receives a Session/Principal",
			"a handler receives `p: Principal<Role>` from the harness; it never mints one",
			"`Principal` is an unforgeable token: there is no constructor, literal, or cast"))
		return UnknownType()
	}

	// M-arc④: a method call on a region-owned value reads it. Check liveness
	// before dispatch so a post-free container read is E_REGION_DEAD even when
	// the receiver is classified structurally (`xs.len()`, `xs.sum()`).
	if sym, ok := x.Callee.(*syntax.SymExpr); ok {
		if head, _, tail := splitHead(sym.Name); tail {
			if r, ok := scope.Lookup(head); ok && r.Region != "" {
				c.regionRead(r.Region, x.Line, x.Col)
			}
		}
	}

	// M19: a qualified call (`users.balance_of(...)` or `u.balance_of(...)`)
	// resolves through the import table and the target module's expose list.
	// A local binding of the same spelling wins, so a capability parameter
	// named like a module keeps its method-call meaning.
	if sym, ok := x.Callee.(*syntax.SymExpr); ok {
		if handled, typ := c.checkQualifiedCall(fs, scope, x, sym, expected); handled {
			return typ
		}
	}

	// Storage-generalization I2: a declared rows schema's name is a namespace
	// for the table-scoped mint. `Notes.scoped(p)` binds the table at
	// handle-creation (§8.1) — the handle carries the same table the claim's
	// Table field attests — and the dispatch precedes the construction
	// branches so a schema name is never read as a receiver value (§11.10).
	// A module qualifier of the same spelling keeps its M19 priority: the
	// qualified-call branch above runs first.
	if sym, ok := x.Callee.(*syntax.SymExpr); ok {
		if head, rest, hasTail := splitHead(sym.Name); hasTail && !strings.Contains(rest, ".") && rest == "scoped" {
			if schema := c.rowsSchemas[head]; schema != nil {
				return c.checkTableScopedMint(fs, scope, x, schema)
			}
		}
	}

	// M14a: a call whose callee names a declared type is construction, not a
	// function call. `Account(...)` builds a struct memberwise;
	// `SessionState.authed(p)` builds an enum case. M16: a parameterized enum
	// (`Result<T, E>`) reads its type arguments from the expected type.
	if sym, ok := x.Callee.(*syntax.SymExpr); ok {
		if !strings.Contains(sym.Name, ".") {
			if td := c.types[sym.Name]; td != nil && td.Kind == "struct" {
				return c.checkConstruction(fs, scope, x, td)
			}
			// A `rows NAME { ... }` name is a memberwise Row-literal constructor,
			// not a declared struct: it lives in the rowsSchemas table, not the
			// type table, so the struct branch above does not reach it. The
			// schema resolves BY NAME (storage-generalization I2: many schemas,
			// no lexicographic pick), and validating here keeps a Row literal's
			// field set checked against the named schema.
			if schema := c.rowsSchemas[sym.Name]; schema != nil {
				return c.checkRowRecord(fs, scope, x, sym.Name, schema)
			}
		} else if head, rest, hasTail := splitHead(sym.Name); hasTail && !strings.Contains(rest, ".") {
			if td := c.types[head]; td != nil && td.Kind == "enum" {
				return c.checkEnumConstruction(fs, scope, x, td, rest, expected)
			}
		}
	}

	// Chained field-then-method calls (M14b follow-on): `r.xs.len()` resolves
	// the intermediate field path against declared types before the method, so
	// a field typo is caught at check time and a built-in method on the
	// resolved field type is typed exactly as the direct spelling.
	if sym, ok := x.Callee.(*syntax.SymExpr); ok {
		if typ, handled := c.checkChainedMethod(fs, scope, x, sym, callee); handled {
			return typ
		}
	}

	// The has-guard is a CITATION, never a value (record-surface arc I4,
	// design-record-surface §3.5): `row.has(.field)` cited in value position —
	// `let b = row.has(.field)` or inside a comparison — would smuggle a
	// presence fact into a value comparison, exactly the three-valued trap the
	// design structurally refuses. The one legal spelling is the `when`
	// condition, where the checker proves the guard for the branch body.
	if sym, ok := x.Callee.(*syntax.SymExpr); ok {
		c.checkHasValuePosition(scope, x, sym)
	}

	// Type-directed built-in methods (M10): `s.len()`, `n.to_str()`. The
	// receiver's inferred type decides; an Unknown receiver keeps the M2 rule
	// and falls through to the opaque paths below.
	if typ, ok := c.checkBuiltinCall(fs, scope, x, callee); ok {
		return typ
	}

	// Resolve a signature before checking arguments so each argument is
	// checked against its declared parameter type. This lookup is silent:
	// diagnostics keep their original order (arguments first, callee
	// resolution second).
	var (
		sig     *FuncSignature
		fsig    ForeignSig
		foreign bool
	)
	if sym, ok := x.Callee.(*syntax.SymExpr); ok {
		head, _, hasTail := splitHead(sym.Name)
		if !hasTail {
			sig = c.sigs[sym.Name]
			if sig == nil {
				if f, ok := c.foreignSigs[sym.Name]; ok {
					fsig, foreign = f, true
				}
			}
		} else if _, inScope := scope.Lookup(head); !inScope {
			if f, ok := c.foreignSigs[sym.Name]; ok {
				fsig, foreign = f, true
			}
		}
	}

	// A capability method call owns its argument checking (see
	// checkCapabilityMethodCall): it knows the declared signature and emits a
	// signature-bearing hint. Handling it there avoids reporting a hole or
	// type error twice for the same argument.
	capCall := c.authorityCall(scope, x.Callee)
	// M36b: a DbScope receiver owns its scoped verbs and their argument
	// checking, exactly like a capability method. argumentOwnedByCallee.
	if !capCall {
		if sym, ok := x.Callee.(*syntax.SymExpr); ok {
			head, _, tail := splitHead(sym.Name)
			if tail {
				if s, found := scope.Lookup(head); found && dbScopeTypeInfo(s.Type.String()).OK {
					capCall = true
				}
				// A table-scoped handle owns its verbs' arguments the same way.
				if s, found := scope.Lookup(head); found && dbTableTypeInfo(s.Type.String()).OK {
					capCall = true
				}
				// NET-1: a NetHost receiver owns its request verbs.
				if s, found := scope.Lookup(head); found && isNetHostType(s.Type) {
					capCall = true
				}
				// M-arc②: an Arena handle owns its memory verbs and their
				// argument checking, exactly like a capability or a DbScope.
				if c.isArenaHandle(scope, head) {
					capCall = true
				}
			}
		}
	}

	// M26: exact arity for a resolved fn/route/foreign call, before any flow
	// check or result typing. Under- and over-arity calls used to pass check
	// and receive the declared return type, deferring a checker-bypassed
	// mismatch to the runtime (Kimi #8). Capability methods check their own
	// arity in checkCapabilityMethodCall.
	if !capCall {
		var have, want int
		switch {
		case sig != nil:
			have, want = len(x.Args), len(sig.Params)
		case foreign:
			have, want = len(x.Args), len(fsig.Params)
		default:
			have, want = -1, -1
		}
		if have >= 0 && have != want {
			e := belayerr.TypeMismatch(x.Line, x.Col,
				strconv.Itoa(have)+" argument(s)",
				strconv.Itoa(want)+" argument(s)", x.Line, x.Col)
			e.Hints = append(e.Hints,
				"call `"+callee+"` is positional and requires exactly "+strconv.Itoa(want)+" argument(s)",
				"arity is a declaration-time fact: a call must supply every parameter and no more")
			c.add(e)
		}
	}

	// M25: a Base condition verb in value position is a Bool expression. A
	// local, declared function, foreign, or type of the same spelling wins, so
	// existing programs keep their meaning; only a name that would otherwise
	// fall through to the M4 external-call seam is interpreted as a Base value
	// verb. Project verbs stays citation-only (no runtime definition).
	if sym, ok := x.Callee.(*syntax.SymExpr); ok && sig == nil && !foreign && c.types[sym.Name] == nil {
		if _, inScope := scope.Lookup(sym.Name); !inScope {
			if typ, ok := c.checkScalarBuiltinCall(fs, scope, x, sym.Name, expected); ok {
				return typ
			}
		}
		if base, ok := baseConditionValueCall(scope, sym); ok {
			return c.checkBaseConditionValueCall(fs, scope, x, base)
		}
	}

	// M20: a generic callee needs its type arguments inferred from the actual
	// arguments before any flow check, because its declared parameter types
	// mention the abstract parameters. Bounds are then checked against the
	// inferred concrete types, and the instantiation is recorded for
	// monomorphization.
	if sig != nil && len(sig.TypeParams) > 0 && !capCall {
		return c.checkGenericCall(fs, scope, x, sig, callee, "")
	}

	argTypes := make([]Type, len(x.Args))
	for i, arg := range x.Args {
		if capCall {
			break
		}
		expected := UnknownType()
		if sig != nil && i < len(sig.Params) {
			expected = sig.Params[i]
		} else if foreign && i < len(fsig.Params) {
			expected = fsig.Params[i]
		}
		got := c.checkExpr(fs, scope, arg, expected, "call argument to `"+callee+"`")
		argTypes[i] = got
		// M-arc②: a region value may not cross a call boundary (Q-J): the
		// callee's parameter type is plain, so retention is unknowable.
		c.regionSink(scope, arg, "call argument to `"+callee+"`", "escape")
		// Capability parameters are owned by the project's E_NO_CAP check;
		// flowing them here would double-report the same argument as E_TYPE.
		if !expected.IsUnknown() && !c.auth.IsAuthority(expected) {
			c.checkFlowAt(scope, arg, got, expected, x.Line, x.Col, "call argument to `"+callee+"`")
		}
	}

	switch calleeExpr := x.Callee.(type) {
	case *syntax.SymExpr:
		head, method, hasTail := splitHead(calleeExpr.Name)
		if !hasTail {
			// F3: a bare call whose name is a built-in method is the method
			// form misspelled — `len(xs)` instead of `xs.len()`. Refusing
			// here keeps the two green doors in agreement: the gym already
			// refuses the same program with E_RUNTIME. The shadowing rule is
			// untouched: a declared fn, foreign, in-scope binding, or free
			// built-in (`min`/`max`) of the same spelling wins before this
			// point, and the receiver form resolved through checkBuiltinCall
			// above; only a name that would otherwise fall through to the
			// M4 external-call seam is refused. Truly unknown names keep
			// that seam: it is a different, intentional surface.
			if sig == nil && !foreign {
				_, inScope := scope.Lookup(calleeExpr.Name)
				if !inScope && builtins.IsMethodName(calleeExpr.Name) {
					c.add(belayerr.MethodForm(calleeExpr.Line, calleeExpr.Col,
						calleeExpr.Name, builtins.ReceiversOf(calleeExpr.Name)))
					return UnknownType()
				}
				// F6: a bare call whose name is a wrapper head — `Validated`,
				// `Tainted`, `Secret` — is the constructor that does not
				// exist. These heads are type wrappers: the taint and secret
				// machinery reads them out of declarations' types, so a value
				// is `Validated<T>` (or `Tainted`/`Secret`) because a declared
				// type says so, never because a call wrapped it. Letting the
				// bare spelling fall through to the M4 external-call seam
				// typed the call `Unknown`, which flows anywhere — the
				// checker certified a taint-evade shape the gym refuses at
				// run (E_RUNTIME), so check and run disagreed on one program
				// with security relevance (the laundering seam). The refusal
				// sits after every legitimate resolution — declared fn,
				// foreign, in-scope binding, free built-in — and keeps a
				// declared type of the same spelling (`type Secret { ... }`
				// is an ordinary aggregate) and a bare callee in no table
				// (the intentional external seam) untouched.
				if !inScope && c.types[calleeExpr.Name] == nil && isWrapperHeadName(calleeExpr.Name) {
					c.add(wrapperHeadCtor(calleeExpr.Line, calleeExpr.Col, calleeExpr.Name))
					return UnknownType()
				}
			}
			// A bare call. A declared function or foreign types the result;
			// anything else stays opaque, as before.
			fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
			// The shared dictionary is reached through a qualified name. An
			// unqualified call to a function owned by another module is
			// E_PRIVATE, not a silent grant. Foreigns are project-scoped
			// seams and are exempt.
			if e := c.module.ResolveUnqualified(calleeExpr.Line, calleeExpr.Col, calleeExpr.Name, c.foreigns[calleeExpr.Name]); e != nil {
				c.add(e)
			}
			if sig != nil {
				return sig.Return
			}
			if foreign {
				return fsig.ResultType()
			}
			return UnknownType()
		}
		sym, ok := scope.Lookup(head)
		if !ok {
			if foreign {
				// A project-declared foreign: recorded for M4's
				// bounds/accepted-risk summary, and typed by its seam
				// signature here. Untrusted results are Tainted.
				fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
				return fsig.ResultType()
			}
			if c.foreigns[calleeExpr.Name] {
				fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
				return UnknownType()
			}
			if looksLikeTypeName(head) {
				// `Report.render(...)`: a type-namespace call.
				fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
				return UnknownType()
			}
			c.add(belayerr.UnmatchedSymbol(calleeExpr.Line, calleeExpr.Col, head, scope.Names()))
			return UnknownType()
		}
		// M36b: a DbScope is a local value with its own scoped verbs. The
		// receiver is not authority, so it is typed before the capability
		// branch (and its arguments were already claimed by capCall above).
		if info := dbScopeTypeInfo(sym.Type.String()); info.OK {
			fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
			return c.checkScopeMethod(fs, scope, x, info, method, nil)
		}
		// Storage-generalization I2: a table-scoped handle (minted by
		// `Notes.scoped(p)`) carries the same verb surface as a DbScope, with
		// the row schema bound to the handle — aggregate field atoms and row
		// records resolve against THAT schema, not the project's whole table.
		if info := dbTableTypeInfo(sym.Type.String()); info.OK {
			fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
			return c.checkTableMethod(fs, scope, x, info, method)
		}
		// NET-1: the sealed NetHost receiver's request verbs are structural.
		if isNetHostType(sym.Type) {
			fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
			return c.checkNetHostMethod(fs, scope, x, method, expected)
		}
		// NET-1c: the Response decode is structural — the schema name is a
		// content argument resolved against the declared body schemas.
		if sym.Type.Text == "Response" && method == "body_json" {
			fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
			return c.checkResponseBodyJSON(fs, scope, x, expected)
		}
		// M-arc②: an Arena handle's verbs are structural, typed on the handle.
		if c.isArenaHandle(scope, head) {
			fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
			return c.checkArenaMethod(fs, scope, x, head, method, expected)
		}
		if _, isHandle := isLoopHandleType(sym.Type); isHandle || sym.Kind == SymCapability || c.auth.IsAuthority(sym.Type) {
			fs.Effects = append(fs.Effects, Effect{
				Function:   fs.Name,
				Capability: head,
				Method:     method,
				Line:       x.Line,
				Col:        x.Col,
			})
			// M34: record the authority head that declares this method so the
			// call-obligation pass can resolve the method's `requires`. A
			// dotted capability call is no longer exempt from caller
			// enforcement; if the head is unresolved the call keeps the
			// opaque behavior (no obligations).
			methodHead := ""
			if h, ok := c.auth.HeadOf(sym.Type); ok {
				methodHead = h
			}
			fs.Calls = append(fs.Calls, Call{
				Function:   fs.Name,
				Callee:     calleeExpr.Name,
				MethodHead: methodHead,
				Method:     method,
				Line:       x.Line,
				Col:        x.Col,
			})
			return c.checkCapabilityMethodCall(fs, scope, x, sym.Type, method, expected)
		}
		// A non-authority local receiver: not a callable method surface. Its
		// result is opaque, but opacity must not launder taint: a tainted
		// receiver (or tainted argument) makes the result Tainted<Unknown>
		// (M22, the `input.trim()` bypass).
		fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
		return c.opaqueCallResult(sym.Type, argTypes)
	case *syntax.FieldBodyExpr:
		// `f(x).g(...)`: check the receiver chain, then stay opaque.
		recvT := c.checkExpr(fs, scope, calleeExpr.Recv, UnknownType(), "")
		fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: callee, Line: x.Line, Col: x.Col})
		return c.opaqueCallResult(recvT, argTypes)
	default:
		recvT := c.checkExpr(fs, scope, x.Callee, UnknownType(), "")
		fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: callee, Line: x.Line, Col: x.Col})
		return c.opaqueCallResult(recvT, argTypes)
	}
}

// opaqueCallResult types an opaque call (a method on a non-authority value, or
// an unresolvable receiver). The result is Unknown, but if the receiver or any
// argument is tainted the result is Tainted<Unknown>: an opaque surface must
// propagate taint rather than strip it. This is the M22 rule that closes the
// method-receiver laundering family (`input.trim()`, `t.len()`, etc.).
func (c *checker) opaqueCallResult(recvType Type, argTypes []Type) Type {
	tainted := recvType.IsTainted()
	for _, t := range argTypes {
		if t.IsTainted() {
			tainted = true
		}
	}
	if tainted {
		return TaintOf(UnknownType())
	}
	return UnknownType()
}

// checkGenericCall checks a call to a generic function (M20). It infers the
// type arguments structurally from the actual argument types, checks every bound
// against the inferred concrete type (declared impls via Satisfies), records the
// instantiation for the C monomorphizer, and returns the substituted return
// type. Arguments are checked once, against an open expectation, so an abstract
// parameter type never produces a spurious flow error.
func (c *checker) checkGenericCall(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, sig *FuncSignature, callee, target string) Type {
	fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: callee, Target: target, Line: x.Line, Col: x.Col})

	argTypes := make([]Type, len(x.Args))
	for i, arg := range x.Args {
		argTypes[i] = c.checkExpr(fs, scope, arg, UnknownType(), "call argument to `"+callee+"`")
	}

	tvars := make(map[string]bool, len(sig.TypeParams))
	for _, tp := range sig.TypeParams {
		tvars[tp.Name] = true
	}
	bindings := make(map[string]string, len(sig.TypeParams))
	for i := range x.Args {
		if i >= len(sig.Params) {
			break
		}
		conc := argTypes[i].String()
		if conc == "Unknown" {
			// An opaque value cannot prove or refute a bound; leave the
			// parameter unbound rather than guessing.
			continue
		}
		if !matchTypeVars(sig.Params[i].String(), conc, tvars, bindings) {
			c.add(belayerr.TypeMismatch(x.Line, x.Col, conc, sig.Params[i].String(), sig.Line, sig.Col))
			return sig.Return
		}
	}

	complete := true
	for _, tp := range sig.TypeParams {
		conc, ok := bindings[tp.Name]
		if !ok {
			// A parameter that no argument mentions cannot be inferred. That
			// is an error only when it carries a bound the caller must
			// discharge; an unbounded one stays abstract (v1 has no
			// expected-type-directed generic inference).
			if len(tp.Bounds) > 0 {
				c.add(belayerr.CannotInferTypeArg(x.Line, x.Col, tp.Name, callee))
				complete = false
			}
			continue
		}
		for _, bound := range tp.Bounds {
			if !c.auth.Satisfies(Type{Text: conc}, Type{Text: bound}) {
				c.add(belayerr.BoundUnsatisfied(x.Line, x.Col, conc, bound))
				complete = false
			}
		}
	}
	if complete {
		args := make([]string, len(sig.TypeParams))
		for i, tp := range sig.TypeParams {
			args[i] = bindings[tp.Name]
		}
		c.instantiations = append(c.instantiations, Instantiation{
			Function: sig.Name,
			Caller:   fs.Name,
			Line:     x.Line,
			Col:      x.Col,
			TypeArgs: args,
		})
	}
	return Type{Text: substituteTypeVars(sig.Return.String(), bindings)}
}

// authorityCall reports whether callee is a dotted capability-method call whose
// receiver resolves to an authority value. It only routes argument checking;
// the call itself is typed in checkCapabilityMethodCall.
func (c *checker) authorityCall(scope *Scope, callee syntax.BodyExpr) bool {
	sym, ok := callee.(*syntax.SymExpr)
	if !ok {
		return false
	}
	head, _, hasTail := splitHead(sym.Name)
	if !hasTail {
		return false
	}
	s, found := scope.Lookup(head)
	if !found {
		return false
	}
	// IT5-3a-iii: a LoopHandle is enqueue-only authority even though it is not
	// a declared capability interface. Its arguments are owned by
	// checkCapabilityMethodCall (via checkLoopHandleMethod), so the generic
	// argument pass must not type them a second time.
	if _, isHandle := isLoopHandleType(s.Type); isHandle {
		return true
	}
	return c.auth.IsAuthority(s.Type)
}

// checkCapabilityMethodCall types a method call on an authority value (M18a).
//
// The receiver's head resolves through its declared interface closure, so the
// declared return type is now KNOWN: `row(1)` on a DbCapability is `Row`, not
// Unknown. The M2 opaque rule retires only for authority an interface declares;
// an undeclared `*Capability` head stays honestly opaque, because there is no
// declaration to trust.
//
// Arity is checked against the declared signature. Argument TYPES are not
// rejected in M18a: the demo surface has value-polymorphic methods (`Print.print`
// accepts any displayable value) and the language has no value-position "any"
// type yet. Arguments are still checked (symbols resolve, effects record). Exact
// argument typing is part of worlds/runtime dispatch (M18b), where declared
// tables drive the runtime as well.
func (c *checker) checkCapabilityMethodCall(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, recv Type, method string, expected Type) Type {
	// IT5-3a-iii: a `LoopHandle<M>` is enqueue-only authority. Its one verb is
	// typed structurally from the handle's message type, before the capability
	// interface machinery: the handle is not a declared interface and must not
	// be treated as an opaque receiver.
	if msg, isHandle := isLoopHandleType(recv); isHandle {
		return c.checkLoopHandleMethod(fs, scope, x, msg, method)
	}
	head, ok := c.auth.HeadOf(recv)
	if !ok {
		for _, arg := range x.Args {
			c.checkExpr(fs, scope, arg, UnknownType(), "argument to `"+method+"`")
		}
		return UnknownType()
	}
	// M-arc②: `arena.new([quota])` is the region authority's one verb. The
	// sealed quota posture is checked on a literal; a symbolic quota is the
	// runtime registry's job. The returned Arena handle is registered by the
	// `let` that binds it (checkBodyStmts).
	if head == "ArenaCapability" && method == "new" {
		return c.checkArenaNew(fs, scope, x)
	}
	// M36b: the scoped db surface is typed structurally, because the concrete
	// scope follows the principal argument's role and the interface grammar
	// has no type parameters. R5 (unscoped verbs with a Principal) is emitted
	// here and then falls through so the declared return type is preserved.
	if c.isDbHead(head) {
		if typ, handled := c.checkDbScopedMethod(fs, scope, x, head, method); handled {
			return typ
		}
	}
	// NET-1: `net.host(h)` is the host-scope mint. It is structural (the
	// allow-list lives on the capability declaration, and the sealed NetHost
	// carries the bound host), so it is checked before the declared-signature
	// path.
	if method == "host" && c.isNetHead(head) {
		return c.checkNetHostCall(fs, scope, x, head)
	}
	m, found := c.auth.Method(head, method)
	if !found {
		if c.auth.Declared(head) {
			e := belayerr.TypeMismatch(x.Line, x.Col,
				head+"."+method, "a declared method of `"+head+"`", x.Line, x.Col)
			names := c.auth.MethodNames(head)
			if len(names) > 0 {
				e.Hints = append(e.Hints, "available methods on `"+head+"`: "+strings.Join(names, ", "))
			} else {
				e.Hints = append(e.Hints, "`"+head+"` declares no methods")
			}
			e.Hints = append(e.Hints,
				"capability authority is the declared interface set: an undeclared method is not part of it",
				"add the method to an interface the capability declares (`interface ... { fn "+method+"(...) -> Type }`)")
			c.add(e)
		}
		for _, arg := range x.Args {
			c.checkExpr(fs, scope, arg, UnknownType(), "argument to `"+method+"`")
		}
		return UnknownType()
	}

	// M27: the channel verbs are typed STRUCTURALLY, not from the declared
	// interface signatures. `InterfaceDecl` has no type parameters, so a
	// generic `send(ch: chan<T>, value: T)` cannot be declared; instead the
	// receiver's `chan<Element>` text supplies the exact element type, which is
	// what makes the taint sink and recv result precise. This is the one
	// deliberate exception to the declared-signature rule.
	if c.isChanHead(head) && isChanVerb(method) {
		return c.checkChanMethod(fs, scope, x, head, method, expected)
	}

	// M28a: `spawn` and `poll` are typed STRUCTURALLY for the same reason as
	// the channel verbs: the declared `spawn(name: String) -> task` cannot
	// express forwarding an arbitrary argument list to the named task's own
	// signature. The literal name's CONTENT is resolved to a same-file fn and
	// the remaining arguments are checked positionally against it (rule 11:
	// content, not spelling, is what earns trust).
	if c.isSpawnHead(head) && isSpawnVerb(method) {
		return c.checkSpawnMethod(fs, scope, x, head, method, expected)
	}

	if len(x.Args) != len(m.Params) {
		e := belayerr.TypeMismatch(x.Line, x.Col,
			strconv.Itoa(len(x.Args))+" argument(s)",
			strconv.Itoa(len(m.Params))+" argument(s)", x.Line, x.Col)
		e.Hints = append(e.Hints,
			"signature: `"+m.String(head)+"`",
			"capability method calls are positional")
		c.add(e)
	}
	// M22: check every argument against the declared parameter type. This
	// closes the capability-argument taint hole (`fs.write(tainted)` then
	// `fs.read` returned a clean value; `audit.record(tainted)` forged log
	// entries). `Print` keeps its documented v0 value-polymorphism: it accepts
	// any displayable value at run time, so only taint is rejected there.
	printHead := c.isPrintHead(head)
	for i, arg := range x.Args {
		want := UnknownType()
		if i < len(m.Params) {
			want = m.Params[i].Type
		}
		where := "argument " + strconv.Itoa(i+1) + " to `" + m.String(head) + "`"
		got := c.checkExpr(fs, scope, arg, want, where)
		// SE-1: `Identity.verify` and `Identity.bind` take the credential at
		// index 1. When the argument carries a Secret value, that position is
		// the one declared sink, so the expectation becomes the wrapper and
		// the flow check below admits it. Argument 0 (the email) stays
		// `Tainted<String>`; a non-Secret credential keeps the declared
		// `Tainted<String>` parameter unchanged.
		if i == 1 && (method == "verify" || method == "bind") && got.IsSecret() && c.isIdentityHead(head) {
			want = Type{Text: "Secret<String>"}
		}
		// M-arc②: capability methods are call boundaries too. A region value
		// may not be sent, spawned, written, audited, or printed: copy out
		// first. This single sink covers chan send, spawn args, DB writes, and
		// audit records, because they are all capability method arguments.
		c.regionSink(scope, arg, where, "escape")
		if want.IsUnknown() {
			continue
		}
		// Identity-session state variance (the storage-arc amendment): the
		// Identity core's session-consuming verbs (`principal`, `verify_csrf`,
		// `logout`, `revoke_lineage`) declare their session parameter as
		// `Session<R>`, but `R` documents the resolved role — it is not a
		// filter the program must pre-satisfy. The runtime dispatch
		// (`argSession`, and the compiled tier's `BEL_SESSION` tag check)
		// already accepts any SessionValue, because these verbs run BEFORE the
		// session state upgrades: `verify_csrf`'s entire purpose is taking the
		// fresh login's `Session<Guest>` and minting the write bit — the
		// transition the route law itself names ("the login template calls
		// `identity.verify_csrf(session, token)` for unsafe methods"). Only
		// the checker demanded the exact state, which made that elevation
		// route inexpressible in app source: the checker was stricter than
		// the runtime it mirrors. The narrow amendment: at the identity-method
		// dispatch a session argument accepts any `Session<State>` — variance
		// for this parameter only, never a general session covariance, and
		// never at a route parameter or a `let` boundary. A non-Session
		// argument still refuses, and the runtime state story (Guest before
		// login, R after) stays the store's to own: a wrong-state session
		// binds, resolves, and answers AuthError at the core, fail-closed.
		if c.isIdentityHead(head) && typeHead(want.Text) == "Session" && typeHead(got.Text) == "Session" {
			continue
		}
		if printHead {
			// SE-1: Print renders its argument verbatim, so a Secret reaching
			// it is exactly the leak the anti-oracle refuses. The check sits
			// above the taint-carrier logic, which a Secret does not trip on
			// its own (the wrapper carries no `taint` field).
			if got.IsSecret() {
				line, col := exprPos(arg)
				c.add(belayerr.SecretLeak(line, col, got.String(), where))
				continue
			}
			// pass-13: Print reuses secretCarrier exactly as it reuses
			// taintCarrier: a composite that only carries a Secret (a record
			// with a Secret-typed field, an enum with a Secret payload,
			// `List<Secret<String>>`) prints verbatim, so the sink refuses it
			// at the same seam.
			if desc, ok := c.secretCarrier(got); ok {
				line, col := exprPos(arg)
				e := belayerr.SecretLeak(line, col, got.String(), where)
				if desc != "" {
					e.Hints = append(e.Hints, "the secret rides in "+desc)
				}
				c.add(e)
				continue
			}
			// M26: Print reuses taintCarrier, exactly as interpolation does. A
			// record with a `taint` field or an enum carrying a Tainted payload
			// renders that data verbatim; checking only the top-level wrapper
			// let `Secret{value: ...}` and `Box<Tainted<String>>` print clean
			// (Kimi #5).
			carrier := got.IsTainted()
			field := ""
			if !carrier {
				if f, ok := c.taintCarrier(got); ok {
					carrier, field = true, f
				}
			}
			if carrier {
				line, col := exprPos(arg)
				srcLine, srcCol := c.taintSource(scope, arg)
				e := belayerr.TaintedFlow(line, col, got.String(), want.String(), srcLine, srcCol)
				e.Hints = append(e.Hints,
					"`Print` accepts any displayable value but not a tainted one",
					"sanitize the value first (`Tainted<T>` -> `Validated<T>`)")
				if field != "" {
					e.Hints = append(e.Hints,
						"field `"+field+"` is declared `taint`: sanitize it before printing the value")
				}
				c.add(e)
			}
			continue
		}
		c.checkFlowAt(scope, arg, got, want, x.Line, x.Col, where)
	}
	return m.Return
}

// checkLoopHandleMethod types the ONE verb of a `LoopHandle<M>` (IT5-3a-iii).
// The handle is the program's enqueue-only authority into the runloop whose
// declared inbox is M, so the surface is exact:
//
//	send(message: M) -> Result<Unit, EnqueueError>
//
// The message argument is flow-checked against M exactly like a declared
// capability argument: a different enum, a tainted value, or a region-owned
// value is refused. Admission (full/stopped) is a runtime VALUE, never a check
// diagnostic. Any other verb is E_TYPE: the handle cannot pop, inspect, or stop
// the loop, and there is no other declared method to fall back to.
func (c *checker) checkLoopHandleMethod(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, msg, method string) Type {
	result := ResultType(UnitType(), Type{Text: "EnqueueError"})
	signature := "send(message: " + msg + ") -> Result<Unit, EnqueueError>"

	if method != "send" {
		e := belayerr.TypeMismatch(x.Line, x.Col,
			"LoopHandle."+method, "a declared method of `LoopHandle`", x.Line, x.Col)
		e.Hints = append(e.Hints,
			"signature: `"+signature+"`",
			"a LoopHandle is enqueue-only authority: `send` is its only verb",
			"the handle cannot pop, inspect, stop, or read the loop")
		c.add(e)
		for _, arg := range x.Args {
			c.checkExpr(fs, scope, arg, UnknownType(), "argument to `LoopHandle."+method+"`")
		}
		return UnknownType()
	}

	if len(x.Args) != 1 {
		e := belayerr.TypeMismatch(x.Line, x.Col,
			strconv.Itoa(len(x.Args))+" argument(s)", "1 argument(s)", x.Line, x.Col)
		e.Hints = append(e.Hints,
			"signature: `"+signature+"`",
			"`send` offers exactly one message of the handle's declared type")
		c.add(e)
		for _, arg := range x.Args {
			c.checkExpr(fs, scope, arg, UnknownType(), "argument to `LoopHandle.send`")
		}
		return result
	}

	want := Type{Text: msg}
	where := "message argument to `LoopHandle.send`"
	got := c.checkExpr(fs, scope, x.Args[0], want, where)
	// The loop's inbox is a retention boundary: a region-owned value must not
	// outlive the arena that owns it (the same sink as a capability argument).
	c.regionSink(scope, x.Args[0], where, "escape")
	c.checkFlowAt(scope, x.Args[0], got, want, x.Line, x.Col, where)
	return result
}

// isPrintHead reports whether the authority head's interface closure includes
// the Base `Print` interface, whose methods are value-polymorphic at run time
// (the declared parameter type is String as a v0 stand-in for "any displayable
// value"). It is used to exempt only the taint check from the exact-type rule.
func (c *checker) isPrintHead(head string) bool {
	for _, name := range c.auth.ClosureNames(head) {
		if name == "Print" {
			return true
		}
	}
	return false
}

// isIdentityHead reports whether the authority head's interface closure
// includes the Base `Identity` interface (SE-1): its `verify` and `bind`
// methods are the credential sinks a Secret may flow into.
func (c *checker) isIdentityHead(head string) bool {
	for _, name := range c.auth.ClosureNames(head) {
		if name == "Identity" {
			return true
		}
	}
	return false
}

// chanErrorType is the Base channel error enum.
func chanErrorType() Type { return Type{Text: "ChanError"} }

// isChanVerb reports whether method is one of the four M27 channel verbs.
// Structural typing applies to these only: a user capability that composes a
// channel interface keeps declared-signature typing for its other methods.
func isChanVerb(method string) bool {
	switch method {
	case "new", "send", "recv", "close":
		return true
	}
	return false
}

// isChanHead reports whether a capability head's interface closure declares any
// of the M27 channel interfaces. The channel verbs are then typed structurally
// (see checkChanMethod) rather than from their declared, non-generic
// signatures.
func (c *checker) isChanHead(head string) bool {
	for _, name := range c.auth.ClosureNames(head) {
		switch name {
		case "ChanMake", "ChanSend", "ChanRecv", "ChanClose":
			return true
		}
	}
	return false
}

// checkChanMethod types the M27 channel verbs from the receiver's channel
// argument. The rules are the ones the declared interfaces document:
//
//	send(ch: chan<E>, value: E) -> Result<Unit, ChanError>
//	recv(ch: chan<E>)           -> Result<E, ChanError>
//	close(ch: chan<E>)          -> Result<Unit, ChanError>
//	new(capacity: Int)          -> chan<E'>   (E' from the expected type)
//
// `new` is the ONE place the checker reads the expected type: a channel's
// element cannot be inferred from a capacity, so the annotation (or parameter
// or return type) supplies it. Everywhere else the language has no
// expected-type-directed inference and this verb does not add any beyond its
// own element slot.
//
// A bare `chan` (a `new` call without an annotation) is unusable by send/recv:
// fail closed and tell the author to annotate. close needs no element, so a
// bare channel may be closed (that is a cleanup action, not a data path).
func (c *checker) checkChanMethod(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, head, method string, expected Type) Type {
	chanErr := chanErrorType()
	unitResult := ResultType(UnitType(), chanErr)

	arity := func(want int, fallback Type) (bool, Type) {
		if len(x.Args) == want {
			return true, fallback
		}
		e := belayerr.TypeMismatch(x.Line, x.Col,
			strconv.Itoa(len(x.Args))+" argument(s)", strconv.Itoa(want)+" argument(s)", x.Line, x.Col)
		if m, ok := c.auth.Method(head, method); ok {
			e.Hints = append(e.Hints, "signature: `"+m.String(head)+"`")
		}
		e.Hints = append(e.Hints,
			"channel method calls are positional",
			"the channel verbs are `new(capacity)`, `send(ch, value)`, `recv(ch)`, `close(ch)`")
		c.add(e)
		for _, arg := range x.Args {
			c.checkExpr(fs, scope, arg, UnknownType(), "argument to `"+head+"."+method+"`")
		}
		return false, fallback
	}

	switch method {
	case "new":
		if ok, _ := arity(1, UnknownType()); !ok {
			if elem, hasElem := expected.ChanElem(); hasElem {
				return ChanType(elem)
			}
			return Type{Text: "chan"}
		}
		got := c.checkExpr(fs, scope, x.Args[0], IntType(), "capacity of `"+head+".new`")
		c.checkFlowAt(scope, x.Args[0], got, IntType(), x.Line, x.Col, "the capacity of `"+head+".new`")
		// The element comes from the expected type when one names a channel.
		// A non-channel expectation leaves the channel element-unresolved; the
		// binding/return boundary then reports the mismatch, and a later
		// send/recv reports the annotate hint.
		if elem, ok := expected.ChanElem(); ok {
			return ChanType(elem)
		}
		return Type{Text: "chan"}
	case "send":
		if ok, _ := arity(2, unitResult); !ok {
			return unitResult
		}
		gotCh := c.checkExpr(fs, scope, x.Args[0], UnknownType(), "channel argument to `"+head+".send`")
		elem, ok := c.chanElementOf(gotCh, x.Args[0], head, "send")
		if !ok {
			c.checkExpr(fs, scope, x.Args[1], UnknownType(), "value argument to `"+head+".send`")
			return unitResult
		}
		got := c.checkExpr(fs, scope, x.Args[1], elem, "value argument to `"+head+".send`")
		// M-arc②: a channel is a retention boundary, so `send` is a region
		// sink exactly as `print`, a field, or a spawn argument is. A region
		// value may not be laundered across a channel; copy it out first.
		// (The runtime still clones at send as defense-in-depth, but the
		// checker is the enforcement. See P7-002.)
		c.regionSink(scope, x.Args[1], "argument 2 to `"+head+".send`", "escape")
		c.checkFlowAt(scope, x.Args[1], got, elem, x.Line, x.Col,
			"the element sink of `chan<"+elem.String()+">`")
		return unitResult
	case "recv":
		if ok, _ := arity(1, UnknownType()); !ok {
			return ResultType(UnknownType(), chanErr)
		}
		gotCh := c.checkExpr(fs, scope, x.Args[0], UnknownType(), "channel argument to `"+head+".recv`")
		elem, ok := c.chanElementOf(gotCh, x.Args[0], head, "recv")
		if !ok {
			return ResultType(UnknownType(), chanErr)
		}
		return ResultType(elem, chanErr)
	case "close":
		if ok, _ := arity(1, unitResult); !ok {
			return unitResult
		}
		gotCh := c.checkExpr(fs, scope, x.Args[0], UnknownType(), "channel argument to `"+head+".close`")
		if !gotCh.IsChan() {
			c.add(chanValueMismatch(gotCh, x.Args[0], head, "close"))
		}
		return unitResult
	}
	return UnknownType()
}

// chanElementOf resolves the element type a channel verb needs. Bare `chan`
// (element-unresolved) gets the annotation repair; any non-channel type gets
// the channel-value diagnostic. A hole is left to reportHole alone.
func (c *checker) chanElementOf(t Type, arg syntax.BodyExpr, head, verb string) (Type, bool) {
	if elem, ok := t.ChanElem(); ok {
		return elem, true
	}
	if _, isHole := arg.(*syntax.HoleExpr); isHole {
		return UnknownType(), false
	}
	line, col := exprPos(arg)
	if t.IsChan() {
		e := belayerr.TypeMismatch(line, col, t.String(), "an element-typed channel `chan<Element>`", line, col)
		e.Hints = append(e.Hints,
			"annotate the channel: `let ch: chan<Int> = channels.new(8)`",
			"channel creation returns an element-unresolved `chan`; the annotation fixes its element type",
			"`"+head+"."+verb+"` needs the element type to type its value")
		c.add(e)
		return UnknownType(), false
	}
	c.add(chanValueMismatch(t, arg, head, verb))
	return UnknownType(), false
}

// chanValueMismatch reports a non-channel value passed to a channel verb.
func chanValueMismatch(t Type, arg syntax.BodyExpr, head, verb string) *belayerr.Err {
	line, col := exprPos(arg)
	e := belayerr.TypeMismatch(line, col, t.String(), "a channel value `chan<Element>`", line, col)
	e.Hints = append(e.Hints,
		"`"+head+"."+verb+"` takes a channel created by `"+head+".new(capacity)`",
		"bind it first so its element type is declared: `let ch: chan<Int> = ...`")
	return e
}

// isSpawnVerb reports whether method is one of the M28a task verbs the checker
// types structurally: `spawn` forwards arguments to a named task, `poll` joins
// one.
func isSpawnVerb(method string) bool { return method == "spawn" || method == "poll" }

// isSpawnHead reports whether a capability head's interface closure declares
// the M28a Spawn interface.
func (c *checker) isSpawnHead(head string) bool {
	for _, name := range c.auth.ClosureNames(head) {
		if name == "Spawn" {
			return true
		}
	}
	return false
}

// checkSpawnMethod types the M28a task verbs.
//
//	spawn("task", args...) -> task      the args are the named fn's params
//	poll(t: task)          -> TaskStatus
//
// `spawn` is the second structurally-typed verb family (the channel verbs are
// the first). The declared `spawn(name: String) -> task` cannot express a
// variadic forward to an arbitrary signature, so the checker:
//
//  1. requires a STRING LITERAL name — the signature must be resolvable at
//     check time, and there are no fn values in v1;
//  2. resolves that literal's CONTENT to a same-file `fn` (rule 11: the
//     content earns the dispatch, not the spelling);
//  3. rejects a generic task (a task is one concrete function) and a
//     cross-file task (the interpreter runs one file);
//  4. checks arity, then flow-checks every argument positionally against the
//     task's declared parameter types. That is what lets a task receive a
//     `ChanCapability` or a `chan<Int>` — its channel, without globals — and
//     what preserves taint checking at the task boundary.
//
// Every failure is E_TYPE and fails closed: a spawn whose signature cannot be
// resolved is rejected at check time, never deferred to a runtime surprise.
func (c *checker) checkSpawnMethod(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, head, method string, expected Type) Type {
	switch method {
	case "poll":
		if len(x.Args) != 1 {
			c.add(spawnArityErr(x, head, method, 1))
			for _, a := range x.Args {
				c.checkExpr(fs, scope, a, UnknownType(), "argument to `"+head+".poll`")
			}
			return TaskStatusType()
		}
		got := c.checkExpr(fs, scope, x.Args[0], TaskType(), "task argument to `"+head+".poll`")
		if !got.Unknown && !got.IsTask() {
			line, col := exprPos(x.Args[0])
			e := belayerr.TypeMismatch(line, col, got.String(), "a task handle", line, col)
			e.Hints = append(e.Hints,
				"`"+head+".poll` takes a handle returned by `spawn(name, args...)`",
				"bind it first: `let t: task = "+head+".spawn(\"worker\", ...)`")
			c.add(e)
		}
		return TaskStatusType()
	case "spawn":
		return c.checkSpawnCall(fs, scope, x, head)
	}
	return UnknownType()
}

// checkSpawnCall types one `spawn(name, args...)` call.
func (c *checker) checkSpawnCall(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, head string) Type {
	checkRest := func() {
		for _, a := range x.Args[1:] {
			c.checkExpr(fs, scope, a, UnknownType(), "argument to `"+head+".spawn`")
		}
	}
	if len(x.Args) == 0 {
		c.add(spawnArityErr(x, head, "spawn", 1))
		return TaskType()
	}
	name, ok := spawnNameLiteral(x.Args[0])
	if !ok {
		line, col := exprPos(x.Args[0])
		e := belayerr.TypeMismatch(line, col, "a computed task name", "a string literal naming a fn", line, col)
		e.Hints = []string{
			"spawn resolves the task's signature statically, so the name must be a literal",
			"v1 has no fn values: `spawn(\"worker\", args...)` names a same-file function",
			"dynamic spawn needs first-class fn references, which are deferred",
		}
		c.add(e)
		checkRest()
		return TaskType()
	}
	sig, found := c.sigs[name]
	if !found || sig.Kind != "fn" {
		line, col := exprPos(x.Args[0])
		kind := "an undeclared function"
		if found {
			kind = "a route, not a fn"
		}
		e := belayerr.TypeMismatch(line, col, "the task name `"+name+"`", "a declared fn", line, col)
		e.Hints = []string{"the name resolves to " + kind}
		cands := c.spawnCandidates()
		for _, cand := range belayerr.DidYouMean(name, cands) {
			e.Hints = append(e.Hints, "did you mean `"+cand+"`?")
		}
		e.Hints = append(e.Hints,
			"available tasks: "+strings.Join(cands, ", "),
			"a task is a declared `fn` (`fn worker(...) -> ...`)")
		c.add(e)
		checkRest()
		return TaskType()
	}
	// MF-2/D-MF-5: a cross-module task resolves through the shared dictionary
	// like any other fn. It must be exposed: a task is an fn, so the qualified
	// visibility rule applies to the bare task-name literal.
	if c.module != nil {
		if owner := c.module.Owner(name); owner != "" && owner != c.module.Current {
			if mod := c.module.Modules[owner]; mod != nil {
				if _, rerr := mod.ResolveItem(c.module.Current, x.Line, x.Col, owner, name); rerr != nil {
					c.add(rerr)
					checkRest()
					return TaskType()
				}
			}
		}
	}
	if len(sig.TypeParams) > 0 {
		line, col := exprPos(x.Args[0])
		e := belayerr.TypeMismatch(line, col, "a generic task `"+name+"`", "a monomorphic fn", line, col)
		e.Hints = append(e.Hints,
			"a spawned task is one concrete function, so it has no type arguments to infer",
			"wrap the generic call in a monomorphic fn and spawn that")
		c.add(e)
		checkRest()
		return TaskType()
	}

	args := x.Args[1:]
	if len(args) != len(sig.Params) {
		line, col := exprPos(x.Args[0])
		e := belayerr.TypeMismatch(line, col,
			strconv.Itoa(len(args))+" argument(s) for task `"+name+"`",
			strconv.Itoa(len(sig.Params))+" argument(s)", line, col)
		e.Hints = append(e.Hints,
			"task `"+name+"` declares: `"+funcSigText(sig)+"`",
			"arguments after the task name are bound positionally")
		c.add(e)
		for i, a := range args {
			want := UnknownType()
			if i < len(sig.Params) {
				want = sig.Params[i]
			}
			c.checkExpr(fs, scope, a, want, "argument to task `"+name+"`")
		}
		return TaskType()
	}
	// M30: record the spawn as a call edge to the task. The callee's
	// `requires` then becomes a call obligation at this site, exactly as a
	// direct call's would: spawn must not be a contract boundary bypass
	// (Kimi wave-3 F1). ArgOffset 1 skips the task-name literal.
	fs.Calls = append(fs.Calls, Call{
		Function:  fs.Name,
		Callee:    name,
		ArgOffset: 1,
		Line:      x.Line,
		Col:       x.Col,
	})
	for i, a := range args {
		want := sig.Params[i]
		where := "argument " + strconv.Itoa(i+1) + " to task `" + name + "`"
		got := c.checkExpr(fs, scope, a, want, where)
		// M-arc②: a spawn argument outlives the enclosing body's arena.
		c.regionSink(scope, a, where, "escape")
		// M40 R6 rule 5: a DbScope is request-scoped authority. Spawning a
		// task copies the value into a concurrent lifetime that can outlive
		// the request (the F1 escape). The type-level doors already refuse
		// returns and record fields, so spawn must refuse too — including when
		// the task's parameter is the very same scope: sameness is not
		// lifetime safety. The repair is to pass the Principal and derive the
		// scope inside the task.
		if containsSealedScopeType(got) {
			line, col := exprPos(a)
			e := belayerr.Scope(line, col,
				"a `"+got.String()+"` cannot be a spawn argument ("+where+", R6 rule 5)",
				"a scope is request-scoped: a task can outlive the request that derived it",
				"pass the `Principal` instead and derive `db.scoped(p)` inside the task",
				"or run the work inline in the request, where the scope's lifetime is bounded")
			c.add(e)
			continue
		}
		if want.IsUnknown() {
			continue
		}
		c.checkFlowAt(scope, a, got, want, x.Line, x.Col, where)
	}
	return TaskType()
}

// spawnNameLiteral extracts the literal task name. A literal is the only
// accepted form: the checker needs the signature before it can type the
// arguments, and a computed name would leave them unchecked (rule 10).
func spawnNameLiteral(e syntax.BodyExpr) (string, bool) {
	lit, ok := unparen(e).(*syntax.LitBodyExpr)
	if !ok || lit.Kind != syntax.LitString {
		return "", false
	}
	return lit.Text, true
}

// spawnCandidates lists the project's declared fn names, sorted, for a
// did-you-mean and the "available tasks" hint. A task may live in any module
// the program declares; the runtime tables are project-wide.
func (c *checker) spawnCandidates() []string {
	out := make([]string, 0, len(c.sigs))
	for name, sig := range c.sigs {
		if sig.Kind != "fn" {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// funcSigText renders a function signature for a spawn diagnostic.
func funcSigText(sig *FuncSignature) string {
	if sig == nil {
		return ""
	}
	parts := make([]string, len(sig.Params))
	for i, p := range sig.Params {
		parts[i] = p.String()
	}
	out := sig.Name + "(" + strings.Join(parts, ", ") + ")"
	if sig.Kind != "" || !sig.Return.IsUnknown() {
		out += " -> " + sig.Return.String()
	}
	return out
}

// spawnArityErr reports a wrong argument count for a task verb.
func spawnArityErr(x *syntax.CallBodyExpr, head, method string, want int) *belayerr.Err {
	e := belayerr.TypeMismatch(x.Line, x.Col,
		strconv.Itoa(len(x.Args))+" argument(s)", strconv.Itoa(want)+" argument(s)", x.Line, x.Col)
	e.Hints = append(e.Hints,
		"`"+head+"."+method+"` is positional",
		"`spawn(name, args...)` needs the task name first; `poll(t)` takes one handle")
	return e
}

// checkBuiltinCall resolves a method call whose receiver is a built-in value
// (String or Int) through the shared builtins table. It returns the call's
// type and true when the callee is a built-in method call on a built-in-typed
// receiver; false means the caller must resolve it as a capability, foreign,
// namespace, or function call, unchanged.
//
// Receiver typing here is side-effect free: a bare symbol resolves through the
// scope (its inferred or annotated type), and a compound receiver is classified
// structurally (a string literal, a `++` or arithmetic expression, a nested
// builtin call). Anything else is Unknown, which never claims the call, so an
// opaque capability result stays opaque.
func (c *checker) checkBuiltinCall(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, callee string) (Type, bool) {
	method, recvType, ok := builtinCallee(scope, x.Callee)
	if !ok {
		return UnknownType(), false
	}
	return c.checkBuiltinMethodOn(fs, scope, x, callee, method, recvType)
}

// checkBuiltinMethodOn types one method call on an already-resolved receiver
// type through the shared builtins table, reporting whether it handled the
// call. checkBuiltinCall reaches it from a direct receiver; checkChainedMethod
// reaches it from a resolved field path (`r.xs.len()`), so both spellings share
// one method dictionary.
// checkIntervalBuiltin types the explicit escalation constructors (NT-2):
// `interval(lo, hi)` builds an Interval from two same-scale Decimals, and
// `wide_div(a, b)` returns the guaranteed enclosure of the exact quotient. A
// Decimal op never silently becomes an Interval; the program names the
// escalation. Mixing scales, or non-Decimal arguments, is E_TYPE.
func (c *checker) checkIntervalBuiltin(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, name string) (Type, bool) {
	if len(x.Args) != 2 {
		e := belayerr.TypeMismatch(x.Line, x.Col,
			strconv.Itoa(len(x.Args))+" argument(s)", "2 argument(s)", x.Line, x.Col)
		e.Hints = append(e.Hints,
			"`"+name+"` takes exactly two arguments",
			"`interval(lo, hi)` builds an Interval; `wide_div(a, b)` encloses a quotient")
		c.add(e)
		return UnknownType(), true
	}
	a := c.checkExpr(fs, scope, x.Args[0], UnknownType(), "first argument to `"+name+"`")
	b := c.checkExpr(fs, scope, x.Args[1], UnknownType(), "second argument to `"+name+"`")
	as, aok := decimalScale(a)
	bs, bok := decimalScale(b)
	if !aok || !bok {
		e := belayerr.TypeMismatch(x.Line, x.Col,
			a.String()+" and "+b.String(), "two Decimal<s> arguments", x.Line, x.Col)
		e.Hints = append(e.Hints,
			"`"+name+"` is the interval escalation over Decimal endpoints",
			"compute an enclosure: `wide_div(a, b)` returns Interval<s>")
		c.add(e)
		return UnknownType(), true
	}
	if as != bs {
		e := belayerr.TypeMismatch(x.Line, x.Col, b.String(), a.String(), x.Line, x.Col)
		e.Hints = append(e.Hints,
			"`"+name+"` requires both Decimals to share one scale",
			"convert explicitly with `d.to_scale(n)`")
		c.add(e)
		return UnknownType(), true
	}
	if name == "interval" {
		if lo, ok := decimalLiteralValue(x.Args[0]); ok {
			if hi, ok2 := decimalLiteralValue(x.Args[1]); ok2 && lo > hi {
				c.add(belayerr.IntervalBounds(x.Line, x.Col,
					syntax.RenderBodyExpr(x.Args[0]), syntax.RenderBodyExpr(x.Args[1])))
			}
		}
	}
	fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: name, Line: x.Line, Col: x.Col})
	return Type{Text: fmt.Sprintf("Interval<%d>", as)}, true
}

// decimalLiteralValue returns the scaled Int of a `1.25` body literal, at its
// smallest fitting scale. ok is false for a non-literal or malformed literal.
func decimalLiteralValue(e syntax.BodyExpr) (int64, bool) {
	lit, ok := unparen(e).(*syntax.LitBodyExpr)
	if !ok || lit.Kind != syntax.LitDecimal {
		return 0, false
	}
	dot := strings.IndexByte(lit.Text, '.')
	if dot < 0 {
		n, err := strconv.ParseInt(lit.Text, 10, 64)
		return n, err == nil
	}
	digits := lit.Text[:dot] + lit.Text[dot+1:]
	n, err := strconv.ParseInt(digits, 10, 64)
	return n, err == nil
}

// checkScalarBuiltinCall resolves the free scalar built-ins `min(a, b)` and
// `max(a, b)` (EG-3). A declared fn/local of the same spelling wins before this
// point, so the builtin never shadows program meaning. The pair is total and
// pure over the Ordered fragment the runtime can compare today: Int and
// String's byte-lexicographic `<`. The summary claims are recorded once per
// family (the at_most pattern) and decided by the two-case total-order split.
// checkSetBuiltin types the R3b set constructors. `set()` is the empty set
// (its element type comes from the expected annotation); `set_from_list(xs)`
// dedupes a List<T> into Set<T>, first-occurrence order. Elements are the Map
// key domain (scalars); composite elements ride R3d.
func (c *checker) checkSetBuiltin(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, name string, expected Type) (Type, bool) {
	switch name {
	case "set":
		if len(x.Args) != 0 {
			e := belayerr.TypeMismatch(x.Line, x.Col,
				strconv.Itoa(len(x.Args))+" argument(s)", "0 argument(s)", x.Line, x.Col)
			e.Hints = append(e.Hints, "`set()` is the empty set; use `set_from_list(xs)` to populate it")
			c.add(e)
			return UnknownType(), true
		}
		elem := UnknownType()
		if expected.IsSet() {
			if e, ok := expected.SetElem(); ok {
				elem = e
			}
		}
		if !isSetElementScalar(elem) {
			c.setElementError(x, elem)
			return UnknownType(), true
		}
		fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: name, Line: x.Line, Col: x.Col})
		return Type{Text: "Set<" + elem.String() + ">"}, true
	case "set_from_list":
		if len(x.Args) != 1 {
			e := belayerr.TypeMismatch(x.Line, x.Col,
				strconv.Itoa(len(x.Args))+" argument(s)", "1 argument(s)", x.Line, x.Col)
			e.Hints = append(e.Hints, "`set_from_list(xs)` takes one List<T>")
			c.add(e)
			return UnknownType(), true
		}
		argT := c.checkExpr(fs, scope, x.Args[0], UnknownType(), "argument to `set_from_list`")
		if argT.Unknown {
			fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: name, Line: x.Line, Col: x.Col})
			return Type{Text: "Set<Unknown>"}, true
		}
		if !argT.IsList() {
			e := belayerr.TypeMismatch(x.Line, x.Col, argT.String(), "List<T>", x.Line, x.Col)
			e.Hints = append(e.Hints, "`set_from_list(xs)` takes a List<T>; build the list first")
			c.add(e)
			return UnknownType(), true
		}
		elem, _ := argT.ListElem()
		if !isSetElementScalar(elem) {
			c.setElementError(x, elem)
			return UnknownType(), true
		}
		fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: name, Line: x.Line, Col: x.Col})
		return Type{Text: "Set<" + elem.String() + ">"}, true
	}
	return UnknownType(), false
}

// isSetElementScalar reports whether t is in the Map key domain (the scalar
// set elements this arc admits). Unknown is admitted (it unifies freely).
func isSetElementScalar(t Type) bool {
	if t.Unknown {
		return true
	}
	switch typeHead(t.String()) {
	case "Int", "String", "Bool", "Atom", "Unit":
		return true
	}
	return false
}

func (c *checker) setElementError(x *syntax.CallBodyExpr, elem Type) {
	e := belayerr.TypeMismatch(x.Line, x.Col, "Set<"+elem.String()+">", "Set<scalar>", x.Line, x.Col)
	e.Hints = append(e.Hints,
		"set elements are the Map key domain: Int, String, Bool, Atom, or Unit",
		"composite/record elements ride the typed-keys design (R3d), not this arc")
	c.add(e)
}

func (c *checker) checkScalarBuiltinCall(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, name string, expected Type) (Type, bool) {
	if name == "set" || name == "set_from_list" {
		return c.checkSetBuiltin(fs, scope, x, name, expected)
	}
	if name == "interval" || name == "wide_div" {
		return c.checkIntervalBuiltin(fs, scope, x, name)
	}
	if name != "min" && name != "max" {
		return UnknownType(), false
	}
	if len(x.Args) != 2 {
		e := belayerr.TypeMismatch(x.Line, x.Col,
			strconv.Itoa(len(x.Args))+" argument(s)", "2 argument(s)", x.Line, x.Col)
		e.Hints = append(e.Hints,
			"`"+name+"` is the total scalar pair: `"+name+"(a, b)`",
			"both arguments must have the same Ordered type (Int or String)")
		c.add(e)
		return UnknownType(), true
	}
	a := c.checkExpr(fs, scope, x.Args[0], UnknownType(), "first argument to `"+name+"`")
	b := c.checkExpr(fs, scope, x.Args[1], UnknownType(), "second argument to `"+name+"`")
	if a.Unknown || b.Unknown {
		c.recordScalarBuiltinClaims(name, x.Line, x.Col)
		return UnknownType(), true
	}
	at, bt := typeHead(a.String()), typeHead(b.String())
	if at != bt || (at != "Int" && at != "String") {
		e := belayerr.TypeMismatch(x.Line, x.Col,
			a.String()+" and "+b.String(), "two values of the same Ordered type", x.Line, x.Col)
		e.Hints = append(e.Hints,
			"`"+name+"` is generic over Ordered: Int and String (byte-lexicographic) today",
			"both arguments must share one type; map or convert first")
		c.add(e)
		return UnknownType(), true
	}
	c.recordScalarBuiltinClaims(name, x.Line, x.Col)
	fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: name, Line: x.Line, Col: x.Col})
	return a, true
}

// recordScalarBuiltinClaims attaches the at_most-pattern summary claims for one
// scalar builtin family. The identities hold for every total order; the
// decision is the bounded two-case split `a < b` / `b <= a` (trichotomy with
// equality folded into the second branch), so the status is Proven with that
// reason. Deduped per family: the claim is about the builtin, not each call.
func (c *checker) recordScalarBuiltinClaims(name string, line, col int) {
	if c.builtinClaims[name] {
		return
	}
	c.builtinClaims[name] = true
	op := "<="
	if name == "max" {
		op = ">="
	}
	claims := []string{
		"ensures " + name + "(a, b) " + op + " a and " + name + "(a, b) " + op + " b",
		"ensures " + name + "(a, b) == a or " + name + "(a, b) == b",
		"ensures " + name + "(" + name + "(a, b), c) == " + name + "(a, " + name + "(b, c))",
	}
	for _, claim := range claims {
		c.contractClaims = append(c.contractClaims, ContractClaim{
			Function: name,
			Claim:    claim,
			Line:     line,
			Col:      col,
			Status:   ClaimProven,
			Reason:   "decided by the two-case total-order split (a < b, b <= a)",
		})
	}
}

// isOrderedElement reports whether a List element type is in the runtime's
// pinned Ordered fragment (EG-3): Int and String's byte-lexicographic `<`. A
// user `impl Ordered` type satisfies the interface statically but has no
// compiled comparison, so it is deliberately outside this predicate.
func isOrderedElement(t Type) bool {
	if t.Unknown {
		return false
	}
	head := typeHead(t.String())
	return head == builtins.Int || head == builtins.String
}

// isSortableElement reports whether a List element type is in the sort domain:
// the Ordered scalars whose comparisons compose (Int, String, Bool, Decimal).
func isSortableElement(t Type) bool {
	if t.Unknown {
		return false
	}
	switch typeHead(t.String()) {
	case "Int", "String", "Bool", "Decimal":
		return true
	}
	return false
}

func (c *checker) checkBuiltinMethodOn(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, callee, method string, recvType Type) (Type, bool) {
	// The identity proof is sealed, so its only method surface is the read-only
	// role reader: an authorization check must be able to name the role it was
	// handed. `p.role()` returns that role as a String; any other spelling is a
	// type error, matching the interpreter's loud refusal.
	if principalTypeInfo(recvType.String()).OK {
		fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: callee, Line: x.Line, Col: x.Col})
		line, col := exprPos(x.Callee)
		if method != "role" {
			e := belayerr.TypeMismatch(line, col,
				"Principal."+method, "a built-in method of Principal", line, col)
			e.Hints = append(e.Hints,
				"available methods on `Principal`: role",
				"a Principal is a sealed proof value; `p.role()` is the only operation")
			c.add(e)
			return UnknownType(), true
		}
		if len(x.Args) != 0 {
			e := belayerr.TypeMismatch(line, col,
				strconv.Itoa(len(x.Args))+" argument(s)", "0 argument(s)", line, col)
			e.Hints = append(e.Hints,
				"signature: `role() -> String`",
				"`role` takes no arguments")
			c.add(e)
			return StringType(), true
		}
		return StringType(), true
	}
	if typeHead(recvType.Text) == "Decimal" {
		// NT-1: the only named scale conversion. The target scale must be a
		// literal (it is a type-level fact); there is no implicit widening.
		if method != "to_scale" {
			line, col := exprPos(x.Callee)
			e := belayerr.TypeMismatch(line, col, recvType.Text+"."+method,
				"a Decimal method", line, col)
			e.Hints = append(e.Hints, "available method on `Decimal`: `to_scale(n)`")
			c.add(e)
			return UnknownType(), true
		}
		if len(x.Args) != 1 {
			c.add(belayerr.TypeMismatch(x.Line, x.Col,
				strconv.Itoa(len(x.Args))+" argument(s)", "1 argument(s)", x.Line, x.Col))
			return UnknownType(), true
		}
		n, ok := intLiteralValue(x.Args[0])
		if !ok || n < 0 {
			line, col := exprPos(x.Args[0])
			c.add(belayerr.TypeMismatch(line, col, "a non-literal scale",
				"a literal scale, e.g. `to_scale(3)`", line, col))
			return UnknownType(), true
		}
		fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: callee, Line: x.Line, Col: x.Col})
		return Type{Text: "Decimal<" + strconv.FormatInt(n, 10) + ">"}, true
	}
	if !builtins.IsRecv(recvType.Text) {
		// htmx-door chain (increment 3): `html` is the FIRST taint-consuming
		// builtin. On a Tainted<String> receiver it returns a clean String — the
		// escape IS the decontamination, so the result may flow into a render
		// sink (Hx.fragment) without further proof. Every other String method
		// keeps the ordinary rule below: a Tainted receiver is not a built-in
		// receiver, so the taint cannot be silently dropped.
		if method == "html" {
			if inner, ok := recvType.TaintedInner(); ok && inner.Text == builtins.String {
				fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: callee, Line: x.Line, Col: x.Col})
				if len(x.Args) != 0 {
					line, col := exprPos(x.Callee)
					e := belayerr.TypeMismatch(line, col,
						strconv.Itoa(len(x.Args))+" argument(s)", "0 argument(s)", line, col)
					e.Hints = append(e.Hints,
						"signature: `html() -> String`",
						"the escape takes no arguments")
					c.add(e)
					return StringType(), true
				}
				return StringType(), true
			}
		}
		// Not a built-in receiver: the caller must resolve the call as a
		// capability, foreign, namespace, or (generic) function call.
		return UnknownType(), false
	}
	fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: callee, Line: x.Line, Col: x.Col})

	m, found := builtins.Lookup(recvType.Text, method)
	if !found {
		line, col := exprPos(x.Callee)
		e := belayerr.TypeMismatch(line, col,
			recvType.Text+"."+method,
			"a built-in method of "+recvType.Text, line, col)
		e.Hints = append(e.Hints,
			"available methods on `"+recvType.Text+"`: "+strings.Join(builtins.Names(recvType.Text), ", "),
			"built-in methods resolve on the receiver's type (`"+recvType.Text+"`), not on a capability")
		c.add(e)
		return UnknownType(), true
	}

	if len(x.Args) != len(m.Params) {
		line, col := exprPos(x.Callee)
		e := belayerr.TypeMismatch(line, col,
			strconv.Itoa(len(x.Args))+" argument(s)",
			strconv.Itoa(len(m.Params))+" argument(s)", line, col)
		e.Hints = append(e.Hints,
			"signature: `"+m.Signature()+"`",
			"built-in method calls are positional")
		c.add(e)
		return Type{Text: m.Return}, true
	}

	// Collection-specific checks that the parametric table alone cannot
	// express: sum aggregates Int elements, and a literal index against a
	// list of statically known length is decided now (the division
	// precedent: static when provable, runtime check otherwise).
	recvExpr, hasRecv := builtinReceiverExpr(x.Callee)
	if recvType.IsList() {
		elem, _ := recvType.ListElem()
		switch method {
		case "sum", "avg":
			// IT-3: the numeric aggregate family is Int-valued. `avg` is
			// truncating integer division (Q6); there is no decimal type in
			// this arc, so the element constraint is the same.
			if !elem.IsUnknown() && elem.Text != builtins.Int {
				line, col := exprPos(x.Callee)
				e := belayerr.TypeMismatch(line, col, "List<"+elem.String()+">", "List<Int>", line, col)
				e.Hints = append(e.Hints,
					"`"+method+"()` aggregates Int elements",
					"map to Int first, or use `count()` for cardinality")
				c.add(e)
			}
		case "min", "max":
			// EG-3 generalizes the existing List aggregates to the Ordered
			// fragment the runtime can compare: Int and String's byte order.
			// A user `impl Ordered` type is not runtime-comparable yet, so it is
			// refused honestly rather than dispatched to a comparison that
			// cannot exist in C.
			if !elem.IsUnknown() && !isOrderedElement(elem) {
				line, col := exprPos(x.Callee)
				e := belayerr.TypeMismatch(line, col, "List<"+elem.String()+">", "List<Int> or List<String>", line, col)
				e.Hints = append(e.Hints,
					"`"+method+"()` orders Int or String elements (the runtime-pinned Ordered fragment)",
					"a user `impl Ordered` type needs a compiled comparison; that is future work",
					"map the elements to Int or String first")
				c.add(e)
			}
		case "sort":
			// The family arc: sort orders the Ordered domain (Int/String/Bool/
			// Decimal, composing the per-type comparisons). Record-element
			// sorting (sort_by) is a named future.
			if !elem.IsUnknown() && !isSortableElement(elem) {
				line, col := exprPos(x.Callee)
				e := belayerr.TypeMismatch(line, col, "List<"+elem.String()+">", "List<Ordered>", line, col)
				e.Hints = append(e.Hints,
					"`sort()` orders Int, String, Bool, or Decimal elements",
					"record-element sorting (`sort_by`) is a named future")
				c.add(e)
			}
		case "first":
			if hasRecv {
				if n, ok := listLiteralLen(scope, recvExpr); ok && n == 0 {
					line, col := exprPos(x.Callee)
					e := belayerr.TypeMismatch(line, col, "index 0", "a non-empty list", line, col)
					e.Hints = append(e.Hints, "`first()` on an empty list returns `Result.err(LookupError.empty)` at run time")
					c.add(e)
				}
			}
		case "join":
			// M17b: join concatenates a `List<String>`. The parametric table
			// cannot express the element constraint, so it is checked here.
			if !elem.IsUnknown() && elem.Text != builtins.String {
				line, col := exprPos(x.Callee)
				e := belayerr.TypeMismatch(line, col, "List<"+elem.String()+">", "List<String>", line, col)
				e.Hints = append(e.Hints,
					"`join(sep)` concatenates a `List<String>`",
					"map the elements to String first (`[x.to_str() for x in xs]`), or use `sum()` for Int totals")
				c.add(e)
			}
		case "get":
			if hasRecv && len(x.Args) == 1 {
				if idx, ok := intLiteralValue(x.Args[0]); ok {
					if n, known := listLiteralLen(scope, recvExpr); known && (idx < 0 || idx >= int64(n)) {
						line, col := exprPos(x.Args[0])
						e := belayerr.TypeMismatch(line, col,
							"index "+strconv.FormatInt(idx, 10),
							"a valid index 0.."+strconv.Itoa(n-1), line, col)
						e.Hints = append(e.Hints,
							"index out of bounds: the list length is known to be "+strconv.Itoa(n),
							"a symbolic index returns `Result.err(LookupError.out_of_bounds)` at run time")
						c.add(e)
					}
				}
			}
		}
	}

	for i, arg := range x.Args {
		want := Type{Text: m.Params[i]}
		where := "argument " + strconv.Itoa(i+1) + " to `" + m.Signature() + "`"
		got := c.checkExpr(fs, scope, arg, want, where)
		c.expectType(scope, m.Name, arg, got, want, "signature: `"+m.Signature()+"`")
	}
	return Type{Text: m.Return}, true
}

// checkChainedMethod resolves a chained field-then-method call, `r.xs.len()`.
// The intermediate field path is resolved against declared types by the same
// walk a field read uses, so a field typo is an honest check-time diagnostic.
// A resolved built-in receiver is typed through the shared table; a declared
// struct/enum receiver has no methods and is refused; anything opaque or
// undeclared (a law over a foreign/opaque value, `e.by.has_provenance()`)
// keeps the pre-existing opaque handling untouched.
func (c *checker) checkChainedMethod(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, sym *syntax.SymExpr, callee string) (Type, bool) {
	head, rest, tail := splitHead(sym.Name)
	if !tail || !strings.Contains(rest, ".") {
		return UnknownType(), false
	}
	if _, ok := scope.Lookup(head); !ok {
		// A module or type qualifier, not a value path. Qualified calls were
		// already offered to checkQualifiedCall; namespace spelling keeps its
		// existing handling.
		return UnknownType(), false
	}
	segs := strings.Split(rest, ".")
	method := segs[len(segs)-1]
	path := head + "." + strings.Join(segs[:len(segs)-1], ".")
	recvType := c.fieldAccessType(scope, path, x.Line, x.Col)
	if builtins.IsRecv(recvType.Text) {
		if typ, handled := c.checkBuiltinMethodOn(fs, scope, x, callee, method, recvType); handled {
			return typ, true
		}
	}
	if recvType.Unknown {
		// The path did not resolve to a declared shape. Either the receiver is
		// opaque (the call stays opaque) or a declared struct is missing the
		// named field, which fieldAccessType already reported; in both cases
		// the existing paths below own the call.
		return UnknownType(), false
	}
	shape := recvType
	if inner, ok := shape.TaintedInner(); ok {
		shape = inner
	}
	if td := c.types[typeHead(shape.Text)]; td != nil && (td.Kind == "struct" || td.Kind == "enum") {
		line, col := exprPos(x.Callee)
		e := belayerr.TypeMismatch(line, col,
			recvType.Text+"."+method, "a method of a declared type", line, col)
		e.Hints = append(e.Hints,
			"`"+recvType.Text+"` is a declared "+td.Kind+"; fields are read with `.name` and declared types have no methods",
			"call a built-in method on the field value itself, e.g. `r.xs.len()`")
		c.add(e)
		return UnknownType(), true
	}
	return UnknownType(), false
}

// builtinReceiverExpr returns the receiver expression of a built-in method
// callee, when it is directly available (a dotted symbol's head, or a field
// callee's receiver). It is used for the static bounds check on literal lists.
func builtinReceiverExpr(callee syntax.BodyExpr) (syntax.BodyExpr, bool) {
	switch x := callee.(type) {
	case *syntax.SymExpr:
		head, rest, tail := splitHead(x.Name)
		if !tail || strings.Contains(rest, ".") {
			return nil, false
		}
		return &syntax.SymExpr{Name: head, Line: x.Line, Col: x.Col}, true
	case *syntax.FieldBodyExpr:
		return x.Recv, true
	}
	return nil, false
}

// listLiteralLen returns the length of a list literal, following a single
// same-scope `let` binding to its initializer. ok is false when the length is
// not statically known; the runtime check is then the honest fallback.
func listLiteralLen(scope *Scope, e syntax.BodyExpr) (int, bool) {
	switch x := unparen(e).(type) {
	case *syntax.ListExpr:
		return len(x.Elems), true
	case *syntax.SymExpr:
		if strings.Contains(x.Name, ".") {
			return 0, false
		}
		if sym, ok := scope.Lookup(x.Name); ok && sym.Value != nil {
			return listLiteralLen(scope, sym.Value)
		}
	}
	return 0, false
}

// intLiteralValue reads an integer literal body expression, folding unary
// negation over a literal. A negative size is written `-1` (a UnaryExpr, not a
// LitBodyExpr), so without this fold a negative literal would look symbolic and
// escape the check-time allocation guard.
func intLiteralValue(e syntax.BodyExpr) (int64, bool) {
	switch x := unparen(e).(type) {
	case *syntax.UnaryExpr:
		if x.Op != "-" {
			return 0, false
		}
		n, ok := intLiteralValue(x.Operand)
		if !ok {
			return 0, false
		}
		return -n, true
	case *syntax.LitBodyExpr:
		if x.Kind != syntax.LitInt {
			return 0, false
		}
		n, err := strconv.ParseInt(x.Text, 10, 64)
		if err != nil {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

// builtinCallee classifies a callee as a built-in method call. A dotted symbol
// `out.len` is one lexer token: the head resolves in the scope and the tail is
// the method. An explicit field callee `(a ++ b).len` carries its receiver as
// an expression, classified structurally by peekBuiltinType.
func builtinCallee(scope *Scope, callee syntax.BodyExpr) (method string, recv Type, ok bool) {
	switch x := callee.(type) {
	case *syntax.SymExpr:
		head, rest, tail := splitHead(x.Name)
		if !tail || strings.Contains(rest, ".") {
			return "", Type{}, false
		}
		sym, found := scope.Lookup(head)
		if !found {
			return "", Type{}, false
		}
		return rest, sym.Type, true
	case *syntax.FieldBodyExpr:
		rt := peekBuiltinType(scope, x.Recv)
		if rt.Unknown {
			return "", Type{}, false
		}
		return x.Name, rt, true
	}
	return "", Type{}, false
}

// peekBuiltinType infers the type of a receiver expression without emitting
// diagnostics or recording effects. It recognizes exactly the shapes the
// built-in method mechanism needs and answers Unknown for everything else.
func peekBuiltinType(scope *Scope, e syntax.BodyExpr) Type {
	switch x := e.(type) {
	case *syntax.ParenBodyExpr:
		return peekBuiltinType(scope, x.Inner)
	case *syntax.SymExpr:
		if strings.Contains(x.Name, ".") {
			return UnknownType()
		}
		if sym, ok := scope.Lookup(x.Name); ok {
			return sym.Type
		}
		return UnknownType()
	case *syntax.LitBodyExpr:
		if x.Kind == syntax.LitString {
			return StringType()
		}
		if x.Kind == syntax.LitBool {
			return BoolType()
		}
		return IntType()
	case *syntax.InterpStringExpr:
		// An interpolated literal is a String receiver (M17a).
		return StringType()
	case *syntax.UnaryExpr:
		return IntType()
	case *syntax.BinExpr:
		switch x.Op {
		case "++":
			return StringType()
		case "+", "-", "*", "/", "%":
			return IntType()
		case "<", "<=", "==", "!=", "and", "or", "implies":
			return BoolType()
		}
		return UnknownType()
	case *syntax.CallBodyExpr:
		if m, rt, ok := builtinCallee(scope, x.Callee); ok && builtins.IsRecv(rt.Text) {
			if bm, ok := builtins.Lookup(rt.Text, m); ok {
				return Type{Text: bm.Return}
			}
		}
		return UnknownType()
	}
	return UnknownType()
}

// reportHole emits E_HOLE with the expected type and every in-scope symbol
// whose type fits (all of them when the expectation is open). Holes never
// become values: the expression's type is Unknown so one hole does not cascade
// into a type mismatch.
func (c *checker) reportHole(scope *Scope, line, col int, expected Type, where string) {
	var candidates []string
	if !expected.Unknown {
		for _, sym := range scope.Symbols() {
			if Unify(sym.Type, expected) {
				candidates = append(candidates, sym.Name+": "+sym.Type.String())
			}
			if len(candidates) >= 8 {
				break
			}
		}
	}
	c.add(belayerr.Hole(line, col, expected.String(), where, candidates))
}

// splitHead splits a dotted symbol at the first dot.
func splitHead(name string) (head, rest string, hasTail bool) {
	if i := strings.IndexByte(name, '.'); i >= 0 {
		return name[:i], name[i+1:], true
	}
	return name, "", false
}

// secretNames returns the checker's declared secret names, sorted (SE-1 layer
// 4). The resolution set is a name set, so the did-you-mean hint lists the
// candidates in a deterministic order rather than map order.
func (c *checker) secretNames() []string {
	names := make([]string, 0, len(c.secrets))
	for name := range c.secrets {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// isWrapperHeadName reports whether name is a type-wrapper head: the same
// names the taint/secret machinery treats as wrappers (`construct/taint.go`'s
// `taintHead`, `validatedHead`, `secretHead`, mirrored in check's aliases).
// A bare call spelled with one of them is the constructor that does not exist
// (F6): the wrapper lives in a declaration's type, not in call position.
func isWrapperHeadName(name string) bool {
	switch name {
	case taintHead, validatedHead, secretHead:
		return true
	}
	return false
}

// wrapperHeadCtor builds the E_TYPE refusal for a bare call whose callee name
// is a wrapper head (F6), in the shape of belayerr.MethodForm: the message
// states the category defect, the hints name the intended surface. The
// diagnostic is assembled here because the teaching is check-local: no new
// E-code is introduced, and the E_TYPE code carries it like the method-form
// refusal beside which it sits.
func wrapperHeadCtor(line, col int, name string) *belayerr.Err {
	return &belayerr.Err{
		Code: belayerr.EType,
		Line: line,
		Col:  col,
		Msg:  "`" + name + "` is a type wrapper, not a function",
		Hints: []string{
			"`" + name + "<T>` is written in a declaration's type: a value is `" + name + "<T>` because a declared type says so, and there is no constructor call to make",
			"a `Validated<T>` is produced only by a trusted foreign whose declared return type is `Validated<T>` (`foreign trusted ... (raw: Tainted<T>) -> Validated<T>`); there is no in-language validate verb",
			"remove the call: the wrapper lives in the declaration (`raw: Tainted<String>` / `-> Validated<String>`), and the same rule covers `Secret`",
		},
	}
}

// looksLikeTypeName reports whether name begins with an uppercase ASCII letter,
// the Belay convention for type and namespace names. A dotted call whose head
// is not in the environment but is capitalized is treated as a static/type
// call; a lowercase unresolved head is a typo and becomes E_UNMATCHED_WORD.
func looksLikeTypeName(name string) bool {
	if name == "" {
		return false
	}
	return name[0] >= 'A' && name[0] <= 'Z'
}

// exprPos returns the starting position of a body expression.
func exprPos(e syntax.BodyExpr) (int, int) {
	switch x := e.(type) {
	case *syntax.SymExpr:
		return x.Line, x.Col
	case *syntax.AtomExpr:
		return x.Line, x.Col
	case *syntax.LitBodyExpr:
		return x.Line, x.Col
	case *syntax.InterpStringExpr:
		return x.Line, x.Col
	case *syntax.CallBodyExpr:
		return x.Line, x.Col
	case *syntax.FieldBodyExpr:
		return x.Line, x.Col
	case *syntax.NamedArgExpr:
		return x.Line, x.Col
	case *syntax.UpdateExpr:
		return x.Line, x.Col
	case *syntax.HoleExpr:
		return x.Line, x.Col
	case *syntax.BinExpr:
		return x.Line, x.Col
	case *syntax.UnaryExpr:
		return x.Line, x.Col
	case *syntax.IfExpr:
		return x.Line, x.Col
	case *syntax.WhenExpr:
		return x.Line, x.Col
	case *syntax.DispatchStmt:
		return x.Line, x.Col
	case *syntax.ParenBodyExpr:
		return exprPos(x.Inner)
	}
	return 1, 1
}
