package check

import (
	"fmt"
	"sort"
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// Headline is the M42 consent surface: a deterministic, machine-derived,
// compact summary of what a checked program will do. It is not prose authored
// by an agent; every field is projected from the program's declarations, the
// selected world, the human policy, and the obligations list.
//
// The online-chat deployment renders this as the permission prompt. A local
// operator reads it before `belay run`; running the command is the consent.
type Headline struct {
	File         string               `json:"file"`
	Files        int                  `json:"files"`
	Routes       RouteHeadline        `json:"routes"`
	World        WorldHeadline        `json:"world"`
	Capabilities []CapabilityHeadline `json:"capabilities"`
	Requests     []HeadlineRequest    `json:"requests"`
	Grants       []string             `json:"grants"`
	LawsDeclared int                  `json:"laws_declared"`
	Obligations  []ObligationCount    `json:"obligations"`
	// Sampled is the number of sampled laws/tests the headline knows about.
	// `belay check` does not sample, so it is 0 there; a future `bell test
	// --headline` can fill it without changing the shape.
	Sampled int `json:"sampled"`
}

// RouteHeadline is the derived route law plus its counters.
type RouteHeadline struct {
	Total       int    `json:"total"`
	Public      int    `json:"public"`
	PublicWrite int    `json:"public_write"`
	Law         string `json:"law"`
}

// WorldHeadline is the deployment profile the program is checked against.
type WorldHeadline struct {
	Name  string   `json:"name"`
	Tier  string   `json:"tier"`
	Roots []string `json:"roots,omitempty"`
}

// CapabilityHeadline is one authority family the program's signatures require.
type CapabilityHeadline struct {
	Name  string `json:"name"`
	Plain string `json:"plain"`
}

// HeadlineRequest is one un-granted authority request, copied from the batch-1
// grant obligation so the headline and obligations.json name the same id.
type HeadlineRequest struct {
	RequestID  string `json:"request_id"`
	Capability string `json:"capability"`
	Scope      string `json:"scope"`
	Reason     string `json:"reason"`
}

// ObligationCount is one obligation class and its count.
type ObligationCount struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// HeadlineForProject derives the headline. realFS records whether the caller
// has selected the real filesystem tier (the run door knows; `check` does not).
// The result is deterministic: every slice is ordered, never map-ordered.
func HeadlineForProject(p *Project, pol Policy, realFS bool) Headline {
	h := Headline{
		Capabilities: []CapabilityHeadline{},
		Requests:     []HeadlineRequest{},
		Grants:       []string{},
		Obligations: []ObligationCount{
			{Kind: ObligationContract},
			{Kind: ObligationLaw},
			{Kind: ObligationFieldGuard},
			{Kind: ObligationRuntime},
		},
	}
	if p == nil {
		return h
	}
	h.Files = len(p.Files)
	if len(p.Files) > 0 {
		h.File = p.Files[0].Name
	}
	h.Routes = routeHeadline(p)
	h.World = worldHeadline(p, pol, realFS)
	h.Capabilities = capabilityHeadline(p)
	for _, req := range GrantRequests(p, pol) {
		if req.Kind != ObligationGrant {
			continue
		}
		h.Requests = append(h.Requests, HeadlineRequest{
			RequestID:  req.RequestID,
			Capability: req.Capability,
			Scope:      req.Scope,
			Reason:     req.Reason,
		})
	}
	h.Grants = grantedHeadline(p, pol)

	counts := make(map[string]int)
	for _, pf := range p.Files {
		for _, o := range ObligationsForFile(pf.Name, pf.Result) {
			counts[o.Kind]++
		}
		for _, d := range pf.decls {
			if d.law != nil {
				h.LawsDeclared++
			}
		}
	}
	for i := range h.Obligations {
		h.Obligations[i].Count = counts[h.Obligations[i].Kind]
	}
	return h
}

// routeHeadline counts the route declarations and keeps the derived law text.
func routeHeadline(p *Project) RouteHeadline {
	r := RouteHeadline{Law: p.RouteLaw}
	for _, pf := range p.Files {
		if pf.AST == nil {
			continue
		}
		for _, d := range pf.AST.Decls {
			route, ok := d.(*syntax.RouteDecl)
			if !ok {
				continue
			}
			r.Total++
			if route.Public {
				r.Public++
			}
			if route.PublicWrite {
				r.PublicWrite++
			}
		}
	}
	return r
}

// worldHeadline names the profile and its runtime tier. A demo world is the
// sandboxed gym; a world with fs roots is real-filesystem-capable, but only a
// granted/selected --fs-real makes the real tier the active one.
func worldHeadline(p *Project, pol Policy, realFS bool) WorldHeadline {
	world := p.World
	if world == "" {
		world = "demo"
	}
	w := WorldHeadline{Name: world}
	info, ok := p.Worlds.Get(world)
	if !ok {
		w.Tier = "unknown world"
		return w
	}
	w.Roots = fsRootLabels(info.FSRoots)
	switch {
	case world == "demo":
		w.Tier = "sandboxed gym (virtual filesystem, no network)"
	case len(info.FSRoots) == 0:
		w.Tier = "check-time only (no gym runtime)"
	case realFS || pol.GrantsFlag("--fs-real"):
		w.Tier = "real filesystem (declared roots)"
	default:
		w.Tier = "sandboxed gym (virtual filesystem; --fs-real not granted)"
	}
	return w
}

// capabilityHeadline derives the authority heads the program's signatures and
// satisfied call requirements need, de-duplicated and sorted.
func capabilityHeadline(p *Project) []CapabilityHeadline {
	if p == nil || p.Auth == nil {
		return []CapabilityHeadline{}
	}
	seen := make(map[string]bool)
	for _, pf := range p.Files {
		for _, d := range pf.decls {
			if d.fn == nil {
				continue
			}
			for _, param := range d.fn.Params {
				for _, head := range authorityHeads(FromSyntax(param.Type), p.Auth) {
					seen[head] = true
				}
			}
		}
	}
	if p.Summary != nil {
		for _, rc := range p.Summary.Calls {
			for _, req := range rc.Requirements {
				for _, head := range authorityHeads(req.Required, p.Auth) {
					seen[head] = true
				}
			}
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]CapabilityHeadline, 0, len(names))
	for _, name := range names {
		out = append(out, CapabilityHeadline{Name: name, Plain: capabilityPlain(name)})
	}
	return out
}

// authorityHeads returns the capability/interface heads of a (possibly union)
// authority type, excluding value-type interfaces such as Ordered.
func authorityHeads(t Type, auth *AuthorityTable) []string {
	if auth == nil {
		return nil
	}
	var out []string
	for _, alt := range splitUnion(t.Text) {
		head, _ := splitTypeApp(alt)
		if head == "" {
			continue
		}
		altType := Type{Text: alt}
		if !auth.IsAuthority(altType) {
			continue
		}
		out = appendUnique(out, head)
	}
	return out
}

// capabilityPlain translates a capability/interface head into a short phrase a
// non-expert can read. Unknown heads pass through unchanged.
func capabilityPlain(head string) string {
	switch {
	case strings.HasPrefix(head, "Fs"):
		return "filesystem access (" + head + ")"
	case strings.HasPrefix(head, "Db"):
		return "database access (" + head + ")"
	case strings.HasPrefix(head, "Print"):
		return "print output (" + head + ")"
	case strings.HasPrefix(head, "Audit"):
		return "audit log (" + head + ")"
	case strings.HasPrefix(head, "Identity"):
		return "identity (" + head + ")"
	case strings.HasPrefix(head, "Net"):
		return "network (" + head + ")"
	case strings.HasPrefix(head, "Clock"):
		return "logical clock (" + head + ")"
	case strings.HasPrefix(head, "Time"):
		return "time source (" + head + ")"
	case strings.HasPrefix(head, "Random"):
		return "random source (" + head + ")"
	case strings.HasPrefix(head, "Spawn"):
		return "task scheduling (" + head + ")"
	case strings.HasPrefix(head, "Chan"):
		return "channels (" + head + ")"
	default:
		return head
	}
}

// grantedHeadline lists the human grants that actually cover a need the
// program has. Unrelated grants in `.belay-policy` are not flattered into the
// summary.
func grantedHeadline(p *Project, pol Policy) []string {
	out := []string{}
	world := p.World
	if world == "" {
		world = "demo"
	}
	if info, ok := p.Worlds.Get(world); ok && len(info.FSRoots) > 0 && len(fsUses(p)) > 0 && pol.GrantsFlag("--fs-real") {
		out = append(out, "--fs-real (granted by .belay-policy)")
	}
	for _, pf := range p.Files {
		for _, d := range pf.decls {
			if d.foreign == nil || !d.foreign.Trusted {
				continue
			}
			grant, ok := p.auditGrants[d.foreign.Name]
			if !ok || grant == "" || !strings.EqualFold(grant, ForeignHash(d.foreign)) {
				continue
			}
			out = append(out, "trusted foreign "+d.foreign.Name+" (granted by .belay-audit)")
		}
	}
	sort.Strings(out)
	return out
}

// RenderHeadline is the plain-language form. It is deterministic and derived
// entirely from Headline; it never adds a sentence the program did not justify.
func RenderHeadline(h Headline) []string {
	program := h.File
	if program == "" {
		program = "program"
	}
	if h.Files > 1 {
		program = fmt.Sprintf("%d files", h.Files)
	}
	lines := []string{
		"headline: " + program,
		fmt.Sprintf("  routes: %s, %d public, %d public_write — %s",
			plural(h.Routes.Total, "route"), h.Routes.Public, h.Routes.PublicWrite, h.Routes.Law),
		"  world: " + h.World.Name + " — " + h.World.Tier,
	}
	if len(h.World.Roots) > 0 {
		lines = append(lines, "  declared roots: "+strings.Join(h.World.Roots, ", "))
	}
	if len(h.Capabilities) == 0 {
		lines = append(lines, "  capabilities: none required")
	} else {
		labels := make([]string, len(h.Capabilities))
		for i, c := range h.Capabilities {
			labels[i] = c.Plain
		}
		lines = append(lines, "  capabilities: "+strings.Join(labels, ", "))
	}
	if len(h.Requests) == 0 {
		lines = append(lines, "  needs: no un-granted authority")
	} else {
		lines = append(lines, "  needs:")
		for _, req := range h.Requests {
			lines = append(lines, "    "+req.Capability+" — "+req.Reason)
		}
	}
	if len(h.Grants) > 0 {
		lines = append(lines, "  granted: "+strings.Join(h.Grants, ", "))
	}
	lines = append(lines, fmt.Sprintf("  laws: %s declared", plural(h.LawsDeclared, "law")))
	counts := make([]string, len(h.Obligations))
	for i, c := range h.Obligations {
		counts[i] = fmt.Sprintf("%s %d", c.Kind, c.Count)
	}
	lines = append(lines, "  obligations: "+strings.Join(counts, ", "))
	if h.Sampled > 0 {
		lines = append(lines, fmt.Sprintf("  sampled: %s", plural(h.Sampled, "law")))
	}
	return lines
}

// plural renders "1 route" / "2 routes".
func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}
