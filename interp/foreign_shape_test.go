package interp

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/syntax"
)

// TF-2 shape belt: a structured foreign result must match the declared body
// schema exactly; every refusal names the offending path.
func shapeSchema() *syntax.BodyDecl {
	return &syntax.BodyDecl{Name: "ParsedClaim", Fields: []syntax.FieldDecl{
		{Name: "name", Type: &syntax.Type{Kind: syntax.TypeName, Name: "String"}},
		{Name: "kcal", Type: &syntax.Type{Kind: syntax.TypeName, Name: "Int"}},
	}}
}

func shapeRow() *RowValue {
	return &RowValue{Fields: map[string]Value{
		"name": StringValue("oats"),
		"kcal": IntValue(120),
	}}
}

func assertShapeRefused(t *testing.T, row *RowValue, want string) {
	t.Helper()
	err := validateForeignRow(row, shapeSchema(), "", nil, 1, 1, "go.json")
	if err == nil {
		t.Fatal("malformed foreign result passed the shape belt")
	}
	joined := err.Msg + "\n" + strings.Join(err.Hints, "\n")
	if !strings.Contains(joined, want) {
		t.Fatalf("refusal does not name the path %q:\n%s", want, joined)
	}
}

func TestForeignShapeBelt(t *testing.T) {
	// Positive control: the declared shape passes.
	if err := validateForeignRow(shapeRow(), shapeSchema(), "", nil, 1, 1, "go.json"); err != nil {
		t.Fatalf("valid structured result refused: %v", err)
	}

	t.Run("missing field", func(t *testing.T) {
		row := shapeRow()
		delete(row.Fields, "kcal")
		assertShapeRefused(t, row, "kcal")
	})

	t.Run("wrong type", func(t *testing.T) {
		row := shapeRow()
		row.Fields["kcal"] = StringValue("lots")
		assertShapeRefused(t, row, "kcal")
	})

	t.Run("extra key", func(t *testing.T) {
		row := shapeRow()
		row.Fields["smuggled"] = IntValue(1)
		assertShapeRefused(t, row, "smuggled")
	})
}
