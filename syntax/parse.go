package syntax

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// Parse parses one Belay source file. On failure it returns a structured
// *errors.Err (E_PARSE for grammar violations, or the lexer's diagnostic).
func Parse(filename string, src []byte) (*File, error) {
	p := &parser{filename: filename, lx: NewLexer(src)}
	f := p.parseFile()
	if p.err == nil {
		if lexErr := p.lx.Err(); lexErr != nil {
			p.err = lexErr
		}
	}
	if p.err != nil {
		return nil, p.err
	}
	return f, nil
}

// ParseFile reads and parses path.
func ParseFile(path string) (*File, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(path, src)
}

// parser is a token-stream recursive-descent parser. There is one function per
// production; there is no parse table.
type parser struct {
	filename string
	lx       *Lexer
	toks     []Token
	pos      int
	err      *belayerr.Err
	// loopDepth is the number of enclosing loop bodies being parsed. It lets
	// the expression parser reject `break`/`continue`/`return`/`goto` inside
	// a loop with E_LOOP_ESCAPE (IT-1) instead of treating them as ordinary
	// symbols. It is zero everywhere outside a loop body.
	loopDepth int
}

func (p *parser) parseFile() *File {
	f := &File{}
	if p.peek().Kind == TokRegistry {
		f.Registry = p.parseRegistry()
	}
	// The module header (M19) comes before every declaration. A file without
	// one is an implicit legacy module named by its basename that exposes
	// everything, so every pre-M19 program keeps its meaning.
	if p.peek().Kind == TokModule {
		f.Module = p.parseModule()
	}
	for p.err == nil && p.peek().Kind != TokEOF {
		switch p.peek().Kind {
		case TokUse:
			if d, pack := p.parseUse(); d != nil {
				f.Uses = append(f.Uses, *d)
			} else if pack != nil {
				f.UsePacks = append(f.UsePacks, *pack)
			}
		case TokModule:
			p.fail(p.peek(), "the module header must be the first declaration",
				"move `module NAME exposing (...)` to the top of the file",
				"a file declares exactly one module")
			return f
		case TokFn:
			if d := p.parseFn(); d != nil {
				f.Decls = append(f.Decls, d)
			}
		case TokRoute:
			if d := p.parseRoute(); d != nil {
				f.Decls = append(f.Decls, d)
			}
		case TokForeign:
			if d := p.parseForeign(); d != nil {
				f.Decls = append(f.Decls, d)
			}
		case TokVerb:
			if d := p.parseVerb(); d != nil {
				f.Decls = append(f.Decls, d)
			}
		case TokLaw:
			if d := p.parseLaw(); d != nil {
				f.Decls = append(f.Decls, d)
			}
		case TokScope:
			if d := p.parseScope(); d != nil {
				f.Decls = append(f.Decls, d)
			}
		case TokIdent:
			// `role` and `body` are contextual declaration keywords, not
			// reserved words (the `read`/`trusted` rule): a program may still
			// name a parameter or field `body`. Only a top-level
			// `role NAME` / `body NAME { ... }` starts a declaration.
			switch p.peek().Text {
			case "rounding":
				p.next()
				mode := p.expectIdent("rounding mode after `rounding`")
				if p.err != nil {
					return f
				}
				if f.Rounding != "" {
					p.fail(p.peek(), "`rounding` is declared once",
						"the rounding policy governs every scale-crossing Decimal op; declare it once, program-level")
					return f
				}
				f.Rounding = mode
			case "role":
				if d := p.parseRole(); d != nil {
					f.Decls = append(f.Decls, d)
				}
			case "body":
				if d := p.parseBodyDecl(); d != nil {
					f.Decls = append(f.Decls, d)
				}
			case "rows":
				if d := p.parseRowsDecl(); d != nil {
					f.Decls = append(f.Decls, d)
				}
			case "runloop":
				// IT5-1a: `runloop NAME` is a contextual declaration keyword
				// (the `role`/`body`/`rows` precedent). It stays usable as an
				// ordinary name everywhere a declaration cannot begin.
				if d := p.parseRunloopDecl(); d != nil {
					f.Decls = append(f.Decls, d)
				}
			default:
				p.fail(p.peek(), "expected a declaration",
					"expected one of: module, use, role, body, rows, runloop, fn, route, foreign, verb, law, scope, type, enum, interface, impl, capability, world",
					"found "+p.describeToken(p.peek()))
				return f
			}
		case TokType:
			if d := p.parseTypeDecl(); d != nil {
				f.Decls = append(f.Decls, d)
			}
		case TokEnum:
			if d := p.parseEnumDecl(); d != nil {
				f.Decls = append(f.Decls, d)
			}
		case TokInterface:
			if d := p.parseInterfaceDecl(); d != nil {
				f.Decls = append(f.Decls, d)
			}
		case TokImpl:
			if d := p.parseImplDecl(); d != nil {
				f.Decls = append(f.Decls, d)
			}
		case TokCapability:
			if d := p.parseCapabilityDecl(); d != nil {
				f.Decls = append(f.Decls, d)
			}
		case TokWorld:
			if d := p.parseWorldDecl(); d != nil {
				f.Decls = append(f.Decls, d)
			}
		case TokRegistry:
			p.fail(p.peek(), "`registry` may appear only once, at the top of the file",
				"move the registry header above all declarations")
			return f
		default:
			p.fail(p.peek(), "expected a declaration",
				"expected one of: module, use, role, body, rows, runloop, fn, route, foreign, verb, law, scope, type, enum, interface, impl, capability, world",
				"found "+p.describeToken(p.peek()))
		}
	}
	if p.err == nil {
		p.checkUseImports(f.Uses, f.UsePacks)
	}
	return f
}

// parseModule parses the `module NAME exposing (item, ...)` header (M19). The
// module name must match the file basename: the file is the namespace, so a
// mismatch is deterministic rather than a naming preference.
func (p *parser) parseModule() *ModuleDecl {
	p.next() // module
	nameTok := p.peek()
	name := p.expectIdent("module name")
	if p.err != nil {
		return nil
	}
	d := &ModuleDecl{Name: name, Line: nameTok.Line, Col: nameTok.Col}
	if !p.want(TokExposing, "`exposing` and the module's expose list",
		"a module header is `module NAME exposing (item, ...)`",
		"`exposing ()` declares a module that exposes nothing") {
		return nil
	}
	if !p.want(TokLParen, "`(` after `exposing`",
		"the expose list is a parenthesized list, e.g. `exposing (balance_of)`") {
		return nil
	}
	seen := make(map[string]bool)
	for p.peek().Kind != TokRParen {
		itemTok := p.peek()
		item := p.expectIdent("exposed item name")
		if p.err != nil {
			return nil
		}
		if seen[item] {
			p.fail(itemTok, "duplicate exposed item `"+item+"`",
				"list each exposed item exactly once",
				"exposure growth appends a new name; repeats add nothing")
			return nil
		}
		seen[item] = true
		d.Exposes = append(d.Exposes, item)
		if p.accept(TokComma) {
			continue
		}
		break
	}
	if !p.want(TokRParen, "`)` closing the expose list") {
		return nil
	}
	p.checkModuleFilename(d, nameTok)
	return d
}

// checkModuleFilename enforces the M19 rule that an explicit module is named by
// its file. Display names such as `<stdin>` (and test-only names without a
// .belay suffix) have no basename to compare, so the rule applies only to a
// .belay file.
func (p *parser) checkModuleFilename(d *ModuleDecl, tok Token) {
	base := filepath.Base(p.filename)
	if !strings.HasSuffix(base, ".belay") {
		return
	}
	want := strings.TrimSuffix(base, ".belay")
	if want == d.Name {
		return
	}
	p.fail(tok, "module name `"+d.Name+"` does not match the file basename `"+want+"`",
		"the file is the namespace: users.belay declares `module users`",
		"rename the file, or rename the module header")
}

// parseUse parses one namespace import (M19): `use NAME` or `use NAME as
// ALIAS`, or one pack admission (PK-3): `use pack OWNER/IDENT as ALIAS`. The
// pack form is recognized by the `pack` identifier followed by a slash-bearing
// path; it returns a UsePackDecl instead of a UseDecl. Imports are
// conventionally grouped after the module header, but the parser accepts them
// anywhere at the top level and the formatter emits them as one header block.
func (p *parser) parseUse() (*UseDecl, *UsePackDecl) {
	t := p.next() // use
	if p.peek().Kind == TokIdent && p.peek().Text == "pack" &&
		p.peekN(1).Kind == TokPath && strings.Contains(p.peekN(1).Text, "/") {
		return nil, p.parseUsePack(t)
	}
	d := &UseDecl{Line: t.Line, Col: t.Col}
	d.Name = p.expectIdent("module name after `use`")
	if p.err != nil {
		return nil, nil
	}
	if p.accept(TokAs) {
		d.Alias = p.expectIdent("import alias after `as`")
		if p.err != nil {
			return nil, nil
		}
	}
	return d, nil
}

// parseUsePack parses `use pack OWNER/IDENT as ALIAS` (PK-3). The shape is
// fixed: the name is exactly two segments and the alias is mandatory. A
// deviation is E_PACK_NOTATION, assigned directly to p.err: p.fail always
// yields E_PARSE, and a malformed pack use is a recognizable notation defect,
// not an unknown token stream.
func (p *parser) parseUsePack(useTok Token) *UsePackDecl {
	p.next() // pack
	pathTok := p.peek()
	if pathTok.Kind != TokPath {
		p.err = belayerr.PackNotation(pathTok.Line, pathTok.Col,
			strings.TrimSpace("use pack "+pathTok.Text))
		return nil
	}
	p.next()
	d := &UsePackDecl{Name: pathTok.Text, Line: useTok.Line, Col: useTok.Col}
	if len(strings.Split(pathTok.Text, "/")) != 2 ||
		strings.HasPrefix(pathTok.Text, "/") || strings.HasSuffix(pathTok.Text, "/") {
		p.err = belayerr.PackNotation(pathTok.Line, pathTok.Col,
			"use pack "+pathTok.Text)
		return nil
	}
	if !p.accept(TokAs) {
		p.err = belayerr.PackNotation(useTok.Line, useTok.Col,
			"use pack "+pathTok.Text)
		return nil
	}
	aliasTok := p.peek()
	if aliasTok.Kind != TokIdent {
		p.err = belayerr.PackNotation(aliasTok.Line, aliasTok.Col,
			"use pack "+pathTok.Text+" as "+aliasTok.Text)
		return nil
	}
	p.next()
	d.Alias = aliasTok.Text
	return d
}

// checkUseImports rejects two imports bound to the same qualifier. The alias is
// the qualifier when present, otherwise the module's own name; `use users as u`
// followed by `use users as u` is a typo, not a useful second import. Pack uses
// participate in the same qualifier namespace (a pack alias is how its items
// are cited), but a pack NAME never does: `use acme` and `use pack acme/auth as
// auth` coexist, because the pack is cited as `auth.item`, never `acme.item`.
// A duplicate alias involving a pack use is E_PACK_NOTATION.
func (p *parser) checkUseImports(uses []UseDecl, packs []UsePackDecl) {
	seen := make(map[string]Token)
	for _, u := range uses {
		qual := u.Name
		if u.Alias != "" {
			qual = u.Alias
		}
		if first, ok := seen[qual]; ok {
			p.fail(Token{Line: u.Line, Col: u.Col},
				"duplicate import qualifier `"+qual+"`",
				fmt.Sprintf("already imported at %d:%d", first.Line, first.Col),
				"give one import a distinct alias: `use NAME as other`")
			return
		}
		seen[qual] = Token{Line: u.Line, Col: u.Col}
	}
	for _, u := range packs {
		if first, ok := seen[u.Alias]; ok {
			e := belayerr.PackNotation(u.Line, u.Col, "use pack "+u.Name+" as "+u.Alias)
			e.Hints = append([]string{
				fmt.Sprintf("the alias `%s` is already bound at %d:%d", u.Alias, first.Line, first.Col),
				"give one use a distinct alias",
			}, e.Hints...)
			p.err = e
			return
		}
		seen[u.Alias] = Token{Line: u.Line, Col: u.Col}
	}
}

