// Package errors defines Belay's structured, machine-readable diagnostics.
//
// Every rejection is local, cheap, and points at a next move: the error code
// is stable, the position is exact, and the hints carry the candidates an
// agent needs to repair the program without a human. Errors marshal to JSON
// so a driver can consume them directly.
package errors

import (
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

// MarshalJSON is the default array encoding, declared for documentation.
func (l List) MarshalJSON() ([]byte, error) {
	type plain []*Err
	return json.Marshal(plain(l))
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
