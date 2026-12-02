package construct

import "github.com/belay-lang/belay/syntax"

// FnLike is the declaration surface shared by fn and route for proof purposes.
type FnLike struct {
	Name       string
	Kind       string
	TypeParams []syntax.TypeParam // M20: non-empty for a generic fn
	Params     []syntax.Param
	Contracts  []syntax.Contract
	Body       *syntax.Body // position-bearing parse, when the body parsed
	Line       int
	Col        int
}
