package syntax

import (
	"strconv"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestLexDurationUnits pins all five suffix literals to their canonical Int
// millisecond count. The emitted token is an ordinary TokInt; the suffix never
// reaches the parser.
func TestLexDurationUnits(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{"1s", "1000"},
		{"1m", "60000"},
		{"1h", "3600000"},
		{"1d", "86400000"},
		{"1w", "604800000"},
		{"3d", "259200000"},
		{"2w", "1209600000"},
		{"90m", "5400000"},
		{"0s", "0"},
	}
	for _, tt := range cases {
		t.Run(tt.src, func(t *testing.T) {
			toks := lexAll(t, tt.src)
			if len(toks) != 2 || toks[0].Kind != TokInt || toks[1].Kind != TokEOF {
				t.Fatalf("got %v, want [Int EOF]", kinds(toks))
			}
			if toks[0].Text != tt.want {
				t.Errorf("%s = %q, want %q", tt.src, toks[0].Text, tt.want)
			}
		})
	}
}

// TestLexDurationComposition pins that a duration literal composes as plain Int
// arithmetic: the suffix absorbs before the operator, so the stream is exactly
// Int, operator, Int.
func TestLexDurationComposition(t *testing.T) {
	cases := []struct {
		src   string
		kinds []TokenKind
		texts []string
	}{
		{
			"3d + 4h",
			[]TokenKind{TokInt, TokPlus, TokInt, TokEOF},
			[]string{"259200000", "+", "14400000", ""},
		},
		{
			"1d * 365",
			[]TokenKind{TokInt, TokStar, TokInt, TokEOF},
			[]string{"86400000", "*", "365", ""},
		},
	}
	for _, tt := range cases {
		t.Run(tt.src, func(t *testing.T) {
			toks := lexBodyAll(t, tt.src)
			got := kinds(toks)
			if len(got) != len(tt.kinds) {
				t.Fatalf("got %v, want %v", got, tt.kinds)
			}
			for i := range tt.kinds {
				if got[i] != tt.kinds[i] {
					t.Errorf("token %d = %v, want %v", i, got[i], tt.kinds[i])
				}
				if toks[i].Text != tt.texts[i] {
					t.Errorf("token %d text = %q, want %q", i, toks[i].Text, tt.texts[i])
				}
			}
		})
	}
}

// TestLexDurationRequiresAdjacency pins the binding rule: whitespace breaks it.
// `3 d` stays TokInt + TokIdent (no lexical error) and the body parser still
// rejects it, exactly as before the change.
func TestLexDurationRequiresAdjacency(t *testing.T) {
	toks := lexAll(t, "3 d")
	got := kinds(toks)
	want := []TokenKind{TokInt, TokIdent, TokEOF}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("token %d = %v, want %v", i, got[i], want[i])
		}
	}
	if toks[0].Text != "3" || toks[1].Text != "d" {
		t.Errorf("`3 d` = %q %q, want 3 d", toks[0].Text, toks[1].Text)
	}
	if _, err := ParseBody("3 d", 1, 1); err == nil {
		t.Error("`3 d` must still fail to parse")
	}
}

// TestLexDurationRefusesCalendarUnits pins the honest refusal for every
// digit+letter run that is not exactly one of the five suffixes. The whole
// contiguous letter run is named, so `3dx` errors instead of absorbing `d` and
// orphaning `x`. The diagnostic carries the accepted suffix set and stays a
// parse-shaped (E_PARSE) failure.
func TestLexDurationRefusesCalendarUnits(t *testing.T) {
	cases := []struct {
		src  string
		unit string
	}{
		{"3mo", "mo"},
		{"10mo", "mo"},
		{"2q", "q"},
		{"1y", "y"},
		{"3dx", "dx"},
		{"3D", "D"},
		{"3s2", "s2"},
	}
	for _, tt := range cases {
		t.Run(tt.src, func(t *testing.T) {
			l := NewLexer([]byte(tt.src))
			tok := l.Next()
			if tok.Kind != TokInvalid {
				t.Fatalf("%s = %v, want invalid", tt.src, tok.Kind)
			}
			err := l.Err()
			if err == nil {
				t.Fatalf("%s: no lexical error", tt.src)
			}
			if err.Code != belayerr.EParse {
				t.Errorf("%s: code = %s, want E_PARSE", tt.src, err.Code)
			}
			if !strings.Contains(err.Msg, "`"+tt.unit+"`") {
				t.Errorf("%s: message %q does not name unit %q", tt.src, err.Msg, tt.unit)
			}
			hints := strings.Join(err.Hints, " ")
			if !strings.Contains(hints, "s/m/h/d/w") {
				t.Errorf("%s: hints %q do not state the s/m/h/d/w suffix set", tt.src, hints)
			}
		})
	}
}

