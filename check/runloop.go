package check

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
	"github.com/belay-lang/belay/tracepin"
)

// checkRunloop enforces every §2.1 row of the IT-5 note before any green.
// Order: inbox/capacity/drain, state type, state authority, init, invariant,
// grants, arm totality, handler signatures/returns.
// live(p) obligations land with the runtime batch (IT5-2).
func (c *checker) checkRunloop(x *syntax.RunloopDecl) {
	// --- inbox row ---
	inboxT := c.typeFromSyntax(x.Inbox)
	inboxText := renderType(inboxT)
	ti, ok := c.types[typeHead(inboxText)]
	if !ok || ti.Kind != "enum" {
		c.add(belayerr.RunloopInbox(x.Line, x.Col,
			fmt.Sprintf("runloop `%s` inbox `%s` is not a declared enum", x.Name, inboxText)))
		return
	}
	// R1: every inbox payload field must be a declared enum or a wire-bindable
	// scalar. An enum-typed payload binds the wire's variant NAME at runtime;
	// an undeclared name is refused here, naming it.
	c.checkEventPayloadTypes(x, inboxText, ti)
	if x.Capacity <= 0 {
		c.add(belayerr.RunloopInbox(x.Line, x.Col,
			fmt.Sprintf("runloop `%s` capacity must be a positive Int (got %d)", x.Name, x.Capacity)))
	}
	if x.Drain <= 0 {
		c.add(belayerr.RunloopDrain(x.Line, x.Col,
			fmt.Sprintf("runloop `%s` drain at_most must be a positive Int (got %d)", x.Name, x.Drain)))
	}
	// --- state row ---
	stateT := c.typeFromSyntax(x.State)
	stateText := renderType(stateT)
	sti, ok := c.types[typeHead(stateText)]
	if !ok || (sti.Kind != "struct" && sti.Kind != "enum") {
		c.add(belayerr.RunloopStateType(x.Line, x.Col, stateText,
			fmt.Sprintf("runloop `%s` state `%s` is not a declared record/enum", x.Name, stateText)))
		return
	}
	// --- state-authority row ---
	c.walkRunloopStateAuthority(x, stateT, stateText, sti, stateText, map[string]bool{})
	// --- init row ---
	if x.Init == nil {
		c.add(belayerr.RunloopHandler(x.Line, x.Col, "init", "not declared"))
	} else if initSig, ok := c.sigs[x.Init.Name]; !ok {
		c.add(belayerr.RunloopHandler(x.Line, x.Col, "init `"+x.Init.Name+"`", "not declared"))
	} else {
		if len(initSig.Params) != len(x.Init.Args) {
			c.add(belayerr.RunloopHandler(x.Line, x.Col, "init `"+x.Init.Name+"`",
				fmt.Sprintf("arity: want %d, got %d", len(x.Init.Args), len(initSig.Params))))
		}
		if !typesEqual(initSig.Return, stateT) {
			c.add(belayerr.RunloopStateType(x.Line, x.Col, stateText,
				fmt.Sprintf("runloop `%s` init `%s` must return the state `%s`", x.Name, x.Init.Name, stateText)))
		}
	}
	// --- invariant row (optional) ---
	invariantOK := false
	if x.Invariant != "" {
		if invSig, ok := c.sigs[x.Invariant]; !ok {
			c.add(belayerr.RunloopHandler(x.Line, x.Col, "invariant `"+x.Invariant+"`", "not declared"))
		} else if len(invSig.Params) != 1 || !typesEqual(invSig.Params[0], stateT) || typeHead(renderType(invSig.Return)) != "Bool" {
			c.add(belayerr.RunloopHandler(x.Line, x.Col, "invariant `"+x.Invariant+"`",
				fmt.Sprintf("must be fn(state: %s) -> Bool", stateText)))
		} else {
			invariantOK = true
			c.contractClaims = append(c.contractClaims, ContractClaim{
				Function: x.Name,
				Claim:    "init establishes " + x.Invariant,
				Line:     x.Line, Col: x.Col,
				Status: ClaimUnproven,
				Reason: "citation enforced at belay proof",
			})
		}
	}
	// --- grants row ---
	grantTypes := []Type{}
	for _, g := range x.Grants {
		gt := c.typeFromSyntax(g.CapType)
		// IT5-3a-iii: a loop may grant enqueue authority into ITSELF. The
		// handle's message type must be this loop's inbox — a handle into
		// another loop would declare authority the loop cannot exercise.
		if msg, isHandle := isLoopHandleType(gt); isHandle {
			if msg != inboxText {
				c.add(belayerr.RunloopInbox(x.Line, x.Col,
					fmt.Sprintf("runloop `%s` grant `%s` is `LoopHandle<%s>`, but this loop consumes `%s` (not this loop's inbox)", x.Name, g.Name, msg, inboxText),
					"a handle may enqueue only into its own loop: its message type must be the loop's declared inbox"))
				continue
			}
			grantTypes = append(grantTypes, gt)
			continue
		}
		gh, _ := c.auth.HeadOf(gt)
		if !c.auth.Declared(gh) {
			c.add(belayerr.RunloopHandler(x.Line, x.Col, "grant `"+g.Name+"`",
				fmt.Sprintf("undeclared authority `%s`", gh)))
			continue
		}
		grantTypes = append(grantTypes, gt)
	}
	// --- arms totality ---
	seen := map[string]bool{}
	armsOK := true
	for _, arm := range x.Arms {
		variant := armVariant(arm.Variant)
		if variant == "_" || strings.EqualFold(variant, "else") {
			armsOK = false
			c.add(belayerr.RunloopWildcard(arm.Line, arm.Col, inboxText, arm.Variant))
			continue
		}
		if ti.Case(variant) == nil {
			armsOK = false
			c.add(belayerr.RunloopHandler(arm.Line, arm.Col, "arm `"+arm.Variant+"`",
				fmt.Sprintf("not a variant of inbox `%s`", inboxText)))
			continue
		}
		if seen[variant] {
			armsOK = false
			c.add(belayerr.RunloopDup(arm.Line, arm.Col, inboxText, variant))
			continue
		}
		seen[variant] = true
	}
	for _, cn := range ti.CaseNames() {
		if !seen[cn] {
			armsOK = false
			c.add(belayerr.RunloopUnmatched(x.Line, x.Col, inboxText, cn, ti.CaseNames()))
		}
	}
	// --- handler row ---
	for _, arm := range x.Arms {
		variant := armVariant(arm.Variant)
		cs := ti.Case(variant)
		if cs == nil || variant == "_" {
			continue // already diagnosed
		}
		sig, ok := c.sigs[arm.Handler]
		if !ok {
			c.add(belayerr.RunloopHandler(arm.Line, arm.Col, "handler `"+arm.Handler+"`", "not declared"))
			continue
		}
		// A handler may lead with a Principal parameter (IT-5 §11): each
		// handled event mints its identity fresh, so the handler receives the
		// per-event proof ahead of the folded state. The offset shifts every
		// positional comparison below; the role receipt is checked against the
		// declared role table (the fn-decl check validates the Principal shape
		// itself, so an undeclared role can surface as E_TYPE there too).
		principalOffset := 0
		if len(sig.Params) > 0 && typeHead(renderType(sig.Params[0])) == "Principal" {
			principalOffset = 1
		}
		want := []Type{stateT}
		payloadTypes := ti.PayloadTypesFor(cs.Name, inboxT)
		if len(payloadTypes) == 0 && cs.HasPayload {
			payloadTypes = []Type{ti.PayloadType(cs.Name, inboxT)}
		}
		want = append(want, payloadTypes...)
		if len(sig.Params) < len(want)+principalOffset {
			c.add(belayerr.RunloopHandler(arm.Line, arm.Col, "handler `"+arm.Handler+"`",
				fmt.Sprintf("arity: want at least %d params (principal + state + payload), got %d", len(want)+principalOffset, len(sig.Params))))
			continue
		}
		for i, w := range want {
			if !typesEqual(sig.Params[principalOffset+i], w) {
				c.add(belayerr.RunloopHandler(arm.Line, arm.Col, "handler `"+arm.Handler+"`",
					fmt.Sprintf("param %d: got %s, want %s", principalOffset+i+1, renderType(sig.Params[principalOffset+i]), renderType(w))))
			}
		}
		// The principal-role receipt: a handler that leads with a Principal
		// must name roles this module declares. The per-event mint has no
		// unique token by design (PrincipalValue), so the role is the honest
		// observable the runtime records on each LoopEvent.
		if principalOffset == 1 {
			pinfo := principalTypeInfo(renderType(sig.Params[0]))
			for _, role := range pinfo.Roles {
				if c.roles == nil || !c.roles[role] {
					c.add(belayerr.RunloopHandler(arm.Line, arm.Col, "handler `"+arm.Handler+"`",
						"principal role `"+role+"` is not declared"))
				}
			}
		}
		for i := len(want) + principalOffset; i < len(sig.Params); i++ {
			// IT5-3a-iii: a handler may take its own loop's handle as a
			// trailing parameter (self-enqueue). Coverage is exact-message:
			// the handle's M must be this loop's inbox, and the loop must
			// grant `LoopHandle<M>` in `with`. There is no subtyping across
			// inboxes.
			if msg, isHandle := isLoopHandleType(sig.Params[i]); isHandle {
				if msg != inboxText {
					c.add(belayerr.RunloopInbox(arm.Line, arm.Col,
						fmt.Sprintf("handler `%s` takes `LoopHandle<%s>`, but runloop `%s` consumes `%s` (not this loop's inbox)", arm.Handler, msg, x.Name, inboxText),
						"a handler may enqueue only into its own loop: the handle's message type is the loop's inbox"))
					continue
				}
				covered := false
				for _, gt := range grantTypes {
					if gm, ok := isLoopHandleType(gt); ok && gm == msg {
						covered = true
						break
					}
				}
				if !covered {
					c.add(belayerr.RunloopCapabilityUndeclared(arm.Line, arm.Col,
						x.Name, variant, arm.Handler, "LoopHandle<"+msg+">"))
				}
				continue
			}
			if !c.auth.IsAuthority(sig.Params[i]) {
				c.add(belayerr.RunloopHandler(arm.Line, arm.Col, "handler `"+arm.Handler+"`",
					fmt.Sprintf("trailing param %d must be a declared capability", i+1)))
				continue
			}
			covered := false
			for _, gt := range grantTypes {
				if c.auth.Satisfies(gt, sig.Params[i]) {
					covered = true
					break
				}
			}
			if !covered {
				c.add(belayerr.RunloopCapabilityUndeclared(arm.Line, arm.Col,
					x.Name, variant, arm.Handler, renderType(sig.Params[i])))
			}
		}
		if typeHead(renderType(sig.Return)) != "Result" {
			c.add(belayerr.RunloopStateType(arm.Line, arm.Col, stateText,
				fmt.Sprintf("handler `%s` must return Result<%s, E>", arm.Handler, stateText)))
		} else if ta := sig.Return.TypeArgs(); len(ta) == 0 || ta[0] != stateText {
			c.add(belayerr.RunloopStateType(arm.Line, arm.Col, stateText,
				fmt.Sprintf("handler `%s` must return Result<%s, E>", arm.Handler, stateText)))
		}
	}
	// --- preservation row (the induction's step) ---
	// Only after the invariant resolves to a well-typed fn(state) -> Bool AND
	// the arm set is total: an unfinished row above is the better diagnostic,
	// and an obligation against an invalid arm set would name a shape the
	// program did not declare.
	if invariantOK && armsOK {
		c.checkRunloopLaws(x)
	}
	// --- ensures law resolution (TP-1) ---
	// The law's own claims are audited when the declaration is checked; here
	// the row only guarantees the reference resolves to a declared law. An
	// unresolved name is a check error, never a silent note. Serve skips the
	// whole pin surface: pins are gym artifacts and never load in production.
	if !c.skipPin {
		if x.Ensures != "" && !c.laws[x.Ensures] {
			c.add(belayerr.RunloopHandler(x.Line, x.Col, "ensures `"+x.Ensures+"`",
				"not a declared law"))
		}
		// --- pin record rows (TP-1) ---
		c.checkRunloopPin(x)
	}
}

