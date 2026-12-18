package check

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// Obligation is one unproven claim surfaced as a NAMED work item (M33). The
// obligations list is the agent's work list: `belay check --obligations`
// writes it to obligations.json, and the agent loop consumes it as the output
// contract between the fast gate and the next action. Nothing new is analysed
// here — the list is a stable projection of the z3-free contract claims and the
// construction-site FieldChecks the checker already records.
type Obligation struct {
	// Surface is `file:line` — where the claim lives, in the form an agent
	// can open directly.
	Surface string `json:"surface"`
	// Kind is one of "contract", "law", or "field-claim-guard". It is the
	// classification logs group by; the diagnostic ID is the other half
	// (M33 batch 3).
	Kind string `json:"kind"`
	// Claim is the claim text exactly as the checker rendered it (the same
	// text `belay proof` and the runtime guard use).
	Claim string `json:"claim"`
	// Reason is the checker's honest explanation of why it did not decide
	// the claim. Empty only for a FieldCheck, where the reason is implicit:
	// the local prover could not establish it.
	Reason string `json:"reason"`
	// Decide names what would decide it — the shortest honest next move.
	Decide string `json:"what_would_decide_it"`
	// The grant-request fields are populated only when Kind is ObligationGrant
	// (M42). They are the machine-readable half of "the agent can request but
	// never grant": what authority is needed, where it applies, and a stable
	// id the human conversation can cite.
	RequestID  string `json:"request_id,omitempty"`
	Capability string `json:"capability,omitempty"`
	Scope      string `json:"scope,omitempty"`
	// Status appears only on advisory rows (L2). Its only current value is
	// "advisory": the row explains what a declaration does NOT do and is not
	// work. Unproven rows omit the field, so absence means work and presence
	// means vocabulary. This is the obligations.json vocabulary's first named
	// additive addition: the value set may grow, and a consumer must treat an
	// unknown status as advisory-shaped (green, no action), never as an error.
	Status string `json:"status,omitempty"`
}

// Obligation kinds. They are stable strings: the agent loop and any telemetry
// group by them, so they never change once shipped.
const (
	ObligationContract   = "contract"
	ObligationLaw        = "law"
	ObligationFieldGuard = "field-claim-guard"
	// ObligationRuntime is a check the runtime must perform because the
	// property is not statically decidable. M36b's `live(p)` (session expiry)
	// is the first entry: it is recorded so it is never silently skipped.
	ObligationRuntime = "runtime"
	// ObligationGrant is a structured AUTHORITY REQUEST (M42). It is not a
	// proof obligation: the program needs a capability the human has not
	// granted yet. The agent may emit the request; only the human can satisfy
	// it (a `.belay-policy` or `.belay-audit` grant).
	ObligationGrant = "grant"
)