func (p *parser) parseRegistry() *RegistryDecl {
	p.next() // registry
	name := p.expectQualified("registry name")
	versionTok := p.peek()
	// A version written without the leading `v` (for example `0.4.1`)
	// starts with a digit. Give the version-shaped diagnostic rather than a
	// generic one. NT-1: `0.4` now lexes as a decimal literal, so a
	// digit-leading version may arrive as TokDecimal as well as TokInt.
	if versionTok.Kind == TokInt || versionTok.Kind == TokDecimal {
		p.fail(versionTok, "registry version must be vSEMVER: `v<major>.<minor>.<patch>`",
			"found `"+versionTok.Text+"...`, which is missing the leading `v`",
			"for example `registry acme/auth v0.4.1`")
		return nil
	}
	version := p.expectQualified("registry version")
	if p.err != nil {
		return nil
	}
	if !ValidRegistryVersion(version) {
		p.fail(versionTok, "registry version must be vSEMVER: `v<major>.<minor>.<patch>`",
			"for example `registry acme/auth v0.4.1`",
			"the version pins the append-only registry as a whole")
		return nil
	}
	return &RegistryDecl{Name: name, Version: version}
}

// ValidRegistryVersion reports whether v is the canonical registry version
// spelling: a leading `v` followed by three dot-separated decimal components,
// e.g. `v0.4.1`. The registry is versioned as a unit, so no partial or
// prerelease forms are accepted in M3.
func ValidRegistryVersion(v string) bool {
	if len(v) < 2 || v[0] != 'v' {
		return false
	}
	parts := strings.Split(v[1:], ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return false
			}
		}
	}
	return true
}

func (p *parser) parseFn() *FnDecl {
	p.next() // fn
	name := p.expectIdent("function name")
	typeParams := p.parseTypeParams()
	if p.err != nil {
		return nil
	}
	if !p.want(TokLParen, "`(` after the function name",
		"parameters are declared as `(name: Type, ...)`") {
		return nil
	}
	params := p.parseParamsAfterOpen(TokRParen)
	if !p.want(TokArrow, "`->` and a return type",
		"every `fn` declares its return type, e.g. `-> Result<User, Error>`") {
		return nil
	}
	ret := p.parseType()
	contracts := p.parseContracts()
	body, parsed := p.parseBlock("function body")
	if p.err != nil {
		return nil
	}
	return &FnDecl{Name: name, TypeParams: typeParams, Params: params, Return: ret, Contracts: contracts, Body: body, BodyParsed: parsed}
}

func (p *parser) parseRoute() *RouteDecl {
	p.next() // route

	var method string
	switch t := p.next(); t.Kind {
	case TokGet:
		method = "GET"
	case TokPost:
		method = "POST"
	case TokPut:
		method = "PUT"
	case TokDelete:
		method = "DELETE"
	default:
		p.fail(t, "expected an HTTP method after `route`",
			"expected one of: GET, POST, PUT, DELETE")
		return nil
	}

	pathTok := p.peek()
	if pathTok.Kind != TokPath || !strings.HasPrefix(pathTok.Text, "/") {
		p.fail(pathTok, "expected a route path",
			"route paths start with `/`, e.g. `/student/:id/report`",
			"`:param` binds a declared, typed parameter by name")
		return nil
	}
	p.next()

	r := &RouteDecl{Method: method, Path: pathTok.Text}
	// M36a parser surface: `public` and `public_write` are contextual route
	// modifiers after the path (Q7 names `public_write` for an anonymous
	// state-changing route). Batch 2's world blanket consumes them; until
	// then they are recorded declarations that change no check.
	if p.peek().Kind == TokIdent {
		switch p.peek().Text {
		case "public":
			p.next()
			r.Public = true
		case "public_write":
			p.next()
			r.PublicWrite = true
		}
	}
	if p.accept(TokAs) {
		r.Alias = p.expectIdent("route alias")
		r.HasAlias = true
	}
	if p.peek().Kind == TokLParen {
		p.next()
		r.Params = p.parseParamsAfterOpen(TokRParen)
	}
	// T-1: `body NewClaim` attaches a declared JSON body schema. `body` is a
	// contextual identifier, so a route parameter or field may still use the
	// name. Inline `body { ... }` sugar is deliberately not part of T-1: a
	// named declaration is the reviewable shape.
	if p.peek().Kind == TokIdent && p.peek().Text == "body" {
		p.next()
		if p.peek().Kind == TokLBrace {
			p.fail(p.peek(), "inline body schemas are not supported",
				"declare the schema once: `body NewClaim { name: Tainted<String> }`",
				"then attach it: `route POST /claims body NewClaim`")
			return nil
		}
		r.BodyType = p.parseType()
		if p.err != nil {
			return nil
		}
	}
	if p.accept(TokArrow) {
		r.Return = p.parseType()
	}
	r.Contracts = p.parseContracts()
	r.Body, r.BodyParsed = p.parseBlock("route body")
	if p.err != nil {
		return nil
	}
	return r
}

func (p *parser) parseForeign() *ForeignDecl {
	p.next() // foreign
	f := &ForeignDecl{}

	// `trusted` is a tier modifier, not a reserved word in the M1 token set.
	if p.peek().Kind == TokIdent && p.peek().Text == "trusted" {
		f.Trusted = true
		p.next()
	}
	f.Name = p.expectQualified("foreign name")
	if p.err != nil {
		return nil
	}

	for p.accept(TokBounds) {
		for {
			name := p.expectQualified("bound name")
			if !p.want(TokLParen, "`(` after the bound name",
				"bounds are calls, e.g. `bounds net.to(.gemini_api)`") {
				return nil
			}
			args := p.parseArgsAfterOpen(TokRParen)
			if p.err != nil {
				return nil
			}
			f.Bounds = append(f.Bounds, VerbInstance{Name: name, Args: args, HasArgs: true})
			if !p.accept(TokComma) {
				break
			}
		}
	}

	if !p.want(TokLParen, "`(` starting the foreign signature") {
		return nil
	}
	f.Params = p.parseParamsAfterOpen(TokRParen)
	if !p.want(TokArrow, "`->` and a return type") {
		return nil
	}
	if p.peek().Kind == TokIdent && p.peek().Text == "body" {
		p.next()
		f.ResultBody = p.expectIdent("body schema name after `-> body`")
		if p.err != nil {
			return nil
		}
		// The declared return type is the opaque Row the schema shapes; the
		// schema itself supplies per-field typing/taint (TF-2).
		f.Return = &Type{Kind: TypeName, Name: "Row"}
	} else {
		f.Return = p.parseType()
	}

	// TF-1: the seam contract. Foreign declarations reuse the ordinary
	// contract-line parse (requires/ensures citations).
	f.Contracts = p.parseContracts()
	if p.err != nil {
		return nil
	}

	for p.accept(TokAcceptedRisk) {
		if !p.want(TokColon, "`:` after `accepted_risk`") {
			return nil
		}
		for {
			name := p.expectQualified("accepted-risk name")
			if p.err != nil {
				return nil
			}
			f.AcceptedRisk = append(f.AcceptedRisk, name)
			if !p.accept(TokComma) {
				break
			}
		}
	}

	// Pack-ization increment 2: the db engine is declaration-owned. `engine:`
	// names the engine a foreign implements, mirroring `accepted_risk:`'s
	// colon-led clause (a contextual identifier, not a reserved word, so an
	// ordinary name `engine` keeps working). One engine per declaration; the
	// value is a qualified name, validated by the checker against the closed
	// engine set.
	if p.peek().Kind == TokIdent && p.peek().Text == "engine" {
		p.next()
		if !p.want(TokColon, "`:` after `engine`",
			"the engine clause is `engine: go.sqlite`") {
			return nil
		}
		f.Engine = p.expectQualified("engine name after `engine:`")
		if p.err != nil {
			return nil
		}
		if p.peek().Kind == TokIdent && p.peek().Text == "engine" {
			p.fail(p.peek(), "a foreign declares one engine",
				"the engine clause is `engine: NAME`, declared once")
			return nil
		}
		// Sealed-at-rest I6 (storage-generalization §9.2.2): the `plain`
		// word immediately after the engine name is the at-rest opt-out —
		// mapped engines seal their fields blobs by default, and this
		// declaration opts out (all tables plaintext or none, one audited
		// path). The word is accepted ONLY here, attached to an engine
		// clause; below, a stray `plain` on a non-engine foreign is a
		// targeted refusal, never a silently ignored word.
		if p.peek().Kind == TokIdent && p.peek().Text == "plain" {
			p.next()
			f.Plain = true
		}
	} else if p.peek().Kind == TokIdent && p.peek().Text == "plain" {
		p.fail(p.peek(), "the `plain` sealing opt-out belongs to an engine declaration",
			"mapped db engines seal their fields at rest by default; `plain` opts an engine declaration out",
			"write `engine: <engine> plain` on the db foreign, or remove `plain`")
		return nil
	}

	sort.SliceStable(f.Bounds, func(i, j int) bool {
		return f.Bounds[i].Canonical() < f.Bounds[j].Canonical()
	})
	sort.Strings(f.AcceptedRisk)
	if p.err != nil {
		return nil
	}
	return f
}

func (p *parser) parseVerb() *VerbDecl {
	p.next() // verb
	name := p.expectIdent("verb name")
	typeParams := p.parseTypeParams()
	if p.err != nil {
		return nil
	}
	if !p.want(TokLParen, "`(` after the verb name") {
		return nil
	}
	params := p.parseParamsAfterOpen(TokRParen)
	if !p.want(TokColon, "`:` after the verb signature",
		"a composite declares its constituents as `ensures` lines") {
		return nil
	}

	var ensures []VerbInstance
	for p.peek().Kind == TokEnsures {
		p.next()
		v := p.parseVerbInstance()
		if v == nil {
			return nil
		}
		ensures = append(ensures, *v)
	}
	if p.err != nil {
		return nil
	}
	if len(ensures) == 0 {
		p.fail(p.peek(), "verb declaration requires at least one `ensures` line",
			"a composite is a conjunction of admitted verb instances")
		return nil
	}
	sort.SliceStable(ensures, func(i, j int) bool {
		return ensures[i].Canonical() < ensures[j].Canonical()
	})
	return &VerbDecl{Name: name, TypeParams: typeParams, Params: params, Ensures: ensures}
}