// checkRunloopPin enforces the committed-record rows: the loop declares a pin,
// the record exists and parses, its constructors belong to the loop, and every
// declared arm is exercised at least once. `check` does not replay; replay and
// digest comparison are the run door's work (TP-2).
func (c *checker) checkRunloopPin(x *syntax.RunloopDecl) {
	if x.Pin == "" {
		c.add(belayerr.RunloopUnpinned(x.Line, x.Col, x.Name))
		return
	}
	// P9-TP-y: the spelling is validated unconditionally, including during
	// generation. The verb must never write outside the source directory, and
	// the manifest must never Clean-collapse an escape into a plausible path.
	path, pathErr := c.pinRecordPath(x.Pin)
	if pathErr != nil {
		c.add(belayerr.PinMalformed(x.Line, x.Col, x.Name, x.Pin, pathErr.Error(),
			"the pin is a sidecar path beside the source, never an absolute or escaping path",
			"write `pin \"<file>\"` and generate the record with `belay pin --update`"))
		return
	}
	if c.generatingPin {
		// The verb is about to write this record. Every other row still ran;
		// skipping presence/format/coverage here is what lets a first
		// generation exist without weakening the `check` door.
		return
	}
	var data []byte
	if c.pinFS != nil {
		if b, ok := c.pinFS[PinKey(c.sourcePath, x.Pin)]; ok {
			data = b
		}
	}
	if data == nil {
		b, err := os.ReadFile(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				c.add(belayerr.PinMissing(x.Line, x.Col, x.Name, x.Pin))
			} else {
				c.add(belayerr.PinMalformed(x.Line, x.Col, x.Name, x.Pin,
					"cannot read `"+path+"`: "+err.Error(),
					"the path is resolved relative to the source file",
					"fix the file permissions, or regenerate with `belay pin --update`"))
			}
			return
		}
		data = b
	}
	rec, perr := tracepin.Parse(data)
	if perr != nil {
		c.add(belayerr.PinMalformed(x.Line, x.Col, x.Name, x.Pin, perr.Error(),
			"regenerate the record with `belay pin --update`"))
		return
	}
	declared := make([]string, 0, len(x.Arms))
	known := make(map[string]bool, len(x.Arms))
	for _, arm := range x.Arms {
		variant := armVariant(arm.Variant)
		declared = append(declared, variant)
		known[variant] = true
	}
	for _, ev := range rec.Events {
		if !known[ev.Variant] {
			c.add(belayerr.PinMalformed(x.Line, x.Col, x.Name, x.Pin,
				fmt.Sprintf("event %d names `%s`, which is not a declared arm", ev.Index, ev.Variant),
				"declared arms: "+strings.Join(declared, ", "),
				"regenerate the record from events this loop declares"))
			return
		}
	}
	present := rec.Variants()
	var uncovered []string
	for _, variant := range declared {
		if !present[variant] {
			uncovered = append(uncovered, variant)
		}
	}
	if len(uncovered) > 0 {
		c.add(belayerr.PinArmUncovered(x.Line, x.Col, x.Name, x.Pin, uncovered))
	}
}

