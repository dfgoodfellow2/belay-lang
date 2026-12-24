// Diagnostics generation (Pattern C: generated, never hand-edited).
//
// The error codes are a stable, agent-facing contract: agents key retry
// policy and documentation off the E-code strings, so the code list, its
// wording, and its exit-class mapping must be readable without reading Go.
// This file derives docs/DIAGNOSTICS.md from the registry itself
// (errors/errors.go): the `Code` const block supplies every stable code with
// its description, and each constructor contributes the message template and
// the hints it builds. Nothing is restated by hand here — the document is a
// projection of the registry, so it changes when the registry changes.
//
// The generation is fail-closed. A code with no exit-class row fails the
// generator rather than silently dropping out of the document, so a new
// diagnostic cannot ship undoccumented. Exit classes follow the driver's
// contract (cmd/belay/main.go): 0 success, 1 an I/O failure or a failing
// `belay test` record, 2 a program error or refusal, 3 a claim the proof
// gate cannot decide, 4 the program stopped at run time.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// diagExit is one code's exit-class row. class is the driver's exit code;
// note names the door dependence when one class is not the whole story.
type diagExit struct {
	class string
	note  string
}

// exitClasses maps a code's literal value to its exit-class row. The
// generator refuses to emit a code that has no row here: the table is the
// fail-closed completeness pin, and a new code must declare its exit class
// the way it declares its const.
var exitClasses = map[string]diagExit{
	"E_PARSE":                         {class: "2"},
	"E_UNMATCHED_WORD":                {class: "2"},
	"E_COLLISION":                     {class: "2"},
	"E_TYPE":                          {class: "2"},
	"E_HOLE":                          {class: "2", note: "`check` refuses an incomplete program with 2; a hole hit at run time stops the run with 4"},
	"E_COUNTEREXAMPLE":                {class: "2"},
	"E_UNKNOWN":                       {class: "3"},
	"E_FUEL":                          {class: "4"},
	"E_RUNTIME":                       {class: "2", note: "a door's own refusal (an unmapped trace shape, a second runloop) is 2; a fault while the program executes is 4"},
	"E_FOREIGN":                       {class: "2", note: "a declaration/audit-grant refusal is 2; a foreign call attempted in the gym is 4"},
	"E_NO_MAIN":                       {class: "4"},
	"E_NO_CAP":                        {class: "2"},
	"E_GET_SAFETY":                    {class: "2"},
	"E_TAINT":                         {class: "2"},
	"E_DISPATCH":                      {class: "2"},
	"E_RUNLOOP_UNMATCHED":             {class: "2"},
	"E_RUNLOOP_DUP":                   {class: "2"},
	"E_RUNLOOP_WILDCARD":              {class: "2"},
	"E_RUNLOOP_HANDLER":               {class: "2"},
	"E_RUNLOOP_CAPABILITY_UNDECLARED": {class: "2"},
	"E_RUNLOOP_STATE_TYPE":            {class: "2"},
	"E_RUNLOOP_STATE_AUTHORITY":       {class: "2"},
	"E_RUNLOOP_INBOX":                 {class: "2"},
	"E_RUNLOOP_DRAIN":                 {class: "2"},
	"E_RUNLOOP_RUNTIME":               {class: "2", note: "the run/serve doors refuse a runloop declaration rather than execute it"},
	"E_RUNLOOP_INVARIANT":             {class: "4"},
	"E_RUNLOOP_UNPINNED":              {class: "2"},
	"E_PIN_MALFORMED":                 {class: "2"},
	"E_PIN_ARM_UNCOVERED":             {class: "2"},
	"E_REPLAY_DIVERGENCE":             {class: "2"},
	"E_PIN_ENSURES":                   {class: "4"},
	"E_DRAIN_EXCEEDED":                {class: "4"},
	"E_CLAIM":                         {class: "2"},
	"E_BUILD":                         {class: "2", note: "a missing C compiler is an environment failure (1), not E_BUILD"},
	"E_RESULT":                        {class: "2"},
	"E_INTERFACE":                     {class: "2"},
	"E_WORLD":                         {class: "2"},
	"E_PRIVATE":                       {class: "2"},
	"E_UNKNOWN_TYPE":                  {class: "2"},
	"E_NAMED_ARG":                     {class: "2"},
	"E_DEADLOCK":                      {class: "4"},
	"E_FS_CONFINE":                    {class: "4"},
	"E_POLICY":                        {class: "2", note: "`check`, `proof`, and `run` all refuse with 2: a request is not a grant"},
	"E_NO_IDENTITY":                   {class: "2"},
	"E_IDENTITY_FORGE":                {class: "2"},
	"E_SCOPE":                         {class: "2"},
	"E_SESSION":                       {class: "2"},
	"E_VERDICT_DRIFT":                 {class: "2"},
	"E_KEY":                           {class: "2"},
	"E_CANON":                         {class: "2"},
	"E_DEPLOYMENT":                    {class: "2"},
	"E_LOOP_ESCAPE":                   {class: "2"},
	"E_ITER_NOT_COLLECTION":           {class: "2"},
	"E_LOOP_UNBOUNDED":                {class: "2"},
	"E_AGG_FIELD":                     {class: "2"},
	"E_ROW_RESERVED":                  {class: "2"},
	"E_ROW_KEY":                       {class: "2"},
	"E_HAS_GUARD":                     {class: "2"},
	"E_ENGINE_UNDECLARED":             {class: "4", note: "the run/serve doors refuse before any child spawns, so the refusal is the run's first output"},
	"E_AGG_TYPE":                      {class: "2"},
	"E_REGION_ESCAPE":                 {class: "2"},
	"E_REGION_QUOTA":                  {class: "2", note: "constant cases fire at check time (2); the runtime belt refuses symbolic cases with 4"},
	"E_REGION_CONTAINER":              {class: "2"},
	"E_REGION_DEAD":                   {class: "2", note: "check-time uses are 2; a use the checker could not see stops the run with 4"},
	"E_REGION_FORGE":                  {class: "2"},
	"E_PACK_MANIFEST":                 {class: "2"},
	"E_PACK_TRUSTFILE":                {class: "2"},
	"E_PACK_UNSIGNED":                 {class: "2"},
	"E_PACK_UNPINNED":                 {class: "2"},
	"E_PACK_HASH_MISMATCH":            {class: "2"},
	"E_PACK_DUPLICATE":                {class: "2"},
	"E_PACK_NOTATION":                 {class: "2"},
	"E_PACK_MODULE_USE":               {class: "2"},
	"E_PACK_LAW_SCOPE":                {class: "2"},
	"E_WORLD_DECLARED_IN_PACK":        {class: "2"},
	"E_SECRET_LEAK":                   {class: "2"},
	"E_SECRET_MISSING":                {class: "4", note: "the run door refuses before any body executes, so the refusal is the run's first output"},
	"E_SECRET_UNDECLARED":             {class: "2", note: "the checker refuses with 2; the runtime repeats the rule rather than trusting the front door (4)"},
	"E_HEADER_INJECTION":              {class: "2"},
}