// TestParseDurationRefusalSurfacesSuffixSet pins the diagnostic handoff at the
// body-lex/parse level: an ill-formed duration must surface the lexer's
// unit-naming message (and its accepted suffix set), never the parser's
// generic "expected an expression / found invalid token" preemption. This is
// the honest-refusal value the arc ratified, and it is observable through
// `belay check`.
func TestParseDurationRefusalSurfacesSuffixSet(t *testing.T) {
	for _, unit := range []string{"mo", "q", "y"} {
		t.Run(unit, func(t *testing.T) {
			src := "let span: Int = 3" + unit + "\n  span"
			_, err := ParseBody(src, 1, 1)
			if err == nil {
				t.Fatalf("`3%s` must fail to parse", unit)
			}
			if err.Code != belayerr.EParse {
				t.Errorf("code = %s, want E_PARSE", err.Code)
			}
			if !strings.Contains(err.Msg, "`"+unit+"` is not a duration unit") {
				t.Errorf("message %q does not surface the lexer's unit diagnostic", err.Msg)
			}
			if strings.Contains(err.Msg, "expected an expression") {
				t.Errorf("message %q is the parser's generic error, not the lexer's", err.Msg)
			}
			if hints := strings.Join(err.Hints, " "); !strings.Contains(hints, "s/m/h/d/w") {
				t.Errorf("hints %q do not state the accepted suffix set", hints)
			}
		})
	}
}

// TestLexDurationOverflow pins the multiply-time range check: the digits and
// the product must both fit the signed 64-bit Int bound, and the boundary
// (maxInt64/unit) still lexes.
func TestLexDurationOverflow(t *testing.T) {
	for _, src := range []string{
		"9223372036854775808s",                                 // more digits than Int can hold
		"9223372036854775807w",                                 // digits fit, product does not
		strconv.FormatUint(maxInt64/uint64(60000)+1, 10) + "m", // product boundary + 1
	} {
		t.Run(src, func(t *testing.T) {
			l := NewLexer([]byte(src))
			tok := l.Next()
			if tok.Kind != TokInvalid {
				t.Fatalf("%s = %v, want invalid", src, tok.Kind)
			}
			err := l.Err()
			if err == nil {
				t.Fatalf("%s: no lexical error", src)
			}
			if err.Code != belayerr.EParse {
				t.Errorf("%s: code = %s, want E_PARSE", src, err.Code)
			}
			if !strings.Contains(err.Msg, "overflows Int") {
				t.Errorf("%s: message %q does not name the Int overflow", src, err.Msg)
			}
			if hints := strings.Join(err.Hints, " "); !strings.Contains(hints, "largest") {
				t.Errorf("%s: hints %q do not name the largest fitting duration", src, hints)
			}
		})
	}

	// The boundary itself must still lex to a canonical millis literal.
	boundary := maxInt64 / uint64(86400000)
	src := strconv.FormatUint(boundary, 10) + "d"
	l := NewLexer([]byte(src))
	tok := l.Next()
	if tok.Kind != TokInt || l.Err() != nil {
		t.Fatalf("%s = %v, err %v; want a TokInt duration", src, tok.Kind, l.Err())
	}
	want := strconv.FormatUint(boundary*uint64(86400000), 10)
	if tok.Text != want {
		t.Errorf("%s = %q, want %q", src, tok.Text, want)
	}
}

