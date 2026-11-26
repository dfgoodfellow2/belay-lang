package migrate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/migrate"
	"github.com/belay-lang/belay/syntax"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "testdata", "migrate", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return src
}

// TestMigrateFixture pins the legacy if/else -> when rewrite, including the
// deterministic proposed-verb naming and declaration emission.
func TestMigrateFixture(t *testing.T) {
	src := readFixture(t, "legacy_ifelse.belay")
	want := readFixture(t, "expected_ifelse.belay")
	res, err := migrate.Migrate("legacy_ifelse.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := string(res.Source); got != string(want) {
		t.Fatalf("migrated output:\n%s\nwant:\n%s", got, want)
	}
	if res.Migrated != 3 {
		t.Errorf("migrated = %d, want 3 if/else constructs", res.Migrated)
	}
	var names []string
	for _, p := range res.Proposals {
		names = append(names, p.Name)
	}
	joined := strings.Join(names, ",")
	for _, wantName := range []string{"is_n_equal_0", "is_n_under_0"} {
		if !strings.Contains(joined, wantName) {
			t.Errorf("proposals = %v, missing %s", names, wantName)
		}
	}
}

// TestMigrateIdempotent checks that migrating migrated code is a no-op.
func TestMigrateIdempotent(t *testing.T) {
	src := readFixture(t, "legacy_ifelse.belay")
	first, err := migrate.Migrate("x.belay", src)
	if err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	second, err := migrate.Migrate("x.belay", first.Source)
	if err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if second.Migrated != 0 {
		t.Errorf("second pass migrated = %d, want 0", second.Migrated)
	}
	if string(second.Source) != string(first.Source) {
		t.Fatalf("second pass changed the file:\n%s", second.Source)
	}
}

// TestMigrateNamingRule pins the deterministic comparison naming rule.
func TestMigrateNamingRule(t *testing.T) {
	src := []byte(`fn f(a: Int, b: Int) -> Int
{
  if a < b { 1 } else { 2 }
}
`)
	res, err := migrate.Migrate("x.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(res.Proposals) != 1 || res.Proposals[0].Name != "is_a_under_b" {
		t.Fatalf("proposals = %#v, want is_a_under_b", res.Proposals)
	}
	if !strings.Contains(string(res.Source), "when is_a_under_b(a, b)") {
		t.Fatalf("output missing the proposed citation:\n%s", res.Source)
	}
	if !strings.Contains(string(res.Source), "ensures is_less_than(a, b)") {
		t.Fatalf("output missing the proposed definition:\n%s", res.Source)
	}
}

// TestMigrateArithmeticProposal checks the generic proposal path: an
// arithmetic condition is not a comparison and gets is_condition_<params>.
func TestMigrateArithmeticProposal(t *testing.T) {
	src := []byte(`fn f(a: Int, b: Int) -> Int
{
  if a + 1 < b { a } else { b }
}
`)
	res, err := migrate.Migrate("x.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(res.Proposals) != 1 || res.Proposals[0].Name != "is_condition_a_b" {
		t.Fatalf("proposals = %#v, want is_condition_a_b", res.Proposals)
	}
	if !strings.Contains(string(res.Source), "when is_condition_a_b(a, b)") {
		t.Fatalf("output missing generic citation:\n%s", res.Source)
	}
}

// TestMigrateBoolSymbolAndElseIf checks the simple paths: a Bool-symbol
// condition and an else-if chain.
func TestMigrateBoolSymbolAndElseIf(t *testing.T) {
	src := []byte(`fn f(ok: Bool, n: Int) -> Int
{
  if ok { 1 } else if n < 0 { 2 } else { 3 }
}
`)
	res, err := migrate.Migrate("x.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	out := string(res.Source)
	if !strings.Contains(out, "when ok {") {
		t.Errorf("Bool-symbol condition not rewritten:\n%s", out)
	}
	if !strings.Contains(out, "} else when is_n_under_0(n) {") {
		t.Errorf("else-if chain not rewritten as else-when:\n%s", out)
	}
}

// TestMigrateEscapesDollars pins the M17a escape rewrite: a literal `$` in an
// ordinary single-line string becomes `\$`, because after interpolation a bare
// `$` is a hard lexical error. The rewrite is string-aware and idempotent.
func TestMigrateEscapesDollars(t *testing.T) {
	src := []byte(`fn f() -> String
{
  let a = "cost $5"
  a
}
`)
	res, err := migrate.Migrate("x.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if res.Escapes != 1 {
		t.Fatalf("Escapes = %d, want 1", res.Escapes)
	}
	if !strings.Contains(string(res.Source), `"cost \$5"`) {
		t.Fatalf("source missing the escaped dollar:\n%s", res.Source)
	}
	if !res.Changed {
		t.Error("Changed = false, want true")
	}

	// Idempotent: the second pass finds nothing to escape and changes nothing.
	second, err := migrate.Migrate("x.belay", res.Source)
	if err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if second.Escapes != 0 {
		t.Errorf("second pass Escapes = %d, want 0", second.Escapes)
	}
	if second.Changed {
		t.Fatalf("second pass changed the file:\n%s", second.Source)
	}
}

// TestMigrateEscapeScope pins what the rewrite must NOT touch: comments,
// multi-line literals (raw content by rule), and an already-escaped `\$`.
func TestMigrateEscapeScope(t *testing.T) {
	src := []byte("fn f() -> String\n" +
		"{\n" +
		"  # a comment costs $5, do not touch\n" +
		"  let a = \"already \\$escaped\"\n" +
		"  let b = \"\"\"\n" +
		"  raw $content\n" +
		"  \"\"\"\n" +
		"  a ++ b\n" +
		"}\n")
	res, err := migrate.Migrate("x.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if res.Escapes != 0 {
		t.Fatalf("Escapes = %d, want 0 (only comments, multi-line, and \\$ present)", res.Escapes)
	}
	out := string(res.Source)
	if !strings.Contains(out, "# a comment costs $5") {
		t.Errorf("comment was rewritten:\n%s", out)
	}
	if !strings.Contains(out, `"already \$escaped"`) {
		t.Errorf("escaped dollar not preserved:\n%s", out)
	}
	if !strings.Contains(out, "raw $content") {
		t.Errorf("multi-line content was rewritten:\n%s", out)
	}
}

// TestMigrateEscapesContractArguments pins that the rewrite is not body-only: a
// contract argument is declaration-level text, and a `$` there must be escaped
// too or the migrated file would not parse.
func TestMigrateEscapesContractArguments(t *testing.T) {
	src := []byte(`fn f() -> String
  requires below("$limit")
{
  "ok"
}
`)
	res, err := migrate.Migrate("x.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if res.Escapes != 1 {
		t.Fatalf("Escapes = %d, want 1", res.Escapes)
	}
	if !strings.Contains(string(res.Source), `below("\$limit")`) {
		t.Fatalf("contract argument not escaped:\n%s", res.Source)
	}
	// The result must parse (the whole point of the rewrite).
	if _, err := syntax.Parse("x.belay", res.Source); err != nil {
		t.Fatalf("migrated source does not parse: %v", err)
	}
}
