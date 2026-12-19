package main

import (
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestSnippetGate proves the canonical pair against the in-module compiler:
// the broken snippet reports E_NO_IDENTITY and the repaired snippet is clean.
func TestSnippetGate(t *testing.T) {
	gate, err := verifySnippetGate()
	if err != nil {
		t.Fatalf("verifySnippetGate() error = %v, want nil", err)
	}
	if gate.BrokenSource != brokenNoIdentitySnippet || gate.FixedSource != fixedNoIdentitySnippet {
		t.Fatal("verifySnippetGate() did not return the canonical snippet sources")
	}
	if len(gate.FixedDiagnostics) != 0 {
		t.Errorf("fixed snippet: got %d diagnostic(s), want 0", len(gate.FixedDiagnostics))
	}
	found := false
	for _, d := range gate.BrokenDiagnostics {
		t.Logf("broken: %d:%d %s: %s", d.Line, d.Col, d.Code, d.Msg)
		for _, h := range d.Hints {
			t.Logf("  hint: %s", h)
		}
		if d.Code == string(belayerr.ENoIdentity) {
			found = true
			if d.Msg == "" {
				t.Error("E_NO_IDENTITY diagnostic has empty message")
			}
			if len(d.Hints) != 3 {
				t.Errorf("E_NO_IDENTITY diagnostic has %d hint(s), want 3", len(d.Hints))
			}
		}
	}
	if !found {
		t.Errorf("broken snippet: no %s diagnostic in verified result", belayerr.ENoIdentity)
	}
}

// TestSnippetGateFailsOnDrift is the negative control: flipping either
// expectation must make the gate return an error.
func TestSnippetGateFailsOnDrift(t *testing.T) {
	base := snippetCases()

	brokenGreen := append([]snippetCase(nil), base...)
	brokenGreen[0].WantCode = ""
	if err := verifySnippets(brokenGreen); err == nil {
		t.Fatal("broken snippet expecting green passed; gate does not fail on drift")
	}

	brokenWrongCode := append([]snippetCase(nil), base...)
	brokenWrongCode[0].WantCode = belayerr.ETaint
	if err := verifySnippets(brokenWrongCode); err == nil {
		t.Fatal("broken snippet expecting E_TAINT passed; gate does not fail on drift")
	}

	fixedFailing := append([]snippetCase(nil), base...)
	fixedFailing[1].WantCode = belayerr.ENoIdentity
	if err := verifySnippets(fixedFailing); err == nil {
		t.Fatal("check-green snippet expecting E_NO_IDENTITY passed; gate does not fail on drift")
	}
}
