// Package errors defines Belay's structured, machine-readable diagnostics.
//
// Every rejection is local, cheap, and points at a next move: the error code
// is stable, the position is exact, and the hints carry the candidates an
// agent needs to repair the program without a human. Errors marshal to JSON
// so a driver can consume them directly.
package errors

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Code is a stable diagnostic identifier. Agents key documentation and
// retry policy off these strings, so they never change once shipped.
type Code string

const (
	// EParse reports a syntax error: the token stream does not match the
	// grammar. It always carries a line and column.
	EParse Code = "E_PARSE"

	// EUnmatchedWord reports a contract word that does not resolve to a
	// core verb, project composite, or pack verb. Hints carry did-you-mean
	// candidates and the two legal next moves.
	EUnmatchedWord Code = "E_UNMATCHED_WORD"

	// ECollision reports two route declarations that derive the same
	// function name without an explicit `as` override.
	ECollision Code = "E_COLLISION"

	// EType reports a known-vs-known type mismatch inside a body: the
	// expression's inferred type and the expected type are both concrete
	// and different.
	EType Code = "E_TYPE"

	// EHole reports a typed hole (`...`) in a body. A hole is not an
	// ordinary error: it states what the compiler expects, so an agent can
	// fill it. `belay check` still treats it as incomplete (exit 2) and
	// keeps the distinct code so tooling can tell holes from mistakes.
	EHole Code = "E_HOLE"
)

// Err is one structured diagnostic.
type Err struct {
	Code  Code     `json:"code"`
	Line  int      `json:"line"`
	Col   int      `json:"col"`
	Msg   string   `json:"message"`
	Hints []string `json:"hints,omitempty"`
}