// ObligationsForFile projects one checked file's advisory records into the
// agent's work list. Only claims the checker did NOT decide are included:
// proven claims need no action, and a decided violation is a diagnostic (exit
// 2), not an obligation — the gate already failed. Every unproven contract or
// law claim, and every recorded runtime field guard, appears exactly once.
// ClaimAdvisory rows (L2) are also carried: they are not work, and the row's
// status field says so — an agent iterating the list must skip them, a
// reader of check output still sees the vocabulary advisory.
//
// The order is deterministic: contract/law claims in declaration order, then
// construction guards in body order, exactly as the checker walked them.
func ObligationsForFile(name string, res *Result) []Obligation {
	if res == nil {
		return nil
	}
	out := make([]Obligation, 0, len(res.Claims))
	// A `scoped_to` claim is discharged BY SCOPE when the body derived a scope
	// from the Principal (M36b provenance elaboration). Suppress exactly that
	// obligation; the provider's filter correctness remains the audit boundary.
	scopeProven := make(map[string]bool)
	if res.Summary != nil {
		for _, fn := range res.Summary.Functions {
			if len(fn.ScopeProven) > 0 {
				scopeProven[fn.Name] = true
			}
		}
	}
	for _, c := range res.Claims {
		advisory := c.Status == ClaimAdvisory
		if c.Status != ClaimUnproven && !advisory {
			continue
		}
		if scopeProven[c.Function] && strings.Contains(c.Claim, "scoped_to") {
			continue
		}
		kind := ObligationContract
		if strings.HasPrefix(c.Function, "law ") {
			kind = ObligationLaw
		}
		o := Obligation{
			Surface: surface(name, c.Line, c.Col),
			Kind:    kind,
			Claim:   c.Claim,
			Reason:  c.Reason,
			Decide:  decideForUnproven(kind, c.Reason),
		}
		if advisory {
			// L2: an advisory row is vocabulary, not work. Its next move is
			// honest about that: there is nothing to decide, and the one way
			// to give the binding force is an `ensures` on a bound function.
			o.Status = string(ClaimAdvisory)
			o.Decide = "none; add an `ensures` line to a bound function to give the binding conformance force"
		}
		out = append(out, o)
	}
	if res.Summary == nil {
		return out
	}
	for _, fn := range res.Summary.Functions {
		for _, live := range fn.LiveObligations {
			out = append(out, Obligation{
				Surface: surface(name, live.Line, live.Col),
				Kind:    ObligationRuntime,
				Claim:   "live(" + live.Principal + ": Principal<" + live.Role + ">)",
				Reason:  "time-dependent: session expiry is not statically decidable",
				Decide:  "the harness re-checks expiry at every identity-bound call; failure is AuthError.expired or a fail-closed abort",
			})
		}
		for _, fc := range fn.FieldChecks {
			out = append(out, Obligation{
				Surface: surface(name, fc.Line, fc.Col),
				Kind:    ObligationFieldGuard,
				Claim:   fc.Claim,
				Reason:  "not decided locally at the construction site; a runtime guard enforces it",
				Decide:  decideForUnproven(ObligationFieldGuard, ""),
			})
		}
	}
	return out
}

// surface renders `file:line`. The column is deliberately omitted: obligations
// are work items, and a line is the unit an agent edits. The internal records
// keep the column for the runtime guard.
func surface(name string, line, _ int) string {
	if line <= 0 {
		return name
	}
	return fmt.Sprintf("%s:%d", name, line)
}

// decideForUnproven states the shortest honest next move for one obligation.
// It never suggests weakening the claim: the list says how to prove it, not how
// to talk the checker out of it.
func decideForUnproven(kind, reason string) string {
	switch kind {
	case ObligationLaw:
		return "run `belay proof`; a bound or a lemma may bring it into the fragment"
	case ObligationFieldGuard:
		return "establish it from the caller's `requires` or the `when` branch that proves it (the runtime guard is the fallback)"
	default:
		// A contract claim is decided by the solver gate. When the fast
		// prover's reason names an unbounded/overflow-possible term, the
		// checker can also decide it once the input is bounded, so name the
		// cheaper door first.
		if strings.Contains(reason, "unbounded") || strings.Contains(reason, "not decided") {
			return "bound the input via `requires`, or run `belay proof`"
		}
		return "run `belay proof`"
	}
}

// GrantRequests derives the M42 authority requests for one checked project.
// Each request is plain-language and machine-derived: the reason names the
// route, function, or foreign the program itself declares and the scope names
// the world, roots, or foreign the authority would cover. Nothing here reads
// agent prose and nothing here grants anything.
//
// The three sources are:
//   - `--fs-real`: the selected world declares fs roots and the program uses
//     the fs capability (or a call requires it), but the human policy has not
//     pre-authorized real-fs I/O;
//   - `.belay-audit`: a `foreign trusted` declaration has no matching
//     declaration hash (or a stale one);
//   - `fs_root`: a literal fs path escapes every declared root, so real I/O
//     would be E_FS_CONFINE even with `--fs-real`. The request asks the human
//     to widen the world's declared boundary; it does not claim the current
//     boundary can be overridden.
func GrantRequests(p *Project, pol Policy) []Obligation {
	out := make([]Obligation, 0)
	if p == nil {
		return out
	}
	seen := make(map[string]bool)
	add := func(o Obligation) {
		key := o.Capability + "\x00" + o.Scope
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, o)
	}
	for _, o := range fsGrantRequests(p, pol) {
		add(o)
	}
	for _, o := range auditGrantRequests(p, pol) {
		add(o)
	}
	return out
}

// grantNeed is one authority need in the shape the two grant tiers match.
type grantNeed struct {
	Capability string
	Scope      string
}

