package construct

import (
	"path/filepath"
	"sort"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Source is one file offered to the construct. Name is the display path used in
// diagnostics; Src is the exact bytes that produced the parsed AST.
type Source struct {
	Name string
	Src  []byte
}

// File is one parsed file in the resolved program, with its module registration
// and the resolution diagnostics that belong to it.
type File struct {
	Name   string
	Src    []byte
	AST    *syntax.File
	Decls  int
	Errors belayerr.List

	// Module is the file's namespace. Every valid file declares one; a file
	// without a header receives the missing-header E_PARSE and a recovery
	// module named by its basename that exposes nothing.
	Module *Module
	// Imports maps each qualifier in this file (a `use` alias or the imported
	// module's own name) to the imported module. A qualified reference
	// resolves only through this table, or through the file's own module.
	Imports map[string]*Module
}

// Module is one file's namespace. Exposure is explicit only: a module exposes
// exactly its header list. Visibility is cross-module only, so every item is
// visible inside its own file.
type Module struct {
	Name    string
	File    *File
	Exposes []string
	Items   map[string]string // declared name -> declaration kind

	exposeSet map[string]bool
}

// ExposesItem reports whether name is visible to another module.
func (m *Module) ExposesItem(name string) bool {
	if m == nil {
		return false
	}
	return m.exposeSet[name]
}

// ExposableItems returns the module's fn, type, and enum names in declaration
// order. It is the candidate list for expose-list diagnostics.
func (m *Module) ExposableItems() []string {
	if m == nil {
		return nil
	}
	var out []string
	for name, kind := range m.Items {
		switch kind {
		case "fn", "type", "enum":
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// Line returns the module header's line, or 1 for a recovery module.
func (m *Module) Line() int {
	if m != nil && m.File != nil && m.File.AST != nil && m.File.AST.Module != nil {
		return m.File.AST.Module.Line
	}
	return 1
}

// Col returns the module header name's column, or 1 for a recovery module.
func (m *Module) Col() int {
	if m != nil && m.File != nil && m.File.AST != nil && m.File.AST.Module != nil {
		return m.File.AST.Module.Col
	}
	return 1
}

// Function is one fn or route declaration in the neutral program. The checker
// annotates it; the engines execute or emit it.
type Function struct {
	Name       string
	Kind       string
	File       *File
	Module     *Module
	Fn         *FnLike
	Decl       syntax.Decl
	TypeParams []syntax.TypeParam
	Params     []syntax.Param
	Return     *syntax.Type
	Contracts  []syntax.Contract
	Body       *syntax.Body
	Line       int
	Col        int
}

// Route is one addressable route declaration in the neutral program.
type Route struct {
	Name        string
	Method      string
	Path        string
	Alias       string
	HasAlias    bool
	Public      bool
	PublicWrite bool
	File        *File
	Module      *Module
	BodyType    *syntax.Type
	Return      *syntax.Type
	Contracts   []syntax.Contract
	Body        *syntax.Body
	Line        int
	Col         int
}

// Program is the neutral resolved program: every declaration from every file,
// the module table, exposure, provenance, and the merged project tables. It
// carries no verdict.
type Program struct {
	// Files is the resolved source set in load order.
	Files []*File

	// Modules maps a module name to its registration. Duplicates are
	// E_COLLISION and the first declaration wins.
	Modules map[string]*Module
	// DeclModules maps a top-level declaration name to the module that owns
	// it: the provenance side of the one shared dictionary.
	DeclModules map[string]string

	// Funcs is the shared top-level function and route table. First
	// declaration wins; the doc says one dictionary.
	Funcs map[string]*Function
	// Routes lists every route in declaration order.
	Routes []*Route
	// Foreign is the project-wide foreign table.
	Foreign map[string]*syntax.ForeignDecl

	// Merged declaration tables.
	Signatures  map[string]*FuncSignature
	ForeignSigs map[string]ForeignSig
	Partitions  map[string]*Partition
	Types       map[string]*TypeDeclInfo
	Roles       map[string]bool
	Scopes      map[string]*ScopeInfo
	Rows        *RowsSchema
	Verbs       map[string]bool
	VerbParams  map[string][]string

	// Auth is the project-wide capability interface and capability table.
	Auth *AuthorityTable
	// Worlds is the project-wide capability profile table.
	Worlds *WorldTable
	// World is the selected capability profile (default `demo`).
	World string
}

// FileContext is one file's resolution view: its own module, its imports, the
// project module table, and the declaration-provenance table.
type FileContext struct {
	Current     string
	Imports     map[string]*Module
	Modules     map[string]*Module
	DeclModules map[string]string
}

// QualifierModule resolves a qualifier (`users` or an alias from `use users as
// u`) to the imported module. A file may always name its own module.
func (mc *FileContext) QualifierModule(head string) *Module {
	if mc == nil {
		return nil
	}
	if m := mc.Imports[head]; m != nil {
		return m
	}
	if head == mc.Current {
		return mc.Modules[head]
	}
	return nil
}

// KnownModule reports whether head names a project module, imported or not.
func (mc *FileContext) KnownModule(head string) bool {
	if mc == nil {
		return false
	}
	_, ok := mc.Modules[head]
	return ok
}

// Owner returns the module that declares name, or "" when the name is not a
// project declaration.
func (mc *FileContext) Owner(name string) string {
	if mc == nil {
		return ""
	}
	return mc.DeclModules[name]
}

// Context builds the neutral resolution view for one file.
func (p *Program) Context(f *File) *FileContext {
	if f == nil || f.Module == nil {
		return nil
	}
	return &FileContext{
		Current:     f.Module.Name,
		Imports:     f.Imports,
		Modules:     p.Modules,
		DeclModules: p.DeclModules,
	}
}

// CalleeKind classifies a call after program resolution.
type CalleeKind int

const (
	// CalleeExternal is a callee the program does not declare.
	CalleeExternal CalleeKind = iota
	// CalleeFunction is a fn or route declared in this program.
	CalleeFunction
	// CalleeForeign is a quarantined foreign declared in this program.
	CalleeForeign
)

// String renders the kind for summaries and tests.
func (k CalleeKind) String() string {
	switch k {
	case CalleeFunction:
		return "function"
	case CalleeForeign:
		return "foreign"
	default:
		return "external"
	}
}

// Resolution is the neutral answer to "which declaration does this call name
// reach?". It is decided exactly once here and consumed by every engine.
type Resolution struct {
	Kind       CalleeKind
	Target     string
	TargetFile string
	Foreign    *syntax.ForeignDecl
}

// ResolveCallee reduces a call spelling to its program declaration. targetHint
// is the bare dictionary name a checker recorded while resolving a qualified
// call; the import table is the fallback for a caller that has only the
// spelling. An unqualified call is already bare. Unresolvable names stay
// external: the seam intentionally allows calls into the wider world.
func (p *Program) ResolveCallee(f *File, callee, targetHint string) Resolution {
	if p == nil {
		return Resolution{Kind: CalleeExternal, Target: callee}
	}
	bare, ok := p.resolveTarget(f, callee, targetHint)
	if ok {
		if target, exists := p.Funcs[bare]; exists {
			return Resolution{Kind: CalleeFunction, Target: bare, TargetFile: target.File.Name}
		}
	}
	if foreign, exists := p.Foreign[callee]; exists {
		return Resolution{Kind: CalleeForeign, Target: callee, Foreign: foreign}
	}
	return Resolution{Kind: CalleeExternal, Target: callee}
}

func (p *Program) resolveTarget(f *File, callee, targetHint string) (string, bool) {
	if targetHint != "" {
		return targetHint, true
	}
	bare := callee
	head, rest, hasDot := strings.Cut(bare, ".")
	if !hasDot {
		return bare, true
	}
	if rest == "" || strings.Contains(rest, ".") || f == nil {
		return bare, false
	}
	mod := f.Imports[head]
	if mod == nil && f.Module != nil && f.Module.Name == head {
		mod = f.Module
	}
	if mod == nil {
		return bare, false
	}
	if !mod.ExposesItem(rest) && !(f.Module != nil && f.Module.Name == mod.Name) {
		return bare, false
	}
	return rest, true
}

// ImplicitModuleName derives the recovery namespace of a file without a header:
// the basename without `.belay`. It is used only to complete diagnostics; such
// a file is already E_PARSE.
func ImplicitModuleName(display string) string {
	base := filepath.Base(display)
	if strings.HasSuffix(base, ".belay") {
		return strings.TrimSuffix(base, ".belay")
	}
	return base
}

// ModuleItems indexes a file's top-level names by declaration kind.
func ModuleItems(decls []syntax.Decl) map[string]string {
	items := make(map[string]string)
	add := func(name, kind string) {
		if name == "" {
			return
		}
		if _, exists := items[name]; !exists {
			items[name] = kind
		}
	}
	for _, d := range decls {
		switch x := d.(type) {
		case *syntax.FnDecl:
			add(x.Name, "fn")
		case *syntax.RouteDecl:
			add(syntax.EffectiveRouteName(x), "route")
		case *syntax.ForeignDecl:
			add(x.Name, "foreign")
		case *syntax.VerbDecl:
			add(x.Name, "verb")
		case *syntax.LawDecl:
			add(x.Name, "law")
		case *syntax.ScopeDecl:
			add(x.Name, "scope")
		case *syntax.TypeDecl:
			add(x.Name, "type")
		case *syntax.EnumDecl:
			add(x.Name, "enum")
		case *syntax.InterfaceDecl:
			add(x.Name, "interface")
		case *syntax.CapabilityDecl:
			add(x.Name, "capability")
		case *syntax.WorldDecl:
			add(x.Name, "world")
		}
	}
	return items
}

// MissingModuleError is the rename-hint E_PARSE for a file with no header.
func MissingModuleError(display, module string) *belayerr.Err {
	return belayerr.Parse(1, 1, "file declares no module",
		"declare `module "+module+"` at the top of the file",
		"the full header is `module "+module+" exposing (...)`",
		"the file is the namespace: "+module+".belay declares `module "+module+"`")
}

// StandaloneContext builds the single-file resolution view used by `belay
// check`, `belay run`, and inline checks. Only a declared header contributes;
// a headerless standalone file keeps the unqualified path (the construct door
// reports the missing-header E_PARSE for a real program).
func StandaloneContext(f *syntax.File) *FileContext {
	if f == nil || f.Module == nil {
		return nil
	}
	file := &File{Name: f.Module.Name + ".belay", AST: f}
	m := &Module{
		Name:      f.Module.Name,
		File:      file,
		Exposes:   append([]string(nil), f.Module.Exposes...),
		Items:     ModuleItems(f.Decls),
		exposeSet: make(map[string]bool),
	}
	for _, item := range m.Exposes {
		m.exposeSet[item] = true
	}
	file.Module = m
	imports := make(map[string]*Module, len(f.Uses))
	for _, u := range f.Uses {
		qual := u.Name
		if u.Alias != "" {
			qual = u.Alias
		}
		if u.Name == m.Name {
			imports[qual] = m
		}
	}
	decls := make(map[string]string, len(m.Items))
	for name := range m.Items {
		decls[name] = m.Name
	}
	return &FileContext{
		Current:     m.Name,
		Imports:     imports,
		Modules:     map[string]*Module{m.Name: m},
		DeclModules: decls,
	}
}