// Error implements the error interface.
func (e *Err) Error() string {
	if e == nil {
		return "<nil>"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d:%d: %s: %s", e.Line, e.Col, e.Code, e.Msg)
	for _, h := range e.Hints {
		b.WriteString("\n  hint: ")
		b.WriteString(h)
	}
	return b.String()
}

// List is an ordered collection of diagnostics; it also implements error and
// marshals as a JSON array.
type List []*Err

// Error implements the error interface.
func (l List) Error() string {
	parts := make([]string, 0, len(l))
	for _, e := range l {
		parts = append(parts, e.Error())
	}
	return strings.Join(parts, "\n")
}

// MarshalJSON is the default array encoding. It disables HTML escaping so a
// type such as `Report<Private>` appears literally in the JSON, matching the
// human-readable Error string and keeping agent-facing diagnostics stable.
func (l List) MarshalJSON() ([]byte, error) {
	type plain []*Err
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(plain(l)); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Parse builds an E_PARSE diagnostic.
func Parse(line, col int, msg string, hints ...string) *Err {
	return newErr(EParse, line, col, msg, hints)
}

// UnmatchedWord builds an E_UNMATCHED_WORD diagnostic. It ranks the supplied
// symbol table with DidYouMean, appends each candidate as a hint, and states
// the two legal ways to make a new word legal.
func UnmatchedWord(line, col int, word string, symbols []string) *Err {
	hints := make([]string, 0, len(symbols)+2)
	for _, cand := range DidYouMean(word, symbols) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	hints = append(hints,
		"define a composite in VERBS.belay (free and ungated)",
		"or propose an atomic verb (gated on a proof method)",
	)
	return newErr(EUnmatchedWord, line, col, "unmatched contract word: "+word, hints)
}

// Collision builds an E_COLLISION diagnostic for a duplicate route-derived
// function name. routes optionally names the paths that collided.
func Collision(line, col int, name string, routes ...string) *Err {
	hints := []string{"give one route an explicit `as name` override"}
	if len(routes) > 0 {
		hints = append(hints, "colliding routes: "+strings.Join(routes, ", "))
	}
	return newErr(ECollision, line, col, "route name collision: "+name, hints)
}

// CollisionBetween builds an E_COLLISION diagnostic for a duplicate
// route-derived function name. line/col locate the later declaration and
// firstLine/firstCol locate the declaration it collides with, so an agent can
// jump to either site. routes optionally describes the colliding declarations.
func CollisionBetween(line, col int, name string, firstLine, firstCol int, routes ...string) *Err {
	hints := []string{
		"give one route an explicit `as name` override",
		fmt.Sprintf("first declared at %d:%d", firstLine, firstCol),
	}
	if len(routes) > 0 {
		hints = append(hints, "colliding routes: "+strings.Join(routes, ", "))
	}
	return newErr(ECollision, line, col, "route name collision: "+name, hints)
}

// UnmatchedSymbol builds an E_UNMATCHED_WORD diagnostic for a body symbol that
// does not resolve to a parameter, local, or capability. Unlike UnmatchedWord
// it offers body-shaped next moves: introduce a binding or a parameter.
func UnmatchedSymbol(line, col int, word string, candidates []string) *Err {
	hints := make([]string, 0, len(candidates)+2)
	for _, cand := range DidYouMean(word, candidates) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	hints = append(hints,
		"add it as a parameter, or bind it with `let` before use",
		"body symbols resolve to parameters and earlier `let` bindings only",
	)
	return newErr(EUnmatchedWord, line, col, "unknown symbol: "+word, hints)
}

// TypeMismatch builds an E_TYPE diagnostic. got is the inferred type and want
// the expected type; wantLine/wantCol locate the declaration that supplied the
// expectation (a `let` annotation or the return type). Both positions are in
// the hints so an agent can compare the two sites directly.
func TypeMismatch(line, col int, got, want string, wantLine, wantCol int) *Err {
	hints := []string{
		fmt.Sprintf("got `%s` at %d:%d", got, line, col),
		fmt.Sprintf("want `%s` at %d:%d", want, wantLine, wantCol),
		fmt.Sprintf("change the expression to produce `%s`", want),
		fmt.Sprintf("or widen the declared type to include `%s`", got),
	}
	return newErr(EType, line, col, "type mismatch: got "+got+", want "+want, hints)
}

// Hole builds an E_HOLE diagnostic for a typed hole. expected is the type the
// surrounding context demands ("Unknown" when the context is open, such as a
// call argument), where names the position kind, and candidates are in-scope
// symbols whose types fit, pre-rendered as "name: Type".
func Hole(line, col int, expected, where string, candidates []string) *Err {
	msg := "typed hole: expected `" + expected + "`"
	if expected == "" || expected == "Unknown" {
		msg = "typed hole: expected type is open"
	}
	hints := make([]string, 0, len(candidates)+3)
	if where != "" {
		hints = append(hints, "hole is in "+where)
	}
	if len(candidates) > 0 {
		hints = append(hints, "in-scope candidates: "+strings.Join(candidates, ", "))
	} else if expected != "" && expected != "Unknown" {
		hints = append(hints, "no in-scope symbol has type `"+expected+"`")
	}
	hints = append(hints,
		"replace `...` with an expression of the expected type",
		"holes are never filled automatically",
	)
	return newErr(EHole, line, col, msg, hints)
}

func newErr(code Code, line, col int, msg string, hints []string) *Err {
	if line < 1 {
		line = 1
	}
	if col < 1 {
		col = 1
	}
	if len(hints) == 0 {
		hints = nil
	}
	return &Err{Code: code, Line: line, Col: col, Msg: msg, Hints: hints}
}

// DidYouMean returns up to three ranked candidates from symbols whose edit
// distance to word is small. Prefix and case-folded matches are favored; the
// ordering is deterministic so error output is reproducible.
func DidYouMean(word string, symbols []string) []string {
	if word == "" || len(symbols) == 0 {
		return nil
	}
	type cand struct {
		name string
		dist int
	}
	lower := strings.ToLower(word)
	best := make([]cand, 0, len(symbols))
	for _, sym := range symbols {
		if sym == "" || sym == word {
			continue
		}
		d := Levenshtein(lower, strings.ToLower(sym))
		if d > 2 && !strings.HasPrefix(strings.ToLower(sym), lower) {
			continue
		}
		best = append(best, cand{name: sym, dist: d})
	}
	sort.Slice(best, func(i, j int) bool {
		if best[i].dist != best[j].dist {
			return best[i].dist < best[j].dist
		}
		return best[i].name < best[j].name
	})
	if len(best) > 3 {
		best = best[:3]
	}
	out := make([]string, len(best))
	for i, c := range best {
		out[i] = c.name
	}
	return out
}

// Levenshtein computes the byte-wise edit distance between a and b.
func Levenshtein(a, b string) int {
	if a == b {
		return 0
	}
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := 0; j <= len(b); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			m := prev[j-1] + cost
			if v := prev[j] + 1; v < m {
				m = v
			}
			if v := cur[j-1] + 1; v < m {
				m = v
			}
			cur[j] = m
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