// grantNeeds lists every authority need the program actually has, whether or
// not a grant covers it. GrantRequests filters this list; UnusedGrantTokens
// matches tokens against it.
func grantNeeds(p *Project) []grantNeed {
	if p == nil {
		return nil
	}
	var out []grantNeed
	world := p.World
	if world == "" {
		world = "demo"
	}
	if info, ok := p.Worlds.Get(world); ok && len(info.FSRoots) > 0 {
		uses := fsUses(p)
		if len(uses) > 0 {
			roots := fsRootLabels(info.FSRoots)
			out = append(out, grantNeed{Capability: "--fs-real", Scope: "world " + world + ": " + strings.Join(roots, ", ")})
			if escaped, _ := fsEscapedPath(uses, roots); escaped != "" {
				out = append(out, grantNeed{Capability: "fs_root", Scope: "world " + world + ": " + escaped})
			}
		}
	}
	for _, pf := range p.Files {
		for _, d := range pf.decls {
			if d.foreign != nil && d.foreign.Trusted {
				out = append(out, grantNeed{Capability: "trusted foreign", Scope: d.foreign.Name})
			}
		}
	}
	return out
}

// GrantRequestForPolicyFlag builds the request artifact for a governed flag
// the command line selected without a policy grant. `belay check` writes it
// when `--obligations` is set and enforcement aborts before a project loads.
func GrantRequestForPolicyFlag(surface, flag string) Obligation {
	reason := "the invocation selects `" + flag + "`, which the human-owned `.belay-policy` has not pre-authorized"
	return newGrantObligation(
		surface,
		flag,
		"project policy",
		reason,
		"grant "+flag,
		"ask the human to add `grant "+flag+"` to .belay-policy (human-owned, above the source)",
	)
}

// newGrantObligation is the one constructor for the grant kind. request_id is
// a deterministic hash of (capability, scope, reason), deliberately excluding
// paths and line numbers: the same program yields the same id even when the
// working directory or a comment shifts.
func newGrantObligation(surface, capability, scope, reason, claim, decide string) Obligation {
	return Obligation{
		Surface:    surface,
		Kind:       ObligationGrant,
		Claim:      claim,
		Reason:     reason,
		Decide:     decide,
		RequestID:  grantRequestID(capability, scope, reason),
		Capability: capability,
		Scope:      scope,
	}
}

// grantRequestID is the stable id a human conversation cites. Eight bytes of
// SHA-256 are enough to distinguish requests in one program's work list while
// staying short enough to paste into a chat.
func grantRequestID(capability, scope, reason string) string {
	sum := sha256.Sum256([]byte(capability + "\x00" + scope + "\x00" + reason))
	return "req-" + hex.EncodeToString(sum[:8])
}

// fsGrantUse is one declaration that needs real-fs authority. It records the
// program's own words (declaration name, fs verbs, literal paths) so the
// request reason is derived from source, not supplied by an agent.
type fsGrantUse struct {
	file    string
	kind    string
	name    string
	methods []string
	paths   []string
	line    int
	target  string // callee for an unsatisfied FsCapability requirement
}

// fsGrantRequests derives the real-fs requests. A world without roots has no
// real-fs tier, so no grant is requested. A policy that grants `--fs-real`
// already satisfies the authority need.
func fsGrantRequests(p *Project, pol Policy) []Obligation {
	world := p.World
	if world == "" {
		world = "demo"
	}
	info, ok := p.Worlds.Get(world)
	if !ok || len(info.FSRoots) == 0 {
		return nil
	}
	uses := fsUses(p)
	if len(uses) == 0 {
		return nil
	}
	first := uses[0]
	roots := fsRootLabels(info.FSRoots)
	scope := "world " + world + ": " + strings.Join(roots, ", ")
	reason := fsGrantReason(first, roots)
	claim := "grant --fs-real"
	decide := "ask the human to add `grant --fs-real` to .belay-policy (human-owned, above the source), then run with `--fs-real`"

	var out []Obligation
	if !pol.Covers("--fs-real", scope) {
		out = append(out, newGrantObligation(surface(first.file, first.line, 0), "--fs-real", scope, reason, claim, decide))
	}

	// A literal path outside every root is a separate, non-overridable need:
	// the human must declare the boundary before real I/O can reach it. Keep
	// this request honest rather than implying `--fs-real` alone would fix it.
	if escaped, where := fsEscapedPath(uses, roots); escaped != "" {
		escapeScope := "world " + world + ": " + escaped
		if !pol.Covers("fs_root", escapeScope) {
			escapeReason := "the " + fsUseLabel(where) + " accesses `" + escaped + "`, which is outside the world's declared root " + roots[0] + "; real-fs I/O would be E_FS_CONFINE"
			out = append(out, newGrantObligation(
				surface(where.file, where.line, 0),
				"fs_root",
				escapeScope,
				escapeReason,
				"declare fs_root for "+escaped,
				"ask the human to declare the needed root in world `"+world+"` (or move the path inside an existing root); --fs-real cannot widen a declared boundary",
			))
		}
	}
	return out
}