// PinKey is the in-memory pin-record key: a source path and the declared pin
// spelling. It is exported so an embedding check (or a test) can supply
// records for virtual sources without pretending the file exists on disk.
func PinKey(sourcePath, pin string) string {
	return sourcePath + "\x00" + pin
}

// pinRecordPath resolves a declared pin next to the source. The path must stay
// in the source directory: a pin is a sidecar, and an absolute or escaping
// path would turn a check row into an arbitrary file read.
func (c *checker) pinRecordPath(pin string) (string, error) {
	if filepath.IsAbs(pin) {
		return "", fmt.Errorf("`%s` is absolute; a pin is relative to the source", pin)
	}
	clean := filepath.Clean(pin)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("`%s` escapes the source directory", pin)
	}
	if c.sourcePath == "" || c.sourcePath == "<stdin>" {
		return clean, nil
	}
	return filepath.Join(filepath.Dir(c.sourcePath), clean), nil
}

// armVariant strips the optional enum qualifier from an arm's source variant
// spelling: `OrderMsg.Placed` and `Placed` both name the case `Placed`.
func armVariant(spelling string) string {
	if i := strings.LastIndex(spelling, "."); i >= 0 {
		return spelling[i+1:]
	}
	return spelling
}

// renderType is the canonical text of a checker type. Type.String already
// carries the canonical rendering (and prints the Unknown sentinel).
func renderType(t Type) string { return t.String() }