// diagCallerHints stands in for hints the emitter supplies at the call site.
// A constructor's fixed hints are the registry's surface; the door's own
// additions depend on the fault, so the template names the gap instead of
// inventing prose.
const diagCallerHints = "(caller-supplied hints)"

// diagCode is one stable code from the const block: its literal value, the
// Go identifier that names it, and the registry's description comment.
type diagCode struct {
	value string
	ident string
	doc   string
}

// diagEmitter is one constructor: the code it builds, its message template,
// and the hint templates it assembles. A constructor that forwards to another
// constructor (a pack-flavored wrapper, a grant-shaped Deployment) carries
// delegates instead of its own message surface.
type diagEmitter struct {
	name      string
	msg       string
	hints     []string
	delegates string
}

// runDiagnostics implements `belay diagnostics`: generate docs/DIAGNOSTICS.md
// from the errors registry.
func runDiagnostics(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("diagnostics", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asMarkdown := fs.Bool("markdown", false, "print docs/DIAGNOSTICS.md to stdout instead of writing it")
	asStdout := fs.Bool("stdout", false, "alias of --markdown")
	check := fs.Bool("check", false, "exit 1 if docs/DIAGNOSTICS.md is stale; do not write")
	root := fs.String("root", "", "repository root (default: nearest parent containing go.mod)")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay diagnostics [--markdown | --stdout | --check] [--root DIR]\n")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "belay diagnostics: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if *check && (*asMarkdown || *asStdout) {
		fmt.Fprintln(stderr, "belay diagnostics: --check and --markdown/--stdout are mutually exclusive")
		return 2
	}

	start := *root
	if start == "" {
		start = "."
	}
	dir, err := findRepoRoot(start)
	if err != nil {
		fmt.Fprintf(stderr, "belay diagnostics: %v\n", err)
		return 1
	}
	md, codes, emitters, err := diagnosticsMarkdown(dir)
	if err != nil {
		fmt.Fprintf(stderr, "belay diagnostics: %v\n", err)
		return 1
	}
	target := filepath.Join(dir, "docs", "DIAGNOSTICS.md")

	if *check {
		data, err := os.ReadFile(target)
		if err != nil {
			fmt.Fprintf(stderr, "belay diagnostics: read %s: %v\n", target, err)
			return 1
		}
		if string(data) != md {
			fmt.Fprintf(stderr, "%s is stale; regenerate it with:\n  go run ./cmd/belay diagnostics\n", target)
			return 1
		}
		return 0
	}
	if *asMarkdown || *asStdout {
		if _, err := io.WriteString(stdout, md); err != nil {
			fmt.Fprintf(stderr, "belay diagnostics: write stdout: %v\n", err)
			return 1
		}
		return 0
	}
	if err := writeFile(target, []byte(md)); err != nil {
		fmt.Fprintf(stderr, "belay diagnostics: write %s: %v\n", target, err)
		return 1
	}
	fmt.Fprintf(stderr, "belay diagnostics: wrote %s (%d codes, %d constructors)\n", target, codes, emitters)
	return 0
}

// diagnosticsMarkdown builds the document for the repository at root and
// returns it with the code and constructor counts.
func diagnosticsMarkdown(root string) (string, int, int, error) {
	src, err := os.ReadFile(filepath.Join(root, "errors", "errors.go"))
	if err != nil {
		return "", 0, 0, fmt.Errorf("read errors registry: %v", err)
	}
	codes, emitters, err := parseDiagnosticsRegistry(src)
	if err != nil {
		return "", 0, 0, err
	}
	md, err := renderDiagnostics(codes, emitters)
	if err != nil {
		return "", 0, 0, err
	}
	total := 0
	for _, list := range emitters {
		total += len(list)
	}
	return md, len(codes), total, nil
}

// parseDiagnosticsRegistry extracts the Code const block and every
// constructor from the errors package source. Ordering of the returned codes
// is lexicographic by literal value; constructor lists are sorted by name, so
// the same source always produces the same document.
func parseDiagnosticsRegistry(src []byte) ([]diagCode, map[string][]diagEmitter, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "errors/errors.go", src, parser.ParseComments)
	if err != nil {
		return nil, nil, fmt.Errorf("parse errors registry: %v", err)
	}
	b := &diagBuilder{fset: fset, src: src, consts: map[string]string{}}

	// Pass 1: the Code const block, plus every package-level string const
	// (so a shared hint constant renders as its text, not its name).
	var codes []diagCode
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 {
				continue
			}
			lit, ok := vs.Values[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			value, uerr := strconv.Unquote(lit.Value)
			if uerr != nil {
				value = lit.Value
			}
			b.consts[vs.Names[0].Name] = value
			if t, ok := vs.Type.(*ast.Ident); ok && t.Name == "Code" {
				doc := ""
				if vs.Doc != nil {
					doc = strings.TrimSpace(vs.Doc.Text())
				} else if gd.Doc != nil && len(gd.Specs) == 1 {
					doc = strings.TrimSpace(gd.Doc.Text())
				}
				codes = append(codes, diagCode{value: value, ident: vs.Names[0].Name, doc: doc})
			}
		}
	}
	sort.Slice(codes, func(i, j int) bool { return codes[i].value < codes[j].value })

	// Pass 2: direct constructors — functions that build a diagnostic with
	// newErr — and the fail-closed attribution of forwarding wrappers.
	funcs := map[string]*ast.FuncDecl{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil {
			continue
		}
		funcs[fn.Name.Name] = fn
	}
	attributed := map[string]string{} // constructor name -> code ident
	delegates := map[string]string{}  // constructor name -> constructor it forwards to
	newErrCalls := map[string]*ast.CallExpr{}
	for name, fn := range funcs {
		if call := b.findNewErr(fn); call != nil {
			if id, ok := call.Args[0].(*ast.Ident); ok {
				attributed[name] = id.Name
				newErrCalls[name] = call
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for name, fn := range funcs {
			if _, ok := attributed[name]; ok {
				continue
			}
			if callee := b.findConstructorCall(fn, attributed); callee != "" {
				attributed[name] = attributed[callee]
				delegates[name] = callee
				changed = true
			}
		}
	}

	// Pass 3: render each constructor's message and hint templates.
	emitters := map[string][]diagEmitter{}
	for name := range attributed {
		code := attributed[name]
		e := diagEmitter{name: name, delegates: delegates[name]}
		if call := newErrCalls[name]; call != nil {
			e.msg = b.template(call.Args[3])
			if len(call.Args) > 4 {
				e.hints = b.hintsFor(funcs[name], call.Args[4])
			}
		}
		emitters[code] = append(emitters[code], e)
	}
	for code := range emitters {
		sort.Slice(emitters[code], func(i, j int) bool { return emitters[code][i].name < emitters[code][j].name })
	}

	// Fail closed: a code the registry declares but no constructor builds,
	// or a constructor citing an undeclared code, is a registry defect the
	// generator refuses to paper over.
	byValue := map[string]bool{}
	byIdent := map[string]string{}
	for _, c := range codes {
		byValue[c.value] = true
		byIdent[c.ident] = c.value
	}
	for fnName, codeIdent := range attributed {
		if _, ok := byIdent[codeIdent]; !ok {
			return nil, nil, fmt.Errorf("constructor %s builds unknown code ident %s", fnName, codeIdent)
		}
	}
	var noEmitter, noClass []string
	for _, c := range codes {
		if len(emitters[c.ident]) == 0 {
			noEmitter = append(noEmitter, c.value)
		}
		if _, ok := exitClasses[c.value]; !ok {
			noClass = append(noClass, c.value)
		}
	}
	if len(noEmitter) > 0 {
		return nil, nil, fmt.Errorf("codes with no constructor: %s", strings.Join(noEmitter, ", "))
	}
	if len(noClass) > 0 {
		return nil, nil, fmt.Errorf("codes with no exit-class row in exitClasses (add one to cmd/belay/diagnostics.go): %s", strings.Join(noClass, ", "))
	}
	return codes, emitters, nil
}

// diagBuilder renders templates from the parsed registry source.
type diagBuilder struct {
	fset   *token.FileSet
	src    []byte
	consts map[string]string
}

// findNewErr returns the function's first direct newErr call, or nil.
func (b *diagBuilder) findNewErr(fn *ast.FuncDecl) *ast.CallExpr {
	var found *ast.CallExpr
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "newErr" && len(call.Args) >= 4 {
			found = call
			return false
		}
		return true
	})
	return found
}