// fsGrantReason renders the plain-language reason from the program's own
// declaration and fs calls. Example: "the report route reads `notes/report.txt`
// under the world's `data/` root".
func fsGrantReason(u fsGrantUse, roots []string) string {
	label := fsUseLabel(u)
	root := roots[0]
	if len(u.methods) == 0 && u.target != "" {
		return "the " + label + " calls `" + u.target + "`, which requires `FsCapability`; the program has no source for that authority"
	}
	verbs := fsVerbPhrase(u.methods)
	where := "under the world's `" + root + "` root"
	if len(roots) > 1 {
		where = "under the world's declared roots (" + strings.Join(roots, ", ") + ")"
	}
	if len(u.paths) == 0 {
		return "the " + label + " " + verbs + " real filesystem data " + where
	}
	return "the " + label + " " + verbs + " " + quoteList(u.paths) + " " + where
}

// fsUseLabel names the declaration for a reason: "report route", "main
// function".
func fsUseLabel(u fsGrantUse) string {
	switch u.kind {
	case "route":
		return u.name + " route"
	case "call":
		return u.name + " function"
	default:
		return u.name + " function"
	}
}

// fsVerbPhrase turns the ordered verb set into a readable clause.
func fsVerbPhrase(methods []string) string {
	if len(methods) == 0 {
		return "uses"
	}
	verbs := make([]string, 0, len(methods))
	for _, m := range methods {
		if v, ok := fsVerbWord[m]; ok {
			verbs = append(verbs, v)
		} else {
			verbs = append(verbs, "uses fs."+m)
		}
	}
	switch len(verbs) {
	case 1:
		return verbs[0]
	case 2:
		return verbs[0] + " and " + verbs[1]
	default:
		return strings.Join(verbs[:len(verbs)-1], ", ") + ", and " + verbs[len(verbs)-1]
	}
}

var fsVerbWord = map[string]string{
	"read":   "reads",
	"write":  "writes",
	"exists": "checks",
	"list":   "lists",
	"delete": "deletes",
}

var fsMethodSet = map[string]bool{
	"read": true, "write": true, "exists": true, "list": true, "delete": true,
}

// fsUses walks every declaration body and collects the fs calls whose receiver
// is a parameter carrying FsRead/FsWrite. It also folds in unsatisfied
// FsCapability call requirements, the E_NO_CAP form of a governed-head need.
func fsUses(p *Project) []fsGrantUse {
	var out []fsGrantUse
	for _, pf := range p.Files {
		for _, d := range pf.decls {
			if d.fn == nil || d.fn.Body == nil {
				continue
			}
			receivers := fsReceivers(d.fn.Params, p.Auth)
			if len(receivers) == 0 {
				continue
			}
			var methods, paths []string
			walkBody(d.fn.Body, func(call *syntax.CallBodyExpr) {
				head, method, ok := fsCallParts(call)
				if !ok || !receivers[head] || !fsMethodSet[method] {
					return
				}
				methods = appendUnique(methods, method)
				if path, ok := literalStringArg(call, 0); ok {
					paths = appendUnique(paths, path)
				}
			})
			if len(methods) == 0 && len(paths) == 0 {
				continue
			}
			out = append(out, fsGrantUse{
				file:    pf.Name,
				kind:    d.kind,
				name:    d.name,
				methods: methods,
				paths:   paths,
				line:    d.site.Line,
			})
		}
	}
	if p.Summary == nil {
		return out
	}
	for _, rc := range p.Summary.Calls {
		for _, req := range rc.Requirements {
			if req.Satisfied || !isFsAuthority(req.Required, p.Auth) {
				continue
			}
			out = append(out, fsGrantUse{
				file:   rc.File,
				kind:   "call",
				name:   rc.Caller,
				line:   req.Line,
				target: rc.Call.Callee,
			})
			break
		}
	}
	return out
}