func (p *parser) parseLaw() *LawDecl {
	p.next() // law
	name := p.expectIdent("law name")
	if !p.want(TokColon, "`:` after the law name") {
		return nil
	}
	// Law claim operands carry the body term grammar (M12), so arithmetic,
	// `len(...)`, and `++` must lex from here through the last claim. The mode
	// is scoped to this declaration: the next declaration keyword lexes
	// normally and the flag is cleared on return.
	p.lx.termMode = true
	defer func() { p.lx.termMode = false }()

	var quantifiers []Quantifier
	for p.accept(TokFor) {
		qname := p.expectIdent("quantified variable name")
		if !p.want(TokColon, "`:` after the quantified variable") {
			return nil
		}
		qtype := p.parseType()
		if p.err != nil {
			return nil
		}
		quantifiers = append(quantifiers, Quantifier{Name: qname, Type: qtype})
	}

	var claims []Expr
	for {
		k := p.peek().Kind
		// `role` and `runloop` are contextual declaration keywords (not
		// reserved words), so the law body must stop before them just as it
		// stops before a reserved-word declaration.
		if k == TokEOF || isDeclStart(k) ||
			(k == TokIdent && (p.peek().Text == "role" || p.peek().Text == "runloop")) {
			break
		}
		if k == TokFor {
			p.fail(p.peek(), "`for` quantifiers must precede all claims",
				"move the `for` line above the first claim")
			break
		}
		if k == TokRequires || k == TokEnsures || k == TokBounds || k == TokAcceptedRisk {
			p.fail(p.peek(), "expected a law claim",
				"`requires` and `ensures` belong to function contracts, not laws")
			break
		}
		e := p.parseExpr()
		if e == nil {
			break
		}
		claims = append(claims, e)
	}
	if p.err != nil {
		return nil
	}
	if len(claims) == 0 {
		p.fail(p.peek(), "law declaration requires at least one claim",
			"claims compare values and verb results, e.g. `e in audit_log implies audited(e)`")
		return nil
	}
	return &LawDecl{Name: name, For: quantifiers, Claims: claims}
}

// parseRole parses `role NAME` (M36a). `role` is contextual (see parseFile),
// so a declaration is exactly two tokens: the keyword and the nominal name.
// A role has no body and no constructor; a stray token after the name is left
// to the next top-level parse, which reports it at its own position.
func (p *parser) parseRole() *RoleDecl {
	p.next() // role
	name := p.expectIdent("role name")
	if p.err != nil {
		return nil
	}
	return &RoleDecl{Name: name}
}

func (p *parser) parseScope() *ScopeDecl {
	p.next() // scope
	name := p.expectIdent("scope name")
	if !p.want(TokLParen, "`(` after the scope name") {
		return nil
	}
	pname := p.expectIdent("scope parameter name")
	if !p.want(TokColon, "`:` after the scope parameter name") {
		return nil
	}
	ptype := p.parseType()
	if !p.want(TokRParen, "`)` closing the scope declaration") {
		return nil
	}
	if p.err != nil {
		return nil
	}
	// M36a: the optional `for ROLE` mapping. The legacy contract-scope form
	// (`scope Org(id: OrgId)`) stays legal with For empty; the mapping
	// form names the role whose Principal may derive this data view (M36b).
	var role string
	if p.accept(TokFor) {
		role = p.expectIdent("role name after `for`")
		if p.err != nil {
			return nil
		}
	}
	// I2 (tenancy RFC ruling Q1): the optional `kind TOKEN` clause on the
	// role→scope edge. `kind` is a contextual keyword beside `for` (the
	// `role`/`body`/`rows` precedent): only an identifier spelled `kind`
	// directly after the role mapping — or positionally after the parameter
	// list on a no-`for` scope — opens the clause. No other declaration can
	// begin with the identifier `kind`, so the look-ahead is unambiguous.
	// The CHECKER refuses a kind on a no-`for` scope (no role edge to bind)
	// and refuses a token outside the closed owner/org/admin set.
	var kind string
	if p.peek().Kind == TokIdent && p.peek().Text == "kind" {
		p.next()
		kind = p.expectIdent("kind token after `kind`")
		if p.err != nil {
			return nil
		}
	}
	return &ScopeDecl{Name: name, Param: Param{Name: pname, Type: ptype}, For: role, Kind: kind}
}

// parseBodyDecl parses `body NAME { field: Type ... }` (T-1). The field grammar
// is exactly the struct grammar, so a body schema is reviewed like a record;
// the checker holds it to the total taint rule. `body` is contextual, so a
// field or parameter may still be named `body`.
func (p *parser) parseBodyDecl() *BodyDecl {
	p.next() // body
	name := p.expectIdent("body name")
	text, line, col, ok := p.parseDeclBody("body body")
	if !ok {
		return nil
	}
	sub := &parser{filename: p.filename, lx: NewBodyLexerAt([]byte(text), line, col)}
	fields := sub.parseStructFields(name)
	if sub.err != nil {
		p.err = sub.err
		return nil
	}
	return &BodyDecl{Name: name, Fields: fields}
}

// parseRowsDecl parses the optional aggregate row schema `rows NAME { field:
// Type ... }`. It reuses the struct field grammar, exactly like `body`, so a
// row schema is reviewed like a record. `rows` is contextual: a field or
// parameter may still be named `rows`.
func (p *parser) parseRowsDecl() *RowsDecl {
	p.next() // rows
	name := p.expectIdent("rows schema name")
	text, line, col, ok := p.parseDeclBody("rows body")
	if !ok {
		return nil
	}
	sub := &parser{filename: p.filename, lx: NewBodyLexerAt([]byte(text), line, col)}
	fields := sub.parseStructFields(name)
	if sub.err != nil {
		p.err = sub.err
		return nil
	}
	return &RowsDecl{Name: name, Fields: fields}
}

// parseRunloopDecl parses the runloop surface (IT5-1a). Header clauses are
// fixed and appear in order on their own lines; declaration mode has no
// newline tokens, so the parser walks the clauses by their contextual names
// exactly as parseInterfaceDecl walks its modifiers. The arms block is
// captured by the lexer and re-lexed in declaration mode so each arm keeps
// absolute source positions.
func (p *parser) parseRunloopDecl() *RunloopDecl {
	start := p.next() // runloop
	d := &RunloopDecl{Line: start.Line, Col: start.Col}
	d.Name = p.expectIdent("runloop name")
	if p.err != nil {
		return nil
	}

	// on inbox(<Type>)
	if !p.want(TokOn, "`on inbox(Type)` after the runloop name",
		"a runloop declares the inbox it consumes: `on inbox(MessageType)`") {
		return nil
	}
	if !p.wantWord("inbox", "`inbox` after `on`") {
		return nil
	}
	if !p.want(TokLParen, "`(` and the inbox type") {
		return nil
	}
	d.Inbox = p.parseType()
	if p.err != nil {
		return nil
	}
	if !p.want(TokRParen, "`)` closing the inbox type") {
		return nil
	}

	// capacity <Int>
	if !p.wantWord("capacity", "`capacity <Int>`") {
		return nil
	}
	capacity, ok := p.parseRunloopInt("capacity")
	if !ok {
		return nil
	}
	d.Capacity = capacity

	// drain at_most(<Int>)
	if !p.wantWord("drain", "`drain at_most(<Int>)`") {
		return nil
	}
	if !p.wantWord("at_most", "`at_most(<Int>)` after `drain`") {
		return nil
	}
	if !p.want(TokLParen, "`(` and the drain bound") {
		return nil
	}
	if d.Drain, _ = p.parseRunloopInt("drain at_most"); p.err != nil {
		return nil
	}
	if !p.want(TokRParen, "`)` closing the drain bound") {
		return nil
	}

	// state <Type>
	if !p.wantWord("state", "`state <Type>`") {
		return nil
	}
	d.State = p.parseType()
	if p.err != nil {
		return nil
	}

	// init <fn>(<args>)
	if !p.wantWord("init", "`init <fn>(<args>)`") {
		return nil
	}
	d.Init = p.parseRunloopCall("init")
	if p.err != nil {
		return nil
	}

	// invariant <fn> (optional)
	if p.peek().Kind == TokIdent && p.peek().Text == "invariant" {
		p.next()
		d.Invariant = p.expectIdent("invariant function name")
		if p.err != nil {
			return nil
		}
	}

	// ensures <law> and pin "<file>" (both optional, either order). The two
	// clauses are the trace-pin surface: `ensures` names a declared law over
	// the final replayed state; `pin` names the committed record beside the
	// source. The grammar keeps them optional so the missing-pin refusal is a
	// check row (E_RUNLOOP_UNPINNED), not a parse error.
	for {
		t := p.peek()
		switch {
		case t.Kind == TokEnsures || (t.Kind == TokIdent && t.Text == "ensures"):
			if d.Ensures != "" {
				p.fail(t, "duplicate `ensures` clause",
					"a runloop names one law over its final state")
				return nil
			}
			p.next()
			d.Ensures = p.expectIdent("ensures law name")
			if p.err != nil {
				return nil
			}
		case t.Kind == TokIdent && t.Text == "pin":
			if d.Pin != "" {
				p.fail(t, "duplicate `pin` clause",
					"a runloop owns one committed replay record")
				return nil
			}
			p.next()
			lit := p.peek()
			if lit.Kind != TokString || lit.Segs != nil {
				p.fail(lit, "expected a string literal after `pin`",
					"the pin names a record file beside the source: `pin \"orders.pin\"`",
					"the path is a plain string, never an interpolated one",
					"found "+p.describeToken(lit))
				return nil
			}
			p.next()
			d.Pin = lit.Text
		default:
			goto clausesDone
		}
	}
clausesDone:

	// with <name>: <CapType>, ... (optional; EG-1). A grant is required
	// exactly when a handler or init references it, so a pure loop declares
	// nothing and pays no authority noise. The clause, when present, still
	// names at least one grant.
	if p.peek().Kind == TokIdent && p.peek().Text == "with" {
		p.next()
		for {
			gname := p.expectIdent("capability parameter name in `with`")
			if p.err != nil {
				return nil
			}
			if !p.want(TokColon, "`:` after capability parameter `"+gname+"`") {
				return nil
			}
			gtype := p.parseType()
			if p.err != nil {
				return nil
			}
			d.Grants = append(d.Grants, RunloopGrant{Name: gname, CapType: gtype})
			if p.accept(TokComma) {
				continue
			}
			break
		}
	}

	text, line, col, ok := p.parseDeclBody("runloop body")
	if !ok {
		return nil
	}
	sub := &parser{filename: p.filename, lx: NewLexerAt([]byte(text), line, col)}
	d.Arms = sub.parseRunloopArms()
	if sub.err != nil {
		p.err = sub.err
		return nil
	}
	return d
}

// wantWord consumes a contextual keyword (a TokIdent with the exact spelling).
func (p *parser) wantWord(word, what string) bool {
	t := p.peek()
	if t.Kind == TokIdent && t.Text == word {
		p.next()
		return true
	}
	p.fail(t, "expected "+what, "found "+p.describeToken(t))
	return false
}

// parseRunloopInt consumes an integer literal and returns its value.
func (p *parser) parseRunloopInt(what string) (int, bool) {
	t := p.peek()
	if t.Kind != TokInt {
		p.fail(t, "expected an Int literal for `"+what+"`",
			"capacity and drain bounds are plain integers, e.g. `4096`",
			"found "+p.describeToken(t))
		return 0, false
	}
	p.next()
	n, err := strconv.ParseInt(t.Text, 10, 64)
	if err != nil {
		p.fail(t, "`"+what+"` is out of range for Int",
			"Belay's Int is a signed 64-bit integer",
			"found "+t.Text)
		return 0, false
	}
	return int(n), true
}

// parseRunloopCall parses `<fn>(<args>)`.
func (p *parser) parseRunloopCall(what string) *RunloopCall {
	name := p.expectIdent("function name in runloop `" + what + "`")
	if p.err != nil {
		return nil
	}
	if !p.want(TokLParen, "`(` after `"+name+"`") {
		return nil
	}
	args := p.parseRunloopArgs(TokRParen)
	if p.err != nil {
		return nil
	}
	return &RunloopCall{Name: name, Args: args}
}