// findConstructorCall returns the first call in fn to a constructor already
// attributed to a code, or "" — the forwarding-wrapper attribution step.
func (b *diagBuilder) findConstructorCall(fn *ast.FuncDecl, attributed map[string]string) string {
	callee := ""
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if callee != "" {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		id, ok := call.Fun.(*ast.Ident)
		if !ok {
			return true
		}
		if _, ok := attributed[id.Name]; ok {
			callee = id.Name
			return false
		}
		return true
	})
	return callee
}

// text returns the exact source slice of an expression.
func (b *diagBuilder) text(e ast.Expr) string {
	start := b.fset.Position(e.Pos()).Offset
	end := b.fset.Position(e.End()).Offset
	return string(b.src[start:end])
}

// template renders a string-valued expression as a message template:
// string literals pass through, concatenation composes, and every other
// operand becomes a {placeholder} carrying its source text. A shared string
// constant renders as its value.
func (b *diagBuilder) template(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			if s, err := strconv.Unquote(x.Value); err == nil {
				return s
			}
			return x.Value
		}
		return x.Value
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			return b.template(x.X) + b.template(x.Y)
		}
	case *ast.ParenExpr:
		return b.template(x.X)
	case *ast.Ident:
		if v, ok := b.consts[x.Name]; ok {
			return v
		}
	}
	return "{" + strings.TrimSpace(b.text(e)) + "}"
}