// fsReceivers returns the in-scope parameter names whose declared authority
// carries FsRead or FsWrite.
func fsReceivers(params []syntax.Param, auth *AuthorityTable) map[string]bool {
	out := make(map[string]bool)
	if auth == nil {
		return out
	}
	for _, param := range params {
		if isFsAuthority(FromSyntax(param.Type), auth) {
			out[param.Name] = true
		}
	}
	return out
}

// isFsAuthority reports whether a type's head is FsCapability or its interface
// closure includes FsRead/FsWrite. The interface test keeps a user-narrowed
// capability alias governed too.
func isFsAuthority(t Type, auth *AuthorityTable) bool {
	if auth == nil {
		return false
	}
	head, _ := splitTypeApp(t.Text)
	if head == "FsCapability" {
		return true
	}
	if cap := auth.Caps[head]; cap != nil {
		for _, iface := range cap.Interfaces {
			for _, name := range auth.ClosureOf(iface) {
				if name == "FsRead" || name == "FsWrite" {
					return true
				}
			}
		}
		return false
	}
	if !auth.IsInterface(head) {
		return false
	}
	for _, name := range auth.ClosureOf(head) {
		if name == "FsRead" || name == "FsWrite" {
			return true
		}
	}
	return false
}

// fsCallParts splits a call's callee into receiver and method.
func fsCallParts(call *syntax.CallBodyExpr) (string, string, bool) {
	sym, ok := unparen(call.Callee).(*syntax.SymExpr)
	if !ok {
		return "", "", false
	}
	i := strings.LastIndex(sym.Name, ".")
	if i <= 0 || i == len(sym.Name)-1 {
		return "", "", false
	}
	return sym.Name[:i], sym.Name[i+1:], true
}

// literalStringArg returns the ith argument when it is a plain string literal.
func literalStringArg(call *syntax.CallBodyExpr, i int) (string, bool) {
	if i >= len(call.Args) {
		return "", false
	}
	lit, ok := unparen(call.Args[i]).(*syntax.LitBodyExpr)
	if !ok || lit.Kind != syntax.LitString {
		return "", false
	}
	return lit.Text, true
}

// fsRootLabels renders declared roots for a reason/scope: "./data" -> "data/",
// keeping absolute roots as written.
func fsRootLabels(roots []syntax.FSRoot) []string {
	out := make([]string, 0, len(roots))
	for _, r := range roots {
		p := strings.TrimPrefix(r.Path, "./")
		if p == "" {
			p = "."
		}
		if !strings.HasSuffix(p, "/") {
			p += "/"
		}
		out = append(out, p)
	}
	return out
}

// fsEscapedPath returns the first literal path (and its use) that is plainly
// outside every declared root: an absolute path, a `..` traversal, or a path
// whose cleaned spelling begins above the primary root. Roots are lexically
// compared here; the runtime's openat2 check remains the authority.
func fsEscapedPath(uses []fsGrantUse, roots []string) (string, fsGrantUse) {
	for _, u := range uses {
		for _, path := range u.paths {
			if path == "" {
				continue
			}
			if strings.HasPrefix(path, "/") || strings.HasPrefix(path, "../") || path == ".." || strings.Contains(path, "/../") {
				return path, u
			}
		}
	}
	return "", fsGrantUse{}
}

