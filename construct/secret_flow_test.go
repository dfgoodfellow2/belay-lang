package construct

import "testing"

// SE-1 layer (b): the Secret wrapper is a restricted value. A Secret flowing
// into a non-sink position is FlowLeak (E_SECRET_LEAK, never an implicit
// unwrap), and a Secret is not comparable against anything: comparing it —
// even for equality — observes its value outside a declared sink.
func TestSecretFlow(t *testing.T) {
	secret := Type{Text: "Secret<String>"}
	str := StringType()

	if got := Flow(secret, str); got != FlowLeak {
		t.Errorf("Flow(Secret<String>, String) = %v, want FlowLeak", got)
	}
	if Comparable(secret, str) {
		t.Error("Comparable(Secret<String>, String) = true, want false")
	}

	// Controls: secrets cross declared sinks (a Secret position) cleanly, and
	// a clean String never implicitly becomes a Secret.
	if got := Flow(secret, Type{Text: "Secret<String>"}); got != FlowOK {
		t.Errorf("Flow(Secret<String>, Secret<String>) = %v, want FlowOK", got)
	}
	if got := Flow(str, secret); got != FlowMismatch {
		t.Errorf("Flow(String, Secret<String>) = %v, want FlowMismatch", got)
	}
}