// parseRunloopArgs parses a comma-separated list of simple arguments and
// consumes the closing delimiter. A simple argument is an identifier/path, a
// literal, or a call whose arguments are themselves simple.
func (p *parser) parseRunloopArgs(close TokenKind) []Arg {
	p.skipNewlines()
	if p.peek().Kind == close {
		p.next()
		return nil
	}
	var args []Arg
	for {
		p.skipNewlines()
		a, ok := p.parseRunloopArg()
		if !ok {
			return args
		}
		args = append(args, a)
		if p.accept(TokComma) {
			p.skipNewlines()
			if p.peek().Kind == close {
				p.next()
				return args
			}
			continue
		}
		p.expect(close, "`,` or a closing delimiter after the argument")
		return args
	}
}

func (p *parser) parseRunloopArg() (Arg, bool) {
	t := p.peek()
	switch t.Kind {
	case TokString:
		if t.Segs != nil {
			p.fail(t, "a runloop argument cannot use string interpolation",
				"runloop arguments are symbols or literals only")
			return Arg{}, false
		}
		p.next()
		return Arg{Kind: ArgLiteral, Lit: LitString, Value: t.Text}, true
	case TokInt:
		p.next()
		return Arg{Kind: ArgLiteral, Lit: LitInt, Value: t.Text}, true
	case TokIdent, TokPath:
		p.next()
		text := t.Text
		if p.peek().Kind == TokLParen {
			p.next()
			inner := p.parseRunloopArgs(TokRParen)
			if p.err != nil {
				return Arg{}, false
			}
			text += "(" + CanonicalArgs(inner) + ")"
		}
		return Arg{Kind: ArgSym, Value: text}, true
	default:
		p.fail(t, "expected a simple runloop argument",
			"arguments are symbols, literals, or calls of those",
			"runloop arms and handlers take no expression sub-language")
		return Arg{}, false
	}
}

// parseRunloopArms parses the closed handler set inside a runloop's arms block.
func (p *parser) parseRunloopArms() []RunloopArm {
	var arms []RunloopArm
	for p.err == nil && p.peek().Kind != TokEOF {
		w := p.peek()
		if w.Kind != TokWhen {
			p.fail(w, "expected a runloop arm",
				"arms are `when Enum.Variant(bindings) -> handler(args)`",
				"found "+p.describeToken(w))
			return arms
		}
		p.next() // when
		vt := p.peek()
		if vt.Kind != TokIdent && vt.Kind != TokPath {
			p.fail(vt, "expected `Enum.Variant` after `when`",
				"an arm names one inbox variant, e.g. `when OrderMsg.Placed(p)`",
				"found "+p.describeToken(vt))
			return arms
		}
		p.next()
		arm := RunloopArm{Variant: vt.Text, Line: vt.Line, Col: vt.Col}
		if !p.want(TokLParen, "`(` and the arm's bindings") {
			return arms
		}
		arm.Bindings = p.parseRunloopArgs(TokRParen)
		if p.err != nil {
			return arms
		}
		if !p.want(TokArrow, "`->` and the arm's handler",
			"an arm is `when Enum.Variant(bindings) -> handler(args)`") {
			return arms
		}
		arm.Handler = p.expectIdent("handler function name")
		if p.err != nil {
			return arms
		}
		if !p.want(TokLParen, "`(` and the handler's arguments") {
			return arms
		}
		arm.Args = p.parseRunloopArgs(TokRParen)
		if p.err != nil {
			return arms
		}
		arms = append(arms, arm)
	}
	return arms
}

// parseTypeDecl parses `type NAME { field: Type ... }`. The body is captured
// by the lexer as one opaque block; it is re-lexed in body mode so newlines
// are reliable field separators and its diagnostics carry absolute file
// positions. Commas are accepted as separators too, but canonical form is one
// field per line.
func (p *parser) parseTypeDecl() *TypeDecl {
	p.next() // type
	name := p.expectIdent("type name")
	text, line, col, ok := p.parseDeclBody("type body")
	if !ok {
		return nil
	}
	sub := &parser{filename: p.filename, lx: NewBodyLexerAt([]byte(text), line, col)}
	fields := sub.parseStructFields(name)
	if sub.err != nil {
		p.err = sub.err
		return nil
	}
	return &TypeDecl{Name: name, Fields: fields}
}

// parseEnumDecl parses `enum NAME<T, E> { case, case(payload: Type), ... }`.
func (p *parser) parseEnumDecl() *EnumDecl {
	p.next() // enum
	name := p.expectIdent("enum name")
	typeParams := p.parseTypeParamNames()
	text, line, col, ok := p.parseDeclBody("enum body")
	if !ok {
		return nil
	}
	sub := &parser{filename: p.filename, lx: NewBodyLexerAt([]byte(text), line, col)}
	cases := sub.parseEnumCases(name)
	if sub.err != nil {
		p.err = sub.err
		return nil
	}
	return &EnumDecl{Name: name, TypeParams: typeParams, Cases: cases}
}

// parseInterfaceDecl parses `interface NAME[ read][ extends A, B] { fn ... }`.
// The `read` modifier is an identifier, not a keyword (exactly like `trusted`
// on a foreign), so existing programs using `read` as a name keep parsing. The
// body is captured by the lexer and re-lexed in declaration mode: each method
// signature is a `fn` line with an optional contract block and no body. Method
// order is preserved so canonical rendering is declaration order.
func (p *parser) parseInterfaceDecl() *InterfaceDecl {
	p.next() // interface
	name := p.expectIdent("interface name")
	d := &InterfaceDecl{Name: name}
	sawExtends := false
	for {
		if p.peek().Kind == TokIdent && p.peek().Text == "read" {
			if d.Read {
				p.fail(p.peek(), "duplicate `read` modifier",
					"an interface is read-authority at most once")
				return nil
			}
			p.next()
			d.Read = true
			continue
		}
		if p.peek().Kind == TokIdent && p.peek().Text == "binds_identity" {
			// M36a: identity-bound authority. Contextual like `read`, so a
			// program may still use the spelling as an ordinary name.
			if d.BindsIdentity {
				p.fail(p.peek(), "duplicate `binds_identity` modifier",
					"an interface is identity-bound at most once")
				return nil
			}
			p.next()
			d.BindsIdentity = true
			continue
		}
		if p.peek().Kind == TokExtends {
			if sawExtends {
				p.fail(p.peek(), "duplicate `extends` clause",
					"list every composed interface in one `extends A, B`")
				return nil
			}
			sawExtends = true
			p.next()
			for {
				d.Extends = append(d.Extends, p.expectIdent("extended interface name"))
				if p.err != nil {
					return nil
				}
				if p.accept(TokComma) {
					continue
				}
				break
			}
			continue
		}
		break
	}
	text, line, col, ok := p.parseDeclBody("interface body")
	if !ok {
		return nil
	}
	sub := &parser{filename: p.filename, lx: NewLexerAt([]byte(text), line, col)}
	d.Methods = sub.parseInterfaceMethods(name)
	if sub.err != nil {
		p.err = sub.err
		return nil
	}
	return d
}

// parseInterfaceMethods parses the `fn` signatures of an interface body.
func (p *parser) parseInterfaceMethods(iface string) []InterfaceMethod {
	var methods []InterfaceMethod
	for p.err == nil && p.peek().Kind == TokFn {
		p.next()
		m := InterfaceMethod{Name: p.expectIdent("method name in interface `" + iface + "`")}
		if p.err != nil {
			return methods
		}
		if !p.want(TokLParen, "`(` after interface method `"+m.Name+"`",
			"interface methods are declared `fn name(param: Type, ...) -> Type`") {
			return methods
		}
		m.Params = p.parseParamsAfterOpen(TokRParen)
		if !p.want(TokArrow, "`->` and a return type",
			"every interface method declares its return type") {
			return methods
		}
		m.Return = p.parseType()
		m.Contracts = p.parseContracts()
		if p.err != nil {
			return methods
		}
		methods = append(methods, m)
	}
	if p.err == nil && p.peek().Kind != TokEOF {
		p.fail(p.peek(), "expected an interface method signature",
			"an interface body is a list of `fn name(params) -> Type` signatures",
			"interface methods have no body: every impl supplies one")
	}
	return methods
}

// parseImplDecl parses `impl Interface for Type { fn ... { body } }`. The body
// is re-lexed in declaration mode, so each method's `{ ... }` is captured as an
// opaque block and canonicalized exactly like an `fn` body.
func (p *parser) parseImplDecl() *ImplDecl {
	p.next() // impl
	d := &ImplDecl{Interface: p.expectIdent("interface name after `impl`")}
	if p.err != nil {
		return nil
	}
	if !p.want(TokFor, "`for` and the implementing type",
		"an implementation is `impl InterfaceName for TypeName { ... }`",
		"satisfaction is explicit: a type implements an interface only when an impl says so") {
		return nil
	}
	d.For = p.expectQualified("implementing type name")
	if p.err != nil {
		return nil
	}
	text, line, col, ok := p.parseDeclBody("impl body")
	if !ok {
		return nil
	}
	sub := &parser{filename: p.filename, lx: NewLexerAt([]byte(text), line, col)}
	d.Methods = sub.parseImplMethods(d.Interface, d.For)
	if sub.err != nil {
		p.err = sub.err
		return nil
	}
	return d
}

// parseImplMethods parses the method implementations of an impl body.
func (p *parser) parseImplMethods(iface, typ string) []ImplMethod {
	var methods []ImplMethod
	for p.err == nil && p.peek().Kind == TokFn {
		p.next()
		m := ImplMethod{Name: p.expectIdent("method name in `impl " + iface + " for " + typ + "`")}
		if p.err != nil {
			return methods
		}
		if !p.want(TokLParen, "`(` after impl method `"+m.Name+"`") {
			return methods
		}
		m.Params = p.parseParamsAfterOpen(TokRParen)
		if !p.want(TokArrow, "`->` and a return type") {
			return methods
		}
		m.Return = p.parseType()
		m.Contracts = p.parseContracts()
		m.Body, m.BodyParsed = p.parseBlock("method body")
		if p.err != nil {
			return methods
		}
		methods = append(methods, m)
	}
	if p.err == nil && p.peek().Kind != TokEOF {
		p.fail(p.peek(), "expected a method implementation",
			"an impl body is a list of `fn name(params) -> Type { body }`",
			"every interface method must be implemented")
	}
	return methods
}

// parseWorldDecl parses a world body (M18b, roots added by M28b, deployment
// added by TR-5):
//
//	world NAME {
//	  deployment: local
//	  fs_root: "./data"
//	  secrets: "api_key"
//	  capability Head: Iface, ...
//	}
//
// The body is re-lexed in declaration mode; each entry starts with the
// `capability` keyword or a pseudo-keyword (`fs_root`, `deployment`, `secrets`),
// so entries need no separator.
func (p *parser) parseWorldDecl() *WorldDecl {
	p.next() // world
	d := &WorldDecl{Name: p.expectIdent("world name")}
	if p.err != nil {
		return nil
	}
	text, line, col, ok := p.parseDeclBody("world body")
	if !ok {
		return nil
	}
	sub := &parser{filename: p.filename, lx: NewLexerAt([]byte(text), line, col)}
	var deployment string
	var secrets []SecretDecl
	d.FSRoots, d.Capabilities, secrets, deployment = sub.parseWorldBody(d.Name)
	if sub.err != nil {
		p.err = sub.err
		return nil
	}
	d.Deployment = deployment
	d.Secrets = secrets
	return d
}

