package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// The pass-13 finding: `(recv).method(...)` and `recv.method(...)` are two
// spellings of one method call, and the parser desugars the paren-receiver
// form to the dotted form, so the capability-method check applies to both.
// Before the fix the paren spelling bypassed the receiver's interface set: an
// undeclared verb on a narrow capability (`FsRead.write`) checked as an
// unknown value and widened the authority. These tests pin the parity: for
// every declared-method call shape, the two spellings produce the identical
// check verdict — both clean, or both the same diagnostic with the same
// message. A spelling that diverges is the evasion reopened.

// parenVerdict runs one inline source through the demo-world project gate and
// renders its diagnostics as one comparable string: `code: message` per
// diagnostic, in order. Positions are deliberately excluded: the two
// spellings sit at different columns by construction, and the parity claim is
// about the verdict, not the caret placement.
func parenVerdict(t *testing.T, src string) string {
	t.Helper()
	errs := worldProject("demo", src).AllErrors()
	return renderDiagnosticList(errs)
}

// renderDiagnosticList renders a diagnostic list the way the parity tests
// compare it: one `code: message` line per diagnostic, order preserved so a
// diagnostic-count difference is visible too.
func renderDiagnosticList(errs belayerr.List) string {
	var lines []string
	for _, e := range errs {
		lines = append(lines, string(e.Code)+": "+e.Msg)
	}
	return strings.Join(lines, "\n")
}

// TestParenReceiverParityAdmitted: a declared verb called through the paren
// spelling checks exactly as the dotted spelling — clean when the dotted form
// is clean, and the same E_TYPE when the dotted form is a type mismatch. The
// read case is the clean pair; the exists case passes a wrongly typed
// argument, so both spellings must carry the identical E_TYPE message.
func TestParenReceiverParityAdmitted(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "clean read",
			src: `fn read_dotted(fs: FsRead) -> Result<String, LookupError> {
  fs.read("/notes.txt")
}

fn read_paren(fs: FsRead) -> Result<String, LookupError> {
  (fs).read("/notes.txt")
}
`,
		},
		{
			name: "declared verb, wrongly typed argument",
			src: `fn exists_dotted(fs: FsRead) -> Bool {
  fs.exists(1)
}

fn exists_paren(fs: FsRead) -> Bool {
  (fs).exists(1)
}
`,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			// Each source holds both spellings side by side; the parity claim
			// is that the diagnostics for each spelling are interchangeable.
			// Run each spelling alone and compare the whole verdict.
			dottedVerdict := parenVerdict(t, dropParenHalf(tc.src))
			parenVerdictGot := parenVerdict(t, dropDottedHalf(tc.src))
			if dottedVerdict != parenVerdictGot {
				t.Fatalf("paren-receiver verdict diverged from the dotted spelling:\ndotted: %s\nparen:  %s",
					dottedVerdict, parenVerdictGot)
			}
		})
	}
}

// dropParenHalf rewrites a two-function source so only the dotted spelling
// remains: the paren half is the one whose body uses `(fs)`.
func dropParenHalf(src string) string {
	return keepHalf(src, false)
}

// dropDottedHalf keeps only the paren-receiver spelling.
func dropDottedHalf(src string) string {
	return keepHalf(src, true)
}

// keepHalf splits a two-fn source at the blank-line boundary between the
// functions and keeps the half whose body does (paren) or does not (dotted)
// use the `(fs)` spelling. The two halves are the fixed pattern of the parity
// sources above: dotted first, paren second, separated by one blank line.
func keepHalf(src string, wantParen bool) string {
	idx := strings.Index(src, "\n\n")
	if idx < 0 {
		return src
	}
	first, second := src[:idx+1], src[idx+2:]
	firstParen := strings.Contains(first, "(fs).")
	secondParen := strings.Contains(second, "(fs).")
	if firstParen != secondParen {
		if wantParen {
			if firstParen {
				return first
			}
			return second
		}
		if firstParen {
			return second
		}
		return first
	}
	return src
}