// isLoopHandleType reports whether t is a single `LoopHandle<M>` application
// and, if so, returns the canonical message type `M` (IT5-3a-iii). The handle's
// message type IS the runloop inbox it may enqueue into, so every caller
// compares this text against the loop's declared inbox exactly.
//
// The answer is ("", false) for the Unknown sentinel, a union or any other
// multi-alternative text, a non-`LoopHandle` head, and a `LoopHandle` with the
// wrong arity. An applied head with a missing or empty argument is likewise not
// a handle here: checkLoopHandleTypeName reports that shape, so this helper
// stays a pure classifier for the call and grant rows.
func isLoopHandleType(t Type) (string, bool) {
	if t.Unknown {
		return "", false
	}
	alts := splitUnion(t.Text)
	if len(alts) != 1 {
		return "", false
	}
	head, args := splitTypeApp(alts[0])
	if strings.TrimSpace(head) != "LoopHandle" {
		return "", false
	}
	parts := splitTypeArgs(args)
	if len(parts) != 1 {
		return "", false
	}
	msg := strings.TrimSpace(parts[0])
	if msg == "" {
		return "", false
	}
	return msg, true
}

// collectLoopInboxes returns the declared runloop inbox heads in decls
// (IT5-3a-iii). A `LoopHandle<M>` is legal only when M names one of these: the
// handle's message type is the loop it may enqueue into, so the set is the
// project's whole enqueue vocabulary. A standalone file collects its own
// runloops; a project supplies the merged set via CheckOptions.LoopInboxes.
func collectLoopInboxes(decls []syntax.Decl) map[string]bool {
	out := make(map[string]bool)
	for _, d := range decls {
		x, ok := d.(*syntax.RunloopDecl)
		if !ok || x == nil {
			continue
		}
		if head := typeHead(renderType(FromSyntax(x.Inbox))); head != "" {
			out[head] = true
		}
	}
	return out
}

