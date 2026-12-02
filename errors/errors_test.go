package errors_test

import (
	"encoding/json"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

func TestCodesAreStable(t *testing.T) {
	if belayerr.EParse != "E_PARSE" {
		t.Errorf("EParse = %q", belayerr.EParse)
	}
	if belayerr.EUnmatchedWord != "E_UNMATCHED_WORD" {
		t.Errorf("EUnmatchedWord = %q", belayerr.EUnmatchedWord)
	}
	if belayerr.ECollision != "E_COLLISION" {
		t.Errorf("ECollision = %q", belayerr.ECollision)
	}
	if belayerr.EType != "E_TYPE" {
		t.Errorf("EType = %q", belayerr.EType)
	}
	if belayerr.EHole != "E_HOLE" {
		t.Errorf("EHole = %q", belayerr.EHole)
	}
	if belayerr.EPackManifest != "E_PACK_MANIFEST" {
		t.Errorf("EPackManifest = %q", belayerr.EPackManifest)
	}
	if belayerr.EPackTrustFile != "E_PACK_TRUSTFILE" {
		t.Errorf("EPackTrustFile = %q", belayerr.EPackTrustFile)
	}
	if belayerr.EPackUnsigned != "E_PACK_UNSIGNED" {
		t.Errorf("EPackUnsigned = %q", belayerr.EPackUnsigned)
	}
}

func TestErrJSON(t *testing.T) {
	e := &belayerr.Err{
		Code:  belayerr.EParse,
		Line:  3,
		Col:   7,
		Msg:   "expected a return type",
		Hints: []string{"found end of file"},
	}
	got, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"E_PARSE-1","code":"E_PARSE","line":3,"col":7,"message":"expected a return type","hints":["found end of file"]}`
	if string(got) != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestListJSON(t *testing.T) {
	list := belayerr.List{
		{Code: belayerr.EParse, Line: 1, Col: 2, Msg: "one"},
		{Code: belayerr.ECollision, Line: 4, Col: 5, Msg: "two", Hints: []string{"override"}},
	}
	got, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"E_PARSE-1","code":"E_PARSE","line":1,"col":2,"message":"one"},{"id":"E_COLLISION-1","code":"E_COLLISION","line":4,"col":5,"message":"two","hints":["override"]}]`
	if string(got) != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestErrErrorString(t *testing.T) {
	e := belayerr.Parse(2, 9, "expected `)`", "found `,`")
	s := e.Error()
	for _, want := range []string{"2:9", "E_PARSE", "expected `)`", "hint: found `,`"} {
		if !strings.Contains(s, want) {
			t.Errorf("error string %q missing %q", s, want)
		}
	}
}

func TestPositionsAreAtLeastOne(t *testing.T) {
	e := belayerr.Parse(0, 0, "boom")
	if e.Line != 1 || e.Col != 1 {
		t.Errorf("position = %d:%d, want 1:1", e.Line, e.Col)
	}
}

func TestDidYouMean(t *testing.T) {
	symbols := []string{"scoped_to", "live", "requires_identity_binding", "audited"}
	got := belayerr.DidYouMean("scope_to", symbols)
	if len(got) != 1 || got[0] != "scoped_to" {
		t.Fatalf("DidYouMean(scope_to) = %v", got)
	}
	if got := belayerr.DidYouMean("livee", symbols); len(got) != 1 || got[0] != "live" {
		t.Fatalf("DidYouMean(livee) = %v", got)
	}
	if got := belayerr.DidYouMean("completely_different", symbols); len(got) != 0 {
		t.Fatalf("expected no candidates, got %v", got)
	}
	if got := belayerr.DidYouMean("", symbols); got != nil {
		t.Fatalf("empty word should yield nil, got %v", got)
	}
}

func TestUnmatchedWordHints(t *testing.T) {
	e := belayerr.UnmatchedWord(5, 3, "scope_to", []string{"scoped_to", "live"})
	if e.Code != belayerr.EUnmatchedWord {
		t.Errorf("code = %s", e.Code)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{
		"did you mean `scoped_to`?",
		"VERBS.belay",
		"atomic verb",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
}

func TestCollisionHints(t *testing.T) {
	e := belayerr.Collision(7, 1, "student_report", "/student/:id/report", "/student/:sid/report")
	if e.Code != belayerr.ECollision {
		t.Errorf("code = %s", e.Code)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "as name") {
		t.Errorf("collision should suggest an alias: %s", joined)
	}
	if !strings.Contains(e.Msg, "student_report") {
		t.Errorf("message should name the derived function: %s", e.Msg)
	}
}

func TestLevenshtein(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"", "abc", 3},
		{"abc", "", 3},
		{"kitten", "sitting", 3},
		{"same", "same", 0},
	}
	for _, tt := range tests {
		if got := belayerr.Levenshtein(tt.a, tt.b); got != tt.want {
			t.Errorf("Levenshtein(%q,%q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

// TestAssignIDsPerCode pins the M33 stable-ID contract: the code plus a
// per-code ordinal in emission order. IDs are deterministic for the same
// diagnostic stream, and JSON encodes them even if AssignIDs was not called.
func TestAssignIDsPerCode(t *testing.T) {
	list := belayerr.List{
		{Code: belayerr.EType, Line: 1, Col: 2, Msg: "one"},
		{Code: belayerr.ETaint, Line: 3, Col: 4, Msg: "two"},
		{Code: belayerr.EType, Line: 5, Col: 6, Msg: "three"},
	}
	belayerr.AssignIDs(list)
	want := []string{"E_TYPE-1", "E_TAINT-1", "E_TYPE-2"}
	for i, id := range want {
		if list[i].ID != id {
			t.Errorf("list[%d].ID = %q, want %q", i, list[i].ID, id)
		}
	}

	// Assigning again over the same stream is idempotent.
	belayerr.AssignIDs(list)
	for i, id := range want {
		if list[i].ID != id {
			t.Errorf("second pass list[%d].ID = %q, want %q", i, list[i].ID, id)
		}
	}
}

// TestListJSONFillsIDs: encoding a list without AssignIDs still emits stable
// per-code ordinals, so every diagnostic stream carries groupable IDs.
func TestListJSONFillsIDs(t *testing.T) {
	list := belayerr.List{
		{Code: belayerr.EType, Line: 1, Col: 2, Msg: "one"},
		{Code: belayerr.EType, Line: 3, Col: 4, Msg: "two"},
	}
	got, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{`"id":"E_TYPE-1"`, `"id":"E_TYPE-2"`} {
		if !strings.Contains(string(got), id) {
			t.Errorf("encoded list %s missing %s", got, id)
		}
	}
}