// hintsFor renders the hint templates a constructor assembles for its newErr
// call: a composite literal contributes its elements, a local hint variable
// contributes its declarations and appends in source order, and a variadic
// hints parameter stands in as caller-supplied.
func (b *diagBuilder) hintsFor(fn *ast.FuncDecl, arg ast.Expr) []string {
	vars := b.hintVars(fn)
	switch a := arg.(type) {
	case *ast.Ident:
		if list, ok := vars[a.Name]; ok {
			return list
		}
		if diagVariadicParamName(fn) == a.Name {
			return []string{diagCallerHints}
		}
		return []string{"{" + a.Name + "}"}
	case *ast.CompositeLit:
		return b.hintList(a.Elts)
	case *ast.CallExpr:
		if id, ok := a.Fun.(*ast.Ident); ok && id.Name == "append" && len(a.Args) > 0 {
			var list []string
			switch base := a.Args[0].(type) {
			case *ast.Ident:
				list = append(list, vars[base.Name]...)
			case *ast.CompositeLit:
				list = append(list, b.hintList(base.Elts)...)
			}
			return b.extendHints(list, a)
		}
	}
	return []string{"{" + strings.TrimSpace(b.text(arg)) + "}"}
}

// hintVars collects every hint-shaped local: a []string composite
// declaration, a make([]string, ...) declaration, and every append to one,
// in source order. Conditional appends contribute their elements the same as
// unconditional ones — the template shows every surface the constructor can
// build.
func (b *diagBuilder) hintVars(fn *ast.FuncDecl) map[string][]string {
	out := map[string][]string{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
			return true
		}
		lid, ok := as.Lhs[0].(*ast.Ident)
		if !ok {
			return true
		}
		switch r := as.Rhs[0].(type) {
		case *ast.CompositeLit:
			out[lid.Name] = b.hintList(r.Elts)
		case *ast.CallExpr:
			id, ok := r.Fun.(*ast.Ident)
			if !ok {
				return true
			}
			switch id.Name {
			case "append":
				if len(r.Args) == 0 {
					return true
				}
				var list []string
				switch base := r.Args[0].(type) {
				case *ast.Ident:
					list = append(list, out[base.Name]...)
				case *ast.CompositeLit:
					list = append(list, b.hintList(base.Elts)...)
				}
				out[lid.Name] = b.extendHints(list, r)
			case "make":
				out[lid.Name] = nil
			}
		}
		return true
	})
	return out
}