// parseWorldBody parses the entries of a world body: `deployment: local`,
// `fs_root: "PATH"`, `secrets: "NAME"` and `capability NAME: Interface, ...`
// (M28b, TR-5, SE-1). Roots, secrets, and capabilities are returned in
// declaration order (the formatter canonicalizes all of them). A world
// declares its deployment at most once, and each secret name at most once.
func (p *parser) parseWorldBody(world string) ([]FSRoot, []WorldCapability, []SecretDecl, string) {
	var roots []FSRoot
	var caps []WorldCapability
	var secrets []SecretDecl
	secretSeen := make(map[string]bool)
	deployment := ""
	deploymentSet := false
	for p.err == nil {
		switch {
		case p.peek().Kind == TokCapability:
			c, ok := p.parseWorldCapability(world)
			if !ok {
				return roots, caps, secrets, deployment
			}
			caps = append(caps, c)
		case p.peek().Kind == TokIdent && p.peek().Text == "fs_root":
			root, ok := p.parseWorldFSRoot(world)
			if !ok {
				return roots, caps, secrets, deployment
			}
			roots = append(roots, root)
		case p.peek().Kind == TokIdent && p.peek().Text == "secrets":
			decls, ok := p.parseWorldSecrets(world, secretSeen)
			if !ok {
				return roots, caps, secrets, deployment
			}
			secrets = append(secrets, decls...)
		case p.peek().Kind == TokIdent && p.peek().Text == "deployment":
			if deploymentSet {
				p.fail(p.peek(), "world `"+world+"` declares `deployment` more than once",
					"a world has exactly one declared data tier",
					"declared tiers are local, ci, shared")
				return roots, caps, secrets, deployment
			}
			value, ok := p.parseWorldDeployment(world)
			if !ok {
				return roots, caps, secrets, deployment
			}
			deployment = value
			deploymentSet = true
		case p.peek().Kind == TokEOF:
			return roots, caps, secrets, deployment
		default:
			p.fail(p.peek(), "expected a `capability`, `fs_root`, `secrets`, or `deployment` entry in world `"+world+"`",
				"a world body is a list of `capability Name: Interface, ...` entries",
				"`fs_root: \"path\"` entries for real-fs worlds",
				"`secrets: \"name\"` entries for the secrets the human provisions",
				"and one `deployment: local | ci | shared` entry for the data tier")
			return roots, caps, secrets, deployment
		}
	}
	return roots, caps, secrets, deployment
}

// parseWorldCapability parses `capability NAME: Interface, Interface`.
func (p *parser) parseWorldCapability(world string) (WorldCapability, bool) {
	p.next() // capability
	c := WorldCapability{Name: p.expectIdent("capability name in world `" + world + "`")}
	if p.err != nil {
		return c, false
	}
	if !p.want(TokColon, "`:` and the interface set provided in world `"+world+"`",
		"a world entry is `capability Name: Interface, ...`") {
		return c, false
	}
	for {
		c.Interfaces = append(c.Interfaces, p.expectIdent("interface name in world `"+world+"`"))
		if p.err != nil {
			return c, false
		}
		if p.accept(TokComma) {
			continue
		}
		return c, true
	}
}

// parseWorldDeployment parses `deployment: local | ci | shared` (TR-5). The
// value must be a bare identifier: the tier is an operator-owned declaration,
// never a computed value. The parser accepts any identifier and lets the
// checker validate the tier, so an unknown value is a check-time
// `E_DEPLOYMENT` with did-you-mean hints rather than a confusing parse error.
func (p *parser) parseWorldDeployment(world string) (string, bool) {
	p.next() // deployment
	if !p.want(TokColon, "`:` after `deployment` in world `"+world+"`",
		"a deployment entry is `deployment: local`") {
		return "", false
	}
	tok := p.peek()
	if tok.Kind != TokIdent {
		p.fail(tok, "expected `local`, `ci`, or `shared` after `deployment:` in world `"+world+"`",
			"the tier is declared as a bare identifier, e.g. `deployment: local`",
			"declared tiers are local, ci, shared")
		return "", false
	}
	p.next()
	return tok.Text, true
}

// parseWorldFSRoot parses `fs_root: "path"` (M28b). The path must be a plain
// string literal: interpolation would make the deployment root a runtime value,
// and a root is a reviewed, human-written declaration.
func (p *parser) parseWorldFSRoot(world string) (FSRoot, bool) {
	p.next() // fs_root
	var root FSRoot
	if !p.want(TokColon, "`:` after `fs_root` in world `"+world+"`",
		"a root entry is `fs_root: \"./data\"`") {
		return root, false
	}
	tok := p.peek()
	if tok.Kind != TokString {
		p.fail(tok, "expected a string literal path after `fs_root:` in world `"+world+"`",
			"a root entry is `fs_root: \"./data\"`")
		return root, false
	}
	p.next()
	if len(tok.Segs) > 0 {
		p.fail(tok, "an fs_root path must be a plain string literal",
			"a root is a reviewed deployment declaration, not a computed value")
		return root, false
	}
	if tok.Text == "" {
		p.fail(tok, "an fs_root path must not be empty",
			"try `fs_root: \"./data\"`")
		return root, false
	}
	root = FSRoot{Path: tok.Text, Line: tok.Line, Col: tok.Col}
	return root, true
}

// parseWorldSecrets parses one world secret declaration (SE-1). The canonical
// spelling is the per-entry form `secrets: "name"`, with an optional
// provisioning hint `as provided | as generated` (absent means provided); the
// design note's bracketed list `secrets ["n1", "n2" as generated]` is accepted
// as an alias and the formatter canonicalizes both to per-entry lines. The
// name is a clean string literal: interpolation would make the declared secret
// a runtime value, and a secret name is a reviewed, human-owned declaration.
// An empty name, an empty list, a duplicate name (across the whole body, both
// forms), and an unknown kind are diagnostics. `seen` carries the names already
// declared in this world body.
func (p *parser) parseWorldSecrets(world string, seen map[string]bool) ([]SecretDecl, bool) {
	p.next() // secrets
	var out []SecretDecl
	if p.peek().Kind == TokLBracket {
		p.next()
		if p.peek().Kind == TokRBracket {
			p.fail(p.peek(), "world `"+world+"` declares an empty secret list",
				"a world that declares no secrets needs no secrets clause",
				"e.g. `secrets: \"api_key\"`")
			return nil, false
		}
		for {
			d, ok := p.parseSecretName(world, seen)
			if !ok {
				return nil, false
			}
			out = append(out, d)
			if p.accept(TokComma) {
				continue
			}
			if p.peek().Kind == TokString {
				continue
			}
			break
		}
		if !p.want(TokRBracket, "`]` closing the secret list",
			"the secrets clause spells the declared names as string literals") {
			return nil, false
		}
		return out, true
	}
	if !p.want(TokColon, "`:` after `secrets` in world `"+world+"`",
		"a secret entry is `secrets: \"name\"`") {
		return nil, false
	}
	d, ok := p.parseSecretName(world, seen)
	if !ok {
		return nil, false
	}
	return []SecretDecl{d}, true
}

// parseSecretName parses the `"name" [as provided | as generated]` payload of
// one secret declaration. The kind hint is checked here (not left to the
// checker) because it is a two-word closed set, not an open identifier: a
// misspelling is a declaration defect at the exact site.
func (p *parser) parseSecretName(world string, seen map[string]bool) (SecretDecl, bool) {
	var d SecretDecl
	tok := p.peek()
	if tok.Kind != TokString {
		p.fail(tok, "expected a string literal name after `secrets:` in world `"+world+"`",
			"a secret entry is `secrets: \"name\"`")
		return d, false
	}
	p.next()
	if len(tok.Segs) > 0 {
		p.fail(tok, "a secret name must be a clean string literal",
			"the secrets clause is a declaration-time constant, never interpolation",
			"e.g. `secrets: \"api_key\"`")
		return d, false
	}
	if tok.Text == "" {
		p.fail(tok, "a secret name must not be empty",
			"try `secrets: \"api_key\"`")
		return d, false
	}
	if seen[tok.Text] {
		p.fail(tok, "duplicate secret `"+tok.Text+"` in world `"+world+"`",
			"each secret name appears once in the world's declaration")
		return d, false
	}
	seen[tok.Text] = true
	d = SecretDecl{Name: tok.Text}
	if p.accept(TokAs) {
		kind := p.peek()
		if kind.Kind != TokIdent || (kind.Text != "provided" && kind.Text != "generated") {
			p.fail(kind, "unknown secret kind after `as` in world `"+world+"`",
				"the provisioning hint is `as provided` or `as generated`")
			return d, false
		}
		p.next()
		d.Kind = kind.Text
	}
	return d, true
}

// parseCapabilityDecl parses `capability Name: Interface, Interface`.
const maxResponseBytesCeiling int64 = 1 << 30 // 1 GiB; F-H cap ceiling

func (p *parser) parseCapabilityDecl() *CapabilityDecl {
	p.next() // capability
	d := &CapabilityDecl{Name: p.expectIdent("capability name")}
	if p.err != nil {
		return nil
	}
	if !p.want(TokColon, "`:` and the capability's interface set",
		"a capability declares the interfaces it satisfies",
		"e.g. `capability DbCapability: DbRead, DbWrite`") {
		return nil
	}
	if p.peek().Kind == TokEOF {
		p.fail(p.peek(), "capability `"+d.Name+"` declares no interfaces",
			"a capability's interface set is its authority",
			"e.g. `capability DbCapability: DbRead, DbWrite`")
		return nil
	}
	for {
		d.Interfaces = append(d.Interfaces, p.expectIdent("interface name in capability `"+d.Name+"`"))
		if p.err != nil {
			return nil
		}
		if p.accept(TokComma) {
			continue
		}
		break
	}
	// M36a: the optional `binds_identity` modifier closes the declaration
	// (`capability DbCapability: DbRead, DbWrite binds_identity`). The
	// modifier is documentary when the interface closure already carries the
	// mark and a checked declaration when the capability opts in.
	if p.peek().Kind == TokIdent && p.peek().Text == "binds_identity" {
		p.next()
		d.BindsIdentity = true
	}
	// NET-1: the optional `hosts ["h1", "h2"]` clause declares a net
	// capability's host allow-list (the SSRF story as a declaration). Hosts are
	// clean string literals only; a duplicate or an empty list is a diagnostic.
	if p.peek().Kind == TokIdent && p.peek().Text == "hosts" {
		p.next()
		if !p.want(TokLBracket, "`[` opening the host allow-list",
			"the hosts clause spells the declared hosts as string literals",
			"e.g. `hosts [\"api.github.com\"]`") {
			return d
		}
		if p.peek().Kind == TokRBracket {
			p.fail(p.peek(), "capability `"+d.Name+"` declares an empty host allow-list",
				"a net capability with no hosts can reach nothing; declare at least one host",
				"or omit the hosts clause for a non-net capability")
			return d
		}
		seen := make(map[string]bool)
		for {
			lit := p.peek()
			if lit.Kind != TokString || lit.Segs != nil {
				p.fail(lit, "a host must be a clean string literal",
					"the allow-list is a declaration-time constant, never interpolation",
					"e.g. `hosts [\"api.github.com\"]`")
				return d
			}
			p.next()
			if seen[lit.Text] {
				p.fail(lit, "duplicate host `"+lit.Text+"` in capability `"+d.Name+"`",
					"each host appears once in the allow-list")
				return d
			}
			seen[lit.Text] = true
			d.Hosts = append(d.Hosts, lit.Text)
			if p.accept(TokComma) {
				continue
			}
			break
		}
		if !p.want(TokRBracket, "`]` closing the host allow-list") {
			return d
		}
	}
	// NET-1b: the optional net transport config. Each key takes a positive
	// integer literal; if any is present, all three are required (no zero
	// default — a missing/zero cap is a fail-open hole).
	seen := make(map[string]bool)
	for p.peek().Kind == TokIdent {
		key := p.peek().Text
		if key != "max_response_bytes" && key != "connect_timeout_ms" && key != "total_timeout_ms" {
			break
		}
		p.next()
		if seen[key] {
			p.fail(p.peek(), "duplicate `"+key+"` in capability `"+d.Name+"`",
				"each net config key appears once")
			return d
		}
		seen[key] = true
		valTok := p.peek()
		if valTok.Kind != TokInt {
			p.fail(valTok, "`"+key+"` expects a positive integer literal",
				"e.g. `max_response_bytes 1048576`",
				"there is no zero default: the cap and timeouts are declared, not assumed")
			return d
		}
		p.next()
		n, perr := strconv.ParseInt(valTok.Text, 10, 64)
		if perr != nil || n <= 0 {
			p.fail(valTok, "`"+key+"` must be a positive integer (no zero default)",
				"a zero cap or timeout is a fail-open hole; declare a positive bound")
			return d
		}
		// F-H: a sane ceiling so the kernel cannot declare a cap that overflows
		// the transport's reader arithmetic (the LimitReader uses max+1).
		if key == "max_response_bytes" && n > maxResponseBytesCeiling {
			p.fail(valTok, "`max_response_bytes` exceeds the ceiling ("+strconv.FormatInt(maxResponseBytesCeiling, 10)+" bytes)",
				"the cap must fit the transport's reader; a degenerate cap is a fail-open hole")
			return d
		}
		switch key {
		case "max_response_bytes":
			d.MaxResponseBytes = n
		case "connect_timeout_ms":
			d.ConnectTimeoutMS = n
		case "total_timeout_ms":
			d.TotalTimeoutMS = n
		}
	}
	if len(seen) > 0 && len(seen) != 3 {
		p.fail(p.peek(), "capability `"+d.Name+"` declares a partial net config",
			"max_response_bytes, connect_timeout_ms, and total_timeout_ms are declared together",
			"a partial config would leave a cap or timeout at the fail-open zero default")
		return d
	}
	return d
}