// TestParenReceiverParityRefused: the evasion itself. `write` is not declared
// on FsRead, so BOTH spellings must refuse with exactly one E_TYPE carrying
// the same message. Before the fix the dotted spelling refused while the
// paren spelling slipped through as an unknown callee — the narrowing of the
// capability is only real if the undeclared verb is unreachable through every
// spelling of the call.
func TestParenReceiverParityRefused(t *testing.T) {
	// The g05e shape (module g05e_fsread_paren_escalation): an undeclared
	// method on a narrow filesystem capability, escalated through the paren
	// spelling before the fix.
	dotted := parenVerdict(t, `fn call_via_field_expr_dotted(fs: FsRead) -> FsNode {
  fs.write("/pwn.txt", "escalated")
}
`)
	paren := parenVerdict(t, `fn call_via_field_expr_paren(fs: FsRead) -> FsNode {
  (fs).write("/pwn.txt", "escalated")
}
`)

	if dotted == "" {
		t.Fatal("dotted spelling produced no diagnostics, want the undeclared-method refusal")
	}
	if paren == "" {
		t.Fatal("paren spelling produced no diagnostics, want the undeclared-method refusal")
	}
	if dotted != paren {
		t.Fatalf("the undeclared verb diverges by spelling:\ndotted: %s\nparen:  %s", dotted, paren)
	}
	if !strings.Contains(dotted, "E_TYPE") {
		t.Fatalf("refusal = %q, want an E_TYPE naming the undeclared method", dotted)
	}

	// The strengthened verdict, counted: exactly one E_TYPE per spelling.
	p := worldProject("demo", `fn call_via_field_expr_paren(fs: FsRead) -> FsNode {
  (fs).write("/pwn.txt", "escalated")
}
`)
	requireCode(t, p.AllErrors(), belayerr.EType, 1)
}

// TestParenReceiverParityOrigCanonPair pins the standalone orig/canon pair
// from the reproduction scratchpad: `orig` (the paren spelling) and `canon`
// (the dotted spelling) must be the same refusal after the fix. Before the
// fix, orig checked as an unknown callee and canon refused — the parity test
// makes that asymmetry a committed failure instead of a one-off observation.
func TestParenReceiverParityOrigCanonPair(t *testing.T) {
	orig := parenVerdict(t, `type MyFsNode {
  path: String
}

fn esc_orig(fs: FsRead) -> MyFsNode {
  (fs).write("/pwn.txt", "escalated_via_paren")
}
`)
	canon := parenVerdict(t, `type MyFsNode {
  path: String
}

fn esc_canon(fs: FsRead) -> MyFsNode {
  fs.write("/pwn.txt", "escalated_via_paren")
}
`)
	if orig != canon {
		t.Fatalf("orig/canon verdicts diverged:\norig:  %s\ncanon: %s", orig, canon)
	}
	if !strings.Contains(orig, "E_TYPE") {
		t.Fatalf("orig/canon = %q, want the E_TYPE refusal in both spellings", orig)
	}
}

// TestParenReceiverParityFieldAccess pins the field-read half of the parity
// claim (the g03b shape, module g03b_taint_field_paren_recv): `(recv).field`
// desugars to `recv.field`, so a tainted field read through the paren
// spelling still lands in the taint check. The sink below refuses the value
// in BOTH spellings with the same E_TAINT; a clean read through the paren
// spelling would be the evasion reopened at field granularity.
func TestParenReceiverParityFieldAccess(t *testing.T) {
	dotted := parenVerdict(t, `type Box {
  taint secret: String
}

fn sink(s: Validated<String>) -> Int {
  1
}

fn launder_dotted(b: Box) -> Int {
  let s = b.secret
  sink(s)
}
`)
	paren := parenVerdict(t, `type Box {
  taint secret: String
}

fn sink(s: Validated<String>) -> Int {
  1
}

fn launder_paren(b: Box) -> Int {
  let s = (b).secret
  sink(s)
}
`)
	if dotted == "" {
		t.Fatal("dotted field read produced no diagnostics, want E_TAINT")
	}
	if dotted != paren {
		t.Fatalf("field access verdict diverged by spelling:\ndotted: %s\nparen:  %s", dotted, paren)
	}
	if !strings.Contains(dotted, "E_TAINT") {
		t.Fatalf("verdict = %q, want E_TAINT in both spellings", dotted)
	}
	p := worldProject("demo", `type Box {
  taint secret: String
}

fn sink(s: Validated<String>) -> Int {
  1
}

fn launder_paren(b: Box) -> Int {
  let s = (b).secret
  sink(s)
}
`)
	requireCode(t, p.AllErrors(), belayerr.ETaint, 1)
}