// collectBodySchemas returns the declared `body` schemas in decls (TF-2).
func collectBodySchemas(decls []syntax.Decl) map[string]*syntax.BodyDecl {
	out := make(map[string]*syntax.BodyDecl)
	for _, d := range decls {
		if b, ok := d.(*syntax.BodyDecl); ok && b != nil {
			out[b.Name] = b
		}
	}
	return out
}

// collectLaws returns the declared law names in decls (TP-1). A standalone
// file resolves its own laws; a project passes the merged set so an `ensures`
// clause can cite a law declared in another file.
func collectLaws(decls []syntax.Decl) map[string]bool {
	out := make(map[string]bool)
	for _, d := range decls {
		if law, ok := d.(*syntax.LawDecl); ok && law != nil {
			out[law.Name] = true
		}
	}
	return out
}

// typesEqual is the exact canonical-type equality the runloop rows use: a
// declared signature must name the state type it claims. The Unknown sentinel
// never equals a concrete type — an unresolved signature row is not a pass.
func typesEqual(a, b Type) bool {
	if a.Unknown || b.Unknown {
		return false
	}
	return a.String() == b.String()
}

// runloopAuthorityHeads are the sealed authority spellings the state row
// refuses by name. The capability vocabulary is checked separately through the
// authority table (a declared capability interface or Capability head).
// LoopHandle joins them at IT5-3a-iii: a stored handle would carry enqueue
// authority past the loop's own lifetime.
var runloopAuthorityHeads = map[string]bool{
	"Principal":  true,
	"Session":    true,
	"DbScope":    true,
	"RegionBuf":  true,
	"Arena":      true,
	"LoopHandle": true,
}

// runloopValueHeads are the scalar Base spellings a state field may carry: they
// grant no authority and need no further walk. Anything not here, not a
// declared type, and not a container is opaque and refused (deny-by-default).
var runloopValueHeads = map[string]bool{
	"Int":       true,
	"Bool":      true,
	"String":    true,
	"Atom":      true,
	"Decimal":   true,
	"Unit":      true,
	"Float":     true,
	"Bytes":     true,
	"Json":      true,
	"Timestamp": true,
	"Duration":  true,
	"Url":       true,
}

// runloopContainerHeads are the Base/structural wrappers whose authority, if
// any, lives in their arguments. The walk recurses into every argument.
var runloopContainerHeads = map[string]bool{
	"List":      true,
	"Map":       true,
	"Set":       true,
	"Result":    true,
	"Option":    true,
	"Tainted":   true,
	"Validated": true,
	"chan":      true,
	"task":      true,
}

// walkRunloopStateAuthority mirrors the scope walk (check/scope.go): the state
// type must not carry authority the runloop didn't declare. Authority heads:
// Principal, Session, DbScope, RegionBuf, Arena, c.auth.IsAuthority, and
// unknown/opaque heads.
func (c *checker) walkRunloopStateAuthority(x *syntax.RunloopDecl, t Type, text string, ti *TypeDeclInfo, path string, seenMap map[string]bool) {
	c.walkRunloopStateType(x, text, path, seenMap)
}