// TestLexDurationPreservesSpan pins position fidelity: the absorbed literal
// keeps the digit run's original line, column, and byte offset.
func TestLexDurationPreservesSpan(t *testing.T) {
	l := NewBodyLexerAt([]byte("x + 12h"), 7, 3)
	var toks []Token
	for {
		tok := l.Next()
		toks = append(toks, tok)
		if tok.Kind == TokEOF {
			break
		}
	}
	if len(toks) != 4 {
		t.Fatalf("got %v, want [Ident Plus Int EOF]", kinds(toks))
	}
	dur := toks[2]
	if dur.Kind != TokInt {
		t.Fatalf("duration = %v, want Int", dur.Kind)
	}
	if dur.Text != "43200000" {
		t.Errorf("duration text = %q, want 43200000", dur.Text)
	}
	if dur.Line != 7 || dur.Col != 7 || dur.Pos != 4 {
		t.Errorf("duration span = %d:%d pos %d, want 7:7 pos 4", dur.Line, dur.Col, dur.Pos)
	}
}

// TestLexDurationHintWordingIsConditional pins the hint split: only the three
// calendar units steer toward the ratified composition (`1d * 365`) or
// configuration; any other bad run stays neutral and names only the accepted
// suffix set. Neither wording suggests writing a millisecond count by hand.
func TestLexDurationHintWordingIsConditional(t *testing.T) {
	for _, src := range []string{"3mo", "2q", "1y"} {
		t.Run("calendar/"+src, func(t *testing.T) {
			l := NewLexer([]byte(src))
			l.Next()
			err := l.Err()
			if err == nil {
				t.Fatalf("%s: no lexical error", src)
			}
			hints := strings.Join(err.Hints, " ")
			if !strings.Contains(hints, "calendar units") {
				t.Errorf("%s: hints %q do not name calendar units", src, hints)
			}
			if !strings.Contains(hints, "compose exact durations") {
				t.Errorf("%s: hints %q do not steer to composition", src, hints)
			}
			if strings.Contains(hints, "millisecond count") {
				t.Errorf("%s: hints %q still suggest a millisecond count", src, hints)
			}
		})
	}
	for _, src := range []string{"3dx", "3and", "3D", "3s2"} {
		t.Run("neutral/"+src, func(t *testing.T) {
			l := NewLexer([]byte(src))
			l.Next()
			err := l.Err()
			if err == nil {
				t.Fatalf("%s: no lexical error", src)
			}
			hints := strings.Join(err.Hints, " ")
			if strings.Contains(hints, "calendar") {
				t.Errorf("%s: hints %q mention the calendar for a non-calendar run", src, hints)
			}
			if !strings.Contains(hints, "s/m/h/d/w") {
				t.Errorf("%s: hints %q do not state the accepted suffix set", src, hints)
			}
			if strings.Contains(hints, "millisecond count") {
				t.Errorf("%s: hints %q still suggest a millisecond count", src, hints)
			}
		})
	}
}

// TestDescribeTokenRecoversDurationSpelling pins span recovery: a duration
// literal's canonical Text is its millisecond count, but a "found ..." hint
// must name the spelling the author wrote.
func TestDescribeTokenRecoversDurationSpelling(t *testing.T) {
	cases := []struct {
		name  string
		src   string
		parse func(string) *belayerr.Err
	}{
		{
			name: "binding name",
			src:  "let 3d = 1",
			parse: func(src string) *belayerr.Err {
				_, err := ParseBody(src, 1, 1)
				return err
			},
		},
		{
			// A call expression (`School(3d)`) is valid in a body position, and
			// `School(3d)` as a value is a call too. Type application in a return
			// type is where `3d` sits in a position that demands a type, so the
			// "expected a type" hint is the one that must name the source spelling.
			name: "applied type argument",
			src:  "fn f() -> School(3d) {}\n",
			parse: func(src string) *belayerr.Err {
				_, err := Parse("x.belay", []byte(src))
				if err == nil {
					return nil
				}
				return err.(*belayerr.Err)
			},
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.parse(tt.src)
			if err == nil {
				t.Fatalf("%q must fail to parse", tt.src)
			}
			joined := err.Msg + " " + strings.Join(err.Hints, " ")
			if !strings.Contains(joined, "3d") {
				t.Errorf("diagnostic %q does not name the source spelling `3d`", joined)
			}
			if strings.Contains(joined, "259200000") {
				t.Errorf("diagnostic %q leaks the canonical millisecond count", joined)
			}
		})
	}
}
