package check

import (
	"sort"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// InterfaceInfo is the checker's view of one capability interface declaration
// (M18a). Read records the `read` modifier: an interface is read-authority only
// when it opts in, so a newly declared interface is write-class by default.
// Extends names the composed interfaces; the transitive closure is the
// interface's method and authority set.
type InterfaceInfo struct {
	Name string
	Read bool
	// Value is true for a Base VALUE-TYPE interface (Ordered): it describes
	// ordinary values, not capability authority. IsAuthority and HeadOf skip
	// it, so a parameter typed Ordered is not world-governed, records no
	// effect, and is not GET-authority.
	Value bool
	// BindsIdentity marks identity-bound authority (M36a). The mark is
	// transitive: a declaration using an interface whose closure contains a
	// marked interface must also take a Principal (R3).
	BindsIdentity bool
	Extends       []string
	Methods       []InterfaceMethodInfo
	Line, Col     int
}

// ParamInfo is one declared parameter of an interface method.
type ParamInfo struct {
	Name string
	Type Type
}

// InterfaceMethodInfo is one method signature declared by an interface. The
// contracts are the obligations an implementation must satisfy and the
// guarantees a caller may assume (assume-guarantee at the type level).
type InterfaceMethodInfo struct {
	Name      string
	Params    []ParamInfo
	Return    Type
	Contracts []syntax.Contract
	Line, Col int
}

// String renders the signature for diagnostics.
func (m InterfaceMethodInfo) String(iface string) string {
	parts := make([]string, len(m.Params))
	for i, p := range m.Params {
		parts[i] = p.Name + ": " + p.Type.String()
	}
	return iface + "." + m.Name + "(" + strings.Join(parts, ", ") + ") -> " + m.Return.String()
}

// canonical renders the signature with types only: parameter names are
// documentation, since calls are positional.
func (m InterfaceMethodInfo) canonical() string {
	parts := make([]string, len(m.Params))
	for i, p := range m.Params {
		parts[i] = p.Type.String()
	}
	return m.Name + "(" + strings.Join(parts, ", ") + ") -> " + m.Return.String()
}

// CapabilityInfo is the checker's view of one capability declaration: a
// capability head bound to the interface set that is its authority.
type CapabilityInfo struct {
	Name       string
	Interfaces []string
	// BindsIdentity is the capability-level opt-in (M36a). It is documentary
	// when the closure already carries the mark and checked when the
	// capability composes only unmarked interfaces.
	BindsIdentity bool
	Line, Col     int
}

// AuthorityTable is the project-wide registry of capability interfaces and
// capability declarations. It is the one source of truth for authority:
// precise capability method typing, capability compatibility (E_NO_CAP), and
// structural GET-safety all read it.
type AuthorityTable struct {
	Ifaces map[string]*InterfaceInfo
	Caps   map[string]*CapabilityInfo
	// Impls records explicit satisfaction declarations (M20): interface name
	// -> implementing type text -> true. Base seeds it with the shipped
	// `impl Ordered for Int` / `impl Ordered for String`; a project's own
	// impls are added as their files are indexed. Satisfaction is declared,
	// never inferred (the ocap rule), so this table is the only source of
	// "type X satisfies interface I" for an ordinary (non-authority) type.
	Impls map[string]map[string]bool
	// ImplContracts records the contracts each explicit impl declares for its
	// methods (M40): interface name -> implementing type -> method name ->
	// contract block. A method's obligation is the union of the interface's
	// promises and every implementor's declared promises, unioned over the
	// authority closure. This is keyed by the DECLARED interface, not by the
	// authority head: a capability head resolves to its closure members below.
	ImplContracts map[string]map[string]map[string][]syntax.Contract
}

// newAuthorityTable returns a table containing the Base interfaces and Base
// capability declarations. Base entries carry no position (Line 0), which is
// how registration diagnostics skip them: Base is trusted.
func newAuthorityTable() *AuthorityTable {
	t := &AuthorityTable{
		Ifaces:        make(map[string]*InterfaceInfo),
		Caps:          make(map[string]*CapabilityInfo),
		Impls:         make(map[string]map[string]bool),
		ImplContracts: make(map[string]map[string]map[string][]syntax.Contract),
	}
	for _, d := range syntax.BaseInterfaces() {
		t.Ifaces[d.Name] = interfaceInfoOf(d, 0, 0)
	}
	for _, d := range syntax.BaseCapabilityDecls() {
		t.Caps[d.Name] = &CapabilityInfo{
			Name:          d.Name,
			Interfaces:    append([]string(nil), d.Interfaces...),
			BindsIdentity: d.BindsIdentity,
		}
	}
	for _, d := range syntax.BaseImpls() {
		t.registerImpl(d.Interface, d.For)
		t.registerImplContracts(d.Interface, d.For, d.Methods)
	}
	return t
}

// registerImpl records that typ explicitly implements iface. It is idempotent.
func (t *AuthorityTable) registerImpl(iface, typ string) {
	if t.Impls == nil {
		t.Impls = make(map[string]map[string]bool)
	}
	m := t.Impls[iface]
	if m == nil {
		m = make(map[string]bool)
		t.Impls[iface] = m
	}
	m[typ] = true
}

// registerImplContracts records the declared contract block of each method an
// explicit impl provides (M40). The first declaration of a given
// (interface, type, method) wins, matching registerImpl and the namespace pass's
// duplicate rule; a later duplicate never silently widens an obligation set.
func (t *AuthorityTable) registerImplContracts(iface, typ string, methods []syntax.ImplMethod) {
	if len(methods) == 0 {
		return
	}
	if t.ImplContracts == nil {
		t.ImplContracts = make(map[string]map[string]map[string][]syntax.Contract)
	}
	byType := t.ImplContracts[iface]
	if byType == nil {
		byType = make(map[string]map[string][]syntax.Contract)
		t.ImplContracts[iface] = byType
	}
	byMethod := byType[typ]
	if byMethod == nil {
		byMethod = make(map[string][]syntax.Contract)
		byType[typ] = byMethod
	}
	for _, m := range methods {
		if _, exists := byMethod[m.Name]; exists {
			continue
		}
		if len(m.Contracts) == 0 {
			continue
		}
		byMethod[m.Name] = append([]syntax.Contract(nil), m.Contracts...)
	}
}

// Implemented reports whether an explicit `impl iface for typ` declaration
// exists. Satisfaction is declared, never inferred, so a type satisfies an
// ordinary interface only through this table. The lookup is exact: `Ordered`
// for `Int` does not make `List<Int>` Ordered unless an impl says so.
func (t *AuthorityTable) Implemented(iface, typ string) bool {
	if t == nil {
		return false
	}
	m := t.Impls[iface]
	if m == nil {
		return false
	}
	return m[typ]
}

// authorityFor indexes Base plus one file's declarations. sites, when present,
// aligns with decls and supplies declaration positions for diagnostics. The
// first declaration of a name wins; duplicates are reported by the namespace
// pass (reportTypeCollisions standalone, checkNames in a project), never
// silently applied twice.
func authorityFor(decls []syntax.Decl, sites []syntax.DeclSite) *AuthorityTable {
	t := newAuthorityTable()
	for i, d := range decls {
		var site syntax.DeclSite
		if i < len(sites) {
			site = sites[i]
		}
		switch x := d.(type) {
		case *syntax.InterfaceDecl:
			if _, exists := t.Ifaces[x.Name]; exists {
				continue
			}
			t.Ifaces[x.Name] = interfaceInfoOf(x, site.Line, site.Col)
		case *syntax.CapabilityDecl:
			if _, exists := t.Caps[x.Name]; exists {
				continue
			}
			t.Caps[x.Name] = &CapabilityInfo{
				Name:          x.Name,
				Interfaces:    append([]string(nil), x.Interfaces...),
				BindsIdentity: x.BindsIdentity,
				Line:          site.Line,
				Col:           site.Col,
			}
		case *syntax.ImplDecl:
			// M20: an ordinary type satisfies an interface through an
			// explicit impl. Register it here so a bound check at a call site
			// can decide `Satisfies(Int, Ordered)`.
			t.registerImpl(x.Interface, x.For)
			// M40: the impl's declared contracts are part of every call
			// obligation for its method, unioned across implementors.
			t.registerImplContracts(x.Interface, x.For, x.Methods)
		}
	}
	return t
}

// mergeAuthority adds every entry other does not already define. It is used to
// build the project-wide table in file order.
func mergeAuthority(dst, other *AuthorityTable) {
	for name, info := range other.Ifaces {
		if _, exists := dst.Ifaces[name]; !exists {
			dst.Ifaces[name] = info
		}
	}
	for name, info := range other.Caps {
		if _, exists := dst.Caps[name]; !exists {
			dst.Caps[name] = info
		}
	}
	for iface, types := range other.Impls {
		for typ := range types {
			dst.registerImpl(iface, typ)
		}
	}
	// Merge impl contracts first-wins, so the project-wide table never widens an
	// obligation set by re-registering a duplicate declaration (M40).
	for iface, byType := range other.ImplContracts {
		for typ, byMethod := range byType {
			for method, contracts := range byMethod {
				if dst.ImplContracts == nil {
					dst.ImplContracts = make(map[string]map[string]map[string][]syntax.Contract)
				}
				t := dst.ImplContracts[iface]
				if t == nil {
					t = make(map[string]map[string][]syntax.Contract)
					dst.ImplContracts[iface] = t
				}
				m := t[typ]
				if m == nil {
					m = make(map[string][]syntax.Contract)
					t[typ] = m
				}
				if _, exists := m[method]; !exists {
					m[method] = append([]syntax.Contract(nil), contracts...)
				}
			}
		}
	}
}

// interfaceInfoOf converts one interface declaration.
func interfaceInfoOf(d *syntax.InterfaceDecl, line, col int) *InterfaceInfo {
	info := &InterfaceInfo{
		Name:          d.Name,
		Read:          d.Read,
		Value:         d.Value,
		BindsIdentity: d.BindsIdentity,
		Extends:       append([]string(nil), d.Extends...),
		Line:          line,
		Col:           col,
	}
	for _, m := range d.Methods {
		mi := InterfaceMethodInfo{
			Name:      m.Name,
			Return:    FromSyntax(m.Return),
			Contracts: append([]syntax.Contract(nil), m.Contracts...),
			Line:      line,
			Col:       col,
		}
		for _, p := range m.Params {
			mi.Params = append(mi.Params, ParamInfo{Name: p.Name, Type: FromSyntax(p.Type)})
		}
		info.Methods = append(info.Methods, mi)
	}
	return info
}

// InterfaceNames returns the declared interface names, sorted.
func (t *AuthorityTable) InterfaceNames() []string {
	out := make([]string, 0, len(t.Ifaces))
	for name := range t.Ifaces {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// IsInterface reports whether name is a declared interface.
func (t *AuthorityTable) IsInterface(name string) bool {
	_, ok := t.Ifaces[name]
	return ok
}

// IsCapability reports whether name is a declared capability head.
func (t *AuthorityTable) IsCapability(name string) bool {
	_, ok := t.Caps[name]
	return ok
}

// Declared reports whether name is declared in the authority vocabulary (an
// interface or a capability head). A value-type interface (Ordered) is
// declared but not authority, so callers that need the authority question
// must use IsAuthority. An undeclared name containing `Capability` is still
// authority-shaped (the M2/M4 rule) but not declared, so its method set stays
// opaque and its GET-safety classification is deny-by-default.
func (t *AuthorityTable) Declared(name string) bool {
	return t.IsInterface(name) || t.IsCapability(name)
}

// IsAuthority reports whether every alternative of typ is an authority type:
// a declared capability interface, a declared capability head, or a legacy
// `*Capability` head with no declaration. A Base VALUE-TYPE interface
// (`Ordered`) is declared but grants no authority, so it is excluded; its
// methods are pure comparisons with no effects. This is the predicate that
// replaces the M2 `IsCapability` name test at every authority-shaped decision
// point.
func (t *AuthorityTable) IsAuthority(typ Type) bool {
	if typ.Unknown {
		return false
	}
	for _, alt := range splitUnion(typ.Text) {
		head, _ := splitTypeApp(alt)
		if head == "" {
			return false
		}
		if info := t.Ifaces[head]; info != nil && info.Value {
			// A value-type interface (Ordered) grants no authority: a
			// parameter typed by it is an ordinary value, not a capability.
			return false
		}
		if !(t.Declared(head) || strings.Contains(head, "Capability")) {
			return false
		}
	}
	return true
}

// HeadOf returns the head of a single-alternative authority type. Unions stay
// unresolved: a method call on a union has no single declared signature.
func (t *AuthorityTable) HeadOf(typ Type) (string, bool) {
	if typ.Unknown {
		return "", false
	}
	alts := splitUnion(typ.Text)
	if len(alts) != 1 {
		return "", false
	}
	head, _ := splitTypeApp(alts[0])
	if head == "" {
		return "", false
	}
	if info := t.Ifaces[head]; info != nil && info.Value {
		return "", false
	}
	if t.Declared(head) || strings.Contains(head, "Capability") {
		return head, true
	}
	return "", false
}

// ClosureOf returns the transitive interface closure of name, including name
// itself, sorted. Undeclared names are skipped (registration diagnostics name
// them).
func (t *AuthorityTable) ClosureOf(name string) []string {
	seen := make(map[string]bool)
	var out []string
	var walk func(string)
	walk = func(n string) {
		if seen[n] {
			return
		}
		seen[n] = true
		info := t.Ifaces[n]
		if info == nil {
			return
		}
		out = append(out, n)
		for _, e := range info.Extends {
			walk(e)
		}
	}
	walk(name)
	sort.Strings(out)
	return out
}

// InterfaceBound reports whether iface's transitive closure contains a
// `binds_identity` interface (M36a). The second result names the marked
// interface that carries the property, for the diagnostic; it is "" when
// unbound. `extends` is the transitivity edge: a capability that composes only
// unmarked interfaces stays unbound unless it opts in itself.
func (t *AuthorityTable) InterfaceBound(iface string) (bool, string) {
	for _, name := range t.ClosureOf(iface) {
		if info := t.Ifaces[name]; info != nil && info.BindsIdentity {
			return true, name
		}
	}
	return false, ""
}

// CapabilityBound reports whether a capability head's authority closure is
// identity-bound. A capability's own `binds_identity` opts in even when its
// composed interfaces are unmarked. A world narrowing the interface set cannot
// remove the mark: the predicate reads the DECLARED capability, not the
// selected world's entry (monotonicity).
func (t *AuthorityTable) CapabilityBound(head string) (bool, string) {
	cap := t.Caps[head]
	if cap == nil {
		return false, ""
	}
	for _, iface := range cap.Interfaces {
		if bound, by := t.InterfaceBound(iface); bound {
			return true, by
		}
	}
	if cap.BindsIdentity {
		return true, head
	}
	return false, ""
}

// RawBound reports whether typ is a raw identity-bound authority type (M36a):
// a capability or interface whose closure carries `binds_identity`. A union is
// bound when any alternative is. Two things are deliberately NOT raw-bound:
//
//   - a scope carrier (`DbScope<S>`), which is self-identifying because the
//     only way to obtain one is from a Principal. The predicate is shaped to
//     accept the M36b scope exemption now, even though the scope verbs do not
//     exist yet;
//   - an undeclared legacy `*Capability` head, which has no declaration and
//     therefore no mark (the M18a/M26 rule: no declaration, no authority).
//
// The second result names the marked interface (or the opting-in capability)
// for the diagnostic.
func (t *AuthorityTable) RawBound(typ Type) (bool, string) {
	if typ.Unknown {
		return false, ""
	}
	for _, alt := range splitUnion(typ.Text) {
		head, _ := splitTypeApp(alt)
		if head == "" {
			continue
		}
		// R4: a scope is a carrier, not a requirement. Accepting the head
		// here keeps the M36b scope work additive.
		if head == "DbScope" {
			continue
		}
		if t.IsCapability(head) {
			if bound, by := t.CapabilityBound(head); bound {
				return true, by
			}
			continue
		}
		if t.IsInterface(head) {
			if bound, by := t.InterfaceBound(head); bound {
				return true, by
			}
		}
	}
	return false, ""
}

// Cycle returns the extends cycle reachable from name as a path ending at the
// repeated name, or nil when the graph is acyclic from name.
func (t *AuthorityTable) Cycle(name string) []string {
	visited := make(map[string]bool)
	var path []string
	var dfs func(string) []string
	dfs = func(n string) []string {
		for i, p := range path {
			if p == n {
				cycle := make([]string, 0, len(path)-i+1)
				cycle = append(cycle, path[i:]...)
				return append(cycle, n)
			}
		}
		if visited[n] {
			return nil
		}
		info := t.Ifaces[n]
		if info == nil {
			return nil
		}
		visited[n] = true
		path = append(path, n)
		for _, e := range info.Extends {
			if c := dfs(e); c != nil {
				return c
			}
		}
		path = path[:len(path)-1]
		return nil
	}
	return dfs(name)
}

// closureNames returns the interface names a method call on head resolves
// through: an interface's closure, or the union of a capability's interface
// closures. Sorted, so lookup is deterministic.
func (t *AuthorityTable) closureNames(head string) []string {
	if cap := t.Caps[head]; cap != nil {
		set := make(map[string]bool)
		for _, n := range cap.Interfaces {
			for _, c := range t.ClosureOf(n) {
				set[c] = true
			}
		}
		out := make([]string, 0, len(set))
		for n := range set {
			out = append(out, n)
		}
		sort.Strings(out)
		return out
	}
	return t.ClosureOf(head)
}

// Method resolves one method of an authority head through its interface
// closure. The first declaration in sorted closure order wins; conflicting
// duplicate signatures are a registration diagnostic, so a capability's method
// table is unambiguous by construction.
func (t *AuthorityTable) Method(head, name string) (InterfaceMethodInfo, bool) {
	for _, iface := range t.closureNames(head) {
		info := t.Ifaces[iface]
		if info == nil {
			continue
		}
		for _, m := range info.Methods {
			if m.Name == name {
				return m, true
			}
		}
	}
	return InterfaceMethodInfo{}, false
}

// closureChildFirst returns the interface names of head's closure in
// extends-hierarchy order: the head (the most-derived declaration) first, then
// each interface it extends, depth-first. Unlike ClosureOf it is NOT sorted by
// name, so a composed contract's meaning never depends on the spelling of an
// interface. For a capability head it walks each composed interface in the
// capability's declared order.
func (t *AuthorityTable) closureChildFirst(head string) []string {
	seen := make(map[string]bool)
	var out []string
	var walk func(string)
	walk = func(n string) {
		if seen[n] {
			return
		}
		seen[n] = true
		info := t.Ifaces[n]
		if info == nil {
			return
		}
		out = append(out, n)
		for _, e := range info.Extends {
			walk(e)
		}
	}
	if cap := t.Caps[head]; cap != nil {
		for _, n := range cap.Interfaces {
			walk(n)
		}
	} else {
		walk(head)
	}
	return out
}

// MethodContracts returns the union of the contract blocks contributed by every
// interface in head's closure that declares name (M26). An implementation's
// obligation is the union of EVERY promise declared in the composed set, not
// the first declaration in alphabetical order: `interface Beta extends Alpha`
// with both declaring `count` binds the impl to both ensures clauses. Compound
// claims (M20 interface laws, `Claim != nil`) are included; they are part of the
// obligation set and are discharged per implementor by ProveImplLaws.
//
// The order is child-first (most-derived declaration first), so the result is
// deterministic and independent of interface spelling.
func (t *AuthorityTable) MethodContracts(head, name string) []syntax.Contract {
	var out []syntax.Contract
	for _, iface := range t.closureChildFirst(head) {
		info := t.Ifaces[iface]
		if info == nil {
			continue
		}
		for _, m := range info.Methods {
			if m.Name == name {
				out = append(out, m.Contracts...)
			}
		}
	}
	return out
}

// ImplMethodContracts returns the union of every explicit implementor's declared
// contracts for method on any interface in head's closure (M40). It is the
// caller-obligation half of a call: an impl that promises more than its
// interface still obliges every call site, because the call resolves through the
// authority head and any implementor may be the one reached at runtime.
//
// The walk is deterministic: closureNames is sorted, and the implementor types
// within each interface are sorted. Contract lines are returned in that order,
// so a caller that dedupes with mergeContracts produces a stable obligation set
// independent of declaration order.
func (t *AuthorityTable) ImplMethodContracts(head, method string) []syntax.Contract {
	if t == nil || method == "" {
		return nil
	}
	var out []syntax.Contract
	for _, iface := range t.closureNames(head) {
		byType := t.ImplContracts[iface]
		if len(byType) == 0 {
			continue
		}
		types := make([]string, 0, len(byType))
		for typ := range byType {
			types = append(types, typ)
		}
		sort.Strings(types)
		for _, typ := range types {
			out = append(out, byType[typ][method]...)
		}
	}
	return out
}

// MethodNames returns the callable method names of an authority head, sorted.
func (t *AuthorityTable) MethodNames(head string) []string {
	set := make(map[string]bool)
	for _, iface := range t.closureNames(head) {
		info := t.Ifaces[iface]
		if info == nil {
			continue
		}
		for _, m := range info.Methods {
			set[m.Name] = true
		}
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// methodSet returns the declared method table of one interface's closure, at
// the interface's own signatures. It is the impl-coverage check's view.
func (t *AuthorityTable) methodSet(head string) (map[string]InterfaceMethodInfo, []string) {
	out := make(map[string]InterfaceMethodInfo)
	var order []string
	for _, iface := range t.ClosureOf(head) {
		info := t.Ifaces[iface]
		if info == nil {
			continue
		}
		for _, m := range info.Methods {
			if _, exists := out[m.Name]; exists {
				continue
			}
			out[m.Name] = m
			order = append(order, m.Name)
		}
	}
	sort.Strings(order)
	return out, order
}

// methodConflicts returns human-readable conflicts where two interfaces in
// head's closure declare the same method with different signatures. A composed
// method set must be unambiguous.
func (t *AuthorityTable) methodConflicts(head string) []string {
	type decl struct {
		iface string
		sig   string
	}
	seen := make(map[string]decl)
	var conflicts []string
	for _, iface := range t.closureNames(head) {
		info := t.Ifaces[iface]
		if info == nil {
			continue
		}
		for _, m := range info.Methods {
			if prev, ok := seen[m.Name]; ok {
				if prev.sig != m.canonical() {
					conflicts = append(conflicts, "method `"+m.Name+"` is declared by `"+prev.iface+"` and `"+iface+"` with different signatures")
				}
				continue
			}
			seen[m.Name] = decl{iface: iface, sig: m.canonical()}
		}
	}
	sort.Strings(conflicts)
	return conflicts
}

// TypeRefs returns the interface names reachable from every alternative of an
// authority type, including undeclared names a declaration references. ok is
// false when some alternative is not authority-shaped at all.
func (t *AuthorityTable) TypeRefs(typ Type) (map[string]bool, bool) {
	if typ.Unknown {
		return nil, false
	}
	set := make(map[string]bool)
	for _, alt := range splitUnion(typ.Text) {
		head, _ := splitTypeApp(alt)
		if head == "" {
			return nil, false
		}
		if cap := t.Caps[head]; cap != nil {
			seen := make(map[string]bool)
			for _, n := range cap.Interfaces {
				t.addRefs(n, seen, set)
			}
			continue
		}
		if t.IsInterface(head) || strings.Contains(head, "Capability") {
			t.addRefs(head, make(map[string]bool), set)
			continue
		}
		return nil, false
	}
	return set, true
}

// addRefs walks one interface reference, adding every reachable name including
// undeclared ones. Cycles terminate through seen.
func (t *AuthorityTable) addRefs(name string, seen, out map[string]bool) {
	if seen[name] {
		return
	}
	seen[name] = true
	out[name] = true
	info := t.Ifaces[name]
	if info == nil {
		return
	}
	for _, e := range info.Extends {
		t.addRefs(e, seen, out)
	}
}

// ReadSafe reports whether an authority type is structurally read-authority:
// every interface in its closure (declared or merely referenced) must be
// declared `read`, and the closure must not be empty. Undeclared heads are
// write-class by default. writes names the interfaces that fail, sorted.
func (t *AuthorityTable) ReadSafe(typ Type) (safe bool, writes []string) {
	refs, ok := t.TypeRefs(typ)
	if !ok || len(refs) == 0 {
		if head, ok := t.HeadOf(typ); ok {
			return false, []string{head}
		}
		return false, nil
	}
	for name := range refs {
		info := t.Ifaces[name]
		if info == nil || !info.Read {
			writes = append(writes, name)
		}
	}
	sort.Strings(writes)
	return len(writes) == 0, writes
}

// Satisfies reports whether a value of type provided supplies the authority of
// required (M18a capability compatibility):
//
//   - a required INTERFACE is satisfied when the provided type's closure
//     includes the required interface's whole closure (transitively);
//   - a required CAPABILITY keeps the legacy head-and-arguments rule;
//   - an undeclared head keeps the legacy rule (honest M2 behaviour);
//   - an unknown or non-authority provided type never satisfies anything.
func (t *AuthorityTable) Satisfies(provided, required Type) bool {
	if provided.Unknown || required.Unknown {
		return false
	}
	if reqIface, ok := t.interfaceHeadOf(required); ok {
		if providedRefs, ok := t.TypeRefs(provided); ok {
			satisfied := true
			for _, n := range t.ClosureOf(reqIface) {
				if !providedRefs[n] {
					satisfied = false
					break
				}
			}
			if satisfied {
				return true
			}
		}
		// M20: an ordinary (non-authority) type satisfies an interface only
		// through an explicit impl. `Int` and `String` ship with Base impls
		// of `Ordered`; a user type satisfies it only if the project declares
		// `impl Ordered for Foo`. This is the same declared-not-inferred rule
		// the capability side already follows.
		return t.Implemented(reqIface, provided.String())
	}
	return CapabilityCompatible(provided, required)
}

// interfaceHeadOf returns required's head when it is a single declared
// interface.
func (t *AuthorityTable) interfaceHeadOf(required Type) (string, bool) {
	if required.Unknown {
		return "", false
	}
	alts := splitUnion(required.Text)
	if len(alts) != 1 {
		return "", false
	}
	head, _ := splitTypeApp(alts[0])
	if !t.IsInterface(head) {
		return "", false
	}
	return head, true
}

// MissingAuthority returns the interface names a provided type lacks to satisfy
// a required interface, sorted. It is empty when required is not an interface
// (the legacy rule already names the missing head) or when nothing is missing.
func (t *AuthorityTable) MissingAuthority(provided, required Type) []string {
	reqIface, ok := t.interfaceHeadOf(required)
	if !ok {
		return nil
	}
	providedRefs, _ := t.TypeRefs(provided)
	var missing []string
	for _, n := range t.ClosureOf(reqIface) {
		if !providedRefs[n] {
			missing = append(missing, n)
		}
	}
	sort.Strings(missing)
	return missing
}

// Diagnostics reports registration defects for the user-declared entries, in
// declaration order: unknown extended interfaces, inheritance cycles, unknown
// interfaces in a capability set, and conflicting methods in a composed set.
// Base entries (Line 0) are trusted and skipped.
func (t *AuthorityTable) Diagnostics() belayerr.List {
	var errs belayerr.List

	var ifaces []*InterfaceInfo
	for _, info := range t.Ifaces {
		if info.Line > 0 {
			ifaces = append(ifaces, info)
		}
	}
	sortByPosition(len(ifaces), func(i, j int) bool {
		return lessPosition(ifaces[i].Line, ifaces[i].Col, ifaces[j].Line, ifaces[j].Col)
	}, func(i, j int) { ifaces[i], ifaces[j] = ifaces[j], ifaces[i] })
	reportedCycles := make(map[string]bool)
	for _, info := range ifaces {
		for _, e := range info.Extends {
			if !t.IsInterface(e) {
				errs = append(errs, belayerr.UnknownInterface(info.Line, info.Col, e,
					"`extends` of interface `"+info.Name+"`", t.InterfaceNames()))
			}
		}
		if cycle := t.Cycle(info.Name); cycle != nil {
			// One cycle is one defect: report it from the lexicographically
			// first interface in the loop, so A<->B does not produce two
			// diagnostics (and output is deterministic).
			if cycleOwner(cycle) == info.Name {
				reportedCycles[strings.Join(cycle, ">")] = true
				errs = append(errs, belayerr.InterfaceCycle(info.Line, info.Col, info.Name, cycle))
			}
		}
		// M26: a user interface that composes another may not redeclare a
		// method with a different signature. GRAMMAR M18a r11 lists
		// "conflicting method in a composed set" under E_INTERFACE; before M26
		// only capability heads ran this check, so `interface Beta extends
		// Alpha { fn count() -> String }` was accepted and silently resolved
		// to Alpha's signature.
		for _, conflict := range t.methodConflicts(info.Name) {
			errs = append(errs, belayerr.InterfaceDefect(info.Line, info.Col,
				"interface `"+info.Name+"`: "+conflict,
				"a composed method set must be unambiguous",
				"inherit the parent's method unchanged, or give the child a distinct name"))
		}
	}

	var caps []*CapabilityInfo
	for _, info := range t.Caps {
		if info.Line > 0 {
			caps = append(caps, info)
		}
	}
	sortByPosition(len(caps), func(i, j int) bool {
		return lessPosition(caps[i].Line, caps[i].Col, caps[j].Line, caps[j].Col)
	}, func(i, j int) { caps[i], caps[j] = caps[j], caps[i] })
	for _, info := range caps {
		for _, n := range info.Interfaces {
			if !t.IsInterface(n) {
				errs = append(errs, belayerr.UnknownInterface(info.Line, info.Col, n,
					"capability `"+info.Name+"`", t.InterfaceNames()))
			}
		}
		for _, conflict := range t.methodConflicts(info.Name) {
			errs = append(errs, belayerr.InterfaceDefect(info.Line, info.Col,
				"capability `"+info.Name+"`: "+conflict,
				"a capability's composed method set must be unambiguous"))
		}
	}
	return errs
}

// cycleOwner returns the lexicographically first interface in a cycle path
// (whose last element repeats the first interface of the loop).
func cycleOwner(cycle []string) string {
	if len(cycle) == 0 {
		return ""
	}
	names := cycle
	if len(names) > 1 {
		names = names[:len(names)-1]
	}
	owner := names[0]
	for _, n := range names[1:] {
		if n < owner {
			owner = n
		}
	}
	return owner
}

// sortByPosition is a tiny stable insertion sort over a parallel comparison, so
// diagnostics are emitted in source order without importing sort.Slice's
// reflection path twice.
func sortByPosition(n int, less func(i, j int) bool, swap func(i, j int)) {
	for i := 1; i < n; i++ {
		for j := i; j > 0 && less(j, j-1); j-- {
			swap(j, j-1)
		}
	}
}

func lessPosition(lineA, colA, lineB, colB int) bool {
	if lineA != lineB {
		return lineA < lineB
	}
	return colA < colB
}

// checkImpl checks one `impl Interface for Type` declaration: the interface and
// implementing type must exist, the method set must match exactly, and each
// signature must be canonically equal. Method bodies are checked separately as
// function bodies so typing, holes, and effects behave exactly as they do in an
// `fn`.
func (c *checker) checkImpl(x *syntax.ImplDecl, site syntax.DeclSite, sites []syntax.ImplMethodSite) {
	if len(x.Methods) == 0 {
		c.add(implError(site, x, "the impl declares no methods"))
	}

	if !c.auth.IsInterface(x.Interface) {
		c.add(belayerr.UnknownInterface(site.Line, site.Col, x.Interface, "impl", c.auth.InterfaceNames()))
	} else {
		c.checkImplShape(x, site)
	}

	for i := range x.Methods {
		m := &x.Methods[i]
		msite := site
		var bs syntax.BlockSite
		haveBody := false
		if i < len(sites) {
			msite = syntax.DeclSite{Line: sites[i].Line, Col: sites[i].Col}
			bs = sites[i].Body
			haveBody = true
		}
		name := x.Interface + "." + m.Name + " for " + x.For
		// M36a R3: an impl method is a declaration with a body, so it follows
		// the same identity rule as a fn. An implementation of an
		// identity-bound interface therefore declares its Principal.
		c.checkIdentityParams("impl method `"+name+"`", m.Params, msite, false)
		// M30: an impl's obligation is the union of the interface method's
		// contracts and the impl's own (M26 rule 1). Compute the union before
		// the body check so M33's caller-context discharge sees every
		// precondition the method may assume.
		union := plainContracts(m.Contracts)
		if c.auth != nil && c.auth.IsInterface(x.Interface) {
			union = mergeContracts(plainContracts(c.auth.MethodContracts(x.Interface, m.Name)), union)
		}
		c.requires = requiresOnly(union)
		c.checkFunction(name, "impl", nil, m.Params, m.Return, msite, bs, haveBody)
		c.recordScopeProvenance(union)
		c.requires = nil
		c.checkContractWords(m.Contracts, msite)
		// Audit the union with the impl body available, so `result` binds to
		// the return value and a provably-wrong implementation is refuted at
		// `belay check`, not only by the separate proof gate.
		c.checkContractOperandsBody(union, m.Params, m.BodyParsed, msite)
		c.auditContractsBody(name, m.Params, union, m.BodyParsed, msite)
	}
}

// checkImplShape validates the implementing type and the method set.
func (c *checker) checkImplShape(x *syntax.ImplDecl, site syntax.DeclSite) {
	head := typeHead(x.For)
	// M26 (DECIDED): a base primitive (Int/String/Bool) may implement a Base
	// VALUE-TYPE interface (`impl Ordered for Int`), but never a non-Value
	// authority interface. GRAMMAR M18a rule 4 says an impl target must be a
	// declared concrete type; a language primitive cannot supply declared
	// authority (`DbRead`, `FsRead`, a user interface), and accepting it let a
	// GET route hand an Int to a DbRead-typed parameter (Haiku #1).
	if isBasePrimitive(head) {
		if iface := c.auth.Ifaces[x.Interface]; iface != nil && !iface.Value {
			c.add(implError(site, x,
				"implementing type `"+x.For+"` is a language primitive, but `"+x.Interface+"` names authority",
				"GRAMMAR M18a rule 4: an impl target must be a declared concrete type",
				"a base primitive never supplies authority: declare `type T { ... }` and implement the interface for T",
				"only a Base value-type interface (Ordered) may be implemented by Int, String, or Bool"))
		}
	}
	if head == "" || (c.types[head] == nil && !isBasePrimitive(head)) {
		c.add(implError(site, x, "implementing type `"+x.For+"` is not a declared type",
			"declare it first: `type "+x.For+" { ... }` or `enum "+x.For+" { ... }`",
			"`Int`, `String`, and `Bool` are declared by the language and may be implemented directly",
			"an interface names authority; an impl says which concrete type supplies it"))
	} else if c.auth.Declared(head) {
		c.add(implError(site, x, "implementing type `"+x.For+"` is itself an interface or capability",
			"implement an interface for a concrete declared type"))
	}

	wanted, order := c.auth.methodSet(x.Interface)
	seen := make(map[string]bool, len(x.Methods))
	for i := range x.Methods {
		m := &x.Methods[i]
		msite := site
		if seen[m.Name] {
			c.add(implError(site, x, "method `"+m.Name+"` is implemented more than once",
				"each interface method has exactly one implementation"))
			continue
		}
		seen[m.Name] = true
		wm, ok := wanted[m.Name]
		if !ok {
			c.add(implError(msite, x, "method `"+m.Name+"` is not declared by interface `"+x.Interface+"`",
				"implemented methods: "+strings.Join(order, ", "),
				"an impl implements exactly the interface's method set"))
			continue
		}
		if reason := signatureMismatch(wm, m, x.For, syntax.IsBaseInterface(x.Interface)); reason != "" {
			c.add(implError(msite, x, reason,
				"interface signature: `"+wm.String(x.Interface)+"`"))
		}
	}
	for _, name := range order {
		if !seen[name] {
			c.add(implError(site, x, "method `"+name+"` is not implemented",
				"missing signature: `"+wanted[name].String(x.Interface)+"`",
				"every interface method must be implemented"))
		}
	}
}

// signatureMismatch returns "" when an impl method satisfies an interface
// signature, or a human-readable reason. Parameter names are documentation
// (calls are positional); arity, parameter types, and the return type must
// match exactly.
//
// self is the impl's `for` type. A Base interface may spell its implementing
// type as `T` (the implicit self type; InterfaceDecl has no type parameters in
// M20), so every `T` in the declared signature is substituted with self before
// comparison. `impl Ordered for Int` therefore matches `less(a: T, b: T)`,
// while `impl Ordered for String` matches the same declaration with T = String.
// baseIface scopes the implicit self-type convention (M24): only a Base
// interface may spell the implementing type as `T`. A user interface has no
// type-parameter list, so its `T` is an ordinary type named T and must be
// matched literally.
func signatureMismatch(wm InterfaceMethodInfo, m *syntax.ImplMethod, self string, baseIface bool) string {
	wantText := func(t Type) string {
		if !baseIface {
			return t.String()
		}
		return substituteSelf(t.String(), self)
	}
	if len(m.Params) != len(wm.Params) {
		return "method `" + m.Name + "` takes " + itoa(len(m.Params)) + " parameter(s), the interface declares " + itoa(len(wm.Params))
	}
	for i, p := range m.Params {
		got := FromSyntax(p.Type)
		want := wantText(wm.Params[i].Type)
		if got.String() != want {
			return "parameter " + itoa(i+1) + " of `" + m.Name + "` is `" + got.String() + "`, the interface declares `" + want + "`"
		}
	}
	gotRet := FromSyntax(m.Return)
	wantRet := wantText(wm.Return)
	if gotRet.String() != wantRet {
		return "`" + m.Name + "` returns `" + gotRet.String() + "`, the interface declares `" + wantRet + "`"
	}
	return ""
}

// substituteSelf replaces the implicit self-type `T` in a canonical type text
// with the implementing type. It rewrites whole identifier tokens only, so
// `List<T>` becomes `List<Int>` and a name that merely contains `T` is left
// alone.
func substituteSelf(text, self string) string {
	if text == "" || self == "" {
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		c := text[i]
		if isIdentByte(c) {
			j := i
			for j < len(text) && isIdentByte(text[j]) {
				j++
			}
			if text[i:j] == "T" {
				b.WriteString(self)
			} else {
				b.WriteString(text[i:j])
			}
			i = j
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

// isIdentByte reports whether c can appear in a type-name identifier. Type
// names are ASCII in v1; this is deliberately narrower than Unicode so the
// self substitution never rewrites inside a literal.
func isIdentByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

// basePrimitiveTypes are the types declared by the language itself rather than
// by a `type`/`enum` declaration. They are legitimate `impl` targets (M20 ships
// `impl Ordered for Int` and `impl Ordered for String`). This is the documented
// allowlist; a user struct or enum still has to be declared.
var basePrimitiveTypes = map[string]bool{
	"Int":    true,
	"String": true,
	"Bool":   true,
}

// isBasePrimitive reports whether name is a language-declared primitive type.
func isBasePrimitive(name string) bool { return basePrimitiveTypes[name] }

// implError builds an E_INTERFACE diagnostic at site for impl problem msg.
func implError(site syntax.DeclSite, x *syntax.ImplDecl, msg string, hints ...string) *belayerr.Err {
	return belayerr.ImplMismatch(site.Line, site.Col, x.Interface, x.For, msg, hints...)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