// parseTypeParamNames parses an optional `<T, E>` header on a declaration.
func (p *parser) parseTypeParamNames() []string {
	if p.peek().Kind != TokLT {
		return nil
	}
	p.next()
	var names []string
	for {
		names = append(names, p.expectIdent("type parameter name"))
		if p.err != nil {
			return names
		}
		if p.accept(TokComma) {
			continue
		}
		if !p.want(TokGT, "`>` closing the type parameters") {
			return names
		}
		return names
	}
}

// parseTypeParams parses the inline `<T: Bound, ...>` header of a generic fn or
// verb (M20). Bounds are interface names.
//
// Comma-rule limitation: a comma after a bound is ambiguous between "another
// bound of this parameter" and "the next type parameter". The parser resolves
// it by lookahead: a comma followed by an identifier that is itself followed by
// `:` starts a NEW parameter; otherwise the identifier is another bound. So
// `fn f<T: A, B>` gives T the bounds A and B, and `fn f<T: A, U: B>` gives T
// the bound A and introduces U. An unbounded parameter must therefore come
// first (`<T, U: A>`), or the ambiguity resolves as a bound. This is a
// deliberate, documented restriction on a tiny grammar: a generic declaration
// with one bounded parameter and one unbounded parameter is rare, and a clear
// parse beats an over-clever one.
func (p *parser) parseTypeParams() []TypeParam {
	if p.peek().Kind != TokLT {
		return nil
	}
	p.next()
	var params []TypeParam
	for {
		name := p.expectIdent("type parameter name")
		if p.err != nil {
			return params
		}
		tp := TypeParam{Name: name}
		if p.accept(TokColon) {
			for {
				bound := p.expectIdent("bound interface name")
				if p.err != nil {
					return params
				}
				tp.Bounds = append(tp.Bounds, bound)
				if p.peek().Kind != TokComma {
					break
				}
				// Comma lookahead: a new parameter begins when the name
				// after the comma is followed by `:`.
				if p.peekN(1).Kind == TokIdent && p.peekN(2).Kind == TokColon {
					break
				}
				if p.peekN(1).Kind == TokGT {
					break
				}
				p.next() // consume the comma, take another bound
			}
		}
		params = append(params, tp)
		if p.accept(TokComma) {
			if p.peek().Kind == TokGT {
				p.next()
				return params
			}
			continue
		}
		if !p.want(TokGT, "`>` closing the type parameters") {
			return params
		}
		return params
	}
}

// parseDeclBody consumes a `{ ... }` declaration body and returns its inner
// text with the absolute position of its first byte. Unlike parseBlock it does
// not parse the text as statements: type and enum bodies have their own
// grammars.
func (p *parser) parseDeclBody(what string) (string, int, int, bool) {
	if !p.want(TokLBrace, what, "a declaration body is written `{ ... }`") {
		return "", 0, 0, false
	}
	var tok Token
	if p.peek().Kind == TokBody {
		tok = p.next()
	}
	if !p.want(TokRBrace, "`}` closing the declaration body") {
		return "", 0, 0, false
	}
	return tok.Text, tok.Line, tok.Col, true
}

// parseStructFields parses the fields of a struct body. Each field is
// `[taint] name: Type [?] [key] [where claim]`, separated by newlines and/or
// commas. The `key` marker is the record-surface arc's natural-key field
// (I1): the contextual identifier `key` directly after the type — never a
// reserved word, so `key` stays a legal field name (`a: String, key: Int`
// parses exactly as before; the marker is the ident only when the next
// token is not the `:` of the loose same-line form, which preserves that
// pre-marker behavior byte-for-byte). The checker is the marker's
// authority: one key per rows schema, never on a Secret field, and never on
// a `type`/`body` field, where it has no meaning.
//
// The `?` marker is the record-surface arc's nullable field (I4): a single
// trailing `?` after the type marks the field optional in the record literal
// (the wire omits the key; §3.3's relaxation). It parses on any struct body
// so a misplacement is a CHECK refusal with positions, not a lex error; the
// checker refuses it on a `type`/`body` field and on a `key` field (the
// identity cannot be absent).
func (p *parser) parseStructFields(typeName string) []FieldDecl {
	var fields []FieldDecl
	for {
		p.skipNewlines()
		if p.peek().Kind == TokEOF {
			return fields
		}
		f := FieldDecl{}
		if p.accept(TokTaint) {
			f.Taint = true
		}
		f.Name = p.expectIdent("field name in type `" + typeName + "`")
		if p.err != nil {
			return fields
		}
		if !p.want(TokColon, "`:` after field `"+f.Name+"`") {
			return fields
		}
		f.Type = p.parseType()
		if p.err != nil {
			return fields
		}
		if p.accept(TokQuestion) {
			f.Nullable = true
		}
		if p.peek().Kind == TokIdent && p.peek().Text == "key" && p.peekN(1).Kind != TokColon {
			p.next()
			f.Key = true
		}
		if p.accept(TokWhere) {
			f.Claim = p.parseFieldClaim()
			if p.err != nil {
				return fields
			}
		}
		fields = append(fields, f)
		p.accept(TokComma)
	}
}

// parseEnumCases parses the cases of an enum body: `name` or
// `name(payload: Type)`, separated by newlines and/or commas.
func (p *parser) parseEnumCases(typeName string) []EnumCase {
	var cases []EnumCase
	for {
		p.skipNewlines()
		if p.peek().Kind == TokEOF {
			return cases
		}
		c := EnumCase{Name: p.expectIdent("case name in enum `" + typeName + "`")}
		if p.err != nil {
			return cases
		}
		if p.accept(TokLParen) {
			// A case carries zero or more named payloads. The common shape is
			// one (`authed(p: Principal)`); `Reply.created(value, location)`
			// is the two-payload shape T-2 introduced. EG-2: a newline is
			// whitespace inside this balanced payload list.
			p.skipNewlines()
			for {
				p.skipNewlines()
				pname := p.expectIdent("payload name for case `" + c.Name + "`")
				if !p.want(TokColon, "`:` after the payload name") {
					return cases
				}
				ptype := p.parseType()
				if p.err != nil {
					return cases
				}
				c.Payloads = append(c.Payloads, Param{Name: pname, Type: ptype})
				p.skipNewlines()
				if p.accept(TokComma) {
					p.skipNewlines()
					if p.peek().Kind == TokRParen {
						break
					}
					continue
				}
				break
			}
			p.skipNewlines()
			if !p.want(TokRParen, "`)` after the payload type") {
				return cases
			}
			if len(c.Payloads) > 0 {
				first := c.Payloads[0]
				c.Payload = &first
			}
			if p.err != nil {
				return cases
			}
		}
		cases = append(cases, c)
		p.accept(TokComma)
	}
}

// parseFieldClaim parses a field invariant: the claim fragment over arithmetic
// terms, comparisons (including `>` and `>=`, which exist only here), and the
// Boolean connectives. Terms reuse the law-claim term parser and the shared
// operator table, so precedence agrees with every other site.
func (p *parser) parseFieldClaim() Expr { return p.parseFieldImplies() }

func (p *parser) parseFieldImplies() Expr {
	left := p.parseFieldOr()
	if left == nil {
		return nil
	}
	if p.peek().Kind == TokImplies {
		p.next()
		// Right-associative, matching the pinned table and RenderClaim.
		right := p.parseFieldImplies()
		if right == nil {
			return left
		}
		return &BinaryExpr{Op: "implies", Left: left, Right: right}
	}
	return left
}

func (p *parser) parseFieldOr() Expr {
	left := p.parseFieldAnd()
	for left != nil && p.peek().Kind == TokOr {
		p.next()
		right := p.parseFieldAnd()
		if right == nil {
			return left
		}
		left = &BinaryExpr{Op: "or", Left: left, Right: right}
	}
	return left
}

func (p *parser) parseFieldAnd() Expr {
	left := p.parseFieldComparison()
	for left != nil && p.peek().Kind == TokAnd {
		p.next()
		right := p.parseFieldComparison()
		if right == nil {
			return left
		}
		left = &BinaryExpr{Op: "and", Left: left, Right: right}
	}
	return left
}

func (p *parser) parseFieldComparison() Expr {
	left := p.parseTerm()
	if left == nil {
		return nil
	}
	var op string
	switch p.peek().Kind {
	case TokEQ:
		op = "=="
	case TokNEQ:
		op = "!="
	case TokLT:
		op = "<"
	case TokLE:
		op = "<="
	case TokGT:
		op = ">"
	case TokGE:
		op = ">="
	default:
		return left
	}
	p.next()
	right := p.parseTerm()
	if right == nil {
		return left
	}
	return &BinaryExpr{Op: op, Left: left, Right: right}
}

// parseParamsAfterOpen parses `name: Type` entries after an opening `(` and
// consumes the closing delimiter.
func (p *parser) parseParamsAfterOpen(close TokenKind) []Param {
	if p.peek().Kind == close {
		p.next()
		return nil
	}
	var params []Param
	for {
		name := p.expectIdent("parameter name")
		if !p.want(TokColon, "`:` after the parameter name") {
			return params
		}
		typ := p.parseType()
		if p.err != nil {
			return params
		}
		params = append(params, Param{Name: name, Type: typ})
		if p.accept(TokComma) {
			if p.peek().Kind == close {
				p.next()
				return params
			}
			continue
		}
		p.expect(close, "`,` or a closing delimiter after the parameter")
		return params
	}
}