// extendHints renders an append's appended arguments; a variadic spread is
// the caller-supplied stand-in.
func (b *diagBuilder) extendHints(list []string, call *ast.CallExpr) []string {
	last := len(call.Args) - 1
	for i, arg := range call.Args[1:] {
		if i == last-1 && call.Ellipsis.IsValid() {
			list = append(list, diagCallerHints)
			continue
		}
		list = append(list, b.template(arg))
	}
	return list
}

// hintList renders a []string literal's elements.
func (b *diagBuilder) hintList(elts []ast.Expr) []string {
	out := make([]string, 0, len(elts))
	for _, e := range elts {
		out = append(out, b.template(e))
	}
	return out
}

// diagVariadicParamName returns the name of a variadic parameter, or "".
func diagVariadicParamName(fn *ast.FuncDecl) string {
	if fn == nil || fn.Type == nil || fn.Type.Params == nil {
		return ""
	}
	for _, f := range fn.Type.Params.List {
		if _, ok := f.Type.(*ast.Ellipsis); ok && len(f.Names) > 0 {
			return f.Names[0].Name
		}
	}
	return ""
}

// renderDiagnostics writes the document. Every ordering is explicit so two
// runs on the same registry produce identical bytes.
func renderDiagnostics(codes []diagCode, emitters map[string][]diagEmitter) (string, error) {
	total := 0
	for _, list := range emitters {
		total += len(list)
	}

	var b strings.Builder
	b.WriteString("<!-- generated — run `go run ./cmd/belay diagnostics` to regenerate. Do not edit by hand. -->\n\n")
	b.WriteString("# Diagnostics\n\n")
	b.WriteString("This file is generated from the errors registry (`errors/errors.go`): the\n")
	b.WriteString("`Code` const block supplies every stable E-code and its description, and\n")
	b.WriteString("each constructor contributes the message template and the hints it builds.\n")
	b.WriteString("Because it is generated, it cannot rot: a code added without an exit-class\n")
	b.WriteString("row fails the generator, so a shipped diagnostic is always documented here.\n")
	b.WriteString("It is never hand-edited: change the registry and run\n")
	b.WriteString("`go run ./cmd/belay diagnostics`.\n\n")
	b.WriteString("The exit classes are the driver's contract (`cmd/belay/main.go`): 0 is\n")
	b.WriteString("success, 1 is an I/O failure or a failing `belay test` record, 2 is a\n")
	b.WriteString("program error or refusal, 3 is a claim the proof gate cannot decide\n")
	b.WriteString("(unknown is never reported as proven), and 4 is a program that stopped at\n")
	b.WriteString("run time (a stopped program is not a wrong program). Door-dependent codes\n")
	b.WriteString("carry the split in their row.\n\n")
	fmt.Fprintf(&b, "- Diagnostic codes: **%d**\n", len(codes))
	fmt.Fprintf(&b, "- Constructors: **%d**\n\n", total)

	b.WriteString("## Index\n\n")
	b.WriteString("| Code | Exit class | Emitters |\n")
	b.WriteString("| --- | --- | --- |\n")
	for _, c := range codes {
		names := make([]string, 0, len(emitters[c.ident]))
		for _, e := range emitters[c.ident] {
			names = append(names, "`"+e.name+"`")
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", c.value, diagExitLabel(c.value), strings.Join(names, ", "))
	}
	b.WriteString("\n")

	b.WriteString("## Codes\n\n")
	for _, c := range codes {
		fmt.Fprintf(&b, "### `%s`\n\n", c.value)
		if c.doc != "" {
			b.WriteString(c.doc)
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "Exit class: %s\n\n", diagExitLabel(c.value))
		b.WriteString("Emitters:\n\n")
		for _, e := range emitters[c.ident] {
			fmt.Fprintf(&b, "#### `%s`\n\n", e.name)
			if e.delegates != "" {
				fmt.Fprintf(&b, "Delegates to `%s`: the message and hints are built there, specialized\nby this constructor's arguments.\n\n", e.delegates)
				continue
			}
			fmt.Fprintf(&b, "Message: %s\n\n", e.msg)
			if len(e.hints) == 0 {
				b.WriteString("Hints: none.\n\n")
				continue
			}
			b.WriteString("Hints:\n\n")
			for _, h := range e.hints {
				fmt.Fprintf(&b, "- %s\n", h)
			}
			b.WriteString("\n")
		}
	}
	return b.String(), nil
}

// diagExitLabel renders a code's exit-class cell: the class, then the
// door-dependence note when one class is not the whole story.
func diagExitLabel(code string) string {
	row, ok := exitClasses[code]
	if !ok {
		return "?"
	}
	if row.note != "" {
		return row.class + " (" + row.note + ")"
	}
	return row.class
}
