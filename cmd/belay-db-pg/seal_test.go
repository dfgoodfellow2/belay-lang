// seal_test.go is sealed-at-rest I6 (§9) at the postgres child's framing
// seam: the JSONB string round trip, byte-pure so it needs no server. A
// sealed blob is not JSON, so it crosses into the `fields` JSONB column as a
// QUOTED JSON string (quotedJSON on write) and comes back through
// `fields::text` with its quotes on (sealedFromStored on read); a JSON
// object row — legacy plaintext or a plain-mode row — never unquotes.
package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/belay-lang/belay/internal/dbseal"
)

func TestSealedJSONBFramingRoundTrip(t *testing.T) {
	const blob = "sealed:1:ab12:cd34ef"
	stored := quotedJSON(blob)
	// The stored form is a JSON string literal.
	if !strings.HasPrefix(stored, `"`) || !strings.HasSuffix(stored, `"`) {
		t.Fatalf("quotedJSON = %q, want a JSON string literal", stored)
	}
	// The literal round-trips through JSON unmarshal (the shape pgx hands
	// back after `fields::text` scans it).
	var s string
	if err := json.Unmarshal([]byte(stored), &s); err != nil {
		t.Fatalf("unmarshal %q: %v", stored, err)
	}
	if s != blob {
		t.Fatalf("unquoted = %q, want %q (the framing must survive verbatim)", s, blob)
	}
	// And the read side recognizes exactly that shape as sealed.
	got, ok := sealedFromStored(stored)
	if !ok || got != blob {
		t.Fatalf("sealedFromStored(%q) = %q, %v; want %q, true", stored, got, ok, blob)
	}
}

func TestSealedFromStoredRejectsObjectRows(t *testing.T) {
	// A legacy plaintext row is a JSON OBJECT (pre-I6 shape) or a plain-mode
	// object: never reported as sealed, so it decodes as-is.
	if _, ok := sealedFromStored(`{"name":{"s":"Ada"}}`); ok {
		t.Fatalf("a JSON-object row was reported sealed; legacy plaintext must read as-is")
	}
	if _, ok := sealedFromStored(`{"name":{"s":"x"}` + " " + `}`); ok {
		t.Fatalf("a padded object row was reported sealed")
	}
	if _, ok := sealedFromStored(`not json at all`); ok {
		t.Fatalf("garbage was reported sealed; it must fail at the codec instead")
	}
}

func TestSealedModePlainRowFramingUntouched(t *testing.T) {
	// In the declared plaintext mode the write path marshals the fields map
	// straight into the JSONB column: the payload is an object, and the read
	// side sees it unquoted (the parity `sql`-field deletion stays valid —
	// the SQL texts never changed).
	var fields = map[string]any{"value": map[string]any{"i": 7}}
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sealedFromStored(string(raw)); ok {
		t.Fatalf("a plain-mode fields object was reported sealed")
	}
	_ = dbseal.Prefix // the framing vocabulary stays dbseal's; the test pins only the framing
}
