package migrate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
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
	first, err := migrate.Migrate("legacy_ifelse.belay", src)
	if err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	second, err := migrate.Migrate("legacy_ifelse.belay", first.Source)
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
	res, err := migrate.Migrate("legacy_ifelse.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(res.Proposals) != 1 || res.Proposals[0].Name != "is_a_under_b" {
		t.Fatalf("proposals = %#v, want is_a_under_b", res.Proposals)
	}
	if !strings.Contains(string(res.Source), "when is_less_than(a, b)") {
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
	res, err := migrate.Migrate("legacy_ifelse.belay", src)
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
	res, err := migrate.Migrate("legacy_ifelse.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	out := string(res.Source)
	if !strings.Contains(out, "when ok {") {
		t.Errorf("Bool-symbol condition not rewritten:\n%s", out)
	}
	if !strings.Contains(out, "} else when is_less_than(n, 0) {") {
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
	res, err := migrate.Migrate("legacy_ifelse.belay", src)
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
	res, err := migrate.Migrate("legacy_ifelse.belay", src)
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
	// A bare pre-M17 dollar (`$5`, not `$name`/`${...}`) in a contract
	// argument is declaration-level text and must be escaped too.
	src := []byte(`fn f() -> String
  requires below("cost $5")
{
  "ok"
}
`)
	res, err := migrate.Migrate("legacy_ifelse.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if res.Escapes != 1 {
		t.Fatalf("Escapes = %d, want 1", res.Escapes)
	}
	if !strings.Contains(string(res.Source), `below("cost \$5")`) {
		t.Fatalf("contract argument not escaped:\n%s", res.Source)
	}
	// The result must parse (the whole point of the rewrite).
	if _, err := syntax.Parse("x.belay", res.Source); err != nil {
		t.Fatalf("migrated source does not parse: %v", err)
	}
}

// TestMigrateInsertsAfterModuleHeader pins the M19 file shape: proposed verbs
// land after the module header (the header must be the first declaration).
func TestMigrateInsertsAfterModuleHeader(t *testing.T) {
	src := []byte(`module users exposing (classify)

fn classify(n: Int) -> Int
{
  if n < 0 { -1 } else { n }
}
`)
	res, err := migrate.Migrate("users.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	out := string(res.Source)
	if !strings.HasPrefix(out, "module users exposing (classify)") {
		t.Fatalf("module header is not first:\n%s", out)
	}
	mod := strings.Index(out, "module users")
	verb := strings.Index(out, "verb is_n_under_0")
	fn := strings.Index(out, "fn classify")
	if !(mod < verb && verb < fn) {
		t.Fatalf("verb block not between header and first fn:\n%s", out)
	}
	if _, err := syntax.Parse("users.belay", res.Source); err != nil {
		t.Fatalf("migrated source does not parse: %v", err)
	}
}

// TestMigrateInsertsAfterUseImport pins the M19 import block: verbs land after
// `use`, not before it.
func TestMigrateInsertsAfterUseImport(t *testing.T) {
	src := []byte(`module app exposing (classify)

use users

fn classify(n: Int) -> Int
{
  if n < 0 { -1 } else { n }
}
`)
	res, err := migrate.Migrate("app.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	out := string(res.Source)
	use := strings.Index(out, "use users")
	verb := strings.Index(out, "verb is_n_under_0")
	if !(use >= 0 && use < verb) {
		t.Fatalf("verb block is not after `use`:\n%s", out)
	}
	if _, err := syntax.Parse("app.belay", res.Source); err != nil {
		t.Fatalf("migrated source does not parse: %v", err)
	}
}

// TestMigrateDottedOperand pins dotted-operand support: `r.balance` becomes the
// legal parameter `r_balance` in BOTH the parameter list and the proposed verb's
// ensures, while the call site keeps the path. Before M30 the guard cited the
// unbound `r.balance`, which the checker now rejects (F-01).
func TestMigrateDottedOperand(t *testing.T) {
	src := []byte(`fn classify(r: Row, n: Int) -> Int
{
  if r.balance < n { -1 } else { n }
}
`)
	res, err := migrate.Migrate("legacy_ifelse.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(res.Proposals) != 1 {
		t.Fatalf("proposals = %#v", res.Proposals)
	}
	p := res.Proposals[0]
	if p.Name != "is_r_balance_under_n" {
		t.Errorf("name = %q, want is_r_balance_under_n", p.Name)
	}
	if strings.Join(p.Params, ",") != "r_balance,n" {
		t.Errorf("params = %v, want [r_balance n]", p.Params)
	}
	if p.Guard != "is_less_than(r_balance, n)" {
		t.Errorf("guard = %q, want the sanitized parameter spelling", p.Guard)
	}
	out := string(res.Source)
	if !strings.Contains(out, "verb is_r_balance_under_n(r_balance: Int, n: Int):") {
		t.Errorf("dotted operand not sanitized into the parameter list:\n%s", out)
	}
	if !strings.Contains(out, "ensures is_less_than(r_balance, n)") {
		t.Errorf("guard does not cite the declared parameter `r_balance`:\n%s", out)
	}
	if strings.Contains(out, "ensures is_less_than(r.balance") {
		t.Errorf("guard cites the unbound source path `r.balance`:\n%s", out)
	}
	if !strings.Contains(out, "when is_less_than(r.balance, n)") {
		t.Errorf("call site lost the dotted path:\n%s", out)
	}
	if _, err := syntax.Parse("x.belay", res.Source); err != nil {
		t.Fatalf("migrated source does not parse: %v", err)
	}
}

// TestMigratePreservesTopLevelComments pins comment preservation: a file with
// nothing to migrate is returned byte-for-byte, and a migrated file keeps its
// leading comment block above the proposed verbs.
func TestMigratePreservesTopLevelComments(t *testing.T) {
	const noop = "# Ledger note: the reviewer agreed to keep this comment.\nfn ok() -> Int\n{\n  1\n}\n"
	res, err := migrate.Migrate("x.belay", []byte(noop))
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if string(res.Source) != noop {
		t.Fatalf("comment-bearing no-op changed:\n%s", res.Source)
	}
	if res.Changed {
		t.Error("Changed = true, want false for a no-op")
	}

	const legacy = "# Header note.\n\nfn f(n: Int) -> Int\n{\n  if n < 0 { -1 } else { n }\n}\n"
	res, err = migrate.Migrate("x.belay", []byte(legacy))
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	out := string(res.Source)
	if !strings.HasPrefix(out, "# Header note.\n\n") {
		t.Fatalf("leading comment lost:\n%s", out)
	}
	if !strings.Contains(out, "verb is_n_under_0") {
		t.Fatalf("verb block missing:\n%s", out)
	}
}

// TestMigrateKeepsPostM17Interpolation pins the conditional dollar rewrite: a
// valid `$name` hole is left alone, so migrating post-M17 code is a no-op.
func TestMigrateKeepsPostM17Interpolation(t *testing.T) {
	src := []byte(`fn greet(name: String) -> String
{
  "hello $name"
}
`)
	res, err := migrate.Migrate("legacy_ifelse.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if res.Escapes != 0 {
		t.Errorf("Escapes = %d, want 0 for valid interpolation", res.Escapes)
	}
	if string(res.Source) != string(src) {
		t.Fatalf("post-M17 source changed:\n%s", res.Source)
	}
	if res.Changed {
		t.Error("Changed = true, want false")
	}
}

// TestMigrateSlugCollisionMergesIdenticalClaims pins the M30 dedupe rule: two
// source conditions that sanitize to the SAME proposed parameter list and guard
// (`rec.b < c` and `rec_b < c` both become `is_less_than(rec_b, c)`) are the
// same claim about the same sanitized terms, so they merge into one proposal.
// Emitting two identical verbs would be noise, not preservation. Genuinely
// different guards still get distinct verbs (see the dotted-operand test).
func TestMigrateSlugCollisionMergesIdenticalClaims(t *testing.T) {
	src := []byte(`fn f(rec: Row, c: Int) -> Int
{
  if rec.b < c { 1 } else { 0 }
}

fn g(rec_b: Int, c: Int) -> Int
{
  if rec_b < c { 1 } else { 0 }
}
`)
	res, err := migrate.Migrate("legacy_ifelse.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(res.Proposals) != 1 {
		t.Fatalf("proposals = %#v, want one merged proposal (identical sanitized claim)", res.Proposals)
	}
	if res.Proposals[0].Guard != "is_less_than(rec_b, c)" {
		t.Errorf("guard = %q, want the sanitized condition", res.Proposals[0].Guard)
	}
	out := string(res.Source)
	if strings.Count(out, "ensures is_less_than(rec_b, c)") != 1 {
		t.Errorf("want exactly one emitted guard:\n%s", out)
	}
	// Both call sites keep their original operand spelling.
	for _, want := range []string{
		"when is_less_than(rec.b, c)",
		"when is_less_than(rec_b, c)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing call site %q:\n%s", want, out)
		}
	}
	if _, err := syntax.Parse("x.belay", res.Source); err != nil {
		t.Fatalf("migrated source does not parse: %v", err)
	}
}

// TestMigrateReviewPlaceholder pins the non-self-citing stub: a generic
// proposal carries a REVIEW comment and a Base tautology placeholder, never a
// citation of itself (the contract DAG rejects self-citation).
func TestMigrateReviewPlaceholder(t *testing.T) {
	src := []byte(`fn f(a: Int, b: Int) -> Int
{
  if a + b > 0 { 1 } else { 0 }
}
`)
	res, err := migrate.Migrate("legacy_ifelse.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(res.Proposals) != 1 || !res.Proposals[0].Placeholder {
		t.Fatalf("proposals = %#v, want one placeholder", res.Proposals)
	}
	out := string(res.Source)
	if !strings.Contains(out, "# REVIEW: migrate proposed this verb — verify the claim") {
		t.Errorf("REVIEW comment missing:\n%s", out)
	}
	if !strings.Contains(out, "ensures is_equal(0, 0)") {
		t.Errorf("placeholder ensures missing:\n%s", out)
	}
	if strings.Contains(out, "ensures is_condition_a_b(") {
		t.Errorf("placeholder self-cites:\n%s", out)
	}
	if _, err := syntax.Parse("x.belay", res.Source); err != nil {
		t.Fatalf("migrated source does not parse: %v", err)
	}
}

// TestMigratedOutputChecks is the round trip the tool promises: an Int
// comparison migrates to an executable Base verb citation, so the output parses
// AND passes the checker. An arithmetic/other condition is the documented
// REVIEW stub: it parses, and the checker reports the stub as unexecutable
// until a human supplies a real definition (M26). Since M30 the checker resolves
// contract operands, so the dotted case fails here if the guard cites an unbound
// path — the assertion is now meaningful, not vacuous.
func TestMigratedOutputChecks(t *testing.T) {
	cases := []struct {
		name string
		src  []byte
		stub bool
	}{
		{"legacy_ifelse.belay", readFixture(t, "legacy_ifelse.belay"), false},
		{"generic.belay", []byte(`fn f(a: Int, b: Int) -> Int
{
  if a + b > 0 { 1 } else { 0 }
}
`), true},
		{"dotted.belay", []byte(`fn classify(r: Row, n: Int) -> Int
{
  if r.balance < n { -1 } else { n }
}
`), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := migrate.Migrate(tc.name, tc.src)
			if err != nil {
				t.Fatalf("migrate: %v", err)
			}
			f, err := syntax.Parse(tc.name, res.Source)
			if err != nil {
				t.Fatalf("migrated source does not parse: %v", err)
			}
			cres := check.Check(res.Source, f)
			if !tc.stub {
				if len(cres.Errors) != 0 {
					t.Fatalf("migrated source does not check: %v\n%s", cres.Errors, res.Source)
				}
				return
			}
			// The REVIEW stub is a project composite, which has no runtime
			// definition. The check gate says so instead of the program
			// crashing at run time.
			found := false
			for _, e := range cres.Errors {
				if strings.Contains(e.Msg, "no runtime definition") {
					found = true
				}
			}
			if !found {
				t.Fatalf("stub output should report an unexecutable condition, got %v\n%s", cres.Errors, res.Source)
			}
		})
	}
}

// TestMigrateStringComparisonIsReviewStub pins GLM #2 (M26): a comparison over
// String operands never becomes an Int-typed comparison verb. It becomes the
// honest REVIEW stub with String parameters.
func TestMigrateStringComparisonIsReviewStub(t *testing.T) {
	src := []byte(`fn pick(s: String, t: String) -> String
{
  if s < t { s } else { t }
}
`)
	res, err := migrate.Migrate("pick.belay", src)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(res.Proposals) != 1 || !res.Proposals[0].Placeholder {
		t.Fatalf("proposals = %#v, want one REVIEW stub", res.Proposals)
	}
	out := string(res.Source)
	if strings.Contains(out, "is_s_under_t") || strings.Contains(out, "is_less_than(s, t)") {
		t.Fatalf("String comparison became an Int-typed comparison:\n%s", out)
	}
	if !strings.Contains(out, "s: String") || !strings.Contains(out, "t: String") {
		t.Errorf("stub parameters should carry the String operand types:\n%s", out)
	}
	if !strings.Contains(out, "# REVIEW: migrate proposed this verb") {
		t.Errorf("stub REVIEW comment missing:\n%s", out)
	}
}