func (p *parser) parseType() *Type {
	first := p.parseTypeAtom()
	if first == nil || p.err != nil {
		return nil
	}
	if p.peek().Kind != TokPipe {
		return first
	}
	alts := []*Type{first}
	for p.accept(TokPipe) {
		alt := p.parseTypeAtom()
		if alt == nil {
			return nil
		}
		alts = append(alts, alt)
	}
	return &Type{Kind: TypeUnion, Union: alts}
}

func (p *parser) parseTypeAtom() *Type {
	t := p.peek()
	switch t.Kind {
	case TokString:
		p.next()
		if t.Segs != nil {
			p.fail(t, "a type literal cannot use string interpolation",
				"a literal type is a plain string, e.g. `Org(\"apsis\")`",
				"`$name` and `${expr}` are value interpolation, not type syntax")
			return nil
		}
		return &Type{Kind: TypeLiteral, Lit: t.Text}
	case TokIdent, TokPath:
		p.next()
		typ := &Type{Kind: TypeName, Name: t.Text}
		switch p.peek().Kind {
		case TokLT:
			p.next()
			typ.Style = ArgsAngle
			if (typ.Name == "Decimal" || typ.Name == "Interval") && p.peek().Kind == TokInt {
				// NT-1: `Decimal<2>` carries its scale as an Int argument, not a
				// type. Only the Decimal head admits an Int here; every other
				// head keeps the type-only argument grammar.
				scale := p.next()
				typ.Args = []*Type{{Kind: TypeLiteral, Lit: scale.Text}}
				p.expect(TokGT, "`>` closing `Decimal<scale>`")
			} else {
				typ.Args = p.parseTypeArgs(TokGT)
			}
		case TokLBracket:
			// The grammar sketches `T[U]`; the canonical form is `T<U>`.
			p.next()
			typ.Style = ArgsAngle
			typ.Args = p.parseTypeArgs(TokRBracket)
		case TokLParen:
			// Call-style type application (`Org("apsis")`) must be
			// adjacent; otherwise the `(` starts the next law claim line.
			if adjacent(t, p.peek()) {
				p.next()
				typ.Style = ArgsParen
				typ.Args = p.parseTypeArgs(TokRParen)
			}
		}
		return typ
	default:
		p.fail(t, "expected a type",
			"types are `Name`, `Name<Arg>`, or a union `A | B`",
			"found "+p.describeToken(t))
		return nil
	}
}

func (p *parser) parseTypeArgs(close TokenKind) []*Type {
	if p.peek().Kind == close {
		p.next()
		return nil
	}
	var args []*Type
	for {
		arg := p.parseType()
		if arg == nil {
			return args
		}
		args = append(args, arg)
		if p.accept(TokComma) {
			if p.peek().Kind == close {
				p.next()
				return args
			}
			continue
		}
		p.expect(close, "`,` or a closing delimiter in type arguments")
		return args
	}
}

// parseContracts parses the `requires*` / `ensures*` block up to the body.
// Input order is accepted in any arrangement; the AST is canonicalized so
// requires always precede ensures and each section is alphabetical.
func (p *parser) parseContracts() []Contract {
	var contracts []Contract
	for p.err == nil {
		var kind ContractKind
		deprecated := false
		if p.peek().Kind == TokIdent && p.peek().Text == "deprecated" {
			kind = ContractDeprecated
			deprecated = true
		} else {
			switch p.peek().Kind {
			case TokRequires:
				kind = ContractRequires
			case TokEnsures:
				kind = ContractEnsures
			default:
				sortContracts(contracts)
				return contracts
			}
		}
		p.next()
		if deprecated {
			msg := p.peek()
			if msg.Kind != TokString || msg.Segs != nil {
				p.fail(msg, "expected a string literal after `deprecated`",
					"the marking line names the migration path: `deprecated \"use new_fn()\"`",
					"interpolation is computation; the message is a plain string")
				return contracts
			}
			p.next()
			contracts = append(contracts, Contract{Kind: kind, Deprecated: msg.Text})
			continue
		}
		// M20: a contract line that starts with `!` is a compound Boolean
		// claim (e.g. `ensures !less(b, a)`) and is parsed with the claim
		// grammar. Every other line keeps the M1-M19 verb-citation shape.
		//
		// Limitation: a POSITIVE compound claim (one that does not start with
		// `!`) is still written as multiple citation lines; the claim grammar
		// here is entered only by `!`. This keeps named contract arguments
		// (`by: p`) and every existing source byte-identical.
		if p.peek().Kind == TokBang {
			claim := p.parseExpr()
			if claim == nil || p.err != nil {
				return contracts
			}
			contracts = append(contracts, Contract{Kind: kind, Claim: claim})
			continue
		}
		v := p.parseVerbInstance()
		if v == nil {
			return contracts
		}
		contracts = append(contracts, Contract{Kind: kind, Verb: *v})
	}
	sortContracts(contracts)
	return contracts
}

func sortContracts(contracts []Contract) {
	sort.SliceStable(contracts, func(i, j int) bool {
		ri, rj := 1, 1
		if contracts[i].Kind == ContractRequires {
			ri = 0
		}
		if contracts[j].Kind == ContractRequires {
			rj = 0
		}
		if ri != rj {
			return ri < rj
		}
		return contracts[i].Canonical() < contracts[j].Canonical()
	})
}

func (p *parser) parseVerbInstance() *VerbInstance {
	name := p.expectQualified("verb name")
	if p.err != nil {
		return nil
	}
	v := &VerbInstance{Name: name}
	if p.accept(TokLParen) {
		v.HasArgs = true
		v.Args = p.parseArgsAfterOpen(TokRParen)
	}
	if p.err != nil {
		return nil
	}
	return v
}

func (p *parser) parseArgsAfterOpen(close TokenKind) []Arg {
	if p.peek().Kind == close {
		p.next()
		return nil
	}
	var args []Arg
	for {
		args = append(args, p.parseArg())
		if p.err != nil {
			return args
		}
		if p.accept(TokComma) {
			if p.peek().Kind == close {
				p.next()
				return args
			}
			continue
		}
		p.expect(close, "`,` or a closing delimiter after the argument")
		return args
	}
}

func (p *parser) parseArg() Arg {
	a := Arg{}
	if p.peek().Kind == TokIdent && p.peekN(1).Kind == TokColon {
		a.Name = p.next().Text
		p.next() // colon
	}
	t := p.next()
	switch t.Kind {
	case TokString:
		if t.Segs != nil {
			// Contract arguments are citations: symbols, atoms, and plain
			// literals only. Interpolation is computation, so it belongs in a
			// body `let`, never in a contract line (session-14 rule).
			p.fail(t, "a contract argument cannot use string interpolation",
				"contract arguments are symbols, atoms, or literals only",
				"interpolation is computation: bind it with `let` in the body",
				"claims stay citation-only; the term grammar is the future extension")
			return a
		}
		a.Kind = ArgLiteral
		a.Lit = LitString
		a.Value = t.Text
	case TokInt:
		a.Kind = ArgLiteral
		a.Lit = LitInt
		a.Value = t.Text
	case TokPath:
		a.Value = t.Text
		if strings.HasPrefix(t.Text, ".") {
			a.Kind = ArgAtom
		} else {
			a.Kind = ArgSym
		}
	case TokIdent:
		a.Kind = ArgSym
		a.Value = t.Text
	default:
		p.fail(t, "expected a contract argument",
			"arguments are symbols, atoms (`.kind`), or literals",
			"there is no expression sub-language in contracts")
	}
	return a
}

// parseBlock parses a `{ ... }` block. It returns the canonical body text (the
// lossless re-render source, comments retained) and a position-zeroed parsed
// body when the text fits the M2 body grammar. Bodies that use syntax outside
// that grammar (for example a nested `if`) keep parsed == nil: formatting still
// round-trips through the canonical text, and `belay check` reports the body
// parse failure with real positions.
func (p *parser) parseBlock(what string) (string, *Body) {
	if !p.want(TokLBrace, what, "a body is written `{ ... }`") {
		return "", nil
	}
	var raw string
	if p.peek().Kind == TokBody {
		raw = p.next().Text
	}
	if !p.want(TokRBrace, "`}` closing the block") {
		return "", nil
	}
	body := canonicalBody(raw)
	parsed, err := ParseBody(body, 1, 1)
	if err != nil {
		return body, nil
	}
	// Store the canonical rendering as the lossless re-render source unless
	// the body has comments (which the parsed tree cannot represent). This
	// keeps the stored text and the formatter's output byte-identical, so
	// parse->format->parse preserves the whole AST including Body.
	if !HasBodyComment(body) {
		body = RenderBody(parsed)
	}
	return body, stripBody(parsed)
}

