package interp

import (
	"sort"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Func is one runnable function: its signature, its body as a positioned
// statement/expression tree, and its declaration position for diagnostics.
type Func struct {
	Name      string
	Params    []syntax.Param
	Return    *syntax.Type
	Body      *syntax.Body
	Line, Col int
}

// Program is a file prepared for interpretation: runnable functions plus the
// declared foreign names, so a call can be refused with the M5 hint instead of
// an unknown-symbol error.
type Program struct {
	Fns      map[string]*Func
	Order    []*Func // declaration order, for deterministic entry selection
	Foreigns map[string]*syntax.ForeignDecl
	Types    map[string]*TypeInfo
	// FieldObligations is the checker's set of required runtime field-claim
	// checks. A statically proven claim has no entry, so no guard is inserted
	// for it.
	FieldObligations map[string]bool
}

// Load re-parses every function body from src at its real source position.
// The AST stores position-free bodies for formatting equality; the interpreter
// wants the positions, so it re-lexes the captured block exactly as the
// checker does. A body that fails to parse is returned as E_PARSE: `belay run`
// should have rejected it before interpretation, but the interpreter refuses
// to guess.
func Load(src []byte, f *syntax.File) (*Program, *belayerr.Err) {
	p := &Program{
		Fns:      make(map[string]*Func),
		Foreigns: make(map[string]*syntax.ForeignDecl),
		Types:    buildTypeInfo(f.Decls),
	}
	blocks := syntax.BlockSites(src)
	bi := 0
	for _, d := range f.Decls {
		switch x := d.(type) {
		case *syntax.FnDecl:
			bs, ok := takeBlock(blocks, &bi)
			if !ok {
				continue
			}
			body, err := syntax.ParseBody(bs.Text, bs.Line, bs.Col)
			if err != nil {
				return nil, err
			}
			fn := &Func{
				Name:   x.Name,
				Params: x.Params,
				Return: x.Return,
				Body:   body,
				Line:   bs.Line,
				Col:    bs.Col,
			}
			if _, seen := p.Fns[x.Name]; !seen {
				p.Order = append(p.Order, fn)
			}
			p.Fns[x.Name] = fn
		case *syntax.RouteDecl:
			// Routes are functions viewed from the HTTP altitude. The gym
			// runs `fn` entry points only; consume the block so later
			// positions stay aligned.
			takeBlock(blocks, &bi)
		case *syntax.ForeignDecl:
			p.Foreigns[x.Name] = x
		}
	}
	return p, nil
}

// Entry selects the run's entry point: the function named `main`, or the sole
// function in the file when there is no `main`. Anything else is E_NO_MAIN:
// picking one of several functions would be a guess.
func (p *Program) Entry() (*Func, *belayerr.Err) {
	if fn, ok := p.Fns["main"]; ok {
		return fn, nil
	}
	if len(p.Order) == 1 {
		return p.Order[0], nil
	}
	names := make([]string, len(p.Order))
	for i, fn := range p.Order {
		names[i] = fn.Name
	}
	sort.Strings(names)
	return nil, belayerr.NoMain(1, 1, names)
}

// FunctionNames returns the runnable function names sorted, for diagnostics.
func (p *Program) FunctionNames() []string {
	names := make([]string, len(p.Order))
	for i, fn := range p.Order {
		names[i] = fn.Name
	}
	sort.Strings(names)
	return names
}

func takeBlock(blocks []syntax.BlockSite, i *int) (syntax.BlockSite, bool) {
	if *i >= len(blocks) {
		return syntax.BlockSite{}, false
	}
	bs := blocks[*i]
	(*i)++
	return bs, true
}