// auditGrantRequests derives `.belay-audit` requests from trusted foreign
// declarations that have no matching declaration hash. Trust removes the
// sandbox and makes a result statically clean, so the request names the exact
// foreign and the human-owned file; the agent cannot satisfy it.
func auditGrantRequests(p *Project, pol Policy) []Obligation {
	if p == nil || p.allowUnauditedTrusted {
		return nil
	}
	var out []Obligation
	for _, pf := range p.Files {
		for _, d := range pf.decls {
			if d.foreign == nil || !d.foreign.Trusted {
				continue
			}
			name := d.foreign.Name
			if pol.Covers("trusted foreign", name) {
				continue
			}
			grant, ok := p.auditGrants[name]
			reason := ""
			switch {
			case !ok || grant == "":
				reason = "the program declares the trusted foreign `" + name + "`; the audit grant pins its declaration hash"
			case !strings.EqualFold(grant, ForeignHash(d.foreign)):
				reason = "the trusted foreign `" + name + "` no longer matches its audit hash; the human must re-audit the changed declaration"
			default:
				continue
			}
			if name == "go.auth_core" {
				reason = "the program declares the auth foreign `go.auth_core` as trusted; the audit grant pins its declaration hash"
			}
			out = append(out, newGrantObligation(
				surface(pf.Name, d.site.Line, 0),
				"trusted foreign",
				name,
				reason,
				"grant trusted "+name,
				"ask the human to add `trusted "+name+" hash <sha256>` to .belay-audit (human-owned, above the source)",
			))
		}
	}
	return out
}

// walkBody visits every expression in a body, including when/dispatch
// branches. It is the small, local traversal the request derivation needs; it
// does not replace the checker's own walks.
func walkBody(b *syntax.Body, visit func(*syntax.CallBodyExpr)) {
	if b == nil {
		return
	}
	for _, st := range b.Stmts {
		walkExpr(st.Value, visit)
		if st.When != nil {
			walkBody(st.When.Then, visit)
			walkBody(st.When.Else, visit)
		}
		if st.Dispatch != nil {
			for _, c := range st.Dispatch.Cases {
				walkBody(c.Body, visit)
			}
		}
	}
	if b.HasResult {
		walkExpr(b.Result, visit)
	}
}

func walkExpr(e syntax.BodyExpr, visit func(*syntax.CallBodyExpr)) {
	switch x := e.(type) {
	case nil:
		return
	case *syntax.CallBodyExpr:
		visit(x)
		walkExpr(x.Callee, visit)
		for _, a := range x.Args {
			walkExpr(a, visit)
		}
	case *syntax.FieldBodyExpr:
		walkExpr(x.Recv, visit)
	case *syntax.NamedArgExpr:
		walkExpr(x.Value, visit)
	case *syntax.BinExpr:
		walkExpr(x.Left, visit)
		walkExpr(x.Right, visit)
	case *syntax.UnaryExpr:
		walkExpr(x.Operand, visit)
	case *syntax.InterpStringExpr:
		for _, seg := range x.Segs {
			walkExpr(seg.Expr, visit)
		}
	case *syntax.WhenExpr:
		walkBody(x.Then, visit)
		walkBody(x.Else, visit)
	case *syntax.DispatchStmt:
		for _, c := range x.Cases {
			walkBody(c.Body, visit)
		}
	case *syntax.IfExpr:
		walkBody(x.Then, visit)
		walkBody(x.Else, visit)
	case *syntax.ParenBodyExpr:
		walkExpr(x.Inner, visit)
	case *syntax.ListExpr:
		for _, el := range x.Elems {
			walkExpr(el, visit)
		}
	case *syntax.MapExpr:
		for _, entry := range x.Entries {
			walkExpr(entry.Key, visit)
			walkExpr(entry.Value, visit)
		}
	case *syntax.ComprehensionExpr:
		walkExpr(x.Body, visit)
		walkExpr(x.Source, visit)
		walkExpr(x.Where, visit)
	case *syntax.UpdateExpr:
		walkExpr(x.Recv, visit)
		for _, f := range x.Fields {
			walkExpr(f.Value, visit)
		}
	}
}

// appendUnique appends s when absent, preserving first-seen order.
func appendUnique(xs []string, s string) []string {
	for _, x := range xs {
		if x == s {
			return xs
		}
	}
	return append(xs, s)
}

// quoteList renders paths for a reason without pretending to be Belay syntax.
func quoteList(paths []string) string {
	if len(paths) == 0 {
		return "data"
	}
	quoted := make([]string, len(paths))
	for i, p := range paths {
		quoted[i] = "`" + p + "`"
	}
	if len(quoted) == 1 {
		return quoted[0]
	}
	sort.Strings(quoted)
	return strings.Join(quoted[:len(quoted)-1], ", ") + " and " + quoted[len(quoted)-1]
}