// walkRunloopStateType is the recursive authority walk over canonical type
// text. It follows declared records (fields), enums (payloads), and container
// arguments, and reports one E_RUNLOOP_STATE_AUTHORITY per offending path. The
// seen guard is keyed by declared head so recursive records terminate.
func (c *checker) walkRunloopStateType(x *syntax.RunloopDecl, text, path string, seen map[string]bool) {
	if text == "" {
		return
	}
	for _, alt := range splitUnion(text) {
		head, args := splitTypeApp(alt)
		head = strings.TrimSpace(head)
		if head == "" {
			continue
		}
		if runloopAuthorityHeads[head] || c.auth.IsAuthority(Type{Text: head}) {
			c.add(belayerr.RunloopStateAuthority(x.Line, x.Col, renderType(c.typeFromSyntax(x.State)), path))
			continue
		}
		if runloopValueHeads[head] {
			continue
		}
		if di, ok := c.types[head]; ok {
			if seen[head] {
				continue
			}
			seen[head] = true
			for _, f := range di.Fields {
				c.walkRunloopStateType(x, f.Type.Text, path+"."+f.Name, seen)
			}
			for _, cs := range di.Cases {
				if !cs.HasPayload {
					continue
				}
				for i, pt := range cs.PayloadTypes {
					name := cs.Name
					if i < len(cs.PayloadNames) && cs.PayloadNames[i] != "" {
						name += "." + cs.PayloadNames[i]
					}
					c.walkRunloopStateType(x, pt.Text, path+"."+name, seen)
				}
			}
			for _, arg := range splitTypeArgs(args) {
				c.walkRunloopStateType(x, arg, path+"."+head, seen)
			}
			continue
		}
		if runloopContainerHeads[head] {
			for _, arg := range splitTypeArgs(args) {
				c.walkRunloopStateType(x, arg, path+"."+head, seen)
			}
			continue
		}
		// An opaque head (a name with no declaration and no Base meaning) may
		// hide authority; the row refuses it rather than guessing.
		c.add(belayerr.RunloopStateAuthority(x.Line, x.Col, renderType(c.typeFromSyntax(x.State)), path))
	}
}

// checkEventPayloadTypes validates every inbox payload field (R1): each must be
// a declared enum or a wire-bindable scalar (Int/String/Bool/Time/Decimal),
// possibly behind Tainted or List. An undeclared enum name is a check error
// naming it; a payload-carrying enum is refused (nested enum payloads are a
// named future).
func (c *checker) checkEventPayloadTypes(x *syntax.RunloopDecl, inbox string, ti *TypeDeclInfo) {
	for i := range ti.Cases {
		cs := &ti.Cases[i]
		for j, pt := range cs.PayloadTypes {
			field := ""
			if j < len(cs.PayloadNames) {
				field = cs.PayloadNames[j]
			}
			c.checkEventPayloadType(x, inbox, cs.Name, field, pt)
		}
	}
}

func (c *checker) checkEventPayloadType(x *syntax.RunloopDecl, inbox, variant, field string, t Type) {
	head := typeHead(t.Text)
	switch head {
	case "Tainted", "List":
		args := t.TypeArgs()
		if len(args) == 1 {
			c.checkEventPayloadType(x, inbox, variant, field, Type{Text: args[0]})
		}
		return
	case "Int", "String", "Bool", "Time", "Decimal":
		return
	}
	label := variant + "." + field
	if field == "" {
		label = variant
	}
	if td := c.types[head]; td != nil && td.Kind == "enum" {
		for _, cs := range td.Cases {
			if cs.HasPayload {
				c.add(belayerr.RunloopInbox(x.Line, x.Col,
					fmt.Sprintf("runloop `%s` payload field `%s` has enum type `%s`, whose variant `%s` carries a payload; nested enum payloads are not event-bindable yet",
						x.Name, label, head, cs.Name),
					"an event payload enum must have nullary variants only"))
				return
			}
		}
		return
	}
	c.add(belayerr.RunloopInbox(x.Line, x.Col,
		fmt.Sprintf("runloop `%s` payload field `%s` has type `%s`, which is not a declared enum or a wire-bindable scalar",
			x.Name, label, t.Text),
		"event payload fields are Int, String, Bool, Time, Decimal<scale>, a declared enum, or Tainted/List of those"))
}