// canonicalBody normalizes an opaque body: CRLF to LF, trailing whitespace
// removed, outer blank lines dropped, and common indentation stripped. The
// formatter re-indents; reparsing yields the same canonical string, which
// makes round-trip equality hold.
func canonicalBody(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	lines := strings.Split(raw, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	min := -1
	for _, ln := range lines {
		if ln == "" {
			continue
		}
		n := 0
		for n < len(ln) && (ln[n] == ' ' || ln[n] == '\t') {
			n++
		}
		if min == -1 || n < min {
			min = n
		}
	}
	if min > 0 {
		for i, ln := range lines {
			if ln == "" {
				continue
			}
			if len(ln) >= min {
				lines[i] = ln[min:]
			} else {
				lines[i] = ""
			}
		}
	}
	return strings.Join(lines, "\n")
}

// parseExpr parses one law claim.
func (p *parser) parseExpr() Expr { return p.parseImplies() }

func (p *parser) parseImplies() Expr {
	left := p.parseOr()
	if left == nil {
		return nil
	}
	if p.peek().Kind == TokImplies || p.peek().Kind == TokArrow {
		p.next()
		// `implies` is right-associative per the pinned table: `a implies b
		// implies c` is `a implies (b implies c)`. Recurse at the same tier
		// rather than looping, so the tree matches RenderClaim's grouping.
		right := p.parseImplies()
		if right == nil {
			return left
		}
		return &BinaryExpr{Op: "implies", Left: left, Right: right}
	}
	return left
}

func (p *parser) parseOr() Expr {
	left := p.parseAnd()
	for left != nil && p.peek().Kind == TokOr {
		p.next()
		right := p.parseAnd()
		if right == nil {
			return left
		}
		left = &BinaryExpr{Op: "or", Left: left, Right: right}
	}
	return left
}

func (p *parser) parseAnd() Expr {
	left := p.parseComparison()
	for left != nil && p.peek().Kind == TokAnd {
		p.next()
		right := p.parseComparison()
		if right == nil {
			return left
		}
		left = &BinaryExpr{Op: "and", Left: left, Right: right}
	}
	return left
}

func (p *parser) parseComparison() Expr {
	left := p.parseTerm()
	if left == nil {
		return nil
	}
	var op string
	switch p.peek().Kind {
	case TokEQ:
		op = "=="
	case TokNEQ:
		op = "!="
	case TokLT:
		op = "<"
	case TokLE:
		op = "<="
	case TokIn:
		op = "in"
	default:
		return left
	}
	p.next()
	right := p.parseTerm()
	if right == nil {
		return left
	}
	return &BinaryExpr{Op: op, Left: left, Right: right}
}

// parseTerm parses a law claim's term operand: the body grammar's additive
// tier and below. It shares the pinned operator table (binaryOpFor, which reads
// syntax.BinaryOperators) and the precedence-climbing rule with the body term
// parser in body.go, so the two sites cannot drift. It stops at the claim tier
// (`and`, `or`, `implies`, comparisons), which parseComparison and the Boolean
// levels above it own.
func (p *parser) parseTerm() Expr { return p.parseTermPrec(PrecAdd) }

func (p *parser) parseTermPrec(minPrec int) Expr {
	left := p.parseTermUnary()
	if left == nil || p.err != nil {
		return nil
	}
	for {
		opTok := p.peek()
		spec, ok := binaryOpFor(opTok.Kind)
		if !ok || spec.Prec < minPrec {
			return left
		}
		p.next()
		nextMin := spec.Prec + 1
		if spec.RightAssoc {
			nextMin = spec.Prec
		}
		right := p.parseTermPrec(nextMin)
		if right == nil || p.err != nil {
			return left
		}
		if (spec.Op == "/" || spec.Op == "%") && isZeroClaimExpr(right) {
			p.fail(Token{Kind: opTok.Kind, Text: spec.Op, Line: opTok.Line, Col: opTok.Col},
				"division by zero",
				"the divisor is the literal 0; division by a literal zero is never defined",
				"use a non-zero literal, or quantify over a symbolic divisor")
			return left
		}
		left = &BinaryExpr{Op: spec.Op, Left: left, Right: right}
	}
}

// isZeroClaimExpr reports whether a law term is the literal integer zero,
// including a negated literal (`-0`). It mirrors isZeroBodyExpr for the claim
// tree and is used for the parse-time division-by-literal-zero diagnostic.
func isZeroClaimExpr(e Expr) bool {
	switch x := e.(type) {
	case *LitExpr:
		return x.Kind == LitInt && x.Text == "0"
	case *NegExpr:
		return isZeroClaimExpr(x.Operand)
	}
	return false
}

// parseTermUnary parses prefix `-` and then a term atom. Unary binds tighter
// than every infix operator, matching parseUnary in body.go.
func (p *parser) parseTermUnary() Expr {
	if p.peek().Kind == TokMinus {
		p.next()
		operand := p.parseTermUnary()
		if operand == nil || p.err != nil {
			return nil
		}
		return &NegExpr{Operand: operand}
	}
	// M20: logical negation of a Boolean claim, e.g. `!less(a, a)`.
	if p.peek().Kind == TokBang {
		p.next()
		operand := p.parseTermUnary()
		if operand == nil || p.err != nil {
			return nil
		}
		return &NotExpr{Operand: operand}
	}
	return p.parseClaimAtom()
}

func (p *parser) parseClaimAtom() Expr {
	if p.accept(TokLParen) {
		e := p.parseExpr()
		p.expect(TokRParen, "`)` closing the parenthesized claim")
		return e
	}
	t := p.next()
	switch t.Kind {
	case TokString:
		if t.Segs != nil {
			// A claim is citation-only: it has no interpolation, and a
			// `$`-literal here would be a silently different value.
			p.fail(t, "a claim cannot use string interpolation",
				"claims are citation-only: name the computed value instead",
				"bind it with `let` in the body and cite the binding",
				"to write a literal dollar in a claim string, use `\\$`")
			return nil
		}
		return &LitExpr{Kind: LitString, Text: t.Text}
	case TokInt:
		return &LitExpr{Kind: LitInt, Text: t.Text}
	case TokIdent, TokPath:
		if p.accept(TokLParen) {
			return &CallExpr{Callee: t.Text, Args: p.parseExprArgs()}
		}
		return &NameExpr{Name: t.Text}
	default:
		p.fail(t, "expected a law claim value",
			"claims compare symbols, literals, and verb results",
			"found "+p.describeToken(t))
		return nil
	}
}

func (p *parser) parseExprArgs() []Expr {
	if p.peek().Kind == TokRParen {
		p.next()
		return nil
	}
	var args []Expr
	for {
		e := p.parseExpr()
		if e == nil {
			return args
		}
		args = append(args, e)
		if p.accept(TokComma) {
			if p.peek().Kind == TokRParen {
				p.next()
				return args
			}
			continue
		}
		p.expect(TokRParen, "`,` or `)` after the claim argument")
		return args
	}
}

func (p *parser) peek() Token { return p.peekN(0) }

func (p *parser) peekN(n int) Token {
	for len(p.toks) <= p.pos+n {
		t := p.lx.Next()
		p.toks = append(p.toks, t)
		if t.Kind == TokEOF {
			for len(p.toks) <= p.pos+n {
				p.toks = append(p.toks, t)
			}
			break
		}
	}
	i := p.pos + n
	if i >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[i]
}

func (p *parser) next() Token {
	t := p.peek()
	if t.Kind != TokEOF {
		p.pos++
	}
	return t
}

func (p *parser) accept(k TokenKind) bool {
	if p.peek().Kind != k {
		return false
	}
	p.next()
	return true
}

// want consumes k when present; otherwise it records the error and returns
// false. Unlike expect it is safe to branch on the result.
func (p *parser) want(k TokenKind, what string, hints ...string) bool {
	if p.peek().Kind == k {
		p.next()
		return true
	}
	p.expect(k, what, hints...)
	return false
}

func (p *parser) expect(k TokenKind, what string, hints ...string) Token {
	t := p.peek()
	if t.Kind == k {
		return p.next()
	}
	hs := append([]string{}, hints...)
	hs = append(hs, "found "+p.describeToken(t))
	p.fail(t, "expected "+what, hs...)
	return t
}

func (p *parser) expectIdent(what string) string {
	t := p.peek()
	if t.Kind != TokIdent {
		p.fail(t, "expected "+what, "found "+p.describeToken(t))
		return ""
	}
	p.next()
	return t.Text
}

// expectQualified accepts a bare identifier or a dotted/pack name. Atoms
// (leading `.`) and route paths (leading `/`) are not names.
func (p *parser) expectQualified(what string) string {
	t := p.peek()
	ok := t.Kind == TokIdent || (t.Kind == TokPath && !strings.HasPrefix(t.Text, ".") && !strings.HasPrefix(t.Text, "/"))
	if !ok {
		p.fail(t, "expected "+what, "found "+p.describeToken(t))
		return ""
	}
	p.next()
	return t.Text
}

// adjacent reports whether next begins exactly where prev's text ends. It is
// used to disambiguate adjacency-sensitive productions such as call-style type
// application.
func adjacent(prev, next Token) bool {
	return next.Pos == prev.Pos+len(prev.Text)
}

// describeToken renders a token for "found ..." hints, using the parser's lexer
// source so a duration literal reports the spelling that was written (`3d`)
// rather than its canonical millisecond count.
func (p *parser) describeToken(t Token) string {
	return describeTokenIn(p.lx.src, t)
}

func (p *parser) fail(t Token, msg string, hints ...string) {
	if p.err != nil {
		return
	}
	// A TokInvalid token already carries a specific lexer diagnostic — an
	// ill-formed duration suffix, an unterminated string, a bare `$` — and the
	// parser can only see the generic "invalid token" name. Surfacing the
	// lexer's message keeps the honest refusal (`mo` is not a duration unit,
	// with the accepted suffix set) instead of a generic grammar error.
	if t.Kind == TokInvalid {
		if lexErr := p.lx.Err(); lexErr != nil {
			p.err = lexErr
			return
		}
	}
	p.err = belayerr.Parse(t.Line, t.Col, msg, hints...)
}

// DeriveRouteName derives the implicit function name for a route: drop the
// HTTP verb and :params, snake_case the remaining path segments.
// `/student/:id/report` -> student_report.
func DeriveRouteName(method, path string) string {
	_ = method
	var parts []string
	for _, seg := range strings.Split(path, "/") {
		if seg == "" || strings.HasPrefix(seg, ":") {
			continue
		}
		seg = strings.ReplaceAll(seg, "-", "_")
		seg = strings.ReplaceAll(seg, ".", "_")
		parts = append(parts, strings.ToLower(seg))
	}
	if len(parts) == 0 {
		return "root"
	}
	return strings.Join(parts, "_")
}

// EffectiveRouteName returns the function name a route expands to. An explicit
// `as name` override wins over the name derived from the path.
func EffectiveRouteName(r *RouteDecl) string {
	if r == nil {
		return ""
	}
	if r.HasAlias && r.Alias != "" {
		return r.Alias
	}
	return DeriveRouteName(r.Method, r.Path)
}

// Pos is a 1-based source coordinate.
type Pos struct {
	Line int
	Col  int
}

// RouteInfo is one route's effective function name together with the source
// position of its `route` keyword. The AST deliberately carries no positions,
// so this side table is what declaration-time checks report against.
type RouteInfo struct {
	Name   string
	Method string
	Path   string
	Line   int
	Col    int
}

// RouteEntry is one route in the shared derivation. The checker's route law
// and the interpreter's dispatch table both read this table, so check and run
// agree on exactly which routes exist (D-DISPATCH): no route can run that was
// not enumerated, and no checked route is missing from the law.
type RouteEntry struct {
	Method string
	Path   string
	Name   string // EffectiveRouteName
	Decl   *RouteDecl
}

// RouteEntries derives every route in files, in declaration order. It is the
// single source of route identity: run dispatch, the derived route law, and
// the collision check all address routes through it.
func RouteEntries(files ...*File) []RouteEntry {
	var entries []RouteEntry
	for _, f := range files {
		if f == nil {
			continue
		}
		for _, d := range f.Decls {
			r, ok := d.(*RouteDecl)
			if !ok {
				continue
			}
			entries = append(entries, RouteEntry{
				Method: r.Method,
				Path:   r.Path,
				Name:   EffectiveRouteName(r),
				Decl:   r,
			})
		}
	}
	return entries
}

// RouteInfos derives the effective function name of every route in f, in
// declaration order. src must be the source that produced f; it is re-lexed
// only to recover the position of each `route` keyword. Re-lexing is safe
// because bodies are opaque tokens, so a TokRoute outside the declaration
// stream cannot occur.
func RouteInfos(src []byte, f *File) []RouteInfo {
	if f == nil {
		return nil
	}
	positions := routePositions(src)
	infos := make([]RouteInfo, 0, len(positions))
	next := 0
	for _, d := range f.Decls {
		r, ok := d.(*RouteDecl)
		if !ok {
			continue
		}
		info := RouteInfo{
			Name:   EffectiveRouteName(r),
			Method: r.Method,
			Path:   r.Path,
		}
		if next < len(positions) {
			info.Line, info.Col = positions[next].Line, positions[next].Col
		}
		next++
		infos = append(infos, info)
	}
	return infos
}

// routePositions returns the positions of the `route` keyword tokens in src,
// in source order.
func routePositions(src []byte) []Pos {
	lx := NewLexer(src)
	var positions []Pos
	for {
		t := lx.Next()
		if t.Kind == TokEOF {
			return positions
		}
		if t.Kind == TokRoute {
			positions = append(positions, Pos{Line: t.Line, Col: t.Col})
		}
	}
}

// CheckRoutes reports E_COLLISION diagnostics for route declarations in f
// whose effective function names collide. The first route of a name is kept;
// each later route with the same name produces one diagnostic at its own
// position that points back at the first declaration. src must be the source
// parsed into f.
func CheckRoutes(src []byte, f *File) belayerr.List {
	var errs belayerr.List
	seen := make(map[string]RouteInfo)
	for _, info := range RouteInfos(src, f) {
		first, ok := seen[info.Name]
		if !ok {
			seen[info.Name] = info
			continue
		}
		errs = append(errs, belayerr.CollisionBetween(
			info.Line, info.Col, info.Name, first.Line, first.Col,
			describeRoute(first), describeRoute(info),
		))
	}
	return errs
}

// describeRoute renders a route declaration for a collision hint.
func describeRoute(info RouteInfo) string {
	return fmt.Sprintf("%s %s (line %d)", info.Method, info.Path, info.Line)
}
